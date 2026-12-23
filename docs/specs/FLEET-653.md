---
ticket: FLEET-653
base: 45c604d4c3ff29a9c3749339ab2a099d08be89ce
scope: offline secondary Train+Validation overlap only
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Bounded secondary overlap gaps

This changes only the Alpaca Train+Validation completeness rule in
[FLEET-646](FLEET-646.md) and [FLEET-639](FLEET-639.md). Coinbase
requires every expected bucket. Any requested separate holdout export
still requires full coverage. Source pins, parent metadata, object hashes,
the independent projection pin, preregistration and the sealed boundary
are unchanged.

## Calendar and evidence

Use the existing first common full UTC coverage day and the primary
validation and end timestamps. The expected count is the length of the
half-open range from aligned start to end at the frame cadence. New
secondary manifests include two fields covered by the projection digest.

- `gap_timestamps` maps every projected symbol to a strictly increasing
  list of missing UTC Unix seconds. Include empty lists for complete assets.
- `missing_buckets` counts distinct timestamps in the union of those lists.
  Require `200 * missing_buckets <= expected_count`. Concurrent outages
  count once. Complete symbols cannot dilute another symbol's missing rate.

The reader checks metadata and verifies the exact complement against the
pinned arrays, including final buckets. It returns observed rows only.
Legacy manifests without either field require dense arrays. Neither field
is allowed on primary projections. Before replay, both pinned projections
must cover the same symbol set even if the proposals use only one asset.
The factory reads no parent objects.

## Comparison

For each proposal, split the secondary book whenever any required symbol
is absent. Restart indicators and positions together. Wait for enough
contiguous closed bars to warm the rule, then start at a UTC midnight.
Exclude incomplete days and any day whose last open-to-open return lacks
the adjacent mark. A missing midnight therefore also removes the preceding
day. Charge entry, drift and exit costs on each retained run at all three
stresses. The exit mark is the next observed **adjacent** open at the end
of a complete day, or the final close at the actual validation boundary.
No decision uses a post-gap price to mark the preceding run.

Match the full primary path by UTC day, selecting the corresponding
within-day signals. The primary family statistics stay on the full
calendar. Agreement excludes joint cash signals. Correlation, stressed
expectancies and side counts use only the retained overlap. Fewer than
160 clean days cannot establish concordance. All other gates still apply.

## Files and verification

- `research/factory/custodian.py` emits the pinned gap evidence.
- `research/factory/projection.py` validates the calendar and observed rows.
- `research/factory/screener.py` replays contiguous runs and aligns dates.
- `research/factory/test_custodian.py` and `research/factory/test_factory.py`
  exercise the CLIs, malformed evidence, cap limits, primary refusal,
  discontinuous prices, cost stress and the 159/160-day boundary.
- `docs/specs/FLEET-653.md` records this contract.

With sockets disabled, the invented six-symbol hourly fixture retained
12,405 of 12,408 expected observations for one symbol. Its affected
candidates compared 167 of 170 validation days. A separate ordered pair
fixture changed prices by a factor of 1,000 across an outage and earned
no return from that discontinuity. Both suites passed locally.

```sh
python3 -m unittest discover -s research/factory -p 'test_*.py'
python3 -m unittest discover -s research/agent_discover -p 'test_*.py'
```

No real cache, mixed source object or sealed holdout was inspected.
No historical discovery score, qualification or release is asserted.
