package barbell500

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gelt/internal/money"
)

const candidateJSON = `{
	"schema":"gelt.barbell.candidate.v1","candidate":"synthetic",
	"etf_variant":"macro6_lowvol_60","crypto_variant":"volcap_55_20",
	"allocator":"fixed","hard_floor_usd":"425.00","peak_dd_pct":"0.15",
	"enforce_breaker":false,"cost_multipliers":[1,2,3]}`

func TestManifestRefusalsBeforeTapeAccess(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ from, to string }{
		{`"schema"`, `"extra":1,"schema"`},
		{`"schema"`, `"Schema"`},
		{`"schema"`, `"schema":"bad","schema"`},
		{`"schema"`, `"split":"holdout","split":"trainval","schema"`},
		{`"schema"`, `"split":null,"schema"`},
		{`"schema"`, `"split":"","schema"`},
		{`"schema"`, `"split":"holdout","schema"`},
		{`v1`, `v2`},
		{`"synthetic"`, `"  "`},
		{`"425.00"`, `425`},
		{`425.00`, `425.00000000000000000000001`},
		{`425.00`, `4.25e2`},
		{`425.00`, `425/1`},
		{`425.00`, `-425`},
		{`425.00`, `0`},
		{`0.15`, `0.15000000000000000001`},
		{`0.15`, `0.16`},
		{`0.15`, `NaN`},
		{`"0.15"`, `0.15`},
		{`"enforce_breaker":false,`, ``},
		{`false`, `null`},
		{`false`, `"false"`},
		{`[1,2,3]`, `[]`},
		{`[1,2,3]`, `[1,2]`},
		{`[1,2,3]`, `[1,2,3,4]`},
		{`[1,2,3]`, `[1,3,2]`},
		{`[1,2,3]`, `[1,2,3.0]`},
		{`"schema"`, `"etf_tape_sha256":"","schema"`},
		{`"schema"`, `"crypto_tape_sha256":null,"schema"`},
		{`"schema"`, `"crypto_tape_sha256":"bogus","schema"`},
		{`}`, `} {}`},
		{`}`, `} garbage`},
	} {
		raw := strings.Replace(candidateJSON, tc.from, tc.to, 1)
		if _, err := EvaluateManifest([]byte(raw), "", ""); raw == candidateJSON || !errors.Is(err, errManifest) {
			t.Errorf("%s -> %s: %v", tc.from, tc.to, err)
		}
	}
}

func TestUnsupportedManifests(t *testing.T) {
	t.Parallel()
	for _, tuple := range [][3]string{
		{"macro6_120d", "signedvar_volcap_55_20", "fixed"},
		{"macro6_lowvol_60", "signedvar_volcap_55_20", "spyscale"},
		{"macro6_trend200", "signedvar_volcap_55_20", "invvol"},
		{"macro6_120d", "signedvar_55_20", "fixed"},
		{"macro6_lowvol_60", "signedvar_55_20", "spyscale"},
		{"macro6_trend200", "signedvar_55_20", "invvol"},
		{"macro6_120d", "donchian_55_20", "other"},
		{"macro6_120d", "donchian_55_20", "fixed_25bp"},
		{"macro6_lowvol_60", "donchian_55_20", "fixed_25bp"},
		{"macro6_trend200", "volcap_55_20", "fixed_25bp"},
		{"macro6_monthmin_veto", "volcap_55_20", "fixed_25bp"},
		{"macro6_monthmin_veto", "volcap_55_20", "spyscale"},
		{"macro6_monthmin_veto", "donchian_55_20", "fixed"},
		{"macro6_monthmin_veto", "donchian_55_20", "invvol"},
		{"macro6_120d", "donchian_55_20", "spyscale"},
		{"macro6_120d", "volcap_55_20", "other"},
		{"macro6_120d", "volcap_55_20", "spyscale"},
		{"macro6_lowvol_60", "donchian_55_20", "fixed"},
		{"macro6_lowvol_60", "donchian_55_20", "invvol"},
		{"macro6_lowvol_60", "donchian_55_20", "spyscale"},
		{"macro6_lowvol_60", "volcap_55_20", "other"},
		{"macro6_trend200", "volcap_55_20", "spyscale"},
		{"macro6_trend200", "donchian_55_20", "fixed"},
		{"macro6_trend200", "donchian_55_20", "invvol"},
		{"macro6_skew252_monthly", "volcap_55_20", "spyscale"},
		{"macro6_skew252_monthly", "donchian_55_20", "fixed"},
		{"macro6_skew252_monthly", "donchian_55_20", "invvol"},
	} {
		raw := strings.NewReplacer("macro6_lowvol_60", tuple[0], "volcap_55_20", tuple[1], "fixed", tuple[2]).Replace(candidateJSON)
		if _, err := EvaluateManifest([]byte(raw), "", ""); err == nil || err.Error() != "unsupported manifest combination" {
			t.Errorf("tuple %q: %v", tuple, err)
		}
	}
}

