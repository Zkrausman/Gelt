---
ticket: FLEET-932
issue: https://github.com/Zkrausman/Gelt/issues/867
base: 9a474a450535b5b10d8c9c793af0760ca3084b94
scope: Tier 1 offline Batch 21 vintage evidence seal
evidence: synthetic
tier3_locked: true
holdout_materialized: false
cutoff_utc: "2025-09-11T00:00:00Z"
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
activation: false
---

# Batch 21 release timing and CSV provenance

## Evidence boundary

The runner checks supplied release records against pinned files. It
cannot establish provider authenticity, historical coverage, returns
or qualification. The [Batch 21 readiness report](../research/batch21-vintage-macro-readiness.md)
contains no historical inputs. DOL v1 accepts synthetic releases only.
Every seal keeps `historical_verified: false`, including packets whose
other three sources have the label `SUPPLIED_UNVERIFIED`.

## Prepare one local packet

Use an explicit staging directory outside the lake. Supply exactly
`index.json` and the following eleven regular, single-link files.
Obtain the lowercase SHA-256 of the original index bytes independently.
A checksum calculated from an untrusted packet cannot authenticate it.

| Files | Contract |
| --- | --- |
| `cftc.csv`, `alfred.csv` | [FLEET-720](FLEET-720.md) CSV columns only, one printable record per line. Include header, no blank lines. Standard CME Bitcoin 133741, 5 BTC only. CPIAUCNS only. |
| `cftc.csv.json`, `alfred.csv.json` | [FLEET-923](FLEET-923.md) stdout from `gelt-qualify -audit-vintage-csv` for each original stream. |
| `releases.json` | Independent `gelt.vintage.releases.v1` CFTC publication and CPI first-print ledger with both CSV digests. |
| `normalized.json`, `manifest.json` | Exact no-opens output pair from `research.datalake.vintage_ingest` using the three preceding source files (two CSVs and the release ledger). |
| `sloos.json`, `sloos-receipt.json` | [FLEET-882](FLEET-882.md) survey v1 and its default readiness receipt. |
| `dol.json`, `dol-receipt.json` | `gelt.dol.claims.vintage.v1` and the default `dol_claims_vintage.evaluate` result. Both weekly series must be first prints at publication. |

Use the repository ledger encoder for normalized JSON and evaluation
receipts. The runner reproduces the ingest, survey and claims receipts.
For CSVs it checks the accepted schema, full digest, byte count, record
spans and one-based field coordinates against the unmodified bytes.
These describe structure only. The separate release ledger must match
the original values. Every source observation, revision and publication
must precede the cutoff. No price panels or optional as-of overrides.

The index is a closed JSON object. Supply exactly these keys.

| Key | Value |
| --- | --- |
| `schema` | `gelt.batch21.vintage.index.v1` |
| `tier3_locked`, `holdout_materialized` | Boolean true and false respectively |
| `cutoff_utc` | `2025-09-11T00:00:00Z` (exclusive) |
| `evidence` | `SYNTHETIC` or `SUPPLIED_UNVERIFIED` for CFTC, ALFRED and SLOOS. DOL is always synthetic. |
| `inputs_sha256` | Exactly the eleven filenames mapped to lowercase SHA-256 digests over complete file bytes. |
| `clocks` | Exactly `cftc`, `alfred`, `sloos` and `dol`. Each has one nonempty array in normalized release order. |

Each clock object contains only `known_at` and `effective_from` in UTC
with Z and at most six fractional digits. Require
`known_at <= effective_from < 2025-09-11T00:00:00Z`. Match every
`known_at` to its CFTC publication, SLOOS initial release or paired
DOL publication. For date-only ALFRED first prints use the following
UTC midnight. This conservative availability bound makes no intraday
claim. Equality in this seal does not change any strategy's stricter
decision rule.

## Run and verify

```sh
python3 -IS ops/fleet/batch21_vintage_seal.py --evidence-dir "$inputs" --index-sha256 "$pin" --out-dir "$out"
python3 -IS ops/fleet/batch21_vintage_seal.py --evidence-dir "$inputs" --index-sha256 "$pin" --verify-dir "$out"
```

Use a separate existing directory. Creation is exclusive, mode 0600.
Omit both mode flags for stdout. The file `batch21-vintage.seal.json`
contains `receipt` and its SHA-256 over sorted compact UTF-8 JSON with
one LF, as in `research.factory.ledger.encode`. Verification rebuilds
the full envelope and compares exact bytes. Exit 0 means success, 1
means evidence or I/O refusal and 2 means invalid invocation.

## Changed files and checks

- `ops/fleet/batch21_vintage_seal.py` implements the generator and verifier.
- `ops/fleet/test_batch21_vintage_seal.py` builds synthetic packets and
  tests causal ties, cutoff boundaries, digest and schema mutations,
  CSV positions, file safety and rehashed forgeries.
- `docs/specs/FLEET-932.md` records the contract and evidence.

Ten seal tests and 38 upstream ingestion, survey and claims tests passed.
Focused ordinary and race Go tests for `^TestVintageCSV` passed in
`pkg/data` and `cmd/gelt-qualify`. With the test packet's CSV receipts
replaced by actual compiled FLEET-923 stdout, isolated CLI generation
and verification passed. Synthetic index SHA-256
`58ffd9837c1a9b75005f545c9f48e35361350270e9b32f11d225189ed33609c6`
produced file SHA-256
`173f928e0568a7b83e159ed3c9ab45d6839996f55cfa6485d577c5ab0a6de5ec`.
No real data, holdout, network, credentials, orders or spending were
used in these runs. No historical seal was issued.
