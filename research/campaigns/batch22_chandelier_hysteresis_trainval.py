"""Batch 22. Frozen exits and ETF switches on authenticated Train+Val prefixes."""
from fractions import Fraction as F
from itertools import product
import json
import sys

from research.campaigns import batch20_spyscale_barbell_plateau_trainval as base

prior, b, crypto, require = base.prior, base.b, base.crypto, base.require
etf = prior.etf
K = tuple(map(F, ("2.4", "2.7", "3.0", "3.3", "3.6")))
MARGINS = (400, 450, 500, 550, 600)  # basis points of the unsquared score
FUNDS = ((None, False), *product(MARGINS, (False, True)))
GRID = tuple(product((None, *K), FUNDS))
CENTERS = ((None, (None, False)), (F(3), (None, False)), (None, (500, False)),
           (None, (500, True)), (F(3), (500, False)), (F(3), (500, True)))
RISK = ("QQQ", "SMH", "XLE")
DEFENSIVE = ("GLD", "TLT")


def true_ranges(rows):
    previous = F(rows[0]["c"])
    result = [None]
    for row in rows[1:]:
        result.append(max(F(row["h"]), previous)-min(F(row["l"]), previous))
        previous = F(row["c"])
    return result


def stopped(highest, close, ranges, i, k):
    require(k in K and 21 <= i <= len(ranges), "range history")
    return close <= highest-k*sum(ranges[i-20:i], F(0))/20


def chandelier(panel, dates, k, lag):
    """Return fill-indexed targets. A delayed entry starts tracking on its fill day."""
    base.crisis.clock(dates)
    require(k in K and lag in (0, 1) and set(panel) == set(b.b7.PAIR) and
            all(tuple(x["ts"] for x in rows) == tuple(dates) for rows in panel.values()), "spot")
    closes = {s: [F(x["c"]) for x in rows] for s, rows in panel.items()}
    ranges = {s: true_ranges(rows) for s, rows in panel.items()}
    held = pending = highest = None
    fills = []
    for i in range(len(dates)):
        if held:
            last = closes[held][i-1]
            highest = last if highest is None else max(highest, last)
        if pending is not None:
            held, pending = pending[0], None
            highest = None
        elif i >= 56:
            if not held:
                pick = b.b8.choose(closes, i, i, None, 55, 20, False)
                if pick and prior.variance(closes[pick], i, 20) >= F(4, 100)**2:
                    pick = None
            else:
                pick = None if stopped(highest, last, ranges[held], i, k) else held
            if pick != held:
                if lag:
                    pending = (pick,)  # distinguish pending sale from no transition
                else:
                    held, highest = pick, None
        fills.append(held if i < len(dates)-1 else None)
    return fills


def fund_scores(macro, sessions):
    closes = {s: [F(x["c"]) for x in rows] for s, rows in macro.items() if s != "SPY"}
    scores = []
    for i in range(len(sessions)):
        regular, defensive = {}, {}
        if i >= 121:
            for s, values in closes.items():
                value = etf.score(values, i, etf.VOL)
                if value is not None and value > 0:
                    regular[s] = value
                if s in DEFENSIVE and (gain := values[i-1]/values[i-61]-1) > 0:
                    defensive[s] = gain**2
        scores.append((regular, defensive))
    return scores


def choose(scores, held, margin, fallback):
    require((margin, fallback) in FUNDS, "ETF setting")
    regular, defensive = scores
    pool = defensive if fallback and not any(s in regular for s in RISK) else regular
    best = min(pool, key=lambda s: (-pool[s], s), default=None)
    if margin and held in pool and pool[best] <= pool[held]*(1+F(margin, 10000))**2:
        return held
    return best


