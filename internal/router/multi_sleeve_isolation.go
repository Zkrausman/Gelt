package router

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

const (
	leadBarbell     = "lead_barbell"
	orthogonalBench = "orthogonal_bench"
)

// SleeveBarStep is one completed bar after funding. Both sleeves deliberately
// share the same BTC inventory. Empty reasons mean no new lifecycle breach.
type SleeveBarStep struct {
	BTCUSD                  money.Decimal
	LeadReason, BenchReason string
}

// IsolationClose reports settled attribution, excluding the owner's units
// from equity. Cash includes both the untouchable reserve and exit proceeds.
type IsolationClose struct {
	LeadBTC, BenchBTC                money.Decimal
	InventoryBTC, CashUSD, EquityUSD money.Decimal
	AccountHalted                    bool
	Flattened                        []string
	AttributionOnly                  []string
}

type IsolationReceipt struct {
	Tier3Locked                        bool
	ReserveUSD, HaltUSD, OwnerBTCFloor money.Decimal
	Bars                               []IsolationClose
}

func isolationSnapshot(profile lifecycle.CapitalProfile, book *PaperBook, bar int, step SleeveBarStep) (lifecycle.Snapshot, error) {
	s := lifecycle.Snapshot{
		Schema: "gelt.lifecycle.snapshot.v1", Mode: "replay", Policy: "lifecycle.policy.v2",
		Generated: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, bar),
		Capital:   &profile, Locked: true, Stages: map[string]string{},
	}
	latest := map[string]lifecycle.Receipt{}
	for i, id := range []string{leadBarbell, orthogonalBench} {
		from := book.sleeves[id].Stage
		seq := book.seq + i + 1
		r := lifecycle.Receipt{ID: id, Digest: id, Mode: s.Mode, Policy: s.Policy, Seq: seq,
			Key: strconv.Itoa(seq), At: s.Generated, From: from, To: from, Reason: "HOLD"}
		reason := step.LeadReason
		if id == orthogonalBench {
			reason = step.BenchReason
		}
		switch reason {
		case "":
			if bar == 0 {
				r.From, r.To, r.Reason = "shadow_active", "paper_allocated", "POLICY_PASSED"
			}
		case "ALPHA_DECAY", "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT":
			r.To, r.Reason = "demoted", reason
		case "live_allocated":
			return lifecycle.Snapshot{}, lifecycle.ErrTier3
		default:
			return lifecycle.Snapshot{}, errors.New("unknown isolation breach")
		}
		s.Stages[id], latest[id] = r.To, r
		s.Recent = append(s.Recent, r)
	}
	var err error
	s.Allocations, s.Cash, err = lifecycle.Concentrated(profile, latest)
	return s, err
}

// Advance a private Small500 book with immediate, terminal, fee-free fills.
// Check each intermediate balance, even when both exits settle on one bar.
func isolationAdvance(book *PaperBook, s lifecycle.Snapshot, price, inventory money.Decimal) (PaperClose, error) {
	mark := PaperMark{Symbol: "BTC/USD", Price: price}
	marks := map[string]PaperMark{leadBarbell: mark, orthogonalBench: mark}
	floor := money.MustParse(OwnerBTCFloor)
	invalid := false
	close, err := book.Advance(s, marks, func(i PaperIntent) PaperFill {
		asset := "BTC"
		after := inventory.Add(i.Qty)
		if i.Side == "sell" {
			asset, after = "USD", inventory.Sub(i.Qty)
		}
		if i.Symbol != mark.Symbol || (i.Side != "buy" && i.Side != "sell") || !after.Valid() || after.Cmp(floor) < 0 {
			invalid = true
			return PaperFill{}
		}
		inventory = after
		return PaperFill{PaperIntent: i, Status: "filled", Account: "synthetic-paper", Filled: &i.Qty,
			Price: &price, Fee: &money.Decimal{}, FeeAsset: asset, Available: &after}
	})
	if err != nil {
		return PaperClose{}, err
	}
	if invalid || close.Inventory["BTC"] != inventory {
		return PaperClose{}, errors.New("isolation inventory mismatch")
	}
	return close, nil
}

