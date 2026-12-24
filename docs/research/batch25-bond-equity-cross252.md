# Batch 25 · Can bonds and equities time one another?

**Rejected · NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

The cross-only rule completed **five trades** over four years. It needed
at least 12. Its account drawdown was smaller than both controls in every
full-window comparison, but so was its net return. At 10 bp per side with
one extra session of delay, it returned **9.20%** versus **27.01%** for
monthly own momentum and **45.21%** for daily low-vol. These are cumulative
Train+Val observations. No rule or fee tier was selected.

## What actually traded

The bond/equity study described in the 09:00 research digest also uses
own-momentum confirmation. **Cross-only is Gelt's proposed adaptation.**
We preserved the proposal even when a candidate's own price was falling.
In each fee case the 2022-05-31 signal bought TLT at the June 1 open
(June 2 with delay) despite TLT's **−14.271878%** trailing return.
This was one shared historical signal across all scenarios. It would
have failed positive own-momentum confirmation.

- At each final traded close of the month, score QQQ by TLT's 252-session
  simple return and TLT by the negative of SPY's. Pick the higher strictly
  positive score, QQQ on an exact positive tie, or cash. No retuning.
- The matched monthly control uses each of QQQ and TLT's own return with
  the same horizon, timing, tie rule and cash option. It completed only
  **two** trades. Its higher return also rests on a small sample.
- The established daily `macro6_lowvol_60` control ranks GLD, QQQ, SMH,
  TLT and XLE by positive 120-session gain squared over 20-session return
  variance. Zero variance is ineligible. It completed **68** trades.
  Its wider universe and daily cadence make it a separate benchmark.

## Full comparison

All three start flat on 2021-07-30 and settle at the 2025-09-10 open.
Each cell shows **account net % / maximum drawdown %** after fees.
P counts distinct low-vol episodes at or beyond 15% account drawdown.
The monthly books had zero P episodes. No book reached the $425 floor,
left dust or refused a buy. The audit continued through risk breaches.

Base quotes of 5, 10 and 15 bp per side give 10, 20 and 30 bp at 2×
and 15, 30 and 45 bp at 3×. The tables show each distinct cost and lag
once. The [exact receipts](batch25-bond-equity-cross252.json) map all 18
cost and lag combinations to these 12 cases. All delayed 2× cross results
were positive. None beat either control on net.

bp per side | Extra sessions | Cross-only | Own momentum | Daily low-vol | Low-vol P
---:|---:|---:|---:|---:|---:
5 | 0 | 4.701560 / 10.459478 | 25.746818 / 13.183641 | 55.147522 / 14.995260 | 0
10 | 0 | 4.470455 / 10.514503 | 25.605466 / 13.174600 | 52.032420 / 15.033549 | 1
15 | 0 | 4.228045 / 10.565455 | 25.464396 / 13.165560 | 48.920522 / 15.072023 | 1
20 | 0 | 3.986370 / 10.616367 | 25.323608 / 13.156520 | 45.811821 / 15.110684 | 1
30 | 0 | 3.505218 / 10.718071 | 25.042873 / 13.138441 | 39.603997 / 15.188571 | 1
45 | 0 | 2.788944 / 10.870326 | 24.623868 / 13.111325 | 30.275183 / 15.692626 | 3
5 | 1 | 9.433264 / 10.002655 | 27.154190 / 13.302282 | 48.317468 / 14.891925 | 0
10 | 1 | 9.195173 / 10.004462 | 27.010026 / 13.293257 | 45.209751 / 15.530247 | 1
15 | 1 | 8.957506 / 10.006270 | 26.866150 / 13.284232 | 42.105229 / 16.171904 | 1
20 | 1 | 8.720264 / 10.008078 | 26.722561 / 13.275208 | 38.999642 / 16.817483 | 3
30 | 1 | 8.247048 / 10.011697 | 26.436242 / 13.257160 | 32.796937 / 18.119119 | 6
45 | 1 | 7.540381 / 10.017130 | 26.008901 / 13.230090 | 23.493809 / 20.370183 | 10

## Standalone 2022 stress

Carry holdings and balances through the 2021-12-31 and 2022-12-30
session marks. Reset the measurement peak at the opening boundary.
The last mark carries unchanged through December 31. Cross-only lost
less than own momentum in all 12 cases. Low-vol gained in all 12 but
crossed the peak-loss threshold in seven. Only low-vol recorded P
episodes. The $425 count was zero throughout.

bp per side | Extra sessions | Cross-only | Own momentum | Daily low-vol | Low-vol P
---:|---:|---:|---:|---:|---:
5 | 0 | -3.729065 / 10.025102 | -10.233401 / 10.480162 | 16.765563 / 14.995260 | 0
10 | 0 | -3.795774 / 10.026904 | -10.249198 / 10.495851 | 16.671529 / 15.033549 | 1
15 | 0 | -3.862417 / 10.028707 | -10.264987 / 10.511532 | 16.576951 / 15.072023 | 1
20 | 0 | -3.928993 / 10.030510 | -10.280768 / 10.527204 | 16.481824 / 15.110684 | 1
30 | 0 | -4.061946 / 10.034119 | -10.312304 / 10.558525 | 16.289905 / 15.188571 | 1
45 | 0 | -4.260879 / 10.039538 | -10.359546 / 10.605443 | 15.988537 / 15.311703 | 1
5 | 1 | -3.318143 / 10.002655 | -9.605345 / 10.476048 | 13.823721 / 14.879449 | 0
10 | 1 | -3.385226 / 10.004462 | -9.621658 / 10.473296 | 13.722643 / 14.918355 | 0
15 | 1 | -3.452243 / 10.006270 | -9.637962 / 10.470546 | 13.620983 / 14.957454 | 0
20 | 1 | -3.519193 / 10.008078 | -9.654257 / 10.467797 | 13.519299 / 14.997249 | 0
30 | 1 | -3.652893 / 10.011697 | -9.686822 / 10.462303 | 13.314279 / 15.077576 | 1
45 | 1 | -3.852943 / 10.017130 | -9.735605 / 10.454074 | 13.004287 / 15.202388 | 1

## Accounting and interpretation

Operate a $225 ETF sleeve in a $500 account. Keep the other $225 idle
and the $50 reserve separate. OwnerBTCFloor remains 0.000207247 BTC
outside the simulation. The cash cushion matters. The cross-only
sleeve itself drew down **21.21% to 22.88%** across the full paths.

Use the next ETF open or one additional traded session of lag. A switch
sells before buying. Each entry fits its fee and $100 gross floor within
the lesser of cash and $225. Retain existing units between changes.
Settle at the final open. Cross-only made ten scheduled changes including
cash transitions, at most three in any year against a limit of twelve.
The trade count measures completed positions. Exit dust below $10 would
remain exposed and fail the screen.

The peak, trough and recovery convention follows the Pyfolio Reloaded
pattern (Apache-2.0), implemented independently with exact fractions.
These receipts do not gate decisions. At 10 bp without delay, the deepest
cross episode ran from 2024-12-17 to its 2025-04-07 trough. The account
had yet to recover by the cutoff. Only traded opens are measured.
No intraday risk, fill quality or future performance is established.
The [protocol and checks](../specs/FLEET-729.md) document the pin and
the common start, which differs from earlier low-vol reports.
