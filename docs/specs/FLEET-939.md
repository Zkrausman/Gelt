---
ticket: FLEET-939
issue: 887
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# Offline wash-sale risk audit

Run `gelt-barbell-paper -wash-sale-audit rotation.json` with a private
0600 regular file in a 0700 directory. The existing private reader checks
ancestor permissions, rejects links and refuses holdout paths. The command
reads one local fixture and writes one JSON line. Invalid input produces
no report. A detected risk is a successful audit.

This is a hypothetical FIFO model for synthetic rotations. Crypto coverage
and any assumed equivalence between BIL and SGOV are scenario choices.
The audit makes no determination of legal applicability and provides no
personal tax advice. It uses no broker, clock, order or account data and
changes no execution, breaker or publisher behavior.

## Fixture

Keep this key order. Use a complete long-only trade history starting flat.

```json
{
  "schema":"gelt.synthetic.wash_sale.v1",
  "tier3_locked":true,
  "equivalence_groups":[["BIL","SGOV"]],
  "trades":[
    {"at":"2023-12-01T12:00:00Z","symbol":"BIL","side":"buy","qty":"2","price_usd":"100"},
    {"at":"2024-02-29T12:00:00Z","symbol":"BIL","side":"sell","qty":"2","price_usd":"99.25"},
    {"at":"2024-03-30T23:59:59Z","symbol":"SGOV","side":"buy","qty":"0.5","price_usd":"98"}
  ]
}
```

- Omit `equivalence_groups` for exact-symbol matching. Each group must have
  at least two members. Each symbol may appear only once across groups.
  Use uppercase letters and digits starting with a letter, up to twelve
  characters, with an optional `/USD` suffix.
- Supply 1 to 4,096 strictly increasing UTC timestamps in canonical RFC3339
  form with Z. Use positive decimal strings below one trillion with up to
  nine fractional digits. Duplicate, unknown or missing required fields,
  oversells, ties and unlocked fixtures fail closed. The input limit is
  4 MiB and the report limit is 16,384 matches.
- Sell exact-symbol lots FIFO. Compute losses per slice using its adjusted
  unit basis and sale price. Gains never offset a different slice's loss.
  Remove all sold units before matching. A prior purchase qualifies only
  for units still held and unallocated after the sale.
- Match oldest eligible purchases and oldest outstanding losses one for
  one, including both endpoints from 30 UTC calendar days before the
  sale through 30 days after. Count each replacement unit once. Add the
  matched loss per unit to that slice's basis for later sales. Consume
  adjusted slices in allocation order before the unadjusted remainder.

## Evidence and files

The example matches half a unit on day 30. Both `disallowed_loss_usd`
and `basis_adjustment_usd` are `"0.375"`. These are cumulative matched
losses and basis additions, including adjustments later realized on resale.
Each match identifies the original buy, sale and replacement by one-based
trade number. A false `risk_detected` covers only the supplied trades.
Further purchases within an unfinished window can change the result.

- `internal/barbellpaper/wash_sale_guard.go` and `wash_sale_guard_test.go`
  implement and test both window edges, same-day matches, partial lots,
  competing losses, carried basis, gains and strict validation.
- `cmd/gelt-barbell-paper/main.go` dispatches the standalone flag to
  `wash_sale_cmd.go`. The tests in `wash_sale_cmd_test.go` exercise local
  fixture isolation, the example output and failure without a report.
- `docs/specs/FLEET-939.md` records this contract and example.

Run ordinary and race tests for `./internal/barbellpaper` and
`./cmd/gelt-barbell-paper`, then run
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
