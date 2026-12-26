# Train+Val barbell leaderboard

NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true · holdout_materialized: false

Each venue ranks EVALUATED ahead of FAIL, then uses higher 2× net return, lower 2× maximum drawdown, fewer 2× breaker dates and manifest filename. Rows follow Coinbase rank. Equal results can have different ranks.

## As-configured comparisons

The $500 account includes a $50 reserve. ETF entry/exit fees are 5/5 bp. Before stress, crypto charges 25/25 bp for InvVol and fixed_25bp and 15/25 bp for legacy fixed and SPYScale. Compare InvVol with fixed_25bp to isolate sizing. Enforce latches the breaker. Audit records breaches.

| Candidate | ETF | Crypto | Allocator | Mode | Coinbase rank · verdict | Alpaca rank · verdict |
|---|---|---|---|---|---|---|
| barbell500-120d-volcap-invvol | macro6_120d | volcap_55_20 | invvol | Enforce | 1 · EVALUATED | 1 · EVALUATED |
| barbell500-120d-donchian-invvol | macro6_120d | donchian_55_20 | invvol | Enforce | 2 · EVALUATED | 5 · EVALUATED |
| barbell500-120d-volcap | macro6_120d | volcap_55_20 | fixed | Enforce | 3 · EVALUATED | 2 · EVALUATED |
| barbell500-120d-volcap-fixed-25bp | macro6_120d | volcap_55_20 | fixed_25bp | Enforce | 4 · EVALUATED | 3 · EVALUATED |
| barbell500-120d-donchian | macro6_120d | donchian_55_20 | fixed | Enforce | 5 · EVALUATED | 4 · EVALUATED |
| barbell500-volcap-monthmin-fixed | macro6_monthmin_veto | volcap_55_20 | fixed | Enforce | 6 · EVALUATED | 6 · EVALUATED |
| barbell500-volcap-lowvol | macro6_lowvol_60 | volcap_55_20 | fixed | Enforce | 7 · EVALUATED | 7 · EVALUATED |
| barbell500-volcap-trend200-fixed | macro6_trend200 | volcap_55_20 | fixed | Enforce | 8 · EVALUATED | 8 · EVALUATED |
| barbell500-volcap-lowvol-invvol | macro6_lowvol_60 | volcap_55_20 | invvol | Enforce | 9 · EVALUATED | 10 · EVALUATED |
| barbell500-volcap-trend200-invvol | macro6_trend200 | volcap_55_20 | invvol | Enforce | 10 · EVALUATED | 11 · EVALUATED |
| barbell500-volcap-lowvol-fixed-25bp | macro6_lowvol_60 | volcap_55_20 | fixed_25bp | Enforce | 11 · EVALUATED | 9 · EVALUATED |
| barbell500-volcap-monthmin-invvol | macro6_monthmin_veto | volcap_55_20 | invvol | Enforce | 12 · EVALUATED | 12 · EVALUATED |
| barbell500-volcap-lowvol-spyscale | macro6_lowvol_60 | volcap_55_20 | spyscale | Enforce | 13 · EVALUATED | 13 · EVALUATED |
| barbell500-volcap-skew252-fixed | macro6_skew252_monthly | volcap_55_20 | fixed | Enforce | 14 · EVALUATED | 14 · EVALUATED |
| barbell500-volcap-skew252-invvol | macro6_skew252_monthly | volcap_55_20 | invvol | Enforce | 15 · EVALUATED | 15 · EVALUATED |

## Cost sensitivity

Net return and maximum drawdown are percentages. Trips count distinct breach dates. A simultaneous floor and peak breach counts once. Only display values are rounded.

