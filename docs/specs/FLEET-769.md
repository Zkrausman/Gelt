---
ticket: FLEET-769
title: Batch 32 signed-variance plateau and VolCap conjunction
base: 95026705a2895da063e340f1a569f9bd84b14240
scope: Offline compiled Train+Val research
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
---

## Implementation

- In `internal/barbell500/`, `plateau_signedvar.go`, `btc_signed_var.go`,
  `manifest_eval.go` and their tests use the shared account path for
  the 27 grid points and the matched accounts. The original
  `btcSignedGate` and `signedReplay` signatures and 28-return rule remain
  intact. All 19 prior dispatch entries remain. Four new entries pair
  `signedvar_volcap_55_20` with `macro6_120d` or `macro6_lowvol_60`
  and `invvol` or `fixed_25bp`. The equal-budget control follows the
  same gates. The optional trace observes only completed execution.
- In `cmd/gelt-qualify/`, `main.go`, `plateau.go`, `plateau_test.go`
  and `testdata/manifests/barbell500-{120d,lowvol}-signedvar-volcap-invvol.json`
  expose the new grid and both canonical conjunction accounts.
- In `docs/research/`, [Batch 32](../research/batch32-signedvar-plateau-and-conjunction.md),
  its [exact JSON](../research/batch32-signedvar-plateau-and-conjunction.json)
  and [the hypothesis ledger](../research/HYPOTHESIS_LEDGER.md) record
  the screen, comparisons and limits.

## Reproduction

Use only the isolated directories `trainval-macro-etf-6-1d`,
`trainval-coinbase-1d-pre20250911` and `trainval-alpaca-1d-pre20250911`
under `~/.local/share/gelt-datalake/`. Compare the three header pins
with [FLEET-749](FLEET-749.md#reproduction) and the Batch 30 and 31
JSON before calling the [Batch 11 reader](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
`inputs()`. Authenticate every payload and require aligned sessions
strictly before 2025-09-11 UTC. Avoid parent catalogs and mixed archives.
Use `research.factory.ledger.encode` on each locked tape with its source,
session timestamps and original open/close strings. Compare all three
SHA-256 values to `tapes` in both prior reports before replay. This gives
1,288 ETF sessions and 921 daily bars per venue ending September 10.

Run at the repository root with Go 1.26.12 under the shared heavy-test
lock. Use private scratch for inputs and stdout. Hash exact stdout bytes
including the final newline.
The Linux amd64 binary SHA-256 was
`b8d4b184b4fcf82a267541104d944f17b0e68c6e821606f0aeb7dcf022191e53`.

```sh
export GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp"
go build -p 2 -o "$bin" ./cmd/gelt-qualify
"$bin" -plateau-signedvar -etf-tape "$macro" \
  -coinbase-crypto-tape "$coinbase" -alpaca-crypto-tape "$alpaca"
"$bin" -barbell-manifest "$candidate" -etf-tape "$macro" -crypto-tape "$venue"
```

Run the second operation for each of the 12 candidates on both venues.
Use the `candidate` stems in `reports` under `cmd/gelt-qualify/testdata/manifests/`
except for `barbell500-volcap-lowvol-invvol` under `testdata/barbell_manifests/`.
For the four signed fixed controls, copy the corresponding InvVol bytes
privately, replacing the candidate suffix `-invvol` with `-fixed-25bp`
and the allocator `invvol` with `fixed_25bp`. Keep the final newline.
Check the reported candidate, tape and manifest hashes. Exit 0 on the
grid means the evaluation completed. A scored manifest failure returns 1.
Neither operation grants promotion.

## Checks and evidence

Synthetic checks cover signed window expiry, ties, next-open causality,
a rejected volatile winner without substitution, holding through a
VolCap violation, a forced BTC-gate exit and both allocation paths.
The CLI exercises the full tuple set, simultaneous breaker trips,
annual continuity, mixed inputs and cutoff refusal. Architecture retains
48/49 packages with the existing `pkg/server/auth` exception, no new
islands or inversions and zero M2 findings.

Exact Fraction checks reconcile 234 annual chains, the 26-neighbor
rates, median distances and gate counts. The center matches all six
signed 120-session InvVol tiers. The signed-only reports match Batch 31,
and VolCap matches Batch 30 on fees, sides, returns, drawdowns and trips.
Independent signal checks reproduce the six fixed traces’ partial-2023
entry and exit dates. All 24 partial-2023 comparisons tied on both
return and drawdown. No orders, account access, BTC floor changes or
sealed observations were involved.
