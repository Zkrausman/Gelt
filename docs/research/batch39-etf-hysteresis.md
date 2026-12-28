# Batch 39 · Does waiting to switch ETFs pay for itself?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**Waiting five sessions reduced turnover and improved Train+Val returns
at every cost tier on both venues. It also gave up most of the 2022
gain.** These four preregistered comparisons describe historical paths.
They grant no promotion or activation authority.

At 2× costs, the joint rule reduced direct ETF rotations from 50 to 22
and saved $10.86 on Coinbase and $10.87 on Alpaca in ETF fees. Net
return increased 3.85 and 2.44 percentage points, respectively. The
five-session hold alone produced lower drawdown and higher Calmar than
the joint rule on both venues. Applying just the score margin saved more
than $9 per venue but reduced net returns on both. Timing and the size
of subsequent positions matter alongside the direct trading costs.

The 2022 ETF-only stress saw just one direct rotation under every rule.
At 2× the joint rule saved $0.10 in fees but returned 0.56% against
6.99% for daily switching. No breaker tripped in any of the 36 runs.
The two Train+Val venues share the same ETF history.

## Matched comparisons

Switches count all ETF holding changes, including entry and exit through
cash, as in the frozen core. Rotations count only ETF-to-ETF changes.
Fees include all ETF sides. Net, maximum drawdown and annualized Calmar
describe the entire $500 account. Parentheses show differences from
the daily control in the same window, venue and cost tier. Differences
in percentages are percentage points. Values are rounded independently.

The [exact results](batch39-etf-hysteresis.json) store monetary amounts,
percentages and Calmar as decimal or rational strings. See the
[protocol and parity checks](../specs/FLEET-809.md) for the 30-place
annual growth convention, session counts and tape pins. The ETF-only
year resets separately from the 2023-03-05 through 2025-09-10 window.

