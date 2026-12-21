"""Deterministic, tagged OHLCV fixtures for isolated offline stress tests."""
import csv
from datetime import datetime
import io
import random

from research.datalake import lake

SCENARIOS = ("crash", "bear", "spread", "outage", "stale", "flash", "chop")
SYMBOLS = ("BTC/USD", "ETH/USD")
START = datetime(2020, 1, 1, tzinfo=lake.UTC)
TAG = "synthetic_stress"


def generate(scenario, *, seed=564, symbol="BTC/USD"):
    """Return lake rows. Prices are constructed in cents before serialization."""
    if scenario not in SCENARIOS or symbol not in SYMBOLS or type(seed) is not int:
        raise ValueError("invalid stress parameters")
    hourly = scenario in ("outage", "stale")
    frame = "1Hour" if hourly else "1Day"
    warmup = 24 if hourly else 180
    length = {"bear": 120, "chop": 30, "spread": 10, "outage": 6, "stale": 6}.get(scenario, 1)
    rng = random.Random(seed)
    price = 4_000_000 if symbol == "BTC/USD" else 200_000
    rows = []
    for i in range(warmup + length + 10):
        t = lake.stamp(START + i * lake.STEPS[frame])
        n = i - warmup + 1
        if n == 1:
            anchor = price
        event = 1 <= n <= length
        if event and scenario == "outage":
            continue  # No observation exists for this slot.
        if event and scenario == "stale":
            # Repeated quote and last reported volume, not new trades.
            prior = rows[-1]
            rows.append(dict(prior, t=t, stale=True, phase="event",
                             o=prior["c"], h=prior["c"], l=prior["c"]))
            continue

        o = price
        c = price + price * rng.randint(-25, 25) // 10_000
        volume = rng.randint(800, 1200)
        spread = 5
        if event:
            if scenario == "crash":
                o = c = anchor // 2
                volume = rows[-1]["v"] / 100
            elif scenario == "bear":
                # Four monthly legs, steeper at each month end.
                months, remainder = divmod(n, 30)
                c = anchor * (300 - 60 * months - remainder) // 300
            elif scenario == "spread":
                spread *= 10
            elif scenario == "flash":
                c = o
            elif scenario == "chop":
                c = anchor * (110 if n % 2 else 90) // 100
        if n == 0:
            # Whole-dollar anchor keeps all planted ratios exact to cents.
            c = c // 100 * 100
        low = min(o, c) * 999 // 1000
        high = max(o, c) * 1001 // 1000
        if event and scenario == "flash":
            low = o * 7 // 10
        rows.append(dict(symbol=symbol, t=t, o=o / 100, h=high / 100, l=low / 100,
                         c=c / 100, v=volume, provenance=TAG, scenario=scenario,
                         phase="event" if event else "before" if n <= 0 else "after",
                         timeframe=frame, spread_bps=spread, stale=False, observed_at=t))
        price = c
    return rows


def export(path, scenario, *, schema="lake", seed=564, symbol="BTC/USD"):
    """Write tagged rows atomically. Never strip metadata to fit a reader."""
    rows = generate(scenario, seed=seed, symbol=symbol)
    if schema == "shadowfleet":
        if path.suffix != ".json" or rows[0]["timeframe"] != "1Day":
            raise ValueError("shadowfleet requires tagged daily JSON")
        for row in rows:
            for key in "ohlcv":
                row[key] = format(row[key], ".2f")
    elif schema != "lake":
        raise ValueError("unknown schema")
    if path.suffix == ".csv":
        stream = io.StringIO(newline="")
        writer = csv.DictWriter(stream, fieldnames=list(rows[0]), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
        data = stream.getvalue().encode()
    elif path.suffix == ".json":
        data = lake.encode(rows)
    else:
        raise ValueError("expected .csv or .json output")
    lake.write(path, data)
