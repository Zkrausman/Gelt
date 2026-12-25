# Train+Val barbell leaderboard

NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true · holdout_materialized: false

Each venue ranks EVALUATED ahead of FAIL, then uses higher 2× net return, lower 2× maximum drawdown, fewer 2× breaker dates and manifest filename. Rows follow Coinbase rank. Equal results can have different ranks.

## As-configured comparisons

The $500 account includes a $50 reserve. ETF entry/exit fees are 5/5 bp. Crypto charges 25/25 bp for InvVol and 15/25 bp otherwise, before stress. Cross-allocator differences include fees. Enforce latches the breaker. Audit records breaches.

| Candidate | ETF | Crypto | Allocator | Mode | Coinbase rank · verdict | Alpaca rank · verdict |
|---|---|---|---|---|---|---|
| barbell500-120d-volcap | macro6_120d | volcap_55_20 | fixed | Enforce | 1 · EVALUATED | 1 · EVALUATED |
| barbell500-120d-donchian | macro6_120d | donchian_55_20 | fixed | Enforce | 2 · EVALUATED | 2 · EVALUATED |
| barbell500-volcap-lowvol | macro6_lowvol_60 | volcap_55_20 | fixed | Enforce | 3 · EVALUATED | 3 · EVALUATED |
| barbell500-volcap-trend200-fixed | macro6_trend200 | volcap_55_20 | fixed | Enforce | 4 · EVALUATED | 4 · EVALUATED |
| barbell500-volcap-lowvol-invvol | macro6_lowvol_60 | volcap_55_20 | invvol | Enforce | 5 · EVALUATED | 5 · EVALUATED |
| barbell500-volcap-trend200-invvol | macro6_trend200 | volcap_55_20 | invvol | Enforce | 6 · EVALUATED | 6 · EVALUATED |
| barbell500-volcap-lowvol-spyscale | macro6_lowvol_60 | volcap_55_20 | spyscale | Enforce | 7 · EVALUATED | 7 · EVALUATED |
| barbell500-volcap-skew252-fixed | macro6_skew252_monthly | volcap_55_20 | fixed | Enforce | 8 · EVALUATED | 8 · EVALUATED |
| barbell500-volcap-skew252-invvol | macro6_skew252_monthly | volcap_55_20 | invvol | Enforce | 9 · EVALUATED | 9 · EVALUATED |

## Cost sensitivity

Net return and maximum drawdown are percentages. Trips count distinct breach dates. A simultaneous floor and peak breach counts once. Only display values are rounded.

| Candidate | Cost | Coinbase net | Max DD | Trips | Alpaca net | Max DD | Trips |
|---|---:|---:|---:|---:|---:|---:|---:|
| barbell500-120d-volcap | 1x | 104.519446% | 10.388713% | 0 | 108.713003% | 10.390909% | 0 |
| barbell500-120d-volcap | 2x | 101.668706% | 10.485604% | 0 | 106.025387% | 10.487828% | 0 |
| barbell500-120d-volcap | 3x | 98.826770% | 10.583554% | 0 | 103.346087% | 10.585808% | 0 |
| barbell500-120d-donchian | 1x | 102.878394% | 10.483678% | 0 | 107.043205% | 10.487594% | 0 |
| barbell500-120d-donchian | 2x | 99.854305% | 10.592434% | 0 | 104.182353% | 10.596408% | 0 |
| barbell500-120d-donchian | 3x | 96.839536% | 10.702611% | 0 | 101.330335% | 10.706644% | 0 |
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
