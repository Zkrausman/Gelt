---
ticket: FLEET-626
title: Pillar 2 qualification and lifecycle metamorphic oracle
base: ca93245651450b96f57d4b50bc29b27c16a5bb68
scope: offline synthetic tests
---

## Scope and files

- `testdata/pillar2_oracle_vectors.json` preserves the supplied bytes. Both target packages are unchanged between the vector base `06b2ad7` and the ticket base.
- `pkg/backtest/pillar2_oracle_test.go` checks 15 provenance cases and 11 decay cases. It distinguishes changes after pinning from recomputed pins, checks ordered dossier failures and exercises inclusive ZERO_VARIANCE bounds and adjacent rejected z values.
- `internal/lifecycle/pillar2_oracle_test.go` checks restart and reset behavior, drawdown precedence and cooldowns 0–3. Seven allocation cases each exercise six insertion orders. Weights round down to 1e-8 and cash retains the remainder so the total is exactly one.
- `docs/specs/pillar2-oracle-tests.md` records the offline checks. Synthetic results grant no qualification or activation.

## Verification

From the checkout root on Linux with cached Go 1.26.12, under the shared heavy-test lock:

```sh
export GOTOOLCHAIN=go1.26.12 GOFLAGS=-buildvcs=false GOMAXPROCS=2 GOTMPDIR=$HOME/.cache/gotmp GOPROXY=off
sha256sum testdata/pillar2_oracle_vectors.json
wc -l pkg/backtest/pillar2_oracle_test.go internal/lifecycle/pillar2_oracle_test.go
GOPROXY=off go test -buildvcs=false -p 2 -count=1 -timeout=2s -run '^TestPillar2' ./pkg/backtest ./internal/lifecycle
go test -p 2 -race -count=1 ./pkg/backtest/... ./internal/lifecycle/...
go test -count=1 ./test/archcheck/...
go test -v -count=1 ./test/archcheck/...
```

SHA-256 matched `326f0b999a6fb2ca1c503b15fad418e05a7a2caf82036b636ec96e94e02e23aa`.
After gofmt the files total 138 + 112 = 250 lines.

The focused run passed in 0.045 s for backtest and 0.462 s for lifecycle,
**0.507 s combined** excluding build (3.698 s wall time including build).
Race checks passed in 26.061 s and 4.735 s respectively.
Architecture checks passed in 0.299 s. Verbose output confirmed M1=0, W=0,
17=0 and zero new islands (12 existing, 35 of 47 packages reached).
