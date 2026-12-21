---
ticket: FLEET-564
scope: offline synthetic crypto stress fixtures
activation: false
---

# Synthetic stress tapes

## Usage and files

Run from the repository root with a separate scratch directory.

```sh
d=$(mktemp -d)
python3 -m research.stress --scenario crash --schema shadowfleet --out "$d/crash.json"
python3 -m research.stress --scenario outage --symbol ETH/USD --seed 41 --out "$d/gap.json"
python3 -m research.stress --scenario stale --out "$d/stale.csv"
python3 -m unittest discover -s research/stress
```

- `research/stress/__init__.py` generates tagged bars with a local seeded
  RNG and writes JSON or CSV atomically via the lake writer.
- `research/stress/__main__.py` accepts one scenario and one output path.
- `research/stress/test_stress.py` exercises both profiles and the CLI.
- `docs/specs/FLEET-564.md` defines the fixtures and consumer boundaries.

The defaults are lake JSON or CSV by filename, BTC/USD and seed 564.
ETH/USD is also supported. No market data, system clock, credentials or
network are used. Keep these artifacts separate from real catalogs.

## Scenarios

All timestamps are UTC bar starts from 2020-01-01T00:00:00Z. Each row
has `provenance=synthetic_stress`, scenario, timeframe, phase (before,
event, after), spread_bps, stale and observed_at. The seed varies the
background price and volume paths. A whole-dollar pre-event close anchors
the shocks. Daily series have 180 warmup bars, hourly series 24. Ten
ordinary bars follow each event. Prices are calculated in integer cents.

| Scenario | Planted event |
| --- | --- |
| crash | Next daily open and close halve. Volume falls to 1% of its prior value as a liquidity proxy. |
| bear | 120 falling daily closes in four 30-day legs with larger month-end drops, ending at 20% of the anchor. |
| spread | Ten daily spreads rise from 5 to 50 bp, then normalize. |
| flash | One daily low reaches 70% of the prior close. Open and close equal that prior close. |
| chop | Thirty daily closes alternate between 110% and 90% of the anchor. |
| outage | Omit hourly slots from Jan 2 00:00 through 05:00 UTC inclusive. The lake detects a six-hour gap. |
| stale | Six hourly fixture slots cover the same interval. Each carries the last quoted close as flat OHLC, stale=true, and the previous quote's timestamp and reported volume. |

For stale rows, `t` advances with the fixture clock and `observed_at`
remains frozen. The copied volume is never evidence of new trades.
Exclude stale rows from availability and traded-volume counts. Lake grid
inspection alone cannot detect staleness. Spreads and wicks describe
synthetic inputs only. They imply no fill prices, intrabar ordering,
execution model or strategy results.

## Reader contracts

Lake JSON is a row array with numeric o,h,l,c,v and the UTC field t for
`research.datalake.lake.inspect`. CSV has the same fields, beginning with
symbol,t,o,h,l,c,v. Parse numeric cells before inspection and compare
the stale column to the literal `True` or `False`. This is a tagged
tabular view, with no catalog writes or automatic CSV ingestion.

Shadowfleet JSON is a daily row array with symbol,t,o,h,l,c,v as strings.
`internal/shadowfleet/feed.go` decodes these into Bar and ignores extra
fields. The tape retains its tags but the in-memory Bar does not retain
stress metadata or apply spread costs. Replay accepts only midnight bars
and its CSV reader requires exactly seven columns, leaving no provenance
field. The generator rejects hourly shadowfleet output and all shadowfleet
CSV requests to avoid mislabeling hours or losing tags.

## Evidence

Four offline tests exercise determinism, positive finite OHLCV, the
planted ratios and durations, provenance and timestamp order. Lake
inspection covers both symbols and three seeds per scenario. CLI tests
check JSON and CSV bytes, shadowfleet decimal strings against the reader's
regex, equivalent daily values and refusal without replacing prior files.
Go replay was not executed. No real market behavior was tested.
