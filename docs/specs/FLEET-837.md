---
ticket: FLEET-837
issue: 686
base: 17822286d69cc8ebece2fc1f15f8223562d54616
scope: Tier 1 frozen indicative options diagnostics
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
---

# Options shadow gate

Use frozen receipts from the [forward ledger](FLEET-814.md),
[spread stress](FLEET-821.md) and [liquidity calibration](FLEET-831.md).
The gate only reports a decision. It changes no strategy, account or route.

```sh
gelt-shadow-fleet -op options-shadow-gate \
  -ledger /private/ledger.json -stress /private/stress.json \
  -calibration /private/calibration.json \
  -out /private/gate.json -markdown /private/gate.md
```

Use clean absolute paths in owned 0700 directories outside repositories.
Inputs must be owned, single-link 0600 regular files up to 8 MiB each.
Freeze writers before reading. Directories and files reject links.
Stdout is compact JSON plus LF. Both output paths are optional and
individually create-only 0600 publications. A later Markdown failure can
leave the JSON file. HOLD, DEMOTE and invalid input exit 1. Malformed,
duplicate or unknown fields fail before publication.

## Decision and evidence

- HOLD is the default for IBIT, QQQ, SPY and the aggregate. These receipts
  supply no per-root executable fills or attempt denominators. Neither the
  minimum closed-trade count nor the fill-rate floor has been set. There
  is no PASS or promotion path. Indicative quotes never prove fills.
- Explicit violations of any of the four locks above in the ledger,
  stress report, tiers, calibration report or cells demote all roots.
  Missing fields cannot establish a violation. Output locks remain fixed.
- Recompute the ordered SHA-256 of each ledger session's
  `<snapshot_sha256>.json=<RFC3339Nano UTC clock>` plus LF. Require distinct
  digests, consecutive NYSE dates, matching receipt hashes, clocks,
  session counts, cash, fee, close DTE and matching stress/calibration
  spots. This binds the declared capture cohort. It cannot authenticate
  the original quotes or independently recover the ledger's spot inputs.
  The ledger and stress select the final clock per UTC date. Calibration
  includes every capture. A superseded capture can make the join unproven
  even when all dates and counts match. In that case with intact locks,
  report HOLD without joined statistics.
- Reconstruct ledger positions and check the 14–45 DTE entry window,
  contract identities, long ask less short bid, and long bid / short ask
  exit fields. Derive each deadline using the producer's 2–44 close DTE
  and roll back to the preceding NYSE session when necessary. A latched
  unresolved position still outstanding when its deadline arrives proves
  a missed exit in that scenario. Demote that root and the aggregate.
  A truncated tape, missing denominator, entry veto, inconsistent diagnostics
  or zero closes at exactly two DTE alone cannot establish a miss.

## Report

`gelt.options.shadow_gate.v1` lists verdict reasons and roots in lexical
order. The natural ledger contributes at most one closed trade per root.
Quote survival is closed divided by scheduled, null with no deadline due.
The three stress rows retain producer order (1×, 1.5×, 2×). The nine pooled
calibration rows retain 5%, 10%, 15% spread caps, each with 14–21, 22–30,
31–45 DTE bands. Cell indexes in missed-exit sources start at zero.
Filter survival is passing pairs divided by candidates, null when empty.
Ratios use exact Decimal arithmetic, including recurring fraction strings.
Never sum scenarios or assign pooled filters to individual roots.

Selected fields from the two-session SPY control follow.

```json
{"schema":"gelt.options.shadow_gate.v1","verdict":"HOLD","capture_cohort_bound":true,"natural_crossing":{"scheduled":1,"closed":1,"quote_survival":1},"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","options_live_unlock_usd":"2500.00","live_allocated":"0.00"}
```

`internal/options/shadow_gate.go` implements the engine.
`cmd/gelt-shadow-fleet/main.go` dispatches to `options_shadow_gate.go`.
The corresponding `shadow_gate_test.go` and `options_shadow_gate_test.go`
exercise synthetic producer receipts, positive and negative digest joins,
missing deadlines, holiday rollback, exact ratios, safety violations and
the CLI's private deterministic publications. Record final checks in the PR.
