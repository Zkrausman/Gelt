---
ticket: FLEET-830
issue: 672
scope: Offline Stage 2 morning brief
tier3_locked: true
activation: false
---

# Stage 2 morning brief

Use a frozen synthetic export, private directories (0700) and single-link
regular files (0600) owned by the caller. Keep outputs outside the export.

```sh
python3 -IS ops/fleet/stage2_readiness.py --shadow-root fixture/shadow \
  --rehearsal fixture/rehearsal-summary.json \
  --out-json brief/morning.json --out-md brief/morning.md
```

JSON goes to stdout. Each optional file is synced and replaced atomically
in a separate operation. Unsafe destinations exit 1. Check the exit code
before consuming previously published files.

## Evidence and verdict

- Under `state/forward/close-<UTC midnight epoch>`, provide today's
  `fleet.export.json`, `snapshot.json` and `routes.json`. Omit the service's
  `current` link. The offline copy must contain no links on inspected paths.
  Books must conserve capital and stay shadow-only. Sleeve claims must
  leave the owner's 0.000207247 BTC untouched.
- Supply fixed and inverse-volatility v1 and lowvol-capped-core receipts
  under `barbell-forward/` and both reports under `barbell-lifecycle/`.
  Today's active books must match the lifecycle hashes and common tapes.
  Both lifecycle verdicts must be SHADOW. Delta is capped equity minus v1.
- Supply `options-audit/{options.audit.json,observed-at.txt,options.ledger.json}`
  and the named `options-snapshots/` captures. Require verified terms,
  consecutive sessions through the latest due NYSE close (21:15 UTC),
  a ledger at most five days old, reconciled quotes, fees and events,
  zero live allocation and the $2,500.00 lock.
- Omit `--rehearsal` to report `not_supplied`. If supplied, the FLEET-829
  v1 summary must match all three synthetic scenarios, including the
  breaker latch and missing-budget refusal. It cannot override another gate.

Exit 0 means READINESS_PASS for this evidence only. Missing required,
unsafe, changing, stale or inconsistent evidence yields READINESS_HOLD
and exit 1 with gate reasons. The health summaries reuse file validators
from healthcheck.py and options_audit_health.py. They exclude host, unit,
disk and process probes. Decimal calculations use precision 50. The
existing validators preserve exact ratios. No account or order access,
qualification, deployment or trading authority follows from a pass.

## Sample synthetic Markdown

```text
# Stage 2 · 2025-07-03 UTC · READINESS_PASS

Offline evidence only. No activation or trading authority.

private_root OK | shadow OK | barbell OK | options OK | rehearsal OK | stable_publications OK

Tier 3 locked · protected BTC 0.000207247

| Mode | v1 USD | Capped USD | Δ USD | Capped lifecycle |
|---|---:|---:|---:|---|
| fixed | 535.61 | 500.00 | -35.61 | SHADOW / OBSERVE |
| invvol | 535.61 | 500.00 | -35.61 | SHADOW / OBSERVE |

Indicative options · RECONCILED · 2025-07-02 · 1 open · 0 closed · live lock $2500.00 · allocated $0.00

Rehearsal · synthetic python_only
```

## Files and verification

The CLI above, `ops/fleet/test_stage2_readiness.py` and this specification
(`docs/specs/FLEET-830.md`) are the only changes. Fleet discovery passed
106 tests including eight new synthetic tests.
Run `python3 -m unittest discover -s ops/fleet -p 'test_*.py' -v` and
`python3 scripts/diff_guard.py BASE HEAD` on the committed diff.
