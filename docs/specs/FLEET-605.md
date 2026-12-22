---
ticket: FLEET-605
status: held
scope: offline functional tests only
base: f45c63827050d87060c4bbcfe9427bacd7d88382
---

# Offline input and delivery checks

**Hold for partial coverage.** These tests omit sandbox bypass attempts,
dynamic or obfuscated imports, exploit reproduction, arbitrary code execution
and network access. They establish no runtime isolation guarantee.

- `research/sandbox/test_adversarial_sandbox.py` exercises the review CLI
  on ordinary syntax errors and malformed notebook documents in temporary
  directories. Detached AST metadata checks static name classification.
  No fixture is run.
- `research/paper2agent/test_edge_cases.py` substitutes a one-file synthetic
  inventory and matching test pin for each test. It checks missing or changed
  data, malformed source commit claims, duplicate and incomplete manifest
  fields, identical archive and receipt bytes across two builds, and recovered
  fixture bytes. Claim coverage is limited to the delivery manifest. No real
  package artifacts, model outputs or scientific claims are validated.
- `docs/specs/FLEET-605.md` records the scope and results. Production code,
  workflows, existing tests and the shipping inventory are unchanged.

## Verification

```sh
python3 -m unittest research/sandbox/test_adversarial_sandbox.py research/paper2agent/test_edge_cases.py
python3 -S -m unittest discover -s research/paper2agent -p test_edge_cases.py
```

With sockets disabled, the combined command passed 10 tests and repeated
successfully with site packages disabled. Standalone discovery passed the
six delivery tests. These checks exercise the stdlib functions directly,
without invoking the version-specific delivery CLI.
