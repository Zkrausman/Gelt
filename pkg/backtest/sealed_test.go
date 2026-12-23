package backtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/pkg/rules"
)

const hourlyMechanics = `{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"BTC/USD","timeframe":"1h","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":0,"session_utc_start":0,"session_utc_end":0,"atr_period":0,"atr_trail_mult_bps":0,"signals":[{"kind":"donchian_channel","n":1,"m":1}]}`

const allocationMechanics = `{"schema":"crypto-rules/v5.1","venue":"alpaca","symbols":["BTC/USD"],"timeframe":"1d","position":"LONG","cash":"zero","feature":"bollinger_reversion","window":20,"band_mult_bps":20000,"top_k":0,"sizing":"rv20","target_vol_bps":100,"stop":"atr_trail","atr_period":14,"atr_mult_bps":30000}`

const pair52 = `{"schema":"crypto-rules/v5.2","venue":"alpaca","symbols":["SOL/USD","BTC/USD"],"timeframe":"1d","position":"LONG","cash":"zero","feature":"pairs_spread_reversion","window":20,"band_mult_bps":20000,"vol_cap_bps":0,"top_k":0,"sizing":"rv20","target_vol_bps":10000,"stop":"atr_trail","atr_period":14,"atr_mult_bps":30000}`

const channel52 = `{"schema":"crypto-rules/v5.2","venue":"alpaca","symbols":["SOL/USD"],"timeframe":"1d","position":"LONG","cash":"zero","feature":"donchian_breakout_vol","window":5,"band_mult_bps":0,"vol_cap_bps":0,"top_k":0,"sizing":"rv20","target_vol_bps":10000,"stop":"atr_trail","atr_period":14,"atr_mult_bps":30000}`

func mechanicsPlan(r sealedRule, pin string) SealedPlan {
	start, w := r.bounds()
	candidates := []string{r.digest, factoryDigest("invented-A"), factoryDigest("invented-B")}
	slices.Sort(candidates)
	lo, hi := int64(-10000), int64(10000)
	return SealedPlan{Schema: "gelt.sealed.v1", SourceSHA256: factorySource, DatasetSHA256: pin, ConfigSHA256: r.digest,
		Candidates: candidates, FamilySHA256: factoryDigest(candidates), Window: w, FrozenAt: start,
		HoldoutSHA256: factoryDigest(map[string]any{"source_sha256": factorySource, "timeframe": r.frame, "end": w.Start.Unix(), "holdout_end": w.End.Unix()}),
		InitialCash:   "100", MinSamples: 1, MinNetReturnBps: &lo, MaxDrawdownBps: &hi}
}

// Invented candles enter only downstream of provenance. Never replace a
// trusted pin, write a native fixture or run a historical qualification.
func mechanicsFrames(r sealedRule) [][]rules.HourV5 {
	frames := make([][]rules.HourV5, 40)
	for i := range frames {
		at := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * r.step)
		for j, s := range r.symbols {
			price := 100 + i%3
			if i == 29 {
				price = 60
				if r.warm == 0 || r.v52 != nil || len(r.symbols) > 1 {
					price = 140 + j
				}
			}
			x := big.NewRat(int64(price), 1)
			frames[i] = append(frames[i], rules.HourV5{Symbol: s, TS: at, Known: at.Add(r.step), Open: x, High: x, Low: x, Close: x})
		}
	}
	return frames
}

