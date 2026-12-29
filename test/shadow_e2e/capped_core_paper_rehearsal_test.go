//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
	"gelt/internal/money"
	"gelt/internal/observer"
)

const (
	rehearsalStrategy = "barbell500-lowvol-capped-core-invvol"
	rehearsalFloor    = "0.000207247"
	rehearsalLatch    = "breaker-latch.json"
	openJuly2         = "2025-07-02T13:30:00Z"
	closeJuly2        = "2025-07-02T20:00:00Z"
	openJuly3         = "2025-07-03T13:30:00Z"
)

// The compiled fleet test driver runs main with a fixed UTC clock and a
// panic-on-HTTP transport. Paper sees only local files and scripted GETs.
func TestCappedCorePaperRehearsal(t *testing.T) {
	dir := matrixDir(t)
	driver := optionsDriver(t, dir)
	info, ok := debug.ReadBuildInfo()
	race := ok && slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
	buildSoakCommands(t, dir, race)

	const budget = 5 * time.Second
	start := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), start.Add(budget))
	defer cancel()
	r := rehearsal{
		soakCommands: soakCommands{
			chaosCLI: chaosCLI{ctx: ctx, driver: driver, fixedClock: true, scratch: matrixDir(t)},
			dir:      dir,
		},
		journal: matrixDir(t),
	}
	first := r.publishCore(t, 2)
	second := r.publishCore(t, 3)
	entry := r.enter(t, first)
	r.overnight(t, first, second, entry)
	elapsed := time.Since(start)
	t.Logf("capped-core rehearsal excluding builds: %s (race=%t)", elapsed, race)
	require(t, elapsed < budget && ctx.Err() == nil, "rehearsal deadline", elapsed, ctx.Err())
}

type rehearsal struct {
	soakCommands
	journal string
}

type coreForward struct {
	raw         []byte
	bar         string
	etf, crypto money.Decimal
}

func (r rehearsal) publishCore(t *testing.T, day int) coreForward {
	t.Helper()
	at := time.Date(2025, 7, day, 0, 0, 0, 0, time.UTC)
	etf, frames := chaosTapes(t, at, 60+day)
	for i := range etf.Bars["GLD"] {
		etf.Bars["GLD"][i].Close = money.Int(int64(100 + i))
	}
	book := chaosBook{"lowvol-capped-core", "barbell.cappedcore", "barbell500-lowvol-capped-core"}
	pair := r.pair(t, book, etf, frames)
	receipt, raw := pair.publish(t, true)
	var binding struct {
		Bar    string `json:"as_of"`
		ETF    string `json:"etf_tape_sha256"`
		Crypto string `json:"crypto_tape_sha256"`
	}
	check(t, json.Unmarshal(raw, &binding))
	require(t, binding.Bar == at.Format(time.RFC3339) &&
		binding.ETF == chaosSHA(matrixJSON(t, etf)) && binding.Crypto == chaosSHA(matrixJSON(t, frames)),
		"unbound forward", binding)
	require(t, receipt.Strategy == rehearsalStrategy && receipt.State == "active" && receipt.Trips == 0 &&
		receipt.Fund == "GLD" && receipt.Held == "BTC/USD" && money.MustParse(receipt.Equity).Cmp(money.Int(425)) > 0,
		"expected both active sleeves", string(raw))
	a, b := money.MustParse(receipt.ETFCap), money.MustParse(receipt.CryptoCap)
	require(t, a.Cmp(money.Int(150)) >= 0 && a.Cmp(money.Int(225)) <= 0 &&
		b.Cmp(money.Int(150)) >= 0 && a.Add(b).Cmp(money.Int(450)) <= 0, "capped-core limits", a, b)
	t.Logf("%s active GLD/BTC caps %s/%s", binding.Bar, a, b)
	return coreForward{raw, binding.Bar, a, b}
}

// Match the production JSON order, with no optional endpoint, credentials
// or live snapshot flags. Keep all account amounts in exact decimal text.
type rehearsalPosition struct {
	Symbol    string `json:"symbol"`
	Qty       string `json:"qty"`
	Available string `json:"available"`
	Price     string `json:"price"`
}

type rehearsalAccount struct {
	At        string              `json:"at"`
	Equity    string              `json:"equity"`
	Cash      string              `json:"free_cash"`
	Positions []rehearsalPosition `json:"positions"`
}

type rehearsalQuote struct {
	Symbol string `json:"symbol"`
	At     string `json:"ts_utc"`
	Bid    string `json:"bid"`
	Ask    string `json:"ask"`
	Bids   string `json:"bid_size"`
	Asks   string `json:"ask_size"`
}

func (f coreForward) quotes(t *testing.T, at string, wide bool) []byte {
	t.Helper()
	bid := f.etf.Sub(money.MustParse("0.10"))
	if wide {
		bid = f.etf.Sub(money.Int(1))
	}
	return matrixJSON(t, soakRow{"max_age_ms": 1000, "quotes": []rehearsalQuote{
		{"GLD", at, bid.Fixed(2), f.etf.Fixed(2), "10", "10"},
		{"BTC/USD", at, "99990", "100000", "5", "5"},
	}})
}

type rehearsalInput struct {
	forward coreForward
	account rehearsalAccount
	quotes  []byte
}

