//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/observer"
	"gelt/internal/router"
)

func TestFourPillarBarbellChaosSoak(t *testing.T) {
	budget := 5 * time.Second
	info, ok := debug.ReadBuildInfo()
	race := ok && slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
	if race {
		budget = 15 * time.Second
	}
	// The fleet test binary dispatches the real main under the July 5
	// synctest clock. Its HTTP transport panics on any attempted request.
	dir := matrixDir(t)
	driver := optionsDriver(t, dir)
	buildSoakCommands(t, dir, race)
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	base := soakCommands{chaosCLI: chaosCLI{ctx: ctx, driver: driver, fixedClock: true, scratch: matrixDir(t)}, dir: dir}
	// Generate the common July 3 input once. Children receive independent
	// copies and never share journal, lifecycle state or working directory.
	base.july3 = base.paperBytes(t, 3)
	t.Run("offline", func(t *testing.T) {
		parallel := func(name string, run func(*testing.T, soakCommands)) {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				child := base
				child.scratch = matrixDir(t)
				run(t, child)
			})
		}
		// Queue the longest real retry delay first. The parent joins every
		// child before stopping the clock, even when -parallel is small.
		for _, code := range []int{429, 502, 503, 504, 500, 302} {
			parallel(fmt.Sprintf("lookup-%d", code), func(t *testing.T, c soakCommands) { c.lookup(t, code) })
		}
		for _, book := range []chaosBook{chaosBooks[0], {"lowvol-capped-core", "barbell.cappedcore", "barbell500-lowvol-capped-core"}} {
			parallel(book.selector, func(t *testing.T, c soakCommands) { c.replay(t, book) })
		}
		parallel("isolation", func(t *testing.T, c soakCommands) { c.isolationCase(t) })
		for _, reason := range []string{"ALPHA_DECAY", "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT"} {
			parallel(reason, func(t *testing.T, c soakCommands) { c.demotionCase(t, reason) })
		}
		parallel("restart", func(t *testing.T, c soakCommands) { c.restartCase(t) })
		parallel("calendar", func(t *testing.T, c soakCommands) { c.calendarCase(t) })
		parallel("capital", func(t *testing.T, c soakCommands) { c.capitalCase(t) })
	})
	elapsed := time.Since(start)
	t.Logf("compiled four-pillar soak excluding builds: %s (budget %s)", elapsed, budget)
	require(t, elapsed < budget && ctx.Err() == nil, "soak deadline", elapsed, ctx.Err())
}

func (c soakCommands) replay(t *testing.T, b chaosBook) {
	etf, frames := chaosTapes(t, chaosCutoff, 64)
	// Only yesterday's winner can be bought at today's open. No winning
	// ETF before June 30. GLD reverts as TLT breaks out on July 1.
	for j, row := range etf.Bars["GLD"] {
		switch row.At.Format(time.DateOnly) {
		case "2025-06-30":
			etf.Bars["GLD"][j].Close = money.Int(110)
		case "2025-07-01", "2025-07-02":
			etf.Bars["TLT"][j].Close = money.Int(110)
		}
	}
	frames[62].Bars[0].O = "10"
	frames[63].Bars[0].O = "400"
	p := c.pair(t, b, etf, frames)
	var receipts [2][]byte
	for _, stage := range []struct {
		bars               int
		state, crypto, etf string
	}{
		{10, "warmup", "", ""},
		{58, "active", "BTC/USD", ""},
		{61, "active", "BTC/USD", "GLD"},
		{62, "active", "BTC/USD", "TLT"},
		{63, "breaker_halted", "BTC/USD", "TLT"},
		{64, "breaker_halted", "", "TLT"},
	} {
		check(t, os.WriteFile(p.crypto, matrixJSON(t, frames[:stage.bars]), 0600))
		r, raw := p.publish(t, false)
		require(t, r.State == stage.state && r.Held == stage.crypto && r.Fund == stage.etf, stage, string(raw))
		if stage.bars == 63 {
			require(t, r.Trips == 1 && money.MustParse(r.Equity).Cmp(money.Int(425)) < 0, string(raw))
		}
		if stage.bars == 64 {
			receipts[0] = raw
			require(t, r.Trips == 1 && money.MustParse(r.Equity).Cmp(money.Int(500)) > 0, string(raw))
		}
	}
	r, inv := p.publish(t, true)
	require(t, r.State == "breaker_halted" && r.Trips == 1, string(inv))
	receipts[1] = inv
	for i, raw := range receipts {
		inverse := i == 1

		// Recompute into an empty directory and check the CLI's digest
		// independently of both the stdout JSON and the original file.
		fresh := p
		fresh.out = matrixDir(t)
		args := fresh.forward(inverse)
		j := slices.Index(args, "-json")
		var digest struct{ SHA256 string }
		check(t, json.Unmarshal(fresh.run(t, "", slices.Delete(args, j, j+1)...), &digest))
		require(t, digest.SHA256 == chaosSHA(raw), digest)
		chaosFile(t, fresh.path(inverse), raw)
	}
	p.demotion(t, receipts)
	stale, _ := chaosTapes(t, chaosCutoff.AddDate(0, 0, -2), 64)
	check(t, os.WriteFile(p.etf, matrixJSON(t, stale), 0600))
	reject := func() {
		t.Helper()
		for i, raw := range receipts {
			p.run(t, badTape781, p.forward(i == 1)...)
			chaosFile(t, p.path(i == 1), raw)
		}
	}
	reject()
	check(t, os.WriteFile(p.etf, matrixJSON(t, etf), 0600))
	check(t, os.WriteFile(p.crypto, []byte("[{"), 0600))
	reject()
}

