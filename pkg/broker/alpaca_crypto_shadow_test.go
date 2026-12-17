package broker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func testShadowGuard() CryptoShadowGuard {
	return CryptoShadowGuard{Check: func() error { return nil }, Accept: func(a PaperAccountSnapshot) bool {
		return a.ID == "11111111-2222-4333-8444-555555555555" && !a.TradingBlocked && !a.AccountBlocked && a.Equity == "100"
	}}
}

func TestCryptoShadowFlatPaperReads(t *testing.T) {
	const account = `{"id":"11111111-2222-4333-8444-555555555555","status":"ACTIVE","currency":"USD","cash":"100","equity":"100","buying_power":"100","account_blocked":false,"trading_blocked":false}`
	if _, err := decodePaperAccount([]byte(account)); err == nil {
		t.Fatal("options account validation must still require an approval level")
	}
	for _, tc := range []struct {
		name, account, orders, positions string
		wantReads                        int
		ok                               bool
	}{
		{"flat", account, "[]", "[ ]", 3, true},
		{"unknown account", "{}", "[]", "[]", 1, false},
		{"orders", account, "[{}]", "[]", 2, false},
		{"missing orders", account, "null", "[]", 2, false},
		{"malformed orders", account, "[] []", "[]", 2, false},
		{"positions", account, "[]", `[{"qty":"0.02"}]`, 3, false},
		{"missing positions", account, "[]", "null", 3, false},
		{"redirect", account, "redirect", "[]", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, err := NewPaperAccountReader(examplePaperOrigin + "/v2/")
			if err != nil {
				t.Fatal(err)
			}
			paths := []string{"/v2/account", "/v2/orders?status=open&limit=1", "/v2/positions"}
			bodies := []string{tc.account, tc.orders, tc.positions}
			n := 0
			reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
				if n >= len(paths) || req.URL.String() != examplePaperOrigin+paths[n] ||
					req.Method != http.MethodGet || req.Body != nil || req.Header.Get("APCA-API-KEY-ID") != syntheticPaperKey ||
					req.Header.Get("APCA-API-SECRET-KEY") != syntheticPaperSecret {
					t.Fatal("unexpected paper request")
				}
				body := bodies[n]
				n++
				resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
				resp.Header.Set("Content-Type", "application/json")
				if body == "redirect" {
					resp.StatusCode = 302
					resp.Header.Set("Location", "https://example.invalid/unapproved")
				}
				return resp, nil
			})
			got, err := reader.ReadFlatCryptoAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret, testShadowGuard())
			if n != tc.wantReads || (err == nil) != tc.ok || (err != nil && got != (PaperAccountSnapshot{})) || (tc.ok && got.Equity != "100") {
				t.Fatalf("reads %d, ok %t", n, err == nil)
			}
			reader.baseURL = "https://api.alpaca.markets"
			if _, err := reader.ReadFlatCryptoAccount(t.Context(), syntheticPaperKey, syntheticPaperSecret, testShadowGuard()); !errors.Is(err, ErrPaperAccountConfig) || n != tc.wantReads {
				t.Fatal("invalid origin must refuse before transport")
			}
		})
	}
}

func TestCryptoShadowContradictionBeforeLaterFailure(t *testing.T) {
	r, err := NewPaperAccountReader(examplePaperOrigin)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	r.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			return nil, errors.New("synthetic outage")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(examplePaperAccount))}, nil
	})
	if _, err = r.ReadFlatCryptoAccount(t.Context(), syntheticPaperKey, syntheticPaperSecret, testShadowGuard()); !errors.Is(err, ErrPaperAccountNotFlat) || calls != 1 {
		t.Fatalf("blocked account hidden by later error: %v after %d calls", err, calls)
	}
}

func TestCryptoShadowApprovalEndsDuringAccountReads(t *testing.T) {
	for _, limit := range []int{0, 1, 2} {
		r, err := NewPaperAccountReader(examplePaperOrigin)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		guard := testShadowGuard()
		guard.Check = func() error {
			if calls >= limit {
				return context.DeadlineExceeded
			}
			return nil
		}
		r.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			body := "[]"
			if calls == 1 {
				body = strings.Replace(strings.Replace(examplePaperAccount, `"trading_blocked":true`, `"trading_blocked":false`, 1), `"101.25"`, `"100"`, 1)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		if _, err = r.ReadFlatCryptoAccount(t.Context(), syntheticPaperKey, syntheticPaperSecret, guard); err == nil || calls != limit {
			t.Fatalf("expired authorization after %d GETs, observed %d GETs and %v", limit, calls, err)
		}
	}
}

func TestCryptoShadowCurrencyConflict(t *testing.T) {
	r, err := NewPaperAccountReader(examplePaperOrigin)
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Replace(strings.Replace(strings.Replace(examplePaperAccount, `"USD"`, `"EUR"`, 1), `"trading_blocked":true`, `"trading_blocked":false`, 1), `"101.25"`, `"100"`, 1)
	if _, err := decodePaperAccount([]byte(other)); !errors.Is(err, ErrPaperAccountResponse) {
		t.Fatal("options decoder changed")
	}
	calls := 0
	r.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(other))}, nil
	})
	if _, err = r.ReadFlatCryptoAccount(t.Context(), syntheticPaperKey, syntheticPaperSecret, testShadowGuard()); !errors.Is(err, ErrPaperAccountNotFlat) || calls != 1 {
		t.Fatalf("currency mismatch did not reach the lockout path: %v after %d calls", err, calls)
	}
}
