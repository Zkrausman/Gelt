//go:build linux

package chaos_soak

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/store"
)

var floor663 = money.MustParse("0.000207247")

func day663(i int) time.Time { return time.Date(2025, 2, 3+i, 0, 0, 0, 0, time.UTC) }

func encode663(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	check(t, err)
	return raw
}

// Use the checked-in policy and real lifecycle journal for the two allocations.
// The replay export supplies invented eligibility evidence, never a stage grant.
func decide663(t *testing.T, dir string, day int, now time.Time, breach bool) (int, error) {
	t.Helper()
	policy := fixtureBytes(t, "../../cmd/gelt-lifecycle", "capital.small500.json")
	var books, evidence []map[string]any
	for _, id := range []string{"btc", "eth"} {
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
		equity, drawdown := "500", "0"
		if breach && id == "btc" {
			equity, drawdown = "350", "0.30"
		}
		symbol := map[string]string{"btc": "BTC/USD", "eth": "ETH/USD"}[id]
		books = append(books, map[string]any{"strategy_id": id, "mode": "replay", "Config": key,
			"trade_from": day663(-90), "bar_ts": day663(day), "Bars": 91 + day, "Freshness": "current",
			"Initial": "500", "Peak": "500", "Equity": equity, "Drawdown": drawdown,
			"Legs": []map[string]string{{"Symbol": symbol}}})
		evidence = append(evidence, map[string]any{"strategy_id": id, "mode": "replay", "rule_digest": key,
			"bar_ts": day663(day), "oos_days": 90, "closed_trades": 15, "shadow_forward_days": 7 + day,
			"shadow_trades": 15, "net_expectancy_bps_2x": "160", "max_pairwise_corr": "0.1",
			"realized_slippage_bps": "5", "modeled_slippage_bps": "5"})
	}
	fleet := map[string]any{"Schema": "gelt.synthetic.replay.v1", "Fleet": books,
		"Source": map[string]string{"Mode": "replay", "SHA256": fmt.Sprintf("%x", sha256.Sum256([]byte("invented-663")))}}
	return lifecycle.Run(dir, policy, encode663(t, fleet), encode663(t, evidence), now)
}

func snapshot663(t *testing.T, dir string, day int, now time.Time, breach bool) lifecycle.Snapshot {
	t.Helper()
	n, err := decide663(t, dir, day, now, breach)
	check(t, err)
	s := lockedSnapshot(t, dir)
	if n != 2 || s.Capital == nil || *s.Capital != lifecycle.Small500() || len(s.Recent) < 2 {
		t.Fatal("missing locked Small500 decisions", n, s)
	}
	return s
}

func TestSmall500ClockSkew(t *testing.T) {
	for _, skew := range []time.Duration{24*time.Hour + time.Second, -time.Second} {
		t.Run(skew.String(), func(t *testing.T) {
			frozen := snapshot663(t, t.TempDir(), 1, day663(1).Add(skew), false)
			for _, r := range frozen.Recent {
				if r.Reason != "PROMOTION_FROZEN_STALE_FEED" || r.Metrics["stale"] != "1" || r.To != "shadow_active" || !frozen.Allocations[r.ID].IsZero() {
					t.Fatal("promoted on skew", r)
				}
			}
			dir := t.TempDir()
			funded := snapshot663(t, dir, 0, day663(0), false)
			if funded.Stages["btc"] != "paper_allocated" || funded.Stages["eth"] != "paper_allocated" {
				t.Fatal("missing eligible control")
			}
			stopped := snapshot663(t, dir, 1, day663(1).Add(skew), true)
			r := stopped.Recent[2]
			if r.ID != "btc" || r.Metrics["stale"] != "1" || r.Reason != "DRAWDOWN_BREACH" || r.To != "demoted" ||
				!stopped.Allocations["btc"].IsZero() || stopped.Stages["eth"] != "paper_allocated" {
				t.Fatal("skew suppressed safety or contaminated peer", stopped)
			}
		})
	}
}

