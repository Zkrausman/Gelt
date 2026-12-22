---
ticket: FLEET-639
title: Offline strategy discovery factory
base: 9d9d672e931be5ab9822d74624f215988fc37c0a
scope: retrospective screening only
status: NOT_QUALIFIED
activation: false
---

## Entry point

```sh
python3 -m research.factory run --lake "$TRAIN_VAL" --manifest-sha256 "$PIN" \
  --proposals "$BATCH" --max-candidates 8 --ledger "$EXPERIMENTS" \
  --out-manifests "$INACTIVE" --alpaca-overlap-lake "$OVERLAP"
```

The operator supplies offline files only. No network, subprocess, inference,
scheduling or broker APIs are needed. Exit 0 means the retrospective screen
ran. Exit 2 means blocked or unscored. All outcomes are `NOT_QUALIFIED`.
The CLI never creates or writes the manifest destination. There is no
compatible Go single-shot qualifier. See [run 1](../research/factory-discovery-run1.md)
for the missing real-data projection and qualification boundary.

## Inputs and changed files

- `research/factory/__init__.py` and `__main__.py` provide the package
  and CLI. The ledger and adjacent `missing_primitives.jsonl` must be
  outside both data roots and the manifest destination.
- `generator.py` accepts 3–8 JSONL objects, at most 256 KiB total, with a
  complete `packet`, nonempty `rationale` and nonempty string list
  `citations`. Optional `requires` lists **unimplemented** primitives.
  Optional `corpus_id` links the citation to a nonduplicate paper in an
  immutable, checkpointed `--corpus` SQLite snapshot. The registry stores
  metadata, so no trading rules are inferred from titles. Up to the batch
  limit of additional unrepresentable corpus rows supply gap receipts.
  Omit proposals for the three fixed hypotheses. Malformed packets fail
  closed. Unsupported features and declared missing execution primitives
  produce receipts. Duplicate canonical rules are refused.
- `ledger.py` locks one persistent ledger across validation and scoring,
  checks every hash link and appends a synced REGISTER before reading
  projected bars, then a RESULT tied to the registration. Keep the same
  ledger for every attempt. A dangling registration stops further runs.
  Reserved holdouts cannot be retried by changing output paths or candidates.
  Later Train+Val windows cannot consume earlier sealed dates. This is
  local audit evidence. Deleting, replacing or forking a ledger defeats
  local history, so it cannot establish global single-shot qualification.
- `projection.py` accepts only the physical projection below. It does
  not split mixed data or contain a holdout reader.
- `screener.py` uses the existing v5.1 frame, score, sizing and ATR primitives, the v4 vote oracle
  with v5 session, majority, hourly ATR, hold and cooldown semantics, and
  the existing statistical routines. v5 dated carry is unsupported by
  the shadow consumer. Causal decisions use closed candles and fill at
  the following open. Training warms indicators only. The factory delays selection until the
  first validation open because the intake evaluator trades every frame.
  Validation starts with cash, no holdings, peaks or trailing stops,
  and liquidates at the last validation close.
- `test_factory.py` exercises these boundaries with temporary synthetic
  inputs. Only tests write candidate manifest bytes to temporary files.
  The v1 outer envelope uses one normalized rule and the most expensive
  applicable asset tier. The SHA-256 pin covers all bytes including LF.
- `docs/specs/FLEET-639.md` and `docs/research/factory-discovery-run1.md`
  record the protocol, commands, limitations and evidence.

## Projection contract

An independent data custodian must verify original object hashes and release
only the Train+Val projection. Keep original objects and holdout data outside
the screening workspace. The external pin covers the **projection** manifest
payload. The historical parent catalog hash alone cannot authorize scoring.
Canonical JSON uses sorted keys, UTF-8, compact separators and one final LF.

1. `parent.json` is the canonical original catalog payload without its
   envelope or any bars. Real sources must match the pinned Coinbase or
   Alpaca catalog from run 1, including source, feed, timeframe and symbol.
   Tests use a distinct parent with `synthetic=true`, a synthetic feed and
   `fixture:coinbase` or `fixture:alpaca` source.
2. `manifest.json` contains `manifest` and its `sha256`. The payload
   has `schema="gelt.train-val.v1"`, `venue` (coinbase or alpaca),
   `source_sha256`, `timeframe` (1d or 1h), and UTC midnight Unix seconds
   `start < validation < end < holdout_end`. Coinbase uses the full source
   window and floor(3T/5), floor(4T/5) day boundaries. `source_objects`
   and `trainval` map the same symbols to original and projected object
   SHA-256 values respectively. Optional `overlap_sha256` pins a second
   projection, alternatively supplied by `--alpaca-manifest-sha256`.
3. Each `<projected-sha256>.json` contains one ascending JSON array for
   [start, end), with integer `ts` and decimal strings `o,h,l,c`.
   No gaps, off-grid rows, late bars or extra fields. Maximum 24,000 rows
   and 8 MiB per symbol. Overlap may start later in training but must cover
   the same validation calendar and supply adequate warmup.
4. Optional `roster_sha256` pins another JSON object with sorted unique
   `active_ids`, `start` equal to validation, exclusive `end`, and
   `returns` mapping each active ID to one decimal string per UTC day.
   Roster completeness depends on the independent source attestation.
   An absent, empty, constant or misaligned comparison cannot prove the gate.

## Decision rules

The screen charges absolute changes from drifted weights, including entry
and terminal exit, at one-way floors of 25 bps BTC/ETH and 50 bps for the
other four symbols. Repeat at 2× and 3×. These are specified cost scenarios,
with no claim of measured execution calibration. Daily simple returns drive
the statistical tests. Require positive mean return at all three costs and
at least 15 traded sides. Use the whole registered family for the DSR hurdle
and Bonferroni adjustment. Require DSR ≥ 0.95, adjusted p ≤ 0.05, eight-block
CSCV PBO < 0.50 and both SPA and White RC ≤ 0.05 against cash. Missing
candidates or fewer than 160 validation days suppress family inference.
Require maximum absolute active-roster correlation < 0.50.

As a conservative overlap policy, require the same active symbol set on
at least 80% of opens active on either venue and 1× net daily return
correlation ≥ 0.80, plus 160 days, 15 overlap sides and positive overlap
expectancy at all costs. Shared flat periods do not count as signal matches.
Missing inputs cannot clear a gate. No gate grants trading authority.

## Verification

With sockets disabled, `python3 -m unittest discover -s research/factory`
passed 17 tests on Python 3.14.4 and 3.12.14. The same discovery command
passed 26 data-lake, 20 statistics and 31 campaign tests in their respective
directories. Go vet, build, lint, cached govulncheck and 20 diff-guard
tests passed. No raw data, ledger, SQLite file or generated manifest is
part of the patch.
