package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// ensureTLSCertificate koristi sertifikat zadat spolja kroz konfiguraciju (T-51).
// Za lokalni Docker razvoj, ako fajlovi ne postoje, pravi samopotpisan sertifikat
// sa DNS imenom files-service (tako ga zove API gateway). Javni deo (files.crt)
// gateway cita iz deljenog volumena i veruje samo njemu; privatni kljuc (0600)
// nikad ne napusta Files kontejner. U produkciji se montira sertifikat od CA.
func ensureTLSCertificate(certFile, keyFile string) error {
	if fileExists(certFile) && fileExists(keyFile) {
		return nil
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	template := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "files-service",
			Organization: []string{"Google Drive projekat (razvoj)"},
		},
		DNSNames:              []string{"files-service", "localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(1, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	certificate, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	privateKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := writeTLSPEM(certFile, "CERTIFICATE", certificate, 0o644); err != nil {
		return err
	}
	return writeTLSPEM(keyFile, "PRIVATE KEY", privateKey, 0o600)
}

func writeTLSPEM(path, blockType string, der []byte, permission os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}), permission)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}
