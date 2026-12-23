---
ticket: FLEET-683
status: NOT_QUALIFIED
scope: descriptive offline Train+Val
base: 19cda0dbfe6b51a10ca7ad83c6c2c8972ad8dd83
tier3_locked: true
---

# Batch 14 defensive ETF rotations

Freeze before scoring. Only this report and
`research/campaigns/batch14_defensive_crisis_etf_trainval.py` and
`research/campaigns/test_batch14_defensive_crisis_etf_trainval.py` change.
No tuning, selection, qualification, holdout, overlapping directories,
raw bar publication, spending or activation. The lead stays locked.

## Protocol

Use Batch 11 inputs() unchanged. Require the Batch 8 Macro-6 manifest
and session pins and both pre20250911 venue pins and payloads. Validate
headers, private modes, provenance, exact finite OHLC and dates before
simulation. Only the three directories in the input receipts are eligible.
The socket-disabled CLI has no data overrides.

Evaluate every trading session as in Batch 12. Use only prior completed
closes, fractional units and next opens. Repeat with one additional ETF
session of delay for both exits and entries. Never carry signals across
window starts. Cash until enough history. Final open always liquidates.
Break ties lexically. Follow the Batch 8 Macro-6 universe with SPY as
filter only and QQQ, SMH, GLD, TLT, XLE eligible for the two macro rules.

- defensive_regime_gld_tlt_xle requires SPY strictly below its trailing
  200-close mean. Hold the highest strictly positive 60-session return
  among GLD, TLT and XLE. Otherwise cash.
- macro6_dual_60_120 requires both 60- and 120-session returns strictly
  positive. Pick the highest 120-session return or cash.
- macro6_lowvol_60 ranks strictly positive 120-session returns divided
  by 20-session realized volatility. Use population variance of the
  last 20 daily simple returns and compare squared scores exactly.
  Exclude undefined zero-volatility scores. Cash if none eligible.
- Batch 9 inside-cap sizing, $100 ETF entry floor and $25 deadband.
  No same-name resizing, no cross-funding. ETF 5/10/15 bp each way
  at 1/2/3×. Hold at least one session. Full exits override bands and
  reject gross exits below $10. Count each executed change once including
  cash transitions and terminal exit. As in Batch 8, screen both annualized
  and maximum rolling 365-day switches <=60. Report breaches without
  modifying the signal. Annualize over eligible open-to-open intervals.
- Full history [2020-07-27, 2025-09-11) includes cash warmup. Compare
  $450 standalone and $225 ETF sleeve in $500 accounts with remaining
  cash inert. Report sleeve-only and account metrics separately. Measure
  2022 P&L from prior year-end without resetting holdings. Annual DD starts
  at that opening equity. Count $425 and 15% peak episodes continuously
  without halting, as in Batch 9. Carry marks through exchange closures.
- Separately start flat on [2023-03-05, 2025-09-11), using ETF history
  for signals only. Compare standalone and diagnostic (replace the ETF
  leg with the $225 candidate, retain unchanged $225 crypto and $50 cash)
  against same-cost, same-venue Batch 9 225/225 + $50. Only the candidate
  is delayed. Use Batch 11 exact Pearson on daily simple returns and
  continuous drawdown levels. Flag strict DD correlation <0.45. Flat
  correlations are undefined. Store signed numerator_hex divided by
  sqrt(radicand_hex). Percent and correlation displays truncate toward
  zero to six decimals. All calculations use Fraction or integers.

## Completion evidence

Rules frozen at `11535f0`. First eligible opens were 2021-05-12 for
Regime and 2021-01-19 for Dual and Low vol, each one session later with
lag. All of 2022 was eligible. All 72 ETF paths met both turnover limits,
with zero refused entries and zero dust. All three standalone variants
had positive 2022 P&L but exceeded 15% drawdown in 2022 at $450, 2× and
normal timing. On the common window all three standalone variants had
DD correlation below 0.45 on both venues under those conditions. No
replacement account met that threshold at any stress or lag.

