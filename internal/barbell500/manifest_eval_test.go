package barbell500

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
