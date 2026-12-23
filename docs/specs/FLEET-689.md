---
ticket: FLEET-689
base: de68cbe0e5c736426ed58eba0c3f4275487f8cff
scope: synthetic Train+Val intake
status: NOT_QUALIFIED
tier3_locked: true
---

# Offline hypothesis cards

`research/agent_discover/intake_cards.py` adds an independent standard-library
prefilter. Its only inputs are synthetic bytes on stdin and a new output
directory name. It never invokes discovery, factory scoring, registration,
market data, account APIs or promotion. No real cards or market files were used.
The other changes are `research/agent_discover/test_intake_cards.py` and this report.

## Interface

Run `python3 -m research.agent_discover.intake_cards --out NEW_DIR` with
a JSON object, JSON array or one JSON object per line on stdin. Supply one
to three cards, at most 32 KiB canonical UTF-8 each and 96 KiB total.
One rejection, including a repeated canonical packet, rejects the whole run
before directory creation. Duplicate keys, floating point, nonfinite numbers,
negative zero and extra fields fail. Existing directories are never reused.

Each card has the following closed fields. See the synthetic `card()` fixture
for a complete example.

- `asset_class` is crypto or etf. `as_of` is YYYY-MM-DD before 2025-09-11.
  Use printable ASCII and year-first numeric dates throughout. The guard
  checks compact and separated calendar dates in rationale, primitive names
  and citations, including percent-decoded URLs. ISO week dates are rejected.
  This is a syntax check and cannot infer dates from arbitrary prose.
- `rationale` is nonblank and `citations` is a nonempty list of HTTPS URLs.
  Citation syntax is checked offline. No claim is made about source contents.
- `packet` uses the factory v5.1 shape, with one or two slots and unique
  symbols. Optional `requires` lists additional unavailable primitives.
  Missing operations and Macro-6 ETF requests go to `missing_primitives.jsonl`.
  v5.1 compiles crypto only. No substitute packet is scored.
- `entry_cents` is the per-slot notional before fees. Require at least
  15000 crypto or 10000 ETF and fit all slots including stressed entry fees
  in $450 after the $50 reserve. Integer `turnover_year` ranges from zero
  through 30 crypto trips or 60 ETF switches.
- Integer `net_bps_2x` must equal `gross_bps` less twice both side costs.
  Use the factory small-account assumptions of 15 + 25 bps for crypto
  and 5 + 5 for ETF. Require at least 150 net crypto bps or positive ETF
  net bps. These are declared per-trip estimates, without performance evidence.

## Identity and history

Reject frozen feature names before routing gaps. The local registry covers
Batch 3 signals, 4 ensemble legs, 5 detector/control, 6 v5.2 features,
7–10 rotations, channels and barbell, 11 defensive/trend, 12–13 pullback
and hedges, 14 defensive ETFs and 15 regime crypto. Batch 5 added no trading
strategy. Underscores are ignored in historical names. Where the v5.1 shape
lacks parameters such as a separate channel exit, the filter conservatively
blocks the matching family and entry window. Novel names are not proof of
novel economics. Unsupported names cannot enter executable proposals.

Within a run, the factory ledger SHA-256 of the sorted-symbol packet
identifies the rule independently of costs, story and sources. Output is
ordered by that ID. Stdout reports `proposal_ids` in file order because
`generator.intake` rejects extra ID fields in `proposals.jsonl`. The factory
requires at least three rows. Smaller outputs remain unsubmitted, without
padding. A gap receipt includes rule and proposal hashes, citations and
missing names. Only use results from a successful exit.

## Verification

- Eight focused tests pass with socket creation and DNS disabled.
  `python3 -m unittest discover -s research/agent_discover` passed 21 tests.
  `python3 -m unittest research/factory/test_factory.py` passed 31.
- A synthetic CLI run with one crypto and one ETF card emitted one proposal
  and one gap, with locked status. Three compiled rows round-tripped through
  factory intake with identical rule IDs. No API spend or activation.
