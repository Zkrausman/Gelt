"""FLEET-553 offline ledger screen and exact synthetic control."""
from datetime import datetime, timedelta, timezone
from fractions import Fraction as F
from hashlib import sha256
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from v4_math import votes

PIN = "11c817584f7ce9bad581e390b3e66301cb76957ac868f9d212fae20cb27c63b2"
START = 16
COUNT = 200


def screen():
    """Subtract only fully implemented primitives from the frozen gap ledger."""
    raw = (HERE / "public-sweep.jsonl").read_bytes()
    if sha256(raw).hexdigest() != PIN:
        raise ValueError("Batch 1 changed, re-audit the source gaps")
    for line in raw.splitlines():
        row = json.loads(line)
        gaps = set(row["missing_primitives"]) - {"ma_pair", "cross_event"}
        yield row["source_id"], sorted(gaps)


def fixture():
    for i in range(COUNT):
        phase = i % 32
        close = 1000 + 10 * min(phase, 32-phase) - 50 * (phase == 17)
        yield close - 3 + i % 7, close + 4, close - 4, close


def oracle(bp):
    """Independent reference for the frozen five-vote fixture only."""
    opens, highs, lows, closes = [list(map(F, column)) for column in zip(*fixture())]
    streams = [votes(dict(kind=k, n=n, m=m), closes, highs, lows) for k, n, m in
               (("sma_cross", 3, 8), ("ema_cross", 4, 10),
                ("channel", 5, 3), ("rsi14", 30, 70))]
    ranges = []
    atr = F(0)
    breakout = False
    entry = exit_hour = stop = None
    for j, close in enumerate(closes[:-1]):
        count = sum(next(stream) for stream in streams)
        if j >= 14:
            if breakout:
                breakout = close >= min(lows[j-5:j])
            else:
                breakout = close > max(highs[j-5:j]) + atr / 4
        signal = count + breakout >= 3
        prior = closes[j-1] if j else close
        ranges.append(max(highs[j], prior) - min(lows[j], prior))
        atr = sum(ranges)/len(ranges) if j < 14 else (13*atr + ranges[-1])/14
        i = j + 1
        if i < START:
            continue
        stopped = False
        fill = None
        if entry is not None:
            stop = max(stop, max(highs[entry:i]) - atr * F(5, 2))
            stopped = close <= stop
            if stopped or (not signal and i-entry >= 3):
                entry = None
                exit_hour = i
                fill = opens[i] * (1 - F(bp, 10000))
        elif signal and (exit_hour is None or i-exit_hour >= 6):
            entry, stop = i, F(0)
            fill = opens[i] * (1 + F(bp, 10000))
        ts = datetime(2025, 1, 1, tzinfo=timezone.utc) + timedelta(hours=i)
        yield dict(TS=ts.strftime("%Y-%m-%dT%H:%M:%SZ"), Signal=signal,
                   Long=entry is not None, Stopped=stopped, Carry="0",
                   Fill=str(fill) if fill else None, Fee=str(fill/400) if fill else None)


def costs(bp):
    """One-way full-book turnover and additive cost budget per target side."""
    steps = list(oracle(bp))
    sides = sum(s["Fill"] is not None for s in steps)
    annual = F(365 * 24 * sides, len(steps))
    return sides, annual, 25 * annual, bp * annual


if __name__ == "__main__":
    for source, gaps in screen():
        print(source, "NOT_REPRESENTABLE" if gaps else "REVIEW_REQUIRED", *gaps)
    for slip in (5, 10, 15):
        print(slip, *map(float, costs(slip)))
