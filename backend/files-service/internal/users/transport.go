package users

import (
	"crypto/tls"
	"net"
	"net/http"
	"time"
)

// newHTTPClient - eksplicitno konfigurisan HTTP klijent (zahtev 2.6.1).
//
// Podrazumevani http.Client nema nikakav timeout: ako Users servis "visi",
// Files bi cekao zauvek i trosio konekcije. Zato je svaka faza ogranicena:
//
//	uspostavljanje TCP veze      -> Dialer.Timeout
//	TLS handshake                -> TLSHandshakeTimeout
//	cekanje na zaglavlje odgovora -> ResponseHeaderTimeout
//	ceo poziv                    -> Client.Timeout
//
// a konekcije se ponovo koriste (keep-alive, pool) umesto da se za svaki
// poziv otvara nova - manje kasnjenje i manje opterecenje oba servisa.
func newHTTPClient(timeout time.Duration, tlsCfg *tls.Config) *http.Client {
	transport := &http.Transport{
		// Interni poziv u Docker mrezi - nikad kroz proxy iz okruzenja.
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   2 * time.Second,  // koliko se ceka na TCP vezu
			KeepAlive: 30 * time.Second, // TCP keep-alive na otvorenim vezama
		}).DialContext,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,

		// Pool konekcija ka Users servisu.
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		MaxConnsPerHost:     50, // gornja granica - Files ne moze da "zatrpa" Users
		IdleConnTimeout:     90 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		// Users servis ne preusmerava; ako bi se desilo, ne prati se.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
