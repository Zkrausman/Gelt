# Provisional daemon fixture contract for Luna

`web/lib/daemon-evidence.ts` parses one synthetic observation in memory.
Only `web/lib/daemon-evidence.test.ts` supplies fixtures. There is no UI,
file reader, service connection, deployment step or action. The current
shadow daemon status includes process identifiers and lacks this combined
evidence. Never feed it, account data, credentials or logs into this parser.

## Proposed fields

| Required field | Synthetic meaning |
| --- | --- |
| `source` | Exactly `provisional-synthetic-daemon-v0`. A label alone cannot authenticate evidence. |
| `observed_at` | One shared UTC observation time, e.g. `2026-12-01T12:00:00.000Z`. |
| `health` | Reported process health, one of `healthy`, `degraded`, `stopped`. |
| `covered`, `expected` | Safe integer counts of observed and expected inputs in the same cycle, with 0 ≤ covered ≤ expected and expected ≥ 1. |
| `spent_usd`, `budget_usd` | Observed spend and cap for the same synthetic window. Unsigned decimal strings with 1–12 whole digits, no redundant leading zeros and exactly two fractional digits. Overspend remains visible. |
| `lockout` | Explicitly reported `halted` or `clear`. Never inferred from spend, coverage or health. |

Use compact or two-space-indented `JSON.stringify` output, at most 1,024 UTF-16
code units. The parser rejects extra or duplicate fields. Pass a synthetic
reference time in Unix milliseconds to `parseDaemonFixture(text, asOfMs)`.

Any observation field may explicitly say `unavailable` or `unknown`.
The whole snapshot then carries only the source label and state, with
`unavailable` taking precedence. Invalid input and future observations
cannot yield fresh evidence. At age 60 seconds the fixture becomes `stale`
and loses all readings, including any previous clear or halted status.
Only `fresh` returns readings. Freshness says nothing about authorization.

Before any producer integration, Luna should confirm whether observations
share a clock, the expiry rule, the coverage universe, the spend window and
precision, and how a latched halt should be reported during partial outages.
The 60-second lifetime and other limits here exist only for deterministic tests.
