---
ticket: FLEET-646
base: 93b363695e101e05fbc1d284ba3c738e0c7666e1
scope: offline partition and redacted diagnostics
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Offline custodian

`research/factory/custodian.py` transforms a local catalog into physically
separate exports. Only the custodian should see the mixed lake. Give the
factory the Train+Validation directory and its independently conveyed
manifest pin. Give the researcher only the redacted brief.

## Partition

```sh
python3 -m research.factory.custodian partition \
  --lake "$SOURCE" --source-sha256 "$CATALOG_PIN" --venue coinbase \
  --timeframe 1d --out-trainval "$TRAINVAL" --out-holdout "$SEALED"
```

Use 1d or 1h. The source pin covers the canonical lake manifest payload,
including the full series metadata. Native catalogs must match the existing
projection allowlist. Invented catalogs require synthetic=true, synthetic
feed and fixture:coinbase or fixture:alpaca provenance. Only candle series
are supported. The catalog limit is 1 MiB. Each selected original object
must match its declared SHA-256, count, endpoints and provider metadata.
The limit is 16 MiB and 100,000 rows per original object. Numeric tokens
are parsed as bounded decimal text. Prices are compared as fractions.
No interpolation or missing-bucket repair is performed.

Coinbase requires a common complete UTC midnight window of at least five
days. For D days, validation starts on day floor(3D/5) and holdout on day
floor(4D/5), even for hourly data. All intervals are half-open.
`manifest_sha256` on stdout pins the gelt.train-val.v1 payload. The directory
contains its manifest.json envelope, metadata-only parent.json and one
content-addressed array per distinct projected object. Each projection
has at most 24,000 bars and 8 MiB per symbol.

For a secondary Alpaca export use the Alpaca source and its own pin,
`--venue alpaca --primary "$TRAINVAL" --primary-sha256 "$TV_PIN"`.
The primary is a pinned Coinbase projection. Match its symbols, synthetic
status, timeframe, validation, end and holdout_end. Training starts at the
later of the primary start and the first common full UTC day of coverage.
Require at least 21 warmup bars and gapless coverage through validation.
Longer rules still need their own warmup check. Pass the resulting pin
separately via the factory's existing --alpaca-manifest-sha256 argument.
A gap in this window refuses the export. No real overlap is asserted.

Omit --out-holdout to write no holdout. When requested, require complete
coverage through holdout_end. Only the separate destination receives
tape.json (symbol to holdout OHLC array) and a gelt.custodian-holdout.v1
manifest envelope with tape digest, interval and projection pin. Stdout
includes holdout_manifest_sha256. This storage format cannot supply
FLEET-644's original unsliced objects, independently witnessed KnownAt
records or release commitment. Previously scored Coinbase windows remain
retrospective. No fresh confirmation, scoring or release is authorized.

## Diagnostics

```sh
python3 -m research.factory.custodian diagnostics \
  --lake "$TRAINVAL" --manifest-sha256 "$TV_PIN" \
  --references "$APPROVED_JSON" --references-sha256 "$REF_PIN" \
  --out-diagnostics "$DIAGNOSTICS"
```

Supply an independently approved inline JSON object (at most 16 KiB)
containing paper2agent_sha256 and corpus. Each of 2–32 unique arXiv
abstract URLs has canonical_url and topic (momentum, reversion, trend
or risk). Include both momentum and reversion for the local generator. The
reference pin covers sorted compact UTF-8 JSON plus LF. It binds the
operator's selection. No citation verification or retrieval is performed.

Diagnostics opens only a pinned Coinbase projection via projection.header
and projection.load. Use the final close of each complete UTC day. For
each symbol compute total absolute movement across successive closes.
Directional efficiency is the absolute first-to-last change divided by
that movement (zero for a flat series). Relative movement divides the same
total movement by the sum of preceding closes. Average each metric equally
across symbols using Fraction. These are descriptive labels chosen for
this sidecar, without fitting or validation as trading signals.

- Efficiency at most 1/4 gives range, at least 3/4 gives trend, otherwise mixed.
- Relative movement below 1% gives low, at least 3% gives high, otherwise normal.

Use diagnostics.json as --evidence and the digest in diagnostics.sha256
or stdout evidence_sha256 as --evidence-sha256. The sidecar contains no
bars or holdout dates.

## File boundaries and verification

On Linux supply new, mutually disjoint destination directories outside the
checkout and input trees, with existing trusted parents. The component
walk rejects symlinks and parent traversal. Open directory descriptors
anchor reads and writes. Files are exclusively created in private directories.
A failed write may leave an incomplete directory. Discard incomplete
outputs and require successful exit and the returned pins before use.

`research/factory/test_custodian.py` uses temporary invented inputs and
blocks sockets. It reconstructs original timestamps and OHLC from both
parts, checks exact file sets and pins, tests malformed data and unsafe
paths, and stops the factory at its scoring boundary. Diagnostics still
succeeds after the original lake and sealed export are moved away.

Python 3.14.4 passed 24 factory and 12 discovery tests. A separate synthetic
module CLI run through partition, diagnostics and agent_discover brief
returned gelt.research-brief.v1, TRAIN_VALIDATION, trend and low.

```sh
python3 -m unittest discover -s research/factory -p 'test_*.py'
python3 -m unittest discover -s research/agent_discover -p 'test_*.py'
```

This specification is the third changed file. No consumer changes.
