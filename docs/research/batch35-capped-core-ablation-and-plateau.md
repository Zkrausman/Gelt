# Batch 35 · What protected capped core in 2022?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**The SPY veto explains the 2022 protection.** At double costs, it cut
account drawdown from 15.44% to 3.37%. The ETF budget ceiling had no
effect in the standalone stress. All 26 neighbors and the fixed center
cleared both historical screens, but their returns varied widely.
The idle-cash pullback raised 2022 return at the cost of deeper drawdown
and reduced combined return at all three fee tiers on both venues.

## Isolating the two rules

These are full-window observations at 2× costs. The uncapped InvVol ETF
budget ranges from $150 to $300 in the combined book. The fixed $225
standalone book makes the ceiling redundant in 2022. The two pairs of
identical bear results match exactly at all costs.

| Window | Rules | Net % | Max DD % | ETF opens invested | Veto cash opens | ETF cost $ | Crypto cost $ |
|---|---:|---:|---:|---:|---:|---:|---:|
| 2022 ETF | Neither | 10.252633 | 15.441928 | 133 | 0 | 0.951315 | 0.000000 |
| 2022 ETF | SPY only | 6.989201 | 3.369248 | 48 | 195 | 4.084985 | 0.000000 |
| 2022 ETF | Budget only | 10.252633 | 15.441928 | 133 | 0 | 0.951315 | 0.000000 |
| 2022 ETF | Both | 6.989201 | 3.369248 | 48 | 195 | 4.084985 | 0.000000 |
| Coinbase | Neither | 98.403273 | 5.329511 | 631 | 0 | 25.284007 | 24.108954 |
| Coinbase | SPY only | 96.904484 | 5.347472 | 626 | 5 | 25.430832 | 24.167529 |
| Coinbase | Budget only | 96.326356 | 5.329511 | 631 | 0 | 20.755681 | 24.133474 |
| Coinbase | Both | 94.769372 | 5.329511 | 626 | 5 | 20.763301 | 24.192048 |
| Alpaca | Neither | 99.565734 | 5.341169 | 631 | 0 | 25.308937 | 24.381399 |
| Alpaca | SPY only | 98.162878 | 5.341169 | 626 | 5 | 25.450296 | 24.441714 |
| Alpaca | Budget only | 98.028565 | 5.341169 | 631 | 0 | 20.755309 | 24.405790 |
| Alpaca | Both | 96.535392 | 5.384500 | 626 | 5 | 20.761362 | 24.466105 |

In 2022 the veto kept the book in cash on 195 opens. Without it the
account hit the peak breaker on July 14 at all costs, sold XLE the next
day and stayed flat. Those halted days count as uninvested. The veto
reduced 2× net by 3.26 percentage points and raised ETF costs by $3.13
as the strategy continued trading.

In Train+Val the veto excluded only five winners. At a fixed veto setting,
adding the budget ceiling changed no invested-session counts. With the
veto active it saved about $4.64 in total costs on Coinbase and $4.66 on
Alpaca, yet lowered net by 2.14 and 1.63 points respectively. Neither the
ceiling alone nor the full rule improved drawdown over the baseline to
six decimals on either venue. The full rule increased Alpaca drawdown.

## Stress across 27 fixed settings

Returns below use 2× costs. Each combined triplet follows the BTC window
order **21 / 28 / 35**. The 2022 drawdown column takes the maximum across
all costs. The predeclared center is 120 gain sessions, 200 SPY sessions
and 28 BTC returns.

| Gain | SPY | 2022 net % | Worst 2022 DD % | Coinbase net % | Alpaca net % | Passed of 3 |
|---|---:|---:|---:|---:|---:|---:|
| 90 | 150 | 5.323299 | 4.702732 | 88.345820 / 89.998069 / 66.356997 | 89.834870 / 90.893694 / 66.372664 | 3 |
| 90 | 200 | 8.280865 | 3.415972 | 87.366056 / 88.345415 / 68.333234 | 87.769509 / 89.094462 / 68.386433 | 3 |
| 90 | 250 | 16.860488 | 3.270665 | 88.600200 / 89.321262 / 65.477101 | 89.043743 / 90.175338 / 79.294934 | 3 |
| 120 | 150 | 3.663196 | 5.463322 | 89.369200 / 93.467696 / 85.649459 | 89.321595 / 96.323162 / 85.622973 | 3 |
| 120 | 200 | 6.989201 | 3.457292 | 89.842625 / 94.769372 / 86.234415 | 89.794211 / 96.535392 / 86.207519 | 3 |
| 120 | 250 | 15.372652 | 3.186632 | 92.111843 / 96.928346 / 88.877138 | 92.068270 / 98.591572 / 88.871479 | 3 |
| 150 | 150 | -2.029727 | 5.041900 | 93.147424 / 97.053305 / 78.801652 | 92.890670 / 99.176646 / 78.856299 | 3 |
| 150 | 200 | 0.603186 | 3.669546 | 92.421844 / 96.386612 / 78.055629 | 92.165633 / 98.966969 / 78.111350 | 3 |
| 150 | 250 | 8.649178 | 3.475494 | 95.256108 / 99.605179 / 81.352190 | 94.997254 / 101.434185 / 81.406167 | 3 |

All grid paths had zero trips and zero dust. Worst drawdowns were 5.46%
in 2022, 11.20% on Coinbase and 11.23% on Alpaca. Passing the risk limits
did not make returns stable. The 150/150 ETF pair lost 2.03% in 2022 at
double costs. Changing only the signed window from 28 to 35 cut combined
net for every ETF pair on both venues. No grid setting was selected.

