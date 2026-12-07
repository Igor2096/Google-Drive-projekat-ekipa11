package storage

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// MigrateLocalToMinIO prenosi sadrzaj datoteka otpremljenih pre uvodjenja
// MinIO-a (dok se sadrzaj cuvao na disku) u object store.
//
// Pokrece se pri startu servisa i idempotentna je: objekat koji vec postoji
// u MinIO-u se preskace, pa ponovno pokretanje ne radi nista.
// Vraca broj prenetih objekata.
func MigrateLocalToMinIO(ctx context.Context, localPath string, dst *MinIO) (int, error) {
	if _, err := os.Stat(localPath); err != nil {
		return 0, nil // nema starog skladista - nema sta da se prenese
	}
	moved := 0
	err := filepath.WalkDir(localPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		// Preskacu se folderi i privremeni fajlovi (.upload-*) nedovrsenih upisa.
		if d.IsDir() || strings.HasPrefix(name, ".") || ValidateKey(name) != nil {
			return nil
		}
		exists, err := dst.Exists(ctx, name)
		if err != nil || exists {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if err := dst.Put(ctx, name, f, info.Size(), "application/octet-stream"); err != nil {
			return err
		}
		moved++
		return nil
	})
	return moved, err
}
