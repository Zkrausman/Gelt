---
ticket: FLEET-855
issue: 720
base: 1fac6218f9264f17bb3223ea2bdc8694262b6f79
scope: Tier 1 offline synthetic evidence verification
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
---

# Stage 2 unsigned evidence gate

**Existing outputs HOLD.** None of the three producers attests a full
revision or the complete lock set. Paper health returns only a boolean
on success. The drill discards the original packet and session files.
Its readiness serialization also differs from the canonical bytes
required by [morning](FLEET-848.md). Producer changes are outside #720.
Never add missing fields, reconstruct originals, substitute HEAD or
derive trusted pins from the files being verified. Only disposable test
fixtures exercise the complete proposed contract.

## Command and result

Freeze writers. Authenticate all three exact-byte SHA-256 pins separately.
Use lowercase hex, absolute paths and a fresh private output location.

```sh
python3 -IS ops/paper/stage2_gate.py \
  --evidence-dir /private/frozen-stage2 \
  --morning-sha256 "$morning_pin" --soak-sha256 "$soak_pin" \
  --healthcheck-sha256 "$healthcheck_pin" --out-dir /private/review-001
```

Exit 0 requires `READY_FOR_OWNER_REVIEW`. Exit 1 means `HOLD`. Gates
show PASS for verified checks, FAIL for rejected evidence and HOLD for
uncompleted checks. Stdout is compact sorted JSON plus LF. The verifier
publishes `stage2-gate.md` then `stage2-gate.json`, rechecking identities
through publication. Unsafe paths, argument errors or failed publication
can leave no usable files. Never reuse partial results. All outcomes
remain unsigned with activation false. No account, service, network,
environment, execution, spend or owner decision is involved.

## Frozen evidence contract

The three pins cover the first three rows. Every file must be owned,
regular, single-link and 0600. Directories and the destination parent
must be owned and 0700. Hidden, additional, linked and holdout paths
are refused. Input names and exception messages never enter the report.

| Relative path | Required evidence |
|---|---|
| `morning/morning.json` | Complete FLEET-848 tree under `morning/`. Every stage binds its actual bytes. Optional ER20 is ALIGNED or explicitly NOT_RUN. |
| `soak.json` | Synthetic drill summary with both original five-session tracks and matching full `git_rev` on each track. |
| `healthcheck.json` | Boolean `healthy` true, exact `morning_sha256`, `soak_sha256` and final healthy session `manifest_sha256`. |
| `adverse/` | Original five [Packet #2](FLEET-835.md) inputs. Readiness and rehearsal match the healthy set in `morning/packet2/` byte for byte. |
| `sessions/<track>/<day>/` | Original opening `publisher.json` ledger, `sleeve-budget.json` seed, `manifest.json`, `receipt.json` and `snapshot.json` only. Use adverse and healthy for June 26, 27, 30 and July 1, 2 of 2025, with ISO dates. |

Each pinned root must include the same nonzero 40-character lowercase
hex `git_rev`, strict `tier3_locked` true, `activation` false and exact
`locks` object below. The original drill also retains `OwnerBTCFloor`.

```json
{"tier3_locked":true,"owner_btc_floor":"0.000207247","etf_cap":"225.00","crypto_cap":"225.00","reserve_cash":"50.00","breaker_usd":"425.00","drift_bps":10}
```

The gate rechecks the frozen shadow publications, options reconciliation,
zero live allocation, `shadow_only` and `options_live_unlock_usd` of
`2500.00`. It re-evaluates both unsigned packets and checks each session,
budget projection and drag tier. The adverse track must show the partial
fill, crash replay, $425 trip and persistent latch on recovery with the
expected soak and drag holds. Healthy must pass with five unique fills.
Both synthetic medians sit at the 10 bps limit. No option unlock follows.

## Files and verification

`ops/paper/stage2_gate.py` implements the gate. `ops/paper/test_stage2_gate.py`
covers clean replay, incomplete producers, mismatched generations, false
controls, redaction, tampering, path safety and interrupted publication.
`ops/paper/RUNBOOK.md` and this spec document operation and limitations.

The scoped Linux suite passed 62 tests with bytecode disabled and Go
1.26.12 offline for the existing synthetic command tests. Two existing
soak injections missed their checkpoints on an earlier run and passed on
rerun. The PR records final source identities, review and diff guard.

```sh
python3 -m unittest ops/paper/test_stage2_gate.py ops/paper/test_paper_ops.py ops/paper/test_soak_drill.py ops/paper/test_decision_packet2.py
python3 scripts/diff_guard.py origin/master HEAD
```
