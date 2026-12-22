package backtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"gelt/pkg/rules"
	"gelt/pkg/strategies"
)

type QualificationWindow struct{ Start, End time.Time }
type QualificationPlan struct {
	ConfigSHA256, Source, Alias, Controls string
	FrozenAt                              time.Time
	Folds                                 []QualificationWindow
	InitialCash                           string
	Costs                                 ExecutionScenario
	MinSamples                            int
	MinNetReturnBps, MaxDrawdownBps       *int64
	Metadata                              json.RawMessage
}
type nativeTape struct {
	Source, Pair, Origin string
	Synthetic            bool
	Rows                 []struct {
		Start, End             time.Time
		KnownAt                time.Time `json:"known_at"`
		Synthetic              bool
		Open, High, Low, Close float64
		Volume                 *float64
	}
}

type QualificationFold struct {
	Window                  QualificationWindow
	WarmupStart             time.Time
	WarmupBars, ScoredBars  int
	Decisions               []CausalEvaluation
	Fills                   []ExecutionScenarioCausalCashFlow
	PassiveEntry            *ComparisonControlEntry
	Strategy, Cash, Passive WindowComparisonScore
}
type QualificationReceipt struct {
	Status, Reason, ConfigSHA256, PlanSHA256, DatasetSHA256 string
	Pair, Alias, Source                                     string
	ScoredBars                                              int
	Folds                                                   []QualificationFold
	Sealed                                                  *SealedResult `json:",omitempty"`
}

