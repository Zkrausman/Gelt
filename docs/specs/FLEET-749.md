---
ticket: FLEET-749
title: Unified seven-manifest Train+Val leaderboard
base: 2ec5e5bef4c030c6b9fc7e2482382a9d4268bbdd
scope: Offline compiled evaluation
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
---

## Result

The [comparison](../research/barbell500-unified-trainval-leaderboard.md)
and [exact scores](../research/barbell500-unified-trainval-leaderboard.json)
cover seven registered tuples, two venues and three fee tiers. All 14
compiled reports returned EVALUATED. No tier tripped either breaker.
At 2× fees the fixed 120-day ETF and volatility-capped crypto combination
had the highest Train+Val net return on both venues, 101.668706% on
Coinbase and 106.025387% on Alpaca. Its maximum drawdowns were 10.485604%
and 10.487828%. LowVol and Trend200 matched within each common allocator.
These are historical, as-configured comparisons. InvVol changes both
sizing and fees. No tuning, promotion or owner BTC is involved.

## Reproduction

Build `./cmd/gelt-qualify` from the base above with Linux amd64 Go 1.26.12,
`GOFLAGS=-buildvcs=false` and `go build -p 2 -o "$bin" ./cmd/gelt-qualify`.
The executable SHA-256 was
`404f00dd16d99978bc20fa5f40ef51cba365141541ed376be527e90da96c938b`.

Use only the [Batch 11 reader](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
function `inputs()`. It verifies all three headers before reading bars,
requires the exclusive 2025-09-11 UTC cutoff and checks every payload.

| Cache | Canonical manifest SHA-256 |
|---|---|
| trainval-macro-etf-6-1d | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` |
| trainval-coinbase-1d-pre20250911 | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` |
| trainval-alpaca-1d-pre20250911 | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` |

Encode isolated Tape files with `research.factory.ledger.encode`, the locked
route, original open/close strings, shared session timestamps and sources
`macro`, `coinbase` and `alpaca`. Copy the five files in
`testdata/barbell_manifests/` unchanged into a private directory. Add
`barbell500-120d-{donchian,volcap}.json` with the stem as candidate,
`macro6_120d`, the corresponding `{donchian,volcap}_55_20`, fixed allocation,
breaker enforcement true and `manifest_bridge.emit` defaults.

```sh
python3 -B -m research.agent_discover.manifest_runner \
  --gelt-qualify-bin "$bin" --manifest-dir "$candidates" --etf-tape "$macro" \
  --coinbase-crypto-tape "$coinbase" --alpaca-crypto-tape "$alpaca" --out "$new"
```

## Contract and checks

In `research/agent_discover/`, `manifest_bridge.py` adds only the two
registered Trend200 tuples. `manifest_runner.py` accepts either named
venue or both. The original `--crypto-tape` retains its 2× format.
Every tape and candidate pin is checked before a child runs. Each
venue ranks complete FAIL reports behind EVALUATED. A scored FAIL
publishes results with exit 1. An unscored error can also exit 1 but
publishes nothing. Require fresh stdout and a new output directory.

`test_manifest_bridge.py` and `test_manifest_runner.py` exercise closed
dispatch, exact ranking, cutoff refusal, source identity and child failures
with synthetic data. All 42 exact tier results and displayed cells were
checked against fresh reports. All eight matching Batch 27 stdout
hashes agreed. Private tapes and per-child reports stay outside Git.
