package main

import (
	"bufio"
	"bytes"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Android KeyEvent codes sent by the buttons in the web UI.
var buttons = map[string]uint64{
	"power": 26, "input": 178, "settings": 176,
	"up": 19, "down": 20, "left": 21, "right": 22, "ok": 23,
	"back": 4, "home": 3, "guide": 172,
	"volume-up": 24, "volume-down": 25, "mute": 164,
	"channel-up": 166, "channel-down": 167,
	"play-pause": 85, "rewind": 89, "fast-forward": 90,
}
var apps = map[string]string{
	"netflix":     "com.netflix.ninja",
	"youtube":     "com.google.android.youtube.tv",
	"prime-video": "com.amazon.amazonvideo.livingroom",
	"jellyfin":    "org.jellyfin.androidtv",
	"apple-tv":    "com.apple.atve.androidtv.appletv",
}

type tv struct {
	sync.Mutex
	host, dir                string
	pairingPort, controlPort string
	cert                     tls.Certificate
	paired                   bool
	pair, control            *channel
	timer                    *time.Timer
	on                       *bool
	retry                    time.Time
}

func newTV(host, dir string) (*tv, error) {
	cert, err := identity(dir)
	if err != nil {
		return nil, err
	}
	saved, err := os.ReadFile(filepath.Join(dir, "paired-tv"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &tv{host: host, dir: dir, pairingPort: "6467", controlPort: "6466", cert: cert, paired: strings.TrimSpace(string(saved)) == host}, nil
}

func (t *tv) dial(port string, timeout time.Duration) (*channel, error) {
	// Google TVs present self-signed certificates. Pairing authenticates the RSA
	// public keys with the on-screen code. Reuse that server key for control.
	config := &tls.Config{GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &t.cert, nil }, MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}
	if port == t.controlPort {
		pin, err := os.ReadFile(filepath.Join(t.dir, "tv-public-key"))
		if err == nil {
			config.VerifyConnection = func(s tls.ConnectionState) error {
				if len(s.PeerCertificates) == 0 || !bytes.Equal(pin, s.PeerCertificates[0].RawSubjectPublicKeyInfo) {
					return errors.New("TV identity changed; pair again")
				}
				return nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: timeout}, "tcp", net.JoinHostPort(t.host, port), config)
	if err != nil {
		return nil, err
	}
	return &channel{conn, bufio.NewReader(conn)}, nil
}
func (t *tv) endPair() {
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	if t.pair != nil {
		t.pair.Close()
		t.pair = nil
	}
}
func pairStep(c *channel, tag, reply uint64, body []byte) error {
	packet := append(number(1, 2), number(2, 200)...)
	if err := c.send(append(packet, blob(tag, body)...)); err != nil {
		return err
	}
	m, err := c.read()
	if err != nil {
		return err
	}
	if _, ok := m[reply]; !ok || m[2].n != 200 {
		return fmt.Errorf("pairing step %d rejected", tag)
	}
	return nil
}
func (t *tv) start() error {
	if t.pair != nil {
		return nil
	}
	if t.control != nil {
		t.control.Close()
		t.control = nil
		t.on = nil
	}
	c, err := t.dial(t.pairingPort, 5*time.Second)
	if err != nil {
		return err
	}
	c.SetDeadline(time.Now().Add(12 * time.Second))
	encoding := blob(1, number(1, 3), number(2, 6))
	steps := []struct {
		tag, reply uint64
		body       []byte
	}{
		{10, 11, append(blob(1, []byte("atvremote")), blob(2, []byte("TV Remote"))...)},
		{20, 20, append(append([]byte{}, encoding...), number(3, 1)...)},
		{30, 31, append(append([]byte{}, encoding...), number(2, 1)...)},
	}
	for _, step := range steps {
		if err = pairStep(c, step.tag, step.reply, step.body); err != nil {
			c.Close()
			return err
		}
	}
	t.pair = c
	t.timer = time.AfterFunc(time.Minute, func() {
		t.Lock()
		defer t.Unlock()
		if t.pair == c {
			t.endPair()
		}
	})
	return nil
}

func (t *tv) finish(code string) error {
	raw, err := hex.DecodeString(code)
	if err != nil || len(raw) != 3 {
		return fault(400, "Enter the six characters shown on the TV.")
	}
	if t.pair == nil {
		return fault(409, "Pairing expired. Request a new TV code.")
	}
	peer := t.pair.Conn.(*tls.Conn).ConnectionState().PeerCertificates[0]
	local, err := x509.ParseCertificate(t.cert.Certificate[0])
	if err != nil {
		return err
	}
	clientKey, ok := local.PublicKey.(*rsa.PublicKey)
	serverKey, serverOK := peer.PublicKey.(*rsa.PublicKey)
	if !ok || !serverOK {
		return errors.New("pairing requires RSA identities")
	}
	digest := pairingDigest(clientKey, serverKey, raw[1:])
	if digest[0] != raw[0] {
		return fault(400, "Check the code on the TV and try again.")
	}
	t.pair.SetDeadline(time.Now().Add(6 * time.Second))
	err = pairStep(t.pair, 40, 41, blob(1, digest))
	t.endPair()
	if err != nil {
		return fault(409, "Pairing ended. Request a new TV code.")
	}
	if err = save(filepath.Join(t.dir, "tv-public-key"), peer.RawSubjectPublicKeyInfo); err != nil {
		return err
	}
	if err = save(filepath.Join(t.dir, "paired-tv"), []byte(t.host+"\n")); err != nil {
		return err
	}
	t.paired = true
	t.retry = time.Time{}
	t.connect()
	return nil
}

// Process the TV's feature negotiation and keepalive frames. The first start
// frame marks the point where the TV will accept key commands.
func controlFrame(c *channel, m message, features *uint64) (*bool, error) {
	for _, tag := range []uint64{1, 2, 8, 40} {
		value, ok := m[tag]
		if !ok {
			continue
		}
		fields, err := parse(value.bytes)
		if err != nil {
			return nil, err
		}
		var response []byte
		switch tag {
		case 1:
			// Ping, keys, power, volume, and app links respectively.
			const supported = 1 | 2 | 32 | 64 | 512
			*features = fields[1].n & supported
			info := blob(2, number(3, 1), blob(4, []byte("1")), blob(5, []byte("TV Remote")), blob(6, []byte("1.0")))
			response = blob(1, number(1, *features), info)
		case 2:
			response = blob(2, number(1, *features))
		case 8:
			response = blob(9, number(1, fields[1].n))
		case 40:
			on := fields[1].n != 0
			return &on, nil
		}
		if err = c.send(response); err != nil {
			return nil, err
		}
	}
	return nil, nil
}
func (t *tv) connect() {
	if !t.paired || t.control != nil || t.pair != nil || time.Now().Before(t.retry) {
		return
	}
	t.retry = time.Now().Add(5 * time.Second)
	c, err := t.dial(t.controlPort, 4*time.Second)
	if err != nil {
		return
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	var features uint64
	for {
		m, err := c.read()
		if err != nil {
			c.Close()
			return
		}
		on, err := controlFrame(c, m, &features)
		if err != nil {
			c.Close()
			return
		}
		if on != nil {
			t.control = c
			t.on = on
			break
		}
	}
	c.SetDeadline(time.Time{})
	go t.listen(c, features)
}
func (t *tv) listen(c *channel, features uint64) {
	defer func() {
		c.Close()
		t.Lock()
		defer t.Unlock()
		if t.control == c {
			t.control = nil
			t.on = nil
		}
	}()
	for {
		c.SetReadDeadline(time.Now().Add(90 * time.Second))
		m, err := c.read()
		if err != nil {
			return
		}
		t.Lock()
		if t.control != c {
			t.Unlock()
			return
		}
		c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		on, err := controlFrame(c, m, &features)
		if on != nil {
			t.on = on
		}
		t.Unlock()
		if err != nil {
			return
		}
	}
}
func (t *tv) command(action string) error {
	var msg []byte
	if key, ok := buttons[action]; ok {
		msg = blob(10, number(1, key), number(2, 3))
	} else if app, ok := apps[action]; ok {
		msg = blob(90, blob(1, []byte(app)))
	} else {
		return fault(400, "Unknown remote button.")
	}
	t.connect()
	if t.control == nil {
		return fault(503, "TV is unavailable. Wake it and check its connection.")
	}
	t.control.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := t.control.send(msg); err != nil {
		t.control.Close()
		t.control = nil
		t.on = nil
		return fault(503, "Connection to the TV was lost.")
	}
	return nil
}
func (t *tv) status() map[string]any {
	state := "unpaired"
	switch {
	case t.pair != nil:
		state = "pairing"
	case t.control != nil:
		state = "connected"
	case t.paired:
		state = "offline"
	}
	return map[string]any{"state": state, "on": t.on}
}
