---
ticket: FLEET-548
scope: offline SQLite ledger
schema_version: 1
activation: false
---

# Exact fleet ledger

- `pkg/store/migrations.go` opens a dedicated SQLite file, installs the
  eight v1 tables in a transaction and exposes `VerifyIntegrity`. The
  migration history determines the version. A newer SQLite user version
  also blocks opening. Reopen requires the original v1 table DDL to prevent
  accidental numeric affinity changes. Use a new file, separate from the legacy trade store.
  Each handle serializes access with one connection. WAL allows independent
  reader snapshots during writes. Connections use a 5000 ms busy timeout,
  foreign keys and NORMAL synchronous mode.
- `pkg/store/fleet_store.go` adds strategy registration, atomic bar steps,
  current book reads, lifecycle receipts and alerts. Register one symbol per
  strategy. Supply the post-step book and optionally initial capital. The
  store checks cash + basis = initial + realized P&L before committing
  when initial capital is supplied. It validates fill direction, positive
  quantity and price, and nonnegative fees and slippage. The caller computes
  trading results and dust. The store does not simulate fills or infer initial
  capital. All amounts cross the SQLite boundary as canonical decimal TEXT.
- `pkg/store/fleet_jsonl.go` streams a v1 snapshot as one object per line.
  Each has a `table` field and every named column. Amounts are strings,
  sequence is an integer, nullable fields can be null, JSON payloads are
  strings, and timestamps are UTC RFC3339Nano. Export orders by table then
  primary key and excludes local migration metadata. Import into a fresh
  ledger in export order. One transaction covers the entire stream.
  Identical rows are skipped and conflicting keys abort. Import validates
  row fields, without reconstructing historical accounting from snapshots.
  Terminating big.Rat strings such as `"1/8"` become `"0.125"` exactly.
  Recurring ratios such as `"50/3"` and values outside money.Decimal bounds
  abort the import. No display rounding occurs. Raw shadowfleet events
  contain bars, fills and a state hash but lack strategy identity, fill IDs
  and full book state. They require upstream replay and mapping into this
  row format. This change does not migrate those journals.
- `pkg/store/fleet_store_test.go` exercises temporary files only. Tests cover
  migration, reconnect settings, future schema rejection, shared bars,
  independent strategies, duplicate and conflicting records, transactional
  rollback, restart precision, concurrent WAL snapshots and JSONL round trips.
  Older replays compare persisted bars, points and fill sets. Only the latest
  book is stored, so historical book-only fields cannot be compared.

## Evidence

Go 1.26.12 with GOMAXPROCS=2 and GOFLAGS=-p=2 passed
`go test -p 2 ./pkg/store/...`, including the unchanged public API suite,
and `golangci-lint run ./pkg/store/...`. No production database, service,
broker or network feed was exercised.