func TestSealedMechanics(t *testing.T) {
	symbols := []string{"AVAX/USD", "BTC/USD", "ETH/USD", "LINK/USD", "LTC/USD", "SOL/USD"}
	rotation := strings.NewReplacer(`["BTC/USD"]`, string(fixtureJSON(t, symbols)), "bollinger_reversion", "momentum_rotation", `"top_k":0`, `"top_k":2`, `"band_mult_bps":20000`, `"band_mult_bps":0`).Replace(allocationMechanics)
	regime := strings.NewReplacer(`["SOL/USD"]`, string(fixtureJSON(t, symbols)), "donchian_breakout_vol", "regime_trend_filter", `"top_k":0`, `"top_k":2`, `"vol_cap_bps":0`, `"vol_cap_bps":10000`).Replace(channel52)
	var packets []string
	for _, frame := range []string{"1h", "1d"} {
		for _, packet := range []string{regime, pair52, strings.Replace(channel52, `["SOL/USD"]`, string(fixtureJSON(t, symbols)), 1)} {
			packets = append(packets, strings.Replace(packet, "1d", frame, 1))
		}
	}
	for _, s := range symbols {
		packets = append(packets, strings.ReplaceAll(hourlyMechanics, "BTC/USD", s))
		for _, frame := range []string{"1d", "1h"} {
			packets = append(packets, strings.NewReplacer("SOL/USD", s, "1d", frame).Replace(channel52))
			for _, feature := range []string{"bollinger_reversion", "keltner_reversion"} {
				packets = append(packets, strings.NewReplacer("BTC/USD", s, "1d", frame, "bollinger_reversion", feature).Replace(allocationMechanics))
			}
		}
	}
	packets = append(packets, rotation, strings.ReplaceAll(rotation, "1d", "1h"))
	for _, packet := range packets {
		r, ok := compileSealed([]byte(packet))
		if !ok {
			t.Fatal(packet)
		}
		if packet == allocationMechanics && r.digest != "e061d11bd6b934c9877127fada2b8ea429c700a8c7da06041648e0c124b9dbee" {
			t.Fatal("factory canonical digest", r.digest)
		}
		if packet == rotation && r.digest != "6d5ee366c9ec3fff133ff3f9fb25b7eec8493d9e5c69a3eb74cd7e6bd420e3bf" {
			t.Fatal("rotation digest", r.digest)
		}
		p := mechanicsPlan(r, "")
		frames := mechanicsFrames(r)
		p.Window = QualificationWindow{frames[30][0].TS, frames[39][0].Known}
		score := func() QualificationReceipt {
			return r.score(QualificationReceipt{Status: "NOT_PROVED"}, p, frames, 30, 10000000000)
		}
		q := score()
		if q.Status != "PASS" || q.ScoredBars != 10 || len(q.Sealed.Scenarios) != 3 || !reflect.DeepEqual(q, score()) {
			t.Fatal(packet, q)
		}
		for i, s := range r.symbols {
			expected := 50
			if s == "BTC/USD" || s == "ETH/USD" {
				expected = 25
			}
			if q.Sealed.CostBps[i] != expected {
				t.Fatal(s, q.Sealed.CostBps)
			}
		}
		if !slices.ContainsFunc(q.Sealed.TargetsBps[0], func(x int) bool { return x > 0 }) {
			t.Fatal("missing first entry", packet)
		}
		if len(r.symbols) == 6 && (q.Sealed.TargetsBps[0][4] == 0 || q.Sealed.TargetsBps[0][5] == 0) {
			t.Fatal("wrong leaders", q.Sealed.TargetsBps[0])
		}
		frames[30][0].Close = big.NewRat(1, 1)
		frames[30][0].Low = frames[30][0].Close
		after, ok := r.targets(frames, 30)
		if !ok || !slices.Equal(after[0], q.Sealed.TargetsBps[0]) {
			t.Fatal("lookahead", packet)
		}
		*p.MaxDrawdownBps = 0
		if score().Status != "FAIL" {
			t.Fatal("ignored drawdown", packet)
		}
	}
}

