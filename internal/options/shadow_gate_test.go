package options

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

type gateFixture struct {
	l ForwardLedger
	s StressReport
	c LiquidityReport
}

func gateReplay(t *testing.T, terms ContractTerms, days []Snapshot, spots map[string]money.Decimal, dte int) gateFixture {
	t.Helper()
	cash, fee := money.Int(500), money.MustParse("0.655")
	l, err := ReplayForwardLedger(days, spots, cash, fee, dte)
	if err != nil {
		t.Fatal(err)
	}
	c, err := terms.ReplayLiquidityCalibration(days, spots, cash, fee, dte)
	if err != nil {
		t.Fatal(err)
	}
	return gateFixture{l, stressFixture(t, days, spots, "500", dte), c}
}

func (f gateFixture) wire(t *testing.T) [3][]byte {
	t.Helper()
	var raw [3][]byte
	for i, obj := range []any{f.l, f.s, f.c} {
		b, err := json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		raw[i] = b
	}
	return raw
}

func gateCheck(t *testing.T, raw [3][]byte, want string) ShadowGateReport {
	t.Helper()
	r, err := EvaluateShadowGate(raw[0], raw[1], raw[2])
	if err != nil || r.Verdict != want || len(r.Roots) != 3 ||
		r.StressLocks != (StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"}) ||
		!slices.Contains(r.Reasons, "per_root_fills_unproven") || !slices.Contains(r.Reasons, "fill_rate_floor_unset") {
		t.Fatal(err, r)
	}
	return r
}

func TestShadowGateCaptureCommitment(t *testing.T) {
	terms, days, spots := calibrationSeries(t, "SPY")
	f := gateReplay(t, terms, days[:2], spots, 11)
	r := gateCheck(t, f.wire(t), "HOLD")
	if !r.Bound || r.InputSHA256 != f.l.InputSHA256 || r.Natural == nil || r.Natural.Closed != 1 ||
		r.Roots[0].Natural != nil || r.Roots[2].Natural.Closed != 1 || len(r.Calibration) != 9 ||
		r.Calibration[1].Filter != nil || r.Calibration[1].Survival != nil {
		t.Fatal(r)
	}
	early := ledgerFixture(t, 7, "SPY")
	early.At = early.At.Add(-time.Minute)
	three := gateReplay(t, terms, []Snapshot{early, days[0], days[1]}, spots, 11)
	if three.c.Sessions != 2 || f.c.FirstAt != three.c.FirstAt || f.c.LastAt != three.c.LastAt ||
		f.l.InputSHA256 != three.s.InputSHA256 || three.l.InputSHA256 == three.c.InputSHA256 {
		t.Fatal("fixture lost intraday distinction")
	}
	r = gateCheck(t, three.wire(t), "HOLD")
	if r.Bound || r.Natural != nil || !slices.Contains(r.Reasons, "capture_cohort_unproven") {
		t.Fatal(r)
	}
	f.l.Sessions[0].SHA256 = f.l.Sessions[1].SHA256
	if gateCheck(t, f.wire(t), "HOLD").Bound {
		t.Fatal("trusted copied digest")
	}
}

func TestShadowGateForcedExit(t *testing.T) {
	terms, days, spots := calibrationSeries(t, "IBIT", "QQQ", "SPY")
	healthy := gateCheck(t, gateReplay(t, terms, days, spots, 2).wire(t), "HOLD")
	if healthy.Natural == nil || healthy.Natural.Closed != 3 || *healthy.Natural.Survival != money.Int(1) ||
		len(healthy.Stress) != 3 || *healthy.Calibration[0].Filter != money.Int(1) {
		t.Fatal(healthy)
	}
	for _, row := range healthy.Roots {
		if row.Verdict != "HOLD" || row.Natural.Closed != 1 {
			t.Fatal(row)
		}
	}
	days[1] = changeLedgerDay(t, days[1], func(c *chainRecord) { c.Quotes = c.Quotes[1:] })
	pending := gateCheck(t, gateReplay(t, terms, days[:7], spots, 2).wire(t), "HOLD")
	if pending.Natural == nil || pending.Natural.Survival != nil || pending.Natural.Due != 0 {
		t.Fatal(pending)
	}
	f := gateReplay(t, terms, days, spots, 2)
	r := gateCheck(t, f.wire(t), "DEMOTE")
	if r.Roots[0].Root != "IBIT" || r.Roots[0].Verdict != "DEMOTE" || len(r.Roots[0].Missed) != 7 ||
		r.Roots[1].Verdict != "HOLD" || r.Roots[2].Verdict != "HOLD" || r.Natural.Survival.String() != "2/3" ||
		r.Calibration[0].Survival.String() != "2/3" {
		t.Fatal(r)
	}
	f.s.Tiers[0].Rolls[0].Scheduled = "2025-02-18"
	if gateCheck(t, f.wire(t), "HOLD").Natural != nil {
		t.Fatal("trusted wrong deadline")
	}
}

func TestShadowGateHolidayAndUnprovenMiss(t *testing.T) {
	terms, days, spots := calibrationSeries(t, "SPY")
	f := gateReplay(t, terms, days[:6], spots, 4)
	r := gateCheck(t, f.wire(t), "HOLD")
	if r.Natural == nil || r.Natural.Closed != 1 || f.l.FlattenedAtDTE2 != 0 {
		t.Fatal(r)
	}
	f.s.Tiers[2].Due++
	if gateCheck(t, f.wire(t), "HOLD").Natural != nil {
		t.Fatal("pooled count inferred missed exit")
	}
	f = gateReplay(t, terms, days, spots, 2)
	f.c.Grid[0].Observations = nil
	if !slices.Contains(gateCheck(t, f.wire(t), "HOLD").Reasons, "inconsistent_diagnostics") {
		t.Fatal("ignored missing observations")
	}
}

func TestShadowGateExplicitSafetyOnly(t *testing.T) {
	terms, days, spots := calibrationSeries(t, "SPY")
	f := gateReplay(t, terms, days, spots, 2)
	for _, mutate := range []func(*gateFixture){
		func(x *gateFixture) { x.l.Tier3Locked = false },
		func(x *gateFixture) { x.s.Route = "other" },
		func(x *gateFixture) { x.c.OptionsLiveUnlockUSD = "2499.99" },
		func(x *gateFixture) { x.s.Tiers[2].LiveAllocated = "0.01" },
		func(x *gateFixture) { x.c.Grid[8].Tier3Locked = false },
	} {
		x := f
		mutate(&x)
		r := gateCheck(t, x.wire(t), "DEMOTE")
		for _, row := range r.Roots {
			if row.Verdict != "DEMOTE" {
				t.Fatal(r)
			}
		}
	}
	for _, key := range []string{`"tier3_locked":true,`, `"closed_count":1,`} {
		raw := f.wire(t)
		raw[0] = bytes.Replace(raw[0], []byte(key), nil, 1)
		if !slices.Contains(gateCheck(t, raw, "HOLD").Reasons, "incomplete_receipts") {
			t.Fatal(key)
		}
	}
	raw := f.wire(t)
	for _, bad := range [][]byte{append([]byte(`{"tier3_locked":true,`), raw[0][1:]...), append(raw[0], '1'), []byte(`{"route":"x","unknown":1}`)} {
		if _, err := EvaluateShadowGate(bad, raw[1], raw[2]); err == nil {
			t.Fatal("accepted malformed receipt")
		}
	}
}

func TestShadowGateWidenedOnlyMiss(t *testing.T) {
	terms, days, spots := calibrationSeries(t, "SPY")
	days[7] = changeLedgerDay(t, days[7], func(c *chainRecord) { c.Quotes[1].Bid = "0.10" })
	f := gateReplay(t, terms, days, spots, 2)
	r := gateCheck(t, f.wire(t), "DEMOTE")
	if r.Natural.Closed != 1 || !slices.Equal(r.Roots[2].Missed, []string{"stress_1.5", "stress_2"}) ||
		r.Stress[0].Closed != 1 || r.Calibration[0].Closed != 1 {
		t.Fatal(r)
	}
	// A contradictory natural tier cannot establish a coherent missed exit.
	f.s.Tiers[0].Rolls[0].ExitBid = ptrGatePrice("1.99")
	if gateCheck(t, f.wire(t), "HOLD").Natural != nil {
		t.Fatal("accepted contradictory natural prices")
	}
}

func ptrGatePrice(text string) *money.Decimal {
	value := money.MustParse(text)
	return &value
}

func TestShadowGateIndependentVeto(t *testing.T) {
	terms, days, spots := calibrationSeries(t, "IBIT", "SPY")
	days[0] = changeLedgerDay(t, days[0], func(c *chainRecord) { c.Quotes[0].Bid = "0.50" })
	f := gateReplay(t, terms, days, spots, 2)
	tier := &f.s.Tiers[0]
	if tier.SkippedWide != 1 || tier.Closed != 1 || gateCheck(t, f.wire(t), "HOLD").Natural == nil {
		t.Fatal("expected one wide IBIT and one natural SPY close")
	}
	veto, spy := &tier.Rolls[0], &tier.Rolls[1]
	veto.EntryAsk = spy.EntryAsk
	if gateCheck(t, f.wire(t), "HOLD").Natural != nil {
		t.Error("accepted veto with entry legs")
	}
	veto.EntryAsk = nil
	spy.State, spy.HeldAt, spy.Reason, spy.GapSessions = "UNRESOLVED_HOLD", spy.ClosedAt, "long_missing", 1
	spy.ClosedAt, spy.CloseDTE, spy.ExitBid, spy.ExitAsk = nil, nil, nil, nil
	tier.Closed, tier.Flattened, tier.Open, tier.Unresolved, tier.GapSessions = 0, 0, 1, 1, 1
	if gateCheck(t, f.wire(t), "HOLD").Natural != nil {
		t.Fatal("IBIT veto hid contradictory SPY quote evidence")
	}
}
