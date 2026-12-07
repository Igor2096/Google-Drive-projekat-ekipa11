package service

import (
	"context"
	"errors"
	"io"

	"files-service/internal/model"
	"files-service/internal/storage"
)

// Preuzimanje i pregled datoteke (zahtev 1.9, taskovi T-45, T-46, T-47).

var (
	// ErrContentMissing - metapodaci postoje, ali sadrzaja nema u object store-u.
	ErrContentMissing = errors.New("sadrzaj datoteke nije pronadjen")
	// ErrPreviewNotSupported - pregled u pretrazivacu postoji samo za tekst i slike.
	ErrPreviewNotSupported = errors.New("pregled u pretrazivacu nije podrzan za ovaj tip datoteke")
)

// previewTypes - tipovi koji smeju da se prikazu u pretrazivacu (1.9:
// "dovoljno je omoguciti za tekstualne datoteke i slike").
// HTML/SVG/XML ni ne mogu da se otpreme (bela lista, 2.18), ali i da mogu -
// ne bi bili ovde, jer bi se njihov sadrzaj izvrsio u pretrazivacu (XSS).
var previewTypes = map[string]bool{
	"text/plain": true,
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
	"image/bmp":  true,
}

// IsPreviewable - da li datoteka ovog tipa sme da se prikaze u pretrazivacu.
func IsPreviewable(mimeType string) bool {
	return previewTypes[mimeType]
}

// GetFile vraca metapodatke datoteke, posle provere prava pristupa.
func (s *FileService) GetFile(ctx context.Context, userID, fileID string) (*model.File, error) {
	return s.readableFile(ctx, userID, fileID)
}

// OpenContent otvara sadrzaj datoteke iz object store-a (T-45, T-47).
// Pozivalac mora da zatvori vraceni ReadCloser.
//
// Redosled je bitan: PRVO provera prava (T-46), pa tek onda citanje iz
// MinIO-a - korisnik bez prava ne sme ni da izazove citanje sadrzaja.
func (s *FileService) OpenContent(ctx context.Context, userID, fileID string) (*model.File, io.ReadCloser, error) {
	file, err := s.readableFile(ctx, userID, fileID)
	if err != nil {
		return nil, nil, err
	}
	body, err := s.store.Get(ctx, file.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil, ErrContentMissing
	}
	if err != nil {
		return nil, nil, err
	}
	return file, body, nil
}

// readableFile - provera prava pristupa pre preuzimanja ili pregleda (T-46).
//
// Za sada sadrzaj moze da cita samo vlasnik. Kada se uvede deljenje (1.10),
// ovde se dodaje pitanje Sharing servisu "da li je datoteka (ili neki njen
// nadredjeni folder) podeljena sa ovim korisnikom" - ostatak koda se ne menja,
// jer i preuzimanje i pregled i metapodaci prolaze kroz ovu jednu funkciju.
func (s *FileService) readableFile(ctx context.Context, userID, fileID string) (*model.File, error) {
	return s.ownedFile(ctx, userID, fileID)
}