Seven tests passed with
`python3 -m unittest research/campaigns/test_batch14_defensive_crisis_etf_trainval.py`.
The socket-disabled `python3 -m research.campaigns.batch14_defensive_crisis_etf_trainval`
exited 0 under the shared lock. Aggregate JSON (27,309,628 bytes) SHA-256
`357e1dbf7861cd656cfd2d02d81eff208d0b543b28215aaff1d8b84e1a5c48bd`.
The inputs and six lead audits matched saved Batch 13 evidence. Checked
144 correlation displays, 72 DD flags, both switch limits and lag deltas
against the exact JSON. No raw bars in Git. Descriptive Train+Val only.

## Full Macro-6 history

Regime = defensive_regime_gld_tlt_xle, Dual = macro6_dual_60_120,
Low vol = macro6_lowvol_60. All returns and drawdowns are percentages.
Tables truncate toward zero. JSON retains exact fractions and signed
radicals. Lag is extra ETF sessions. H/P counts $425 and 15% peak episodes.
SW shows total / annualized / rolling 365-day maximum switches. A trailing
× marks a turnover failure. Δ shows lag minus normal net / DD in points.
Both caps are shown on $500 with unused cash idle. 2022 P&L is in dollars.
The final column gives the number of switches in 2022.

| Rule | Cap | Cost × | Lag | Sides | SW | Net | DD | H/P | Δ net / DD | 2022 P&L | 2022 net | 2022 DD | 2022 SW |
|---|---:|---:|---:|---:|---|---:|---:|---|---|---:|---:|---:|---:|
|Regime|450|1|0|54|46 / 10.6 / 36|15.95|31.80|0/9|—|38.64|7.72|31.80|31|
|Regime|450|1|1|54|46 / 10.6 / 36|25.79|25.96|0/1|9.84 / -5.84|81.80|16.36|25.96|31|
|Regime|450|2|0|54|46 / 10.6 / 36|13.38|32.45|1/4|—|29.67|5.93|32.45|31|
|Regime|450|2|1|54|46 / 10.6 / 36|23.03|26.72|0/1|9.64 / -5.73|71.86|14.37|26.72|31|
|Regime|450|3|0|54|46 / 10.6 / 36|10.82|33.10|1/4|—|20.76|4.15|33.10|31|
|Regime|450|3|1|54|46 / 10.6 / 36|20.27|27.49|0/1|9.44 / -5.60|61.96|12.39|27.49|31|
|Regime|225|1|0|54|46 / 10.6 / 36|7.97|17.70|0/2|—|19.32|3.86|17.70|31|
|Regime|225|1|1|54|46 / 10.6 / 36|12.89|14.59|0/0|4.92 / -3.11|40.90|8.18|14.59|31|
|Regime|225|2|0|54|46 / 10.6 / 36|6.69|18.04|0/3|—|14.83|2.96|18.04|31|
|Regime|225|2|1|54|46 / 10.6 / 36|11.51|15.00|0/1|4.82 / -3.04|35.93|7.18|15.00|31|
|Regime|225|3|0|54|46 / 10.6 / 36|5.41|18.37|0/3|—|10.38|2.07|18.37|31|
|Regime|225|3|1|54|46 / 10.6 / 36|10.13|15.41|0/1|4.72 / -2.96|30.98|6.19|15.41|31|
|Dual|450|1|0|176|99 / 21.3 / 43|79.59|23.97|0/15|—|79.52|12.89|23.97|17|
|Dual|450|1|1|176|99 / 21.3 / 43|80.45|25.44|0/8|0.86 / 1.46|73.34|12.18|25.44|17|
|Dual|450|2|0|176|99 / 21.3 / 43|71.59|25.42|0/18|—|75.36|12.32|24.50|17|
|Dual|450|2|1|176|99 / 21.3 / 43|72.41|25.99|0/9|0.81 / 0.57|69.18|11.59|25.99|17|
|Dual|450|3|0|176|99 / 21.3 / 43|63.60|27.90|0/18|—|71.19|11.74|25.04|17|
|Dual|450|3|1|176|99 / 21.3 / 43|64.38|26.55|0/12|0.77 / -1.34|65.03|11.00|26.55|17|
|Dual|225|1|0|176|99 / 21.3 / 43|39.79|15.07|0/2|—|39.76|7.12|15.07|17|
|Dual|225|1|1|176|99 / 21.3 / 43|40.22|15.91|0/2|0.43 / 0.84|36.67|6.65|15.91|17|
|Dual|225|2|0|176|99 / 21.3 / 43|35.79|15.94|0/8|—|37.68|6.77|15.37|17|
|Dual|225|2|1|176|99 / 21.3 / 43|36.20|16.22|0/2|0.40 / 0.27|34.59|6.30|16.22|17|
|Dual|225|3|0|176|99 / 21.3 / 43|31.80|17.45|0/12|—|35.59|6.43|15.66|17|
|Dual|225|3|1|176|99 / 21.3 / 43|32.19|16.52|0/3|0.38 / -0.93|32.51|5.95|16.52|17|
|Low vol|450|1|0|144|75 / 16.1 / 27|121.57|22.58|0/6|—|173.55|29.33|22.58|5|
|Low vol|450|1|1|144|75 / 16.1 / 27|106.31|22.95|0/13|-15.25 / 0.37|142.65|24.58|22.94|5|
|Low vol|450|2|0|144|75 / 16.1 / 27|114.97|22.72|0/6|—|172.01|29.33|22.72|5|
|Low vol|450|2|1|144|75 / 16.1 / 27|99.73|24.03|0/10|-15.24 / 1.31|141.14|24.54|23.09|5|
|Low vol|450|3|0|144|75 / 16.1 / 27|108.38|22.86|0/11|—|170.46|29.33|22.86|5|
|Low vol|450|3|1|144|75 / 16.1 / 27|93.15|25.12|0/8|-15.22 / 2.26|139.63|24.50|23.24|5|
|Low vol|225|1|0|144|75 / 16.1 / 27|60.78|14.38|0/0|—|86.77|15.89|14.38|5|
|Low vol|225|1|1|144|75 / 16.1 / 27|53.15|14.35|0/0|-7.62 / -0.02|71.32|13.20|14.33|5|
|Low vol|225|2|0|144|75 / 16.1 / 27|57.48|14.43|0/0|—|86.00|15.83|14.43|5|
|Low vol|225|2|1|144|75 / 16.1 / 27|49.86|14.98|0/0|-7.62 / 0.55|70.57|13.12|14.39|5|
|Low vol|225|3|0|144|75 / 16.1 / 27|54.19|14.49|0/0|—|85.23|15.76|14.49|5|
|Low vol|225|3|1|144|75 / 16.1 / 27|46.57|15.62|0/1|-7.61 / 1.13|69.81|13.05|14.45|5|

