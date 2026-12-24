"""Batch 18. Frozen Train+Val diagnostics with no parameter selection."""
from calendar import monthrange
from datetime import date
from fractions import Fraction as F
from itertools import product
import json
import sys

from research.campaigns import batch17_decorrelation_volcap_trainval as previous

b, etf, crypto, require = previous.b, previous.etf, previous.crypto, previous.require
SPOT = tuple(product(((44, 16), (55, 20), (66, 24)), (320, 400, 480)))
FUNDS = tuple(product((96, 120, 144), (16, 20, 24)))
GRID = tuple(product(SPOT, FUNDS))
CENTER = (((55, 20), 400), (120, 20))
LIMIT = F(3, 20)


def aligned(macro, panels):
    sessions = tuple(r["ts"] for r in macro["SPY"])
    require(sessions and sessions[-1] == b.DATES[-1] < b.END
            and b.identity(list(sessions)) == b.b8.SESSION_PIN
            and set(macro) == b.b8.FUNDS
            and all(tuple(r["ts"] for r in rows) == sessions for rows in macro.values())
            and set(panels) == set(b.VENUES)
            and all(set(panel) == set(b.b7.PAIR) and all(
                tuple(r["ts"] for r in rows) == b.DATES for rows in panel.values())
                      for panel in panels.values()), "cutoff or alignment")
    return sessions


def variance(values, i, n):
    require(n < i <= len(values), "return history")
    r = b.returns(values[i-n-1:i])
    return (n*sum(x*x for x in r)-sum(r)**2)/(n*n)


def signals(panel, dates, params):
    (length, stop), ceiling = params
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    held = None
    plan = {}
    for i in range(length+1, len(dates)):
        pick = b.b8.choose(closes, i, i, held, length, stop, False)
        if pick and not held and variance(closes[pick], i, 20) >= F(ceiling, 10000)**2:
            pick = None
        held = plan[dates[i]] = pick
    return plan


def fund_plan(macro, sessions, params):
    gain, vol = params
    closes = {s: [F(r["c"]) for r in rows] for s, rows in macro.items() if s != "SPY"}
    targets = [None]*(gain+1)
    for i in range(gain+1, len(sessions)):
        scores = {}
        for symbol, values in closes.items():
            change = values[i-1]/values[i-gain-1]-1
            if change > 0 and (var := variance(values, i, vol)):
                scores[symbol] = change**2/var
        targets.append(min(scores, key=lambda s: (-scores[s], s), default=None))
    return sessions, tuple(targets)


def windows(dates):
    require(dates and dates[-1] < b.END and
            tuple(dates) == tuple(range(dates[0], dates[-1]+b.DAY, b.DAY)), "window clock")
    for i, ts in enumerate(dates):
        start = date.fromisoformat(b.iso(ts))
        year, month = divmod(start.year*12+start.month-1+6, 12)
        end = date(year, month+1, min(start.day, monthrange(year, month+1)[1]))
        j = i+(end-start).days
        if j >= len(dates):
            break
        yield i, j


def stats(path):
    require(len(path) >= 2 and min(path) >= 50, "reserve")
    peak = path[0]
    worst = F(0)
    hard = draw = 0
    below = deep = False
    for mark in path:
        peak = max(peak, mark)
        loss = 1-mark/peak
        worst = max(worst, loss)
        hard += int(mark <= 425 and not below)
        draw += int(loss >= LIMIT and not deep)
        below, deep = mark <= 425, loss >= LIMIT
    return path[-1]/path[0]-1, worst, hard, draw


def display(values):
    net, dd, hard, peak = values
    return [b.pct(net), b.pct(dd), hard, peak]


def safe(values):
    _, dd, hard, peak = values
    return not (hard or peak) and dd < LIMIT


def rolling(path, bounds):
    results = [stats(path[i:j+1]) for i, j in bounds]
    return dict(rows=list(map(display, results)),
                worst_dd=max(range(len(results)), key=lambda i: results[i][1]),
                worst_net=min(range(len(results)), key=lambda i: results[i][0]),
                breached=sum(not safe(row) for row in results))


