package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// Test protiv pravog S3/MinIO servera - pokrece se samo ako je zadat
// MINIO_TEST_ENDPOINT (npr. MINIO_TEST_ENDPOINT=localhost:9000 go test ./...).
func TestMinIOAgainstServer(t *testing.T) {
	endpoint := os.Getenv("MINIO_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("MINIO_TEST_ENDPOINT nije zadat")
	}
	ctx := context.Background()
	m, err := NewMinIO(ctx, MinIOConfig{
		Endpoint: endpoint, AccessKey: envOr("MINIO_TEST_ACCESS_KEY", "minioadmin"),
		SecretKey: envOr("MINIO_TEST_SECRET_KEY", "minioadmin"), Bucket: "files-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	key := "6745a1b2c3d4e5f6a7b8c9d0"
	if err := m.Put(ctx, key, strings.NewReader("zdravo"), 6, "text/plain"); err != nil {
		t.Fatal(err)
	}
	rc, err := m.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if string(data) != "zdravo" {
		t.Fatalf("procitano %q", data)
	}
	if ok, err := m.Exists(ctx, key); !ok || err != nil {
		t.Fatalf("Exists: %v %v", ok, err)
	}
	if err := m.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("posle brisanja ocekivano ErrNotFound, dobijeno %v", err)
	}
	if ok, err := m.Exists(ctx, key); ok || err != nil {
		t.Fatalf("Exists posle brisanja: %v %v", ok, err)
	}
	if err := m.Delete(ctx, key); err != nil {
		t.Fatalf("brisanje nepostojeceg ne sme biti greska: %v", err)
	}
	if err := m.Put(ctx, "../x", strings.NewReader("a"), 1, ""); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("los kljuc mora biti odbijen, dobijeno %v", err)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func TestMigrateLocalToMinIOAgainstServer(t *testing.T) {
	endpoint := os.Getenv("MINIO_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("MINIO_TEST_ENDPOINT nije zadat")
	}
	ctx := context.Background()
	m, err := NewMinIO(ctx, MinIOConfig{
		Endpoint: endpoint, AccessKey: envOr("MINIO_TEST_ACCESS_KEY", "minioadmin"),
		SecretKey: envOr("MINIO_TEST_SECRET_KEY", "minioadmin"), Bucket: "files-migrate-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	local, _ := NewLocal(dir)
	// Nov kljuc u svakom pokretanju - server moze da zadrzi objekte od ranije.
	key := fmt.Sprintf("%024x", time.Now().UnixNano())
	_ = local.Put(ctx, key, strings.NewReader("stari sadrzaj"), 13, "")
	_ = os.WriteFile(dir+"/"+key[:2]+"/.upload-123", []byte("nedovrseno"), 0o644)

	if n, err := MigrateLocalToMinIO(ctx, dir, m); err != nil || n != 1 {
		t.Fatalf("prvi prenos: n=%d err=%v", n, err)
	}
	if n, err := MigrateLocalToMinIO(ctx, dir, m); err != nil || n != 0 {
		t.Fatalf("drugi prenos mora biti prazan: n=%d err=%v", n, err)
	}
	rc, err := m.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if string(data) != "stari sadrzaj" {
		t.Fatalf("preneto %q", data)
	}
	if n, err := MigrateLocalToMinIO(ctx, dir+"/ne-postoji", m); err != nil || n != 0 {
		t.Fatalf("nepostojeci folder: n=%d err=%v", n, err)
	}
}