func TestSmall500JournalFaults(t *testing.T) {
	for _, fault := range []string{"corrupt", "truncate", "checksum"} {
		t.Run(fault, func(t *testing.T) {
			dir, sibling := t.TempDir(), t.TempDir()
			for _, d := range []string{dir, sibling} {
				snapshot663(t, d, 0, day663(0), false)
			}
			name := "receipts.jsonl"
			if fault == "checksum" {
				name = "binding.json"
			}
			good := fixtureBytes(t, dir, name)
			bad := bytes.Clone(good)
			switch fault {
			case "corrupt":
				bad[0] = '!'
			case "truncate":
				bad = bad[:bytes.IndexByte(bad, '\n')+1] // complete checkpointed receipt removed
			case "checksum":
				var pin map[string]json.RawMessage
				check(t, json.Unmarshal(good, &pin))
				pin["Hash"] = encode663(t, fmt.Sprintf("%064d", 0))
				bad = encode663(t, pin)
			}
			path := filepath.Join(dir, name)
			check(t, os.WriteFile(path, bad, 0600))
			before := map[string][]byte{}
			for _, file := range []string{"binding.json", "receipts.jsonl", "snapshot.json", "alerts.jsonl"} {
				before[file] = fixtureBytes(t, dir, file)
			}
			if n, err := decide663(t, dir, 1, day663(1), false); err == nil || n != 0 {
				t.Fatal("accepted damaged commit", n, err)
			}
			snapshot663(t, sibling, 1, day663(1), false)
			for file, raw := range before {
				if !bytes.Equal(raw, fixtureBytes(t, dir, file)) {
					t.Fatal("rewrote damaged generation", file)
				}
			}
			// Explicit test repair only. The reader has no rewind authority.
			check(t, os.WriteFile(path, good, 0600))
			snapshot663(t, dir, 1, day663(1), false)
			// A HOLD emits no alerts. Preserve the original wall-clock audit.
			if !bytes.Equal(before["alerts.jsonl"], fixtureBytes(t, dir, "alerts.jsonl")) {
				t.Fatal("recovery duplicated or revised prior alerts")
			}
			for _, file := range []string{"binding.json", "receipts.jsonl", "snapshot.json"} {
				if !bytes.Equal(fixtureBytes(t, dir, file), fixtureBytes(t, sibling, file)) {
					t.Fatal("recovery diverged", file)
				}
			}
		})
	}
}

func close663(t *testing.T, book *router.PaperBook, dir string, day int, btc string, lookup func(router.PaperIntent) router.PaperFill) router.PaperClose {
	t.Helper()
	s := snapshot663(t, dir, day, day663(day), false)
	marks := map[string]router.PaperMark{"btc": {Symbol: "BTC/USD", Price: money.MustParse(btc)}, "eth": {Symbol: "ETH/USD", Price: money.Int(225)}}
	if day == 0 {
		unlocked := s
		unlocked.Locked = false
		_, err := book.Advance(unlocked, marks, func(i router.PaperIntent) router.PaperFill {
			t.Fatal("unlocked snapshot reached settlement", i)
			return router.PaperFill{}
		})
		if !errors.Is(err, lifecycle.ErrTier3) {
			t.Fatal("missing Tier 3 refusal", err)
		}
	}
	out, err := book.Advance(s, marks, lookup)
	check(t, err)
	if out.Risk == nil || out.Risk.Cash.Sub(out.Risk.Reserved).Cmp(money.Int(50)) < 0 ||
		out.Inventory["BTC"] != floor663.Add(out.Sleeves["btc"].Units) || out.Inventory["ETH"] != out.Sleeves["eth"].Units {
		t.Fatal("unassigned inventory or cash reserve moved", out)
	}
	return out
}

