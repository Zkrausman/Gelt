"""Batch 17. Frozen offline Train+Val comparisons, no input overrides."""
from datetime import date
from fractions import Fraction as F
import json
import sys

from research.campaigns import batch14_defensive_crisis_etf_trainval as etf
from research.campaigns import batch15_crypto_regime_bench_trainval as crypto

b, require = crypto.b, crypto.b.require
DECOR, MOM, BASE = "decorrelation", "momentum20", "crypto_55_20"
LEAD = "macro6_120"


def sign(x):
    return (x > 0) - (x < 0)


def rho(x, y):
    """Encode r as sign(r)*r², so no irrational root is ever rounded."""
    require(len(x) == len(y) == 20, "need 20 matched returns")
    _, _, a, c, aa, cc, ac = b.moments(x, y)
    cov = 20*ac-a*c
    var = (20*aa-a*a)*(20*cc-c*c)
    return F(cov*abs(cov), var) if var else None


def compare(left, right):
    """Compare sums of two signed roots. Equal signs allow squaring both.

    The squared difference of magnitudes reduces to a rational plus two
    signed roots. Compare those roots to the rational by squaring once more.
    """
    a, c = left
    d, e = right
    s, t = sign(a+c), sign(d+e)
    if s != t or not s:
        return sign(s-t)
    u, v = 4*a*c, -4*d*e
    threshold = abs(d)+abs(e)-abs(a)-abs(c)
    p, q = sign(u+v), sign(threshold)
    if p != q or not p:
        return s*sign(p-q)
    # Compare 2*root(u*v) to threshold² - |u| - |v| by signed squares.
    gap = threshold**2-abs(u)-abs(v)
    return s*p*sign(4*u*v-gap*abs(gap))


def pick(changes):
    best, winner = (-F(1, 100), F(0)), None
    for symbol in sorted(changes):
        now, old = changes[symbol]
        if now is not None and old is not None and compare((now, -old), best) < 0:
            best, winner = (now, -old), symbol
    return winner


def matched(spy, closes, friday):
    start = min(next(iter(closes.values())))
    sessions = sorted(t for t in spy if start <= t <= friday)
    if len(sessions) < 26:
        return None, None
    keys = sessions[-26:]
    market = b.returns([spy[t] for t in keys])
    scores, changes = {}, {}
    for symbol, values in closes.items():
        series = [values[t] for t in keys]
        r = b.returns(series)
        changes[symbol] = rho(r[5:], market[5:]), rho(r[:-5], market[:-5])
        scores[symbol] = series[-1]/series[-21]
    return pick(changes), crypto.prior.strongest(scores, 1)


def fridays(dates):
    anchor = next(t for t in dates if date.fromisoformat(b.iso(t)).weekday() == 4)
    accepted = []
    for t in dates:
        if (t-anchor) % (14*b.DAY) == 0 and t+b.DAY <= dates[-1]:
            if len(accepted) >= 26 and t-accepted[-26] < 365*b.DAY:
                continue
            accepted.append(t)
    return accepted


def plans(macro, panel, dates):
    spy = {r["ts"]: F(r["c"]) for r in macro["SPY"]}
    closes = {s: {r["ts"]: F(r["c"]) for r in rows} for s, rows in panel.items()}
    require(all(tuple(v) == dates for v in closes.values()), "crypto gap")
    signals = {DECOR: {}, MOM: {}}
    for friday in fridays(dates):
        decor, mom = matched(spy, closes, friday)
        signals[DECOR][friday+b.DAY] = decor
        signals[MOM][friday+b.DAY] = mom
    daily = {s: list(v.values()) for s, v in closes.items()}
    signals[BASE] = {}
    held = None
    for i in range(56, len(dates)):
        held = b.b8.choose(daily, i, i, held, 55, 20, False)
        signals[BASE][dates[i]] = held
    return signals


