# Batch 51 · Does BIL or SGOV improve on idle cash?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY** · tier3_locked: true · holdout_materialized: false · synthetic: false

The adjusted daily bill feed is sip. The 1288 aligned NYSE sessions include warmup. The 2022 stress uses 251 ETF opens and parks eligible idle crypto cash without simulating coins. Each Train+Val venue covers 921 days from 2023-03-05 through 2025-09-10, including 632 ETF opens. Only the ETF sleeve can park in that window.

Each account starts at $500 with $50 reserved. Costs multiply 5 bp per ETF side and 25 bp per crypto side. Changes use the matching cash control. Trips count completed bill positions across sleeves. Idle cash includes the reserve. Calmar is annualized and undefined at zero drawdown.

Cumulative DSR is unknown. Four hypotheses share histories across venues and cost tiers. See the [protocol](../specs/FLEET-913.md) and [receipt](batch51-tbill-carry.json).

| Window | Cost | Rule | Net % | Δ net pp | DD % | Calmar | Trips | Bill fees $ | Idle % | Breakers |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 2022 | 1× | idle_cash_0pct | 7.401397 | 0.000000 | 3.281633 | 2.255401 | 0 | 0.000000 | 91.835253 | 0 |
| 2022 | 1× | bil_idle_confirm_5d_minhold_10d | 9.545905 | 2.144509 | 3.235229 | 2.950612 | 5 | 1.127348 | 22.031929 | 0 |
| 2022 | 1× | sgov_idle_confirm_5d_minhold_10d | 9.718310 | 2.316913 | 3.224525 | 3.013874 | 5 | 1.127779 | 22.033606 | 0 |
| 2022 | 1× | bil_idle_confirm_10d_minhold_20d | 7.203359 | -0.198037 | 3.235049 | 2.226661 | 4 | 0.902195 | 26.730681 | 0 |
| 2022 | 2× | idle_cash_0pct | 6.989201 | 0.000000 | 3.369248 | 2.074410 | 0 | 0.000000 | 91.818659 | 0 |
| 2022 | 2× | bil_idle_confirm_5d_minhold_10d | 8.951656 | 1.962455 | 3.279876 | 2.729267 | 5 | 2.253570 | 21.807372 | 0 |
| 2022 | 2× | sgov_idle_confirm_5d_minhold_10d | 9.123888 | 2.134687 | 3.269167 | 2.790891 | 5 | 2.254432 | 21.809197 | 0 |
| 2022 | 2× | bil_idle_confirm_10d_minhold_20d | 6.611452 | -0.377749 | 3.332866 | 1.983714 | 4 | 1.803490 | 26.520018 | 0 |
| 2022 | 3× | idle_cash_0pct | 6.577417 | 0.000000 | 3.457292 | 1.902477 | 0 | 0.000000 | 91.801998 | 0 |
| 2022 | 3× | bil_idle_confirm_5d_minhold_10d | 8.358001 | 1.780583 | 3.324556 | 2.514020 | 5 | 3.378667 | 21.581517 | 0 |
| 2022 | 3× | sgov_idle_confirm_5d_minhold_10d | 8.530060 | 1.952643 | 3.313843 | 2.574069 | 5 | 3.379960 | 21.583493 | 0 |
| 2022 | 3× | bil_idle_confirm_10d_minhold_20d | 6.020135 | -0.557282 | 3.445986 | 1.746999 | 4 | 2.703884 | 26.308139 | 0 |
| coinbase | 1× | idle_cash_0pct | 99.453572 | 0.000000 | 5.192659 | 6.060663 | 0 | 0.000000 | 63.960533 | 0 |
| coinbase | 1× | bil_idle_confirm_5d_minhold_10d | 95.743779 | -3.709794 | 5.192659 | 5.872975 | 1 | 0.221881 | 63.307853 | 0 |
| coinbase | 1× | sgov_idle_confirm_5d_minhold_10d | 95.740964 | -3.712609 | 5.192659 | 5.872831 | 1 | 0.221874 | 63.307419 | 0 |
| coinbase | 1× | bil_idle_confirm_10d_minhold_20d | 99.453572 | 0.000000 | 5.192659 | 6.060663 | 0 | 0.000000 | 63.960533 | 0 |
| coinbase | 2× | idle_cash_0pct | 94.769372 | 0.000000 | 5.329511 | 5.673789 | 0 | 0.000000 | 63.472053 | 0 |
| coinbase | 2× | bil_idle_confirm_5d_minhold_10d | 91.131155 | -3.638218 | 5.372276 | 5.448136 | 1 | 0.443397 | 62.815141 | 0 |
| coinbase | 2× | sgov_idle_confirm_5d_minhold_10d | 91.128349 | -3.641024 | 5.372357 | 5.447914 | 1 | 0.443383 | 62.814696 | 0 |
| coinbase | 2× | bil_idle_confirm_10d_minhold_20d | 94.769372 | 0.000000 | 5.329511 | 5.673789 | 0 | 0.000000 | 63.472053 | 0 |
| coinbase | 3× | idle_cash_0pct | 89.253203 | 0.000000 | 5.582465 | 5.152568 | 0 | 0.000000 | 62.804004 | 0 |
| coinbase | 3× | bil_idle_confirm_5d_minhold_10d | 85.663020 | -3.590183 | 5.692659 | 4.881791 | 1 | 0.664601 | 62.135794 | 0 |
| coinbase | 3× | sgov_idle_confirm_5d_minhold_10d | 85.660224 | -3.592980 | 5.692747 | 4.881582 | 1 | 0.664580 | 62.135332 | 0 |
| coinbase | 3× | bil_idle_confirm_10d_minhold_20d | 89.253203 | 0.000000 | 5.582465 | 5.152568 | 0 | 0.000000 | 62.804004 | 0 |
| alpaca | 1× | idle_cash_0pct | 101.201081 | 0.000000 | 5.204284 | 6.134610 | 0 | 0.000000 | 64.792787 | 0 |
| alpaca | 1× | bil_idle_confirm_5d_minhold_10d | 97.515066 | -3.686015 | 5.204284 | 5.949534 | 1 | 0.221881 | 64.160357 | 0 |
| alpaca | 1× | sgov_idle_confirm_5d_minhold_10d | 97.512250 | -3.688831 | 5.204284 | 5.949392 | 1 | 0.221874 | 64.159937 | 0 |
| alpaca | 1× | bil_idle_confirm_10d_minhold_20d | 101.201081 | 0.000000 | 5.204284 | 6.134610 | 0 | 0.000000 | 64.792787 | 0 |
| alpaca | 2× | idle_cash_0pct | 96.535392 | 0.000000 | 5.384500 | 5.702526 | 0 | 0.000000 | 64.316405 | 0 |
| alpaca | 2× | bil_idle_confirm_5d_minhold_10d | 92.897175 | -3.638218 | 5.488944 | 5.418335 | 1 | 0.443397 | 63.678665 | 0 |
| alpaca | 2× | sgov_idle_confirm_5d_minhold_10d | 92.894369 | -3.641024 | 5.489026 | 5.418118 | 1 | 0.443383 | 63.678233 | 0 |
| alpaca | 2× | bil_idle_confirm_10d_minhold_20d | 96.535392 | 0.000000 | 5.384500 | 5.702526 | 0 | 0.000000 | 64.316405 | 0 |
| alpaca | 3× | idle_cash_0pct | 92.089719 | 0.000000 | 5.694804 | 5.184627 | 0 | 0.000000 | 63.787692 | 0 |
| alpaca | 3× | bil_idle_confirm_5d_minhold_10d | 88.499536 | -3.590183 | 5.806107 | 4.919056 | 1 | 0.664601 | 63.143172 | 0 |
| alpaca | 3× | sgov_idle_confirm_5d_minhold_10d | 88.496739 | -3.592980 | 5.806196 | 4.918850 | 1 | 0.664580 | 63.142728 | 0 |
| alpaca | 3× | bil_idle_confirm_10d_minhold_20d | 92.089719 | 0.000000 | 5.694804 | 5.184627 | 0 | 0.000000 | 63.787692 | 0 |
