package archcheck

import (
	"strings"
	"testing"
	"time"
)

// Source fixtures are only parsed. They are never built or executed.
func fixture(t *testing.T, name, body string) []finding {
	t.Helper()
	src := sources{
		"pkg/extra/snapshot.go": []byte(`package extra;import "gelt/internal/money";type Snapshot struct{Next *Snapshot; Cash money.Decimal};type Node struct{Next *Node; Amount money.WireDecimal}`),
		"internal/money/decimal.go": []byte(`package money
 type Decimal struct{}; type WireDecimal struct{}
 func Ratio(v float64) Decimal {return Decimal{}}
 func (d Decimal) Float64() float64{return 0}
 func Parse(s string)(Decimal,error){return Decimal{},nil}
 func NewWireDecimal(d Decimal,n int)(WireDecimal,error){return WireDecimal{},nil}`),
		"pkg/config/app_config.go": []byte(`package config; import "gelt/internal/money";type AppConfig struct{ TotalCapitalUSD money.Decimal; Score float64 }`),
		"pkg/store/sqlite.go":      []byte(`package store; type TradeRecord struct{Quantity float64}`),
		name:                       []byte("package fixture\n" + body),
	}
	var got []finding
	for _, f := range analyze(parseTree(t, src, 0)) {
		if f.file == name {
			got = append(got, f)
		}
	}
	return got
}

func TestRules(t *testing.T) {
	const fee = "internal/books/f.go"
	const ui = "pkg/server/cobalt_v2_extra.go"
	const m = `import m "gelt/internal/money";`
	const h = `import h "net/http";`
	const general = "pkg/extra/f.go"
	const retry = h + `import("context";"time"); func f(){ctx,cancel:=context.WithTimeout(context.Background(),time.Second);defer cancel(); KEY;for i:=0;i<3;i++{r,_:=h.NewRequestWithContext(ctx,"POST","",nil);r.Header.Set("Idempotency-Key",key);resp,_:=h.DefaultClient.Do(r);header:=resp.Header.Get("Retry-After");delay:=backoff(i,header);select{case <-ctx.Done(): return;case <-time.After(delay):}}}`
	cases := []struct{ rule, name, body string }{
		{"M2", "pkg/risk/governor.go", m + `func floor() m.Decimal{return m.Ratio(0.1)};var cap m.Decimal=floor()`},
		{"W", ui, `import("gelt/pkg/extra";"encoding/json");func f(s extra.Snapshot){_,_=json.Marshal(s)}`},
		{"", ui, `import("gelt/pkg/extra";"encoding/json");func f(s extra.Node){_,_=json.Marshal(s)}`},
		{"W", ui, m + `import "encoding/json";func f(d m.Decimal)([]byte,error){qty,err:=m.NewWireDecimal(d,9);if err!=nil{_=err};return json.Marshal(map[string]any{"qty":qty})}`},
		{"17", general, strings.Replace(retry, "KEY", `key:=""`, 1)},
		{"17", general, strings.Replace(retry, "KEY", `var key string`, 1)},
		{"", general, strings.Replace(retry, "KEY", `key:="nonempty"`, 1)},
		{"L", "pkg/broker/x.go", `import "gelt/pkg/robinhood";func f(){robinhood.ExecuteMCPOrder()}`},
		{"L", "pkg/broker/x.go", `import r "gelt/pkg/robinhood";func f(){r.ExecuteSandboxOrder()}`},
		{"M1", fee, `type Price = float64; type Book struct{ Fee Price }`},
		{"M1", fee, m + `func f(q m.Decimal){value:=q.Float64();_=value}`},
		{"M1", fee, `func f() float32 {return 0}`},
		{"M1", fee, `import s "strconv";func f(){v,_:=s.ParseFloat("0",64);_=v}`},
		{"M1", fee, m + `type Balance struct{Cash m.WireDecimal}`},
		{"M1", fee, `var fee=3.2*4`},
		{"M2", general, m + `import c "gelt/pkg/config"; func f(x float64){ y:=m.Ratio(x);_ = c.AppConfig{TotalCapitalUSD:y} }`},
		{"M2", general, m + `import "strconv"; func f(x float64){ text:=strconv.FormatFloat(x,'g',-1,64);v,_:=m.Parse(text);_=v }`},
		{"M2", general, `import s "gelt/pkg/store";func f(x float64){var r s.TradeRecord;r.Quantity=x}`},
		{"M2", "pkg/risk/vol_sizer.go", `func cap(x float64)bool{return x>10}`},
		{"W", ui, m + `type Response struct{m.Decimal}`},
		{"W", ui, `type Response struct{Qty string}`},
		{"W", ui, `type Response struct{Cost float64 ` + "\x60json:\"price_usd\"\x60" + `}`},
		{"W", ui, m + `func f(q m.Decimal){qty,err:=m.NewWireDecimal(q,2);_,_=qty,err}`},
		{"W", ui, m + `func f(q m.Decimal){qty,err:=m.NewWireDecimal(q,9);_,_=qty,err}`},
		{"W", ui, `import "encoding/json";func f(){_,_=json.Marshal("50/3")}`},
		{"W", ui, m + `func f(q m.Decimal){var value,err=m.NewWireDecimal(q,2);if err!=nil{return};_=map[string]any{"qty":value}}`},
		{"W", ui, m + `func f(q m.Decimal){var value,err=m.NewWireDecimal(q,9);_=err;_=value}`},
		{"W", ui, `import "encoding/json";func f(){a:="50/3";b:=a;_,_=json.Marshal(b)}`},
		{"W", "pkg/notify/w.go", m + `func f(d m.Decimal){_ = map[string]any{"qty":d}}`},
		{"17", general, h + `func f(){for i:=0;i<3;i++{key:="new";r,_:=h.NewRequest("POST","",nil);r.Header.Set("Idempotency-Key",key);h.DefaultClient.Do(r)}}`},
		{"17", general, h + `func f(){r,_:=h.NewRequest(h.MethodPatch,"",nil);for {h.DefaultTransport.RoundTrip(r)}}`},
		{"17", general, h + `func f(){for {h.PostForm("",nil)}}`},
		{"L", general, `import _ "gelt/pkg/broker"`},
		{"L", general, `import _ "gelt/research/corpus"`},
		{"L", general, `import b "gelt/pkg/broker";func f(){b.NewPaperOrderAdapter()}`},
		{"L", general, `func f(){client.Submit()}`},
		{"", general, `import c "gelt/pkg/config"; func f(v float64){_ = c.AppConfig{Score:v}}`},
		{"", ui, m + `func f(q m.Decimal){qty,err:=m.NewWireDecimal(q,9);if err!=nil{return};_=qty}`},
		{"", general, h + `func f(){for {r,_:=h.NewRequest(h.MethodGet,"",nil);h.DefaultClient.Do(r)}}`},
	}
	for _, p := range []string{"pkg/pricing/x.go", "pkg/signals/x.go", "pkg/strategies/x.go", "pkg/rules/x.go", "pkg/shadow/monte_carlo.go"} {
		if hits := fixture(t, p, `func score(v float64)float64{return v*1.2}`); len(hits) > 0 {
			t.Errorf("pure %s: %v", p, hits)
		}
	}
	for _, c := range cases {
		got := fixture(t, c.name, c.body)
		found := false
		for _, f := range got {
			if f.rule == c.rule {
				found = true
			}
		}
		if c.rule == "" && len(got) > 0 || c.rule != "" && !found {
			t.Errorf("%s: expected %q, got %v", c.body, c.rule, got)
		}
	}
}

