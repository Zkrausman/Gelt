---
ticket: FLEET-912
issue: https://github.com/Zkrausman/Gelt/issues/824
base: b0c3f974e8c11ecd62c90bba4f98532bd5a4ab01
scope: Tier 1 offline ETF validation and single-stock survivorship gate
tier3_locked: true
holdout_materialized: false
---

# Validate a local universe

Run `python3 -m research.datalake.gics_etf_universe validate --dir <path>`.
A sanitized JSON summary exits 0. Invalid input exits 2 with `INVALID_DATASET`
or `SURVIVORSHIP_BIAS_UNPROVEN` for rejected stock evidence. No fetching,
orders, data writes, strategy changes or historical simulations.

## ETF directory

`manifest.json` contains only `manifest` and its lowercase `sha256`.
Hash UTF-8 JSON with sorted keys, separators `(",", ":")` and no newline.
The nested object's `schema` fixes the exact ordered `symbols` list.

- `gelt.tbill-etf-train-val.v1` covers BIL and SGOV.
- `gelt.gics11-etf-train-val.v1` covers BIL, GLD, IEF, SPY, TLT, XLB, XLC,
  XLE, XLF, XLI, XLK, XLP, XLRE, XLU, XLV and XLY.

Require `end` 1757548800 exclusive, `holdout_materialized` false,
`timeframe` 1d and `total_common_sessions` 1288. The 1288 `sessions` are
strictly increasing UTC midnight epoch seconds before 2025-09-11.
Optional `start` and `trainval_sessions` must agree. The manifest and every
payload share identical `provenance` with feed iex or sip, timeframe 1d,
adjustment all and literal true splits, dividends and total_return. Optional
source is `alpaca:stocks` and optional object venue is `alpaca-etf`.

`trainval` maps each symbol to a distinct lowercase SHA-256 of canonical
`<digest>.json` bytes containing `symbol`, `provenance` and `bars`. Match
each integer `ts` to its session in order. Unsigned decimal strings
`o,h,l,c` and optional `v` allow up to 18 digits on each side of the point.
Require positive low and both open and close within low and high.
Reject duplicate keys, links, traversal, extra entries and files over 1 MiB.
These checks establish internal consistency. They cannot independently
authenticate provider origin, exchange calendars or fund duration.

## Single stock

`validate_single_stock_manifest` accepts a dict. For CLI use, wrap it as
above with schema `gelt.single-stock.v1` and no other files.
`forward_shadow_only` permits an optional symbol and always returns
`historical_backtest_allowed` false. A conflicting grant fails.

Mode `historical_backtest` requires `symbol`, `index`, a nonempty half-open
UTC day window [`start`, `end`) through at most the same exclusive cutoff,
and ordered `membership_intervals` for that symbol and index. Each span
supplies both identifiers, UTC day bounds `effective_from` and `effective_to`
and integer epoch seconds `known_at` no later than its start. Adjacent
spans must join exactly and cover the whole window. The only accepted
`delisting_return_policy` is `require_delisting_return`, a commitment to
include the observed delisting return and halt if missing. The gate
validates the declaration and grants no execution authority.

## Files and evidence

- `research/datalake/gics_etf_universe.py` implements the reader, gate and CLI.
- `research/datalake/test_gics_etf_universe.py` exercises both schemas,
  rehashed corruptions, path checks, CLI diagnostics and stock proof boundaries.
- `docs/specs/FLEET-912.md` records the contract and checks.

`python3 -B -m unittest research.datalake.test_gics_etf_universe` passed
11 tests in 0.58 seconds with synthetic temporary fixtures only.
