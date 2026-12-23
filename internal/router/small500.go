package router

import (
	"maps"
	"slices"
	"strings"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

const (
	Calendar = "synthetic-utc-weekdays-v1"
	PDTGuard = "CASH_ONLY_PDT_GUARD"
)

// CapitalRisk is derived from the complete synthetic history, never supplied
// by the caller on restart. Equity excludes every unassigned unit.
type CapitalRisk struct {
	Calendar    string        `json:"calendar"`
	Cash        money.Decimal `json:"cash_usd"`
	Reserved    money.Decimal `json:"pending_usd"`
	Equity      money.Decimal `json:"equity_usd"`
	Halted      bool          `json:"account_halted"`
	Emergencies []string      `json:"emergency_sessions"`
	ETFGuard    string        `json:"etf_guard"`
	OptionsLock string        `json:"options_lock"`
}

func baseAsset(symbol string) string {
	base, _, _ := strings.Cut(symbol, "/")
	return base
}

func validMark(symbol string, profile *lifecycle.CapitalProfile) bool {
	base, kind, _ := strings.Cut(symbol, "/")
	if !asset.MatchString(base) {
		return false
	}
	if profile == nil {
		return kind == "USD"
	}
	// Explicit closed synthetic instrument set. No classification inference.
	switch base {
	case "BTC", "ETH", "SOL", "LINK", "LTC", "AVAX":
		return kind == "USD"
	case "SPY", "QQQ", "VTI", "IWM", "TLT":
		return kind == "ETF"
	}
	return false
}

func (p *paperTarget) etf() bool { return strings.HasSuffix(p.Symbol, "/ETF") }
func (p *paperTarget) block() lifecycle.Block {
	if p.profile == nil {
		return lifecycle.Block{VenueMin: money.Int(10)}
	}
	if p.etf() {
		return p.profile.ETF
	}
	return p.profile.Crypto
}

// UTC weekdays are an invented session calendar. Weekends advance no
// sessions. Holiday schedules and exchange compliance are not modeled.
func weekday(t time.Time) bool { return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday }
func session(t time.Time) time.Time {
	t = t.UTC().Truncate(24 * time.Hour)
	for !weekday(t) {
		t = t.AddDate(0, 0, -1)
	}
	return t
}

func (r *CapitalRisk) mark(c lifecycle.CapitalProfile, targets map[string]*paperTarget, today time.Time) error {
	first := today
	for range 4 {
		first = session(first.AddDate(0, 0, -1))
	}
	r.Emergencies = slices.DeleteFunc(r.Emergencies, func(day string) bool { return day < first.Format(time.DateOnly) })
	r.ETFGuard = ""
	if len(r.Emergencies) >= c.MaxEmergency {
		r.ETFGuard = PDTGuard
	}
	r.Cash, r.Reserved = c.Equity, money.Int(0)
	var assets money.Decimal
	for _, p := range targets {
		r.Cash = r.Cash.Add(p.CashDelta)
		assets = assets.Add(p.Units.Mul(p.mark.Price))
		if p.Reserved != nil {
			r.Reserved = r.Reserved.Add(*p.Reserved)
		}
	}
	r.Equity = r.Cash.Add(assets)
	if !r.Equity.Valid() || !r.Cash.Valid() || r.Cash.Sub(r.Reserved).Cmp(c.ReserveUSD()) < 0 {
		return errPaper
	}
	r.Halted = r.Halted || r.Equity.Cmp(c.Halt) <= 0
	r.OptionsLock = c.OptionsLock(r.Equity)
	return nil
}

func urgent(reason string) bool {
	switch reason {
	case "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT", "SAFETY_REQUEST", "HALTED":
		return true
	}
	return false
}

// Settle each identity once per close. A late buy takes the observation
// session conservatively. An unresolved sale keeps its original exit day.
func settleBlocks(ids []string, targets map[string]*paperTarget, out *PaperClose, day string, seen map[string]PaperFill, lookup func(PaperIntent) PaperFill) {
	for progress := true; progress; {
		progress = false
		for _, id := range ids {
			p := targets[id]
			if p.Pending == nil {
				continue
			}
			i := *p.Pending
			f, ok := seen[i.ClientID]
			if !ok {
				f = lookup(i)
				seen[i.ClientID] = f
			}
			if !p.settle(f, out.Inventory) {
				continue
			}
			out.Fills[i.ClientID] = f
			progress = true
			if p.etf() && !f.Filled.IsZero() {
				if i.Side == "buy" {
					p.Opened = day
				} else if p.Opened == p.ExitDay {
					out.Risk.Emergencies = append(out.Risk.Emergencies, p.ExitDay)
					// Partial terminal sales cannot spend a second emergency
					// allowance for the same entry.
					p.Opened = ""
				}
			}
			if i.Side == "buy" && !p.Units.IsZero() && (*f.Filled != i.Qty || p.Units.Mul(p.mark.Price).Cmp(p.block().VenueMin) < 0) {
				p.Halt, p.Flatten = true, true
			}
			if p.Units.IsZero() {
				p.Opened = ""
				p.Emergency = false
			}
			p.ExitDay = ""
		}
	}
}

// Reserve and release whole sleeves only. Reconcile the original intents
// before sizing exits. A close with recovery or rotation cannot recycle cash.
func (b *PaperBook) smallClose(s lifecycle.Snapshot, ids []string, targets map[string]*paperTarget, out *PaperClose, lookup func(PaperIntent) PaperFill) error {
	c := *s.Capital
	today := session(s.Generated)
	day := today.Format(time.DateOnly)
	r := &CapitalRisk{Calendar: Calendar}
	if b.risk != nil {
		r.Halted = b.risk.Halted
		r.Emergencies = slices.Clone(b.risk.Emergencies)
	}
	out.Risk = r
	latest := map[string]lifecycle.Receipt{}
	prices := map[string]money.Decimal{}
	blockEntries := s.Generated.Equal(b.at)
	for id, p := range targets {
		if prev, ok := prices[p.Symbol]; ok && prev != p.mark.Price {
			return errPaper
		}
		prices[p.Symbol] = p.mark.Price
		d := p.receipt
		if p.Stage != "" && d.From != p.Stage || p.Stage == "" && d.From == "paper_allocated" ||
			d.To == "paper_allocated" && d.From != "paper_allocated" && (d.From != "shadow_active" || d.Reason != "POLICY_PASSED") {
			return errPaper
		}
		latest[id] = d
		p.Stage = d.To
		blockEntries = blockEntries || p.Pending != nil || p.Flatten
	}
	want, cash, err := lifecycle.Concentrated(c, latest)
	if err != nil || !maps.Equal(want, s.Allocations) || cash != s.Cash {
		return errPaper
	}
	if err = r.mark(c, targets, today); err != nil {
		return err
	}
	seen := map[string]PaperFill{}
	settleBlocks(ids, targets, out, day, seen, lookup)
	if err = r.mark(c, targets, today); err != nil {
		return err
	}
	// A loss realized on this close may itself require a second, risk-only pass.
	sold := map[string]bool{}
	exits := func() error {
		for _, id := range ids {
			p := targets[id]
			if p.Units.IsZero() && p.Pending == nil {
				continue
			}
			w := want[id]
			// A sibling exit never forces a surviving smaller block to
			// liquidate and rebuy merely to increase its allocation.
			resize := p.Weight.Sub(w).Mul(c.Equity).Cmp(p.block().Deadband) >= 0
			p.Emergency = p.Emergency || r.Halted || urgent(p.receipt.Reason)
			if !p.Emergency && !p.Flatten && !w.IsZero() && !resize {
				continue
			}
			p.Halt, p.Flatten, blockEntries = true, true, true
			if p.Pending != nil || sold[id] {
				continue
			}
			if p.etf() && !p.Emergency && (p.Opened == day || !weekday(s.Generated.UTC())) {
				continue
			}
			if err := p.FlattenSleeveToZero(id); err != nil {
				return err
			}
			if p.Pending != nil {
				p.ExitDay = day
				sold[id] = true
			}
		}
		settleBlocks(ids, targets, out, day, seen, lookup)
		return r.mark(c, targets, today)
	}
	if err = exits(); err != nil {
		return err
	}
	if !r.Halted && !blockEntries && len(want) > 0 {
		available := r.Cash.Sub(c.ReserveUSD())
		slots := c.MaxEmergency - len(r.Emergencies)
		heldETF := map[string]bool{}
		for _, p := range targets {
			if p.etf() && !p.Units.IsZero() {
				heldETF[p.Symbol] = true
			}
			if p.Opened == day {
				slots--
			}
		}
		for _, id := range ids {
			p := targets[id]
			w := want[id]
			if w.IsZero() || !p.Units.IsZero() || p.receipt.Reason != "POLICY_PASSED" && p.receipt.Reason != "HOLD" {
				continue
			}
			if p.etf() && (!weekday(s.Generated.UTC()) || slots <= 0 || heldETF[p.Symbol]) {
				continue
			}
			amount := c.Equity.Mul(w)
			if r.Equity.Cmp(c.Equity) < 0 {
				amount = r.Equity.Sub(c.ReserveUSD()).Quo(money.Int(int64(len(want))))
			}
			if amount.Cmp(available) > 0 {
				continue
			}
			if err = p.buyBlock(w, amount); err != nil {
				return err
			}
			if p.Pending != nil {
				available = available.Sub(amount)
				if p.etf() {
					heldETF[p.Symbol] = true
					slots--
				}
			}
		}
		if err = r.mark(c, targets, today); err != nil {
			return err
		}
		settleBlocks(ids, targets, out, day, seen, lookup)
		if err = r.mark(c, targets, today); err != nil {
			return err
		}
	}
	if r.Halted {
		return exits()
	}
	return nil
}