def replay(panel, dates, signals, stress, lag):
    require(stress in etf.COSTS and lag in (0, 1), "scenario")
    buy, sell = F(15*stress, 10000), F(25*stress, 10000)
    cash, fees, units = F(225), F(0), F(0)
    held = None
    marks, trips = [], []
    refused = dust = 0
    for i, ts in enumerate(dates):
        wanted = signals.get(ts-lag*b.DAY, held) if ts != dates[-1] else None
        gross = units*F(panel[held][i]["o"]) if held else F(0)
        before, cost = cash+gross, F(0)
        if held and held != wanted:
            require(gross > 0 and entered < ts, "invalid exit")
            # Mark a hypothetical full liquidation for diagnostics only.
            # A sub-$10 exit invalidates the screen even if P&L recovers.
            dust += gross < 10
            cost = gross*sell
            cash += gross-cost
            trips.append((gross-cost)/spent-1)
            held, gross = None, F(0)
        if wanted and not held:
            size = b.b7.buy(cash, 225, buy, 150, 50)
            if size:
                spent = size*(1+buy)
                require(size >= 150 and spent <= 225, "entry bounds")
                cash -= spent
                cost += size*buy
                units = size/F(panel[wanted][i]["o"])
                held, entered, gross = wanted, ts, size
            else:
                refused += 1
        marks.append(cash+gross)
        require(cash >= 0 and marks[-1]+cost == before, "ledger imbalance")
        fees += cost
    require(not held, "unfinished")
    mean = 10000*sum(trips, F(0))/len(trips) if trips else None
    return marks, len(trips), fees, mean, refused, dust


