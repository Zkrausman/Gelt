# Batch 36 · Crypto washout rebounds

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**Five-day BTC remains active for research.** Reject three-day BTC
and both ETH rules. All 96 correlations were below 0.35, with a
maximum of 0.052951128. At double costs, five-day BTC's drawdown-day
Pearson correlation was 0.0326 on Coinbase and 0.0298 on Alpaca.
This descriptive screen requires low correlation at every tier,
positive net at double costs on both venues and no breaker trips.

Only the five-day BTC rule earned a positive net return at double costs
on both venues. It completed nine trades per venue. Its batch-local
deflated Sharpe estimates were about 0.394 and 0.356, far below 0.95.
Neither a profitable sample nor low correlation establishes repeatability.

## Four preregistered alternatives

Each account held at most one coin. At the next daily open, require a
flat ungated BTC/ETH 55/20 signal, a fresh 20-close low and at least
an 8% loss over three close-to-close intervals. Exit after three or
five bars, on trend resumption, after a breaker, or at the last open,
whichever comes first. A sale precludes reentry on the same open.
[Batch 12](../specs/FLEET-679.md) used a high-to-close decline, SMA200
filter and mean exit. These rules test a short time limit after a new low.

The sample covers 921 UTC daily opens from March 5, 2023 through
September 10, 2025. Each account starts at $500, with $275 idle.
The $225 entry cap includes costs. A gross buy must reach $150. Charge
25, 50 or 75 bp per side. Mark equity after costs, halt at $425 or a
15% decline from peak and liquidate at the next open. Net and maximum
drawdown are percentages of the whole account.
Fees are dollars. One trip latches the breaker for the remaining sample.

## Candidate accounts

| Venue | Rule | Cost | Trades | Net % | Max DD % | Fees $ | Trips | Local DSR |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| Coinbase | btc_3 | 1× | 9 | −0.7744 | 7.6783 | 9.6042 | 0 | 0.132001906 |
| Coinbase | btc_3 | 2× | 9 | −2.7205 | 8.5549 | 18.7908 | 0 | 0.083885462 |
| Coinbase | btc_3 | 3× | 9 | −4.5810 | 9.5006 | 27.5781 | 0 | 0.050639847 |
| Coinbase | btc_5 | 1× | 9 | 10.4097 | 4.8566 | 10.0981 | 0 | 0.466690689 |
| Coinbase | btc_5 | 2× | 9 | 8.3163 | 5.5796 | 19.9959 | 0 | 0.393972867 |
| Coinbase | btc_5 | 3× | 9 | 6.2211 | 6.4561 | 29.6213 | 0 | 0.325017547 |
| Coinbase | eth_3 | 1× | 13 | −2.5955 | 12.1099 | 13.5524 | 0 | 0.116719846 |
| Coinbase | eth_3 | 2× | 13 | −5.4028 | 13.5835 | 26.2991 | 0 | 0.078215378 |
| Coinbase | eth_3 | 3× | 13 | −7.9084 | 14.9362 | 38.3079 | 0 | 0.051583044 |
| Coinbase | eth_5 | 1× | 12 | −9.4341 | 14.2407 | 11.6768 | 0 | 0.043021982 |
| Coinbase | eth_5 | 2× | 11 | −10.7579 | 15.3989 | 21.1266 | 1 | 0.027508536 |
| Coinbase | eth_5 | 3× | 8 | −10.8855 | 15.0139 | 23.6727 | 1 | 0.013649125 |
| Alpaca | btc_3 | 1× | 9 | −0.8256 | 7.7056 | 9.6046 | 0 | 0.104171153 |
| Alpaca | btc_3 | 2× | 9 | −2.7694 | 8.5817 | 18.7916 | 0 | 0.069919986 |
| Alpaca | btc_3 | 3× | 9 | −4.6277 | 9.5099 | 27.5794 | 0 | 0.037323910 |
| Alpaca | btc_5 | 1× | 9 | 10.4099 | 4.8619 | 10.1018 | 0 | 0.407419431 |
| Alpaca | btc_5 | 2× | 9 | 8.3168 | 5.5564 | 20.0035 | 0 | 0.356365079 |
| Alpaca | btc_5 | 3× | 9 | 6.2208 | 6.4334 | 29.6315 | 0 | 0.274776936 |
| Alpaca | eth_3 | 1× | 14 | −4.0576 | 13.2678 | 14.4592 | 0 | 0.075587960 |
| Alpaca | eth_3 | 2× | 14 | −6.9661 | 14.7729 | 27.9877 | 0 | 0.051665841 |
| Alpaca | eth_3 | 3× | 11 | −13.1628 | 15.1578 | 33.2019 | 1 | 0.007959765 |
| Alpaca | eth_5 | 1× | 9 | −15.0140 | 16.2443 | 8.9479 | 1 | 0.000262069 |
| Alpaca | eth_5 | 2× | 9 | −15.4847 | 16.2320 | 17.5586 | 1 | 0.000193261 |
| Alpaca | eth_5 | 3× | 9 | −16.7835 | 17.0512 | 25.7939 | 1 | 0.000053502 |

