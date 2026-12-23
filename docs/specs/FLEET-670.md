---
ticket: FLEET-670
status: offline-verification
tier: 1
tier3_locked: true
route: ROUTE_SHADOW_ONLY
min_hold_sessions: 1
---

# Macro-6 daily shadow book

## Scope and files

- `internal/etfshadow/calendar.go` and `book.go` validate completed exchange
  sessions and replay six hypothetical books. `book_test.go` uses generated
  prices only.
- `cmd/gelt-shadow-fleet/etf_collect.go` and `etf_collect_test.go` implement
  and exercise one read-only daily source using the FLEET-662 private
  snapshot and bounded HTTP helpers. No broker import or Rule L edit.
- `cmd/gelt-shadow-fleet/operator.go` dispatches the command. The shared
  retry helper in `options.go` labels failures as market data so ETF
  retries are accurately described. Only the log labels change there.
- `test/archcheck/graph_test.go` classifies the book at Layer 2.
  `docs/specs/FLEET-670.md` records the assumptions and offline checks.

## Session provenance

The fixed start is January 2, 2025. Rebuilding the history preserves the
five-session phase. Use New York weekdays and the
[NYSE cash market calendar](https://ir.theice.com/press/news-details/2024/NYSE-Group-Announces-2025-2026-and-2027-Holiday-and-Early-Closings-Calendar/default.aspx)
with the [January 9 closure](https://ir.theice.com/press/news-details/2024/The-New-York-Stock-Exchange-Will-Close-Markets-on-January-9-to-Honor-the-Passing-of-Former-President-Jimmy-Carter-on-National-Day-of-Mourning/default.aspx).
Version NYSE-2025-2027-v1 ends December 31, 2027. Review new exceptional
closures before use. Refuse unsupported dates or missing time zone data.
Count a session at 16:00 Eastern or 13:00 on an early close. Timestamps
identify the session by its New York midnight in UTC, including DST.

The command `-op collect-etf-bars --out DIR [--env-file FILE]` accepts no
URL, symbol, date or clock override. Request adjusted IEX 1Day bars from
the fixed Alpaca stock bars origin. The six histories fit in one page.
Reject continuations, unexpected symbols, gaps including shared omissions,
duplicates, invalid prices and out-of-order or unfinished sessions. Save
only open, close, session, provenance and shadow results. Require a private
dedicated 0700 directory outside Git, verified through tapeRoot. Publish
0600 JSON by digest after validation and return only digest and count.
The explicit file or process environment supplies both APCA values in
memory. Never include provider diagnostics or credentials in output.
Use a 40-second deadline, three 10-second attempts, jittered exponential
backoff and bounded Retry-After. Do not follow redirects.

## Hypothetical accounting

Require at least 120 complete rows per symbol. The first signal needs
121 closes for 120 elapsed intervals. Rank close ratios strictly above one
at index 120 and every five sessions thereafter. Resolve ties alphabetically.
Cash is the empty symbol. SPY is a gross buy-and-hold comparator from the
first eligible execution open. A last-day signal remains pending until its
next session is complete. Never use that session to select the winner.

Use independent $225 and $450 caps at 5, 10 and 15 bps per side. On a
change, sell after at least one session, retain surplus cash, never refill
losses and buy fractional shares with fees inside the cap. Require $100
entry notional and $25 incremental value per asset. With no same-symbol
resizing, new positions start at zero and the higher floor dominates.
Neither threshold traps an exit. Mark remaining holdings at the latest
close. Keep exact fractions in the journal. This shadow replay uses its own start date and does
not reproduce the FLEET-667 historical series. Adjusted
history may be revised by the source.

No paid calls, routing, real or Paper orders, activation, timers, manifests
or reserve changes. The 0.000207247 BTC floor remains untouched.

## Evidence

Synthetic tests cover the calendar, 119/120/121 boundaries, pending
signals, ties, switches, cash, hold and entry constraints, lock refusal,
per-side fees and conservation. Loopback and injected transports verify
the query, output permissions, malformed responses, redirects, retries
and credential isolation. All ETF requests use synthetic credentials and fixed test transports.

On the merged FLEET-665 and FLEET-662 base `5fca71c`, the focused run
`go test -p 2 -v ./internal/etfshadow/... ./cmd/gelt-shadow-fleet/... ./test/archcheck/...`
passed. Architecture reported zero unclassified packages, zero inversions,
nine existing islands and zero new islands. M1, M2, W and 17 each had
zero findings. The single existing L finding was unchanged. This evidence
does not establish provider entitlement, coverage or operational readiness.