func (in rehearsalInput) args(t *testing.T) []string {
	t.Helper()
	args := []string{"--forward", soakFile(t, "forward.json", in.forward.raw),
		"--snapshot", soakFile(t, "snapshot.json", matrixJSON(t, in.account))}
	if in.quotes != nil {
		args = append(args, "--quotes", soakFile(t, "quotes.json", in.quotes))
	}
	return args
}

func (in rehearsalInput) verify(t *testing.T, plan barbellpaper.Plan, breaker bool) {
	t.Helper()
	require(t, plan.Schema == "gelt.barbell.paper.plan.v1" && plan.Locked && plan.Origin == soakOrigin &&
		plan.Breaker == breaker && plan.At.Format(time.RFC3339) == in.account.At &&
		plan.Bar.Format(time.RFC3339) == in.forward.bar && plan.Intents != nil,
		"unexpected plan", plan)
	cash := money.MustParse(in.account.Cash)
	for _, i := range plan.Intents {
		require(t, (i.Order == nil) == (i.Deferred != ""), "ambiguous intent", i)
		if breaker {
			require(t, i.Priority && i.Target.String() == "0.00", "nonzero breaker target", i)
		}
		if o := i.Order; o != nil {
			require(t, len(o.ID) == 43 && strings.HasPrefix(o.ID, "bb-") && filepath.Base(o.ID) == o.ID &&
				o.Symbol == i.Symbol, "order shape", o)
			if breaker {
				require(t, o.Side == "sell" && o.Type == "market" && o.LimitPrice == nil &&
					o.Qty != nil && o.Notional == nil, "nonmarket exit", o)
			} else if in.quotes == nil {
				// The unlatched dry-run control uses the same unquoted input as the exit.
				require(t, !i.Priority && o.Side == "buy" && o.Type == "market" &&
					o.Notional != nil && o.Qty == nil && o.LimitPrice == nil, "unexpected rebound control", o)
				cash = cash.Sub(money.MustParse(o.Notional.String()))
			} else {
				require(t, !i.Priority && o.Side == "buy" && o.Type == "limit" && o.LimitPrice != nil &&
					o.Qty != nil && o.Notional == nil, "uncollared entry", o)
				cash = cash.Sub(money.MustParse(o.Qty.String()).Mul(money.MustParse(o.LimitPrice.String())))
			}
		}
	}
	require(t, cash.Cmp(money.Int(50)) >= 0 && cash == money.MustParse(plan.Remaining.String()), "reserve", cash, plan)
}

func (r rehearsal) preview(t *testing.T, in rehearsalInput) barbellpaper.Plan {
	t.Helper()
	raw := r.invoke(t, "gelt-barbell-paper", 0, "", in.args(t)...)
	var p barbellpaper.Plan
	check(t, json.Unmarshal(raw, &p))
	in.verify(t, p, false)
	return p
}

// Each lookup must be a successful observation of an existing order. A
// missing order could activate the reservation/submission path, so prohibit
// 404 fixtures as well as all collection and cancellation URLs.
func (r rehearsal) replay(t *testing.T, in rehearsalInput, breaker bool, replies ...soakReply) barbellpaper.Plan {
	t.Helper()
	for _, reply := range replies {
		require(t, reply.Status == 200 && strings.HasPrefix(reply.URL,
			soakOrigin+"/v2/orders:by_client_order_id?client_order_id=bb-"), "non-lookup script", reply.URL)
	}
	if replies == nil {
		replies = []soakReply{}
	}
	args := append(in.args(t), "--dry-run=false", "--mock-journal", r.journal,
		"--mock-replies", soakFile(t, "lookups.json", matrixJSON(t, replies)))
	raw := r.invoke(t, "gelt-barbell-paper", 0, "", args...)
	var result struct {
		Plan barbellpaper.Plan `json:"plan"`
		Mock map[string]string `json:"mock_results"`
	}
	check(t, json.Unmarshal(raw, &result))
	in.verify(t, result.Plan, breaker)
	want := map[string]string{}
	for _, i := range result.Plan.Intents {
		if i.Order != nil {
			want[i.Order.ID] = "existing"
		}
	}
	require(t, reflect.DeepEqual(result.Mock, want), "unexpected order mutation", string(raw))
	return result.Plan
}

func (r rehearsal) read(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join(r.journal, name)
	raw, err := os.ReadFile(filepath.Clean(path))
	check(t, err)
	chaosFile(t, path, raw)
	return raw
}

func (r rehearsal) absent(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		_, err := os.Lstat(filepath.Join(r.journal, name))
		require(t, os.IsNotExist(err), "unexpected journal entry", name, err)
	}
}

type rehearsalBatch struct {
	input  rehearsalInput
	orders []barbellpaper.Order
	claims map[string][]byte
}

func (r rehearsal) capture(t *testing.T, in rehearsalInput, orders ...barbellpaper.Order) rehearsalBatch {
	t.Helper()
	claims := map[string][]byte{}
	for _, o := range orders {
		name := o.ID + ".json"
		claims[name] = r.read(t, name)
		require(t, bytes.Equal(claims[name], matrixJSON(t, o)), "order bytes", name)
		if o.Side == "buy" {
			sleeve := "etf-buy.json"
			if o.Symbol == "BTC/USD" {
				sleeve = "crypto-buy.json"
			}
			claims[sleeve] = r.read(t, sleeve)
			require(t, bytes.Equal(claims[sleeve], claims[name]), "sleeve mismatch", sleeve)
		}
	}
	return rehearsalBatch{in, orders, claims}
}