func putTape(t *testing.T, path string, tape Tape) string {
	t.Helper()
	raw, err := json.Marshal(tape)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return digest(raw)
}

func TestManifestPinsAndDefaultSplit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e, c := synthetic(false), synthetic(true)
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	eh, ch := putTape(t, ep, e), putTape(t, cp, c)
	pins := fmt.Sprintf(`"etf_tape_sha256":%q,"crypto_tape_sha256":%q,`, eh, ch)
	raw := strings.NewReplacer("{", "{"+pins, "425.00", "425", "0.15", "0.1500").Replace(candidateJSON)
	got, err := EvaluateManifest([]byte(raw), ep, cp)
	want, replayErr := ReplayWithLowVol(e, c, Audit)
	if err != nil || replayErr != nil || got.Split != "trainval" || got.EnforceBreaker ||
		got.Status != "FAIL" || got.Gates.NoTrips || got.Gates.DrawdownOK || got.Gates.Passed ||
		!reflect.DeepEqual(got.Result, want) || got.ETFSHA256 != eh || got.CryptoSHA256 != ch {
		t.Fatalf("audit parity: %+v %v %v", got, err, replayErr)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, tc := range []struct{ path, label string }{{"etf", "ETF"}, {"crypto", "crypto"}} {
		path := tc.path
		// Removing the final newline preserves JSON semantics but changes the pin.
		data, err := root.ReadFile(path)
		if err != nil || root.WriteFile(path, data[:len(data)-1], 0600) != nil {
			t.Fatal("could not mutate raw tape")
		}
		if _, err := EvaluateManifest([]byte(raw), ep, cp); err == nil || err.Error() != tc.label+": tape SHA-256 mismatch" {
			t.Errorf("accepted changed %s: %v", path, err)
		}
		if err := root.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestManifestAirlock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	for _, spot := range []bool{false, true} {
		for _, ts := range []int64{1757548800, 1757548801} {
			e, c := synthetic(false), synthetic(true)
			bad := &e
			if spot {
				bad = &c
			}
			bad.Sessions[2] = ts
			putTape(t, ep, e)
			putTape(t, cp, c)
			if _, err := EvaluateManifest([]byte(candidateJSON), ep, cp); !errors.Is(err, errCutoff) {
				t.Errorf("spot=%t ts=%d: %v", spot, ts, err)
			}
		}
	}
	for _, raw := range []string{
		`{"sessions":[1757548800],"sessions":[1]}`,
		`{"Sessions":[1757548800],"sessions":[1]}`,
		`{"bars":{"GLD":[],"GLD":[]}}`,
		`{"unknown":1}`, `{} {}`,
	} {
		if decodeObject([]byte(raw), new(Tape)) == nil {
			t.Errorf("accepted ambiguous tape %s", raw)
		}
	}
}

func TestTrend200ManifestParity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		allocator, profile string
		replay             replayFunc
	}{
		{"fixed", "legacy_etf_5_5_crypto_15_25_bp", ReplayWithTrend200Fixed},
		{"invvol", "batch23_etf_5_5_crypto_25_25_bp", ReplayWithTrend200InvVol},
	} {
		name := "barbell500-volcap-trend200-" + tc.allocator
		raw, err := fs.ReadFile(os.DirFS("../../testdata/barbell_manifests"), name+".json")
		if err != nil {
			t.Fatal(err)
		}
		for _, crash := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/crash=%t", tc.allocator, crash), func(t *testing.T) {
				t.Parallel()
				e, c, i := trend200Fixture()
				if crash {
					// Remain long through a 50% gap, then recover.
					e.Bars["GLD"][i][1], e.Bars["GLD"][i+1][0] = "120", "50"
				}
				dir := t.TempDir()
				ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
				eh, ch := putTape(t, ep, e), putTape(t, cp, c)
				got, err := EvaluateManifest(raw, ep, cp)
				if err != nil {
					t.Fatal(err)
				}
				want, err := tc.replay(e, c, EnforceBreaker)
				if err != nil || len(got.Runs) != 3 || !reflect.DeepEqual(got.Result, want) {
					t.Fatalf("exact replay mismatch: %v", err)
				}
				if got.Candidate != name || got.Split != "trainval" || !got.EnforceBreaker ||
					got.CostProfile != tc.profile || got.Qualification != "NOT_QUALIFIED" ||
					got.ETFSHA256 != eh || got.CryptoSHA256 != ch || got.ManifestSHA256 != digest(raw) ||
					got.Route != Route || !got.Tier3Locked || got.Gates.Passed == crash {
					t.Fatal("manifest identity, gate or authority mismatch")
				}
				for j, r := range got.Runs {
					if r.Stress != int64(j+1) || r.Halted != crash || r.Dust != 0 {
						t.Fatalf("tier %d: %+v", j+1, r)
					}
					if crash {
						if got.Status != "FAIL" || !slices.Equal(r.Hard, []string{"2023-03-07"}) ||
							!slices.Equal(r.Peak, r.Hard) || r.Flattened["GLD"] != "2023-03-08" ||
							r.Sides != [2]int{2, 0} {
							t.Fatalf("hard floor and peak: %+v", r)
						}
						continue
					}
					// Two full $225 ETF round trips at 1.1x and 1.2x gross
					// before any resizing. Check the fills independently.
					fee := money.Int(5 * r.Stress).Quo(money.Int(10000))
					size := capUSD.Quo(one.Add(fee))
					wantFees := size.Mul(money.MustParse("4.3")).Mul(fee)
					if got.Status != "EVALUATED" || r.Sides != [2]int{4, 2} ||
						r.Fees[0] != wantFees || r.Fees[1].Sign() <= 0 ||
						len(r.Hard)+len(r.Peak) != 0 || r.Final.Cmp(money.Int(500)) <= 0 {
						t.Fatalf("exit/re-entry: %+v", r)
					}
				}
			})
		}
	}
}

