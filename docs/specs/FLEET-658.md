---
ticket: FLEET-658
status: NOT_QUALIFIED
scope: offline Train+Validation only
---

# Batch 7 barbell

Files are this spec, `research/campaigns/batch7_barbell_trainval.py` and
`research/campaigns/test_batch7_barbell_trainval.py`.

## Frozen before scoring

Two hypotheses, one specification each. No search or tuning. Start validation
in cash with training used only for warm-up. Decide from completed closes,
model fractional execution at the next daily open, mark at each open and
liquidate at the final open. Never use the terminal close. Keep $50 of $500
untouched. Give each independent sleeve $225 including entry costs, never
replenish losses from outside the sleeve. Also show standalone $450 scenarios
separately. Report returns and drawdowns on each initial sleeve budget.
Do not combine different sample windows into a portfolio return.

* A, IEX adjustment=all, 2024-07-23 warm-up, [2026-01-05, 2026-07-01).
  Persistent cross-asset momentum may rotate into defensive assets during
  risk weakness. Every fifth session starting at validation open choose the
  strongest strictly positive 20-session close return among IBIT, ETHA, QQQ,
  SMH, GLD, TLT, XLE, else cash. SPY is a buy-and-hold comparator only.
  Charge 5/10/15 bps each side. Limit 60 switches per year.
* B, UTC daily, 2023-03-05 warm-up, [2025-06-15, 2026-03-20).
  Persistent crypto trends may outlast high execution costs. When flat buy
  the strongest BTC/USD or ETH/USD close breakout above the preceding 55
  closes by relative excess. Hold until a close below the preceding 20
  closes, then exit to cash. No same-open reversal. Model 15 bps maker-first
  entry and 25 bps emergency taker exit at 1/2/3x. Limit 30 round trips/year
  and require mean net completed trade at least 150 bps at 2x.
* Lexical tie breaks. No resizing while held. Require proposed buy notional
  at least $100/$150 and outside $25/$50 per-asset deadband for A/B.
  Always permit full exits. Count replacements once and include cash
  transitions for A. Check annualized elapsed time and rolling 365 days.
  Require positive net and mean trade at all stresses. Compare Coinbase
  with independent Alpaca replay using factory active signal and daily net
  concordance thresholds plus per-coin adjacent close returns. Require 160
  common clean return days. Report base open drawdown level Pearson correlation
  only on common dates. No qualification, promotion or execution.

## Local evidence

Preregistered at `a44eaf2ab15b0be785ba29ca1c8da3a53f0156f3`. The CLI
takes no location overrides. It opens only the three specified Train+Val
directories under `/home/zack/.local/share/gelt-datalake`, checking the
independent manifest and source pins in PINS, ETF calendar pin, dedicated
inventory, every payload digest and timestamp range. The crypto source
identity is an attestation inside the pinned manifest. No parent candles
were accessed. The generic factory projection gate is unchanged.

* trainval-etf-8-1d contained 486 synchronized sessions across eight ETFs.
* trainval-coinbase-1d contained 1,111 observations per coin.
* trainval-alpaca-1d contained 1,111 observations each except SOL at 693
  (418 missing). SOL is shadow research only. AVAX, LINK and LTC were
  also excluded from both investment and concordance.

One socket-disabled local run took 0.835 s. Aggregate stdout SHA-256 was
`2d9c10e05262845e996f623071baa9c8e21eae85d99066a2f4306093da5e7a0f`.
Both sizes yielded identical normalized results. Gross turnover is the sum
of both sides' notionals divided by initial budget. Fee drag is total fees
as a percentage of that budget. Each cell lists 1x / 2x / 3x.

| Sleeve | Net % | Gross turnover × | Fees % | Max drawdown % | Mean net bps/trip |
|---|---|---|---|---|---|
| A | 60.15 / 59.19 / 58.24 | 18.60 / 18.59 / 18.58 | 0.93 / 1.86 / 2.79 | 13.60 / 13.63 / 13.65 | 668 / 658 / 647 |
| SPY | 8.45 / 8.34 / 8.24 | 2.08 / 2.08 / 2.08 | 0.10 / 0.21 / 0.31 | 8.08 / 8.08 / 8.08 | 845 / 834 / 824 |
| B Coinbase | 19.42 / 18.15 / 16.87 | 6.20 / 6.19 / 6.18 | 1.25 / 2.50 / 3.74 | 26.91 / 27.58 / 28.25 | 647 / 605 / 562 |
| B Alpaca | 19.67 / 18.39 / 17.12 | 6.20 / 6.19 / 6.18 | 1.25 / 2.50 / 3.74 | 26.77 / 27.44 / 28.11 | 656 / 613 / 571 |

A completed nine trips and ten switches (20.74 annualized, rolling max
10). B completed three trips on each venue (3.95 annualized, rolling max
3). The 2x sample mean exceeded 150 bps but three trades cannot establish
future expectancy. Modeled maker fills, adjusted open prices, fractional
sizes, fees and liquidity remain unverified. Open-only marks omit intraday
drawdowns. Daily net returns include entry cost in the first interval and
liquidation in the last. A and Coinbase B drawdown levels correlated
+0.39342 over 52 shared dates only. These date labels span different trading
clocks and peak histories. This small, serially dependent intersection
cannot establish diversification.

**Venue concordance failed.** On 277 mutually observed adjacent UTC
validation intervals, close return correlations were 0.999920 BTC and
0.999948 ETH. Active position agreement was 100% and base daily net
correlation was 0.999776. All three secondary daily means were positive.
Only six sides were observed against the factory minimum of 15. No
interpolation, gap bridging or expansion of the universe. ETF venue
concordance is unavailable with one feed. No missing primitive was
demonstrated and no missing_primitives.jsonl receipt is warranted. The
limitation is sparse completed trades. No reranking or follow-up tuning.

## Verification

Run from the repository root with socket events disabled by a Python audit
hook. Tests use temporary invented data. The last command is the empirical
entry point, recorded here for reproducibility.

```sh
python3 -m unittest research/campaigns/test_batch7_barbell_trainval.py
python3 -m unittest discover -s research/factory -p 'test_*.py'
python3 -m research.campaigns.batch7_barbell_trainval
```

Tier 3 remains locked. The 0.000207247 BTC owner floor is outside the
simulation. Paid LLM spend was $0. No sealed observations, account,
broker, credential, actual fill, raw export, activation or promotion.
