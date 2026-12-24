"""Batch 24. Entry-only sleeve drawdown throttles on pinned Train+Val."""
from collections import Counter
from dataclasses import dataclass, field
from fractions import Fraction as F
from itertools import product
import json
import sys

from research.campaigns import batch23_btcgate_invvol_trainval as previous

b, base, prior, require = previous.b, previous.base, previous.prior, previous.require
audit = previous.last
GRID = (None, 640, 720, 800, 880, 960)  # basis points, None is the fixed control
CENTER = 800
FLAT = 20


@dataclass
class Throttle:
    threshold: int | None
    peak: F = F(225)
    active: bool = False
    flat: int = 0

    def __post_init__(self):
        require(self.threshold in GRID, "threshold")

    def observe(self, equity, held, completed_flat=False):
        """One completed flat interval per traded open, never per calendar carry."""
        require(type(equity) is F and equity > 0, "sleeve equity")
        self.peak = max(self.peak, equity)
        if self.threshold is None:
            return None
        if self.active:
            if equity >= self.peak:
                self.active, self.flat = False, 0
                return "recoveries"
            if held:
                self.flat = 0
            elif completed_flat:
                self.flat += 1
                if self.flat == FLAT:
                    # A fresh episode starts here. The old loss cannot instantly
                    # rearm the throttle and leave a cash-only leg locked forever.
                    self.active, self.flat, self.peak = False, 0, equity
                    return "timeouts"
        elif held and 10000*(self.peak-equity) >= self.threshold*self.peak:
            self.active = True
            return "triggers"
        return None


@dataclass
class History:
    marks: list = field(default_factory=list)
    events: list = field(default_factory=list)
    notes: list = field(default_factory=list)
    # Cash on liquidation of the *incoming* holding before a normal switch.
    exit_cash: dict = field(default_factory=dict)
    invested: list = field(default_factory=list)

    def summary(self, dates, spot):
        start, end = dates[0], dates[-1]
        counts = Counter(k for ts, k in self.notes if start < ts <= end)
        result = audit.turnover(self.events, start, end, spot)
        for name in ("triggers", "recoveries", "timeouts", "half_entries", "floor_skips",
                     "active_sessions"):
            result[name] = counts[name]
        return result


def trade(book, guard, prices, wanted):
    """Risk is checked at the actual fill, after any ordinary exit and its fee."""
    old, units = book.symbol, book.units
    before, paid = book.cash+book.value(prices), book.fees
    notes = []
    if old and old != wanted:
        book.sell(prices, book.value(prices))
    # An exiting position was exposed over the preceding interval. Its
    # realized loss can throttle the replacement on this same open.
    mark = book.cash+book.value(prices)
    notes.append(guard.observe(mark, bool(old), completed_flat=not old))
    if wanted and not book.symbol:
        size = base.HALF if guard.active else base.FULL
        cap = 225*size
        book.buy(prices, wanted, cap/(1+book.fee))
        if not book.symbol:
            notes.append("floor_skips")
        else:
            if size == base.HALF:
                notes.append("half_entries")
            mark = book.cash+book.value(prices)
            notes.append(guard.observe(mark, True))
            require(book.value(prices) >= book.floor and
                    book.value(prices)*(1+book.fee) <= cap, "entry bounds")
    if guard.active:
        notes.append("active_sessions")
    require(book.cash >= 0 and book.units >= 0 and bool(book.units) == bool(book.symbol)
            and (not old or old != wanted or units == book.units)
            and mark+book.fees-paid == before, "sleeve conservation")
    return mark, [note for note in notes if note]


def replay(panel, calendar, plan, dates, stress, lag, threshold, *, spot=False):
    base.crisis.clock(dates)
    require(stress in (1, 2, 3) and lag in (0, 1) and calendar[-1] == dates[-1]
            and tuple(sorted(set(calendar))) == tuple(calendar) and len(plan) == len(calendar)
            and all(tuple(x["ts"] for x in rows) == tuple(calendar) for rows in panel.values())
            and (not spot or tuple(calendar) == tuple(dates)), "replay alignment")
    rate, floor, band = (25, 150, 50) if spot else (5, 100, 25)
    book = base.Sleeve(F(rate*stress, 10000), floor, band)
    guard, hist = Throttle(threshold), History()
    index = {t: i for i, t in enumerate(calendar) if t >= dates[0]}
    first, mark = min(index.values()), book.cash
    for ts in dates:
        if ts in index:
            i = index[ts]
            prices = {s: F(rows[i]["o"]) for s, rows in panel.items()}
            old, paid = book.symbol, book.fees
            hist.exit_cash[ts] = book.cash+book.value(prices)*(1-book.fee)
            target = None
            if i-lag >= first and ts < dates[-1]:
                signal = plan[i-lag]
                # A blocked crypto breakout never creates a virtual incumbent.
                target = previous.spot_target(signal, old, None) if spot else signal
            mark, notes = trade(book, guard, prices, target)
            hist.notes.extend((ts, n) for n in notes)
            if old != book.symbol:
                hist.events.append((ts, old, book.symbol, book.fees-paid))
        hist.marks.append(mark)
        hist.invested.append(bool(book.symbol))
    require(not book.symbol and not book.units and mark == book.cash, "terminal liquidation")
    if threshold is None:
        control = plan
        if spot:
            signals = prior.signals(panel, dates, prior.CENTER[0])
            control = [signals.get(t) for t in dates]
        expected, _ = base.replay(panel, calendar, control, [base.FULL]*len(calendar),
                                  dates, stress, lag, spot=spot)
        require(expected == hist.marks, "fixed control drift")
    return hist


