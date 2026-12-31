package risk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"gelt/internal/money"
)

func TestTier3FeeSealEvidence(t *testing.T) {
	raw, err := GenerateTier3FeeSeal()
	if err != nil {
		t.Fatal(err)
	}
	var e feeEvidence
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	if !e.Synthetic || !e.Tier3Locked || e.OptionsLiveUnlockUSD != "2500.00" ||
		e.Route != "ROUTE_SHADOW_ONLY" || e.Status != "NOT_QUALIFIED" || e.LiveAllocated != "0.00" ||
		e.OwnerBTCFloor != "0.000207247" || e.ReserveUSD != "50.00" || e.BreakerUSD != "425.00" {
		t.Fatal("lost locked synthetic scope")
	}
	if e.Options != (packageCost{"105", 2, "0.65", "20", "2.81", "5620/21"}) {
		t.Fatal(e.Options)
	}
	for _, tc := range []struct {
		s                                          feeScenario
		fee, current, candidate, equal, move, drag string
		costs, gaps                                []string
	}{
		{e.Maker, "10", "14", "12", "281000/117", "260000/19987", "11.7",
			[]string{"0.585", "1.17", "1.755", "2.34", "2.925"}, []string{"2.225", "1.64", "1.055", "0.47", "-0.115"}},
		{e.Taker, "25", "29", "27", "70250/63", "140000/4993", "25.2",
			[]string{"1.26", "2.52", "3.78", "5.04", "6.3"}, []string{"1.55", "0.29", "-0.97", "-2.23", "-3.49"}},
	} {
		s, v := tc.s, tc.s.Venue
		if v.Status != "PASS" || !v.Tier3Locked || v.Crypto == nil || v.ETF == nil ||
			v.Crypto.ExitUSD != "10" || v.ETF.ExitUSD != "1" || v.ETF.Candidate.DragBPS != "1" ||
			v.Crypto.Current.DragBPS != tc.current || v.Crypto.Candidate.DragBPS != tc.candidate ||
			s.CryptoFeeBPS != tc.fee || s.EqualCostUSD != tc.equal || len(s.Scaling) != 5 {
			t.Fatal(s)
		}
		for i, row := range s.Scaling {
			if row.EquityUSD != []string{"500", "1000", "1500", "2000", "2500"}[i] ||
				row.SleeveUSD != []string{"225", "450", "675", "900", "1125"}[i] ||
				row.OptionsBPS != []string{"56.2", "28.1", "281/15", "14.05", "11.24"}[i] ||
				row.CostUSD != tc.costs[i] || row.GapUSD != tc.gaps[i] ||
				row.BarbellBPS != tc.drag || row.BreakevenBPS != tc.move {
				t.Fatal(row)
			}
			checkFeeBreakeven(t, row, v)
		}
	}
	if e.Maker.Scaling[0].NetUSD != "449.7075" || e.Taker.Scaling[4].NetUSD != "2246.85" {
		t.Fatal("exit drag not applied to gross gains")
	}
	if len(e.Carry) != 3 {
		t.Fatal(e.Carry)
	}
	for i, row := range e.Carry {
		want := carryEdge{"50", int64(72 + i), "350", "450", "10", []string{"-0.5", "0", "0.5"}[i],
			[]string{"broker_usd_sweep", "broker_usd_sweep", "tbill_etf"}[i]}
		if row != want {
			t.Fatal(row)
		}
	}
	if _, err := e.scenario(10, 11, money.Int(1)); err == nil {
		t.Fatal("sealed a venue regression")
	}
}

// Replay both trades at the reported move using each venue's gross exit
// price. Even a sub-cent loss at the purported breakeven is a failure.
func checkFeeBreakeven(t *testing.T, row feeScale, v VenueFeeReport) {
	t.Helper()
	var move money.Decimal
	if err := json.Unmarshal([]byte(`"`+row.BreakevenBPS+`"`), &move); err != nil {
		t.Fatal(err)
	}
	entry := money.MustParse(row.SleeveUSD)
	exit := entry.Add(entry.Mul(move).Quo(money.Int(10000)))
	var pnl money.Decimal
	for _, leg := range []*VenueExitCheck{v.Crypto, v.ETF} {
		rate := money.MustParse(leg.Candidate.DragBPS).Quo(money.Int(10000))
		paid := entry.Add(entry.Mul(rate))
		received := exit.Sub(exit.Mul(rate))
		pnl = pnl.Add(received.Sub(paid))
	}
	if !pnl.IsZero() {
		t.Fatal("nonzero P&L at breakeven", row, pnl)
	}
}

func TestTier3FeeSealIntegrity(t *testing.T) {
	raw, err := GenerateTier3FeeSeal()
	if err != nil {
		t.Fatal(err)
	}
	again, err := GenerateTier3FeeSeal()
	if err != nil || !bytes.Equal(again, raw) || VerifyTier3FeeSeal(raw) != nil {
		t.Fatal("non-repeatable seal", err)
	}
	body, digest, found := strings.Cut(string(raw), `,"sha256":"`)
	sum := sha256.Sum256([]byte(body + "}"))
	if !found || digest != hex.EncodeToString(sum[:])+`"}` {
		t.Fatal("digest does not cover the full evidence")
	}
	// Independent rational reconstruction of the compact v1 evidence.
	if digest != `7e221556d22c4c34ddf64981f7f8adf218090bf45fd36acd8868411294e02555"}` {
		t.Fatal("v1 evidence drift", digest)
	}
	for _, bad := range []string{
		"", body + "}", body + `,"sha256":"` + strings.Repeat("0", 64) + `"}`,
		string(raw) + "{}", string(raw) + "\n\n", strings.Repeat(" ", Tier3FixtureLimit+1),
		strings.Replace(string(raw), `"tier3_locked":true,`, "", 1),
		strings.Replace(string(raw), `"options_live_unlock_usd":"2500.00",`, "", 1),
		strings.Replace(string(raw), `"settlement_days":0`, `"settlement_days":null`, 1),
		strings.Replace(string(raw), `"synthetic":true`, `"synthetic":false,"synthetic":true`, 1),
	} {
		if VerifyTier3FeeSeal([]byte(bad)) == nil {
			t.Fatal("accepted noncanonical evidence")
		}
	}
	for _, change := range []func(*feeEvidence){
		func(e *feeEvidence) { e.Tier3Locked = false },
		func(e *feeEvidence) { e.OptionsLiveUnlockUSD = "2500" },
		func(e *feeEvidence) { e.Maker.Scaling[4].GapUSD = "0" },
		func(e *feeEvidence) { e.Taker.Venue.Crypto.Candidate.SettlementDays++ },
		func(e *feeEvidence) { e.Carry[1].Preferred = "tbill_etf" },
	} {
		var e feeEvidence
		if err := json.Unmarshal(raw, &e); err != nil {
			t.Fatal(err)
		}
		change(&e)
		forged, err := e.seal()
		if err != nil || VerifyTier3FeeSeal(forged) == nil {
			t.Fatal("accepted recomputed digest over changed evidence", err)
		}
	}
}
