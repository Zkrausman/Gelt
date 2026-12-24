---
ticket: FLEET-720
base: c8462007843fcb046c32641ad2f309fd9d4cab58
evidence: synthetic
readiness: AWAITING_POINT_IN_TIME_DATA
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Offline first-print ingestion for Batch 21

This is a source adapter for the existing two signals. It adds no new
hypothesis, candidate, scoring rule or qualification. Historical coverage,
returns, drawdowns, fees, breaker counts and profitability are unknown.
Only invented fixtures were used. No raw exports, release evidence, prices
or credentials are included. No data discovery, provider calls or orders.

## Inputs

Use explicitly staged regular files outside the lake. Supply the expected
SHA-256 of an independently verified release manifest, not a digest derived
from the candidate export during ingestion. A pin establishes byte identity.
It cannot authenticate a provider or prove that a human-supplied timestamp
was actually observed. Without independent evidence, leave Batch 21 waiting.

The UTF-8 JSON manifest is a closed object with these fields.

| Field | Required content |
|---|---|
| schema | `gelt.vintage.releases.v1` |
| cutoff_utc | `2025-09-11T00:00:00Z` exclusive |
| holdout_materialized | Boolean false |
| cftc_sha256, alfred_sha256 | Lowercase SHA-256 of each original staged file |
| cftc_reports | One independently recorded initial release per BTC report |
| cpi_ledger | Independent, complete monthly CPIAUCNS first-print ledger |

- Each CFTC record has `report_date`, `published_utc`, `evidence` equal to
  `actual_initial_publication`, and the original `long`, `short` and
  `open_interest`. No derived dates, schedule guesses, assumed Friday,
  date-only midnight placeholders, revisions or conflicting counts.
  Timestamp syntax is ISO UTC with Z and up to six fractional digits.
- Supply a futures-only FinFut CSV with Market_and_Exchange_Names,
  CFTC_Contract_Market_Code, Report_Date_as_YYYY-MM-DD, Open_Interest_All,
  Lev_Money_Positions_Long_All and Lev_Money_Positions_Short_All.
  Check optional As_of_Date_In_Form_YYMMDD and FutOnly_or_Combined.
  Only 133741 and BITCOIN - CHICAGO MERCANTILE EXCHANGE together select
  the market. Check dates even on unrelated contracts before filtering.
- The CPI ledger has `series_id` CPIAUCNS, inclusive `first_month` and
  `last_month` (YYYY-MM-01), and `first_prints` with one record per month.
  Each record and each source row has `observation_date`, `realtime_start`
  and a positive decimal string `value`. Optional row-level `series_id`
  must match. Optional source `realtime_end` dates are inclusive, must
  precede cutoff and cannot precede their start or overlap the next
  vintage. Open-ended future sentinels are outside this bounded contract.
  The source is CSV, a JSON array or a JSON object with
  `series_id` and `observations`. Check every revision before discarding it.
  The earliest unique release must match the ledger date and exact value.
  Even a same-month revision cannot fill an omitted first print.
- Batch 21 requires first prints the month after observation. Its date-only
  CPI availability starts the next UTC day. CFTC availability starts
  strictly after the supplied instant. The unchanged vintage modules expose
  `parse` as their loader, and both adapters call it on the emitted rows.
  No post-cutoff rows are silently truncated.

## Reproduction

The following command shape uses placeholders for separately authorized
local inputs. The new output directory must not already exist.

```sh
python3 -m research.datalake.vintage_ingest \
  --cftc FinFut23.txt --alfred CPIAUCNS.csv \
  --manifest releases.json --manifest-sha256 "$RELEASE_PIN" \
  --opens opens.json --opens-sha256 "$OPENS_PIN" --out new
python3 -m research.campaigns.batch21_vintage_macro_signals --stdin < new/normalized.json
```

Without both price arguments the output contains only `cftc` and `cpi`.
No prices are fabricated. With both supplied, require a closed object
containing `btc_opens` and `etf_opens` validated by Batch 21 itself.
Stage both 0600 files in a private sibling directory, flush and fsync,
then rename the directory in one step. Stdout duplicates `manifest.json`
with the normalized digest, source digests, counts, policy and cutoff.
Evidence remains SUPPLIED_UNVERIFIED. Input caps are 64 MiB per source
and 8 MiB each for the ledger, optional prices and normalized bundle.

## Implementation and verification

- `research/datalake/cftc_tff_adapter.py` checks the CSV and publications.
- `research/datalake/alfred_cpi_adapter.py` validates coverage and extracts originals.
- `research/datalake/vintage_ingest.py` implements the socket-disabled CLI and receipt.
- `research/datalake/test_vintage_ingest.py` exercises invented inputs and both CLIs.
- `docs/specs/FLEET-720.md` records the contract and limitations.

`python3 -m unittest research/datalake/test_vintage_ingest.py research/campaigns/test_batch21_vintage_macro_signals.py`
passed 26 tests. The CLI's emitted bytes drove Batch 21 directly with
invented opens. Both sleeves first entered on March 10 in the synthetic
2023 window. No CPI signal was available on the March 9 release date.
Reordered vintages, altered originals, duplicate keys, omitted evidence,
post-cutoff data, socket attempts and interrupted publication were checked.
