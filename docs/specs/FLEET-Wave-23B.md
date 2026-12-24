---
title: "Wave 23B — Cutoff-safe native volume and Batch 26B CMF28"
pillar: A
base: aa762b58cc6e449ca83a289979284d9f7cf860f5
status: NOT_QUALIFIED
readiness: AWAITING_CUTOFF_SAFE_OBJECTS
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
activation: false
---

## Source boundary

Only the explicit `raw-coinbase` and `raw-alpaca` roots under
`/home/zack/.local/share/gelt-datalake/` are selected. The extractor
checks the source manifest digests pinned by Batch 7, exact provider
and feed, daily timeframe, symbol and calendar metadata. It validates
every required partition before opening the objects directory. The
campaign preflights both venues before staging either. No discovery,
parent catalog, alternate provider, data download or date override.

The required inclusive open is 1677974400 and the exclusive end is
1757548800. Require minimum, maximum, start, end and count to establish
exact coverage of those 921 UTC days. A spanning or unproven object
cannot be read even for a checksum. The current sources span the cutoff.
An owner-provisioned separate export and approval of its new paths and
pins are needed before a real run. Do not truncate or replace the caches.

For an eligible partition, read only a private single-link object by
its verified digest, without following links. Check SHA-256 before
decoding numbers as exact decimals. Require consecutive timestamps,
valid OHLC and positive native volume. Preserve exact decimal strings
in a canonical `gelt.crypto.native-volume.v1` envelope. Use the existing
Batch 26 projector and verify the read-back against that envelope.

The staging parent `~/.local/state/gelt-research-staging/` must be private
0700. A new `volume-cmf28-<venue>-<digest prefix>` directory contains
0600 content-addressed objects, envelope and manifest. A repeated
publication validates the original bytes without repairing or replacing
anything. Only aggregate receipts may leave staging.

## Comparison protocol

- Compare BTC/USD and ETH/USD separately by venue. Test all six Coinbase
  symbols as a separate sensitivity. Do not add Alpaca altcoins. Reuse
  Batch 26's 28-day scores ending at t−2, ranked plans and exact fill
  replay. Use its unweighted and price-only controls and the original
  55/20 breakout with a strict 4% volatility ceiling. Each standalone
  sleeve has $225 including entry fees, a $150 gross minimum, 40 or
  50 bp per side and zero or one extra day of lag. Reconstruct daily
  open marks from funded fills and reconcile terminal cash.
- Combine each venue's two-coin CMF28 or VolCap sleeve with the same
  `macro6_lowvol_60` plan. Batch 25's reader uses only the pinned
  `trainval-macro-etf-6-1d` prefix. Charge 25 bp crypto and 5 bp ETF
  per side at 1× and double both at 2×. Delay each leg by zero or one
  of its own sessions. Start flat on Sunday, March 5, 2023.
- Keep $50 separate. Compare fixed $225/$225 to Batch 23's bounded
  $150–$300 inverse-volatility split. Use 20 prior daily returns from
  the matched fixed control for both strategies. Reuse the funding,
  whole-cent cap, drawdown freeze, trim, floor and transfer rules.
- Track exact Fraction peak, trough and recovery episodes. H counts
  entries at or below $425 and P counts entries at or beyond 15%
  drawdown. Preserve the full audit path and report a latched replay
  that liquidates at each market's next open. Never spend the owner's
  0.000207247 BTC floor. No orders or runtime changes.

## Files and verification

`research/datalake/raw_volume_extract.py` and its test module cover
custody, integrity and publication. `research/campaigns/batch26b_cmf28_real_volume.py`
and its test module cover the grid and account behavior. The
[report](../research/batch26b-cmf28-real-volume.md), its JSON receipt,
the hypothesis ledger and this spec record the outcome.

```sh
python3 -m unittest research/datalake/test_raw_volume_extract.py research/campaigns/test_batch26b_cmf28_real_volume.py research/datalake/test_crypto_volume_projection.py research/campaigns/test_batch26_cmf28_readiness.py
python3 -m research.datalake.raw_volume_extract --root /home/zack/.local/share/gelt-datalake/raw-coinbase
python3 -m research.datalake.raw_volume_extract --root /home/zack/.local/share/gelt-datalake/raw-alpaca
python3 -m research.campaigns.batch26b_cmf28_real_volume
```

All 31 tests passed, including an exact receipt check after 919 funded
rotations that exceed Python's 4,300-digit integer conversion limit.
Both extractor commands and the campaign exited 1
with the explicit cutoff refusal. A separate full-length synthetic run
exercised the complete grid in 9.78 seconds with invented inputs only.
It did not supply historical evidence.
