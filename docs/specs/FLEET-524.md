---
ticket: FLEET-524
scope: offline public long-only crypto paper intake
profile: crypto-rules/v1
---

# Batch 2 research evidence

The [shortlist](../research/long-only-shortlist-batch2.md) records primary
locations, v2 gaps, exclusions and the coverage shortfall. Nine studies
survived screening, one arXiv and eight supplemental DOI works. No exact
match, replay, paid inference, packet, runtime change or trading authority.

## Files and checks

- `research/intake/public-sweep-batch2.jsonl` contains nine v1 refusals.
  Compared IDs, titles, studies and samples with the 17 entries at
  `c14aae0aca57a31887f3d12338729a589dcb48bc` (#336). The privacy replication
  changes sample and DOI. The Detzel drafts and Putri download variants each
  count once. The six prior lead sets informed screening. No new agent
  sweep was launched.
- `research/intake/harness.py` adds a separate `public-doi-v1` refusal profile.
  Canonical DOI URLs identify works. PDF rows require a SHA-256 and
  public-text rows require a null digest. The original arXiv profile still
  requires versioned IDs, matching URLs, approved subjects and PDF hashes.
  Structural validation does not authenticate publications.
- `research/intake/test_harness.py` checks both batches for canonical
  round trips, duplicate IDs across versions, duplicate titles, and rejection
  of switched identities, missing PDF evidence and invented replay evidence.
  This spec records the offline reproduction command.

From the checkout root the three public-sweep tests passed without downloads,
compiler invocation or network access.

```sh
python3 -I -S -B research/intake/test_harness.py PublicSweep -v
```
