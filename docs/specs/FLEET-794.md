---
ticket: FLEET-794
issue: https://github.com/Zkrausman/Gelt/issues/596
base: 828fe57daef97bbb9a66a90758d90928b0c3f8e9
scope: Read-only Terminal Cobalt status indicators
tier3_locked: true
holdout_accessed: false
owner_pixel_review: pending
---

# Venue drift and historical bear stress

## Operator contract

Set `GELT_COBALT_DRIFT_REPORT` before starting the standalone Cobalt
console. Select a clean absolute path to a nonhidden `.json` file.
Use an owner-only 0700 directory and an owned, single-link 0600 regular
file up to 256 KiB. The reader rejects symlinks, traversal, nonregular
files, private Paper journals and lake or sealed export paths. It checks
the opened descriptor against the selected file and rechecks the path
and parent after reading. Each refresh uses the startup selection.
Request parameters cannot choose a report.

The input is the complete JSON from the offline
`gelt-btc-paper --audit-paper-drift shadow.jsonl paper.jsonl` command
in [FLEET-785](FLEET-785.md). Cobalt never invokes the producer. It
uses the producer's `observer.DriftAudit` and maps `recommend_action`
to `venue_drift.recommended_action` in the existing GET /api/state.
No private fill identities, filenames, spread adjustments or diagnostic
strings appear in that projection. Only the public projection contributes
to the existing event fingerprint.

| Display | Evidence |
| --- | --- |
| Unavailable | No startup path. No median or recommendation. |
| Healthy | Valid audit at or below 10 bps without a breach. Explicit zero is shown. |
| Slippage drift | Producer reports SLIPPAGE_DRIFT and DEMOTE_SLIPPAGE_DRIFT. Recommendation only. |
| Above 10 bps | The median exceeds 10 bps but a higher custom threshold did not trigger a demotion. |
| Fail closed | The producer failed closed or the selected report is missing, unsafe, malformed or inconsistent. The median is unavailable. |

Report decimals are WireDecimal strings. The producer compares exact
values before rounding to 12 places. A breach at 10.0000000000001 bps
therefore stays amber even though its display is identical to 10 bps.
Cobalt checks the median against the absolute per-fill values with a
half-unit allowance at the last displayed place for an even count.
The browser trims trailing fractional zeroes without converting to Number.

The static 2022 badge describes the [Batch 34 capped-core ETF stress](../research/batch34-voltarget-and-2022-bear-stress.md).
The veto requires SPY above its 200-session average for equity winners.
The historical simulation had zero breaker trips at all three cost tiers.
It remains NOT_QUALIFIED · ROUTE_SHADOW_ONLY. The current account breaker
and observed drawdown are separate. No new data, routing, auth, CSP,
account, order or promotion paths are introduced.

## Files and reproduction

- `pkg/server/cobalt_v2.go` captures the path and wires snapshot and events.
- `pkg/server/cobalt_v2_drift.go` reads, validates and projects the audit.
  `pkg/server/cobalt_v2_drift_test.go` exercises startup isolation, bounds,
  file identity, redaction, threshold crossings and fail-closed states.
- `pkg/server/cobalt.html` renders both indicators and retains the locks.
- `pkg/server/testdata/cobalt_v2.cjs` shares the existing synthetic fixture
  builders with `pkg/server/testdata/cobalt_v2_drift.cjs`.
- This spec and the four viewport PNGs in `docs/FLEET-794/` record the
  verification. Explicit owner pixel approval is required before readiness.

From the checkout root with the pinned browser dependencies installed,
run the following under the shared build lock.

```sh
proof=$(mktemp -d)
export GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp" GOMAXPROCS=2 GOTOOLCHAIN=go1.26.12
go build -p 2 -o "$proof/cobalt" pkg/server/cobalt_v2_cmd.go
go build -p 2 -tags=gelt_btc_paper -o "$proof/audit" ./cmd/gelt-btc-paper
node pkg/server/testdata/cobalt_v2_drift.cjs "$proof/cobalt" "$proof/audit" "$proof"
node pkg/server/testdata/cobalt_v2.cjs "$proof/cobalt"
```

The drift runner creates temporary synthetic shadow and Paper rows at
a common $100 price with a zero shadow fee. It varies the Paper fee
between 6.25 and 17.49 bps and publishes the compiled audit's stdout.
The other cards use the existing synthetic fixtures and a fixed
2026-12-23 close. Stale dates and unavailable NAV are preserved. The
browser clock is fixed at noon UTC on the fixture date for the snapshot
label. Only the report changes between paired captures. The runner also
crosses the rounded 10 bps boundary in both directions and checks a raw
fraction refusal followed by explicit zero recovery.

## Local evidence

Both the original Cobalt browser suite and the drift runner passed.
The four synthetic captures had zero horizontal overflow. The drift and
stress panels stayed in place across states. Outside the drift card,
paired screenshots differed by at most one intensity level per RGB
channel. The browser used only loopback GET requests to `/`, `/api/state`
and `/events` with no console warnings or errors. The unset-path check
showed Unavailable. The original suite also exercised signed fractions
and chart coordinates. These captures still require owner pixel review.

The Go tests exercised the 256 KiB inclusive limit, unsafe publications,
missing values, explicit zero, custom thresholds, exact comparisons and
stream invalidation. The architecture check reached 49/50 with no new
islands or inversions and zero M2 findings.
