"""Offline Batch 23. Descriptive matched controls, no parameter selection."""
from fractions import Fraction as F
from functools import lru_cache
from itertools import product
import json
import sys

from research.campaigns import batch22_chandelier_hysteresis_trainval as last

b, base, prior, require = last.b, last.base, last.prior, last.require
SMA = (80, 90, 100, 110, 120)
RISK = (16, 18, 20, 22, 24)
GRID = tuple(product((None, *SMA), (None, *RISK)))
CENTERS = ((None, None), (100, None), (None, 20), (100, 20))
NAMES = ("control", "crypto_55_20_volcap_btcgate", "barbell500_invvol_bounded", "both")
EQUAL = (F(225), F(225))
BTC, ETH = b.b7.PAIR


def btc_up(closes, i, window):
    """Only completed closes through i-1. An exact tie blocks ETH."""
    require(window in SMA and 0 <= i <= len(closes), "SMA clock")
    return i >= window and window*closes[i-1] > sum(closes[i-window:i])


def spot_choices(panel):
    # Compute flat-book entries and incumbent exits separately. A rejected
    # or unfunded entry must never create a phantom held signal.
    closes = {s: tuple(F(r["c"]) for r in rows) for s, rows in panel.items()}
    choices = []
    for i in range(len(closes[BTC])):
        entry = last.crypto.target(last.crypto.CAP, closes, i, None)
        exits = frozenset(s for s in (BTC, ETH) if i >= 56 and
                          last.crypto.target(last.crypto.CAP, closes, i, s) is None)
        blocked = frozenset(n for n in SMA if entry == ETH and not btc_up(closes[BTC], i, n))
        choices.append((entry, exits, blocked))
    return choices


def spot_target(choice, held, window):
    entry, exits, blocked = choice
    if held:
        return None if held in exits else held
    return None if window in blocked else entry


def caps(etf_var, crypto_var):
    """Floor ETF's bounded inverse-SD weight to cents without evaluating a root.

    x <= 45000 * sigma_crypto / (sigma_etf + sigma_crypto) iff
    x^2 * var_etf <= (45000-x)^2 * var_crypto. Crypto gets the residual.
    """
    require(all(type(x) is F and x >= 0 for x in (etf_var, crypto_var)), "variance")
    if not etf_var and not crypto_var:
        return EQUAL
    a = etf_var.numerator * crypto_var.denominator
    z = crypto_var.numerator * etf_var.denominator
    lo, hi = 15000, 30001
    while hi-lo > 1:
        mid = (hi+lo)//2
        if mid*mid*a <= (45000-mid)**2*z:
            lo = mid
        else:
            hi = mid
    return F(lo, 100), F(45000-lo, 100)


def risk_schedule(funds, spot):
    # Frozen matched control returns prevent feedback from the candidate.
    # Cash days and carried ETF marks contribute their observed zero returns.
    require(len(funds) == len(spot) and all(type(x) is F and x > 0
            for path in (funds, spot) for x in path), "control marks")

    @lru_cache(maxsize=None)
    def at(i, window):
        require(window in RISK and 0 <= i <= len(funds), "risk clock")
        if i <= window:
            return EQUAL
        return caps(prior.variance(funds, i, window), prior.variance(spot, i, window))
    return at


def frames(macro, panel, sessions, dates, picks, choices, lag):
    """Align to opens. Delay the ETF by its own sessions, never calendar days."""
    require(lag in (0, 1) and len(picks) == len(sessions) and len(choices) == len(dates)
            and sessions[-1] == dates[-1] < b.END, "calendar")
    index = {ts: i for i, ts in enumerate(sessions) if ts >= dates[0]}
    first = min(index.values())
    prices = {}
    fund = None
    empty = (None, frozenset(), frozenset())
    for i, ts in enumerate(dates):
        j = index.get(ts)
        if j is not None:
            prices = {s: F(rows[j]["o"]) for s, rows in macro.items()}
            fund = picks[j-lag] if j-lag >= first else None
        spot = {s: F(rows[i]["o"]) for s, rows in panel.items()}
        choice = choices[i-lag] if i >= lag else empty
        yield ts, (prices, spot), j is not None, fund, choice


def transfer(books, values, limits):
    """Move only surplus idle cash into a sleeve below its target."""
    for i, j in ((0, 1), (1, 0)):
        donor, receiver = books[i], books[j]
        excess = donor.cash + values[i] - limits[i]
        gap = limits[j] - values[j] - receiver.cash
        shift = min(donor.cash, excess, gap)
        if shift > 0:
            donor.cash -= shift
            receiver.cash += shift
            return shift
    return F(0)