func (r rehearsal) enter(t *testing.T, f coreForward) rehearsalBatch {
	t.Helper()
	owner := rehearsalPosition{"BTC/USD", rehearsalFloor, rehearsalFloor, "100000.000000000"}
	account := rehearsalAccount{openJuly2, "500.00", "500.00", []rehearsalPosition{owner}}
	entry := rehearsalInput{f, account, f.quotes(t, openJuly2, false)}
	pre := entry
	pre.account.At = "2025-07-02T13:29:59Z"
	pre.quotes = f.quotes(t, pre.account.At, false)
	wide := entry
	wide.quotes = f.quotes(t, account.At, true)
	for _, probe := range []struct {
		in     rehearsalInput
		reason string
	}{{pre, "NYSE_CLOSED"}, {wide, "SPREAD_SPIKE_VETO"}} {
		p := r.preview(t, probe.in)
		require(t, len(p.Intents) == 2 && p.Intents[0].Symbol == "GLD" &&
			p.Intents[0].Deferred == probe.reason && p.Intents[0].Order == nil &&
			p.Intents[1].Symbol == "BTC/USD" && p.Intents[1].Order != nil, probe.reason, p)
	}

	p := r.preview(t, entry)
	require(t, len(p.Intents) == 2 && p.Intents[0].Order != nil && p.Intents[1].Order != nil, "entry", p)
	gld, btc := *p.Intents[0].Order, *p.Intents[1].Order
	crypto := f.crypto
	if crypto.Cmp(money.Int(225)) > 0 {
		crypto = money.Int(225)
	}
	require(t, gld.Symbol == "GLD" && gld.TIF == "day" && gld.Qty.String() == "1.000000000" &&
		gld.LimitPrice.String() == f.etf.Fixed(9) && p.Intents[0].Target.String() == f.etf.Fixed(2), gld)
	require(t, btc.Symbol == "BTC/USD" && btc.TIF == "gtc" && btc.LimitPrice.String() == "100000.000000000" &&
		btc.Qty.String() == crypto.Quo(money.Int(100000)).Fixed(9) && p.Intents[1].Target.String() == crypto.Fixed(2), btc)
	replayed := r.replay(t, entry, false, soakLookup(gld, 200), soakLookup(btc, 200))
	require(t, reflect.DeepEqual(p, replayed), "dry-run and lookup terms differ")
	r.absent(t, rehearsalLatch, "paper.jsonl")
	return r.capture(t, entry, gld, btc)
}

// A terminal GET is the only fill proof. The BTC buy was already canceled
// with a $10 cumulative fill. Its 25 bps fee is netted in BTC.
func rehearsalFill(o barbellpaper.Order, status, qty, price, fee string, id int) soakReply {
	reply := soakLookup(o, 200)
	reply.Body = fmt.Appendf(nil, `{"client_order_id":"%s","symbol":"%s","side":"%s","status":"%s",`+
		`"id":"01234567-89ab-cdef-8123-%012d","filled_qty":"%s","filled_avg_price":"%s","fee_bps":"%s"}`,
		o.ID, o.Symbol, o.Side, status, id, qty, price, fee)
	return reply
}

func (r rehearsal) settleEntry(t *testing.T, entry rehearsalBatch) (rehearsalAccount, []byte) {
	t.Helper()
	f := entry.input.forward
	gld, btc := entry.orders[0], entry.orders[1]
	net := money.MustParse("0.000100000").Mul(money.MustParse("0.9975"))
	units := money.MustParse(rehearsalFloor).Add(net).Fixed(9)
	require(t, units == "0.000306997", "base-asset fee", units)
	cash := money.Int(500).Sub(f.etf).Sub(money.Int(10))
	account := rehearsalAccount{"2025-07-02T13:31:00Z", "499.98", cash.Fixed(2), []rehearsalPosition{
		{"GLD", "1.000000000", "1.000000000", f.etf.Fixed(9)},
		{"BTC/USD", units, units, "100000.000000000"},
	}}
	// No new quotes, so a routine top-up must defer while both fills settle.
	in := rehearsalInput{f, account, []byte(`{"max_age_ms":1000,"quotes":[]}`)}
	p := r.replay(t, in, false,
		rehearsalFill(gld, "filled", "1", f.etf.String(), "0", 1),
		rehearsalFill(btc, "canceled", "0.0001", "100000", "25", 2))
	require(t, len(p.Intents) == 1 && p.Intents[0].Symbol == "BTC/USD" &&
		p.Intents[0].Deferred == "STALE_OR_MISSING_QUOTE", "uncovered top-up", p)
	r.absent(t, "etf-buy.json", "crypto-buy.json", rehearsalLatch)
	paper := r.read(t, "paper.jsonl")
	drift := r.audit(t, entry, paper, []string{f.etf.String(), "100000"})
	r.health(t, entry, drift, "")
	r.health(t, entry, drift, "SPREAD_SPIKE_VETO")
	r.health(t, entry, drift, "TORN_CLAIM")
	return account, paper
}

