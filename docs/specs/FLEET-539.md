---
ticket: FLEET-539
scope: Tier 1 offline synthetic fault injection
base: 1fbcf842e1ab3c4c9b61e8fd6223a28bb39c8173
activation: false
---

# Synthetic fault injection

Run from the Linux checkout root with Go 1.26.12 and Python 3.

```sh
GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 \
  go test -p 2 -count=1 ./test/chaos_soak/...
```

The focused command took 3.73 seconds with a warm build cache and
244,460 KiB peak RSS reported by GNU time. Tests ran in 1.953 seconds.
Disk sync latency and compiler cache state affect those measurements.
Focused golangci-lint reported zero issues.

## Faults and evidence

- `test/chaos_soak/chaos_test.go` invokes the existing research.stress
  module with seed 7. It pairs the last five pre-crash days with the
  overnight event for BTC and ETH. The existing short-window manifests
  buy on day five. Both next opens halve exactly. The integrated replay
  must stop on DAILY_LOSS with one critical notification. Its private
  SQLite ledger retains two buys, ten equity points, ten market bars
  and both conserved books through day five. The lifecycle snapshot
  stays locked with ten receipts. A separate one-day healthy run checks
  read-only Cobalt JSON through an in-process recorder. The wire probe
  checks 50/3 displays as 16.67 and rejects the raw ratio. Redaction
  preserves digest times and suppresses a synthetic credential.
- The hourly stale tape retains the last observation time through six
  slots. Each sale proposal is blocked for stale equity with zero
  approved quantity. Fresh controls show that a sale breaching the
  0.000207247 BTC floor is blocked and one leaving exactly that floor
  is allowed. No proposal is submitted.
- `test/chaos_soak/restart_test.go` derives symmetric quotes from the
  generated spread tape. The full spread increases from 5 to 50 bps.
  Execsim charges half the spread on each side plus a 25 bps fee.
  A child test process commits the buy and exits without closing SQLite.
  The parent reopens the same file and retries the buy, then changes
  the high. Both the duplicate and conflict must preserve every exported
  byte. A sale at the wider spread completes the recovered ledger with
  exactly two fills. Both readbacks verify cash plus basis equals initial
  capital plus realized PnL.

These are bounded offline fixtures. Restart covers committed FleetStore
state only. The replay composition still requires a fresh directory.
No running service, account, provider, or paid API is involved.
