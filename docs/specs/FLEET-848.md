---
ticket: FLEET-848
issue: 711
base: b2b1f78f17bafe9013820349ceff36f029e05b87
scope: Tier 1 offline morning evidence pipeline
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
---

# Morning readiness and unsigned Packet #2

`ops/fleet/morning_pipeline.py` runs the existing offline entry points
in process. It reads only the specified frozen evidence, without service
probes, credential reads, network, accounts, orders or paid calls. A PASS
grants no authorization. The operator still needs an independent decision.

## Invocation

Freeze writers. Supply the [shadow source](FLEET-838.md) and a separate
[synthetic Packet #2 directory](FLEET-835.md) with an independently trusted
manifest SHA-256. Specify the exact whole-second UTC clock externally.
The example uses the fixture clock. Choose a fresh destination under a
private parent, outside each source tree.

```sh
python3 -IS ops/fleet/morning_pipeline.py \
  --shadow-root /private/shadow --packet2-dir /private/packet \
  --manifest-sha256 "$trusted_digest" --as-of-utc 2025-07-03T00:15:00Z \
  --out-dir /private/morning-001
```

To require [ER20](FLEET-846.md), append both
`--er20-dir /private/forward --mode fixed` or use `--mode invvol`.
Supply the three original matching-mode forward receipts there.
Omitting both flags explicitly records NOT_RUN. A partial request,
bad receipt or different baseline holds the whole chain.

## What the rollup binds

| Stage | SHA-256 over exact bytes under the new directory | Passing condition |
|---|---|---|
| shadow_export | `shadow/bundle_manifest.json` | Exporter seals the named UTC generation. Files, original fingerprints and mtimes match. |
| packet_export | `packet2/packet2-manifest.json` | Exporter validates all four reports. The original manifest matches the external pin and exact UTC clock. |
| readiness | `reports/readiness.json` | Fresh READINESS_PASS matches the separately pinned readiness bytes including LF. |
| er20 | `reports/er20.json` | ALIGNED at UTC midnight of the same day, with both reference hashes equal to the matching sealed shadow receipts. |
| packet2 | `reports/owner-decision-packet2.json` | PASS, unsigned, activation false, with the original pin, all four report digests and common clock intact. |

The exporter runs twice. The readiness CLI receives the staged shadow
tree, the exact staged rehearsal summary and the explicit clock via
`main(argv, now=...)`. Prepare the independently pinned readiness with
that same canonical serializer and rehearsal. Even whitespace drift holds.
No input or pin is regenerated. The optional audit reads a private copy
of the selected trio in `forward/`. The final packet CLI reads the
unaltered five-file staged packet directory. Its Markdown is checked
in the original gate evaluation order.

Only owned 0700 evidence directories and owned single-link regular
0600 files are admitted. Directory walks and bounded file opens use
`O_NOFOLLOW`. The pipeline rechecks evidence identities through
publication. Repeat runs with the same frozen source and clock in fresh
destinations produce identical bytes. The shadow manifest includes
source device, inode and modification times, so copying a source into a
new directory can change its digest.

## Output and failure handling

The command prints compact sorted JSON plus LF. Within a new private
tree it publishes `morning.md` and then `morning.json` via private
temporary files, file fsync, rename and directory fsync. Treat JSON as
the final seal. Never consume an interrupted tree or a prior run's output.
Exit 0 requires PASS. Exit 1 prints HOLD even when unsafe arguments or
publication failures prevent writing a rollup. A stage failure stops the
chain. Required stages without successful evidence remain HOLD. A null
digest means no verified output was available. A readiness mismatch
retains the fresh digest for comparison. The top-level verdict includes
integrity and publication checks after the individual stages.

A synthetic rollup, formatted for readability, follows.

```json
{
  "schema": "gelt.morning.pipeline.v1",
  "as_of_utc": "2025-07-03T00:15:00Z",
  "verdict": "PASS",
  "failed_stage": null,
  "er20_mode": null,
  "activation": false,
  "signoff": "UNSIGNED",
  "route": "ROUTE_SHADOW_ONLY",
  "status": "NOT_QUALIFIED",
  "tier3_locked": true,
  "stages": {
    "shadow_export": {"verdict":"PASS","sha256":"bbf11b3e8af79f3c215aec0504d84dd5f5a9ed977303d321e982e687250e9506"},
    "packet_export": {"verdict":"PASS","sha256":"122f53ee7c89d80e5252f83b1076286d367148f5b5becf3a7ea4c1d14116d6de"},
    "readiness": {"verdict":"PASS","sha256":"1cf4ab076eeb7fdd91487a3b8ed23d3bd44404ee50d1fbbb18756e6fda5e52c5"},
    "er20": {"verdict":"NOT_RUN","sha256":null},
    "packet2": {"verdict":"PASS","sha256":"c60f12ab0b95a3f4a2f42692436b6398c9943130d29949001133e4d88f0a6971"}
  }
}
```

## Verification

`ops/fleet/test_morning_pipeline.py` passed 13 focused tests on disposable
synthetic evidence. Two same-date chains passed separately and held
when mixed. Independently ALIGNED trios with a changed v1 or capped
receipt held in both modes. Tests also covered exact byte reproduction,
failed stages, missing and unsafe paths, stale ledger timestamps,
late mutation and failed final rename. The fleet discovery suite passed
148 tests and Paper discovery passed 61. No reader changed.
`healthcheck.py` remains 1,000 lines. This evidence and the contract
are recorded in `docs/specs/FLEET-848.md`.

```sh
python3 -m unittest ops.fleet.test_morning_pipeline -v
python3 -m unittest discover -s ops/fleet -p 'test_*.py' -v
python3 -m unittest discover -s ops/paper -p 'test_*.py' -v
python3 scripts/diff_guard.py "$base" "$head"
```
