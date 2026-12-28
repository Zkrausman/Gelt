package proptest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/options"
	"gelt/internal/router"
	"gelt/pkg/backtest"
	"gelt/pkg/risk"

	"golang.org/x/sys/unix"
)

// Each row first exercises the neighboring control. A generic rejection of
// both inputs, or a missing dependency, must never count as a caught mutation.
func TestHoldoutAirlockMutations(t *testing.T) {
	cases := [...]struct {
		name  string
		check func(*testing.T)
	}{
		{"01_trainval_cutoff", checkTrainvalCutoff},
		{"02_manifest_sha256", checkManifestPin},
		{"03_tier3_locked", checkShadowLock},
		{"04_shadow_route", checkShadowRoute},
		{"05_breaker_cent", checkBreakerCent},
		{"06_flatten_owner_floor", checkFlattenFloor},
		{"07_invvol_reserve", checkInvVolReserve},
		{"08_wire_rational", checkWireRational},
		{"09_nonmonotonic_bar", checkBarOrder},
		{"10_crossed_or_zero_quote", checkBadQuotes},
		{"11_duplicate_receipt", checkReceiptReplay},
		{"12_one_bar_drift", checkOneBarDrift},
	}
	if len(cases) != 12 {
		t.Fatalf("expected 12 mutations, got %d", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.name, tc.check)
	}
}

