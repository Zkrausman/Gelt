package observer

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"time"

	"gelt/internal/money"
)

// CarryFixture is a closed synthetic ledger. Opening cash includes the reserve
// and excludes every claim in this fixture. Spendable is the closing free cash.
type CarryFixture struct {
	Synthetic, Locked        bool
	AsOf, Opening, Spendable string
	Claims                   []CarryClaim
	Spends                   []CarrySpend
}

// CarryClaim records one day's sweep or one ETF distribution. Realized is
// accrued interest for sweeps and the actual net credit for posted dividends.
type CarryClaim struct {
	ID, Kind, Status, EarnedAt, PostedAt, Expected, Realized string
}

type CarrySpend struct {
	At, USD, ClaimID string
}

type SweepDrift struct {
	Period    string             `json:"period"`
	Expected  string             `json:"expected_usd"`
	Realized  string             `json:"realized_usd"`
	BPS       *money.WireDecimal `json:"bps_drift"`
	Absolute  string             `json:"abs_usd_drift"`
	Shortfall bool               `json:"shortfall"`
}

type CarryReport struct {
	Schema          string       `json:"schema"`
	Synthetic       bool         `json:"synthetic"`
	Locked          bool         `json:"tier3_locked"`
	Route           string       `json:"route"`
	AsOf            string       `json:"as_of"`
	Daily           []SweepDrift `json:"daily_sweep"`
	Monthly         []SweepDrift `json:"monthly_sweep"`
	SweepPosted     string       `json:"sweep_posted_usd"`
	SweepPending    string       `json:"sweep_pending_usd"`
	DividendPosted  string       `json:"dividend_posted_usd"`
	DividendPending string       `json:"dividend_pending_usd"`
	Withholding     string       `json:"withholding_delta_usd"`
	Settled         string       `json:"settled_usd"`
	Reserve         string       `json:"reserve_usd"`
	Spendable       string       `json:"spendable_usd"`
	Breach          bool         `json:"breach"`
}

