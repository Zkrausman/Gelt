package lifecycle

import (
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"gelt/internal/money"
)

// Allocate whole 1e-8 units. A sub-unit entitlement stays in cash.
// This is a sizing rule, never applied to observed or journaled metrics.
func units(d decimal) decimal {
	scale := money.Int(100000000)
	r, _ := new(big.Rat).SetString(d.Mul(scale).String())
	return money.Int(new(big.Int).Quo(r.Num(), r.Denom()).Int64()).Quo(scale)
}

func allocate(p policy, latest map[string]Receipt) (map[string]decimal, decimal, error) {
	if p.Capital != nil {
		return Concentrated(*p.Capital, latest)
	}
	weights := map[string]decimal{}
	scores := map[string]decimal{}
	var total decimal
	for id, r := range latest {
		if r.To != paper {
			continue
		}
		score := one
		if p.Allocator != "equal_weight" {
			// With diagonal covariance, equal risk contributions require
			// weight * volatility constant, the same scores as inverse vol.
			if r.Metrics["volatility"] == "" {
				continue
			}
			var vol decimal
			if err := json.Unmarshal([]byte(`"`+r.Metrics["volatility"]+`"`), &vol); err != nil {
				return nil, one, err
			}
			if vol.Sign() > 0 {
				score = one.Quo(vol)
			} else {
				score = decimal{}
			}
		}
		scores[id] = score
		total = total.Add(score)
	}
	cash := one
	if total.IsZero() {
		for id := range scores {
			scores[id] = one
			total = total.Add(one)
		}
	}
	for id, score := range scores {
		weight := one.Sub(p.Reserve).Mul(score).Quo(total)
		if weight.Cmp(p.Cap) > 0 {
			weight = p.Cap
		}
		weights[id] = units(weight)
		cash = cash.Sub(weights[id])
	}
	return weights, cash, nil
}

// Concentrated ranks eligible sleeves by exact stressed expectancy, breaking
// ties by stable strategy ID. These are target blocks, never grants of cash.
func Concentrated(profile CapitalProfile, latest map[string]Receipt) (map[string]decimal, decimal, error) {
	if profile != Small500() {
		return nil, one, errors.New("invalid capital profile")
	}
	type candidate struct {
		id    string
		score decimal
	}
	var ranked []candidate
	for id, r := range latest {
		if r.To == live {
			return nil, one, ErrTier3
		}
		if r.To != paper {
			continue
		}
		score := decimal{}
		if raw := r.Metrics["net_expectancy_bps_2x"]; raw != "" {
			if err := json.Unmarshal([]byte(strconv.Quote(raw)), &score); err != nil {
				return nil, one, err
			}
		}
		ranked = append(ranked, candidate{id, score})
	}
	slices.SortFunc(ranked, func(a, b candidate) int {
		if c := b.score.Cmp(a.score); c != 0 {
			return c
		}
		return strings.Compare(a.id, b.id)
	})
	weights := map[string]decimal{}
	cash := one
	n := min(len(ranked), profile.MaxFunded)
	if n > 0 {
		weight := profile.Equity.Sub(profile.ReserveUSD()).Quo(profile.Equity).Quo(money.Int(int64(n)))
		for _, r := range ranked[:n] {
			weights[r.id] = weight
			cash = cash.Sub(weight)
		}
	}
	return weights, cash, nil
}
