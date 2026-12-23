"""Frozen Batch 9. Only authenticated local Train+Val prefixes."""
from collections import deque
from contextlib import ExitStack
from datetime import date, timedelta
from fractions import Fraction as F
import json
from math import isqrt, lcm
import sys

from research.campaigns import batch8_multiregime_trainval as b8
from research.factory.ledger import identity

b7, require = b8.prior, b8.require
DAY = 86400
START, END = 1677974400, 1757548800
DATES = tuple(range(START, END, DAY))
ALLOCATIONS = ((225, 225), (270, 180), (450, 0), (0, 450))
VENUES = ("coinbase", "alpaca")
SCALE = 10**6


def iso(ts):
    return (date(1970, 1, 1) + timedelta(days=ts // DAY)).isoformat()


def decimal(n):
    return ("-" if n < 0 else "") + f"{abs(n)//SCALE}.{abs(n)%SCALE:06d}"


def pct(x):
    return decimal(int(100 * SCALE * x))


def verify(meta, pin, legacy):
    require(identity(meta) == pin and
            meta.get("holdout_materialized", False if legacy else None) is False,
            "pin or holdout mismatch")


def inputs():
    pins = [b8.PIN] + [b7.PINS[f"trainval-{v}-1d"][0] for v in VENUES]
    with ExitStack() as stack:
        checked = b8.preflight(stack)
        for i, ((_, meta), pin) in enumerate(zip(checked, pins, strict=True)):
            verify(meta, pin, i != 0)
        macro, cb, ap = checked
        require(macro[1]["end"] == END and cb[1]["start"] == ap[1]["start"] == START,
                "overlap mismatch")
        return pins, b8.macro(*macro), [b7.crypto(*cb), b7.crypto(*ap)]


def sleeve(panel, cap, stress, spot, dates=DATES):
    calendar = [r["ts"] for r in next(iter(panel.values()))]
    require(panel.keys() == (set(b7.PAIR) if spot else b8.FUNDS) and
            calendar == sorted(set(calendar)) and
            all([r["ts"] for r in rows] == calendar for rows in panel.values()),
            "unaligned panel")
    indices = {ts: i for i, ts in enumerate(calendar) if dates[0] <= ts <= dates[-1]}
    require(dates[-1] in indices and (not spot or tuple(indices) == tuple(dates)), "gap")
    anchor = 0 if spot else next(i for i, ts in enumerate(calendar) if b8.year(ts) == 2021)
    closes = {s: [F(r["c"]) for r in rows[:indices[dates[-1]]+1]] for s, rows in panel.items()}
    entry, exit_fee, floor, band = (15, 25, 150, 50) if spot else (5, 5, 100, 25)
    buy, sell = F(entry*stress, 10000), F(exit_fee*stress, 10000)
    cash = mark = F(cap)
    units = fees = F(0)
    held = None
    marks, signals = [], []
    sides = 0
    for ts in dates:
        if ts in indices and cap:
            i = indices[ts]
            wanted = None
            if ts != dates[-1] and (not spot or i >= 56):
                wanted = b8.choose(closes, i, i-anchor, held, 55 if spot else 120,
                                   20 if spot else 0, False)
            before = cash + (units * F(panel[held][i]["o"]) if held else 0)
            cost = F(0)
            if held and wanted != held:
                gross = units * F(panel[held][i]["o"])
                require(i > entered, "same-session exit")
                require(gross >= 10, "stranded exit dust")
                cost = gross * sell
                cash += gross - cost
                held = None
                sides += 1
            if wanted and not held:
                size = b7.buy(cash, cap, buy, floor, band)
                if size:
                    units = size / F(panel[wanted][i]["o"])
                    cost += size * buy
                    cash -= size * (1+buy)
                    held, entered = wanted, i
                    sides += 1
            mark = cash + (units * F(panel[held][i]["o"]) if held else 0)
            require(cash >= 0 and mark + cost == before, "ledger imbalance")
            fees += cost
        marks.append(mark)
        signals.append(held)
    require(held is None and sides % 2 == 0, "unclosed sleeve")
    return marks, signals, sides, fees


def returns(marks):
    return [b/a-1 for a, b in zip(marks, marks[1:])]


def losses(marks, window=None):
    peaks = deque()
    result = []
    for i, mark in enumerate(marks):
        while peaks and window and i-peaks[0] > window:
            peaks.popleft()
        while peaks and marks[peaks[-1]] <= mark:
            peaks.pop()
        peaks.append(i)
        result.append(1-mark/marks[peaks[0]])
    return result


def trips(flags, dates):
    entries = [iso(dates[i]) for i, hit in enumerate(flags) if hit and (not i or not flags[i-1])]
    return dict(count=len(entries), dates=entries)


def audit(marks, dates=DATES):
    require(len(marks) == len(dates) and marks[0] == 500 and min(marks) >= 50, "reserve")
    dd = losses(marks)
    values = dict(net=marks[-1]/500-1, max_dd=max(dd),
                  dd30=max(losses(marks, 30)), dd60=max(losses(marks, 60)))
    return dict(exact={k: str(v) for k, v in values.items()},
                percent={k: pct(v) for k, v in values.items()},
                hard=trips([x <= 425 for x in marks], dates),
                peak=trips([x >= F(3, 20) for x in dd], dates))


def moments(x, y):
    # Integer sufficient statistics in separate denominator units for x
    # and y. Merge blocks in a balanced tree to limit large-integer work.
    if len(x) <= 16:
        dx = lcm(*(v.denominator for v in x))
        dy = lcm(*(v.denominator for v in y))
        a = [v.numerator * (dx//v.denominator) for v in x]
        b = [v.numerator * (dy//v.denominator) for v in y]
        return (dx, dy, sum(a), sum(b), sum(v*v for v in a), sum(v*v for v in b),
                sum(u*v for u, v in zip(a, b, strict=True)))
    k = len(x)//2
    a, b, u, v, uu, vv, uv = moments(x[:k], y[:k])
    c, d, s, t, ss, tt, st = moments(x[k:], y[k:])
    return (a*c, b*d, u*c+s*a, v*d+t*b, uu*c*c+ss*a*a, vv*d*d+tt*b*b, uv*c*d+st*a*b)


def correlation(x, y):
    n = len(x)
    require(n == len(y) and n > 0, "unaligned correlation")
    _, _, a, b, aa, bb, ab = moments(x, y)
    cov = n*ab-a*b
    var = (n*aa-a*a)*(n*bb-b*b)
    if not var:
        return None
    magnitude = isqrt(cov*cov*SCALE*SCALE//var)
    return (-magnitude if cov < 0 else magnitude)


def display(r):
    return None if r is None else decimal(r)


def portfolio(etf, crypto):
    a, b = etf[0], crypto[0]
    marks = [50+x+y for x, y in zip(a, b, strict=True)]
    row = audit(marks)
    row.update(sides=[etf[2], crypto[2]], fees_usd=[str(etf[3]), str(crypto[3])],
               dust=0, daily=None, drawdown=None)
    if a[0] and b[0]:
        row.update(daily=display(correlation(returns(a), returns(b))),
                   drawdown=display(correlation(losses(a), losses(b))))
    return row, returns(marks)


def compare(cb, ap, series):
    active = [(x, y) for x, y in zip(cb[1][:-1], ap[1][:-1], strict=True) if x or y]
    matches = sum(x == y for x, y in active)
    agreement = F(matches, len(active)) if active else F(0)
    rs = [correlation(x, y) for x, y in series]
    positive = [moments(y, y)[2] > 0 for _, y in series]
    return dict(active=len(active), matched=matches, agreement=str(agreement) if active else None,
                correlations=list(map(display, rs)), secondary_positive=positive,
                secondary_sides=ap[2], intervals=len(series[0][0]),
                concordant=(len(series[0][0]) >= 160 and ap[2] >= 15 and agreement >= F(4, 5)
                            and rs[0] is not None and rs[0] >= 800000 and all(positive)))


def campaign():
    pins, macro, panels = inputs()
    report = dict(status="NOT_QUALIFIED", tier3_locked=True, owner_btc_excluded="0.000207247",
                  reserve_usd=50, initial_usd=500, paid_usd=0, holdout_accessed=False,
                  manifests=dict(zip(("macro", *VENUES), pins, strict=True)),
                  start=iso(START), end_exclusive=iso(END), days=len(DATES), allocations={})
    for a, b in ALLOCATIONS:
        runs = {v: [] for v in VENUES}
        paired = []
        for stress in (1, 2, 3):
            etf = sleeve(macro, a, stress, False)
            crypto = [sleeve(panel, b, stress, True) for panel in panels]
            if stress == 1:
                base = crypto
            series = []
            for venue, slot in zip(VENUES, crypto, strict=True):
                row, daily = portfolio(etf, slot)
                runs[venue].append(dict(stress=stress, **row))
                series.append(daily)
            paired.append(series)
        runs["comparison"] = compare(*base, paired) if b else None
        report["allocations"][f"{a}/{b}"] = runs
    return report


def offline(event, args):
    if event.startswith("socket."):
        raise PermissionError("network disabled")


if __name__ == "__main__":
    sys.addaudithook(offline)
    try:
        print(json.dumps(campaign(), sort_keys=True, allow_nan=False))
    except (OSError, ValueError, KeyError, TypeError) as exc:
        sys.exit("NOT_SCORED: " + str(exc))
