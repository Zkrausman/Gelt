---
ticket: FLEET-901
issue: 808
base: ab46ae92c6b7342bae634cea035660ab3b756f89
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# Multi-day dry-paper soak

Run `gelt-barbell-paper -soak-dry-paper --dry-run=true`. The command also
accepts `--soak-dry-paper` in first position. It requires the literal second
argument and rejects extra arguments. It takes no files, credentials,
transport, clock or account input. It never submits, cancels, simulates
fills or sleeps. The fixtures use fixed UTC instants and the offline NYSE
calendar. No market history is read.

Success writes one `gelt.synthetic.dry_paper_soak.v1` JSON line with
`dry_run: true`, `submitted_orders: 0`, `tier3_locked: true`, the two floors
and seven session results. An argument or invariant failure exits nonzero
without a report. A planned action is diagnostic only. It confers no
authority to trade, lift a stop or access Paper.

## Expected synthetic evidence

The same account starts every decision with $175 cash, one GLD at $125
and 0.002207247 BTC including the owner's 0.000207247 BTC. Only 0.002 BTC
counts toward strategy equity. The active forward targets $225 per sleeve.
At $100,000 per BTC, a liquid plan buys 0.8 GLD and 0.00025 BTC, leaving
exactly $50 after both limit commitments. No sale funds a buy. An emergency
BTC sale must leave exactly the protected units. No plan changes balances.

| July 2025 UTC | GLD plan | BTC plan | Unspent USD | Breaker |
| --- | --- | --- | ---: | --- |
| 07 14:00 | Limit buy | Limit buy | 50.00 | Clear |
| 08 14:00 | Refused | Refused | 175.00 | Clear |
| 09 14:00 | Spread veto | Limit buy | 150.00 | Clear |
| 09 21:00 | NYSE closed | Limit buy | 150.00 | Clear |
| 10 21:00 | NYSE closed | Priority sell | 175.00 | Latched |
| 11 05:00 | NYSE closed | Priority sell | 175.00 | Latched |
| 11 14:00 | Priority sell | Priority sell | 175.00 | Latched |

The routine quotes are exactly one second old. One extra nanosecond on
BTC refuses the whole routine book. A $120/$125 GLD spread exceeds the
20 bps collar and defers only GLD. The [pre-submit audit](FLEET-894.md)
checks the proposed targets before spread deferral, omitting closed GLD.
Its batch verdict is separate from the individual planner actions.

When BTC falls to $62,500, strategy equity reaches $425.00. Both the
breach and overnight rebound have a $1,000 BTC spread. The priority
sale must survive that spread. With the latch removed, the identical
rebound book vetoes a routine BTC buy. At the next open, the unlatched
control resumes buying on a tight book. The audit
independently marks custody with no proposed orders and must identify both
priority exits. The planner and audit receive the previous latch at each
step. Equity rebounds to $500 overnight with the forward still active.
Neither the rebound nor the next open supplies any settlement evidence.
The latch lasts for this in-memory run only.

## Files and verification

- `internal/barbellpaper/dry_paper_soak.go` runs the planner, strict quote
  checks and pre-submit audit. `internal/barbellpaper/dry_paper_soak_test.go`
  checks chronology, an unlatched rebound control, a one-unit oversale at
  nine decimal places and a reserve shortfall below display precision.
- `cmd/gelt-barbell-paper/main.go` dispatches to
  `cmd/gelt-barbell-paper/dry_paper_soak_cmd.go` before snapshot handling.
  `cmd/gelt-barbell-paper/dry_paper_soak_cmd_test.go` checks argument
  isolation and repeatable output with transport and clock traps.
- `docs/specs/FLEET-901.md` defines this contract.

Verify the committed source with `go test -race -p 2 ./internal/barbellpaper ./cmd/gelt-barbell-paper ./test/archcheck`
and `python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
The table gives expected results. Record execution receipts separately.
