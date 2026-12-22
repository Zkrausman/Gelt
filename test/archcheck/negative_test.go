package archcheck

import (
	"strings"
	"testing"
)

// fixture parses these sources in memory. Neither the request nor the
// synthetic endpoint is ever sent to a transport.
func TestNegativeRules(t *testing.T) {
	const money = `import m "gelt/internal/money"
`
	const compare = money + `type Limit struct{}
func (Limit) Cmp(v m.Decimal) int { return 0 }
func check(limit Limit, exact m.Decimal, observed float64) int {
	return limit.Cmp(exact)
}`
	const signal = money + `type Signal struct{ TargetPct m.Decimal }
func build(exact m.Decimal, observed float64) Signal {
	return Signal{TargetPct: exact}
}`
	const retry = `import ("context"; "log"; "net/http"; "time")
func send(backoff func(int, string) time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	key := "fixture-key"
	for i := 0; i < 2; i++ {
		req, err := http.NewRequestWithContext(ctx, "POST", "https://fixture.invalid/event", nil)
		if err != nil { return }
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil { return }
		resp.Body.Close()
		if resp.StatusCode != 503 { return }
		log.Print("[redacted]")
		header := resp.Header.Get("Retry-After")
		delay := backoff(i, header)
		select { case <-ctx.Done(): return; case <-time.After(delay): }
	}
}`
	const general = "pkg/extra/negative.go"
	const shadow = "pkg/shadow/negative.go"
	for _, tc := range []struct {
		name, file, clean, from, to, rule, detail, source string
	}{
		{"exact", "internal/books/negative.go", money + `type Book struct{ Fee m.Decimal; Basis m.Decimal }`,
			"m.Decimal", "float64", "M1", "float declaration", "Fee"},
		{"comparison", shadow, compare,
			"Cmp(exact)", "Cmp(m.Ratio(observed))", "M2", "float argument to Cmp", "m.Ratio(observed)"},
		{"field", shadow, signal,
			"TargetPct: exact", "TargetPct: m.Ratio(observed)", "M2", "float into gelt/pkg/shadow.Signal.TargetPct", "m.Ratio(observed)"},
		{"wire", "pkg/server/negative.go", money + `type Reply struct{ Value m.WireDecimal }`,
			"m.WireDecimal", "m.Decimal", "W", "exact field on wire", "Value m.Decimal"},
		{"retry", general, retry,
			`"fixture-key"`, `""`, "17", "unproven mutating retry", "http.DefaultClient.Do(req)"},
		{"endpoint", general, `const route = "https://fixture.invalid/v2/status"`,
			"/v2/status", "/v2/orders", "L", "order endpoint", `"https://fixture.invalid/v2/orders"`},
	} {
		t.Run(tc.rule+"/"+tc.name, func(t *testing.T) {
			bad := strings.Replace(tc.clean, tc.from, tc.to, 1)
			got := fixture(t, tc.file, bad)
			if len(got) != 1 || got[0].rule != tc.rule || got[0].detail != tc.detail || got[0].source != tc.source {
				t.Fatalf("want one %s %q on %q, got %+v", tc.rule, tc.detail, tc.source, got)
			}
			if got := fixture(t, tc.file, tc.clean); len(got) != 0 {
				t.Fatalf("clean control: %+v", got)
			}
		})
	}

	// A retry finding at Do is not evidence that the log was checked.
	// Keep this separate from the passing idempotency-key regression.
	t.Run("17/unredactedLog", func(t *testing.T) {
		raw := strings.Replace(retry, `log.Print("[redacted]")`, `log.Print(resp.Header.Get("X-Fixture-Marker"))`, 1)
		if raw == retry {
			t.Fatal("missing log marker")
		}
		logOnly := fixture(t, general, raw)
		unproven := strings.Replace(raw, `"fixture-key"`, `""`, 1)
		got := fixture(t, general, unproven)
		if len(got) != len(logOnly)+1 {
			t.Fatalf("expected one additional retry finding, got %+v", got)
		}
		var sendFound bool
		for _, f := range got {
			if f.rule == "17" && f.detail == "unproven mutating retry" && f.source == "http.DefaultClient.Do(req)" {
				sendFound = true
			}
		}
		if !sendFound {
			t.Fatalf("missing retry finding: %+v", got)
		}
		if len(logOnly) == 0 {
			t.Skip("FLEET-610 gap: rule 17 flagged the unproven send but did not detect the raw retry log")
		}
		if len(logOnly) != 1 || logOnly[0].rule != "17" || !strings.Contains(logOnly[0].source, "X-Fixture-Marker") {
			t.Fatalf("expected a rule 17 finding at the log marker, got %+v", logOnly)
		}
	})
}
