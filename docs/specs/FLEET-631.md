---
ticket: FLEET-631
base: f47f8bf8b4b16b9af6c83d1148d312965f7c7e30
scope: public historical bars and offline Batch 3 evidence
status: UNSCORED
activation: false
---

# Batch 3 public history receipt

**0/60 scored.** The frozen input contract rejects gapped daily history.
No split, validation, holdout, qualification or expansion request was produced.
The [report](../research/batch3-cross-asset-campaign.md) lists counts, dates
and missing intervals. The [JSON](../research/batch3-cross-asset-campaign.json)
adds a snapshot of metadata to the unchanged campaign fields. Removing
`snapshot` and encoding via `lake.encode` reproduces the CLI JSON digest
`834d2d87c10a8432d2c1557af636fab0f2a9c97a0ebdd9df08e0d92e6f53ffe4`.
The published Markdown replaces the generic missing-data explanation
with the observed public fetch and gaps.

## Acquisition on 2026-12-22 UTC

The [public historical data exception](https://docs.alpaca.markets/us/docs/about-market-data-api)
and [bars reference](https://docs.alpaca.markets/us/reference/cryptobars-1)
cover the unauthenticated US feed. Only the fixed historical bars GET was
used. No credentials, account reads, other feeds or interpolation.

Started `python3 -m research.datalake sync --dir .cache/real-lake --start 2021-01-01T00:00:00Z`.
The first hourly page contained 167 bars with a next page. Stopped the
initial sync before catalog publication and split the same request into
bounded CLI runs. Used `--timeframe 1Day` for all six symbols and
`--timeframe 1Hour --symbol COIN/USD` in separate ignored directories,
at most three concurrent, with 600 s daily and 1,500 s per hourly run.
The existing bounded retries recovered from rate limits. One sanitized
receipt was HTTP 429 with body summary `{"code": null}` on attempt 1.
All seven runs published GAP catalogs. Verified each hourly catalog and
object, required identical metadata after lake.store, then combined the
unchanged entries via lake.publish. No data adapter edits were needed.

Preserve `.cache/real-lake` in f99a without refreshing it. Its 12 objects
hold 12,347 daily and 296,252 hourly observations. The canonical payload
SHA-256 is `28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7`.
The manifest.json file SHA-256 is
`11f104829ecc870db7fae5220a336be4dc06fc26741ee6f145bf7e7761cafe46`.

## Verification

- `python3 -m research.datalake audit --dir .cache/real-lake` and
  `python3 -m research.datalake export-manifest --dir .cache/real-lake`
  both exited 1 with GAP, 53 gap ranges and no eligible split. The
  catalog pin identifies the incomplete lake. It is not a PASS export.
- Ran `python3 -m research.campaigns.batch3_cross_asset --lake .cache/real-lake --manifest-sha256 28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7 --confirm-untouched --out-dir <fresh-temporary-directory>`
  once. It returned `UNSCORED MISSING_OR_UNVERIFIED_HISTORY`.
- `python3 -m unittest discover -s research/datalake` passed 19 tests.
  `python3 -m unittest discover -s research/campaigns` passed 20 tests.
  The additions in `research/datalake/test_lake.py` and
  `research/campaigns/test_batch3_real_report.py` use mocked inputs
  or committed metadata only.
- `.gitignore` excludes the checkout cache. `git ls-files .cache` was empty.
  The other edits are this spec and the two linked report files.
