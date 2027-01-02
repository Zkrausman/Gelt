---
ticket: FLEET-954
issue: https://github.com/Zkrausman/Gelt/issues/921
base: 41c881329ab86ba6377a22e2a466989811a4877c
scope: Tier 1 synthetic USD fee reconciliation for crypto fills
tier3_locked: true
holdout_accessed: false
---

# Audit late crypto fee debits

Run `gelt-execsim late-crypto-fee-audit fixture.json`. This standalone
replay reads one synthetic file. It never contacts a venue, reads
credentials, sends orders or changes account state.

```json
{
  "synthetic": true,
  "tier3_locked": true,
  "as_of": "2024-04-02T12:00:00Z",
  "settled_cash_usd": "150",
  "total_btc": "0.001207247",
  "tolerance_usd": "0.01",
  "fills": [
    {"fill_id":"f","symbol":"BTC/USD","filled_at":"2024-04-02T12:00:00Z",
     "expected_fee_usd":"0.25","worst_case_fee_usd":"0.40"}
  ],
  "fee_debits": [
    {"event_id":"e","fill_id":"f","posted_at":"2024-04-02T12:00:01Z","fee_usd":"0.25"}
  ]
}
```

At the fill instant the result is `HOLD`. After the $50 cash reserve
and $0.40 pending fee, $99.60 remains. Advance only `as_of` by one
second to include the late debit. The result becomes `CLEAR` with
$99.75 remaining. The separate strategy BTC balance stays at 0.001.

## Accounting contract

- Start with settled USD after fill principal and other commitments,
  including the $50 reserve and before the listed fees. Deduct each
  visible posted debit once. Keep the full worst-case amount separately
  reserved for every unresolved fill, even when a disputed debit has
  posted. This assumes no refund while a replacement charge is possible.
- Subtract the $50 reserve and report the nonnegative remainder as
  `spendable_usd`. A shortfall or any pending reserve forces `HOLD`.
  The remainder is informational during a hold. This fee check grants
  no spending authority and leaves sleeve caps and breakers unchanged.
- Custody must cover the owner's fixed 0.000207247 BTC. Only the excess
  is strategy BTC. Neither balance funds a USD shortfall.
- Supply a positive worst-case bound per fill, at least the expected
  fee plus tolerance. Instead of an exact expectation, a fill may
  specify `fee_status` of `pending` or `unknown`. Without an expectation,
  even a visible debit stays on hold. A missing or future debit is
  `PENDING`. A visible debit without an expectation is `UNKNOWN`.
- An absolute difference above tolerance yields `MISMATCH`. A posted
  zero requires an explicit zero expectation, even within tolerance.
  A confirmed match releases only that fill's reserve. A post after
  the fill is marked late. Equal instants count as immediate.
- Each BTC/USD or ETH/USD fill has a unique ID and at most one debit.
  Repeating an event with identical IDs, timestamp text and numeric
  fee leaves output bytes unchanged. Reject conflicting IDs, multiple
  events for a fill, unknown targets and posts preceding the fill.
  Validate the whole stream before computing balances in fill order.

## Input and exit behavior

Use a nonempty fills list and an explicit debit array, possibly empty.
Both flags must be true. Use UTC timestamps ending in Z with at most
nine fractional digits. Fills must exist by the audit instant. Use
nonnegative finite decimal amounts as numbers or strings within
`internal/money` bounds. IDs use ASCII letters, digits, dot, underscore,
colon or hyphen. Unknown, duplicate, missing and null fields fail.

Use a clean local path to a regular single-link UTF-8 `.json` file of
at most 16 KiB. The reader refuses links, traversal and sealed holdout
paths, including the working directory for relative paths. Invalid
input exits 1 with `HOLD` on stderr and empty stdout. A valid hold
also exits 1 with `HOLD` on stderr and prints a complete JSON report.
A clear report exits 0.

## Files and evidence

- `internal/accounting/late_crypto_fee.go` and
  `internal/accounting/late_crypto_fee_test.go` reconcile debit identity,
  timing, exact balances, reserve shortfalls and custody separation.
- `cmd/gelt-execsim/main.go`, `cmd/gelt-execsim/late_crypto_fee_cmd.go`
  and `cmd/gelt-execsim/late_crypto_fee_cmd_test.go` dispatch and verify
  strict input, atomic refusal and deterministic output.
- `docs/specs/FLEET-954.md` records this contract.

Both affected packages passed ordinary and race tests on Go 1.26.12.
The compiled CLI matched 112 independent Python Decimal comparisons
across posting times, fee amounts, opening cash and known or unknown
expectations. All 112 redeliveries preserved output bytes and exit
status. Five conflicting or invalid debits yielded no JSON output.
