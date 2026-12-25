---
ticket: FLEET-751
title: Batch 28 monthly ETF skewness
base: 6f806b729ca02b00c8fa497f24d5504f022b6972
scope: Offline compiled Train+Val manifests
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
---

## Decision

Reject Skew252 as an improvement. [Batch 28](../research/batch28-skew252-manifest.md)
earned less than monthly LowVol in 24/24 combined comparisons. Maximum
drawdown was deeper in 18/24, but lower in all six standalone 2022 ETF
cases. Neither rule tripped a breaker. No tuning or qualification.

## Scope and checks

- In `internal/barbell500/`, `skew252.go` and `manifest_eval.go` add two
  closed tuples, exact ranking and native stress comparisons. Their
  `_test.go` files cover warm-up, signed moments, exact ties, timing,
  delayed execution, breaker liquidation and standalone isolation.
- In `cmd/gelt-qualify/`, `manifest_test.go` compares CLI results with
  direct replays of `testdata/manifests/barbell500-volcap-skew252-{fixed,invvol}.json`.
  In `research/agent_discover/`, `manifest_bridge.py` and
  `test_manifest_bridge.py` cover all nine combinations and reject others.
- In `docs/research/`, `batch28-skew252-manifest.{md,json}` records the
  pairs. `barbell500-unified-trainval-leaderboard.{md,json}` retains all
  seven prior rows, including their 14 stdout hashes and ranks. The
  hypothesis ledger extends coverage through 28.

## Reproduce

Use Linux Go 1.26.12, `GOFLAGS=-buildvcs=false` and
`go build -p 2 -o "$bin" ./cmd/gelt-qualify`. Follow the
[FLEET-749 recipe](FLEET-749.md#reproduction) for the seven original
manifests and isolated tapes. Use only the Batch 11 reader's `inputs()`
with all three [cache pins and tape digests](../research/batch28-skew252-manifest.json).
It authenticates every header before reading bars and checks payloads
against their calendars. Require every timestamp before 2025-09-11 UTC.
Copy the two new JSON files unchanged into the same private candidate directory.

```sh
python3 -B -m research.agent_discover.manifest_runner \
  --gelt-qualify-bin "$bin" --manifest-dir "$candidates" --etf-tape "$macro" \
  --coinbase-crypto-tape "$coinbase" --alpaca-crypto-tape "$alpaca" \
  --timeout-seconds 180 --out "$new"
```

The runner returned 0. All 54 primary tiers matched the compiled reports.
For Skew252, pair `runs` with `monthly_comparisons` by venue, allocator,
extra sessions and stress. Count the identical fixed 2022 diagnostics once.
Only primary runs set gates and ranks. Report net as `100 × (final / 500 − 1)`
and DD as `100 × max_dd` with exact fractions. Preserve raw input privacy.
