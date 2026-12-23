"""Preregistered descriptive walk-forward. No data location overrides."""
from contextlib import ExitStack
from datetime import datetime, timezone
from fractions import Fraction as F
import json
import sys

from research.campaigns import batch7_barbell_trainval as prior
from research.datalake import alpaca_etf as etf
from research.factory import projection as p
from research.factory.ledger import decode, digest, identity
from research.factory.screener import concordance

MACRO = "trainval-macro-etf-6-1d"
PIN = "165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf"
CALENDAR = "646ba1549c9265aa65affe52fc86fe5885258a2ccc1b3c087b808bea8e24e8f7"
# Canonical 1,288-session prefix from the original externally pinned manifest.
SESSION_PIN = "e23a50e1dacba71c99d59689fa6a3b4a2072da4dc29ab6d1eddeba37f3a15bbd"
FUNDS = {"SPY", "QQQ", "SMH", "TLT", "GLD", "XLE"}
BREAKOUTS = ((20, 10), (30, 15), (55, 20))
require = prior.require


def macro_header(root):
    doc = decode(p.read(root / "manifest.json", 1 << 20))
    m = doc["manifest"]
    require(set(doc) == {"manifest", "sha256"} and identity(m) == doc["sha256"] == PIN
            and m["calendar_sha256"] == CALENDAR and m["holdout_materialized"] is False
            and m["schema"] == "gelt.macro-etf-train-val.v1", "macro pin mismatch")
    etf.check_provenance(m["provenance"], False)
    dates = m["sessions"]
    require(identity(dates) == SESSION_PIN, "macro session digest mismatch")
    pins = m["trainval"]
    require(len(dates) == 1288 and dates == sorted(set(dates))
            and dates[0] == m["start"] and dates[-1] < m["end"]
            and all(type(t) is int and not t % p.DAY for t in dates)
            and pins.keys() == FUNDS and len(set(pins.values())) == 6
            and all(p.SHA.fullmatch(v) for v in pins.values()), "invalid macro prefix")
    etf.inventory(root, {"manifest.json"} | {v + ".json" for v in pins.values()})
    return m


def preflight(stack):
    root = stack.enter_context(prior.directory(prior.BASE / MACRO))
    checked = [(root, macro_header(root))]
    for venue in ("coinbase", "alpaca"):
        name = f"trainval-{venue}-1d"
        root = stack.enter_context(prior.directory(prior.BASE / name))
        checked.append((root, prior.header(root, venue, *prior.PINS[name])))
    for root, meta in checked:
        for pin in meta["trainval"].values():
            require(digest(p.read(root / (pin + ".json"), 8 << 20)) == pin, "payload mismatch")
    return checked


def macro(root, m):
    panel = {}
    for symbol, pin in m["trainval"].items():
        raw = p.read(root / (pin + ".json"), 8 << 20)
        require(digest(raw) == pin, "macro payload mismatch")
        obj = decode(raw)
        require(obj["symbol"] == symbol, "incorrect ETF")
        etf.check_provenance(obj["provenance"], False)
        for ts, bar in zip(m["sessions"], obj["bars"], strict=True):
            require(type(bar["ts"]) is int and bar["ts"] == ts and
                    all(p.PRICE.fullmatch(bar[k]) for k in "ohlc"), "invalid session or price")
            o, h, low, c = (F(bar[k]) for k in "ohlc")
            require(0 < low <= min(o, c) <= max(o, c) <= h, "invalid OHLC")
        panel[symbol] = obj["bars"]
    return panel


def year(ts):
    return datetime.fromtimestamp(ts, timezone.utc).year


def choose(closes, i, offset, held, length, exit_length, gate):
    if not length:
        return "SPY"
    if exit_length:
        if held:
            v = closes[held]
            return None if v[i-1] < min(v[i-1-exit_length:i-1]) else held
        scores = {s: v[i-1] / max(v[i-1-length:i-1]) for s, v in closes.items()}
    else:
        if offset % 5:
            return held
        spy = closes["SPY"]
        if i <= length or (gate and (i < 200 or 200*spy[i-1] <= sum(spy[i-200:i]))):
            return None
        scores = {s: v[i-1] / v[i-1-length] for s, v in closes.items() if s != "SPY"}
    best = min(scores, key=lambda s: (-scores[s], s))
    return best if scores[best] > 1 else None


class Period:
    def __init__(self, initial):
        self.initial = self.peak = self.mark = initial
        self.drawdown = self.fees = F(0)
        self.switches = 0
        self.trips = []

    def record(self, mark, fee, changed, trip):
        self.mark = mark
        self.peak = max(self.peak, mark)
        self.drawdown = max(self.drawdown, 1 - mark/self.peak)
        self.fees += fee
        self.switches += changed
        if trip is not None:
            self.trips.append(trip)

    def report(self):
        mean = sum(self.trips, F(0))/len(self.trips) if self.trips else None
        return dict(net_pct=float(100*(self.mark/self.initial-1)), max_dd_pct=float(100*self.drawdown),
                    switches=self.switches, fee_pct=float(100*self.fees/self.initial),
                    trips=len(self.trips), losses=sum(t < 0 for t in self.trips),
                    mean_bps=float(10000*mean) if mean is not None else None)


