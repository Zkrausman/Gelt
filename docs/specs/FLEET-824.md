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

## Matched race timings

On Linux amd64 with Go 1.26.12, compare `3c2277005493b9acf395618017bc2de16dbf2452`
with `a8ea5c74913c0d8d7c2aab1777a52cb6f586afb7` in the same checkout.
The table shows one successful uncached run per case. The host reported
eight CPUs via `nproc`. Times are seconds. Wall time includes the Go
command's build and launch overhead. Package time comes from Go's
`ok` line.

| Test process | Wall before | Wall after | Wall reduction | Package before | Package after | Package reduction |
|---|---:|---:|---:|---:|---:|---:|
| GOMAXPROCS=2 | 279.26 | 170.13 | 39.08% | 278.894 | 166.758 | 40.21% |
| Go default | 415.72 | 114.97 | 72.34% | 415.336 | 114.576 | 72.41% |

The default run exceeded the 40% wall-time target. The two-CPU run
missed by 0.92 percentage points. Both candidate runs finished below
600 seconds locally. These measurements cannot establish hosted CI
timing. The baseline also finished locally. No timeout was extended.

Use separate invocations under the shared heavy-test lock. Both builds
use `GOMAXPROCS=2`, `GOFLAGS=-buildvcs=false`, `GOWORK=off`,
`GOPROXY=off`, `GOTOOLCHAIN=go1.26.12` and `GOTMPDIR=$HOME/.cache/gotmp`.
Use `/usr/bin/time -f 'wall=%e user=%U sys=%S rss=%M exit=%x'` inside
the lock. Keep the ordinary build cache and disable test-result caching
with `-count=1`.

```sh
go test -race -p 2 -count=1 ./internal/barbell500
go test -race -p 2 -count=1 -exec 'env -u GOMAXPROCS' ./internal/barbell500
```

An earlier baseline invocation with the CPU default for both builder
and tests received SIGTERM before emitting a result. It contributed
no timing. Both reported default runs unset GOMAXPROCS only for the
test binary. No private input flags or build tags were enabled.


## Verification

The race run of `./internal/barbell500 ./test/archcheck` passed in
179.51 seconds wall time with two CPUs. Go reported 179.021 and 3.877
seconds respectively. Package vet, lint against the base (zero issues),
`go build ./...` and `govulncheck ./...` passed. Removing just the
scheduling additions restored all 29 changed test files byte for byte.

The required `-race -count=2` check remains unverified. The first run
ended with SIGTERM and no output. Verbose runs at two CPUs and default
CPUs received the same signal after 333 and 191 of 336 top-level passes
respectively. No race warning, failed assertion, skip or timeout appeared
in either log. Partial runs do not establish a two-pass result.
