"""Descriptive Batch 13. Frozen cutoff-safe Train+Val inputs only."""
from fractions import Fraction as F
import json
import sys

from research.campaigns import batch12_nonmomentum_bench_trainval as last

b, prior, require = last.b, last.prior, last.require


def replay(panel, dates, stress, lag, cap):
    require(stress in prior.COSTS and lag in (0, 1) and cap in (100, 450), "scenario")
    calendar = [r["ts"] for r in panel["SPY"]]
    require(panel.keys() == b.b8.FUNDS and calendar == sorted(set(calendar))
            and all([r["ts"] for r in rows] == calendar for rows in panel.values())
            and calendar[-1] == dates[-1] < b.END and len(dates) > 1
            and tuple(dates) == tuple(range(dates[0], dates[-1]+b.DAY, b.DAY)), "alignment")
    index = {t: i for i, t in enumerate(calendar)}
    first = next(i for i, t in enumerate(calendar) if t >= dates[0])
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    rate = F(stress*5, 10000)
    cash = mark = F(cap)
    fees = units = F(0)
    held = None
    entered = -1
    marks, trades, refused, eligible = [], [], [], []
    for ts in dates:
        if ts in index:
            i = index[ts]
            decision = i-lag
            wanted = None
            if decision >= max(200, first) and ts != dates[-1]:
                eligible.append(ts)
                # Shift both indices. The timeout counts actual held sessions,
                # while the signal sees only closes before the decision open.
                wanted = last.target(last.PULL, closes, {}, decision, held, entered-lag)
            gross = units*F(panel[held][i]["o"]) if held else F(0)
            before = cash+gross
            cost = F(0)
            if held and not wanted:
                require(i > entered and gross >= 10, "invalid exit")
                cost = gross*rate
                cash += gross-cost
                held = None
                trades.append(ts)
            elif wanted and not held:
                size = b.b7.buy(cash, cap, rate, 100, 25)
                if size:
                    cost = size*rate
                    cash -= size+cost
                    units = size/F(panel[wanted][i]["o"])
                    held, entered = wanted, i
                    trades.append(ts)
                else:
                    refused.append(ts)
            mark = cash+(units*F(panel[held][i]["o"]) if held else 0)
            require(cash >= 0 and mark+cost == before, "ledger imbalance")
            fees += cost
        marks.append(mark)
    require(held is None and len(trades) % 2 == 0, "unfinished")
    if cap == 450 and lag == 0:
        frozen, _, info = last.replay(panel, last.PULL, stress, cap, dates)
        require(marks == frozen and len(trades) == info["sides"] and fees == F(info["fees_usd"]),
                "Batch 12 mismatch")
    return marks, trades, refused, eligible, fees


def annual(marks, dates, trades, eligible, audit):
    years = {}
    linked = F(1)
    for year in sorted({b.b8.year(t) for t in dates}):
        ids = [i for i, t in enumerate(dates) if b.b8.year(t) == year]
        path = marks[max(0, ids[0]-1):ids[-1]+1]
        net = path[-1]/path[0]-1
        dd = max(b.losses(path))
        linked *= 1+net
        years[str(year)] = dict(
            exact=dict(net=str(net), max_dd=str(dd)), net_pct=b.pct(net), dd_pct=b.pct(dd),
            eligible=sum(b.b8.year(t) == year for t in eligible),
            sides=sum(b.b8.year(t) == year for t in trades),
            **{k: sum(d.startswith(str(year)+"-") for d in audit[k]["dates"])
               for k in ("hard", "peak")})
    require(linked == marks[-1]/marks[0], "annual linkage")
    return years


def standalone(panel, dates, stress, lag, leads=None):
    sleeve, trades, refused, eligible, fees = replay(panel, dates, stress, lag, 450)
    marks = last.combine(sleeve)
    row = b.audit(marks, dates)
    row.update(stress=stress, lag=lag, sides=len(trades), dust=0, fees_usd=str(fees),
               refusals=len(refused), eligible=len(eligible),
               first_eligible=b.iso(eligible[0]) if eligible else None)
    if leads is None:
        row["annual"] = annual(marks, dates, trades, eligible, row)
    else:
        row["vs_lead"] = {v: prior.compare_lead(marks, lead) for v, lead in leads.items()}
    return row


def diagnostic(macro, panels, dates, stress):
    lead_etf = b.sleeve(macro, 225, stress, False, dates)
    smaller = b.sleeve(macro, 125, stress, False, dates)
    extra, trades, refused, _, fees = replay(macro, dates, stress, 0, 100)
    require(not trades and not fees and all(x == 100 for x in extra), "floor bypass")
    leads, comparisons = {}, {}
    for venue, panel in panels.items():
        crypto = b.sleeve(panel, 225, stress, True, dates)
        leads[venue] = last.combine(lead_etf[0], crypto[0])
        lead = b.audit(leads[venue], dates)
        blend = b.audit(last.combine(smaller[0], extra, crypto[0]), dates)
        delta = {k: F(blend["exact"][k])-F(lead["exact"][k]) for k in ("net", "max_dd")}
        comparisons[venue] = dict(
            lead=lead, blend=blend, lead_sides=[lead_etf[2], crypto[2]],
            blend_sides=[smaller[2], len(trades), crypto[2]], dust=0,
            delta_pp={k: b.pct(x) for k, x in delta.items()},
            exact_delta_pp={k: str(100*x) for k, x in delta.items()})
    return leads, dict(stress=stress, caps_usd=[125, 100, 225], reserve_usd=50,
                       pullback_notional_usd=str(F(100)/(1+F(5*stress, 10000))),
                       pullback_floor_usd=100, refused_dates=list(map(b.iso, refused)),
                       venues=comparisons)


def run():
    macro, panels = prior.inputs()
    calendar = [r["ts"] for r in macro["SPY"]]
    require(b.identity(calendar) == b.b8.SESSION_PIN and tuple(panels) == b.VENUES
            and all(tuple(r["ts"] for r in rows) == b.DATES
                    for panel in panels.values() for rows in panel.values()), "pinned dates")
    full = tuple(range(calendar[0], b.END, b.DAY))
    inputs = {"macro": dict(manifest_sha256=b.b8.PIN, sessions=len(calendar))}
    for v, (pin, payloads) in prior.PINS.items():
        inputs[v] = dict(manifest_sha256=pin, trainval=payloads, bars_per_symbol=len(b.DATES))
    result = dict(status="NOT_QUALIFIED", scope="Train+Val", tier3_locked=True,
                  holdout_accessed=False, paid_usd=0, owner_btc_excluded="0.000207247",
                  initial_usd=500, reserve_usd=50, end_exclusive=b.iso(b.END), inputs=inputs,
                  full_start=b.iso(full[0]), full_days=len(full), common_start=b.iso(b.START),
                  common_days=len(b.DATES), full=[], common=[], diagnostics=[])
    for stress in prior.COSTS:
        leads, comparison = diagnostic(macro, panels, b.DATES, stress)
        result["diagnostics"].append(comparison)
        for lag in (0, 1):
            result["full"].append(standalone(macro, full, stress, lag))
            result["common"].append(standalone(macro, b.DATES, stress, lag, leads))
    return result


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    print(json.dumps(run(), sort_keys=True, allow_nan=False))
