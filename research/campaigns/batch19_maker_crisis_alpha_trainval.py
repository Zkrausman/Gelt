"""Batch 19. Offline sensitivity only, no execution or input overrides."""
from dataclasses import dataclass
from fractions import Fraction as F
from itertools import product
import json
import sys

from research.campaigns import batch18_volcap_lowvol_plateau_trainval as prior

b, etf, crypto, require = prior.b, prior.etf, prior.crypto, prior.require
MAKER = "crypto_55_20_volcap_maker_limit"
CRISIS = "macro6_lowvol_60_crisis_vol_target"
COSTS = (1, 2, 3)
RATES = (70, 85, 100)
PHASES = 20
DISCOUNT = F(10, 10000)
FULL, HALF, QUARTER = F(1), F(1, 2), F(1, 4)


def clock(dates):
    require(len(dates) >= 2 and dates[-1] < b.END and
            tuple(dates) == tuple(range(dates[0], dates[-1]+b.DAY, b.DAY)), "cutoff or gap")


def measures(path, fees, sides):
    net, dd, hard, peak = prior.stats(path)
    return dict(net=str(net), net_pct=b.pct(net), max_dd=str(dd), dd_pct=b.pct(dd),
                hard=hard, peak=peak, fees_usd=str(fees), sides=sides,
                initial_usd=str(path[0]), final_usd=str(path[-1]))


def spot_signals(panel, dates):
    clock(dates)
    require(set(panel) == set(b.b7.PAIR) and all(
        tuple(r["ts"] for r in rows) == tuple(dates) for rows in panel.values()), "spot alignment")
    closes = {s: [F(r["c"]) for r in rows] for s, rows in panel.items()}
    targets = []
    held = None
    for i in range(len(dates)-1):
        held = crypto.target(crypto.CAP, closes, i, held)
        targets.append(held)
    return targets+[None]