func fill663(i router.PaperIntent, status string, qty, price, fee, available money.Decimal) router.PaperFill {
	f := router.PaperFill{PaperIntent: i, Account: "synthetic-paper", Status: status, Filled: &qty, Fee: &fee, Available: &available, FeeAsset: "USD"}
	if !qty.IsZero() {
		f.Price = &price
	}
	if i.Side == "buy" {
		f.FeeAsset = i.Symbol[:3]
	}
	return f
}

func TestSmall500PartialAndRejected(t *testing.T) {
	dir := t.TempDir()
	var book router.PaperBook
	d := money.MustParse
	zero := money.Int(0)
	var pending, rejected router.PaperIntent
	lookup := func(i router.PaperIntent) router.PaperFill {
		if i.Side != "buy" || i.Qty != money.Int(1) {
			t.Fatal("unexpected entry", i)
		}
		if i.Symbol == "ETH/USD" {
			rejected = i
			return fill663(i, "rejected", zero, zero, zero, zero)
		}
		pending = i
		return fill663(i, "partially_filled", d("0.51"), money.Int(225), d("0.01"), floor663.Add(d("0.5")))
	}
	out := close663(t, &book, dir, 0, "225", lookup)
	if out.Sleeves["btc"].Pending == nil || *out.Sleeves["btc"].Pending != pending || out.Risk.Reserved != money.Int(225) ||
		out.Fills[rejected.ClientID].Status != "rejected" || !out.Sleeves["eth"].Units.IsZero() || !out.Sleeves["eth"].CashDelta.IsZero() ||
		!out.Sleeves["btc"].Units.IsZero() || out.Sleeves["eth"].Pending != nil || len(out.Fills) != 1 ||
		out.Risk.Cash != money.Int(500) || out.Risk.Equity != money.Int(500) {
		t.Fatal("nonterminal evidence settled", out)
	}

	// Terminal partial buy costs 114.75 for 0.5 net BTC. Each partial
	// sale releases its proportional basis. The sibling never receives units.
	assertBook := func(out router.PaperClose, qty, mark, basis, realized, unrealized string) {
		t.Helper()
		cash := out.Risk.Cash
		value := d(qty).Mul(d(mark))
		if out.Sleeves["btc"].Units != d(qty) || !out.Sleeves["eth"].Units.IsZero() || !out.Sleeves["eth"].CashDelta.IsZero() ||
			!out.Risk.Reserved.IsZero() || cash != money.Int(500).Add(out.Sleeves["btc"].CashDelta) ||
			cash.Add(d(basis)) != money.Int(500).Add(d(realized)) || value.Sub(d(basis)) != d(unrealized) ||
			cash.Add(value) != out.Risk.Equity || out.Risk.Equity != money.Int(500).Add(d(realized)).Add(d(unrealized)) {
			t.Fatal("exact conservation failure", out)
		}
	}
	out = close663(t, &book, dir, 1, "240", func(i router.PaperIntent) router.PaperFill {
		if i == pending {
			return fill663(i, "canceled", d("0.51"), money.Int(225), d("0.01"), floor663.Add(d("0.5")))
		}
		if i.Side != "sell" || i.Symbol != "BTC/USD" || i.Qty != d("0.5") {
			t.Fatal(i)
		}
		return fill663(i, "canceled", d("0.2"), money.Int(240), d("0.1"), floor663.Add(d("0.3")))
	})
	if len(out.Fills) != 2 || !out.Sleeves["btc"].Flatten {
		t.Fatal("partial exit lost", out)
	}
	assertBook(out, "0.3", "240", "68.85", "2", "3.15")
	out = close663(t, &book, dir, 2, "250", func(i router.PaperIntent) router.PaperFill {
		if i.Side != "sell" || i.Symbol != "BTC/USD" || i.Qty != d("0.3") {
			t.Fatal(i)
		}
		return fill663(i, "filled", i.Qty, money.Int(250), d("0.1"), floor663)
	})
	assertBook(out, "0", "250", "0", "8.05", "0")
}