def replay(panel, calendar, signals, dates, stress, lag, setting=None):
    """Crypto signals already include lag. ETF comparisons use the pre-decision incumbent."""
    base.crisis.clock(dates)
    spot = setting is None
    require(stress in etf.COSTS and lag in (0, 1) and calendar[-1] == dates[-1]
            and len(calendar) == len(signals) and tuple(sorted(set(calendar))) == tuple(calendar)
            and all(tuple(x["ts"] for x in rows) == tuple(calendar) for rows in panel.values())
            and (not spot or tuple(calendar) == tuple(dates)), "replay clock")
    rate, floor, band = (25, 150, 50) if spot else (5, 100, 25)
    sleeve = base.Sleeve(F(rate*stress, 10000), floor, band)
    index = {ts: i for i, ts in enumerate(calendar) if ts >= dates[0]}
    first = min(index.values())
    mark = F(225)
    marks, events, positions = [], [], {}
    for ts in dates:
        if ts in index:
            i = index[ts]
            held, fees = sleeve.symbol, sleeve.fees
            target = None
            if ts < dates[-1]:
                if spot:
                    target = signals[i]
                elif i-lag >= first:
                    target = choose(signals[i-lag], positions.get(i-lag-1), *setting)
            prices = {s: F(rows[i]["o"]) for s, rows in panel.items()}
            mark = sleeve.step(prices, target, F(1))
            require(sleeve.symbol == target, "unfunded entry")
            positions[i] = sleeve.symbol
            if held != sleeve.symbol:
                events.append((ts, held, sleeve.symbol, sleeve.fees-fees))
        marks.append(mark)
    require(sleeve.symbol is None and marks[-1] == sleeve.cash, "unfinished")
    return marks, events


def turnover(events, start, end, spot):
    transitions = [e for e in events if start < e[0] <= end]
    times = [t for t, old, _, _ in transitions if not spot or old]
    annual = F(len(times)*365*b.DAY, end-start)
    peak = max((sum(t <= u < t+365*b.DAY for u in times) for t in times), default=0)
    fees = sum((e[3] for e in transitions), F(0))
    return dict(count=len(times), annualized=str(annual), rolling365=peak,
                within_limit=max(annual, peak) <= (30 if spot else 60),
                fees_usd=b.decimal(int(fees*b.SCALE)))


def combine(a, z):
    """Concatenate adjacent ranges. A crossing DD uses the left high and right low."""
    if a is None:
        return z
    if z is None:
        return a
    high, low, loss = a
    hi, lo, dd = z
    worst = max(loss, dd)
    if lo < high:
        worst = max(worst, 1-lo/high)
    return max(high, hi), min(low, lo), worst


def slices(path, bounds):
    # Two stacks keep the exact high, low and drawdown in amortized linear time.
    front, back = [], []
    start = after = 0
    for i, j in bounds:
        require(start <= i < j < len(path) and j >= after-1, "window order")
        while after <= j:
            mark = path[after]
            item = (mark, mark, F(0))
            back.append((item, combine(back[-1][1] if back else None, item)))
            after += 1
        while start < i:
            if not front:
                while back:
                    item, _ = back.pop()
                    front.append(combine(item, front[-1] if front else None))
            front.pop()
            start += 1
        _, low, dd = combine(front[-1] if front else None, back[-1][1] if back else None)
        yield path[j]/path[i]-1, dd, low <= 425, dd >= prior.LIMIT


def rolling(path, bounds):
    rows = list(slices(path, bounds))
    worst_net = min(range(len(rows)), key=lambda i: rows[i][0])
    worst_dd = max(range(len(rows)), key=lambda i: rows[i][1])
    return dict(worst_net_pct=b.pct(rows[worst_net][0]), net_window=worst_net,
                worst_dd_pct=b.pct(rows[worst_dd][1]), dd_window=worst_dd,
                breached=sum(h or p for _, _, h, p in rows))


def stable(sets):
    return {name: dict(count=len(ids), fraction=str(F(len(ids), 24)))
            for name, ids in sets.items()}


