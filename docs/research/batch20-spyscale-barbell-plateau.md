# Batch 20 · Does SPY scaling help the combined $500 account?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

Pinned Train+Val only, 2023-03-05 through 2025-09-10 UTC. See the [protocol](../specs/FLEET-709.md) and [all settings](batch20-spyscale-barbell-plateau.json).

- Scaling reduced net return in 12/12 comparisons with the unscaled pair. It reduced maximum drawdown in 0/12 at displayed precision.
- Across all cases, **226/485** neighbors stayed below 10% DD and **470/485** below 15%, each with zero breaker episodes.
- These observations reuse overlapping markets and dates. No parameter was selected.

## Three books at identical taker costs

Lead combines macro6_120 with uncapped 55/20. Unscaled pairs crypto_55_20_volcap with macro6_lowvol_60. Scaled adds Batch 19 SPY sizing at the 90th and 99th percentiles. BTC/USD and ETH/USD use each venue’s daily panel. Macro-6 rotates QQQ, SMH, XLE, GLD and TLT.

Use completed closes, next available opens and 25 bp crypto / 5 bp ETF each way before stress. Lag 1 adds one UTC day for crypto and one traded session for ETFs. Both ETF selection and size move together. Carry ETF marks over closures. Exit on the last open. These are modeled fills. The historical controls are repriced without maker discounts.

Each cell shows **net % / max DD % · funded crypto + ETF entries · hard / peak episodes**. Rotations count as new positions. Top-ups are separate. Count episode starts at ≤$425 and ≥15% peak loss without stopping the diagnostic path. Displays truncate to six decimal places.

Venue | Cost | Lag | Lead | Unscaled | Scaled
---|---:|---:|---|---|---
coinbase | 1× | 0 | 102.346861 / 10.497330 · 10 + 19 · 0 / 0 | 96.674616 / 7.511261 · 9 + 52 · 0 / 0 | 88.119602 / 7.511261 · 9 + 56 · 0 / 0
alpaca | 1× | 0 | 106.552400 / 10.501253 · 9 + 19 · 0 / 0 | 100.908873 / 7.553013 · 8 + 52 · 0 / 0 | 92.353859 / 7.553013 · 8 + 56 · 0 / 0
coinbase | 1× | 1 | 97.782376 / 12.172574 · 10 + 19 · 0 / 0 | 98.792835 / 7.205333 · 9 + 52 · 0 / 0 | 90.223665 / 7.205333 · 9 + 56 · 0 / 0
alpaca | 1× | 1 | 100.895906 / 12.173050 · 9 + 19 · 0 / 0 | 101.933466 / 7.202645 · 8 + 52 · 0 / 0 | 93.364296 / 7.202645 · 8 + 56 · 0 / 0
coinbase | 2× | 0 | 98.799280 / 10.620033 · 10 + 19 · 0 / 0 | 91.810047 / 7.690409 · 9 + 52 · 0 / 0 | 83.061601 / 7.690409 · 9 + 56 · 0 / 0
alpaca | 2× | 0 | 103.208257 / 10.624021 · 9 + 19 · 0 / 0 | 96.247598 / 7.732495 · 8 + 52 · 0 / 0 | 87.499153 / 7.732495 · 8 + 56 · 0 / 0
coinbase | 2× | 1 | 94.228015 / 12.310761 · 10 + 19 · 0 / 0 | 93.951325 / 7.273817 · 9 + 52 · 0 / 0 | 85.189313 / 7.361564 · 9 + 56 · 0 / 0
alpaca | 2× | 1 | 97.550234 / 12.333025 · 9 + 19 · 0 / 0 | 97.300510 / 7.271121 · 8 + 52 · 0 / 0 | 88.538499 / 7.271121 · 8 + 56 · 0 / 0
coinbase | 3× | 0 | 95.268960 / 10.744456 · 10 + 19 · 0 / 0 | 86.974947 / 7.872841 · 9 + 52 · 0 / 0 | 78.033263 / 8.025886 · 9 + 56 · 0 / 0
alpaca | 3× | 0 | 99.880365 / 10.748509 · 9 + 19 · 0 / 0 | 91.614784 / 7.915265 · 8 + 52 · 0 / 0 | 82.673100 / 7.915265 · 8 + 56 · 0 / 0
coinbase | 3× | 1 | 90.691060 / 12.679162 · 10 + 19 · 0 / 0 | 89.129185 / 7.498079 · 9 + 52 · 0 / 0 | 80.174525 / 7.853711 · 9 + 56 · 0 / 0
alpaca | 3× | 1 | 94.220936 / 12.701571 · 9 + 19 · 0 / 0 | 92.685891 / 7.350454 · 8 + 52 · 0 / 0 | 83.731231 / 7.544630 · 8 + 56 · 0 / 0

