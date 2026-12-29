# Batch 42 · Does waiting for a crypto breakout save fees?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**Keep the fixed capped core.** Only the volatility squeeze saved
crypto fees in all six comparisons. At 2× costs it saved $5.71 on
Coinbase and $3.65 on Alpaca. The account gave up 44.68 and 52.56
percentage points of net return, respectively. The trend and two-close
rules traded more often and increased fees on both venues.

All 18 alternatives earned less, drew down more and had lower Calmar
than their matched controls. No account tripped a breaker. The squeeze
had the lowest drawdown correlation at each cost. During control
drawdowns it fell below 0.35 on Alpaca alone. The two venues share the
same ETF history. With just 8–16 crypto round trips per run and unknown
cumulative DSR, these observations provide no basis for promotion.

## Reading the comparison

Each row starts with $500, two fixed $225 budgets and $50 reserved.
The shared daily LowVol ETF rule vetoes equity winners when SPY fails
its 200-session test. Cash earns 0%. Entries and exits use the next open.
Base fees per side are 25 bp for crypto and 5 bp for ETFs. ETF fees
were identical across rules and venues at each tier ($11.71, $23.36
and $34.95). Only the round trips and fees columns below refer to crypto
alone. Net, maximum drawdown, annualized Calmar and trips cover the account.

The first correlation pairs daily drawdown depths with the same venue
and cost control across all 921 days. The second uses only days below
the control peak. Local deflated Sharpe ratios (DSR) use all four rules
within each venue and cost. Costs and venues are repeated observations.
See the [preregistration and reproduction steps](../specs/FLEET-815.md)
and [machine-readable results](batch42-crypto-compression.json) for the
exact accounting values, input hashes and statistical conventions.

## Train+Val from March 5, 2023 through September 10, 2025 UTC

### Coinbase

| Cost | Rule | Crypto round trips | Crypto fees $ | Net % | Max DD % | Calmar | Breaker trips | DD correlation | Underwater correlation | Local DSR |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 1× | control_volcap | 10 | 12.1297 | 101.8391 | 7.4905 | 4.2843 | 0 | 1.0000 | 1.0000 | 0.9834 |
| 1× | vol_squeeze_breakout | 8 | 9.2688 | 56.4077 | 9.1091 | 2.1292 | 0 | 0.5234 | 0.4803 | 0.8325 |
| 1× | trend200_breakout | 12 | 14.1223 | 80.4375 | 7.7752 | 3.3893 | 0 | 0.6712 | 0.6119 | 0.9318 |
| 1× | dual_confirm_2bar | 16 | 17.9081 | 66.7379 | 11.4265 | 1.9656 | 0 | 0.6396 | 0.5768 | 0.8467 |
| 2× | control_volcap | 10 | 24.1852 | 96.7329 | 7.5749 | 4.0604 | 0 | 1.0000 | 1.0000 | 0.9757 |
| 2× | vol_squeeze_breakout | 8 | 18.4798 | 52.0547 | 10.1359 | 1.7825 | 0 | 0.5005 | 0.4590 | 0.7943 |
| 2× | trend200_breakout | 12 | 28.1743 | 75.0954 | 8.3914 | 2.9622 | 0 | 0.6540 | 0.5893 | 0.9089 |
| 2× | dual_confirm_2bar | 16 | 35.6243 | 60.4033 | 12.6303 | 1.6306 | 0 | 0.6166 | 0.5524 | 0.8006 |
| 3× | control_volcap | 10 | 36.1672 | 91.6357 | 7.6616 | 3.8378 | 0 | 1.0000 | 1.0000 | 0.9652 |
| 3× | vol_squeeze_breakout | 8 | 27.6335 | 47.7062 | 11.1903 | 1.4939 | 0 | 0.4816 | 0.4351 | 0.7512 |
| 3× | trend200_breakout | 12 | 42.1566 | 69.7602 | 9.0224 | 2.5863 | 0 | 0.6411 | 0.5753 | 0.8805 |
| 3× | dual_confirm_2bar | 16 | 53.1525 | 54.1066 | 13.8161 | 1.3532 | 0 | 0.5937 | 0.5366 | 0.7469 |

### Alpaca

| Cost | Rule | Crypto round trips | Crypto fees $ | Net % | Max DD % | Calmar | Breaker trips | DD correlation | Underwater correlation | Local DSR |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 1× | control_volcap | 9 | 11.1005 | 109.4563 | 7.4906 | 4.5451 | 0 | 1.0000 | 1.0000 | 0.9906 |
| 1× | vol_squeeze_breakout | 8 | 9.2682 | 56.3306 | 9.1192 | 2.1243 | 0 | 0.3683 | 0.2929 | 0.8311 |
| 1× | trend200_breakout | 12 | 14.1192 | 80.1898 | 7.8218 | 3.3603 | 0 | 0.5586 | 0.4717 | 0.9306 |
| 1× | dual_confirm_2bar | 16 | 17.9265 | 66.9038 | 11.2629 | 1.9984 | 0 | 0.6477 | 0.5835 | 0.8489 |
| 2× | control_volcap | 9 | 22.1320 | 104.5366 | 7.5750 | 4.3286 | 0 | 1.0000 | 1.0000 | 0.9860 |
| 2× | vol_squeeze_breakout | 8 | 18.4786 | 51.9779 | 10.1463 | 1.7783 | 0 | 0.3356 | 0.2658 | 0.7928 |
| 2× | trend200_breakout | 12 | 28.1681 | 74.8490 | 8.4386 | 2.9374 | 0 | 0.5443 | 0.4552 | 0.9075 |
| 2× | dual_confirm_2bar | 16 | 35.6604 | 60.5622 | 12.4699 | 1.6553 | 0 | 0.6311 | 0.5681 | 0.8030 |
| 3× | control_volcap | 9 | 33.0950 | 99.6249 | 7.6618 | 4.1134 | 0 | 1.0000 | 1.0000 | 0.9797 |
| 3× | vol_squeeze_breakout | 8 | 27.6317 | 47.6296 | 11.2009 | 1.4903 | 0 | 0.3091 | 0.2348 | 0.7496 |
| 3× | trend200_breakout | 12 | 42.1474 | 69.5150 | 9.0702 | 2.5649 | 0 | 0.5341 | 0.4448 | 0.8789 |
| 3× | dual_confirm_2bar | 16 | 53.2057 | 54.2589 | 13.6588 | 1.3722 | 0 | 0.6152 | 0.5594 | 0.7493 |