| Window or venue | Cost | Rule | Switches | Rotations | ETF fees $ | Net % | Max DD % | Calmar | Trips |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|
| 2022 | 1× | baseline_1d | 17 | 1 | 2.04351 | 7.40140 | 3.28163 | 2.25540 | 0 |
| 2022 | 1× | min_hold_5d | 17 (+0) | 1 (+0) | 1.99294 (-0.05057) | 0.96739 (-6.43401) | 3.81473 (+0.53310) | 0.25359 (-2.00181) | 0 (+0) |
| 2022 | 1× | score_margin_25pct | 17 (+0) | 1 (+0) | 2.03766 (-0.00585) | 5.11126 (-2.29014) | 3.35074 (+0.06910) | 1.52541 (-0.72999) | 0 (+0) |
| 2022 | 1× | min_hold_5d_margin_25pct | 17 (+0) | 1 (+0) | 1.99294 (-0.05057) | 0.96739 (-6.43401) | 3.81473 (+0.53310) | 0.25359 (-2.00181) | 0 (+0) |
| 2022 | 2× | baseline_1d | 17 | 1 | 4.08499 | 6.98920 | 3.36925 | 2.07441 | 0 |
| 2022 | 2× | min_hold_5d | 17 (+0) | 1 (+0) | 3.98125 (-0.10374) | 0.55543 (-6.43377) | 3.89669 (+0.52744) | 0.14254 (-1.93187) | 0 (+0) |
| 2022 | 2× | score_margin_25pct | 17 (+0) | 1 (+0) | 4.07284 (-0.01215) | 4.70063 (-2.28857) | 3.44036 (+0.07111) | 1.36632 (-0.70809) | 0 (+0) |
| 2022 | 2× | min_hold_5d_margin_25pct | 17 (+0) | 1 (+0) | 3.98125 (-0.10374) | 0.55543 (-6.43377) | 3.89669 (+0.52744) | 0.14254 (-1.93187) | 0 (+0) |
| 2022 | 3× | baseline_1d | 17 | 1 | 6.12442 | 6.57742 | 3.45729 | 1.90248 | 0 |
| 2022 | 3× | min_hold_5d | 17 (+0) | 1 (+0) | 5.96494 (-0.15948) | 0.14444 (-6.43297) | 3.97844 (+0.52115) | 0.03631 (-1.86617) | 0 (+0) |
| 2022 | 3× | score_margin_25pct | 17 (+0) | 1 (+0) | 6.10553 (-0.01889) | 4.29051 (-2.28691) | 3.53043 (+0.07314) | 1.21529 (-0.68718) | 0 (+0) |
| 2022 | 3× | min_hold_5d_margin_25pct | 17 (+0) | 1 (+0) | 5.96494 (-0.15948) | 0.14444 (-6.43297) | 3.97844 (+0.52115) | 0.03631 (-1.86617) | 0 (+0) |
| Coinbase | 1× | baseline_1d | 54 | 50 | 10.39754 | 99.45357 | 5.19266 | 6.06066 | 0 |
| Coinbase | 1× | min_hold_5d | 36 (-18) | 32 (-18) | 7.12549 (-3.27205) | 102.51513 (+3.06156) | 4.81197 (-0.38069) | 6.70559 (+0.64492) | 0 (+0) |
| Coinbase | 1× | score_margin_25pct | 30 (-24) | 26 (-24) | 5.69009 (-4.70745) | 96.35909 (-3.09448) | 5.09026 (-0.10240) | 6.02303 (-0.03764) | 0 (+0) |
| Coinbase | 1× | min_hold_5d_margin_25pct | 26 (-28) | 22 (-28) | 4.95507 (-5.44248) | 102.16980 (+2.71623) | 4.97747 (-0.21519) | 6.46466 (+0.40399) | 0 (+0) |
| Coinbase | 2× | baseline_1d | 54 | 50 | 20.76330 | 94.76937 | 5.32951 | 5.67379 | 0 |
| Coinbase | 2× | min_hold_5d | 36 (-18) | 32 (-18) | 14.24367 (-6.51963) | 98.58962 (+3.82025) | 5.03217 (-0.29734) | 6.20905 (+0.53526) | 0 (+0) |
| Coinbase | 2× | score_margin_25pct | 30 (-24) | 26 (-24) | 11.37435 (-9.38895) | 92.60168 (-2.16770) | 5.30959 (-0.01992) | 5.58652 (-0.08727) | 0 (+0) |
| Coinbase | 2× | min_hold_5d_margin_25pct | 26 (-28) | 22 (-28) | 9.90503 (-10.85827) | 98.61565 (+3.84627) | 5.18608 (-0.14343) | 6.02609 (+0.35230) | 0 (+0) |
| Coinbase | 3× | baseline_1d | 54 | 50 | 31.10342 | 89.25320 | 5.58246 | 5.15257 | 0 |
| Coinbase | 3× | min_hold_5d | 36 (-18) | 32 (-18) | 21.35454 (-9.74888) | 94.66127 (+5.40807) | 5.25834 (-0.32413) | 5.74514 (+0.59257) | 0 (+0) |
| Coinbase | 3× | score_margin_25pct | 30 (-24) | 26 (-24) | 17.05126 (-14.05215) | 90.97247 (+1.71926) | 5.52674 (-0.05572) | 5.28817 (+0.13560) | 0 (+0) |
| Coinbase | 3× | min_hold_5d_margin_25pct | 26 (-28) | 22 (-28) | 14.84990 (-16.25352) | 95.05935 (+5.80615) | 5.39839 (-0.18407) | 5.61562 (+0.46305) | 0 (+0) |
| Alpaca | 1× | baseline_1d | 54 | 50 | 10.39328 | 101.20108 | 5.20428 | 6.13461 | 0 |
| Alpaca | 1× | min_hold_5d | 36 (-18) | 32 (-18) | 7.11882 (-3.27447) | 102.36374 (+1.16266) | 4.95428 (-0.25001) | 6.50506 (+0.37045) | 0 (+0) |
| Alpaca | 1× | score_margin_25pct | 30 (-24) | 26 (-24) | 5.68362 (-4.70966) | 96.95753 (-4.24355) | 5.23407 (+0.02978) | 5.88767 (-0.24694) | 0 (+0) |
| Alpaca | 1× | min_hold_5d_margin_25pct | 26 (-28) | 22 (-28) | 4.94853 (-5.44475) | 102.24157 (+1.04049) | 5.12100 (-0.08329) | 6.28710 (+0.15249) | 0 (+0) |
| Alpaca | 2× | baseline_1d | 54 | 50 | 20.76136 | 96.53539 | 5.38450 | 5.70253 | 0 |
| Alpaca | 2× | min_hold_5d | 36 (-18) | 32 (-18) | 14.23327 (-6.52809) | 98.37174 (+1.83635) | 5.19304 (-0.19146) | 6.00571 (+0.30319) | 0 (+0) |
| Alpaca | 2× | score_margin_25pct | 30 (-24) | 26 (-24) | 11.36331 (-9.39805) | 93.13930 (-3.39609) | 5.46106 (+0.07656) | 5.45781 (-0.24472) | 0 (+0) |
| Alpaca | 2× | min_hold_5d_margin_25pct | 26 (-28) | 22 (-28) | 9.89387 (-10.86749) | 98.97622 (+2.44083) | 5.33760 (-0.04690) | 5.87271 (+0.17018) | 0 (+0) |
| Alpaca | 3× | baseline_1d | 54 | 50 | 31.10051 | 92.08972 | 5.69480 | 5.18463 | 0 |
| Alpaca | 3× | min_hold_5d | 36 (-18) | 32 (-18) | 21.35144 (-9.74907) | 96.07548 (+3.98576) | 5.39163 (-0.30318) | 5.67249 (+0.48786) | 0 (+0) |
| Alpaca | 3× | score_margin_25pct | 30 (-24) | 26 (-24) | 17.03473 (-14.06578) | 91.40056 (-0.68916) | 5.64233 (-0.05247) | 5.20017 (+0.01554) | 0 (+0) |
| Alpaca | 3× | min_hold_5d_margin_25pct | 26 (-28) | 22 (-28) | 14.83318 (-16.26733) | 95.32498 (+3.23526) | 5.56931 (-0.12549) | 5.45591 (+0.27128) | 0 (+0) |
