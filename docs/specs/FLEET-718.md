---
title: "FLEET-718 — Opt-in low-volatility ETF forward companion"
status: implemented
pillar: B
risk: high
scope: offline synthetic verification
tier3_locked: true
activation: false
---

## Operator contract

```sh
gelt-shadow-fleet -op simulate-etf-shadow -tape /private/input/tape.json -out /private/results -lowvol
```

The default and `-lowvol=false` publish only `etf.forward.json` and its
original one-digest receipt. They leave an existing companion alone.
With `-lowvol`, the same input produces that identical primary ledger plus
`etf.lowvol.forward.json`. The receipt gains `lowvol_sha256` alongside
`sha256`. The companion uses `gelt.etf.lowvol.forward.v1`, strategy
`macro6_lowvol_60`, status `NOT_QUALIFIED`, `tier3_locked: true` and
`ROUTE_SHADOW_ONLY`. Each ledger binds the original tape bytes, calendar
and UTC as-of time to six exact books. No service or collection change is
required or included. These independent simulations have no claim on
capital or the owner's BTC reserve.

## Accounting and schedule

`internal/etfshadow/lowvol.go` reuses the validated exchange sessions,
decision dates, fee grid and SPY marks from Simulate. Each book starts
with its own $225 or $450 cash balance. Every fifth session starting at
index 120, rank GLD, QQQ, SMH, TLT and XLE by positive 120-session gain
squared divided by the population variance of 20 daily simple returns.
The signal includes that day's close. The corresponding barbell decision
index is one higher. Zero variance and nonpositive gain are ineligible,
exact ties favor the first symbol alphabetically and no winner means cash.

A last-session signal remains pending. The next session's open uses the
existing fill logic, including the $100 floor, $25 deadband and fees of
5, 10 or 15 bps per side. Retained positions are untouched. Sales precede
entries and are exempt from entry limits. Each fill checks exact cash
conservation and fees. The last completed close marks remaining shares.

## Publication and tests

`cmd/gelt-shadow-fleet/operator.go` restricts the flag to this operation.
`etf_simulate.go` in that directory stages and syncs owned 0600 files
under one private directory lock. It rechecks destinations and staged
bytes before publishing each file by atomic rename, companion first.
A crash between renames can leave two generations. Readers comparing
the pair must match `tape_sha256`. Repeating the command repairs a split
generation and avoids replacing identical files.

`internal/etfshadow/lowvol_test.go` checks exact reference fractions,
barbell replay parity, pending decisions, rotation, fees and liquidation.
The paired replay test uses shared synthetic bars and unchanged sale
prices between the daily and five-session exits. It compares each $225
book after subtracting the inactive $225 crypto sleeve and $50 reserve.
This isolates selection and fee arithmetic across different cadences.

`cmd/gelt-shadow-fleet/operator_test.go` checks flag isolation and
`etf_simulate_test.go` covers private paths, atomic replacement and
cancellation. `test/shadow_e2e/etf_lowvol_forward_e2e_test.go` checks
both modes of the compiled CLI under one five-second execution deadline.

## Verification

On the synthetic 127-session tape, the unchanged parent binary and the
new binary emitted identical default receipts and identical primary bytes.
The opt-in primary also matched byte for byte. The pinned primary SHA-256
is `fd62ff07b4ebe0cdca057b800b00b07b075ee771cda8d4cda9e10c0b92e7539d`.
No operational state, market data, broker or sealed evaluation was used.

Linux verification used Go 1.26.12 under the shared heavy-test lock.
The compiled CLI test passed in 0.98 s including build. Both shared
winner scenarios matched the barbell engine exactly at all three fee
tiers (0.000000 drift). The targeted race command below, full standard
and race suites, build, vet, patch lint and text-mode govulncheck passed.

```sh
go test -race -p 2 ./internal/etfshadow/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
```
