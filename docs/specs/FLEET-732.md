---
ticket: FLEET-732
title: "Daily native crypto volume projection and Batch 26 CMF28 readiness"
base: 70ab6d53e3c8f2a96006542066d6ec71c52d7d93
pillar: A
risk: routine
scope: synthetic offline Train+Val fixtures only
status: NOT_QUALIFIED
readiness: AWAITING_VOLUME_PROJECTION
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
activation: false
---

## Contract and entry points

`research/datalake/crypto_volume_projection.py` accepts one externally
pinned normalized envelope on stdin. It never locates a provider file
or opens the existing OHLC caches. The commands below describe a future
offline handoff with an independently supplied digest. The only inputs
exercised here were invented in temporary directories.

```sh
python3 -m research.datalake.crypto_volume_projection \
  --source-sha256 "$source_pin" --out "$stage/volume-candidate" < "$envelope"
python3 -m research.campaigns.batch26_cmf28_readiness \
  --projection "$stage/volume-candidate" --manifest-sha256 "$manifest_pin"
```

Use a private 0700 absolute local staging directory and a new
`volume-<name>` child with a lowercase ASCII alphanumeric or hyphen
suffix. Keep it outside other volume destinations, protected catalogs
and pinned caches. The projector rejects existing destinations. It
writes each symbol object under its SHA-256 plus `.json`, then writes
the manifest under its own SHA-256 plus `.json`. Objects and manifest
have mode 0600. A failed publication can leave an incomplete directory.
No receipt is issued until the projector has read back the result.
Use a fresh destination for a retry.

The input is canonical UTF-8 JSON as emitted by
`research.factory.ledger.encode` with its final newline, at most 16 MiB.
All top-level fields are required. Extra and duplicate keys fail.

| Fields | Required values |
|---|---|
| `schema`, `timeframe` | `gelt.crypto.native-volume.v1`, `1d` |
| `venue` | `coinbase` or `alpaca`, one venue per projection |
| `volume_source`, `volume_unit` | `venue_native`, `base_asset` |
| `synthetic`, `imputed`, `holdout_materialized` | Boolean false for each |
| `start`, `end` | Positive integer UTC midnight seconds, start inclusive and end exclusive, end ≤ 1757548800 |
| `bars` | Nonempty map from supported USD pairs to ordered daily arrays |

The universe is any declared subset of BTC, ETH, SOL, AVAX, LTC and
LINK against USD using slash notation. Each symbol must span the full
same interval exactly once per UTC day. Bars have exactly integer `ts`
and positive plain decimal strings `o,h,l,c,v` with up to 18 digits
on either side of the point. Open and close must be in the high-low
range. Synthetic test data exercises the producer contract without
providing real provenance. The receipt always says `SUPPLIED_UNVERIFIED`.

## Batch 26

`research/campaigns/batch26_cmf28_readiness.py` defaults to a no-input
readiness receipt. The optional dry run rechecks private files, pins,
metadata, cutoff, full calendar and raw source identity before replay.
It requires 32 days for a 28-day window ending t−2, next-day delayed
entry and a later settlement. It reports only structural scenario counts.
A supplied digest cannot qualify a source or unlock historical evidence.

The [report](../research/batch26-cmf28-readiness.md) fixes both controls,
lag conventions and exact hurdles. The single long position retains units
until a switch, a cash signal or final open settlement. Both fee scenarios
charge each side, including forced settlement. Cap entry cash at $225
and reject purchases below $150 gross. OwnerBTCFloor stays separate at
0.000207247 BTC. No live or paper operations, credentials or network
inputs are involved.

## Verification

```sh
python3 -m unittest research/datalake/test_crypto_volume_projection.py research/campaigns/test_batch26_cmf28_readiness.py
python3 -m research.campaigns.batch26_cmf28_readiness
```

The two synthetic test modules exercise both module entry points,
immutable private publication, corrupt and rehashed objects, cutoff,
gaps, exact volume arithmetic, control winners, timing, fees and floor.
The no-input CLI must reproduce
[the JSON receipt](../research/batch26-cmf28-readiness.json) byte for byte.