func TestSkew252ManifestComparisons(t *testing.T) {
	t.Parallel()
	legacy, prior := 0, 0
	for tuple := range manifestReplays {
		if tuple[0] == volTarget || tuple[0] == cappedCore {
			continue
		}
		if tuple[1] == "signedvar_volcap_55_20" {
			continue
		}
		prior++
		if tuple[1] != "signedvar_55_20" {
			legacy++
		}
	}
	if legacy != 15 || prior != 19 || len(manifestReplays) != 25 {
		t.Fatalf("unexpected dispatch set: %d", len(manifestReplays))
	}
	e, c, _ := skewFixture()
	// Make the standalone stress observable independently of the common window.
	jan := slices.Index(e.Sessions, int64(1641168000)) // 2022-01-03
	e.Bars["TLT"][jan-1][1] = "110"
	e.Bars["TLT"][jan+1][0] = "50"
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	putTape(t, ep, e)
	putTape(t, cp, c)
	raw := strings.NewReplacer("macro6_lowvol_60", "macro6_skew252_monthly", "false", "true").Replace(candidateJSON)
	got, err := EvaluateManifest([]byte(raw), ep, cp)
	if err != nil || got.Status != "FAIL" || got.Gates.Passed || len(got.Monthly) != 7 || !got.Runs[0].Halted {
		t.Fatalf("primary gates or diagnostics missing: %v", err)
	}
	seen := map[[3]int]bool{}
	for _, row := range got.Monthly {
		key := [3]int{0, 0, row.Lag}
		if row.Standalone {
			key[0] = 1
		}
		if row.Control {
			key[1] = 1
		}
		if seen[key] || key == [3]int{} || row.Lag < 0 || row.Lag > 1 || len(row.Runs) != 3 {
			t.Fatalf("unexpected diagnostic %v", key)
		}
		seen[key] = true
		for _, r := range row.Runs {
			if r.Halted != (row.Lag == 0) || r.Sides[0] < 2 {
				t.Fatalf("extra session did not shift entry past gap: %v %+v", key, r)
			}
			if row.Standalone && (r.Sides[1] != 0 || !r.Fees[1].IsZero() ||
				(row.Lag == 0 && r.Flattened["TLT"] != "2022-01-05")) {
				t.Fatalf("standalone stress %v: %+v", key, r)
			}
		}
	}
}

