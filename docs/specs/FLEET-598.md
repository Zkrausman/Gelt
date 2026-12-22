---
ticket: FLEET-598
title: Offline lifecycle oscillation and SQLite rollback
scope: Tier 1 synthetic tests
activation: false
status: draft
---

# Lifecycle fault checks

`test/chaos_soak/lifecycle_oscillation_test.go` uses Linux temporary
directories, fixed replay dates and synthetic inputs. This spec records
the results. No production code or checker changed.

- `TestLifecycleOscillation` drives `lifecycle.Run` through two demotions
  and recoveries. An intervening breach resets the two-clean-bar cooldown.
  Replaying the same clean bar cannot accelerate promotion. Immediately
  before an eligible promotion, a truncated binding, truncated journal or
  unlocked policy must yield no receipts and preserve the checkpoint,
  journal, snapshot and audit bytes. Each snapshot retains
  `tier3_locked: true`. The test restores the damaged fixture explicitly.
- `TestLifecycleManifest` checks a valid two-strategy `wiring.Replay` and
  its locked snapshot. With a truncated BTC manifest, a fresh replay
  must fail before publishing a lifecycle directory or console. Replay
  requires a fresh output directory on every call.
- `TestLifecycleContendedBooks` asks the governor to sell from each
  synthetic BTC book at one billionth above the 0.000207247 BTC floor.
  It rejects a two-billionth sale and permits one billionth. A duplicate
  fill forces a transaction rollback with a byte-identical SQLite export.
  Two strategy writers share one store while a second client holds an
  export transaction open. The reader sees the original snapshot. After
  retries, both books retain the exact floor and conserve cash plus basis.

The floor is checked at the governor and persisted book boundaries.
Lifecycle snapshots expose the Tier 3 lock. These checks make no claim
about an account, an automatic repair or a combined cross-store transaction.

## Measurements

On base `b32db1d`, GNU time measured **2.93 s wall** and **248,004 KiB
peak RSS** (253,956,096 bytes) for the full command below. Go reported
2.298 s for the package. This includes the Go driver with a warm build
cache and disables test-result caching. The timer started after acquiring
`/tmp/zack-gelt-heavy-tests.lock`.

```sh
GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp" GOMAXPROCS=2 GOTOOLCHAIN=go1.26.12 \
  /usr/bin/time -f 'wall=%e rss=%M' go test -p 2 -count=1 ./test/chaos_soak/...
```

The three new tests also passed with `-race -run '^TestLifecycle'`.
`go test -p 2 -count=1 -v ./test/archcheck/...` reported 12 existing
islands, zero new islands and zero findings for W, M1 and 17.
