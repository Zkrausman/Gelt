package router

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

const (
	cappedLead       = "barbell500-lowvol-capped-core-invvol"
	multiSchema      = "gelt.synthetic.multi_sleeve.v1"
	leadETF          = "lead_etf"
	leadCrypto       = "lead_crypto"
	MultiSleeveLimit = 64 << 10
)

var errMulti = errors.New("invalid synthetic multi-sleeve replay")

type multiInput struct {
	Schema  string       `json:"schema"`
	Locked  bool         `json:"tier3_locked"`
	Route   string       `json:"route"`
	Lead    string       `json:"lead"`
	Stage   string       `json:"lead_stage"`
	Benches []benchInput `json:"benches"`
	Bars    []multiBar   `json:"bars"`
}

type benchInput struct {
	ID          string `json:"id"`
	Status      string `json:"qualification_status"`
	Correlation string `json:"crisis_dd_corr"`
	Stage       string `json:"stage"`
}

type multiBar struct {
	ETF         string `json:"etf_usd"`
	BTC         string `json:"btc_usd"`
	LeadReason  string `json:"lead_reason,omitempty"`
	BenchReason string `json:"bench_reason,omitempty"`

	LeadExecution  *lifecycle.ExecutionObservation `json:"lead_execution,omitempty"`
	BenchExecution *lifecycle.ExecutionObservation `json:"bench_execution,omitempty"`
}

type multiAllocation struct {
	ETF    string `json:"lead_etf_usd"`
	Crypto string `json:"lead_crypto_usd"`
	Bench  string `json:"bench_usd"`
}

type multiExit struct {
	Sleeve string `json:"sleeve"`
	Action string `json:"action"`
	Reason string `json:"reason"`
}

type multiClose struct {
	Allocations multiAllocation `json:"allocations"`
	ETFUnits    string          `json:"lead_etf_units"`
	LeadBTC     string          `json:"lead_btc"`
	BenchBTC    string          `json:"bench_btc"`
	Inventory   string          `json:"inventory_btc"`
	Cash        string          `json:"cash_usd"`
	Equity      string          `json:"equity_usd"`
	Halted      bool            `json:"account_halted"`
	Exits       []multiExit     `json:"actions"`
	Dust        []string        `json:"attribution_only"`

	LeadExecution  *lifecycle.ExecutionState `json:"lead_execution,omitempty"`
	BenchExecution *lifecycle.ExecutionState `json:"bench_execution,omitempty"`
}

// MultiSleeveReport is a private simulation projection, never an entry grant.
type MultiSleeveReport struct {
	Schema        string       `json:"schema"`
	Locked        bool         `json:"tier3_locked"`
	Route         string       `json:"route"`
	Lead          string       `json:"lead"`
	Floor         string       `json:"owner_btc_floor"`
	Reserve       string       `json:"reserve_usd"`
	Halt          string       `json:"halt_usd"`
	BenchDecision string       `json:"bench_decision"`
	Opening       multiClose   `json:"opening"`
	Bars          []multiClose `json:"bars"`
}

func multiDecimal(s string) (money.Decimal, error) {
	if len(s) > 64 {
		return money.Decimal{}, errMulti
	}
	n, err := money.Parse(s)
	if err != nil || n.String() != s {
		return money.Decimal{}, errMulti
	}
	return n, nil
}

func activeStage(stage string) bool {
	return stage == "shadow_active" || stage == "paper_allocated"
}

func (in multiInput) admit() (string, error) {
	if !in.Locked || len(in.Benches) >= 2 {
		return "", lifecycle.ErrTier3
	}
	if in.Schema != multiSchema || in.Route != ShadowOnly || in.Lead != cappedLead || !activeStage(in.Stage) ||
		in.Benches == nil || in.Bars == nil {
		return "", errMulti
	}
	if len(in.Benches) == 0 {
		return "ABSENT", nil
	}
	b := in.Benches[0]
	corr, err := multiDecimal(b.Correlation)
	if err != nil || corr.Abs().Cmp(money.Int(1)) > 0 || b.ID != orthogonalBench ||
		(b.Status != "QUALIFIED" && b.Status != "NOT_QUALIFIED") {
		return "", errMulti
	}
	// Lifecycle qualification precedes shadow activation. Recognize the
	// remaining lifecycle stages without funding a pre- or post-active bench.
	switch b.Stage {
	case "qualified", "shadow_active", "paper_allocated":
	case "demoted":
		return "DEMOTED", nil
	case "proposed", "compiled", "paused", "retired":
		return "INACTIVE", nil
	default:
		return "", errMulti
	}
	switch {
	case b.Status != "QUALIFIED":
		return "NOT_QUALIFIED", nil
	case corr.Cmp(money.MustParse("0.35")) >= 0:
		return "CORRELATION_REJECTED", nil
	default:
		return "ADMITTED", nil
	}
}

