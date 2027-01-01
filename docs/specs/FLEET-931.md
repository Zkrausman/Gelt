---
ticket: FLEET-931
issue: https://github.com/Zkrausman/Gelt/issues/866
base: 7a271bf4624638410b668ee1348ec4f3c7361674
scope: Tier 1 offline M6 evidence seal
tier3_locked: true
holdout_materialized: false
options_live_unlock_usd: "2500.00"
unproven_single_stock_backtests: 0
activation: false
---

# M6 equities and T-Bill carry evidence seal

## Inputs and limits

Use a directory containing exactly these four regular, single-link files.
The v1 allowlist pins producer bytes including the final LF. A different
run, changed number, extra key, duplicate field or added timestamp cannot
pass by supplying a new checksum. A future receipt change requires review
of the source contract and a new pin.

| File | Evidence | SHA-256 |
| --- | --- | --- |
| `m6-datalake-audit.json` | [FLEET-920](FLEET-920.md) healthy two-dataset CLI summary | `5a9e7e45db3e352ea0df2b6b2d21e10b9fcbe12502aadffabe60a7947d4cd321` |
| `batch51-tbill-carry.json` | [FLEET-913](FLEET-913.md) historical, 36 rows | `ff6f67ef6f57edcef513e428293778355a4727a30abc05891899eaa369fc5fb2` |
| `batch52-gics11-rotation.json` | [FLEET-914](FLEET-914.md) historical, 24 rows | `b1c5083cc95e799fe8743e5977883f424e96f2d657bf10fd9dc4804c240d2a8d` |
| `fleet-915.json` | [FLEET-915](FLEET-915.md) synthetic example, selected defensive diversion | `d634d84b35b0a867db9cea9a29b5fdf725ecf07e3b5de7d812e0bf8e5792b8ee` |

The audit must report all seven checks in order for both ETF panels.
It emits no manifest identifiers. Identical summaries can come from
different valid lakes, including synthetic ones. Supply the matching
private offline M6 directory in addition to the receipts. Both generation
and verification authenticate the two nested manifests against the
historical batch pins before opening any bars. The seal reruns the
FLEET-920 checks on those panels, compares the complete summary and
records the two verified manifest hashes under the audit source.
Neither mode enumerates the lake root. Missing local proof fails closed.

The two historical reports in `docs/research/` preserve their original
tape and manifest digests. Both cover the 2022 stress and Train+Val
windows through 2025-09-10. Batch 52 reports the exclusive boundary
1757548800 UTC directly. Batch 51 relies on the frozen FLEET-913
receipt and its pinned T-Bill manifest
`06fd9d3d026a09182eef3c055311526c27a8257ce276f29d09f6154225260e96`.
Both producers require 1,288 aligned pre-cutoff ETF sessions. The four
fixed hypotheses per batch cover ETFs, cash and the Batch 51 crypto
controls. No single-stock strategy or extra receipt is admitted.
The synthetic comparison adds no historical results. The options lock
is a fixed seal policy. Nothing here grants qualification or activation.

## Usage

Stage copies of both historical JSON files, the saved audit stdout and
the stdout of `gelt-lifecycle -cross-sleeve-carry` on the exact FLEET-915
example under the names above. Do not reserialize. Set `$lake` to an
existing private directory with the two FLEET-920 Train+Val children.
Use a separate existing output directory or omit the output and
verification flags to print the seal to stdout.

```sh
python3 -IS ops/fleet/m6_carry_seal.py --lake-dir "$lake" --evidence-dir "$inputs" --out-dir "$out"
python3 -IS ops/fleet/m6_carry_seal.py --lake-dir "$lake" --evidence-dir "$inputs" --verify-dir "$out"
```

The writer creates `m6-equities-tbill-carry.seal.json` exclusively with
mode 0600. The envelope contains `receipt` and its lowercase `sha256`
over sorted compact UTF-8 JSON without LF. The whole envelope ends in
one LF. Verification rechecks every input and compares the entire
regenerated envelope byte for byte. Exit 0 signals success, 1 indicates
refusal and 2 indicates invalid arguments. No network, credentials,
orders, paid services or external packages are needed by the seal.

## Files and verification

- `ops/fleet/m6_carry_seal.py` implements generation and verification.
- `ops/fleet/test_m6_carry_seal.py` exercises the isolated CLI, actual
  audit on synthetic datasets, captured synthetic comparison, historical
  pins, framing, file guards and rehashed forgeries.
- `docs/specs/FLEET-931.md` records the evidence boundary and usage.

Eight seal tests and nine audit tests passed. The compiled synthetic
comparison reproduced the FLEET-915 pin. Two synthetic lakes produced
byte-identical healthy summaries despite different manifest hashes.
The isolated CLI refused to join synthetic panels to the historical
receipts. Generation and verification passed with synthetic batch pins
substituted inside the test process only. No real seal was issued.
Focused ordinary and race tests matching `^Test(CrossSleeve|GICS11|TBill)`
passed in lifecycle, portfolio, barbell500 and qualify. No historical
replay or real lake audit was performed.
