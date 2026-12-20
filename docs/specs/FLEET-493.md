---
type: Specification
title: BRK150 paper BTC inventory and settlement
ticket: FLEET-493
date: 2026-12-19
---

# Strategy-owned BTC

## Contract

Use a single dedicated, private, persistent directory per approved paper account across run renewals. Provision once with Journal.Init. Recovery calls Read and looks up the original client ID. A missing or invalid journal is a hold. The old one-shot journal and Stop remain separate and untouched.

The adapter supplies a unique decision slot, qualified LONG or CASH signal, positive current minimum in billionths of BTC, and a fresh account snapshot with a complete BTC open-order check. Reserve requires explicit authorization and serializes writers under the FLEET-466 paper lock. Only the original successful call can return a nonempty intent. The caller owns the final Stop, expiry, route, account, and freshness checks and the single POST. An empty intent means no order. Never send a receipt recovered by Read.

Require total and available to equal 207247 billionths plus managed inventory with zero open BTC orders. LONG from flat reserves a $10 buy. CASH reserves exactly managed quantity when at or above minimum. Report smaller positive amounts as residual on Read. Never top up dust.

## Evidence and recovery

Reconcile accepts normalized paper evidence even while stopped. The adapter must validate required fields, parse exact decimals with Parse, bind the actual order economics to the original slot, and supply independently identified executions. ActivityReconciled requires complete coverage and no unrelated BTC movement. Extra provider fields stay outside this interface. A cancellation acknowledgement alone cannot settle. Unknown delivery remains reserved. Inconsistent immutable IDs or totals latch conflict. A full terminal execution sum and reconciled position are required before applying a delta once.

The journal records observed BTC deductions separately from attributed fee IDs. Pending attribution permits the observed 25 bp buy pattern rounded to the nearest billionth. Other differences require independent fee evidence. Exact sell reductions leave cash fees unattributed. This does not establish cash settlement or a universal fee schedule.

## Completion and verification

- `internal/brk150/inventory/inventory_linux.go` implements quantity conversion, reservation, evidence matching, residual reporting and settlement.
- `internal/brk150/inventory/journal_linux.go` serializes changes and syncs a checksummed snapshot before atomic replacement and directory sync.
- `internal/brk150/inventory/inventory_linux_test.go` exercises restart, replay, partial and canceled IOC fills, late fees, owner isolation, competing writers and damaged storage.

Injected Go race tests passed for this package. The hosted quantities from Linear are fixtures only. Gross 0.000207901 credits 0.000207381, then the full exit leaves 0.000207247. The original hosted receipt remains separate. No transport, command, supervisor, service, or launch changes. Repository checks and one independent Sol review are recorded on the PR.

The single gpt-6.2-sol pass found that a crash before rename could strand a reserved order behind a stale staging file. Each write now uses a unique staging name. TestRestartAfterInterruptedSettlement leaves partial files beside a committed reservation, reopens the journal, replays settlement twice and verifies the exact CASH quantity. The focused race suite passed after this correction.
