"""Batch 20. Frozen, offline joint stress of the Batch 18 and 19 rules."""
from dataclasses import dataclass
from fractions import Fraction as F
from itertools import product
import json
import sys

from research.campaigns import batch19_maker_crisis_alpha_trainval as crisis

prior, b, crypto, require = crisis.prior, crisis.b, crisis.crypto, crisis.require
FULL, HALF, QUARTER = crisis.FULL, crisis.HALF, crisis.QUARTER
RANKS = tuple(product((85, 90, 95), (97, 99)))
GRID = tuple(product(prior.SPOT, prior.FUNDS, RANKS))
CENTER = (*prior.CENTER, (90, 99))
NEIGHBORS = set(range(len(GRID))) - {GRID.index(CENTER)}
LIMITS = (10, 15)
BOOKS = ("barbell500", "unscaled", "scaled")


def weight(current, ordered, ranks):
    """Nearest ranks in the strictly preceding 252 variances, equivalent to ranking SD."""
    require(len(ordered) == 252 and ranks in RANKS, "percentiles")
    lo, hi = ((252*p-1)//100 for p in ranks)
    if current > ordered[hi]:
        return QUARTER
    return HALF if current > ordered[lo] else FULL


def exposures(spy):
    result = {r: [FULL]*len(spy) for r in RANKS}
    history = []
    for i in range(21, len(spy)):
        current = prior.variance(spy, i, 20)
        if len(history) >= 252:
            ordered = sorted(history[-252:])
            for ranks in RANKS:
                result[ranks][i] = weight(current, ordered, ranks)
        history.append(current)
    return result


def spot_plans(panel, dates):
    plans = {}
    for key in prior.SPOT:
        plan = prior.signals(panel, dates, key)
        plans[key] = [plan.get(t) for t in dates]
    closes = {s: [F(row["c"]) for row in rows] for s, rows in panel.items()}
    lead = [None]*len(dates)
    for i in range(56, len(dates)):
        lead[i] = b.b8.choose(closes, i, i, lead[i-1], 55, 20, False)
    plans["lead"] = lead
    return plans


@dataclass
class Sleeve:
    fee: F
    floor: int
    band: int
    cash: F = F(225)
    symbol: str | None = None
    units: F = F(0)
    size: F = FULL
    fees: F = F(0)
    entries: int = 0
    adds: int = 0
    trims: int = 0
    in_band: int = 0
    below_floor: int = 0

    def value(self, prices):
        return self.units*prices[self.symbol] if self.symbol else F(0)

    def sell(self, prices, gross):
        require(10 <= gross <= self.value(prices), "dust or oversell")
        self.units -= gross/prices[self.symbol]
        if not self.units:
            self.symbol = None
        self.cash += gross*(1-self.fee)
        self.fees += gross*self.fee

    def buy(self, prices, wanted, delta):
        gross = min(delta, self.cash/(1+self.fee))
        if gross <= self.band:
            self.in_band += 1
        elif gross < self.floor:
            self.below_floor += 1
        else:
            self.entries += int(self.symbol is None)
            self.adds += int(self.symbol is not None)
            self.symbol = wanted
            self.units += gross/prices[wanted]
            self.cash -= gross*(1+self.fee)
            self.fees += gross*self.fee

    def step(self, prices, wanted, size):
        require(size in (FULL, HALF, QUARTER), "weight")
        before, old_fees = self.cash+self.value(prices), self.fees
        target = 225*size/(1+self.fee)
        if wanted and target < self.floor:
            self.below_floor += 1
            wanted = None
        if self.symbol and wanted != self.symbol:
            self.sell(prices, self.value(prices))
        if wanted and (not self.symbol or self.size != size):
            delta = target-self.value(prices)
            if self.symbol and size < self.size:
                if -delta > self.band:
                    self.sell(prices, -delta)
                    self.trims += 1
                elif delta < 0:
                    self.in_band += 1
            elif delta > 0:
                self.buy(prices, wanted, delta)
        self.size = size
        mark = self.cash+self.value(prices)
        require(self.cash >= 0 and self.units >= 0 and mark+self.fees-old_fees == before,
                "sleeve imbalance")
        return mark

    def summary(self):
        return dict(entries=self.entries, adds=self.adds, trims=self.trims,
                    in_band=self.in_band, below_floor=self.below_floor,
                    fees_usd=b.decimal(int(self.fees*b.SCALE)))


def replay(panel, calendar, picks, weights, dates, stress, lag, spot=False, bands=True):
    crisis.clock(dates)
    require(stress in crisis.COSTS and lag in (0, 1)
            and len(picks) == len(calendar) == len(weights)
            and calendar[-1] == dates[-1] and tuple(sorted(set(calendar))) == tuple(calendar)
            and all(tuple(r["ts"] for r in rows) == tuple(calendar) for rows in panel.values())
            and (not spot or tuple(calendar) == tuple(dates)), "schedule")
    rate, floor, band = (25, 150, 50) if spot else (5, 100, 25)
    sleeve = Sleeve(F(rate*stress, 10000), floor, band if bands else 0)
    index = {t: i for i, t in enumerate(calendar) if t >= dates[0]}
    first = min(index.values())+lag
    marks = []
    mark = sleeve.cash
    for ts in dates:
        if ts in index:
            i = index[ts]
            prices = {s: F(rows[i]["o"]) for s, rows in panel.items()}
            # Delay both decisions on the traded calendar. No pre-start orders.
            pick, size = (picks[i-lag], weights[i-lag]) if first <= i and ts < dates[-1] else (None, FULL)
            mark = sleeve.step(prices, pick, size)
        marks.append(mark)
    require(sleeve.symbol is None and mark == sleeve.cash, "open position")
    return marks, sleeve.summary()


def stats(path):
    """Batch 18 episodes. Compute DD only at troughs between successive highs."""
    require(len(path) >= 2 and min(path) >= 50, "reserve")
    high = low = path[0]
    cutoff = high*F(17, 20)
    worst = F(0)
    hard = peak = 0
    below = deep = False
    for mark in path:
        if mark > high:
            if low < high:
                worst = max(worst, 1-low/high)
            high = low = mark
            cutoff = high*F(17, 20)
        elif mark < low:
            low = mark
        now, draw = mark <= 425, mark <= cutoff
        hard += now and not below
        peak += draw and not deep
        below, deep = now, draw
    return path[-1]/path[0]-1, max(worst, 1-low/high), hard, peak


def rolling(path, bounds):
    rows = [stats(path[i:j+1]) for i, j in bounds]

    def window(k):
        i, j = bounds[k]
        return dict(start=b.iso(b.DATES[i]), end=b.iso(b.DATES[j]), metrics=prior.display(rows[k]))

    return dict(count=len(rows), breached=sum(not prior.safe(x) for x in rows),
                worst_net=window(min(range(len(rows)), key=lambda k: rows[k][0])),
                worst_dd=window(max(range(len(rows)), key=lambda k: rows[k][1])))


def combined(spot, fund, bounds):
    path = crypto.delayed.account(spot[0], fund[0])
    require(path[0] == 500 and len(path) == len(b.DATES), "alignment")
    values = stats(path)
    require(values == prior.stats(path), "Batch 18 metrics")
    row = dict(metrics=prior.display(values), crypto=spot[1], etf=fund[1])
    if bounds:
        row["rolling"] = rolling(path, bounds)
    return row


def fund_paths(macro, sessions, picks, weights, stress, lag):
    def run(key, ranks=None, bands=True):
        sizes = weights[ranks] if ranks else [FULL]*len(sessions)
        return replay(macro, sessions, picks[key], sizes, b.DATES, stress, lag, bands=bands)

    paths = {(k, r): run(k, r) for k in prior.FUNDS for r in RANKS}
    key, ranks = CENTER[1:]
    paths["unscaled"] = run(key)
    paths["no_bands"] = run(key, ranks, False)
    if lag == 0:
        check = crisis.fund_book(macro, (sessions, picks[key]), weights[ranks], b.DATES, 225, stress)
        require(check[0] == [275+x for x in paths[key, ranks][0]], "Batch 19 scaling")
    ref, _, _ = prior.etf.replay(macro, (sessions, picks[key]), prior.etf.VOL, b.DATES, 225, stress, lag)
    require(ref == paths["unscaled"][0], "Batch 14 control")
    marks, _, sides, fees = crypto.delayed.replay(macro, stress, False, lag=lag)
    paths["lead"] = marks, dict(entries=sides//2, fees_usd=b.decimal(int(fees*b.SCALE)))
    return paths


def passes(values, limit):
    _, dd, hard, peak = values
    return not (hard or peak) and dd < F(limit, 100)


def fractions(groups):
    return {f"under_{limit}": dict(count=len(ids), fraction=str(F(len(ids), len(NEIGHBORS))))
            for limit, ids in groups.items()}


def scenario(venue, panel, plans, funds, stress, lag, bounds):
    def run(key, bands=True):
        return replay(panel, b.DATES, plans[key], [FULL]*len(b.DATES), b.DATES,
                      stress, lag, spot=True, bands=bands)

    spots = {key: run(key) for key in plans}
    coin, fund, ranks = CENTER
    if not lag:
        check = crisis.spot_book(panel, b.DATES, plans[coin][:-1]+[None], stress)
        require(F(check["final_usd"]) == 275+spots[coin][0][-1]
                and check["fills"] == spots[coin][1]["entries"], "Batch 19 taker")
    books = dict(barbell500=combined(spots["lead"], funds["lead"], bounds),
                 unscaled=combined(spots[coin], funds["unscaled"], bounds),
                 scaled=combined(spots[coin], funds[fund, ranks], bounds))
    control = combined(run(coin, False), funds["no_bands"], None)
    grid = []
    passed = {limit: set() for limit in LIMITS}
    for i, (c, f, r) in enumerate(GRID):
        spot, etf = spots[c], funds[f, r]
        values = stats(crypto.delayed.account(spot[0], etf[0]))
        if i in NEIGHBORS:
            for limit in LIMITS:
                if passes(values, limit):
                    passed[limit].add(i)
        grid.append(prior.display(values)+[spot[1]["entries"], etf[1]["entries"]])
    require(grid[GRID.index(CENTER)][:4] == books["scaled"]["metrics"], "grid center")
    return dict(venue=venue, stress=stress, lag=lag, books=books, zero_bands=control,
                grid=grid, plateau=fractions(passed)), passed


def campaign(macro, panels):
    sessions = prior.aligned(macro, panels)
    weights = exposures([F(r["c"]) for r in macro["SPY"]])
    picks = {k: prior.fund_plan(macro, sessions, k)[1] for k in prior.FUNDS}
    plans = {v: spot_plans(panels[v], b.DATES) for v in b.VENUES}
    bounds = list(prior.windows(b.DATES))
    cases = []
    common = {limit: NEIGHBORS.copy() for limit in LIMITS}
    for stress, lag in product(crisis.COSTS, (0, 1)):
        funds = fund_paths(macro, sessions, picks, weights, stress, lag)
        for venue in b.VENUES:
            case, passed = scenario(venue, panels[venue], plans[venue], funds, stress, lag, bounds)
            cases.append(case)
            for limit in LIMITS:
                common[limit] &= passed[limit]
    return dict(status="NOT_QUALIFIED", tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                scope="Train+Val", holdout_accessed=False, start=b.iso(b.START),
                end_exclusive=b.iso(b.END), days=len(b.DATES), cases=cases,
                inputs=dict(macro=b.b8.PIN, sessions=b.b8.SESSION_PIN, venues=crypto.prior.PINS),
                sleeve_usd=225, reserve_usd=50, crypto_etf_bands_usd=[50, 25],
                taker_bps_each_side=[25, 5], hard_usd=425, peak_loss_pct=15,
                metrics=["net_pct", "max_dd_pct", "hard", "peak"],
                grid_extra_columns=["crypto_entries", "etf_entries"],
                parameters=GRID, parameter_units="[[[entry,exit],cap_bp],[gain,vol],[half,quarter]]",
                center_index=GRID.index(CENTER), neighbors=len(NEIGHBORS), joint=fractions(common))


def markdown(report):
    cases, joint = report["cases"], report["joint"]
    n = report["neighbors"]
    lines = [
        "# Batch 20 · Does SPY scaling help the combined $500 account?",
        "",
        "**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**",
        "",
        "Pinned Train+Val only, 2023-03-05 through 2025-09-10 UTC. "
        "See the [protocol](../specs/FLEET-709.md) and [all settings](batch20-spyscale-barbell-plateau.json).",
        "",
    ]

    def metric(case, name, i):
        return F(case["books"][name]["metrics"][i])

    lower = [sum(metric(x, "scaled", i) < metric(x, "unscaled", i) for x in cases) for i in (0, 1)]
    unchanged = sum(all(v == x["books"]["scaled"][k] for k, v in x["zero_bands"].items()) for x in cases)
    lines.extend([
        f"- Scaling reduced net return in {lower[0]}/{len(cases)} comparisons with the unscaled pair. "
        f"It reduced maximum drawdown in {lower[1]}/{len(cases)} at displayed precision.",
        f"- Across all cases, **{joint['under_10']['count']}/{n}** neighbors stayed below 10% DD "
        f"and **{joint['under_15']['count']}/{n}** below 15%, each with zero breaker episodes.",
        "- These observations reuse overlapping markets and dates. No parameter was selected.",
        "",
        "## Three books at identical taker costs",
        "",
        "Lead combines macro6_120 with uncapped 55/20. Unscaled pairs crypto_55_20_volcap "
        "with macro6_lowvol_60. Scaled adds Batch 19 SPY sizing at the 90th and 99th percentiles. "
        "BTC/USD and ETH/USD use each venue’s daily panel. Macro-6 rotates QQQ, SMH, XLE, GLD and TLT.",
        "",
        "Use completed closes, next available opens and 25 bp crypto / 5 bp ETF each way before stress. "
        "Lag 1 adds one UTC day for crypto and one traded session for ETFs. Both ETF selection and size "
        "move together. Carry ETF marks over closures. Exit on the last open. These are modeled fills. "
        "The historical controls are repriced without maker discounts.",
        "",
        "Each cell shows **net % / max DD % · funded crypto + ETF entries · hard / peak episodes**. "
        "Rotations count as new positions. Top-ups are separate. Count episode starts at ≤$425 and "
        "≥15% peak loss without stopping the diagnostic path. Displays truncate to six decimal places.",
        "",
        "Venue | Cost | Lag | Lead | Unscaled | Scaled",
        "---|---:|---:|---|---|---",
    ])

    def label(x):
        return f"{x['venue']} | {x['stress']}× | {x['lag']}"

    def cell(book):
        net, dd, hard, peak = book["metrics"]
        return (f"{net} / {dd} · {book['crypto']['entries']} + {book['etf']['entries']} "
                f"· {hard} / {peak}")

    for x in cases:
        lines.append(" | ".join([label(x)]+[cell(x["books"][k]) for k in BOOKS]))
    lines.extend([
        "",
        "### Deadbands and free cash",
        "",
        "Only cash in the respective $225 sleeve can fund buys, including fees. The $50 reserve stays idle. "
        "Apply $50 crypto / $25 ETF bands and $150 / $100 buy floors. Full exits bypass bands. "
        "No same-name resizing except on ETF exposure changes. The quarter budget fails the ETF floor.",
        "",
        f"Removing both bands left displayed scaled metrics and sleeve summaries unchanged in "
        f"{unchanged}/{len(cases)} cases. Floor counts include repeated targets. "
        "The JSON includes the zero-band controls, entry counts and fees.",
        "",
        "Venue | Cost | Lag | ETF adds | ETF trims | ETF below floor | Crypto / ETF in band",
        "---|---:|---:|---:|---:|---:|---:",
    ])
    for x in cases:
        book = x["books"]["scaled"]
        fund = book["etf"]
        lines.append(f"{label(x)} | {fund['adds']} | {fund['trims']} | {fund['below_floor']} | "
                     f"{book['crypto']['in_band']} / {fund['in_band']}")
    lines.extend([
        "",
        "## Rolling six months",
        "",
        "737 overlapping slices per book and case carry positions and cash. Each slice starts "
        "a local peak and new episode counters. Dates include both opens, with earliest ties. "
        "Worst net and drawdown can occur in different windows.",
        "",
        "Venue | Cost | Lag | Book | Lowest net % | Start to end | Largest DD % | Start to end | Slices tripped",
        "---|---:|---:|---|---:|---|---:|---|---:",
    ])
    for x in cases:
        for key in BOOKS:
            roll = x["books"][key]["rolling"]
            a, z = roll["worst_net"], roll["worst_dd"]
            lines.append(f"{label(x)} | {key} | {a['metrics'][0]} | {a['start']} to {a['end']} | "
                         f"{z['metrics'][1]} | {z['start']} to {z['end']} | {roll['breached']}")
    lines.extend([
        "",
        "## Parameter sensitivity",
        "",
        "Cross paired Donchian 44/16, 55/20, 66/24 with 3.2%, 4%, 4.8% entry volatility caps, "
        "96/120/144-session gains, 16/20/24-session volatility and SPY ranks 85/90/95 × 97/99. "
        "The 20-session SPY variance must strictly exceed a nearest rank from 252 earlier "
        "observations for half or quarter exposure. Equal outcomes remain distinct settings.",
        "",
        "Each row excludes only the frozen center. Count zero episodes and strict DD limits "
        "before truncation. The joint count intersects parameter IDs across every row. "
        "The JSON grid follows parameter order, with metrics then funded entries by sleeve.",
        "",
        "Venue | Cost | Lag | Under 10% | Under 15% | Worst neighbor DD % | Total hard / peak episodes",
        "---|---:|---:|---:|---:|---:|---:",
    ])
    for x in cases:
        rows = [row for i, row in enumerate(x["grid"]) if i != report["center_index"]]
        counts = x["plateau"]
        worst = max(rows, key=lambda row: F(row[1]))[1]
        lines.append(f"{label(x)} | {counts['under_10']['count']}/{n} | "
                     f"{counts['under_15']['count']}/{n} | {worst} | "
                     f"{sum(r[2] for r in rows)} / {sum(r[3] for r in rows)}")
    return "\n".join(lines)+"\n"


def main():
    sys.addaudithook(b.offline)
    try:
        require(len(sys.argv) == 1, "no overrides")
        result = campaign(*crypto.prior.inputs())
        print(json.dumps(result, sort_keys=True, allow_nan=False, separators=(",", ":")))
    except (ValueError, OSError, TypeError, KeyError, ArithmeticError) as exc:
        sys.exit("NOT_SCORED: "+str(exc))


if __name__ == "__main__":
    main()