func TestSmall500Breaker(t *testing.T) {
	for _, price := range []string{"150.000000000000000001", "150", "149.999999999999999999"} {
		t.Run(price, func(t *testing.T) {
			var book router.PaperBook
			dir := t.TempDir()
			one, zero := money.Int(1), money.Int(0)
			out := close663(t, &book, dir, 0, "225", func(i router.PaperIntent) router.PaperFill {
				if i.Side != "buy" || i.Qty != one {
					t.Fatal(i)
				}
				available := one
				if i.Symbol == "BTC/USD" {
					available = available.Add(floor663)
				}
				return fill663(i, "filled", i.Qty, money.Int(225), zero, available)
			})
			if out.Risk.Halted || out.Risk.Equity != money.Int(500) || out.Risk.Cash != money.Int(50) ||
				out.Sleeves["btc"].Units != one || out.Sleeves["eth"].Units != one {
				t.Fatal("not fully funded", out)
			}
			mark := money.MustParse(price)
			want := mark.Add(money.Int(275))
			halt := want.Cmp(money.Int(425)) <= 0
			out = close663(t, &book, dir, 1, price, func(i router.PaperIntent) router.PaperFill {
				if !halt || i.Side != "sell" || i.Qty != one {
					t.Fatal("unexpected intent at boundary", i)
				}
				if i.Symbol == "BTC/USD" {
					return fill663(i, "filled", one, mark, zero, floor663)
				}
				return fill663(i, "filled", one, money.Int(225), zero, zero)
			})
			if out.Risk.Halted != halt || out.Risk.Equity != want {
				t.Fatal("incorrect breaker", out.Risk)
			}
			if !halt {
				if len(out.Fills) != 0 || out.Risk.Cash != money.Int(50) {
					t.Fatal("premature exit")
				}
				return
			}
			if out.Risk.Cash != want || out.Risk.Equity != want || !out.Risk.Halted || !out.Risk.Reserved.IsZero() ||
				out.Inventory["BTC"] != floor663 || !out.Inventory["ETH"].IsZero() || len(out.Fills) != 2 {
				t.Fatal("incomplete flatten", out)
			}
			for day := 2; day <= 4; day++ {
				out = close663(t, &book, dir, day, "225", func(i router.PaperIntent) router.PaperFill {
					t.Fatal("new entry after breaker", i)
					return router.PaperFill{}
				})
				if !out.Risk.Halted || out.Risk.Cash != want || out.Inventory["BTC"] != floor663 || len(out.Fills) != 0 {
					t.Fatal("halt reset", out)
				}
			}
		})
	}
}

const pair663 = `{"schema":"crypto-rules/v5.2","symbols":["SOL/USD","BTC/USD"],"feature":"pairs_spread_reversion","vol_cap_bps":0,"venue":"alpaca","timeframe":"1d","position":"LONG","cash":"zero","window":2,"sizing":"rv20","target_vol_bps":10000,"stop":"atr_trail","atr_period":4,"atr_mult_bps":100000,"band_mult_bps":5000,"top_k":0}`

func journal663(t *testing.T, dir string) []byte {
	t.Helper()
	lockedSnapshot(t, filepath.Join(dir, "forward", "current"))
	db, err := store.OpenFleetStore((&url.URL{Scheme: "file", Path: filepath.Join(dir, "forward", "fleet.db"), RawQuery: "mode=ro"}).String())
	check(t, err)
	defer func() { check(t, db.Close()) }()
	check(t, db.VerifyIntegrity(t.Context()))
	var b bytes.Buffer
	check(t, db.ExportJSONL(t.Context(), &b))
	return b.Bytes()
}

