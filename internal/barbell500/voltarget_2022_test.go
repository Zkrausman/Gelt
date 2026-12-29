package barbell500

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gelt/internal/money"
)

func TestVolTargetExactGrossAndFees(t *testing.T) {
	t.Parallel()
	for _, tc := range [][2]string{
		{"0", "225"}, {"0.12", "225"}, {"0.12000000000000000001", "224.99"},
		{"0.18", "150"}, {"0.26999999999999999999", "100"}, {"0.27", "100"},
		{"0.27000000000000000001", "99.99"},
	} {
		sd := money.MustParse(tc[0])
		got := targetGross(sd.Mul(sd))
		if got != money.MustParse(tc[1]) {
			t.Fatal(tc, got)
		}
		b := invFixture()[0]
		if err := rebalanceTarget(b, 0, "GLD", got); err != nil {
			t.Fatal(err)
		}
		if got.Cmp(b.floor) < 0 {
			if b.sides != 0 || b.held != "" || b.cash != capUSD {
				t.Fatal("sub-floor gross rounded up")
			}
		} else if b.units.Cmp(got) > 0 || b.mark.Add(b.fees) != capUSD ||
			got == b.floor && (b.units != b.floor || b.cash != money.MustParse("124.95")) {
			t.Fatal("fee eroded exact floor or spent reserve", tc, b)
		}
	}
	b := invFixture()[0]
	for i, g := range []string{"150", "149.99", "99.99"} {
		if err := rebalanceTarget(b, i, "GLD", money.MustParse(g)); err != nil {
			t.Fatal(err)
		}
		if i == 1 && b.units != money.Int(140) {
			t.Fatal("did not trim conservatively")
		}
	}
	if b.sides != 3 || b.switches != 2 || b.held != "" || b.cash.Add(b.fees) != capUSD {
		t.Fatal("trim, floor exit or cash mismatch", b)
	}
}

func TestVolTargetCompletedReturnsAndSPY(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 202)
	for i := range rows {
		rows[i].close = money.Int(100)
	}
	rows[178].close = money.Int(1)
	rows[199].close = money.Int(101)
	rows[200].close = money.Int(900)
	// Nineteen zero returns and a single 1% gain.
	want := money.Int(19 * 252).Quo(money.Int(400 * 10000))
	if annualVariance(rows, 200) != want {
		t.Fatal("wrong population window")
	}
	rows[200].close = one
	if annualVariance(rows, 200) != want || annualVariance(rows, 201) == want {
		t.Fatal("current close leaked or completed return ignored")
	}
	rows[178].close, rows[199].close = money.Int(100), money.Int(100)
	for _, s := range []string{"QQQ", "SMH", "XLE"} {
		if !equityVeto(s, rows, 199) || !equityVeto(s, rows, 200) {
			t.Fatal("insufficient history or SMA equality allowed", s)
		}
		rows[199].close = money.MustParse("100.000000000000000001")
		if equityVeto(s, rows, 200) || !equityVeto(s, rows, 201) {
			t.Fatal("SPY decision not strictly prior", s)
		}
		rows[199].close = money.Int(100)
	}
	if equityVeto("GLD", rows, 201) || equityVeto("TLT", rows, 201) {
		t.Fatal("equity veto applied to defensive assets")
	}
}

func TestVolTargetCoreAndUncappedControl(t *testing.T) {
	t.Parallel()
	for _, variant := range []string{lowVolControl, cappedCore} {
		ctrl := manifestControl{books: invFixture()}
		for k := range ctrl.marks {
			for range 21 {
				ctrl.marks[k] = append(ctrl.marks[k], capUSD)
			}
		}
		ctrl.marks[1][20] = money.Int(250)
		p := pathPolicy{window: 20, defense: &defensePlan{variant: variant}}
		resize, err := ctrl.step([2]int{1, 1}, "GLD", true, p)
		want := money.Int(300)
		if variant == cappedCore {
			want = capUSD
		}
		if err != nil || !resize || ctrl.limits != (invLimits{want, money.Int(150)}) {
			t.Fatal("wrong ETF clamp or residual redistribution", ctrl.limits, err)
		}
		if resize, err = ctrl.step([2]int{2, 2}, "", false, p); err != nil || resize || ctrl.limits[0] != want {
			t.Fatal("frozen cap changed")
		}
	}
}

