package router

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

// Exercise the real CUSUM and hard-breach decisions in both directions.
// Only the synthetic lifecycle journal lives on disk, inside the test.
func TestMultiSleeveLifecycleIsolation(t *testing.T) {
	policy, err := os.ReadFile("../../cmd/gelt-lifecycle/capital.small500.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	f, e, at := oracleBar(t, 0, []shock{{}, {}}, []int{0, 1})
	if n, err := lifecycle.Run(dir, policy, f, e, at); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	for _, event := range []shock{
		{Reason: "ALPHA_DECAY", Days: 10, Return: "-0.0175"},
		{Reason: "FAST_BREAK", Days: 5, Return: "0.037"},
		{Reason: "FAST_BREAK", Days: 5, Return: "-0.037"},
		{Reason: "DRAWDOWN_BREACH", Drawdown: "0.25000001"},
		{Reason: "SLIPPAGE_DRIFT", Slip: "15.00000001"},
	} {
		for i, id := range []string{leadBarbell, orthogonalBench} {
			events := []shock{{}, {}}
			events[i] = event
			f, e, at := oracleBar(t, 1, events, []int{1, 0})
			sim, err := lifecycle.Preview(dir, policy, f, e, at)
			if err != nil {
				t.Fatal(err)
			}
			hit, survivor := sim.Latest["ab"[i:i+1]], sim.Latest["ba"[i:i+1]]
			if hit.From != "paper_allocated" || hit.To != "demoted" || hit.Reason != event.Reason ||
				survivor.To != "paper_allocated" || survivor.Reason != "HOLD" || !sim.Snapshot.Locked {
				t.Fatal(hit, survivor)
			}
			step := SleeveBarStep{BTCUSD: money.Int(80000)}
			wantLead, wantBench := money.Int(0), money.MustParse("0.0025")
			if i == 0 {
				step.LeadReason = hit.Reason
			} else {
				step.BenchReason = hit.Reason
				wantLead, wantBench = wantBench, wantLead
			}
			tape := []SleeveBarStep{step, step, {BTCUSD: money.Int(90000)}}
			got, err := VerifyMultiSleeveIsolation(lifecycle.Small500(), tape)
			if err != nil || len(got.Bars) != 3 || !got.Tier3Locked || got.OwnerBTCFloor.String() != "0.000207247" ||
				got.ReserveUSD != money.Int(50) || got.HaltUSD != money.Int(425) {
				t.Fatal(got, err)
			}
			for bar, b := range got.Bars {
				equity := money.Int(450)
				if bar == 2 {
					equity = money.Int(475)
				}
				if b.LeadBTC != wantLead || b.BenchBTC != wantBench || b.InventoryBTC.String() != "0.002707247" ||
					b.CashUSD != money.Int(250) || b.EquityUSD != equity || b.AccountHalted ||
					bar == 0 && !slices.Equal(b.Flattened, []string{id}) || bar != 0 && len(b.Flattened) != 0 {
					t.Fatal(id, event, bar, b)
				}
			}
		}
	}
}

func TestMultiSleeveBreakerPrecedence(t *testing.T) {
	for _, tc := range []struct{ price, equity string }{
		{"75000", "425"}, {"74999.999999999999", "424.999999999999995"},
	} {
		for _, reason := range []string{"", "ALPHA_DECAY"} {
			got, err := VerifyMultiSleeveIsolation(lifecycle.Small500(), []SleeveBarStep{
				{BTCUSD: money.MustParse("75000.000000000001")},
				{BTCUSD: money.MustParse(tc.price), BenchReason: reason},
				{BTCUSD: money.Int(200000)},
			})
			if err != nil {
				t.Fatal(err)
			}
			first := got.Bars[0]
			if first.AccountHalted || first.CashUSD.String() != "50" || first.EquityUSD.String() != "425.000000000000005" ||
				first.InventoryBTC.String() != "0.005207247" || len(first.Flattened) != 0 {
				t.Fatal(first)
			}
			for i, b := range got.Bars[1:] {
				if !b.AccountHalted || !b.LeadBTC.IsZero() || !b.BenchBTC.IsZero() ||
					b.EquityUSD.String() != tc.equity || b.CashUSD != b.EquityUSD || b.InventoryBTC.String() != "0.000207247" ||
					i == 0 && !slices.Equal(b.Flattened, []string{leadBarbell, orthogonalBench}) || i == 1 && len(b.Flattened) != 0 {
					t.Fatal(b)
				}
			}
		}
	}
}

func TestMultiSleeveRejectsInvalidEvidence(t *testing.T) {
	profile := lifecycle.Small500()
	hold := SleeveBarStep{BTCUSD: money.Int(90000)}
	for _, tape := range [][]SleeveBarStep{
		nil, {{}}, {{BTCUSD: money.Int(-1)}}, {hold, {BTCUSD: hold.BTCUSD, LeadReason: "UNKNOWN"}},
		{{BTCUSD: money.Int(3999)}}, // Dust cannot produce a terminal exit.
		{hold, {BTCUSD: hold.BTCUSD, BenchReason: "live_allocated"}},
	} {
		r, err := VerifyMultiSleeveIsolation(profile, tape)
		if err == nil || r.Bars != nil || len(tape) == 2 && tape[1].BenchReason != "" && !errors.Is(err, lifecycle.ErrTier3) {
			t.Fatal(tape, r, err)
		}
	}
	profile.Halt = money.MustParse("424.999999999")
	if _, err := VerifyMultiSleeveIsolation(profile, []SleeveBarStep{hold}); err == nil {
		t.Fatal("accepted changed breaker")
	}
}

func TestMultiSleeveOwnerBillionth(t *testing.T) {
	var book PaperBook
	profile := lifecycle.Small500()
	s, err := isolationSnapshot(profile, &book, 0, SleeveBarStep{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := isolationAdvance(&book, s, money.Int(90000), money.MustParse(OwnerBTCFloor)); err != nil {
		t.Fatal(err)
	}
	step := SleeveBarStep{BTCUSD: money.Int(90000), LeadReason: "FAST_BREAK", BenchReason: "SLIPPAGE_DRIFT"}
	s, err = isolationSnapshot(profile, &book, 1, step)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := isolationAdvance(&book, s, step.BTCUSD, money.MustParse("0.005207246")); err == nil {
		t.Fatal("accepted one billionth BTC short")
	}
}

func TestMultiSleevePermutations(t *testing.T) {
	start := time.Now()
	r, err := VerifyMultiSleeveSuite()
	t.Logf("%d sequences in %s", r.Sequences, time.Since(start))
	if err != nil || r.Sequences != 148 || r.Bars != 572 || r.Isolated != 128 || r.BreakerTrips != 36 || r.LiveRefusals != 2 {
		t.Fatal(r, err)
	}
}
