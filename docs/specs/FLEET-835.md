---
ticket: FLEET-835
issue: 682
scope: Frozen synthetic Stage 2 evidence for human review
tier3_locked: true
activation: false
drag_contract: 33f4588f8d34ab73f4ab60a531775b65235fbc56
---

# Owner Decision Packet #2

PASS means four synthetic reports cleared the offline checks. The operator
still needs separate recorded decisions and the controls in the
[Paper runbook](../../ops/paper/RUNBOOK.md). This tool cannot approve a
cycle, install a service, release a hold or contact an account.

## Freeze the inputs

Use two existing, separate, caller-owned 0700 directories. Freeze writes.
Keep exactly the five named files in the evidence directory as regular
0600 files owned by the caller, with no hard links or symlinks. The output
directory must be outside the evidence directory. Use absolute paths or
paths relative to the checkout root without parent traversal.

The four producers do not share a hash manifest or a common route field.
An independent preparer must supply `packet2-manifest.json` with the
frozen policy, UTC clock and SHA-256 of **each original byte stream**,
including any final newline. Obtain the manifest's own lowercase SHA-256
through a separate trusted channel. A locally recomputed pin alone cannot
prove who supplied the data or authenticate its provenance.

The synthetic test bundle uses the following fields and digests. Whitespace
in this example differs from the compact manifest bytes used in the test.

```json
{
  "schema": "gelt.paper.packet2.inputs.v1",
  "synthetic": true,
  "as_of_utc": "2025-07-03T00:15:00Z",
  "tier3_locked": true,
  "route": "ROUTE_SHADOW_ONLY",
  "OwnerBTCFloor": "0.000207247",
  "breaker_usd": "425.00",
  "sha256": {
    "readiness.json": "b60573a210bb5b8ea0652ff89a72eadf98af404f83fa62a080f0491f4c4f5de5",
    "rehearsal-summary.json": "ec216ab5dcd4d497f3b08fc3f1aa4be755b3e538cb45c42b7e63f5feb320a61a",
    "paper-soak-kpi.json": "62481c60db2c3ed8426b3fe92db2dd9811b531d3f19b26eec8ae50f519dcdefb",
    "barbell-drag.json": "ca2cef22b35b99fd01b8a87f3c0cffc2f66b46664c67664b8df84d3671127cbe"
  }
}
```

```sh
python3 -IS ops/paper/decision_packet2.py --evidence-dir frozen \
  --manifest-sha256 "$trusted_digest" --out-dir review
```

## Gate contract

- `readiness.json` is [FLEET-830](FLEET-830.md) JSON generated with the
  rehearsal. Require READINESS_PASS for the frozen UTC date, all checks,
  locked shadow inventory, both SHADOW lifecycle decisions, matching equity
  deltas and reconciled indicative options with $0 live and the $2,500
  lock. The route is declared in the pinned manifest. FLEET-830 checks the
  underlying routes before issuing its summary.
- `rehearsal-summary.json` must match the [FLEET-829](FLEET-829.md)
  synthetic scenarios and the readiness planner. Require the $500 healthy
  book, the $75.01 loss to $424.99 with latched breaker and the missing
  budget refusal. The two reports do not carry a producer-side cross-hash.
- `paper-soak-kpi.json` is [FLEET-822](FLEET-822.md) JSON. Require PASS,
  proven Tier 3 lock and BTC floor, the stated positive minimum fill count,
  consistent groups, median at most 10 bps, and no partial, rejected or
  unmatched rows. Even unmatched shadow intents need human review here
  because this summary omits individual cancellation evidence. The producer
  checks unrounded drift. The packet checks its verdict and 12-place display.
  The reported median must fit the pooled rank bounds implied by both sleeve
  and side summaries, allowing for display rounding. This detects contradictions
  without reconstructing missing fills or certifying the source observations.
- `barbell-drag.json` follows the published [#680 contract](https://github.com/Zkrausman/Gelt/blob/33f4588f8d34ab73f4ab60a531775b65235fbc56/internal/execsim/barbell_drag.go).
  All 1×, 2× and 3× tiers must have fills, a true KPI and an exact median
  at most 10 bps. Compare common timestamps, midpoints and implied quote
  terms. Recompute reported fills, fees, drift, totals and quantiles using
  exact ratios. Start each sleeve at $225 plus a separate $50 reserve.
  Exclude 0.000207247 BTC from equity. Any trip, halt or mark at or below
  $425 at bar open or after either trade holds the packet. Original targets
  and depth are absent from the report, so this does not certify fill selection.

Open inputs with no-follow and nonblocking safeguards. Recheck identities
after validation. Missing, changing, malformed, unsafe or unbound evidence
produces HOLD and exit 1. Only PASS exits 0. JSON on stdout includes
`schema=gelt.paper.decision_packet2.v1`, the frozen clock, policy, per-gate
verdicts and reasons, observed hashes (null if unreadable), metrics, stop
conditions, rollback steps, and an UNSIGNED checklist. Activation stays false.

Each of `owner-decision-packet2.json` and `owner-decision-packet2.md` is
staged at 0600, synced and atomically replaced. The two replacements are
separate. On publication failure use stdout and the exit code. Disregard
previous or incomplete file pairs. No approval marker is produced.

## Synthetic Markdown excerpt

```text
# Owner Decision Packet #2 · PASS

Synthetic only · 2025-07-03T00:15:00Z · unsigned · no activation

| Gate | Result | SHA-256 |
|---|---|---|
| directory | PASS | — |
| manifest | PASS | dcceccb727918322e9345c2fb9b6ab2193e440074c03a5a3c5c43c65abbad116 |
| readiness | PASS | b60573a210bb5b8ea0652ff89a72eadf98af404f83fa62a080f0491f4c4f5de5 |
| rehearsal | PASS | ec216ab5dcd4d497f3b08fc3f1aa4be755b3e538cb45c42b7e63f5feb320a61a |
| soak | PASS | 62481c60db2c3ed8426b3fe92db2dd9811b531d3f19b26eec8ae50f519dcdefb |
| drag | PASS | ca2cef22b35b99fd01b8a87f3c0cffc2f66b46664c67664b8df84d3671127cbe |
| rehearsal_binding | PASS | — |
| stable_inputs | PASS | — |

Frozen policy · Tier 3 locked · ROUTE_SHADOW_ONLY · BTC floor 0.000207247 · breaker $425.00

Soak · 2 matches · median 10.000000000000 bps

Drag medians at 1×, 2×, 3× · 1 / 2 / 3 bps
```

## Files and verification

`ops/paper/decision_packet2.py` implements the CLI. The eight cases in
`ops/paper/test_decision_packet2.py` passed on disposable fixtures, including
byte-identical repeats and rehashed safety failures. This specification
is `docs/specs/FLEET-835.md`. An isolated CLI run under Linux strace recorded
zero network calls. The Go summaries are synthetic contract fixtures.
No Go build or compiled replay ran locally. The existing Paper test
`test_capped_core_replay_to_healthcheck` requires a Go build and was excluded
from Python-only discovery. Verify the committed diff with
`python3 scripts/diff_guard.py BASE HEAD`.
