package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"files-service/internal/middleware"
	"files-service/internal/model"
)

// Testovi za GET /files/{id} i GET /files/{id}/content (1.9).

func uploadOne(t *testing.T, h http.Handler, owner, name, content string) string {
	t.Helper()
	rec := post(t, h, owner, "file", name, content)
	if rec.Code != http.StatusCreated {
		t.Fatalf("otpremanje: %d %s", rec.Code, rec.Body.String())
	}
	var f model.File
	_ = json.Unmarshal(rec.Body.Bytes(), &f)
	return f.ID.Hex()
}

func get(h http.Handler, userID, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if userID != "" {
		req.Header.Set(middleware.UserIDHeader, userID)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestDownloadSendsContentAsAttachment(t *testing.T) {
	h, _ := newServer(1 << 20)
	id := uploadOne(t, h, "u1", "beleške.txt", "zdravo svete")

	rec := get(h, "u1", "/files/"+id+"/content")
	if rec.Code != http.StatusOK || rec.Body.String() != "zdravo svete" {
		t.Fatalf("status %d, telo %q", rec.Code, rec.Body.String())
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "filename*=utf-8''bele%C5%A1ke.txt") {
		t.Fatalf("Content-Disposition: %q", cd)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("nedostaje nosniff")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("nedostaje CSP sandbox")
	}
	if rec.Header().Get("Content-Length") != "12" {
		t.Fatalf("Content-Length: %q", rec.Header().Get("Content-Length"))
	}
}

func TestPreviewTextIsInlineUTF8(t *testing.T) {
	h, _ := newServer(1 << 20)
	id := uploadOne(t, h, "u1", "a.txt", "tekst")

	rec := get(h, "u1", "/files/"+id+"/content?mode=preview")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("pregled mora biti inline: %q", rec.Header().Get("Content-Disposition"))
	}
	if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type: %q", rec.Header().Get("Content-Type"))
	}
}

func TestPreviewOfPDFIsRejected(t *testing.T) {
	h, _ := newServer(1 << 20)
	id := uploadOne(t, h, "u1", "dok.pdf", "%PDF-1.4\n...")

	if rec := get(h, "u1", "/files/"+id+"/content?mode=preview"); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("ocekivano 415, dobijeno %d", rec.Code)
	}
	// preuzimanje istog fajla je dozvoljeno
	if rec := get(h, "u1", "/files/"+id+"/content"); rec.Code != http.StatusOK {
		t.Fatalf("preuzimanje: %d", rec.Code)
	}
}

func TestDownloadOfOtherUsersFileIsForbidden(t *testing.T) {
	h, _ := newServer(1 << 20)
	id := uploadOne(t, h, "u1", "tajna.txt", "samo moje")

	for _, path := range []string{"/files/" + id, "/files/" + id + "/content", "/files/" + id + "/content?mode=preview"} {
		rec := get(h, "u2", path)
		if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "samo moje") {
			t.Fatalf("%s: status %d, telo %q", path, rec.Code, rec.Body.String())
		}
	}
}

func TestDownloadWithoutUserIsRejected(t *testing.T) {
	h, _ := newServer(1 << 20)
	id := uploadOne(t, h, "u1", "a.txt", "x")
	if rec := get(h, "", "/files/"+id+"/content"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("ocekivano 401, dobijeno %d", rec.Code)
	}
}

func TestMetadataEndpoint(t *testing.T) {
	h, _ := newServer(1 << 20)
	id := uploadOne(t, h, "u1", "a.txt", "abc")

	rec := get(h, "u1", "/files/"+id)
	var f model.File
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &f) != nil || f.Size != 3 || f.Checksum == "" {
		t.Fatalf("status %d, telo %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "storageKey") {
		t.Fatal("StorageKey ne sme da curi ka klijentu")
	}
}

func TestDownloadMissingContentIs404(t *testing.T) {
	h, store := newServer(1 << 20)
	id := uploadOne(t, h, "u1", "a.txt", "abc")
	for k := range store.objects {
		delete(store.objects, k)
	}
	if rec := get(h, "u1", "/files/"+id+"/content"); rec.Code != http.StatusNotFound {
		t.Fatalf("ocekivano 404, dobijeno %d", rec.Code)
	}
}