func TestManifestYearsCrossYearGap(t *testing.T) {
	t.Parallel()
	e, c := yearGapFixture()
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	putTape(t, ep, e)
	putTape(t, cp, c)
	for _, variant := range []string{"volcap", "donchian"} {
		name := "barbell500-120d-" + variant + "-invvol"
		raw, err := fs.ReadFile(os.DirFS("../../cmd/gelt-qualify/testdata/manifests"), name+".json")
		if err != nil {
			t.Fatal(err)
		}
		got, err := EvaluateManifest(raw, ep, cp)
		if err != nil || got.Status != "FAIL" || got.Qualification != "NOT_QUALIFIED" ||
			got.Candidate != name || len(got.Years) != 9 || len(got.Runs) != 3 {
			t.Fatalf("unexpected %s report: %v", variant, err)
		}
		for i, run := range got.Runs {
			// Enter Dec 31, then gap down on Jan 1. Both breakers latch
			// on one date and sell on Jan 2. No artificial year-end fill.
			f := money.Int(25 * run.Stress).Quo(money.Int(10000))
			size := capUSD.Quo(one.Add(f))
			open := money.Int(500)
			dec := open.Sub(size.Mul(f))
			jan := dec.Sub(size.Quo(money.Int(2)))
			final := money.Int(275).Add(size.Mul(money.MustParse("1.1")).Mul(one.Sub(f)))
			if !run.Halted || run.Flattened["BTC/USD"] != "2024-01-02" ||
				!slices.Equal(run.Hard, []string{"2024-01-01"}) || !slices.Equal(run.Peak, run.Hard) {
				t.Fatalf("gap failed to latch: %+v", run)
			}
			want := []ManifestYear{
				{run.Stress, 2023, open, dec, dec.Quo(open).Sub(one), one.Sub(dec.Quo(open)), 0},
				{run.Stress, 2024, dec, final, final.Quo(dec).Sub(one), one.Sub(jan.Quo(dec)), 1},
				{run.Stress, 2025, final, final, money.Decimal{}, money.Decimal{}, 0},
			}
			if !slices.Equal(got.Years[3*i:3*i+3], want) {
				t.Fatalf("unexpected calendar path: %+v vs %+v", got.Years[3*i:3*i+3], want)
			}
		}
	}
}

func TestManifestYearsCausalityAndReconciliation(t *testing.T) {
	t.Parallel()
	e, c := yearGapFixture()
	m := candidateManifest{ETFVariant: "macro6_120d", CryptoVariant: "volcap_55_20", Allocator: "invvol"}
	path := func() ([]ManifestYear, []Run) {
		res, err := ReplayWith120dVolCapInvVol(e, c, Audit)
		if err != nil {
			t.Fatal(err)
		}
		years, err := manifestYears(m, e, c, Audit, res.Runs)
		if err != nil {
			t.Fatal(err)
		}
		return years, res.Runs
	}
	before, _ := path()
	btc := c.Bars["BTC/USD"]
	n := len(btc)
	btc[n-3][1], btc[n-1][0] = "105", "125"
	after, runs := path()
	for i := range runs {
		j := 3 * i
		if !slices.Equal(before[j:j+2], after[j:j+2]) || before[j+2].Net == after[j+2].Net ||
			after[j+1].Trips != 1 || runs[i].Halted {
			t.Fatal("future fill affected prior years or failed to affect 2025")
		}
	}
	runs[0].Fees[1] = runs[0].Fees[1].Add(one)
	if _, err := manifestYears(m, e, c, Audit, runs); err == nil {
		t.Fatal("published years from an unreconciled path")
	}
}

