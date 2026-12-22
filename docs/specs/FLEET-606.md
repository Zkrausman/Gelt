---
ticket: FLEET-606
scope: offline synthetic edge cases
base: 8b71c7b9eda1073883590f5f48cf86066a8fcaf7
---

# Research edge cases

- `research/robustness/test_edge_cases.py` adds six tests. A one-day
  round trip checks exact proceeds at 0 and 9950 basis points of slippage
  using a temporary test cost grid. The scorer fixes fees at 25 basis
  points, so the tests check that fee on both legs and compare sizing
  immediately below and at the minimum notional. Review of `915dd34`
  identified missing sell-side coverage. At 9991 basis points of slippage
  the sale retains all units. At 9990 it grosses 10 and nets 9.975.
  Empty and short return
  samples exercise the spread function. Missing price history raises
  KeyError. Reordered inputs preserve exact cost results.
- `research/rotation/test_edge_cases.py` adds three tests. Empty, single
  and incomplete universes fail validation. Positive ties rank by symbol
  and retain the same slots. Flat signals leave candidate books in cash.
- `research/monitor/test_edge_cases.py` adds four tests. A flat baseline
  raises ZERO_VARIANCE. A long flat forward series reports that limitation
  with null interval bounds. Nonfinite observations are rejected. At the
  inclusive slippage threshold, repeated reports agree on the first watch
  day, trigger and serialized output.
- `docs/specs/FLEET-606.md` records verification. All inputs are invented.
  Production behavior and configured costs are unchanged.

## Verification

```sh
python3 -m unittest research/robustness/test_edge_cases.py research/rotation/test_edge_cases.py research/monitor/test_edge_cases.py
```

All 13 tests passed with sockets disabled, exit 0. Repeating the command
with `python3 -S` also passed all 13 tests without site packages.