## Common window

CB = Coinbase and AP = Alpaca. An asterisk flags DD correlation strictly
below 0.45 before display truncation. Correlations compare each account
against its same-cost lead. Sides and switches cover the ETF only.

### Standalone $450 plus $50 reserve

| Rule | Cost × | Lag | Sides | SW | Net | DD | H/P | Δ net / DD | CB daily | CB DD | AP daily | AP DD |
|---|---:|---:|---:|---|---:|---:|---|---|---:|---:|---:|---:|
|Regime|1|0|10|10 / 3.9 / 6|11.18|5.50|0/0|—|0.1062|-0.0815 *|0.1047|-0.0675 *|
|Regime|1|1|10|10 / 3.9 / 6|9.09|6.55|0/0|-2.09 / 1.04|0.0945|-0.0851 *|0.0929|-0.0702 *|
|Regime|2|0|10|10 / 3.9 / 6|10.72|5.52|0/0|—|0.1064|-0.0807 *|0.1049|-0.0678 *|
|Regime|2|1|10|10 / 3.9 / 6|8.63|6.61|0/0|-2.09 / 1.08|0.0948|-0.0845 *|0.0931|-0.0704 *|
|Regime|3|0|10|10 / 3.9 / 6|10.26|5.54|0/0|—|0.1066|-0.0799 *|0.1049|-0.0680 *|
|Regime|3|1|10|10 / 3.9 / 6|8.17|6.67|0/0|-2.09 / 1.13|0.0950|-0.0839 *|0.0933|-0.0706 *|
|Dual|1|0|120|63 / 25.0 / 36|45.91|22.39|0/6|—|0.5830|0.4582|0.5830|0.3950 *|
|Dual|1|1|120|63 / 25.0 / 36|45.99|25.04|0/4|0.08 / 2.64|0.5648|0.4473 *|0.5623|0.3660 *|
|Dual|2|0|120|63 / 25.0 / 36|40.17|22.92|0/7|—|0.5824|0.4368 *|0.5824|0.3702 *|
|Dual|2|1|120|63 / 25.0 / 36|40.39|25.55|0/12|0.22 / 2.63|0.5631|0.4334 *|0.5605|0.3473 *|
|Dual|3|0|120|63 / 25.0 / 36|33.53|23.89|0/7|—|0.5812|0.4119 *|0.5811|0.3433 *|
|Dual|3|1|120|63 / 25.0 / 36|34.77|26.09|0/5|1.23 / 2.19|0.5612|0.4196 *|0.5584|0.3291 *|
|Low vol|1|0|104|53 / 21.0 / 25|65.12|12.13|0/0|—|0.5226|0.2034 *|0.5241|0.2678 *|
|Low vol|1|1|104|53 / 21.0 / 25|65.48|11.34|0/0|0.35 / -0.78|0.5353|0.2271 *|0.5370|0.2700 *|
|Low vol|2|0|104|53 / 21.0 / 25|60.27|12.61|0/0|—|0.5202|0.1880 *|0.5217|0.2547 *|
|Low vol|2|1|104|53 / 21.0 / 25|60.71|11.81|0/0|0.43 / -0.80|0.5342|0.2189 *|0.5359|0.2536 *|
|Low vol|3|0|104|53 / 21.0 / 25|55.44|13.09|0/0|—|0.5176|0.1781 *|0.5190|0.2418 *|
|Low vol|3|1|104|53 / 21.0 / 25|55.94|12.27|0/0|0.50 / -0.81|0.5328|0.2114 *|0.5346|0.2357 *|

