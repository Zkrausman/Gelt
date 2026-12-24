# Batch 23 · Does a BTC trend gate or a variable sleeve split help the $500 barbell?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

The 20-day inverse-volatility split lowered maximum drawdown in **12 of
12** matched Train+Val cases. It also increased gross turnover in all 12.
Net return rose in five Coinbase cases and fell in the other seven cases,
including every Alpaca case. At 3× costs with no delay, Alpaca net fell
from 91.614784% to 84.249646% while maximum drawdown fell from 7.915265%
to 6.778554%.

The BTC gate vetoed **zero** eligible entries across the entire grid.
Each path entered ETH only twice. All five SMA windows left results
unchanged, including when paired with the variable split. Synthetic tests
exercise a veto, but this sample cannot tell us how much protection it
would offer. No rule or parameter was selected.

## Matched account results

Each pair is **net % / maximum drawdown %** on the full $500. The gate
alone matched the control and both changes together matched the split.
The last two columns give control → split. Gross turnover counts both
sides of trades, including trims and adds, in multiples of $500 per year.
The last column shows the minimum net return across 737 overlapping
six-calendar-month slices per path.

Venue | Cost | Extra lag | Control | 20-day split | Gross turnover/year | Worst six months %
---|---:|---:|---:|---:|---:|---:
Coinbase | 1× | 0 | 96.674616 / 7.511261 | 98.192360 / 5.986862 | 22.046739 → 23.869822 | -2.893478 → -2.071768
Alpaca | 1× | 0 | 100.908873 / 7.553013 | 97.078093 / 6.055291 | 21.706625 → 23.913967 | -2.879659 → -2.053340
Coinbase | 2× | 0 | 91.810047 / 7.690409 | 92.107338 / 6.223566 | 22.000635 → 23.829721 | -3.570367 → -2.679987
Alpaca | 2× | 0 | 96.247598 / 7.732495 | 91.626179 / 6.369029 | 21.661367 → 23.884131 | -3.556595 → -2.661621
Coinbase | 3× | 0 | 86.974947 / 7.872841 | 83.556530 / 6.658766 | 21.953757 → 23.478576 | -4.244225 → -3.284430
Alpaca | 3× | 0 | 91.614784 / 7.915265 | 84.249646 / 6.778554 | 21.615331 → 23.537449 | -4.230499 → -3.266126
Coinbase | 1× | 1 | 98.792835 / 7.205333 | 101.976284 / 6.416324 | 21.914981 → 22.888421 | -2.895602 → -2.895602
Alpaca | 1× | 1 | 101.933466 / 7.202645 | 101.536304 / 6.467817 | 21.570471 → 22.666469 | -2.887281 → -2.887281
Coinbase | 2× | 1 | 93.951325 / 7.273817 | 97.114227 / 6.512352 | 21.853497 → 22.815752 | -3.542718 → -3.542718
Alpaca | 2× | 1 | 97.300510 / 7.271121 | 96.638404 / 6.677132 | 21.509843 → 22.585222 | -3.534426 → -3.534426
Coinbase | 3× | 1 | 89.129185 / 7.498079 | 92.289683 / 6.840009 | 21.782435 → 22.739087 | -4.177610 → -4.177610
Alpaca | 3× | 1 | 92.685891 / 7.350454 | 91.780733 / 7.023423 | 21.439632 → 22.500163 | -4.169346 → -4.169346

Every full path recorded **H/P = 0/0**. No slice crossed either threshold.
H counts separate episodes of equity ≤ $425, P counts separate episodes
of loss ≥ 15% from the running peak. These are audit counters. The
simulation continues after a breach. Each slice starts from its own
opening mark and resets its peak, with the same absolute $425 threshold.
Slices share observations and carry the existing book across boundaries.

## Stability without selection

We crossed BTC SMA off/80/90/100/110/120 with split off/16/18/20/22/24,
holding entry, exit, costs and ETF ranking fixed. The table applies to
each of the six BTC settings. Each cell compares with the fixed control
in the same venue, fee and lag case. The 432 paths reuse the same history.

