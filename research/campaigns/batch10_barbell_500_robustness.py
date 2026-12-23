"""Offline Batch 10. Only the three authenticated Batch 9 prefixes."""
from fractions import Fraction as F
import json
from math import isqrt, prod
import sys

from research.campaigns import batch9_barbell_500_trainval as b

require = b.require
PHASES = range(5)
COSTS = (1, 2, 3)


def replay(panel, stress, spot, phase=0, lag=0, dates=b.DATES):
    """Keep decision state separate from the delayed book."""
    require(phase in PHASES and lag in (0, 1) and stress in COSTS, "scenario")
    calendar = [r["ts"] for r in next(iter(panel.values()))]
    require(panel.keys() == (set(b.b7.PAIR) if spot else b.b8.FUNDS)
            and calendar == sorted(set(calendar))
            and all([r["ts"] for r in rows] == calendar for rows in panel.values()),
            "panel mismatch")
    index = {t: i for i, t in enumerate(calendar) if dates[0] <= t <= dates[-1]}
    require(dates[-1] in index and (not spot or tuple(index) == tuple(dates)), "gap")
    anchor = 0 if spot else next(i for i, t in enumerate(calendar) if b.b8.year(t) == 2021)
    closes = {s: [F(r["c"]) for r in rows[:index[dates[-1]]+1]] for s, rows in panel.items()}
    entry, exit_cost, floor, band = (15, 25, 150, 50) if spot else (5, 5, 100, 25)
    buy, sell = F(entry*stress, 10000), F(exit_cost*stress, 10000)
    cash = mark = F(225)
    fees = units = F(0)
    held = signal = None
    marks, signals = [], []
    sides = 0
    for ts in dates:
        if ts in index:
            i = index[ts]
            prior = signal
            if not spot or i >= 56:
                signal = b.b8.choose(closes, i, i-anchor-phase, signal if lag else held,
                                     55 if spot else 120, 20 if spot else 0, False)
            wanted = prior if lag else signal
            if ts == dates[-1]:
                wanted = None

            gross = units * F(panel[held][i]["o"]) if held else F(0)
            before = cash + gross
            cost = F(0)
            if held and wanted != held:
                require(i > entered and gross >= 10, "invalid exit")
                cost = gross * sell
                cash += gross - cost
                held = None
                sides += 1
            if wanted and not held:
                size = b.b7.buy(cash, 225, buy, floor, band)
                if size:
                    units = size / F(panel[wanted][i]["o"])
                    cash -= size * (1+buy)
                    cost += size * buy
                    held, entered = wanted, i
                    sides += 1
            mark = cash + (units * F(panel[held][i]["o"]) if held else 0)
            require(cash >= 0 and mark + cost == before, "ledger imbalance")
            fees += cost
        marks.append(mark)
        signals.append(held)
    require(held is None and sides % 2 == 0, "unfinished")
    return marks, signals, sides, fees


def pearson(x, y):
    n = len(x)
    require(n == len(y) and n > 0, "unaligned")
    _, _, u, v, uu, vv, uv = b.moments(x, y)
    cov = n*uv-u*v
    var = (n*uu-u*u)*(n*vv-v*v)
    if not var:
        return None
    sign = (cov > 0)-(cov < 0)
    # Hex integers preserve exactness without Python's decimal digit ceiling.
    square = F(cov*cov, var)
    scaled = isqrt(square.numerator*b.SCALE**2//square.denominator)
    return dict(sign=sign, square_num=hex(square.numerator), square_den=hex(square.denominator),
                display=b.decimal(sign*scaled))


def account(a, c):
    return [50+x+y for x, y in zip(a, c, strict=True)]


def attribution(a, c, solo_a, solo_c, dates=b.DATES):
    paths = dict(etf=[50+x for x in solo_a], crypto=[50+x for x in solo_c],
                 combined=account(a, c))
    require(all(len(path) == len(dates) and path[0] == 500 for path in paths.values()), "years")
    years = {}
    for year in (2023, 2024, 2025):
        ids = [i for i in range(1, len(dates)) if b.b8.year(dates[i]) == year]
        lo, hi = ids[0]-1, ids[-1]
        net = {k: path[hi]/path[lo]-1 for k, path in paths.items()}
        years[str(year)] = dict(intervals=len(ids), exact={k: str(v) for k, v in net.items()},
                                percent={k: b.pct(v) for k, v in net.items()},
                                correlation=pearson(b.returns(a[lo:hi+1]), b.returns(c[lo:hi+1])))
    for k, path in paths.items():
        require(prod(1+F(r["exact"][k]) for r in years.values()) == path[-1]/500, "linkage")
    return years


def distribution(rows):
    nets = sorted(F(r["exact"]["net"]) for r in rows)
    worst = max(F(r["exact"]["max_dd"]) for r in rows)
    values = dict(min=nets[0], median=nets[2], max=nets[4], worst_dd=worst)
    return dict(exact={k: str(v) for k, v in values.items()},
                percent={k: b.pct(v) for k, v in values.items()},
                hard=sum(r["hard"]["count"] for r in rows),
                peak=sum(r["peak"]["count"] for r in rows))


def campaign():
    pins, funds, panels = b.inputs()
    cases = {str(i): (i, 0) for i in PHASES}
    cases["lag"] = (0, 1)
    runs = {k: [] for k in cases}
    paired = {k: [] for k in cases}
    secondary = {}
    annual = []
    for stress in COSTS:
        solo_a = b.sleeve(funds, 450, stress, False)[0]
        normal = [b.sleeve(p, 225, stress, True) for p in panels]
        yearly = {}
        for key, (phase, lag) in cases.items():
            a = replay(funds, stress, False, phase, lag)
            slots = [replay(p, stress, True, lag=1) for p in panels] if lag else normal
            if stress == 1:
                secondary[key] = slots
            if key == "0":
                require(a == b.sleeve(funds, 225, stress, False), "baseline mismatch")
            rows, daily = {}, []
            for venue, panel, slot in zip(b.VENUES, panels, slots, strict=True):
                marks = account(a[0], slot[0])
                row = b.audit(marks)
                row["sides"] = [a[2], slot[2]]
                if lag:
                    base = runs["0"][stress-1][venue]
                    delta = F(row["exact"]["net"])-F(base["exact"]["net"])
                    row.update(delta=str(delta), delta_pp=b.pct(delta))
                if key == "0":
                    solo_c = b.sleeve(panel, 450, stress, True)[0]
                    yearly[venue] = attribution(a[0], slot[0], solo_a, solo_c)
                rows[venue] = row
                daily.append(b.returns(marks))
            runs[key].append(rows)
            paired[key].append(daily)
        annual.append(yearly)
    comparisons = {k: b.compare(*secondary[k], paired[k]) for k in cases}
    summary = [{v: distribution([runs[str(i)][j][v] for i in PHASES])
                for v in b.VENUES} for j in range(3)]
    return dict(status="NOT_QUALIFIED", tier3_locked=True, holdout_accessed=False,
                owner_btc_excluded="0.000207247", initial_usd=500, reserve_usd=50,
                manifests=dict(zip(("macro", *b.VENUES), pins, strict=True)),
                start=b.iso(b.START), end_exclusive=b.iso(b.END), days=len(b.DATES),
                costs=list(COSTS), scenarios=runs, comparison=comparisons,
                phase_summary=summary, annual=annual, dust=0)


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    try:
        print(json.dumps(campaign(), sort_keys=True, allow_nan=False))
    except (OSError, ValueError, KeyError, TypeError) as exc:
        sys.exit("NOT_SCORED: " + str(exc))