// Below the venue minimum PaperBook correctly leaves an exit obligation,
// with no sell intent. Clear only that attribution in the private simulation
// at the bar mark. Never synthesize a venue fill or clear a pending order.
func clearIsolationDust(book *PaperBook, close *PaperClose, price, minimum, floor money.Decimal) ([]string, error) {
	var cleared []string
	for _, id := range []string{leadBarbell, orthogonalBench} {
		p := close.Sleeves[id]
		value := p.Units.Mul(price)
		if !p.Flatten || !p.Halt || !p.Weight.IsZero() || p.Pending != nil || p.Reserved != nil ||
			p.Units.Sign() <= 0 || value.Cmp(minimum) >= 0 {
			continue
		}
		l := ledger{Plan{Locked: true, Floor: floor, Inventory: close.Inventory,
			Sleeves: map[string]Sleeve{id: {Positions: units{"BTC": p.Units}}}}}
		if err := l.FlattenSleeveToZero(id); err != nil {
			return nil, err
		}
		close.Inventory = l.Inventory
		p.Units, p.Flatten = l.Sleeves[id].Positions["BTC"], false
		p.CashDelta = p.CashDelta.Add(value)
		close.Sleeves[id], book.sleeves[id] = p, p
		close.Risk.Cash = close.Risk.Cash.Add(value)
		book.risk.Cash = close.Risk.Cash
		cleared = append(cleared, id)
	}
	return cleared, nil
}