// RouteMultiSleeve funds once, then consumes completed synthetic marks only.
// No caller-supplied cash, equity, holdings or latch can override the replay.
func RouteMultiSleeve(raw []byte) (MultiSleeveReport, error) {
	profile := lifecycle.Small500()
	locked := MultiSleeveReport{Schema: "gelt.synthetic.multi_sleeve.report.v1", Locked: true,
		Route: ShadowOnly, Lead: cappedLead, Floor: OwnerBTCFloor, Reserve: profile.ReserveUSD().Fixed(2), Halt: profile.Halt.Fixed(2)}
	var in multiInput
	if len(raw) > MultiSleeveLimit {
		return locked, errMulti
	}
	if err := lifecycle.DecodeSimulationInput(raw, &in); err != nil {
		if errors.Is(err, lifecycle.ErrTier3) {
			return locked, lifecycle.ErrTier3
		}
		return locked, errMulti
	}
	decision, err := in.admit()
	if err != nil {
		return locked, err
	}
	// Require exact keys, order and spelling, allowing insignificant whitespace.
	var compact bytes.Buffer
	canonical, err := json.Marshal(in)
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(canonical, compact.Bytes()) {
		return locked, errMulti
	}
	report := locked
	report.BenchDecision = decision
	book := PaperBook{sleeves: map[string]paperSleeve{leadETF: {Symbol: "TLT/ETF"}, leadCrypto: {Symbol: "BTC/USD"}}}
	if decision == "ADMITTED" {
		book.sleeves[orthogonalBench] = paperSleeve{Symbol: "BTC/USD"}
	}
	report.Opening, err = book.routeBar(profile, multiBar{ETF: "100", BTC: "75000"}, multiClose{})
	if err != nil {
		return locked, err
	}
	report.Bars = make([]multiClose, 0, len(in.Bars))
	previous := report.Opening
	for _, bar := range in.Bars {
		close, err := book.routeBar(profile, bar, previous)
		if err != nil {
			return locked, err
		}
		report.Bars = append(report.Bars, close)
		previous = close
	}
	return report, nil
}

func validBreach(reason string) bool {
	switch reason {
	case "", "ALPHA_DECAY", "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT":
		return true
	}
	return false
}

// The reason is derived from consecutive observations, never supplied as
// a caller-asserted starvation trip. Risk reasons outrank execution health.
func executionStep(previous *lifecycle.ExecutionState, observation *lifecycle.ExecutionObservation, risk string, halted bool) (*lifecycle.ExecutionState, string, error) {
	if previous == nil && observation == nil {
		return nil, risk, nil
	}
	var state lifecycle.ExecutionState
	if previous != nil {
		state = *previous
	}
	next, err := state.Observe(observation)
	if err != nil {
		return nil, "", errMulti
	}
	switch {
	case halted:
		next = lifecycle.ExecutionState{Reason: "ACCOUNT_BREAKER"}
	case risk != "":
		next = lifecycle.ExecutionState{Reason: risk}
	case next.Reason == lifecycle.ExecutionStarvation:
		risk = next.Reason
	}
	return &next, risk, nil
}

