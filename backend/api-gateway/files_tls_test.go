package main

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// T-51: gateway zove Files servis preko HTTPS-a i veruje samo njegovom sertifikatu.
func TestFilesProxiedOverHTTPS(t *testing.T) {
	var gotPath string
	files := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer files.Close()

	caFile := filepath.Join(t.TempDir(), "files.crt")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: files.Certificate().Raw})
	if err := os.WriteFile(caFile, pemData, 0o644); err != nil {
		t.Fatal(err)
	}

	h := newRouter(config{
		UsersURL:         files.URL,
		FilesURL:         files.URL,
		NotificationsURL: files.URL,
		FilesTLSCAFile:   caFile,
		JWTSecret:        testSecret,
	})
	if code := do(h, http.MethodGet, "/api/files/folders/root/contents", tokenFor(t, "u1", "user")); code != http.StatusOK {
		t.Fatalf("status %d preko HTTPS-a", code)
	}
	if gotPath != "/folders/root/contents" {
		t.Fatalf("Files je dobio putanju %q", gotPath)
	}
}

// Bez poverenja u sertifikat Files servisa veza se odbija (502), nema "preskakanja" provere.
func TestFilesWithUntrustedCertificateIsRejected(t *testing.T) {
	files := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer files.Close()

	h := newRouter(config{UsersURL: files.URL, FilesURL: files.URL, NotificationsURL: files.URL, JWTSecret: testSecret})
	if code := do(h, http.MethodGet, "/api/files/folders/root/contents", tokenFor(t, "u1", "user")); code != http.StatusBadGateway {
		t.Fatalf("ocekivano 502 za nepoznat sertifikat, dobijeno %d", code)
	}
}
