package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Webhook struct {
	URL     string
	Discord bool
	// Idempotent requires a generic receiver that deduplicates Idempotency-Key.
	Idempotent bool
}

func (h Webhook) valid() bool {
	if h.URL == "" {
		return !h.Discord && !h.Idempotent
	}
	u, err := url.Parse(h.URL)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && (!h.Discord || !h.Idempotent)
}

var webhookClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (h Webhook) send(client *http.Client, data []byte) {
	if h.Discord {
		content := string(data)
		if runes := []rune(content); len(runes) > 950 {
			content = string(runes[:950]) + "…"
		}
		data, _ = json.Marshal(map[string]any{"content": content, "allowed_mentions": map[string]any{"parse": []string{}}})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var key [16]byte
	if h.Idempotent {
		_, _ = rand.Read(key[:])
	}
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(data))
		if err != nil {
			routerLog.Error("webhook failure", "class", "request")
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if h.Idempotent {
			req.Header.Set("Idempotency-Key", hex.EncodeToString(key[:]))
		}
		resp, err := client.Do(req)
		status := 0
		class := "transport"
		retryAfter := ""
		if err == nil {
			status = resp.StatusCode
			retryAfter = resp.Header.Get("Retry-After")
			_ = resp.Body.Close()
			if status >= 200 && status < 300 {
				return
			}
			class = "http"
		}
		routerLog.Warn("webhook failure", "class", class, "status", status, "attempt", attempt+1)
		// A 429 explicitly refuses the request. Other transient failures may
		// follow acceptance, so replay only under a receiver deduplication contract.
		transient := status == 0 || status == 408 || status >= 500
		if status != 429 && (!h.Idempotent || !transient) {
			return
		}
		delay := backoff(attempt, retryAfter, time.Now())
		deadline, _ := ctx.Deadline()
		if attempt == 2 || delay >= time.Until(deadline) {
			routerLog.Error("webhook failure", "class", "exhausted")
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func backoff(attempt int, header string, now time.Time) time.Duration {
	base := 250 * time.Millisecond << attempt
	jitter, err := rand.Int(rand.Reader, big.NewInt(int64(base)))
	if err == nil {
		base += time.Duration(jitter.Int64())
	}
	header = strings.TrimSpace(header)
	if seconds, err := strconv.ParseUint(header, 10, 64); err == nil {
		return max(base, time.Duration(min(seconds, 31))*time.Second)
	}
	if date, err := http.ParseTime(header); err == nil {
		return max(base, date.Sub(now))
	}
	if header != "" {
		return 31 * time.Second
	} // malformed or overflowing delay
	return base
}