// The two lead legs share a lifecycle decision. Concentrated ranks whole
// strategies, so use PaperBook's block, risk and settlement primitives here
// without treating the lead's second instrument as a third strategy.
func (book *PaperBook) routeBar(profile lifecycle.CapitalProfile, bar multiBar, previous multiClose) (multiClose, error) {
	etf, err := multiDecimal(bar.ETF)
	btc, btcErr := multiDecimal(bar.BTC)
	if err != nil || btcErr != nil || etf.Sign() <= 0 || btc.Sign() <= 0 ||
		!validBreach(bar.LeadReason) || !validBreach(bar.BenchReason) {
		return multiClose{}, errMulti
	}
	ids := []string{leadETF, leadCrypto}
	if _, ok := book.sleeves[orthogonalBench]; ok {
		ids = append(ids, orthogonalBench)
	} else if bar.BenchReason != "" || bar.BenchExecution != nil {
		return multiClose{}, errMulti
	}
	opening := book.seq == 0
	amount := profile.Equity.Sub(profile.ReserveUSD()).Quo(money.Int(int64(len(ids))))
	at := time.Date(2024, 1, 1+book.seq, 0, 0, 0, 0, time.UTC)
	floor := money.MustParse(OwnerBTCFloor)
	inventory := units{"BTC": floor}
	targets := map[string]*paperTarget{}
	for _, id := range ids {
		s := book.sleeves[id]
		price := btc
		if id == leadETF {
			price = etf
		}
		asset := baseAsset(s.Symbol)
		inventory[asset] = inventory[asset].Add(s.Units)
		targets[id] = &paperTarget{profile: &profile, paperSleeve: s, mark: PaperMark{s.Symbol, price},
			receipt: lifecycle.Receipt{ID: id, Digest: cappedLead, Seq: book.seq + 1, Key: strconv.Itoa(book.seq + 1)}}
	}
	risk := &CapitalRisk{Halted: book.risk != nil && book.risk.Halted}
	if err := risk.mark(profile, targets, at); err != nil {
		return multiClose{}, err
	}
	before := risk.Equity
	out := multiClose{Exits: []multiExit{}, Dust: []string{}}
	out.LeadExecution, bar.LeadReason, err = executionStep(previous.LeadExecution, bar.LeadExecution, bar.LeadReason, risk.Halted)
	if err != nil {
		return multiClose{}, err
	}
	out.BenchExecution, bar.BenchReason, err = executionStep(previous.BenchExecution, bar.BenchExecution, bar.BenchReason, risk.Halted)
	if err != nil {
		return multiClose{}, err
	}
	for _, id := range ids {
		p := targets[id]
		reason, sleeve := bar.LeadReason, leadBarbell
		if id == orthogonalBench {
			reason, sleeve = bar.BenchReason, orthogonalBench
		}
		if risk.Halted {
			reason = "ACCOUNT_BREAKER"
		}
		switch {
		case opening:
			if err := p.ApplyAllocation(id, amount.Quo(profile.Equity)); err != nil || p.Pending == nil {
				return multiClose{}, errMulti
			}
		case reason != "" && !p.Units.IsZero():
			if err := p.FlattenSleeveToZero(id); err != nil {
				return multiClose{}, err
			}
			if id != leadCrypto {
				out.Exits = append(out.Exits, multiExit{sleeve, "FLATTEN_TO_ZERO", reason})
			}
		default:
			continue // No re-entry, resizing or recycling, including on recovery.
		}
		dust, err := settleMultiLeg(p, inventory)
		if err != nil {
			return multiClose{}, err
		}
		if dust {
			out.Dust = append(out.Dust, id)
		}
		if opening && p.Units.Mul(p.mark.Price) != amount || !opening && !p.Units.IsZero() {
			return multiClose{}, errMulti
		}
		book.sleeves[id] = p.paperSleeve
	}
	if err := risk.mark(profile, targets, at); err != nil || risk.Equity != before || !risk.Reserved.IsZero() {
		return multiClose{}, errMulti
	}
	etfUnits := book.sleeves[leadETF].Units
	lead, bench := book.sleeves[leadCrypto].Units, book.sleeves[orthogonalBench].Units
	if inventory["BTC"] != floor.Add(lead).Add(bench) || inventory["TLT"] != etfUnits ||
		lead.IsZero() != etfUnits.IsZero() || risk.Halted && (!lead.IsZero() || !bench.IsZero()) {
		return multiClose{}, errMulti
	}
	allocation := func(id string) string { return book.sleeves[id].Weight.Mul(profile.Equity).Fixed(2) }
	out.Allocations = multiAllocation{allocation(leadETF), allocation(leadCrypto), allocation(orthogonalBench)}
	out.ETFUnits, out.LeadBTC, out.BenchBTC = etfUnits.String(), lead.String(), bench.String()
	out.Inventory, out.Cash, out.Equity, out.Halted = inventory["BTC"].String(), risk.Cash.String(), risk.Equity.String(), risk.Halted
	book.risk, book.seq = risk, book.seq+1
	return out, nil
}

// Only terminal synthetic fills are possible. Like clearIsolationDust, mark
// unsaleable attribution to cash without manufacturing a subminimum fill.
func settleMultiLeg(p *paperTarget, inventory units) (bool, error) {
	asset := baseAsset(p.Symbol)
	if p.Pending == nil {
		value := p.Units.Mul(p.mark.Price)
		after := inventory[asset].Sub(p.Units)
		if !p.Flatten || !p.Halt || p.Reserved != nil || !p.Weight.IsZero() || value.Sign() <= 0 ||
			value.Cmp(p.block().VenueMin) >= 0 || after.Sign() < 0 || asset == "BTC" && after.Cmp(money.MustParse(OwnerBTCFloor)) < 0 {
			return false, errMulti
		}
		inventory[asset] = after
		p.CashDelta, p.Units, p.Flatten = p.CashDelta.Add(value), money.Int(0), false
		return true, nil
	}
	i := *p.Pending
	available, feeAsset := inventory[asset].Add(i.Qty), asset
	if i.Side == "sell" {
		available = inventory[asset].Sub(i.Qty)
	}
	if i.Side == "sell" || p.etf() {
		feeAsset = "USD"
	}
	if i.Qty.Mul(p.mark.Price).Cmp(p.block().VenueMin) < 0 ||
		!p.settle(PaperFill{PaperIntent: i, Status: "filled", Account: "synthetic-paper", Filled: &i.Qty,
			Price: &p.mark.Price, Fee: &money.Decimal{}, FeeAsset: feeAsset, Available: &available}, inventory) {
		return false, errMulti
	}
	return false, nil
}