func TestVolTargetBearGateAndTripUnion(t *testing.T) {
	t.Parallel()
	var b bearStress
	for i := range b.Tiers {
		b.Tiers[i].Sessions = 251
		b.Tiers[i].finish(Run{Stress: int64(i + 1), MaxDD: money.MustParse("0.11999999999999999999"), Final: money.Int(500)})
	}
	b.score()
	if !b.Passed {
		t.Fatal("strictly below threshold")
	}
	b.Tiers[2].MaxDD = money.MustParse("0.12")
	b.score()
	if b.Passed {
		t.Fatal("12% equality passed")
	}
	b.Tiers[2].finish(Run{Stress: 3, Final: money.Int(500), Hard: []string{"2022-01-04"}, Peak: []string{"2022-01-04"}})
	b.score()
	if b.Passed || b.Tiers[2].Trips != 1 {
		t.Fatal("simultaneous trip mishandled")
	}
}

func TestVolTargetBearExecutionAndCashAttribution(t *testing.T) {
	t.Parallel()
	etf := synthetic(false)
	i := slices.Index(etf.Sessions, int64(1641168000))
	etf.Bars["QQQ"][i-1][1] = "110"
	etf.Bars["QQQ"][i+1][0] = "50"
	etf.Bars["TLT"][i-1][1] = "111"
	e, err := parse(etf, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{lowVolControl, volTarget, floorOnly, cappedCore} {
		plan := planDefense(e, etf.Sessions, v)
		b, err := plan.bear(e, etf.Sessions)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range b.Tiers {
			if r.Sessions != 260 || r.Sides[1] != 0 || !r.Fees[1].IsZero() {
				t.Fatal("bear calendar or crypto contamination", r)
			}
			if v == lowVolControl {
				if b.Passed || r.Trips != 1 || !r.Halted || r.Invested != 1 || r.Sides[0] != 2 {
					t.Fatal("missing control loss", r)
				}
			} else if !b.Passed || r.Final != money.Int(500) || r.Invested != 0 ||
				(v == cappedCore && r.VetoCash != 1) || (v != cappedCore && r.FloorCash != 1) {
				t.Fatal("veto substituted runner-up or misclassified idle cash", v, r)
			}
		}
	}
}

func TestVolTargetIdentity(t *testing.T) {
	t.Parallel()
	e, c := Tape{Source: "macro"}, Tape{Source: "coinbase"}
	if !defenseInputs(e, c, macroDigest, coinbaseDigest, "coinbase") ||
		defenseInputs(e, c, macroDigest, alpacaDigest, "coinbase") ||
		defenseInputs(e, c, macroDigest, coinbaseDigest, "alpaca") ||
		defenseInputs(e, c, "wrong", coinbaseDigest, "coinbase") ||
		defenseInputs(Tape{Source: "synthetic"}, c, macroDigest, coinbaseDigest, "coinbase") {
		t.Fatal("venue or pin authentication")
	}
}

func privateStage(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-test00")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestVolTargetRejectsPathsBeforeReading(t *testing.T) {
	t.Parallel()
	dir := privateStage(t)
	ep, cb, ap := dir+"/macro.json", dir+"/coinbase.json", dir+"/alpaca.json"
	// A read of this harmless malformed object would give a decode error.
	if err := os.WriteFile(ep, []byte("bad fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(privateStage(t), "unapproved")
	if err := os.WriteFile(outside, []byte("bad fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][3]string{{outside, cb, ap}, {ep, outside, ap}, {ep, cb, outside},
		{ep, ap, cb}, {ep, cb, dir + "/../alpaca.json"}, {ep, cb, privateStage(t) + "/alpaca.json"}} {
		if _, err := VolTargetStress(args[0], args[1], args[2]); !errors.Is(err, errStage) {
			t.Fatal("unexpected access before validating all paths", args, err)
		}
	}
	raw := strings.NewReplacer("macro6_lowvol_60", volTarget, "volcap_55_20", "signedvar_volcap_55_20", "fixed", "fixed_25bp", "false", "true").Replace(candidateJSON)
	if _, err := EvaluateManifest([]byte(raw), ep, outside); !errors.Is(err, errStage) {
		t.Fatal("manifest opened ETF before rejecting crypto path", err)
	}
	for _, link := range []func(string, string) error{os.Symlink, os.Link} {
		if err := link(outside, cb); err != nil {
			t.Fatal(err)
		}
		if _, _, err := stagedTape(cb, nil); !errors.Is(err, errStage) {
			t.Fatal("followed an alias", err)
		}
		if err := os.Remove(cb); err != nil {
			t.Fatal(err)
		}
	}
}