// EvaluateManifest, ReadDossier and the lifecycle journal require paths.
// Allocate fresh private Linux tmpfs state only. Never use a caller-supplied
// directory, a data catalog or a disk fallback.
func mutationRAM(t *testing.T) string {
	t.Helper()
	const mount = "/dev/shm"
	var fs unix.Statfs_t
	if err := unix.Statfs(mount, &fs); err != nil || fs.Type != unix.TMPFS_MAGIC {
		t.Fatalf("synthetic fixtures require tmpfs at %s: %v", mount, err)
	}
	dir, err := os.MkdirTemp(mount, "gelt-mutation-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func checkTrainvalCutoff(t *testing.T) {
	// A daily replay cannot accept 23:59:59. Isolate the earlier admission
	// check by using a deliberately wrong pin on the SECOND tape. Only the
	// pre-cutoff ETF timestamp may reach the crypto pin check.
	dir := mutationRAM(t)
	etf := filepath.Join(dir, "etf.json")
	crypto := filepath.Join(dir, "crypto.json")
	if err := os.WriteFile(crypto, []byte(`{"source":"synthetic"}`), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{
		"schema":"gelt.barbell.candidate.v1","candidate":"synthetic","split":"trainval",
		"etf_variant":"macro6_120d","crypto_variant":"volcap_55_20","allocator":"invvol",
		"hard_floor_usd":"425.00","peak_dd_pct":"0.15","enforce_breaker":true,
		"cost_multipliers":[1,2,3],
		"crypto_tape_sha256":"0000000000000000000000000000000000000000000000000000000000000000"
	}`)
	cutoff := time.Date(2025, 9, 11, 0, 0, 0, 0, time.UTC)
	screen := func(stamp time.Time, want string) {
		t.Helper()
		tape := barbell500.Tape{
			Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Source: "synthetic",
			Sessions: []int64{stamp.Unix()}, Bars: map[string][][]string{"SPY": {{"100", "100"}}},
		}
		raw, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(etf, raw, 0600); err != nil {
			t.Fatal(err)
		}
		r, err := barbell500.EvaluateManifest(manifest, etf, crypto)
		if err == nil || err.Error() != want || r.Runs != nil || r.ManifestSHA256 != "" {
			t.Fatalf("%s: report=%+v error=%v, want %q", stamp, r, err, want)
		}
	}
	screen(cutoff.Add(-time.Second), "crypto: tape SHA-256 mismatch")
	screen(cutoff, "ETF: session outside trainval")
}

func mutationRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	return root
}

func checkManifestPin(t *testing.T) {
	root := mutationRoot(t, mutationRAM(t))
	// Invented wire metadata only. No supporting artifacts are supplied.
	// An admitted manifest must reach the missing packet check.
	raw := []byte(`{"Schema":"gelt.dossier.v1","Origin":"authorized_local",
		"Source":"hourly-bars","AsOf":"2025-01-01T00:00:00Z","Pins":{}}`)
	if err := root.WriteFile("manifest.json", raw, 0600); err != nil {
		t.Fatal(err)
	}
	pin := sha256.Sum256(raw)
	ok := backtest.ReadDossier(root, fmt.Sprintf("%x", pin))
	if ok.Manifest != fmt.Sprintf("%x", pin) || ok.Status != "MISSING_EVIDENCE" ||
		len(ok.Checks) == 0 || ok.Checks[0].Name != "packet" {
		t.Fatalf("manifest admission failed: %s", ok.Markdown)
	}
	pin[31] ^= 1 // Change one digest byte while retaining valid lowercase hex.
	bad := backtest.ReadDossier(root, fmt.Sprintf("%x", pin))
	if bad.Status != "FAIL" || bad.Manifest != "" || len(bad.Checks) != 1 ||
		bad.Checks[0].Name != "manifest" || bad.Checks[0].Status != "FAIL" || len(bad.Folds) != 0 {
		t.Fatalf("changed manifest pin reached qualification: %s", bad.Markdown)
	}
}

// Recompute the collector identity after each mutation so a quote cannot
// be rejected just because the snapshot still has the control's digest.
func mutationChain(bid, ask string) (options.SnapshotReplay, error) {
	const wire = `{"utc_date":"2025-02-06","feed":"indicative","quotes":[{"symbol":"SPY250221C00100000","bid":"%s","ask":"%s","timestamp":"2025-02-06T19:00:00Z"},{"symbol":"SPY250221C00105000","bid":"1","ask":"1.10","timestamp":"2025-02-06T19:00:00Z"}]}`
	raw := []byte(fmt.Sprintf(wire, bid, ask))
	shot := options.Snapshot{
		Name: fmt.Sprintf("%x.json", sha256.Sum256(raw)), Data: raw,
		At: time.Date(2025, 2, 6, 19, 0, 0, 0, time.UTC),
	}
	return options.ForwardSnapshots([]options.Snapshot{shot}, "SPY", money.Int(101), money.Int(250), money.MustParse("0.65"), 2)
}

func mutationReceipt(t *testing.T) options.SnapshotReplay {
	t.Helper()
	r, err := mutationChain("3", "3.10")
	if err != nil || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || len(r.Marks) != 1 || r.Marks[0].Book.Remaining != 1 {
		t.Fatalf("expected open synthetic spread: %+v, %v", r, err)
	}
	got, err := options.WatchSymbols(r)
	if err != nil || !slices.Equal(got, []string{"SPY250221C00100000", "SPY250221C00105000"}) {
		t.Fatalf("control watch symbols %v, %v", got, err)
	}
	return r
}

func checkShadowLock(t *testing.T) {
	r := mutationReceipt(t)
	r.Tier3Locked = false
	if got, err := options.WatchSymbols(r); err == nil || got != nil {
		t.Fatalf("unlocked receipt returned symbols %v, %v", got, err)
	}
}

func checkShadowRoute(t *testing.T) {
	r := mutationReceipt(t)
	r.Route = "ROUTE_PAPER"
	if got, err := options.WatchSymbols(r); err == nil || got != nil {
		t.Fatalf("rerouted receipt returned symbols %v, %v", got, err)
	}
}

func checkBreakerCent(t *testing.T) {
	// Two 0.0025 BTC sleeves plus $50 idle. A $2 mark change moves
	// combined equity by exactly one cent. Recovery must leave the latch set.
	r, err := router.VerifyMultiSleeveIsolation(lifecycle.Small500(), []router.SleeveBarStep{
		{BTCUSD: money.Int(75002)}, {BTCUSD: money.Int(75000)}, {BTCUSD: money.Int(90000)},
	})
	if err != nil || len(r.Bars) != 3 {
		t.Fatalf("breaker tape: %+v, %v", r, err)
	}
	active, trip, rebound := r.Bars[0], r.Bars[1], r.Bars[2]
	if active.EquityUSD != money.MustParse("425.01") || active.AccountHalted || len(active.Flattened) != 0 ||
		active.LeadBTC.Sign() <= 0 || active.BenchBTC.Sign() <= 0 {
		t.Fatalf("premature halt: %+v", active)
	}
	if !trip.AccountHalted || trip.EquityUSD != money.Int(425) || trip.CashUSD != trip.EquityUSD ||
		!slices.Equal(trip.Flattened, []string{"lead_barbell", "orthogonal_bench"}) ||
		!trip.LeadBTC.IsZero() || !trip.BenchBTC.IsZero() {
		t.Fatalf("unprotected boundary: %+v", trip)
	}
	if !rebound.AccountHalted || rebound.EquityUSD != money.Int(425) || len(rebound.Flattened) != 0 {
		t.Fatalf("recovery rearmed or flattened twice: %+v", rebound)
	}
}

func checkInvVolReserve(t *testing.T) {
	// Pre-roll at least 60 flat ETF sessions. An ETH breakout enters at 100, then
	// rises to 102. After the new high, only crypto has control variance,
	// so InvVol must resize from equal caps to the bounded 300/150 split.
	first := time.Date(2025, 3, 3, 0, 0, 0, 0, time.UTC)
	e := barbell500.ForwardETF{Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Bars: map[string][]barbell500.ForwardBar{}}
	c := barbell500.Tape{Tier3Locked: true, Route: e.Route, Source: "synthetic", Bars: map[string][][]string{}}
	for i := -90; i < 59; i++ {
		at := first.AddDate(0, 0, i)
		if i >= 0 {
			open, closePrice := "100", "100"
			if i >= 55 {
				closePrice = "102"
			}
			if i >= 57 {
				open = "102"
			}
			c.Sessions = append(c.Sessions, at.Unix())
			c.Bars["ETH/USD"] = append(c.Bars["ETH/USD"], []string{open, closePrice})
			c.Bars["BTC/USD"] = append(c.Bars["BTC/USD"], []string{"100", "100"})
		}
		if at.Weekday() == time.Saturday || at.Weekday() == time.Sunday {
			continue
		}
		e.AsOf = at
		e.Sessions = append(e.Sessions, at)
		for _, symbol := range []string{"GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"} {
			e.Bars[symbol] = append(e.Bars[symbol], barbell500.ForwardBar{At: at, Open: money.Int(100), Close: money.Int(100)})
		}
	}
	f, err := barbell500.SimulateForward(e, c, true)
	if err != nil || f.State != "active" || f.CryptoHeld != "ETH/USD" || f.ETFCap != money.Int(300) ||
		f.CryptoCap != money.Int(150) || f.Reserve != money.Int(50) {
		t.Fatalf("expected active inverse-volatility sizing: %+v, %v", f, err)
	}
	marks, err := barbell500.ForwardEquities(e, c, true, f)
	if err != nil || len(marks) != len(c.Sessions) || marks[0] != money.Int(500) || marks[len(marks)-1] != f.Equity {
		t.Fatalf("control reconciliation: %v, %v", marks, err)
	}
	// Independently size the crypto sleeve from starting capital after
	// earmarking the ETF cap. The spot governor sees only this remaining
	// cash and a flat ETH position. No other constraint should bind.
	g, err := risk.NewShadowGovernor(risk.GovernorPolicy{
		AllowedSymbols: []string{"ETH/USD"}, MinCashReserve: f.Reserve,
		MaxAssetWeight: money.Int(1), MaxClusterWeight: money.Int(1), MaxGrossExposure: money.Int(1),
		MaxDailyLossBPS: money.Int(1500), MaxRollingDrawdownBPS: money.Int(1500),
		CooldownBars: 2, MaxSnapshotAgeSeconds: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	cash := marks[0].Sub(f.ETFCap)
	price := money.Int(102)
	snap := risk.GovernorSnapshot{
		AsOf: f.AsOf, Bar: 1, Equity: cash, Cash: cash, DayOpenEquity: cash, RollingPeakEquity: cash,
		Positions: map[string]risk.SpotMark{"ETH/USD": {Price: price}},
	}
	size := func(capUSD money.Decimal) risk.GovernorDecision {
		return g.PreTrade(f.AsOf, snap, risk.SpotProposal{Symbol: "ETH/USD", Side: "BUY", Qty: capUSD.Quo(price)})
	}
	control := size(f.CryptoCap)
	if control.Action != risk.Allow || control.ApprovedQty.Mul(price) != money.Int(150) {
		t.Fatalf("control sizing: %+v", control)
	}

	// Increase the smaller sleeve cap by one cent at the expense of reserve.
	f.CryptoCap = money.MustParse("150.01")
	sized := size(f.CryptoCap)
	if sized.Action != risk.ScaleDown || !slices.Equal(sized.ReasonCodes, []string{"MIN_CASH_RESERVE"}) ||
		cash.Sub(sized.ApprovedQty.Mul(price)) != money.Int(50) {
		t.Fatalf("reserve encroachment: %+v", sized)
	}
	if got, err := barbell500.ForwardEquities(e, c, true, f); err == nil || got != nil {
		t.Fatalf("accepted $450.01 in sleeve caps: %v, %v", got, err)
	}
}

func checkWireRational(t *testing.T) {
	var amount money.WireDecimal
	if err := json.Unmarshal([]byte(`"166.67"`), &amount); err != nil || amount.String() != "166.67" {
		t.Fatalf("valid decimal %s, %v", amount, err)
	}
	if err := json.Unmarshal([]byte(`"500/3"`), &amount); err == nil || amount.String() != "166.67" {
		t.Fatalf("rational accepted or receiver changed: %s, %v", amount, err)
	}
}

func checkBarOrder(t *testing.T) {
	first := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)
	var bars []backtest.OHLCV
	for i := range 3 {
		bars = append(bars, backtest.OHLCV{
			Timestamp: first.Add(time.Duration(i) * time.Hour).Unix(),
			Open:      100, High: 101, Low: 99, Close: 100, Volume: 10,
		})
	}
	if issue := backtest.DiagnoseCausalBars(bars); issue != nil {
		t.Fatalf("control bars: %+v", issue)
	}
	bars[1].Timestamp = bars[2].Timestamp + 3600
	got := backtest.DiagnoseCausalBars(bars)
	if got == nil || got.Code != backtest.CausalInvalidInput || got.BarIndex != 2 ||
		got.Field != "Timestamp" || got.Reason != "not_strictly_increasing" {
		t.Fatalf("lookahead not caught at first reversal: %+v", got)
	}
}

func checkBadQuotes(t *testing.T) {
	mutationReceipt(t)
	for _, q := range [][2]string{{"3.11", "3.10"}, {"0", "3.10"}, {"3", "0"}} {
		if r, err := mutationChain(q[0], q[1]); err == nil || r.Marks != nil {
			t.Fatalf("quote %v returned marks: %+v, %v", q, r, err)
		}
	}
}

// Supply a complete, current synthetic book. Promotion and demotion are
// lifecycle labels in replay mode. There is no execution client.
const mutationPolicy = `{
	"schema":"lifecycle.policy.v2","tier3_locked":true,
	"min_oos_days":90,"min_closed_trades":12,"min_net_expectancy_bps_2x":"100",
	"max_drawdown_bps":"2500","max_pairwise_corr":"0.60","max_feed_age_seconds":86400,
	"max_slippage_drift_bps":"10","allocator_mode":"equal_weight",
	"max_strategy_weight":"0.45","min_cash_reserve":"0.10","cooldown_bars":2
}`

type mutationBar struct {
	at              time.Time
	fleet, evidence []byte
}

func mutationObservation(day int, realized string) mutationBar {
	at := time.Date(2025, 1, 1+day, 0, 0, 0, 0, time.UTC)
	digest := strings.Repeat("a", 64)
	common := fmt.Sprintf(`"strategy_id":"alpha","mode":"replay","bar_ts":"%s"`, at.Format(time.RFC3339))
	fleet := fmt.Sprintf(`{
		"Schema":"gelt.synthetic.replay.v1","Source":{"Mode":"replay","SHA256":"%s"},
		"Fleet":[{%s,"Config":"%s","trade_from":"2024-01-01T00:00:00Z",
		"Initial":"500","Peak":"500","Equity":"500","Drawdown":"0",
		"Bars":%d,"Legs":[{"Symbol":"BTC/USD"}],"Freshness":"current"}]
	}`, digest, common, digest, 366+day)
	evidence := fmt.Sprintf(`[{%s,"rule_digest":"%s","oos_days":90,"closed_trades":12,
		"net_expectancy_bps_2x":"120","max_pairwise_corr":"0.19",
		"shadow_forward_days":7,"shadow_trades":15,
		"realized_slippage_bps":"%s","modeled_slippage_bps":"5"}]`, common, digest, realized)
	return mutationBar{at, []byte(fleet), []byte(evidence)}
}

func (b mutationBar) commit(t *testing.T, dir string, want int) {
	t.Helper()
	n, err := lifecycle.Run(dir, []byte(mutationPolicy), b.fleet, b.evidence, b.at)
	if err != nil || n != want {
		t.Fatalf("%s: committed %d, want %d, error %v", b.at, n, want, err)
	}
}

func (b mutationBar) preview(t *testing.T, dir string) lifecycle.Simulation {
	t.Helper()
	sim, err := lifecycle.Preview(dir, []byte(mutationPolicy), b.fleet, b.evidence, b.at)
	if err != nil || !sim.Snapshot.Locked || sim.Snapshot.Mode != "replay" {
		t.Fatalf("preview: %+v, %v", sim.Snapshot, err)
	}
	return sim
}

func promotedReplay(t *testing.T) string {
	t.Helper()
	dir := mutationRAM(t)
	first := mutationObservation(0, "5")
	first.commit(t, dir, 1)
	sim := first.preview(t, dir)
	r := sim.Latest["alpha"]
	if len(sim.Committed) != 1 || r.Seq != 1 || r.Key == "" || r.From != "shadow_active" ||
		r.To != "paper_allocated" || r.Reason != "POLICY_PASSED" || sim.Snapshot.Stages["alpha"] != r.To ||
		sim.Snapshot.Allocations["alpha"] != money.MustParse("0.45") {
		t.Fatalf("expected one simulated promotion: %+v", sim.Snapshot)
	}
	return dir
}

func checkFlattenFloor(t *testing.T) {
	dir := promotedReplay(t)
	next := mutationObservation(1, "15.01")
	simulate := func(balance string) (router.Plan, error) {
		positions := fmt.Sprintf(`{"inventory":{"BTC":"%s"},"sleeves":{
			"alpha":{"rule_digest":"%s","units":{"BTC":"0.0025"}}}}`, balance, strings.Repeat("a", 64))
		return router.Simulate(dir, []byte(mutationPolicy), next.fleet, next.evidence, next.at, []byte(positions))
	}
	ok, err := simulate("0.002707247")
	s := ok.Sleeves["alpha"]
	if err != nil || !ok.Locked || ok.Floor.String() != "0.000207247" || ok.Inventory["BTC"] != ok.Floor ||
		s.Action != "DEMOTE" || !s.Halt || s.Route != "ROUTE_SHADOW_ONLY" || len(s.Positions) != 0 ||
		s.Flattened["BTC"] != money.MustParse("0.0025") {
		t.Fatalf("flatten to exact floor: %+v, %v", ok, err)
	}
	// The same flatten would now leave 0.000207246 BTC. Ledger
	// admission must stop it before dispatch and expose no partial plan.
	bad, err := simulate("0.002707246")
	if err == nil || err.Error() != "sleeve exceeds unreserved inventory" || bad.Inventory != nil || bad.Sleeves != nil {
		t.Fatalf("flatten consumes owner inventory: %+v, %v", bad, err)
	}
}

func checkReceiptReplay(t *testing.T) {
	dir := promotedReplay(t)
	first := mutationObservation(0, "5")
	before := first.preview(t, dir).Committed[0]
	first.commit(t, dir, 0)
	after := first.preview(t, dir)
	if len(after.Committed) != 1 || after.Committed[0].Key != before.Key ||
		after.Snapshot.Stages["alpha"] != "paper_allocated" || after.Latest["alpha"].Seq != 1 {
		t.Fatalf("same-bar retry advanced the lifecycle: %+v", after.Snapshot)
	}

	// Simulate a complete synced suffix after an interrupted checkpoint.
	// Advance seq so the repeated key, not sequence or prefix integrity,
	// trips the production identity check. Keep the original key inputs.
	duplicate := before
	duplicate.Seq++
	line, err := json.Marshal(duplicate)
	if err != nil {
		t.Fatal(err)
	}
	root := mutationRoot(t, dir)
	f, err := root.OpenFile("receipts.jsonl", os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.Write(append(line, '\n'))
	if err := f.Close(); err != nil || writeErr != nil {
		t.Fatalf("plant duplicate: %v, %v", writeErr, err)
	}
	read := func(name string) []byte {
		t.Helper()
		raw, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	snapshot, journal := read("snapshot.json"), read("receipts.jsonl")
	next := mutationObservation(1, "15.01")
	n, err := lifecycle.Run(dir, []byte(mutationPolicy), next.fleet, next.evidence, next.at)
	if err == nil || err.Error() != "invalid receipt identity" || n != 0 ||
		!bytes.Equal(snapshot, read("snapshot.json")) || !bytes.Equal(journal, read("receipts.jsonl")) {
		t.Fatalf("duplicate key failed to block the next transition: appended=%d, %v", n, err)
	}
}

func checkOneBarDrift(t *testing.T) {
	dir := promotedReplay(t)
	// Both observations start from the identical committed allocation.
	// A modeled 5 bps makes realized 15 the inclusive healthy boundary.
	ok := mutationObservation(1, "15").preview(t, dir)
	hold := ok.Latest["alpha"]
	if hold.Seq != 2 || hold.From != "paper_allocated" || hold.To != hold.From || hold.Reason != "HOLD" ||
		hold.Metrics["slippage_drift_bps"] != "10" || ok.Snapshot.Allocations["alpha"] != money.MustParse("0.45") {
		t.Fatalf("10 bps lost its allocation: %+v", ok.Snapshot)
	}
	next := mutationObservation(1, "15.01")
	next.commit(t, dir, 1)
	sim := next.preview(t, dir)
	r := sim.Latest["alpha"]
	if len(sim.Committed) != 2 || r.Seq != 2 || !r.At.Equal(next.at) || r.From != "paper_allocated" ||
		r.To != "demoted" || r.Reason != "SLIPPAGE_DRIFT" || r.Metrics["slippage_drift_bps"] != "10.01" ||
		sim.Snapshot.Stages["alpha"] != "demoted" || len(sim.Snapshot.Allocations) != 0 || sim.Snapshot.Cash != money.Int(1) {
		t.Fatalf("10.01 bps did not demote on the first bar: %+v", sim.Snapshot)
	}
}