func (c soakCommands) isolationCase(t *testing.T) {
	raw := c.invoke(t, "gelt-lifecycle", 0, "", "-verify-multi-sleeve")
	var report router.IsolationReport
	check(t, json.Unmarshal(raw, &report))
	// Four ordered trigger pairs per trigger, nine permutations each,
	// followed by the six account-wide shock cases.
	require(t, report.Tier3Locked && report.Sequences == 4*4*9+6 && report.LiveRefusals == 2 &&
		report.Isolated > 0 && report.BreakerTrips > 0 && report.AttributionOnly > 0 &&
		report.OwnerBTCFloor.String() == soakFloor && report.ReserveUSD == money.Int(50) && report.HaltUSD == money.Int(425), report)
}

func (c soakCommands) drift(t *testing.T) string {
	const fill = `{"idempotency_key":"a-1","symbol":"BTC/USD","side":"buy","fill_price":"%s","fee_bps":"0"}`
	shadow := soakFile(t, "shadow.jsonl", []byte(fmt.Sprintf(fill, "100")))
	for _, price := range []string{"100.10", "100.11"} {
		paper := soakFile(t, "paper.jsonl", []byte(fmt.Sprintf(fill, price)))
		raw := c.invoke(t, "gelt-barbell-paper", 0, "", "--audit-paper-drift", shadow, paper)
		var a observer.DriftAudit
		check(t, json.Unmarshal(raw, &a))
		require(t, !a.FailClosed && a.Matched == 1 && a.UnmatchedShadow == 0 && a.ThresholdBPS.String() == "10.000000000000", string(raw))
		drift := a.MedianAbsDriftBPS.String()
		if price == "100.10" {
			require(t, drift == "10.000000000000" && a.Reason == "" && a.RecommendAction == "", string(raw))
			continue
		}
		require(t, drift == "11.000000000000" && a.Reason == "SLIPPAGE_DRIFT" && a.RecommendAction == "DEMOTE_SLIPPAGE_DRIFT", string(raw))
		// Exact integer fixture: map the observed excess onto the lifecycle
		// model's 5 bp baseline without rounding a borderline observation.
		return money.Int(5).Add(money.MustParse(drift)).String()
	}
	t.Fatal("missing drift observation")
	return ""
}

func (c soakCommands) demotionCase(t *testing.T, reason string) {
	state := matrixDir(t)
	slip := "5"
	if reason == "SLIPPAGE_DRIFT" {
		slip = c.drift(t)
	}
	first := soakBar(t, reason, 0, slip, false)
	pos := soakPositions(t)
	route := func(args []string) router.Plan {
		t.Helper()
		raw := c.invoke(t, "gelt-lifecycle", 0, "", append(args, "-route-plan", "-positions", pos)...)
		var p router.Plan
		check(t, json.Unmarshal(raw, &p))
		require(t, p.Locked && p.Floor.String() == soakFloor && len(p.Sleeves) == 2, string(raw))
		return p
	}
	// A first preview has no committed directory to restore.
	before := route(first)
	for _, id := range []string{"a", "b"} {
		s := before.Sleeves[id]
		require(t, s.Action == "PROMOTE" && !s.Halt && s.Weight.String() == "0.45" && s.Positions["BTC"].String() == "0.0025", before)
	}
	raw := c.invoke(t, "gelt-lifecycle", 0, "", append(first, "-state", state)...)
	var event struct {
		N int `json:"new_receipts"`
	}
	check(t, json.Unmarshal(raw, &event))
	require(t, event.N == 2, string(raw))
	live := append(soakBar(t, reason, 1, slip, true), "-state", state)
	deny := c.invoke(t, "gelt-lifecycle", 1, "", append(live, "-route-plan", "-positions", pos)...)
	var refusal struct{ Error, Msg string }
	check(t, json.Unmarshal(deny, &refusal))
	require(t, refusal.Msg == "offline lifecycle failed" && refusal.Error == "TIER3_LOCKED_OWNER_GATE" && !bytes.Contains(deny, []byte(`"sleeves"`)), string(deny))
	second := append(soakBar(t, reason, 1, slip, false), "-state", state)
	p := route(second)
	a, b := p.Sleeves["a"], p.Sleeves["b"]
	require(t, a.Action == "DEMOTE" && a.Reason == reason && a.Halt && a.Route == "ROUTE_SHADOW_ONLY" &&
		a.Weight.IsZero() && len(a.Positions) == 0 && len(a.Flattened) == 1 && a.Flattened["BTC"].String() == "0.0025", p)
	require(t, b.Action == "HOLD" && len(b.Flattened) == 0 && b.Positions["BTC"].String() == "0.0025" &&
		p.Inventory["BTC"].String() == "0.002707247", p)
	// Commit this bar and reopen with the same unsettled positions. The
	// outstanding flatten must keep its original identity across restart.
	c.invoke(t, "gelt-lifecycle", 0, "", second...)
	again := route(second)
	require(t, a.ReceiptKey != "" && again.Sleeves["a"].ReceiptKey == a.ReceiptKey &&
		again.Sleeves["a"].Action == "DEMOTE" && again.Inventory["BTC"] == p.Inventory["BTC"], again)
}

