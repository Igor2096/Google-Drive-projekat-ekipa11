package users

import (
	"context"
	"errors"
	"log"
	"time"
)

// Fallback logika (zahtev 2.6.3) - sta Files radi kada Users ne odgovori.
//
//  1. Provera kvote: koristi se POSLEDNJA POZNATA kvota korisnika, ako nije
//     starija od fallbackTTL. Korisnik moze da nastavi da otprema u granicama
//     te kvote, umesto da dobije gresku. Ako poznate kvote nema (ili je
//     prestara) - poziv vraca ErrUnavailable i servis odgovara 503.
//
//  2. Prijava zauzeca: promena se pamti (pending) i salje kada Users ponovo
//     proradi (FlushPending), pa se zauzece ne izgubi i kvota ne moze da se
//     zaobidje otpremanjem dok je Users nedostupan.
//
// Sve je u memoriji jedne instance Files servisa (dovoljno za projekat;
// sa vise instanci ovo bi islo u deljeni keš, npr. Redis).

type cachedQuota struct {
	quota Quota
	at    time.Time
}

func (c *Client) rememberQuota(userID string, q Quota) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastQuota[userID] = cachedQuota{quota: q, at: c.now()}
}

// withPending - sveza kvota od Users-a jos ne zna za promene koje cekaju
// slanje, pa se one dodaju da odluka o otpremanju bude tacna.
func (c *Client) withPending(userID string, q Quota) Quota {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.pending[userID]; d != 0 {
		q.UsedStorage += d
		q.AvailableStorage -= d
	}
	return q
}

func (c *Client) fallbackQuota(userID string) (Quota, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cached, ok := c.lastQuota[userID]
	if !ok || c.now().Sub(cached.at) > c.fallbackTTL {
		return Quota{}, false
	}
	q := cached.quota
	if d := c.pending[userID]; d != 0 {
		q.UsedStorage += d
		q.AvailableStorage -= d
	}
	q.Stale = true
	return q, true
}

// applyToRemembered - poslednja poznata kvota prati otpremanja, da fallback
// ne bi dozvolio vise nego sto stvarno ima mesta.
func (c *Client) applyToRemembered(userID string, delta int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cached, ok := c.lastQuota[userID]
	if !ok {
		return
	}
	cached.quota.UsedStorage += delta
	cached.quota.AvailableStorage -= delta
	c.lastQuota[userID] = cached
}

func (c *Client) addPending(userID string, delta int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending[userID] += delta
	// Kopija u lastQuota je vec pomerena za delta (applyToRemembered), a
	// withPending/fallbackQuota dodaju pending - zato se ovde vraca nazad,
	// da se ista promena ne racuna dvaput.
	if cached, ok := c.lastQuota[userID]; ok {
		cached.quota.UsedStorage -= delta
		cached.quota.AvailableStorage += delta
		c.lastQuota[userID] = cached
	}
}

// PendingCount - broj korisnika cije promene zauzeca cekaju slanje.
func (c *Client) PendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}

// FlushPending pokusava da posalje sve zapamcene promene zauzeca.
// Dok je breaker otvoren, pozivi se odmah odbijaju, pa ovo ne opterecuje Users.
func (c *Client) FlushPending(ctx context.Context) {
	c.mu.Lock()
	batch := make(map[string]int64, len(c.pending))
	for id, d := range c.pending {
		batch[id] = d
	}
	c.mu.Unlock()

	for id, d := range batch {
		if d == 0 {
			c.removePending(id, 0)
			continue
		}
		err := c.sendStorageDelta(ctx, id, d)
		switch {
		case err == nil:
			c.removePending(id, d)
			c.applyToRemembered(id, d) // sada je i Users zna

			log.Printf("poslata odlozena promena zauzeca korisnika %s (%+d B)", id, d)
		case errors.Is(err, ErrUserNotFound):
			c.removePending(id, d) // korisnik vise ne postoji - nema kome da se javi
		default:
			return // Users i dalje nije dostupan - probace se ponovo kasnije
		}
	}
}

// removePending skida poslatu promenu; ako je u medjuvremenu stigla nova,
// ona ostaje za sledece slanje.
func (c *Client) removePending(userID string, sent int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rest := c.pending[userID] - sent
	if rest == 0 {
		delete(c.pending, userID)
		return
	}
	c.pending[userID] = rest
}

// StartPendingFlusher periodicno salje odlozene promene zauzeca, dok se ctx ne zatvori.
func (c *Client) StartPendingFlusher(ctx context.Context, every time.Duration) {
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if c.PendingCount() > 0 {
					c.FlushPending(ctx)
				}
			}
		}
	}()
}
