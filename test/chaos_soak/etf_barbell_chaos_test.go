//go:build linux

package chaos_soak

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/etfshadow"
	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
)

func shadow687(t *testing.T) etfshadow.Tape {
	t.Helper()
	asOf := time.Date(2025, 7, 15, 22, 0, 0, 0, time.UTC)
	days, err := etfshadow.Sessions(asOf)
	check(t, err)
	v := etfshadow.Tape{AsOf: asOf, Calendar: etfshadow.Calendar, Tier3Locked: true,
		Route: etfshadow.Route, Bars: map[string][]etfshadow.Bar{}}
	for _, symbol := range etfshadow.Symbols() {
		for _, at := range days {
			v.Bars[symbol] = append(v.Bars[symbol], etfshadow.Bar{
				At: at, Open: money.Int(100), Close: money.Int(100),
			})
		}
	}
	return v
}

func TestETF687Calendar(t *testing.T) {
	v := shadow687(t)
	books, err := etfshadow.Simulate(v, v.AsOf)
	check(t, err)
	if len(books) != 6 {
		t.Fatal("missing control books")
	}
	for _, fault := range []string{"missing calendar", "interior gap", "reverse", "duplicate", "stale end"} {
		t.Run(fault, func(t *testing.T) {
			v := shadow687(t)
			rows := v.Bars["GLD"]
			switch fault {
			case "missing calendar":
				v.Calendar = ""
			case "interior gap":
				v.Bars["GLD"] = slices.Delete(rows, 60, 61)
			case "reverse":
				rows[60], rows[61] = rows[61], rows[60]
			case "duplicate":
				rows[61].At = rows[60].At
			case "stale end":
				v.Bars["GLD"] = rows[:len(rows)-1]
			}
			if got, err := etfshadow.Simulate(v, v.AsOf); err == nil || len(got) != 0 {
				t.Fatalf("invalid history returned %d books, err=%v", len(got), err)
			}
		})
	}
}

// readForward is private to package main. Exercise the real offline publisher
// twice on a valid tape before faulting its existing canonical ledger.
func TestETF687Forward(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ledger")
	check(t, os.Mkdir(dir, 0700))
	bin := filepath.Join(root, "shadow")
	build := exec.CommandContext(t.Context(), "go",
		"build", "-p", "2", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w", "-o", bin, "./cmd/gelt-shadow-fleet") // #nosec G204 -- fixed local package and temporary output
	build.Dir = "../.."
	build.Env = []string{"GOPROXY=off", "GOSUMDB=off", "GOWORK=off", "GOENV=off", "GOTOOLCHAIN=local", "GOMAXPROCS=2"}
	for _, key := range []string{"PATH", "HOME", "GOCACHE", "GOMODCACHE", "GOPATH", "GOTMPDIR"} {
		if value := os.Getenv(key); value != "" {
			build.Env = append(build.Env, key+"="+value)
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("offline build: %v: %s", err, out)
	}
	input := filepath.Join(dir, "synthetic.json")
	const name = "etf.forward.json"
	ledger := filepath.Join(dir, name)
	raw := encode663(t, shadow687(t))
	check(t, os.WriteFile(input, raw, 0600))
	run := func(success bool) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin, "-op", "simulate-etf-shadow", "-tape", input, "-out", dir) // #nosec G204 -- test-built offline binary and synthetic paths
		cmd.Env = []string{"TZ=UTC"}
		out, err := cmd.Output()
		if success {
			check(t, err)
			return out
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(out) != 0 ||
			!bytes.Contains(exit.Stderr, []byte("unsafe or invalid collector tape")) {
			t.Fatalf("expected operator refusal without receipt, got %v %q", err, out)
		}
		return nil
	}
	receipt := run(true)
	good := fixtureBytes(t, dir, name)
	if string(receipt) != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(good)) ||
		!bytes.Equal(run(true), receipt) {
		t.Fatal("invalid or unstable ledger receipt")
	}
	// Duplicate equal values so last-key-wins decoding alone cannot reject them.
	duplicate := func(data []byte) []byte {
		return append([]byte(`{"tier3_locked":true,`), data[1:]...)
	}
	for _, tc := range []struct {
		name string
		path string
		bad  []byte
	}{
		{"truncated", ledger, good[:len(good)-1]},
		{"corrupt lock", ledger, bytes.Replace(good, []byte(`"tier3_locked":true`), []byte(`"tier3_locked":false`), 1)},
		{"duplicate ledger", ledger, duplicate(good)},
		{"duplicate tape", input, duplicate(raw)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, os.WriteFile(ledger, good, 0600))
			check(t, os.WriteFile(tc.path, tc.bad, 0600))
			before := fixtureBytes(t, dir, name)
			run(false)
			if !bytes.Equal(before, fixtureBytes(t, dir, name)) {
				t.Fatal("failed replay rewrote ledger")
			}
		})
	}
}

