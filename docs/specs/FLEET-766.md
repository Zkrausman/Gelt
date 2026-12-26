---
ticket: FLEET-766
title: Batch 31 rotation plateau and BTC signed variance
base: fa146c991b00c59abdc3ab4076a5b99d789f3dd2
scope: Offline compiled Train+Val research
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
---

## Scope

- In `internal/barbell500/`, `plateau_120d.go`, `btc_signed_var.go`,
  `manifest_eval.go` and their tests share the existing account path,
  continuous breaker, equal-book control and annual reconciliation.
  Four signed-variance tuples join the previous 15. Retain 25/25 bp
  crypto fees on both allocators. The BTC gate replaces VolCap and
  applies to both assets on the next open after 28 completed returns.
- In `cmd/gelt-qualify/`, `main.go`, `plateau.go`, `plateau_test.go`
  and `testdata/manifests/barbell500-{120d,lowvol}-signedvar-invvol.json`
  expose the grid and the two canonical InvVol screens. The existing
  Go manifest command also accepts the corresponding fixed tuples.
- In `docs/research/`, [Batch 31](../research/batch31-120d-plateau-and-btc-var.md),
  its [exact JSON](../research/batch31-120d-plateau-and-btc-var.json)
  and `HYPOTHESIS_LEDGER.md` record the results and tested identifiers.

## Reproduction

Use the [Batch 11 reader](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
`inputs()` only. Authenticate headers and payloads for the three private
directories under `~/.local/share/gelt-datalake/` listed in the JSON
`cache_manifest_sha256`. Check their independent [Batch 30 pins](../research/batch30-sizing-isolation-and-veto.json)
and require all timestamps before 2025-09-11 UTC. Encode private tapes
as in [FLEET-749](FLEET-749.md#reproduction), preserving price strings.
Check the three tape hashes before invoking the binary.

Build with Go 1.26.12, `GOFLAGS=-buildvcs=false` and disk compiler
scratch under the shared heavy-test lock. Run from the checkout root.

```sh
go build -p 2 -o "$bin" ./cmd/gelt-qualify
"$bin" -plateau-120d -etf-tape "$macro" -coinbase-crypto-tape "$coinbase" \
  -alpaca-crypto-tape "$alpaca" > "$private/grid.json"
"$bin" -barbell-manifest "$candidate" -etf-tape "$macro" -crypto-tape "$venue"
```

Repeat the manifest command on each venue with each canonical file
and its private fixed copy. In that copy replace the candidate suffix
`-invvol` with `-fixed-25bp` and the allocator with `fixed_25bp`.
Preserve other bytes and the final newline. Check each stdout SHA-256,
including the newline. The plateau command returns 0 for a completed
grid even if a neighbor fails. Its `pass_rate` and `passed_neighbors`
use 2× results on both venues. `pass_rate_all_tiers` adds the standard
all-tier risk checks. The manifest command returns 1 on a
scored failure. Neither grants trading authority.

## Evidence

The compiled synthetic checks cover all grid points, exact tie and
expiration behavior, next-open entry and exit, unsupported tuples,
annual slices, latch, cutoff and input rejection. The real center
matched all six Batch 30 tiers on fees, sides, full and annual returns,
drawdowns and trips. Exact Fraction checks reconciled every annual
chain and independently computed pass rates, dispersion and permitted
BTC decisions. The JSON stores reduced ratios in return units, with
full and annual windows in order. All 26 neighbors passed. The BTC
filter improved net in 24/24 full comparisons but raised maximum
drawdown in three. No selection, activation or Holdout access.
