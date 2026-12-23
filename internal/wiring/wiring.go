package wiring

import (
	"errors"

	"gelt/pkg/rules"
)

// Bind the entire pending allocation before the first simulated sale. Both
// v5.1 and v5.2 supply whole-bps rows. A pair's leg order defines its ratio
// and need not match a symbol-sorted allocation.
func targetWeights(symbols []string, targets []rules.AllocationV51) ([]int, error) {
	bad := errors.New("invalid next-open allocation")
	if len(symbols) == 0 || len(targets) != len(symbols) {
		return nil, bad
	}
	bySymbol := make(map[string]int, len(targets))
	remaining := 10000
	for _, t := range targets {
		if _, exists := bySymbol[t.Symbol]; exists || t.Weight < 0 || t.Weight > remaining || t.Stopped && t.Weight != 0 {
			return nil, bad
		}
		bySymbol[t.Symbol] = t.Weight
		remaining -= t.Weight
	}
	weights := make([]int, len(symbols))
	for i, symbol := range symbols {
		weight, ok := bySymbol[symbol]
		if !ok {
			return nil, bad
		}
		weights[i] = weight
		delete(bySymbol, symbol)
	}
	return weights, nil
}