func markedAccount(t *testing.T, held rehearsalAccount, at, btcPrice, equity string) rehearsalAccount {
	t.Helper()
	s := held
	s.At = at
	s.Positions = slices.Clone(held.Positions)
	btc := &s.Positions[1]
	btc.Price = btcPrice
	tradable := money.MustParse(btc.Qty).Sub(money.MustParse(rehearsalFloor))
	require(t, tradable.Fixed(9) == "0.000099750", "owner inventory exposed", tradable)
	// Keep the GLD mark fixed through the night. Only the synthetic BTC
	// price changes. The account reports equity rounded to cents.
	stock := money.MustParse(held.Positions[0].Price).Sub(money.MustParse("72.98"))
	s.Positions[0].Price = stock.Fixed(9)
	s.Equity = money.MustParse(s.Cash).Add(stock).Add(tradable.Mul(money.MustParse(btcPrice))).Fixed(2)
	require(t, stock.Sign() > 0 && s.Equity == equity, "unexpected synthetic equity", s)
	return s
}

func (r rehearsal) overnight(t *testing.T, first, second coreForward, entry rehearsalBatch) {
	t.Helper()
	held, priorFills := r.settleEntry(t, entry)
	before := r.read(t, "cycle.json")
	// GLD closes and the remaining BTC is worth $7.98, below the
	// executable minimum. Neither sleeve can exit now.
	touch := markedAccount(t, held, closeJuly2, "80000.000000000", "425.00")
	closed := rehearsalInput{first, touch, nil}
	p := r.replay(t, closed, true)
	require(t, len(p.Intents) == 2 && p.Intents[0].Symbol == "BTC/USD" &&
		p.Intents[0].Deferred == "CRYPTO_MINIMUM" && p.Intents[1].Symbol == "GLD" &&
		p.Intents[1].Deferred == "NYSE_CLOSED", "missing closed-session holds", p)
	const trigger = `{"schema":"gelt.barbell.paper.breaker-latch.v1","latched_at_utc":"2025-07-02T20:00:00Z",` +
		`"reason":"account_equity","trigger_equity":"425.00","receipt_bar_utc":"2025-07-02T00:00:00Z","receipt_state":"active"}`
	latch := fmt.Appendf(nil, `{"trigger":%s,"sha256":"%s"}`, trigger, chaosSHA([]byte(trigger)))
	chaosFile(t, filepath.Join(r.journal, rehearsalLatch), latch)
	chaosFile(t, filepath.Join(r.journal, "cycle.json"), before)
	chaosFile(t, filepath.Join(r.journal, "paper.jsonl"), priorFills)

	// Restart one second before the open with a new active receipt and
	// recovered equity. The original trigger must remain byte-identical.
	pre := markedAccount(t, held, "2025-07-03T13:29:59Z", "90000.000000000", "426.00")
	p = r.replay(t, rehearsalInput{second, pre, nil}, true)
	require(t, len(p.Intents) == 2 && p.Intents[0].Deferred == "CRYPTO_MINIMUM" &&
		p.Intents[1].Deferred == "NYSE_CLOSED", "premature open", p)
	chaosFile(t, filepath.Join(r.journal, rehearsalLatch), latch)

	// The unlatched preview would still own both targets. In the shared
	// journal the identical account must instead sell both sleeves.
	open := markedAccount(t, held, openJuly3, "430880.000000000", "460.00")
	exit := rehearsalInput{second, open, nil}
	active := r.preview(t, exit)
	require(t, len(active.Intents) == 2 && active.Intents[0].Target.String() != "0.00" &&
		active.Intents[1].Target.String() != "0.00", "missing active rebound control", active)
	btc := expectedExit(t, second.bar, "crypto", "BTC/USD", "gtc", "0.000099750")
	gld := expectedExit(t, second.bar, "etf", "GLD", "day", "1.000000000")
	p = r.replay(t, exit, true, soakLookup(btc, 200), soakLookup(gld, 200))
	require(t, len(p.Intents) == 2 && reflect.DeepEqual(p.Intents[0].Order, &btc) &&
		reflect.DeepEqual(p.Intents[1].Order, &gld), "wrong next-open liquidation", p)
	chaosFile(t, filepath.Join(r.journal, rehearsalLatch), latch)
	batch := r.capture(t, exit, btc, gld)
	r.health(t, batch, nil, "BREAKER")
	r.settleExit(t, batch, priorFills, latch)
}

// Build the lookup oracle independently of the dry-run buy IDs.
func expectedExit(t *testing.T, bar, sleeve, symbol, tif, qty string) barbellpaper.Order {
	t.Helper()
	key := strings.Join([]string{bar, sleeve, symbol, "sell", chaosSHA([]byte("0.00"))}, "|")
	size, err := money.ParseWireDecimal(qty)
	check(t, err)
	return barbellpaper.Order{ID: "bb-" + chaosSHA([]byte(key))[:40], Symbol: symbol, Side: "sell",
		Type: "market", TIF: tif, Qty: &size}
}

