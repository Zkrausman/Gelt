---
ticket: FLEET-710
title: Forward watchlist for indicative option spreads
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
---

# Forward watchlist for indicative option spreads

## Operator contract

From the repository root, with an existing private capture directory,
its observation sidecar and a separate private output directory, run

```sh
go run ./cmd/gelt-shadow-fleet -op sync-options-watch \
  -dir "$SNAPSHOTS" -observed-at-file "$OBSERVED" -watch-out "$WATCH" \
  -root SPY -spot 101 -cash 250 -fee 0.65 -close-dte 2
```

Use clean absolute paths outside repositories. Inputs are owner-only,
single-link 0600 files. Keep the snapshot directory dedicated to the
SHA-256-named captures. Supply one `<digest>.json=<RFC3339Nano UTC>`
line per capture in the 16 KiB sidecar. Use the same entry parameters
and complete session history on every sync. The output is derived from
the history, never from previous watch contents. A new history starts
a different simulation.

- Accept SPY, QQQ or IBIT. Start with one observation and extend through
  consecutive pinned NYSE sessions. Keep the existing 256 capture,
  8 MiB per capture and 128 MiB total limits. Reject missing, repeated or
  off-calendar sessions, changed hashes and noncanonical snapshots.
- Select one funded 14–45 DTE debit vertical from the first capture.
  Reserve four leg fees within the smaller of simulated cash and $250.
  Reuse the exact money.Decimal book and original OCC pair. Missing legs
  never trigger a replacement, mark or inferred fill.
- Recompute the open position through the last supplied observation.
  Exit at natural prices at the first observed DTE at or below close_dte
  (2–44), then keep the closed book without re-entry. The existing
  replay-options-snapshots operation still needs two captures and
  liquidates at tape end if earlier.
- Validate each held leg's own latestQuote.t at or before capture and
  at most 15 minutes old. A trade timestamp cannot substitute for a
  quote. The synthetic updated_since regression models trade OR quote
  recency. A 19:45Z trade passes a 19:30Z filter even with an 18:55Z
  quote. Each stale or absent leg independently prevents publication,
  preserving the prior watch. No provider behavior was tested online.

## Publication and receipt

The pure helper reads the last book of each supplied receipt, drops
closed positions and rejects invalid, duplicate, expired or out-of-range
active legs. It supports up to 64 distinct compact symbols at 1–45 DTE.
One CLI history yields two sorted lines while active, zero after closure.
The empty list is one LF because the collector rejects zero-byte files
and skips blank lines. Pass the resulting path as the next separately
authorized `collect-options -watch-file` input.

Use a dedicated, owner-controlled 0700 output directory. Lock it during
sync, refuse unsafe destinations, write an exclusive 0600 temporary file,
sync and close it, recheck the directory and destination, rename within
the same root and sync the directory. The 16 KiB limit also applies to
existing output. A zero-byte placeholder is refused. Existing files must
contain the one-LF empty list or sorted unique LF-terminated OCC lines.
A failure after rename, including a stdout failure,
can leave the complete replacement in place. Rerunning is deterministic.

Stdout contains one JSON receipt with `active_watch_count`, marks,
`feed: "indicative"`, `status: "NOT_QUALIFIED"`, `tier3_locked: true`,
`route: "ROUTE_SHADOW_ONLY"` and `options_live_unlock_usd: "2500.00"`.
Indicative prices do not establish OPRA coverage or executable fills.
No credentials, network transport, account, order or activation path
is needed by the sync operation.

## Completion and verification

- `internal/options/watch_lifecycle.go` and `watch_lifecycle_test.go`
  implement forward replay and pure watch derivation.
- `cmd/gelt-shadow-fleet/options_replay.go` shares the offline routing,
  strict flag parser and session loader. `options_watch.go` and
  `options_watch_test.go` implement and verify sync and publication.
- `test/shadow_e2e/options_watch_e2e_test.go` drives the command test
  binary with synthetic in-memory collector responses. This spec is
  the seventh file. No main.go or barbell500.go change.

```sh
go test -race -p 2 ./internal/options/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
```

The lifecycle used ten sessions from 2026-12-03 through 2026-12-16.
At 15 DTE the CLI wrote two legs. The collector used those exact
symbols at 8 DTE, with −$7.40 unrealized. At 2 DTE the forced exit
left $290 cash, $40 realized, $2.60 fees and zero watched symbols.
Every mark conserved cash and equity. The five-second check times
capture through exit, excluding compilation of the test binary.

On Linux Go 1.26.12 the four-package race suite passed under the
shared lock. The isolated race-enabled lifecycle took 2.24 seconds
(3.73 seconds including compilation within the test). The five synthetic
trade/quote cases passed. Full Go build, vet and patch lint passed.
External account behavior, current quotes and real fills are unverified.
