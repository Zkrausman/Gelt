---
type: Specification
title: Persistent research corpus and arXiv metadata sweep
ticket: FLEET-537
status: offline-tested
activation: false
---

# Scope and files

- `research/corpus/__init__.py` defines the SQLite registry, transitions,
  claim links, fingerprints, extractor contract, dedupe and funnel.
- `research/corpus/sweep.py` parses Atom and pages the public metadata API.
- `research/corpus/__main__.py` exposes the CLI.
- `research/corpus/test_corpus.py` exercises the contracts offline.
- `docs/specs/FLEET-537.md` records the interface and evidence.

## Operation

Use a private working directory for generated data. The default store is
`corpus.sqlite`. Supply `--db PATH` before the subcommand to relocate it.

```sh
python3 -m research.corpus --db /tmp/example.sqlite discover --feed-fixture feed.xml
python3 -m research.corpus --db /tmp/example.sqlite dedupe
python3 -m research.corpus --db /tmp/example.sqlite status
python3 -m research.corpus --db /tmp/example.sqlite export-funnel --out research_funnel.json
```

Only explicit `discover --live-arxiv --max-results N` uses the network
(1–10000 results). It pages q-fin.TR and q-fin.ST in groups of 50.
A single nonblocking exclusive lock on intake's arXiv pacing file covers
every page and retry. Each response reserves at least three seconds and
honors longer Retry-After values across invocations. A page gets three
attempts with exponential backoff and jitter for 429, 5xx and transport
failures, a 36-second page budget and a wall-clock limit per request of
the lesser of 12 seconds and the remaining page budget. A Linux fork
worker covers DNS, connect and read. The parent kills and reaps it on
expiry before retrying or releasing the lock. The worker records status
and Retry-After before reading the body. Unlike the RSS path, this
request must include the API query string.
Non-transient HTTP errors stop immediately. Exhausted pages log their
offset, allow independent pages to proceed and produce a nonzero exit.
Malformed individual records are skipped with a warning. No linked
documents, repositories, prompts or model endpoints are fetched.

## Registry

WAL and SQLite user_version 1. Repeating the same source URL and content
digest fills a missing DOI without replacing a known DOI or resetting the stage. Distinct source identities retain separate records.
Discovery runs dedupe automatically. Rerun dedupe after supplying packets.
Exact URL, DOI, arXiv ID, content hash or strategy matches form connected
components rooted at the earliest inserted paper. An arXiv revision,
query or PDF suffix does not change the canonical arXiv ID.

Use `advance(db, key, stage, ...)` to record one transition. The normal
path is discovered → screened → extracted → compiled → qualified.
Rejection or non-representability can end any nonterminal stage.
SQLite records each transition atomically and rejects audit edits.
Blockers use only the eleven Batch 1/2 tags. Pass the exact JSONL record
bytes including its original terminator as `trace_line` to store its
SHA-256, upstream claim disposition and sanitized error class. A supplied
source URL must match the canonical URL and a supplied PDF hash must
match any known content digest before the transition. Callers
supply the upstream association and remain responsible for verification.

`fingerprints(packet)` accepts intake long-only hourly features, daily
fast/slow pairs and multi-signal n/m packets. The exact key hashes symbol,
timeframe, position and sorted kind/window tuples. The second hash omits
windows for family grouping only. Neither hash represents verified
performance. The offline adapter refuses performance prompts and otherwise
queues extraction with zero paid calls.

## FLEET-538 frozen export

Both status and atomic export use this complete shape. Counts include all
retained records. Stage counts sum to total_count. duplicate_count is a
subset. Each tag counts once per paper, sorted by descending count then
ascending tag. Empty collections use an empty array.

```json
{
  "schema": "gelt.research.funnel.v1",
  "stage_counts": {
    "discovered": 0, "screened": 0, "extracted": 0, "compiled": 0,
    "qualified": 0, "rejected": 0, "not_representable": 0
  },
  "total_count": 0,
  "duplicate_count": 0,
  "top_blockers": [],
  "paid_llm_cost_usd": "0"
}
```

Each top_blockers element is an object such as
`{"tag":"daily_clock","count":1}`. All counts are nonnegative integers.

## Evidence

`PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s research/corpus`
passed thirteen tests including DOI enrichment, rejection of mismatched
trace URLs and content hashes, CLI subprocesses, restart, audit, exact and
family identity, upstream fixture linkage, mocked pacing, exhaustion and
fail-fast HTTP handling. A simulated four-second connection stall exceeded
an injected 0.3-second budget before the fix. The regression now checks
prompt timeout, child reaping, lock reacquisition and successful reuse.
Stalled 429 and 503 bodies retain the 120-second fixture cooldown.
No live sweep, paid calls, local Go checks, deployment
or service changes.
