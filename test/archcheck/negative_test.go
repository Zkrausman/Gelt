package archcheck

import (
	"go/ast"
	"slices"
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
	const retry = `import ("context"; "log"; "net/http"; "time"; "fmt"; audit "log/slog"; n "gelt/pkg/notify")
func send(backoff func(int, string) time.Duration, accessToken, clientSecret string) {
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

	const marker = `log.Print("[redacted]")`
	const rawLog = `log.Print(resp.Header.Get("Authorization"))`
	for _, tc := range []struct{ name, setup, log, clean string }{
		{"stableKeyRawHeader", "", rawLog, marker},
		{"headerAlias", `const field = "x-Fixture-Key"; value := req.Header.Get(field); `,
			`log.Printf("value=%s", value)`, `log.Printf("value=%s", n.Redact(value))`},
		{"structured", "", `audit.Warn("retry", audit.String("value", req.Header.Get("APCA-API-Key-ID")))`,
			`audit.Warn("retry", audit.String("value", n.Redact(req.Header.Get("APCA-API-Key-ID"))))`},
		{"token", "", `fmt.Println(accessToken)`, `fmt.Println(n.Redact(accessToken))`},
		{"secret", "", `audit.Error("retry", "detail", clientSecret)`, `audit.Error("retry", "detail", "[redacted]")`},
		{"headerIndex", "", `fmt.Printf("%v", req.Header["X-Example-Key"])`, `fmt.Printf("%v", req.Header["Retry-After"])`},
		{"localRedaction", `safeToken := n.Redact(accessToken); secret := "[redacted]"; `,
			`audit.Default().Info("retry", "value", accessToken)`, `audit.Default().Info("retry", "value", safeToken, "other", secret)`},
		{"overwriteMarker", `value := req.Header.Get("Authorization"); `,
			`log.Print(value)`, `value = "[redacted]"; log.Print(value)`},
		{"overwriteRedact", `value := req.Header.Get("Authorization"); `,
			`log.Print(value)`, `value = n.Redact(value); log.Print(value)`},
		{"conditionalMarker", `value := req.Header.Get("Authorization"); if i == 1 { value = "[redacted]" }; `,
			`log.Print(value)`, `log.Print(n.Redact(value))`},
		{"mixed", "", `log.Print(n.Redact(accessToken), clientSecret)`, `log.Print(n.Redact(accessToken), resp.Header.Get("Retry-After"))`},
	} {
		t.Run("17/"+tc.name, func(t *testing.T) {
			source := func(line string) string { return strings.Replace(retry, marker, tc.setup+line, 1) }
			got := fixture(t, general, source(tc.log))
			if len(got) != 1 || got[0].rule != "17" || got[0].detail != "unredacted sensitive retry log" || got[0].source != tc.log {
				t.Fatalf("expected one log finding, got %+v", got)
			}
			if clean := fixture(t, general, source(tc.clean)); len(clean) != 0 {
				t.Fatalf("clean control: %+v", clean)
			}
		})
	}
	t.Run("17/functionBlockRedaction", func(t *testing.T) {
		source := strings.Replace(retry, "defer cancel()", `defer cancel()
        value := accessToken
        value = "[redacted]"`, 1)
		source = strings.Replace(source, marker, `log.Print(value)`, 1)
		if got := fixture(t, general, source); len(got) != 0 {
			t.Fatalf("function block overwrite: %+v", got)
		}
	})
	t.Run("17/outsideRetry", func(t *testing.T) {
		source := strings.Replace(retry, "defer cancel()", `defer cancel()
        for _, item := range []string{"fixture"} { log.Print(item, accessToken) }`, 1)
		if got := fixture(t, general, source); len(got) != 0 {
			t.Fatalf("unrelated loop: %+v", got)
		}
	})
	t.Run("17/unprovenSendWithRawLog", func(t *testing.T) {
		raw := strings.Replace(retry, marker, rawLog, 1)
		got := fixture(t, general, strings.Replace(raw, `"fixture-key"`, `""`, 1))
		want := map[string]string{"unproven mutating retry": "http.DefaultClient.Do(req)", "unredacted sensitive retry log": rawLog}
		for _, f := range got {
			if f.rule != "17" || want[f.detail] != f.source {
				t.Fatalf("unexpected finding: %+v", f)
			}
			delete(want, f.detail)
		}
		if len(want) != 0 {
			t.Fatalf("missing findings: %v", want)
		}
	})
}

// Observe classifications directly, without a transport or a logging API.
func TestRetryAssignmentState(t *testing.T) {
	const path = "pkg/extra/state.go"
	for _, tc := range []struct {
		name, statements, observe string
		marked                    bool
	}{
		{"outerVar", `var a string; a = sampleToken; a = "[redacted]"`, "a", false},
		{"outerConditional", `a := sampleToken; if flag { a = "[redacted]" }`, "a", true},
		{"shadow", `a := sampleToken; if flag { a := "[redacted]"; _ = a }`, "a", true},
		{"append", `a := sampleToken; a += "[redacted]"`, "a", true},
		{"appendInput", `a := ""; a += sampleToken`, "a", true},
		{"parallelOldMarked", `a, b := sampleToken, ""; a, b = "[redacted]", a`, "b", true},
		{"parallelOldClean", `a, b := "", ""; a, b = sampleToken, a`, "b", false},
		{"parallelDefine", `a := sampleToken; a, b := "[redacted]", a`, "b", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package state\nfunc classify(sampleToken string, flag bool) { " + tc.statements + "; observe(" + tc.observe + ") }\nfunc observe(string) {}"
			g := parseTree(t, sources{path: []byte(src)}, 0)
			s := scan{tree: g, Info: resolve(g), name: path}
			f := g.files[path].Decls[0].(*ast.FuncDecl)
			probe := f.Body.List[len(f.Body.List)-1].(*ast.ExprStmt).X.(*ast.CallExpr)
			s.checkRetryLogs(f, map[*ast.CallExpr]bool{probe: true})
			if (len(s.hits) != 0) != tc.marked {
				t.Fatalf("classification for %s: got %v, want marked=%t", tc.observe, s.hits, tc.marked)
			}
		})
	}
}

func TestLayerClassification(t *testing.T) {
	g := graph{edges: map[string]set{
		"gelt/internal/new": {},
		"gelt/pkg/rules":    {"gelt/pkg/missing": true, "gelt/pkg/options/unknown": true},
		"gelt/cmd/new":      {"gelt/pkg/rules": true},
	}}
	_, unknown := g.inversions()
	want := []string{"gelt/internal/new", "gelt/pkg/missing", "gelt/pkg/options/unknown"}
	if !slices.Equal(unknown, want) {
		t.Fatalf("unclassified=%v want %v", unknown, want)
	}
	for rank, pkg := range []string{"gelt/internal/money", "gelt/pkg/options/offlinefixture", "gelt/internal/books", "gelt/internal/brk150/inventory", "gelt/internal/wiring", "gelt/cmd/new"} {
		if got, ok := layerOf(pkg); !ok || got != rank {
			t.Errorf("%s rank=%d known=%t", pkg, got, ok)
		}
	}
}

func TestLayerRatchet(t *testing.T) {
	edges := func(from string, to ...string) []string {
		t.Helper()
		deps := set{}
		for _, name := range to {
			deps[name] = true
		}
		got, unknown := (graph{edges: map[string]set{from: deps}}).inversions()
		if len(unknown) > 0 {
			t.Fatal(unknown)
		}
		return got
	}
	const rules, signals, store, risk, money = "gelt/pkg/rules", "gelt/pkg/signals", "gelt/pkg/store", "gelt/pkg/risk", "gelt/internal/money"
	if got := edges(rules, money, signals); len(got) != 0 {
		t.Fatal("downward or equal", got)
	}
	old := edges(rules, store)
	if !slices.Equal(old, []string{rules + " -> " + store}) {
		t.Fatal(old)
	}
	for _, tc := range []struct {
		name             string
		base, head, want []string
	}{
		{"new", nil, old, old},
		{"unchanged", old, old, nil},
		{"removed", old, nil, nil},
		{"replace destination", old, edges(rules, risk), []string{rules + " -> " + risk}},
		{"replace importer", old, edges(signals, store), []string{signals + " -> " + store}},
		{"smaller total", edges(rules, store, risk), edges(money, signals), []string{money + " -> " + signals}},
		{"after removal", nil, edges(rules, store), old},
	} {
		if got := newInversions(tc.base, tc.head); !slices.Equal(got, tc.want) {
			t.Errorf("%s new=%v want %v", tc.name, got, tc.want)
		}
	}
}