def execute(books, prices, targets, limits, resize):
    """Liquidate before funding. Changing caps never authorizes a forced exit."""
    require(sum(limits) == 450 and min(limits) >= 150 and max(limits) <= 300, "caps")
    before = sum(book.cash+book.value(px) for book, px in zip(books, prices))
    old = [(s.symbol, s.fees, s.units) for s in books]
    gross = F(0)
    for book, px, target, cap in zip(books, prices, targets, limits, strict=True):
        if book.symbol is None:
            continue
        value = book.value(px)
        if book.symbol != target:
            book.sell(px, value)
            gross += value
        elif resize and value-cap > book.band:
            book.sell(px, value-cap)
            book.trims += 1
            gross += value-cap
    moved = F(0)
    if resize:
        moved = transfer(books, [s.value(px) for s, px in zip(books, prices)], limits)
    for book, px, target, cap in zip(books, prices, targets, limits, strict=True):
        if target and (not book.symbol or resize):
            value = book.value(px)
            delta = (cap-value)/(1+book.fee)
            if delta > 0:
                book.buy(px, target, delta)
                gross += book.value(px)-value
    fees = F(0)
    for book, (held, paid, units), target in zip(books, old, targets, strict=True):
        require(book.cash >= 0 and book.units >= 0 and bool(book.units) == bool(book.symbol)
                and (resize or not held or held != target or units == book.units), "position")
        fees += book.fees-paid
    after = sum(book.cash+book.value(px) for book, px in zip(books, prices))
    require(after+fees == before and fees >= 0 and gross >= 0, "account conservation")
    return after+50, gross, moved


def simulate(tape, stress, lag, gate, risk, schedule):
    require((gate, risk) in GRID and stress in (1, 2, 3) and lag in (0, 1), "setting")
    books = (base.Sleeve(F(5*stress, 10000), 100, 25),
             base.Sleeve(F(25*stress, 10000), 150, 50))
    events = ([], [])
    path, highs = [], []
    peak, limits = F(500), EQUAL
    low = high = F(225)
    changed = frozen = blocked = 0
    traded = moved = F(0)
    for i, (ts, prices, session, fund, choice) in enumerate(tape):
        last_open = i == len(tape)-1
        held = books[1].symbol
        if not last_open and not held and gate in choice[2]:
            blocked += 1
        # Never retry an unfilled ETF order on a closed session.
        etf = fund if session else books[0].symbol
        targets = (None, None) if last_open else (etf, spot_target(choice, held, gate))
        resize = False
        # The capital guard can veto a scheduled change at the actual open.
        # Both decision and fill must be outside account drawdown.
        if risk and session and not last_open and i-lag > risk:
            current = 50+sum(s.cash+s.value(px) for s, px in zip(books, prices))
            if highs[i-lag-1] and highs[-1] and current >= peak:
                proposed = schedule(i-lag, risk)
                # Price drift can cross a deadband even at an unchanged cap.
                resize = True
                changed += int(proposed != limits)
                limits = proposed
                low, high = min(low, limits[0]), max(high, limits[0])
            else:
                frozen += 1
        previous = [(s.symbol, s.fees) for s in books]
        mark, gross, shift = execute(books, prices, targets, limits, resize)
        for s, log, (old, paid) in zip(books, events, previous):
            if old != s.symbol:
                log.append((ts, old, s.symbol, s.fees-paid))
        traded += gross
        moved += shift
        path.append(mark)
        peak = max(peak, mark)
        highs.append(mark == peak)
    require(path[0] == 500 and all(not s.symbol and not s.units for s in books)
            and path[-1] == 50+sum(s.cash for s in books), "unfinished account")
    return path, books, events, dict(etf_min_cents=int(100*low), etf_max_cents=int(100*high),
                                    changes=changed, drawdown_freezes=frozen, eth_vetoes=blocked,
                                    shifted_usd=b.decimal(int(moved*b.SCALE))), traded


