---
ticket: FLEET-806
issue: 623
scope: offline Stage 2 Barbell Paper preparation
tier3_locked: true
route: ROUTE_SHADOW_ONLY
activation: false
---

# Supervised Paper soak preparation

## Contract

- `ops/paper/systemd/gelt-barbell-paper.service` and its matching
  `.timer` are uninstalled user templates. Each requires the owner marker.
  The private, network-isolated oneshot revalidates approval and invokes
  only the FLEET-796 dry planner. No install targets or automatic restart.
- `ops/paper/preflight.py` checks private state, exact Paper origin,
  immutable owner floor, locks, reserve, breaker and manifest-bound approval.
  The empty env placeholder is checked by metadata alone. Approval is
  mandatory for non-dry validation, service checks and health.
- `ops/paper/healthcheck.py` verifies fresh metadata and journal coverage,
  byte-identical sleeve claims, hashes, original order identities and
  matched fill arithmetic. Cumulative BTC sells must preserve the owner's
  floor in total and available inventory. The inclusive 10 bps median uses absolute total
  slippage. Producer demotion survives display rounding. Exit 1 and a
  fixed reason indicate refusal. Neither CLI grants trading authority.
- [RUNBOOK.md](../../ops/paper/RUNBOOK.md) defines the exact operator
  inputs, limits, sign-off sequence and supervised shutdown procedure.
  No evidence producer, transport, credential loading or deployment is
  included. Hashes bind local inputs without authenticating the operator.

## Offline evidence

`python3 -m unittest discover -s ops/paper -p 'test_*.py' -v` passed
all 18 groups in `ops/paper/test_paper_ops.py` using synthetic temporary
roots. Coverage includes CLI status and redaction, private paths, dates,
approval expiry, torn or changing evidence, drift and account boundaries.
Systemd 259 verified both copied templates in an isolated synthetic root
with generators and manual lookup disabled. No unit was installed or run.

A locally compiled `gelt-barbell-paper` produced a locked two-leg dry
plan with $50.00 remaining on a synthetic July 2, 2025 snapshot. Its
offline drift audit matched both IDs at 10.000000000000 bps. Both Python
checks accepted the paired synthetic records at that fixture clock.
No live or Paper account, credentials, orders or host state were used.
