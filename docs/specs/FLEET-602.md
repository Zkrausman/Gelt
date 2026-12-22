---
ticket: FLEET-602
scope: synthetic offline tests
base: 385072ceadd75f28d2900688334bcaa8ced99460
activation: false
---

# Rule validation and causal replay

- `pkg/rules/adversarial_test.go` checks a valid control and 12 invalid
  signal trees per compiler. Cases cover malformed lists, absent and unknown
  operators, missing operands, duplicates and invalid numeric literals.
  The v4 and v5 round trips reorder JSON keys, recompile and compare SHA-256
  over the full replay steps. The compiled structs have private fields.
- `pkg/backtest/adversarial_test.go` checks five invalid prices in each
  OHLC field on the final bar. Admission must identify the field and row
  before any evaluation. Empty input fails. Short valid tapes remain idle
  until the twentieth bar. A signal one nanosecond ahead fails, and the
  first valid buy fills at the next open. Two independent daily replays
  must match the SHA-256 of their serialized paths and each other.
  A different terminal price must change the digest.
- This spec is the only other change. Fixtures are in memory with fixed
  times and no provider connections or credentials.

## Linux verification

Go 1.26.12 reported these package times for
`go test -p 2 -count=1 -v -run '^TestAdversarial' ./pkg/rules/... ./pkg/backtest/...`.
The 54 cases count each leaf once, excluding parent groups.

| Package | Top-level tests | Cases passed | Package time |
| --- | ---: | ---: | ---: |
| rules | 2 | 26 | 0.041s |
| backtest | 3 | 28 | 0.005s |

`go test -p 2 -count=1 ./pkg/rules/... ./pkg/backtest/... ./test/archcheck/...`
passed in 0.157s, 3.537s and 0.342s respectively. Architecture checks
reported 35/47 packages reached, 12 existing islands and zero new islands.

| Replay | SHA-256 |
| --- | --- |
| v4 | `3af3d497c637ecda4493e6dffa8266be8a095a91c41715959006eb392eb065e7` |
| v5 | `a1f3f7fb5a1472fbb4e7440bfa7ed62856f57ed855f18f112425f016cf8ce437` |
| Daily | `a83b362ec2984c922081007d502e74cde86820527c9568a023f4e01c08b2deea` |
