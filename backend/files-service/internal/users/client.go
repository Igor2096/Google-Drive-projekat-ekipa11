// Package users - HTTP klijent ka Users servisu.
//
// Ovo je jedini nacin na koji Files servis sme da sazna nesto o korisniku:
// baza korisnika pripada Users servisu i ne dira se direktno (zahtev 2.5).
package users

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"
)

var (
	// ErrUserNotFound - Users servis ne zna za tog korisnika.
	ErrUserNotFound = errors.New("korisnik ne postoji")
	// ErrUnavailable - Users servis ne odgovara ili je vratio gresku.
	ErrUnavailable = errors.New("users servis nije dostupan")
)

// Quota je odgovor endpointa GET /users/{id}/quota.
// Nazivi polja prate JSON koji vraca Users servis.
type Quota struct {
	StorageQuota     int64 `json:"storage_quota"`     // ukupno dodeljeno, u bajtovima
	UsedStorage      int64 `json:"used_storage"`      // trenutno zauzeto
	AvailableStorage int64 `json:"available_storage"` // koliko jos staje
}

// userIDHeader - isti header koji API gateway postavlja iz JWT-a.
const userIDHeader = "X-User-ID"

type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		http:    &http.Client{Timeout: timeout},
	}
}

// NewTLSClient pravi HTTPS klijent koji veruje samo sertifikatu Users servisa
// prosleđenom kroz Docker volume. Ne koristi InsecureSkipVerify.
func NewTLSClient(baseURL string, timeout time.Duration, caFile string) (*Client, error) {
	pemData, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("citanje Users CA sertifikata: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemData) {
		return nil, errors.New("Users CA sertifikat nije validan PEM")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	return &Client{
		baseURL: baseURL,
		http:    &http.Client{Timeout: timeout, Transport: transport},
	}, nil
}

// Quota dohvata kvotu korisnika sinhrono - Files servis ceka odgovor
// pre nego sto dozvoli otpremanje (zahtev 2.5, task T-23).
func (c *Client) Quota(ctx context.Context, userID string) (Quota, error) {
	var q Quota

	endpoint := fmt.Sprintf("%s/users/%s/quota", c.baseURL, url.PathEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return q, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	// Users servis dozvoljava citanje kvote samo vlasniku (ili adminu), pa
	// Files servis salje ID korisnika u cije ime pita.
	req.Header.Set(userIDHeader, userID)

	resp, err := c.http.Do(req)
	if err != nil {
		return q, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(resp.Body).Decode(&q); err != nil {
			return Quota{}, fmt.Errorf("%w: neocekivan odgovor: %v", ErrUnavailable, err)
		}
		return q, nil
	case http.StatusNotFound, http.StatusBadRequest:
		return q, ErrUserNotFound
	default:
		return q, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
}

// AddUsedStorage javlja Users servisu da se zauzece korisnika promenilo
// za delta bajtova (zahtev 1.8, task T-25).
//
// Delta moze biti i negativna - kada nova verzija bude manja od stare,
// a kasnije i kod brisanja datoteke (1.13).
//
// Ocekivani ugovor na strani Users servisa:
//
//	POST /users/{id}/storage
//	{"delta": 1234}
//	-> 2xx ako je zauzece azurirano
func (c *Client) AddUsedStorage(ctx context.Context, userID string, delta int64) error {
	body, err := json.Marshal(map[string]int64{"delta": delta})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	endpoint := fmt.Sprintf("%s/users/%s/storage", c.baseURL, url.PathEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(userIDHeader, userID)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusNotFound:
		return ErrUserNotFound
	default:
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
}
