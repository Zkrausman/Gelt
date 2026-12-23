package shadow

import "gelt/internal/simulation"

type Trade = simulation.Trade
type SimulationResult = simulation.SimulationResult

func simulationTrades(trades []ShadowTrade) []Trade {
	out := make([]Trade, len(trades))
	for i, t := range trades {
		out[i] = Trade{ID: t.ID, PlanName: t.PlanName, Symbol: t.Symbol, Status: t.Status,
			PnLUSD: t.PnLUSD.Float64(), AmountUSD: t.AmountUSD.Float64(), EntryPrice: t.EntryPrice.Float64(), ExitPrice: t.ExitPrice.Float64(),
			EntryTime: t.EntryTime, ExitTime: t.ExitTime}
	}
	return out
}

func RunSimulation(trades []Trade, iterations int, initialBalance float64) SimulationResult {
	return simulation.RunSimulation(trades, iterations, initialBalance)
}

func RunSimulationSeeded(trades []Trade, iterations int, initialBalance float64, seed int64) SimulationResult {
	return simulation.RunSimulationSeeded(trades, iterations, initialBalance, seed)
}