func TestSmall500V52GapRestart(t *testing.T) {
	// The spine has its own fixed simulation policy. Use a $500 starting
	// balance per book here and exercise the shared capital policy separately.
	rng := rand.New(rand.NewPCG(663, 52)) // #nosec G404 -- reproducible synthetic faults
	gap := 22 + 2*rng.IntN(3)
	o := shadowfleet.Options{Mode: "live-forward", Dir: t.TempDir(), Manifests: t.TempDir(), Tape: filepath.Join(t.TempDir(), "input.json")}
	for _, id := range []string{"pair", "peer"} {
		packet := pair663
		if id == "peer" {
			packet = strings.NewReplacer("SOL/USD", "ETH/USD", "BTC/USD", "LTC/USD").Replace(packet)
		}
		raw := fmt.Appendf(nil, `{"version":1,"strategy_id":"%s","fee_bps":25,"slippage_bps":5,"starting_cash":"500","rules":[%s]}`, id, packet)
		check(t, os.WriteFile(filepath.Join(o.Manifests, id+".json"), raw, 0600))
	}
	type frame struct {
		At   time.Time        `json:"as_of"`
		Bars []map[string]any `json:"bars"`
	}
	var frames []frame
	for i := range gap + 4 {
		f := frame{At: day663(i + 1)}
		for j, symbol := range []string{"BTC/USD", "SOL/USD", "ETH/USD", "LTC/USD"} {
			p := 99 + 2*((i+j)%2)
			f.Bars = append(f.Bars, map[string]any{"Symbol": symbol, "T": day663(i), "Closed": true, "Timeframe": "1d", "O": "100", "H": "101", "L": "99", "C": fmt.Sprint(p), "V": "100"})
		}
		frames = append(frames, f)
	}
	run := func(batch []frame, reject bool) wiring.Result {
		t.Helper()
		check(t, os.WriteFile(o.Tape, encode663(t, batch), 0600))
		result, err := wiring.Forward(t.Context(), o)
		if reject != (err != nil) {
			t.Fatalf("reject=%v err=%v", reject, err)
		}
		return result
	}
	start := run(frames[:gap], false)
	if len(start.States) != 2 {
		t.Fatal("missing peer")
	}
	for _, s := range start.States {
		if len(s.Legs) != 2 || s.Legs[0].Qty.Sign()+s.Legs[1].Qty.Sign() != 1 {
			t.Fatal("fault needs open risk", s.ID, s.Bars)
		}
	}
	before := journal663(t, o.Dir)
	missing := frames[gap]
	missing.Bars = missing.Bars[1:]
	for _, batch := range [][]frame{{missing}, frames[gap+1:]} {
		run(batch, true)
		if !bytes.Equal(before, journal663(t, o.Dir)) {
			t.Fatal("crossed gap or mutated peer")
		}
	}
	run(frames[gap-1:], false)
	repaired := journal663(t, o.Dir)
	run(frames[gap-1:], false)
	if !bytes.Equal(repaired, journal663(t, o.Dir)) {
		t.Fatal("duplicate retry advanced state")
	}
	o.Dir = t.TempDir()
	run(frames, false)
	if !bytes.Equal(repaired, journal663(t, o.Dir)) {
		t.Fatal("repaired journal differs from uninterrupted control")
	}
	seen := map[string]bool{}
	for line := range bytes.Lines(repaired) {
		var r struct {
			Table string
			ID    string `json:"strategy_id"`
			Data  string `json:"metrics_json"`
		}
		check(t, json.Unmarshal(line, &r))
		if r.Table != "lifecycle_receipts" {
			continue
		}
		var rec struct {
			State   shadowfleet.State
			Metrics map[string]string
		}
		check(t, json.Unmarshal([]byte(r.Data), &rec))
		key := r.ID + "/" + rec.Metrics["bar_unix"]
		if seen[key] || rec.State.ID != r.ID || rec.Metrics["bar_unix"] != fmt.Sprint(rec.State.Last.Unix()) {
			t.Fatal("duplicate or misbound receipt", key)
		}
		seen[key] = true
	}
	for i := range frames {
		for _, id := range []string{"pair", "peer"} {
			if !seen[fmt.Sprintf("%s/%d", id, day663(i).Unix())] {
				t.Fatal("lost receipt", id, i)
			}
		}
	}
}

