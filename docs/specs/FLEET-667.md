---
ticket: FLEET-667
status: NOT_QUALIFIED
scope: retrospective Train+Val only
---

# Batch 8 multi-regime replay

Files are this spec, `research/campaigns/batch8_multiregime_trainval.py`
and `research/campaigns/test_batch8_multiregime_trainval.py`.

## Fixed before input inspection

No tuning, search, qualification or promotion. The full prefix includes
training and previously studied observations. This is descriptive evidence.

* Macro starts in cash at the first 2021 session, using 2020 for history.
  Every fifth session from that anchor, rank QQQ, SMH, GLD, TLT and XLE
  by strictly positive prior close momentum over 20, 60 or 120 sessions,
  lexical ties, otherwise cash. SPY is the buy-and-hold comparator and
  filter only. Each filtered twin requires the last completed SPY close
  strictly above its trailing 200-close mean on decision days. Missing
  history means cash, including early 2021. Charge 5/10/15 bps each way.
  Preserve the 60 switches/year diagnostic.
* For each venue, start BTC/USD and ETH/USD in cash after each member's
  own warm-up (entry length plus one). Use Batch 7 close breakouts and
  breakdowns with 20/10, 30/15 and 55/20. No reversal on exit day.
  Model 15/25 bps entry/exit at 1/2/3x. Require positive net and mean
  at every stress, at most 30 trips/year annualized and rolling, and
  at least 150 bps mean net/trip at 2x on both venues. Require factory
  concordance (160 adjacent intervals, 15 secondary sides, 80% active
  agreement and 0.8 base net correlation, positive secondary daily
  means at every stress). Report both budgets separately.
* Use Batch 7 fractional next-open accounting. Reserve $50 of $500.
  Independent $225 slots or standalone $450, entry fees inside cap,
  retain surplus cash, never replenish losses. Entry floors/deadbands
  $100/$25 macro and $150/$50 crypto. No resizing. Liquidate only at
  final open. Mark post-cost equity at opens. Attribute each year's
  change from prior year-end mark, reset annual drawdown peak to that
  starting equity and divide annual fees by it. Count replacements once,
  include cash transitions and assign full trip returns to exit year.
  Carry positions and decision cadence across years. Never rank variants.

## Observations

Frozen in `e81cc2af377913837cb05348c030a9d7a80902b8`. The single
socket-disabled run took 5.502 s. Aggregate stdout SHA-256 was
`fcb609c87db3045ad48503e8e46c30298b64d7b120b30aeed630b108e946c890`.
The two budgets produced identical normalized output across all fields.
Each table applies separately to $225 and $450. Values separated by slashes
are 1x / 2x / 3x in order. Counts without slashes were identical across
stresses. Drawdowns are positive loss magnitudes. A dash means no exit.

### Macro

The adjusted IEX prefix had 1,288 sessions from July 27, 2020 through
September 10, 2025. The pinned manifest binds the session list and calendar
digest. A separate canonical prefix hash (SESSION_PIN) was derived from
the original authenticated 1,288 dates and checked again without scoring.
It binds those dates even if the manifest pin changes. The full external
calendar was not independently reconstructed.
There were 111 warm-up sessions before 2021. Thus 120-day momentum stayed
in cash for the first two decisions and the SMA gate for the first 18.
The validation boundary of May 29, 2024 did not reset positions. G denotes
the SPY gate. Full-period switches include initial entry and terminal exit.

#### Overall

| Rule | Net % | Max DD % | Switches | Fee % | Mean bps/trip | Losing trips / trips (1x) |
|---|---|---|---|---|---|---|
| SPY | 85.33 / 85.14 / 84.96 | 26.28 / 26.28 / 26.28 | 2 | 0.14 / 0.29 / 0.43 | 8532.6 / 8514.0 / 8495.5 | 0 / 1 |
| 20 | 91.09 / 81.71 / 71.50 | 25.70 / 26.95 / 28.18 | 99 | 8.87 / 17.67 / 26.36 | 104.3 / 94.2 / 84.1 | 52 / 90 |
| 20G | 74.23 / 66.86 / 59.53 | 17.07 / 18.14 / 19.20 | 85 | 7.19 / 14.35 / 21.48 | 105.8 / 95.7 / 85.6 | 40 / 72 |
| 60 | 41.65 / 35.73 / 29.32 | 37.98 / 39.07 / 40.14 | 55 | 4.99 / 9.89 / 14.56 | 96.4 / 86.3 / 76.2 | 30 / 51 |
| 60G | -2.68 / -7.16 / -11.42 | 39.00 / 39.67 / 40.33 | 56 | 3.59 / 7.02 / 10.30 | 7.4 / -2.7 / -12.6 | 26 / 47 |
| 120 | 133.94 / 130.99 / 128.05 | 24.80 / 24.89 / 24.99 | 31 | 2.87 / 5.73 / 8.59 | 478.8 / 468.3 / 457.8 | 8 / 28 |
| 120G | 83.28 / 79.86 / 76.46 | 20.73 / 21.02 / 21.32 | 42 | 3.32 / 6.64 / 9.96 | 253.9 / 243.7 / 233.5 | 12 / 33 |

