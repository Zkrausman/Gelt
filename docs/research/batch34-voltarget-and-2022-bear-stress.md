# Batch 34 · Do ETF drawdown defenses survive 2022?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**Both defenses cleared the historical 2022 gate at all three costs.**
At 2× fees, volatility targeting cut account drawdown from 15.44% to
4.89%, while the capped core recorded 3.37%. Both earned less than
their respective controls on each combined Train+Val venue. Neither
result supports qualification or a new parameter search.

## 2022 ETF stress

The account had 251 ETF sessions. Each row shows 2× fees, alongside
the worst drawdown and total trips across all three costs. The fixed
and InvVol references share one standalone control.

| Rule | Net % | Max DD % | Invested sessions | Floor cash | SPY veto | Worst DD % | Trips |
|---|---:|---:|---:|---:|---:|---:|---:|
| LowVol | 10.252633 | 15.441928 | 133 | 0 | 0 | 15.444077 | 3 |
| Floor only | 6.563126 | 9.695706 | 60 | 183 | 0 | 9.930196 | 0 |
| Volatility target | 2.140927 | 4.886461 | 60 | 183 | 0 | 5.005328 | 0 |
| Capped core | 6.989201 | 3.369248 | 48 | 0 | 195 | 3.457292 | 0 |

The floor alone reduced 2× drawdown by 5.75 percentage points.
With the same 60 invested sessions, changing size reduced it another
4.81 points and lowered net by 4.42 points. Both paths skipped 183
of 243 positive signals. That time in cash explains part of the
protection. The core vetoed 195 equity winners.

LowVol tripped its peak breaker once per tier on July 14 and sold XLE
on July 15. Its remaining idle days include the halt. The earlier
[Batch 18 stress](batch18-volcap-lowvol-plateau.md) carried positions and gains into
2022. This test starts flat with $500, so its control differs.

## Combined Train+Val at 2× fees

The table shows full account returns and drawdowns in percent. Every
combined path avoided trips, halts and dust at 1×, 2× and 3×.

| Rule | Coinbase net | Coinbase DD | Alpaca net | Alpaca DD | Invested / 632 ETF sessions |
|---|---:|---:|---:|---:|---:|
| Fixed LowVol | 98.485007 | 7.489307 | 106.288672 | 7.489386 | 631 |
| Floor only | 91.456115 | 6.993738 | 99.259781 | 6.993671 | 538 |
| Volatility target | 80.874284 | 7.285702 | 88.677950 | 7.285723 | 538 |
| InvVol LowVol | 98.403273 | 5.329511 | 99.565734 | 5.341169 | 631 |
| Capped core | 94.769372 | 5.329511 | 96.535392 | 5.384500 | 626 |

Both floor-aware paths skipped 93 signals. On the remaining opens,
volatility targeting increased ETF trade sides from 110 to 160.
Its drawdown exceeded the floor-only result on both venues. The
core vetoed five signals. Its drawdown matched InvVol on Coinbase
to six decimals and increased slightly on Alpaca. The core changes
two rules together, so these combined results cannot isolate the
effect of the budget ceiling.

## What the comparisons measure

All paths start with $500. The historical bear test runs from January 1
through December 31, 2022 UTC. It places $225 in the ETF book and
leaves $275 idle. The first eligible open uses prior closes from the
Macro-6 tape, which begins July 27, 2020. The last open liquidates
the book. No crypto data enters this test. A rule fails if **any** fee
tier reaches 12% account drawdown or trips a breaker. This is a known
historical stress period, with no independent qualification value.

The combined Train+Val account runs March 5, 2023 through September 10,
2025 UTC. It starts afresh with $225 per sleeve and $50 in reserve.
All rules use the same BTC signed-variance and 55/20 breakout with
entry-only VolCap on BTC and ETH. Both venues must have positive 2×
net, less than 15% drawdown, zero trips, no halt and no dust across
the required tiers. The ETF stress gate is additional.

All returns include trading costs. Base costs are 5 bp per ETF side
and 25 bp per crypto side. Each path replays at 1×, 2× and 3×.
Account values use post-cost opening marks, carrying ETF marks on
closed days. A $425 floor or a 15% decline from the account peak
latches a halt. Liquidation occurs at the next available open.
Simultaneous floor and peak breaches count as one trip.

## Fixed rules

Daily LowVol ranks GLD, QQQ, SMH, TLT and XLE by positive 120-session
gain divided by 20-session volatility. It excludes zero variance and
breaks ties alphabetically. All decisions use completed closes. A veto
leaves cash without substituting the next fund.

- **Volatility target.** On a fixed $225 book, use the winning ETF's
  population variance of the last 20 daily simple returns times 252.
  For annual variance V, choose the greatest whole number of cents
  x ≤ 22,500 with x²V ≤ 2,700². At 27% volatility this gives $100
  gross. Any higher volatility leaves the book in cash. Pay fees from
  available sleeve cash and reduce the buy if necessary. Require $100
  gross for every entry or add. Trim excess exposure at the next open,
  selling at least $10. Those constraints can leave exposure below
  target. Unused dollars earn zero and never fund the crypto sleeve.
- **Floor-only control.** Apply the same below-$100 veto to ordinary
  fixed LowVol, using its full budget on eligible entries. Compare with
  unrestricted LowVol for the cash effect, then with volatility targeting
  for the additional effect of changing traded size and turnover.
- **Capped core.** Require the last SPY close to exceed the mean of the
  last 200 SPY closes for QQQ, SMH and XLE. GLD and TLT remain eligible.
  In the combined account, use the standard 20-day InvVol control with
  the same veto, clamping the ETF budget to $225 before transfers or
  buys. Leave any excess idle. The crypto budget does not increase to
  absorb it. The cap limits new allocations, and existing positions can
  appreciate between rebalances. In 2022 every path starts with a fixed
  $225 ETF budget, so the comparison isolates the SPY veto.

[Batch 19](batch19-maker-crisis-alpha.md) used SPY volatility ranks
for discrete sizing. [Batch 27](batch27-trend200-manifest.md) checked
the winning fund's own trend. Here the winning fund supplies absolute
volatility, while SPY supplies the separate equity gate. No parameters
were changed after observing results.

## Evidence limits

The [exact record](batch34-voltarget-and-2022-bear-stress.json) and
[reproduction instructions](../specs/FLEET-776.md) identify the three
isolated Train+Val inputs. Sessions invested count ETF opens ending
with a holding. Floor and SPY counts exclude forced liquidation and
halted sessions. Repeated standalone controls represent the same
observations. Neither the historical stress nor reused Train+Val can
establish future returns, actual fills or intraday risk.
