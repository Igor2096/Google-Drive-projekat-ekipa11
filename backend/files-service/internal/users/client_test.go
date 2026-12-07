package users

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQuotaSuccess(t *testing.T) {
	var gotPath, gotUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser = r.Header.Get("X-User-ID")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"storage_quota":1000,"used_storage":400,"available_storage":600}`))
	}))
	defer srv.Close()

	q, err := NewClient(srv.URL, time.Second).Quota(context.Background(), "507f1f77bcf86cd799439011")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/users/507f1f77bcf86cd799439011/quota" {
		t.Fatalf("pogresna putanja: %s", gotPath)
	}
	// Users servis odbija citanje kvote bez ovog header-a (401), pa bi
	// svako otpremanje padalo sa 503.
	if gotUser != "507f1f77bcf86cd799439011" {
		t.Fatalf("X-User-ID nije poslat, dobijeno %q", gotUser)
	}
	if q.StorageQuota != 1000 || q.UsedStorage != 400 || q.AvailableStorage != 600 {
		t.Fatalf("pogresno procitana kvota: %+v", q)
	}
}

func TestQuotaOverHTTPSWithUsersCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/507f1f77bcf86cd799439011/quota" {
			t.Fatalf("pogresna HTTPS putanja: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"storage_quota":1000,"used_storage":400,"available_storage":600}`))
	}))
	defer srv.Close()

	// Simulira sertifikat koji Docker volume deli izmedju Users i Files servisa.
	caFile := filepath.Join(t.TempDir(), "users.crt")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caFile, pemData, 0o600); err != nil {
		t.Fatal(err)
	}

	client, err := NewTLSClient(srv.URL, time.Second, caFile)
	if err != nil {
		t.Fatal(err)
	}
	quota, err := client.Quota(context.Background(), "507f1f77bcf86cd799439011")
	if err != nil {
		t.Fatalf("HTTPS provera kvote nije uspela: %v", err)
	}
	if quota.AvailableStorage != 600 {
		t.Fatalf("pogresan odgovor kvote: %+v", quota)
	}
}

func TestNewTLSClientRejectsMissingCertificate(t *testing.T) {
	if _, err := NewTLSClient("https://users-service:8443", time.Second, "ne-postoji.crt"); err == nil {
		t.Fatal("klijent mora odbiti nedostajuci sertifikat")
	}
}

func TestQuotaTLSHandshakeFailureIsUnavailable(t *testing.T) {
	// Server koristi sertifikat kome obican HTTP klijent ne veruje.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()

	_, err := NewClient(srv.URL, time.Second).Quota(context.Background(), "x")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("TLS greska mora biti predstavljena kao nedostupan Users servis, dobijeno %v", err)
	}
}

func TestQuotaUserNotFound(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusBadRequest} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "nema ga", status)
		}))
		_, err := NewClient(srv.URL, time.Second).Quota(context.Background(), "x")
		srv.Close()
		if !errors.Is(err, ErrUserNotFound) {
			t.Errorf("status %d: ocekivano ErrUserNotFound, dobijeno %v", status, err)
		}
	}
}

func TestQuotaServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "puklo", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := NewClient(srv.URL, time.Second).Quota(context.Background(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ocekivano ErrUnavailable, dobijeno %v", err)
	}
}

func TestQuotaServiceDown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close() // servis vise ne slusa

	if _, err := NewClient(url, 200*time.Millisecond).Quota(context.Background(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ocekivano ErrUnavailable, dobijeno %v", err)
	}
}

func TestQuotaGarbageResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ovo nije JSON"))
	}))
	defer srv.Close()

	if _, err := NewClient(srv.URL, time.Second).Quota(context.Background(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ocekivano ErrUnavailable, dobijeno %v", err)
	}
}

func TestAddUsedStorage(t *testing.T) {
	var gotPath, gotMethod, gotBody, gotUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		gotUser = r.Header.Get("X-User-ID")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := NewClient(srv.URL, time.Second).AddUsedStorage(context.Background(), "abc", 1234); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/users/abc/storage" {
		t.Fatalf("%s %s", gotMethod, gotPath)
	}
	if gotBody != `{"delta":1234}` {
		t.Fatalf("telo zahteva: %s", gotBody)
	}
	if gotUser != "abc" {
		t.Fatalf("X-User-ID nije poslat, dobijeno %q", gotUser)
	}
}

func TestAddUsedStorageNegativeDelta(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	if err := NewClient(srv.URL, time.Second).AddUsedStorage(context.Background(), "abc", -500); err != nil {
		t.Fatal(err)
	}
	if gotBody != `{"delta":-500}` {
		t.Fatalf("telo zahteva: %s", gotBody)
	}
}

func TestAddUsedStorageErrors(t *testing.T) {
	cases := []struct {
		status int
		want   error
	}{
		{http.StatusNotFound, ErrUserNotFound},
		{http.StatusInternalServerError, ErrUnavailable},
		{http.StatusMethodNotAllowed, ErrUnavailable},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
		}))
		err := NewClient(srv.URL, time.Second).AddUsedStorage(context.Background(), "abc", 1)
		srv.Close()
		if !errors.Is(err, c.want) {
			t.Errorf("status %d: ocekivano %v, dobijeno %v", c.status, c.want, err)
		}
	}
}
