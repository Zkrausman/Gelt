"""Batch 26B. Verify both daily partitions before opening any object."""
from decimal import Decimal
from fractions import Fraction as F
from itertools import product
import sys

from research.campaigns import batch11_orthogonal_bench_trainval as reference
from research.campaigns import batch23_btcgate_invvol_trainval as split
from research.campaigns import batch25_bond_equity_cross252_trainval as macro6
from research.campaigns import batch26_cmf28_readiness as cmf
from research.datalake import raw_volume_extract as raw
from research.factory.ledger import encode
from research.stats.drawdown_episodes import drawdown_episodes

b, require, volume = split.b, split.require, raw.volume
BASE = "crypto_55_20_volcap"
PAIR = b.b7.PAIR
LIMIT = F(3, 20)


def rational(value):
    """Render exact Fraction text even after hundreds of compounded switches."""
    # Decimal(int) is exact regardless of precision and leaves the process
    # integer string limit in place for unrelated input and output.
    numerator = str(Decimal(value.numerator))
    return numerator if value.denominator == 1 else numerator + "/" + str(Decimal(value.denominator))


def metrics(nav, dates, account=False):
    require(len(nav) == len(dates) and nav[0] == (500 if account else 225), "initial capital")
    loss = b.losses(nav)
    episodes = [dict(peak=b.iso(dates[e.peak]), trough=b.iso(dates[e.trough]),
                     recovery=None if e.recovery is None else b.iso(dates[e.recovery]),
                     depth=rational(e.depth)) for e in drawdown_episodes(nav)]
    net, dd = nav[-1]/nav[0]-1, max(loss)
    result = dict(net=rational(net), net_pct=b.pct(net), max_dd=rational(dd), dd_pct=b.pct(dd),
                  episodes=episodes)
    if account:
        result.update(hard=b.trips([x <= 425 for x in nav], dates),
                      peak=b.trips([x >= LIMIT for x in loss], dates))
    return result


def standalone(panel, dates, plan, fee, lag):
    """Reconstruct open marks from the actual funded fills, including both switch fees."""
    run = cmf.replay(panel, dates, plan, fee, lag)
    rate = F(fee, 10000)
    buys = {ts: (s, size) for s, ts, size in run["fills"]}
    exits = {row[2] for row in run["trips"]}
    cash, units, held, nav = F(225), F(0), None, []
    for i, ts in enumerate(dates):
        if ts in exits:
            gross = units*F(panel[held][i]["o"])
            require(gross >= 10, "dust")
            cash += gross*(1-rate)
            held = None
        if ts in buys:
            held, size = buys[ts]
            cash -= size*(1+rate)
            units = size/F(panel[held][i]["o"])
        nav.append(cash + (units*F(panel[held][i]["o"]) if held else 0))
    require(held is None and nav[-1] == run["cash"], "standalone drift")
    return dict(**metrics(nav, dates), fees_usd=rational(run["fees"]), trades=len(exits),
                refused=len(run["refused"]), hurdle_hits=sum(t[4] >= 150 for t in run["trips"]))


def sleeve_grid(source):
    dates, signals = cmf.plans(source)
    panel = source["bars"]
    # Use the same breakout universe as the candidate, including the
    # six-coin sensitivity, with the original VolCap close clock.
    control = split.prior.signals(panel, dates, split.prior.CENTER[0])
    signals[BASE] = {i: control.get(ts) for i, ts in enumerate(dates)}
    rows = []
    for fee, lag in product(cmf.FEES, (0, 1)):
        books = {rule: standalone(panel, dates, plan, fee, lag) for rule, plan in signals.items()}
        rows.append(dict(side_bp=fee, lag_days=lag, books=books))
    return rows, signals["cmf28"]


def combined(tape, stress, lag, schedule, candidate, enforce):
    """Batch 23 funding with a selectable spot target and next-open breaker exits."""
    books = (split.base.Sleeve(F(5*stress, 10000), 100, 25),
             split.base.Sleeve(F(25*stress, 10000), 150, 50))
    peak, limits, first_trip = F(500), split.EQUAL, None
    nav, highs, dates = [], [], []
    changes, moved = 0, F(0)
    for i, (ts, prices, session, fund, choice) in enumerate(tape):
        dates.append(ts)
        final = i == len(tape)-1
        require(not final or session, "terminal ETF open required")
        halted = enforce and first_trip is not None
        fund = fund if session else books[0].symbol
        spot = (split.spot_target(choice, books[1].symbol, None)
                if candidate is None else candidate.get(i-lag))
        if halted or final:
            spot = None
            if session:
                fund = None
        resize = False
        if schedule and session and not final and not halted and i-lag > 20:
            current = 50 + sum(s.cash+s.value(px) for s, px in zip(books, prices, strict=True))
            if highs[i-lag-1] and highs[-1] and current >= peak:
                proposed = schedule(i-lag, 20)
                changes += int(proposed != limits)
                limits, resize = proposed, True
        mark, _, transfer = split.execute(books, prices, (fund, spot), limits, resize)
        moved += transfer
        nav.append(mark)
        peak = max(peak, mark)
        highs.append(peak == mark)
        if first_trip is None and (mark <= 425 or mark <= peak*(1-LIMIT)):
            first_trip = b.iso(ts)
    require(all(not s.symbol and not s.units for s in books)
            and nav[-1] == 50+sum(s.cash for s in books), "unfinished account")
    return dict(**metrics(nav, dates, True), first_trip=first_trip, cap_changes=changes,
                transferred_usd=rational(moved), etf=books[0].summary(), crypto=books[1].summary())