func tapes687() (barbell500.Tape, barbell500.Tape) {
	makeTape := func(start int64, weekdays bool, symbols ...string) barbell500.Tape {
		v := barbell500.Tape{Source: "synthetic", Tier3Locked: true, Route: barbell500.Route, Bars: map[string][][]string{}}
		for ts := start; ts < 1757548800; ts += 86400 {
			at := time.Unix(ts, 0).UTC()
			if weekdays && (at.Weekday() == time.Saturday || at.Weekday() == time.Sunday) {
				continue
			}
			v.Sessions = append(v.Sessions, ts)
			date := at.Format(time.DateOnly)
			for _, s := range symbols {
				o, c := "100", "100"
				switch s {
				case "GLD":
					o, c = "90", "90"
					if date == "2023-04-28" {
						c = "110"
					}
					if date == "2023-05-05" {
						o = "90.045"
					}
				case "BTC/USD":
					o, c = "150", "150"
					if date == "2023-04-29" {
						c = "160"
					}
					if date == "2023-05-06" {
						o = "100.15"
					}
				case "ETH/USD":
					// A later breakout must not restart a halted account.
					if date == "2023-05-10" {
						c = "130"
					}
				}
				v.Bars[s] = append(v.Bars[s], []string{o, c})
			}
		}
		return v
	}
	return makeTape(1609718400, true, "GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"),
		makeTape(1677974400, false, "BTC/USD", "ETH/USD")
}

func reject687(t *testing.T, etf, crypto barbell500.Tape) {
	t.Helper()
	result, err := barbell500.ReplayWithMode(etf, crypto, barbell500.EnforceBreaker)
	if err == nil || len(result.Runs) != 0 || result.Route != "" {
		t.Fatalf("invalid pair published replay: %v %+v", err, result)
	}
}

func TestETF687CrossSleeveClock(t *testing.T) {
	etf, crypto := tapes687()
	// Keep every symbol internally aligned. Only the ETF clock is stale.
	last := len(etf.Sessions) - 1
	etf.Sessions = etf.Sessions[:last]
	for symbol, rows := range etf.Bars {
		etf.Bars[symbol] = rows[:last]
	}
	reject687(t, etf, crypto)
	etf, crypto = tapes687()
	for i := range crypto.Sessions {
		crypto.Sessions[i] += 86400
	}
	reject687(t, etf, crypto)
}

func TestETF687WeekendBreaker(t *testing.T) {
	etf, crypto := tapes687()
	// At 1x, Friday's carried GLD mark is 225 and Saturday's BTC mark
	// is 150 after inside-cap entry fees. The $50 reserve gives exactly
	// $425 against a $500 peak. No ETF open exists until Monday.
	monday := slices.Index(etf.Sessions, time.Date(2023, 5, 8, 0, 0, 0, 0, time.UTC).Unix())
	// At 3x the Monday sale returns exactly $10 gross (225 * 4.006 / 90.135).
	etf.Bars["GLD"][monday][0] = "4.006"
	result, err := barbell500.ReplayWithMode(etf, crypto, barbell500.EnforceBreaker)
	check(t, err)
	if !result.Tier3Locked || result.Route != barbell500.Route || len(result.Runs) != 3 {
		t.Fatal("missing locked runs")
	}
	// Sunday's BTC recovery clears both episode flags, but never the
	// halt. Monday's forced sale creates another breach of both limits.
	breaches := []string{"2023-05-06", "2023-05-08"}
	for i, r := range result.Runs {
		if r.Stress != int64(i+1) || !r.Halted || !slices.Equal(r.Hard, breaches) ||
			!slices.Equal(r.Peak, r.Hard) || len(r.Flattened) != 2 || r.Flattened["BTC/USD"] != "2023-05-07" ||
			r.Flattened["GLD"] != "2023-05-08" || r.Sides != [2]int{2, 2} || r.Dust != 0 {
			t.Fatalf("unexpected weekend liquidation: %+v", r)
		}
	}
	// At 3x the recovered BTC sells at 150 on Sunday and GLD realizes
	// the boundary notional on Monday. Neither exit uses Saturday marks.
	btc := money.Int(225).Mul(money.MustParse("0.9925")).Quo(money.MustParse("1.0045"))
	want := money.Int(50).Add(btc).Add(money.MustParse("9.985"))
	if result.Runs[2].Final != want {
		t.Fatalf("wrong next-open proceeds: got %s want %s", result.Runs[2].Final, want)
	}
	// Only the 3x fee case now strands dust. Even the earlier successful tiers
	// must be discarded, with no partial result.
	etf.Bars["GLD"][monday][0] = "4.005999999999999999"
	reject687(t, etf, crypto)
}

