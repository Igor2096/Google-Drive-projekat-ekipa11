package users

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Testovi za konfigurisan HTTP klijent (2.6.1) i timeout po zahtevu (2.6.2),
// i lazni Users servis koji koriste i testovi breaker-a i fallback-a.

// usersServer - lazni Users servis kome se moze menjati ponasanje.
type usersServer struct {
	srv   *httptest.Server
	hits  atomic.Int32
	mode  atomic.Value // "ok", "down" (500), "slow"
	delta atomic.Int64 // zbir primljenih promena zauzeca
}

func newUsersServer(t *testing.T) *usersServer {
	u := &usersServer{}
	u.mode.Store("ok")
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.hits.Add(1)
		switch u.mode.Load().(string) {
		case "down":
			w.WriteHeader(http.StatusInternalServerError)
			return
		case "slow":
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		if r.Method == http.MethodPost {
			var body struct{ Delta int64 }
			_ = jsonDecode(r, &body)
			u.delta.Add(body.Delta)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"storage_quota":1000,"used_storage":400,"available_storage":600}`))
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func testClient(t *testing.T, url string, opts Options) *Client {
	t.Helper()
	opts.BaseURL = url
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// 2.6.1 - klijent ima podesen transport sa timeout-ima i pool-om konekcija.
func TestHTTPClientIsConfigured(t *testing.T) {
	c := testClient(t, "http://x", Options{ClientTimeout: 3 * time.Second})
	tr, ok := c.http.Transport.(*http.Transport)
	if !ok {
		t.Fatal("ocekivan *http.Transport")
	}
	if c.http.Timeout != 3*time.Second || tr.TLSHandshakeTimeout == 0 || tr.ResponseHeaderTimeout == 0 ||
		tr.MaxIdleConnsPerHost == 0 || tr.IdleConnTimeout == 0 || tr.MaxConnsPerHost == 0 {
		t.Fatalf("klijent nije konfigurisan: timeout=%s transport=%+v", c.http.Timeout, tr)
	}
}

// 2.6.2 - spor Users servis: poziv se prekida posle RequestTimeout,
// iako je ukupni timeout klijenta duzi.
func TestRequestTimeoutCutsSlowCall(t *testing.T) {
	u := newUsersServer(t)
	u.mode.Store("slow")
	c := testClient(t, u.srv.URL, Options{ClientTimeout: 5 * time.Second, RequestTimeout: 100 * time.Millisecond})

	start := time.Now()
	_, err := c.Quota(context.Background(), "u1")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ocekivano ErrUnavailable, dobijeno %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("greska treba da potice od isteka roka, dobijeno %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("poziv je trajao %s - timeout po zahtevu ne radi", d)
	}
}

func jsonDecode(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}
