package backtest

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"
)

// Monitor v1 carries a summary, not the original daily return series. Bind
// its own identity and audit the detector against the published thresholds.
type monitorReport struct {
	Schema, Verdict string
	Bar             time.Time            `json:"bar_ts"`
	End             time.Time            `json:"backtest_end"`
	Start           time.Time            `json:"forward_start"`
	Days            int                  `json:"forward_days"`
	Sigma           float64              `json:"backtest_sigma"`
	First           map[string]time.Time `json:"first_observed"`
	Thresholds      map[string]float64
	Detector        struct {
		Day       int
		Verdict   string
		Triggers  []string
		Z         *float64 `json:"return_z"`
		Loss      *float64 `json:"slow_loss"`
		Up        *float64 `json:"fast_up"`
		Down      *float64 `json:"fast_down"`
		Realized  *float64 `json:"realized_slippage_bps"`
		Drift     *float64 `json:"slippage_drift_bps"`
		Threshold *float64 `json:"slippage_threshold_bps"`
	}
	Backtest, Rolling monitorSummary
	Reference         monitorSummary `json:"rolling_reference"`
	Delta             map[string]*float64
	RollingZ          *float64 `json:"rolling_return_z"`
	Confidence        struct {
		Metric, Method    string
		Level             float64
		Backtest, Forward monitorBounds
		MinDays           int `json:"min_days"`
		Seed              int
		N                 int `json:"n_boot"`
		Block             int `json:"mean_block_len"`
	}
	Evidence []struct {
		Strategy string `json:"strategy_id"`
		Mode     string
		Digest   string    `json:"rule_digest"`
		Bar      time.Time `json:"bar_ts"`
		Realized string    `json:"realized_slippage_bps"`
		Modeled  string    `json:"modeled_slippage_bps"`
	} `json:"lifecycle_evidence"`
}

// Raw fields distinguish omitted keys from the explicit nulls emitted by
// research.monitor for a limited interval.
type monitorBounds struct {
	Limitation, Lower, Upper json.RawMessage
}

func (b monitorBounds) interval() bool {
	var lo, hi *float64
	return string(b.Limitation) == "null" && json.Unmarshal(b.Lower, &lo) == nil && json.Unmarshal(b.Upper, &hi) == nil &&
		lo != nil && hi != nil && *lo <= *hi
}

func (b monitorBounds) limited(reason string) bool {
	var code string
	return string(b.Lower) == "null" && string(b.Upper) == "null" && json.Unmarshal(b.Limitation, &code) == nil && code == reason
}

type monitorSummary struct {
	Days       int
	Expectancy *float64
	Hit        *float64 `json:"hit_rate"`
	Slip       *float64 `json:"slippage_bps"`
	Drawdown   *int     `json:"max_drawdown_days"`
}

func (s monitorSummary) valid() bool {
	return s.Expectancy != nil && *s.Expectancy >= -1 && s.Hit != nil && *s.Hit >= 0 && *s.Hit <= 1 &&
		s.Slip != nil && s.Drawdown != nil && *s.Drawdown >= 0 && *s.Drawdown <= s.Days
}

func dossierDay(t time.Time) bool { return utcHour(t) && t.Hour() == 0 }

func (d *Dossier) decay(raw []byte, m dossierManifest, end time.Time) {
	var r monitorReport
	if !strictDossierJSON(raw, &r) || r.Schema != "gelt.monitor.verdict.v1" || len(r.Evidence) != 1 {
		d.add("decay", dossierFail, "invalid monitor verdict or missing lifecycle evidence")
		return
	}
	e := r.Evidence[0]
	if e.Mode != "live-forward" || e.Strategy != m.StrategyID || e.Digest != m.ConfigSHA256 ||
		!dossierDay(e.Bar) || !e.Bar.Equal(m.AsOf) || !dossierDay(r.Bar) || !r.Bar.Equal(m.AsOf) ||
		!dossierDay(r.End) || !r.End.Equal(end.Add(-time.Hour).Truncate(24*time.Hour)) || !dossierDay(r.Start) ||
		!r.Start.After(r.End) || r.Days < 5 || r.Days != int(r.Bar.Sub(r.Start)/(24*time.Hour))+1 ||
		r.Detector.Day != r.Days {
		d.add("decay", dossierFail, "forward strategy, mode, dates or day count mismatch")
		return
	}
	if !r.healthy() {
		d.add("decay", dossierFail, "monitor history or detector fails healthy checks")
		return
	}
	reason := fmt.Sprintf("healthy monitor over %d forward days, no recorded alert", r.Days)
	var limitation string
	if json.Unmarshal(r.Confidence.Forward.Limitation, &limitation) == nil && limitation != "" {
		reason += ", forward confidence interval unavailable (" + limitation + ")"
	}
	d.add("decay", dossierPass, reason)
}

