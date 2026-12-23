"""Closed-frame offline v5.2 rules. Targets apply to the next open."""
from fractions import Fraction as F
import json

if __package__:
    from . import v5_1 as base
else:
    import v5_1 as base

UNIVERSE = base.UNIVERSE
FIXED = dict(base.FIXED, schema="crypto-rules/v5.2")
BOUNDS = dict(base.BOUNDS, vol_cap_bps=(0, 10000))
REGIME = "regime_trend_filter"
CHANNEL = "donchian_breakout_vol"
PAIRS = "pairs_spread_reversion"


def compile_v52(raw):
    if isinstance(raw, bytes):
        raw = raw.decode("utf-8")
    if type(raw) is not str or len(raw.encode("utf-8")) > 16384:
        raise ValueError("invalid packet size")
    try:
        p = json.loads(raw, object_pairs_hook=base._object, parse_int=base._integer,
                       parse_constant=base._reject, parse_float=base._reject)
    except RecursionError as exc:
        raise ValueError("invalid packet nesting") from exc
    keys = FIXED.keys() | BOUNDS.keys() | {"feature", "timeframe", "symbols"}
    if (type(p) is not dict or p.keys() != keys or any(p[k] != v for k, v in FIXED.items())
            or p["timeframe"] not in ("1h", "1d")
            or any(type(p[k]) is not int or not lo <= p[k] <= hi for k, (lo, hi) in BOUNDS.items())):
        raise ValueError("invalid packet")
    symbols = p["symbols"]
    if (type(symbols) is not list or not 1 <= len(symbols) <= 6 or
            any(s not in UNIVERSE for s in symbols) or len(set(symbols)) != len(symbols)):
        raise ValueError("invalid symbols")
    top, cap, band = p["top_k"], p["vol_cap_bps"], p["band_mult_bps"]
    if p["feature"] == REGIME:
        if len(symbols) != 6 or not top or not cap or band:
            raise ValueError("invalid regime")
    elif p["feature"] == CHANNEL:
        if top or cap or band:
            raise ValueError("invalid channel")
    elif p["feature"] == PAIRS:
        if len(symbols) != 2 or top or cap or not band:
            raise ValueError("invalid pair")
    else:
        raise ValueError("invalid feature")
    if p["feature"] != PAIRS:
        symbols.sort()
    return p


def emit(packet):
    p = compile_v52(json.dumps(packet, allow_nan=False))
    return json.dumps(p, sort_keys=True, separators=(",", ":")).encode()


def _leaders(p, closes, stopped):
    def momentum(s):
        return closes[s][-1] / closes[s][-1-p["window"]] - 1

    benchmark = ("BTC/USD", "ETH/USD")
    trend = base._mean([momentum(s) for s in benchmark])
    if trend <= 0:
        return []
    composite = [base._mean([closes[s][i] / closes[s][i-1] - 1 for s in benchmark])
                 for i in range(-20, 0)]
    if base._variance(composite) > F(p["vol_cap_bps"], 10000)**2:
        return []
    eligible = [s for s in p["symbols"] if s not in stopped and momentum(s) > trend]
    return sorted(eligible, key=lambda s: (-momentum(s), s))[:p["top_k"]]


def _pair(p, closes, peaks, stopped):
    if stopped:
        return []
    a, b = p["symbols"]
    ratio = [x/y for x, y in zip(closes[a], closes[b], strict=True)]
    prior = ratio[-1-p["window"]:-1]
    center = base._mean(prior)
    spread = ratio[-1]/center - 1
    if not spread:
        return []
    leg = a if spread < 0 else b
    if leg not in peaks:
        variance = base._variance([x/center for x in prior])
        if spread**2 <= F(p["band_mult_bps"], 10000)**2 * variance:
            return []
    return [leg]


def evaluate(raw, frames):
    """Yield complete, symbol-sorted allocations for each accepted UTC frame."""
    p = compile_v52(raw)
    symbols = sorted(p["symbols"])
    step = 3600 if p["timeframe"] == "1h" else 86400
    n = p["window"]
    slots = len(symbols) if p["feature"] == CHANNEL else p["top_k"] or 1
    closes, highs, lows, ranges = ({s: [] for s in symbols} for _ in range(4))
    peaks, stops = {}, {}
    previous = None
    for at, rows in frames:
        frame = base._frame(rows, symbols, at, step)
        if previous is not None and at != previous + step:
            raise ValueError("gap or duplicate")
        previous = at
        stopped, breakouts = set(), set()
        for s in symbols:
            high, low, c = frame[s]
            last = closes[s][-1] if closes[s] else c
            ranges[s] = (ranges[s] + [max(high, last) - min(low, last)])[-p["atr_period"]:]
            closes[s] = (closes[s] + [c])[-max(21, n+1):]
            if s in peaks:
                peaks[s] = max(peaks[s], high)
                trail = peaks[s] - F(p["atr_mult_bps"], 10000)*base._mean(ranges[s])
                stops[s] = max(stops.get(s, trail), trail)
                if c <= stops[s]:
                    stopped.add(s)
            if p["feature"] == CHANNEL:
                if len(highs[s]) == n and s not in stopped:
                    if (c >= min(lows[s]) if s in peaks else c > max(highs[s])):
                        breakouts.add(s)
                highs[s] = (highs[s] + [high])[-n:]
                lows[s] = (lows[s] + [low])[-n:]
        chosen = []
        if len(closes[symbols[0]]) >= max(21, n+1) and len(ranges[symbols[0]]) >= p["atr_period"]:
            if p["feature"] == REGIME:
                chosen = _leaders(p, closes, stopped)
            elif p["feature"] == PAIRS:
                chosen = _pair(p, closes, peaks, stopped)
            else:
                chosen = breakouts
        result = []
        for s in symbols:
            weight = base._size(closes[s], p["target_vol_bps"]) // slots if s in chosen else 0
            if weight:
                peaks.setdefault(s, frame[s][2])
            else:
                peaks.pop(s, None)
                stops.pop(s, None)
            result.append(dict(stopped=s in stopped, symbol=s, weight_bps=weight))
        yield result