type ExecutionAudit struct {
	Reason     string `json:"reason_code"`
	Trips      int    `json:"starvation_exits"`
	Recoveries int    `json:"cooldowns_completed"`
	Breakers   int    `json:"breaker_exits"`
	Risk       int    `json:"risk_exits"`
}

// AuditExecution maps each seed to one of four fixed paths. Validate each
// distinct replay once per invocation, then count it for each matching seed.
func AuditExecution(seed uint64, count int) (ExecutionAudit, error) {
	if count < 1 || count > MaxAuditSequences || seed > ^uint64(0)-uint64(count-1) {
		return ExecutionAudit{}, errors.New("invalid execution audit range")
	}
	a := ExecutionAudit{Reason: lifecycle.ExecutionStarvation}
	var verified [4]bool
	for i := range count {
		key := (seed + uint64(i)) % 4
		breaker := key >= 2
		if !verified[key] {
			if err := checkExecutionPath(key%2 == 0, breaker); err != nil {
				return ExecutionAudit{}, fmt.Errorf("execution audit seed %d: %w", seed+uint64(i), err)
			}
			verified[key] = true
		}
		a.Trips++
		if breaker {
			a.Breakers++
		} else {
			a.Risk++
			a.Recoveries++
		}
	}
	return a, nil
}

func checkExecutionPath(lead, breaker bool) error {
	victim, other := leadBarbell, orthogonalBench
	if !lead {
		victim, other = other, victim
	}
	clean := &lifecycle.ExecutionObservation{Intended: "100", Unfinished: "0", Completion: "10000"}
	path := multiInput{Schema: multiSchema, Locked: true, Route: ShadowOnly, Lead: cappedLead, Stage: "shadow_active",
		Benches: []benchInput{{orthogonalBench, "QUALIFIED", "0.3", "shadow_active"}}}
	for _, observation := range []*lifecycle.ExecutionObservation{
		{WideSpreadDeferred: true}, {Intended: "100", Unfinished: "21", Completion: "7900"}, clean, clean,
	} {
		bar := multiBar{ETF: "100", BTC: "75000"}
		if lead {
			bar.LeadExecution = observation
		} else {
			bar.BenchExecution = observation
		}
		path.Bars = append(path.Bars, bar)
	}
	exit := "FAST_BREAK"
	switch {
	case breaker:
		// The survivor holds 0.002 BTC. A $37500 drop costs exactly $75.
		path.Bars[2].BTC, exit = "37500", "ACCOUNT_BREAKER"
	case lead:
		path.Bars[2].BenchReason = exit
	default:
		path.Bars[2].LeadReason = exit
	}
	raw, err := json.Marshal(path)
	if err != nil {
		return err
	}
	r, err := RouteMultiSleeve(raw)
	if err != nil {
		return err
	}
	b := r.Bars
	fail := errors.New("invalid starvation transition or safety exit")
	if len(b) != 4 || !r.Locked || r.Floor != OwnerBTCFloor || r.Reserve != "50.00" ||
		len(b[0].Exits) != 0 || len(b[1].Exits) != 1 || len(b[2].Exits) != 1 || len(b[3].Exits) != 0 {
		return fail
	}
	first, second := b[1].Exits[0], b[2].Exits[0]
	if first.Sleeve != victim || first.Action != "FLATTEN_TO_ZERO" || first.Reason != lifecycle.ExecutionStarvation ||
		second.Sleeve != other || second.Action != "FLATTEN_TO_ZERO" || second.Reason != exit {
		return fail
	}
	for i := 2; i < 4; i++ {
		if b[i].Halted != breaker || b[i].Inventory != r.Floor || b[i].ETFUnits != "0" || b[i].Cash != b[i].Equity {
			return fail
		}
	}
	trip, recovery, last := b[1].LeadExecution, b[2].LeadExecution, b[3].LeadExecution
	if !lead {
		trip, recovery, last = b[1].BenchExecution, b[2].BenchExecution, b[3].BenchExecution
	}
	if trip == nil || !trip.Cooldown || recovery == nil || last == nil {
		return fail
	}
	if breaker && (last.Reason != "ACCOUNT_BREAKER" || b[3].Cash != "425") ||
		!breaker && (!recovery.Cooldown || recovery.Reason != "COOLDOWN" || last.Cooldown || last.Reason != "COOLDOWN_COMPLETE" || b[3].Cash != "500") {
		return fail
	}
	return nil
}
