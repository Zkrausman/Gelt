---
ticket: FLEET-567
scope: offline lifecycle digest
activation: false
---

# Daily and weekly executive digest

`cmd/gelt-lifecycle/main.go` adds a read-only branch before policy evaluation.
`internal/lifecycle/digest.go` summarizes only explicit export files. Use a
fixed RFC3339 clock and trusted, immutable local copies (64 MiB per file).
No default paths, database connections, router, model or state directory
are involved. The existing evaluation mode still requires its policy and state.

```sh
go run ./cmd/gelt-lifecycle -digest -period daily -as-of 2025-01-02T00:00:00Z \
  -fleet fixtures/fleet.export.json -lifecycle fixtures/snapshot.json \
  -store fixtures/store.jsonl -research fixtures/funnel.json
```

The default is one JSON object including a Markdown string. Use
`-format markdown` for that string alone. The window excludes its start
and includes the as-of instant, spanning 24 hours or 7 days for `weekly`.
Each source is independent. Omitted or missing files have status
`unavailable` without counts. Invalid summary fields fail the command.
Only aggregate counts and fixed labels are displayed.

- Fleet replay or forward v1 reports exported gap and halt counts and
  strategies whose latest bar falls within the window.
- Lifecycle snapshot v1 reports stage counts and window activity **among
  the latest 20 receipts only**. Snapshot totals are not period changes.
- FleetStore.ExportJSONL supplies window counts of fill, alert and receipt
  rows. An empty export has zero rows. The redacted alert count uses
  notify.Redact. Even unflagged messages and identifiers are omitted.
- Research funnel v1 supplies undated stage and duplicate counts.

## Synthetic verification

`cmd/gelt-lifecycle/main_test.go` and `internal/lifecycle/digest_test.go`
exercise both periods, missing inputs, time boundaries, redaction,
malformed exports and repeatability. Run from the repository root:

```sh
go test -p 2 -count=1 ./cmd/gelt-lifecycle/... ./internal/lifecycle/... ./test/archcheck/...
```

The compiled command produced identical bytes on repeat runs of each
period with sockets blocked. Markdown matched the JSON field. With one
synthetic alert flagged at the as-of instant and the other files absent,
the daily JSON contained this store section:

```json
{"status":"available","counts":{"alerts":1,"fills":0,"lifecycle_receipts":0,"redacted_alerts":1}}
```

The other three sections each returned `{"status":"unavailable"}`.
These fixture counts establish formatting and filtering only.