The five-day ETH rule halted on Alpaca at all three tiers and on Coinbase
at double and triple costs. The three-day ETH rule halted on Alpaca at
triple costs. Halts shortened exposure, so higher modeled costs need
not increase measured drawdown monotonically.

## Matched comparison with capped core

All six replays used the [Batch 35](batch35-capped-core-ablation-and-plateau.md)
center with inverse volatility, the SPY veto, the $225 ETF ceiling and
the signed-variance crypto filter. Multiply both the 5 bp ETF and 25 bp
crypto costs by the indicated tier. The three pinned exports came from
`trainval-macro-etf-6-1d`, `trainval-coinbase-1d-pre20250911` and
`trainval-alpaca-1d-pre20250911` under the approved local data root.
The [JSON record](batch36-orthogonal-crypto-washout.json) includes the
manifest and export hashes, exact account results and screening decisions.

The 656 ETF sessions before March 5, 2023 supplied indicator history
only. No earlier trades, account marks, returns or correlations enter
the evaluation. The 921 scoring days include 632 ETF sessions. All
six lead runs matched Batch 35 exactly on ending equity, net return,
maximum drawdown, total fees, sides and breaker trips.

Each pair below gives signed Pearson then Spearman, truncated to nine
decimal places. Recompute midranks within each window. Drawdown days
are those ending strictly below the lead's high-water mark, including
partial recoveries. The gate compares both measures with 0.35 before
truncation on both windows, venues and all three cost tiers.

| Venue | Rule | Cost | Full Pearson | Full Spearman | DD days | DD Pearson | DD Spearman |
|---|---|---:|---:|---:|---:|---:|---:|
| Coinbase | btc_3 | 1× | 0.008988431 | 0.018177746 | 771 | 0.006072920 | 0.004566992 |
| Coinbase | btc_5 | 1× | 0.015158312 | 0.021537957 | 771 | 0.032007170 | 0.025241688 |
| Coinbase | eth_3 | 1× | 0.017789350 | 0.034140581 | 771 | 0.012730954 | 0.029723454 |
| Coinbase | eth_5 | 1× | 0.018284175 | 0.035566357 | 771 | 0.025946881 | 0.046325471 |
| Coinbase | btc_3 | 2× | 0.009731509 | 0.005957988 | 775 | 0.004954453 | -0.012317157 |
| Coinbase | btc_5 | 2× | 0.016843180 | 0.021551291 | 775 | 0.032631137 | 0.025210907 |
| Coinbase | eth_3 | 2× | 0.018603033 | 0.035649739 | 775 | 0.012268958 | 0.026065253 |
| Coinbase | eth_5 | 2× | 0.033600114 | 0.044994713 | 775 | 0.033178134 | 0.052951128 |
| Coinbase | btc_3 | 3× | 0.010301036 | -0.005319537 | 784 | 0.004101328 | -0.027116499 |
| Coinbase | btc_5 | 3× | 0.018428061 | 0.021453879 | 784 | 0.032647823 | 0.024995551 |
| Coinbase | eth_3 | 3× | 0.019104798 | 0.034952991 | 784 | 0.011705804 | 0.026156504 |
| Coinbase | eth_5 | 3× | 0.032988074 | 0.045592214 | 784 | 0.036354377 | 0.045621153 |
| Alpaca | btc_3 | 1× | 0.008561020 | 0.016977736 | 770 | 0.005633723 | 0.004034544 |
| Alpaca | btc_5 | 1× | 0.013963449 | 0.026493599 | 770 | 0.029334764 | 0.028649212 |
| Alpaca | eth_3 | 1× | 0.016147079 | 0.026162747 | 770 | 0.013396779 | 0.020178770 |
| Alpaca | eth_5 | 1× | 0.026206971 | 0.029439195 | 770 | 0.030187165 | 0.031630513 |
| Alpaca | btc_3 | 2× | 0.009239602 | 0.004652413 | 772 | 0.004173880 | -0.013180843 |
| Alpaca | btc_5 | 2× | 0.015539514 | 0.026246860 | 772 | 0.029830614 | 0.028300893 |
| Alpaca | eth_3 | 2× | 0.017027518 | 0.026733713 | 772 | 0.012724518 | 0.018047229 |
| Alpaca | eth_5 | 2× | 0.026658721 | 0.028685432 | 772 | 0.030057343 | 0.032296862 |
| Alpaca | btc_3 | 3× | 0.009759575 | -0.006584044 | 779 | 0.002997711 | -0.028427667 |
| Alpaca | btc_5 | 3× | 0.016994187 | 0.026076609 | 779 | 0.029834758 | 0.028185935 |
| Alpaca | eth_3 | 3× | 0.020487627 | 0.034655614 | 779 | 0.022797255 | 0.025741637 |
| Alpaca | eth_5 | 3× | 0.027100962 | 0.028581385 | 779 | 0.029188247 | 0.032175832 |

## Trial accounting

The batch width is four. The six venue and cost combinations repeat
the same hypotheses. The [#587 method](../specs/FLEET-786.md) uses the
larger of the current four daily Sharpe estimates' sample standard
deviation and the sampling-error floor 1/√920. The local approximation
uses only this batch for the hurdle. It does not estimate historical
dispersion. No cumulative trial count was attested. Cumulative DSR
and eligibility remain unknown. No ledger count was reset.
