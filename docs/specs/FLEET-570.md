---
ticket: FLEET-570
base: fba2aac7b7c6b2b856e16c2e0de664c481f7edaa
scope: offline pinned strategy dossier
activation: false
---

# Strategy dossier

`cmd/gelt-qualify/main.go` adds one read-only mode. The original four arguments
and tape on stdin still produce a single native qualification receipt.

```sh
gelt-qualify -dossier DIR MANIFEST_SHA256
gelt-qualify -dossier DIR MANIFEST_SHA256 markdown
```

The default JSON contains the checklist, exact fixed-scale fold net USD,
strategy/config identity, manifest digest and Markdown. The second form emits
that Markdown alone. Exit 0 means the supplied checks passed, 1 means FAIL or
MISSING_EVIDENCE, and 2 means usage or output error. FAIL takes precedence.
Missing inputs stop dependent checks. No result grants activation, capital,
account access or permission to trade.

## Assemble the directory

Supply an independently trusted lowercase SHA-256 of the exact bytes of
`manifest.json`. This illustrative template uses placeholders for real pins.

```json
{
  "Schema": "gelt.dossier.v1",
  "StrategyID": "btc.momentum",
  "ConfigSHA256": "<canonical compiler digest>",
  "Source": "<authorized local source identifier>",
  "Origin": "authorized_local",
  "AsOf": "2026-01-07T00:00:00Z",
  "Pins": {
    "packet.json": "<sha256>",
    "plan.json": "<sha256>",
    "tape.json": "<sha256>",
    "qualification.json": "<sha256>",
    "replay.json": "<sha256>",
    "stress-plan.json": "<sha256>",
    "stress.json": "<sha256>",
    "decay.json": "<sha256>"
  }
}
```

Each pin covers the entire named regular file including whitespace, up to
16 MiB. Duplicate JSON keys, symlinks and common synthetic source labels
are rejected. Use the unannotated native packet envelope, a plan without
metadata and native hourly BTC/USD rows. The caller must establish source
rights, provenance and the plan freeze independently before trusting a pin.
Hashes identify bytes. They cannot authenticate a producer or detect
invented data presented as genuine.

`pkg/backtest/dossier.go` recompiles the packet and reruns `Qualify` locally.

* Qualification and replay are two saved runs of the original command on
  identical packet, plan and tape. Both must match the recomputed full
  `QualificationReceipt` in Go field order after whitespace removal, including
  plan and dataset digests, source, fold windows and counts, controls, fills
  and decisions. This tests reproducibility. Identical files cannot prove
  that an independent party ran the second command.
* Stress uses the same command and tape with both adverse basis point rates
  strictly increased. All other plan fields must match. Each run must have
  a strategy fill and meet the original limits. This checks adverse execution
  costs only. An aggregate crisis report or synthetic replay cannot substitute.
* `pkg/backtest/dossier_decay.go` checks the pinned `gelt.monitor.verdict.v1`
  from `research.monitor`. Its single live-forward lifecycle row must match
  the strategy, compiler digest and UTC as-of day before strategy expiry.
  Backtest history ends on the final scored UTC day. Require at least 160
  backtest days and five subsequent forward days, consistent summary and
  detector readings, native thresholds, HEALTHY and no previous alert.
  Unavailable forward intervals require explicit null bounds. The dossier
  reports the monitor's reason, `INSUFFICIENT_SAMPLES` before 160 days
  or `ZERO_VARIANCE` for a constant series from day 160 onward. Monitor
  v1 carries no original daily series or plan/tape digest. The trusted manifest binds the report to
  this dossier. The reader checks internal consistency and cannot reproduce
  the monitor path or independently verify observations.

## Offline verification

```sh
export GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp" GOMAXPROCS=2
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
flock /tmp/zack-gelt-heavy-tests.lock go test -p 2 -count=1 ./cmd/gelt-qualify/... ./pkg/backtest/... ./test/archcheck/...
flock /tmp/zack-gelt-heavy-tests.lock go test -p 2 -v -count=1 -run '^TestDossierCLI$' ./cmd/gelt-qualify
```

`cmd/gelt-qualify/main_test.go` runs both command modes in a temporary
directory. `cmd/gelt-qualify/testdata/invented-monitor.json` came from
`research.monitor.evaluate` with 160 alternating ±1% days, five flat days
and constant 5 bps slippage. All data are invented for procedure tests.
The following Markdown excerpt demonstrates formatting only. No strategy
has been qualified by this test.

```text
- qualification · PASS · pinned receipt reproduced, all folds within limits
- replay · PASS · pinned receipt reproduced, all folds within limits
- stress · PASS · pinned receipt reproduced, all folds within limits
- decay · PASS · healthy monitor over 5 forward days, no recorded alert, forward confidence interval unavailable (INSUFFICIENT_SAMPLES)

Fold 1 · 2026-01-02T01:00:00Z to 2026-01-02T03:00:00Z · 2 bars · 0.10000000 USD net
```

`pkg/backtest/dossier_test.go` also exercises missing files, changed pins,
re-pinned identity, fold and detector contradictions, synthetic markers and
no-fill stress. The three requested packages passed. Architecture reported
35/47 reached, 12 existing islands and zero new islands.
