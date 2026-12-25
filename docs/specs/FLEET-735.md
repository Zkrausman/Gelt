---
ticket: FLEET-735
title: Native-volume CMF28 versus VolCap on cutoff-safe daily partitions
pillar: A
base: df99cfe0695ca33d6c17bcbd3c73c941b1035558
scope: Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
activation: false
---

## Input custody

`research/datalake/raw_volume_extract.py` accepts two physical partitions
under `/home/zack/.local/share/gelt-datalake/`. The manifest pin is the
SHA-256 of the canonical manifest payload inside its checksum envelope.

| Directory | Series | Manifest SHA-256 | Projection SHA-256 |
|---|---:|---|---|
| `raw-coinbase-pre20250911` | 6 | `85e5bc9135e4fb0325bf2ae5df27d304661faa949b3449a04e6e2d561c6f79e3` | `01424d79e9cf41410d45f0014b1cac22766126d79ff1f24ea28b53acac91309d` |
| `raw-alpaca-pre20250911` | 2 | `d0f3b782efbc8e7f6339fe1b14430a57650cdb0c87beecfa4a2f0ada54cbbe34` | `ac36e9fcd0ff788b5cc232c3ae86884960f129e32dc7e28dde86947d8cf90063` |

Before opening payloads, verify both manifest identities, exact rosters,
providers, feeds, unique object references, and 921 UTC days from
2023-03-05 through 2025-09-10. The exclusive end is 2025-09-11 00:00 UTC.
Check ownership and mode 0700 for partition and object directories.
Read only single-link owned 0600 regular files without following symlinks.
Verify each object digest before decoding. Validate each timestamp, positive
native volume, finite prices and OHLC bounds using exact decimal values.

Private 0700 projections under `~/.local/state/gelt-research-staging/` use
0600 content-addressed files. Both extractor commands reproduced their
original pins on reuse. No provider queries, legacy catalog reads, raw
bars in Git, orders, live changes or qualification.

## Combined comparison

The guarded Batch 11 reader authenticated the following three additional
Train+Val manifests under the same lake root. It checked the exact payload
pins, file modes, dates, provenance, exclusive end 1757548800 and
`holdout_materialized: false`. These checks never traverse a parent catalog.

| Directory | Manifest SHA-256 |
|---|---|
| `trainval-macro-etf-6-1d` | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` |
| `trainval-coinbase-1d-pre20250911` | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` |
| `trainval-alpaca-1d-pre20250911` | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` |

Before staging, `research/campaigns/batch26b_cmf28_real_volume.py`
invokes the guarded Batch 11 reader and checks both price-only reference
calendars. It uses the native-volume projections for signals, fills and
matched crypto controls. Its guarded Batch 25 loader returned the identical
1,288-session ETF panel as Batch 11, including warmup history. All three
reference calendars ended on 2025-09-10. No input from these checks was
used to change any rule, fee, lag or threshold.

## Reproduction

Run from the repository root with private staging already provisioned.

```bash
python3 -B -m research.datalake.raw_volume_extract --root /home/zack/.local/share/gelt-datalake/raw-coinbase-pre20250911
python3 -B -m research.datalake.raw_volume_extract --root /home/zack/.local/share/gelt-datalake/raw-alpaca-pre20250911
python3 -B -m research.campaigns.batch26b_cmf28_real_volume
python3 -B -m unittest research/datalake/test_raw_volume_extract.py research/campaigns/test_batch26b_cmf28_real_volume.py research/datalake/test_crypto_volume_projection.py research/campaigns/test_batch26_cmf28_readiness.py
```

The 35 tests passed normally and with a process-wide audit hook blocking
`socket.*`. `research/datalake/test_raw_volume_extract.py` adds checks for
the exact root/pin mapping, mixed-root refusal at argument parsing,
directory modes and an extra unapproved series in a self-consistent fixture.
`research/campaigns/test_batch26b_cmf28_real_volume.py` verifies that a
missing or untrusted reference, a misaligned calendar or disagreement
between the two ETF readers stops the run before staging or scoring.

## Evidence

Two runs of the standalone scoring grid produced identical aggregate
digests for Coinbase BTC/ETH, Alpaca BTC/ETH and Coinbase six-coin
sensitivity. The CMF28 rule had lower net return and greater maximum
drawdown than VolCap in all 12 matched scenarios. The runs used exact
fractions for returns, costs, drawdown depth and comparison.

Two offline invocations of the campaign took 15.59 and 16.68 seconds.
Both emitted identical [aggregate JSON](../research/batch26b-cmf28-real-volume.json)
with SHA-256 `fe870607dcb55adb9d5a6721dbb4615d19d4015b630d5e91e482127e8506034d`.
The three standalone grids matched their saved results exactly. Checks
covered all 48 standalone books and 64 combined audit and enforced paths,
including the maximum episode depth, calendar bounds and reported percentages.
The combined checks also reconciled first breaches with hard and peak dates.

The [report](../research/batch26b-cmf28-real-volume.md) compares both venues
under fixed and Batch 23 bounded inverse-volatility funding. CMF28 trailed
VolCap on return and drawdown in 16/16 combined audits and triggered a
breaker in 13/16 accounts. VolCap triggered none. The
[ledger](../research/HYPOTHESIS_LEDGER.md) records the rejection.
