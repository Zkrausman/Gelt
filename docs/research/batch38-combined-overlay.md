# Batch 38 · Does moving capital out of capped core improve Calmar?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**No.** Maximum drawdown fell in all 36 comparisons, but net return and
Calmar fell in every one. None of the 45 accounts tripped either breaker.
The five registered budgets produced only three distinct economic paths
per venue and tier. These are paired historical replays, not independent
trials or a qualification decision. Keep the frozen lead unchanged.

At 2× costs the only funded defensive split cut Coinbase drawdown from
5.3295% to 2.9831% and Alpaca drawdown from 5.3845% to 3.0751%. It also
cut net returns from 94.7694% to 34.4126% and 96.5354% to 33.8604%.
Calmar fell from 5.6738 to 4.1685 and 5.7025 to 3.9842. In the separate
2022 bear stress the same split lowered drawdown from 3.3692% to
2.8903%, while Calmar slipped from 2.0744 to 1.9170.

## Which positions could the account fund?

Each $500 account kept $50 in reserve. The lead starts equally split
and retains its frozen internal InvVol sizing within the assigned budget.
Each order must clear its gross entry floor after funding fees.

| Key | Registered allocation | Execution consequence |
|---|---|---|
| A | `lead_100` | $225 per lead leg initially. This is the matched control. |
| B | `lead_67_glduup_33` | $300 lead. Two $75 ETF legs both miss the $100 floor. |
| C | `lead_67_btc5_33` | $300 lead. At 1× the $150 BTC budget funds only $149.626 gross. All 14 signals per venue and tier defer. |
| D | `lead_50_glduup_50` | $225 lead. Both $112.50 defensive legs trade. The reduced crypto core never clears its entry floor. |
| E | `equal_three` | Same dollars as B. Funding a fourth $150 sleeve would exceed $450. |

B, C and E are effectively smaller lead books plus cash. C cannot test
realized washout diversification at this size. Its repeated signals
while flat differ from the nine funded trades per venue in Batch 36.
D simultaneously adds GLD/UUP and removes realized crypto exposure, so
its drawdown change cannot be attributed solely to the defensive assets.
No budgets were adjusted after observing the results.

## Complete matched results

Reset for 251 ETF opens in 2022 with crypto idle, then separately for
921 UTC days on Coinbase and Alpaca, March 5, 2023 through September 10,
2025. Fees are 5 bp ETF and 25 bp crypto per side times the tier. Net is
cumulative. DD is maximum loss from the running high including initial
capital. Calmar divides annualized compound return by DD. Idle is the
equity-weighted cash percentage including the reserve. Deltas subtract
A before rounding, in percentage points for net and DD. All hard and
peak trip counts are zero. Floor counts are in order of lead ETF, lead
crypto, GLD, UUP and btc_5. Counts include repeated flat entry attempts.

[Machine receipt](batch38-combined-overlay.json) contains the exact
rational pairs, 12-place displays, all six matched deltas, side counts
and digest pins. [Protocol and reproduction](../specs/FLEET-804.md)
describe the one-account latch, inputs and scope.

### 2022 · ETF only

