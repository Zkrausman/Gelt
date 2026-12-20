package main

import (
	"encoding/json"
	"errors"
	"strconv"

	"gelt/internal/money"
)

type runnerPayoff struct{ loss, netPremium money.Decimal }

// The analytical report includes floating-point model results. Recompute
// bounded execution risk from raw premiums and OCC thousandths instead.
func attachRunnerPayoffs(raw []byte, results []scanSpreadResult) error {
	var chain, snapshots map[string]json.RawMessage
	if err := json.Unmarshal(raw, &chain); err != nil {
		return err
	}
	if err := json.Unmarshal(chain["snapshots"], &snapshots); err != nil {
		return err
	}
	for i := range results {
		r := &results[i]
		if r.Status != "analyzed" || r.ExpirationPayoff == nil || r.ExpirationPayoff.MaxLossPnl.Unbounded {
			continue
		}
		r.runnerRisk = runnerPayoff{}
		strikes := make([]money.Decimal, len(r.Legs))
		for j, leg := range r.Legs {
			var snapshot, quote map[string]json.RawMessage
			var bid, ask money.Decimal
			if len(leg.Symbol) < 9 || json.Unmarshal(snapshots[leg.Symbol], &snapshot) != nil || json.Unmarshal(snapshot["latestQuote"], &quote) != nil ||
				json.Unmarshal(quote["bp"], &bid) != nil || json.Unmarshal(quote["ap"], &ask) != nil || bid.Sign() < 0 || bid.Cmp(ask) >= 0 {
				return errors.New("invalid runner quote")
			}
			n, err := strconv.ParseInt(leg.Symbol[len(leg.Symbol)-8:], 10, 64)
			if err != nil {
				return err
			}
			strikes[j] = money.Int(n).Quo(money.Int(1000))
			mid := bid.Add(ask).Quo(money.Int(2))
			r.runnerRisk.netPremium = r.runnerRisk.netPremium.Add(mid.Mul(money.Int(leg.Quantity)).Mul(money.Int(leg.Multiplier)))
		}
		// A bounded piecewise-linear payoff reaches its minimum at zero or a strike.
		for j, spot := range append(strikes, money.Decimal{}) {
			loss := r.runnerRisk.netPremium
			for k, leg := range r.Legs {
				intrinsic := spot.Sub(strikes[k])
				if leg.Symbol[len(leg.Symbol)-9] == 'P' {
					intrinsic = strikes[k].Sub(spot)
				}
				if intrinsic.Sign() > 0 {
					loss = loss.Sub(intrinsic.Mul(money.Int(leg.Quantity)).Mul(money.Int(leg.Multiplier)))
				}
			}
			if j == 0 || loss.Cmp(r.runnerRisk.loss) > 0 {
				r.runnerRisk.loss = loss
			}
		}
	}
	return nil
}
