---
ticket: FLEET-883
issue: 770
base: ec9bf75552107dcb38710f4fe3cda620d026f5dc
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
paper_queue_fill_proven: false
---

# Offline post-fill midpoint markouts

The diagnostic separates execution cost at the fill from subsequent midpoint
movement. All examples use invented fixtures. Paper fills cannot establish
live queue-fill probability. No order, account, network or activation path
is involved.

## Run the synthetic example

From the checkout root, supply two local UTF-8 JSONL files. Each example
line shows the exact required keys.

```sh
stage=$(mktemp -d)
cat > "$stage/fills.jsonl" <<'EOF'
{"venue":"test","feed":"book-A","fill_id":"example","side":"buy","price":"99.98","notional_usd":"225","fill_utc":"2025-07-02T14:30:00Z"}
EOF
cat > "$stage/quotes.jsonl" <<'EOF'
{"venue":"test","feed":"book-A","fill_id":"example","horizon_s":0,"quote_utc":"2025-07-02T14:30:00Z","bid":"99.98","ask":"100.02"}
{"venue":"test","feed":"book-A","fill_id":"example","horizon_s":15,"quote_utc":"2025-07-02T14:30:15Z","bid":"99.68","ask":"99.72"}
{"venue":"test","feed":"book-A","fill_id":"example","horizon_s":60,"quote_utc":"2025-07-02T14:31:00Z","bid":"100.08","ask":"100.12"}
EOF
python3 -IS ops/paper/markout_diagnostic.py \
  --fills "$stage/fills.jsonl" --quotes "$stage/quotes.jsonl" \
  --max-quote-age-ms 1000 --maker-fee-bps 1 --taker-fee-bps 3
```

## Fixture rules

- Both paths are required. Use single-link regular files up to 8 MiB each.
  Symlinks anywhere in the path, parent traversal, duplicate JSON keys,
  duplicate fill IDs across the entire file and malformed rows fail the
  command with a nonzero exit and no partial report. Supply at least one
  fill. An empty quotes file is valid.
- Match venue, feed and fill ID exactly, including case. Each starts with
  an ASCII letter or digit and allows up to 127 more letters, digits or
  `_.:-`. Side is `buy` or `sell`. Use positive price and USD notional.
  Enter amounts and fee rates as unsigned plain decimal strings with up to
  16 integer and 16 fractional digits, without redundant leading zeros.
- Use UTC timestamps ending in Z, with seconds and up to nine fractional
  digits. Fixtures and targets must precede 2025-09-11T00:00:00Z. Use
  synthetic inputs only. The command also rejects paths marked sealed,
  holdout or containing a YYYY-MM-DD, YYYY_MM_DD or YYYYMMDD date at or
  after that cutoff.
- Label each quote with integer `horizon_s` of 0 (entry), 15 or 60.
  At target time T = fill time + horizon, accept a quote only in the
  inclusive interval from T minus `--max-quote-age-ms` through T. The
  default is 1000 ms. The allowed range 0–14999 ms keeps windows disjoint.
  Missing matches, multiple matching rows for one slot, zero or inverted
  prices, stale quotes and quotes after T make that slot unavailable.
  No interpolation, substitution or forward fill occurs.

## Report and calculation

Standard output is one JSON object with schema `gelt.paper.markout.v1`,
the age limit, any supplied fee rates and `fills` in input order.
Each report sets `paper_queue_fill_proven=false`, `tier3_locked=true`,
`activation=false`, `route=ROUTE_SHADOW_ONLY` and `status=NOT_QUALIFIED`.
Each fill includes its input fields, `entry_status`, `entry_midpoint`,
`fill_cost_bps` and a `horizons` object keyed by `15s` and `60s`.
Each horizon has `status` of `available` with a midpoint or `unavailable`
with null movement and net fields on the fill. An unavailable entry makes
both horizons and the fill cost unavailable.

Positive basis points mean cost. Let s be +1 for buys and −1 for sells,
P the fill price, M the entry midpoint and H the horizon midpoint.
Each midpoint is (bid + ask) / 2. Notional is descriptive.

| Per-fill field | Formula before fees | Example |
| --- | --- | ---: |
| `fill_cost_bps` | s × (P − M) × 10000 / M | −2 |
| `adverse_move_15s_bps` | s × (M − H₁₅) × 10000 / M | 30 |
| `net_markout_15s_bps` | s × (P − H₁₅) × 10000 / M | 28 |
| `adverse_move_60s_bps` | s × (M − H₆₀) × 10000 / M | −10 |
| `net_markout_60s_bps` | s × (P − H₆₀) × 10000 / M | −12 |

Outputs are decimal strings. Exact Decimal numerators are combined before
division, with half-even rounding to 80 significant digits for inexact
quotients. For the $225 buy at $99.98, the midpoint drops from $100 to
$99.70 after 15 seconds. The 2 bp execution benefit offsets 2 of the 30 bp
adverse move, leaving 28 bp of cost before fees.

Supply both optional fee flags or omit both. Each rate must be below
5000 bp. The comparison assumes the supplied price for a maker and uses
the entry ask for a modeled taker buy or the entry bid for a sell. Each
available horizon then includes `modeled_taker_price` and `fee_sensitivity`
with `1x` and `2x` scenarios. Add the scaled one-way fee to each respective
pre-fee markout. At 15 seconds the example yields `maker_net_bps` of 29
and 30, `modeled_taker_net_bps` of 35 and 38, and `maker_savings_bps`
(taker minus maker) of 6 and 8. No closing fee or queue model is assumed.

## Verification and scope

- `python3 -m unittest ops/paper/test_markout_diagnostic.py` ran 14 tests
  successfully, including direct CLI runs in an empty environment.
- Run `python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`
  and `git diff --check "$(git merge-base origin/master HEAD)" HEAD` on the
  committed change. The draft PR records the exact results.

Only `ops/paper/markout_diagnostic.py`, `ops/paper/test_markout_diagnostic.py`
and `docs/specs/FLEET-883.md` change. The Stage 2 gate and runbook are unchanged.
