---
ticket: FLEET-860
issue: https://github.com/Zkrausman/Gelt/issues/729
base: d2cbe3b34692f92ea9d975bf24ffaadff0655cb2
tier: 1
evidence: synthetic
tier3_locked: true
options_live_unlock_usd: "2500.00"
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
holdout_accessed: false
---

# Natural spread drag and debit verticals

Use the [corpus audit](FLEET-753.md) twice with the same **synthetic**
fixtures, observation clock, close DTE and optional terms file. Cobalt,
the daily digest and Stage 2 require the existing canonical audit bytes.
The second invocation publishes a companion. No service, collection,
broker, capital allocation or qualification changes.

```sh
gelt-shadow-fleet -op audit-options-corpus -dir "$fixtures" \
  -observed-at-file "$audit/observed-at.txt" -out "$audit/options.audit.json"
gelt-shadow-fleet -op audit-options-corpus -dir "$fixtures" \
  -observed-at-file "$audit/observed-at.txt" -calibration-out "$audit/options.calibration.json"
```

Use owned 0700 directories outside Git and single-link 0600 files.
Choose one output per invocation. Calibration requires a new private
JSON destination outside the input directory and echoes the same bytes
to stdout. The default Cobalt publication and dashboard stay unchanged.

## Schema and calculation

`gelt.options.calibration.v1` inherits the audit locks, `indicative`
feed, `Indicative != OPRA`, contract terms status and close DTE.
`audit_sha256` covers the Cobalt audit including its final LF.
`input_sha256` covers every observation in time order, one
`<sha256>.json=<UTC RFC3339Nano>` line with LF per capture. The optional
health check binds both digests and independently recomputes the three
`roots` entries from only the named files. The scheduled ledger still
uses the latest observation per session and retains its freshness checks.

For SPY, QQQ and IBIT, pool 14–45 UTC calendar DTE strictly above
`close_dte`. Reject future quotes at corpus validation. Omit prior-day
quotes and those older than 15 minutes before evaluating prices.

- Count `rejected_zero_bid` once per zero bid. Exclude zero asks and
  crossed markets. For each of the remaining `samples`, width in bps
  is 10,000 × (ask − bid) / ask. Include wide observations in
  `median_spread_drag_bps` and `p90_spread_drag_bps`. Average the two
  middle widths for an even sample. Use rank ceil(0.9 × samples) for
  p90. Count `rejected_wide_spread` once if width exceeds 2,500 bps or
  $0.50 per share and exclude that leg from verticals.
- Compare all remaining strike pairs within a single capture, root,
  expiry and right. Buy the lower call or higher put hypothetically.
  Per share, natural debit D = long ask − short bid. Require
  0 < D ≤ $2.50 ($250 per standard contract before fees) and D below
  strike distance. The simultaneous natural close C = long bid − short
  ask may be negative. No midpoints, fill assumptions or fee estimates.
- `min_underlying_move_usd` is the minimum D − C, the sum of both leg
  widths. Report the matching D and C in `natural_debit_usd` and
  `natural_close_usd`. Keep the first tie in observation, chain and
  strike order (descending for puts). This is a best-case spread-only
  breakeven bound at one dollar of vertical appreciation per favorable
  underlying dollar, up for calls and down for puts. The tape supplies
  no spot or delta for a realized move or expiry forecast.
- Emit null for absent percentiles or an absent pair. Preserve genuine
  zeros. Exact terminating decimals are JSON numbers. Recurring values
  are reduced fraction strings. Unverified contracts remain indicative
  quote candidates only.

## Files and evidence

- `pkg/options/calibration.go` and `calibration_test.go` implement and
  exercise exact ranks, nonadjacent calls and puts, limits and empty sets.
- `cmd/gelt-shadow-fleet/options_audit.go`, `options_audit_calibration.go`
  and `options_audit_test.go` wire the canonical producer and guard output.
- `ops/fleet/options_audit_health.py` and `test_options_audit_healthcheck.py`
  check private files, exact repricing, tampering and compiled publication.
- `test/shadow_e2e/options_calibration_e2e_test.go` runs the compiled CLI
  with HTTP rejected and a five-second execution budget after compilation.
  The synthetic SPY call has D = $1 and C = $0.80. The QQQ put has
  D = $0.50 and C = $0.35. IBIT has one zero bid and one wide quote.
- This specification records the schema and verification.

## Local verification

The focused Go 1.26.12 race run passed all three calibration unit tests,
the audit CLI and refusal tests, and the compiled shadow E2E (4.58 s
including compilation). All 12 options health tests passed, plus 45
related offline barbell, Stage 2 and bundle checks. The diff guard found
zero new wiring islands. No debt manifest edits. Full release gate results
and exact source identities belong in the draft PR.
