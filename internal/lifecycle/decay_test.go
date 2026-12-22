package lifecycle

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/money"
)

func point(s string) *decimal { v := money.MustParse(s); return &v }

func pathEvidence(n int, ret, slip string) evidence {
	d := &decayEvidence{Days: 160, End: start.AddDate(0, 0, -1), Mean: point("0"), Sigma: point("0.01")}
	for i := range n {
		d.Forward = append(d.Forward, decayDay{start.AddDate(0, 0, i), point(ret), point(slip)})
	}
	return evidence{Decay: d, Modeled: point("2")}
}

func TestDecayThresholds(t *testing.T) {
	for _, tc := range []struct {
		n                         int
		ret, reason, metric, want string
	}{
		{10, "-0.0175", "ALPHA_DECAY", "slow_loss", "14"},
		{10, "-0.01749999999999999999", "", "slow_loss", "13.99999999999999999"},
		{10, "-0.0145", "", "loss_watch", "1"},
		{5, "0.037", "FAST_BREAK", "fast_up", "11"},
		{5, "-0.037", "FAST_BREAK", "fast_down", "11"},
		{5, "0.03699999999999999999", "", "fast_up", "10.999999999999999995"},
		{5, "0", "", "slow_loss", "0"},
	} {
		e := pathEvidence(tc.n, tc.ret, "2")
		m := map[string]string{}
		got, err := decaySignal(e, Receipt{}, e.Decay.Forward[tc.n-1].Bar, m, policy{Drift: money.Int(10)})
		if err != nil || got != tc.reason || m[tc.metric] != tc.want {
			t.Errorf("%+v: %q %v %v", tc, got, m, err)
		}
	}
}

func TestDecayDriftWindow(t *testing.T) {
	e := pathEvidence(6, "0.01", "3.5")
	e.Decay.Sigma = point("0.03")
	e.Decay.Forward[0].Slip = point("100")
	for _, tc := range []struct{ model, slip, limit, watch, reason string }{
		{"2", "3.5", "1.5", "1", ""},
		{"2", "3.4999999999999999999", "1.5", "", ""},
		{"0", "1", "1", "1", ""},
		{"-2", "-0.5", "1.5", "1", ""},
		{"2", "12.00000000000000000001", "1.5", "1", "SLIPPAGE_DRIFT"},
	} {
		e.Modeled = point(tc.model)
		for i := 1; i < 6; i++ {
			e.Decay.Forward[i].Slip = point(tc.slip)
		}
		m := map[string]string{}
		reason, err := decaySignal(e, Receipt{}, e.Decay.Forward[5].Bar, m, policy{Drift: money.Int(10)})
		if err != nil || reason != tc.reason || m["return_z"] != "1/3" || m["slippage_threshold_bps"] != tc.limit || m["slippage_watch"] != tc.watch || m["decay_realized_slippage_bps"] != tc.slip {
			t.Fatal(tc, m, reason, err)
		}
	}
}

func TestRejectNoncausalDecay(t *testing.T) {
	for name, mutate := range map[string]func(*decayEvidence){
		"short":          func(d *decayEvidence) { d.Days = 159 },
		"overlap":        func(d *decayEvidence) { d.End = start },
		"flat":           func(d *decayEvidence) { d.Sigma = point("0") },
		"missing":        func(d *decayEvidence) { d.Forward[2].Return = nil },
		"gap":            func(d *decayEvidence) { d.Forward[2].Bar = d.Forward[1].Bar },
		"future":         func(d *decayEvidence) { d.Forward = pathEvidence(6, "0", "2").Decay.Forward },
		"empty window":   func(d *decayEvidence) { d.Forward = nil },
		"nonzero offset": func(d *decayEvidence) { d.Forward[0].Bar = start.In(time.FixedZone("east", 3600)) },
		"loss":           func(d *decayEvidence) { d.Forward[0].Return = point("-1.00000000000000001") },
		"overflow":       func(d *decayEvidence) { d.Sigma = point("1e-500") },
	} {
		e := pathEvidence(5, "0.01", "2")
		mutate(e.Decay)
		if _, err := decaySignal(e, Receipt{}, start.AddDate(0, 0, 4), map[string]string{}, policy{}); err == nil {
			t.Error(name)
		}
	}
}