func qualificationDigest(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
func zeroOffset(t time.Time) bool {
	_, offset := t.Zone()
	return offset == 0
}
func utcHour(t time.Time) bool {
	return !t.IsZero() && zeroOffset(t) && t.Equal(t.Truncate(time.Hour))
}

func (p QualificationPlan) valid(c *rules.Config) bool {
	if p.Alias != "BTCUSD" || strings.TrimSpace(p.Source) == "" || p.Controls != "CASH+PASSIVE" || p.FrozenAt.IsZero() || !zeroOffset(p.FrozenAt) || len(p.Folds) == 0 || p.MinSamples < 1 || p.MinNetReturnBps == nil || p.MaxDrawdownBps == nil || *p.MaxDrawdownBps < 0 || *p.MaxDrawdownBps > 10000 {
		return false
	}
	prev := p.FrozenAt
	for i, w := range p.Folds {
		if !utcHour(w.Start) || !utcHour(w.End) || !w.Start.Before(w.End) || w.Start.Before(prev) || i == 0 && w.Start.Equal(prev) || w.End.After(c.ExpiresAt) {
			return false
		}
		prev = w.End
	}
	return true
}

// Qualify reads the holdout only after validating the independently committed plan.
// Digests pin exact file bytes except for the compiler's canonical config digest.
func Qualify(packet, plan []byte, planPin, tapePin string, tape io.Reader) QualificationReceipt {
	return qualify(packet, plan, planPin, tapePin, tape, nil)
}

func qualify(packet, plan []byte, planPin, tapePin string, tape io.Reader, reserve func(string) bool) QualificationReceipt {
	if rule, ok := compileSealed(packet); ok {
		return rule.qualify(plan, planPin, tapePin, tape, reserve)
	}
	compiled := new(rules.Registry).Compile(packet)
	r := QualificationReceipt{Status: "NOT_PROVED", ConfigSHA256: compiled.Digest, PlanSHA256: qualificationDigest(plan)}
	stop := func(reason string) QualificationReceipt { r.Reason = reason; return r }
	if compiled.Status != rules.Accepted || compiled.Config.Rights != "native-local-offline-only" {
		return stop("native_config_required")
	}
	var p QualificationPlan
	dec := json.NewDecoder(bytes.NewReader(plan))
	dec.DisallowUnknownFields()
	if r.PlanSHA256 != planPin || !rules.UnambiguousJSON(plan) || dec.Decode(&p) != nil || p.ConfigSHA256 != compiled.Digest || !p.valid(compiled.Config) {
		return stop("invalid_or_changed_plan")
	}
	initial, ok := fundedParseCash(p.InitialCash)
	fixed, bps, target, feesOK := feeScenarioParse(FeeScenario{FixedFee: p.Costs.FixedFee, FeeBps: p.Costs.FeeBps})
	buy, buyOK := executionScenarioRate(p.Costs.BuyAdverseBps)
	_, sellOK := executionScenarioRate(p.Costs.SellAdverseBps)
	if !ok || initial < fundedEntryUnits || !feesOK || !buyOK || !sellOK {
		return stop("invalid_costs_or_cash")
	}
	if tape == nil {
		return stop("missing_tape")
	}
	raw, err := io.ReadAll(io.LimitReader(tape, 16<<20+1))
	if err != nil || len(raw) > 16<<20 {
		return stop("unreadable_tape")
	}
	r.DatasetSHA256 = qualificationDigest(raw)
	if r.DatasetSHA256 != tapePin {
		return stop("changed_dataset")
	}
	var t nativeTape
	if !rules.UnambiguousJSON(raw) || json.Unmarshal(raw, &t) != nil || t.Pair != compiled.Config.Symbol || t.Source != p.Source || t.Origin != "native" || t.Synthetic || len(t.Rows) == 0 || len(t.Rows) > CausalMaxBars {
		return stop("invalid_native_tape")
	}
	r.Pair, r.Alias, r.Source = t.Pair, p.Alias, p.Source
	bars := make([]OHLCV, len(t.Rows))
	known := make([]time.Time, len(bars))
	for i, b := range t.Rows {
		if !utcHour(b.Start) || !b.End.Equal(b.Start.Add(time.Hour)) || !utcHour(b.End) || i > 0 && !b.Start.Equal(t.Rows[i-1].End) || b.Volume == nil {
			return stop("missing_or_invalid_bar")
		}
		bars[i] = OHLCV{b.Start.Unix(), b.Open, b.High, b.Low, b.Close, *b.Volume}
		known[i] = b.KnownAt
	}
	if DiagnoseCausalBars(bars) != nil {
		return stop("invalid_ohlcv")
	}
	ctx := context.Background()
	c := compiled.Config
	warm := c.Feature.Lookback + 1
	breach := ""
	for _, w := range p.Folds {
		start := int((w.Start.Unix() - bars[0].Timestamp) / 3600)
		end := int((w.End.Unix() - bars[0].Timestamp) / 3600)
		offset := start - warm
		if offset < 0 || end > len(bars) {
			return stop("insufficient_history")
		}
		for _, b := range t.Rows[offset:end] {
			if b.Synthetic || !zeroOffset(b.KnownAt) || b.KnownAt.Before(b.End) || b.KnownAt.After(maxTime(w.Start, b.End)) {
				return stop("required_feature_unavailable")
			}
		}
		data := bars[offset:end]
		adapter := &qualificationStrategy{strategies.NewDynamicStrategy(strategies.DynamicStrategyDefinition(c.Entry)), c.Feature, c.Exit, known[offset:end:end]}
		result, err := NewStrategyEngine(adapter).RunExecutionScenarioCausal(ctx, p.Alias, data, p.InitialCash, p.Costs)
		if err != nil {
			return stop("replay_unavailable")
		}
		cash, passive, code, _ := controlsAt(ctx, p.Alias, data, initial, fixed, bps, target, buy, ComparisonCashModelIdentity, ComparisonPassiveModelIdentity, "first_scored_open_no_exit", "first_scored_open", warm)
		if code != "" || passive.EntryStatus != "filled" {
			return stop("control_unavailable")
		}
		f := QualificationFold{
			Window: w, WarmupStart: t.Rows[offset].Start, WarmupBars: warm, ScoredBars: end - start,
			Decisions: result.ReferenceReplay.Evaluations, Fills: result.CashFlows, PassiveEntry: passive.Entry,
		}
		f.Strategy, ok = scoreAfter(ctx, result.ModelIdentity, result.CloseMarks, initial, offset, result.MaxCloseMarkDrawdown, warm)
		var bok, pok bool
		f.Cash, bok = scoreAfter(ctx, cash.ModelIdentity, cash.CloseMarks, initial, offset, cash.MaxCloseMarkDrawdown, warm)
		f.Passive, pok = scoreAfter(ctx, passive.ModelIdentity, passive.CloseMarks, initial, offset, passive.MaxCloseMarkDrawdown, warm)
		if !ok || !bok || !pok {
			return stop("invalid_score")
		}
		r.ScoredBars += f.ScoredBars
		r.Folds = append(r.Folds, f)
		if breach == "" {
			breach = p.breach(f.Strategy, initial)
		}
	}
	if r.ScoredBars < p.MinSamples {
		return stop("insufficient_oos_samples")
	}
	if breach != "" {
		r.Status = "FAIL"
		return stop(breach)
	}
	r.Status = "PASS"
	return stop("all_folds_within_limits")
}

func (p QualificationPlan) breach(score WindowComparisonScore, initial int64) string {
	net, _ := strconv.ParseInt(score.NetAccountingPnLUnits, 10, 64)
	if fundedRatioGreater(*p.MinNetReturnBps, 10000, net, initial) {
		return "net_return_below_minimum"
	}
	dd := score.MaxCloseMarkDrawdown
	loss, _ := strconv.ParseInt(*dd.LossUnits, 10, 64)
	peak, _ := strconv.ParseInt(*dd.PeakEquityUnits, 10, 64)
	if fundedRatioGreater(loss, peak, *p.MaxDrawdownBps, 10000) {
		return "max_drawdown_exceeded"
	}
	return ""
}

type qualificationStrategy struct {
	*strategies.DynamicStrategy
	feature rules.Feature
	exit    rules.Definition
	known   []time.Time
}

func matchesRule(d rules.Definition, x float64) bool {
	anyMatch := d.LogicalOp == strategies.LogOpOr
	for _, condition := range d.Conditions {
		if condition.Matches(x) == anyMatch {
			return anyMatch
		}
	}
	return !anyMatch
}

func (s *qualificationStrategy) Evaluate(_ context.Context, at time.Time, symbol string, closes, _ []float64) (strategies.StrategySignal, error) {
	n := len(closes)
	// Prices come only from the engine-owned prefix. Admission established
	// consecutive UTC hours, so the window ends exactly at this decision.
	window := make([]rules.Bar, s.feature.Lookback+1)
	for i := range window {
		j := n - len(window) + i
		window[i] = rules.Bar{End: at.Add(time.Duration(i-s.feature.Lookback) * time.Hour), KnownAt: s.known[j], Close: closes[j]}
	}
	v, ok := s.feature.AsOf(window, at)
	if !ok {
		return strategies.StrategySignal{}, errors.New("required feature unavailable")
	}
	signal := strategies.SignalHold
	if matchesRule(s.exit, v) {
		signal = strategies.SignalSell
	} else if matchesRule(rules.Definition(s.Def), v) {
		signal = strategies.SignalBuy
	}
	return strategies.StrategySignal{StrategyName: s.Name(), AssetClass: strategies.AssetCrypto, Symbol: symbol, Timestamp: at, Signal: signal}, nil
}