#### 2021

| Rule | Net % | Max DD % | Switches | Fee % | Mean bps/trip | Losing trips / trips (1x) |
|---|---|---|---|---|---|---|
| SPY | 28.37 / 28.30 / 28.24 | 5.01 / 5.01 / 5.01 | 1 | 0.05 / 0.10 / 0.15 | — / — / — | 0 / 0 |
| 20 | 2.70 / 0.04 / -2.55 | 25.70 / 26.95 / 28.18 | 27 | 2.38 / 4.70 / 6.98 | 26.3 / 16.3 / 6.3 | 18 / 25 |
| 20G | 11.13 / 9.28 / 7.45 | 17.07 / 18.14 / 19.20 | 18 | 1.70 / 3.39 / 5.06 | 83.9 / 73.8 / 63.8 | 12 / 17 |
| 60 | -4.86 / -6.07 / -7.26 | 30.82 / 31.48 / 32.14 | 13 | 1.23 / 2.46 / 3.68 | -67.9 / -77.8 / -87.7 | 9 / 12 |
| 60G | -24.56 / -25.35 / -26.13 | 33.36 / 33.96 / 34.56 | 11 | 0.88 / 1.76 / 2.62 | -304.7 / -314.3 / -324.0 | 8 / 10 |
| 120 | 18.22 / 17.64 / 17.06 | 18.18 / 18.36 / 18.54 | 6 | 0.55 / 1.10 / 1.65 | 122.6 / 112.5 / 102.3 | 1 / 5 |
| 120G | 10.70 / 10.21 / 9.71 | 18.28 / 18.44 / 18.60 | 5 | 0.43 / 0.86 / 1.29 | -23.3 / -33.3 / -43.2 | 2 / 4 |

#### 2022

| Rule | Net % | Max DD % | Switches | Fee % | Mean bps/trip | Losing trips / trips (1x) |
|---|---|---|---|---|---|---|
| SPY | -18.67 / -18.67 / -18.67 | 26.28 / 26.28 / 26.28 | 0 | 0.00 / 0.00 / 0.00 | — / — / — | 0 / 0 |
| 20 | 12.87 / 11.82 / 9.92 | 24.52 / 25.42 / 26.39 | 15 | 1.17 / 2.40 / 3.64 | 93.9 / 83.8 / 73.7 | 6 / 12 |
| 20G | 12.29 / 12.17 / 12.04 | 6.31 / 6.41 / 6.51 | 6 | 0.32 / 0.65 / 0.99 | 312.6 / 302.3 / 292.0 | 2 / 4 |
| 60 | -10.59 / -11.39 / -12.19 | 36.00 / 36.38 / 36.76 | 12 | 0.86 / 1.71 / 2.55 | -74.4 / -84.4 / -94.3 | 7 / 9 |
| 60G | -2.96 / -3.30 / -3.64 | 16.45 / 16.53 / 16.62 | 6 | 0.32 / 0.64 / 0.95 | 26.6 / 16.6 / 6.6 | 2 / 4 |
| 120 | 22.86 / 22.69 / 22.52 | 24.80 / 24.89 / 24.99 | 5 | 0.27 / 0.54 / 0.82 | 1293.3 / 1282.0 / 1270.8 | 0 / 3 |
| 120G | 10.30 / 10.02 / 9.74 | 6.22 / 6.25 / 6.28 | 6 | 0.33 / 0.65 / 0.99 | 589.1 / 578.5 / 567.9 | 1 / 4 |

#### 2023

