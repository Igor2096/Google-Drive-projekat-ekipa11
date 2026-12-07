// Package users - HTTP klijent ka Users servisu.
//
// Ovo je jedini nacin na koji Files servis sme da sazna nesto o korisniku:
// baza korisnika pripada Users servisu i ne dira se direktno (zahtev 2.5).
//
// Otpornost na parcijalne otkaze (zahtev 2.6) - sve je u ovom paketu:
//
//	2.6.1 konfiguracija HTTP klijenta -> newHTTPClient (transport.go)
//	2.6.2 timeout na nivou zahteva    -> context.WithTimeout u do()
package users

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// Options - sva podesavanja klijenta; dolaze iz konfiguracije (cmd/main.go).
type Options struct {
	BaseURL string
	CAFile  string // sertifikat Users servisa za HTTPS; prazno = sistemski CA

	ClientTimeout  time.Duration // 2.6.1 - gornja granica za ceo HTTP poziv
	RequestTimeout time.Duration // 2.6.2 - rok za jedan poziv (context)
}

func (o *Options) setDefaults() {
	if o.ClientTimeout <= 0 {
		o.ClientTimeout = 3 * time.Second
	}
	if o.RequestTimeout <= 0 || o.RequestTimeout > o.ClientTimeout {
		o.RequestTimeout = o.ClientTimeout
	}
}

type Client struct {
	baseURL        string
	http           *http.Client
	requestTimeout time.Duration
}

// New pravi klijenta sa svim mehanizmima otpornosti.
func New(opts Options) (*Client, error) {
	opts.setDefaults()

	var tlsCfg *tls.Config
	if opts.CAFile != "" {
		pemData, err := os.ReadFile(opts.CAFile)
		if err != nil {
			return nil, fmt.Errorf("citanje Users CA sertifikata: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, errors.New("Users CA sertifikat nije validan PEM")
		}
		// Veruje se samo sertifikatu Users servisa; nema InsecureSkipVerify.
		tlsCfg = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}

	return &Client{
		baseURL:        opts.BaseURL,
		http:           newHTTPClient(opts.ClientTimeout, tlsCfg),
		requestTimeout: opts.RequestTimeout,
	}, nil
}

// NewClient - klijent bez internog CA (obican HTTP ili sistemski CA).
func NewClient(baseURL string, timeout time.Duration) *Client {
	c, _ := New(Options{BaseURL: baseURL, ClientTimeout: timeout})
	return c
}

// NewTLSClient pravi HTTPS klijent koji veruje samo sertifikatu Users servisa
// prosledjenom kroz Docker volume. Ne koristi InsecureSkipVerify.
func NewTLSClient(baseURL string, timeout time.Duration, caFile string) (*Client, error) {
	return New(Options{BaseURL: baseURL, ClientTimeout: timeout, CAFile: caFile})
}

// do salje jedan zahtev ka Users servisu i vraca telo uspesnog (2xx) odgovora.
// 5xx i mrezne greske znace da Users nije dostupan; 404/400 su poslovni
// odgovor (ErrUserNotFound).
func (c *Client) do(ctx context.Context, method, path string, body []byte, userID string) ([]byte, error) {
	data, err := func() ([]byte, error) {
		// 2.6.2: svaki poziv ima svoj rok. Ako istekne, poziv se prekida
		// (i racuna kao greska), cak i ako HTTP klijent ima duzi timeout.
		reqCtx, cancel := context.WithTimeout(ctx, c.requestTimeout)
		defer cancel()

		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, c.baseURL+path, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		// Users servis dozvoljava pristup kvoti samo vlasniku (ili adminu), pa
		// Files servis salje ID korisnika u cije ime pita.
		req.Header.Set(userIDHeader, userID)

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		// Odgovor je mali (JSON); ogranicenje stiti od pogresnog/zlonamernog odgovora.
		data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if err != nil {
			return nil, err
		}
		switch {
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
			return nil, ErrUserNotFound
		case resp.StatusCode < 200 || resp.StatusCode >= 300:
			return nil, fmt.Errorf("status %d", resp.StatusCode)
		}
		return data, nil
	}()
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return data, nil
}

// Quota dohvata kvotu korisnika sinhrono - Files servis ceka odgovor
// pre nego sto dozvoli otpremanje (zahtev 2.5, task T-23).
func (c *Client) Quota(ctx context.Context, userID string) (Quota, error) {
	var q Quota
	data, err := c.do(ctx, http.MethodGet, "/users/"+url.PathEscape(userID)+"/quota", nil, userID)
	if err != nil {
		return q, err
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return Quota{}, fmt.Errorf("%w: neocekivan odgovor: %v", ErrUnavailable, err)
	}
	return q, nil
}

// AddUsedStorage javlja Users servisu da se zauzece korisnika promenilo
// za delta bajtova (zahtev 1.8, task T-25). Delta moze biti i negativna.
//
// Ugovor na strani Users servisa:
//
//	POST /users/{id}/storage
//	{"delta": 1234}
//	-> 2xx ako je zauzece azurirano
func (c *Client) AddUsedStorage(ctx context.Context, userID string, delta int64) error {
	body, err := json.Marshal(map[string]int64{"delta": delta})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	_, err = c.do(ctx, http.MethodPost, "/users/"+url.PathEscape(userID)+"/storage", body, userID)
	return err
}