func (r rehearsal) settleExit(t *testing.T, batch rehearsalBatch, prior, latch []byte) {
	t.Helper()
	btc, gld := batch.orders[0], batch.orders[1]
	open := batch.input.account
	remaining := money.MustParse(open.Positions[1].Qty).Sub(money.MustParse(btc.Qty.String()))
	require(t, remaining.Fixed(9) == rehearsalFloor, "protected BTC sold", remaining)
	price := money.MustParse(open.Positions[0].Price)
	afterFee := money.MustParse(btc.Qty.String()).Mul(money.Int(430880)).Mul(money.MustParse("0.9975"))
	cash := money.MustParse(open.Cash).Add(price).Add(afterFee)
	require(t, cash.String() == "459.8928293", "unexpected liquidation cash", cash)
	fills := []soakReply{
		rehearsalFill(btc, "filled", btc.Qty.String(), "430880", "25", 3),
		rehearsalFill(gld, "filled", "1", price.String(), "0", 4),
	}
	flat := rehearsalAccount{"2025-07-03T13:30:01Z", "459.89", cash.String(), []rehearsalPosition{
		{"BTC/USD", rehearsalFloor, rehearsalFloor, "430880.000000000"},
	}}
	// A snapshot short by one wire tick cannot discharge the latch.
	short := flat
	short.Positions = []rehearsalPosition{{"BTC/USD", "0.000207246", "0.000207246", "430880.000000000"}}
	bad := rehearsalInput{batch.input.forward, short, nil}
	args := append(bad.args(t), "--dry-run=false", "--mock-journal", r.journal,
		"--mock-replies", soakFile(t, "terminal.json", matrixJSON(t, fills)))
	r.invoke(t, "gelt-barbell-paper", 1, soakHold, args...)
	chaosFile(t, filepath.Join(r.journal, rehearsalLatch), latch)
	chaosFile(t, filepath.Join(r.journal, "paper.jsonl"), prior)

	p := r.replay(t, rehearsalInput{batch.input.forward, flat, nil}, true, fills...)
	require(t, len(p.Intents) == 0, "reentry during flatten", p)
	r.absent(t, rehearsalLatch, "crypto-buy.json", "etf-buy.json")
	ledger := r.read(t, "paper.jsonl")
	require(t, bytes.HasPrefix(ledger, prior) && bytes.Count(ledger, []byte{'\n'}) == 4, "lost or duplicated fills")
	drift := r.audit(t, batch, ledger[len(prior):], []string{"430880", price.String()})
	r.health(t, batch, drift, "")
	r.health(t, batch, drift, "OWNER_FLOOR")
}

// Compare the actual per-cycle fill log with independent expected prices,
// fees and identities. The ops drift schema uses the order key only. Verify
// strategy and bar before projecting those two observer-only fields away.
func (r rehearsal) audit(t *testing.T, batch rehearsalBatch, paper []byte, prices []string) []byte {
	t.Helper()
	var shadow []byte
	for i, o := range batch.orders {
		fee := "0"
		if o.Symbol == "BTC/USD" {
			fee = "25"
		}
		row := soakRow{"idempotency_key": o.ID, "strategy_id": rehearsalStrategy,
			"bar_utc": batch.input.forward.bar, "symbol": o.Symbol, "side": o.Side,
			"fill_price": prices[i], "fee_bps": fee}
		shadow = append(append(shadow, matrixJSON(t, row)...), '\n')
	}
	raw := r.invoke(t, "gelt-barbell-paper", 0, "", "--audit-paper-drift",
		soakFile(t, "shadow.jsonl", shadow), soakFile(t, "paper.jsonl", paper))
	var report observer.DriftAudit
	check(t, json.Unmarshal(raw, &report))
	require(t, !report.FailClosed && report.Matched == 2 && report.UnmatchedShadow == 0 &&
		len(report.Fills) == 2 && report.MedianAbsDriftBPS.String() == "0.000000000000", string(raw))
	for i := range report.Fills {
		fill := &report.Fills[i]
		require(t, fill.Key == batch.orders[i].ID && fill.Strategy == rehearsalStrategy &&
			fill.Bar == batch.input.forward.bar && fill.AbsFeeBPS.String() == "0.000000000000" &&
			fill.AbsFillBPS.String() == "0.000000000000", "unexpected fill", fill)
		fill.Strategy, fill.Bar = "", ""
	}
	return matrixJSON(t, report)
}

// Exercise the real read-only preflight and healthcheck using the supported
// now argument. The interpreter ignores ambient Python paths and site hooks.
// No unit, approval or credential file outside a temporary fixture is used.
const rehearsalAudit = `
import json, sys
sys.path.insert(0, sys.argv[1])
import preflight, healthcheck
result = preflight.run(["--state-dir", sys.argv[2]], healthcheck.audit, int(sys.argv[3]))
print(json.dumps(result, sort_keys=True, separators=(",", ":")))
sys.exit(int("reason" in result))
`