| Cost | Key | Net % | Δ net | DD % | Δ DD | Calmar | Δ Calmar | Fees $ | Idle % | Floors |
|---:|:---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| 1× | A | 7.4014 | — | 3.2816 | — | 2.2554 | — | 2.0435 | 91.8353 | 0/0/0/0/0 |
| 1× | B | 4.9343 | -2.4671 | 2.2628 | -1.0189 | 2.1806 | -0.0748 | 1.3623 | 94.3966 | 0/0/1/1/0 |
| 1× | C | 4.9343 | -2.4671 | 2.2628 | -1.0189 | 2.1806 | -0.0748 | 1.3623 | 94.3966 | 0/0/0/0/0 |
| 1× | D | 5.7938 | -1.6076 | 2.8257 | -0.4560 | 2.0504 | -0.2050 | 1.2520 | 52.0759 | 0/0/0/0/0 |
| 1× | E | 4.9343 | -2.4671 | 2.2628 | -1.0189 | 2.1806 | -0.0748 | 1.3623 | 94.3966 | 0/0/1/1/0 |
| 2× | A | 6.9892 | — | 3.3692 | — | 2.0744 | — | 4.0850 | 91.8187 | 0/0/0/0/0 |
| 2× | B | 4.6595 | -2.3297 | 2.3211 | -1.0482 | 2.0075 | -0.0669 | 2.7233 | 94.3896 | 0/0/1/1/0 |
| 2× | C | 4.6595 | -2.3297 | 2.3211 | -1.0482 | 2.0075 | -0.0669 | 2.7233 | 94.3896 | 0/0/0/0/0 |
| 2× | D | 5.5406 | -1.4486 | 2.8903 | -0.4790 | 1.9170 | -0.1574 | 2.5027 | 52.0270 | 0/0/0/0/0 |
| 2× | E | 4.6595 | -2.3297 | 2.3211 | -1.0482 | 2.0075 | -0.0669 | 2.7233 | 94.3896 | 0/0/1/1/0 |
| 3× | A | 6.5774 | — | 3.4573 | — | 1.9025 | — | 6.1244 | 91.8020 | 0/0/0/0/0 |
| 3× | B | 4.3849 | -2.1925 | 2.3795 | -1.0777 | 1.8428 | -0.0597 | 4.0829 | 94.3827 | 0/0/1/1/0 |
| 3× | C | 4.3849 | -2.1925 | 2.3795 | -1.0777 | 1.8428 | -0.0597 | 4.0829 | 94.3827 | 0/0/0/0/0 |
| 3× | D | 5.2877 | -1.2897 | 2.9550 | -0.5023 | 1.7894 | -0.1131 | 3.7522 | 51.9780 | 0/0/0/0/0 |
| 3× | E | 4.3849 | -2.1925 | 2.3795 | -1.0777 | 1.8428 | -0.0597 | 4.0829 | 94.3827 | 0/0/1/1/0 |

### Train+Val · Coinbase

| Cost | Key | Net % | Δ net | DD % | Δ DD | Calmar | Δ Calmar | Fees $ | Idle % | Floors |
|---:|:---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| 1× | A | 99.4536 | — | 5.1927 | — | 6.0607 | — | 22.5226 | 63.9605 | 0/4/0/0/0 |
| 1× | B | 55.0578 | -44.3958 | 3.9581 | -1.2345 | 4.7966 | -1.2640 | 11.7590 | 78.3916 | 206/23/1/1/0 |
| 1× | C | 55.0578 | -44.3958 | 3.9581 | -1.2345 | 4.7966 | -1.2640 | 11.7590 | 78.3916 | 206/23/0/0/14 |
| 1× | D | 35.6154 | -63.8382 | 2.9592 | -2.2335 | 4.3366 | -1.7241 | 5.1157 | 37.8397 | 84/128/0/0/0 |
| 1× | E | 55.0578 | -44.3958 | 3.9581 | -1.2345 | 4.7966 | -1.2640 | 11.7590 | 78.3916 | 206/23/1/1/0 |
| 2× | A | 94.7694 | — | 5.3295 | — | 5.6738 | — | 44.9553 | 63.4721 | 0/4/0/0/0 |
| 2× | B | 52.6016 | -42.1678 | 4.1714 | -1.1582 | 4.3715 | -1.3023 | 23.4694 | 78.2034 | 206/23/1/1/0 |
| 2× | C | 52.6016 | -42.1678 | 4.1714 | -1.1582 | 4.3715 | -1.3023 | 23.4694 | 78.2034 | 206/23/0/0/14 |
| 2× | D | 34.4126 | -60.3568 | 2.9831 | -2.3464 | 4.1685 | -1.5053 | 10.1904 | 37.6263 | 84/128/0/0/0 |
| 2× | E | 52.6016 | -42.1678 | 4.1714 | -1.1582 | 4.3715 | -1.3023 | 23.4694 | 78.2034 | 206/23/1/1/0 |
| 3× | A | 89.2532 | — | 5.5825 | — | 5.1526 | — | 67.2735 | 62.8040 | 0/4/0/0/0 |
| 3× | B | 50.1537 | -39.0995 | 4.3910 | -1.1915 | 3.9808 | -1.1717 | 35.1315 | 78.0123 | 206/23/1/1/0 |
| 3× | C | 50.1537 | -39.0995 | 4.3910 | -1.1915 | 3.9808 | -1.1717 | 35.1315 | 78.0123 | 206/23/0/0/14 |
| 3× | D | 33.2642 | -55.9890 | 3.0169 | -2.5656 | 3.9953 | -1.1573 | 15.1523 | 37.4194 | 84/128/0/0/0 |
| 3× | E | 50.1537 | -39.0995 | 4.3910 | -1.1915 | 3.9808 | -1.1717 | 35.1315 | 78.0123 | 206/23/1/1/0 |

