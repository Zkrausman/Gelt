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
	for _, tuple := range [][3]string{
		{"macro6_120d", "donchian_55_20", "invvol"},
		{"macro6_120d", "donchian_55_20", "spyscale"},
		{"macro6_120d", "volcap_55_20", "invvol"},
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
	if len(manifestReplays) != 9 {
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
