"""Frozen Batch 15 descriptive crypto bench. No external inputs or overrides."""
from fractions import Fraction as F
import json
import sys

from research.campaigns import batch10_barbell_500_robustness as delayed
from research.campaigns import batch11_orthogonal_bench_trainval as prior

b = prior.b
SLOW, CAP, DUAL = ("crypto_donchian_80_30", "crypto_55_20_volcap", "crypto_dual_30_90_mom")
LIMIT = F(4, 100)


def quiet(values, i):
    # Twenty completed simple returns, population variance. Strict upper bound.
    r = [values[j]/values[j-1]-1 for j in range(i-20, i)]
    return 20*sum(x*x for x in r)-sum(r)**2 < (20*LIMIT)**2


def target(kind, closes, i, held):
    if kind == DUAL:
        if i < 91 or (i-91) % 14:
            return held
        scores = {}
        for s, v in closes.items():
            short, long = v[i-1]/v[i-31]-1, v[i-1]/v[i-91]-1
            if min(short, long) > 0:
                scores[s] = (short+long)/2
        return min(scores, key=lambda s: (-scores[s], s), default=None)
    b.require(kind in (SLOW, CAP), "unknown strategy")
    length, stop = (80, 30) if kind == SLOW else (55, 20)
    if i <= length:
        return None
    pick = b.b8.choose(closes, i, i, held, length, stop, False)
    if kind == CAP and pick and not held and not quiet(closes[pick], i):
        return None
    return pick


def replay(panel, dates, kind, cap, stress, lag):
    b.require(cap in (225, 450) and stress in prior.COSTS and lag in (0, 1), "scenario")
    b.require(set(panel) == set(b.b7.PAIR) and len(dates) > 1 and
              tuple(dates) == tuple(range(dates[0], dates[-1]+b.DAY, b.DAY)) and
              all(tuple(r["ts"] for r in rows) == tuple(dates) for rows in panel.values()),
              "crypto alignment")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    buy, sell = F(15*stress, 10000), F(25*stress, 10000)
    cash, fees, units = F(cap), F(0), F(0)
    held = signal = None
    marks, positions, trips, exits = [], [], [], []
    sides = 0
    for i, ts in enumerate(dates):
        previous = signal
        signal = target(kind, closes, i, signal if lag else held)
        wanted = previous if lag else signal
        if i == len(dates)-1:
            wanted = None
        gross = units*F(panel[held][i]["o"]) if held else F(0)
        before, cost = cash+gross, F(0)
        if held and held != wanted:
            b.require(i > entered and gross >= 10, "same-session or dust exit")
            cost = gross*sell
            cash += gross-cost
            trips.append((gross-cost)/spent-1)
            exits.append(ts)
            held = None
            sides += 1
        if wanted and not held:
            size = b.b7.buy(cash, cap, buy, 150, 50)
            if size:
                spent = size*(1+buy)
                units = size/F(panel[wanted][i]["o"])
                cash -= spent
                cost += size*buy
                held, entered = wanted, i
                sides += 1
        mark = cash + (units*F(panel[held][i]["o"]) if held else 0)
        b.require(cash >= 0 and mark+cost == before, "ledger imbalance")
        fees += cost
        positions.append(held)
        marks.append(mark)
    b.require(held is None and sides == 2*len(trips), "unfinished")
    rate = F(365*len(trips), len(dates)-1)
    rolling = max((sum(t <= u < t+365*b.DAY for u in exits) for t in exits), default=0)
    mean = 10000*sum(trips, F(0))/len(trips) if trips else None
    info = dict(stress=stress, cap_usd=cap, lag_sessions=lag, sides=sides, dust=0,
                final_usd=str(cash), fees_usd=str(fees), net=str(cash/cap-1),
                max_dd=str(max(b.losses(marks))), trips=len(trips), annualized=str(rate),
                rolling365=rolling, turnover_ok=max(rate, rolling) <= 30,
                mean_net_bps=str(mean) if trips else None,
                expectancy_ok=(mean is not None and mean >= 150) if stress == 2 else None)
    return marks, positions, info


def scenario(panels, dates, kind, cap, lag, etfs):
    books, baseline, pairs = {}, [], [[] for _ in prior.COSTS]
    for venue in b.VENUES:
        books[venue] = []
        for k, stress in enumerate(prior.COSTS):
            marks, held, row = replay(panels[venue], dates, kind, cap, stress, lag)
            if cap == 225:
                etf, _, sides, fees = etfs[lag, stress]
                combined = [50+x+y for x, y in zip(etf, marks, strict=True)]
                row["combined"] = dict(etf_sides=sides, etf_fees_usd=str(fees),
                                       **b.audit(combined, dates))
            else:
                row["standalone"] = b.audit([x+50 for x in marks], dates)
            books[venue].append(row)
            pairs[k].append(b.returns(marks))
            if stress == 1:
                baseline.append((marks, held, row["sides"]))
    concordance = b.compare(*baseline, pairs)
    screens = concordance["concordant"] and all(
        row["turnover_ok"] and row["expectancy_ok"] is not False
        for rows in books.values() for row in rows)
    return dict(cap_usd=cap, lag_sessions=lag, books=books,
                concordance=concordance, descriptive_screens_met=screens)


def campaign(macro, panels, dates=b.DATES):
    b.require(set(panels) == set(b.VENUES), "both venues required")
    etfs = {(lag, k): delayed.replay(macro, k, False, lag=lag, dates=dates)
            for lag in (0, 1) for k in prior.COSTS}
    return dict(status="NOT_QUALIFIED", scope="Train+Val", tier3_locked=True,
                route="ROUTE_SHADOW_ONLY", paid_usd=0, holdout_accessed=False,
                owner_btc_excluded="0.000207247", start=b.iso(dates[0]),
                end_exclusive=b.iso(dates[-1]+b.DAY), days=len(dates), reserve_usd=50,
                daily_vol_cap=str(LIMIT), candidates={
                    kind: [scenario(panels, dates, kind, cap, lag, etfs)
                           for lag in (0, 1) for cap in (225, 450)]
                    for kind in (SLOW, CAP, DUAL)})


def run():
    report = campaign(*prior.inputs())
    report["inputs"] = {"macro": dict(manifest_sha256=b.b8.PIN,
                                      sessions_sha256=b.b8.SESSION_PIN)}
    for venue, (pin, payloads) in prior.PINS.items():
        report["inputs"][venue] = dict(manifest_sha256=pin, trainval=payloads,
                                       bars_per_symbol=921, gaps=0, at_or_after_cutoff=0)
    return report


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    try:
        b.require(len(sys.argv) == 1, "no overrides")
        print(json.dumps(run(), sort_keys=True, allow_nan=False))
    except (OSError, ValueError, KeyError, TypeError, ArithmeticError) as exc:
        sys.exit("NOT_SCORED: " + str(exc))