func TestSealedCosts(t *testing.T) {
	for _, tc := range []struct {
		bp, stress int
		net        string
	}{{25, 1, "-49937500"}, {25, 2, "-99750000"}, {25, 3, "-149437500"}, {50, 3, "-297750000"}} {
		frames := [][]rules.HourV5{{{Open: big.NewRat(1, 1), Close: big.NewRat(1, 1)}}}
		got, ok := accountSealed(frames, [][]int{{10000}}, []int{tc.bp}, tc.stress, 10000000000)
		if !ok || got.NetUnits != tc.net || got.Sides != 2 || got.MaxLossUnits != tc.net[1:] {
			t.Fatal(tc, got)
		}
	}
	r, _ := compileSealed([]byte(hourlyMechanics))
	p := mechanicsPlan(r, "")
	frames := mechanicsFrames(r)[:31]
	*p.MinNetReturnBps = -100
	q := r.score(QualificationReceipt{}, p, frames, 30, 10000000000)
	if q.Status != "FAIL" || q.Reason != "net_return_below_minimum" || q.Sealed.Scenarios[1].Strategy.NetUnits != "-99750000" {
		t.Fatal(q)
	}
}

func TestSealedAdmission(t *testing.T) {
	original := sealedReleaseSHA256
	t.Cleanup(func() { sealedReleaseSHA256 = original })
	for _, packet := range []string{strings.ReplaceAll(hourlyMechanics, "1h", "1d"), strings.ReplaceAll(hourlyMechanics, "zero", "dated"), strings.ReplaceAll(allocationMechanics, "BTC", "DOGE"), strings.ReplaceAll(allocationMechanics, "1d", "1m")} {
		if _, ok := compileSealed([]byte(packet)); ok {
			t.Fatal(packet)
		}
	}
	for _, packet := range []string{hourlyMechanics, allocationMechanics, pair52} {
		r, _ := compileSealed([]byte(packet))
		tape := []byte(`{"Origin":"synthetic","Synthetic":true}`)
		pin := qualificationDigest(tape)
		p := mechanicsPlan(r, pin)
		if !r.valid(p, pin) {
			t.Fatal("plan", p)
		}
		for _, mutate := range []func(*SealedPlan){
			func(a *SealedPlan) { a.FrozenAt = a.Window.Start },
			func(a *SealedPlan) { a.Window.Start = a.Window.Start.Add(r.step) },
			func(a *SealedPlan) { a.Window.End = a.Window.End.Add(-r.step) },
			func(a *SealedPlan) { a.FamilySHA256 = pin },
			func(a *SealedPlan) { a.HoldoutSHA256 = pin },
			func(a *SealedPlan) { a.SourceSHA256 = pin },
			func(a *SealedPlan) { a.ConfigSHA256 = pin },
			func(a *SealedPlan) { a.DatasetSHA256 = qualificationDigest(nil) },
			func(a *SealedPlan) {
				a.Candidates = []string{r.digest, r.digest, r.digest}
				a.FamilySHA256 = factoryDigest(a.Candidates)
			},
		} {
			bad := p
			mutate(&bad)
			raw := fixtureJSON(t, bad)
			buf := bytes.NewReader(tape)
			q := Qualify([]byte(packet), raw, qualificationDigest(raw), pin, buf)
			if q.Status != "NOT_PROVED" || buf.Len() != len(tape) {
				t.Fatal(q)
			}
		}
		raw := fixtureJSON(t, p)
		// Simulate only a commitment to a rejection. No object pin is replaced.
		sealedReleaseSHA256 = qualificationDigest(raw)
		if got := Qualify([]byte(packet), raw, qualificationDigest(raw), pin, bytes.NewReader(tape)); got.Reason != "prior_receipt_required" {
			t.Fatal(got)
		}
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		for i, reason := range []string{"invalid_native_tape", "unavailable_or_consumed_holdout"} {
			buf := bytes.NewReader(tape)
			q := QualifyOnce(root, []byte(packet), raw, qualificationDigest(raw), pin, buf)
			if q.Status != "NOT_PROVED" || q.Reason != reason || buf.Len() != len(tape)*i {
				t.Fatal(q)
			}
		}
		if err := root.Close(); err != nil {
			t.Fatal(err)
		}
		if got := qualify([]byte(packet), raw, qualificationDigest(raw), pin, strings.NewReader("changed"), func(string) bool { return true }); got.Reason != "changed_dataset" {
			t.Fatal(got)
		}
		if matchesObject([]byte("[]"), factoryObjects["BTC/USD:"+r.frame]) {
			t.Fatal("untrusted object")
		}
	}
}