def book(panel, signals, kind, stress, lag):
    if kind == crypto.CAP:
        marks, _, info = crypto.replay(panel, b.DATES, kind, 225, stress, lag)
        mean = F(info["mean_net_bps"]) if info["trips"] else None
        return marks, info["trips"], F(info["fees_usd"]), mean, None, info["dust"]
    result = replay(panel, b.DATES, signals[kind], stress, lag)
    if kind == BASE:
        marks, _, sides, fees = crypto.delayed.replay(panel, stress, True, lag=lag)
        require(result[:3] == (marks, sides//2, fees), "Batch 10 mismatch")
    return result


def clear(audit):
    return not (audit["hard"]["count"] or audit["peak"]["count"])


def passes(row):
    return (not row["dust_exits"] and clear(row["account"])
            and row["expectancy_ok"] is not False)


def campaign(macro, panels):
    dates = b.DATES
    low_plan = etf.plan(macro, etf.VOL)
    require(b.identity(list(low_plan[0])) == b.b8.SESSION_PIN and
            low_plan[0][-1] == dates[-1] < b.END and set(panels) == set(b.VENUES),
            "cutoff alignment")
    schedules = {v: plans(macro, panels[v], dates) for v in b.VENUES}
    solo, joint = [], []
    for stress in etf.COSTS:
        for lag in (0, 1):
            lead, _, sides, fees = crypto.delayed.replay(macro, stress, False, lag=lag)
            low, _, info = etf.replay(macro, low_plan, etf.VOL, dates, 225, stress, lag)
            funds = {LEAD: (lead, sides, str(fees)),
                     etf.VOL: (low, info["sides"], info["fees_usd"])}
            for venue in b.VENUES:
                case = dict(venue=venue, stress=stress, lag=lag)
                for kind in (DECOR, MOM, BASE, crypto.CAP):
                    marks, trips, cost, mean, refused, dust = book(
                        panels[venue], schedules[venue], kind, stress, lag)
                    audit = b.audit([275+x for x in marks])
                    solo.append(dict(**case, strategy=kind, trips=trips, fees_usd=str(cost),
                                     final_usd=str(marks[-1]), net=str(marks[-1]/225-1),
                                     max_dd=str(max(b.losses(marks))), refusals=refused,
                                     dust_exits=dust,
                                     mean_net_bps=str(mean) if trips else None, account=audit,
                                     expectancy_ok=(mean is not None and mean >= 150)
                                     if stress == 2 else None))
                    if kind != crypto.CAP:
                        continue
                    for name, (fund, count, fee) in funds.items():
                        path = crypto.delayed.account(fund, marks)
                        joint.append(dict(**case, strategy=name, crypto=kind,
                                          crypto_trips=trips, crypto_fees_usd=str(cost),
                                          etf_trips=count//2, etf_fees_usd=fee,
                                          final_usd=str(path[-1]), account=b.audit(path)))
    screens = {k: all(passes(r)
                      for r in solo if r["strategy"] == k) for k in (DECOR, MOM, BASE, crypto.CAP)}
    return dict(status="NOT_QUALIFIED", scope="Train+Val", tier3_locked=True,
                route="ROUTE_SHADOW_ONLY", paid_usd=0, holdout_accessed=False,
                start=b.iso(dates[0]), end_exclusive=b.iso(b.END), days=len(dates),
                initial_usd=500, reserve_usd=50, sleeve_cap_usd=225,
                inputs=dict(macro=b.b8.PIN, sessions=b.b8.SESSION_PIN, venues=crypto.prior.PINS),
                fridays=[b.iso(t) for t in fridays(dates)], screens=screens,
                standalone=solo, barbell=joint)


def markdown(report):
    lines = ["# Batch 17 · BTC/ETH decorrelation and volatility-capped barbells", "",
             "Train+Val only · 2023-03-05 through 2025-09-10 · NOT_QUALIFIED · "
             "ROUTE_SHADOW_ONLY · tier3_locked: true", "",
             "## Crypto screens", "",
             "Require ≥150 mean net bp per completed trip at 2× in both venues and delays, "
             "with no account breaker episodes across the grid.", ""]
    for k, passed in sorted(report["screens"].items()):
        lines.append(f"- {k} — {'met' if passed else 'failed'}")
    decor = [r for r in report["standalone"] if r["strategy"] == DECOR and r["stress"] == 2]
    lines += ["", f"Decorrelation reached the return threshold in "
              f"{sum(r['expectancy_ok'] for r in decor)} of {len(decor)} cases at 2×. "
              f"{sum(bool(r['account']['peak']['count']) for r in decor)} had peak breaches.",
              "", "## Standalone · $225 active, $275 idle", "",
              "Net and maximum drawdown refer to the sleeve. Hard and peak count $500 account "
              "episodes at ≤$425 and ≥15% drawdown. Lag adds one available session per market. "
              "Values truncate to six decimals. [Exact results](batch17-decorrelation-volcap-bench.json) "
              "and [protocol](../specs/FLEET-691.md).", "",
              "Venue | Cost | Lag | Strategy | Trips | Mean net bp | Net % | Max DD % | Hard | Peak",
              "---|---:|---:|---|---:|---:|---:|---:|---:|---:"]
    for group in ("standalone", "barbell"):
        if group == "barbell":
            breaches = sum(not clear(r["account"]) for r in report["barbell"])
            lines += ["", "## crypto_55_20_volcap · $225 crypto, $225 ETF, $50 reserve", "",
                      f"Returns and drawdowns cover the combined $500 account. "
                      f"{breaches} of {len(report['barbell'])} paths breached a breaker.", "",
                      "Venue | Cost | Lag | ETF | Crypto trips | ETF trips | Net % | Max DD % | Hard | Peak",
                      "---|---:|---:|---|---:|---:|---:|---:|---:|---:"]
        for r in report[group]:
            a = r["account"]
            if group == "standalone":
                mean = r["mean_net_bps"]
                stats = [r["trips"], b.decimal(int(F(mean)*b.SCALE)) if mean else "—",
                         b.pct(F(r["net"])), b.pct(F(r["max_dd"]))]
            else:
                stats = [r["crypto_trips"], r["etf_trips"], a["percent"]["net"], a["percent"]["max_dd"]]
            lines.append(" | ".join(map(str, [r["venue"], str(r["stress"])+"×", r["lag"],
                                              r["strategy"], *stats, a["hard"]["count"],
                                              a["peak"]["count"]])))
    return "\n".join(lines)+"\n"


if __name__ == "__main__":
    sys.addaudithook(b.offline)
    require(len(sys.argv) == 1, "no overrides")
    print(json.dumps(campaign(*crypto.prior.inputs()), sort_keys=True, allow_nan=False))