@dataclass
class Queue:
    """A phase is fixed before trading. Only an eligible crossing consumes a slot."""
    percent: int
    phase: int
    crossings: int = 0

    def __post_init__(self):
        require(self.percent in RATES and 0 <= self.phase < PHASES, "queue settings")

    def attempt(self, opening, low):
        limit = opening*(1-DISCOUNT)
        require(0 < low <= opening, "invalid low")
        if low >= limit:
            return None
        self.crossings += 1
        fill, self.phase = divmod(self.phase+self.percent*PHASES//100, PHASES)
        return limit if fill else None


def spot_book(panel, dates, targets, stress, percent=None, phase=0, reprice=False):
    """Take the next open or condition a one-day bid on a subsequent strict trade-through."""
    clock(dates)
    require(len(targets) == len(dates) and targets[-1] is None and stress in COSTS,
            "spot scenario")
    queue = None if percent is None else Queue(percent, phase)
    buy = F((25 if queue is None or reprice else 15)*stress, 10000)
    sell = F(25*stress, 10000)
    cash, units, fees = F(225), F(0), F(0)
    held = previous = None
    attempts = fills = exits = 0
    marks = [F(500)]
    for i, wanted in enumerate(targets):
        if held and wanted != held:
            gross = units*F(panel[held][i]["o"])
            require(gross >= 10 and i > entered, "dust or immediate exit")
            before = cash+gross
            charge = gross*sell
            cash += gross-charge
            fees += charge
            require(cash+charge == before, "spot exit imbalance")
            held, units = None, F(0)
            exits += 1
        if wanted and wanted != previous:
            require(previous is None and not held, "same-open reversal")
            attempts += 1
            row = panel[wanted][i]
            opening = F(row["o"])
            price = opening if queue is None else queue.attempt(opening, F(row["l"]))
            if price is not None:
                before = cash
                size = b.b7.buy(cash, 225, buy, 150, 50)
                require(size >= 150 and size*(1+buy) <= 225, "spot floor or cap")
                units = size/price
                charge = size*buy
                cash -= size+charge
                fees += charge
                held, entered = wanted, i
                fills += 1
                require(cash >= 0 and cash+units*price+charge == before, "spot entry imbalance")
        previous = wanted
        # This close is observed after any intraday limit fill. It cannot inform that bid.
        value = units*F(panel[held][i]["c"]) if held else F(0)
        marks.append(275+cash+value)
    require(not held and fills == exits, "unfinished spot book")
    return dict(**measures(marks, fees, fills+exits), attempts=attempts, fills=fills,
                crossings=queue.crossings if queue else None, sleeve_net=str(cash/225-1))


def average(rows, field):
    return sum((F(r[field]) for r in rows), F(0))/len(rows)


def sensitivity(panel, dates, targets, stress, percent, taker):
    maker, controls = [], []
    for phase in range(PHASES):
        args = (panel, dates, targets, stress, percent, phase)
        row = spot_book(*args)
        control = spot_book(*args, reprice=True)
        require(row["fills"] == control["fills"] and row["attempts"] == taker["attempts"],
                "unmatched controls")
        maker.append(row)
        controls.append(control)
    crossings = maker[0]["crossings"]
    require(all(r["crossings"] == crossings for r in maker), "crossing drift")
    fills = sum(r["fills"] for r in maker)
    require(100*fills == percent*PHASES*crossings, "conditional fill mismatch")
    net = average(maker, "net")
    matched = average(controls, "net")
    returns = [F(r["net"]) for r in maker]
    dd = max(F(r["max_dd"]) for r in maker)
    return dict(conditional_pct=percent, attempts=taker["attempts"], crossings=crossings,
                mean_fills=str(F(fills, PHASES)), net=str(net), net_pct=b.pct(net),
                min_pct=b.pct(min(returns)), max_pct=b.pct(max(returns)),
                mean_fees_usd=str(average(maker, "fees_usd")), worst_dd_pct=b.pct(dd),
                hard=sum(r["hard"] for r in maker), peak=sum(r["peak"] for r in maker),
                breached_paths=sum(bool(r["hard"] or r["peak"]) for r in maker),
                vs_taker_pp=b.pct(net-F(taker["net"])), matched_taker_net=str(matched),
                fee_effect_pp=b.pct(net-matched),
                phases=[dict(fills=r["fills"], net_pct=r["net_pct"], dd_pct=r["dd_pct"],
                             hard=r["hard"], peak=r["peak"], repriced_pct=t["net_pct"])
                        for r, t in zip(maker, controls, strict=True)])


def spot_cases(panels):
    cases = []
    for venue in b.VENUES:
        panel = panels[venue]
        targets = spot_signals(panel, b.DATES)
        for stress in COSTS:
            taker = spot_book(panel, b.DATES, targets, stress)
            rows = [sensitivity(panel, b.DATES, targets, stress, p, taker) for p in RATES]
            cases.append(dict(venue=venue, stress=stress, taker=taker, maker=rows))
    return cases


def regime(current, history):
    require(len(history) == 252, "percentile history")
    ordered = sorted(history)
    # Nearest ranks ceil(252*.90) and ceil(252*.99), zero indexed.
    if current > ordered[249]:
        return QUARTER
    return HALF if current > ordered[226] else FULL


def exposure(spy):
    """At open i only closes through i-1 and strictly earlier reference windows exist."""
    history = []
    weights = []
    for i in range(len(spy)):
        weight = FULL
        if i >= 21:
            current = prior.variance(spy, i, 20)
            if len(history) >= 252:
                weight = regime(current, history[-252:])
            history.append(current)
        weights.append(weight)
    return weights


@dataclass
class Fund:
    cash: F
    fee: F
    units: F = F(0)
    symbol: str | None = None
    fees: F = F(0)
    sides: int = 0
    refused: int = 0
    weight: F = FULL

    def value(self, prices):
        return self.units*prices[self.symbol] if self.symbol else F(0)

    def sell(self, prices, gross):
        require(gross >= 10 and gross <= self.value(prices), "ETF exit")
        self.units -= gross/prices[self.symbol]
        if not self.units:
            self.symbol = None
        self.cash += gross*(1-self.fee)
        self.fees += gross*self.fee
        self.sides += 1

    def step(self, prices, wanted, weight, cap):
        require(weight in (FULL, HALF, QUARTER), "exposure")
        before, old_fees = self.cash+self.value(prices), self.fees
        budget = cap*weight
        target = budget/(1+self.fee)
        if wanted and target < 100:
            wanted = None
            self.refused += 1
        if self.symbol and wanted != self.symbol:
            self.sell(prices, self.value(prices))
        if wanted and (not self.symbol or weight != self.weight):
            gross = self.value(prices)
            if self.symbol and weight < self.weight:
                if gross-target > 25:
                    self.sell(prices, gross-target)
            elif gross < target:
                size = min(target-gross, self.cash/(1+self.fee))
                if size >= 100:
                    self.units += size/prices[wanted]
                    self.symbol = wanted
                    self.cash -= size*(1+self.fee)
                    self.fees += size*self.fee
                    self.sides += 1
                else:
                    self.refused += 1
        self.weight = weight
        mark = self.cash+self.value(prices)
        require(self.cash >= 0 and self.units >= 0 and mark+self.fees-old_fees == before,
                "ETF ledger imbalance")
        return mark


def fund_book(macro, schedule, weights, dates, cap, stress):
    clock(dates)
    calendar, decisions = schedule
    require(stress in COSTS and cap in (225, 450) and len(calendar) == len(decisions) == len(weights)
            and calendar[-1] == dates[-1] < b.END, "ETF scenario")
    index = {ts: i for i, ts in enumerate(calendar)}
    book = Fund(F(cap), F(5*stress, 10000))
    mark = F(cap)
    marks, costs, sides, refused, states = [], [], [], [], []
    for ts in dates:
        if ts in index:
            i = index[ts]
            prices = {s: F(rows[i]["o"]) for s, rows in macro.items()}
            wanted = decisions[i] if ts != dates[-1] else None
            mark = book.step(prices, wanted, weights[i], cap)
            states.append((ts, weights[i]))
        marks.append(500-cap+mark)
        costs.append(book.fees)
        sides.append(book.sides)
        refused.append(book.refused)
    require(not book.symbol and marks[0] == 500, "unclosed or misaligned ETF book")
    return marks, costs, sides, refused, states


def interval(book, dates, start, end):
    marks, costs, sides, refused, states = book
    require(0 <= start < end < len(dates) == len(marks), "ETF window")
    levels = [w for t, w in states if dates[start] < t <= dates[end]]
    return dict(**measures(marks[start:end+1], costs[end]-costs[start], sides[end]-sides[start]),
                refused=refused[end]-refused[start], half_sessions=levels.count(HALF),
                quarter_sessions=levels.count(QUARTER))


def bear_pass(row):
    return F(row["max_dd"]) < F(1, 10) and not row["hard"] and not row["peak"]


def fund_cases(macro, sessions):
    schedule = etf.plan(macro, etf.VOL)
    weights = exposure([F(row["c"]) for row in macro["SPY"]])
    full = tuple(range(sessions[0], b.END, b.DAY))
    bear = [i for i, t in enumerate(full) if b.b8.year(t) == 2022]
    require(len(bear) == 365 and bear[0] > 0, "incomplete 2022")
    rows = []
    for cap, stress in product((225, 450), COSTS):
        for name, dates in (("full", full), ("common", b.DATES)):
            baseline = fund_book(macro, schedule, [FULL]*len(sessions), dates, cap, stress)
            original, _, info = etf.replay(macro, schedule, etf.VOL, dates, cap, stress, 0)
            require(baseline[0] == [500-cap+x for x in original] and
                    baseline[1][-1] == F(info["fees_usd"]) and baseline[2][-1] == info["sides"],
                    "Batch 14 control mismatch")
            scaled = fund_book(macro, schedule, weights, dates, cap, stress)
            slices = [(name, 0, len(dates)-1)]
            if name == "full":
                slices.append(("bear_2022", bear[0]-1, bear[-1]))
            for label, lo, hi in slices:
                a, z = (interval(run, dates, lo, hi) for run in (baseline, scaled))
                rows.append(dict(window=label, start=b.iso(dates[lo]), end=b.iso(dates[hi]),
                                 cap=cap, stress=stress, baseline=a, scaled=z,
                                 delta_net_pp=b.pct(F(z["net"])-F(a["net"])),
                                 delta_dd_pp=b.pct(F(z["max_dd"])-F(a["max_dd"])),
                                 delta_fees_usd=str(F(z["fees_usd"])-F(a["fees_usd"])),
                                 bear_pass=bear_pass(z) if label == "bear_2022" else None))
    return rows


def campaign(macro, panels):
    sessions = prior.aligned(macro, panels)
    require(b.END == 1757548800 and len(b.DATES) == 921 and len(sessions) == 1288, "cutoff")
    return dict(status="NOT_QUALIFIED", scope="Train+Val", tier3_locked=True,
                route="ROUTE_SHADOW_ONLY", holdout_accessed=False, paid_usd=0,
                start=b.iso(b.START), end_exclusive=b.iso(b.END), account_usd=500,
                inputs=dict(macro=b.b8.PIN, sessions=b.b8.SESSION_PIN, venues=crypto.prior.PINS),
                crypto=dict(signature=MAKER, cap_usd=225, hypothetical=True, phases=PHASES,
                            maker_bp=15, taker_bp=25, exit_bp=25, discount_bp=10,
                            cases=spot_cases(panels)),
                etf=dict(signature=CRISIS, reference_sessions=252, thresholds=[90, 99],
                         fee_bp=5, cases=fund_cases(macro, sessions)))


def markdown(report):
    spot = report["crypto"]["cases"]
    funds = report["etf"]["cases"]
    lines = [
        "# Batch 19 · Maker entries and crisis sizing", "",
        "**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**", "",
        "Pinned Train+Val through 2025-09-10 UTC. These are separate $500 simulations. "
        "Returns include modeled fees. The [protocol](../specs/FLEET-705.md) fixes the assumptions "
        "and the [JSON](batch19-maker-crisis-alpha.json) records the inputs and individual offsets.", "",
        "## Maker limits · BTC/USD and ETH/USD", "",
    ]

    def append(*values):
        lines.append(" | ".join(map(str, values)))

    def dollars(value):
        return b.decimal(int(F(value)*b.SCALE))

    for pct in RATES:
        rows = [m for x in spot for m in x["maker"] if m["conditional_pct"] == pct]
        wins = sum(F(m["net"]) > F(x["taker"]["net"]) for m, x in zip(rows, spot, strict=True))
        lines.append(f"- At {pct}% conditional fills, mean maker net beat next-open taker "
                     f"in {wins} of {len(rows)} venue and cost cases.")
    lines.extend([
        "", "The 100% case is hypothetical. A daily low cannot establish queue priority, "
        "maker status or an actual fill. A few missed trades can dominate modeled fee savings. "
        "Offsets reuse the same opportunities and are not independent samples.", "",
        "From 2023-03-05, crypto_55_20_volcap has $225 active and $275 idle. "
        "One bid per new signal sits 10 bp below the observed open for that day. "
        "Only a strictly lower low qualifies. A miss skips the signal. "
        "The FLEET-657 model uses 15 bp maker entry, 25 bp taker entry and 25 bp exits "
        "before stress. Account drawdown uses daily closing marks.", "",
        "### Next-open taker control", "",
        "Venue | Cost | Entries | Fees USD | Net % | DD % | Hard | Peak",
        "---|---:|---:|---:|---:|---:|---:|---:",
    ])
    for x in spot:
        t = x["taker"]
        append(x["venue"], str(x["stress"])+"×", t["fills"], dollars(t["fees_usd"]),
               t["net_pct"], t["dd_pct"], t["hard"], t["peak"])
    lines.extend([
        "", "### Conditional maker sensitivity", "",
        "Each row averages 20 deterministic offsets. Fills are whole orders on each path. "
        "Fee effect reprices identical limit fills at taker fees. The comparison to next-open "
        "taker also includes entry price and missed signals. Deltas are percentage points. "
        "H/P sums floor and peak episodes across offsets.", "",
        "Venue | Cost | Fill % | Crossed / bids | Mean fills | Mean fees USD | Mean net % | "
        "Net range % | vs taker | Fee effect | Worst DD % | H/P | Paths tripped / 20",
        "---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:",
    ])
    for x in spot:
        for m in x["maker"]:
            append(x["venue"], str(x["stress"])+"×", m["conditional_pct"],
                   f"{m['crossings']}/{m['attempts']}", m["mean_fills"], dollars(m["mean_fees_usd"]),
                   m["net_pct"], f"{m['min_pct']} to {m['max_pct']}", m["vs_taker_pp"],
                   m["fee_effect_pp"], m["worst_dd_pct"], f"{m['hard']}/{m['peak']}",
                   m["breached_paths"])
    lines.extend(["", "## SPY volatility and macro6_lowvol_60", ""])
    for cap in (225, 450):
        rows = [x for x in funds if x["cap"] == cap and x["window"] == "bear_2022"]
        lines.append(f"- At the ${cap} cap, {sum(x['bear_pass'] for x in rows)} of {len(rows)} "
                     "scaled 2022 cases stayed below 10% account DD with zero breaker trips.")
    lines.extend([
        "", "Scale to half the cap above the prior 252 observations’ 90th percentile of "
        "20-session SPY volatility and one quarter above the 99th. The $225 quarter target "
        "cannot fund a $100 entry and therefore goes to cash. The $450 quarter target can. "
        "The comparison includes this floor effect. ETF fees start at 5 bp per side.", "",
        "Each account starts with the cap plus idle cash. Marks use ETF opens carried over "
        "closures. H/P counts episodes at ≤$425 or ≥15% peak loss without interrupting the path. "
        "The 2022 slice carries prior gains and positions. Its first mark is the year-end baseline. "
        "The common window starts flat. No combination with the crypto book is implied.", "",
        "Changes are scaled minus baseline in percentage points. Fees are dollars. "
        "Counts of blocked buys include repeated below-floor targets. "
        "Displays truncate to six decimal places after exact comparisons.",
    ])
    for key, heading in (("bear_2022", "2022 bear check"), ("full", "Full ETF history"),
                         ("common", "Common window")):
        rows = [x for x in funds if x["window"] == key]
        sample = rows[0]["scaled"]
        lines.extend([
            "", f"### {heading} · {rows[0]['start']} to {rows[0]['end']}", "",
            f"Half-cap sessions {sample['half_sessions']}, quarter-cap sessions "
            f"{sample['quarter_sessions']}.", "",
            "Cap USD | Cost | Base net % | Scaled net % | Δ net | Base DD % | Scaled DD % | "
            "Δ DD | Base H/P | Scaled H/P | Base fees | Scaled fees | Base / scaled sides | Blocked buys",
            "---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:",
        ])
        for x in rows:
            a, z = x["baseline"], x["scaled"]
            append(x["cap"], str(x["stress"])+"×", a["net_pct"], z["net_pct"], x["delta_net_pp"],
                   a["dd_pct"], z["dd_pct"], x["delta_dd_pp"], f"{a['hard']}/{a['peak']}",
                   f"{z['hard']}/{z['peak']}", dollars(a["fees_usd"]), dollars(z["fees_usd"]),
                   f"{a['sides']}/{z['sides']}", z["refused"])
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
