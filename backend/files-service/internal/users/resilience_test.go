package users

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sony/gobreaker/v2"
)

// Testovi za circuit breaker (2.6.4) i fallback (2.6.3).
// Lazni Users servis (newUsersServer) je u timeout_test.go.

// 2.6.4 - posle 3 uzastopne greske breaker se otvara i pozivi vise ne stizu do Users-a.
func TestBreakerOpensAndStopsCalling(t *testing.T) {
	u := newUsersServer(t)
	u.mode.Store("down")
	c := testClient(t, u.srv.URL, Options{BreakerFailures: 3, BreakerOpenFor: time.Hour})

	for i := 0; i < 3; i++ {
		_, _ = c.Quota(context.Background(), "u1")
	}
	if c.BreakerState() != "open" {
		t.Fatalf("breaker treba da bude otvoren, stanje %s", c.BreakerState())
	}
	before := u.hits.Load()
	_, err := c.Quota(context.Background(), "u1")
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, gobreaker.ErrOpenState) {
		t.Fatalf("ocekivano odbijanje otvorenog breaker-a, dobijeno %v", err)
	}
	if u.hits.Load() != before {
		t.Fatal("dok je breaker otvoren, zahtev ne sme da ode ka Users servisu")
	}
}

// 2.6.4 - posle isteka Open perioda, probni poziv (half-open) zatvara breaker.
func TestBreakerRecoversThroughHalfOpen(t *testing.T) {
	u := newUsersServer(t)
	u.mode.Store("down")
	c := testClient(t, u.srv.URL, Options{BreakerFailures: 2, BreakerOpenFor: 50 * time.Millisecond})
	for i := 0; i < 2; i++ {
		_, _ = c.Quota(context.Background(), "u1")
	}
	u.mode.Store("ok")
	time.Sleep(80 * time.Millisecond)
	if c.BreakerState() != "half-open" {
		t.Fatalf("ocekivano half-open, stanje %s", c.BreakerState())
	}
	if _, err := c.Quota(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	if c.BreakerState() != "closed" {
		t.Fatalf("uspesan probni poziv treba da zatvori breaker, stanje %s", c.BreakerState())
	}
}

// 404 je poslovni odgovor, ne kvar - ne sme da otvori breaker.
func TestNotFoundDoesNotTripBreaker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := testClient(t, srv.URL, Options{BreakerFailures: 2})
	for i := 0; i < 5; i++ {
		if _, err := c.Quota(context.Background(), "u1"); !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("ocekivano ErrUserNotFound, dobijeno %v", err)
		}
	}
	if c.BreakerState() != "closed" {
		t.Fatalf("breaker ne sme da se otvori zbog 404, stanje %s", c.BreakerState())
	}
}

// 2.6.3 - Users pada: koristi se poslednja poznata kvota.
func TestFallbackToLastKnownQuota(t *testing.T) {
	u := newUsersServer(t)
	c := testClient(t, u.srv.URL, Options{})

	if _, err := c.Quota(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	u.mode.Store("down")
	q, err := c.Quota(context.Background(), "u1")
	if err != nil {
		t.Fatalf("fallback treba da vrati poslednju kvotu, dobijeno %v", err)
	}
	if !q.Stale || q.AvailableStorage != 600 {
		t.Fatalf("ocekivana zapamcena kvota (stale), dobijeno %+v", q)
	}
	// Korisnik bez zapamcene kvote nema fallback.
	if _, err := c.Quota(context.Background(), "u2"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("bez zapamcene kvote ocekivano ErrUnavailable, dobijeno %v", err)
	}
}

// 2.6.3 - prestara zapamcena kvota se ne koristi.
func TestFallbackQuotaExpires(t *testing.T) {
	u := newUsersServer(t)
	c := testClient(t, u.srv.URL, Options{QuotaFallbackTTL: time.Minute})
	now := time.Now()
	c.now = func() time.Time { return now }
	_, _ = c.Quota(context.Background(), "u1")

	u.mode.Store("down")
	c.now = func() time.Time { return now.Add(2 * time.Minute) }
	if _, err := c.Quota(context.Background(), "u1"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("prestara kvota ne sme da se koristi, dobijeno %v", err)
	}
}

// 2.6.3 - dok Users ne radi, otpremanja se pamte: zapamcena kvota se smanjuje,
// a promene se salju kada Users proradi.
func TestPendingStorageIsSentAfterRecovery(t *testing.T) {
	u := newUsersServer(t)
	c := testClient(t, u.srv.URL, Options{BreakerFailures: 100})
	_, _ = c.Quota(context.Background(), "u1") // zapamceno: slobodno 600

	u.mode.Store("down")
	if err := c.AddUsedStorage(context.Background(), "u1", 250); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ocekivano ErrUnavailable, dobijeno %v", err)
	}
	q, err := c.Quota(context.Background(), "u1")
	if err != nil || q.AvailableStorage != 350 {
		t.Fatalf("fallback kvota mora da uracuna odlozeno otpremanje: %+v %v", q, err)
	}
	if c.PendingCount() != 1 {
		t.Fatal("promena treba da ceka slanje")
	}

	u.mode.Store("ok")
	c.FlushPending(context.Background())
	if c.PendingCount() != 0 || u.delta.Load() != 250 {
		t.Fatalf("odlozena promena nije poslata: pending=%d primljeno=%d", c.PendingCount(), u.delta.Load())
	}
}