### Train+Val · Alpaca

| Cost | Key | Net % | Δ net | DD % | Δ DD | Calmar | Δ Calmar | Fees $ | Idle % | Floors |
|---:|:---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| 1× | A | 101.2011 | — | 5.2043 | — | 6.1346 | — | 22.6516 | 64.7928 | 0/3/0/0/0 |
| 1× | B | 65.8353 | -35.3658 | 4.1514 | -1.0529 | 5.3469 | -0.7877 | 13.4529 | 78.0136 | 206/3/1/1/0 |
| 1× | C | 65.8353 | -35.3658 | 4.1514 | -1.0529 | 5.3469 | -0.7877 | 13.4529 | 78.0136 | 206/3/0/0/14 |
| 1× | D | 34.9830 | -66.2181 | 3.0522 | -2.1521 | 4.1360 | -1.9986 | 5.1141 | 38.0241 | 84/126/0/0/0 |
| 1× | E | 65.8353 | -35.3658 | 4.1514 | -1.0529 | 5.3469 | -0.7877 | 13.4529 | 78.0136 | 206/3/1/1/0 |
| 2× | A | 96.5354 | — | 5.3845 | — | 5.7025 | — | 45.2275 | 64.3164 | 0/3/0/0/0 |
| 2× | B | 63.0576 | -33.4778 | 4.3599 | -1.0246 | 4.9041 | -0.7984 | 26.8653 | 77.8174 | 206/3/1/1/0 |
| 2× | C | 63.0576 | -33.4778 | 4.3599 | -1.0246 | 4.9041 | -0.7984 | 26.8653 | 77.8174 | 206/3/0/0/14 |
| 2× | D | 33.8604 | -62.6750 | 3.0751 | -2.3094 | 3.9842 | -1.7184 | 10.1876 | 37.7746 | 84/126/0/0/0 |
| 2× | E | 63.0576 | -33.4778 | 4.3599 | -1.0246 | 4.9041 | -0.7984 | 26.8653 | 77.8174 | 206/3/1/1/0 |
| 3× | A | 92.0897 | — | 5.6948 | — | 5.1846 | — | 67.7340 | 63.7877 | 0/3/0/0/0 |
| 3× | B | 60.2876 | -31.8022 | 4.5759 | -1.1189 | 4.4931 | -0.6915 | 40.2389 | 77.6179 | 206/3/1/1/0 |
| 3× | C | 60.2876 | -31.8022 | 4.5759 | -1.1189 | 4.4931 | -0.6915 | 40.2389 | 77.6179 | 206/3/0/0/14 |
| 3× | D | 32.7764 | -59.3133 | 3.0975 | -2.5973 | 3.8388 | -1.3458 | 15.1486 | 37.5386 | 84/126/0/0/0 |
| 3× | E | 60.2876 | -31.8022 | 4.5759 | -1.1189 | 4.4931 | -0.6915 | 40.2389 | 77.6179 | 206/3/1/1/0 |
