"""FLEET-679. Frozen offline descriptive Train+Val screen."""
from fractions import Fraction as F
import json
import sys

from research.campaigns import batch11_orthogonal_bench_trainval as prior

b = prior.b
PULL, HAVEN, DIP = "pullback_etf", "safe_haven_tlt_gld", "crypto_dip_mr"
KINDS = (PULL, HAVEN, DIP)
require = b.require


def above(v, i, n):
    return n*v[i-1] - sum(v[i-n:i])


def target(kind, closes, highs, i, held, entered):
    """Decision for open i. Use only indices strictly below i."""
    if kind == HAVEN:
        if i < 100 or above(closes["SPY"], i, 100) >= 0:
            return None
        scores = {s: closes[s][i-1]/closes[s][i-61] for s in ("GLD", "TLT")}
        return prior.strongest(scores, 1)
    if held:
        if kind == PULL and i-entered >= 20:
            return None
        return None if above(closes[held], i, 10 if kind == PULL else 20) >= 0 else held
    if i < 200:
        return None
    if kind == PULL:
        if above(closes["SPY"], i, 200) <= 0:
            return None
        ratios = {s: v[i-1]/v[i-11] for s, v in closes.items() if s != "SPY"}
        limit = F(97, 100)
    else:
        ratios = {s: v[i-1]/max(highs[s][i-20:i]) for s, v in closes.items()
                  if above(v, i, 200) > 0}
        limit = F(22, 25)
    return min((s for s in ratios if ratios[s] <= limit),
               key=lambda s: (ratios[s], s), default=None)


def replay(panel, kind, stress, cap, dates):
    spot = kind == DIP
    require(kind in KINDS and stress in prior.COSTS and cap in (150, 450), "scenario")
    calendar = [r["ts"] for r in next(iter(panel.values()))]
    index = {t: i for i, t in enumerate(calendar)}
    require(panel.keys() == (set(b.b7.PAIR) if spot else b.b8.FUNDS)
            and calendar == sorted(set(calendar)) and calendar[-1] == dates[-1] < b.END
            and all([r["ts"] for r in rows] == calendar for rows in panel.values())
            and (not spot or tuple(calendar) == tuple(dates)), "panel mismatch")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    highs = {s: [F(r["h"]) for r in rows] for s, rows in panel.items()} if spot else {}
    entry, exit_cost, floor, band = (15, 25, 150, 50) if spot else (5, 5, 100, 25)
    buy, sell = F(stress*entry, 10000), F(stress*exit_cost, 10000)
    cash = mark = F(cap)
    fees = units = spent = stop = F(0)
    held = None
    entered = -1
    marks, signals, exits, trips, stops = [], [], [], [], []
    sides = 0
    cooldown = False

    def close(price, stopped):
        nonlocal cash, fees, held, sides
        gross = units*price
        require(gross >= 10, "stranded dust")
        fee = gross*sell
        cash += gross-fee
        fees += fee
        exits.append(ts)
        trips.append((gross-fee)/spent-1)
        if stopped:
            stops.append(b.iso(ts))
        held = None
        sides += 1

    for ts in dates:
        if ts in index:
            i = index[ts]
            wanted = None if cooldown or ts == dates[-1] else target(
                kind, closes, highs, i, held, entered)
            cooldown = False
            price = F(panel[held][i]["o"]) if held else F(0)
            before = cash + units*price
            prior_fees = fees
            if held:
                gap = spot and price <= stop
                if gap or wanted != held:
                    require(i > entered, "same-open exit")
                    close(price, gap)
                    if gap:
                        wanted = None
            if wanted and not held:
                size = b.b7.buy(cash, cap, buy, floor, band)
                if size:
                    price = F(panel[wanted][i]["o"])
                    units = size/price
                    stop = price*F(22, 25)
                    spent = size*(1+buy)
                    cash -= spent
                    fees += size*buy
                    held, entered = wanted, i
                    sides += 1
            mark = cash + (units*price if held else 0)
            require(cash >= 0 and mark+fees-prior_fees == before, "ledger imbalance")
        marks.append(mark)
        signals.append(held)
        # Resting orders execute after this open mark. Never use this low
        # for today's signal, opening price, position or account valuation.
        if spot and held and F(panel[held][index[ts]]["l"]) <= stop:
            close(stop, True)
            cooldown = True
    require(held is None and sides == 2*len(trips), "unclosed sleeve")
    annual = F(len(exits)*365, len(dates)-1)
    rolling = max((sum(t <= u < t+365*b.DAY for u in exits) for t in exits), default=0)
    mean = 10000*sum(trips, F(0))/len(trips) if trips else None
    info = dict(sides=sides, trips=len(trips), dust=0, fees_usd=str(fees), stop_dates=stops,
                annualized=str(annual), rolling365=rolling, mean_bps=str(mean) if trips else None,
                turnover_ok=max(annual, rolling) <= 25 if spot else None,
                expectancy_ok=mean is not None and mean >= 150 if spot and stress == 2 else None)
    return marks, signals, info