### Deadbands and free cash

Only cash in the respective $225 sleeve can fund buys, including fees. The $50 reserve stays idle. Apply $50 crypto / $25 ETF bands and $150 / $100 buy floors. Full exits bypass bands. No same-name resizing except on ETF exposure changes. The quarter budget fails the ETF floor.

Removing both bands left displayed scaled metrics and sleeve summaries unchanged in 12/12 cases. Floor counts include repeated targets. The JSON includes the zero-band controls, entry counts and fees.

Venue | Cost | Lag | ETF adds | ETF trims | ETF below floor | Crypto / ETF in band
---|---:|---:|---:|---:|---:|---:
coinbase | 1× | 0 | 5 | 5 | 29 | 0 / 0
alpaca | 1× | 0 | 5 | 5 | 29 | 0 / 0
coinbase | 1× | 1 | 5 | 5 | 29 | 0 / 0
alpaca | 1× | 1 | 5 | 5 | 29 | 0 / 0
coinbase | 2× | 0 | 5 | 5 | 29 | 0 / 0
alpaca | 2× | 0 | 5 | 5 | 29 | 0 / 0
coinbase | 2× | 1 | 5 | 5 | 29 | 0 / 0
alpaca | 2× | 1 | 5 | 5 | 29 | 0 / 0
coinbase | 3× | 0 | 5 | 5 | 29 | 0 / 0
alpaca | 3× | 0 | 5 | 5 | 29 | 0 / 0
coinbase | 3× | 1 | 5 | 5 | 29 | 0 / 0
alpaca | 3× | 1 | 5 | 5 | 29 | 0 / 0

## Rolling six months

737 overlapping slices per book and case carry positions and cash. Each slice starts a local peak and new episode counters. Dates include both opens, with earliest ties. Worst net and drawdown can occur in different windows.

Venue | Cost | Lag | Book | Lowest net % | Start to end | Largest DD % | Start to end | Slices tripped
---|---:|---:|---|---:|---|---:|---|---:
coinbase | 1× | 0 | barbell500 | -5.766971 | 2024-03-09 to 2024-09-09 | 10.497330 | 2024-02-05 to 2024-08-05 | 0
coinbase | 1× | 0 | unscaled | -2.893478 | 2023-04-04 to 2023-10-04 | 7.511261 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 0 | scaled | -4.642297 | 2024-12-18 to 2025-06-18 | 7.511261 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | barbell500 | -5.821104 | 2024-03-09 to 2024-09-09 | 10.501253 | 2024-02-05 to 2024-08-05 | 0
alpaca | 1× | 0 | unscaled | -2.879659 | 2023-04-04 to 2023-10-04 | 7.553013 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | scaled | -2.879659 | 2023-04-04 to 2023-10-04 | 7.553013 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 1 | barbell500 | -7.465834 | 2024-03-09 to 2024-09-09 | 12.172574 | 2024-02-05 to 2024-08-05 | 0
coinbase | 1× | 1 | unscaled | -2.895602 | 2023-04-04 to 2023-10-04 | 7.205333 | 2023-09-20 to 2024-03-20 | 0
coinbase | 1× | 1 | scaled | -3.430361 | 2024-12-18 to 2025-06-18 | 7.205333 | 2023-09-20 to 2024-03-20 | 0
alpaca | 1× | 1 | barbell500 | -7.501407 | 2024-03-09 to 2024-09-09 | 12.173050 | 2024-02-05 to 2024-08-05 | 0
alpaca | 1× | 1 | unscaled | -2.887281 | 2023-04-04 to 2023-10-04 | 7.202645 | 2023-09-20 to 2024-03-20 | 0
alpaca | 1× | 1 | scaled | -2.887281 | 2023-04-04 to 2023-10-04 | 7.202645 | 2023-09-20 to 2024-03-20 | 0
coinbase | 2× | 0 | barbell500 | -6.049070 | 2024-03-09 to 2024-09-09 | 10.620033 | 2024-02-05 to 2024-08-05 | 0
coinbase | 2× | 0 | unscaled | -3.570367 | 2023-04-04 to 2023-10-04 | 7.690409 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 0 | scaled | -5.203781 | 2024-12-18 to 2025-06-18 | 7.690409 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | barbell500 | -6.103328 | 2024-03-09 to 2024-09-09 | 10.624021 | 2024-02-05 to 2024-08-05 | 0
alpaca | 2× | 0 | unscaled | -3.556595 | 2023-04-04 to 2023-10-04 | 7.732495 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | scaled | -3.556595 | 2023-04-04 to 2023-10-04 | 7.732495 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 1 | barbell500 | -7.756386 | 2024-03-09 to 2024-09-09 | 12.310761 | 2024-04-26 to 2024-10-26 | 0
coinbase | 2× | 1 | unscaled | -3.542718 | 2023-04-04 to 2023-10-04 | 7.273817 | 2023-09-20 to 2024-03-20 | 0
coinbase | 2× | 1 | scaled | -3.977976 | 2024-12-18 to 2025-06-18 | 7.361564 | 2024-12-27 to 2025-06-27 | 0
alpaca | 2× | 1 | barbell500 | -7.791983 | 2024-03-09 to 2024-09-09 | 12.333025 | 2024-04-26 to 2024-10-26 | 0
alpaca | 2× | 1 | unscaled | -3.534426 | 2023-04-04 to 2023-10-04 | 7.271121 | 2023-09-20 to 2024-03-20 | 0
alpaca | 2× | 1 | scaled | -3.534426 | 2023-04-04 to 2023-10-04 | 7.271121 | 2023-09-20 to 2024-03-20 | 0
coinbase | 3× | 0 | barbell500 | -6.334131 | 2024-03-09 to 2024-09-09 | 10.744456 | 2024-02-05 to 2024-08-05 | 0
coinbase | 3× | 0 | unscaled | -4.244225 | 2023-04-04 to 2023-10-04 | 7.872841 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 0 | scaled | -5.784584 | 2024-12-18 to 2025-06-18 | 7.872841 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | barbell500 | -6.388515 | 2024-03-09 to 2024-09-09 | 10.748509 | 2024-02-05 to 2024-08-05 | 0
alpaca | 3× | 0 | unscaled | -4.230499 | 2023-04-04 to 2023-10-04 | 7.915265 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | scaled | -4.230499 | 2023-04-04 to 2023-10-04 | 7.915265 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 1 | barbell500 | -8.049986 | 2024-03-09 to 2024-09-09 | 12.679162 | 2024-04-26 to 2024-10-26 | 0
coinbase | 3× | 1 | unscaled | -4.177610 | 2023-04-04 to 2023-10-04 | 7.498079 | 2024-12-27 to 2025-06-27 | 0
coinbase | 3× | 1 | scaled | -4.544740 | 2024-12-18 to 2025-06-18 | 7.703820 | 2024-12-27 to 2025-06-27 | 0
alpaca | 3× | 1 | barbell500 | -8.085605 | 2024-03-09 to 2024-09-09 | 12.701571 | 2024-04-26 to 2024-10-26 | 0
alpaca | 3× | 1 | unscaled | -4.169346 | 2023-04-04 to 2023-10-04 | 7.350454 | 2024-12-27 to 2025-06-27 | 0
alpaca | 3× | 1 | scaled | -4.169346 | 2023-04-04 to 2023-10-04 | 7.544630 | 2024-12-27 to 2025-06-27 | 0