def breaker(path, dates, legs, offset, reserve):
    """Separate permanent-stop counterfactual. The episode audit runs unbroken."""
    peak = path[0]
    for i, mark in enumerate(path):
        peak = max(peak, mark)
        if mark > 425 and 20*mark > 17*peak:
            continue
        cash, fills = F(reserve), {}
        for name, leg in legs.items():
            if not leg.invested[offset+i]:
                cash += leg.marks[offset+i]
                continue
            fill = next((t for t in dates[i+1:] if t in leg.exit_cash), None)
            fills[name] = b.iso(fill) if fill is not None else None
            if fill is not None:
                cash += leg.exit_cash[fill]
        done = None not in fills.values()
        return dict(trip=b.iso(dates[i]), hard=mark <= 425, peak=20*mark <= 17*peak,
                    next_opens=fills, flat=done,
                    cash_usd=b.decimal(int(cash*b.SCALE)) if done else None)
    return None


def evaluate(legs, offset, dates, bounds, threshold, reference):
    reserve = 500-225*len(legs)
    path = [reserve+sum(leg.marks[offset+i] for leg in legs.values())
            for i in range(len(dates))]
    stats = prior.stats(path)
    require(stats == base.stats(path), "episode disagreement")
    stop = breaker(path, dates, legs, offset, reserve)
    require(bool(stop) == bool(stats[2] or stats[3]), "stop disagreement")
    rolling = audit.rolling(path, bounds)
    if threshold in (None, CENTER):
        rolling["slices"] = [prior.display((r, d, int(h), int(p)))
                             for r, d, h, p in audit.slices(path, bounds)]
    return dict(threshold_bp=threshold, metrics=prior.display(stats), rolling=rolling,
                first_stop=stop, higher_net=bool(reference and stats[0] > reference[0]),
                lower_dd=bool(reference and stats[1] < reference[1]),
                sleeves={k: leg.summary(dates, k == "crypto") for k, leg in legs.items()}), stats


def comparison(dates, bounds, funds, stress, lag, offset=0, venue=None, spots=None):
    rows, reference = [], None
    for threshold in GRID:
        legs = {"etf": funds[threshold]}
        if spots is not None:
            legs["crypto"] = spots[threshold]
        row, stats = evaluate(legs, offset, dates, bounds, threshold, reference)
        if threshold is None:
            reference = stats
        rows.append(row)
    return dict(venue=venue, stress=stress, lag=lag, grid=rows)


def campaign(macro, panels):
    sessions = prior.aligned(macro, panels)
    _, picks = prior.fund_plan(macro, sessions, prior.CENTER[1])
    require((sessions, picks) == audit.etf.plan(macro, audit.etf.VOL), "ETF control")
    choices = {v: previous.spot_choices(panels[v]) for v in b.VENUES}
    full = tuple(range(sessions[0], b.END, b.DAY))
    start, end = (next(i for i, t in enumerate(full) if b.iso(t) == day)
                  for day in ("2021-12-31", "2022-12-31"))
    bear = full[start:end+1]
    common_windows, bear_windows = (list(prior.windows(ds)) for ds in (b.DATES, bear))
    cases, standalone = [], []
    for lag, stress in product((0, 1), (1, 2, 3)):
        funds = {x: replay(macro, sessions, picks, b.DATES, stress, lag, x) for x in GRID}
        history = {x: replay(macro, sessions, picks, full, stress, lag, x) for x in GRID}
        standalone.append(comparison(bear, bear_windows, history, stress, lag, start))
        for v in b.VENUES:
            spots = {x: replay(panels[v], b.DATES, choices[v], b.DATES, stress, lag, x,
                               spot=True) for x in GRID}
            cases.append(comparison(b.DATES, common_windows, funds, stress, lag,
                                    venue=v, spots=spots))
    return dict(status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", tier3_locked=True,
                holdout_accessed=False, scope="Train+Val", strategy="dd_throttle",
                start=b.iso(b.START), end_exclusive=b.iso(b.END), days=len(b.DATES),
                sleeve_usd=225, reserve_usd=50, standalone_idle_usd=275, hard_usd=425,
                peak_loss_pct=15, threshold_bp=GRID, flat_sessions=FLAT, half_usd="112.50",
                costs_bp_each_side=dict(crypto=25, etf=5),
                inputs=dict(root=str(b.b7.BASE), macro=b.b8.PIN, sessions=b.b8.SESSION_PIN,
                            crypto=audit.crypto.prior.PINS,
                            source={v: b.b7.PINS[f"trainval-{v}-1d"][0] for v in b.VENUES}),
                metrics=["net_pct", "max_dd_pct", "hard_episodes", "peak_episodes"],
                slice_columns=["net_pct", "max_dd_pct", "hard_hit", "peak_hit"],
                windows=[[b.iso(b.DATES[i]), b.iso(b.DATES[j])] for i, j in common_windows],
                bear_windows=[[b.iso(bear[i]), b.iso(bear[j])] for i, j in bear_windows],
                cases=cases, bear_2022=standalone)


def main():
    sys.addaudithook(b.offline)
    try:
        require(len(sys.argv) == 1, "no overrides")
        report = campaign(*audit.crypto.prior.inputs())
        print(json.dumps(report, sort_keys=True, allow_nan=False, separators=(",", ":")))
    except (OSError, ArithmeticError, KeyError, ValueError, TypeError) as exc:
        sys.exit("NOT_SCORED: "+str(exc))


if __name__ == "__main__":
    main()
