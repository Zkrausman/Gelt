---
title: "FLEET-704 — Offline barbell bench and Batch 17 parity"
status: implemented
scope: Train+Val and synthetic replay
---

## Operator contract

Run the compiled shadow-fleet operator with absolute private paths.

```sh
gelt-shadow-fleet -op replay-barbell500-bench \
  -etf-tape "$PRIVATE/etf.json" -crypto-tape "$PRIVATE/crypto.json" \
  -out "$PRIVATE/bench.json" -enforce-breaker
```

Omit `-enforce-breaker` for Audit. The operator accepts no strategy,
manifest, lag, stress, account or credential overrides. It uses the existing
barbell tape format, private 0700 directories and 0600 JSON inputs. Inputs
must be aligned synthetic tapes or a macro tape paired with Coinbase or
Alpaca. The fixed ETF calendar includes warm-up sessions. The crypto tape
covers the 921 days from 2023-03-05 through 2025-09-10 inclusive.

The bench calls `ReplayWithLowVol` for the daily ETF selector and capped
crypto entries at zero lag. It publishes a new private report atomically
without replacement. Stdout carries the SHA-256 of the report bytes. The
report includes the candidate, manifest digest, enforcement flag, source,
`NOT_QUALIFIED`, `ROUTE_SHADOW_ONLY` and `tier3_locked: true`. The manifest
identifies the strategy. It does not attest to caller-supplied tape
provenance. Only the pinned parity test authenticates the reference inputs.

## Files and isolation

- `cmd/gelt-shadow-fleet/main.go` dispatches the dedicated operation before
  legacy parsing. Mixed operations are refused.
- `cmd/gelt-shadow-fleet/barbell500_bench.go` embeds and checks the bench
  manifest and reuses private tape decoding and publication.
- `cmd/gelt-shadow-fleet/barbell500_bench_test.go` verifies the manifest,
  argument isolation, no replacement, Audit and legacy bytes and receipts.
- `cmd/gelt-shadow-fleet/manifests/candidates/qualification/barbell500-volcap-lowvol.json`
  freezes the bench under the non-recursive loader's excluded subdirectory.
  SHA-256 `0e1af1ad0391172aca2b0b14c32a26afb8a0bde81dd4b69a5d53b1b338cb403f`.
- `internal/barbell500/batch17_oracle_test.go` checks the frozen report and
  exact equity/return identities on every host.
- `internal/barbell500/batch17_parity_test.go` is a private integration test
  comparing the compiled engine to the six matching scenarios.
- `test/shadow_e2e/barbell_volcap_lowvol_e2e_test.go` builds and invokes the
  real command against invented daily tapes.
- `docs/specs/FLEET-704.md` records the contract and verification.

The original replay implementation, operator parser and qualification
manifest are unchanged. The latter remains
`f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069`.
No new dependency, Forward registration, external data call, Holdout
access, order or activation is involved.

## Reproducible evidence

The test always checks the report SHA-256
`64de1d7730dcfcbe3a469747483b36629915a6e4eec7f821581e61cf77b854b6`
and six scenario identities. On an approved host, enable the private
integration test with the `batch17_trainval` build tag. The tagged test
requires all three caches and fails on missing or invalid inputs.

```sh
go test -tags=batch17_trainval -count=1 -p 2 -v ./internal/barbell500 -run '^TestBatch17Parity$'
```

The existing Batch 11 loader used by Batch 17 authenticates the macro
prefix and both pre20250911 crypto prefixes. Python passes open and close
pairs through a pipe. Go compares exact rationals against frozen Python
Fraction values before any rounding. Both venues at 1×, 2× and 3× gave
0.000000 drift on equity, net return, maximum drawdown and both fees.
Round trips and hard/peak episodes matched. One-session lag and rolling
30/60-day drawdowns are outside this engine's output contract. A separate
compiled CLI run on the same approved inputs verified both receipts and
all six equity, drawdown, fee and trade-count comparisons.

The synthetic CLI test times each process from launch through durable
output and receipt verification, excluding binary compilation and fixture
setup. Local equality and control runs took 99 ms and 147 ms respectively
against a strict five-second limit. At 1× the Friday marks are $200 and
$175 plus $50 reserve, exactly $425 and 15% below peak. BTC flattens on
Saturday and GLD on Monday. Recovery cannot rearm the breaker. Raising
the BTC open by 0.000000000000000001 keeps 1× active for a later ETH entry
while the costlier tiers halt. Dust is zero.

Linux verification passed with Go 1.26.12, GOMAXPROCS=2 and -p 2.
The focused race command covered internal/barbell500, cmd/gelt-shadow-fleet,
test/shadow_e2e and test/archcheck. Full standard and race suites also
passed with private parity enabled under the shared lock. A local -exec
wrapper aligned TMPDIR with GOTMPDIR only for ai, aistage1 and shadow
subprocess fixtures. Vet, build, new-finding lint, text-mode govulncheck
and diff checks passed.


The first hosted diff guard rejected a runtime test skip. The correction
separates the always-on oracle test from the explicitly built private
integration test. No guard, replay assertion or input pin was relaxed.
