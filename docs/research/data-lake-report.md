# Historical market data lake

Run from the checkout root on Linux with Python 3.11+ and the standard library.
These are operator commands. Only mocked transport and synthetic inputs were
used for this delivery.

```sh
export GELT_DATA_DIR="$HOME/.gelt/lake"
python3 -m research.datalake sync --start 2021-01-01T00:00:00Z
python3 -m research.datalake sync
python3 -m research.datalake status
python3 -m research.datalake audit
python3 -m research.datalake export-manifest
```

The first command after setting the directory requests BTC/USD, ETH/USD,
SOL/USD, AVAX/USD, LTC/USD and LINK/USD at 1Day and 1Hour. Use repeatable
`--symbol BTC/USD --timeframe 1Day` to narrow both sync commands. Choose a
start per asset if histories begin on different dates. The default local
directory is the ignored `.gelt/lake`. Each command accepts `--dir PATH`.

Sync uses only unauthenticated GET on
`https://data.alpaca.markets/v1beta3/crypto/us/bars`, ascending pages of
up to 10,000 bars with 350 ms pacing. Each page allows four 15-second
attempts within 90 seconds, with exponential jittered waits and Retry-After
on transient HTTP errors. Permanent errors stop immediately. Stderr retains
numeric provider codes only. No credential setup is required.

## Schema 1

A single writer locks the directory and atomically replaces `manifest.json`
after successful validation. Its `sha256` covers the canonical `manifest`
object (sorted compact ASCII JSON plus LF). The payload has `schema_version`
and `series` keyed by SYMBOL:TIMEFRAME or rates. Each entry references
`objects/<sha256>.json` by exact file digest and records source, fetched_at,
count, minimum and maximum. Bars also carry symbol, timeframe, feed and
requested UTC [start,end). Each object is an ordered JSON array of UTC
bar opens t and numeric o,h,l,c,v. Only closed intervals are stored.
The request cutoff is frozen at sync start. Subsequent syncs ignore the
initial start for existing series and request only the tail after the last
stored open. Old objects remain available for pinned exports. Checksums
detect corruption and do not authenticate the producer.

Import a separate rates snapshot with
`python3 -m research.datalake sync --rates bills.csv --source "Treasury fixture v1"`.
Supply a public provenance label and strictly increasing date,yield CSV rows
or a JSON array such as `[{"date":"2020-01-01","yield":0.015}]`.
The rates object stores ISO dates t and annual decimal rate. No holiday
interpolation, assumed publication lag or fold coverage is applied to rates.

## Research use

Read commands verify locally. JSON PASS exits 0. GAP lists missing half-open
UTC ranges including uncovered edges. INVALID identifies malformed series,
CHECKSUM indicates unreadable or damaged content, and REFUSED blocks refresh
of damaged series. Non-PASS results exit 1. Gaps are retained for diagnosis
and prevent export. For historical holes rebuild in a separate directory
with a suitable start and compare audits before switching datasets.
Coverage ends at the last requested cutoff, so an offline PASS makes no
freshness claim. An empty initial response fails the batch.

Export pins all stored series and one chronological split over their common
bar range, rounded inward to the coarsest cadence. For at least five intervals
the cuts are floor(3N/5) and floor(4N/5). Train, validation and untouched
holdout are contiguous [start,end) ranges. Save the export before research
and reuse those exact boundaries and object digests. A later export may move
the cuts. Reserve holdout for final evaluation.

Run `python3 -m unittest discover -s research/datalake` for offline verification.
