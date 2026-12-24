---
ticket: FLEET-719
title: Shared-cap indicative options portfolio replay
status: implemented
pillar: C
risk: high
tier3_locked: true
route: ROUTE_SHADOW_ONLY
options_live_unlock_usd: "2500.00"
evidence: synthetic
base: c8462007843fcb046c32641ad2f309fd9d4cab58
---

## Offline operator

Run the compiled shadow fleet operator with synthetic private captures.

```bash
/usr/bin/env -i "$bin" -op replay-options-portfolio \
  -dir "$private/series" -observed-at-file "$private/observed.txt" \
  -roots SPY,QQQ,IBIT -spots QQQ=201,IBIT=51,SPY=101 \
  -cash 5000.00 -fee 0.65 -close-dte 2
```

Supply one to three distinct uppercase roots and exactly one positive
`ROOT=price` per root, in any order. Use comma separators without spaces.
Use plain decimals for prices, positive cash and nonnegative per-leg fees.
The closing threshold is an integer from 2 through 44. Use one operation
per invocation. Collection, watch-file output and watch filters are separate.

The private reader accepts 2–256 canonical SHA-256-named JSON captures
under a 0700 absolute directory outside Git. Files must be private 0600
regular files, at most 8 MiB each and 128 MiB combined. For daytime data,
supply the private observation file with one `<digest>.json=<UTC instant>`
line per capture as in FLEET-703. Omitting it fixes observations at midnight
UTC. Neither quote times nor file metadata establish observation time.
Quotes can be at most 15 minutes old and never in the future.

The CLI orders captures by UTC date. The Go API requires ordered input.
Both require one observation per consecutive pinned NYSE session, including
across weekends and holidays with at most four calendar days between
observations. No fills are inferred during a gap.

## Allocation and accounting

On the first observation only, consider IBIT, QQQ and SPY in lexical order,
restricted to the requested set. For each, select the first affordable
adjacent vertical using the single-root entry rules, 14–45 DTE and above
the closing threshold. Debit is 100 times long ask less short bid. Reserve
the debit and four leg fees before considering the next root. The shared
limit is the lesser of starting cash and $250. A root without an affordable
eligible pair appears in `skipped_roots`. If no pair qualifies the operation
fails. No later entries, substitutions or recycling of proceeds occur.

Each funded book starts with its own allocation. Two fees are charged on
entry. Its remaining cash covers the two closing fees even at zero net
credit. Every observation authenticates the full capture. Open pairs need
both original legs, including at 1–13 DTE. Sell at long bid less short ask
at the first observed threshold crossing or the final observation, whichever
comes first. A zero bid on either leg, missing held quote or invalid capture
invalidates the entire receipt. Closed books stay flat.

Each portfolio mark adds idle cash once. Exit reserves are included in
cash. Open risk counts the full original commitments of still-open pairs.
Exact decimal checks enforce cash plus basis equal to initial cash plus
realized P&L, and equity equal to that amount plus unrealized P&L. The
receipt explicitly labels the feed `indicative`. It provides no OPRA or
execution evidence. The $2,500 reference grants no trading authority,
including when simulated starting cash is $5,000.

## Files and verification

- `internal/options/portfolio_replay.go` implements allocation, aggregate
  marks and the shared session validation moved from the CLI.
- `internal/options/portfolio_replay_test.go` checks funding boundaries,
  independent forced exits, exact book parity and invalid requests.
- `cmd/gelt-shadow-fleet/options_replay.go` dispatches the read-only operation
  and validates keyed prices using the existing private reader.
- `cmd/gelt-shadow-fleet/options_replay_test.go` exercises the CLI entry point,
  canonical JSON, observation clocks and strict flag separation.
- `test/chaos_soak/options_portfolio_chaos_test.go` exercises exact three-way
  exhaustion, a one-unit increase at decimal place 16, quote faults, digest
  corruption and skipped, repeated or reversed sessions.
- `docs/specs/FLEET-719.md` records the contract and verification evidence.

```bash
go test -race -p 2 ./internal/options/... ./cmd/gelt-shadow-fleet/... ./test/chaos_soak/... ./test/archcheck/...
```

A compiled Linux CLI run with an empty environment and ten synthetic 19:45Z
sessions (February 6–20, 2025) allocated $82.60, $82.60 and $84.80 out of
$5,000. The $3.90 closing reserve stayed in cash through February 18.
All three pairs closed at 2 DTE on February 19. Cash was $4,870 on both
remaining marks, with zero open risk. A second operation flag returned
exit 1 and empty stdout. All evidence is offline and synthetic.

The focused race command passed on Linux with Go 1.26.12. The uncached
portfolio chaos subset took 0.020 s. Repository-wide standard and race
tests, vet, build and the new-findings lint gate passed. The full test
runs used `-exec 'env -u GOTMPDIR'` to separate fixture and compiler
scratch directories. The hosted workflow owns the online vulnerability
database check.