Risk window (days) | Higher net | Lower maximum DD | DD range % | Cap changes
---|---:|---:|---:|---:
16 | 4/12 | 12/12 | 6.013505–7.130774 | 9–23
18 | 5/12 | 12/12 | 5.988929–7.068553 | 9–23
20 | 5/12 | 12/12 | 5.986862–7.023423 | 9–24
22 | 4/12 | 12/12 | 6.076734–7.240429 | 9–24
24 | 4/12 | 12/12 | 6.046313–7.215454 | 9–24

## Decision and accounting rules

- **Control.** Start each sleeve at $225 and keep $50 idle. The
  [Batch 22 control](batch22-chandelier-hysteresis.md) pairs
  `crypto_55_20_volcap` with `macro6_lowvol_60`. BTC/USD and ETH/USD
  compete for one position on a 55-day closing breakout with 20-day
  population volatility strictly below 4%. Exit on a new 20-day low.
  Rank GLD, QQQ, SMH, TLT and XLE each session by positive 120-session
  gain squared over 20-session population variance, excluding zero
  variance. SPY supplies the calendar. Break ties alphabetically.
- **Gate.** For a flat book whose winner is ETH, require the last
  completed BTC close to exceed the SMA including that close. A tie or
  short history blocks the entry. There is no runner-up substitution,
  BTC veto or forced sale of held ETH.
- **Split.** Measure the matched fixed sleeves’ prior daily open-to-open
  simple returns after costs. This keeps the risk estimate independent
  of candidate trades. Carried ETF marks and cash days count. Use equal
  targets until the full window is available or if both volatilities
  vanish. Otherwise ETF receives $450 × crypto volatility divided by the
  sum of volatilities, bounded to $150–$300. Exact squared comparisons
  determine the largest whole cent within the bounded target. Crypto
  receives the balance. A single zero-volatility leg gets $300. The
  reserve stays separate even when a sleeve has no position.
- **Freeze.** Reconsider only on shared opens. Require the account to be
  at its running high on the last completed decision mark, the previous
  mark and the pretrade fill mark. Otherwise freeze the targets and
  skip transfers, trims and adds. Normal exits, switches and new entries
  still use the last targets. Check for drift at every eligible
  shared open even when the caps stay the same.
  Sell before buying and move only uninvested surplus toward a shortfall.
  Apply $50 crypto and $25 ETF deadbands. Each buy or add needs at least
  $150 crypto or $100 ETF of gross notional after allowing for fees.
  A $150 fee-inclusive crypto target can therefore leave cash idle.
- **Timing.** Use only prior completed closes for signals. Execute at
  the next open or one further available open of the traded market.
  Delay risk inputs by one daily mark in the lagged run. Carry ETF
  marks on closures. Charge 25 bp crypto and 5 bp ETF each way at 1×,
  scaling both costs together. Liquidate at the final common open.
  Fills are hypothetical. There is no evidence here about intraday
  losses, actual fills, independent future returns or a combined 2022
  bear market.

## Reproduce and inspect

Run `python3 -m research.campaigns.batch23_btcgate_invvol_trainval` from
the checkout root. Standard output is the [derived JSON](batch23-btcgate-invvol.json).
The common window contains 921 daily marks from 2023-03-05 through
2025-09-10 UTC. Under `/home/zack/.local/share/gelt-datalake` the
Batch 11 loader verifies only `trainval-coinbase-1d-pre20250911`,
`trainval-alpaca-1d-pre20250911` and `trainval-macro-etf-6-1d`.
The first two have pinned Batch 7 provenance. The last uses Batch 8
manifest and session pins, with earlier ETF history for warm-up.

Each case indexes the common grid by zero-based position. Every row
includes rolling extrema and breach counts. Four centers also include
all slices in window order. The per-sleeve annual rates count crypto
exits and ETF transitions, including cash, over 920 elapsed days.
They are exact ratios. Dollar and percentage displays truncate to six
places. Comparisons use unrounded fractions. The [spec](../specs/FLEET-721.md)
records verification. The original [qualification failure](HYPOTHESIS_LEDGER.md)
stands. Holdout stayed sealed.
