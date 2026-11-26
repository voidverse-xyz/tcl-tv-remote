package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

func save(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func identity(dir string) (tls.Certificate, error) {
	certPath, keyPath := filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return tls.Certificate{}, err
	}
	if _, err := os.Stat(certPath); err == nil || !errors.Is(err, os.ErrNotExist) {
		return tls.LoadX509KeyPair(certPath, keyPath)
	}
	// A newly issued identity must pair even if an old address marker remains.
	if err := os.Remove(filepath.Join(dir, "paired-tv")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return tls.Certificate{}, err
	}
	// Write the key first. If creation was interrupted, reuse the saved key.
	var key *rsa.PrivateKey
	data, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return tls.Certificate{}, err
		}
		err = save(keyPath, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	} else if err == nil {
		block, _ := pem.Decode(data)
		if block == nil {
			return tls.Certificate{}, errors.New("invalid stored private key")
		}
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	}
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	spec := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "TV Remote"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(10, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, spec, spec, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err = save(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		return tls.Certificate{}, err
	}
	return tls.LoadX509KeyPair(certPath, keyPath)
}

func pairingDigest(client, server *rsa.PublicKey, suffix []byte) []byte {
	h := sha256.New()
	for _, key := range []*rsa.PublicKey{client, server} {
		h.Write(key.N.Bytes())
		h.Write(big.NewInt(int64(key.E)).Bytes())
	}
	h.Write(suffix)
	return h.Sum(nil)
}
