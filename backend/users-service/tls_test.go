package main

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureTLSCertificateCreatesReusableCertificate(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "certs", "users.crt")
	keyFile := filepath.Join(dir, "certs", "users.key")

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
