# Batch 26B · Native-volume CMF28 versus VolCap

**Blocked before scoring · AWAITING_CUTOFF_SAFE_OBJECTS**
**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

The two pinned manifests point to daily objects that cross the exclusive
2025-09-11 UTC cutoff. No raw object was opened or hashed. The campaign
stopped before loading the ETF cache or creating a projection. The
[receipt](batch26b-cmf28-real-volume.json) records a null historical result.

| Manifest under the local lake | Required daily series | Declared object span, inclusive | Eligible objects |
|---|---|---|---:|
| `raw-coinbase/manifest.json` | BTC, ETH, AVAX, LINK, LTC, SOL against USD | 2023-03-05 through 2026-12-22 | 0 of 6 |
| `raw-alpaca/manifest.json` | BTC and ETH against USD | 2023-03-05 through 2026-12-22 | 0 of 2 |

Each required entry declares 1,389 bars in a single object. The requested
921 days end on 2025-09-10. A whole-object checksum would require reading
beyond that boundary. No claim about volume completeness, zeros or gaps
can be verified from these manifest dates alone.

## Evidence still needed

The owner must supply independently pinned partitions containing only
2023-03-05 through 2025-09-10 UTC. Each series must contain all 921 daily
bars with positive native base-asset volume. Preserve the existing raw
caches. Alpaca altcoins are excluded.

| Planned comparison | Historical evidence |
|---|---|
| Coinbase and Alpaca BTC/ETH, CMF28 versus unweighted, price only and VolCap | Unavailable |
| Coinbase six-coin sensitivity, same four rules | Unavailable |
| Fixed $225 ETF and $225 crypto plus $50 reserve | Unavailable |
| Batch 23 bounded inverse-volatility allocation with the same reserve | Unavailable |

Net returns, maximum drawdowns, trades, breaker counts and drawdown
episodes are unknown. No candidate was selected. Synthetic tests exercise
the [protocol](../specs/FLEET-Wave-23B.md) without establishing market
performance. The [Batch 26 readiness report](batch26-cmf28-readiness.md)
describes the original signal and fee hurdles.
