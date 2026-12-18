---
type: Specification
title: FLEET-467 offline BTC daily and liability fixtures
status: offline-candidate
execution_enabled: false
---

# Synthetic readiness evidence

This command is isolated from the attended observer and all production
adapters. No credentials, endpoint, supplied files, network, account or
clock inputs are accepted. Run from the checkout root with cached modules.

```sh
GOPROXY=off go run ./cmd/gelt-brk-fixture above
GOPROXY=off go test -race -count=1 ./cmd/gelt-brk-fixture
```

## Daily inputs

In `cmd/gelt-brk-fixture`, `main.go` supplies deterministic synthetic pages,
`daily.go` qualifies the injected typed evidence and `daily_test.go` tests
rejection and restart. The input contract follows local replay 97da397b
and [FLEET-480](FLEET-480.md). The synthetic venue label is Kraken native
spot, BTC/USD, 1Day. No real location or feed binding was found. Only
literal synthetic location and feed labels qualify. There is no operational
mode or proof of source authenticity, entitlement, first availability,
finality, timing policy or native historical data.

Two separate requests cover the 150 consecutive prior UTC midnight ends
and the designated midnight. Bars require positive exact decimal closes,
explicit finality, revision, matching identity and in-order page and session
evidence. The requested range excludes older history. Extra rows, conflicting
revisions and intraday replacements invalidate the window. Each page binds
the previous page digest and continuation. Observation is the synthetic page
receipt. Validation determines known-at time. The entire seed must be
validated by freeze, before the signal arrives. Collection rejects reversed
or discontinuous clocks, explicit suspension, different boot epochs and
over one second of wall versus boot divergence. The inherited synthetic
decision window is [close + 30s, close + 120s). No operational daily timing
contract is inferred. SQLite freezes the first evidence, including failures,
and binds the verdict to the stored body. Reopening never requalifies
a rejection, even when JSON normalizes an invalid timezone to UTC. The digest checks integrity within
an intact trusted fixture, not wholesale database replacement.

The synthetic cases `below`, `tie` and `above` compare 99.99, 100 and 100.01
against a maximum prior close of 100 despite highs of 200. Only the last
is LONG. `unfinished` yields NO_DECISION. `eth-outage` retains the BTC
comparison with missing ETH observation and confers no authority.
Local checks cover source, missing sessions, older 999, decimal precision,
pagination, late evidence, clock faults and correction after reopen.
Exact verification accompanies the candidate. No FLEET-467 launch,
order authority or change to any spending gate is implied.
