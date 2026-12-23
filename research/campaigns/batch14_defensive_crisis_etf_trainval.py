"""Batch 14. Frozen descriptive cutoff-safe Train+Val comparison."""
from fractions import Fraction as F
import json
import sys

from research.campaigns import batch13_pullback_etf_robustness as previous

b, prior, require = previous.b, previous.prior, previous.require
REGIME = "defensive_regime_gld_tlt_xle"
DUAL = "macro6_dual_60_120"
VOL = "macro6_lowvol_60"
KINDS = (REGIME, DUAL, VOL)
COSTS = (1, 2, 3)


def score(v, i, kind):
    """All slices end before the decision open."""
    if kind == REGIME:
        return v[i-1]/v[i-61]-1
    gain = v[i-1]/v[i-121]-1
    if gain <= 0:
        return None
    if kind == DUAL:
        return gain if v[i-1] > v[i-61] else None
    changes = [v[j]/v[j-1]-1 for j in range(i-20, i)]
    variance = (20*sum(x*x for x in changes)-sum(changes)**2)/400
    return gain*gain/variance if variance else None


def target(closes, i, kind):
    require(kind in KINDS, "variant")
    if i < (200 if kind == REGIME else 121):
        return None
    if kind == REGIME:
        spy = closes["SPY"]
        if spy[i-1]*200 >= sum(spy[i-200:i]):
            return None
        universe = ("GLD", "TLT", "XLE")
    else:
        universe = b.b8.FUNDS - {"SPY"}
    scores = {s: value for s in universe
              if (value := score(closes[s], i, kind)) is not None and value > 0}
    return min(scores, key=lambda s: (-scores[s], s), default=None)


def plan(panel, kind):
    calendar = tuple(r["ts"] for r in panel["SPY"])
    require(panel.keys() == b.b8.FUNDS and calendar == tuple(sorted(set(calendar)))
            and calendar[-1] < b.END
            and all(tuple(r["ts"] for r in rows) == calendar for rows in panel.values()),
            "unaligned macro sessions")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    return calendar, tuple(target(closes, i, kind) for i in range(len(calendar)))


def replay(panel, schedule, kind, dates, cap, stress, lag):
    calendar, decisions = schedule
    require(kind in KINDS and lag in (0, 1) and cap in (225, 450) and stress in COSTS
            and calendar[-1] == dates[-1] < b.END and len(decisions) == len(calendar)
            and tuple(dates) == tuple(range(dates[0], dates[-1]+b.DAY, b.DAY)), "scenario")
    index = {t: i for i, t in enumerate(calendar) if t >= dates[0]}
    first = max(min(index.values()), 200 if kind == REGIME else 121) + lag
    require(first < len(calendar)-1, "insufficient history")
    rate = F(5*stress, 10000)
    cash = mark = F(cap)
    fees = units = F(0)
    held = None
    entered = -1
    marks, events = [], []
    sides = refused = 0
    for ts in dates:
        if ts in index:
            i = index[ts]
            wanted = decisions[i-lag] if i >= first and ts != dates[-1] else None
            old = held
            gross = units*F(panel[held][i]["o"]) if held else F(0)
            before = cash+gross
            cost = F(0)
            if held and held != wanted:
                require(i > entered and gross >= 10, "invalid exit")
                cost = gross*rate
                cash += gross-cost
                held = None
                sides += 1
            if wanted and not held:
                size = b.b7.buy(cash, cap, rate, 100, 25)
                if size:
                    units = size/F(panel[wanted][i]["o"])
                    cash -= size*(1+rate)
                    cost += size*rate
                    held, entered = wanted, i
                    sides += 1
                else:
                    refused += 1
            if held != old:
                events.append(ts)
            mark = cash+(units*F(panel[held][i]["o"]) if held else 0)
            require(cash >= 0 and mark+cost == before, "ledger imbalance")
            fees += cost
        marks.append(mark)
    require(held is None and sides % 2 == 0, "unfinished book")
    annual = F(365*b.DAY*len(events), dates[-1]-calendar[first])
    rolling = max((sum(t <= u < t+365*b.DAY for u in events) for t in events), default=0)
    info = dict(cap_usd=cap, stress=stress, lag=lag, first_eligible=b.iso(calendar[first]),
                sides=sides, switches=len(events), annualized=str(annual), rolling365=rolling,
                turnover_ok=max(annual, rolling) <= 60, fees_usd=str(fees), dust=0,
                refusals=refused, sleeve=metrics(marks))
    return marks, events, info


