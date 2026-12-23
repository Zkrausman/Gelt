---
ticket: FLEET-655
base: 145fd1b30692d0bd7dd2000649ff2f0a932a02e2
scope: offline hourly v5.2 train and validation only
screening: NOT_SCORED
historical_trials_scored: 0
registered_trials: 3
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Batch 6 campaign receipt

**NOT_SCORED.** Both local manifest payloads matched the approved parent
catalog pins. Only catalog metadata and filenames were inspected. For each
venue all six hourly series extend beyond the frozen cutoff. No independently
pinned, physically separate Train+Validation pair and matching approved
brief were available. The custodian's partition command iterates the original
objects even without a holdout destination. Running it on those inputs would
cross the sealed boundary. No historical object was opened or hashed.

| Parent | Catalog SHA-256 | Last hourly timestamp in metadata (UTC) |
| --- | --- | --- |
| Coinbase | 84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761 | 2025-10-24 23:00 |
| Alpaca | 28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7 | 2026-12-22 18:00 |

The primary starts 2023-03-05 UTC. Validation is the half-open interval
from 2024-10-04 to 2025-04-15 UTC. At most 33 of 193 days may be lost.
Current per-symbol gaps, union of incomplete days, usable days, turnover,
side counts, stressed daily net expectancy and venue agreement are all
**unknown**. Earlier BTC-only counts cannot establish six-asset coverage.
There is no empirical cost or turnover rejection. All three packets compile.
Zero missing primitives were identified and no missing_primitives.jsonl
was written. There was no historical score, selection, retry or release.

## Frozen family

- Three trials, family SHA-256 `1fb9022dd44f35af9476260b0c413076000bfd4394ed72eeaa579797777d2de2`
- Ordered canonical proposal JSONL SHA-256 `1eb9f467ff27f40dfb713701be5c20d2f766a1425294eb8af1d9a231de80f27f`

Only hourly v5.2 packets are admitted. Use a 168-hour lookback, 48-hour
ATR, five ATR trail and 75 bps target volatility throughout. The longer
window and wider exits are hypotheses about reducing churn. They provide
no assurance that moves cover the 50 or 100 bps round trip.

1. Regime trend selects one of six leaders under a 150 bps volatility cap.
2. Donchian breakout uses all six assets and the existing channel exit.
3. Ordered ETH/USD to BTC/USD spread reversion requires a three-sigma entry.

The [paper sweep](../research/paper-sweep-gap-report.md) entries
[1](https://arxiv.org/abs/2511.00665) and [9](https://arxiv.org/abs/2109.10662)
are topic references only. A pinned brief must independently approve the
trend and reversion citations. No published performance is attributed to
these rules. No legacy batch, fitting or ranking is run.

## Implementation and evidence

- `research/campaigns/batch6_v52_trainval.py` consumes custodian projections
  and diagnostics using --primary, --overlap, --brief and each corresponding
  -pin flag. It uses agent_discover brief and response validation with the
  explicit frozen batch. It calls factory intake, experiment and screen
  directly because the default agent handoff omits secondary venue inputs.
  The fixed private ignored campaign directory is exclusive per checkout.
  An interrupted registration consumes the attempt. No alternate output
  argument, scheduling, manifest emission or publication exists.
- Require dense Coinbase, the aligned six-symbol Alpaca calendar with at
  most 0.5% absent timestamps in the union and at least 160 clean days
  including adjacent marks and fresh warmup. Factory replay starts flat.
  A separate attribution pass over primary targets sums absolute changes
  from drifted weights including terminal liquidation, cross-checking sides.
  Factory scoring runs once. Costs are 25 bps per side for BTC and ETH and
  50 for the other four, stressed at 1x, 2x and 3x. Report factory gate
  failures and agreement, correlation and stressed means on eligible days.
  Only unsupported intake requirements may produce NOT_REPRESENTABLE.
- `research/campaigns/test_batch6_v52_trainval.py` exercises the CLI with
  sockets disabled, an invented 170-day validation interval, bad pins,
  missing trend approval, warmup and gap edges, drift, liquidation and
  duplicate reservation. An AVAX-only gap leaves exactly 162 clean days
  for every proposal, including the ETH/BTC pair. Synthetic results are
  never empirical evidence.
- `docs/specs/FLEET-655.md` records the blocked campaign and its limits.

```sh
python3 -m research.campaigns.batch6_v52_trainval  # expected exit 2 without pinned inputs
python3 -m unittest research/campaigns/test_batch6_v52_trainval.py
python3 -m unittest discover -s research/factory -p 'test_*.py'
python3 -m unittest discover -s research/agent_discover -p 'test_*.py'
```
