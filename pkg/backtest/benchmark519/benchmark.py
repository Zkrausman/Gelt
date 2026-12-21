"""Offline, pinned daily research. Run from checkout root."""
import json
import re
import sys
from datetime import date
from decimal import Decimal, getcontext
from fractions import Fraction as F
from math import isqrt
from pathlib import Path

from evidence import DAY, adapters, digest, encode, stamp

PIN = "190c1b127bf8ab61eb9437ae9cb4515d4d41ac1906b619df8eb0121c92540e86"
FIRST, LAST = date(2021, 1, 1), date(2026, 12, 20)
SYMBOLS = ("BTC/USD", "ETH/USD")
RULES = ("hold", "brk150", "momentum7", "roc9", "sma", "donchian", "voltrend")
NATIVE = ("BRK150", "btc.research.momentum", "btc.research.roc")
METRICS = ("net_return", "annualized_vol", "sharpe", "max_drawdown", "turnover", "win_rate")
getcontext().prec = 48


def validate(rows, symbol, gaps):
    bars = {}
    previous = None
    for index, row in enumerate(rows):
        try:
            day = date.fromisoformat(row["t"][:10])
        except (KeyError, TypeError, ValueError):
            gaps.append(f"{symbol} invalid timestamp at row {index}")
            continue
        if not FIRST <= day <= LAST or (previous and previous >= day):
            raise ValueError(f"{symbol} out of sequence at {index}")
        previous = day
        values = [row.get(k, "") for k in "ohlcv"]
        if row["t"] == stamp(day) and all(isinstance(x, str) and
                re.fullmatch(r"[0-9]{1,16}(?:\.[0-9]{1,20})?(?:[eE][+-]?\d{1,2})?", x)
                for x in values):
            o, h, low, c, v = map(F, values)
            if 0 < low <= min(o, c) <= max(o, c) <= h and v >= 0:
                bars[day] = row
                continue
        gaps.append(f"{symbol} invalid OHLCV {day}")
    for i in range((LAST - FIRST).days + 1):
        day = FIRST + i * DAY
        if day not in bars:
            gaps.append(f"{symbol} unavailable {day}")
    return bars


def load(cache, gaps):
    raw = (cache / "0.json").read_bytes()
    if digest(raw) != PIN:
        raise ValueError("raw Alpaca page SHA-256 mismatch")
    page = json.loads(raw, parse_float=str, parse_int=str)
    if page["next_page_token"] is not None:
        raise ValueError("incomplete history")
    return {s: validate(page["bars"][s], s, gaps) for s in SYMBOLS}


def variance(xs):
    mean = sum(xs) / len(xs)
    return sum((x - mean)**2 for x in xs) / (len(xs) - 1)


