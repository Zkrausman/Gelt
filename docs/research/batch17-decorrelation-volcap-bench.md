# Batch 17 · BTC/ETH decorrelation and volatility-capped barbells

Train+Val only · 2023-03-05 through 2025-09-10 · NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true

## Crypto screens

Require ≥150 mean net bp per completed trip at 2× in both venues and delays, with no account breaker episodes across the grid.

- crypto_55_20 — met
- crypto_55_20_volcap — met
- decorrelation — failed
- momentum20 — failed

Decorrelation reached the return threshold in 1 of 4 cases at 2×. 4 had peak breaches.

## Standalone · $225 active, $275 idle

Net and maximum drawdown refer to the sleeve. Hard and peak count $500 account episodes at ≤$425 and ≥15% drawdown. Lag adds one available session per market. Values truncate to six decimals. [Exact results](batch17-decorrelation-volcap-bench.json) and [protocol](../specs/FLEET-691.md).

Venue | Cost | Lag | Strategy | Trips | Mean net bp | Net % | Max DD % | Hard | Peak
---|---:|---:|---|---:|---:|---:|---:|---:|---:
coinbase | 1× | 0 | decorrelation | 20 | 205.040037 | 41.008007 | 28.369931 | 0 | 6
coinbase | 1× | 0 | momentum20 | 21 | 575.047715 | 113.874974 | 33.291586 | 0 | 3
coinbase | 1× | 0 | crypto_55_20 | 10 | 1402.981114 | 139.906983 | 15.489128 | 0 | 0
coinbase | 1× | 0 | crypto_55_20_volcap | 9 | 1599.387692 | 143.553764 | 14.988953 | 0 | 0
alpaca | 1× | 0 | decorrelation | 18 | 66.735739 | 10.517029 | 33.884996 | 0 | 5
alpaca | 1× | 0 | momentum20 | 21 | 574.029602 | 113.634784 | 33.354502 | 0 | 3
alpaca | 1× | 0 | crypto_55_20 | 9 | 1661.539746 | 149.162119 | 15.488457 | 0 | 0
alpaca | 1× | 0 | crypto_55_20_volcap | 8 | 1915.615492 | 152.872781 | 13.625222 | 0 | 0
coinbase | 1× | 1 | decorrelation | 20 | 171.538257 | 34.258451 | 30.115187 | 0 | 5
coinbase | 1× | 1 | momentum20 | 21 | 549.650214 | 108.101767 | 33.509101 | 0 | 3
coinbase | 1× | 1 | crypto_55_20 | 10 | 1412.557966 | 141.109973 | 15.958163 | 0 | 0
coinbase | 1× | 1 | crypto_55_20_volcap | 9 | 1644.668492 | 147.874341 | 13.951596 | 0 | 0
alpaca | 1× | 1 | decorrelation | 18 | 48.632513 | 7.229598 | 36.770170 | 0 | 3
alpaca | 1× | 1 | momentum20 | 21 | 547.905524 | 107.718643 | 33.495923 | 0 | 3
alpaca | 1× | 1 | crypto_55_20 | 9 | 1645.255774 | 147.936087 | 16.005953 | 0 | 0
alpaca | 1× | 1 | crypto_55_20_volcap | 8 | 1936.220897 | 154.760739 | 12.616815 | 0 | 0
coinbase | 2× | 0 | decorrelation | 20 | 164.239971 | 32.847994 | 29.825344 | 0 | 4
coinbase | 2× | 0 | momentum20 | 21 | 532.768347 | 104.731133 | 35.060939 | 0 | 3
coinbase | 2× | 0 | crypto_55_20 | 10 | 1357.391642 | 135.174503 | 16.210909 | 0 | 0
coinbase | 2× | 0 | crypto_55_20_volcap | 9 | 1553.012980 | 139.206507 | 15.838838 | 0 | 0
alpaca | 2× | 0 | decorrelation | 18 | 26.488617 | 3.274396 | 36.633186 | 0 | 4
alpaca | 2× | 0 | momentum20 | 21 | 531.754304 | 104.494474 | 35.125760 | 0 | 3
alpaca | 2× | 0 | crypto_55_20 | 9 | 1614.916549 | 144.792389 | 16.210427 | 0 | 0
alpaca | 2× | 0 | crypto_55_20_volcap | 8 | 1867.976493 | 148.888019 | 14.139499 | 0 | 0
coinbase | 2× | 1 | decorrelation | 20 | 130.872132 | 26.022545 | 31.701666 | 0 | 2
coinbase | 2× | 1 | momentum20 | 21 | 507.472386 | 98.946480 | 35.335707 | 0 | 5
coinbase | 2× | 1 | crypto_55_20 | 10 | 1366.930206 | 136.356259 | 16.673827 | 0 | 0
coinbase | 2× | 1 | crypto_55_20_volcap | 9 | 1598.112746 | 143.493385 | 14.785948 | 0 | 0
alpaca | 2× | 1 | decorrelation | 18 | 8.457769 | -0.005035 | 39.569935 | 0 | 7
alpaca | 2× | 1 | momentum20 | 21 | 505.734671 | 98.566785 | 35.323545 | 0 | 4
alpaca | 2× | 1 | crypto_55_20 | 9 | 1598.697681 | 143.554486 | 16.721743 | 0 | 0
alpaca | 2× | 1 | crypto_55_20_volcap | 8 | 1888.499517 | 150.751656 | 13.122332 | 0 | 0
coinbase | 3× | 0 | decorrelation | 20 | 123.561756 | 24.676311 | 31.375229 | 0 | 6
coinbase | 3× | 0 | momentum20 | 21 | 490.615249 | 95.652176 | 36.908630 | 0 | 2
coinbase | 3× | 0 | crypto_55_20 | 10 | 1311.938327 | 130.460751 | 17.032845 | 0 | 0
coinbase | 3× | 0 | crypto_55_20_volcap | 9 | 1506.776770 | 134.876828 | 16.702939 | 0 | 0
alpaca | 3× | 0 | decorrelation | 18 | -13.638302 | -3.900845 | 39.455455 | 0 | 5
alpaca | 3× | 0 | momentum20 | 21 | 489.605264 | 95.418986 | 36.975420 | 0 | 2
alpaca | 3× | 0 | crypto_55_20 | 9 | 1568.432595 | 140.440304 | 16.939971 | 0 | 0
alpaca | 3× | 0 | crypto_55_20_volcap | 8 | 1820.479770 | 144.919752 | 14.659112 | 0 | 0
coinbase | 3× | 1 | decorrelation | 20 | 90.327458 | 17.818449 | 33.389193 | 0 | 4
coinbase | 3× | 1 | momentum20 | 21 | 465.420525 | 89.856796 | 37.246264 | 0 | 2
coinbase | 3× | 1 | crypto_55_20 | 10 | 1321.438716 | 131.621468 | 17.397086 | 0 | 0
coinbase | 3× | 1 | crypto_55_20_volcap | 9 | 1551.696043 | 139.130240 | 15.634327 | 0 | 0
alpaca | 3× | 1 | decorrelation | 18 | -31.596990 | -7.121635 | 42.448601 | 0 | 5
alpaca | 3× | 1 | momentum20 | 21 | 463.689764 | 89.480484 | 37.235210 | 0 | 3
alpaca | 3× | 1 | crypto_55_20 | 9 | 1552.278636 | 139.190700 | 17.445133 | 0 | 0
alpaca | 3× | 1 | crypto_55_20_volcap | 8 | 1840.920659 | 146.759275 | 13.633184 | 0 | 0

