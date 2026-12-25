---
ticket: FLEET-742
title: Synthetic fault and recovery checks for two shadow engines
base: 9debd29367a8ef7a1e708785531d3479994286af
scope: Linux tests only
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
holdout_accessed: false
---

## Coverage

`test/chaos_soak/barbell500_invvol_chaos_test.go` runs Batch 23 at all
three fee tiers. At 1x the combined account reaches exactly $425. At 3x
a second fixture falls from $600 to $510, exactly 15% below peak. Check
episode dates, next-open sales, reserve, fees and final cash independently.
Later breakouts must leave the halt intact. Replay from fresh inputs after
a rejected late row must reproduce the complete result.

The same suite builds the offline CLI and starts a new process per attempt.
Valid ETF and crypto suffixes publish independently but cannot replace
an active GLD/BTC receipt. Partial, corrupt and unlocked prior bytes block
publication. After restoring the checkpoint, a July 4 crypto extension with
unchanged ETF coverage must match a clean replay byte for byte.

`test/chaos_soak/options_rolling_chaos_test.go` checks five cycles per
root at cooldowns of one, two and four exchange sessions. A separate cash
ledger checks every position and aggregate mark, including fees, reserves,
basis and both P&L components. The fixtures remove each held leg in turn,
contest the $250 cap to fractional cents and force a one-cent natural exit
at two DTE before a rebound. All inputs are invented. No owner inventory,
production changes, provider access or trading authority are involved.

## Reproduction and timing

Run under the shared heavy-test lock with Go 1.26.12, two workers,
`GOFLAGS=-buildvcs=false` and `GOTMPDIR=$HOME/.cache/gotmp`.

```bash
go test -race -p 2 ./test/chaos_soak -run '742$' -count=1
go test -race -p 2 ./test/chaos_soak/... ./test/archcheck/...
python3 -B scripts/diff_guard.py origin/master HEAD
```

The original full race command passed in 65.036 s wall time before edits.
With the new tests it passed in 62.941 s (61.898 s for chaos, architecture
cached). The six new tests alone passed in 3.737 s of uncached package
time and 5.290 s wall time with verbose output. The full cached repeat
took 0.295 s. Fresh full-suite execution exceeds the five-second target.
