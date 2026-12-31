package execsim

import "gelt/internal/money"

const (
	unlockThreshold = "2500.00"
	unlockReserve   = "50.00"
	unlockCap       = "0.15"
	unlockDebit     = "1.24"
	unlockFee       = "0.65"
	unlockBTCMark   = "50000.00"
	unlockMinimum   = "10.00"
	unlockCryptoBPS = 25
)

type UnlockReport struct {
	Schema               string        `json:"schema"`
	Synthetic            bool          `json:"synthetic"`
	Tier3Locked          bool          `json:"tier3_locked"`
	ShadowOnly           bool          `json:"shadow_only"`
	Route                string        `json:"route"`
	Status               string        `json:"status"`
	OptionsLiveUnlockUSD string        `json:"options_live_unlock_usd"`
	LiveAllocated        string        `json:"live_allocated"`
	OwnerBTCFloor        string        `json:"owner_btc_floor"`
	ReserveUSD           string        `json:"reserve_usd"`
	CapFraction          string        `json:"options_cap_fraction"`
	DebitPerShareUSD     string        `json:"vertical_debit_per_share_usd"`
	ContractFeeUSD       string        `json:"contract_fee_per_side_usd"`
	BTCMarkUSD           string        `json:"btc_mark_usd"`
	CryptoFeeBPS         int           `json:"crypto_fee_per_side_bps"`
	MinimumUSD           string        `json:"crypto_minimum_usd"`
	MinimumBTC           string        `json:"crypto_minimum_btc"`
	Probes               []UnlockProbe `json:"crypto_probes"`
	Rows                 []UnlockRow   `json:"rows"`
}

type UnlockRow struct {
	AccountUSD       string     `json:"account_usd"`
	Gate             string     `json:"gate"`
	LiveOptionsUSD   string     `json:"live_options_usd"`
	CapUSD           string     `json:"options_cap_usd"`
	ContractsPerLeg  int64      `json:"shadow_contracts_per_leg"`
	OptionsBudgetUSD string     `json:"shadow_options_budget_usd"`
	UnusedCapUSD     string     `json:"unused_cap_usd"`
	Barbell          UnlockPath `json:"barbell"`
	WithVerticals    UnlockPath `json:"shadow_with_verticals"`
}

type UnlockPath struct {
	ETFUSD         string `json:"etf_usd"`
	CryptoUSD      string `json:"crypto_usd"`
	StrategyBTC    string `json:"strategy_btc_after_entry"`
	CustodyBTC     string `json:"custody_btc_after_entry"`
	OptionsFeesUSD string `json:"options_fees_usd"`
	CryptoFeesUSD  string `json:"crypto_fees_usd"`
	TotalFeesUSD   string `json:"round_trip_fees_usd"`
	AccountDragBPS string `json:"account_fee_drag_bps"`
}

type UnlockProbe struct {
	TargetUSD   string `json:"target_usd"`
	StrategyBTC string `json:"strategy_btc"`
	NetUSD      string `json:"net_strategy_usd"`
	FeesUSD     string `json:"fees_usd"`
	Status      string `json:"status"`
}

// Apply the buy minimum before charging a fee. Only net strategy inventory
// counts toward the exit minimum, even if the owner's BTC alone clears it.
func unlockCrypto(target money.Decimal) (net, fees money.Decimal, status string) {
	minimum := money.MustParse(unlockMinimum)
	if target.Cmp(minimum) < 0 {
		return money.Decimal{}, money.Decimal{}, "BELOW_MINIMUM"
	}
	rate := money.Int(unlockCryptoBPS).Quo(scale)
	fees = target.Mul(rate)
	net = target.Sub(fees)
	if net.Cmp(minimum) < 0 {
		return net, fees, "DUST"
	}
	return net, fees.Add(net.Mul(rate)), "MEETS_MINIMUM"
}

// The fixed grid leaves both barbell legs well above the minimum. At a
// flat mark the exit fee applies to the BTC remaining after the entry fee.
func unlockPath(account, optionsBudget, optionsFees money.Decimal) UnlockPath {
	leg := account.Sub(money.MustParse(unlockReserve)).Sub(optionsBudget).Quo(money.Int(2))
	net, cryptoFees, _ := unlockCrypto(leg)
	btc := net.Quo(money.MustParse(unlockBTCMark))
	total := cryptoFees.Add(optionsFees)
	return UnlockPath{
		ETFUSD: leg.String(), CryptoUSD: leg.String(), StrategyBTC: btc.String(),
		CustodyBTC:     btc.Add(money.MustParse(dragFloor)).String(),
		OptionsFeesUSD: optionsFees.String(),
		CryptoFeesUSD:  cryptoFees.String(),
		TotalFeesUSD:   total.String(), AccountDragBPS: total.Mul(scale).Quo(account).String(),
	}
}

func unlockRow(account money.Decimal) UnlockRow {
	gate := "LOCKED_BELOW_2500_USD"
	if account.Cmp(money.MustParse(unlockThreshold)) >= 0 {
		gate = "TIER3_LOCKED"
	}

	// One vertical has two 100-share legs. Reserve both sides' fees
	// before counting whole packages, including below the reference gate.
	capUSD := account.Mul(money.MustParse(unlockCap))
	fees := money.MustParse(unlockFee).Mul(money.Int(4))
	cost := money.MustParse(unlockDebit).Mul(money.Int(100)).Add(fees)
	remaining := capUSD
	var count int64
	for remaining.Cmp(cost) >= 0 {
		remaining = remaining.Sub(cost)
		count++
	}
	budget := capUSD.Sub(remaining)
	return UnlockRow{
		AccountUSD: account.Fixed(2), Gate: gate, LiveOptionsUSD: "0.00",
		CapUSD: capUSD.String(), ContractsPerLeg: count,
		OptionsBudgetUSD: budget.String(), UnusedCapUSD: remaining.String(),
		Barbell:       unlockPath(account, money.Decimal{}, money.Decimal{}),
		WithVerticals: unlockPath(account, budget, fees.Mul(money.Int(count))),
	}
}

// SimulateUnlockSensitivity compares two independent synthetic budgets.
// No account size can authorize live allocation or change the fixture.
func SimulateUnlockSensitivity() UnlockReport {
	mark := money.MustParse(unlockBTCMark)
	r := UnlockReport{
		Schema: "gelt.execsim.unlock_sensitivity.v1", Synthetic: true, Tier3Locked: true,
		ShadowOnly: true, Route: "ROUTE_SHADOW_ONLY", Status: "NOT_QUALIFIED",
		OptionsLiveUnlockUSD: unlockThreshold, LiveAllocated: "0.00",
		OwnerBTCFloor: dragFloor, ReserveUSD: unlockReserve, CapFraction: unlockCap,
		DebitPerShareUSD: unlockDebit, ContractFeeUSD: unlockFee,
		BTCMarkUSD: unlockBTCMark, CryptoFeeBPS: unlockCryptoBPS,
		MinimumUSD: unlockMinimum, MinimumBTC: money.MustParse(unlockMinimum).Quo(mark).String(),
	}
	for _, target := range []string{"9.99", "10.00", "10.02", "10.03"} {
		net, fees, status := unlockCrypto(money.MustParse(target))
		r.Probes = append(r.Probes, UnlockProbe{
			TargetUSD: target, StrategyBTC: net.Quo(mark).String(), NetUSD: net.String(),
			FeesUSD: fees.String(), Status: status,
		})
	}
	for _, account := range []int64{500, 1000, 2500, 5000} {
		r.Rows = append(r.Rows, unlockRow(money.Int(account)))
	}
	return r
}
