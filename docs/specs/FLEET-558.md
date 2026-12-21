---
ticket: FLEET-558
title: Exact crypto lot accounting
scope: offline library
activation: false
---

# Exact crypto lot accounting

## Scope and files

- `internal/accounting/ledger.go` implements replay, matching, period summaries and book reconciliation.
- `internal/accounting/export.go` renders JSON and CSV.
- `internal/accounting/ledger_test.go` exercises the public API with synthetic fills.
- `docs/specs/FLEET-558.md` documents input conventions, limitations and verification.

The library has no command, persistence, broker or runtime integration. It provides informational accounting only. No filing or legal treatment is implied.

## Replay model

Call `Replay(asset, fills, mark, window)` separately for each asset, starting from zero inventory. Supply a complete, chronological history in one asset and a nonnegative closing USD mark. Each execution needs a unique ID, timestamp, positive quantity and USD unit price, and nonnegative USD fee. Asset keys are uppercase alphanumeric with an optional `/USD` suffix. Fills must match the requested key exactly. The caller is responsible for consistent asset identity and converting any external fee representation. Input order resolves equal timestamps. Invalid histories return an error and an empty report.

Use side `buy` without a method to create a lot. Acquisition fees increase basis. Set side `sell` and select a method per disposal.

- FIFO consumes open lots in acquisition order.
- HIFO ranks by remaining fee-inclusive basis per unit, retaining acquisition order on ties.
- Specific-ID takes an ordered list of lot IDs and exact quantities that sum to the sale. Missing, depleted, repeated within one sale or overdrawn selections fail. Later sales may select remaining units.

Each fragment consumes a proportional share of remaining basis and of the current sale fee. Reported proceeds are net of the sale fee. UTC daily and annual rows include dates and years with fills, signed losses, positive gains, net realized PnL and fees charged in that period. Fees already affect basis or proceeds and must not be deducted again.

A disposal strictly after the UTC acquisition instant plus one calendar year using Go's `AddDate` is tagged `long`. Earlier disposals and exact anniversaries are `short`. A positive duration enables the informational re-entry marker on loss fragments. It checks both sides of the sale within the inclusive window. An earlier purchase must be a different lot with units remaining after the entire sale. A later purchase in the supplied history also qualifies. Zero disables the marker. It does not allocate replacement quantities, alter basis or determine wash-sale treatment.

## Reconciliation and display

Replay independently accumulates signed fill quantities and net cash flows. Open lot quantities must sum to book position. The sum of match PnL plus marked open value less remaining basis must equal net cash flows plus marked position. `Report.Reconcile` also accepts external book quantity and total PnL at the same mark. All comparisons use exact `money.Decimal` values, including recurring fractions.

JSON uses `money.WireDecimal` strings at 18 decimal places. CSV uses the [Form 8949](https://www.irs.gov/pub/irs-pdf/f8949.pdf) column order (a) through (h) with one row per disposal fragment, UTC dates, net proceeds, basis, blank adjustment fields and gain or loss. These displays round independently to 18 places. Reconcile from exact in-memory values. The CSV provides structural columns only.

## Verification

```bash
GOTOOLCHAIN=go1.26.12 GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 go test -p 2 ./internal/accounting/...
```

Focused tests passed on synthetic histories covering all matching modes, stable ties, partial basis and sale fee allocation, repeated selections, open purchase overlap and timing boundaries, daily and annual totals, negative marked PnL, reconciliation mismatches and recurring decimals on both display paths. An independent temporary test compared 24 deterministic 24-fill portfolios under FIFO and HIFO against integer cash and position calculations, checking marked PnL, fees and period totals. No real account or tax records were used.