func (r rehearsal) health(t *testing.T, batch rehearsalBatch, drift []byte, reason string) {
	t.Helper()
	// preflight rejects group-writable ancestors. Place this private fixture
	// directly beneath sticky /tmp even on hosts with a shared build cache.
	state, err := os.MkdirTemp("/tmp", "capped-rehearsal-")
	check(t, err)
	t.Cleanup(func() { check(t, os.RemoveAll(state)) })
	journal := filepath.Join(state, "journal")
	check(t, os.Mkdir(journal, 0700))
	in := batch.input
	at, err := time.Parse(time.RFC3339, in.account.At)
	check(t, err)
	_, err = os.Lstat(filepath.Join(r.journal, rehearsalLatch))
	require(t, err == nil || os.IsNotExist(err), err)
	latched := err == nil
	require(t, latched == (reason == "BREAKER"), "incorrect latch in health packet", latched)
	// The snapshot and claims belong to the opening decision. A healthy
	// drift report can only be published after actual cycle confirmation.
	var record struct {
		Cycle struct {
			Confirmed time.Time `json:"confirmed_at"`
		} `json:"cycle"`
	}
	check(t, json.Unmarshal(r.read(t, "cycle.json"), &record))
	now := record.Cycle.Confirmed
	if latched {
		require(t, now.IsZero() && drift == nil, "unexpected exit settlement")
		now = at
		// The breaker refusal must precede drift processing.
		drift = []byte("{}")
	} else {
		require(t, now.After(at) && len(drift) > 0, "unconfirmed health snapshot")
	}
	put := func(dir, name string, data []byte) {
		t.Helper()
		path := matrixWrite(t, dir, name, data)
		stamp := at
		if name == "drift.json" || name == "journal.json" {
			stamp = now
		}
		check(t, os.Chtimes(path, stamp, stamp))
		chaosFile(t, path, data)
	}
	snapshot := in.account
	if reason == "OWNER_FLOOR" {
		snapshot.Positions = slices.Clone(snapshot.Positions)
		snapshot.Positions[1].Qty, snapshot.Positions[1].Available = "0.000306996", "0.000306996"
	}
	if reason == "SPREAD_SPIKE_VETO" {
		in.quotes = in.forward.quotes(t, snapshot.At, true)
	}
	account := matrixJSON(t, snapshot)
	manifest := soakRow{
		"origin": soakOrigin, "OwnerBTCFloor": rehearsalFloor,
		"tier3_locked": true, "route": "ROUTE_SHADOW_ONLY",
		"receipt_sha256": chaosSHA(in.forward.raw), "snapshot_sha256": chaosSHA(account),
	}
	put(state, "paper.env", nil)
	put(state, "receipt.json", in.forward.raw)
	put(state, "snapshot.json", account)
	if in.quotes != nil {
		put(state, "quotes.json", in.quotes)
		manifest["quotes_sha256"] = chaosSHA(in.quotes)
	}
	bound := matrixJSON(t, manifest)
	put(state, "manifest.json", bound)
	put(state, "OWNER_APPROVED", matrixJSON(t, soakRow{
		"packet": "SUPERVISED_PAPER_SOAK_2", "manifest_sha256": chaosSHA(bound),
		"approved_at": at.Add(-time.Minute).Format(time.RFC3339),
		"expires_at":  now.Add(time.Minute).Format(time.RFC3339),
	}))

	// Healthcheck consumes only the per-cycle copies of order and sleeve
	// claims. Never pass it a fabricated order or modify the replay journal.
	var names []string
	for name := range batch.claims {
		names = append(names, name)
	}
	slices.Sort(names)
	var inventory strings.Builder
	for _, name := range names {
		raw := batch.claims[name]
		if reason == "TORN_CLAIM" && name == "crypto-buy.json" {
			raw = raw[:len(raw)/2]
		}
		put(journal, name, raw)
		fmt.Fprintf(&inventory, "%s %s\n", name, chaosSHA(raw))
	}
	put(state, "drift.json", drift)
	put(state, "journal.json", matrixJSON(t, soakRow{
		"tier3_locked": true, "breaker_latched": latched,
		"heartbeat_utc": now.Format(time.RFC3339), "claims_utc": snapshot.At, "drift_utc": now.Format(time.RFC3339),
		"manifest_sha256": chaosSHA(bound), "drift_sha256": chaosSHA(drift),
		"journal_sha256": chaosSHA([]byte(inventory.String())),
	}))
	ops, err := filepath.Abs("../../ops/paper")
	check(t, err)
	cmd := exec.CommandContext(r.ctx, "python3", "-I", "-B", "-S", "-c", rehearsalAudit,
		ops, state, fmt.Sprint(now.Unix())) // #nosec G204 -- fixed offline audit and private state
	cmd.Dir = r.scratch
	cmd.Env = []string{"TZ=UTC", "HOME=" + r.scratch, "TMPDIR=" + r.scratch}
	out, err := cmd.CombinedOutput()
	check(t, r.ctx.Err())
	want, code := soakRow{"healthy": true}, 0
	if reason != "" {
		want, code = soakRow{"healthy": false, "reason": reason}, 1
	}
	require(t, cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == code &&
		bytes.Equal(out, append(matrixJSON(t, want), '\n')), "healthcheck", reason, err, string(out))
}

