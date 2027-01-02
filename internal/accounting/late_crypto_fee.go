package accounting

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
)

var (
	ErrLateFeeHold = errors.New("HOLD")
	feeTimestamp   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)
)

// CryptoFeeFill requires either an explicit expectation (including zero)
// or an unresolved status. A bound alone never confirms a debit.
type CryptoFeeFill struct {
	FillID, Symbol, FilledAt string
	Expected                 *money.Decimal
	FeeStatus                string
	WorstCase                money.Decimal
}

type CryptoFeeDebit struct {
	EventID, FillID, PostedAt string
	Fee                       money.Decimal
}

type LateCryptoFeeFixture struct {
	Synthetic, Tier3Locked           bool
	AsOf                             string
	SettledCash, TotalBTC, Tolerance money.Decimal
	Fills                            []CryptoFeeFill
	Debits                           []CryptoFeeDebit
}

type CryptoFeeResult struct {
	FillID  string        `json:"fill_id"`
	Symbol  string        `json:"symbol"`
	State   string        `json:"state"`
	EventID string        `json:"event_id,omitempty"`
	Late    bool          `json:"late"`
	Posted  money.Decimal `json:"posted_usd"`
	Pending money.Decimal `json:"pending_reserve_usd"`
}

type LateCryptoFeeReport struct {
	Status      string            `json:"status"`
	Synthetic   bool              `json:"synthetic"`
	Tier3Locked bool              `json:"tier3_locked"`
	AsOf        string            `json:"as_of"`
	OwnerBTC    money.Decimal     `json:"owner_btc_floor"`
	StrategyBTC money.Decimal     `json:"strategy_btc"`
	Posted      money.Decimal     `json:"posted_usd"`
	Pending     money.Decimal     `json:"pending_reserve_usd"`
	Spendable   money.Decimal     `json:"spendable_usd"`
	Fills       []CryptoFeeResult `json:"fills"`
}

func feeTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil && t.Year() > 0 && feeTimestamp.MatchString(s)
}

func feeAmount(d money.Decimal) bool {
	return d.Valid() && d.Sign() >= 0 && !strings.Contains(d.String(), "/")
}

func (f CryptoFeeFill) valid(tolerance money.Decimal) bool {
	if !fillEventID.MatchString(f.FillID) || (f.Symbol != "BTC/USD" && f.Symbol != "ETH/USD") ||
		!feeAmount(f.WorstCase) || f.WorstCase.IsZero() {
		return false
	}
	if f.Expected == nil {
		return f.FeeStatus == "unknown" || f.FeeStatus == "pending"
	}
	return f.FeeStatus == "" && feeAmount(*f.Expected) && f.WorstCase.Cmp(f.Expected.Add(tolerance)) >= 0
}

// Validate the full stream, including future deliveries, before emitting
// any balance. Only an exact replay of the same event can repeat a fill.
func (f LateCryptoFeeFixture) postings(asOf time.Time) (map[string]CryptoFeeDebit, error) {
	fills := make(map[string]time.Time)
	for _, fill := range f.Fills {
		at, ok := feeTime(fill.FilledAt)
		if _, duplicate := fills[fill.FillID]; duplicate || !ok || at.After(asOf) || !fill.valid(f.Tolerance) {
			return nil, ErrLateFeeHold
		}
		fills[fill.FillID] = at
	}
	posted := make(map[string]CryptoFeeDebit)
	seen := make(map[string]CryptoFeeDebit)
	for _, event := range f.Debits {
		at, ok := feeTime(event.PostedAt)
		filled, known := fills[event.FillID]
		if !known || !ok || at.Before(filled) || !fillEventID.MatchString(event.EventID) || !feeAmount(event.Fee) {
			return nil, ErrLateFeeHold
		}
		if old, exists := seen[event.EventID]; exists && old != event {
			return nil, ErrLateFeeHold
		}
		if old, exists := posted[event.FillID]; exists && old != event {
			return nil, ErrLateFeeHold
		}
		seen[event.EventID], posted[event.FillID] = event, event
	}
	return posted, nil
}

func (f CryptoFeeFill) reconcile(event CryptoFeeDebit, asOf time.Time, tolerance money.Decimal) CryptoFeeResult {
	row := CryptoFeeResult{FillID: f.FillID, Symbol: f.Symbol, State: "PENDING", Pending: f.WorstCase}
	at, ok := feeTime(event.PostedAt)
	if !ok || at.After(asOf) {
		return row
	}
	filled, _ := feeTime(f.FilledAt)
	row.EventID, row.Posted, row.Late = event.EventID, event.Fee, at.After(filled)
	switch {
	case f.Expected == nil:
		row.State = "UNKNOWN"
	case event.Fee.IsZero() && !f.Expected.IsZero(), event.Fee.Sub(*f.Expected).Abs().Cmp(tolerance) > 0:
		row.State = "MISMATCH"
	default:
		row.State, row.Pending = "MATCHED", money.Decimal{}
	}
	return row
}

// AuditLateCryptoFees starts after principal settlement but before the
// supplied USD debits. Charge each visible debit once. Until reconciled,
// keep the full bound encumbered without assuming a disputed charge reverses.
func AuditLateCryptoFees(f LateCryptoFeeFixture) (LateCryptoFeeReport, error) {
	asOf, ok := feeTime(f.AsOf)
	floor := money.MustParse(OwnerBTCFloor)
	if !f.Synthetic || !f.Tier3Locked || !ok || len(f.Fills) == 0 || !feeAmount(f.Tolerance) ||
		!feeAmount(f.SettledCash) || !feeAmount(f.TotalBTC) || f.TotalBTC.Cmp(floor) < 0 {
		return LateCryptoFeeReport{}, ErrLateFeeHold
	}
	posted, err := f.postings(asOf)
	if err != nil {
		return LateCryptoFeeReport{}, err
	}
	report := LateCryptoFeeReport{
		Status: "CLEAR", Synthetic: true, Tier3Locked: true, AsOf: f.AsOf,
		OwnerBTC: floor, StrategyBTC: f.TotalBTC.Sub(floor),
	}
	for _, fill := range f.Fills {
		row := fill.reconcile(posted[fill.FillID], asOf, f.Tolerance)
		report.Fills = append(report.Fills, row)
		report.Posted = report.Posted.Add(row.Posted)
		report.Pending = report.Pending.Add(row.Pending)
	}
	free := f.SettledCash.Sub(report.Posted).Sub(report.Pending).Sub(money.Int(50))
	if !valid(report.StrategyBTC, report.Posted, report.Pending, free) {
		return LateCryptoFeeReport{}, ErrLateFeeHold
	}
	if !report.Pending.IsZero() || free.Sign() < 0 {
		report.Status = "HOLD"
	}
	if free.Sign() > 0 {
		report.Spendable = free
	}
	return report, nil
}
