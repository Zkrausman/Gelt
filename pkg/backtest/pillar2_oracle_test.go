package backtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestPillar2Provenance(t *testing.T) {
	var v struct {
		SHA256            map[string]string
		Provenance, Decay [][]string
		Z                 map[string]float64
	}
	digest := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	b, err := os.ReadFile("../../testdata/pillar2_oracle_vectors.json")
	if err != nil || digest(b) != "326f0b999a6fb2ca1c503b15fad418e05a7a2caf82036b636ec96e94e02e23aa" || json.Unmarshal(b, &v) != nil {
		t.Fatal("vectors", err)
	}
	manifest, files := dossierInputs(t)
	for k, raw := range files {
		if digest(raw) != v.SHA256[k] {
			t.Fatal(k)
		}
	}
	var base QualificationReceipt
	if json.Unmarshal(files["qualification"], &base) != nil || manifest.ConfigSHA256 != v.SHA256["config"] || base.ScoredBars != 2 || len(base.Folds) != 1 {
		t.Fatal("fixture")
	}
	for _, tc := range v.Provenance {
		m, f := manifest, maps.Clone(files)
		op, old, newText, want, bad := tc[0], tc[1], tc[2], tc[3], tc[4]
		replace := func(k string) {
			f[k] = bytes.Replace(f[k], []byte(old), []byte(newText), 1)
			if bytes.Equal(f[k], files[k]) {
				t.Fatal(tc)
			}
		}
		switch op {
		case "Origin":
			m.Origin = strings.Replace(m.Origin, old, newText, 1)
		case "Source":
			m.Source = strings.Replace(m.Source, old, newText, 1)
		case "base", "plan-pin", "tape-pin", "manifest-pin":
		default:
			replace(op)
		}
		root, pin := dossierRoot(t, m, f)
		plan, tape := digest(f["plan"]), digest(f["tape"])
		if op == "base" && pin != v.SHA256["manifest"] {
			t.Fatal(pin)
		}
		if op == "manifest-pin" {
			pin = strings.Replace(pin, old, newText, 1)
		}
		if op == "plan-pin" || op == "tape-pin" {
			k := strings.TrimSuffix(op, "-pin")
			replace(k)
			if err := root.WriteFile(k+".json", f[k], 0600); err != nil {
				t.Fatal(err)
			}
		}
		reader := bytes.NewReader(f["tape"])
		q := Qualify(f["packet"], f["plan"], plan, tape, reader)
		if q.ConfigSHA256 != m.ConfigSHA256 || q.PlanSHA256 != digest(f["plan"]) {
			t.Fatal(tc)
		}
		if want == "invalid_or_changed_plan" {
			if reader.Len() != len(f["tape"]) || q.DatasetSHA256 != "" {
				t.Fatal(tc)
			}
		} else if q.DatasetSHA256 != digest(f["tape"]) {
			t.Fatal(tc)
		}
		if want == "PASS" {
			q.DatasetSHA256 = base.DatasetSHA256
			if !bytes.Equal(fixtureJSON(t, q), files["qualification"]) {
				t.Fatal(tc, q.Status, q.Reason)
			}
		} else if q.Status != "NOT_PROVED" || q.Reason != want {
			t.Fatal(tc, q.Status, q.Reason)
		}
		d := ReadDossier(root, pin)
		var failed []string
		for _, c := range d.Checks {
			if c.Status == "FAIL" {
				failed = append(failed, c.Name)
			}
		}
		if bad == "PASS" && (d.Status != "PASS" || len(d.Checks) != 4 || len(failed) > 0) || bad != "PASS" && (d.Status != "FAIL" || strings.Join(failed, ",") != bad) {
			t.Fatal(tc, d.Markdown)
		}
	}
	for _, tc := range v.Decay {
		m := manifest
		var r monitorReport
		days, err := strconv.Atoi(tc[0])
		if err != nil || json.Unmarshal(files["decay"], &r) != nil {
			t.Fatal(tc)
		}
		code, kind := tc[1], tc[2]
		m.AsOf = r.Start.AddDate(0, 0, days-1)
		r.Bar, r.Evidence[0].Bar, r.Days, r.Detector.Day = m.AsOf, m.AsOf, days, days
		r.Reference.Days, r.Rolling.Days = 20, 20
		*r.Rolling.Expectancy, *r.Rolling.Hit, *r.RollingZ, *r.Detector.Z = .001, 1, v.Z["mid"], v.Z["mid"]
		if kind == "mixed" {
			*r.Rolling.Hit = .5
		}
		if z, ok := v.Z[kind]; ok {
			*r.Detector.Z = z
		}
		*r.Delta["expectancy"] = *r.Rolling.Expectancy - *r.Reference.Expectancy
		*r.Delta["hit_rate"] = *r.Rolling.Hit - *r.Reference.Hit
		r.Confidence.Forward = monitorBounds{Limitation: fixtureJSON(t, code)}
		if code == "interval" {
			r.Confidence.Forward = monitorBounds{Lower: json.RawMessage("0"), Upper: json.RawMessage("0.002")}
		}
		raw := fixtureJSON(t, r)
		if kind == "omit" {
			raw = bytes.Replace(raw, []byte(`"Lower":null,`), nil, 1)
		}
		d := Dossier{Status: "PASS"}
		d.decay(raw, m, base.Folds[0].Window.End)
		if len(d.Checks) != 1 || d.Checks[0].Name != "decay" || d.Status != tc[3] || d.Checks[0].Status != d.Status {
			t.Fatal(tc, d.Checks)
		}
		reason := d.Checks[0].Reason
		if d.Status == "FAIL" && reason != "monitor history or detector fails healthy checks" || d.Status == "PASS" && code != "interval" && !strings.Contains(reason, code) {
			t.Fatal(tc, reason)
		}
	}
}
