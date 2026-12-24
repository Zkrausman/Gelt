# Batch 21 · Release-vintage readiness

**NOT_QUALIFIED · AWAITING_POINT_IN_TIME_DATA**
**ROUTE_SHADOW_ONLY · tier3_locked: true**

No historical returns, drawdowns, trips or breaker counts are available.
The runner has only been exercised with invented inputs. See the
[normalized input contract](../specs/FLEET-713.md) and [exact hurdles](batch21-vintage-macro-readiness.json).

## What evidence is missing?

- **BTC.** Original leveraged-money long, short and open interest counts
  plus the actual UTC publication instant of each weekly report. The
  report date alone cannot establish availability. At alternate Friday
  UTC opens, buy or hold only for a positive change in net share.
  A missing pair or stale signal requires cash. Cap $225, floor $150,
  at most 30 trips per rolling year.
- **GLD and XLE.** Original monthly CPIAUCNS prints, release dates and
  explicit first-print provenance for both YoY pairs. Never substitute a
  revision or act on the release date. Hold equal entry dollars while YoY
  is at least 4% and exceeds YoY three months earlier. Missing or stale
  evidence means cash. Cap $225 total, floor $100 per leg, at most
  60 individual leg switches per rolling year.
- Both need ordered, approved open prices strictly before 2025-09-11 UTC.
  No provider request, Holdout observation or historical score is included.

## How much gross return covers friction?

For side cost f and net target t in bp, the required gross price move
in bp is (10000 + t) × (10000 + f) / (10000 − f) − 10000. The entry fee
is inside the cap. Exit fees apply to sale proceeds.

| Sleeve | Cost per side | Net target | Exact gross bp | Approximate gross bp |
|---|---:|---:|---:|---:|
| BTC | 50 bp | 0 bp | 20000/199 | 100.5025 |
| BTC | 50 bp | 150 bp | 50150/199 | 252.0101 |
| ETF | 10 bp | 0 bp | 20000/999 | 20.0200 |
| ETF | 20 bp | 0 bp | 20000/499 | 40.0802 |
| ETF | 30 bp | 0 bp | 60000/997 | 60.1805 |

**253 bp** is the minimum whole-bp BTC gain
that clears the 150 bp net hurdle at 50 bp per side. ETF fee break-even
is approximately **20–60.2 bp** at 2× the 5–15 bp per-side assumptions.
These thresholds measure fee arithmetic only. They provide no evidence
of signal performance or fills.
