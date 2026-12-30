---
ticket: FLEET-898
issue: 801
base: a04e47589e825d27e28a38d6ecae76a02924ec33
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
shadow_only: true
owner_btc_floor: "0.000207247"
holdout_accessed: false
---

# Offline shadow release check

Compare a frozen synthetic export with independently trusted release pins.
Run once per generation, using the corresponding expected build before and
after a simulated change. A pass covers the supplied evidence only. It grants
no deployment, activation, order or spending authority. The reader never
probes a service, runs the rollback file, replaces a binary or updates state.

## Reproduce a passing check

Run from the checkout root. The setup creates a disposable directory and
an inert byte string with an executable mode. The last command reads them.

```sh
root=$(mktemp -d)
python3 -B -c 'from ops.fleet.test_shadow_release_check import publish
from pathlib import Path
import sys
publish(Path(sys.argv[1]))' "$root"
printf 'synthetic-rollback' > "$root/previous"
chmod 755 "$root/previous"
python3 -IS ops/fleet/shadow_release_check.py --state-dir "$root" \
  --expected-version v1.2.3-rc.2+linux@abc123def456 \
  --as-of-utc 2025-07-06T12:00:00Z --rollback-bin "$root/previous" \
  --rollback-sha256 e5235116c529af3c0e63e789c593c7dbd5c5e9a8075af0cc5bcb68c54985fbc7
```

The example verifies 12 checks, both stamps, the July 3 early close and
the previous artifact's digest. Replace the expected revision with
`def456abc123` to reproduce a version match with a commit mismatch.

## Inputs

Use dedicated private Linux fixture directories (0700) and owner-only,
single-link regular evidence files (0600). All path components refuse
symlinks. The reader checks file identities again before output and rejects
extra entries, duplicate keys, sensitive fields and unknown nested fields.
Keep fixtures separate from host state, credentials and sealed data.

- `healthcheck.json` (64 KiB) supplies the [all-clocks shape](FLEET-885.md).
  The release profile requires exactly 12 Boolean checks. Eleven are
  `disk_ok`, `books_conserved`, `cobalt_inputs`, `shadow_only`, `etf_forward`,
  `options_snapshots`, `env_permissions`, `barbell_forward`, `options_audit`,
  `options_observed_at` and `options_ledger`. The twelfth is
  `options_calibration` when the companion is present. Otherwise it is one
  of `etf_lowvol`, `cobalt_bench` or `barbell_lifecycle`. The aggregate and
  clock statuses must agree with the checks. The two barbell states must
  be known states. A health pass cannot reset a breaker
  or establish strategy performance.
- `cobalt_state.json` (4 KiB) is a projection with exactly `build_version`,
  `git_commit`, `tier3_locked: true`, `activation: false` and
  `shadow_only: true`. The three locks must be literal Booleans.
  `--expected-version` accepts SemVer (optional v, up to 128 characters)
  or the [morning brief](FLEET-885.md) form `TAG@COMMIT`. An independent
  `--expected-commit` can accompany a bare tag. Use only one source for
  the pin. Both stamps compare exactly, including build metadata and
  all 7–40 lowercase hexadecimal revision digits. A bare tag alone leaves
  `commit_matches` null and fails.
- `observed-at.txt` (32 KiB) supplies 1–256 distinct synthetic
  `<sha256>.json=<UTC RFC3339Nano>` observations. Each must fall within
  NYSE hours and at or before the decision clock. Freeze that clock with
  `--as-of-utc` for replay. The default uses UTC now. The latest observed
  day must equal the [last completed NYSE session](FLEET-886.md) including
  holidays and early closes. Unpinned sessions fail closed. File times
  never supply freshness, even when calibration is absent.
- Optional `options.calibration.json` (16 KiB with terminal LF) uses the
  [calibration companion](FLEET-860.md) schema and arithmetic checks from
  the morning brief. Its `input_sha256` must match the observation lines
  sorted by time with a final LF. This checks the binding to that clock.
  It cannot authenticate the export, verify the underlying audit digest
  or reprice snapshots without the source material.
- Optional `--rollback-bin` names a nonempty single-link regular file up to
  128 MiB in the same or another private directory. The caller must own
  the file and have owner execute permission. Modes 0700 and 0755 qualify.
  Special bits and group or world write permission fail the check.
  Without an independent `--rollback-sha256` the reader checks metadata,
  reports `unverified` and fails. Supply the prior artifact's trusted
  64-character lowercase hexadecimal SHA-256 to compare bytes. A digest
  match proves byte equality only. Executability on the target host and
  successful recovery remain untested.

## Output and verification

Canonical JSON on stdout reports the locks, check count and failures,
stamp comparisons, clock, latest and required sessions, freshness,
calibration binding and rollback status. Exit 0 requires `passed: true`.
Exit 1 covers failed or unverified comparisons. Invalid evidence exits 1
and usage errors exit 2 with a generic diagnostic and no partial report.

Only `ops/fleet/shadow_release_check.py`, `ops/fleet/test_shadow_release_check.py`
and `docs/specs/FLEET-898.md` change. All 42 tests passed on synthetic
fixtures. The isolated CLI returned 0 with matching pins and 1 for both
the wrong and missing revision. The fixture suite covers exact stamp
drift, missing pins, contradictory health, lock types, changed publications,
rewritten stale files, digest mismatches and an inert rollback check.

```sh
python3 -m unittest ops/fleet/test_shadow_release_check.py ops/fleet/test_morning_brief.py ops/fleet/test_upgrade_shadow_binary.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
git diff --check "$(git merge-base origin/master HEAD)" HEAD
```
