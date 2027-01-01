package accounting

import (
	"errors"
	"regexp"
	"strings"

	"gelt/internal/money"
)

// FillEvent is one execution or its complete replacement. The correction's
// own ID becomes the active execution ID for any subsequent correction.
type FillEvent struct {
	Kind, ID, Replaces string
	Qty, Price         money.Decimal
	SettledQty         money.Decimal // original fills only, posted at the original price
}

type FillCorrectionFixture struct {
	Synthetic, Tier3Locked bool
	Events                 []FillEvent
}

// CorrectedFill retains the original posting across the entire lineage.
type CorrectedFill struct {
	OriginalID string        `json:"original_id"`
	ID         string        `json:"id"`
	Qty        money.Decimal `json:"qty"`
	Price      money.Decimal `json:"price"`
	SettledQty money.Decimal `json:"settled_qty"`
	SettledUSD money.Decimal `json:"settled_usd"`
	PendingQty money.Decimal `json:"pending_qty"`
	PendingUSD money.Decimal `json:"pending_usd"`
}

type FillCorrectionReport struct {
	Status      string          `json:"status"`
	Synthetic   bool            `json:"synthetic"`
	Tier3Locked bool            `json:"tier3_locked"`
	Fills       []CorrectedFill `json:"fills"`
	TotalQty    money.Decimal   `json:"total_qty"`
	TotalUSD    money.Decimal   `json:"total_usd"`
}

var (
	ErrFillCorrectionHold = errors.New("HOLD")
	fillEventID           = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)
)

// Journals can also carry recurring rational quotients. Execution inputs
// must be finite base-ten quantities and prices.
func (e FillEvent) valid() bool {
	for _, d := range []money.Decimal{e.Qty, e.Price, e.SettledQty} {
		if !d.Valid() || strings.Contains(d.String(), "/") {
			return false
		}
	}
	return fillEventID.MatchString(e.ID) && e.Qty.Sign() > 0 && e.Price.Sign() > 0 && e.SettledQty.Sign() >= 0
}

// ReconcileFillCorrections audits one synthetic ledger in delivery order.
// On HOLD no verified prefix or provisional totals escape.
func ReconcileFillCorrections(f FillCorrectionFixture) (FillCorrectionReport, error) {
	if !f.Synthetic || !f.Tier3Locked || len(f.Events) == 0 {
		return FillCorrectionReport{}, ErrFillCorrectionHold
	}
	report := FillCorrectionReport{Status: "PASS", Synthetic: true, Tier3Locked: true}
	seen := make(map[string]FillEvent)
	active := make(map[string]int)
	for _, e := range f.Events {
		if old, ok := seen[e.ID]; ok {
			// Recognize a retry even after its replacement was itself corrected.
			if e.Kind == "correction" && e == old {
				continue
			}
			return FillCorrectionReport{}, ErrFillCorrectionHold
		}
		if !e.valid() {
			return FillCorrectionReport{}, ErrFillCorrectionHold
		}

		var slot int
		switch e.Kind {
		case "fill":
			if e.Replaces != "" {
				return FillCorrectionReport{}, ErrFillCorrectionHold
			}
			slot = len(report.Fills)
			report.Fills = append(report.Fills, CorrectedFill{
				OriginalID: e.ID, SettledQty: e.SettledQty, SettledUSD: e.SettledQty.Mul(e.Price),
			})
		case "correction":
			var ok bool
			slot, ok = active[e.Replaces]
			if !ok || !e.SettledQty.IsZero() {
				return FillCorrectionReport{}, ErrFillCorrectionHold
			}
			delete(active, e.Replaces)
		default:
			return FillCorrectionReport{}, ErrFillCorrectionHold
		}

		row := &report.Fills[slot]
		row.ID, row.Qty, row.Price = e.ID, e.Qty, e.Price
		gross := e.Qty.Mul(e.Price)
		row.PendingQty = e.Qty.Sub(row.SettledQty)
		row.PendingUSD = gross.Sub(row.SettledUSD)
		if !valid(gross, row.SettledUSD, row.PendingQty, row.PendingUSD) ||
			row.PendingQty.Sign() < 0 || row.PendingUSD.Sign() < 0 {
			return FillCorrectionReport{}, ErrFillCorrectionHold
		}
		seen[e.ID], active[e.ID] = e, slot
	}

	// Each original slot contributes exactly once, in original fill order.
	for _, row := range report.Fills {
		report.TotalQty = report.TotalQty.Add(row.Qty)
		report.TotalUSD = report.TotalUSD.Add(row.SettledUSD).Add(row.PendingUSD)
	}
	if !valid(report.TotalQty, report.TotalUSD) {
		return FillCorrectionReport{}, ErrFillCorrectionHold
	}
	return report, nil
}