def scenario(venue, stress, lag, spots, funds, bounds):
    rows = []
    passed = {"off": set(), "on": set()}
    for i, (k, key) in enumerate(GRID):
        path = crypto.delayed.account(spots[k][0], funds[key][0])
        require(len(path) == len(b.DATES) and path[0] == 500, "account")
        values = base.stats(path)
        if (k, key) in CENTERS:
            require(prior.stats(path) == values, "audit disagreement")
        if k and key[0] and (k, key[0]) != (3, 500) and prior.safe(values):
            passed["on" if key[1] else "off"].add(i)
        rows.append(dict(metrics=prior.display(values), rolling=rolling(path, bounds)))
    return dict(venue=venue, stress=stress, lag=lag, grid=rows, stability=stable(passed),
                spot=[turnover(spots[k][1], b.START, b.DATES[-1], True) for k in (None, *K)],
                funds=[turnover(funds[key][1], b.START, b.DATES[-1], False) for key in FUNDS]), passed


def spot_paths(panel, schedules, stress, lag):
    result = {k: replay(panel, b.DATES, plan, b.DATES, stress, lag) for k, plan in schedules.items()}
    original = prior.signals(panel, b.DATES, prior.CENTER[0])
    picks = [original.get(t) for t in b.DATES]
    expected, _ = base.replay(panel, b.DATES, picks, [F(1)]*len(picks), b.DATES, stress, lag, spot=True)
    require(result[None][0] == expected, "Batch 20 spot control")
    return result


def fund_paths(macro, sessions, scores, dates, stress, lag):
    result = {key: replay(macro, sessions, scores, dates, stress, lag, key) for key in FUNDS}
    picks = [choose(pair, None, None, False) for pair in scores]
    expected, _ = base.replay(macro, sessions, picks, [F(1)]*len(picks), dates, stress, lag)
    require(result[None, False][0] == expected, "Batch 20 fund control")
    return result


def campaign(macro, panels):
    sessions = prior.aligned(macro, panels)
    scores = fund_scores(macro, sessions)
    require((sessions, tuple(choose(pair, None, None, False) for pair in scores)) ==
            etf.plan(macro, etf.VOL), "Batch 14 schedule")
    bounds = list(prior.windows(b.DATES))
    full = tuple(range(sessions[0], b.END, b.DAY))
    start, end = (next(i for i, t in enumerate(full) if b.iso(t) == day)
                  for day in ("2021-12-31", "2022-12-31"))
    cases, bear = [], []
    common = {name: set(range(len(GRID))) for name in ("off", "on")}
    for lag in (0, 1):
        plans = {}
        for venue, panel in panels.items():
            control = prior.signals(panel, b.DATES, prior.CENTER[0])
            plans[venue] = {None: [control.get(t-lag*b.DAY) for t in b.DATES]}
            plans[venue].update({k: chandelier(panel, b.DATES, k, lag) for k in K})
        for stress in etf.COSTS:
            funds = fund_paths(macro, sessions, scores, b.DATES, stress, lag)
            history = fund_paths(macro, sessions, scores, full, stress, lag)
            for key, (marks, events) in history.items():
                values = prior.stats([275+x for x in marks[start:end+1]])
                bear.append(dict(stress=stress, lag=lag, fund=FUNDS.index(key),
                                 metrics=prior.display(values),
                                 turnover=turnover(events, full[start], full[end], False)))
            for venue in b.VENUES:
                spots = spot_paths(panels[venue], plans[venue], stress, lag)
                case, passed = scenario(venue, stress, lag, spots, funds, bounds)
                cases.append(case)
                for name in common:
                    common[name] &= passed[name]
    return dict(status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", tier3_locked=True,
                scope="Train+Val", holdout_accessed=False, start=b.iso(b.START),
                end_exclusive=b.iso(b.END), days=len(b.DATES), sleeve_usd=225, reserve_usd=50,
                costs_bp_each_side=dict(crypto=25, etf=5), hard_usd=425, peak_loss_pct=15,
                inputs=dict(crypto=crypto.prior.PINS, macro=b.b8.PIN, sessions=b.b8.SESSION_PIN,
                            source={v: b.b7.PINS[f"trainval-{v}-1d"][0] for v in b.VENUES}),
                k=[None, *map(str, K)], funds=FUNDS,
                grid_indices=[[(None, *K).index(k), FUNDS.index(key)] for k, key in GRID],
                metrics=["net_pct", "max_dd_pct", "hard_episodes", "peak_episodes"],
                windows=[[b.iso(b.DATES[i]), b.iso(b.DATES[j])] for i, j in bounds],
                cases=cases, bear_2022=bear, joint=stable(common))


