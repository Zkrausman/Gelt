---
ticket: FLEET-736
title: Preserve both histories when replacing a forward barbell receipt
pillar: B
base: f4628be1349235991af9fe37a3242fa06431159d
scope: offline synthetic forward replay
schema: gelt.barbell.forward.v1
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Failure and scope

On the base revision, a 90-day crypto replay with 90 ETF sessions produced
an active receipt. Replaying the same crypto bytes with the last 60 ETF
sessions succeeded and replaced the receipt. Both runs had 90 crypto bars
and the same exclusive end. The shorter ETF tape still met the activation
threshold.

The fix applies to both output files of `simulate-barbell-forward`.
It leaves the simulation rules, sizing, breaker, file permissions, locking,
staging and atomic rename unchanged. All evidence uses synthetic inputs.
This ticket grants no launch, collection, trading or spending authority.

## Receipt contract

| Field | Meaning |
| --- | --- |
| `as_of` | Exclusive UTC end of the last complete crypto day |
| `bars_processed` | Count of consecutive crypto days |
| `crypto_first_date` | UTC opening date of the first crypto bucket |
| `etf_bars_processed` | Count of complete ETF sessions through the crypto cutoff |
| `etf_first_date` | Trading date of the first observed ETF session at UTC midnight |

Both starts use canonical RFC3339 midnight with a literal `Z`. The ETF
count includes earlier closes available to the strategy before the first
crypto day. A newer ETF snapshot may contain later closes. Those rows
enter the count only when the crypto cutoff passes them. An exchange
closure leaves the ETF count unchanged.

The reader reconstructs the crypto start from the exclusive end and day
count. It reconstructs the ETF start from the pinned exchange calendar and
the observed session count. It rejects impossible counts, dates, offsets
and inconsistent warmup states. A legacy v1 receipt missing the new
anchors stays untouched and the digest omits it. There is no implicit
migration. A separate private output directory can hold an independent
replay from the original complete tapes.

A replacement may increase either count or extend either history earlier.
It must preserve both starts or move them earlier, preserve or advance the
cutoff, retain every recorded breaker trip and keep an active book out of
warmup. At the same cutoff both raw tape hashes must match, including for
a change of serialization. A later cutoff permits different hashes.
The anchors establish coverage and do not prove byte equality of all
historical rows across different cutoffs.

## Changed files and evidence

- `internal/barbell500/forward.go` exposes both starts and the completed
  ETF count. `internal/barbell500/forward_test.go` checks short histories,
  seasonal UTC offsets, the cutoff, closures and halted books.
- `cmd/gelt-shadow-fleet/barbell500_forward.go` emits and validates the
  anchors and checks the prior at both publication checks.
  `cmd/gelt-shadow-fleet/barbell500_forward_test.go` exercises fixed and
  inverse-volatility replacements, malformed prior bytes, rolling windows,
  the warmup boundary and an ordinary day 90 to day 91 extension.
- `test/shadow_e2e/barbell_forward_e2e_test.go` runs the compiled operator.
  Each rejected candidate first succeeds in an independent directory.
  The second invocation must exit nonzero, emit no receipt, preserve the
  previous bytes and leave no staging file.
- `testdata/wire_contracts.json` adds the three fields to the existing
  inverse-volatility vector. Its 91 crypto days start on April 3, 2025.
  Its 124 ETF sessions start on January 2, 2025. Equity remains $535.61.
  `test/shadow_e2e/wire_replay_test.go` pins the resulting corpus SHA-256
  `bc5a19de21ae04f2529de3335a0444c15d7078fd9fe8ce11c7ade2a555de290f`.

The 90-session case checks activation. The separate 125-session case
holds GLD and BTC because the existing ETF signal needs 121 prior closes.
Both refuse the valid 60-session suffix. The July 4 holiday pair uses
identical day 91 crypto bytes. Keeping all 90 ETF sessions succeeds and
shortening to 60 fails. Changing just crypto volume or just one ETF open
at the original cutoff also fails.

## Offline verification

Run from the checkout root with Go 1.26.12 and the shared lock.

```bash
export GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp" GOMAXPROCS=2 GOPROXY=off
flock /tmp/zack-gelt-heavy-tests.lock bash -ec '
  go test -race -p 2 ./internal/barbell500/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
  go build ./...
'
```

The focused race suites and build passed locally. The draft PR records
the exact candidate, independent review and remaining gate results.
