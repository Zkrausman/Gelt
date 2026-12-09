package macro

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"gelt/pkg/data"
)

type macroRoundTripperFunc func(*http.Request) (*http.Response, error)

func (f macroRoundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type macroCloseErrorBody struct {
	io.Reader
	err error
}

func (b *macroCloseErrorBody) Close() error { return b.err }

func closeErrorHTTPClient(response string, closeErr error) *http.Client {
	return &http.Client{Transport: macroRoundTripperFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       &macroCloseErrorBody{Reader: strings.NewReader(response), err: closeErr},
			Request:    req,
		}, nil
	})}
}

func TestAsyncFREDNoBlocking(t *testing.T) {
	client := NewClient("") // Empty API key forces offline fallback path

	start := time.Now()
	ch := client.FetchSeriesAsync("EFFR")
	elapsed := time.Since(start)

	// FetchSeriesAsync must return immediately without waiting for network/goroutine
	if elapsed > 10*time.Millisecond {
		t.Errorf("FetchSeriesAsync took %v, expected non-blocking < 10ms return", elapsed)
	}

	select {
	case data := <-ch:
		if data == nil {
			t.Fatalf("expected non-nil macro data from channel")
		}
		if data.SeriesID != "EFFR" {
			t.Errorf("expected series ID EFFR, got %s", data.SeriesID)
		}
		if data.Value <= 0 {
			t.Errorf("expected positive EFFR value, got %.2f", data.Value)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for async FRED channel response")
	}
}

func TestCachedMacroData(t *testing.T) {
	client := NewClient("mock-api-key")

	sample := &MacroData{
		SeriesID:  "FEDFUNDS",
		Value:     5.25,
		Date:      "2026-07-01",
		Timestamp: time.Now(),
	}

	client.mu.Lock()
	client.cache["FEDFUNDS"] = sample
	client.mu.Unlock()

	cached := client.GetCached("FEDFUNDS")
	if cached == nil || cached.Value != 5.25 {
		t.Errorf("expected cached value 5.25, got %v", cached)
	}

	// Async call should return cached data instantly
	ch := client.FetchSeriesAsync("FEDFUNDS")
	select {
	case data := <-ch:
		if data.Value != 5.25 {
			t.Errorf("expected cached value 5.25 from async fetch, got %.2f", data.Value)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for cached async channel response")
	}
}

func TestFetchSeriesCloseErrorIsReturnedAndNotCached(t *testing.T) {
	closeErr := errors.New("synthetic response close failure")
	client := NewClient("test-key")
	client.httpClient = closeErrorHTTPClient(`{"observations":[{"date":"2026-07-01","value":"5.25"}]}`, closeErr)

	got, err := client.FetchSeries("EFFR")
	if got != nil || !errors.Is(err, closeErr) {
		t.Fatalf("FetchSeries = (%v, %v), want nil result and wrapped close error", got, err)
	}
	if cached := client.GetCached("EFFR"); cached != nil {
		t.Fatalf("cached data after response close failure: %#v", cached)
	}
}

func TestFredProviderCloseErrorIsReturned(t *testing.T) {
	closeErr := errors.New("synthetic provider response close failure")
	provider := NewFredProvider("test-key")
	provider.client.httpClient = closeErrorHTTPClient(`{"observations":[{"date":"2026-07-01","value":"5.25"}]}`, closeErr)
	start := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)

	points, err := provider.Fetch(context.Background(), data.FeatureRequest{
		FeatureKey: "Macro.FRED.DFF",
		Start:      start,
		End:        start,
	})
	if points != nil || !errors.Is(err, closeErr) {
		t.Fatalf("Fetch = (%v, %v), want nil points and wrapped close error", points, err)
	}
}
