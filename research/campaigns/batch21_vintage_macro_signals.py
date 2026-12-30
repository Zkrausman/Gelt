"""Batch 21. Readiness by default, optional normalized Train+Val bundle on stdin."""
from dataclasses import dataclass
from datetime import date, datetime, time, timedelta
from fractions import Fraction as F
import json
import sys

from research.datalake import vintage_alfred_cpi as cpi
from research.datalake import vintage_cftc as cftc

require = cftc.require
POLICY = dict(status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", tier3_locked=True,
              scope="Train+Val", end_exclusive="2025-09-11T00:00:00Z")
STANDARD_CODE = "133741"
STANDARD_SIZE = "5"
BTC = ("BTC",)
ETF = ("GLD", "XLE")
CAP = F(225)
ANCHOR = date(2023, 3, 10)  # Fixed Friday, independent of bundle start.
YEAR = timedelta(days=365)
MAX_BYTES = 8 << 20


def gross_bps(side_bp, target_bp=0):
    """Return on price required for a net return on fee-inclusive entry cash."""
    return (10000+target_bp)*F(10000+side_bp, 10000-side_bp)-10000


def readiness():
    return dict(**POLICY, readiness="AWAITING_POINT_IN_TIME_DATA", historical_results=None,
                inputs_loaded=False, holdout_accessed=False,
                btc=dict(cap_usd=225, floor_usd=150, max_trips_365d=30, side_bp=50,
                         first_friday_phase=ANCHOR.isoformat(), net_target_bp=150,
                         zero_net_gross_bp=str(gross_bps(50)),
                         target_gross_bp=str(gross_bps(50, 150)),
                         minimum_whole_gross_bp=-(-gross_bps(50, 150)//1),
                         required_fields=sorted(cftc.FIELDS)),
                etf=dict(cap_usd=225, floor_per_leg_usd=100, max_leg_switches_365d=60,
                         weights={"GLD": "1/2", "XLE": "1/2"}, required_fields=sorted(cpi.FIELDS),
                         zero_net_gross_bp={str(f): str(gross_bps(f)) for f in (10, 20, 30)}))


def markdown(report):
    btc = report["btc"]
    etf = report["etf"]["zero_net_gross_bp"]
    return f"""# Batch 21 · Release-vintage readiness

**{report['status']} · {report['readiness']}**
**{report['route']} · tier3_locked: true**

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
| BTC | 50 bp | 0 bp | {btc['zero_net_gross_bp']} | 100.5025 |
| BTC | 50 bp | 150 bp | {btc['target_gross_bp']} | 252.0101 |
| ETF | 10 bp | 0 bp | {etf['10']} | 20.0200 |
| ETF | 20 bp | 0 bp | {etf['20']} | 40.0802 |
| ETF | 30 bp | 0 bp | {etf['30']} | 60.1805 |

**{btc['minimum_whole_gross_bp']} bp** is the minimum whole-bp BTC gain
that clears the 150 bp net hurdle at 50 bp per side. ETF fee break-even
is approximately **20–60.2 bp** at 2× the 5–15 bp per-side assumptions.
These thresholds measure fee arithmetic only. They provide no evidence
of signal performance or fills.
"""


@dataclass(frozen=True)
class Open:
    at: datetime
    prices: tuple[F, ...]


def opens(rows, symbols):
    require(type(rows) is list and 2 <= len(rows) <= 10000, "open count")
    result = []
    for row in rows:
        require(type(row) is dict and row.keys() == {"open_utc", *symbols}, "open schema")
        at = cftc.utc(row["open_utc"])
        if symbols == BTC:
            require(at.time() == time(0), "UTC open")
        else:
            require(at.weekday() < 5 and at.time() in (time(13, 30), time(14, 30)), "ETF open")
        if result:
            days = (at.date()-result[-1].at.date()).days
            require(1 <= days <= (1 if symbols == BTC else 4), "open order or gap")
        result.append(Open(at, tuple(cftc.positive_decimal(row[s]) for s in symbols)))
    return result


def scheduled(day):
    return (day-ANCHOR).days % 14 == 0


def exposure(records, releases, symbols):
    """None denotes missing, stale or incomplete evidence, never an instruction to hold."""
    targets = []
    active = False
    for record in records:
        if symbols == BTC:
            delta = releases.delta(record.at)
            if delta is None:
                active = False
            elif scheduled(record.at.date()):
                active = delta > 0
        else:
            signal = releases.as_of(record.at)
            active = signal is not None and signal.inflation_gate
        targets.append(active)
    return targets


def simulate(records, targets, symbols, side_bp):
    """Independent long-only sleeve, equal entry dollars and no interim rebalancing."""
    require(len(records) == len(targets) >= 2 and symbols in (BTC, ETF), "simulation")
    rate = F(side_bp, 10000)
    floor = 150 if symbols == BTC else 100
    cash = peak = CAP
    fee_total = max_dd = F(0)
    units = ()
    trades, recent = [], []
    blocked = 0
    max_turnover = 0
    for i, (record, target) in enumerate(zip(records, targets, strict=True)):
        at, prices = record.at, record.prices
        recent = [t for t in recent if at-t < YEAR]
        # The final recorded open liquidates the book and cannot initiate a trip.
        wanted = target and i != len(records)-1
        gross = sum((q*p for q, p in zip(units, prices)), F(0))
        before = cash+gross
        action = None
        charge = F(0)
        if units and not wanted:
            charge = gross*rate
            cash += gross-charge
            units = ()
            action = "exit"
            if symbols == ETF:
                recent.extend([at]*len(symbols))
        elif not units and wanted:
            per_leg = min(cash, CAP)/(len(symbols)*(1+rate))
            # Reserve capacity for both ETF exits. Never block liquidation.
            capacity = len(recent) < 30 if symbols == BTC else len(recent)+2*len(symbols) <= 60
            if per_leg < floor or not capacity:
                blocked += 1
            else:
                units = tuple(per_leg/p for p in prices)
                gross = per_leg*len(symbols)
                charge = gross*rate
                cash -= gross+charge
                action = "enter"
                recent.extend([at]*len(symbols))
        mark = cash+sum((q*p for q, p in zip(units, prices)), F(0))
        require(mark+charge == before and cash >= 0 and mark > 0, "ledger imbalance")
        if action:
            trades.append(dict(at=at.isoformat(), action=action, gross_usd=str(gross),
                               fee_usd=str(charge), cash_usd=str(cash)))
        max_turnover = max(max_turnover, len(recent))
        fee_total += charge
        peak = max(peak, mark)
        max_dd = max(max_dd, 1-mark/peak)
    require(not units and len(trades) % 2 == 0 and max_turnover <= (30 if symbols == BTC else 60),
            "unclosed book or excessive turnover")
    return dict(symbols=list(symbols), side_bp=side_bp, start=records[0].at.isoformat(),
                end=records[-1].at.isoformat(), final_usd=str(cash), fees_usd=str(fee_total),
                net_return=str(cash/CAP-1), max_drawdown=str(max_dd), blocked_opens=blocked,
                trips=len(trades)//2, max_turnover_365d=max_turnover, trades=trades)


def validated(bundle):
    """Check the entire bundle before computing shares or omitting any quarter."""
    arrays = {"cftc", "cpi", "btc_opens", "etf_opens"}
    require(type(bundle) is dict and bundle.keys() == arrays | {"cutoff_utc", "holdout_materialized"}
            and bundle["cutoff_utc"] == POLICY["end_exclusive"]
            and bundle["holdout_materialized"] is False
            and all(type(bundle[k]) is list for k in arrays), "bundle")
    for row in bundle["cftc"]:
        require(type(row) is dict and row.keys() == cftc.FIELDS | {"contract_code", "contract_size_btc"}
                and row["contract_code"] == STANDARD_CODE and row["contract_size_btc"] == STANDARD_SIZE
                and row["market"] == "BTC", "standard CME Bitcoin only")
    positions = cftc.parse({k: row[k] for k in cftc.FIELDS} for row in bundle["cftc"])
    prints = cpi.parse(bundle["cpi"])
    return opens(bundle["btc_opens"], BTC), positions, opens(bundle["etf_opens"], ETF), prints


def quarter(day):
    return f"{day.year:04d}-Q{(day.month-1)//3+1}"


def panel(records, releases, symbols, omitted):
    if omitted is None:
        return records, exposure(records, releases, symbols)
    # Purge both reference periods and publication clocks from the omitted quarter.
    if symbols == BTC:
        releases = cftc.Positioning(tuple(
            r for r in releases.releases
            if omitted not in (quarter(r.report_date), quarter(r.published_utc))))
    else:
        releases = cpi.Vintages(tuple(
            r for r in releases.observations
            if omitted not in (quarter(date(r.period//12, r.period%12+1, 1)), quarter(r.realtime_start))))
    before = [r for r in records if quarter(r.at) < omitted]
    after = [r for r in records if quarter(r.at) > omitted]
    require(len(before)+len(after) >= 2, "insufficient retained opens")
    targets = exposure(before, releases, symbols)
    if before:
        targets[-1] = False  # Liquidate before the gap. Preserve cash and rolling limits.
    return before+after, targets+exposure(after, releases, symbols)


def scores(btc, positions, etf, prints, omitted=None, tiers=(1, 2, 3)):
    btc, btc_targets = panel(btc, positions, BTC, omitted)
    etf, etf_targets = panel(etf, prints, ETF, omitted)
    return {f"{m}x": dict(btc=simulate(btc, btc_targets, BTC, 25*m),
                          etf=[simulate(etf, etf_targets, ETF, f*m) for f in (5, 10, 15)])
            for m in tiers}


def evaluate(bundle, *, stress=False):
    """Default to the original 2x report. Stress every common calendar quarter on request."""
    btc, positions, etf, prints = validated(bundle)
    report = dict(**POLICY, evidence="SUPPLIED_UNVERIFIED", cutoff_utc=POLICY["end_exclusive"],
                  holdout_materialized=False, contract_code=STANDARD_CODE, contract_size_btc=STANDARD_SIZE)
    if not stress:
        return dict(**report, **scores(btc, positions, etf, prints, tiers=(2,))["2x"])
    quarters = {quarter(r.at) for r in btc}
    require(len(quarters) >= 2 and quarters == {quarter(r.at) for r in etf}, "quarter coverage")
    return dict(**report, full=scores(btc, positions, etf, prints),
                leave_one_quarter_out={q: scores(btc, positions, etf, prints, q)
                                       for q in sorted(quarters)})


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs), "duplicate key")
    return result


def reject_number(_):
    raise ValueError("use decimal strings")


def offline(event, args):
    if event.startswith("socket."):
        raise PermissionError("network disabled")


def main():
    sys.addaudithook(offline)
    try:
        args = sys.argv[1:]
        require(args in ([], ["--markdown"], ["--stdin"], ["--stress-stdin"]), "unknown argument")
        if args == ["--markdown"]:
            print(markdown(readiness()), end="")
            return
        if args in (["--stdin"], ["--stress-stdin"]):
            data = sys.stdin.buffer.read(MAX_BYTES+1)
            require(len(data) <= MAX_BYTES, "oversized bundle")
            bundle = json.loads(data.decode("utf-8"), object_pairs_hook=unique,
                                parse_float=reject_number, parse_constant=reject_number)
            result = evaluate(bundle, stress=args == ["--stress-stdin"])
        else:
            result = readiness()
        print(json.dumps(result, sort_keys=True, allow_nan=False, indent=2))
    except (ValueError, TypeError, OverflowError, RecursionError, OSError) as exc:
        sys.exit("NOT_SCORED: "+str(exc))


if __name__ == "__main__":
    main()