// Probe copies of the marked book. A third, lower-ranked sleeve cannot
// displace either funded leg. Change only its instrument for the first
// refusal, then test a forbidden stage independently of the mark gate.
func optionsRoute687(t *testing.T, book router.PaperBook, s lifecycle.Snapshot, equity money.Decimal) {
	t.Helper()
	n := len(s.Stages)
	s.Recent = s.Recent[len(s.Recent)-n:]
	for i := range s.Recent {
		r := &s.Recent[i]
		r.Seq += n
		r.From, r.Reason = r.To, "HOLD"
	}
	r := lifecycle.Receipt{ID: "probe", Mode: s.Mode, Policy: s.Policy, At: s.Generated,
		Seq: s.Recent[n-1].Seq + 1, Key: "synthetic-probe", Digest: "synthetic-option",
		From: "shadow_active", To: "paper_allocated", Reason: "POLICY_PASSED"}
	s.Recent = append(s.Recent, r)
	s.Stages[r.ID] = r.To
	marks := map[string]router.PaperMark{
		"btc": {Symbol: "BTC/USD", Price: equity.Sub(money.Int(275))},
		"eth": {Symbol: "ETH/USD", Price: money.Int(225)},
		r.ID:  {Symbol: "SPY/ETF", Price: money.Int(100)},
	}
	noFill := func(router.PaperIntent) router.PaperFill {
		t.Fatal("unexpected synthetic lookup")
		return router.PaperFill{}
	}
	control := book
	ok, err := control.Advance(s, marks, noFill)
	check(t, err)
	if ok.Risk == nil || ok.Risk.Equity != equity || ok.Sleeves[r.ID].Symbol != "SPY/ETF" {
		t.Fatal("invalid ETF control", ok)
	}
	marks[r.ID] = router.PaperMark{Symbol: "ABC260109C00100000/OPTION", Price: money.Int(100)}
	for _, stage := range []string{"paper_allocated", "live_allocated"} {
		s.Stages[r.ID], s.Recent[n].To = stage, stage
		probe := book
		got, err := probe.Advance(s, marks, noFill)
		if err == nil || errors.Is(err, lifecycle.ErrTier3) != (stage == "live_allocated") ||
			got.Risk != nil || got.Inventory != nil || got.Sleeves != nil || got.Fills != nil {
			t.Fatalf("option route at %s (%s): %+v, %v", equity, stage, got, err)
		}
	}
}

func TestETF687OptionsLock(t *testing.T) {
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
		return fill663(i, "filled", one, money.Int(225), zero, available)
	})
	if out.Risk.Equity != money.Int(500) || out.Risk.OptionsLock != "OPTIONS_BELOW_UNLOCK" {
		t.Fatal(out.Risk)
	}
	optionsRoute687(t, book, lockedSnapshot(t, dir), out.Risk.Equity)
	// The fixed ETH and cash marks contribute 275. Reprice one synthetic
	// BTC unit across both boundaries without altering the capital policy.
	for i, v := range []string{"500.01", "2499.99", "2500.00", "2500.01", "499.99", "2501", "500"} {
		want := money.MustParse(v)
		price := want.Sub(money.Int(275)).Fixed(2)
		out = close663(t, &book, dir, i+1, price, func(router.PaperIntent) router.PaperFill {
			t.Fatal("unexpected settlement during mark-only sequence")
			return router.PaperFill{}
		})
		lock := "OPTIONS_BELOW_UNLOCK"
		if want.Cmp(money.Int(2500)) >= 0 {
			lock = lifecycle.ErrTier3.Error()
		}
		if out.Risk.Equity != want || out.Risk.OptionsLock != lock || out.Risk.Halted || len(out.Fills) != 0 {
			t.Fatalf("equity %s: %+v", v, out.Risk)
		}
		optionsRoute687(t, book, lockedSnapshot(t, dir), want)
	}
}