def accounts(macro, panel, dates, sessions, picks, candidate):
    choices = split.spot_choices(panel)
    signals = split.prior.signals(panel, dates, split.prior.CENTER[0])
    rows = []
    for stress, lag in product((1, 2), (0, 1)):
        tape = list(split.frames(macro, panel, sessions, dates, picks, choices, lag))
        spot, _ = split.base.replay(panel, dates, [signals.get(t) for t in dates],
                                    [F(1)]*len(dates), dates, stress, lag, spot=True)
        funds, _ = split.base.replay(macro, sessions, picks, [F(1)]*len(sessions), dates, stress, lag)
        # Both books use the same frozen fixed-control marks, never candidate returns.
        risk = split.risk_schedule(funds, spot)
        for name, schedule in (("fixed", None), ("bounded_invvol_20", risk)):
            books = {}
            for rule, plan in ((BASE, None), ("cmf28", candidate)):
                audit = combined(tape, stress, lag, schedule, plan, False)
                stopped = (combined(tape, stress, lag, schedule, plan, True)
                           if audit["first_trip"] is not None else audit)
                books[rule] = dict(audit=audit, enforced=stopped)
            rows.append(dict(stress=stress, lag_days=lag, split=name, books=books))
    return rows


def campaign(sources, macro):
    require(sources.keys() == raw.SYMBOLS.keys(), "both venues required")
    pairs = {}
    for venue, source in sources.items():
        require(tuple(volume.validate(source)) == b.DATES and source["venue"] == venue
                and set(source["bars"]) == set(raw.SYMBOLS[venue]), "venue, roster or calendar")
        pairs[venue] = {s: source["bars"][s] for s in PAIR}
    sessions = split.prior.aligned(macro, pairs)
    _, picks = macro6.etf.plan(macro, macro6.LOW)
    results = {}
    for venue, panel in pairs.items():
        rows, plan = sleeve_grid(dict(sources[venue], bars=panel))
        results[venue] = dict(standalone=rows,
                              combined=accounts(macro, panel, b.DATES, sessions, picks, plan))
    results["coinbase"]["six_coin_sensitivity"] = sleeve_grid(sources["coinbase"])[0]
    return results


def run():
    checks = [raw.preflight(v)[0] for v in raw.SYMBOLS]
    report = dict(**volume.POLICY, batch="26B", scope="Train+Val", holdout_accessed=False,
                  start=b.iso(raw.START), end_exclusive=b.iso(raw.END), days=len(b.DATES),
                  owner_btc_floor="0.000207247", raw_manifests=checks,
                  historical_results=None, objects_opened=False, macro_loaded=False)
    if any(c["crossing_cutoff"] for c in checks):
        return dict(report, readiness=raw.BLOCKED, reason="daily_objects_span_cutoff")
    # Batch 11 checks all three cutoff-safe reference manifests, modes and
    # payloads. Verify the calendars before staging. The native projections
    # remain the source for both the candidate and VolCap crypto prices.
    macro, controls = reference.inputs()
    split.prior.aligned(macro, controls)
    require(macro == macro6.inputs(), "macro reference mismatch")
    inputs = {v: raw.staged(v) for v in raw.SYMBOLS}
    scores = campaign({v: pair[0] for v, pair in inputs.items()}, macro)
    report.update(readiness="SCORED_TRAIN_VAL", historical_results=scores, objects_opened=True,
                  macro_loaded=True, macro_pin=b.b8.PIN, projections=[pair[1] for pair in inputs.values()])
    return report


def main():
    sys.addaudithook(volume.offline)
    try:
        require(len(sys.argv) == 1, "no overrides")
        report = run()
        sys.stdout.buffer.write(encode(report))
        return int(report["historical_results"] is None)
    except volume.ERRORS + (ArithmeticError,):
        sys.exit("NOT_SCORED: invalid inputs, staging or accounting")


if __name__ == "__main__":
    sys.exit(main())