// VerifyMultiSleeveIsolation checks the router against an independent
// cash-and-units ledger. Only a breach or the latched account stop may
// release a block. Never reweight the survivor or recycle proceeds.
func VerifyMultiSleeveIsolation(profile lifecycle.CapitalProfile, steps []SleeveBarStep) (IsolationReceipt, error) {
	floor := money.MustParse(OwnerBTCFloor)
	reserve := money.Int(50)
	if profile != lifecycle.Small500() || profile.Equity != money.Int(500) || profile.Halt != money.Int(425) ||
		profile.ReserveUSD() != reserve || floor.String() != "0.000207247" || len(steps) == 0 {
		return IsolationReceipt{}, errors.New("expected small500 isolation profile and completed bars")
	}
	var book PaperBook
	receipt := IsolationReceipt{Tier3Locked: true, ReserveUSD: reserve, HaltUSD: profile.Halt, OwnerBTCFloor: floor}
	open := SleeveBarStep{BTCUSD: money.Int(90000)}
	s, err := isolationSnapshot(profile, &book, 0, open)
	if err != nil {
		return IsolationReceipt{}, err
	}
	before, err := isolationAdvance(&book, s, open.BTCUSD, floor)
	if err != nil {
		return IsolationReceipt{}, err
	}
	block := money.MustParse("0.0025")
	total := block.Add(block)
	cash := reserve
	if before.Risk == nil || before.Risk.Cash != cash || before.Risk.Equity != profile.Equity || before.Risk.Halted ||
		!before.Risk.Reserved.IsZero() || before.Inventory["BTC"] != floor.Add(total) || len(before.Fills) != 2 {
		return IsolationReceipt{}, errors.New("isolation funding mismatch")
	}
	for _, id := range []string{leadBarbell, orthogonalBench} {
		p := before.Sleeves[id]
		if p.Units != block || p.Weight != money.MustParse("0.45") || p.CashDelta != money.Int(-225) ||
			p.Halt || p.Flatten || p.Pending != nil || p.Reserved != nil || p.Stage != "paper_allocated" {
			return IsolationReceipt{}, errors.New("invalid opening attribution")
		}
	}
	halted := false
	for i, step := range steps {
		if !step.BTCUSD.Valid() || step.BTCUSD.Sign() <= 0 {
			return IsolationReceipt{}, fmt.Errorf("bar %d: invalid BTC mark", i+1)
		}
		equity := cash.Add(total.Mul(step.BTCUSD))
		if !equity.Valid() {
			return IsolationReceipt{}, fmt.Errorf("bar %d: invalid equity", i+1)
		}
		halted = halted || equity.Cmp(profile.Halt) <= 0
		s, err := isolationSnapshot(profile, &book, i+1, step)
		if err != nil {
			return IsolationReceipt{}, fmt.Errorf("bar %d: %w", i+1, err)
		}
		close, err := isolationAdvance(&book, s, step.BTCUSD, before.Inventory["BTC"])
		if err != nil {
			return IsolationReceipt{}, fmt.Errorf("bar %d: %w", i+1, err)
		}
		dust, err := clearIsolationDust(&book, &close, step.BTCUSD, profile.Crypto.VenueMin, floor)
		if err != nil {
			return IsolationReceipt{}, fmt.Errorf("bar %d: %w", i+1, err)
		}
		var flattened []string
		for _, id := range []string{leadBarbell, orthogonalBench} {
			prior, p := before.Sleeves[id], close.Sleeves[id]
			breach := step.LeadReason != ""
			if id == orthogonalBench {
				breach = step.BenchReason != ""
			}
			if !s.Locked || p.Stage == "live_allocated" || p.Stage != s.Stages[id] {
				return IsolationReceipt{}, lifecycle.ErrTier3
			}
			if !halted && !breach && !prior.Units.IsZero() {
				if p != prior {
					return IsolationReceipt{}, fmt.Errorf("bar %d: changed healthy %s", i+1, id)
				}
				continue
			}
			if !p.Units.IsZero() || !p.Weight.IsZero() || !p.Halt || p.Pending != nil || p.Reserved != nil || p.Flatten {
				return IsolationReceipt{}, fmt.Errorf("bar %d: incomplete FLATTEN_TO_ZERO for %s", i+1, id)
			}
			proceeds := prior.Units.Mul(step.BTCUSD)
			if p.CashDelta != prior.CashDelta.Add(proceeds) {
				return IsolationReceipt{}, fmt.Errorf("bar %d: wrong proceeds for %s", i+1, id)
			}
			if !prior.Units.IsZero() {
				flattened = append(flattened, id)
				cash, total = cash.Add(proceeds), total.Sub(prior.Units)
			}
		}
		risk := close.Risk
		if risk == nil || risk.Halted != halted || risk.Equity != equity || risk.Cash != cash ||
			!risk.Reserved.IsZero() || cash.Cmp(reserve) < 0 || len(close.Fills)+len(dust) != len(flattened) ||
			close.Inventory["BTC"] != floor.Add(total) || len(close.Sleeves) != 2 {
			return IsolationReceipt{}, fmt.Errorf("bar %d: isolation accounting mismatch", i+1)
		}
		receipt.Bars = append(receipt.Bars, IsolationClose{
			LeadBTC: close.Sleeves[leadBarbell].Units, BenchBTC: close.Sleeves[orthogonalBench].Units,
			InventoryBTC: close.Inventory["BTC"], CashUSD: risk.Cash, EquityUSD: risk.Equity,
			AccountHalted: risk.Halted, Flattened: flattened, AttributionOnly: dust,
		})
		before = close
	}
	return receipt, nil
}

// IsolationReport summarizes the fixed synthetic suite, not broker activity.
type IsolationReport struct {
	Schema          string        `json:"schema"`
	Tier3Locked     bool          `json:"tier3_locked"`
	OwnerBTCFloor   money.Decimal `json:"owner_btc_floor"`
	ReserveUSD      money.Decimal `json:"reserve_usd"`
	HaltUSD         money.Decimal `json:"account_drawdown_halt_usd"`
	Sequences       int           `json:"sequences"`
	Bars            int           `json:"completed_bars"`
	Isolated        int           `json:"isolated_exits"`
	BreakerTrips    int           `json:"account_breaker_trips"`
	AttributionOnly int           `json:"attribution_only_exits"`
	LiveRefusals    int           `json:"live_refusals"`
}

