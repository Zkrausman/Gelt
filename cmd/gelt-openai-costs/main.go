//go:build gelt_openai_costs

// Command gelt-openai-costs reads a provider report. It grants no authority.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gelt/internal/buildinfo"
)

const (
	endpoint       = "https://api.openai.com/v1/organization/costs"
	pageLimit      = 31
	maxPages       = 32
	maxPageBytes   = 1 << 20
	maxTotalBytes  = 4 << 20
	maxKey         = 512
	requestTimeout = 10 * time.Second
	totalTimeout   = 30 * time.Second
)

type receipt struct {
	Start      int64       `json:"start_time"`
	End        int64       `json:"end_time"`
	Received   []time.Time `json:"page_received_utc"`
	Pages      int         `json:"page_count"`
	Buckets    int         `json:"bucket_count"`
	Currency   string      `json:"currency"`
	Cost       string      `json:"reported_cost"`
	ReportOnly bool        `json:"provider_reported_only"`
	Unknown    bool        `json:"coverage_unknown"`
	Disabled   bool        `json:"trading_disabled"`
	Unproven   bool        `json:"hardcap_unproven"`
}

func transport() *http.Transport {
	// A new HTTP/1 connection for every page. No proxy, connection reuse,
	// automatic redirects, cookie jar, custom trust roots or retry wrapper.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Transport{Protocols: protocols, DisableKeepAlives: true, DisableCompression: true,
		MaxResponseHeaderBytes: 32 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
}

func readPage(ctx context.Context, rt http.RoundTripper, key string, q url.Values, left int) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false
	}
	req.URL.RawQuery = q.Encode()
	target := req.URL.String()
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := rt.RoundTrip(req)
	if res == nil || res.Body == nil {
		return nil, false
	}
	ok := err == nil && res.StatusCode == http.StatusOK && res.Request == req &&
		req.URL != nil && req.URL.String() == target && req.Host == "api.openai.com" && req.Method == http.MethodGet &&
		len(res.Header.Values("Content-Type")) == 1 && len(res.Header.Values("Content-Encoding")) == 0 &&
		len(res.Header.Values("Content-Range")) == 0
	media, _, parseErr := mime.ParseMediaType(res.Header.Get("Content-Type"))
	limit := int64(min(left, maxPageBytes))
	var data []byte
	if ok && parseErr == nil && media == "application/json" && res.ContentLength <= limit {
		data, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	}
	closeErr := res.Body.Close()
	return data, len(data) > 0 && int64(len(data)) <= limit && (res.ContentLength < 0 || res.ContentLength == int64(len(data))) && err == nil && closeErr == nil && ctx.Err() == nil
}

func fetch(ctx context.Context, rt http.RoundTripper, now func() time.Time, key string) (receipt, bool) {
	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()
	sampled := now().UTC()
	start := time.Date(sampled.Year(), sampled.Month(), 1, 0, 0, 0, 0, time.UTC).Unix()
	end := sampled.Unix()
	if start <= 0 || end <= start {
		return receipt{}, false
	}
	r := receipt{Start: start, End: end, Currency: "usd", ReportOnly: true, Unknown: true, Disabled: true, Unproven: true}
	q := url.Values{"start_time": {strconv.FormatInt(start, 10)}, "end_time": {strconv.FormatInt(end, 10)}, "bucket_width": {"1d"}, "limit": {strconv.Itoa(pageLimit)}}
	seen := map[string]bool{}
	sum := report{start: start, end: end}
	left := maxTotalBytes
	last := sampled
	for r.Pages < maxPages && left > 0 && ctx.Err() == nil {
		data, ok := readPage(ctx, rt, key, q, left)
		if !ok {
			return receipt{}, false
		}
		received := now().UTC()
		if received.Before(last) {
			return receipt{}, false
		}
		last = received
		left -= len(data)
		cursor, ok := sum.page(data)
		if !ok || ctx.Err() != nil {
			return receipt{}, false
		}
		r.Received = append(r.Received, received)
		r.Pages++
		if cursor == "" {
			r.Buckets = sum.buckets
			r.Cost = sum.cost()
			return r, true
		}
		if seen[cursor] || strings.Contains(cursor, key) {
			return receipt{}, false
		}
		seen[cursor] = true
		q.Set("page", cursor)
	}
	return receipt{}, false
}

// Local syntax policy only. A conforming string proves neither identity nor access.
var keySyntax = regexp.MustCompile(`^sk-admin-[A-Za-z0-9_-]{24,503}$`)

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, rt http.RoundTripper, now func() time.Time) int {
	const usage = "usage: gelt-openai-costs --read-mtd (admin key via private stdin only)"
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, _ = fmt.Fprintln(stdout, usage)
		return 0
	}
	if len(args) != 1 || args[0] != "--read-mtd" {
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
	input, err := io.ReadAll(io.LimitReader(stdin, maxKey+2))
	key := strings.TrimSuffix(string(input), "\n")
	clear(input)
	if err != nil || !keySyntax.MatchString(key) {
		_, _ = fmt.Fprintln(stderr, "costs: input refused")
		return 2
	}
	result, ok := fetch(context.Background(), rt, now, key)
	if !ok || json.NewEncoder(stdout).Encode(result) != nil {
		_, _ = fmt.Fprintln(stderr, "costs: report unavailable")
		return 1
	}
	return 0
}

func main() {
	if buildinfo.PrintVersion("gelt-openai-costs") {
		return
	}
	// Only a pipe can supply a key. Do not read a terminal or regular file.
	if len(os.Args) == 2 && os.Args[1] == "--read-mtd" {
		// On Linux these variables can replace Go's system CA paths.
		if os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
			_, _ = fmt.Fprintln(os.Stderr, "costs: trust override refused")
			os.Exit(2)
		}
		st, err := os.Stdin.Stat()
		if err != nil || st.Mode()&os.ModeNamedPipe == 0 {
			_, _ = fmt.Fprintln(os.Stderr, "costs: private stdin pipe required")
			os.Exit(2)
		}
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, transport(), time.Now))
}
