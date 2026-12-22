package backtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/pkg/rules"
)

const (
	dossierPass    = "PASS"
	dossierFail    = "FAIL"
	dossierMissing = "MISSING_EVIDENCE"
)

type dossierManifest struct {
	Schema, StrategyID, ConfigSHA256, Source, Origin string
	AsOf                                             time.Time
	Pins                                             map[string]string
}

type DossierCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type DossierFold struct {
	Window QualificationWindow `json:"window"`
	Bars   int                 `json:"scored_bars"`
	Net    money.WireDecimal   `json:"net_usd"`
}

type Dossier struct {
	Status   string         `json:"status"`
	Manifest string         `json:"manifest_sha256"`
	Strategy string         `json:"strategy_id,omitempty"`
	Config   string         `json:"config_sha256,omitempty"`
	Checks   []DossierCheck `json:"checks"`
	Folds    []DossierFold  `json:"folds,omitempty"`
	Markdown string         `json:"markdown"`
}

func (d *Dossier) add(name, status, reason string) {
	d.Checks = append(d.Checks, DossierCheck{name, status, reason})
	if status == dossierFail || d.Status == dossierPass {
		d.Status = status
	}
}

func (d *Dossier) render() {
	var b strings.Builder
	fmt.Fprintf(&b, "# Offline dossier · %s\n\nManifest `%s`. No activation authority.\n\n", d.Status, d.Manifest)
	if d.Strategy != "" {
		fmt.Fprintf(&b, "Strategy `%s` · config `%s`\n\n", d.Strategy, d.Config)
	}
	for _, c := range d.Checks {
		fmt.Fprintf(&b, "- %s · %s · %s\n", c.Name, c.Status, c.Reason)
	}
	for i, f := range d.Folds {
		fmt.Fprintf(&b, "\nFold %d · %s to %s · %d bars · %s USD net\n", i+1, f.Window.Start.Format(time.RFC3339), f.Window.End.Format(time.RFC3339), f.Bars, f.Net.String())
	}
	d.Markdown = b.String()
}

func pinned(root *os.Root, name, pin string) ([]byte, string) {
	if root == nil || pin == "" {
		return nil, dossierMissing
	}
	st, err := root.Lstat(name)
	if err != nil {
		return nil, dossierMissing
	}
	const limit = 16 << 20
	if !st.Mode().IsRegular() || st.Size() > limit {
		return nil, dossierFail
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, dossierMissing
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, dossierMissing
	}
	if len(data) > limit || qualificationDigest(data) != pin || !rules.UnambiguousJSON(data) {
		return nil, dossierFail
	}
	return data, dossierPass
}

func strictDossierJSON(raw []byte, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil
}

var syntheticSource = regexp.MustCompile("(?i)synthetic|fixture|invented|simulated|mock|demo|fake|(^|[^a-z])(test|sample|toy|unknown|unverified)([^a-z]|$)")

