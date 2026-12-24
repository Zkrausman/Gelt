---
ticket: FLEET-724
title: Offline hypothesis digest queue and cumulative trial integrity
status: implemented
pillar: A
risk: routine
base: 814367eed6d60e3bfc0c237bc47b5c0025ef6053
qualification: NOT_QUALIFIED
holdout_materialized: false
tier3_locked: true
evidence: synthetic
---

## Digest contract

Use one empty, absolute, owner-only 0700 directory per intake window. Its
parent must already exist. The CLI can create the leaf. It refuses symlinks,
a second publication, and attempts to mix intake with discovery operations.

```bash
python3 -m research.agent_discover --ingest-digest "$synthetic_digest" --out "$window"
```

Omit the input path or use `-` to read stdin. Supply one UTF-8 JSON array
or an object with only a `cards` array. The limit is 98,304 bytes and one
through three cards. Each card must satisfy the existing
`intake_cards.validate` contract, including the 32 KiB canonical card limit,
strictly pre-2025-09-11 dates, HTTPS citation checks and historical exclusions.
No citation is fetched. ETF and crypto entry minima are $100 and $150.
Annual turnover caps are 60 and 30 respectively. After doubled costs, at
least 1 ETF basis point or 150 crypto basis points must remain.

The packet hash identifies a rule independently of rationale, citations,
economic estimates or missing implementation requirements. Repeated normalized
packets invalidate the whole window. Canonical packet order determines the
queue order. Every validated card counts, including unsupported rules.
The queue preserves missing primitives in `requires`, including
`etf_universe`. The operation performs no scoring, registration or promotion.

## Private publication

A single directory rename publishes the following 0600 files under
`$window/<sha256-of-proposals.json>/`. All hashes cover the exact bytes,
including the canonical newline.

- `proposals.json` pairs proposal rows with evidence in the same order.
  Each evidence record binds the normalized packet hash, date, asset class,
  entry cents, turnover and gross and net basis points.
- `receipt.json` matches stdout and reports proposal IDs, counts, queue hash,
  optional factory-input hash, `NOT_QUALIFIED`, `holdout_materialized: false`,
  `tier3_locked: true` and zero emitted strategies.
- `proposals.jsonl` is present only for three cards. The existing factory
  requires at least three rows. The CLI checks the exact staged bytes with
  `generator.intake` before publication. One- and two-card windows remain
  queues without a runnable factory input.

Linux directory descriptors and an exclusive lock protect publication.
A failure can leave a private `.pending` directory. That window remains
blocked. Consumers must use the named digest directory and verify the pins.
Invalid input or an unavailable window returns exit 2 with a generic blocked
receipt. No filenames or untrusted error text are printed.

## Ledger integrity

A factory batch is identified by its family hash and pinned projection
together. The same rule family can occur on distinct permitted projections.
Packet-only callers without a projection pin use the family hash. A supplied
batch ID is checked in addition to the derived identity. Reuse of either
identifier is refused. Registration validates the positive integer
`trials` against candidates plus unsupported submitted proposals. Unlinked
corpus entries add no trials. The frozen packet-list caller is checked
against its packet count and family hash.

At REGISTER the checkpoint advances `dsr_trials` by the entire reserved
count before scoring. RESULT updates the chain tip without adding trials.
Both ledger envelopes and the registration payload retain their existing
factory.v1 shape for Cobalt. A failed attempt consumes its reservation. Bare reservations without a screen cannot record a screen
result. The existing per-family DSR computation continues to use that
family's own trial count. The cumulative count is a ledger integrity check.

Each fsynced event advances a separate 0600 `<ledger>.head` checkpoint
through atomic replacement. It contains the latest event hash and the ordered
batch IDs with cumulative totals. The next attempt recomputes the entire
chain, batch identities and totals before comparing them to the checkpoint. A missing
or mismatched checkpoint, a valid-prefix rollback including to zero bytes,
or an unresolved registration blocks further attempts. Existing nonempty
ledgers without this metadata fail closed. No automatic migration or reset
is performed. Preserve the ledger and checkpoint together. This local guard
cannot establish history if both files are restored together to an earlier
consistent state or both disappear.

## Files and verification

- `research/agent_discover/__main__.py` dispatches digest intake before any lake access.
- `research/agent_discover/digest_pipeline.py` validates, orders and publishes the queue.
- `research/agent_discover/test_digest_pipeline.py` tests bounds, duplicates, private publication and the factory handoff.
- `research/factory/ledger.py` records and verifies batch reservations and cumulative counts.
- `research/factory/test_factory.py` tests interrupted writes, truncation, duplicate IDs and inconsistent rehashed histories.
- `docs/specs/FLEET-724.md` records this contract and the offline evidence.

```bash
python3 -m unittest research/agent_discover/test_digest_pipeline.py research/agent_discover/test_discover.py research/factory/test_factory.py
```

All 65 requested tests passed. The nine digest tests took 0.048 seconds
in isolation. Another 31 synthetic tests passed across the original intake,
Batch 6 and custodian suites. A separate empty-environment module invocation
produced two representable proposals and one ETF gap with three trials.
The queue hash was `4be5c05ca41cde735370c0588b63a3647bc896684dfecee3eec4c0c3ba04777a`
for the invented `card()`, `etf()` and `variant(window=24)` fixtures. A repeat
invocation was blocked. No real campaign, market data or vendor was used.

The Linux Go 1.26.12 compatibility checks passed, including the unchanged
Cobalt factory reader, full race and standard tests, vet, build and the
new-findings lint gate. Both full Go test runs used `-p 2 -exec 'env -u GOTMPDIR'`
to isolate fixture directories from compiler scratch.

The review regression submitted two scored candidates against one reserved
trial. The corrected result guard rejects that report, retains the single
REGISTER and its count, and blocks the next attempt as unresolved.
