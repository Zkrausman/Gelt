---
ticket: FLEET-594
scope: offline alert parity
base: e26c4b33d0f3cd1f253b5a8c3c34b38bdacfc32d
---

# Offline alert parity

- `ops/monitoring/verify_alerts.py` checks the single example group in
  `ops/monitoring/alert_rules.yml` against literal sample writes in
  `internal/metrics/exporter.go` (`Exporter.Publish`). Counter samples include
  `_total`. HELP and TYPE metadata do not count. Prometheus supplies `up`.
- `ops/monitoring/test_verify_alerts.py` tests the committed files and synthetic
  mutations, including each name, missing or invalid severity, comment and
  string decoys, unsupported syntax and suppressed sensitive input.
- `docs/specs/FLEET-594.md` records the result. No mismatches or YAML changes.

The stdlib checker accepts the current layout, job selectors, comparisons,
increase windows and two scrape/absence forms. Each alert requires one
warning or critical severity. Names and summaries use a reviewed allowlist
to exclude arbitrary free text. Comments, extra fields, unfamiliar expressions
and unrecognized builder writes fail with exit 1 without echoing input.
Review changes to the allowlist or grammar alongside new examples.
This static check does not interpret general YAML, PromQL or Go control flow,
verify threshold policy, or establish runtime availability. It opens no socket.

## Verification from the checkout root

```sh
python3 -m unittest ops/monitoring/test_verify_alerts.py && python3 ops/monitoring/verify_alerts.py
```

Seven tests passed, exit 0. The same checks passed without site packages.
Review of `9384626` found that wrapping a write in `if false` still counted it.
The regression reproduced before the fix. The verifier now rejects unknown
statements in the rendering block, including that unreachable branch.

```text
OK: 9 alerts, 8 referenced Gelt metrics, 8 emitted
```
