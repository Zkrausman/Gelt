---
ticket: FLEET-635
base: 32bb0d5f6228533d0bf39b3555d3001329529bbc
scope: public Coinbase Exchange candle intake and frozen Batch 3 evidence
status: SCORED
activation: false
---

# Coinbase Exchange history and Batch 3

The [report](../research/batch3-cross-asset-campaign.md) records 60 scored
trials and zero qualifiers. The one-time run made no expansion request.
Tier 3 remains locked. This offline result grants no trading authority.

## Intake

`research/datalake/coinbase.py` uses the [public candles endpoint](https://docs.cdp.coinbase.com/api-reference/exchange-api/rest-api/products/get-product-candles)
with explicit UTC ranges and at most 300 buckets per page. Coinbase can
return earlier buckets and omit intervals without trades. Each page must be
strictly descending, aligned and valid before reversal and range filtering.
The lake audits the ascending result including missing intervals.

A preliminary unauthenticated GET returned HTTP 400 with sanitized body
`{"message":"User-Agent header is required."}`. A descriptive User-Agent
returned HTTP 200. No keys, redirects, account discovery or alternative
hosts. The [public limit](https://docs.cdp.coinbase.com/exchange/rest-api/rate-limits)
is 10 requests per second per IP. Three workers each slept 360 ms per page
plus request time. Reads have a 15 s timeout, four attempts within a 90 s
page budget, bounded exponential backoff with jitter and Retry-After handling.
No sync retry errors were logged.

`research/datalake/__main__.py` and `lake.py` default to Alpaca and reject
mixed or unknown source/feed pairs. The Coinbase source template and
canonical symbol identify each Exchange product. The only campaign logic
change in `research/campaigns/batch3_cross_asset.py` is checking that same
provider allowlist across the catalog. The registration and scoring logic
are unchanged.

## Data and reproducibility

On 2026-12-22 UTC, for each of BTC, ETH, SOL, AVAX, LTC and LINK, ran the
following for 1Day then 1Hour under a 1200 s per-command bound.

```sh
python3 -m research.datalake sync --provider coinbase --dir .cache/real-lake-cb/archive/$COIN --symbol "$COIN/USD" --timeframe "$FRAME" --start 2021-01-01T00:00:00Z
```

Preserve this ignored cache, including all original catalogs and objects.
The untrimmed archive has GAP status. Missing counts from January 2021 to
the last complete bucket of each timeframe are below. Isolated early hourly
records for SOL and AVAX do not establish continuous pre-listing coverage.

| Coin | Missing daily | Missing hourly |
|---|---:|---:|
| BTC | 0 | 10 |
| ETH | 0 | 10 |
| SOL | 167 | 4034 |
| AVAX | 272 | 6557 |
| LTC | 0 | 12 |
| LINK | 0 | 12 |

Combined the six archived catalogs and audit results by series key.
For each timeframe, `lake.common_days` selected the longest complete run
across all six symbols solely from UTC coverage, earliest on ties. Copied
the exact rows in each half-open window via `lake.read` and `lake.store`,
preserving source, feed and fetch times. Verified every ordered slice against
its original. Published all 12 entries together via `lake.publish` at the
cache root. No interpolation, resampling or provider substitution.

Both `python3 -m research.datalake audit --dir .cache/real-lake-cb` and
`export-manifest` with the same directory returned PASS. The all-series
interval is 965 days from 2023-03-05 to 2025-10-25 exclusive. The frozen
daily-only protocol uses 1,909 days from 2021-09-30 to 2026-12-22 exclusive,
split into 1,145 warmup, 382 validation and 382 holdout days. Its daily
split differs from the joint export. Verified coverage, the external pin
and split sizes before the single campaign invocation.

```sh
python3 -m research.campaigns.batch3_cross_asset --lake .cache/real-lake-cb --manifest-sha256 84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761 --confirm-untouched --out-dir .cache/real-lake-cb/frozen-run
```

The original CLI files remain in frozen-run. Removing `snapshot` from
`docs/research/batch3-cross-asset-campaign.json` and using `lake.encode`
reproduces the CLI JSON exactly. The snapshot includes source gap ranges,
catalog metadata and the #430 Alpaca documents. The companion Markdown
records the pins and the historical gap receipt. No raw candles are tracked.

## Offline verification

With a local Python audit hook denying socket connections, resolution,
bind and sendto in parent and child processes, the following passed.

- `python3 -m unittest discover -s research/datalake` ran 26 tests including
  `test_coinbase.py` and `test_lake.py` with mocked transport and fixture catalogs.
- `python3 -m unittest discover -s research/campaigns` ran 23 tests including
  `test_batch3_real_report.py` with both sets of report pins and the frozen matrix.

Published JSON SHA-256 `11ed49bc482a794f5377eedc9fdf2bcdc4d783b2065f9cc44c173e8eff060312`.
Published Markdown SHA-256 `0df9a8bacafdc7cfe2d463aea336a4de5d1afbec75ed8951572b9f0077390950`.
