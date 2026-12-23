---
ticket: FLEET-657
base: 13a592e39750178d6f259969e3c8d08088aacb8d
scope: offline adjusted ETF intake and modeled small-account screens
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Adjusted daily ETF fixtures and $500 research profiles

## Data boundary

`research/datalake/alpaca_etf.py` defines a normalized fixture contract.
`research/datalake/lake.py` exposes `store_etf(new_root, schedule, calendar_pin, response)`.
There is no network adapter, crypto sync registration or default location.
The fixed daily basket is IBIT, ETHA, SPY, QQQ, SMH, GLD, TLT and XLE.

Supply an independently pinned calendar with ordered `sessions` and
`closures` arrays of Unix seconds at UTC midnight. These label US session
dates. They are neither execution timestamps nor assertions of availability.
The two lists must partition every weekday from first to last session.
Weekend and declared closure dates have no prices. The fixture author owns
the truth of the calendar and the corporate-action attestation.

The normalized response has exactly `provenance` and `bars`. Provenance
requires source `fixture:alpaca-etf`, feed `synthetic`, timeframe `1d`,
`adjustment="all"` and explicit true booleans for splits, dividends and
total_return. Bars map each symbol to session labels and exact decimal
string o/h/l/c/v fields. Reject incomplete, misordered or extra sessions,
unsupported fields, malformed prices and nonpositive or inconsistent OHLC.
No dividends are added again. Metadata checks cannot independently prove
provider adjustments, point-in-time history or real trading availability.

For N scheduled sessions, validation begins at index floor(3N/5) and
ends before floor(4N/5). Only the prefix before that end is accepted.
No holdout prices, objects or suffix path are required or emitted.
`research/factory/custodian.py` checks the catalog, all eight pins, per-series
and object attestations, then publishes a separate Train+Validation tree.
`research/factory/projection.py` rederives the header from parent metadata
and checks every projected object, even outside a selection. Missing ETF
sessions are fatal. The separate crypto UTC calendars and FLEET-653 exact
gap accounting, restarts and excluded returns remain unchanged.

## Offline invocation

Use only new disposable fixture directories and independently conveyed
pins. The custodian prints the projection pin. The second command needs
only the projection directory and its pin.

```bash
python3 -m research.factory.custodian partition --venue alpaca-etf --timeframe 1d --lake "$SOURCE" --source-sha256 "$SOURCE_PIN" --out-trainval "$TV"
python3 -m research.factory.screener --venue alpaca-etf --lake "$TV" --manifest-sha256 "$TV_PIN" --top-k 2
```

## Model and limits

`research/factory/generator.py` defines separate research metadata for K=1
or 2. Each occupied sleeve has exactly one distinct asset and a fixed
fractional budget of $500/K. Unoccupied slots stay in cash.
`research/factory/screener.py` uses an illustrative fixed 20-session
positive momentum rank with lexical tie breaks. Only earlier closes
inform each modeled open. Retain selected positions without rebalancing.
Liquidate at the final validation open and never enter there. Report the
selection before liquidation. A completed trade spans at least one session
boundary. No modeled fill is evidence of an actual fill.

- ETFs allow 60 switches/year across sleeves. Count a replacement once,
  including cash entries and exits as transitions. Charge 5/10/15 bps each way.
- Coinbase daily spot allows only BTC/USD and ETH/USD, 30 completed round
  trips/year combined and at least 150 bps mean net per trade at 2x.
  Model maker-first entry at 15 bps and emergency taker exit at 25 bps,
  multiplying both by 1, 2 and 3. SOL, AVAX, LINK and LTC stay explicitly
  shadow_research_only. No inference about maker execution is warranted.

Check both annualized turnover using elapsed calendar days between the
first and terminal opens and each rolling 365-day window. Require completed
trades and positive mean net returns at every stress. Each trade's modeled
net ratio is exit/open times (10000 − exit bps)/(10000 + entry bps) minus
one. Compare exact fractions. Display bps rounded down to eight decimals.
These are equal-trade descriptive hurdles, with no compounding, portfolio
return estimate, regulatory conclusion or qualification. The screen always
reports NOT_QUALIFIED and emits no executable manifest. The existing
factory CLI, registered families, default fees, stress and qualification
gates are unchanged. Batch 6 remains NOT_SCORED.

## Verification

`research/datalake/test_alpaca_etf.py`, `research/factory/test_custodian.py`
and `research/factory/test_factory.py` cover invented inputs, re-pinned
downgrades, exact thresholds, rotation, overnight holds and sleeve metadata.
This spec is the tenth changed file.

```bash
python3 -m unittest discover -s research/datalake -p 'test_*.py'
python3 -m unittest discover -s research/factory -p 'test_*.py'
python3 -m unittest research.campaigns.test_batch6_v52_trainval
```

The disposable CLI round trip used 99 scheduled sessions and 79 prefix
rows per asset. After moving the source away, the projection-only screen
reported two modeled round trips, four switches and zero emitted manifests.
No real catalogs, market requests, sealed data, account, paid calls,
promotion or launch were involved.
