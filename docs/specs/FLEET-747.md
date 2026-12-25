---
ticket: FLEET-747
title: Offline barbell manifest comparisons
base: 5b4c4db8c9e68c66da673d56a5691f3921d4b0f2
risk: routine
scope: Train+Val
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Run a comparison

From the checkout root, use a trusted local build of
[the evaluator](FLEET-737.md) and an empty private output directory.

```sh
python3 -B -m research.agent_discover.manifest_runner \
  --gelt-qualify-bin "$bin" --manifest-dir "$candidates" \
  --etf-tape "$etf" --crypto-tape "$crypto" --out "$window" \
  --timeout-seconds 60
```

`research/agent_discover/manifest_runner.py` accepts a dedicated directory
of candidate JSON files or the published hash directory from
[digest intake](FLEET-743.md). In a digest, the queue and receipt must
agree on every candidate pin. Supply isolated, authorized tapes only.
The runner cannot verify provenance. Never point it at a data lake,
overlapping catalog or sealed partition.

Before the first subprocess, the runner validates all candidate documents,
optional tape hashes and both shared session arrays. Every manifest must
explicitly set `split` to `trainval`. Each timestamp must
be an integer before 1757548800 UTC. It passes private snapshots in
filename order to `-barbell-manifest` with a per-candidate timeout.
The compiled binary owns strategy execution, calendar checks and gates.

## Read the results

`$window/results/` contains the raw evaluator reports, a Markdown table and
`leaderboard.json` matching stdout. Each row binds its manifest and report
hashes. At 2× costs, sort by net return descending, maximum drawdown
ascending, distinct breaker dates ascending, then filename. Net return is
final equity divided by $500 minus one. A simultaneous floor and peak
breach counts once for ranking. The two episode counts remain separate.
JSON uses exact reduced fraction strings. Markdown shows percentages to
six places, rounding ties to even.

Exit 0 means every candidate was evaluated and passed the replay gates.
A complete FAIL report participates in ranking and makes the batch exit 1.
Invalid inputs or malformed success reports return 2. Other child failures
propagate their exit code. A timeout returns 124. These failures publish
no comparison. No result grants qualification, access to owner BTC or
trading authority.

## Verification

`research/agent_discover/test_manifest_runner.py` uses an invented local
executable. Run the following checks from the repository root.

```sh
python3 -B -m unittest research.agent_discover.test_manifest_runner research.agent_discover.test_manifest_bridge
python3 -B scripts/diff_guard.py origin/master HEAD
```

All 21 focused tests passed. With the merged binary and synthetic tapes,
two runs of all five digest candidates produced byte-identical files.
Three flat-price reference runs returned FAIL in one exit-1 batch.
This spec and the two Python files are the entire change.