func (r monitorReport) healthy() bool {
	limits := map[string]float64{
		"slow_allowance":    .35,
		"slow_watch":        11,
		"slow_decay":        14,
		"fast_allowance":    1.5,
		"fast_break":        11,
		"slip_relative":     .75,
		"slip_floor_bps":    1,
		"window_days":       20,
		"slip_days":         5,
		"min_backtest_days": 160,
	}
	b, w, v := r.Backtest, r.Rolling, r.Reference
	if !reflect.DeepEqual(r.Thresholds, limits) || b.Days < 160 || r.Sigma <= 0 || !b.valid() || !w.valid() ||
		!v.valid() || w.Days != min(r.Days, 20) || v.Days != w.Days || r.RollingZ == nil ||
		*r.RollingZ != (*w.Expectancy-*b.Expectancy)/r.Sigma {
		return false
	}
	delta := map[string]float64{
		"expectancy":        *w.Expectancy - *v.Expectancy,
		"hit_rate":          *w.Hit - *v.Hit,
		"slippage_bps":      *w.Slip - *v.Slip,
		"max_drawdown_days": float64(*w.Drawdown - *v.Drawdown),
	}
	if len(r.Delta) != len(delta) {
		return false
	}
	for k, x := range delta {
		if r.Delta[k] == nil || *r.Delta[k] != x {
			return false
		}
	}
	c := r.Confidence
	if c.Metric != "daily_expectancy" || c.Method != "stationary_bootstrap_percentile" || c.Level != .95 ||
		c.MinDays != 160 || c.N != 2000 || c.Seed != 562 || c.Block != 10 || !c.Backtest.interval() {
		return false
	}
	if r.Days < 160 {
		if !c.Forward.limited("INSUFFICIENT_SAMPLES") {
			return false
		}
	} else if !c.Forward.interval() && !c.Forward.limited("ZERO_VARIANCE") {
		return false
	}
	a := r.Detector
	if r.Verdict != "HEALTHY" || a.Verdict != r.Verdict || a.Triggers == nil || len(a.Triggers) > 0 ||
		r.First == nil || len(r.First) > 0 || a.Z == nil || a.Loss == nil || a.Up == nil || a.Down == nil ||
		a.Realized == nil || a.Drift == nil || a.Threshold == nil {
		return false
	}
	if c.Forward.limited("ZERO_VARIANCE") {
		// A constant series has a uniform sign and no partial drawdown.
		// fmean can shift the repeated value by one ULP before standardization.
		mean := *w.Expectancy
		lo := (math.Nextafter(mean, math.Inf(-1)) - *b.Expectancy) / r.Sigma
		hi := (math.Nextafter(mean, math.Inf(1)) - *b.Expectancy) / r.Sigma
		if *a.Z < lo || *a.Z > hi || (*w.Hit != 0 && *w.Hit != 1) || (*w.Hit == 1) != (mean > 0) ||
			(mean < 0 && *w.Drawdown != w.Days) || (mean >= 0 && *w.Drawdown != 0) {
			return false
		}
	}
	// The last day belongs to the rolling window. Compare in z space
	// to avoid reconstructing a near-zero return with cancellation.
	// A tie cannot establish the strictly positive return an all-hit window requires.
	zeroZ := -*b.Expectancy / r.Sigma
	if (*w.Hit == 0 && *a.Z > zeroZ) || (*w.Hit == 1 && *a.Z <= zeroZ) {
		return false
	}
	e := r.Evidence[0]
	if !json.Valid([]byte(e.Realized)) || !json.Valid([]byte(e.Modeled)) {
		return false
	}
	realized, err := strconv.ParseFloat(e.Realized, 64)
	modeled, err2 := strconv.ParseFloat(e.Modeled, 64)
	return err == nil && err2 == nil && (r.Days != 5 || realized == *w.Slip) &&
		realized == *a.Realized && modeled == *b.Slip &&
		*a.Drift == realized-modeled && *a.Threshold == max(1, math.Abs(modeled)*.75) && *a.Drift < *a.Threshold &&
		*a.Loss >= max(0, -*a.Z-.35) && *a.Loss < 11 && *a.Down >= max(0, -*a.Z-1.5) && *a.Down < 11 && *a.Up >= max(0, *a.Z-1.5) && *a.Up < 11
}