const (
	soakFloor   = "0.000207247"
	soakOrigin  = "https://paper-api.alpaca.markets"
	soakInvalid = "invalid barbell receipt or account snapshot"
	soakHold    = "mock Paper order unresolved"
)

func (c soakCommands) lookup(t *testing.T, code int) {
	x := c.sell(t)
	o := x.onlyOrder(t)
	if code == 500 || code == 302 {
		x.mock(t, "hold", soakHold, soakLookup(o, code))
		// A retry would find a valid matching order. The unread response
		// instead causes the CLI's trailing-script error after the hold.
		x.mock(t, "hold", soakInvalid, soakLookup(o, code), soakLookup(o, 200))
		entries, err := os.ReadDir(x.journal)
		check(t, err)
		const latch = "breaker-latch.json"
		require(t, len(entries) == 1 && entries[0].Name() == latch, "unexpected journal entry", entries)
		const trigger = `{"schema":"gelt.barbell.paper.breaker-latch.v1","latched_at_utc":"2025-07-03T16:59:59Z",` +
			`"reason":"account_equity","trigger_equity":"425.00","receipt_bar_utc":"2025-07-03T00:00:00Z","receipt_state":"active"}`
		want := fmt.Sprintf(`{"trigger":%s,"sha256":"%s"}`, trigger, chaosSHA([]byte(trigger)))
		chaosFile(t, filepath.Join(x.journal, latch), []byte(want))
		return
	}
	start := time.Now()
	x.mock(t, "submitted", "", soakLookup(o, code), soakLookup(o, 404), soakSubmission(o))
	if code == 429 {
		require(t, time.Since(start) >= time.Second, "ignored integer Retry-After")
	}
	chaosFile(t, filepath.Join(x.journal, o.ID+".json"), matrixJSON(t, o))
	x.mock(t, "existing", "", soakLookup(o, 200))
}

func (c soakCommands) restartCase(t *testing.T) {
	x := c.sell(t)
	o := x.onlyOrder(t)
	order := matrixJSON(t, o)
	for _, marker := range [][]byte{order, order[:len(order)/2], {}} {
		x.journal = matrixDir(t)
		path := matrixWrite(t, x.journal, o.ID+".json", marker)
		// Use a sell so a separate sleeve-wide buy marker cannot mask a
		// missing per-ID reservation. A second submission would consume
		// the successful trap and change both the result and the exit code.
		x.mock(t, "hold", soakHold, soakLookup(o, 404))
		chaosFile(t, path, marker)
		x.mock(t, "hold", soakInvalid, soakLookup(o, 404), soakSubmission(o))
		chaosFile(t, path, marker)
		x.mock(t, "existing", "", soakLookup(o, 200))
		chaosFile(t, path, marker)
	}
}

