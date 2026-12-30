---
ticket: FLEET-867
issue: 745
base: cc2b376336f949aec48d6f2c177265241f7110ce
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
cutoff_utc: "2025-09-11T00:00:00Z"
holdout_materialized: false
---

# Batch 21 contract identity and quarter sensitivity

## Scope and schema

- `research/datalake/vintage_ingest.py` keeps the pinned release manifest
  and file checks from [FLEET-720](FLEET-720.md). Supply a standard-only
  export, as staged by [FLEET-861](FLEET-861.md). Before normalization,
  every CSV row must pair code `133741` with
  `BITCOIN - CHICAGO MERCANTILE EXCHANGE` after trimming padding.
  Micro `133742` (0.1 BTC), mixed files, conflicting names and unrelated
  markets reject the whole input. No filtering or pooling.
- `research/campaigns/batch21_vintage_macro_signals.py` requires the
  [FLEET-713](FLEET-713.md) arrays plus exactly `cutoff_utc` and
  `holdout_materialized` as shown above. Each normalized CFTC row adds
  string fields `contract_code` = `"133741"` and `contract_size_btc` = `"5"`.
  Validate every identity before computing a net share. Old unlabelled
  bundles must be regenerated from pinned inputs. The original readiness
  snapshot lists the underlying decoder fields only.
- The receipt and scored report retain the exclusive UTC boundary and
  Boolean false. Ingestion without prices still omits both opens arrays
  and cannot score. Missing releases still mean cash. The complete bundle
  must pass the original date, publication, price and ordering checks
  before any quarter can be removed. Source claims remain unverified.

## Offline scoring

The existing `--stdin` report uses 2× fees. The same stdin contract with
`--stress-stdin` returns `full` and `leave_one_quarter_out` keyed by omitted
UTC calendar quarter (YYYY-Qn). Each run returns `1x`, `2x`, `3x` with
per-side BTC costs of 25, 50, 75 bp respectively. Each ETF run multiplies
the three 5, 10, 15 bp per-side assumptions by the same factor. Every
case reruns the original exact fee-inclusive ledger, floors and limits.
Compare net returns, drawdown, fees and trips across omissions at fixed
cost. No parameter selection or qualification follows.

Both price panels must cover the same two or more quarters, with at
least two retained opens per sleeve per fold. Partial quarters count.
Exclude prices and any release whose reference or publication falls
in the omitted quarter. Liquidate at the last retained open before
the gap and recompute exposure from flat after it. Preserve cash,
drawdown history, calendar phase and rolling turnover across the gap.

## Verification

All 33 focused tests passed. Datalake discovery passed 77 tests, and all
32 diff guard fixture tests passed. See the PR for committed checks.

- `research/datalake/test_vintage_ingest.py` starts both invented series
  at zero net. The standard change is −20/100 and Micro is +400/1000.
  Pooling counts gives +380/1100 = +19/55 (about +0.34545), reversing
  the standard signal. Standard alone stays flat. Mixed inputs fail
  before the adapter runs, even with valid file pins.
- `research/campaigns/test_batch21_vintage_macro_signals.py` checks
  identity, exact bounds, deterministic three-quarter replays, omitted
  input isolation, liquidation, exact tier returns and 2× parity.
- This spec records synthetic checks only. No historical scoring, vintage
  retrieval, credentials, holdout access, orders, spend or deployment.

```sh
python3 -m unittest research/datalake/test_vintage_ingest.py research/campaigns/test_batch21_vintage_macro_signals.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
