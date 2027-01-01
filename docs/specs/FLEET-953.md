---
ticket: FLEET-953
issue: https://github.com/Zkrausman/Gelt/issues/918
base: 4a25726fbd51b26f8f60e71f040cb2e225f14521
scope: Tier 1 synthetic single-instrument USD fill ledger
tier3_locked: true
holdout_accessed: false
---

# Reconcile corrected fills

Run `gelt-execsim fill-correction-audit fixture.json` with one local synthetic
file. This opt-in audit measures executed quantity and gross USD for one
instrument in one direction. It has no fees, account, custody, funding or
order operations. Existing accounting replay and OwnerBTCFloor are unchanged.

```json
{
  "synthetic": true,
  "tier3_locked": true,
  "events": [
    {"kind":"fill","id":"A","qty":1,"price":"100.00"},
    {"kind":"fill","id":"B","qty":"1.25","price":"100.00","settled_qty":"0.5"},
    {"kind":"correction","id":"C","replaces":"B","qty":1,"price":"101.00"}
  ]
}
```

The report returns `PASS`, `total_qty` 2 and `total_usd` 201. The row for B
now has ID C. The half share already posted for $50 stays posted. The
remaining half share and $51 are pending. Repricing the posted half would
silently move 50 cents from pending to settled cash.

## Contract

- Use a nonempty ordered array. Each fill starts a new slot. Each correction
  supplies a fresh ID and the complete new quantity and unit price. It must
  replace the current ID of an earlier slot. Another correction to the same
  slot must name its latest ID. Output stays in original fill order.
- An identical correction ID, target and exact numeric values leave the
  report byte-for-byte unchanged, even after a later correction. Duplicate
  fills, reused IDs with changed values, missing, forward or retired targets
  fail. IDs use ASCII letters, digits, dot, underscore, colon and hyphen.
- Quantities and prices are positive exact decimals, quoted or numeric.
  Only original fills can supply nonnegative `settled_qty` (default zero).
  Settled USD is that quantity times the original price. Subtract these
  fixed postings from corrected quantity and gross USD independently.
  Either negative remainder requires reconciliation outside this audit.
  Output uses canonical JSON numbers without display rounding.
- Require both flags true. Unknown, duplicate and null fields fail. Supply
  a regular single-link UTF-8 JSON file of up to 16 KiB with a clean
  `.json` path. Reject traversal, links and sealed holdout paths before
  reading. Invalid input exits 1 with `HOLD` on stderr and empty stdout.
  No ledger prefix or partial totals are emitted.

## Files and evidence

- `internal/accounting/fill_correction.go` and
  `internal/accounting/fill_correction_test.go` implement and test lineage,
  posted balances, exact totals, overflow and atomic rejection.
- `cmd/gelt-execsim/main.go`, `cmd/gelt-execsim/fill_correction_cmd.go` and
  `cmd/gelt-execsim/fill_correction_cmd_test.go` dispatch the command and
  test strict input, deterministic bytes, path refusals and write errors.
- `docs/specs/FLEET-953.md` records the input contract and evidence.

On Go 1.26.12 the two affected packages passed ordinary and race tests,
vet, build and govulncheck. The compiled CLI matched independent Python
Decimal calculations for 40 partial-settlement chains. Six invalid
sequences returned only HOLD on stderr with exit 1. The PR records exact
revisions, review and hosted checks.

```sh
go test -race -p 2 -count=1 ./internal/accounting ./cmd/gelt-execsim
python3 scripts/diff_guard.py 4a25726fbd51b26f8f60e71f040cb2e225f14521 HEAD
```
