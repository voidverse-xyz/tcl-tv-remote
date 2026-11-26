package main

import (
	"bufio"
	"bytes"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A synthetic TV exercises the complete TLS exchange, including requests after
// a ping and loading a pairing volume in a second server instance.
func TestPairAndControl(t *testing.T) {
	dir := t.TempDir()
	client, err := newTV("127.0.0.1", dir)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := identity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	peer := func() net.Listener {
		l, e := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS12})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	pairing, remote := peer(), peer()
	ports := func(c *tv) {
		_, c.pairingPort, _ = net.SplitHostPort(pairing.Addr().String())
		_, c.controlPort, _ = net.SplitHostPort(remote.Addr().String())
	}
	ports(client)
	accept := func(l net.Listener) (*channel, error) {
		c, e := l.Accept()
		if e != nil {
			return nil, e
		}
		c.SetDeadline(time.Now().Add(8 * time.Second))
		return &channel{c, bufio.NewReader(c)}, nil
	}
	clientCert, _ := x509.ParseCertificate(client.cert.Certificate[0])
	serverCert, _ := x509.ParseCertificate(cert.Certificate[0])
	suffix := []byte{0xb3, 0x4c}
	digest := pairingDigest(clientCert.PublicKey.(*rsa.PublicKey), serverCert.PublicKey.(*rsa.PublicKey), suffix)
	pairDone := make(chan error, 1)
	go func() {
		pairDone <- func() error {
			c, e := accept(pairing)
			if e != nil {
				return e
			}
			defer c.Close()
			for _, s := range [][2]uint64{{10, 11}, {20, 20}, {30, 31}, {40, 41}} {
				m, e := c.read()
				if e != nil {
					return e
				}
				v, ok := m[s[0]]
				if !ok || m[1].n != 2 || m[2].n != 200 {
					return fmt.Errorf("invalid pairing envelope %d", s[0])
				}
				if s[0] == 40 {
					secret, e := parse(v.bytes)
					if e != nil || !bytes.Equal(secret[1].bytes, digest) {
						return fmt.Errorf("invalid secret")
					}
				}
				head := append(number(1, 2), number(2, 200)...)
				if e = c.send(append(head, blob(s[1])...)); e != nil {
					return e
				}
			}
			return nil
		}()
	}()
	done := make(chan error, 1)
	go func() {
		done <- func() error {
			for session := 0; session < 2; session++ {
				c, e := accept(remote)
				if e != nil {
					return e
				}
				defer c.Close()
				for _, tag := range []uint64{1, 2, 8} {
					if e = c.send(blob(tag, number(1, 1023))); e != nil {
						return e
					}
					reply, e := c.read()
					if e != nil {
						return e
					}
					want := tag
					if tag == 8 {
						want = 9
					}
					if _, ok := reply[want]; !ok {
						return fmt.Errorf("missing response %d", want)
					}
				}
				if e = c.send(blob(40, number(1, 1))); e != nil {
					return e
				}
				for _, want := range []uint64{10, 90} {
					m, e := c.read()
					if e != nil {
						return e
					}
					sub, e := parse(m[want].bytes)
					if e != nil {
						return e
					}
					if want == 10 && (sub[1].n != 23 || sub[2].n != 3) {
						return fmt.Errorf("invalid key")
					}
					if want == 90 && string(sub[1].bytes) != "org.jellyfin.androidtv" {
						return fmt.Errorf("invalid app")
					}
				}
			}
			return nil
		}()
	}()
	if err = client.start(); err != nil {
		t.Fatal(err)
	}
	if err = client.finish(hex.EncodeToString(append([]byte{digest[0] ^ 1}, suffix...))); err == nil {
		t.Fatal("accepted invalid code")
	}
	if err = client.finish(hex.EncodeToString(append([]byte{digest[0]}, suffix...))); err != nil {
		t.Fatal(err)
	}
	if err = <-pairDone; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			client, err = newTV("127.0.0.1", dir)
			if err != nil || !client.paired {
				t.Fatal("lost pairing", err)
			}
			ports(client)
		}
		client.Lock()
		for _, action := range []string{"ok", "jellyfin"} {
			if err = client.command(action); err != nil {
				client.Unlock()
				t.Fatal(err)
			}
		}
		client.control.Close()
		client.Unlock()
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}
func TestLegacyMarkerAndHTTP(t *testing.T) {
	dir := t.TempDir()
	cert, err := identity(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The earlier Python runtime saved PEM identities. Test PKCS#8 as well
	// as the PKCS#1 format used by the new identity generator.
	der, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = save(filepath.Join(dir, "client.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "paired-tv"), []byte("192.0.2.8\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := newTV("192.0.2.8", dir)
	if err != nil || !c.paired || !bytes.Equal(cert.Certificate[0], c.cert.Certificate[0]) {
		t.Fatal(err)
	}
	c.paired = false
	h := c.handler("192.0.2.1", "8787")
	for _, tc := range []struct {
		method, path, origin, body string
		status                     int
	}{
		{"GET", "/", "", "", 200}, {"GET", "/static/remote.js", "", "", 200}, {"GET", "/api/status", "", "", 200},
		{"POST", "/api/command", "http://example.invalid", "{}", 403}, {"POST", "/api/command", "http://192.0.2.1:8787", strings.Repeat("x", 1025), 413},
		{"POST", "/api/pair-finish", "http://192.0.2.1:8787", `{"code":"abcdef"}`, 409},
	} {
		req := httptest.NewRequest(tc.method, "http://192.0.2.1:8787"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%s: got %d", tc.path, w.Code)
		}
	}
}

func TestWireVectors(t *testing.T) {
	// RemoteMessage.remote_key_inject = 10; DPAD_CENTER = 23; SHORT = 3.
	if got := hex.EncodeToString(blob(10, number(1, 23), number(2, 3))); got != "520408171003" {
		t.Fatalf("center key encoded as %s", got)
	}
	// Pairing protocol v2, status OK, six hex digits, client role INPUT.
	encoded := append(number(1, 2), number(2, 200)...)
	encoded = append(encoded, blob(30, blob(1, number(1, 3), number(2, 6)), number(2, 1))...)
	if got := hex.EncodeToString(encoded); got != "080210c801f201080a04080310061001" {
		t.Fatalf("pair configuration encoded as %s", got)
	}
}