func TestGraphDebt(t *testing.T) {
	const p = "gelt/pkg/a"
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	islands := set{p: true, "gelt/pkg/b": true, "gelt/pkg/c": true, "gelt/pkg/d": true}
	const row = "gelt/pkg/a FLEET-579 2027-01-03"
	if err := checkManifest(row, islands, now); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{p, p + " FLEET-579 2027-01-02", p + " 123 2027-01-03", "gelt/pkg/stale FLEET-579 2027-01-03", row + "\n" + row, row + "\n" + strings.Replace(row, "pkg/a", "pkg/b", 1) + "\n" + strings.Replace(row, "pkg/a", "pkg/c", 1) + "\n" + strings.Replace(row, "pkg/a", "pkg/d", 1)} {
		if checkManifest(bad, islands, now) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	g := graph{map[string]set{p: {}}, set{}}
	for name := range roots {
		g.main[name] = true
		g.edges[name] = set{}
	}
	edge := g.edges["gelt/cmd/gelt-attended"]
	edge[p] = true
	base, _, err := g.islands()
	if err != nil {
		t.Fatal(err)
	}
	delete(edge, p)
	head, _, err := g.islands()
	if err != nil {
		t.Fatal(err)
	}
	if diff := newIslands(base, head); len(diff) != 1 || diff[0] != p {
		t.Fatal(diff)
	}
	g.main["gelt/cmd/extra"] = true
	if _, _, err := g.islands(); err == nil {
		t.Fatal("accepted unknown command")
	}
}
