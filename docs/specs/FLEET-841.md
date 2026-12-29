---
ticket: FLEET-841
issue: 688
base: 17822286d69cc8ebece2fc1f15f8223562d54616
scope: Tier 1 synthetic daily forward replay parity
routine: true
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
---

# Audit frozen daily shadow checkpoints

```sh
gelt-execsim -shadow-parity-audit DIRECTORY [--terminal-only] [--markdown]
```

Supply a synthetic fixture directory. No account, credential, network,
clock or production journal is used. The Linux reader pins the directory
and rejects links in any component, hard-linked files, nonregular files,
empty files and files over 4 MiB. It reads fixed names only.

## Frozen inputs

`audit.json` declares the first and last exclusive UTC daily closes, inclusive
as checkpoint labels. The first close follows the first crypto open by
one day. In this example the first open is July 3.

```json
{"schema":"gelt.synthetic.shadow-parity.v1","first_as_of":"2025-07-04","last_as_of":"2025-07-06","owner_btc_floor":"0.000207247","route":"ROUTE_SHADOW_ONLY","tier3_locked":true}
```

Require an independent directory per date from first through last, including
weekends. Use only synthetic closes from January 3 through September 10,
2025, within the pinned calendar and before the historical cutoff. Each
directory contains the following six files frozen together.

- `crypto.json` contains the cumulative canonical six-product daily Coinbase
  frame array or JSONL. Require ordered closed frames at consecutive UTC
  midnights and valid OHLCV. Collection must follow the one-minute grace
  period and precede the next UTC midnight after the checkpoint.
- `etf.json` contains the canonical six-symbol NYSE tape or collector
  envelope. Permit ETF pre-roll. Require an unbroken calendar suffix ending
  at the last completed exchange session by the checkpoint. No future rows.
- `barbell.forward.json` and `barbell.invvol.forward.json` hold the fixed
  and inverse-volatility lowvol summaries.
- `barbell.cappedcore.forward.json` and `barbell.cappedcore.invvol.forward.json`
  hold the two corresponding lowvol-capped-core summaries.

Check that each later snapshot preserves earlier bars. Compare the SHA-256
of each original tape, including trailing newlines, with all four canonical
v1 receipts. Independently run the existing Go forward engines on each
prefix. Compare date anchors, counts, holdings, state, trips, route, lock,
strategy, mode, status, reserve, caps, equity, drawdown and lossless episodes.
Keep exact Decimal arithmetic through the producer's display boundary.
Dollar summaries use cents and maximum drawdown uses six decimal places.
No tolerance is added. Zero drift can establish equality only at the
published precision. The BTC floor is checked as a manifest invariant.
These receipts provide no account inventory or evidence of provenance.

## Output and coverage

Default JSON for the synthetic three-day fixture follows.

```json
{"schema":"gelt.shadow.parity.v1","verdict":"PASS","coverage":"daily","as_of":"2025-07-06","replay_bars":3,"matched_checkpoints":3,"matched_receipts":12,"equity_precision":"producer_cents","equity_drift_usd":"0.000000","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","owner_btc_floor":"0.000207247"}
```

A v1 receipt describes one last open mark. Only daily coverage can earn
PASS. Explicit `--terminal-only` reads the last directory and checks its
entire tape chronology but compares only four final receipts. Success
returns TERMINAL_MATCH with one matched checkpoint and terminal_only
coverage. Both success cases exit zero. FAIL exits nonzero, omits the zero
drift assertion and reports a reason, the failed date and receipt when
available, and counts of completed matches. Markdown uses the same verdict.

## Files and verification

- `internal/observer/shadow_parity.go` and `shadow_parity_test.go` implement
  replay and check active holdings, breaker trips, tape continuity, hashes,
  malformed receipts, duplicate timestamps and lock violations.
- `cmd/gelt-execsim/main.go`, `shadow_parity_cmd.go` and
  `shadow_parity_cmd_test.go` wire the CLI and test deterministic output,
  file safety and a middle checkpoint with one cent of drift despite a
  matching final receipt.
- `docs/specs/FLEET-841.md` records the contract and sample.
