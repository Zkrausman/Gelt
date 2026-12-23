"""Offline normalized ETF fixture contract. No provider client or credential path."""
from datetime import date, timedelta
from fractions import Fraction
import re

from . import lake

VENUE = "alpaca-etf"
SYMBOLS = ("IBIT", "ETHA", "SPY", "QQQ", "SMH", "GLD", "TLT", "XLE")
DAY = 86400
EPOCH = date(1970, 1, 1)
SHA = re.compile("[a-f0-9]{64}")
PRICE = re.compile(r"[0-9]{1,18}(?:\.[0-9]{1,18})?")
SOURCE = "gelt.alpaca-etf.train-val-source.v1"


def require(ok):
    if not ok:
        raise ValueError("invalid adjusted ETF input")


def provenance():
    return dict(source="fixture:alpaca-etf", feed="synthetic", timeframe="1d",
                adjustment="all", splits=True, dividends=True, total_return=True)


def check_provenance(value):
    # JSON distinguishes booleans from the integers 0 and 1.
    require(lake.encode(value) == lake.encode(provenance()))


def calendar(schedule, pin):
    """Independent UTC date labels for US sessions, never inferred from prices."""
    require(type(schedule) is dict and set(schedule) == {"sessions", "closures"}
            and lake.digest(lake.encode(schedule)) == pin)
    sessions, closures = schedule["sessions"], schedule["closures"]
    require(type(sessions) is list and 5 <= len(sessions) <= 12000
            and type(closures) is list and len(closures) <= 1000)
    for labels in (sessions, closures):
        require(all(type(t) is int and 0 < t < 253402214400 and t % DAY == 0 for t in labels)
                and labels == sorted(set(labels)))
    require(sessions[-1] - sessions[0] <= 20000 * DAY)
    weekdays = [t for t in range(sessions[0], sessions[-1]+DAY, DAY)
                if (EPOCH + timedelta(days=t//DAY)).weekday() < 5]
    require(sorted(sessions + closures) == weekdays)
    return sessions


def normalize(rows, expected):
    require(type(rows) is list and len(rows) == len(expected))
    result = []
    for row, ts in zip(rows, expected, strict=True):
        require(type(row) is dict and set(row) == {"session", *"ohlcv"}
                and type(row["session"]) is int and row["session"] == ts
                and all(type(row[k]) is str and PRICE.fullmatch(row[k]) for k in "ohlcv"))
        o, high, low, close = (Fraction(row[k]) for k in "ohlc")
        require(0 < low <= min(o, close) <= max(o, close) <= high)
        result.append(dict(ts=ts, **{k: row[k] for k in "ohlc"}))
    return result


def source_catalog(schedule, calendar_pin, response):
    """Return immutable source bytes for the first 80% of sessions only."""
    sessions = calendar(schedule, calendar_pin)
    prefix = sessions[:4*len(sessions)//5]
    require(type(response) is dict and set(response) == {"provenance", "bars"})
    check_provenance(response["provenance"])
    bars = response["bars"]
    require(type(bars) is dict and bars.keys() == set(SYMBOLS))
    series, objects = {}, {}
    for symbol in SYMBOLS:
        normalize(bars[symbol], prefix)
        raw = lake.encode(dict(symbol=symbol, provenance=provenance(), bars=bars[symbol]))
        pin = lake.digest(raw)
        objects[pin] = raw
        series[symbol] = dict(sha256=pin, count=len(prefix), provenance=provenance())
    return dict(schema=SOURCE, synthetic=True, series=series, calendar=schedule,
                calendar_sha256=calendar_pin, provenance=provenance()), objects


def source_details(parent):
    """Validate all series before constructing any object path."""
    require(type(parent) is dict and set(parent) == {
        "schema", "synthetic", "series", "calendar", "calendar_sha256", "provenance"}
        and parent["schema"] == SOURCE and parent["synthetic"] is True)
    check_provenance(parent["provenance"])
    sessions = calendar(parent["calendar"], parent["calendar_sha256"])
    n = len(sessions)
    series = parent["series"]
    require(type(series) is dict and series.keys() == set(SYMBOLS))
    sources = {}
    for symbol, entry in series.items():
        require(type(entry) is dict and set(entry) == {"count", "sha256", "provenance"}
                and type(entry["count"]) is int and entry["count"] == 4*n//5
                and type(entry["sha256"]) is str and SHA.fullmatch(entry["sha256"]))
        check_provenance(entry["provenance"])
        sources[symbol] = entry["sha256"]
    require(len(set(sources.values())) == len(SYMBOLS))
    return sessions, sources


def metadata(parent, pins):
    """Derive the sole permitted projection from authenticated source metadata."""
    sessions, sources = source_details(parent)
    n = len(sessions)
    require(type(pins) is dict and pins.keys() == set(SYMBOLS)
            and all(type(pin) is str and SHA.fullmatch(pin) for pin in pins.values())
            and len(set(pins.values())) == len(SYMBOLS)
            and not set(sources.values()) & set(pins.values()))
    return dict(schema="gelt.train-val.v1", venue=VENUE, timeframe="1d",
                source_sha256=lake.digest(lake.encode(parent)), source_objects=sources,
                start=sessions[0], validation=sessions[3*n//5], end=sessions[4*n//5],
                holdout_end=sessions[-1]+DAY, trainval=pins, provenance=provenance(),
                calendar_sha256=parent["calendar_sha256"], sessions=sessions[:4*n//5])
