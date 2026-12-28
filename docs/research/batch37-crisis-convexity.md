# Batch 37 · Crisis protection from six fixed ETF allocations

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

Only the **GLD/UUP split** met the descriptive screen. At double costs
it returned 2.0460% in 2022 with a 2.1113% maximum drawdown. On the
later Train+Val window it returned 22.9419% with a 2.1773% drawdown.
Its highest correlation across the registered comparisons was 0.241702007
for ranked returns on Coinbase at 1×. Its highest drawdown-depth
correlation was 0.123274179.

The evidence for crisis protection is limited. The split made one round
trip per fund per window. Its 2× batch-local deflated Sharpe ratio (DSR)
was 0.952077016 in Train+Val and just 0.198050168 in 2022. The samples
cannot establish repeatability or convex payoffs. The study evaluated
standalone accounts. It did not measure the effect of reallocating the
frozen portfolio. No selection, qualification or activation.

## What drove the decisions

We measured signed correlations on dates when the frozen lead ended
below its running peak, including partial rebounds. The first two
numeric columns show the highest Pearson correlations between drawdown
depths across cost tiers and applicable venues. The last two use daily
net returns over all those comparisons. Each unrounded value must be
strictly below 0.35. We also required positive 2× net in both windows
and zero trips throughout. The lead spent 157 sessions underwater in
2022 at either tier. In Train+Val it spent 771 and 775 days underwater
on Coinbase and 770 and 772 on Alpaca at 1× and 2× respectively.

| Allocation | 2022 depth | Train+Val depth | Return Pearson | Return Spearman | Decision |
|---|---:|---:|---:|---:|---|
| GLD | -0.007017 | 0.394065 | 0.234177 | 0.300953 | rejected |
| SHY | 0.105432 | 0.399298 | 0.047455 | 0.043655 | rejected |
| IEF | 0.147105 | 0.254654 | 0.075339 | 0.080958 | rejected |
| UUP | 0.704562 | -0.006641 | -0.024324 | 0.032652 | rejected |
| GLD/SHY | 0.016240 | 0.409240 | 0.228834 | 0.288182 | rejected |
| GLD/UUP | -0.070293 | 0.123274 | 0.186633 | 0.241702 | active |

UUP alone tracked the lead’s 2022 drawdown too closely despite low
daily return correlations. GLD, SHY and GLD/SHY failed the depth test
in Train+Val. Both Treasury funds and GLD/SHY lost money in 2022.
IEF was the only rejected allocation to pass every correlation check.

## Account results

Each $500 account kept $275 idle. The remaining $225 covered entry
and fees, split equally at inception for pairs. Buy at the first
available ETF open, carry on closed days and sell at the last open.
After a $425 floor or 15% peak loss, sell at the next open and stay
in cash. Every candidate made two sides per fund. Costs per side
were 5 bp for ETFs and 25 bp for crypto at 1×, doubled at 2×.
Net and drawdown use total equity. Fees are US dollars.

Reset accounts between the 251 ETF sessions of calendar 2022 and
the 921 UTC days from March 5, 2023 through September 10, 2025
(632 ETF opens). Use the ETF-only capped core in 2022. The later
window pairs it with each frozen crypto venue. The candidate paths
are identical across venues. Only lead paths and comparison days vary.

### 2022 bear stress

| Account | Cost | Net % | Max DD % | Fees $ | Trips | Local DSR |
|---|---:|---:|---:|---:|---:|---:|
| GLD | 1× | 0.1254 | 9.5488 | 0.2253 | 0 | 0.071759 |
| GLD | 2× | 0.0803 | 9.5463 | 0.4504 | 0 | 0.069627 |
| SHY | 1× | -1.7184 | 2.2200 | 0.2207 | 0 | 0.000837 |
| SHY | 2× | -1.7617 | 2.2413 | 0.4412 | 0 | 0.000715 |
| IEF | 1× | -6.6097 | 8.1389 | 0.2085 | 0 | 0.000836 |
| IEF | 2× | -6.6480 | 8.1573 | 0.4167 | 0 | 0.000786 |
| UUP | 1× | 4.0607 | 4.2979 | 0.2352 | 0 | 0.299952 |
| UUP | 2× | 4.0117 | 4.2968 | 0.4701 | 0 | 0.292972 |
| GLD/SHY | 1× | -0.7965 | 5.7232 | 0.2230 | 0 | 0.042111 |
| GLD/SHY | 2× | -0.8407 | 5.7217 | 0.4458 | 0 | 0.040205 |
| GLD/UUP | 1× | 2.0931 | 2.1118 | 0.2302 | 0 | 0.204709 |
| GLD/UUP | 2× | 2.0460 | 2.1113 | 0.4602 | 0 | 0.198050 |
| Core · ETF | 1× | 7.4014 | 3.2816 | 2.0435 | 0 | — |
| Core · ETF | 2× | 6.9892 | 3.3692 | 4.0850 | 0 | — |

### Train+Val

| Account | Cost | Net % | Max DD % | Fees $ | Trips | Local DSR |
|---|---:|---:|---:|---:|---:|---:|
| GLD | 1× | 42.6023 | 5.2356 | 0.3316 | 0 | 0.897891 |
| GLD | 2× | 42.5147 | 5.2343 | 0.6628 | 0 | 0.897821 |
| SHY | 1× | 5.5656 | 0.7661 | 0.2389 | 0 | 0.967460 |
| SHY | 2× | 5.5151 | 0.7659 | 0.4776 | 0 | 0.965180 |
| IEF | 1× | 4.8327 | 4.6508 | 0.2371 | 0 | 0.201627 |
| IEF | 2× | 4.7829 | 4.6496 | 0.4739 | 0 | 0.200468 |
| UUP | 1× | 3.4174 | 4.9520 | 0.2335 | 0 | 0.155490 |
| UUP | 2× | 3.3690 | 4.9507 | 0.4669 | 0 | 0.154337 |
| GLD/SHY | 1× | 24.0839 | 2.7100 | 0.2852 | 0 | 0.931420 |
| GLD/SHY | 2× | 24.0149 | 2.7093 | 0.5702 | 0 | 0.930956 |
| GLD/UUP | 1× | 23.0099 | 2.1778 | 0.2826 | 0 | 0.952483 |
| GLD/UUP | 2× | 22.9419 | 2.1773 | 0.5648 | 0 | 0.952077 |
| Core · Alpaca | 1× | 101.2011 | 5.2043 | 22.6516 | 0 | — |
| Core · Alpaca | 2× | 96.5354 | 5.3845 | 45.2275 | 0 | — |
| Core · Coinbase | 1× | 99.4536 | 5.1927 | 22.5226 | 0 | — |
| Core · Coinbase | 2× | 94.7694 | 5.3295 | 44.9553 | 0 | — |

## Evidence and limits

[Preregistration and reproduction](../specs/FLEET-797.md) fix the six
allocations and the frozen 120d LowVol + VolCap-SignedVar reference.
The [exact CLI stdout](batch37-crisis-convexity.json) retains each
comparison, account, input hash and decision. The local DSR uses six
trials separately in each window and fee tier. Cumulative trials and
DSR remain unknown. The local estimates carry no promotion authority.

The adjusted IEX daily ETF source is the isolated
`trainval-crisis-etf-4-1d` cache. The other isolated roots are
`trainval-macro-etf-6-1d`, `trainval-coinbase-1d-pre20250911` and
`trainval-alpaca-1d-pre20250911`. Earlier macro closes only initialize
the lead. No post-cutoff observations, orders, capacity tests or live
fills entered the study. Holdout stayed sealed.