func (c soakCommands) calendarCase(t *testing.T) {
	var prior, journal string
	var reservation []byte
	for _, day := range []int{3, 4, 5} {
		receipt := c.paperReceipt(t, day)
		at := fmt.Sprintf("2025-07-%02dT17:00:00Z", day)
		a := soakAccount{at, "500.00", "500.00", soakFloor, ""}
		if day == 3 {
			before := a
			before.at = "2025-07-03T16:59:59Z"
			x := c.cycle(t, receipt, before)
			fund := x.intent(t, "GLD")
			require(t, len(x.plan.Intents) == 2 && fund.Order != nil && fund.Order.Side == "buy", x.plan)
		}
		x := c.cycle(t, receipt, a)
		fund := x.intent(t, "GLD")
		o := x.onlyOrder(t)
		require(t, !x.plan.Breaker && len(x.plan.Intents) == 2 && fund.Deferred == "NYSE_CLOSED" && fund.Order == nil &&
			o.Side == "buy" && o.TIF == "gtc" && o.ID != prior, x.plan)
		x.mock(t, "submitted", "", soakLookup(o, 404), soakSubmission(o))
		for _, name := range []string{o.ID, "crypto-buy"} {
			chaosFile(t, filepath.Join(x.journal, name+".json"), matrixJSON(t, o))
		}
		// On the next day a new ID alone must not bypass yesterday's
		// unresolved GTC buy. The new journal above is an independent control.
		if journal != "" {
			restart := x
			restart.journal = journal
			restart.mock(t, "hold", soakInvalid, soakLookup(o, 404), soakSubmission(o))
			chaosFile(t, filepath.Join(journal, "crypto-buy.json"), reservation)
			chaosFile(t, filepath.Join(journal, prior+".json"), reservation)
			_, err := os.Lstat(filepath.Join(journal, o.ID+".json"))
			require(t, os.IsNotExist(err), "duplicate buy marker", err)
		}
		prior, journal, reservation = o.ID, x.journal, matrixJSON(t, o)
		a.at = fmt.Sprintf("2025-07-%02dT00:00:00Z", day+1)
		args := append(a.args(t, receipt), "--dry-run=false", "--mock-journal", x.journal, "--mock-replies", soakFile(t, "empty.json", []byte("[]")))
		raw := c.invoke(t, "gelt-barbell-paper", 1, soakInvalid, args...)
		require(t, len(raw) == 0, "stale plan", string(raw))
		chaosFile(t, filepath.Join(x.journal, o.ID+".json"), matrixJSON(t, o))
	}
}

func (c soakCommands) capitalCase(t *testing.T) {
	// Forward receipts round both exact marks to 425.00. The existing
	// oracle checks the unrounded trough, latch, trip count and peak.
	c.boundaries(t, chaosBooks[0])
	receipt := c.paperReceipt(t, 3)
	a := soakAccount{"2025-07-03T16:59:59Z", "425.01", "200.01", "0.002707247", ""}
	active := c.cycle(t, receipt, a)
	fund := active.intent(t, "GLD")
	require(t, !active.plan.Breaker && !fund.Priority && fund.Order != nil && fund.Order.Side == "buy" &&
		fund.Order.Notional.String() == "150.01" && active.plan.Remaining.String() == "50.00", active.plan)
	a.equity = "425.000001"
	raw := c.invoke(t, "gelt-barbell-paper", 1, soakInvalid, a.args(t, receipt)...)
	require(t, len(raw) == 0, "accepted sub-cent Paper balance")
	a.equity, a.cash = "425.00", "200.00"
	exit := c.cycle(t, receipt, a)
	o := exit.onlyOrder(t)
	require(t, exit.plan.Breaker && len(exit.plan.Intents) == 1 && exit.plan.Intents[0].Priority && o.Side == "sell", exit.plan)
	exit.mock(t, "submitted", "", soakLookup(o, 404), soakSubmission(o))
	a.cash = "416.00"
	a.btc = "0.000307247" // $9 above the protected floor.
	dust := c.cycle(t, receipt, a)
	i := dust.intent(t, "BTC/USD")
	require(t, dust.plan.Breaker && len(dust.plan.Intents) == 1 && i.Priority && i.Deferred == "CRYPTO_MINIMUM" && i.Order == nil, dust.plan)
	a.cash, a.btc = "425.00", soakFloor
	flat := c.cycle(t, receipt, a)
	require(t, flat.plan.Breaker && len(flat.plan.Intents) == 0, flat.plan)
	// A $450 TLT sale cannot release cash for BTC or fund its own
	// replacement. The ETF sleeve must observe a cleared snapshot first.
	a.equity, a.cash = "500.00", "50.00"
	a.extra = `,{"symbol":"TLT","qty":"4.500000000","available":"4.500000000","price":"100.000000000"}`
	rotation := c.cycle(t, receipt, a)
	sale := rotation.intent(t, "TLT")
	require(t, len(rotation.plan.Intents) == 3 && sale.Priority && sale.Order != nil && sale.Order.Side == "sell" &&
		sale.Order.Qty.String() == "4.500000000" && rotation.intent(t, "GLD").Deferred == "AWAIT_EXIT" &&
		rotation.intent(t, "BTC/USD").Deferred == "CASH_OR_PRECISION" && rotation.plan.Remaining.String() == "50.00", rotation.plan)
}
