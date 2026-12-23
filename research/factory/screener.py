"""Closed-frame decisions, next-open validation returns, joint family inference."""
from decimal import localcontext
from fractions import Fraction as F
from pathlib import Path
from statistics import correlation, fmean, StatisticsError
import math
import sys

from research.intake import v5_1, v5_2
from research.stats.pbo import pbo
from research.stats.spa import spa
from .generator import V5, V51, V52, compile_rule, cost, symbols
from .projection import DAY, STEP, Overlap

# Existing independent vote and DSR oracles use sibling imports.
with localcontext():
    original = sys.path[:]
    try:
        sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "intake"))
        import v4_gate
        import v4_math
    finally:
        sys.path[:] = original


def hourly(p, bars, first=1):
    """v5 ShadowSignal: hourly latches, prior ATR, strict majority, session and trail."""
    opens, highs, lows, closes = ([F(b[k]) for b in bars] for k in "ohlc")
    period = p["atr_period"]
    ready = period
    votes, breakouts = [], {}
    for s in p["signals"]:
        kind, n, m = s["kind"], s["n"], s["m"]
        if kind == "atr_breakout":
            breakouts[n, m] = False
        else:
            if kind == "donchian_channel":
                s = dict(s, kind="channel")
            votes.append(v4_math.votes(s, closes, highs, lows))
        ready = max(ready, 15 if kind == "rsi14" else
                    m+1 if kind in ("sma_cross", "ema_cross") else n+1)
        if kind == "atr_breakout":
            ready = max(ready, period+1)
    start, end = p["session_utc_start"], p["session_utc_end"]
    atr = F(0)
    entry = exit_at = peak = stop = None
    yield [0]
    for i in range(1, len(bars)):
        j = i-1
        c = closes[j]
        count = sum(next(v) for v in votes)
        for n, m in breakouts:
            if j >= max(period, n):
                if breakouts[n, m]:
                    breakouts[n, m] = c >= min(lows[j-n:j])
                else:
                    breakouts[n, m] = c > max(highs[j-n:j]) + atr*m/10000
                count += breakouts[n, m]
        if period:
            last = closes[j-1] if j else c
            tr = max(highs[j], last) - min(lows[j], last)
            atr += (tr-atr)/min(period, i)
        # As in V5.Replay, warm votes and ATR without trading the training rows.
        if i < first:
            yield [0]
            continue
        signal = i >= ready and 2*count > len(p["signals"])
        hour = bars[i]["ts"] // 3600 % 24
        session = start <= hour < end if start < end else hour >= start or hour < end
        if entry is not None:
            if p["atr_trail_mult_bps"]:
                peak = max(peak, highs[j])
                level = peak-atr*p["atr_trail_mult_bps"]/10000
                stop = level if stop is None else max(stop, level)
            if (stop is not None and c <= stop) or (not signal and i-entry >= p["min_hold_hours"]):
                entry, exit_at = None, i
        elif signal and session and (exit_at is None or i-exit_at >= p["cooldown_hours"]):
            entry, peak, stop = i, opens[i], None
        yield [10000 if entry is not None else 0]


def _ready52(p):
    return max(21, p["window"] + 1, p["atr_period"])


def _targets52(packet, panel, first):
    # Start a fresh evaluator with exactly the finite indicator history.
    # Its first eligible decision is the validation open, so no training
    # position, peak or stop can survive. ATR first affects the next bar,
    # by which time even the oldest retained range has its previous close.
    p = compile_rule(packet)
    keys = symbols(packet)
    start = max(0, first - _ready52(p))
    count = len(panel[keys[0]])
    if not 1 <= first < count or any(len(panel[s]) != count for s in keys):
        raise ValueError("incomplete v5.2 panel")
    for _ in range(start + 1):
        yield [0] * len(keys)

    def closed_frames():
        for i in range(start, count - 1):
            at = panel[keys[0]][i]["known"]
            if any(panel[s][i+1]["ts"] != at for s in keys):
                raise ValueError("unaligned next open")
            yield at, [panel[s][i] for s in keys]

    for rows in v5_2.evaluate(v5_2.emit(p), closed_frames()):
        # The wire emits lexical rows even when ratio order is reversed.
        by_symbol = {row["symbol"]: row["weight_bps"] for row in rows}
        yield [by_symbol[s] for s in keys]


