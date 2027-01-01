---
ticket: FLEET-942
issue: https://github.com/Zkrausman/Gelt/issues/890
scope: Tier 1 synthetic daily ETF bar audit
tier3_locked: true
holdout_accessed: false
---

# Audit a synthetic ETF series for unadjusted corporate actions

Run `python3 -IS research/datalake/corp_action_audit.py bars.json`.
Supply one symbol and one row per UTC session in input order. This
synthetic example uses the optional quantity held at the preceding close.

```json
{"synthetic":true,"symbol":"AAA","bars":[
  {"timestamp":"2025-09-09T14:30:00Z","open":"100","high":"100","low":"100","close":"100","volume":"30"},
  {"timestamp":"2025-09-10T14:30:00Z","open":"50","high":"50","low":"50","close":"50","volume":"60","prior_shares":"2.25"}
]}
```

At the prior close, 2.25 shares were worth $225. At the raw open the
same quantity shows $112.50, an apparent 22.5% loss on $500. A price
ratio alone leaves the finding `unreconciled`.

## Evidence and interpretation

Optionally add `--actions actions.json --actions-sha256 HEX`. Supply the
trusted lowercase SHA-256 of the exact file bytes, including any final
newline, independently of the file. An example action file follows.

```json
{"synthetic":true,"symbol":"AAA","actions":[
  {"effective_date":"2025-09-10","new":2,"old":1,"verified":true}
]}
```

The pin binds the caller's synthetic evidence. It cannot establish
completeness or verify a provider. Each effective date must be unique.
The symbol must match. Only a verified event on the opening date with
the matching exact new-to-old share ratio can reconcile a candidate.
A missing event, false verification flag, different date or wrong ratio
leaves the gap unresolved. An invalid pin or malformed file is refused.

In the verified example, 4.5 shares at $50 preserve $225. A $49 open
would still show $220.50. The comparison is local to the supplied
quantity. No earlier marks, subsequent bars, holdings or breaker settings
are changed. The audit never trades or grants authority.

## Detection and output

- Use UTC timestamps ending in Z with optional 1–9 fractional digits.
  Every instant and effective date must precede 2025-09-11 00:00 UTC.
  Check all bar timestamps before comparing any prices. Refuse the
  whole input without reporting partial results on a boundary violation.
- Both paths must name local, single-link regular files up to 8 MiB.
  Reject traversal, symlinks and any case-insensitive `sealed-holdout-`
  substring. Use UTF-8 JSON with unique keys. Supply OHLC, volume and
  optional positive prior shares as plain decimal strings with up to
  18 digits on either side of the decimal point.
- Flag repeated instants, repeated sessions, backwards timestamps,
  nonpositive prices, inverted highs or lows, and zero or negative
  volume. Preserve input order. Ambiguous session order prevents
  reconciliation.
- Compare each positive open to the preceding positive close. Flag
  common split factors and their reciprocals when the ratio times
  the share factor lies within 3% of one. Independently flag other
  absolute fractional moves at or above `--jump` (default 0.20).
  Use exact rationals. Amount strings retain fractions for repeating
  values. Findings identify zero-based row indices and timestamps.
- Sorted compact JSON exits 0 for clean data, 1 for any finding and
  2 for refused input. A reconciled raw discontinuity remains visible
  and exits 1. The report stays synthetic and Tier 3 locked.

## Files and verification

`research/datalake/corp_action_audit.py` is the standalone command.
`research/datalake/test_corp_action_audit.py` exercises it in isolated
subprocesses using temporary synthetic files. This specification is
`docs/specs/FLEET-942.md`.

Run `python3 -IS -m unittest discover -s research/datalake -p test_corp_action_audit.py`
or `python3 -IS research/datalake/test_corp_action_audit.py`. Under
isolated Python, passing the path directly to `-m unittest` attempts
to import `research` without the checkout on the module search path.
Discovery supplies the test directory explicitly. Run
`python3 scripts/diff_guard.py BASE HEAD` on the committed change.
