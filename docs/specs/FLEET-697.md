---
title: "FLEET-697 — Offline indicative option snapshot replay"
tier: 1
evidence: synthetic
---

## Goal

Expose a read-only offline CLI submode `-op replay-options-snapshots` on `cmd/gelt-shadow-fleet` wrapping `internal/options.ReplaySnapshots`, so recorded `0600` SHA-256-named indicative option snapshot directories can be replayed cleanly through forced `close_dte >= 2` exits.

## Scope

* Add `cmd/gelt-shadow-fleet/options_replay.go`, `cmd/gelt-shadow-fleet/options_replay_test.go`, and a minimal switch arm in `cmd/gelt-shadow-fleet/main.go`:
  * Flags: `-op replay-options-snapshots -dir <abs-dir> -root SPY|QQQ|IBIT -spot <dec> -cash <dec> -fee <dec> -close-dte <int>`.
  * Load `2..256` private `0600` SHA-256-named JSON captures from `<abs-dir>` via `snapshotRoot`/`readPrivate` (zero symlinks, outside git repo, `8 MiB`/file, `128 MiB` total). Parse observation `At` strictly from each record's `utc_date` (UTC midnight, strictly increasing; fail closed on duplicates/gaps/unsorted/invalid JSON).
  * Call `internal/options.ReplaySnapshots` with exact `money.Decimal` parsed inputs (`spot`, `cash`, `fee`) and emit canonical JSON receipt to stdout including explicit `feed: "indicative"` disclaimer (never conflated with OPRA), `tier3_locked: true`, `route: "ROUTE_SHADOW_ONLY"`, and `options_live_unlock_usd: "2500.00"`.
  * Read-only & offline only: zero network calls, zero file writes, zero secrets read.
* Cover valid multi-day `15 DTE -> 8 DTE -> 2 DTE` forced-exit replay, symlink/perms/repo rejection, bad decimal/root/count rejection, and duplicate/non-monotonic date rejection in `options_replay_test.go`.

## Verification

```bash
go test -race -p 2 ./cmd/gelt-shadow-fleet/... ./test/archcheck/...
```

## Safety & Gates

* Zero live broker orders, zero live network calls, zero writes, `tier3_locked: true`, `feed: "indicative"` explicit.

## Completion report

Only the three Go files above and `docs/specs/FLEET-697.md` change.
The dispatch arm selects a separate parser even when a replay request is
mixed with other operators. The mode accepts only the seven listed flags.
It reads a bounded directory through the existing private-file helpers,
passes unmodified bytes to the replay engine, and emits a single compact
JSON receipt only after successful replay. A refusal exits nonzero with
no receipt. The mode has no credential, transport, or persistence path.

### Input limitations

- `utc_date` supplies midnight UTC. The existing decoder requires quotes
  on the same UTC day, at or before the observation, and at most 15 minutes
  old. Only quotes exactly at midnight qualify. A daytime collector record
  cannot be replayed under this contract. A trustworthy capture instant
  would require a separate input contract. The CLI never infers one.
- A directory has no declared capture sequence. SHA-256 names do not
  encode time. The CLI forms the replay sequence by ordering the supplied
  records by UTC date, then requires each observation to be exactly one
  UTC calendar day after the previous one. Duplicate days, non-increasing
  sequences and gaps fail. Gaps include weekends. No observations are added.

### Synthetic evidence

The CLI fixture supplies all 15 consecutive dates from 15 through 1 DTE.
The 8 DTE mark remains open. The 2 DTE close realizes $40 after four
$0.65 fees, and the last observation preserves the closed book. A separate
fixture explicitly rejects a quote one nanosecond after midnight.

On Linux with Go 1.26.12 the focused race command, full standard and
race suites, vet, build, new-diff lint, and text govulncheck passed.
Full suites used compiler scratch in GOTMPDIR and test scratch in /tmp.
The compiled CLI ran with an empty environment for synthetic SPY, QQQ,
and IBIT series. Each midnight series produced 15 marks and each daytime
series exited 1 with empty stdout. System call traces showed no socket
activity or file mutation. No production capture was tested.

The initial implementation checked dates in lexical digest order. Two
valid SPY captures for February 6 and 7, 2025 have digest prefixes
`f7c65a61` and `79210972`, respectively. The old ordering refused them.
The regression checks this pair through the CLI, rejects an explicitly
reversed replay sequence and refuses a second capture on the same day.
