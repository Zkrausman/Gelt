---
ticket: FLEET-776
title: Batch 34 ETF drawdown defenses and mandatory 2022 stress
base: af16deda3633b39a3cda06e114f64185892d6d96
scope: Tier 1 offline replay
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
holdout_materialized: false
---

## Fixed protocol

Record the owner's one-shot rejection only in the hypothesis ledger.
Retire unhedged 120d rotation. Keep all 23 prior manifest combinations
available for historical reproducibility. No new experiment uses that
rotation. No refitting, parameter grid, account access, orders, spending,
host changes or routing changes. The owner BTC floor stays unchanged.

Use the existing daily LowVol winner and signed-variance plus VolCap
crypto signal. Compare these two fixed additions with matched controls.

| ETF variant | Allocator | Constraint |
|---|---|---|
| `macro6_lowvol_voltarget12` | `fixed_25bp` | 12% annual volatility target on 20 completed daily returns, $100 gross entry floor |
| `macro6_lowvol_spy200_cap225` | `invvol` | SPY strictly above its 200-session average for equity winners, $225 ETF budget ceiling |

Both require `signedvar_volcap_55_20`, Train+Val, enforced breakers and
the standard 1×, 2×, 3× cost vector. For each, require **all** 2022
ETF-only tiers to have maximum account drawdown strictly below 12% and
zero breaker trips. The normal combined screen remains necessary. An
otherwise passing manifest must return FAIL and exit 1 if stress fails.
A completed comparison exits 0 even when individual cases fail. Invalid
arguments, mixed sources, wrong pins, calendars or locks return 2 without
a report. Synthetic fixtures are explicitly labeled.

## Changed files

- `internal/barbell500/voltarget_2022.go` and `voltarget_2022_test.go`
  implement and exercise exact sizing, equity vetoes, historical stress,
  cash attribution, two-venue comparisons and tape authentication.
- `internal/barbell500/manifest_eval.go` and `manifest_eval_test.go`
  register both rules, cap the InvVol budget before any transfer, enforce
  stress and reconcile calendar years with the traded account.
- `cmd/gelt-qualify/main.go`, `voltarget.go` and `voltarget_test.go`
  dispatch and exercise the three-tape CLI.
- `docs/research/HYPOTHESIS_LEDGER.md`, the [report](../research/batch34-voltarget-and-2022-bear-stress.md)
  and [record](../research/batch34-voltarget-and-2022-bear-stress.json)
  preserve the retirement and historical evidence. This spec records reproduction.

## Reproduction

From the checkout root, use the [Batch 11 loader](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
`inputs()` after matching its three header pins to [FLEET-749](FLEET-749.md#reproduction).
Only the isolated directories `trainval-macro-etf-6-1d`,
`trainval-coinbase-1d-pre20250911` and `trainval-alpaca-1d-pre20250911`
under `~/.local/share/gelt-datalake/` are authorized. Never enumerate
their parent. Require authenticated payloads and aligned timestamps
strictly below 1757548800. Encode each as a private scratch file using
`research.factory.ledger.encode` with source `macro`, `coinbase` or
`alpaca`, the locked route and tier, sessions, and original open/close
strings in bars. Create `work` with `mktemp -d /tmp/gelt-trainval-XXXXXXXX`
and set `umask 077` before writing `macro.json`, `coinbase.json` and
`alpaca.json`. Check all three SHA-256 values against Batch 32 before
running. Keep raw tapes outside Git.

For the two new manifests and the stress CLI, all tape paths must
identify these literal names under the same absolute staging directory
with a 6–16 character alphanumeric suffix. Paths are checked together
before any tape I/O. The Linux reader requires an owned 0700 directory
and owned 0600 regular files with one link, at most 1 MiB apiece.
Directory and file opens reject symlinks. Staging is for the verified
exports or wholly synthetic fixtures only. Never stage a raw archive.
These checks confine input locations. Full content pins still verify the
bytes read. The 23 earlier manifest combinations keep their original
input contract.

With `work` pointing at that private directory and the shared
`/tmp/zack-gelt-heavy-tests.lock` held, run the following.

```sh
export GOTOOLCHAIN=go1.26.12 GOFLAGS=-buildvcs=false GOWORK=off
export GOTMPDIR="$HOME/.cache/gotmp" GOMAXPROCS=2 GOPROXY=off
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -voltarget-stress -etf-tape "$work/macro.json" \
  -coinbase-crypto-tape "$work/coinbase.json" \
  -alpaca-crypto-tape "$work/alpaca.json" > "$work/stress.json"
sha256sum "$work/gelt-qualify" "$work/stress.json"
```

For the manifest check, copy the existing LowVol conjunction
[manifest](../../cmd/gelt-qualify/testdata/manifests/barbell500-lowvol-signedvar-volcap-invvol.json)
into private scratch. Substitute each ETF variant and allocator above,
use the ETF variant as candidate name and retain the remaining fields.
Run `-barbell-manifest FILE -etf-tape ETF -crypto-tape VENUE` for both
venues. Check the full runs and standalone rows against the comparison.

## Evidence

- The Linux amd64 binary after the input-boundary correction had SHA-256
  `cead9f054fc359fca2c87892d5927c2b0ff440181e715fc17566bb8ed1e21d09`.
  Comparison stdout including LF had SHA-256
  `ddafa3aff0e36290cd9c9079c1deed5d2ea62b96d10d753a087f9933382be3b1`.
  The committed JSON retains each field and adds input metadata, costs,
  gate limits, windows and the stdout hash.
- Independent fraction checks reconciled 45 tier rows including the
  repeated standalone control. All 12 combined control rows matched
  Batch 32 net, drawdown, trips, sides, switches and fees. A separate
  calculation using integer square roots verified 183 floor exclusions
  and 195 SPY vetoes in 2022, then 93 and five in the combined period.
- At 2× in 2022 the control breached with 15.441928% account drawdown.
  Floor only reached 9.695706%, volatility targeting 4.886461% and
  capped core 3.369248%. Both defenses passed historical stress across
  all three tiers and reduced combined 2× net on both venues relative to
  their matched controls. No selection or qualification.
- `go test -p 2 -count=1 -run '^TestVolTarget|^TestArchitecture$' -v ./internal/barbell500 ./cmd/gelt-qualify ./test/archcheck`
  passed. Synthetic coverage includes 27% equality, the next higher
  volatility, exact entry fees, prior-close causality, gate equality,
  zero substitution, investment counts, simultaneous breaches, malformed
  inputs and an independent stress failure blocking manifest success.
  Architecture stayed at 48/49 (97.959%), with only the existing
  `pkg/server/auth` island, no inversions and zero M2 findings.
- The 30 research intake and Batch 18 tests passed. Python discovery
  passed for datalake (61), intake (37) and stats (24). Full Linux gate
  receipts and the independent review belong to the PR.