def combine(*sleeves):
    return [50+sum(day) for day in zip(*sleeves, strict=True)]


def diagnostic(macro, crypto, kind, dates, lead):
    etf = b.sleeve(macro, 150, 2, False, dates)
    coin = b.sleeve(crypto, 150, 2, True, dates)
    extra, _, info = replay(crypto if kind == DIP else macro, kind, 2, 150, dates)
    audit = b.audit(combine(etf[0], coin[0], extra), dates)
    delta = {k: F(audit["exact"][k])-F(lead["exact"][k]) for k in ("net", "max_dd")}
    return dict(stress=2, caps_usd=[150]*3, reserve_usd=50, sides=[etf[2], coin[2], info["sides"]],
                audit=audit, lead=lead, delta_pp={k: b.pct(x) for k, x in delta.items()},
                exact_delta_pp={k: str(100*x) for k, x in delta.items()})


def campaign(macro, panels, dates=b.DATES):
    require(tuple(panels) == b.VENUES and len(dates) > 1 and
            tuple(dates) == tuple(range(dates[0], dates[-1]+b.DAY, b.DAY)), "alignment")
    leads = {}
    for stress in prior.COSTS:
        etf = b.sleeve(macro, 225, stress, False, dates)[0]
        for venue, panel in panels.items():
            coin = b.sleeve(panel, 225, stress, True, dates)[0]
            leads[venue, stress] = combine(etf, coin)
    result = dict(status="NOT_QUALIFIED", scope="Train+Val", tier3_locked=True,
                  holdout_accessed=False, paid_usd=0, owner_btc_excluded="0.000207247",
                  initial_usd=500, reserve_usd=50, days=len(dates), start=b.iso(dates[0]),
                  end_exclusive=b.iso(dates[-1]+b.DAY), candidates={},
                  lead={v: [b.audit(leads[v, k], dates) for k in prior.COSTS] for v in panels})
    for kind in KINDS:
        spot = kind == DIP
        books, blends = {}, {}
        base, paired = [], [[] for _ in prior.COSTS]
        for name, panel in (panels if spot else {"macro": macro}).items():
            books[name] = []
            for k, stress in enumerate(prior.COSTS):
                sleeve, signals, info = replay(panel, kind, stress, 450, dates)
                marks = combine(sleeve)
                row = dict(stress=stress, **info, **b.audit(marks, dates), vs_lead={})
                for venue in ([name] if spot else panels):
                    comp = prior.compare_lead(marks, leads[venue, stress])
                    row["vs_lead"][venue] = comp
                    if stress == 2 and marks[-1] > 500 and comp["below_045"]:
                        blends[venue] = diagnostic(macro, panels[venue], kind, dates,
                                                   result["lead"][venue][k])
                books[name].append(row)
                if spot:
                    paired[k].append(b.returns(marks))
                    if stress == 1:
                        base.append((marks, signals, info["sides"]))
        result["candidates"][kind] = dict(books=books, blends=blends,
                                          concordance=b.compare(*base, paired) if spot else None)
    return result


def run():
    report = campaign(*prior.inputs())
    report["inputs"] = {"macro": {"manifest_sha256": b.b8.PIN}}
    for venue, (manifest, payloads) in prior.PINS.items():
        report["inputs"][venue] = dict(manifest_sha256=manifest, trainval=payloads,
                                       bars_per_symbol=921, gaps=0, at_or_after_cutoff=0)
    return report


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    print(json.dumps(run(), sort_keys=True, allow_nan=False))
