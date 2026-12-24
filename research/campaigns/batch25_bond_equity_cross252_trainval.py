"""Batch 25. Cross-only bond/equity adaptation on the pinned Macro-6 prefix."""
from collections import Counter
from dataclasses import dataclass, field
from fractions import Fraction as F
from itertools import product
import json
import sys

from research.campaigns import batch14_defensive_crisis_etf_trainval as etf
from research.stats.drawdown_episodes import drawdown_episodes

b, require = etf.b, etf.require
CROSS = "bond_equity_cross252_monthly"
OWN = "qqq_tlt_own_momentum252_monthly"
LOW = etf.VOL
BASE_BP = (5, 10, 15)
MULTIPLIERS = (1, 2, 3)
COSTS = sorted({bp*k for bp, k in product(BASE_BP, MULTIPLIERS)})
LIMIT = F(3, 20)
CAP, RESERVE, IDLE = 225, 50, 225


def inputs():
    """Never invoke the combined preflight or enumerate the lake root."""
    macro = b.b8
    with b.b7.directory(b.b7.BASE / macro.MACRO) as root:
        etf.prior.private(root.stat(), directory=True)
        etf.prior.private((root / "manifest.json").lstat())
        meta = macro.macro_header(root)
        require(meta["end"] == b.END and meta["end_exclusive_utc"] == "2025-09-11T00:00:00Z"
                and meta["timeframe"] == "1d" and meta["holdout_materialized"] is False
                and meta["sessions"][-1] < b.END, "unsafe macro cutoff")
        for pin in meta["trainval"].values():
            etf.prior.private((root / (pin + ".json")).lstat())
        return macro.macro(root, meta)


def monthly(closes, i, rule):
    """i is the next open. The signal uses 253 closes ending at i-1."""
    require(i >= 253 and rule in (CROSS, OWN), "monthly rule or warmup")
    returns = {s: F(closes[s][i-1], closes[s][i-253])-1 for s in ("SPY", "QQQ", "TLT")}
    scores = ({"QQQ": returns["TLT"], "TLT": -returns["SPY"]} if rule == CROSS
              else {s: returns[s] for s in ("QQQ", "TLT")})
    best = min(scores, key=lambda s: (-scores[s], s))
    return best if scores[best] > 0 else None


def schedules(panel):
    calendar = tuple(r["ts"] for r in panel["SPY"])
    require(len(calendar) > 253 and set(panel) == b.b8.FUNDS
            and all(type(t) is int and t % b.DAY == 0 and 0 <= t < b.END for t in calendar)
            and calendar == tuple(sorted(set(calendar)))
            and all(tuple(r["ts"] for r in rows) == calendar for rows in panel.values()),
            "cutoff or alignment")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    months = [i for i in range(253, len(calendar))
              if b.iso(calendar[i-1])[:7] != b.iso(calendar[i])[:7]]
    require(months and months[0]+1 < len(calendar)-1, "no complete decision")
    first = months[0]
    # The monthly controls and native daily low-vol book all start flat at
    # the first eligible month-end. An absent key means no decision, not cash.
    plans = {rule: {i: monthly(closes, i, rule) for i in months} for rule in (CROSS, OWN)}
    plans[LOW] = {i: etf.target(closes, i, LOW) for i in range(first, len(calendar))}
    tlt = closes["TLT"]
    declining = {i: tlt[i-1]/tlt[i-253]-1 for i in range(253, len(calendar))
                 if tlt[i-1] < tlt[i-253]}
    return calendar, plans, declining


@dataclass
class Path:
    nav: list = field(default_factory=list)
    changes: list = field(default_factory=list)
    declining_entries: list = field(default_factory=list)
    refusals: list = field(default_factory=list)
    dust: list = field(default_factory=list)


def replay(panel, calendar, plan, declining, bp, lag):
    """Mark each traded open after costs. A calendar year has <=12 monthly decisions."""
    require(bp in COSTS and lag in (0, 1) and calendar[-1] < b.END, "replay scenario")
    rate = F(bp, 10000)
    cash, units, held = F(CAP), F(0), None
    path = Path()
    for i, ts in enumerate(calendar):
        decision = i-lag
        terminal = i == len(calendar)-1
        wanted = None if terminal else plan.get(decision, held)
        old = held
        gross = units * F(panel[held][i]["o"]) if held else F(0)
        before, fee = cash + gross, F(0)
        if held and held != wanted:
            if gross < 10:
                # A stranded position is still invested. Never invent an exit.
                path.dust.append(ts)
            else:
                fee = gross*rate
                cash += gross-fee
                held, units = None, F(0)
        if wanted and not held:
            size = b.b7.buy(cash, CAP, rate, 100, 25)
            if size:
                fee += size*rate
                cash -= size*(1+rate)
                held, units = wanted, size/F(panel[wanted][i]["o"])
                if held == "TLT" and decision in declining:
                    path.declining_entries.append((calendar[decision-1], ts, declining[decision]))
            else:
                path.refusals.append(ts)
        if old != held:
            path.changes.append((ts, old, held, fee, terminal))
        mark = cash + (units*F(panel[held][i]["o"]) if held else 0)
        require(cash >= 0 and units >= 0 and mark+fee == before, "sleeve conservation")
        path.nav.append(mark + IDLE + RESERVE)
    require(held is None or path.dust, "unsettled terminal book")
    return path


