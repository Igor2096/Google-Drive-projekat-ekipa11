package handler

import (
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"

	"files-service/internal/middleware"
	"files-service/internal/service"
)

// GET /files/{id} - metapodaci datoteke (1.9: "pregleda ... metapodatke").
func (h *FileHandler) metadata(w http.ResponseWriter, r *http.Request) {
	file, err := h.svc.GetFile(r.Context(), middleware.UserID(r), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

// GET /files/{id}/content            - preuzimanje (Content-Disposition: attachment)
// GET /files/{id}/content?mode=preview - pregled u pretrazivacu (inline),
//
//	samo za tekst i slike
//
// Sadrzaj se cita iz MinIO-a i salje "u toku" (stream), bez ucitavanja cele
// datoteke u memoriju.
func (h *FileHandler) content(w http.ResponseWriter, r *http.Request) {
	preview := r.URL.Query().Get("mode") == "preview"

	file, body, err := h.svc.OpenContent(r.Context(), middleware.UserID(r), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer body.Close()

	if preview && !service.IsPreviewable(file.MimeType) {
		writeServiceError(w, service.ErrPreviewNotSupported)
		return
	}

	contentType := file.MimeType
	if contentType == "text/plain" {
		contentType = "text/plain; charset=utf-8"
	}
	disposition := "attachment"
	if preview {
		disposition = "inline"
	}

	hdr := w.Header()
	hdr.Set("Content-Type", contentType)
	// FormatMediaType ispravno kodira i nazive sa nasim slovima (filename*=utf-8''...)
	// i navodnicima, pa naziv datoteke ne moze da "razbije" zaglavlje.
	hdr.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": file.Name}))
	hdr.Set("Content-Length", strconv.FormatInt(file.Size, 10))
	// Bezbednosna zaglavlja: pretrazivac ne sme da "pogadja" tip (nosniff), a
	// sadrzaj otvoren direktno ne sme da izvrsava skripte (CSP sandbox).
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
	hdr.Set("Cache-Control", "private, no-store")
	if file.Checksum != "" {
		hdr.Set("ETag", `"`+file.Checksum+`"`)
	}
	w.WriteHeader(http.StatusOK)

	if _, err := io.Copy(w, body); err != nil {
		// Zaglavlje je vec poslato - ostaje samo da se zabelezi prekid.
		log.Printf("preuzimanje datoteke %s prekinuto: %v", file.ID.Hex(), err)
	}
}