var (
	errCarry = errors.New("invalid synthetic carry ledger")
	carryID  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	carryUSD = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,18})?$`)
)

func carryAmount(s string) (money.Decimal, error) {
	if !carryUSD.MatchString(s) {
		return money.Decimal{}, errCarry
	}
	return money.Parse(s)
}

func carryInstant(s string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || !utcBar.MatchString(s) || at.Year() < 1 || at.IsZero() {
		return time.Time{}, errCarry
	}
	return at, nil
}

type sweepTotals struct{ expected, realized money.Decimal }

func (s sweepTotals) drift(period string) (SweepDrift, error) {
	delta := s.realized.Sub(s.expected)
	row := SweepDrift{Period: period, Expected: s.expected.String(), Realized: s.realized.String(),
		Absolute: delta.Abs().String(), Shortfall: delta.Sign() < 0}
	if !s.expected.IsZero() {
		bps, err := driftWire(delta.Mul(money.Int(10000)).Quo(s.expected))
		if err != nil {
			return SweepDrift{}, err
		}
		row.BPS = &bps
	}
	return row, nil
}

type cashMovement struct {
	at  time.Time
	usd money.Decimal
}

type carryLedger struct {
	asOf                               time.Time
	days                               map[string]sweepTotals
	claims                             map[string]cashMovement
	sweepPosted, sweepPending          money.Decimal
	divPosted, divPending, withholding money.Decimal
}

func (l *carryLedger) add(c CarryClaim) error {
	earned, err := carryInstant(c.EarnedAt)
	if err != nil || earned.After(l.asOf) || !carryID.MatchString(c.ID) {
		return errCarry
	}
	if _, exists := l.claims[c.ID]; exists {
		return errCarry
	}
	expected, err := carryAmount(c.Expected)
	if err != nil {
		return errCarry
	}
	var credit cashMovement
	switch c.Status {
	case "posted":
		credit.at, err = carryInstant(c.PostedAt)
		if err != nil || credit.at.Before(earned) || credit.at.After(l.asOf) {
			return errCarry
		}
		credit.usd, err = carryAmount(c.Realized)
		if err != nil {
			return errCarry
		}
	case "pending":
		if c.PostedAt != "" {
			return errCarry
		}
	default:
		return errCarry
	}

	switch c.Kind {
	case "SWEEP":
		day := earned.Format(time.DateOnly)
		if _, exists := l.days[day]; exists {
			return errCarry
		}
		realized := credit.usd
		if c.Status == "pending" {
			realized, err = carryAmount(c.Realized)
			if err != nil {
				return errCarry
			}
			l.sweepPending = l.sweepPending.Add(realized)
		} else {
			l.sweepPosted = l.sweepPosted.Add(realized)
		}
		l.days[day] = sweepTotals{expected, realized}
	case "BIL", "SGOV":
		if expected.IsZero() || credit.usd.Cmp(expected) > 0 {
			return errCarry
		}
		if c.Status == "pending" {
			if c.Realized != "" {
				return errCarry
			}
			l.divPending = l.divPending.Add(expected)
		} else {
			l.divPosted = l.divPosted.Add(credit.usd)
			l.withholding = l.withholding.Add(expected.Sub(credit.usd))
		}
	default:
		return errCarry
	}
	l.claims[c.ID] = credit
	return nil
}

// Match attributed spends first. Only the remainder of each credit is
// available for unassigned spends, starting at its actual posting instant.
// This prevents a later deposit from masking reuse of a fully spent credit.
func (l *carryLedger) settle(f CarryFixture) (money.Decimal, error) {
	reserve := money.Int(50)
	cash, err := carryAmount(f.Opening)
	if err != nil || cash.Cmp(reserve) < 0 {
		return money.Decimal{}, errCarry
	}
	var moves []cashMovement
	var previous time.Time
	for _, spend := range f.Spends {
		at, err := carryInstant(spend.At)
		if err != nil || at.Before(previous) || at.After(l.asOf) {
			return money.Decimal{}, errCarry
		}
		previous = at
		usd, err := carryAmount(spend.USD)
		if err != nil || usd.IsZero() {
			return money.Decimal{}, errCarry
		}
		if spend.ClaimID != "" {
			c, ok := l.claims[spend.ClaimID]
			if !ok || c.at.IsZero() || c.at.After(at) || c.usd.Cmp(usd) < 0 {
				return money.Decimal{}, errCarry
			}
			c.usd = c.usd.Sub(usd)
			l.claims[spend.ClaimID] = c
		} else {
			moves = append(moves, cashMovement{at, money.Int(0).Sub(usd)})
		}
	}
	for _, c := range l.claims {
		if !c.at.IsZero() {
			moves = append(moves, c)
		}
	}
	slices.SortFunc(moves, func(a, b cashMovement) int {
		if order := a.at.Compare(b.at); order != 0 {
			return order
		}
		return b.usd.Sign() - a.usd.Sign() // Post before spending at the same instant.
	})
	for _, move := range moves {
		cash = cash.Add(move.usd)
		if cash.Cmp(reserve) < 0 {
			return money.Decimal{}, errCarry
		}
	}
	free, err := carryAmount(f.Spendable)
	if err != nil || free != cash.Sub(reserve) {
		return money.Decimal{}, errCarry
	}
	return cash, nil
}

// AuditCarryDrift compares exact daily accruals and calendar-month sums.
// A valid discrepancy produces evidence. Invalid funding withholds the report.
func AuditCarryDrift(f CarryFixture) (CarryReport, error) {
	asOf, err := carryInstant(f.AsOf)
	if err != nil || !f.Locked || !f.Synthetic || len(f.Claims) == 0 || f.Spends == nil {
		return CarryReport{}, errCarry
	}
	l := carryLedger{asOf: asOf, days: make(map[string]sweepTotals), claims: make(map[string]cashMovement)}
	for _, c := range f.Claims {
		if err := l.add(c); err != nil {
			return CarryReport{}, err
		}
	}
	cash, err := l.settle(f)
	if err != nil {
		return CarryReport{}, err
	}
	r := CarryReport{
		Schema: "gelt.execsim.carry_drift.v1", Synthetic: true, Locked: true, Route: "ROUTE_SHADOW_ONLY", AsOf: f.AsOf,
		Daily: []SweepDrift{}, Monthly: []SweepDrift{},
		SweepPosted: l.sweepPosted.String(), SweepPending: l.sweepPending.String(),
		DividendPosted: l.divPosted.String(), DividendPending: l.divPending.String(),
		Withholding: l.withholding.String(), Breach: !l.withholding.IsZero(),
		Settled: cash.String(), Reserve: "50", Spendable: cash.Sub(money.Int(50)).String(),
	}
	months := make(map[string]sweepTotals)
	for _, day := range slices.Sorted(maps.Keys(l.days)) {
		s := l.days[day]
		row, err := s.drift(day)
		if err != nil {
			return CarryReport{}, err
		}
		r.Daily = append(r.Daily, row)
		r.Breach = r.Breach || row.Shortfall
		month := day[:7]
		total := months[month]
		months[month] = sweepTotals{total.expected.Add(s.expected), total.realized.Add(s.realized)}
	}
	for _, month := range slices.Sorted(maps.Keys(months)) {
		row, err := months[month].drift(month)
		if err != nil {
			return CarryReport{}, err
		}
		r.Monthly = append(r.Monthly, row)
	}
	return r, nil
}
