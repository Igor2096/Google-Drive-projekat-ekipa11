package service

import (
	"context"
	"errors"
	"io"
	"testing"
)

// Testovi za preuzimanje i pregled (1.9, T-45/46/47).

func TestOpenContentReturnsUploadedBytes(t *testing.T) {
	svc, _, _, _ := newFileSvc()
	f, err := upload(svc, "u1", "beleske.txt", "", "zdravo svete")
	if err != nil {
		t.Fatal(err)
	}

	file, body, err := svc.OpenContent(context.Background(), "u1", f.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, _ := io.ReadAll(body)
	if string(data) != "zdravo svete" || file.Name != "beleske.txt" {
		t.Fatalf("dobijeno %q / %+v", data, file)
	}
}

// T-46: tudja datoteka se ne sme procitati - i sadrzaj se ne dira.
func TestOpenContentForbiddenForOtherUser(t *testing.T) {
	svc, _, _, store := newFileSvc()
	f, _ := upload(svc, "u1", "tajna.txt", "", "samo za u1")

	reads := store.gets
	_, _, err := svc.OpenContent(context.Background(), "u2", f.ID.Hex())
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("ocekivano ErrForbidden, dobijeno %v", err)
	}
	if store.gets != reads {
		t.Fatal("sadrzaj ne sme da se cita pre provere prava")
	}
	if _, err := svc.GetFile(context.Background(), "u2", f.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Fatalf("i metapodaci moraju biti zabranjeni, dobijeno %v", err)
	}
}

func TestOpenContentMissingObject(t *testing.T) {
	svc, _, _, store := newFileSvc()
	f, _ := upload(svc, "u1", "a.txt", "", "abc")
	for k := range store.objects {
		delete(store.objects, k)
	}
	if _, _, err := svc.OpenContent(context.Background(), "u1", f.ID.Hex()); !errors.Is(err, ErrContentMissing) {
		t.Fatalf("ocekivano ErrContentMissing, dobijeno %v", err)
	}
}

func TestOpenContentUnknownFile(t *testing.T) {
	svc, _, _, _ := newFileSvc()
	if _, _, err := svc.OpenContent(context.Background(), "u1", "507f1f77bcf86cd799439011"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("ocekivano ErrFileNotFound, dobijeno %v", err)
	}
	if _, _, err := svc.OpenContent(context.Background(), "u1", "nije-id"); !errors.Is(err, ErrInvalidID) {
		t.Fatalf("ocekivano ErrInvalidID, dobijeno %v", err)
	}
}

func TestIsPreviewable(t *testing.T) {
	for _, ok := range []string{"text/plain", "image/png", "image/jpeg"} {
		if !IsPreviewable(ok) {
			t.Fatalf("%s treba da moze da se pregleda", ok)
		}
	}
	for _, no := range []string{"application/pdf", "application/zip", "text/html", "image/svg+xml", ""} {
		if IsPreviewable(no) {
			t.Fatalf("%s ne sme da se pregleda u pretrazivacu", no)
		}
	}
}
