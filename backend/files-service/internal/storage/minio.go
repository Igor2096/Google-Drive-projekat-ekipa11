package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// MinIOConfig - podesavanja za vezu sa MinIO object store-om (zahtev 2.7).
// Sve dolazi iz environment promenljivih (2.4), nista nije zakucano u kod.
type MinIOConfig struct {
	Endpoint  string // npr. minio:9000 (ime kontejnera u Docker mrezi)
	AccessKey string
	SecretKey string
	Bucket    string // "kanta" u kojoj stoje svi objekti (sadrzaji datoteka)
	UseSSL    bool
}

// MinIO cuva sadrzaj datoteka kao objekte u jednom bucket-u.
// Kljuc objekta je StorageKey iz metapodataka datoteke (hex ObjectID).
//
// Za razliku od diska, object store radi preko HTTP API-ja (S3 protokol):
// PUT objekta je atomican - objekat postaje vidljiv tek kada je ceo upisan,
// pa ne treba privremeni fajl kao kod Local implementacije.
type MinIO struct {
	client *minio.Client
	bucket string
}

// NewMinIO pravi klijenta i proverava da bucket postoji (ako ne postoji, pravi ga).
// MinIO kontejneru treba par sekundi da se podigne, pa se pokusava vise puta.
func NewMinIO(ctx context.Context, cfg MinIOConfig) (*MinIO, error) {
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("minio klijent: %w", err)
	}
	m := &MinIO{client: client, bucket: cfg.Bucket}

	var lastErr error
	for attempt := 1; attempt <= 20; attempt++ {
		if lastErr = m.ensureBucket(ctx); lastErr == nil {
			return m, nil
		}
		log.Printf("MinIO jos nije spreman (pokusaj %d/20): %v", attempt, lastErr)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, fmt.Errorf("MinIO nije dostupan: %w", lastErr)
}

func (m *MinIO) ensureBucket(ctx context.Context) error {
	exists, err := m.client.BucketExists(ctx, m.bucket)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return m.client.MakeBucket(ctx, m.bucket, minio.MakeBucketOptions{})
}

func (m *MinIO) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	info, err := m.client.PutObject(ctx, m.bucket, key, r, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return fmt.Errorf("upis objekta u MinIO: %w", err)
	}
	if size >= 0 && info.Size != size {
		// Ne bi trebalo da se desi (MinIO odbija nepotpun upload), ali ako se
		// desi - objekat se brise da ne ostane nepotpun sadrzaj.
		_ = m.client.RemoveObject(context.WithoutCancel(ctx), m.bucket, key, minio.RemoveObjectOptions{})
		return fmt.Errorf("ocekivano %d bajtova, upisano %d", size, info.Size)
	}
	return nil
}

// Get vraca sadrzaj objekta. GetObject u minio-go je "lenj" - greska (npr.
// objekat ne postoji) se vidi tek pri prvom citanju, zato se prvo radi Stat.
func (m *MinIO) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	obj, err := m.client.GetObject(ctx, m.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, mapMinIOErr(err)
	}
	if _, err := obj.Stat(); err != nil {
		_ = obj.Close()
		return nil, mapMinIOErr(err)
	}
	return obj, nil
}

// Delete brise objekat. MinIO ne vraca gresku za nepostojeci objekat,
// sto odgovara ugovoru interfejsa Storage.
func (m *MinIO) Delete(ctx context.Context, key string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	return m.client.RemoveObject(ctx, m.bucket, key, minio.RemoveObjectOptions{})
}

// Exists - koristi se pri prenosu starog sadrzaja sa diska u MinIO.
func (m *MinIO) Exists(ctx context.Context, key string) (bool, error) {
	_, err := m.client.StatObject(ctx, m.bucket, key, minio.StatObjectOptions{})
	if err == nil {
		return true, nil
	}
	if errors.Is(mapMinIOErr(err), ErrNotFound) {
		return false, nil
	}
	return false, err
}

func mapMinIOErr(err error) error {
	if minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return ErrNotFound
	}
	return err
}
