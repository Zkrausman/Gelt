---
ticket: FLEET-824
issue: 655
base: 3c2277005493b9acf395618017bc2de16dbf2452
scope: Tier 1 offline test scheduling
status: verification_pending
tier3_locked: true
---

# Parallel barbell tests

The CI run reported in #655 reached the 600-second package timeout.
Allow independent tests to share the existing Go test scheduler. Keep
the timeout, test inputs, assertions, opt-in switches and coverage intact.
No production, workflow, data access or strategy changes.

## Isolation audit

The default package has 168 top-level tests. Forty already call
`t.Parallel()`. Add it to the other 128 and four independent `t.Run`
sites. Forward validation, forward history and qualification validation
construct fresh mutable series inside each subtest. Trend manifest
cases share only read-only manifest bytes per allocator and create
separate tapes and temporary directories. Go 1.26 gives each range
iteration its own variables.

Tests read package symbol lists, rule tables, manifests and decimal
constants without writing them. No test changes the working directory
or process environment. File mutations use per-test temporary roots
and cleanup. Keep mutable fixture maps and nested bar slices local.
The three separately tagged parity readers remain unchanged. Keep
the Batch 34 environment opt-in and Batch 30 flag opt-in serial when
enabled. Leave both disabled for this verification.

## Changed files

In `internal/barbell500/`, the affected `_test.go` file stems are
`batch17_oracle`, `breaker`, `btc_signed_var`, `capped_core_ablation`,
`crypto_washout_rebound`, `episodes`, `etf_hysteresis`, `etf_meanrev`,
`fee_matched`, `forward_120d`, `forward_capped_core`, `forward_conjunction`,
`forward_signedvar`, `forward`, `invvol_120d`, `invvol`, `lowvol`,
`manifest_eval`, `monthmin_veto`, `parity`, `plateau_120d`,
`plateau_conjunction`, `plateau_signedvar`, `qualification`, `skew252`,
`spyscale`, `trend200`, `volcap` and `voltarget_2022`. This spec is
the only other file.

## Measurement plan

Compare uncached single-package race runs of the base and candidate
with GOMAXPROCS=2 and with the Go CPU default, using the same toolchain,
disk scratch and shared host lock. Report wall time separately from Go's
package time. Target at least 40% lower wall time. Check the race suite
with archcheck, repeat barbell twice in one process, vet the package,
lint against the base and check the committed diff.
