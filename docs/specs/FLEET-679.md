---
ticket: FLEET-679
status: NOT_QUALIFIED
scope: descriptive offline Train+Val
base: 784afa125aeccc0d236cb6426f0b637bf11b43c6
tier3_locked: true
---

# Batch 12 non-momentum bench

Freeze before scoring. No optimization, qualification, trading inference,
paid calls, activation or holdout access. Only this file and
`research/campaigns/batch12_nonmomentum_bench_trainval.py` and
`research/campaigns/test_batch12_nonmomentum_bench_trainval.py` change.

Use unchanged Batch 11 inputs() with its exact manifest and payload pins,
metadata, private modes, finite OHLC, provenance and cutoff checks. Only
trainval-macro-etf-6-1d and trainval-{coinbase,alpaca}-1d-pre20250911.
Never inspect original overlapping or sealed directories. Score 921 UTC
open marks [2023-03-05, 2025-09-11). Prior ETF sessions warm signals only.

## Frozen decisions

Evaluate daily on completed instrument sessions, including the last close
in each SMA. Execute at the next open, break ties lexically and hold one
asset per sleeve. No same-open reentry after a dip exit. No resizing.

- pullback_etf enters only with SPY strictly above SMA200. Rank QQQ, SMH,
  GLD, TLT and XLE by lowest close-to-close 10-session return <= -3%.
  Exit after at least one session on close >= SMA10 or 20 sessions held.
- safe_haven_tlt_gld stays flat at SPY >= SMA100. Otherwise hold the
  strongest positive 60-session return among GLD and TLT, switching at
  the same open if needed. Cash if both are nonpositive.
- crypto_dip_mr ranks BTC/USD and ETH/USD individually above SMA200 by
  deepest close decline >=12% from the highest high of the last 20
  completed days. Exit on close >= SMA20 or a resting 12% stop from
  entry open. A breached opening gap fills at that open. An intraday
  low touching the stop fills at the stop, including on entry day.
  Reflect intraday proceeds at the following mark, record the actual
  exit day and skip the following open for reentry. Stop fills are a
  daily OHLC assumption, not guaranteed prices.

## Accounting and diagnostics

- Use Fraction arithmetic. Standalone $450 cap plus $50 inert cash,
  owner 0.000207247 BTC excluded. ETF 5/5 and crypto 15/25 bp entry/exit
  times 1/2/3. Batch 7 inside-cap buys with $100/$150 floors and $25/$50
  bands. Full exits override bands. Reject gross exits below $10.
  Liquidate at final open. Carry ETF marks across closures.
- Batch 9 open-mark audit counts transitions into <=$425 and >=15%
  peak loss, continuing the descriptive path. Report sides, completed
  trips, crypto annualized and rolling 365-day counts <=25, mean net
  bp/trip on fee-inclusive spend >=150 at 2× and Batch 9 concordance.
- Compare to frozen Batch 9 225/225 + $50 at matching cost and venue,
  both leads for ETFs. Batch 11 exact Pearson on daily simple returns
  and running percentage losses. Decode numerator_hex / sqrt(radicand_hex)
  as signed hexadecimal integers. Flat series undefined. Display truncates
  to six decimals. Strict DD flag uses integer comparison.
- For each venue with positive standalone net and DD correlation <0.45
  at 2×, replay only that diagnostic at 2×. Allocate $150 each to lead
  ETF, lead crypto and candidate, plus $50 inert. No cross-funding or
  scaling of prior results. Crypto stays cash because fees leave less
  than its $150 floor. Report actual sides, return and maximum DD with
  blend minus lead percentage-point deltas. No alternative sizing.