def targets(history, long):
    # Only the last 151 eligible completed bars reach this function.
    closes = [bar["c"] for bar in history]
    last = closes[-1]
    trend = 5 * sum(closes[-20:]) > sum(closes[-100:])
    var = variance([b/a - 1 for a, b in zip(closes[-21:], closes[-20:])]) * 365
    bp = min(10000, isqrt(4000**2 // var)) if var else 10000
    channel = (last > max(b["h"] for b in history[-21:-1]) or
               (long and last >= min(b["l"] for b in history[-11:-1])))
    change = last / closes[-61] - 1
    regime = "bull" if change > F(15, 100) else "bear" if change < F(-15, 100) else "chop"
    return regime, (F(1), F(last > max(closes[:-1])), F(last > closes[-8]*F(6, 5)),
                    F(last > closes[-10]), F(trend), F(channel), F(bp, 10000) if trend else F(0))


def floor(value, scale):
    return F(value * scale // 1, scale)


def trade(cash, units, price, weight, slip):
    nav = cash + units * price
    delta = nav * weight - units * price
    fee_net = F(9975, 10000)
    if delta > 0:
        amount = min(cash, delta)
        if amount >= 10:
            received = floor(amount * fee_net / (price * (1 + slip)), 10**9)
            return cash - amount, units + received, amount / nav
    else:
        sold = floor(-delta / price, 10**9)
        amount = sold * price * (1 - slip)
        if amount >= 10:
            return cash + floor(amount * fee_net, 10**6), units - sold, amount / nav
    return cash, units, F(0)


def fold(bars, start, end, slip):
    days = (end - start).days + 1
    dates = [start + i*DAY for i in range(-152, days)]
    if any(day not in bars for day in dates):
        return None
    data = [{k: F(bars[d][k]) for k in "ohlc"} for d in dates]
    states = [(F(10000), F(0), F(10000)) for _ in RULES]
    paths = [[] for _ in RULES]
    long = False
    for i in range(152, len(data)):
        regime, weights = targets(data[i-152:i-1], long)
        long = bool(weights[RULES.index("donchian")])
        for j, (cash, units, prior) in enumerate(states):
            cash, units, turnover = trade(cash, units, data[i]["o"], weights[j], slip)
            close = data[i]["c"]
            if i == len(data)-1:
                cash, units, final = trade(cash, units, close, F(0), slip)
                turnover += final
            equity = cash + units*close
            paths[j].append((regime, equity/prior - 1, turnover))
            states[j] = cash, units, equity
    return paths


def decimal(x):
    return Decimal(x.numerator) / Decimal(x.denominator)


def display(x):
    return format(x if isinstance(x, Decimal) else decimal(x), ".12f")


def summarize(path, start):
    equity = peak = F(1)
    drawdown = turnover = F(0)
    curve = [dict(at=stamp(start), equity="10000", drawdown="0")]
    returns = []
    buckets = {r: [F(1), 0] for r in ("bull", "bear", "chop")}
    for day, (regime, r, traded) in enumerate(path, 1):
        equity *= 1+r
        peak = max(peak, equity)
        underwater = equity/peak - 1
        drawdown = max(drawdown, -underwater)
        curve.append(dict(at=stamp(start + day*DAY), equity=str(equity*10000),
                          drawdown=str(underwater)))
        turnover += traded
        returns.append(decimal(r))
        buckets[regime][0] *= 1+r
        buckets[regime][1] += 1
    vol = (variance(returns)*365).sqrt()
    sharpe = display(sum(returns)*365/len(path)/vol) if vol else None
    return equity, dict(curve=curve, net_return=display(equity-1), annualized_vol=display(vol),
                        sharpe=sharpe, max_drawdown=display(drawdown), turnover=display(turnover),
                        win_rate=display(F(sum(r > 0 for r in returns), len(path))),
                        regimes=[dict(regime=k, net_return=display(v-1) if n else None,
                                      sample_count=n) for k, (v, n) in buckets.items()])


def rows(symbol, bars, tier, slip):
    folds = [(date(y, 1, 1), min(date(y, 12, 31), LAST)) for y in range(2022, LAST.year+1)]
    paths = [fold(bars, a, b, slip) for a, b in folds]
    combined = None if None in paths else [sum(parts, []) for parts in zip(*paths)]
    for (a, b), panel in zip([(folds[0][0], LAST), *folds], [combined, *paths]):
        meta = dict(symbol=symbol, dataset_sha256=PIN, fee_tier=tier,
                    oos_start=stamp(a), oos_end=stamp(b+DAY))
        if panel:
            control = None
            for name, path in zip(RULES, panel):
                equity, stats = summarize(path, a)
                if control is None:
                    control = equity
                outcome = "beat" if equity > control else "lose" if equity < control else "tie"
                yield dict(meta, strategy_id="daily."+name, status="SCORED", outcome=outcome,
                           evidence_note="Alpaca US daily research, annual resets, modeled fills", **stats)
        for name in (*NATIVE, *([] if panel else ["daily."+r for r in RULES])):
            note = ("Daily history incomplete" if name.startswith("daily.") else
                    "No native hourly BTC qualification. Intake synthetic only. BRK150 separate fixture.")
            yield dict(meta, strategy_id=name, status="NOT_PROVED", outcome="not_proved",
                       evidence_note=note, **dict.fromkeys(METRICS))


def viewer_number(value):
    if len(value) > 512:
        value = display(F(value))
    if len(value) > 512:
        raise ValueError("viewer number limit")
    return value


def export(out, board, gaps):
    raw, rendered = [], []
    for i, row in enumerate(board):
        if "curve" in row:
            points = row["curve"]
            if len(points) > 65536:
                raise ValueError("viewer curve limit")
            raw.append(dict(row_index=i, curve=points))
            row = dict(row, curve=[dict(at=p["at"], equity=viewer_number(p["equity"]),
                                       drawdown=viewer_number(p["drawdown"])) for p in points])
        rendered.append(row)
    exact = encode(raw)
    payload = encode(dict(schema_version="gelt-benchmark-leaderboard/v1", rows=rendered,
                          data_gaps=gaps, exact_curves_sha256=digest(exact)))
    if len(board) > 256 or len(gaps) > 1024 or len(payload) > 16 << 20:
        raise ValueError("viewer leaderboard limit")
    (out / "curves-exact.json").write_bytes(exact)
    (out / "leaderboard.json").write_bytes(payload)


def main(cache, out):
    gaps = []
    datasets = load(cache, gaps)
    out.mkdir(mode=0o700)
    adapters(out, datasets)
    board = [row for s in SYMBOLS for bp in (5, 10)
             for row in rows(s, datasets[s], f"taker25-slip{bp}", F(bp, 10000))]
    export(out, board, gaps)


if __name__ == "__main__":
    main(*map(Path, sys.argv[1:]))
