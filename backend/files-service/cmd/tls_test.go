package main

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureTLSCertificateCreatesReusableCertificate(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "certs", "files.crt")
	keyFile := filepath.Join(dir, "certs", "files.key")

	if err := ensureTLSCertificate(certFile, keyFile); err != nil {
		t.Fatal(err)
	}
	if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
		t.Fatalf("sertifikat nije upotrebljiv: %v", err)
	}
	before, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureTLSCertificate(certFile, keyFile); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("postojeci sertifikat ne sme biti ponovo generisan")
	}
}

// Sertifikat mora da vazi za ime pod kojim gateway zove servis.
func TestCertificateIsForFilesService(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "files.crt"), filepath.Join(dir, "files.key")
	if err := ensureTLSCertificate(certFile, keyFile); err != nil {
		t.Fatal(err)
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := cert.VerifyHostname("files-service"); err != nil {
		t.Fatalf("sertifikat ne vazi za files-service: %v", err)
	}
}
