# Batch 24 · Can smaller entries protect a sleeve after a loss?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**The 8% throttle reduced net return in 11 of 12 combined cases.**
Maximum drawdown improved in all six cases with no extra lag and
worsened in all six with one extra session. On the standalone 2022 ETF
test it reduced return in all six cases and never improved drawdown.

At 2× costs with no delay, 2022 account drawdown stayed at **14.435390%**
while net fell from 15.834496% to 13.471056%. Only two ETF entries used
half size in that case. The rule leaves an existing position exposed until
its ordinary exit. The earlier [Batch 19 SPY rule](batch19-maker-crisis-alpha.md)
could resize during the trade. The [Batch 23 split](batch23-btcgate-invvol.md)
could transfer capital between sleeves. This experiment does neither.

## Combined $500 account

Both sleeves start with $225 and keep separate cash balances. An extra
$50 stays idle. Each pair is **net return % / maximum drawdown %**.
“ETF half” counts reduced entries. “Crypto skips” counts entry attempts
blocked by the $150 floor. The final column gives the worst six-month
return for the control and then for the 8% rule.

Venue | Fees | Lag | Control | 8% throttle | ETF half | Crypto skips | Worst six months %
---|---:|---:|---:|---:|---:|---:|---:
Coinbase | 1× | 0 | 96.674616 / 7.511261 | 89.538236 / 7.393454 | 23 | 0 | -2.893478 → -3.470746
Alpaca | 1× | 0 | 100.908873 / 7.553013 | 93.772493 / 7.393003 | 23 | 0 | -2.879659 → -3.456927
Coinbase | 2× | 0 | 91.810047 / 7.690409 | 86.140340 / 7.466361 | 24 | 0 | -3.570367 → -3.940977
Alpaca | 2× | 0 | 96.247598 / 7.732495 | 97.513887 / 7.446800 | 24 | 1 | -3.556595 → -3.927205
Coinbase | 3× | 0 | 86.974947 / 7.872841 | 73.979441 / 7.628100 | 26 | 0 | -4.244225 → -5.628787
Alpaca | 3× | 0 | 91.614784 / 7.915265 | 85.745127 / 7.549742 | 26 | 1 | -4.230499 → -4.397274
Coinbase | 1× | 1 | 98.792835 / 7.205333 | 85.545405 / 7.363260 | 23 | 0 | -2.895602 → -3.675148
Alpaca | 1× | 1 | 101.933466 / 7.202645 | 88.686036 / 7.360517 | 23 | 0 | -2.887281 → -3.173424
Coinbase | 2× | 1 | 93.951325 / 7.273817 | 81.258605 / 7.416560 | 23 | 0 | -3.542718 → -4.154756
Alpaca | 2× | 1 | 97.300510 / 7.271121 | 92.676293 / 7.413815 | 23 | 1 | -3.534426 → -3.623579
Coinbase | 3× | 1 | 89.129185 / 7.498079 | 78.072572 / 7.506729 | 24 | 0 | -4.177610 → -4.081980
Alpaca | 3× | 1 | 92.685891 / 7.350454 | 89.881985 / 7.468805 | 24 | 1 | -4.169346 → -4.073716

## Standalone 2022 ETF stress

Trade $225 and leave $275 idle. Carry holdings, equity, sleeve peak and
throttle state from the full pinned ETF history into the year. Measure
account return and local drawdown from the 2021-12-31 mark through
2022-12-31. No crypto observations enter this comparison.

Fees | Lag | Control | 8% throttle | ETF half | Worst six months %
---|---:|---:|---:|---:|---:
1× | 0 | 15.899594 / 14.381118 | 13.513756 / 14.381118 | 2 | -8.682701 → -10.070031
2× | 0 | 15.834496 / 14.435390 | 13.471056 / 14.435390 | 2 | -8.788377 → -10.154895
3× | 0 | 15.768831 / 14.490073 | 13.427984 / 14.490073 | 2 | -8.894857 → -10.240405
1× | 1 | 13.204453 / 14.339480 | 11.083181 / 14.451156 | 2 | -8.910885 → -10.274055
2× | 1 | 13.128364 / 14.395247 | 11.027924 / 14.505264 | 2 | -9.019935 → -10.360448
3× | 1 | 13.051606 / 14.451450 | 10.972200 / 14.559780 | 2 | -9.129840 → -10.447493

## Threshold sensitivity

Counts compare each setting with its paired fixed control. Every setting
uses the same threshold in both sleeves, applied to each sleeve’s own
equity. Only one combined case improved net at 8%, Alpaca at 2× with
no extra lag. None of the other thresholds improved net in either
sample. No threshold was selected.

Threshold | Higher net, combined | Lower DD, combined | Higher net, 2022 | Lower DD, 2022
---|---:|---:|---:|---:
6.4% | 0/12 | 7/12 | 0/6 | 3/6
7.2% | 0/12 | 7/12 | 0/6 | 4/6
8.0% | 1/12 | 6/12 | 0/6 | 0/6
8.8% | 0/12 | 0/12 | 0/6 | 0/6
9.6% | 0/12 | 0/12 | 0/6 | 0/6

All 108 full paths recorded **H/P = 0/0**, with no breaches in the
rolling windows. H counts separate episodes at or below $425. P counts
separate episodes at or beyond 15% loss from the running account peak.
The audit continues to count recurring episodes. A separate first-stop
calculation allows liquidation only on each market’s next available open.
No observed path exercised that stop. Synthetic tests cover it.

## What the throttle changes

- The fixed pair uses `crypto_55_20_volcap` and `macro6_lowvol_60`.
  BTC/USD and ETH/USD compete on a 55-day breakout with 20-day return
  volatility below 4%. Exit on a 20-day low. Each ETF session ranks
  GLD, QQQ, SMH, TLT and XLE by positive 120-session gain squared over
  20-session population variance. SPY supplies the calendar.
- Signals use completed closes. Charge 25 bp crypto and 5 bp ETF on
  each side before stress. Lag 0 fills at the next open. Lag 1 delays
  the signal by one additional traded session. The risk check uses
  actual sleeve equity at the fill, including any normal exit fee before
  a replacement. ETF marks carry over closures.
- At or beyond the threshold, limit subsequent entries to a $112.50
  fee-inclusive budget. An ETF buy needs $100 gross. Crypto needs $150,
  so a throttled breakout stays in cash. A missed breakout creates no
  holding or pending order. Positions keep their units through both
  activation and recovery. Ordinary exits and switches remain available.
- Release at the prior sleeve peak or after 20 consecutive completed
  flat intervals on that sleeve’s calendar. The exit starts the clock.
  A new holding interrupts it. At expiry start a new episode from current
  equity so a realized loss cannot permanently lock the sleeve in cash.
  There is no inter-sleeve funding.

## Evidence and limits

The [derived matrix](batch24-dd-throttle.json) includes source pins,
costs, turnover, episodes, triggers, releases and zero-based window indexes.
The common window has 921 daily marks from 2023-03-05 to 2025-09-10 UTC.
The 737 common and 182 standalone six-calendar-month windows overlap.
Each uses its own starting equity and account peak with the existing
positions. The windows do not provide independent replications. The
matrix stores all slices for control and center and rolling extremes
and breach counts for each neighbor. Percentages truncate at six places.

These are hypothetical open fills. There is no evidence of intraday
drawdown, actual execution, combined 2022 performance or future returns.
The original [qualification failure](HYPOTHESIS_LEDGER.md) stands.
See the [reproduction and verification record](../specs/FLEET-728.md).