| Rule | Net % | Max DD % | Switches | Fee % | Mean bps/trip | Losing trips / trips (1x) |
|---|---|---|---|---|---|---|
| SPY | 27.06 / 27.06 / 27.06 | 9.60 / 9.60 / 9.60 | 0 | 0.00 / 0.00 / 0.00 | — / — / — | 0 / 0 |
| 20 | 19.68 / 18.94 / 18.13 | 17.12 / 18.16 / 19.40 | 18 | 1.39 / 2.88 / 4.50 | 149.4 / 139.2 / 129.1 | 7 / 16 |
| 20G | 16.67 / 15.61 / 14.51 | 15.50 / 16.15 / 16.83 | 22 | 1.33 / 2.71 / 4.13 | 131.8 / 121.7 / 111.5 | 6 / 16 |
| 60 | 28.23 / 26.49 / 24.77 | 14.69 / 15.21 / 15.72 | 12 | 1.38 / 2.76 / 4.14 | 161.5 / 151.4 / 141.2 | 5 / 12 |
| 60G | 6.13 / 4.71 / 3.31 | 14.57 / 14.83 / 15.08 | 17 | 1.32 / 2.62 / 3.91 | -39.9 / -49.8 / -59.8 | 7 / 13 |
| 120 | 24.66 / 24.03 / 23.39 | 11.21 / 11.62 / 12.03 | 11 | 0.77 / 1.54 / 2.33 | 267.8 / 257.5 / 247.3 | 5 / 11 |
| 120G | 12.07 / 10.95 / 9.82 | 13.86 / 14.48 / 15.11 | 18 | 1.19 / 2.40 / 3.62 | 56.9 / 46.8 / 36.8 | 7 / 14 |

#### 2024

| Rule | Net % | Max DD % | Switches | Fee % | Mean bps/trip | Losing trips / trips (1x) |
|---|---|---|---|---|---|---|
| SPY | 25.43 / 25.43 / 25.43 | 9.14 / 9.14 / 9.14 | 0 | 0.00 / 0.00 / 0.00 | — / — / — | 0 / 0 |
| 20 | 16.74 / 15.70 / 14.68 | 9.62 / 10.86 / 12.25 | 24 | 1.67 / 3.47 / 5.48 | 104.7 / 94.6 / 84.5 | 12 / 23 |
| 20G | 15.95 / 14.75 / 13.48 | 9.26 / 10.33 / 11.46 | 24 | 1.59 / 3.26 / 5.03 | 104.7 / 94.6 / 84.5 | 12 / 23 |
| 60 | -3.04 / -4.68 / -6.39 | 24.17 / 24.97 / 26.13 | 13 | 1.20 / 2.46 / 3.73 | 75.9 / 65.8 / 55.8 | 7 / 13 |
| 60G | -4.92 / -6.15 / -7.36 | 25.76 / 26.13 / 26.90 | 13 | 1.28 / 2.55 / 3.80 | 75.9 / 65.8 / 55.8 | 7 / 13 |
| 120 | 15.55 / 15.43 / 15.31 | 17.00 / 17.19 / 17.37 | 5 | 0.29 / 0.58 / 0.88 | 691.4 / 680.7 / 670.0 | 2 / 5 |
| 120G | 20.58 / 20.54 / 20.49 | 20.73 / 21.02 / 21.32 | 5 | 0.38 / 0.77 / 1.17 | 691.4 / 680.7 / 670.0 | 2 / 5 |

#### 2025 YTD

| Rule | Net % | Max DD % | Switches | Fee % | Mean bps/trip | Losing trips / trips (1x) |
|---|---|---|---|---|---|---|
| SPY | 11.39 / 11.34 / 11.28 | 19.77 / 19.77 / 19.77 | 1 | 0.06 / 0.11 / 0.17 | 8532.6 / 8514.0 / 8495.5 | 0 / 1 |
| 20 | 17.99 / 18.03 / 18.18 | 6.15 / 6.72 / 7.42 | 15 | 0.84 / 1.77 / 2.82 | 199.9 / 189.7 / 179.6 | 9 / 14 |
| 20G | 3.20 / 2.62 / 1.98 | 6.46 / 7.01 / 7.60 | 15 | 0.68 / 1.42 / 2.21 | 35.5 / 25.5 / 15.5 | 8 / 12 |
| 60 | 33.94 / 35.25 / 35.97 | 7.35 / 7.70 / 7.82 | 5 | 0.44 / 0.93 / 1.42 | 695.0 / 684.3 / 673.6 | 2 / 5 |
| 60G | 31.74 / 30.88 / 30.04 | 6.28 / 6.28 / 6.28 | 9 | 0.69 / 1.37 / 2.04 | 402.5 / 392.1 / 381.7 | 2 / 7 |
| 120 | 11.82 / 11.79 / 11.75 | 3.93 / 3.97 / 4.02 | 4 | 0.17 / 0.35 / 0.53 | 627.6 / 617.0 / 606.3 | 0 / 4 |
| 120G | 11.07 / 10.92 / 10.76 | 4.00 / 4.13 / 4.26 | 8 | 0.34 / 0.69 / 1.05 | 310.7 / 300.4 / 290.1 | 0 / 6 |

