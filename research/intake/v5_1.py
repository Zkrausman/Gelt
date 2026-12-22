"""Offline crypto-rules/v5.1 packet emitter and exact closed-frame oracle."""
from fractions import Fraction as F
from math import isqrt
import json
import re

UNIVERSE = tuple(sorted(f"{asset}/USD" for asset in ("BTC", "ETH", "SOL", "AVAX", "LTC", "LINK")))
FIXED = dict(schema="crypto-rules/v5.1", venue="alpaca", position="LONG", cash="zero",
             sizing="rv20", stop="atr_trail")
BOUNDS = dict(window=(2, 365), band_mult_bps=(0, 100000), top_k=(0, 6),
              target_vol_bps=(1, 10000), atr_period=(2, 72), atr_mult_bps=(1, 100000))
PRICE = re.compile(r"[0-9]{1,18}(?:\.[0-9]{1,18})?")


def _reject(value):
    raise ValueError(f"invalid number {value}")


def _object(pairs):
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError("duplicate key")
    return result


def _integer(text):
    if text == "-0":
        raise ValueError("negative zero")
    return int(text)


def compile_v51(raw):
    if isinstance(raw, bytes):
        raw = raw.decode("utf-8")
    if not isinstance(raw, str) or len(raw.encode("utf-8")) > 16384:
        raise ValueError("invalid packet size")
    p = json.loads(raw, object_pairs_hook=_object, parse_int=_integer,
                   parse_constant=_reject, parse_float=_reject)
    keys = FIXED.keys() | BOUNDS.keys() | {"feature", "timeframe", "symbols"}
    if (type(p) is not dict or p.keys() != keys or any(p[k] != v for k, v in FIXED.items())
            or p["timeframe"] not in ("1h", "1d")
            or any(type(p[k]) is not int or not low <= p[k] <= high
                   for k, (low, high) in BOUNDS.items())):
        raise ValueError("invalid packet")
    symbols = p["symbols"]
    if type(symbols) is not list or any(s not in UNIVERSE for s in symbols):
        raise ValueError("invalid symbols")
    if p["feature"] == "momentum_rotation":
        if tuple(sorted(symbols)) != UNIVERSE or not p["top_k"] or p["band_mult_bps"]:
            raise ValueError("invalid rotation")
    elif p["feature"] in ("bollinger_reversion", "keltner_reversion"):
        if len(symbols) != 1 or p["top_k"] or not p["band_mult_bps"]:
            raise ValueError("invalid reversion")
    else:
        raise ValueError("invalid feature")
    p["symbols"] = sorted(symbols)
    return p


def emit(packet):
    """Validate a complete packet and emit canonical UTF-8 JSON bytes."""
    p = compile_v51(json.dumps(packet, allow_nan=False))
    return json.dumps(p, sort_keys=True, separators=(",", ":")).encode()


def _mean(values):
    return sum(values, F(0)) / len(values)


def _variance(values):
    mean = _mean(values)
    return _mean([(x - mean) ** 2 for x in values])


def _size(values, target):
    returns = [b / a - 1 for a, b in zip(values[-21:-1], values[-20:], strict=True)]
    variance = _variance(returns)
    return min(10000, isqrt(target ** 2 // variance)) if variance else 0


def _score(p, closes, ranges, price, holding):
    if len(closes) < max(20, p["window"]) or len(ranges) < p["atr_period"]:
        return F(0)
    history = closes[-p["window"]:]
    if p["feature"] == "momentum_rotation":
        return price / history[0] - 1
    width = F(p["band_mult_bps"], 10000)
    if p["feature"] == "keltner_reversion":
        center = history[0]
        alpha = F(2, len(history) + 1)
        for value in history[1:]:
            center = (1-alpha)*center + alpha*value
        return center - price - (0 if holding else width * _mean(ranges))
    delta = _mean(history) - price
    return delta if holding or delta <= 0 else delta**2 - width**2 * _variance(history)


def _frame(rows, symbols, at, interval):
    if type(at) is not int or at % interval or type(rows) is not list or len(rows) != len(symbols):
        raise ValueError("invalid frame")
    result = {}
    for row in rows:
        if (type(row) is not dict or row.keys() != {"symbol", "ts", "known", "o", "h", "l", "c"}
                or row["symbol"] not in symbols or row["symbol"] in result
                or type(row["ts"]) is not int or type(row["known"]) is not int
                or row["ts"] != at - interval or row["known"] != at
                or any(type(row[k]) is not str or not PRICE.fullmatch(row[k]) for k in "ohlc")):
            raise ValueError("invalid candle")
        o, h, low, c = (F(row[k]) for k in "ohlc")
        if not 0 < low <= min(o, c) <= max(o, c) <= h:
            raise ValueError("invalid OHLC")
        result[row["symbol"]] = (h, low, c)
    return result


def evaluate(raw, frames):
    """Yield allocations at each (UTC close in Unix seconds, candle list)."""
    p = compile_v51(raw)
    symbols = p["symbols"]
    interval = 3600 if p["timeframe"] == "1h" else 86400
    slots = p["top_k"] or 1
    closes = {s: [] for s in symbols}
    ranges = {s: [] for s in symbols}
    peaks, stops = {}, {}
    previous = None
    for at, rows in frames:
        frame = _frame(rows, symbols, at, interval)
        if previous is not None and at != previous + interval:
            raise ValueError("gap or duplicate")
        previous = at
        stopped, scores = set(), {}
        for s in symbols:
            high, low, c = frame[s]
            h = closes[s]
            score = _score(p, h, ranges[s], c, s in peaks)
            last = h[-1] if h else c
            ranges[s] = (ranges[s] + [max(high, last) - min(low, last)])[-p["atr_period"]:]
            closes[s] = (h + [c])[-max(21, p["window"]+1):]
            if s in peaks:
                peaks[s] = max(high, peaks[s])
                trail = peaks[s] - F(p["atr_mult_bps"], 10000) * _mean(ranges[s])
                stops[s] = max(stops.get(s, trail), trail)
                if c <= stops[s]:
                    stopped.add(s)
            if score > 0 and s not in stopped:
                scores[s] = score
        chosen = sorted(scores, key=lambda s: (-scores[s], s))[:slots]
        result = []
        for s in symbols:
            weight = _size(closes[s], p["target_vol_bps"]) // slots if s in chosen else 0
            if weight:
                peaks.setdefault(s, frame[s][2])
            else:
                peaks.pop(s, None)
                stops.pop(s, None)
            result.append(dict(symbol=s, weight_bps=weight, stopped=s in stopped))
        yield result