def markdown(report):
    cases = report["cases"]
    names = ("Control", "Trail", "Margin", "Margin + defense", "Both", "Both + defense")
    indices = [GRID.index(k) for k in CENTERS]
    lines = [
        "# Batch 22 · Can a trailing exit or switch margin improve the $500 barbell?",
        "",
        "**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**",
        "",
        "Pinned Train+Val from 2023-03-05 through 2025-09-10 UTC. "
        "See the [frozen rules](../specs/FLEET-717.md) and [all parameter results](batch22-chandelier-hysteresis.json).",
        "",
    ]

    def column(case, index, metric):
        return F(case["grid"][index]["metrics"][metric])

    def compare(index):
        up = sum(column(c, index, 0) > column(c, 0, 0) for c in cases)
        worse = sum(column(c, index, 1) > column(c, 0, 1) for c in cases)
        return f"{up}/12 higher net, {worse}/12 larger maximum drawdown"

    fallback_equal = sum(c["grid"][indices[4]] == c["grid"][indices[5]] for c in cases)
    lines.extend([
        "- **Combined changes** versus control · "+compare(indices[4])+".",
        "- **Chandelier alone** · "+compare(indices[1])+".",
        "- **Switch margin alone** · "+compare(indices[2])+".",
        f"- Enabling the defensive fallback left the combined center’s reported metrics and "
        f"rolling extremes unchanged in {fallback_equal}/12 cases. See the separate 2022 test below.",
        "",
        "## Paired account results",
        "",
        "Control uses crypto_55_20_volcap with macro6_lowvol_60. Trail replaces the 20-day "
        "low exit with a close at or below the highest held close less 3 × 20-day average true range. "
        "The peak starts on the fill day. Entry still requires a 55-day breakout and less than 4% "
        "20-day return volatility. BTC/USD and ETH/USD compete for one position.",
        "",
        "Margin adds a strict 5% advantage over the positive incumbent’s 120-session gain / "
        "20-session volatility. Defense switches to positive 60-session GLD/TLT gains only if "
        "QQQ, SMH and XLE have no eligible score. Both combines Trail and Margin. "
        "SPY supplies the ETF calendar and is excluded from ranking.",
        "",
        "The two fee-inclusive $225 sleeves retain their cash and leave $50 idle. Next-open "
        "taker costs start at 25 bp crypto and 5 bp ETF each way. Lag 1 adds one available open "
        "of that market. A delayed switch can reach the book after the next decision. "
        "ETF marks carry over closures. H/P counts episodes at equity ≤$425 or peak loss ≥15%. "
        "Continue the audit after breaches. These are hypothetical fills and overlapping histories.",
        "",
        "Each cell is **net % / max DD % / H / P**. Truncate percentages to six places.",
        "",
        "Venue | Cost | Lag | "+" | ".join(names),
        "---|---:|---:"+"|---"*len(names),
    ])

    def label(case):
        return f"{case['venue']} | {case['stress']}× | {case['lag']}"

    def cell(row):
        return " / ".join(map(str, row["metrics"]))

    for c in cases:
        lines.append(" | ".join([label(c)]+[cell(c["grid"][i]) for i in indices]))
    lines.extend([
        "",
        "## Turnover",
        "",
        "Cells show **count / annual rate / busiest 365 days**. Count completed crypto trips "
        "and ETF symbol changes including cash, once per rotation. The reference limits are "
        "30 trips and 60 changes per year. Turnover is independent of breaker stability.",
        "",
        "Venue | Cost | Lag | Crypto control | Trail | ETF control | Margin | Margin + defense",
        "---|---:|---:|---|---|---|---|---",
    ])

    def turns(row):
        annual = b.decimal(int(F(row["annualized"])*b.SCALE))
        return f"{row['count']} / {annual} / {row['rolling365']}"

    for c in cases:
        items = [c["spot"][i] for i in (0, 3)]+[c["funds"][i] for i in (0, 5, 6)]
        lines.append(" | ".join([label(c)]+list(map(turns, items))))
    lines.extend([
        "",
        "## Six-month stress",
        "",
        "Each path supplies 737 overlapping six-calendar-month slices. Positions and cash "
        "carry through. Each slice resets its peak and uses its own opening equity for net return. "
        "Report the earliest tied window for each extreme separately. The JSON covers every variant.",
        "",
        "Venue | Cost | Lag | Book | Lowest net % | Window | Highest DD % | Window | Slices tripped",
        "---|---:|---:|---|---:|---|---:|---|---:",
    ])
    for c in cases:
        for name, i in zip(names, indices, strict=True):
            roll = c["grid"][i]["rolling"]
            a, z = (" to ".join(report["windows"][roll[x+"_window"]]) for x in ("net", "dd"))
            lines.append(f"{label(c)} | {name} | {roll['worst_net_pct']} | {a} | "
                         f"{roll['worst_dd_pct']} | {z} | {roll['breached']}")
    lines.extend([
        "",
        "## Neighbor stability",
        "",
        "Cross k of 2.4, 2.7, 3, 3.3 and 3.6 with margins of 4%, 4.5%, 5%, 5.5% and 6%. "
        "For each fallback mode exclude only the 3 / 5% center. Require DD below 15% and "
        "zero H/P before rounding. The joint count intersects the same parameter IDs across "
        "all 12 cases. No setting was selected.",
        "",
        f"Jointly stable with defense off **{report['joint']['off']['count']}/24**, "
        f"with defense on **{report['joint']['on']['count']}/24**.",
        "",
        "Venue | Cost | Lag | Stable off | Stable on | Worst DD % across all 66 | Over turnover limits",
        "---|---:|---:|---:|---:|---:|---:",
    ])
    for c in cases:
        worst = max((r["metrics"][1] for r in c["grid"]), key=F)
        over = sum(not (c["spot"][i]["within_limit"] and c["funds"][j]["within_limit"])
                   for i, j in report["grid_indices"])
        lines.append(f"{label(c)} | {c['stability']['off']['count']}/24 | "
                     f"{c['stability']['on']['count']}/24 | {worst} | {over}/66")
    lines.extend([
        "",
        "The JSON grid follows grid_indices. Each pair indexes k and funds, and the corresponding "
        "spot and funds turnover arrays. Null denotes the original rule. Multipliers are exact "
        "fractions. Fund settings are [margin in bp, defense enabled]. Window indices are zero-based.",
        "",
        "## 2022 standalone ETF stress",
        "",
        "Only the $225 ETF sleeve trades. The other $275 stays idle. Carry prior holdings and "
        "balances from the pinned history. Compare 2021-12-31 and 2022-12-31 marks with a local peak. "
        "The table reports **account net % / DD % / H / P** and ETF changes in the year.",
        "",
        "Cost | Lag | Book | Net / DD / H / P | Changes",
        "---:|---:|---|---|---:",
    ])
    for row in report["bear_2022"]:
        if row["fund"] in (0, 5, 6):
            name = {0: names[0], 5: names[2], 6: names[3]}[row["fund"]]
            lines.append(f"{row['stress']}× | {row['lag']} | {name} | {cell(row)} | "
                         f"{row['turnover']['count']}")
    return "\n".join(lines)+"\n"


def main():
    sys.addaudithook(b.offline)
    try:
        require(len(sys.argv) == 1, "no overrides")
        report = campaign(*crypto.prior.inputs())
        print(json.dumps(report, allow_nan=False, sort_keys=True, separators=(",", ":")))
    except (OSError, ValueError, ArithmeticError, TypeError, KeyError) as exc:
        sys.exit("NOT_SCORED: "+str(exc))


if __name__ == "__main__":
    main()