func TestSealedSeries(t *testing.T) {
	start := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)
	row := func(i int) string {
		return fmt.Sprintf(`{"t":"2010-01-01T0%d:00:00Z","o":1,"h":2,"l":1,"c":1.000000000000000001,"v":0}`, i)
	}
	raw := []byte("[" + row(0) + "," + row(1) + "]")
	known := []time.Time{start.Add(time.Hour), start.Add(2 * time.Hour)}
	frames := make([][]rules.HourV5, 2)
	if !appendSeries(frames, "BTC/USD", raw, known, start, time.Hour) || frames[0][0].Close.FloatString(18) != "1.000000000000000001" {
		t.Fatal("precision")
	}
	for _, bad := range [][]byte{[]byte("[" + row(0) + "," + row(2) + "]"), []byte("[" + row(0) + "," + row(0) + "]"), bytes.ReplaceAll(raw, []byte(`"h":2`), []byte(`"h":1`)), bytes.ReplaceAll(raw, []byte(`"v":0`), []byte(`"v":0,"Synthetic":true`))} {
		if appendSeries(make([][]rules.HourV5, 2), "BTC/USD", bad, known, start, time.Hour) {
			t.Fatal(string(bad))
		}
	}
	for _, d := range []time.Duration{-1, 1} {
		if appendSeries(make([][]rules.HourV5, 2), "BTC/USD", raw, []time.Time{known[0].Add(d), known[1]}, start, time.Hour) {
			t.Fatal("known_at", d)
		}
	}
}

func TestSealedDossier(t *testing.T) {
	t.Run("v5.1", func(t *testing.T) { testSealedDossier(t, []byte(allocationMechanics)) })
	t.Run("v5.2", func(t *testing.T) { testSealedDossier(t, []byte(pair52)) })
}

func testSealedDossier(t *testing.T, packet []byte) {
	r, _ := compileSealed(packet)
	tape := []byte(`{"Origin":"synthetic","Synthetic":true}`)
	p := mechanicsPlan(r, qualificationDigest(tape))
	raw := fixtureJSON(t, p)
	m := dossierManifest{Schema: "gelt.dossier.v2", StrategyID: "factory-" + r.digest[:32], ConfigSHA256: r.digest, Source: "COINBASE_EXCHANGE", Origin: "authorized_local", AsOf: p.Window.End}
	q := QualificationReceipt{ConfigSHA256: r.digest, PlanSHA256: qualificationDigest(raw), DatasetSHA256: p.DatasetSHA256, Sealed: &SealedResult{FamilySHA256: p.FamilySHA256, HoldoutSHA256: p.HoldoutSHA256}}
	files := map[string][]byte{"packet": packet, "plan": raw, "sealed-tape": tape, "qualification": fixtureJSON(t, q), "replay": fixtureJSON(t, q)}
	d := ReadDossier(dossierRoot(t, m, files))
	if d.Status != dossierMissing || d.Checks[0].Reason != "independent release and prior receipt required" {
		t.Fatal(d)
	}
	oldPlan, oldReceipt := sealedReleaseSHA256, sealedReceiptSHA256
	t.Cleanup(func() { sealedReleaseSHA256, sealedReceiptSHA256 = oldPlan, oldReceipt })
	sealedReleaseSHA256, sealedReceiptSHA256 = qualificationDigest(raw), factoryDigest(q)
	files["qualification"] = append(files["qualification"], '\n')
	files["replay"] = json.RawMessage("{}")
	if got := ReadDossier(dossierRoot(t, m, files)); got.Status != dossierFail {
		t.Fatal(got)
	}
	m.Source = "synthetic"
	if got := ReadDossier(dossierRoot(t, m, files)); got.Status != dossierFail || got.Checks[0].Name != "manifest" {
		t.Fatal(got)
	}
}