func decayRun(t *testing.T, dir string, d *decayEvidence, origin, target string, want int) Snapshot {
	t.Helper()
	day := len(d.Forward) - 1
	f, raw, at := inputs(day, "0", "current", "5")
	var rows []evidence
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	rows[0].Decay, rows[0].Start, rows[0].Target = d, origin, target
	extra, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	// MarshalJSON emits Z even for a named zero-offset location.
	if d.End.Location() != time.UTC {
		extra = bytes.ReplaceAll(extra, []byte(`T00:00:00Z`), []byte(`T00:00:00+00:00`))
	}
	n, err := Run(dir, example(t), f, extra, at)
	if err != nil || n != want {
		t.Fatalf("day %d: %d %v", day, n, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &snap); err != nil {
		t.Fatal(err)
	}
	if !snap.Locked || snap.Stages["alpha"] == live {
		t.Fatal(snap)
	}
	return snap
}

func TestDecayDemotionRecovery(t *testing.T) {
	dir := t.TempDir()
	d := pathEvidence(14, "-0.0175", "5").Decay
	for i := 10; i < 14; i++ {
		d.Forward[i].Return = point("0.015")
	}
	for i, want := range []struct{ stage, reason string }{
		{paper, "POLICY_PASSED"}, {demoted, "ALPHA_DECAY"}, {demoted, "WATCH"}, {demoted, "COOLDOWN"}, {shadow, "COOLDOWN_COMPLETE"}, {paper, "POLICY_PASSED"},
	} {
		today := *d
		today.Forward = d.Forward[:9+i]
		snap := decayRun(t, dir, &today, "", "", 1)
		r := snap.Recent[i]
		if r.To != want.stage || r.Reason != want.reason || r.To != paper && (len(snap.Allocations) != 0 || snap.Cash != one) {
			t.Fatal(i, r)
		}
		decayRun(t, dir, &today, "", "", 0)
	}
}

func TestLockedOriginAndTargets(t *testing.T) {
	for _, origin := range []string{paper, live} {
		dir := t.TempDir()
		if origin == paper {
			tick(t, dir, 3, "0", "current", "5", 0, 1)
		}
		initial := ""
		if origin == live {
			initial = live
		}
		d := pathEvidence(5, "0.037", "5").Decay
		s := decayRun(t, dir, d, initial, "", 1)
		r := s.Recent[len(s.Recent)-1]
		if r.From != origin || r.To != demoted || r.Reason != "FAST_BREAK" || s.Cash != one || len(s.Allocations) != 0 {
			t.Fatal(r)
		}
		decayRun(t, dir, d, initial, "", 0)
		if _, err := Digest(DigestInputs{Lifecycle: filepath.Join(dir, "snapshot.json")}, "weekly", start.AddDate(0, 0, 5)); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	s := decayRun(t, dir, pathEvidence(5, "0", "5").Decay, live, demoted, 1)
	if s.Recent[0].Reason != "SAFETY_REQUEST" || s.Recent[0].To != demoted {
		t.Fatal(s)
	}
	dir = t.TempDir()
	tick(t, dir, 0, "0", "current", "5", 0, 1)
	f, e, at := inputs(1, "0", "current", "5")
	before := read(t, filepath.Join(dir, "receipts.jsonl"))
	request := bytes.Replace(e, []byte(`[{`), []byte(`[{"target_stage":"live_allocated",`), 1)
	if _, err := Run(dir, example(t), f, request, at); !errors.Is(err, ErrTier3) || !bytes.Equal(before, read(t, filepath.Join(dir, "receipts.jsonl"))) {
		t.Fatal(err)
	}
	initial := bytes.Replace(request, []byte("target_stage"), []byte("initial_stage"), 1)
	if _, err := Run(t.TempDir(), example(t), f, initial, at); !errors.Is(err, ErrTier3) {
		t.Fatal(err)
	}
}

func TestDecayPrefixFrozen(t *testing.T) {
	dir := t.TempDir()
	s := decayRun(t, dir, pathEvidence(5, "0", "5").Decay, "", "", 1)
	for _, change := range []func(*decayEvidence){
		func(d *decayEvidence) { d.Forward[0].Return = point("-0.01") },
		func(d *decayEvidence) { d.Sigma = point("0.1") },
	} {
		e := pathEvidence(6, "0", "5")
		e.Modeled = point("5")
		change(e.Decay)
		if _, err := decaySignal(e, s.Recent[0], start.Add(5*24*time.Hour), map[string]string{}, policy{}); err == nil {
			t.Fatal("accepted changed history")
		}
	}
}

func TestSameBarDecayAndMissingRecovery(t *testing.T) {
	dir := t.TempDir()
	tick(t, dir, 4, "0", "current", "5", 0, 1)
	d := pathEvidence(5, "0.037", "5").Decay
	s := decayRun(t, dir, d, "", "", 1)
	if s.Recent[1].Reason != "FAST_BREAK" || s.Stages["alpha"] != demoted {
		t.Fatal(s)
	}
	for _, day := range []int{5, 6} {
		s = tick(t, dir, day, "0", "current", "5", 0, 1)
		r := s.Recent[len(s.Recent)-1]
		if r.To != demoted || r.Reason != "INSUFFICIENT_EVIDENCE" || r.Metrics["clean_bars"] != "" || r.Metrics["decay_prefix"] == "" {
			t.Fatal(r)
		}
	}
}

func TestLockedDirectDecision(t *testing.T) {
	f, e, at := inputs(4, "0", "current", "5")
	export, rows, err := parseInputs(f, e)
	if err != nil {
		t.Fatal(err)
	}
	p, err := parsePolicy(example(t))
	if err != nil {
		t.Fatal(err)
	}
	entry := rows["alpha"]
	entry.Target = live
	if _, err := decide(export.Fleet[0], entry, Receipt{To: paper}, at, time.Time{}, p); !errors.Is(err, ErrTier3) {
		t.Fatal(err)
	}
	entry.Target = demoted
	for _, stage := range []string{paper, live} {
		r, err := decide(export.Fleet[0], entry, Receipt{To: stage}, at, time.Time{}, p)
		if err != nil || r.To != demoted || r.Reason != "SAFETY_REQUEST" {
			t.Fatal(r, err)
		}
	}
}

func TestWarmupSafetyExit(t *testing.T) {
	for _, origin := range []string{paper, live} {
		dir := t.TempDir()
		initial := live
		if origin == paper {
			tick(t, dir, 2, "0", "current", "5", 0, 1)
			initial = ""
		}
		d := pathEvidence(4, "-0.1", "5").Decay
		s := decayRun(t, dir, d, initial, demoted, 1)
		r := s.Recent[len(s.Recent)-1]
		if r.From != origin || r.To != demoted || r.Reason != "SAFETY_REQUEST" || r.Metrics["decay_days"] != "4" || r.Metrics["slow_loss"] != "" {
			t.Fatal(r)
		}
		decayRun(t, dir, d, initial, demoted, 0)
	}
}

func TestDecayWarmupAndUTCEquivalence(t *testing.T) {
	dir := t.TempDir()
	for n := 1; n <= 5; n++ {
		d := pathEvidence(n, "0.037", "5").Decay
		if n%2 == 0 {
			zone := time.FixedZone("offset", 0)
			d.End = d.End.In(zone)
			for i := range d.Forward {
				d.Forward[i].Bar = d.Forward[i].Bar.In(zone)
			}
			if !decayMidnight(d.End) || !decayMidnight(d.Forward[0].Bar) {
				t.Fatal("zero offset rejected")
			}
		}
		s := decayRun(t, dir, d, "", "", 1)
		r := s.Recent[n-1]
		if r.To != shadow || r.Metrics["decay_prefix"] == "" {
			t.Fatal(r)
		}
		if n < 5 && (r.Reason != "INSUFFICIENT_EVIDENCE" || r.Metrics["fast_up"] != "") {
			t.Fatal(r)
		}
		if n == 5 && (r.Reason != "FAST_BREAK" || r.Metrics["fast_up"] != "11") {
			t.Fatal(r)
		}
	}
}

func TestSuppressedDecayEnrollment(t *testing.T) {
	dir := t.TempDir()
	tick(t, dir, 2, "0", "current", "5", 0, 1)
	tick(t, dir, 3, "0.26", "current", "5", 0, 1)
	tick(t, dir, 4, "0", "current", "5", 0, 1)
	journal := filepath.Join(dir, "receipts.jsonl")
	binding := filepath.Join(dir, "binding.json")
	original := read(t, journal)

	// The five-day drift is 4 bps, above watch but below hard demotion.
	path := pathEvidence(9, "0", "5").Decay
	path.Forward[0].Slip = point("25")
	first := *path
	first.Forward = path.Forward[:5]
	prefix, err := first.fingerprint(money.Int(5))
	if err != nil {
		t.Fatal(err)
	}
	decayRun(t, dir, &first, "", "", 0)
	checkpointBytes := read(t, binding)
	retry := decayRun(t, dir, &first, "", "", 0)
	historical := retry.Recent[len(retry.Recent)-1]
	var pin checkpoint
	if err := json.Unmarshal(checkpointBytes, &pin); err != nil {
		t.Fatal(err)
	}
	wantPin := decayEnrollment{Receipt: historical.Key, Prefix: prefix, Days: "5"}
	if pin.PendingDecay["alpha"] != wantPin || pin.CooldownResets["alpha"] != historical.Key ||
		historical.Metrics["decay_prefix"] != "" || historical.Metrics["clean_bars"] != "1" {
		t.Fatal("expected durable enrollment and cooldown reset without changing the receipt", pin, historical)
	}
	if !bytes.Equal(original, read(t, journal)) || !bytes.Equal(checkpointBytes, read(t, binding)) {
		t.Fatal("retry changed durable history")
	}

	// Each Run reloads the checkpoint and journal from disk.
	for _, day := range []int{4, 5} {
		f, raw, at := inputs(day, "0", "current", "5")
		var rows []evidence
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatal(err)
		}
		changed := *path
		changed.Forward = append([]decayDay(nil), path.Forward[:day+1]...)
		if day == 4 {
			changed.Sigma = point("0.02")
		} else {
			changed.Forward[0].Slip = point("5")
		}
		rows[0].Decay = &changed
		extra, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Run(dir, example(t), f, extra, at); err == nil {
			t.Fatalf("accepted changed history on day %d", day)
		}
		if !bytes.Equal(original, read(t, journal)) || !bytes.Equal(checkpointBytes, read(t, binding)) {
			t.Fatal("rejection changed durable history")
		}
	}
	for _, day := range []int{5, 6} {
		s := tick(t, dir, day, "0", "current", "5", 0, 1)
		r := s.Recent[len(s.Recent)-1]
		if r.To != demoted || r.Reason != "INSUFFICIENT_EVIDENCE" || r.Metrics["clean_bars"] != "" || r.Metrics["decay_prefix"] != prefix || r.Metrics["decay_days"] != "5" {
			t.Fatal(r)
		}
	}
	if bytes.Contains(read(t, binding), []byte(`"PendingDecay"`)) {
		t.Fatal("checkpoint retained pending enrollment after receipt handoff")
	}
	for i, want := range []string{demoted, shadow} {
		nextPath := *path
		nextPath.Forward = path.Forward[:8+i]
		s := decayRun(t, dir, &nextPath, "", "", 1)
		r := s.Recent[len(s.Recent)-1]
		if r.To != want || r.Metrics["clean_bars"] != []string{"1", "2"}[i] {
			t.Fatal(r)
		}
	}
	if !bytes.HasPrefix(read(t, journal), original) {
		t.Fatal("historical receipts rewritten")
	}
}
