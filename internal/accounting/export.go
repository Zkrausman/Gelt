package accounting

import (
	"encoding/csv"
	"encoding/json"
	"io"

	"gelt/internal/money"
)

// Display precision never feeds back into lot selection or reconciliation.
func display(fields map[string]any) ([]byte, error) {
	for key, value := range fields {
		if d, ok := value.(money.Decimal); ok {
			v, err := money.NewWireDecimal(d, 18)
			if err != nil {
				return nil, err
			}
			fields[key] = v
		}
	}
	return json.Marshal(fields)
}

func (s Selection) MarshalJSON() ([]byte, error) {
	return display(map[string]any{"lot_id": s.LotID, "quantity": s.Quantity})
}
func (f Fill) MarshalJSON() ([]byte, error) {
	return display(map[string]any{
		"id": f.ID, "asset": f.Asset, "side": f.Side, "at": f.At,
		"quantity": f.Quantity, "price": f.Price, "fee": f.Fee,
		"method": f.Method, "selections": f.Selections,
	})
}
func (l Lot) MarshalJSON() ([]byte, error) {
	return display(map[string]any{"id": l.ID, "acquired": l.Acquired, "quantity": l.Quantity, "basis": l.Basis})
}
func (m Match) MarshalJSON() ([]byte, error) {
	return display(map[string]any{
		"lot_id": m.LotID, "sale_id": m.SaleID, "acquired": m.Acquired, "sold": m.Sold,
		"quantity": m.Quantity, "basis": m.Basis, "sale_fee": m.SaleFee, "proceeds": m.Proceeds,
		"pnl": m.PnL, "holding": m.Holding, "reentry": m.Reentry,
	})
}
func (p Period) MarshalJSON() ([]byte, error) {
	return display(map[string]any{
		"key": p.Key, "gains": p.Gains, "losses": p.Losses, "realized": p.Realized, "fees": p.Fees,
	})
}
func (r Report) MarshalJSON() ([]byte, error) {
	return display(map[string]any{
		"asset": r.Asset, "open": r.Open, "matches": r.Matches, "daily": r.Daily, "annual": r.Annual,
		"position": r.Position, "open_basis": r.OpenBasis, "realized": r.Realized,
		"unrealized": r.Unrealized, "total_pnl": r.TotalPnL, "fees": r.Fees,
	})
}

// WriteCSV writes one row per match in Form 8949 column order. This is a
// structural export with no adjustments or filing classification.
func (r Report) WriteCSV(w io.Writer) error {
	if !assetName.MatchString(r.Asset) {
		return errFill
	}
	c := csv.NewWriter(w)
	if err := c.Write([]string{"(a) Description of property", "(b) Date acquired", "(c) Date sold or disposed of", "(d) Proceeds", "(e) Cost or other basis", "(f) Code(s)", "(g) Amount of adjustment", "(h) Gain or (loss)"}); err != nil {
		return err
	}
	for _, m := range r.Matches {
		if !valid(m.Quantity, m.Proceeds, m.Basis, m.PnL) {
			return errFill
		}
		if err := c.Write([]string{
			m.Quantity.Fixed(18) + " " + r.Asset, m.Acquired.UTC().Format("01/02/2006"), m.Sold.UTC().Format("01/02/2006"),
			m.Proceeds.Fixed(18), m.Basis.Fixed(18), "", "", m.PnL.Fixed(18),
		}); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}
