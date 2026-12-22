---
ticket: FLEET-612
scope: synthetic offline research tests
base: de2411affa520a4be0898971046b5e62c4d48502
---

# Corpus, evaluation and stress boundaries

- `research/corpus/test_adversarial.py` adds four tests. Repeated discovery
  preserves identity. Version aliases keep the earliest inserted record.
  A shared title alone leaves papers distinct. Invalid trace lines leave
  stage and audit history intact. An empty mocked Atom page ends the sweep.
  Tied blocker counts sort by name.
- `research/evals/test_adversarial.py` adds four tests. Invented refusal
  labels exercise malformed or missing fields and stable grading after
  reordering traces. Prompt lint reports prohibited objectives. Regression
  checks use strict comparisons, including a one-step floating-point drop
  from 1, one additional violation and loss of prompt scanning. There is
  no separate statistical significance threshold in this API.
- `research/stress/test_adversarial.py` adds four tests. Scenario lengths
  are fixed, so empty and one-bar boundaries use generated slices with
  the lake inspector. Flash lows fall 30% and recover at close. Outages
  leave six missing hours. Repeating a seed restores identical JSON bytes.
- `docs/specs/research-corpus-evals-stress-tests.md` records this evidence.
  No production changes. Tests use in-memory SQLite, synthetic metadata,
  temporary files and a mocked page source.

## Verification

```sh
python3 -m unittest research/corpus/test_adversarial.py research/evals/test_adversarial.py research/stress/test_adversarial.py
```

Review of `ca3bde8` found that socket blocking depended on the external
runner. Each test module now also guards socket construction, connection
creation and address lookup. Guard installation and cleanup were checked
without making network requests.

All 12 tests passed with sockets disabled, exit 0. A second run with
`PYTHONHASHSEED=612 python3 -S -m unittest -v` and the same paths passed
all 12 without site packages.
