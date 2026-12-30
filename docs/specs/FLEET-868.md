---
ticket: FLEET-868
issue: https://github.com/Zkrausman/Gelt/issues/746
base: 5a449229954e72a2942827ea5c3e47626eceb31d
scope: Offline shadow binary upgrade and rollback drill
tier3_locked: true
holdout_accessed: false
---

# Shadow binary upgrade drill

`ops/fleet/upgrade_shadow_binary.py` exercises a single Linux fixture.
`ops/fleet/test_upgrade_shadow_binary.py` supplies synthetic executables,
a substitute healthcheck and a socket-free HTTP double. This spec records
the contract and evidence. No deployment, restart or broker access is involved.

## Usage

Run the complete offline drill from the checkout root with
`python3 -m unittest ops/fleet/test_upgrade_shadow_binary.py`.

For a prepared fixture, use the following read-only preflight. Omitting
`--dry-run` has the same effect. The example assumes a trusted executable
that only prints its stamp when given `-version`. The helper executes it
even during preflight. The stamp is a metadata check, not authentication
or a sandbox for untrusted code.

```sh
python3 -IS ops/fleet/upgrade_shadow_binary.py \
  --fixture-root /tmp/gelt-upgrade-example \
  --expected-version v1.2.3-rc.2+linux --expected-commit abc123def456 --dry-run
```

Use a fresh, quiescent, owner-only `/tmp/gelt-upgrade-*` directory with
a synthetic `state/` directory and two executable files, `candidate` and
`gelt-shadow-fleet`. All four entries must be owned by the caller and mode
0700. Symlinks and multiply linked input files are rejected. Only use
`--apply --cobalt-port PORT` in a disposable drill with a controlled
loopback fixture (49152–65535). The helper never starts a listener or a
service. A stale process reporting a different build triggers rollback.

## Invariants and receipts

- An exclusive directory lock serializes cooperating drills. The helper
  requires an exact SemVer pin (optional leading v) and an exact 7–40
  character lowercase hexadecimal commit as emitted by `internal/buildinfo`.
  A shorter prefix of the reported commit fails.
- Apply verifies the staged copy on the same filesystem, hard-links the
  original to `gelt-shadow-fleet.previous` beside the executable outside
  `state/`, then atomically replaces the executable. An existing backup
  blocks the drill. A successful swap retains the backup.
- The sibling `healthcheck.py --shadow-root FIXTURE` must exit zero and
  report `healthy: true`. Only then must `GET /api/state` on 127.0.0.1
  return HTTP 200 with matching top-level `build_version` and `git_commit`.
  The request follows no redirects and uses no environment proxies.
- JSON stdout identifies status and phase. Only `dry_run` and `upgraded`
  succeed. `rejected` precedes installation. A failed swap or check returns
  nonzero with `rolled_back` after restoring the original name and inode.
  On `rollback_failed`, stop and preserve the named backup for recovery.
  Exception classes are reported without child output or response bodies.
  Atomic rename protects readers from partial copies. Process death and
  power loss require separate recovery.

## Evidence

`python3 -m unittest ops/fleet/test_upgrade_shadow_binary.py` passed
9 tests. They check original bytes, inode, permissions and unchanged
fixture state across failures, including a missing destination during
healthcheck and an injected restore error with the backup retained.

`python3 -B -m unittest discover -s ops/fleet` passed all 159 tests.