// This separate fixed-cap control isolates the $500 accounting boundary.
// The publisher rehearsal above continues to use its actual InvVol caps.
func TestCappedCoreLargeAccountRehearsal(t *testing.T) {
	dir := matrixDir(t)
	info, ok := debug.ReadBuildInfo()
	race := ok && slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
	buildSoakCommands(t, dir, race)
	const budget = 5 * time.Second
	start := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), start.Add(budget))
	defer cancel()
	r := rehearsal{
		soakCommands: soakCommands{chaosCLI: chaosCLI{ctx: ctx, scratch: matrixDir(t)}, dir: dir},
		journal:      matrixDir(t),
	}
	r.largeAccount(t)
	elapsed := time.Since(start)
	t.Logf("synthetic $100k sleeve excluding builds: %s (race=%t)", elapsed, race)
	require(t, elapsed < budget && ctx.Err() == nil, "large-account deadline", elapsed, ctx.Err())
}

type sleeveCycle struct {
	account rehearsalAccount
	ledger  barbellpaper.SleeveBudget
}

func (s sleeveCycle) args(t *testing.T) []string {
	t.Helper()
	day, first, fund := "02", "04-03", "04-04"
	if strings.HasPrefix(s.account.At, "2025-07-03") {
		day, first, fund = "03", "04-04", "04-07"
	}
	receipt := fmt.Sprintf(`{"schema":"gelt.barbell.forward.v1","crypto_tape_sha256":"%s","etf_tape_sha256":"%s",
"strategy":"%s","mode":"invvol","state":"active","as_of":"2025-07-%sT00:00:00Z",
"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","equity":"500.00",
"reserve_cash":"50.00","etf_cap":"225.00","crypto_cap":"225.00","max_dd_pct":"0.000000","breaker_trips":0,
"etf_held":"GLD","crypto_held":"BTC/USD","bars_processed":90,"etf_bars_processed":60,
"crypto_first_date":"2025-%sT00:00:00Z","etf_first_date":"2025-%sT00:00:00Z"}`,
		strings.Repeat("1", 64), strings.Repeat("2", 64), rehearsalStrategy, day, first, fund)
	return []string{"--forward", soakFile(t, "receipt.json", []byte(receipt)),
		"--snapshot", soakFile(t, "snapshot.json", matrixJSON(t, s.account)),
		"--sleeve-budget", soakFile(t, "sleeve-budget.json", matrixJSON(t, s.ledger))}
}

// The only permitted replies are successful lookups of the original IDs.
// An externally pending cancellation is unresolved until a later terminal
// observation. The fixture never requests a broker mutation.
func (r rehearsal) sleeveReplay(t *testing.T, s sleeveCycle, hold bool, replies ...soakReply) barbellpaper.Plan {
	t.Helper()
	for _, reply := range replies {
		require(t, reply.Status == 200 && strings.HasPrefix(reply.URL,
			soakOrigin+"/v2/orders:by_client_order_id?client_order_id=bb-"), "unexpected fixture", reply.URL)
	}
	args := append(s.args(t), "--dry-run=false", "--mock-journal", r.journal,
		"--mock-replies", soakFile(t, "lookups.json", matrixJSON(t, replies)))
	code, diagnostic := 0, ""
	if hold {
		code, diagnostic = 1, soakHold
	}
	raw := r.invoke(t, "gelt-barbell-paper", code, diagnostic, args...)
	var result struct {
		Plan barbellpaper.Plan `json:"plan"`
		Mock map[string]string `json:"mock_results"`
	}
	check(t, json.Unmarshal(raw, &result))
	p := result.Plan
	require(t, p.Locked && p.Origin == soakOrigin && p.Sleeve != nil &&
		p.At.Format(time.RFC3339) == s.account.At, "unbound sleeve", p)
	want := map[string]string{}
	for _, i := range p.Intents {
		if p.Breaker {
			require(t, i.Priority && i.Target.String() == "0.00" &&
				(i.Order == nil || i.Order.Side == "sell"), "breaker entry", i)
		}
		if i.Order != nil {
			want[i.Order.ID] = "existing"
			if hold {
				want[i.Order.ID] = "hold"
			}
		}
	}
	require(t, reflect.DeepEqual(result.Mock, want), "unproved order", result.Mock)
	return p
}

