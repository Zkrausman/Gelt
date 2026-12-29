---
ticket: FLEET-818
issue: 647
scope: Read-only daily digest of optional shadow companions
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
---

# Daily shadow comparisons

Run `gelt-shadow-fleet -op daily-digest -shadow-root /private/shadow -format json`
or select `-format md`. Supply the existing `-barbell-lifecycle-file` flag for
the v1 verdicts. No new flags, writers, scheduled jobs or network clients are needed.

## Input contract

All paths below are relative to the same owner-only shadow root.

| Publication | Limit | Contract |
|---|---:|---|
| `barbell-forward/barbell.cappedcore.forward.json` | 512 KiB | Fixed capped-core receipt |
| `barbell-forward/barbell.cappedcore.invvol.forward.json` | 512 KiB | Inverse volatility capped-core receipt |
| `barbell-lifecycle/barbell.cappedcore.lifecycle.json` | 64 KiB | Current UTC day, verified fixed and invvol decisions |
| `options-audit/options.ledger.json` | 512 KiB | Forward indicative spread ledger from FLEET-814 |

Barbell files may live directly under the root only if the corresponding
scheduled directory is absent. No fallback follows a failed read. Require
0700 directories and single-link, owner-held 0600 regular files. Reject links,
unsafe ancestors, changes during a read, noncanonical JSON, mismatched
schemas, future clocks, invalid locks or inconsistent totals before printing
either format. Forwards have no trailing newline. The other producers append
one LF. The ledger uses the exact ForwardLedger shape without a schema key.

All supplied companions must retain the locks above and `NOT_QUALIFIED`.
Only the ledger carries the unlock and allocation fields. The digest checks
session identities, leg continuity, counts, crossing costs, reserves and P&L
against the ledger events. It does not read the underlying tapes or verify
fills. A latched hold keeps unrealized P&L null in JSON and unavailable in Markdown.

## Output contract

If all four files are missing, the legacy output stays byte-identical.
Otherwise `companions` contains `volcap-lowvol` and `lowvol-capped-core`
arrays ordered fixed then invvol, `capped_core_lifecycle` and `options_ledger`.
Missing optional inputs report `absent`. The existing v1 clocks retain
`UNAVAILABLE`. A lifecycle receipt without either capped forward is
`unbound`. Only a matching receipt and tape hashes can supply a row action.
Each row carries its own date. The comparison makes no common-date claim.

Synthetic example from the closed SPY fixture, showing the options_ledger object.
Exact decimal arithmetic preserves recurring basis points in JSON.

```json
{"status":"NOT_QUALIFIED","reconciliation_status":"RECONCILED","open":0,"closed":1,"flattened_dte2":1,"unresolved_quote_holds":0,"crossing_drag_usd":58.7,"crossing_drag_bps":"2935000/1237","realized_usd":40,"unrealized_usd":0,"options_live_unlock_usd":"2500.00","live_allocated":"0.00"}
```

The Markdown table pairs both strategies by mode. The same ledger renders as

> Options ledger — NOT_QUALIFIED · RECONCILED · open 0 · closed 1 · 1 flattened at DTE 2 · holds 0 · natural spread drag $58.70 (2372.68 bps) · realized $40.00 · unrealized $0.00 · live locked at $2,500.00 · allocated $0.00

## Changed files and evidence

- `cmd/gelt-shadow-fleet/daily_digest.go` wires both formats and retains the v1 holdings. It grows from 983 to 996 lines.
- `cmd/gelt-shadow-fleet/daily_digest_companions.go` reads, validates and projects the four optional files.
- `cmd/gelt-shadow-fleet/daily_digest_companions_test.go` exercises producer-generated synthetic receipts, byte stability, missing and partial sets, holds and silent refusals.
- `docs/specs/FLEET-818.md` records this contract and synthetic example.

The focused companion tests passed using only synthetic fixtures. The ticket
gates are `go test -race -p 2 ./cmd/gelt-shadow-fleet ./test/archcheck` and
`go vet -p 2 ./cmd/gelt-shadow-fleet`. No trading, promotion, launch or spend is authorized.