def summarize(calendar, path, first, last):
    """Local peak at the carried start mark. Events belong to (start, end]."""
    dates = calendar[first:last+1]
    marks = path.nav[first:last+1]
    require(len(dates) == len(marks) >= 2 and min(marks) >= RESERVE+IDLE, "account marks")
    loss = b.losses(marks)
    events = [e for e in path.changes if dates[0] < e[0] <= dates[-1]]
    switches = Counter(b.iso(t)[:4] for t, _, _, _, terminal in events if not terminal)

    def rows(items):
        return [b.iso(t) for t in items if dates[0] < t <= dates[-1]]

    # Breakers are computed independently of the descriptive episode extractor.
    hard = b.trips([v <= 425 for v in marks], dates)
    peak = b.trips([v >= LIMIT for v in loss], dates)
    net, dd = marks[-1]/marks[0]-1, max(loss)
    sleeve = [m-IDLE-RESERVE for m in marks]
    episodes = [dict(peak=b.iso(dates[e.peak]), trough=b.iso(dates[e.trough]),
                     recovery=None if e.recovery is None else b.iso(dates[e.recovery]),
                     depth=str(e.depth)) for e in drawdown_episodes(marks)]
    return dict(net=str(net), max_dd=str(dd), net_pct=b.pct(net), dd_pct=b.pct(dd),
                sleeve_net_pct=b.pct(sleeve[-1]/sleeve[0]-1), sleeve_dd_pct=b.pct(max(b.losses(sleeve))),
                hard=hard, peak=peak, episodes=episodes,
                trades=sum(old is not None for _, old, _, _, _ in events),
                entries=sum(new is not None for _, _, new, _, _ in events),
                fees_usd=str(sum((e[3] for e in events), F(0))),
                scheduled_switches=dict(switches), terminal_exits=sum(e[4] for e in events),
                floor_refusals=rows(path.refusals), dust=rows(path.dust),
                declining_tlt_entries=[dict(signal=b.iso(s), fill=b.iso(t), return_252=str(r))
                                       for s, t, r in path.declining_entries
                                       if dates[0] < t <= dates[-1]])


def comparison(candidate, control):
    better = F(candidate["net"]) > F(control["net"])
    risk = F(candidate["max_dd"]) <= F(control["max_dd"])
    return dict(higher_net=better, no_worse_dd=risk, improved=better and risk)


def reject(full, bear, delayed_double):
    """All comparisons use original ratios, never the rounded report columns."""
    reasons = []
    row = full[CROSS]
    if row["trades"] < 12:
        reasons.append("fewer_than_12_completed_trades")
    if max(row["scheduled_switches"].values(), default=0) > 12:
        reasons.append("annual_switch_limit")
    for label, book in (("full", row), ("2022", bear[CROSS])):
        if book["hard"]["count"] or book["peak"]["count"]:
            reasons.append(label+"_breaker")
        if book["dust"]:
            reasons.append(label+"_dust")
        if F(book["max_dd"]) >= LIMIT:
            reasons.append(label+"_drawdown")
    if delayed_double and F(row["net"]) <= 0:
        reasons.append("nonpositive_delayed_2x")
    for control in (OWN, LOW):
        if not comparison(row, full[control])["improved"]:
            reasons.append("no_dominance_vs_"+control)
    return reasons


def campaign(panel):
    require(b.identity([r["ts"] for r in panel["SPY"]]) == b.b8.SESSION_PIN, "macro session pin")
    calendar, plans, declining = schedules(panel)
    start = min(plans[CROSS])-1
    dec = [max(i for i, t in enumerate(calendar) if b.b8.year(t) == year) for year in (2021, 2022)]
    cases = []
    for lag, bp in product((0, 1), COSTS):
        costs = [(base, k) for base, k in product(BASE_BP, MULTIPLIERS) if base*k == bp]
        paths = {name: replay(panel, calendar, plan, declining, bp, lag)
                 for name, plan in plans.items()}
        windows = {}
        for window, left, right in (("full", start, len(calendar)-1), ("bear_2022", *dec)):
            rows = {name: summarize(calendar, path, left, right) for name, path in paths.items()}
            rows["vs"] = {name: comparison(rows[CROSS], rows[name]) for name in (OWN, LOW)}
            windows[window] = rows
        failed = reject(windows["full"], windows["bear_2022"], lag == 1 and any(k == 2 for _, k in costs))
        cases.append(dict(bp_each_side=bp, base_bp_and_multiplier=costs,
                          lag_sessions=lag, rejected_for=failed, **windows))
    return dict(batch=25, strategy=CROSS, status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY",
                tier3_locked=True, holdout_accessed=False, owner_btc_floor="0.000207247",
                scope="Train+Val", sleeve_usd=CAP, reserve_usd=RESERVE, inactive_usd=IDLE,
                floor_usd=100, hard_usd=425, peak_loss_pct=15,
                source=dict(directory=b.b8.MACRO, manifest=b.b8.PIN, sessions=b.b8.SESSION_PIN,
                            count=len(calendar), warmup=b.iso(calendar[0]), start=b.iso(calendar[start]),
                            last=b.iso(calendar[-1]), end_exclusive=b.iso(b.END),
                            bear_marks=[b.iso(calendar[i]) for i in dec]),
                base_bp=BASE_BP, multipliers=MULTIPLIERS, own_confirmation=False,
                rejected=any(c["rejected_for"] for c in cases), cases=cases)


def main():
    sys.addaudithook(b.offline)
    try:
        require(len(sys.argv) == 1, "no overrides")
        report = campaign(inputs())
        print(json.dumps(report, sort_keys=True, allow_nan=False, separators=(",", ":")))
    except (OSError, ArithmeticError, KeyError, TypeError, ValueError) as exc:
        sys.exit("NOT_SCORED: "+str(exc))


if __name__ == "__main__":
    main()
