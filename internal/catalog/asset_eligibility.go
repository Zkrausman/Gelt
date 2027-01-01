package catalog

import "gelt/internal/money"

// OwnerBTCFloor is segregated custody and never contributes to notional or equity.
const OwnerBTCFloor = "0.000207247"

// EligibilityQuery describes a synthetic spot notional or an options capital
// check. For AssetOptions, leave Symbol and NotionalUSD empty. OwnerBTC is
// the segregated balance, separate from the supplied strategy capital.
type EligibilityQuery struct {
	Class            AssetClass
	Symbol           string
	NotionalUSD      money.Decimal
	AccountEquityUSD money.Decimal
	OwnerBTC         money.Decimal
	Tier3Locked      bool
}

type EligibilityCode string

const (
	SpotEligible        EligibilityCode = "spot_eligible_offline"
	OptionsCapitalMet   EligibilityCode = "options_capital_met"
	Tier3LockRequired   EligibilityCode = "tier3_lock_required"
	InvalidAmount       EligibilityCode = "invalid_amount"
	OwnerFloorBreach    EligibilityCode = "owner_btc_floor_breach"
	UnsupportedAsset    EligibilityCode = "unsupported_asset"
	BelowMinimum        EligibilityCode = "below_minimum_notional"
	OptionsCapitalShort EligibilityCode = "options_capital_short"
	OptionsCapitalOnly  EligibilityCode = "options_capital_only"
)

// AssetEligibility reports policy metadata only. Neither positive code
// authorizes execution. Tier3Locked is always true, even on refusal.
type AssetEligibility struct {
	Code           EligibilityCode
	Class          AssetClass
	Session        string
	MinNotionalUSD money.Decimal
	Tier3Locked    bool
}

// CheckAssetEligibility evaluates one offline query without rounding or
// normalizing symbols. A declared class cannot override a symbol's policy.
func CheckAssetEligibility(q EligibilityQuery) AssetEligibility {
	out := AssetEligibility{Tier3Locked: true}
	switch {
	case !q.Tier3Locked:
		out.Code = Tier3LockRequired
	case !q.OwnerBTC.Valid() || !q.NotionalUSD.Valid() || !q.AccountEquityUSD.Valid() ||
		q.NotionalUSD.Sign() < 0 || q.AccountEquityUSD.Sign() < 0:
		out.Code = InvalidAmount
	case q.OwnerBTC.Cmp(money.MustParse(OwnerBTCFloor)) < 0:
		out.Code = OwnerFloorBreach
	case q.Class == AssetOptions:
		out.Class = AssetOptions
		switch {
		case q.Symbol != "" || !q.NotionalUSD.IsZero():
			out.Code = OptionsCapitalOnly
		case q.AccountEquityUSD.Cmp(money.Int(2500)) < 0:
			out.Code = OptionsCapitalShort
		default:
			out.Code = OptionsCapitalMet
		}
	default:
		switch q.Symbol {
		case "XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY",
			"GLD", "IEF", "TLT", "QQQ", "SMH", "SPY", "BIL", "SGOV":
			out.Class, out.Session, out.MinNotionalUSD = AssetEquity, "NYSE", money.Int(1)
		case "BTC/USD", "ETH/USD":
			out.Class, out.Session, out.MinNotionalUSD = AssetCrypto, "24/7", money.Int(10)
		default:
			out.Code = UnsupportedAsset
			return out
		}
		switch {
		case q.Class != out.Class:
			out.Code = UnsupportedAsset
		case q.NotionalUSD.Cmp(out.MinNotionalUSD) < 0:
			out.Code = BelowMinimum
		default:
			out.Code = SpotEligible
		}
	}
	return out
}