def targets(packet, panel, first=1):
    keys = symbols(packet)
    if packet["schema"] == V5:
        yield from hourly(packet, panel[keys[0]], first)
        return
    if packet["schema"] == V52:
        yield from _targets52(packet, panel, first)
        return
    # evaluate() trades every frame. Reuse its exact primitives but delay
    # selection and book updates until the first validation open.
    p = compile_rule(packet)
    keys = p["symbols"]
    interval = STEP[p["timeframe"]]
    slots = p["top_k"] or 1
    closes = {s: [] for s in keys}
    ranges = {s: [] for s in keys}
    peaks, stops = {}, {}
    previous = None
    yield [0]*len(keys)
    frames = zip(*(panel[k][:-1] for k in keys), strict=True)
    for i, rows in enumerate(frames, 1):
        at = rows[0]["known"]
        frame = v5_1._frame(list(rows), keys, at, interval)
        if previous is not None and at != previous + interval:
            raise ValueError("gap or duplicate")
        previous = at
        scores = {}
        for s in keys:
            high, low, c = frame[s]
            h = closes[s]
            score = v5_1._score(p, h, ranges[s], c, s in peaks) if i >= first else 0
            last = h[-1] if h else c
            ranges[s] = (ranges[s] + [max(high, last) - min(low, last)])[-p["atr_period"]:]
            closes[s] = (h + [c])[-max(21, p["window"]+1):]
            if s in peaks:
                peaks[s] = max(high, peaks[s])
                trail = peaks[s] - F(p["atr_mult_bps"], 10000) * v5_1._mean(ranges[s])
                stops[s] = max(stops.get(s, trail), trail)
                if c <= stops[s]:
                    continue
            if score > 0:
                scores[s] = score
        chosen = sorted(scores, key=lambda s: (-scores[s], s))[:slots]
        weights = []
        for s in keys:
            weight = v5_1._size(closes[s], p["target_vol_bps"]) // slots if s in chosen else 0
            if weight:
                peaks.setdefault(s, frame[s][2])
            else:
                peaks.pop(s, None)
                stops.pop(s, None)
            weights.append(weight)
        yield weights


def _warmup(packet):
    warmup = max(21, packet.get("window", 0), packet["atr_period"])
    for vote in packet.get("signals", []):
        n, m = vote["n"], vote["m"]
        warmup = max(warmup, 15 if vote["kind"] == "rsi14" else
                     m+1 if vote["kind"].endswith("_cross") else n+1)
    if packet["schema"] == V52:
        return _ready52(packet)
    return warmup


def replay(packet, panel, validation):
    """Only a validated secondary calendar may break into separate books."""
    keys = symbols(packet)
    step = STEP[packet["timeframe"]]
    if isinstance(panel, Overlap):
        if validation != panel.validation:
            raise ValueError("unaligned overlap validation")
        gaps = set().union(*(panel.gaps[s] for s in keys))
        if gaps:
            return _overlap_runs(packet, panel, validation, gaps)
    return _run(packet, panel, validation, step)


