---
ticket: FLEET-743
title: Offline barbell manifests and duplicate screening
base: 9debd29367a8ef7a1e708785531d3479994286af
scope: Synthetic intake and Train+Val manifest validation
risk: routine
target_loc: 600-1200
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Intake

Run `python3 -B -m research.agent_discover --ingest-digest --out "$window"`
with an absolute, empty private window. A card array or an object with just
`cards` retains the [existing queue format](FLEET-724.md). To request replay
comparisons, add a `manifests` array beside the one to three cards. For
example, one element can be

```json
{
  "candidate": "lowvol-invvol",
  "etf_variant": "macro6_lowvol_60",
  "crypto_variant": "volcap_55_20",
  "allocator": "invvol",
  "enforce_breaker": true
}
```

The five supported combinations are frozen. Macro6 120d takes Donchian or
VolCap with fixed funding. Macro6 LowVol takes VolCap with fixed, InvVol or
SPYScale funding. Each tuple and each candidate ID may appear once per
window. Breaker mode is explicit. Optional `etf_tape_sha256` and
`crypto_tape_sha256` pins identify raw bytes. Intake never opens a tape.

## Files and guarantees

- `research/agent_discover/manifest_bridge.py` emits canonical
  `gelt.barbell.candidate.v1` JSON with a final newline. It pins
  `trainval`, `"425.00"`, `"0.15"` and integer tiers `[1, 2, 3]`.
  Equivalent decimal strings and hex case normalize before hashing.
- `digest_pipeline.py` publishes each `barbell-<sha256>.json` under the
  existing queue hash, with a filename-to-hash map in both queue and
  receipt. All files share one private directory rename. The evaluator
  takes each file directly with `-barbell-manifest`. Replay references
  never replace cards, add factory trials, clear gaps or grant promotion.
  The receipt's `emitted` count still refers to strategies.
- `intake_cards.py` reads one bounded, no-follow snapshot of the
  [ledger](../research/HYPOTHESIS_LEDGER.md) per window. Active,
  superseded and rejected batches all count as prior work. The table
  contributes explicit code identifiers and single-token rule titles
  containing a digit or underscore. Curated aliases cover descriptive
  titles. Missing registered batches or ambiguous rows block intake.
  [Batch 26B](../research/batch26b-cmf28-real-volume.md) rejected CMF28
  against VolCap in 12/12 standalone and 16/16 combined comparisons with
  13/16 versus 0/16 breaker trips. Daily CMF at window 28 is the same rule.
- The matching `test_manifest_bridge.py`, `test_digest_pipeline.py` and
  `test_intake_cards.py` cover schema boundaries, synthetic status tables,
  private CLI publication, duplicate rejection and unchanged trial counts.
  This spec records the contract and evidence.

## Verification

```sh
python3 -B -m unittest research.agent_discover.test_manifest_bridge research.agent_discover.test_digest_pipeline research.agent_discover.test_intake_cards research.agent_discover.test_discover
python3 -B scripts/diff_guard.py origin/master HEAD
```

The 60 Python tests passed, including duplicate checks for the evaluator’s
`macro6_120d` and `volcap_55_20` names. A temporary Go build overlay used the reviewed
[FLEET-737 draft](https://github.com/Zkrausman/Gelt/pull/539) at
`aac5ccac4b1d44d78a2e70abd758ff451c0a70ba`. Both modes across all five
CLI-generated manifests returned EVALUATED on invented tapes. All ten
reports matched manifest and tape hashes, with three stress tiers and
the shadow locks intact. One added whitespace byte in a pinned tape
produced exit 2. This checks interoperability with that exact draft.
The evaluator ships separately. No market data, orders or owner BTC
participated.