def bear(macro, schedule):
    dates = tuple(range(schedule[0][0], b.END, b.DAY))
    require(any(b.b8.year(t) == 2022 for t in schedule[0]), "missing 2022")
    start, end = (dates.index((date(y, 12, 31)-date(1970, 1, 1)).days*b.DAY)
                  for y in (2021, 2022))
    rows = []
    for cap, stress, lag in product((225, 450), etf.COSTS, (0, 1)):
        marks, events, info = etf.replay(macro, schedule, etf.VOL, dates, cap, stress, lag)
        require(not info["refusals"], "ETF entry refused")
        account = [500-cap+x for x in marks]
        rows.append(dict(cap=cap, stress=stress, lag=lag,
                         sleeve=etf.bear(marks, dates, events),
                         account=display(stats(account[start:end+1]))))
    return rows


def spot_paths(panel, plans, stress, lag):
    paths = {}
    for key, plan in plans.items():
        marks, trips, fees, _, refused, dust = previous.replay(panel, b.DATES, plan, stress, lag)
        require(not refused and not dust, "crypto entry refused or dust")
        if key == CENTER[0]:
            original, _, info = crypto.replay(panel, b.DATES, crypto.CAP, 225, stress, lag)
            require(original == marks and trips == info["trips"] and fees == F(info["fees_usd"]),
                    "Batch 15 mismatch")
        paths[key] = marks
    return paths


def scenario(venue, stress, lag, spots, funds, bounds):
    grid, passed = [], set()
    for index, (coin, fund) in enumerate(GRID):
        path = crypto.delayed.account(funds[fund], spots[coin])
        require(len(path) == len(b.DATES) and path[0] == 500, "account alignment")
        values = stats(path)
        grid.append(display(values))
        if (coin, fund) == CENTER:
            audit = b.audit(path)
            require(values == (F(audit["exact"]["net"]), F(audit["exact"]["max_dd"]),
                               audit["hard"]["count"], audit["peak"]["count"])
                    and safe(values) == previous.clear(audit), "Batch 17 mismatch")
            slices = rolling(path, bounds)
        elif safe(values):
            passed.add(index)
    return dict(venue=venue, stress=stress, lag=lag, grid=grid, rolling=slices,
                passing=len(passed), fraction=str(F(len(passed), len(GRID)-1))), passed


def campaign(macro, panels):
    sessions = aligned(macro, panels)
    schedules = {k: fund_plan(macro, sessions, k) for k in FUNDS}
    center = etf.plan(macro, etf.VOL)
    require(schedules[CENTER[1]] == center, "Batch 14 mismatch")
    plans = {v: {k: signals(panels[v], b.DATES, k) for k in SPOT} for v in b.VENUES}
    bounds = list(windows(b.DATES))
    cases = []
    common = set(range(len(GRID))) - {GRID.index(CENTER)}
    for stress, lag in product(etf.COSTS, (0, 1)):
        funds = {}
        for key, schedule in schedules.items():
            marks, _, info = etf.replay(macro, schedule, etf.VOL, b.DATES, 225, stress, lag)
            require(not info["refusals"], "ETF entry refused")
            funds[key] = marks
        for venue in b.VENUES:
            spots = spot_paths(panels[venue], plans[venue], stress, lag)
            row, passed = scenario(venue, stress, lag, spots, funds, bounds)
            cases.append(row)
            common &= passed
    return dict(status="NOT_QUALIFIED", tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                scope="Train+Val", holdout_accessed=False, paid_usd=0,
                start=b.iso(b.START), end_exclusive=b.iso(b.END), days=len(b.DATES),
                inputs=dict(macro=b.b8.PIN, sessions=b.b8.SESSION_PIN, venues=crypto.prior.PINS),
                sleeve_usd=225, reserve_usd=50, center_index=GRID.index(CENTER),
                parameters=GRID, parameter_units="[[[entry,exit],cap_bp],[gain,vol]]",
                columns=["net_pct", "max_dd_pct", "hard_episodes", "peak_episodes"],
                windows=[[b.iso(b.DATES[i]), b.iso(b.DATES[j])] for i, j in bounds],
                neighbors=len(GRID)-1, passing_all=len(common),
                fraction_all=str(F(len(common), len(GRID)-1)), cases=cases,
                bear_2022=bear(macro, center))