// VerifyMultiSleeveSuite permutes both trigger identities, their order,
// repeated observations, simultaneous exits and the timing of account shocks.
func VerifyMultiSleeveSuite() (IsolationReport, error) {
	profile := lifecycle.Small500()
	report := IsolationReport{Schema: "gelt.synthetic.isolation.v1", Tier3Locked: true,
		ReserveUSD: profile.ReserveUSD(), HaltUSD: profile.Halt, OwnerBTCFloor: money.MustParse(OwnerBTCFloor)}
	for _, id := range []string{leadBarbell, orthogonalBench} {
		var book PaperBook
		s, err := isolationSnapshot(profile, &book, 0, SleeveBarStep{})
		if err != nil {
			return IsolationReport{}, err
		}
		s.Stages[id] = "live_allocated"
		for i := range s.Recent {
			if s.Recent[i].ID == id {
				s.Recent[i].To = "live_allocated"
			}
		}
		if _, err := isolationAdvance(&book, s, money.Int(90000), report.OwnerBTCFloor); !errors.Is(err, lifecycle.ErrTier3) || book.seq != 0 {
			return IsolationReport{}, errors.New("expected locked live refusal")
		}
		report.LiveRefusals++
	}
	run := func(steps ...SleeveBarStep) error {
		r, err := VerifyMultiSleeveIsolation(profile, steps)
		if err != nil {
			return fmt.Errorf("sequence %d: %w", report.Sequences+1, err)
		}
		report.Sequences++
		report.Bars += len(r.Bars)
		for _, b := range r.Bars {
			report.AttributionOnly += len(b.AttributionOnly)
			if len(b.Flattened) == 1 && b.LeadBTC.IsZero() != b.BenchBTC.IsZero() {
				report.Isolated++
			}
		}
		if r.Bars[len(r.Bars)-1].AccountHalted {
			report.BreakerTrips++
		}
		return nil
	}
	hold := SleeveBarStep{BTCUSD: money.Int(90000)}
	above := SleeveBarStep{BTCUSD: money.MustParse("75000.000000000001")}
	at := SleeveBarStep{BTCUSD: money.Int(75000)}
	below := SleeveBarStep{BTCUSD: money.MustParse("74999.999999999999")}
	reasons := []string{"ALPHA_DECAY", "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT"}
	for _, a := range reasons {
		for _, b := range reasons {
			both := SleeveBarStep{BTCUSD: money.Int(87000), LeadReason: a, BenchReason: b}
			if err := run(hold, both, hold); err != nil {
				return IsolationReport{}, err
			}
			lead, bench := hold, hold
			lead.LeadReason, bench.BenchReason = a, b
			for _, pair := range [][2]SleeveBarStep{{lead, bench}, {bench, lead}} {
				first, second := pair[0], pair[1]
				// After one $225 sale, the remaining block trips at $60,000.
				shock := SleeveBarStep{BTCUSD: money.Int(60000)}
				for _, tape := range [][]SleeveBarStep{
					{first, hold, second}, {above, first, first, second},
					{first, shock, second, hold}, {second, above, second, first, hold},
				} {
					if err := run(tape...); err != nil {
						return IsolationReport{}, err
					}
				}
			}
		}
	}
	for _, shock := range []SleeveBarStep{at, below, {BTCUSD: money.Int(3999)}} {
		for _, reason := range []string{"", "FAST_BREAK"} {
			shock.LeadReason = reason
			if err := run(above, shock, hold); err != nil {
				return IsolationReport{}, err
			}
		}
	}
	return report, nil
}