func TestCalendarYearsLocalHighAndTripDates(t *testing.T) {
	t.Parallel()
	marks := make([]money.Decimal, (end-start)/day)
	for i := range marks {
		marks[i] = money.Int(500)
	}
	marks[1] = money.Int(600)
	marks[302] = money.Int(475) // 2024-01-01
	r := Run{Stress: 1, Final: money.Int(500), MaxDD: one.Sub(money.Int(475).Quo(money.Int(600))),
		Peak: []string{"2023-03-07"}}
	years, err := calendarYears(marks, r)
	if err != nil || years[0].Trips != 1 || years[1].Trips != 0 || years[1].MaxDD != money.MustParse("0.05") ||
		!years[2].MaxDD.IsZero() || !years[2].Net.IsZero() {
		t.Fatalf("high or continuing breaker reset incorrectly: %+v %v", years, err)
	}
	if _, err := calendarYears(marks[:len(marks)-1], r); err == nil {
		t.Fatal("incomplete calendar accepted")
	}
	r.Peak = []string{"2025-09-11"}
	if _, err := calendarYears(marks, r); err == nil {
		t.Fatal("out-of-window episode accepted")
	}
}

func TestFixed25bpManifestYears(t *testing.T) {
	t.Parallel()
	e, c := yearGapFixture()
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	putTape(t, ep, e)
	putTape(t, cp, c)
	for _, variant := range []string{"macro6_120d", "macro6_lowvol_60"} {
		raw := strings.NewReplacer("macro6_lowvol_60", variant, `"fixed"`, `"fixed_25bp"`, "false", "true").Replace(candidateJSON)
		report, err := EvaluateManifest([]byte(raw), ep, cp)
		if err != nil || len(report.Years) != 9 || report.CostProfile != "batch23_etf_5_5_crypto_25_25_bp" || report.Status != "FAIL" {
			t.Fatal(err, report.Status)
		}
		for i, r := range report.Runs {
			f := money.Int(25 * r.Stress).Quo(money.Int(10000))
			entry := money.Int(225).Quo(one.Add(f))
			if !r.Halted || r.Flattened["BTC/USD"] != "2024-01-02" || r.Fees[1] != entry.Mul(money.MustParse("2.1")).Mul(f) ||
				report.Years[3*i].Closing != money.Int(275).Add(entry) || report.Years[3*i+1].Trips != 1 || report.Years[3*i+2].Closing != r.Final {
				t.Fatal(variant, r)
			}
		}
	}
}

func TestSignedManifestDispatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	e, c := signedFixture()
	putTape(t, ep, e)
	putTape(t, cp, c)
	for _, variant := range []string{"120d", "lowvol"} {
		name := "barbell500-" + variant + "-signedvar-invvol"
		raw, err := fs.ReadFile(os.DirFS("../../cmd/gelt-qualify/testdata/manifests"), name+".json")
		if err != nil {
			t.Fatal(err)
		}
		for _, allocator := range []string{"invvol", "fixed_25bp"} {
			candidate := strings.ReplaceAll(string(raw), "invvol", allocator)
			m, _, err := parseManifest([]byte(candidate))
			if err != nil || m.CryptoVariant != "signedvar_55_20" || m.Allocator != allocator ||
				m.ETFVariant != map[string]string{"120d": "macro6_120d", "lowvol": "macro6_lowvol_60"}[variant] {
				t.Fatalf("wrong tuple: %+v %v", m, err)
			}
			report, err := EvaluateManifest([]byte(candidate), ep, cp)
			if err != nil || len(report.Runs) != 3 || len(report.Years) != 9 || !report.EnforceBreaker ||
				!report.Tier3Locked || report.Route != Route || report.Qualification != "NOT_QUALIFIED" ||
				report.CostProfile != "batch23_etf_5_5_crypto_25_25_bp" || report.Candidate != strings.ReplaceAll(name, "invvol", allocator) {
				t.Fatalf("bad report %s/%s: %v", variant, allocator, err)
			}
			for i, r := range report.Runs {
				fee := money.Int(25 * r.Stress).Quo(money.Int(10000))
				size := capUSD.Quo(one.Add(fee))
				want := money.Int(275).Add(size.Mul(money.MustParse("1.1")).Mul(one.Sub(fee)))
				if r.Sides != [2]int{0, 2} || r.Final != want || report.Years[3*i].Closing != want || r.Halted {
					t.Fatalf("%s/%s: ETH next-open fills or matched fees differ: %+v", variant, allocator, r)
				}
			}
		}
	}
}

func TestSignedVolCapManifestDispatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	e, c := signedFixture()
	putTape(t, ep, e)
	for _, variant := range []string{"120d", "lowvol"} {
		name := "barbell500-" + variant + "-signedvar-volcap-invvol"
		raw, err := fs.ReadFile(os.DirFS("../../cmd/gelt-qualify/testdata/manifests"), name+".json")
		if err != nil {
			t.Fatal(err)
		}
		for _, allocator := range []string{"invvol", "fixed_25bp"} {
			candidate := []byte(strings.ReplaceAll(string(raw), "invvol", allocator))
			m, _, err := parseManifest(candidate)
			if err != nil || m.CryptoVariant != "signedvar_volcap_55_20" || m.Allocator != allocator ||
				m.ETFVariant != map[string]string{"120d": "macro6_120d", "lowvol": "macro6_lowvol_60"}[variant] {
				t.Fatal(m, err)
			}
			for _, jump := range []string{"140", "105"} {
				c.Bars["ETH/USD"][55][1] = jump
				putTape(t, cp, c)
				got, err := EvaluateManifest(candidate, ep, cp)
				if err != nil || len(got.Runs) != 3 || len(got.Years) != 9 || !got.EnforceBreaker ||
					got.CostProfile != "batch23_etf_5_5_crypto_25_25_bp" || got.Qualification != "NOT_QUALIFIED" ||
					!got.Tier3Locked || got.Route != Route || got.Gates.Passed != (jump == "105") {
					t.Fatalf("%s/%s jump=%s err=%v", variant, allocator, jump, err)
				}
				for i, r := range got.Runs {
					want, sides := money.Int(500), 0
					if jump == "105" {
						fee := money.Int(25 * r.Stress).Quo(money.Int(10000))
						want = money.Int(275).Add(capUSD.Quo(one.Add(fee)).Mul(money.MustParse("1.1")).Mul(one.Sub(fee)))
						sides = 2
					}
					if r.Sides != [2]int{0, sides} || r.Final != want || got.Years[3*i].Closing != want || r.Halted {
						t.Fatal("incorrect combined gate, exit or fees", r)
					}
				}
			}
		}
	}
}

func TestVolTargetMandatoryManifestGate(t *testing.T) {
	t.Parallel()
	dir := privateStage(t)
	ep, cp := filepath.Join(dir, "macro.json"), filepath.Join(dir, "coinbase.json")
	e, c := synthetic(false), synthetic(true)
	// Profitable common window with no ETF positions. A 30% opening
	// gap on the second 2022 session fails 12% DD without a 15% trip.
	for _, rows := range e.Bars {
		for _, r := range rows {
			r[0], r[1] = "100", "100"
		}
	}
	i := slices.Index(e.Sessions, int64(1641168000))
	e.Bars["GLD"][i-1][1] = "101"
	e.Bars["GLD"][i+1][0] = "70"
	c.Bars["BTC/USD"][57][0] = "110"
	putTape(t, ep, e)
	putTape(t, cp, c)
	for _, tc := range [][2]string{{volTarget, "fixed_25bp"}, {cappedCore, "invvol"}} {
		raw := strings.NewReplacer("macro6_lowvol_60", tc[0], "volcap_55_20", "signedvar_volcap_55_20", "fixed", tc[1], "false", "true").Replace(candidateJSON)
		r, err := EvaluateManifest([]byte(raw), ep, cp)
		if err != nil || r.Bear == nil || r.Bear.Passed || r.Gates.Passed || r.Status != "FAIL" ||
			!r.Gates.PositiveNet2x || !r.Gates.DrawdownOK || !r.Gates.NoTrips || !r.Gates.NoDust || len(r.Years) != 9 ||
			r.Bear.Tiers[1].Trips != 0 || r.Bear.Tiers[1].MaxDD.Cmp(money.MustParse("0.12")) <= 0 {
			t.Fatalf("stress did not independently block %s: %v %+v %+v", tc[0], err, r.Gates, r.Bear)
		}
		for _, bad := range []string{strings.Replace(raw, "true", "false", 1), strings.Replace(raw, tc[1], "fixed", 1)} {
			if _, _, err := parseManifest([]byte(bad)); err == nil {
				t.Fatal("accepted altered defense", bad)
			}
		}
	}
}
