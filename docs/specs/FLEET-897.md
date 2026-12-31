---
ticket: FLEET-897
issue: 800
base: a04e47589e825d27e28a38d6ecae76a02924ec33
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
owner_btc_floor: "0.000207247"
holdout_accessed: false
---

# Tier 3 owner-review diagnostic

`gelt-lifecycle --audit-tier3-readiness fixture.json` reads one local synthetic
fixture and prints a single JSON report. Both `HOLD` and
`ELIGIBLE_FOR_OWNER_UNLOCK_REVIEW` keep `tier3_locked` true. Either report
exits successfully. Inspect the status field to distinguish them. Mixed
commands or output failure return an error.

This mode never reads a lifecycle policy, fleet, journal, market feed or
account. It cannot establish the authenticity of a soak, owner approval or
profitability. It writes no state, grants no authority and changes no runtime
gate. There is no routing, order, credential, clock or broker dependency.

## Reproduce with invented evidence

Run in the checkout root with a local build of `gelt-lifecycle`.

```sh
work=$(mktemp -d)
go build -o "$work/gelt-lifecycle" ./cmd/gelt-lifecycle
python3 -I -S - > "$work/fixture.json" <<'PY'
import json
print(json.dumps({
    "schema": "gelt.synthetic.tier3_readiness.v1",
    "tier3_locked": True,
    "breaker_trips": 0,
    "owner_btc_floor_breaches": 0,
    "account_equity_usd": "2500.00",
    "pre_fee_edge_usd": "0.51",
    "round_trip_fees_usd": "0.25",
    "completed_stage2_paper_sessions": [
        {"session": i, "drift_bps": "-10", "min_equity_usd": "500",
         "min_owner_btc": "0.000207247"} for i in range(1, 21)
    ],
}))
PY
"$work/gelt-lifecycle" --audit-tier3-readiness "$work/fixture.json"
```

```json
{"status":"ELIGIBLE_FOR_OWNER_UNLOCK_REVIEW","tier3_locked":true,"sessions":20,"median_abs_drift_bps":"10","headroom_usd_2x":"0.01"}
```

## Evidence contract

Use exactly the fields above, each once. All measurements are plain
base-10 strings of at most 128 characters. Session ordinals and incident
counts are JSON integers. Missing, null, duplicate, aliased, unknown or
mistyped fields, trailing data and a missing or false lock give `HOLD`.
The command requires a regular file of at most 256 KiB. A missing file,
a symlink at the file name or a read failure also yields `HOLD`.

- Supply at least 20 completed synthetic Stage 2 Paper sessions, numbered
  consecutively from one. Each contributes one signed drift in bps.
  Sort the absolute values and average the two central values for an even
  count. The median must be at most 10 bps.
- Both incident counts must be zero. Every session minimum must also
  show equity strictly above $425.00 and owner holdings at or above
  0.000207247 BTC. The reported counts cannot override those observations.
- Supply the edge after all non-fee costs and the positive round-trip fee
  for the same exposure in USD. A zero fee provides no stress evidence.
  The evaluator computes `pre_fee_edge_usd - 2 × round_trip_fees_usd`.
  Exactly zero gives `HOLD`. A strictly positive result also covers the
  lower fee baseline. No display rounding enters the decision.
- The separate account equity for options review must reach $2,500.00.
  Below that amount the entire diagnostic stays on `HOLD`.

## Changed files and verification

- `pkg/risk/tier3_unlock_gate.go` and `tier3_unlock_gate_test.go` implement
  and test strict decoding, exact decimal arithmetic and boundary cases.
- `cmd/gelt-lifecycle/main.go`, `tier3_gate_cmd.go` and
  `tier3_gate_cmd_test.go` dispatch the standalone command, bound the
  read and test the compiled main, refusal cases and output failures.
- `docs/specs/FLEET-897.md` records this contract and reproduction.

The focused Go 1.26.12 tests passed offline in under three seconds of test
execution. They include signed even and odd medians, a positive residual
of $0.000000000000000001, exact fee saturation, contradictory zero counts
and a duplicate lock in both orders. A separate compiled CLI run with an
empty environment reproduced the documented JSON byte for byte before
and after six HOLD cases. These covered insufficient equity, zero headroom,
a breaker trip, a false lock, a null breach count and a duplicated lock.

Run the focused and delivery checks from the checkout root.

```sh
go test -p 1 -count=1 -run '^TestTier3Readiness' ./pkg/risk ./cmd/gelt-lifecycle
go test -race -p 2 ./pkg/risk/... ./cmd/gelt-lifecycle/... ./test/archcheck/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
