// Package users - HTTP klijent ka Users servisu.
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
	ErrUserNotFound = errors.New("korisnik ne postoji")
	ErrUnavailable  = errors.New("users servis nije dostupan")
)

type Quota struct {
	StorageQuota     int64 `json:"storage_quota"`
	UsedStorage      int64 `json:"used_storage"`
	AvailableStorage int64 `json:"available_storage"`
}

const userIDHeader = "X-User-ID"

type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string, timeout time.Duration, caFile string) (*Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()

	if len(baseURL) >= 6 && baseURL[:6] == "https:" {
		caCert, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("ne mogu da procitam CA sertifikat: %w", err)
		}

		rootCAs, err := x509.SystemCertPool()
		if err != nil || rootCAs == nil {
			rootCAs = x509.NewCertPool()
		}

		if ok := rootCAs.AppendCertsFromPEM(caCert); !ok {
			return nil, errors.New("CA fajl ne sadrzi ispravan sertifikat")
		}

		transport.TLSClientConfig = &tls.Config{
			RootCAs:    rootCAs,
			MinVersion: tls.VersionTLS12,
		}
	}

	return &Client{
		baseURL: baseURL,
		http: &http.Client{
			Timeout:   timeout,
			Transport: transport,
		},
	}, nil
}

func (c *Client) Quota(ctx context.Context, userID string) (Quota, error) {
	var q Quota

	endpoint := fmt.Sprintf("%s/users/%s/quota", c.baseURL, url.PathEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return q, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	req.Header.Set("Accept", "application/json")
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
