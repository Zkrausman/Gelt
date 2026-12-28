package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"
)

const (
	paperOrigin = "https://paper-api.alpaca.markets"
	paperV2     = paperOrigin + "/v2/"
	openOrders  = "orders?status=open"
	maxResponse = 1 << 20
)

var (
	errFetch = errors.New("paper snapshot refused")
	token    = regexp.MustCompile(`^[!-~]{1,256}$`)
)

type credentials struct{ key, secret string }

func fixedTLS() *http.Transport {
	return &http.Transport{
		TLSClientConfig:    &tls.Config{MinVersion: tls.VersionTLS12},
		DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10,
	}
}

// Check the complete target at the final boundary before attaching secrets.
type fence struct {
	next      http.RoundTripper
	authorize func() (credentials, error)
}

func (f fence) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL
	if r.Method != http.MethodGet || r.Body != nil || r.RequestURI != "" ||
		u == nil || u.Scheme != "https" || u.Host != "paper-api.alpaca.markets" ||
		r.Host != u.Host || u.User != nil || u.Fragment != "" || u.RawFragment != "" ||
		u.Opaque != "" || u.RawPath != "" || r.Context().Err() != nil {
		return nil, errFetch
	}
	switch u.String() {
	case paperV2 + "account", paperV2 + "positions", paperV2 + openOrders:
	default:
		return nil, errFetch
	}
	c, err := f.authorize()
	if err != nil || !token.MatchString(c.key) || !token.MatchString(c.secret) {
		return nil, errFetch
	}
	req := r.Clone(r.Context())
	req.Header = make(http.Header)
	req.Header.Set("APCA-API-KEY-ID", c.key)
	req.Header.Set("APCA-API-SECRET-KEY", c.secret)
	resp, err := f.next.RoundTrip(req)
	if err != nil {
		return nil, errFetch
	}
	return resp, nil
}

func (f fence) get(ctx context.Context, resource string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := &http.Client{Transport: f, CheckRedirect: func(*http.Request, []*http.Request) error { return errFetch }}
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, paperV2+resource, nil)
		if err != nil {
			return nil, errFetch
		}
		res, err := client.Do(req) // #nosec G704 -- fixed origin and three exact GET resources checked by fence.
		if err != nil {
			return nil, errFetch
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
		_ = res.Body.Close()
		if err != nil || res.ContentLength > maxResponse || len(raw) > maxResponse || res.Header.Get("Content-Range") != "" ||
			res.Header.Get("Link") != "" || ctx.Err() != nil {
			return nil, errFetch
		}
		switch res.StatusCode {
		case 200:
			return raw, nil
		case 429, 502, 503, 504:
			slog.New(slog.NewJSONHandler(os.Stdout, nil)).Warn("Paper snapshot transient response",
				"status", res.StatusCode, "attempt", attempt+1)
		default:
			return nil, errFetch
		}
		delay := (100 * time.Millisecond << attempt) + rand.N(50*time.Millisecond) // #nosec G404 -- retry jitter only.
		if value := res.Header.Get("Retry-After"); value != "" {
			if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
				delay = max(delay, time.Duration(seconds)*time.Second)
			} else if at, err := http.ParseTime(value); err == nil {
				delay = max(delay, time.Until(at))
			} else {
				return nil, errFetch
			}
		}
		deadline, _ := ctx.Deadline()
		if attempt == 2 || delay >= time.Until(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, errFetch
		case <-time.After(delay):
		}
	}
	return nil, errFetch
}