// ReadDossier requires an independently pinned index. It never discovers
// files or substitutes one stage's receipt for another missing artifact.
func ReadDossier(root *os.Root, pin string) (d Dossier) {
	d.Status = dossierPass
	defer d.render()
	raw, status := pinned(root, "manifest.json", pin)
	if status != dossierPass {
		d.add("manifest", status, "manifest unavailable or invalid JSON or pin")
		return
	}
	d.Manifest = pin
	var m dossierManifest
	if !strictDossierJSON(raw, &m) || m.Schema != "gelt.dossier.v1" || m.Origin != "authorized_local" ||
		strings.TrimSpace(m.Source) == "" || syntheticSource.MatchString(m.Source) || !dossierDay(m.AsOf) ||
		len(m.Pins) > 8 {
		d.add("manifest", dossierFail, "invalid or non-native provenance")
		return
	}
	files := map[string][]byte{}
	for _, key := range []string{"packet", "plan", "tape", "qualification", "replay", "stress-plan", "stress", "decay"} {
		name := key + ".json"
		data, s := pinned(root, name, m.Pins[name])
		if s != dossierPass {
			d.add(key, s, "unavailable file or invalid JSON or pin")
		} else {
			files[key] = data
		}
	}
	if files["packet"] == nil || files["plan"] == nil || files["tape"] == nil {
		return
	}
	c := new(rules.Registry).Compile(files["packet"])
	var envelope struct {
		Packet json.RawMessage `json:"packet"`
	}
	var p QualificationPlan
	var t nativeTape
	if !strictDossierJSON(files["packet"], &envelope) || c.Status != rules.Accepted ||
		c.Config.Rights != "native-local-offline-only" || c.Digest != m.ConfigSHA256 ||
		c.Config.StrategyID != m.StrategyID ||
		!strictDossierJSON(files["plan"], &p) || p.Source != m.Source || p.ConfigSHA256 != m.ConfigSHA256 ||
		(len(p.Metadata) != 0 && string(p.Metadata) != "null") ||
		!strictDossierJSON(files["tape"], &t) || t.Source != m.Source || t.Synthetic || t.Origin != "native" || t.Pair != c.Config.Symbol {
		d.add("identity", dossierFail, "strategy, plan or native tape mismatch")
		return
	}
	for _, r := range t.Rows {
		if r.Synthetic {
			d.add("identity", dossierFail, "synthetic row")
			return
		}
	}
	if !m.AsOf.Before(c.Config.ExpiresAt) {
		d.add("identity", dossierFail, "expired strategy")
		return
	}
	d.Strategy, d.Config = m.StrategyID, c.Digest
	run := func(plan string) QualificationReceipt {
		return Qualify(files["packet"], files[plan], m.Pins[plan+".json"], m.Pins["tape.json"], bytes.NewReader(files["tape"]))
	}
	q := run("plan")
	if q.Status == "NOT_PROVED" {
		d.add("native replay", dossierMissing, q.Reason)
		return
	}
	if q.Status != dossierPass {
		d.add("native replay", dossierFail, q.Reason)
	}
	for _, fold := range q.Folds {
		n, err := money.Parse(fold.Strategy.NetAccountingPnLUnits)
		net, e := money.NewWireDecimal(n.Quo(money.Int(100000000)), 8)
		if err != nil || e != nil {
			d.add("fold", dossierFail, "invalid net amount")
			return
		}
		d.Folds = append(d.Folds, DossierFold{fold.Window, fold.ScoredBars, net})
	}
	d.receipt("qualification", files["qualification"], q)
	d.receipt("replay", files["replay"], q)
	if files["stress-plan"] != nil {
		var sp QualificationPlan
		if !strictDossierJSON(files["stress-plan"], &sp) || !adverse(p, sp) {
			d.add("stress", dossierFail, "stress must change only both adverse rates upward")
		} else {
			d.receipt("stress", files["stress"], run("stress-plan"))
		}
	}
	if data := files["decay"]; data != nil {
		d.decay(data, m, q.Folds[len(q.Folds)-1].Window.End)
	}
	return
}

// Require the entire deterministic qualifier output, including all decisions,
// controls, source identity, counted bars and exact per-fold windows.
func (d *Dossier) receipt(name string, raw []byte, q QualificationReceipt) {
	if raw == nil {
		return
	}
	expected, err := json.Marshal(q)
	var compact bytes.Buffer
	switch {
	case err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(compact.Bytes(), expected):
		d.add(name, dossierFail, "receipt differs from pinned recomputation")
	case q.Status == dossierFail:
		d.add(name, dossierFail, q.Reason)
	case q.Status == "NOT_PROVED":
		d.add(name, dossierMissing, q.Reason)
	default:
		for _, fold := range q.Folds {
			if len(fold.Fills) > 0 {
				d.add(name, dossierPass, "pinned receipt reproduced, all folds within limits")
				return
			}
		}
		d.add(name, dossierMissing, "no strategy fills to evaluate")
	}
}

func adverse(p, s QualificationPlan) bool {
	increased := func(a, b string) bool {
		x, ok := executionScenarioRate(a)
		y, valid := executionScenarioRate(b)
		return ok && valid && y > x
	}
	if !increased(p.Costs.BuyAdverseBps, s.Costs.BuyAdverseBps) || !increased(p.Costs.SellAdverseBps, s.Costs.SellAdverseBps) {
		return false
	}
	s.Costs.BuyAdverseBps = p.Costs.BuyAdverseBps
	s.Costs.SellAdverseBps = p.Costs.SellAdverseBps
	return reflect.DeepEqual(p, s)
}