## Parameter sensitivity

Cross paired Donchian 44/16, 55/20, 66/24 with 3.2%, 4%, 4.8% entry volatility caps, 96/120/144-session gains, 16/20/24-session volatility and SPY ranks 85/90/95 × 97/99. The 20-session SPY variance must strictly exceed a nearest rank from 252 earlier observations for half or quarter exposure. Equal outcomes remain distinct settings.

Each row excludes only the frozen center. Count zero episodes and strict DD limits before truncation. The joint count intersects parameter IDs across every row. The JSON grid follows parameter order, with metrics then funded entries by sleeve.

Venue | Cost | Lag | Under 10% | Under 15% | Worst neighbor DD % | Total hard / peak episodes
---|---:|---:|---:|---:|---:|---:
coinbase | 1× | 0 | 345/485 | 485/485 | 13.636049 | 0 / 0
alpaca | 1× | 0 | 341/485 | 485/485 | 14.004793 | 0 / 0
coinbase | 1× | 1 | 482/485 | 485/485 | 10.354487 | 0 / 0
alpaca | 1× | 1 | 479/485 | 485/485 | 10.341216 | 0 / 0
coinbase | 2× | 0 | 295/485 | 485/485 | 14.963866 | 0 / 0
alpaca | 2× | 0 | 290/485 | 484/485 | 15.353668 | 0 / 2
coinbase | 2× | 1 | 465/485 | 485/485 | 11.312345 | 0 / 0
alpaca | 2× | 1 | 467/485 | 485/485 | 11.412450 | 0 / 0
coinbase | 3× | 0 | 230/485 | 476/485 | 16.538809 | 0 / 16
alpaca | 3× | 0 | 229/485 | 470/485 | 16.932719 | 0 / 31
coinbase | 3× | 1 | 427/485 | 485/485 | 12.299156 | 0 / 0
alpaca | 3× | 1 | 437/485 | 485/485 | 12.541304 | 0 / 0
