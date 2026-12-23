---
ticket: FLEET-674
scope: retrospective Train+Val robustness
status: NOT_QUALIFIED
tier3_locked: true
---

# Batch 10 preregistration

Freeze before scoring. Only this spec, research/campaigns/batch10_barbell_500_robustness.py
and research/campaigns/test_batch10_barbell_500_robustness.py change.
Use the three physically separate pinned Batch 9 inputs through its
Batch 8 preflight only. No alternative paths, holdout access or tuning.
Use [Batch 9](FLEET-671.md) calendars, pins, selection, accounting,
costs and venue thresholds. Score UTC days [2023-03-05, 2025-09-11).
Start flat at $500 including $50 inert, excluding owner BTC.

- Combined equal $225 slots, separately paired with Coinbase and Alpaca.
  ETF 5/5 and crypto 15/25 bp times 1, 2, 3. Fractional units, fees
  inside caps, $100/$150 entry minima, $25/$50 bands, no resizing or
  cross-funding, reject dust below $10. Carry ETF marks on closed days.
- Preserve ungated Macro-6 120-session rotation, SPY excluded. For each
  residue 0 through 4 use (ordinary fill session index minus first 2021
  session index) modulo five. These are trading phases, not fixed weekdays.
  Keep the single BTC/ETH 55/20 close breakout unchanged. Report all five,
  unweighted min/median/max cumulative returns, worst peak loss, and sum
  of episode entries across the five paths per venue and cost. No ranking
  or phase selection. Audit $425 and 15% inclusive crossings independently
  without stopping paths. Include every date and count in JSON.
- Phase zero is the only baseline. For 2023, 2024 and 2025 YTD, attribute
  continuous phase-zero $450 ETF, $450 crypto and combined accounts from
  the prior year-end mark (initial $500 for 2023). Do not reset holdings.
  Correlate the two $225 sleeves' daily simple returns by interval end
  year. Include the first January change. Encode exact Pearson as sign
  and rational square, null for constant series. Display six decimals
  truncated toward zero, including percentages and percentage-point deltas.
- Only phase zero receives lag stress. Compute the same target sequence
  from prior closes and the preceding signal state, starting flat. Delay
  each target by one instrument session (ETF holidays skipped, crypto
  daily), fill at the actual delayed open using then-available capital.
  No pre-window orders. Keep forced terminal liquidation at the last open
  in both paths, discarding targets due then or later. Compare post-cost
  net, drawdown, trip counts and venue concordance with phase zero.
- Use Batch 9 concordance separately for each phase and lag across costs.
  The two markets' opening marks are date-aligned, not simultaneous.
  This is historical sensitivity on reused observations. The independent
  high/low crypto candidates, fees, and operational ETF execution differ.
  No live state inspected, no qualification, advice, spending or activation.

## Evidence — NOT_QUALIFIED

The preregistration and scorer were committed before scoring. After
master CI passed on a83ed19 the unchanged commits rebased to
`f7d2e69da01c9c1c10ad5186c9e01d9debc81d38` and
`2787ab47d576a4e219d535d6d105018dbf566843`. All six tests passed with
`python3 -m unittest research/campaigns/test_batch10_barbell_500_robustness.py`.
An invented end-to-end fixture also passed. No dependency changes.

One socket-disabled invocation of
`python3 -m research.campaigns.batch10_barbell_500_robustness` ran
under the shared lock with a 1,800-second bound. UTC 2026-12-23
07:08:14–07:08:53, exit 0. Scorer SHA-256
`f056bf4672f9966500237679687438c82fade7394b68defbd5f2abec0403db68`.
Aggregate JSON stdout SHA-256
`88a28919e6a90520c35e934ca05e9418f0a1434d0f1193137233038d03f11ab1`
(864,618 bytes including newline). No raw data committed.

Phase zero coincided with the maximum at every cost on this sample.
At 1× the range spans about 12.42 percentage points on either venue.
One extra session reduced net return by 4.56–5.66 points across cases.
No crossing of either threshold occurred in the 36 combined paths.
Concordance passed for all six comparisons, but both venues share the
same ETF observations. The two partial years cover March 5 onward in
2023 and through September 10 in 2025. Crypto led ETF in 2023 and 2024,
while the 2025 YTD comparison depended on venue. These reused data
cannot establish out-of-sample robustness.

Percentages and correlations truncate toward zero at six decimals. Drawdown is a positive loss. Slash-separated costs read 1× / 2× / 3×. Trips count entry into a breach, with no enforced stops.

### Five-phase distribution

