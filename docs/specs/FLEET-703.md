---
title: "FLEET-703 — Daytime replay of watched indicative options"
tier: 1
evidence: synthetic
calendar: NYSE-2025-2027-v1
base: 2c200803a4993bbead4a42c2e909dadc05d466ce
---

## Goal

Replay a vertical debit spread from indicative discovery through watched
pre-expiry liquidation. Use supplied observation times and the actual
sequence of NYSE sessions. FLEET-703 includes the quote-cap correction
previously tracked in FLEET-701.

## Operator contract

The existing offline command accepts an optional observation file.

```sh
gelt-shadow-fleet -op replay-options-snapshots \
  -dir /private/captures -observed-at-file /private/observations.txt \
  -root SPY -spot 101 -cash 250 -fee 0.65 -close-dte 2
```

The paths and amounts above illustrate the input format. Use a private
directory containing only the 2–256 selected snapshot files. Keep the
observation file separate from that inventory. Both paths must be clean,
absolute, outside Git and free of symlinks. The private reader checks
ownership, regular-file type, single link, mode 0600 and byte bounds.

### Trusted observation evidence

Each line has this form.

```text
<64 lowercase SHA-256 hex digits>.json=<UTC RFC3339Nano instant>
```

- The owner supplies the actual time the snapshot was observed. The
  instant must belong to that snapshot's UTC date. The file binds names
  to instants and cannot independently prove when collection occurred.
- Use canonical UTC text such as `2026-12-28T19:45:00Z` or
  `2026-12-28T19:45:00.000000001Z`. Use LF between lines.
  A final newline is optional. No comments or blank records are accepted.
- Exactly one entry must match each filename. A malformed, missing,
  extra or duplicate binding invalidates the entire replay. The 16 KiB
  limit is independent of the 256-file limit, so some large inventories
  cannot fit in one mapping.
- With no observation file the original UTC midnight clock applies.
  A daytime quote then fails the no-future check. Neither mode derives
  the capture instant from a quote, schedule, file timestamp or current
  clock. The collector does not generate the sidecar.

### Calendar and selection

A directory and a key-value mapping have no intrinsic sequence. The
loader orders verified date bindings chronologically, then checks that
each UTC date is the very next trading session in the repository's
pinned NYSE calendar. Closed dates, missing open sessions, repeated
dates, reversed replay sequences and gaps over four calendar days fail.
The calendar covers 2025 through 2027. Unsupported dates fail closed.
This check concerns trading dates and does not attest to intraday market
hours or the absence of trading halts.

For twice-daily collection, the owner must select one capture per
session and provide observations for just that selection. Passing both
captures for a date is rejected. The CLI never chooses the earlier,
later or more profitable observation.

| Earlier observation | Later observation | Result |
| --- | --- | --- |
| 2026-12-18 15:00Z | 2026-12-21 19:45Z | Friday to Monday accepted |
| 2026-12-24 15:00Z | 2026-12-28 19:45Z | Four calendar days accepted despite 100h45m elapsed |
| 2026-12-22 15:00Z | 2026-12-24 19:45Z | Missing Wednesday rejected |
| 2026-12-23 15:00Z | 2026-12-28 19:45Z | Five calendar days rejected |

## Implementation and boundaries

| File | Change |
| --- | --- |
| `internal/options/snapshot_adapter.go` | Allow 3 × 50 × 100 discovery quotes plus 64 watched quotes. |
| `internal/options/snapshot_adapter_test.go` | Accept 15,002 and 15,064 quotes and reject 15,065. |
| `cmd/gelt-shadow-fleet/options_replay.go` | Parse the optional sidecar with the existing private reader and check session adjacency. |
| `cmd/gelt-shadow-fleet/options_replay_test.go` | Exercise dispatch, mapping errors, freshness and calendar boundaries. Provide a loopback collector driver in the command's test binary. |
| `test/shadow_e2e/options_lifecycle_e2e_test.go` | Run the driver and independently check the CLI receipt and lifecycle deadline. |
| `docs/specs/FLEET-703.md` | Record the contract, limitations and verification. |

The 8 MiB per-file and 128 MiB aggregate limits remain. The decoder
checks SHA-256 names, canonical bytes and indicative feed. Quotes must
be on the observation date, no more than 15 minutes old and never in
the future. The CLI accepts 14–45 DTE entry pairs and follows the same
legs through 1–13 DTE. The unchanged book uses natural prices, exact
decimal amounts and the existing close threshold of at least 2 DTE.
No missing date creates an observation or fill.

The successful JSON receipt retains `feed: "indicative"`,
`tier3_locked: true`, `route: "ROUTE_SHADOW_ONLY"`, and
`options_live_unlock_usd: "2500.00"`. Replay is read-only, has no
transport and grants no live permission. The test-only collector uses
invented values, loopback HTTP and temporary files. There is no change
to the production transport, collector format, main dispatch or modules.

## Verification and completion

```sh
go test -race -p 2 ./internal/options/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
go test -race -p 2 -count=1 -v ./test/shadow_e2e -run '^TestOptionsWatchLifecycle$'
```

The Linux E2E test builds a command test binary locally with dependency
fetching disabled. This keeps access to the unexported collector inside
its own package. The five-second deadline covers capture through receipt
verification, including child processes. Compilation is setup. Go uses
its ordinary build cache. Generated binaries, temporary exchange files,
synthetic inputs and capture files are under testing-managed directories.

Eleven supplied sessions span December 3–17, 2026. Discovery contains
the December 18 pair at 15 and 14 DTE. Later captures require a watch
batch. Entry costs (3.474 − 1.00) × 100 = $247.40. The 8 DTE mark is
$240.00. The forced 2 DTE exit credits (4.00 − 1.10) × 100 = $290.00.
Four $0.65 fees leave $40 realized. The changed 1 DTE quotes leave the
closed book untouched. This distinguishes a forced exit from closing
only on the last supplied record. No production capture was accessed.

Linux Go 1.26.12 passed both commands above. The standalone race run
measured 2.13 seconds from driver launch through receipt checks and
4.85 seconds for the test including setup. Full standard and race suites
passed with test scratch in /tmp and compiler scratch in GOTMPDIR.
Vet, build, new-diff lint, text govulncheck and diff whitespace passed.
The evidence is synthetic and establishes no broker or feed readiness.
