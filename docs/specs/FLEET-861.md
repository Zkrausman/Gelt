---
ticket: FLEET-861
issue: 730
base: 5a449229954e72a2942827ea5c3e47626eceb31d
evidence: offline_mock_transport
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
cutoff_utc: "2025-09-11T00:00:00Z"
holdout_materialized: false
---

# Batch 21 public vintage staging

This change adds an explicit fetch step before [offline ingestion](FLEET-720.md).
No historical archive, credentials, opens or research results are included.
Batch 21 still needs independently verified publication records and separately
pinned prices. Its evidence remains `SUPPLIED_UNVERIFIED`.

## Evidence and public requests

Supply an independently audited UTF-8 JSON object on stdin and its trusted
SHA-256 separately. The only fields are `cutoff_utc`, `holdout_materialized`,
`cftc_reports` and `cpi_ledger` as defined in FLEET-720. Each report needs
its initial publication instant and original counts. The complete CPI ledger
needs the first date and original value for each month. Obtain these records
independently of the responses. A digest checks identity and cannot establish
that a supplied source was honest. Missing or mismatching evidence fails closed.

- The [CFTC TFF futures-only API](https://dev.socrata.com/foundry/publicreporting.cftc.gov/gpe5-46if)
  uses `GET https://publicreporting.cftc.gov/resource/gpe5-46if.json`. Select
  only attested report dates, in groups of 24, and contract 133741. Require
  the standard CME Bitcoin market, exact dates, leveraged money long and short
  counts and open interest. Reject Micro 133742, duplicates and omissions.
  Preserve actual UTC availability, strictly before an open. The January 7,
  2025 report was delayed until January 13. A Friday rule would be wrong.
  See [CFTC special announcements](https://www.cftc.gov/MarketReports/CommitmentsofTraders/HistoricalSpecialAnnouncements/index.htm).
- Try `GET https://alfred.stlouisfed.org/graph/alfredgraph.csv` for CPIAUCNS,
  with `cosd` and `coed` both set to one month start and `vintage_date` set to
  the independently supplied release date. Require one observation under
  `CPIAUCNS_YYYYMMDD` with matching date and decimal level. The
  [ALFRED guide](https://alfred.stlouisfed.org/help/downloaddata) distinguishes
  as-of values from first releases. The keyless graph route and its wire format
  are unverified. An undated series, login page, unavailable vintage or revised
  value yields `UNAVAILABLE` with no published bundle. No current FRED fallback.
- Every observation, report, publication and vintage must precede
  `2025-09-11T00:00:00Z`. Unknown fields and extra rows fail the entire fetch.
  The [July CPI release](https://www.bls.gov/news.release/archives/cpi_08122025.htm)
  on August 12 anchors the independent test ledger. August CPI was first
  released [September 11 at 12:30 UTC](https://www.bls.gov/schedule/2025/09_sched.htm)
  and is excluded even with a backdated ledger. Date-only CPI is first usable
  on the next UTC day under the existing Batch 21 rule.

The CLI uses direct HTTPS GETs with no redirects, credentials or user-supplied
URL. Each GET has a 45-second budget and at most three 12-second attempts.
Timeouts, interrupted connections and HTTP 408, 429, 500, 502, 503 or 504
can retry the same GET with exponential backoff and jitter. For 429 and 503,
honor a longer `Retry-After` only if the wait and next attempt fit. Otherwise
stop. Authentication, certificate, redirect and validation failures are terminal.
Stderr contains failure metadata and only allowlisted short status messages.
Limits are 512 reports,
120 months and 1 MiB each for stdin and each response. There is no discovery
or reading of existing staged data. Use a new destination under an absolute,
owner-only 0700 parent. Traversal, symlinks, lake/catalog paths and
`SEALED-HOLDOUT-*` are refused. The parent is rechecked after requests.

## Operator handoff

Only after separate data authorization, supply the trusted evidence stream to
the first command. The examples show the interface and were not run online.

```sh
python3 -m research.datalake.vintage_fetch \
  --evidence-sha256 "$EVIDENCE_PIN" --out "$PRIVATE/new"
python3 -m research.datalake.vintage_ingest \
  --cftc "$PRIVATE/new/tff.csv" --alfred "$PRIVATE/new/alfred.json" \
  --manifest "$PRIVATE/new/releases.json" --manifest-sha256 "$MANIFEST_PIN" \
  --opens "$OPENS" --opens-sha256 "$OPENS_PIN" --out "$PRIVATE/normalized"
python3 -m research.campaigns.batch21_vintage_macro_signals --stdin < "$PRIVATE/normalized/normalized.json"
```

The first command prints `MANIFEST_PIN` on success. The 0700 destination
contains 0600 files. Both adapters check the projected CSV and JSON before
publication. The final `gelt.vintage.releases.v1` manifest pins those exact
staged bytes and retains both independent ledgers. Omit both opens arguments
for release-only ingestion.

## Changes and offline checks

- `research/datalake/vintage_fetch.py` implements the GET and staging boundary.
- `research/datalake/test_vintage_fetch.py` mocks HTTPS and checks identity,
  cutoff, malformed inputs, path substitution and interrupted writes.
- `research/datalake/test_vintage_ingest.py` passes staged files to unchanged
  ingest and Batch 21 with synthetic opens. Substituting June's 322.561 for
  July's 323.048 failed even after regenerating the file and manifest pins.
- `docs/specs/FLEET-861.md` records the contract and evidence.

`python3 -m unittest research/datalake/test_vintage_fetch.py research/datalake/test_vintage_ingest.py research/campaigns/test_batch21_vintage_macro_signals.py`
passed 40 tests. `python3 -m unittest discover -s research/datalake` passed 75.
Mock time and transport cover recovery, exhaustion, both forms of `Retry-After`
and refusal of an authentication error even when its body times out.
No vendor requests, data lake access, broker activity or paid calls occurred
in these tests. Live endpoint behavior and historical coverage remain unknown.
