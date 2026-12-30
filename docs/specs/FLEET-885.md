---
ticket: FLEET-885
issue: 776
base: 67cefb270f92f54b821ddb453791d8d44c8aa825
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
options_live_unlock_usd: "2500.00"
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
holdout_accessed: false
---

# Offline shadow fleet morning brief

The brief summarizes supplied JSON fixtures. It never probes a service,
runs a binary, fetches a tag, reads environment settings or updates the
fixtures. It grants no trading, deployment or spending authority.

## Reproduce the example

Run from the checkout root. The first two commands create a disposable
directory and populate it with invented data. The reader writes only to
stdout. Each invocation produces one complete report.

```sh
root=$(mktemp -d)
python3 -B -c 'from ops.fleet.test_morning_brief import fixture
from pathlib import Path
import sys
fixture(Path(sys.argv[1]))' "$root"
python3 -IS ops/fleet/morning_brief.py --fixture-root "$root" \
  --expected-version v1.2.3-rc.2+linux --expected-commit abc123def456
python3 -IS ops/fleet/morning_brief.py --fixture-root "$root" \
  --expected-version v1.2.3-rc.2+linux@abc123def456 --format markdown
```

- `--fixture-root` selects a private Linux directory. No path defaults
  to the host fleet.
- `--expected-version` accepts a release tag or `TAG@COMMIT`. A bare tag
  requires `--expected-commit` because a tag alone supplies no commit
  evidence offline. Use SemVer with an optional leading v, at most 128
  characters, and a 7–40 character lowercase hexadecimal revision. Both
  stamps must match exactly, including any build suffix and revision length.
- `--format` selects `json` (default) or `markdown`. Invalid or duplicate
  flags, missing pins and rejected inputs exit nonzero without a report.
  A valid brief exits zero even when it reports drift or failed checks.

## Fixture inventory

Use only this inventory, with owner-only 0700 directories and 0600
single-link regular files. The reader rejects symlinks throughout the
path, unexpected entries, duplicate JSON keys, invalid UTF-8 and malformed
JSON. Closed field sets include nested objects and reject credential
fields. Errors omit input values and paths. File and directory identities
are rechecked before rendering.

| Relative path | Required content |
| --- | --- |
| `healthcheck.json` | Shadow health result up to 64 KiB. Supply the complete shadow or all-clocks result described below. |
| `cobalt.json` | Up to 4 KiB. Supply exactly `build_version` and `git_commit` in a JSON object or wrap it in the [synthetic Cobalt exchange](FLEET-868.md). The URL is checked as a literal only. Observed development builds and unknown revisions trigger drift. |
| `barbell-forward/barbell.forward.json` and `barbell-forward/barbell.invvol.forward.json` | Standard fixed and inverse-volatility forward receipts in the compact `gelt.barbell.forward.v1` producer format. |
| `barbell-forward/barbell.cappedcore.forward.json` and `barbell-forward/barbell.cappedcore.invvol.forward.json` | Corresponding capped-core receipts with drawdown episodes. Each of the four forward files is at most 512 KiB. |
| `options-audit/options.calibration.json` | Optional [calibration companion](FLEET-860.md) with final LF, at most 16 KiB. The entire directory may be absent. |

The shadow result requires exactly the Boolean checks `disk_ok`,
`books_conserved`, `cobalt_inputs` and `shadow_only`. All-clocks adds
`etf_forward`, `options_snapshots` and `env_permissions`, plus
`etf_status`, `etf_lowvol_status`, `barbell_status` and `barbell_states`
at the top level. A current or stale barbell requires a corresponding
`barbell_forward` check and matching states. In either format,
`healthy` must equal the conjunction of every supplied check.

All four books must share a generation and history. The reader reuses
the forward, clamp, drawdown, breaker and shadow-lock checks. The synthetic
UTC cutoff must precede 2025-09-11. The brief reports the supplied health
clock statuses without inferring freshness from file times.

## Output

Canonical JSON uses sorted keys, compact separators and a final LF.
Markdown renders the same health, stamp comparisons, four book states,
calibration summary and safety settings in a fixed order.

| JSON field | Meaning |
| --- | --- |
| `schema` | `gelt.morning.brief.v1` |
| `healthcheck` | Validated health result, including each supplied check. |
| `binary` | `expected_version`, `expected_commit`, observed `build_version` and `git_commit`, plus `version_matches` and `commit_matches`. |
| `barbell` | UTC `as_of`, `fixed` and `invvol` states and a `capped_core` map with both modes. States are `active`, `warmup` or `breaker_halted`. |
| `options_calibration` | `status` and, when present, `contract_terms_status` and `roots` for SPY, QQQ and IBIT. Decimal values and ratios remain exact strings, counts are integers and missing measurements are null. |
| `flags` | In order, `UNHEALTHY` for failed fleet checks, `STALE_BINARY` for either stamp mismatch and `BARBELL_INACTIVE` if any book is inactive. The healthy example yields `[]`. |

Missing calibration yields `absent` without adding a failure. A present
companion gets `check_passed`, `check_failed` or `unchecked` from the
supplied health check. The brief validates the companion's shape, locks,
counts, spread ordering and debit arithmetic. It does not independently
reprice captures, verify audit digests or establish session freshness.
Those checks remain in the [calibration pipeline](FLEET-874.md).

Both formats always include `tier3_locked: true`, `activation: false`,
`options_live_unlock_usd: "2500.00"`, `route: "ROUTE_SHADOW_ONLY"` and
`qualification: "NOT_QUALIFIED"`.

## Scope and verification

Only `ops/fleet/morning_brief.py`, `ops/fleet/test_morning_brief.py` and
`docs/specs/FLEET-885.md` change. The 14 tests passed on invented data,
including the isolated CLI, independent version and commit drift, missing
calibration, changed files, symlinks and sensitive fields. The draft PR
records the committed diff checks.

```sh
python3 -m unittest ops/fleet/test_morning_brief.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
git diff --check "$(git merge-base origin/master HEAD)" HEAD
```