def _overlap_runs(packet, panel, validation, gaps):
    """Restart every leg after any required bucket is absent. Never backfill."""
    keys = symbols(packet)
    step = STEP[packet["timeframe"]]
    by_time = {s: {b["ts"]: b for b in panel[s]} for s in keys}
    result = dict(days=[], signals=[], sides=0, dates=[])
    start = panel.start
    warmup = _warmup(packet)
    # The v5.1 score consumes prior closes/ranges before appending the
    # decision bar. An hourly ATR breakout likewise needs the prior ATR.
    if packet["schema"] == V51:
        warmup = max(warmup, packet["window"]+1, packet["atr_period"]+1)
    if any(v["kind"] == "atr_breakout" for v in packet.get("signals", [])):
        warmup = max(warmup, packet["atr_period"]+1)
    # The final observed bar before an outage cannot earn an open-to-open
    # return. Keep only complete UTC days, including their next-open marks.
    for stop in sorted(gaps) + [panel.end]:
        ready = start + warmup*step
        first = max(validation, (ready + DAY - 1)//DAY * DAY)
        end = stop if stop == panel.end else (stop-step)//DAY * DAY
        if first < end:
            run = {s: [by_time[s][ts] for ts in range(start, end, step)] for s in keys}
            # Charge liquidation at the last eligible mark. Only the actual
            # validation boundary uses the final close instead of a next open.
            mark = None if end == panel.end else {s: by_time[s][end]["o"] for s in keys}
            path = _run(packet, run, first, step, mark)
            for k in ("days", "signals", "dates"):
                result[k].extend(path[k])
            result["sides"] += path["sides"]
        start = stop + step
    return result


def _run(packet, panel, validation, interval, terminal_open=None):
    keys = symbols(packet)
    bars = panel[keys[0]]
    first = (validation-bars[0]["ts"])//interval
    if first < _warmup(packet):
        raise ValueError("insufficient warmup")
    if not 0 <= first < len(bars) or bars[first]["ts"] != validation:
        raise ValueError("invalid validation open")
    start = bars[0]["ts"]
    for s in keys:
        if len(panel[s]) != len(bars) or any(
                b["ts"] != start+i*interval or b["known"] != start+(i+1)*interval
                for i, b in enumerate(panel[s])):
            raise ValueError("unaligned or incomplete run")
    days, signals = [], []
    drift = [F(0)] * len(keys)
    daily = [F(1)]*3
    sides = 0
    for i, weights in enumerate(targets(packet, panel, first)):
        if i < first:
            continue
        target = [F(w, 10000) for w in weights]
        signals.append(tuple(w > 0 for w in weights))
        turnover = sum(abs(w-d)*cost(k)/10000 for w, d, k in zip(target, drift, keys))
        sides += sum(w != d for w, d in zip(target, drift))
        marked = []
        final = i == len(bars)-1
        if final and packet["schema"] == V52:
            # Validate the liquidation mark without making an extra decision.
            v5_1._frame([panel[s][i] for s in keys], keys, bars[i]["known"], interval)
        for k, w in zip(keys, target):
            rows = panel[k]
            if final:
                mark = rows[i]["c"] if terminal_open is None else terminal_open[k]
            else:
                mark = rows[i+1]["o"]
            marked.append(w*F(mark)/F(rows[i]["o"]))
        gross = 1-sum(target)+sum(marked)
        drift = [x/gross for x in marked]
        liquidation = sum(w*cost(k)/10000 for k, w in zip(keys, drift)) if final else 0
        if final:
            sides += sum(w > 0 for w in drift)
        for stress in (1, 2, 3):
            daily[stress-1] *= (1-turnover*stress)*gross*(1-liquidation*stress)
        if bars[i]["known"] % DAY == 0:
            days.append(tuple(float(v-1) for v in daily))
            daily = [F(1)]*3
    if not days or len(days)*DAY != interval*len(signals):
        raise ValueError("incomplete validation")
    return dict(days=days, signals=signals, sides=sides,
                dates=[validation+i*DAY for i in range(len(days))])


def corr(a, b):
    try:
        value = correlation(a, b)
        return value if math.isfinite(value) else None
    except StatisticsError:
        return None


def concordance(primary, overlap):
    # Count only active signals. Shared cash days cannot manufacture agreement.
    a, b = primary["signals"], overlap["signals"]
    days = primary["days"]
    if "dates" in primary or "dates" in overlap:
        dates = overlap["dates"]
        if (not days or len(primary["dates"]) != len(days) or len(dates) != len(overlap["days"])
                or dates != sorted(set(dates)) or primary["dates"] != sorted(set(primary["dates"]))):
            raise ValueError("unaligned overlap calendar")
        if not dates:
            return dict(signal_agreement=None, net_correlation=None, overlap_days=0,
                        overlap_sides=0, overlap_expectancies=[], concordant=False)
        stride, remainder = divmod(len(a), len(days))
        positions = {ts: i for i, ts in enumerate(primary["dates"])}
        if remainder or not stride or not set(dates) <= positions.keys():
            raise ValueError("unaligned overlap dates")
        indices = [positions[ts] for ts in dates]
        days = [days[i] for i in indices]
        a = [signal for i in indices for signal in a[i*stride:(i+1)*stride]]
    if len(a) != len(b) or len(days) != len(overlap["days"]):
        raise ValueError("unaligned overlap")
    union = sum(any(x) or any(y) for x, y in zip(a, b))
    matched = sum(x == y and any(x) for x, y in zip(a, b))
    agreement = matched/union if union else None
    r = corr([d[0] for d in days], [d[0] for d in overlap["days"]])
    means = list(map(fmean, zip(*overlap["days"])))
    proved = (len(overlap["days"]) >= 160 and overlap["sides"] >= 15 and
              agreement is not None and agreement >= .8 and r is not None and r >= .8
              and min(means) > 0)
    return dict(signal_agreement=agreement, net_correlation=r, overlap_days=len(overlap["days"]),
                overlap_sides=overlap["sides"], overlap_expectancies=means, concordant=proved)


def metrics(paths, trials):
    """Only infer on the full registered family, never the profitable subset."""
    series = [[d[0] for d in p["days"]] for p in paths]
    matrix = list(zip(*series, strict=True))
    if len(paths) != trials or len(matrix) < 160:
        return {"limitation": "INCOMPLETE_FAMILY_OR_SAMPLE"}, [(None, None)]*len(paths)
    sharpes = [v4_gate.sharpe(x) for x in series]
    if None in sharpes:
        return {"limitation": "ZERO_VARIANCE"}, [(None, None)]*len(paths)
    hurdle = v4_gate.hurdle(sharpes, len(matrix))
    inference = [v4_gate.inference(x, hurdle, trials) for x in series]
    overfit = pbo(matrix)
    tests = spa(matrix, n_trades=[p["sides"] for p in paths])
    family = dict(pbo=overfit, **(tests if isinstance(tests, dict) else {"limitation": tests}))
    return family, inference


def gates(row, family):
    checks = {"dsr": (row["dsr"], lambda x: x >= .95),
              "bonferroni": (row["bonferroni"], lambda x: x <= .05),
              "pbo": (family.get("pbo"), lambda x: x < .50),
              "spa": (family.get("spa"), lambda x: x <= .05),
              "reality_check": (family.get("reality_check"), lambda x: x <= .05),
              "sides": (row["sides"], lambda x: x >= 15),
              "roster": (row["max_abs_roster_corr"], lambda x: x < .50)}
    reasons = [k for k, (v, test) in checks.items()
               if type(v) not in (float, int) or not math.isfinite(v) or not test(v)]
    if len(row["expectancies"]) != 3 or not all(math.isfinite(x) and x > 0 for x in row["expectancies"]):
        reasons.append("cost_stress")
    if not row["overlap"].get("concordant"):
        reasons.append("venue_concordance")
    return reasons


def screen(candidates, trials, primary, overlap, validation, roster=None):
    if overlap is not None and primary.universe != overlap.universe:
        raise ValueError("overlap symbol set mismatch")
    paths = [replay(c["packet"], primary, validation) for c in candidates]
    family, inference = metrics(paths, trials)
    rows = []
    for c, path, (dsr, adj) in zip(candidates, paths, inference):
        comparison = {"limitation": "OVERLAP_UNAVAILABLE"}
        if overlap is not None:
            comparison = concordance(path, replay(c["packet"], overlap, validation))
        returns = [d[0] for d in path["days"]]
        correlations = [corr(returns, ref) for ref in roster or []]
        maximum = max(map(abs, correlations)) if correlations and None not in correlations else None
        row = dict(sha256=c["sha256"], dsr=dsr, bonferroni=adj, sides=path["sides"],
                   days=len(returns), expectancies=list(map(fmean, zip(*path["days"]))),
                   overlap=comparison, max_abs_roster_corr=maximum)
        row["failed_or_unproved"] = gates(row, family)
        rows.append(row)
    return dict(family=family, candidates=rows)


def _small_trades(panel, dates, first, profile):
    """Rank only prior closes. Keep winners until displaced, exit at the final open."""
    assets = profile["assets"]
    lookback = profile["lookback_sessions"]
    if first < lookback+1 or len(dates)-first < 2:
        raise ValueError("insufficient sessions")
    positions, trades, switches = {}, [], []
    for i in range(first, len(dates)):
        chosen = []
        if i < len(dates)-1:
            scores = {s: F(panel[s][i-1]["c"])/F(panel[s][i-1-lookback]["c"]) for s in assets}
            ranked = sorted((s for s in assets if scores[s] > 1), key=lambda s: (-scores[s], s))
            chosen = ranked[:profile["top_k"]]
        exits = positions.keys() - set(chosen)
        entries = [s for s in chosen if s not in positions]
        # Replacing one asset with another counts once. Cash transitions
        # (including initial funding and terminal liquidation) also count.
        switches.extend([dates[i]] * max(len(exits), len(entries)))
        for s in sorted(exits):
            j = positions.pop(s)
            if i-j < profile["min_hold_sessions"]:
                raise ValueError("same-session round trip")
            trades.append((dates[i], F(panel[s][i]["o"])/F(panel[s][j]["o"])))
        positions.update(dict.fromkeys(entries, i))
        if i == len(dates)-2:
            last_selection = chosen
    return trades, switches, last_selection


def _turnover_ok(events, start, end, limit):
    # Check both the annualized sample and every trailing 365-day window.
    year = 365*DAY
    return (len(events)*year <= limit*(end-start)
            and all(b-a >= year for a, b in zip(events, events[limit:])))


def _report_bps(value):
    # A long sum of exact ratios can have thousands of denominator digits.
    # Keep the comparison exact and round only the displayed bps downward.
    scaled = value * 10**8 // 1
    whole, part = divmod(abs(scaled), 10**8)
    return ("-" if scaled < 0 else "") + f"{whole}.{part:08d}".rstrip("0").rstrip(".")


def _entry_notional(profile, buy):
    # Carve the modeled entry cost out of the slot, never out of reserve.
    return F(profile["sleeve_usd"]) * F(10000, 10000+buy)


def _small_hurdles(profile, trades, switches, start, end):
    reasons = []
    if "max_switches_year" in profile:
        if not _turnover_ok(switches, start, end, profile["max_switches_year"]):
            reasons.append("switches")
    elif not _turnover_ok([t for t, _ in trades], start, end, profile["max_round_trips_year"]):
        reasons.append("round_trips")
    means = []
    if not trades:
        reasons.append("no_completed_trades")
    else:
        for buy, sell in zip(profile["entry_bps"], profile["exit_bps"], strict=True):
            notional = _entry_notional(profile, buy)
            factor = notional * F(10000-sell, 10000) / F(profile["sleeve_usd"])
            means.append(10000 * sum(ratio*factor-1 for _, ratio in trades) / len(trades))
        if min(means) <= 0:
            reasons.append("cost_stress")
        if "min_net_bps_2x" in profile and means[1] < profile["min_net_bps_2x"]:
            reasons.append("net_bps_2x")
    return dict(round_trips=len(trades), switches=len(switches),
                mean_net_bps=list(map(_report_bps, means)), failed_or_unproved=reasons)


def screen_small(root, pin, venue, top_k=1, *, source_pin=None, calendar_pin=None):
    """Separate descriptive screen. Never register, qualify or release a rule."""
    from . import generator, projection

    profile = generator.small_profile(venue, top_k)
    meta = projection.header(root, pin, venue, source_pin=source_pin, calendar_pin=calendar_pin)
    if meta["timeframe"] != "1d":
        raise ValueError("daily projection required")
    panel = projection.load(root, meta, profile["assets"])
    dates = [row["ts"] for row in panel[profile["assets"][0]]]
    first = dates.index(meta["validation"])
    trades, switches, selected = _small_trades(panel, dates, first, profile)
    return dict(status="NOT_QUALIFIED", emitted=0, projection_sha256=pin,
                synthetic=meta["synthetic"], screening="MODELED_TRAIN_VAL_ONLY",
                qualification="NOT_EVALUATED", validation_open=dates[first], liquidation_open=dates[-1],
                last_pre_liquidation=generator.small_manifest(venue, top_k, selected),
                **_small_hurdles(profile, trades, switches, dates[first], dates[-1]))


def main(argv=None):
    """Read a pinned, physically separate projection and emit aggregate evidence."""
    import argparse
    from research.datalake import alpaca_etf as etf
    from .ledger import encode

    parser = argparse.ArgumentParser(allow_abbrev=False)
    parser.add_argument("--venue", required=True, choices=("coinbase", etf.VENUE))
    parser.add_argument("--lake", type=Path, required=True)
    parser.add_argument("--manifest-sha256", required=True)
    parser.add_argument("--source-sha256")
    parser.add_argument("--calendar-sha256")
    parser.add_argument("--top-k", type=int, choices=(1, 2), default=1)
    args = parser.parse_args(argv)
    try:
        result = screen_small(args.lake, args.manifest_sha256, args.venue, args.top_k,
                              source_pin=args.source_sha256, calendar_pin=args.calendar_sha256)
    except (ValueError, TypeError, KeyError, AttributeError, OSError, ArithmeticError, RecursionError):
        parser.exit(2, "invalid small-account projection or profile\n")
    print(encode(result).decode(), end="")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
