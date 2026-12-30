---
ticket: FLEET-874
issue: 755
base: 779ab0698547590fae6fc938d995a9b6af15284f
tier: 1
evidence: synthetic
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
tier3_locked: true
options_live_unlock_usd: "2500.00"
holdout_accessed: false
---

# Optional options calibration in the morning pipeline

## Operator readout

Use the [existing morning command](FLEET-848.md) on frozen synthetic
evidence. Place the [FLEET-860](FLEET-860.md) companion at
`<shadow-root>/options-audit/options.calibration.json`. Both the healthcheck
and pipeline validate a present companion automatically. Absence leaves
the existing checks and outputs unchanged. An invalid companion fails
`options_calibration` in health and holds the pipeline before Packet #2.
An earlier failure, such as stale shadow evidence, can already stop export.

Append `--calibration-readout markdown` or `--calibration-readout json` to
`ops/fleet/morning_pipeline.py` for a separate stderr readout after PASS.
No readout is emitted on HOLD or absence. Stage 2 checks exact fields,
Markdown bytes and file inventory, so stdout, the sealed morning tree,
canonical audit and `ops/paper/stage2_gate.py` stay unchanged. The source
companion remains under identity checks through publication.

Markdown compares median and p90 ask-based spread drag in basis points
and the minimum favorable underlying move in USD per share for SPY, QQQ
and IBIT. This is a spread-only debit-vertical breakeven bound. JSON
includes companion `sha256`, `last_session`, `contract_terms_status` and
the validated `roots`. Noninteger decimals are exact strings, recurring
ratios are reduced fraction strings, integers stay integers and missing
values remain null (an em dash in Markdown). Zero is distinct from missing.
No approval, execution or spending authority follows.

## Validation

`ops/fleet/options_audit_health.py` shares the following checks with the
morning reader, which reprices against the frozen shadow export.

- Require a private 0700 directory and an owned single-link 0600 regular
  file of 1–16,384 bytes. Refuse symlinks, duplicate fields, malformed
  UTF-8 JSON, missing final LF and noncanonical numbers.
- Require `gelt.options.calibration.v1`, exactly the three roots and
  FLEET-860 fields, shadow-only locks, indicative feed, disclaimer,
  contract terms and close DTE matching the audit. Bind the audit bytes
  including LF and the full time-ordered observation map by SHA-256.
- Compare the latest mapped observation with the session due at the
  health UTC clock or the pipeline's explicit `--as-of-utc`. Use the
  pinned 2025–2027 exchange calendar and scheduled 21:15 UTC audit
  boundary, including on early closes. Before that boundary the previous
  session is the minimum. Accept a newer session once observed. Reject
  older sessions, holidays, weekends and future instants. File mtime
  cannot establish calibration freshness.
  The ledger retains its independent checks.
- Reprice every digest-bound capture. Require same-day quotes aged
  0–900 seconds inclusive at nanosecond precision. Reject stale quotes
  even when the producer would omit them. Require exact sample, zero-bid
  and wide-spread counts, median and p90, minimum move, natural debit
  and natural close. The reader rejects negatives, including negative
  closes that the producer can represent, and integer negative zero.

## Verification

`ops/fleet/test_options_audit_healthcheck.py` and
`ops/fleet/test_morning_pipeline.py` passed 32 tests on disposable
synthetic fixtures. They cover the July 3 early close, July 4 holiday,
weekend rollover, stale sessions, the one-nanosecond quote boundary,
tampering, unchanged output bytes and the unchanged Stage 2 morning
reader with fixed $225 sleeve caps. No broker, network, historical
tape, credential, deployment or host operation is part of these tests.

```sh
python3 -m unittest ops/fleet/test_options_audit_healthcheck.py ops/fleet/test_morning_pipeline.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