## crypto_55_20_volcap · $225 crypto, $225 ETF, $50 reserve

Returns and drawdowns cover the combined $500 account. 0 of 24 paths breached a breaker.

Venue | Cost | Lag | ETF | Crypto trips | ETF trips | Net % | Max DD % | Hard | Peak
---|---:|---:|---|---:|---:|---:|---:|---:|---:
coinbase | 1× | 0 | macro6_120 | 9 | 19 | 104.519445 | 10.388712 | 0 | 0
coinbase | 1× | 0 | macro6_lowvol_60 | 9 | 52 | 97.162898 | 7.506672 | 0 | 0
alpaca | 1× | 0 | macro6_120 | 8 | 19 | 108.713003 | 10.390908 | 0 | 0
alpaca | 1× | 0 | macro6_lowvol_60 | 8 | 52 | 101.356455 | 7.548416 | 0 | 0
coinbase | 1× | 1 | macro6_120 | 9 | 19 | 101.360263 | 11.955415 | 0 | 0
coinbase | 1× | 1 | macro6_lowvol_60 | 9 | 52 | 99.284905 | 7.202827 | 0 | 0
alpaca | 1× | 1 | macro6_120 | 8 | 19 | 104.459143 | 11.954108 | 0 | 0
alpaca | 1× | 1 | macro6_lowvol_60 | 8 | 52 | 102.383785 | 7.200138 | 0 | 0
coinbase | 2× | 0 | macro6_120 | 9 | 19 | 101.668706 | 10.485604 | 0 | 0
coinbase | 2× | 0 | macro6_lowvol_60 | 9 | 52 | 92.779129 | 7.680996 | 0 | 0
alpaca | 2× | 0 | macro6_120 | 8 | 19 | 106.025386 | 10.487828 | 0 | 0
alpaca | 2× | 0 | macro6_lowvol_60 | 8 | 52 | 97.135810 | 7.723064 | 0 | 0
coinbase | 2× | 1 | macro6_120 | 9 | 19 | 98.499461 | 12.060424 | 0 | 0
coinbase | 2× | 1 | macro6_lowvol_60 | 9 | 52 | 94.927903 | 7.268683 | 0 | 0
alpaca | 2× | 1 | macro6_120 | 8 | 19 | 101.765683 | 12.059114 | 0 | 0
alpaca | 2× | 1 | macro6_lowvol_60 | 8 | 52 | 98.194125 | 7.265985 | 0 | 0
coinbase | 3× | 0 | macro6_120 | 9 | 19 | 98.826770 | 10.583554 | 0 | 0
coinbase | 3× | 0 | macro6_lowvol_60 | 9 | 52 | 88.417444 | 7.858358 | 0 | 0
alpaca | 3× | 0 | macro6_120 | 8 | 19 | 103.346086 | 10.585807 | 0 | 0
alpaca | 3× | 0 | macro6_lowvol_60 | 8 | 52 | 92.936760 | 7.900755 | 0 | 0
coinbase | 3× | 1 | macro6_120 | 9 | 19 | 95.647561 | 12.254220 | 0 | 0
coinbase | 3× | 1 | macro6_lowvol_60 | 9 | 52 | 90.582804 | 7.397445 | 0 | 0
alpaca | 3× | 1 | macro6_120 | 8 | 19 | 99.080627 | 12.274342 | 0 | 0
alpaca | 3× | 1 | macro6_lowvol_60 | 8 | 52 | 94.015870 | 7.332962 | 0 | 0
