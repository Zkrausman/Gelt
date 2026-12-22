---
ticket: FLEET-613
scope: offline intake and portfolio tests
base: c43eeeb65e0571aebd5705f04172c32c9f9be258
---

# Intake and portfolio boundaries

- `research/intake/test_edge_cases.py` adds six tests. Malformed packets
  and missing fields fail validation. The emitter CLI produces identical
  canonical bytes for reordered keys at both lookback limits. The daily
  benchmark validator used by intake rejects duplicate and descending days.
  The v4 gate accepts annual turnover of 24 and rejects a fractional excess.
  Repeated unmocked reports agree. A separate test fixes inference outputs
  at and immediately outside the 0.95 and 0.05 cutoffs. The fixed synthetic
  v5 oracle checks its first and last scored hours, initial stop and exact
  fills and fees at 5 and 15 basis points. These are fixture cost endpoints,
  with no claim that the oracle rejects other costs.
- `research/portfolio/test_edge_cases.py` adds four tests. Zero variance
  on either side gives null correlation. Missing close history raises
  KeyError. Exactly ±15% remains chop. An absent regime has zero samples
  and null return, distinct from an observed regime with zero net return.
  Repeated panels preserve 12-place decimal strings and encoded bytes.
- `docs/specs/research-intake-portfolio-tests.md` records the results.
  No production edits, real price data, provider requests or engine runs.

## Verification

```sh
python3 -m unittest research/intake/test_edge_cases.py research/portfolio/test_edge_cases.py
```

All ten tests passed with sockets disabled, exit 0. Reversing module order
with `PYTHONHASHSEED=613 python3 -S -m unittest -v` also passed all ten.
Focused discovery in `research/intake` passed all six intake tests.