func TestSealedNoFillsAndReceiptDrift(t *testing.T) {
	r, _ := compileSealed([]byte(hourlyMechanics))
	p := mechanicsPlan(r, "")
	frames := mechanicsFrames(r)
	q := r.score(QualificationReceipt{Status: "NOT_PROVED"}, p, frames, 30, 10000000000)
	if q.Status != "PASS" {
		t.Fatal(q)
	}
	raw := fixtureJSON(t, q)
	d := Dossier{Status: dossierPass}
	d.receipt("replay", raw, q)
	if d.Status != dossierPass || len(d.Checks) != 1 {
		t.Fatal(d)
	}
	q.Sealed.Scenarios[2].Strategy.NetUnits = "0"
	d.receipt("replay", raw, q)
	if d.Status != dossierFail {
		t.Fatal("accepted changed 3x score")
	}
	for i := range frames {
		b := &frames[i][0]
		b.Open, b.Close, b.High, b.Low = frames[0][0].Open, frames[0][0].Open, frames[0][0].Open, frames[0][0].Open
	}
	q = r.score(QualificationReceipt{Status: "NOT_PROVED"}, p, frames, 30, 10000000000)
	if q.Status != "NOT_PROVED" || q.Reason != "no_strategy_fills" {
		t.Fatal(q)
	}
}

func TestSealedWitnessRequired(t *testing.T) {
	r, _ := compileSealed([]byte(hourlyMechanics))
	tape := []byte(`{"Synthetic":true}`)
	pin := qualificationDigest(tape)
	p := mechanicsPlan(r, pin)
	raw := fixtureJSON(t, p)
	buf := bytes.NewReader(tape)
	got := Qualify([]byte(hourlyMechanics), raw, qualificationDigest(raw), pin, buf)
	if got.Status != "NOT_PROVED" || buf.Len() != len(tape) {
		t.Errorf("unwitnessed tape read, remaining=%d reason=%s", buf.Len(), got.Reason)
	}
	q := r.score(QualificationReceipt{Status: "NOT_PROVED"}, p, mechanicsFrames(r), 30, 10000000000)
	d := Dossier{Status: dossierPass}
	d.sealedFolds([]byte("{}"), fixtureJSON(t, q), q, p)
	if d.Status != dossierFail || len(d.Folds) != 0 {
		t.Errorf("mismatched receipt exposed %d folds", len(d.Folds))
	}
}