// Per-book replay ledgers have a finer isolation boundary than the shared
// lifecycle checkpoint. Damage a complete record, never an uncommitted tail.
func TestSmall500ReplayQuarantine(t *testing.T) {
	o := shadowfleet.Options{Mode: "replay", Manifests: t.TempDir(), Dir: t.TempDir(), Tape: filepath.Join(t.TempDir(), "bars.json")}
	for _, file := range []string{"btc.json", "eth.json"} {
		raw := fixtureBytes(t, "../shadow_e2e/testdata/manifests", file)
		check(t, os.WriteFile(filepath.Join(o.Manifests, file), bytes.Replace(raw, []byte(`"10000"`), []byte(`"500"`), 1), 0600))
	}
	rng := rand.New(rand.NewPCG(663, 3)) // #nosec G404 -- deterministic damage schedule
	var bars []shadowfleet.Bar
	for i := range 13 {
		for _, symbol := range []string{"BTC/USD", "ETH/USD"} {
			p := fmt.Sprint(100 + i + rng.IntN(3))
			bars = append(bars, shadowfleet.Bar{T: day663(i), Symbol: symbol, O: p, H: p, L: p, C: p, V: "10"})
		}
	}
	check(t, os.WriteFile(o.Tape, encode663(t, bars), 0600))
	baseline, err := shadowfleet.Run(t.Context(), o)
	check(t, err)
	if len(baseline) != 2 || baseline[0].ID != "btc-short-window" || baseline[1].ID != "eth-short-window" ||
		baseline[1].Bars != 13 || baseline[1].Freshness != "current" {
		t.Fatal("invalid isolation control")
	}
	file := baseline[0].ID + ".jsonl"
	peer := baseline[1].ID + ".jsonl"
	// The source pin binds the whole tape. Seed a separate interrupted
	// generation after 12 complete commits, with one day still to process.
	control := o.Dir
	o.Dir = t.TempDir()
	const pin = "fleet.source.json"
	check(t, os.WriteFile(filepath.Join(o.Dir, pin), fixtureBytes(t, control, pin), 0600))
	prefix := func(name string) []byte {
		t.Helper()
		lines := bytes.SplitAfter(fixtureBytes(t, control, name), []byte("\n"))
		if len(lines) != 14 || len(lines[13]) != 0 {
			t.Fatal("incomplete control ledger", name)
		}
		return bytes.Join(lines[:12], nil)
	}
	check(t, os.WriteFile(filepath.Join(o.Dir, peer), prefix(peer), 0600))
	lines := bytes.Split(prefix(file), []byte("\n"))
	index := 1 + rng.IntN(10)
	var record map[string]json.RawMessage
	check(t, json.Unmarshal(lines[index], &record))
	record["StateHash"] = encode663(t, strings.Repeat("0", 64))
	lines[index] = encode663(t, record)
	bad := bytes.Join(lines, []byte("\n"))
	check(t, os.WriteFile(filepath.Join(o.Dir, file), bad, 0600))
	for attempt := range 2 {
		got, err := shadowfleet.Run(t.Context(), o)
		check(t, err)
		if len(got) != 2 || got[0].Freshness != "halted" || got[0].Bars != index || got[1].Freshness != "current" ||
			got[1].Bars != 13 || !got[1].Last.Equal(day663(12)) || !bytes.Equal(encode663(t, got[1]), encode663(t, baseline[1])) ||
			!bytes.Equal(fixtureBytes(t, o.Dir, peer), fixtureBytes(t, control, peer)) || !bytes.Equal(fixtureBytes(t, o.Dir, file), bad) {
			t.Fatal("expected isolated halt and exactly one healthy append across retries", attempt)
		}
	}
}