### Spot

Each venue covers March 5, 2023 through March 19, 2026, with 1,111 days per invested symbol. The June 15, 2025 validation split is inside the replay. The shortest and longest members therefore use different first trade dates. Only BTC and ETH enter the model. All six payloads per venue were checked, including the 693-day secondary SOL series. No gap interpolation.

| Rule | Venue | Net % | Max DD % | Fees % | Mean bps/trip | Sides | Trips/year | Rolling max |
|---|---|---|---|---|---|---|---|---|
| 20/10 | coinbase | 65.12 / 53.94 / 42.85 | 28.04 / 30.25 / 32.64 | 10.45 / 20.83 / 31.12 | 273.0 / 231.9 / 191.0 | 52 | 8.714 | 10 |
| 20/10 | alpaca | 61.76 / 50.59 / 39.51 | 28.43 / 30.70 / 33.14 | 10.45 / 20.82 / 31.11 | 259.8 / 218.8 / 177.9 | 52 | 8.714 | 10 |
| 30/15 | coinbase | 81.72 / 73.66 / 65.64 | 19.65 / 20.72 / 21.82 | 7.40 / 14.75 / 22.07 | 460.8 / 419.0 / 377.3 | 36 | 6.089 | 8 |
| 30/15 | alpaca | 87.58 / 79.49 / 71.44 | 20.31 / 21.39 / 22.49 | 7.41 / 14.79 / 22.12 | 492.9 / 450.9 / 409.1 | 36 | 6.089 | 8 |
| 55/20 | coinbase | 113.91 / 108.48 / 103.07 | 17.05 / 17.75 / 18.48 | 5.09 / 10.15 / 15.20 | 952.5 / 908.7 / 865.0 | 24 | 4.156 | 6 |
| 55/20 | alpaca | 123.27 / 118.20 / 113.16 | 16.38 / 17.02 / 17.69 | 4.71 / 9.40 / 14.08 | 1124.1 / 1079.6 / 1035.2 | 22 | 3.809 | 5 |

| Rule | Intervals | Active agreement | Base net correlation | Secondary mean daily bps | Train+Val screen |
|---|---|---|---|---|---|
| 20/10 | 1089 | 99.376% | 0.998094 | 5.231 / 4.620 / 3.972 | True |
| 30/15 | 1079 | 99.359% | 0.994894 | 6.690 / 6.308 / 5.911 | True |
| 55/20 | 1054 | 96.637% | 0.995792 | 8.451 / 8.248 / 8.041 | True |

## Diagnostics and limits

The SPY filter reduced base 2022 drawdown from 24.52% to 6.31%,
36.00% to 16.45% and 24.80% to 6.22% respectively. Seven of nine
ungated 60-day exits lost money that year. Despite smaller 2022 losses,
60G ended the full replay down 2.68% to 11.42% across costs. All three
filtered variants reduced cumulative base returns. The 20-day rule's
91.09% base return exceeded SPY's 85.33%, but at 2x it trailed SPY
81.71% to 85.14%. All macro variants stayed within the turnover limit.

All three spot variants cleared the specified descriptive thresholds on
both budgets. The 55/20 member observed 24 Coinbase and 22 Alpaca sides,
versus six in the earlier shorter study. Enlarging the sample to include
training cannot repair sparse independent validation. High agreement
does not remove execution uncertainty. Net daily intervals include the
initial fee in the first interval and liquidation in the last. Open marks
miss intraday drawdown. Maker-first fills and next-open liquidity are
assumptions. No missing primitive was demonstrated. No ledger entry,
qualification, deployment or promotion. Tier 3 stays locked, the owner
0.000207247 BTC floor is outside this simulation and paid spend is $0.

## Verification

Used a Python audit hook rejecting socket events. The first two commands
use synthetic inputs. The last is the single empirical run recorded above.

```sh
python3 -m unittest research/campaigns/test_batch8_multiregime_trainval.py
python3 -m unittest discover -s research/factory -p 'test_*.py'
python3 -m research.campaigns.batch8_multiregime_trainval
```
