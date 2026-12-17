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
	return CryptoShadowGuard{Check: func() error { return nil }, AccountID: "11111111-2222-4333-8444-555555555555", Equity: "100"}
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

func TestCryptoShadowIncompleteAccount(t *testing.T) {
	// The account matches the reviewed baseline, but lacks buying_power.
	const partial = `{"id":"11111111-2222-4333-8444-555555555555","status":"ACTIVE","currency":"USD","cash":"100","equity":"100","account_blocked":false,"trading_blocked":false}`
	change := func(old, next string) string { return strings.Replace(partial, old, next, 1) }
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"non-USD", change("USD", "EUR"), ErrPaperAccountNotFlat},
		{"account blocked", change(`"account_blocked":false`, `"account_blocked":true`), ErrPaperAccountNotFlat},
		{"trading blocked", change(`"trading_blocked":false`, `"trading_blocked":true`), ErrPaperAccountNotFlat},
		{"inactive", change("ACTIVE", "INACTIVE"), ErrPaperAccountNotFlat},
		{"wrong account", change("11111111", "22222222"), ErrPaperAccountNotFlat},
		{"changed equity", change(`"equity":"100"`, `"equity":"99"`), ErrPaperAccountNotFlat},
		{"only currency", `{"currency":"EUR"}`, ErrPaperAccountNotFlat},
		{"only blocked", `{"account_blocked":true}`, ErrPaperAccountNotFlat},
		{"only equity", `{"equity":"99"}`, ErrPaperAccountNotFlat},
		{"only account", `{"id":"22222222-2222-4333-8444-555555555555"}`, ErrPaperAccountNotFlat},
		{"conflict with bad cash", `{"currency":"EUR","cash":null}`, ErrPaperAccountNotFlat},
		{"incomplete", partial, ErrPaperAccountResponse},
		{"unknown status", change("ACTIVE", "UNKNOWN"), ErrPaperAccountResponse},
		{"malformed flags", change(`"trading_blocked":false`, `"trading_blocked":"true"`), ErrPaperAccountResponse},
		{"invalid currency", change("USD", "??"), ErrPaperAccountResponse},
		{"missing currency", change(`"currency":"USD",`, ""), ErrPaperAccountResponse},
		{"ambiguous", change(`"USD"`, `"EUR","currency":"USD"`), ErrPaperAccountResponse},
		{"trailing", change("USD", "EUR") + "{}", ErrPaperAccountResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodePaperAccount([]byte(tc.body)); !errors.Is(err, ErrPaperAccountResponse) {
				t.Fatal("options decoder changed")
			}
			r, err := NewPaperAccountReader(examplePaperOrigin)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			r.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.URL.Path != "/v2/account" {
					t.Fatal("unexpected subsequent read")
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			got, err := r.ReadFlatCryptoAccount(t.Context(), syntheticPaperKey, syntheticPaperSecret, testShadowGuard())
			if got != (PaperAccountSnapshot{}) || !errors.Is(err, tc.want) || calls != 1 {
				t.Fatalf("got %v in %d calls, want %v in one", err, calls, tc.want)
			}
		})
	}
}

func TestCryptoShadowMissingBaseline(t *testing.T) {
	r, err := NewPaperAccountReader(examplePaperOrigin)
	if err != nil {
		t.Fatal(err)
	}
	r.client.Transport = paperFixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("read despite invalid baseline")
		return nil, ErrPaperAccountUnavailable
	})
	for _, tc := range []struct{ id, equity string }{
		{"", "100"}, {"00000000-0000-0000-0000-000000000000", "100"},
		{testShadowGuard().AccountID, ""}, {testShadowGuard().AccountID, "0.00"}, {testShadowGuard().AccountID, "-1"},
	} {
		g := testShadowGuard()
		g.AccountID, g.Equity = tc.id, tc.equity
		if _, err := r.ReadFlatCryptoAccount(t.Context(), syntheticPaperKey, syntheticPaperSecret, g); !errors.Is(err, ErrPaperAccountConfig) {
			t.Fatal("invalid baseline accepted")
		}
	}
}
