---
ticket: FLEET-817
issue: 646
base: 9d2bee93d407b89ddb9db772f4cd6873044501e9
scope: Uninstalled options audit template and offline synthetic verification
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
---

# Daily options ledger

The review-only `ops/fleet/systemd/gelt-options-audit.service` runs the corpus audit first.
On success, `ExecStartPost` runs the forward ledger with the same snapshots and observation
file. Both commands clear the environment, discard duplicate stdout and share the oneshot's
`PrivateNetwork=yes`, AF_UNIX restriction and 0077 umask. The timer remains at 21:15 UTC
on weekdays. No service installation, activation, credential input or broker access is needed.

For reproducibility the template uses the FLEET-814 example assumptions. Each SPY, QQQ
and IBIT reference spot is 101, with $500 synthetic cash, $0.655 per leg and a two-DTE
close. The spots are fixed modeling inputs. Indicative quotes cannot establish actual fills,
OPRA coverage, current spot prices or live eligibility.

## Publication

- `internal/options/forward_ledger.go` selects the last observation on each UTC date.
  Preserve the input caps, reject duplicate digests, tied clocks and reversals, and validate
  superseded captures before discarding them. Require at least two consecutive NYSE sessions.
  The ledger commits only the selected daily observations. The corpus audit covers all captures.
- `cmd/gelt-shadow-fleet/options_forward_ledger.go` permits the literal
  `.local/state/gelt-shadow/` subtree. Other hidden components, unclean paths, sensitive
  inputs, repository markers and links remain forbidden. Directory walks check each component.
- Only the template's matching snapshot, clock and destination layout permits refresh.
  Under the private directory lock, reproduce the previous 0600 ledger byte for byte from
  the observation prefix ending at its last clock. Refuse rollback, changed history and
  intraday replacement of an unresolved hold. Stage and atomically rename after rechecking
  identities. Other destinations keep the original create-only contract.
- Missing sessions or no funded entry can leave the audit without a ledger. An unresolved
  hold publishes a locked receipt and fails the command. Preserve prior files for diagnosis.
  A successful corpus audit alone does not imply successful reconciliation.

## Read-only health

`ops/fleet/options_audit_health.py` pins the unit for the unchanged 1,000-line
`ops/fleet/healthcheck.py`. An empty home or a collector-only clock can precede the first
audit. Once either report exists, both probes require the audit, clock and ledger together.
Legacy audit-only installations fail this check until a matching ledger exists.

The ledger must be an owned, single-link 0600 regular file of at most 512 KiB in the
private 0700 directory. Reject links, protected input identities, changed files, future
publication, age over five days and a ledger older than the audit, clock or final observation.
Require coverage through the latest session due at 21:15 UTC on the pinned NYSE calendar.
New captures invalidate the old ledger until reconciliation runs again.

Recompute SHA-256 over chronological `<digest>.json=<UTC timestamp>` lines including LF.
Bind each day to the latest nanosecond clock and hash the selected local snapshot. Require
exact keys, types, shadow locks, reconciled status and the pinned cost assumptions. Check
the same legs throughout, price entry at long ask and short bid, mark and exit at long
bid and short ask, and reconcile cash, fees, crossing drag, risk, reserves, P&L and equity
as exact fractions. Unknown fields including mid-fill flags fail. The existing audit
flag still describes file metadata. Health does not authenticate the collector or its source.

## Synthetic evidence

- `ops/fleet/test_options_audit_healthcheck.py` covers the pinned template, both probes,
  stale and missing files, invalid prices, digests and locks, private file races and a
  compiled two-command drill through the two-DTE exit in a disposable home.
- `internal/options/forward_ledger_test.go` checks equality with the final-capture-only replay.
  `cmd/gelt-shadow-fleet/options_forward_ledger_test.go` exercises the state layout and refusals.
- Go 1.26.12 passed the 14 focused race tests and the compiled command drill.
  Replaying a shorter tape or changing the prior lock preserved the existing file.
- Python discovery passed 98 tests. Isolated `systemd-analyze verify` passed with a dummy
  executable under a temporary root. See the draft PR for exact-source verification receipts.