| Venue | Cost | Min % | Median % | Max % | Worst DD % | Floor trips | Peak trips |
| --- | --- | --- | --- | --- | --- | --- | --- |
| coinbase | 1 | 90.458099 | 96.019794 | 102.878394 | 12.558501 | 0 | 0 |
| alpaca | 1 | 94.622910 | 100.184606 | 107.043205 | 12.563312 | 0 | 0 |
| coinbase | 2 | 87.344405 | 92.867627 | 99.854304 | 12.678615 | 0 | 0 |
| alpaca | 2 | 91.672454 | 97.195676 | 104.182353 | 12.683492 | 0 | 0 |
| coinbase | 3 | 84.240326 | 89.724909 | 96.839535 | 12.800189 | 0 | 0 |
| alpaca | 3 | 88.731125 | 94.215708 | 101.330334 | 12.805132 | 0 | 0 |

### All phases and +1 session

| Case | Venue | Net % | Max DD % | Floor trips | Peak trips | Lag minus phase 0 (pp) |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | coinbase | 102.878394 / 99.854304 / 96.839535 | 10.483677 / 10.592434 / 10.702610 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 0 | alpaca | 107.043205 / 104.182353 / 101.330334 | 10.487593 / 10.596408 / 10.706643 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 1 | coinbase | 92.882197 / 89.945832 / 87.018904 | 12.558501 / 12.678615 / 12.800189 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 1 | alpaca | 97.047008 / 94.273881 / 91.509703 | 12.563312 / 12.683492 / 12.805132 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 2 | coinbase | 90.458099 / 87.344405 / 84.240326 | 12.280652 / 12.378008 / 12.476616 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 2 | alpaca | 94.622910 / 91.672454 / 88.731125 | 12.285422 / 12.382838 / 12.481508 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 3 | coinbase | 96.019794 / 92.867627 / 89.724909 | 12.124515 / 12.218321 / 12.313310 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 3 | alpaca | 100.184606 / 97.195676 / 94.215708 | 12.129148 / 12.223011 / 12.318058 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 4 | coinbase | 99.200176 / 95.999853 / 92.809026 | 12.098008 / 12.198052 / 12.299485 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| 4 | alpaca | 103.364987 / 100.327902 / 97.299826 | 12.102637 / 12.202744 / 12.304239 | 0 / 0 / 0 | 0 / 0 / 0 | — |
| lag | coinbase | 98.316298 / 95.287754 / 92.268613 | 12.156645 / 12.276340 / 12.486902 | 0 / 0 / 0 | 0 / 0 / 0 | -4.562095 / -4.566550 / -4.570921 |
| lag | alpaca | 101.388049 / 98.526956 / 95.674768 | 12.157117 / 12.276831 / 12.509272 | 0 / 0 / 0 | 0 / 0 / 0 | -5.655155 / -5.655396 / -5.655566 |

### Venue concordance

| Case | Active matches | Alpaca crypto sides | Portfolio daily r | Concordant |
| --- | --- | --- | --- | --- |
| 0 | 395/410 | 18 | 0.997094 / 0.997036 / 0.996971 | True |
| 1 | 395/410 | 18 | 0.997023 / 0.996960 / 0.996889 | True |
| 2 | 395/410 | 18 | 0.997122 / 0.997060 / 0.996990 | True |
| 3 | 395/410 | 18 | 0.997116 / 0.997056 / 0.996988 | True |
| 4 | 395/410 | 18 | 0.997060 / 0.997002 / 0.996936 | True |
| lag | 394/409 | 18 | 0.997169 / 0.997125 / 0.997074 | True |

### Phase-zero annual attribution

| Year | Venue | ETF solo % | Crypto solo % | Combined % | Sleeve daily r |
| --- | --- | --- | --- | --- | --- |
| 2023 | coinbase | 32.236393 / 31.262718 / 30.290014 | 41.639583 / 40.917202 / 40.198546 | 36.937988 / 36.089960 / 35.244280 | 0.017880 / 0.018880 / 0.019863 |
| 2023 | alpaca | 32.236393 / 31.262718 / 30.290014 | 41.680577 / 40.957971 / 40.239091 | 36.958485 / 36.110344 / 35.264553 | 0.019265 / 0.020271 / 0.021261 |
| 2024 | coinbase | 19.165877 / 18.943897 / 18.718826 | 41.691700 / 40.488484 / 39.277911 | 30.815487 / 30.098294 / 29.374928 | 0.055344 / 0.054429 / 0.053495 |
| 2024 | alpaca | 19.165877 / 18.943897 / 18.718826 | 41.547049 / 40.344050 / 39.133696 | 30.742295 / 30.025061 / 29.301653 | 0.056173 / 0.055261 / 0.054331 |
| 2025 | coinbase | 14.125999 / 14.041314 / 13.955126 | 12.568916 / 11.963589 / 11.343047 | 13.253776 / 12.879691 / 12.497611 | 0.025793 / 0.025107 / 0.024453 |
| 2025 | alpaca | 14.125999 / 14.041314 / 13.955126 | 16.804848 / 16.422008 / 16.029350 | 15.626114 / 15.371888 / 15.112141 | 0.008080 / 0.007756 / 0.007470 |