def markdown(report):
    windows_utc = report["windows"]
    cases = report["cases"]
    center = report["center_index"]
    lines = [
        "# Batch 18 · How stable was the low drawdown?", "",
        "Train+Val · 2023-03-05 to 2025-09-10 · NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true", "",
        f"**{report['passing_all']} of {report['neighbors']} neighbors** cleared both breakers "
        f"and stayed below 15% maximum drawdown in all {len(cases)} cases. "
        "The margin varied substantially. The standalone ETF with $450 active "
        "breached the peak limit in every 2022 case.", "",
        "The overlapping windows reuse the original observations. A local peak reset "
        "can only reduce or preserve the full-path drawdown. These slices locate losses "
        "in time and provide no independent qualification evidence.", "",
        "## Full period · $225 crypto, $225 ETF, $50 cash", "",
        "Lag adds one tradable session per sleeve. Neighbor counts exclude the center. "
        "The last column gives the largest drawdown among the 80 neighbors.", "",
        "Venue | Cost | Lag | Center net % | Max DD % | Hard | Peak | Clear / 80 | Neighbor max DD %",
        "---|---:|---:|---:|---:|---:|---:|---:|---:",
    ]

    def append(*items):
        lines.append(" | ".join(map(str, items)))

    for row in cases:
        worst = max((v[1] for i, v in enumerate(row["grid"]) if i != center), key=F)
        append(row["venue"], str(row["stress"])+"×", row["lag"], *row["grid"][center],
               row["passing"], worst)
    lines += ["", "## Rolling six months · center only", "",
              f"Each case has {len(windows_utc)} daily starts. Each interval includes both opens. "
              "The two date ranges show the first occurrence of each extreme. "
              "Hard and peak columns sum episodes across overlapping windows.", "",
              "Venue | Cost | Lag | Lowest net interval | Net % | Deepest drawdown interval | DD % | Hard | Peak",
              "---|---:|---:|---|---:|---|---:|---:|---:"]
    for row in cases:
        rolling_row = row["rolling"]
        data = rolling_row["rows"]
        i, j = rolling_row["worst_net"], rolling_row["worst_dd"]
        append(row["venue"], str(row["stress"])+"×", row["lag"],
               " to ".join(windows_utc[i]), data[i][0], " to ".join(windows_utc[j]), data[j][1],
               sum(x[2] for x in data), sum(x[3] for x in data))
    lines += ["", "## 2022 · standalone macro6_lowvol_60", "",
              "Active cap plus idle cash totals $500 at the start of the ETF replay. "
              "The 2022 baseline carries prior gains and positions. Breakers use account marks. "
              "This check cannot establish how the combined book would have performed in 2022.", "",
              "Cap USD | Cost | Lag | Sleeve net % | Sleeve DD % | Account net % | Account DD % | Hard | Peak",
              "---:|---:|---:|---:|---:|---:|---:|---:|---:"]
    for row in report["bear_2022"]:
        append(row["cap"], str(row["stress"])+"×", row["lag"], row["sleeve"]["net_pct"],
               row["sleeve"]["dd_pct"], *row["account"])
    lines += ["", "## Reading the data", "",
              "In the [JSON report](batch18-volcap-lowvol-plateau.json), each case’s "
              "`rolling.rows` follows `windows` and `grid` follows `parameters`. Indices start at zero. "
              "Both use the shared column order of net %, maximum drawdown %, hard episodes "
              "and peak episodes. Percentages truncate to six decimals after exact comparisons. "
              "See the [frozen protocol](../specs/FLEET-698.md) for thresholds and timing."]
    return "\n".join(lines)+"\n"


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    require(len(sys.argv) == 1, "no overrides")
    print(json.dumps(campaign(*crypto.prior.inputs()), sort_keys=True,
                     separators=(",", ":"), allow_nan=False))
