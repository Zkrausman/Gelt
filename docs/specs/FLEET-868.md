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
a substitute healthcheck and a recorded HTTP exchange. This spec records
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
0700. Symlinks and multiply linked input files are rejected. For a disposable
`--apply` drill, supply two additional caller-owned, single-link regular
files under the fixture root. Both must be present before the swap.

- `healthcheck.py` (0700) is a trusted synthetic Python stand-in for the
  fleet healthcheck. It receives only the fixture root and a minimal
  environment. See the test for a working example.
- `cobalt.json` (0600) contains the simulated loopback request and response.
  The URL identifies the fixture. The helper never opens a socket.

```json
{"method":"GET","url":"http://127.0.0.1:8090/api/state","status":200,
 "body":{"build_version":"v1.2.3-rc.2+linux","git_commit":"abc123def456"}}
```

## Invariants and receipts

- An exclusive directory lock serializes cooperating drills. The helper
  requires an exact SemVer pin (optional leading v) and an exact 7–40
  character lowercase hexadecimal commit as emitted by `internal/buildinfo`.
  A shorter prefix of the reported commit fails.
- Apply verifies the staged copy on the same filesystem, hard-links the
  original to `gelt-shadow-fleet.previous` beside the executable outside
  `state/`, then atomically replaces the executable. An existing backup
  blocks the drill. A successful swap retains the backup.
- The fixture `healthcheck.py --shadow-root FIXTURE` must exit zero and
  report `healthy: true`. Then the injected `GET /api/state` exchange
  must match the fixed loopback URL and HTTP 200 with exact top-level
  `build_version` and `git_commit` in the response body. This drill cannot
  attest to a running service.
- JSON stdout identifies status and phase. Only `dry_run` and `upgraded`
  succeed. `rejected` precedes installation. A failed swap or check returns
  nonzero with `rolled_back` after restoring the original name and inode.
  On `rollback_failed`, stop and preserve the named backup for recovery.
  Exception classes are reported without child output or response bodies.
  Atomic rename protects readers from partial copies. Process death and
  power loss require separate recovery.

## Evidence

`python3 -m unittest ops/fleet/test_upgrade_shadow_binary.py` passed
10 tests. They check original bytes, inode, permissions and unchanged
fixture state across failures, including a missing destination during
healthcheck and an injected restore error with the backup retained.

`python3 -B -m unittest discover -s ops/fleet` passed all 160 tests.
