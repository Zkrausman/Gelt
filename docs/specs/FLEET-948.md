---
ticket: FLEET-948
issue: https://github.com/Zkrausman/Gelt/issues/904
base: a45ec1ca06cac01909d44b8cc666f2e79dd42f34
scope: Tier 1 offline USD sweep eligibility and subscription fees
tier3_locked: true
holdout_accessed: false
---

# Compare broker USD sweep terms

Run `python3 -IS ops/fleet/broker_sweep_eligibility.py terms.json` with a
local schedule like this synthetic example.

```json
{
  "tier3_locked": true,
  "as_of_date": "2024-02-29",
  "source_note": "Invented schedules for a fee sensitivity check",
  "brokers": [
    {
      "name": "Subscription",
      "monthly_fee_usd": "5",
      "fdic_eligible": true,
      "posting_cadence": "monthly",
      "tiers": [{"min_balance_usd": "0", "apy_pct": "4.25"}]
    },
    {
      "name": "Free tiers",
      "monthly_fee_usd": "0",
      "fdic_eligible": false,
      "posting_cadence": "daily",
      "tiers": [
        {"min_balance_usd": "1000", "apy_pct": "2"},
        {"min_balance_usd": "2500", "apy_pct": "3.50"}
      ]
    }
  ]
}
```

## Interpretation

Each row assumes a constant $500, $1,000 or $2,500 of idle USD for one
year. The highest inclusive minimum met sets the effective annual yield
on the entire balance. Below the first minimum, eligibility is false and
gross interest is zero. Subtract twelve monthly fees even below the
minimum. Fees are a separate expense and leave the modeled principal
unchanged. Divide net annual USD yield by the balance and multiply by
100 for effective net APY in percent. A negative result is a loss.

Net yield also measures the gain over fee-free 0% cash. For the explicit
baseline columns, apply [Batch 53](FLEET-929.md)'s hypothetical 4.25%
effective APY with no subscription, minimum or switching cost. Deltas are
net minus this reference, in USD and percentage points. The comparison
uses the full supplied cash balance. Batch 53's historical strategy held
a reserve and varying idle cash, so its window returns are separate.
Posting cadence describes settlement timing. Effective APY already
includes compounding. The supplied FDIC flag makes no independent claim
about coverage and does not change the calculation.

Breakeven is the first **eligible** cent where annual interest covers
the fee. For each positive rate, round annual fees times 100 divided by
APY percent upward to cents and apply the tier minimum. Discard a result
at or above the next threshold and evaluate that tier afresh. Later
rate cuts can erase the gain again. Zero fees break even at the first
minimum. A schedule that never covers a positive fee returns JSON null.

At $500 the subscription earns $21.25 gross and costs $60, leaving
−$38.75 or −7.75%. Breakeven is $1,411.77. The free schedule earns $0,
$20 and $87.50 at the three balances respectively.

## Fixture and output

Supply exactly the fields shown with unique keys, a real YYYY-MM-DD date,
a nonblank source note, unique nonblank broker names, Boolean flags and
at least one strictly ordered tier per broker. Use daily, weekly, monthly,
quarterly or annually for posting cadence. Plain nonnegative numbers or
decimal strings allow up to 18 integer digits, two fractional digits for
USD and 18 for APY percent. Output uses exact decimal strings with at
least two fractional digits, preserving sub-cent interest.

The CLI reads one UTF-8 regular file of at most 1 MiB. It refuses links,
parent traversal and case-insensitive `sealed-holdout-` paths, including
the working directory for relative paths. Invalid input exits 2 without
a partial report. No clock, network, credentials, orders or account
state enter the comparison. Tier 3 must be locked in input and output.

## Changed files and evidence

- `ops/fleet/broker_sweep_eligibility.py` implements the read-only CLI.
- `ops/fleet/test_broker_sweep_eligibility.py` covers arithmetic, tier
  boundaries, provenance, deterministic output and input refusals.
- `docs/specs/FLEET-948.md` records the contract and example.

All 11 tests passed with each Python invocation below. An independent
cent-by-cent scan also agreed on 375 three-tier cases using minima of
$0.05, $1 and $2, every combination of 0%, 4.25%, 6%, 12% and 24%, and
annual fees of $0, $0.12 and $0.24.

```sh
python3 -IS -B -m unittest discover -s ops/fleet -p test_broker_sweep_eligibility.py
python3 -IS ops/fleet/test_broker_sweep_eligibility.py
python3 -m unittest ops/fleet/test_broker_sweep_eligibility.py
python3 scripts/diff_guard.py origin/master HEAD
```

Passing the test path directly to isolated `-m unittest` fails to import
`ops` because `-I` excludes the checkout. Discovery supplies the directory
explicitly. The diff guard requires two committed revisions.
