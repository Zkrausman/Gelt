---
title: "FLEET-900 — Synthetic early-assignment delivery audit"
issue: 807
tier: 1
evidence: synthetic
---

## Scope

`gelt-shadow-fleet -op audit-options-assignment -fixture /absolute/private/assignment.json`
audits one synthetic debit vertical and writes one JSON report to stdout.
Use a clean absolute path outside repositories, an owned 0700 directory
and one owned, single-link 0600 JSON file of at most 32 KiB. No symlinks,
collector snapshots, credentials, market data, network calls or orders.
The diagnostic has no persistent state and grants no trading authority.

## Fixture contract

All keys are required exactly once. This example delivers 200 SPY shares
against two short calls, so the observed share change is negative.

```json
{
  "synthetic": true,
  "long": "SPY250221C00100000",
  "short": "SPY250221C00105000",
  "contracts": 2,
  "debit_per_share": "1.23",
  "share_root": "SPY",
  "delta_shares": "-200.00",
  "opened_at": "2025-02-07T15:00:00Z",
  "notice_due": "2025-02-10T15:00:00Z",
  "as_of": "2025-02-10T16:00:00Z",
  "notices": [{
    "id": "event-1",
    "status": "ASSIGNED",
    "contract": "SPY250221C00105000",
    "contracts": 2,
    "assigned_at": "2025-02-10T14:00:00Z",
    "received_at": "2025-02-10T15:00:00Z"
  }]
}
```

- Assume standard unadjusted 100-share contracts. Both compact OCC symbols
  must share a root (SPY, QQQ or IBIT), right and expiry. Buy the lower
  call or higher put at 14–45 calendar DTE. Require a positive debit
  strictly below the strike width. Decimal strings use plain base 10 with
  at most 128 characters. Counts are positive signed 64-bit JSON integers.
- Match the independent share root and exactly one full-size `ASSIGNED`
  notice for the original short OCC. The ID starts with an ASCII letter or
  digit and allows letters, digits, hyphens and underscores up to 64 characters.
  Duplicate detection is scoped to this fixture. Never pool different roots.
- Use canonical UTC RFC3339Nano timestamps ending in Z. The fixture sets
  a synthetic receipt deadline. Require
  `opened_at < assigned_at <= received_at <= notice_due <= as_of < expiry`,
  where expiry is UTC midnight and strictly before 2025-09-11.
- Compute `residual_shares = delta_shares + 100 * (assigned_calls - assigned_puts)`
  exactly. A short put adds shares. A short call removes them. Only a zero
  residual on complete evidence returns `DELIVERY_MATCHED` and exit 0.
  Unknown, missing, late, partial, duplicate or malformed notices, invalid
  content and nonzero residuals produce `HOLD` and exit 1. Omit the residual
  when the evidence cannot support it. Invalid arguments or private-file
  read failures exit 1 without a report.

Every report keeps `exposure: UNRESOLVED`, `status: NOT_QUALIFIED`,
`route: ROUTE_SHADOW_ONLY`, `tier3_locked: true`,
`options_live_unlock_usd: "2500.00"` and `live_allocated: "0.00"`.
A matched delivery proves neither actual assignment nor flat exposure.
The audit never infers exercise of the long leg or releases a hold.

## Files and verification

- `pkg/options/assignment_guard.go` and `pkg/options/assignment_guard_test.go`
  implement and test identity, timing, debit geometry and exact conservation.
- `cmd/gelt-shadow-fleet/main.go`, `cmd/gelt-shadow-fleet/options_assignment_cmd.go`
  and `cmd/gelt-shadow-fleet/options_assignment_cmd_test.go` cover dispatch,
  private input, strict decoding, locked JSON and process exit codes.
- `docs/specs/FLEET-900.md` defines this contract.

Focused Linux checks passed with
`go test -p 1 -count=1 -run '^TestAssignment' ./pkg/options ./cmd/gelt-shadow-fleet`.
Cases include balanced partial delivery, a wrong root or strike, a one-nanosecond
delay, a 0.00000000000000000001-share discrepancy and maximum int64 lots.

Required committed-source checks include
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`
and `go test -race ./pkg/options ./cmd/gelt-shadow-fleet ./test/archcheck`.
The coordinated heavy verification and hosted CI are separate from the
focused evidence above.
