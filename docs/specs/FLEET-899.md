---
ticket: FLEET-899
issue: 806
base: a04e47589e825d27e28a38d6ecae76a02924ec33
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
route: ROUTE_SHADOW_ONLY
status: NOT_QUALIFIED
paper_queue_fill_proven: false
holdout_accessed: false
---

# Parent implementation shortfall at 60 seconds

This offline diagnostic compares a hypothetical immediate fill of the entire
parent at the arrival midpoint with the actual synthetic fills marked 60 seconds
after intent. Positive values indicate cost and negative values indicate savings.
Paper or shadow fixtures cannot establish live fills, readiness or profitability.

## Run the example

Use invented data only. From the repository root, run the following in Bash.

```sh
stage=$(mktemp -d)
cat > "$stage/intents.jsonl" <<'JSON'
{"venue":"test","feed":"book","symbol":"BTC/USD","parent_id":"p1","intent_utc":"2025-07-02T14:30:00Z","side":"buy","quantity":"10","fills":[{"fill_id":"a","fill_utc":"2025-07-02T14:30:00Z","quantity":"2","price":"101","fee_usd":"0.10"},{"fill_id":"b","fill_utc":"2025-07-02T14:31:00Z","quantity":"4","price":"99","fee_usd":"0.20"}]}
JSON
cat > "$stage/quotes.jsonl" <<'JSON'
{"venue":"test","feed":"book","symbol":"BTC/USD","parent_id":"p1","horizon_s":0,"quote_utc":"2025-07-02T14:30:00Z","bid":"99","ask":"101"}
{"venue":"test","feed":"book","symbol":"BTC/USD","parent_id":"p1","horizon_s":60,"quote_utc":"2025-07-02T14:31:00Z","bid":"102","ask":"104"}
JSON
python3 -ISB ops/paper/shortfall_ledger.py \
  --intents "$stage/intents.jsonl" --quotes "$stage/quotes.jsonl" --max-quote-age-ms 1000
```

## Evidence contract

- Both arguments name local UTF-8 JSONL files with exactly the keys shown.
  The [markout reader](FLEET-883.md) requires single-link regular files up to
  8 MiB each and rejects symlinks, duplicate JSON keys and marked holdout paths.
  Use UTC timestamps ending in Z with seconds and up to nine fractional digits.
  All timestamps and the 60-second target must precede 2025-09-11T00:00:00Z.
- Supply at least one parent. Parent IDs must be unique, as must fill IDs
  across the file. Identifiers start with an ASCII letter or digit and allow
  up to 127 further ASCII letters, digits or `_.:/-`. Match venue, feed,
  symbol and parent ID exactly. Side is `buy` or `sell`.
- Each parent supplies its complete list of individual incremental executions.
  An explicit empty array attests to no fills. Use positive quantities and
  gross USD unit prices, plus each execution's nonnegative USD fee exactly
  once. Use unsigned plain decimal strings with up to 16 integer and 16
  fractional digits and no redundant leading zeros. A fee of zero requires
  an explicit `"0"`. Omitted fills, cumulative snapshots, fee-inclusive
  prices and inferred fees cannot serve as evidence.
- Validate all fill records. Reject pre-intent fills or in-window overfills.
  Include both endpoints of the interval from intent through intent + 60s.
  Later fills and fees contribute nothing. Bad parent input or parameters
  produce a nonzero exit and no ledger.
- Supply one quote per parent per integer `horizon_s` of 0 and 60.
  For each target T, accept only a positive bid and ask with bid ≤ ask and
  a timestamp in [T − max age, T]. The age bound defaults to 1000 ms and
  accepts integers 0–59999. The windows stay disjoint. No interpolation,
  forward fill, nearest future observation or fallback is allowed.

## Output and calculation

Stdout contains one JSON object with schema `gelt.paper.shortfall.v1`, the
horizon, age limit, synthetic evidence label, `tier3_locked=true`,
`activation=false`, `paper_queue_fill_proven=false`, `route=ROUTE_SHADOW_ONLY`
and `parents` in input order. The report remains `NOT_QUALIFIED`. Parent
`status` describes measurement availability only. Each parent includes its
identity and intent, fill count, filled and unfilled quantities, gross filled
notional, fees and the two quote observations with age in nanoseconds.

Missing, ambiguous, malformed, crossed, future or stale evidence makes the
parent `UNAVAILABLE` with null parent notional and all bps fields null,
even on full or zero fills. See `arrival` and `mark_60s` for the failed slot
and reason. If the file cannot be read, parsed or keyed safely, or any quote
timestamp is missing, invalid or outside the permitted dates, every parent is
`UNAVAILABLE` with reason `invalid_quote_file`. This check includes unmatched
and duplicate quotes. Unavailability is
a valid report (exit 0). Inspect each parent before using its values.

For an `AVAILABLE` parent, let Q be target quantity, F the sum of included
fill quantities, G their gross USD notional, C their USD fees and s equal
+1 for buys or −1 for sells. A and M are the arrival and 60-second midpoints,
each (bid + ask) / 2. The common denominator D = Q × A is
`parent_notional_usd`. Let E = s × (G − F × A) and U = s × (Q − F) × (M − A).

| Field | Formula | Example (bp) |
| --- | --- | ---: |
| `signed_execution_bps` | 10000 × E / D | −20 |
| `opportunity_cost_unfilled_bps` | 10000 × U / D | 120 |
| `fees_bps` | 10000 × C / D | 3 |
| `total_shortfall_bps` | 10000 × (E + U + C) / D | 103 |
| `exposure_completion_bps` | 10000 × F / Q | 6000 |

The example fills six units for $598 against a $600 arrival value. The four
missed units cost $12 and fees cost $0.30, for $10.30 on the $1,000 parent.
A sell with identical prices yields −97 bp because fees retain their sign.
Amounts and bps are decimal strings. Combine exact Decimal dollar amounts
before division. Recurring quotients round half-even to 80 significant digits.

## Verification and files

- `python3 -m unittest ops/paper/test_shortfall_ledger.py` passed 14 tests,
  including isolated CLI runs, 198 ideal versus actual marked wealth cases,
  fractional quantities, nanosecond boundaries, bad evidence and duplicate IDs.
- The example produced the five values above. The draft PR records the
  committed-source diff guard and hosted check results.
- Changes are limited to `ops/paper/shortfall_ledger.py`,
  `ops/paper/test_shortfall_ledger.py` and `docs/specs/FLEET-899.md`.
  No broker, account, network, spend, activation or historical data is
  required by the ledger or tests.
