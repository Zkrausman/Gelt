---
ticket: FLEET-950
issue: 909
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# Audit synthetic alerts

Run `gelt-shadow-fleet audit-alerts --fixture /absolute/path/alerts.json`
to simulate one batch. The command prints one JSON report. It never
dispatches notifications or contacts a broker. It leaves no cooldown
state for a later invocation. Use invented messages only.

Use a single-link 0600 JSON file up to 1 MiB in a private 0700 directory
outside a checkout. Use a clean absolute path with no symlinks. The
existing path filter refuses sealed holdout names in any letter case
before opening the directory. No other flags or positional inputs apply.

```json
{
  "synthetic": true,
  "tier3_locked": true,
  "cooldown_seconds": 10,
  "alerts": [
    {"timestamp":"2025-01-01T00:00:00Z","code":"SLOW","message":"feed delayed"},
    {"timestamp":"2025-01-01T00:00:09Z","code":"SLOW","message":"feed delayed"},
    {"timestamp":"2025-01-01T00:00:10Z","code":"SLOW","message":"feed delayed"},
    {"timestamp":"2025-01-01T00:00:11Z","code":"BREAKER_LATCHED","message":"key=invented"},
    {"timestamp":"2025-01-01T00:00:11Z","code":"BREAKER_LATCHED","message":"key=invented"}
  ]
}
```

All keys are required, unique and case-sensitive. Both flags must be true.
Supply a nonempty array in nondecreasing UTC time order, including rows
that will be suppressed. Ties retain input order. Use RFC 3339 timestamps
ending in Z with at most nine fractional digits. Codes start with an
uppercase ASCII letter and contain up to 64 uppercase letters, digits
or underscores. Messages must contain non-whitespace text. Invalid input
exits 1 with a generic error and no partial report.

## Cooldown and redaction

Supply nonnegative whole seconds within Go duration range. Zero disables
suppression. An identical code and message can emit again exactly at
the end of the window measured from its last emission. Suppressed repeats
never extend the window. The following codes always emit, even at the
same instant.

- `BREAKER_LATCHED`
- `OWNER_BTC_FLOOR_SHORTFALL`
- `SETTLED_CASH_NEGATIVE`
- `CORP_ACTION_UNRECONCILED`

Compare original fields before masking. The diagnostic conservatively
replaces an entire message containing a bearer, secret, key, token,
password, authorization or credential marker with `[REDACTED]`, ignoring
case. A sensitive code masks both code and message. Critical rows also
undergo redaction. This heuristic is for synthetic text only.

The example produces four entries in `emitted` and a `suppressed` count
of one. The final two entries have `critical` set to true and their messages
masked. The report also echoes the two safety flags and cooldown.

## Files and verification

- `internal/alerts/dedup_router.go` and `dedup_router_test.go` cover
  independent cooldowns, exact boundaries, masking, all safety codes,
  invalid clocks and duration overflow. Existing `events.go` is unchanged.
- `cmd/gelt-shadow-fleet/main.go` routes the standalone command to
  `audit_alerts_cmd.go`. Tests in `audit_alerts_cmd_test.go` cover both
  exit codes, deterministic output, malformed fixtures, mixed flags,
  symlinks and a synthetic holdout-named path.
- `docs/specs/FLEET-950.md` records the example and report contract.

Run ordinary and race tests for `./internal/alerts ./cmd/gelt-shadow-fleet`
and `python3 scripts/diff_guard.py BASE HEAD` on the committed change.
