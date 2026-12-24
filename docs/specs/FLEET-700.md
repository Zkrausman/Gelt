---
ticket: FLEET-700
base: 0950d2e10e35af800ffe1466e393430204694307
scope: synthetic offline intake
status: NOT_QUALIFIED
tier3_locked: true
---

# Deduplicate Batch 16 and 17 cards

In `research/agent_discover/intake_cards.py`, extend `HISTORY` with
Batch 16 joint_downside and joint_downside_etf and Batch 17 decorrelation,
spy_decorrelation and momentum20. Include the tested 60-session downside
and 20-session decorrelation suffixes. Reuse underscore removal and the
optional crypto prefix for both packet features and explicit requirements.
Also recognize daily crypto momentum when the 20-session window appears
in the packet instead of the name. Other bare momentum windows and hourly
cards keep their existing route.

Reject matches with `tested signature` before missing-primitive routing.
The CLI rejects the entire batch before creating its output directory.
Unrelated compilable proposals and new missing primitives keep their
separate outputs. No scoring, cost, cutoff, turnover or budget changes.
Only this specification and the intake module and its test changed.

## Verification

All ten tests in `research/agent_discover/test_intake_cards.py` passed with
`python3 -m unittest research.agent_discover.test_intake_cards -v`.
A separate stdin run of `python3 -m research.agent_discover.intake_cards`
rejected six mixed synthetic batches with exit 2 and no output directory.
A novel supported card produced one proposal and a locked NOT_QUALIFIED
receipt. No market data, Holdout access, external calls or orders were
needed for intake or testing.