| Candidate | Cost | Coinbase net | Max DD | Trips | Alpaca net | Max DD | Trips |
|---|---:|---:|---:|---:|---:|---:|---:|
| barbell500-120d-volcap-invvol | 1x | 105.108263% | 7.362691% | 0 | 104.856670% | 7.371905% | 0 |
| barbell500-120d-volcap-invvol | 2x | 106.289964% | 7.734395% | 0 | 106.046157% | 7.772537% | 0 |
| barbell500-120d-volcap-invvol | 3x | 104.372469% | 7.548759% | 0 | 104.048095% | 7.589196% | 0 |
| barbell500-120d-donchian-invvol | 1x | 106.476243% | 7.362691% | 0 | 106.168753% | 7.371905% | 0 |
| barbell500-120d-donchian-invvol | 2x | 103.375505% | 7.734395% | 0 | 103.132848% | 7.772537% | 0 |
| barbell500-120d-donchian-invvol | 3x | 97.710405% | 7.548759% | 0 | 97.387289% | 7.589196% | 0 |
| barbell500-120d-volcap | 1x | 104.519446% | 10.388713% | 0 | 108.713003% | 10.390909% | 0 |
| barbell500-120d-volcap | 2x | 101.668706% | 10.485604% | 0 | 106.025387% | 10.487828% | 0 |
| barbell500-120d-volcap | 3x | 98.826770% | 10.583554% | 0 | 103.346087% | 10.585808% | 0 |
| barbell500-120d-volcap-fixed-25bp | 1x | 104.031164% | 10.399634% | 0 | 108.265421% | 10.401833% | 0 |
| barbell500-120d-volcap-fixed-25bp | 2x | 100.699624% | 10.507616% | 0 | 105.137175% | 10.509846% | 0 |
| barbell500-120d-volcap-fixed-25bp | 3x | 97.384273% | 10.616831% | 0 | 102.024110% | 10.619093% | 0 |
| barbell500-120d-donchian | 1x | 102.878394% | 10.483678% | 0 | 107.043205% | 10.487594% | 0 |
| barbell500-120d-donchian | 2x | 99.854305% | 10.592434% | 0 | 104.182353% | 10.596408% | 0 |
| barbell500-120d-donchian | 3x | 96.839536% | 10.702611% | 0 | 101.330335% | 10.706644% | 0 |
| barbell500-volcap-monthmin-fixed | 1x | 98.448315% | 7.154129% | 0 | 102.641873% | 7.153641% | 0 |
| barbell500-volcap-monthmin-fixed | 2x | 93.655701% | 7.231777% | 0 | 98.012381% | 7.231301% | 0 |
| barbell500-volcap-monthmin-fixed | 3x | 88.881770% | 7.497378% | 0 | 93.401086% | 7.331272% | 0 |
| barbell500-volcap-lowvol | 1x | 97.162898% | 7.506673% | 0 | 101.356456% | 7.548416% | 0 |
| barbell500-volcap-lowvol | 2x | 92.779130% | 7.680996% | 0 | 97.135810% | 7.723065% | 0 |
| barbell500-volcap-lowvol | 3x | 88.417445% | 7.858358% | 0 | 92.936761% | 7.900755% | 0 |
| barbell500-volcap-trend200-fixed | 1x | 97.162898% | 7.506673% | 0 | 101.356456% | 7.548416% | 0 |
| barbell500-volcap-trend200-fixed | 2x | 92.779130% | 7.680996% | 0 | 97.135810% | 7.723065% | 0 |
| barbell500-volcap-trend200-fixed | 3x | 88.417445% | 7.858358% | 0 | 92.936761% | 7.900755% | 0 |
| barbell500-volcap-lowvol-invvol | 1x | 98.192360% | 5.986863% | 0 | 97.078094% | 6.055291% | 0 |
| barbell500-volcap-lowvol-invvol | 2x | 92.107339% | 6.223567% | 0 | 91.626179% | 6.369029% | 0 |
| barbell500-volcap-lowvol-invvol | 3x | 83.556530% | 6.658767% | 0 | 84.249647% | 6.778555% | 0 |
| barbell500-volcap-trend200-invvol | 1x | 98.192360% | 5.986863% | 0 | 97.078094% | 6.055291% | 0 |
| barbell500-volcap-trend200-invvol | 2x | 92.107339% | 6.223567% | 0 | 91.626179% | 6.369029% | 0 |
| barbell500-volcap-trend200-invvol | 3x | 83.556530% | 6.658767% | 0 | 84.249647% | 6.778555% | 0 |
| barbell500-volcap-lowvol-fixed-25bp | 1x | 96.674617% | 7.511262% | 0 | 100.908873% | 7.553014% | 0 |
| barbell500-volcap-lowvol-fixed-25bp | 2x | 91.810047% | 7.690409% | 0 | 96.247599% | 7.732495% | 0 |
| barbell500-volcap-lowvol-fixed-25bp | 3x | 86.974947% | 7.872842% | 0 | 91.614784% | 7.915266% | 0 |
| barbell500-volcap-monthmin-invvol | 1x | 97.783032% | 5.942974% | 0 | 97.303433% | 6.122196% | 0 |
| barbell500-volcap-monthmin-invvol | 2x | 91.319652% | 6.307534% | 0 | 91.423096% | 6.485054% | 0 |
| barbell500-volcap-monthmin-invvol | 3x | 91.677070% | 6.722536% | 0 | 84.256193% | 6.917632% | 0 |
| barbell500-volcap-lowvol-spyscale | 1x | 88.607884% | 7.506673% | 0 | 92.801442% | 7.548416% | 0 |
| barbell500-volcap-lowvol-spyscale | 2x | 84.030685% | 7.680996% | 0 | 88.387365% | 7.723065% | 0 |
| barbell500-volcap-lowvol-spyscale | 3x | 79.475761% | 7.858358% | 0 | 83.995077% | 7.900755% | 0 |
| barbell500-volcap-skew252-fixed | 1x | 82.102875% | 8.352616% | 0 | 86.296433% | 7.835039% | 0 |
| barbell500-volcap-skew252-fixed | 2x | 79.447527% | 8.883680% | 0 | 83.804208% | 7.969931% | 0 |
| barbell500-volcap-skew252-fixed | 3x | 76.800891% | 9.422400% | 0 | 81.320207% | 8.161513% | 0 |
| barbell500-volcap-skew252-invvol | 1x | 58.650487% | 8.234259% | 0 | 62.371521% | 8.255906% | 0 |
| barbell500-volcap-skew252-invvol | 2x | 63.206577% | 8.508954% | 0 | 67.319003% | 8.574326% | 0 |
| barbell500-volcap-skew252-invvol | 3x | 60.710837% | 8.828637% | 0 | 64.759744% | 8.938732% | 0 |