def simulate(panel, cap, stress, length, exit_length=0, gate=False):
    spot = bool(exit_length)
    require(panel.keys() == (set(prior.PAIR) if spot else FUNDS), "wrong universe")
    calendar = [r["ts"] for r in next(iter(panel.values()))]
    require(calendar == sorted(set(calendar)) and
            all([r["ts"] for r in rows] == calendar for rows in panel.values()), "unaligned calendar")
    if spot:
        require(all(b-a == p.DAY for a, b in zip(calendar, calendar[1:])), "gap")
    first = length+1 if spot else next(i for i, ts in enumerate(calendar) if year(ts) == 2021)
    dates = calendar[first:]
    require(len(dates) >= 2, "insufficient history")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    entry, exit_cost, floor, band = (15, 25, 150, 50) if spot else (5, 5, 100, 25)
    buy_fee, sell_fee = F(stress*entry, 10000), F(stress*exit_cost, 10000)
    cash = F(cap)
    total = Period(cash)
    years = {}
    held = None
    events, signals, marks = [], [], []
    for j, ts in enumerate(dates):
        i = first+j
        annual = years.setdefault(year(ts), Period(total.mark))
        old = held
        fee, trip = F(0), None
        wanted = None if j == len(dates)-1 else choose(closes, i, j, held, length, exit_length, gate)
        if held and wanted != held:
            gross = units * F(panel[held][i]["o"])
            fee = gross * sell_fee
            cash += gross - fee
            trip = (gross-fee)/spent-1
            held = None
        if wanted and not held:
            size = prior.buy(cash, cap, buy_fee, floor, band)
            if size:
                fee += size * buy_fee
                spent = size * (1+buy_fee)
                cash -= spent
                units = size / F(panel[wanted][i]["o"])
                held = wanted
        mark = cash + (units * F(panel[held][i]["o"]) if held else 0)
        for period in (total, annual):
            period.record(mark, fee, held != old, trip)
        if (trip is not None if spot else held != old):
            events.append(ts)
        marks.append(mark)
        signals.append((held,))
    annualized = F(len(events)*365*p.DAY, dates[-1]-dates[0])
    rolling = max((sum(t <= u < t+365*p.DAY for u in events) for t in events), default=0)
    failed = []
    if max(annualized, rolling) > (30 if spot else 60):
        failed.append("turnover")
    if not total.trips or total.mark <= cap or sum(total.trips) <= 0:
        failed.append("positive_evidence_missing")
    if spot and stress == 2 and (not total.trips or sum(total.trips)*10000 < 150*len(total.trips)):
        failed.append("expectancy")
    report = dict(overall=total.report(), annualized=float(annualized), rolling=rolling, failed=failed)
    if not spot:
        report["years"] = {k: v.report() for k, v in years.items()}
    marks[0] = F(cap)
    daily = [float(b/a-1) for a, b in zip(marks, marks[1:])]
    return report, dates[1:], signals[:-1], daily


def venue(panel, cap, entry, exit_length):
    runs = [simulate(panel, cap, k, entry, exit_length) for k in (1, 2, 3)]
    base, dates, signals, _ = runs[0]
    return [r[0] for r in runs], dict(dates=dates, signals=signals, sides=2*base["overall"]["trips"],
                                     days=list(zip(*(r[3] for r in runs), strict=True)))


def screen(cb, ap, cap, entry, exit_length):
    a, primary = venue(cb, cap, entry, exit_length)
    b, secondary = venue(ap, cap, entry, exit_length)
    check = concordance(primary, secondary)
    return dict(coinbase=a, alpaca=b, comparison=check,
                trainval_only_pass=check["concordant"] and not any(r["failed"] for r in a+b))


def campaign():
    with ExitStack() as stack:
        funds, primary, secondary = preflight(stack)
        panel = macro(*funds)
        cb, ap = prior.crypto(*primary), prior.crypto(*secondary)
    result = dict(status="NOT_QUALIFIED", tier3_locked=True, owner_btc_floor="0.000207247",
                  reserve_usd=50, paid_usd=0)
    for cap in (225, 450):
        etfs = {"SPY": [simulate(panel, cap, k, 0)[0] for k in (1, 2, 3)]}
        for length in (20, 60, 120):
            for gate in (False, True):
                name = str(length) + ("G" if gate else "")
                etfs[name] = [simulate(panel, cap, k, length, gate=gate)[0] for k in (1, 2, 3)]
        result[str(cap)] = dict(macro=etfs, crypto={f"{n}/{m}": screen(cb, ap, cap, n, m)
                                                    for n, m in BREAKOUTS})
    return result


if __name__ == "__main__":
    try:
        print(json.dumps(campaign(), sort_keys=True, allow_nan=False))
    except (OSError, ValueError, TypeError, KeyError) as error:
        sys.exit("NOT_SCORED: " + str(error))
