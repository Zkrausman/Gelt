---
ticket: FLEET-620
scope: synthetic offline operations tests
base: dd4c571faab999152ef26d9efa6f1561bec39523
---

# Operations script boundaries

- `ops/fleet/test_healthcheck_edges.py` adds six tests of the in-process
  CLI. Temporary exports and PID files, a frozen UTC clock, and mocked disk
  and process indicators cover exit 0 for a healthy fixture, 1 for missing,
  corrupt or stale input and 2 for invalid arguments. An exactly sufficient
  free-space value passes. No real process state is read.
- `ops/security/test_security_edges.py` adds three tests. The manifest
  script generates fingerprints. It has no verification mode. With both
  Go listings mocked, the test compares the original and changed synthetic
  license fingerprints against independently computed SHA-256 values and
  checks the missing-license error. Blank scanner input and a mocked empty
  archive inventory repeatedly produce exit 0 with no findings.
- `scripts/test_diff_guard_edges.py` adds three tests of the existing
  `added_skip` and `dropped` helpers with inert text. These cover hunk
  boundaries, selector matching and response-body classification.
- `docs/specs/ops-scripts-edge-tests.md` records verification. No production
  scripts, existing tests or workflows changed.

## Verification

```sh
python3 -m unittest ops/fleet/test_healthcheck_edges.py ops/security/test_security_edges.py scripts/test_diff_guard_edges.py
```

All 12 tests passed with sockets disabled, exit 0. Repeating with
`python3 -S -m unittest -v` and the same paths passed all 12 without
site packages. No operational readiness claims follow from these fixtures.
