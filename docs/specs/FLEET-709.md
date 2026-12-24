---
ticket: FLEET-709
base: 5364d4a3ab17459e0542004e627c3170068d45a8
scope: Train+Val
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Batch 20 · Combined SPY scaling

## Frozen protocol

Use the Batch 11 pinned pre20250911 Coinbase and Alpaca BTC/ETH and
Macro-6 ETF Train+Val inputs only. Authenticate manifests, bounds and
payloads with the existing loader. Validate all timestamps against the
pinned session calendar and 921 common opens, 2023-03-05 to 2025-09-10
UTC inclusive. No Holdout access, input overrides, network, orders,
optimization, owner BTC or activation. Exact fractions.Fraction arithmetic.

- Compare the Batch 10 phase-zero macro6_120 plus uncapped 55/20 lead,
  the Batch 18 crypto_55_20_volcap plus macro6_lowvol_60 reference and
  the same pair with Batch 19 SPY scaling. Hold two independent $225
  sleeves plus $50 idle. Use only free sleeve cash, no replenishment,
  transfer or reserve financing. Model taker fills on both sides at
  25 bp crypto and 5 bp ETF, multiplied by 1, 2 or 3 on both venues.
  This reprices the historical rules. Maker fills are excluded.
- Decide from completed closes. Fill at next open or one further open
  of that market, delaying ETF name and weight together. Begin flat,
  carry marks over ETF closures and liquidate on the last open.
  Count funded positions including rotations separately from additions.
  Apply $150/$100 crypto/ETF buy floors and strict $50/$25 deadbands
  inside fee-inclusive budgets. Full exits bypass bands, $10 minimum.
  Resize continuing positions only on ETF weight changes per Batch 19.
  Check scaled center against zero deadbands with floors still enforced.
- Cross the Batch 18 grid (paired 44/16, 55/20, 66/24 channels ×
  320/400/480 bp entry cap × 96/120/144 gain × 16/20/24 volatility
  sessions) with SPY percentiles (85,90,95) × (97,99). Use 20 completed
  SPY session return population variance and nearest ranks of 252
  strictly earlier observations. Strict exceedance gives half or,
  above the upper threshold, quarter budget. Default full until ready.
  At $225 a quarter target fails the floor and means cash. Exclude only
  55/20, 400, 120, 20, 90, 99 from 485-neighbor pass fractions.
- Score net return after fees, peak drawdown and distinct episodes at
  equity <= $425 and drawdown >= 15%. Continue the diagnostic path after
  breaches. Require both counts zero and DD strictly below 10% or 15%
  by case and jointly across 12 cases. Publish every setting, no winner.
- For each of the three central books slice the continuous path daily
  into overlapping six-calendar-month windows (clamp month ends).
  Carry holdings and cash, reset only the local peak and episode flags.
  Report worst net and DD separately, earliest tie. No new starts.

## Completion

The protocol above was written before scoring. Its SHA-256 through
the newline after “No new starts.” is
`9aa4da8fe6ab2286b291c613fbe8220a80d371d22db0cc663e1d893b7a191445`.

SPY scaling lowered return in all 12 cases without lowering maximum
drawdown. At 2×, zero extra lag, scaled Coinbase net was 83.061601%
and DD 7.690409%. Alpaca net was 87.499153% and DD 7.732495%. All
three central books avoided both breakers throughout. Their 737 rolling
slices per case also had no episodes. The center had five ETF additions,
five trims and 29 below-floor ETF targets per case. Neither band bound.

Across all 12 stresses, 226 of 485 neighbors met the strict 10% test
and 470 met the 15% test. The worst reached 16.932719% DD. Reject
the scaled combination as an improvement over the unscaled reference.
This reuses Train+Val dates, with simulated fills and no qualification.

### Files and verification

- `research/campaigns/batch20_spyscale_barbell_plateau_trainval.py`
  and `research/campaigns/test_batch20_spyscale_barbell_plateau_trainval.py`
  implement the CLI, Markdown renderer, synthetic and artifact checks.
- `research/agent_discover/intake_cards.py` and
  `research/agent_discover/test_intake_cards.py` cover Batch 20
  dedupe without changing intake thresholds.
- This spec, the [ledger](../research/HYPOTHESIS_LEDGER.md),
  [comparison](../research/batch20-spyscale-barbell-plateau.md)
  and [aggregate grid](../research/batch20-spyscale-barbell-plateau.json)
  complete the eight files. No private bars are included.

```sh
python3 -m unittest research.campaigns.test_batch20_spyscale_barbell_plateau_trainval research.agent_discover.test_intake_cards -v
python3 -m research.campaigns.batch20_spyscale_barbell_plateau_trainval
```

24 tests passed plus 21 Batch 18/19 regressions. The CLI rejected
arguments before loading and produced byte-identical JSON on replay,
SHA-256 `2cfd64b9f65d2b2b51eb60560845ffd5616105c295d15204312d22e27dea013c`.
The renderer reproduced the Markdown from that JSON. All 5,832 grid
rows were checked for the joint pass counts. The unscaled ETF marks
matched Batch 14. At lag zero, scaled ETF marks and crypto final
balances and entry counts reconciled to Batch 19.