### $225 ETF replacement plus $225 crypto and $50 reserve

| Rule | Venue | Cost × | Lag | Sides | SW | Net | DD | H/P | Δ net / DD | Daily | DD r |
|---|---|---:|---:|---:|---|---:|---:|---|---|---:|---:|
|Regime|alpaca|1|0|10|10 / 3.9 / 6|72.71|9.53|0/0|—|0.8145|0.6579|
|Regime|coinbase|1|0|10|10 / 3.9 / 6|68.55|9.53|0/0|—|0.8169|0.6490|
|Regime|alpaca|1|1|10|10 / 3.9 / 6|71.66|9.50|0/0|-1.04 / -0.02|0.8123|0.6541|
|Regime|coinbase|1|1|10|10 / 3.9 / 6|67.50|9.50|0/0|-1.04 / -0.02|0.8148|0.6423|
|Regime|alpaca|2|0|10|10 / 3.9 / 6|70.51|9.95|0/0|—|0.8148|0.6592|
|Regime|coinbase|2|0|10|10 / 3.9 / 6|66.19|9.96|0/0|—|0.8173|0.6521|
|Regime|alpaca|2|1|10|10 / 3.9 / 6|69.47|9.93|0/0|-1.04 / -0.02|0.8126|0.6554|
|Regime|coinbase|2|1|10|10 / 3.9 / 6|65.14|9.93|0/0|-1.04 / -0.02|0.8151|0.6445|
|Regime|alpaca|3|0|10|10 / 3.9 / 6|68.33|10.38|0/0|—|0.8152|0.6600|
|Regime|coinbase|3|0|10|10 / 3.9 / 6|63.84|10.38|0/0|—|0.8178|0.6546|
|Regime|alpaca|3|1|10|10 / 3.9 / 6|67.28|10.36|0/0|-1.04 / -0.02|0.8129|0.6563|
|Regime|coinbase|3|1|10|10 / 3.9 / 6|62.79|10.36|0/0|-1.04 / -0.02|0.8155|0.6458|
|Dual|alpaca|1|0|120|63 / 25.0 / 36|90.08|12.05|0/0|—|0.9783|0.9616|
|Dual|coinbase|1|0|120|63 / 25.0 / 36|85.91|12.04|0/0|—|0.9785|0.9613|
|Dual|alpaca|1|1|120|63 / 25.0 / 36|90.12|12.78|0/0|0.04 / 0.73|0.9711|0.9574|
|Dual|coinbase|1|1|120|63 / 25.0 / 36|85.95|12.78|0/0|0.04 / 0.73|0.9714|0.9571|
|Dual|alpaca|2|0|120|63 / 25.0 / 36|85.24|12.87|0/0|—|0.9780|0.9540|
|Dual|coinbase|2|0|120|63 / 25.0 / 36|80.91|12.86|0/0|—|0.9782|0.9540|
|Dual|alpaca|2|1|120|63 / 25.0 / 36|85.35|13.00|0/0|0.11 / 0.13|0.9708|0.9589|
|Dual|coinbase|2|1|120|63 / 25.0 / 36|81.02|12.99|0/0|0.11 / 0.13|0.9711|0.9588|
|Dual|alpaca|3|0|120|63 / 25.0 / 36|79.96|13.69|0/0|—|0.9775|0.9424|
|Dual|coinbase|3|0|120|63 / 25.0 / 36|75.47|13.68|0/0|—|0.9776|0.9425|
|Dual|alpaca|3|1|120|63 / 25.0 / 36|80.58|13.22|0/0|0.61 / -0.46|0.9704|0.9586|
|Dual|coinbase|3|1|120|63 / 25.0 / 36|76.09|13.22|0/0|0.61 / -0.46|0.9707|0.9585|
|Low vol|alpaca|1|0|104|53 / 21.0 / 25|99.68|7.54|0/0|—|0.9357|0.5345|
|Low vol|coinbase|1|0|104|53 / 21.0 / 25|95.52|7.50|0/0|—|0.9365|0.5219|
|Low vol|alpaca|1|1|104|53 / 21.0 / 25|99.86|7.57|0/0|0.17 / 0.02|0.9409|0.5265|
|Low vol|coinbase|1|1|104|53 / 21.0 / 25|95.69|7.53|0/0|0.17 / 0.02|0.9416|0.5191|
|Low vol|alpaca|2|0|104|53 / 21.0 / 25|95.29|7.72|0/0|—|0.9352|0.5643|
|Low vol|coinbase|2|0|104|53 / 21.0 / 25|90.96|7.68|0/0|—|0.9360|0.5488|
|Low vol|alpaca|2|1|104|53 / 21.0 / 25|95.51|7.77|0/0|0.21 / 0.05|0.9407|0.5286|
|Low vol|coinbase|2|1|104|53 / 21.0 / 25|91.18|7.73|0/0|0.21 / 0.05|0.9415|0.5225|
|Low vol|alpaca|3|0|104|53 / 21.0 / 25|90.92|7.90|0/0|—|0.9346|0.5940|
|Low vol|coinbase|3|0|104|53 / 21.0 / 25|86.43|7.85|0/0|—|0.9355|0.5800|
|Low vol|alpaca|3|1|104|53 / 21.0 / 25|91.17|7.98|0/0|0.25 / 0.08|0.9404|0.5315|
|Low vol|coinbase|3|1|104|53 / 21.0 / 25|86.68|7.94|0/0|0.25 / 0.08|0.9412|0.5269|