func TestSealedV52OrderedPair(t *testing.T) {
	r, ok := compileSealed([]byte(pair52))
	if !ok || r.digest != "184426ec3a3fceea3f2791bdbba41150985ed6b6389f57d82dec8b3a8ff1f35d" || !slices.Equal(r.symbols, []string{"SOL/USD", "BTC/USD"}) {
		t.Fatal("ordered factory identity", r.digest)
	}
	wire := fixtureJSON(t, r.v52)
	if bytes.HasSuffix(wire, []byte("\n")) || qualificationDigest(wire) == r.digest || qualificationDigest(append(wire, '\n')) != r.digest {
		t.Fatal("wire and factory identities")
	}
	reverse, ok := compileSealed([]byte(strings.Replace(pair52, `"SOL/USD","BTC/USD"`, `"BTC/USD","SOL/USD"`, 1)))
	if !ok || reverse.digest == r.digest {
		t.Fatal("collapsed ordered ratio")
	}
	for _, bad := range []string{
		strings.Replace(pair52, "BTC", "SOL", 1), strings.Replace(pair52, "SOL", "DOGE", 1),
		strings.Replace(pair52, "1d", "1m", 1), strings.Replace(pair52, `"cash":"zero"`, `"cash":"zero","Synthetic":true`, 1),
		strings.Replace(pair52, `"window":20`, `"window":2,"window":20`, 1),
	} {
		if _, ok := compileSealed([]byte(bad)); ok {
			t.Fatal("admitted malformed packet")
		}
	}
	swapped := mechanicsFrames(r)
	slices.Reverse(swapped[30])
	if _, ok := r.targets(swapped, 30); ok {
		t.Fatal("misaligned accounting columns")
	}
	// Prior ratio is one. Either leg can be selected. Only the chosen
	// leg loses 10% from the next open to the final liquidation.
	for leg, want := range [][]string{{"-1089775000", "-1179100000", "-1267975000"}, {"-1044943750", "-1089775000", "-1134493750"}} {
		frames := mechanicsFrames(r)[:31]
		setSealedPrice(&frames[29][leg], 90)
		setSealedPrice(&frames[29][1-leg], 110)
		frames[30][leg].Low = big.NewRat(90, 1)
		frames[30][leg].Close = frames[30][leg].Low
		p := mechanicsPlan(r, "")
		p.Window = QualificationWindow{frames[30][0].TS, frames[30][0].Known}
		*p.MinNetReturnBps = -1200
		q := r.score(QualificationReceipt{Status: "NOT_PROVED"}, p, frames, 30, 10000000000)
		if q.Sealed == nil || q.ScoredBars != 1 || !slices.Equal(q.Sealed.Symbols, r.symbols) || !slices.Equal(q.Sealed.CostBps, []int{50, 25}) ||
			q.Sealed.TargetsBps[0][leg] != 10000 || q.Sealed.TargetsBps[0][1-leg] != 0 || len(q.Sealed.Scenarios) != 3 {
			t.Fatal(q)
		}
		for j, scenario := range q.Sealed.Scenarios {
			if scenario.Multiplier != j+1 || scenario.Strategy.Sides != 2 || scenario.Strategy.NetUnits != want[j] {
				t.Fatal(leg, scenario)
			}
		}
		if leg == 0 && (q.Status != "FAIL" || q.Reason != "net_return_below_minimum") || leg == 1 && q.Status != "PASS" {
			t.Fatal("3x limit", leg, q)
		}
	}
}

func setSealedPrice(b *rules.HourV5, price int64) {
	x := big.NewRat(price, 1)
	b.Open, b.High, b.Low, b.Close = x, x, x, x
}

func TestSealedV52Cut(t *testing.T) {
	for _, frame := range []string{"1d", "1h"} {
		for _, atr := range []string{"14", "22"} {
			packet := strings.NewReplacer("1d", frame, `"atr_period":14`, `"atr_period":`+atr).Replace(channel52)
			r, ok := compileSealed([]byte(packet))
			if !ok {
				t.Fatal(packet)
			}
			first := r.warm + 1
			frames := mechanicsFrames(r)[:first+2]
			for i := range frames {
				setSealedPrice(&frames[i][0], 100)
			}
			// This breakout would have entered before scoring. A carried book
			// stays long at 109, whereas the new book must start in cash.
			setSealedPrice(&frames[first-2][0], 110)
			setSealedPrice(&frames[first-1][0], 109)
			setSealedPrice(&frames[first][0], 112)
			carried := r.v52.NewState()
			for i := range first {
				rows, err := carried.Observe(frames[i], frames[i+1][0].TS)
				if err != nil || i == first-1 && rows[0].Weight != 10000 {
					t.Fatal("missing pre-cut holding", err)
				}
			}
			got, ok := r.targets(frames, first)
			if !ok || !reflect.DeepEqual(got, [][]int{{0}, {10000}}) {
				t.Fatal("carried training state or missed next open", got)
			}
			setSealedPrice(&frames[first-1][0], 113)
			got, ok = r.targets(frames, first)
			if !ok || got[0][0] != 10000 {
				t.Fatal("missed first eligible open", got)
			}
			if _, ok = r.targets(frames, r.warm-1); ok {
				t.Fatal("short warmup")
			}
			frames[first-1][0].Known = frames[first-1][0].Known.Add(time.Nanosecond)
			if _, ok = r.targets(frames, first); ok {
				t.Fatal("late observation")
			}
		}
	}
}