def metrics(path):
    pnl = path[-1]-path[0]
    net = pnl/path[0]
    dd = max(b.losses(path))
    return dict(pnl_usd=str(pnl), net=str(net), max_dd=str(dd),
                net_pct=b.pct(net), dd_pct=b.pct(dd), pnl_display=b.decimal(int(b.SCALE*pnl)))


def bear(marks, dates, events):
    ids = [i for i, t in enumerate(dates) if b.b8.year(t) == 2022]
    require(ids and ids[0] > 0 and b.iso(dates[ids[0]-1]) == "2021-12-31"
            and b.iso(dates[ids[-1]]) == "2022-12-31", "incomplete bear window")
    return dict(**metrics(marks[ids[0]-1:ids[-1]+1]),
                switches=sum(b.b8.year(t) == 2022 for t in events))


def delta(base, delayed):
    values = {k: 100*(F(delayed["exact"][k])-F(base["exact"][k])) for k in ("net", "max_dd")}
    return dict(exact_pp={k: str(v) for k, v in values.items()},
                display_pp={k: b.pct(v/100) for k, v in values.items()})


def benchmarks(macro, panels, dates):
    leads, crypto, audits = {}, {}, {}
    for stress in COSTS:
        etf = b.sleeve(macro, 225, stress, False, dates)[0]
        audits[stress] = {}
        for venue, panel in panels.items():
            coin = b.sleeve(panel, 225, stress, True, dates)[0]
            crypto[stress, venue] = coin
            marks = previous.last.combine(etf, coin)
            leads[stress, venue] = marks
            audits[stress][venue] = b.audit(marks, dates)
    return leads, crypto, audits


def evaluate(macro, kind, full, common, leads, crypto):
    schedule = plan(macro, kind)
    rows = []
    for window, dates in (("full", full), ("common", common)):
        for cap in (450, 225):
            for stress in COSTS:
                base = {}
                for lag in (0, 1):
                    marks, events, row = replay(macro, schedule, kind, dates, cap, stress, lag)
                    row.update(window=window, accounts={})
                    venues = ("cash",) if window == "full" else b.VENUES
                    for venue in venues:
                        path = [x+(500-cap) for x in marks]
                        if window == "common" and cap == 225:
                            path = previous.last.combine(marks, crypto[stress, venue])
                        audit = b.audit(path, dates)
                        if lag:
                            audit["lag_delta"] = delta(base[venue], audit)
                        else:
                            base[venue] = audit
                        if window == "full":
                            audit["bear"] = bear(path, dates, events)
                        else:
                            audit["vs_lead"] = prior.compare_lead(path, leads[stress, venue])
                        row["accounts"][venue] = audit
                    rows.append(row)
    return rows


def run():
    macro, panels = prior.inputs()
    calendar = [r["ts"] for r in macro["SPY"]]
    require(b.identity(calendar) == b.b8.SESSION_PIN and tuple(panels) == b.VENUES
            and calendar[-1] == b.DATES[-1] and all(
                tuple(r["ts"] for r in rows) == b.DATES
                for panel in panels.values() for rows in panel.values()), "cutoff alignment")
    full = tuple(range(calendar[0], b.END, b.DAY))
    inputs = {"macro": dict(manifest_sha256=b.b8.PIN, sessions=len(calendar))}
    for venue, (pin, payloads) in prior.PINS.items():
        inputs[venue] = dict(manifest_sha256=pin, trainval=payloads, bars_per_symbol=len(b.DATES))
    leads, crypto, audits = benchmarks(macro, panels, b.DATES)
    return dict(status="NOT_QUALIFIED", scope="Train+Val", tier3_locked=True,
                owner_btc_excluded="0.000207247", holdout_accessed=False, paid_usd=0,
                initial_usd=500, reserve_usd=50, inputs=inputs, full_start=b.iso(full[0]),
                common_start=b.iso(b.START), end_exclusive=b.iso(b.END), lead=audits,
                candidates={k: evaluate(macro, k, full, b.DATES, leads, crypto) for k in KINDS})


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    print(json.dumps(run(), sort_keys=True, allow_nan=False))
