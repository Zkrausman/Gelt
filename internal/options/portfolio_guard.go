package options

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// A missing sides map selects credit verticals for the entire fixture.
// If supplied, every requested root must have exactly one explicit side.
type guardFixture struct {
	rollFixture
	Sides map[string]string `json:"sides,omitempty"`
}

type PortfolioGuardReport struct {
	StressLocks
	Schema      string          `json:"schema"`
	Synthetic   bool            `json:"synthetic"`
	Evidence    string          `json:"evidence"`
	InputSHA256 string          `json:"input_sha256"`
	InitialCash money.Decimal   `json:"initial_cash_usd"`
	Fee         money.Decimal   `json:"fee_per_leg_contract"`
	CloseDTE    int             `json:"close_dte"`
	Snapshots   []GuardSnapshot `json:"snapshots"`
}

type GuardSnapshot struct {
	At         time.Time       `json:"at"`
	Verdict    string          `json:"verdict"`
	Candidates []GuardDecision `json:"candidates"`
	Cap        money.Decimal   `json:"collateral_cap_usd"`
	Open       int             `json:"open_count"`
	Collateral money.Decimal   `json:"gross_collateral_usd"`
	MaxLoss    money.Decimal   `json:"open_max_loss_usd"`
	Free       money.Decimal   `json:"free_cash_usd"`
	ClosedPnL  money.Decimal   `json:"closed_pnl_usd"`
}

// Each requested root supplies one decision. Held and closing rows retain
// the original leg identities and entry amounts, including on a new chain.
type GuardDecision struct {
	Root       string         `json:"root"`
	Side       string         `json:"side"`
	Verdict    string         `json:"verdict"`
	Reason     string         `json:"reason"`
	Long       string         `json:"long,omitempty"`
	Short      string         `json:"short,omitempty"`
	Deadline   string         `json:"scheduled_close_date,omitempty"`
	Width      money.Decimal  `json:"width_usd"`
	EntryCost  money.Decimal  `json:"signed_entry_cost_usd"`
	Collateral money.Decimal  `json:"gross_collateral_usd"`
	MaxLoss    money.Decimal  `json:"max_loss_usd"`
	CloseDTE   *int           `json:"actual_close_dte,omitempty"`
	Net        *money.Decimal `json:"closed_pnl_usd,omitempty"`
}

type guardAccount struct {
	held                   map[string]GuardDecision
	free, reserved, closed money.Decimal
}

// ReplayPortfolioGuard models one account across all roots. Invalid evidence
// anywhere in the tape invalidates the report, including any earlier passes.
func ReplayPortfolioGuard(raw []byte, closeDTE int) (PortfolioGuardReport, error) {
	var zero PortfolioGuardReport
	var f guardFixture
	var wire gateWire
	locks := StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"}
	if closeDTE < 2 || closeDTE >= 45 || wire.decode(raw, &f) != nil || wire.incomplete || wire.breach ||
		f.StressLocks != locks || !f.Synthetic || len(f.Spots) < 1 || len(f.Spots) > 3 ||
		len(f.Observations) < 1 || len(f.Observations) > 256 {
		return zero, errFixture
	}
	cash, err := money.Parse(f.Cash)
	if err != nil || !snapshotPrice.MatchString(f.Cash) || cash.Sign() <= 0 {
		return zero, errFixture
	}
	roots := slices.Sorted(maps.Keys(f.Spots))
	if f.Sides == nil {
		f.Sides = make(map[string]string)
		for _, root := range roots {
			f.Sides[root] = "credit"
		}
	}
	spots := make(map[string]money.Decimal)
	for root, price := range f.Spots {
		spot, err := money.Parse(price)
		if err != nil || !snapshotPrice.MatchString(price) || spot.Sign() <= 0 || len(f.Sides) != len(roots) ||
			(f.Sides[root] != "credit" && f.Sides[root] != "debit") {
			return zero, errFixture
		}
		spots[root] = spot
	}
	terms, err := ParseContractTerms(f.Terms)
	if err != nil {
		return zero, errFixture
	}
	records, err := verticalSessions(f.Observations)
	if err != nil {
		return zero, errFixture
	}
	calendar, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil {
		return zero, errFixture
	}
	report := PortfolioGuardReport{StressLocks: locks, Schema: "gelt.options.portfolio_guard.v1",
		Synthetic: true, Evidence: "INDICATIVE_QUOTE_AVAILABILITY_ONLY", InputSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)),
		InitialCash: cash, Fee: money.MustParse("0.655"), CloseDTE: closeDTE}
	account := guardAccount{held: make(map[string]GuardDecision), free: cash}
	fees := report.Fee.Mul(money.Int(4))
	fraction := money.MustParse("0.15")
	for _, s := range records {
		chain, err := auditChain(s)
		if err != nil {
			return zero, errFixture
		}
		quotes := make(map[string]leg)
		for _, q := range chain {
			if !terms.standard[q.OCC] || spots[q.Root].IsZero() {
				return zero, errFixture
			}
			if auditMarket(q) {
				quotes[q.OCC] = q.leg
			}
		}
		choices, err := matchedVerticals(chain, spots, s.At, calendar, closeDTE)
		if err != nil {
			return zero, errFixture
		}
		snap := GuardSnapshot{At: s.At, Verdict: "PASS", Candidates: make([]GuardDecision, len(roots))}
		// Release due collateral across the whole account before allocating.
		// A closing root cannot enter again during the same session.
		for i, root := range roots {
			if position, ok := account.held[root]; ok {
				row, err := account.observe(position, quotes, s.At, closeDTE, fees)
				if err != nil {
					return zero, errFixture
				}
				snap.Candidates[i] = row
			}
		}
		// Use settled capital after every due close. Open premiums and
		// unrealized marks cannot expand this session's funding limit.
		snap.Cap = cash.Add(account.closed).Mul(fraction)
		for i, root := range roots {
			row := &snap.Candidates[i]
			if row.Verdict == "" {
				*row = account.admit(root, f.Sides[root], choices[root], fees, snap.Cap)
			}
			if row.Verdict == "REJECT" || row.Verdict == "HOLD" && snap.Verdict == "PASS" {
				snap.Verdict = row.Verdict
			}
		}
		if !account.reconcile(&snap, cash) {
			return zero, errFixture
		}
		report.Snapshots = append(report.Snapshots, snap)
	}
	return report, nil
}