func (r rehearsal) largeAccount(t *testing.T) {
	t.Helper()
	owner := rehearsalPosition{"BTC/USD", rehearsalFloor, rehearsalFloor, "100000.000000000"}
	entry := sleeveCycle{
		rehearsalAccount{openJuly2, "99999.75", "99989.60", []rehearsalPosition{owner}},
		barbellpaper.SleeveBudget{InitialUSD: "500.00", RealizedPnLUSD: "0.00",
			FeesPaidUSD: "0.00", Positions: []barbellpaper.SleevePosition{}},
	}
	var preview barbellpaper.Plan
	check(t, json.Unmarshal(r.invoke(t, "gelt-barbell-paper", 0, "", entry.args(t)...), &preview))
	require(t, !preview.Breaker && preview.Sleeve != nil && preview.Sleeve.VirtualEquity == "500.00" &&
		preview.Sleeve.MarketValueUSD == "0.00" && preview.Remaining.String() == "50.00" &&
		len(preview.Intents) == 2, "large account leaked into sleeve", preview)
	for j, symbol := range []string{"GLD", "BTC/USD"} {
		o := preview.Intents[j].Order
		require(t, o != nil && o.Symbol == symbol && o.Side == "buy" && o.Notional != nil &&
			o.Notional.String() == "225.00", "wrong entry", o)
	}
	gld, btc := *preview.Intents[0].Order, *preview.Intents[1].Order
	p := r.sleeveReplay(t, entry, false, soakLookup(gld, 200), soakLookup(btc, 200))
	require(t, reflect.DeepEqual(p, preview), "preview differs from replay", p)
	r.absent(t, rehearsalLatch, "paper.jsonl")
	stockClaim, coinClaim := r.read(t, "etf-buy.json"), r.read(t, "crypto-buy.json")

	// Partial fills cost $200 per leg. The BTC fee consumes 0.000005
	// units. GLD loses $74.51 and the base fee accounts for the other $0.50.
	loss := sleeveCycle{
		rehearsalAccount{closeJuly2, "99924.74", "99589.60", []rehearsalPosition{
			{"GLD", "1.000000000", "1.000000000", "125.490000000"},
			{"BTC/USD", "0.002202247", "0.002202247", "100000.000000000"},
		}},
		barbellpaper.SleeveBudget{RealizedPnLUSD: "0.00", FeesPaidUSD: "0.50",
			Positions: []barbellpaper.SleevePosition{
				{Symbol: "GLD", Qty: "1", CostBasisUSD: "200.00"},
				{Symbol: "BTC/USD", Qty: "0.001995", CostBasisUSD: "199.50"},
			}},
	}
	buys := func(status string) []soakReply {
		return []soakReply{rehearsalFill(gld, status, "1", "200", "0", 1),
			rehearsalFill(btc, status, "0.002", "100000", "25", 2)}
	}
	p = r.sleeveReplay(t, loss, true, buys("pending_cancel")...)
	require(t, p.Breaker && p.Sleeve.VirtualEquity == "424.99" && p.Sleeve.VirtualCash == "100.00" &&
		len(p.Intents) == 2 && p.Intents[1].Deferred == "NYSE_CLOSED", "missing off-hours stop", p)
	latch := r.read(t, rehearsalLatch)
	require(t, bytes.Contains(latch, []byte(`"trigger_equity":"424.99"`)), "wrong latch", string(latch))
	chaosFile(t, filepath.Join(r.journal, "etf-buy.json"), stockClaim)
	chaosFile(t, filepath.Join(r.journal, "crypto-buy.json"), coinClaim)
	r.absent(t, "paper.jsonl")

	// Both cancellations now have terminal evidence. Only BTC can exit.
	loss.account.At = "2025-07-02T20:00:01Z"
	sellBTC := expectedExit(t, "2025-07-02T00:00:00Z", "crypto", "BTC/USD", "gtc", "0.001995000")
	p = r.sleeveReplay(t, loss, false, append(buys("canceled"), soakLookup(sellBTC, 200))...)
	require(t, p.Breaker && len(p.Intents) == 2 && reflect.DeepEqual(p.Intents[0].Order, &sellBTC) &&
		p.Intents[1].Deferred == "NYSE_CLOSED", "unexpected off-hours exit", p)
	r.absent(t, "etf-buy.json", "crypto-buy.json")
	require(t, bytes.Count(r.read(t, "paper.jsonl"), []byte{'\n'}) == 2, "lost partial fills")
	chaosFile(t, filepath.Join(r.journal, rehearsalLatch), latch)

	// At the next open only the owner floor remains in BTC. A rebound
	// above $425 cannot enable a new entry before GLD has settled.
	reopen := sleeveCycle{
		rehearsalAccount{openJuly3, "99958.75", "99788.60125", []rehearsalPosition{
			{"GLD", "1.000000000", "1.000000000", "160.000000000"}, owner,
		}},
		barbellpaper.SleeveBudget{RealizedPnLUSD: "0.00", FeesPaidUSD: "0.99875",
			Positions: loss.ledger.Positions[:1]},
	}
	sellGLD := expectedExit(t, "2025-07-03T00:00:00Z", "etf", "GLD", "day", "1.000000000")
	p = r.sleeveReplay(t, reopen, false, rehearsalFill(sellBTC, "filled", "0.001995", "100000", "25", 3),
		soakLookup(sellGLD, 200))
	require(t, p.Breaker && p.Sleeve.VirtualEquity == "459.00125" && len(p.Intents) == 1 &&
		reflect.DeepEqual(p.Intents[0].Order, &sellGLD), "lost latch on rebound", p)
	chaosFile(t, filepath.Join(r.journal, rehearsalLatch), latch)

	flat := entry
	flat.account.At, flat.account.Equity, flat.account.Cash = "2025-07-03T13:30:01Z", "99958.75", "99948.60125"
	flat.ledger.RealizedPnLUSD, flat.ledger.FeesPaidUSD = "-40.00", "0.99875"
	p = r.sleeveReplay(t, flat, false, rehearsalFill(sellGLD, "filled", "1", "160", "0", 4))
	require(t, p.Breaker && len(p.Intents) == 0 && p.Sleeve.VirtualCash == "459.00125" &&
		p.Sleeve.MarketValueUSD == "0.00" && bytes.Count(r.read(t, "paper.jsonl"), []byte{'\n'}) == 4,
		"settlement failed", p)
	r.absent(t, rehearsalLatch, "etf-buy.json", "crypto-buy.json")
}