## Input windows

| Source | First UTC | Last UTC | Sessions |
|---|---|---|---:|
| ETF | 2020-07-27T00:00:00Z | 2025-09-10T00:00:00Z | 1288 |
| Coinbase | 2023-03-05T00:00:00Z | 2025-09-10T00:00:00Z | 921 |
| Alpaca | 2023-03-05T00:00:00Z | 2025-09-10T00:00:00Z | 921 |

ETF history includes warm-up. The cutoff is 2025-09-11 UTC, exclusive. These historical comparisons confer no qualification or trading authority. The JSON companion records exact fractions and SHA-256 identities for the evaluator, tapes, manifests and fresh reports.

## Calendar-year consistency

270 of 270 calendar slices had positive net returns. No account tripped a breaker.
Each cell shows net return % / maximum drawdown % at 2× fees. Positions and
breakers carry across years. Each local high starts at the previous closing
equity. The first slice begins March 5, 2023 and the last ends September 10, 2025.

| Candidate | Venue | 2023 partial | 2024 | 2025 partial |
|---|---|---:|---:|---:|
| barbell500-120d-volcap-invvol | Coinbase | 32.761503 / 7.734395 | 36.770235 / 5.391727 | 13.609420 / 5.538798 |
| barbell500-120d-volcap-invvol | Alpaca | 32.813458 / 7.772537 | 36.760384 / 5.364411 | 13.438930 / 5.668546 |
| barbell500-120d-donchian-invvol | Coinbase | 32.761503 / 7.734395 | 34.576973 / 5.527386 | 13.829735 / 5.561466 |
| barbell500-120d-donchian-invvol | Alpaca | 32.813458 / 7.772537 | 34.578718 / 5.497473 | 13.647971 / 5.694696 |
| barbell500-120d-volcap | Coinbase | 36.089960 / 8.120812 | 31.431532 / 10.485604 | 12.749041 / 6.935968 |
| barbell500-120d-volcap | Alpaca | 36.110345 / 8.128184 | 31.379135 / 10.487828 | 15.213456 / 6.793232 |
| barbell500-120d-volcap-fixed-25bp | Coinbase | 35.829688 / 8.122870 | 31.250992 / 10.507616 | 12.576894 / 6.998200 |
| barbell500-120d-volcap-fixed-25bp | Alpaca | 35.849991 / 8.130233 | 31.198657 / 10.509846 | 15.094711 / 6.850692 |
| barbell500-120d-donchian | Coinbase | 36.089960 / 8.120812 | 30.098295 / 10.592434 | 12.879692 / 7.001849 |
| barbell500-120d-donchian | Alpaca | 36.110345 / 8.128184 | 30.025062 / 10.596408 | 15.371888 / 6.857337 |
| barbell500-volcap-monthmin-fixed | Coinbase | 28.253301 / 5.488518 | 36.477365 / 7.231777 | 10.637182 / 7.182802 |
| barbell500-volcap-monthmin-fixed | Alpaca | 28.273686 / 5.488518 | 36.420965 / 7.231301 | 13.154975 / 7.033107 |
| barbell500-volcap-lowvol | Coinbase | 26.509128 / 6.460280 | 36.638077 / 7.680996 | 11.523506 / 7.167229 |
| barbell500-volcap-lowvol | Alpaca | 26.529512 / 6.460280 | 36.580874 / 7.723065 | 14.073246 / 7.016543 |
| barbell500-volcap-trend200-fixed | Coinbase | 26.509128 / 6.460280 | 36.638077 / 7.680996 | 11.523506 / 7.167229 |
| barbell500-volcap-trend200-fixed | Alpaca | 26.529512 / 6.460280 | 36.580874 / 7.723065 | 14.073246 / 7.016543 |
| barbell500-volcap-lowvol-invvol | Coinbase | 25.362658 / 5.329511 | 37.145328 / 6.107988 | 11.736419 / 6.223567 |
| barbell500-volcap-lowvol-invvol | Alpaca | 25.402887 / 5.341169 | 37.179253 / 6.122171 | 11.393249 / 6.369029 |
| barbell500-volcap-trend200-invvol | Coinbase | 25.362658 / 5.329511 | 37.145328 / 6.107988 | 11.736419 / 6.223567 |
| barbell500-volcap-trend200-invvol | Alpaca | 25.402887 / 5.341169 | 37.179253 / 6.122171 | 11.393249 / 6.369029 |
| barbell500-volcap-lowvol-fixed-25bp | Coinbase | 26.248855 / 6.460280 | 36.454570 / 7.690409 | 11.341180 / 7.231660 |
| barbell500-volcap-lowvol-fixed-25bp | Alpaca | 26.269159 / 6.460280 | 36.397428 / 7.732495 | 13.946472 / 7.075934 |
| barbell500-volcap-monthmin-invvol | Coinbase | 24.472114 / 4.752972 | 37.563175 / 5.062674 | 11.733995 / 6.307534 |
| barbell500-volcap-monthmin-invvol | Alpaca | 24.550733 / 4.766381 | 37.585763 / 5.076471 | 11.705498 / 6.485054 |
| barbell500-volcap-lowvol-spyscale | Coinbase | 26.509128 / 6.460280 | 35.152413 / 7.680996 | 7.632785 / 7.341565 |
| barbell500-volcap-lowvol-spyscale | Alpaca | 26.529512 / 6.460280 | 35.095449 / 7.723065 | 10.209548 / 7.179520 |
| barbell500-volcap-skew252-fixed | Coinbase | 26.518591 / 3.874609 | 30.267459 / 7.965941 | 8.879768 / 7.806356 |
| barbell500-volcap-skew252-fixed | Alpaca | 26.538976 / 3.896916 | 30.211287 / 7.969931 | 11.553321 / 7.624441 |
| barbell500-volcap-skew252-invvol | Coinbase | 22.123641 / 2.969715 | 15.052670 / 6.044856 | 16.155882 / 8.508954 |
| barbell500-volcap-skew252-invvol | Alpaca | 22.116498 / 2.987315 | 15.070452 / 6.042755 | 19.071304 / 8.574326 |

[Batch 30](batch30-sizing-isolation-and-veto.md) isolates fees and tests
the winner veto. [Exact results](batch30-sizing-isolation-and-veto.json)
include all three tiers for all 15 manifests. The leaderboard JSON keeps
the comparison schema with compact tier objects.
