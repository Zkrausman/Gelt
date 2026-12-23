// Package strategies exposes the shared strategy contracts and built-in catalog
// alongside daily replay and dynamic evaluation.
package strategies

import "gelt/internal/catalog"

type AIChoiceStrategy = catalog.AIChoiceStrategy

const DefaultAIPrompt = catalog.DefaultAIPrompt

func NewAIChoiceStrategy(prompt string) *AIChoiceStrategy { return catalog.NewAIChoiceStrategy(prompt) }

type AIChoiceCryptoStrategy = catalog.AIChoiceCryptoStrategy

func NewAIChoiceCryptoStrategy(prompt string) *AIChoiceCryptoStrategy {
	return catalog.NewAIChoiceCryptoStrategy(prompt)
}

type BreakoutVolStrategy = catalog.BreakoutVolStrategy

func NewBreakoutVolStrategy() *BreakoutVolStrategy { return catalog.NewBreakoutVolStrategy() }

type Operator = catalog.Operator
type LogicalOperator = catalog.LogicalOperator
type Condition = catalog.Condition
type DynamicStrategyDefinition = catalog.DynamicStrategyDefinition

const OpGreaterThan = catalog.OpGreaterThan
const OpLessThan = catalog.OpLessThan
const OpEquals = catalog.OpEquals
const OpGreaterThanOrEqual = catalog.OpGreaterThanOrEqual
const OpLessThanOrEqual = catalog.OpLessThanOrEqual
const OpNotEquals = catalog.OpNotEquals
const LogOpAnd = catalog.LogOpAnd
const LogOpOr = catalog.LogOpOr

type LongOptionsStrategy = catalog.LongOptionsStrategy

func NewLongOptionsStrategy() *LongOptionsStrategy { return catalog.NewLongOptionsStrategy() }

type MACDStrategy = catalog.MACDStrategy

func NewMACDStrategy() *MACDStrategy { return catalog.NewMACDStrategy() }

type MACDCryptoStrategy = catalog.MACDCryptoStrategy

func NewMACDCryptoStrategy() *MACDCryptoStrategy { return catalog.NewMACDCryptoStrategy() }

type MeanReversionStrategy = catalog.MeanReversionStrategy

func NewMeanReversionStrategy() *MeanReversionStrategy { return catalog.NewMeanReversionStrategy() }

type MeanReversionBBStrategy = catalog.MeanReversionBBStrategy

func NewMeanReversionBBStrategy() *MeanReversionBBStrategy {
	return catalog.NewMeanReversionBBStrategy()
}

type RandomStrategy = catalog.RandomStrategy

func NewRandomStrategy() *RandomStrategy { return catalog.NewRandomStrategy() }

type RandomCryptoStrategy = catalog.RandomCryptoStrategy

func NewRandomCryptoStrategy() *RandomCryptoStrategy { return catalog.NewRandomCryptoStrategy() }

type Registry = catalog.Registry

func NewRegistry() *Registry    { return catalog.NewRegistry() }
func DefaultCatalog() *Registry { return catalog.DefaultCatalog() }

type AssetClass = catalog.AssetClass
type SignalType = catalog.SignalType
type StrategySignal = catalog.StrategySignal
type Strategy = catalog.Strategy

const AssetEquity = catalog.AssetEquity
const AssetCrypto = catalog.AssetCrypto
const AssetOptions = catalog.AssetOptions
const SignalBuy = catalog.SignalBuy
const SignalSell = catalog.SignalSell
const SignalHold = catalog.SignalHold
const SignalAgentReview = catalog.SignalAgentReview

type TrendConfluenceStrategy = catalog.TrendConfluenceStrategy

func NewTrendConfluenceStrategy() *TrendConfluenceStrategy {
	return catalog.NewTrendConfluenceStrategy()
}

type VerticalSpreadStrategy = catalog.VerticalSpreadStrategy

func NewVerticalSpreadStrategy() *VerticalSpreadStrategy { return catalog.NewVerticalSpreadStrategy() }

type VWAPCryptoStrategy = catalog.VWAPCryptoStrategy

func NewVWAPCryptoStrategy() *VWAPCryptoStrategy { return catalog.NewVWAPCryptoStrategy() }

type VWAPReboundStrategy = catalog.VWAPReboundStrategy
type VWAPStrategy = catalog.VWAPStrategy

func NewVWAPReboundStrategy() *VWAPReboundStrategy { return catalog.NewVWAPReboundStrategy() }
func NewVWAPStrategy() *VWAPStrategy               { return catalog.NewVWAPStrategy() }

type ATRChopFilter = catalog.ATRChopFilter

func NewATRChopFilter(thresholdPct float64, period int) *ATRChopFilter {
	return catalog.NewATRChopFilter(thresholdPct, period)
}

func IsVolatilityChop(closes []float64, atrPeriod int, minVolatilityPct float64) bool {
	return catalog.IsVolatilityChop(closes, atrPeriod, minVolatilityPct)
}
