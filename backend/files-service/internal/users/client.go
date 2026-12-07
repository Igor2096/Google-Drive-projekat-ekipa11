// Package users - HTTP klijent ka Users servisu.
//
// Ovo je jedini nacin na koji Files servis sme da sazna nesto o korisniku:
// baza korisnika pripada Users servisu i ne dira se direktno (zahtev 2.5).
//
// Otpornost na parcijalne otkaze (zahtev 2.6) - sve je u ovom paketu:
//
//	2.6.1 konfiguracija HTTP klijenta -> newHTTPClient (transport.go)
//	2.6.2 timeout na nivou zahteva    -> context.WithTimeout u do()
//	2.6.3 fallback logika             -> poslednja poznata kvota + odlozeno slanje zauzeca (fallback.go)
//	2.6.4 circuit breaker             -> gobreaker oko svakog poziva (do())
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
	"log"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/sony/gobreaker/v2"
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

	// Stale - vrednost nije sveza od Users servisa, nego je fallback
	// (poslednja poznata kvota) jer Users trenutno nije dostupan (2.6.3).
	Stale bool `json:"-"`
}

// userIDHeader - isti header koji API gateway postavlja iz JWT-a.
const userIDHeader = "X-User-ID"

// Options - sva podesavanja klijenta; dolaze iz konfiguracije (cmd/main.go).
type Options struct {
	BaseURL string
	CAFile  string // sertifikat Users servisa za HTTPS; prazno = sistemski CA

	ClientTimeout  time.Duration // 2.6.1 - gornja granica za ceo HTTP poziv
	RequestTimeout time.Duration // 2.6.2 - rok za jedan poziv (context)

	BreakerFailures uint32        // 2.6.4 - uzastopne greske posle kojih se breaker otvara
	BreakerOpenFor  time.Duration // 2.6.4 - koliko je otvoren pre probnog (half-open) poziva

	QuotaFallbackTTL time.Duration // 2.6.3 - najveca starost poslednje poznate kvote
}

func (o *Options) setDefaults() {
	if o.ClientTimeout <= 0 {
		o.ClientTimeout = 3 * time.Second
	}
	if o.RequestTimeout <= 0 || o.RequestTimeout > o.ClientTimeout {
		o.RequestTimeout = o.ClientTimeout
	}
	if o.BreakerFailures == 0 {
		o.BreakerFailures = 3
	}
	if o.BreakerOpenFor <= 0 {
		o.BreakerOpenFor = 15 * time.Second
	}
	if o.QuotaFallbackTTL <= 0 {
		o.QuotaFallbackTTL = 5 * time.Minute
	}
}

type Client struct {
	baseURL        string
	http           *http.Client
	requestTimeout time.Duration
	breaker        *gobreaker.CircuitBreaker[[]byte]

	// fallback (2.6.3) - vidi fallback.go
	mu          sync.Mutex
	lastQuota   map[string]cachedQuota
	pending     map[string]int64
	fallbackTTL time.Duration
	now         func() time.Time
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
		breaker:        newBreaker(opts.BreakerFailures, opts.BreakerOpenFor),
		lastQuota:      map[string]cachedQuota{},
		pending:        map[string]int64{},
		fallbackTTL:    opts.QuotaFallbackTTL,
		now:            time.Now,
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

// newBreaker - circuit breaker (2.6.4) oko svih poziva ka Users servisu.
//
//	Closed    - pozivi idu normalno, broje se greske
//	Open      - posle `failures` uzastopnih gresaka: pozivi se ODMAH odbijaju,
//	            bez slanja i bez cekanja na timeout; traje `openFor`
//	Half-open - pusta se jedan probni poziv; uspeh -> Closed, greska -> Open
func newBreaker(failures uint32, openFor time.Duration) *gobreaker.CircuitBreaker[[]byte] {
	return gobreaker.NewCircuitBreaker[[]byte](gobreaker.Settings{
		Name:        "users-service",
		MaxRequests: 1,       // u half-open stanju pusta se jedan probni zahtev
		Timeout:     openFor, // trajanje Open stanja
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures >= failures
		},
		// Poslovni odgovor (404 - korisnik ne postoji) nije kvar Users servisa,
		// kao ni zahtev koji je otkazao sam korisnik.
		IsSuccessful: func(err error) bool {
			return err == nil || errors.Is(err, ErrUserNotFound) || errors.Is(err, context.Canceled)
		},
		OnStateChange: func(name string, from, to gobreaker.State) {
			log.Printf("circuit breaker %q: %s -> %s", name, from, to)
		},
	})
}

// BreakerState - trenutno stanje breaker-a ("closed", "open", "half-open").
func (c *Client) BreakerState() string {
	return c.breaker.State().String()
}

// do salje jedan zahtev ka Users servisu kroz circuit breaker i vraca telo
// uspesnog (2xx) odgovora. 5xx i mrezne greske se racunaju kao kvar Users
// servisa; 404/400 kao poslovni odgovor (ErrUserNotFound).
func (c *Client) do(ctx context.Context, method, path string, body []byte, userID string) ([]byte, error) {
	data, err := c.breaker.Execute(func() ([]byte, error) {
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
	})
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		// Ukljucuje i gobreaker.ErrOpenState: breaker je otvoren, poziv nije ni poslat.
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return data, nil
}

// Quota dohvata kvotu korisnika sinhrono - Files servis ceka odgovor
// pre nego sto dozvoli otpremanje (zahtev 2.5, task T-23).
// Ako Users nije dostupan, vraca se poslednja poznata kvota (fallback, 2.6.3).
func (c *Client) Quota(ctx context.Context, userID string) (Quota, error) {
	q, err := c.fetchQuota(ctx, userID)
	if err == nil {
		c.rememberQuota(userID, q)
		return c.withPending(userID, q), nil
	}
	if errors.Is(err, ErrUnavailable) {
		if cached, ok := c.fallbackQuota(userID); ok {
			log.Printf("Users nije dostupan (%v) - koristi se poslednja poznata kvota korisnika %s", err, userID)
			return cached, nil
		}
	}
	return Quota{}, err
}

func (c *Client) fetchQuota(ctx context.Context, userID string) (Quota, error) {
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
//
// Ako Users nije dostupan, promena se pamti i salje kasnije (fallback, 2.6.3),
// da se zauzece ne izgubi.
func (c *Client) AddUsedStorage(ctx context.Context, userID string, delta int64) error {
	c.applyToRemembered(userID, delta)
	err := c.sendStorageDelta(ctx, userID, delta)
	if errors.Is(err, ErrUnavailable) {
		c.addPending(userID, delta)
	}
	return err
}

func (c *Client) sendStorageDelta(ctx context.Context, userID string, delta int64) error {
	body, err := json.Marshal(map[string]int64{"delta": delta})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	_, err = c.do(ctx, http.MethodPost, "/users/"+url.PathEscape(userID)+"/storage", body, userID)
	return err
}
