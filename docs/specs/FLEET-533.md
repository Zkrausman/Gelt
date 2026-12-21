---
ticket: FLEET-533
scope: offline research data and public historical GET adapter
status: candidate
---

# Market data foundation

Changed files include research/datalake/ (__init__.py, __main__.py, lake.py,
alpaca.py, test_lake.py, fixtures/btc.tape and .gitignore), this spec and
[the schema and operator report](../research/data-lake-report.md).

Only completed UTC intervals can enter a snapshot. Invalid updates leave
the previous catalog in place. Gaps block fold export. No trading, account
access, credentials, paid services, production activation or raw downloads.

Evidence from `python3 -m unittest discover -s research/datalake` covers
mock GET, paging, retry bounds, permanent errors, incremental and repeated
sync, UTC cutoffs, anomalies, rates, deterministic offline CLI reads,
gap refusal and object/catalog damage. No provider availability claim.