### Locked lead

| Cost × | Venue | Net | DD | H/P |
|---|---|---:|---:|---|
|1|alpaca|107.04|10.48|0/0|
|1|coinbase|102.87|10.48|0/0|
|2|alpaca|104.18|10.59|0/0|
|2|coinbase|99.85|10.59|0/0|
|3|alpaca|101.33|10.70|0/0|
|3|coinbase|96.83|10.70|0/0|

## Input receipts

| Directory | Object | SHA-256 |
|---|---|---|
|`trainval-alpaca-1d-pre20250911`|manifest|`af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07`|
|`trainval-alpaca-1d-pre20250911`|BTC/USD|`95eae46296d94f13b502e3a7f0683f721620631582bba431aae44c74f5b8f9d8`|
|`trainval-alpaca-1d-pre20250911`|ETH/USD|`b75d587e3216ae5d890131bff4b8322424271389efb9c21df13a65748407e085`|
|`trainval-coinbase-1d-pre20250911`|manifest|`ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733`|
|`trainval-coinbase-1d-pre20250911`|BTC/USD|`57ccef409a64235891e052459dbe2a8d82ab263555d9671b78d44fb3ff7f7a6a`|
|`trainval-coinbase-1d-pre20250911`|ETH/USD|`f3dd92cc859d4008c97677435c5578faeeaef6055b48781a026c225797e3992a`|
|`trainval-macro-etf-6-1d`|manifest|`165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf`|
