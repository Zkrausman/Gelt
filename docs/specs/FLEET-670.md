---
ticket: FLEET-670
status: draft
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
- This spec records assumptions and offline evidence. Integration awaits
  FLEET-662 for operator dispatch and FLEET-665 for Layer 2 registration.
  The draft cannot build the command on the pre-662 base alone.

## Session provenance

The fixed start is January 2, 2025. Rebuilding the history preserves the
five-session phase. Use New York weekdays and the
[NYSE cash market calendar](https://ir.theice.com/press/news-details/2024/NYSE-Group-Announces-2025-2026-and-2027-Holiday-and-Early-Closings-Calendar/default.aspx)
with the [January 9 closure](https://ir.theice.com/press/news-details/2024/The-New-York-Stock-Exchange-Will-Close-Markets-on-January-9-to-Honor-the-Passing-of-Former-President-Jimmy-Carter-on-National-Day-of-Mourning/default.aspx).
Version NYSE-2025-2027-v1 ends December 31, 2027. Review new exceptional
closures before use. Refuse unsupported dates or missing time zone data.
Count a session at 16:00 Eastern or 13:00 on an early close. Timestamps
identify the session by its New York midnight in UTC, including DST.

The proposed `-op collect-etf-bars --out DIR [--env-file FILE]` accepts no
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
121 closes for 120 elapsed intervals. Rank strictly positive close ratios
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
close. Keep exact fractions in the journal. This is a new shadow replay,
not a replication of the FLEET-667 historical return series. Adjusted
history may be revised by the source.

No paid calls, routing, real or Paper orders, activation, timers, manifests
or reserve changes. The 0.000207247 BTC floor remains untouched.

## Evidence

Synthetic tests cover the calendar, 119/120/121 boundaries, pending
signals, ties, switches, cash, hold and entry constraints, lock refusal,
per-side fees and conservation. Loopback and injected transports verify
the query, output permissions, malformed responses, redirects, retries
and credential isolation. No provider request or credential file was used.

On base `5edeebd`, the internal package passed. The requested three-package
run failed at the missing FLEET-662 helpers and one unclassified package,
`gelt/internal/etfshadow`. In a disposable checkout with only the unmodified
`options.go` from FLEET-662 `8bb65fe` added to this draft, focused race
tests, package vet and new-findings lint passed. This does not verify the
operator, architecture gate or final merged source. Repeat the requested
three-package run and delivery gates after both dependencies land.