## Using idle ETF cash

The frozen center limits the **allocation**. Appreciation can carry the
marked position above $225. For example, an independent calculation
found a 2022 peak position of $253.98 at 2×. To isolate the pullback
under a strict exposure limit, both arms below trim any excess at each
observed ETF open, selling at least $10 when a trim is needed. This
bounds post-trade exposure, with no claim about intraday prices or
overnight gaps. The largest post-trade holding was $224.986284.

The two arms share the same core-only sizing signal and use separate
accounts. Within each account one ETF book owns all cash and shares.
When the core signal is empty, including after a veto, the blend may
enter the [Batch 34 pullback](batch34-orthogonal-meanrev-and-options.md).
It uses the smallest of the volatility budget, current ETF limit and
available ETF cash after transfers. A holding exits on recovery, after
five sessions, on a returning core signal or on mandatory liquidation.
A returning core pays both sides even for the same ticker. Dip exits
cannot trigger another dip at the same open.

The cost difference includes both sleeves and any changes to later
fills. Dip cost counts only those ETF trades attributable to the pullback.

| Window | Cost | Core net % | Blend net % | Core DD % | Blend DD % | Entries | Dip opens | Dip cost $ | Δ total cost $ |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 2022 ETF | 1× | 7.189119 | 7.610650 | 3.287918 | 3.452895 | 6 | 15 | 0.965505 | 0.965505 |
| 2022 ETF | 2× | 6.777030 | 7.005345 | 3.375717 | 3.555923 | 6 | 15 | 1.930045 | 1.930045 |
| 2022 ETF | 3× | 6.365352 | 6.400645 | 3.463946 | 3.659781 | 6 | 15 | 2.893622 | 2.893622 |
| Coinbase | 1× | 98.396563 | 98.129598 | 5.192072 | 5.192072 | 1 | 4 | 0.111691 | 0.107133 |
| Coinbase | 2× | 92.834531 | 92.538469 | 5.328500 | 5.334244 | 1 | 4 | 0.223270 | 0.220360 |
| Coinbase | 3× | 88.216421 | 87.897711 | 5.616593 | 5.626320 | 1 | 4 | 0.334737 | 0.330037 |
| Alpaca | 1× | 100.291115 | 100.017768 | 5.203703 | 5.203703 | 1 | 4 | 0.111691 | 0.110348 |
| Alpaca | 2× | 95.479000 | 95.182937 | 5.416643 | 5.425093 | 1 | 4 | 0.223270 | 0.220360 |
| Alpaca | 3× | 91.278505 | 90.959795 | 5.722346 | 5.732148 | 1 | 4 | 0.334737 | 0.330037 |

In 2022 at 2× the blend invested on 63 opens instead of 48. Its $3.07
incremental profit before costs fell to $1.14 after $1.93 of extra fees.
Drawdown rose by 0.18 points. At 3× only 0.04 points of additional net
return remained. In Train+Val one dip used four of five vetoed opens
on each venue. At 2× each account lost $1.26 before incremental costs
and another $0.22 in fees relative to its matched control. The single
shared ETF opportunity provides little evidence about repeatability.

Both strict arms passed the screens. Against the original budget-only
implementation of the full rule, the 2× blend also earned slightly more
in 2022 and less on each combined venue, with deeper drawdown in all
three comparisons. The matched comparison above separates the impact
of trimming appreciated positions from the impact of adding the dip.

## Protocol and limits

Every $500 account starts flat. The 2022 UTC stress covers 251 ETF opens
from January 3 through December 30 with $275 idle. Earlier closes only
warm the indicators. No crypto prices, returns, trades or InvVol transfers
enter this window. The ETF grid has just nine settings. The three BTC
windows share each 2022 result, as do both venue comparisons.

Combined Train+Val spans March 5, 2023 through September 10, 2025 UTC.
Each venue has 921 daily observations and 632 ETF opens. Two $225 books
share a $50 untouched reserve. Each run has its own equal-budget reference
books. The 20-return InvVol split uses their completed marks and resizes
at eligible highs. The reference breakout state is independent of traded
fills. The cap leaves the excess idle without raising the crypto target.
Fees, equity highs and cash available for transfer can change subsequent
allocations.

Daily LowVol ranks positive gains by squared gain divided by variance of
the last 20 returns. Rank first, then require SPY strictly above its moving
average for QQQ, SMH or XLE. GLD and TLT are exempt. A veto leaves cash
with no runner-up. The BTC signed-variance gate governs both coins
alongside 55/20 breakout and entry-only VolCap. Signals end at the prior
close. Trades use the next open. Account breakers latch and force liquidation
at the next available open. The final open liquidates remaining positions.
Base per-side costs are 5 bp on ETFs and 25 bp on crypto.

Every tier must avoid trips and keep account drawdown strictly below
12% in 2022 and 15% on each combined venue. Combined books must have
zero dust at every tier and positive 2× net on each venue. The 2022 test
has no return threshold. These overlapping historical paths cannot establish
independent qualification.

The [JSON record](batch35-capped-core-ablation-and-plateau.json) retains
all fee tiers, exact decimals and recurring quotients as numerator/denominator
strings. Only display values are rounded. See [reproduction](../specs/FLEET-779.md)
for the compiled command and pins. Inputs under
`~/.local/share/gelt-datalake/` were limited to `trainval-macro-etf-6-1d`,
`trainval-coinbase-1d-pre20250911` and `trainval-alpaca-1d-pre20250911`.
The sealed period stayed untouched. No retuning, selection or activation.
