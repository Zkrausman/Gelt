---
ticket: FLEET-838
issue: 687
base: 17822286d69cc8ebece2fc1f15f8223562d54616
scope: Tier 1 offline frozen evidence export
tier3_locked: true
activation: false
---

# Freeze a shadow generation

Use an explicit UTC clock and an owned 0700 source. Freeze writers first.
Choose a **new** output directory under a separate owned 0700 parent.
Never publish into a reader's source tree. The example clock matches the
synthetic fixture. The unchanged readiness CLI normally uses wall time.

```sh
python3 -IS ops/fleet/export_evidence_bundle.py --shadow-root /private/shadow \
  --as-of-utc 2025-07-03T00:15:00Z --out-dir /private/frozen
```

The allowlist contains twelve fixed files and every named capture.

| Relative directory | Files |
| --- | --- |
| `state/forward/close-<epoch>/` | `fleet.export.json`, `snapshot.json`, `routes.json` |
| `barbell-forward/` | `barbell.forward.json`, `barbell.invvol.forward.json`, `barbell.cappedcore.forward.json`, `barbell.cappedcore.invvol.forward.json` |
| `barbell-lifecycle/` | `barbell.lifecycle.json`, `barbell.cappedcore.lifecycle.json` |
| `options-audit/` | `options.audit.json`, `observed-at.txt`, `options.ledger.json` |
| `options-snapshots/` | Every `<sha256>.json` in the validated observation clock, including superseded captures |

The epoch is midnight UTC of the supplied day. Never follow or copy
`current`. Require at least two sessions, up to 256 captures, 8 MiB per
capture and 128 MiB total. The 15-file example has three captures over two
dates. Preserve the original bytes and nanosecond mtimes so export cannot
refresh stale evidence. The copied tree must pass [readiness](FLEET-830.md)
at the supplied instant. Later checks can still return HOLD.

The last file, `bundle_manifest.json`, is sorted compact JSON plus LF.
It contains `schema` = `gelt.shadow.bundle.v1`, `as_of_utc` (whole seconds
with Z), and `files`, keyed by relative POSIX path. Each record contains
integer source `st_dev`, `st_ino`, `st_mtime_ns`, `st_size` and lowercase
hex `sha256` over all bytes. Repeating with the same frozen source and
clock reproduces the manifest. Copying to a different source inode changes
its identity. Standard output gives the manifest basename, SHA-256 and
evidence file count excluding the manifest.

## Stage Packet #2 separately

```sh
python3 -IS ops/fleet/export_evidence_bundle.py --packet2-dir /private/reports \
  --manifest-sha256 "$trusted_digest" --out-dir /private/staged
python3 -IS ops/paper/decision_packet2.py --evidence-dir /private/staged \
  --manifest-sha256 "$trusted_digest" --out-dir /private/review
```

Follow [FLEET-835](FLEET-835.md). Supply exactly `readiness.json`,
`rehearsal-summary.json`, `paper-soak-kpi.json`, `barbell-drag.json` and
the independent preparer's `packet2-manifest.json`. Verify the external
pin, policy, clock, four digests and packet checks. Copy the pinned manifest
unchanged last. Never add a sixth file or derive a trusted pin from stdout.
The decision remains unsigned and grants no activation.

## Failure and evidence

`ops/fleet/export_evidence_bundle.py` uses the readers' no-follow directory
walks, owned single-link 0600 regular files, bounded reads, strict JSON and
exact Decimal parsers. It rejects unsafe paths, missing inputs, invalid
wire types, duplicate keys, nonfinite values, failed reader checks and
changes in source identity or bytes. Only allowlisted paths are opened.
Use evidence-only inputs. Credential field checks cannot detect arbitrary
secrets embedded in free text. No account or service access is required.

Files are written privately, synced, read back and renamed. Before sealing,
recheck source and copy, including directory identities. A refused export
exits 1 with a generic diagnostic. An interrupted or failed attempt may
leave private data files. Discard any tree without its verified manifest
and use a fresh destination. Existing destinations are never updated.

`ops/fleet/test_export_evidence_bundle.py` exercises both unchanged CLI
entry points using synthetic temporary trees, with a fixed subprocess clock
for readiness. It checks byte equality, capture coverage, type and path
refusals, independent pinning, mutation and sync failures. Run
`python3 -m unittest discover -s ops/fleet -p 'test_*.py' -v` and
`python3 scripts/diff_guard.py BASE HEAD`. Record exact results in the PR.