func (a *guardAccount) admit(root, side string, pair matchedPair, fees, capUSD money.Decimal) GuardDecision {
	row := GuardDecision{Root: root, Side: side, Verdict: "HOLD", Reason: "no_eligible_pair"}
	if pair.width.IsZero() {
		return row
	}
	long, short := pair.near, pair.far
	if side == "credit" {
		long, short = short, long
	}
	row.Long, row.Short = long.OCC, short.OCC
	row.Deadline = pair.deadline.Format(time.DateOnly)
	row.Width = pair.width.Mul(money.Int(100))
	row.EntryCost = long.Ask.Sub(short.Bid).Mul(money.Int(100))
	row.Collateral = row.EntryCost.Add(fees)
	row.MaxLoss = row.Collateral
	if side == "credit" {
		// Segregate the premium. Only maximum loss gets the offset.
		row.Collateral = row.Width.Add(fees)
		row.MaxLoss = row.Collateral.Add(row.EntryCost)
	}
	switch {
	case row.Collateral.Cmp(a.free) > 0:
		row.Verdict, row.Reason = "REJECT", "insufficient_cash"
	case a.reserved.Add(row.Collateral).Cmp(capUSD) > 0:
		row.Verdict, row.Reason = "REJECT", "collateral_cap"
	default:
		row.Verdict, row.Reason = "PASS", "admitted"
		a.free = a.free.Sub(row.Collateral)
		a.reserved = a.reserved.Add(row.Collateral)
		a.held[root] = row
	}
	return row
}

func (a *guardAccount) observe(row GuardDecision, quotes map[string]leg, at time.Time, closeDTE int, fees money.Decimal) (GuardDecision, error) {
	long, okLong := quotes[row.Long]
	short, okShort := quotes[row.Short]
	if !okLong || !okShort {
		return GuardDecision{}, errFixture
	}
	proceeds := long.Bid.Sub(short.Ask).Mul(money.Int(100))
	credit := row.Side == "credit"
	if credit && proceeds.Sign() > 0 || !credit && proceeds.Cmp(row.Width) > 0 {
		return GuardDecision{}, errFixture
	}
	day := at.Format(time.DateOnly)
	if day < row.Deadline {
		row.Verdict, row.Reason = "HOLD", "root_occupied"
		return row, nil
	}
	// Never clamp a wide crossing to an artificial funded close.
	dte := gateDTE(long.Expiry, at)
	net := proceeds.Sub(row.EntryCost).Sub(fees)
	if day != row.Deadline || dte < closeDTE || net.Add(row.MaxLoss).Sign() < 0 {
		return GuardDecision{}, errFixture
	}
	a.free = a.free.Add(row.Collateral).Add(net)
	a.reserved = a.reserved.Sub(row.Collateral)
	a.closed = a.closed.Add(net)
	delete(a.held, row.Root)
	row.Verdict, row.Reason, row.CloseDTE, row.Net = "PASS", "forced_close", &dte, &net
	return row, nil
}

func (a *guardAccount) reconcile(s *GuardSnapshot, initial money.Decimal) bool {
	s.Free, s.Open, s.ClosedPnL = a.free, len(a.held), a.closed
	for root, p := range a.held {
		if p.Root != root || p.MaxLoss.Sign() <= 0 || p.MaxLoss.Cmp(p.Collateral) > 0 {
			return false
		}
		s.Collateral = s.Collateral.Add(p.Collateral)
		s.MaxLoss = s.MaxLoss.Add(p.MaxLoss)
	}
	return s.Free.Sign() >= 0 && s.Collateral == a.reserved && s.Collateral.Cmp(s.Cap) <= 0 &&
		s.Free.Add(s.Collateral) == initial.Add(s.ClosedPnL)
}