def result(run, bounds, center):
    path, books, events, allocation, traded = run
    metrics = base.stats(path)
    if center:
        require(metrics == prior.stats(path), "episode disagreement")
    rows = list(last.slices(path, bounds))
    net = min(range(len(rows)), key=lambda i: rows[i][0])
    dd = max(range(len(rows)), key=lambda i: rows[i][1])
    rolling = dict(worst_net_pct=b.pct(rows[net][0]), net_window=net,
                   worst_dd_pct=b.pct(rows[dd][1]), dd_window=dd,
                   breached=sum(h or p for _, _, h, p in rows))
    if center:
        rolling["slices"] = [prior.display((r, d, int(h), int(p))) for r, d, h, p in rows]
    turnover = {}
    for i, name in enumerate(("etf", "crypto")):
        audit = last.turnover(events[i], b.START, b.DATES[-1], bool(i))
        audit.update(books[i].summary())  # includes costs of trims and additions
        if name == "crypto":
            audit["eth_entries"] = sum(new == ETH for _, _, new, _ in events[i])
        turnover[name] = audit
    multiple = traded*365/(500*(len(path)-1))
    return dict(metrics=prior.display(metrics), rolling=rolling, allocation=allocation,
                gross_turnover_year=b.decimal(int(multiple*b.SCALE)), turnover=turnover), metrics


def scenario(macro, panel, sessions, picks, choices, venue, stress, lag, bounds):
    tape = list(frames(macro, panel, sessions, b.DATES, picks, choices, lag))
    # Independently reconstruct both legs of Batch 20/22's fixed control.
    signals = prior.signals(panel, b.DATES, prior.CENTER[0])
    spot, _ = base.replay(panel, b.DATES, [signals.get(t) for t in b.DATES],
                          [F(1)]*len(b.DATES), b.DATES, stress, lag, spot=True)
    funds, _ = base.replay(macro, sessions, picks, [F(1)]*len(sessions), b.DATES, stress, lag)
    schedule = risk_schedule(funds, spot)
    grid, exact = [], []
    for key in GRID:
        run = simulate(tape, stress, lag, *key, schedule)
        if key == CENTERS[0]:
            require(run[0] == last.crypto.delayed.account(spot, funds), "control drift")
        row, metrics = result(run, bounds, key in CENTERS)
        row["higher_net"] = bool(exact and metrics[0] > exact[0][0])
        row["lower_dd"] = bool(exact and metrics[1] < exact[0][1])
        row["under_15_no_trips"] = prior.safe(metrics)
        exact.append(metrics)
        grid.append(row)
    return dict(venue=venue, stress=stress, lag=lag, grid=grid)


def campaign(macro, panels):
    sessions = prior.aligned(macro, panels)
    _, picks = prior.fund_plan(macro, sessions, prior.CENTER[1])
    require((sessions, picks) == last.etf.plan(macro, last.etf.VOL), "fund control")
    bounds = list(prior.windows(b.DATES))
    choices = {v: spot_choices(panels[v]) for v in b.VENUES}
    cases = [scenario(macro, panels[v], sessions, picks, choices[v], v, stress, lag, bounds)
             for lag, stress, v in product((0, 1), (1, 2, 3), b.VENUES)]
    return dict(status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", tier3_locked=True,
                holdout_accessed=False, scope="Train+Val", start=b.iso(b.START),
                end_exclusive=b.iso(b.END), days=len(b.DATES), reserve_usd=50,
                caps_usd=[150, 300], hard_usd=425, peak_loss_pct=15,
                costs_bp_each_side=dict(crypto=25, etf=5),
                inputs=dict(root=str(b.b7.BASE), macro=b.b8.PIN, sessions=b.b8.SESSION_PIN,
                            crypto=last.crypto.prior.PINS,
                            source={v: b.b7.PINS[f"trainval-{v}-1d"][0] for v in b.VENUES}),
                grid_columns=["btc_sma_days", "control_vol_days"],
                grid=GRID, centers=dict(zip(NAMES, map(GRID.index, CENTERS))),
                metrics=["net_pct", "max_dd_pct", "hard_episodes", "peak_episodes"],
                slice_columns=["net_pct", "max_dd_pct", "hard_hit", "peak_hit"],
                windows=[[b.iso(b.DATES[i]), b.iso(b.DATES[j])] for i, j in bounds],
                cases=cases)


def main():
    sys.addaudithook(b.offline)
    try:
        require(len(sys.argv) == 1, "no overrides")
        report = campaign(*last.crypto.prior.inputs())
        print(json.dumps(report, allow_nan=False, sort_keys=True, separators=(",", ":")))
    except (OSError, ValueError, ArithmeticError, TypeError, KeyError) as exc:
        sys.exit("NOT_SCORED: "+str(exc))


if __name__ == "__main__":
    main()
