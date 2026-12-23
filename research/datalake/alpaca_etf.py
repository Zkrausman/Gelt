"""Offline normalized ETF source contracts. No provider client or credential path."""
from datetime import date, timedelta
from fractions import Fraction
import re
import stat

from . import lake

VENUE = "alpaca-etf"
SYMBOLS = ("IBIT", "ETHA", "SPY", "QQQ", "SMH", "GLD", "TLT", "XLE")
DAY = 86400
EPOCH = date(1970, 1, 1)
SHA = re.compile("[a-f0-9]{64}")
PRICE = re.compile(r"[0-9]{1,18}(?:\.[0-9]{1,18})?")
SOURCE = "gelt.alpaca-etf.train-val-source.v1"
PROVIDER_SOURCE = "gelt.alpaca-etf.provider-train-val.v1"


def require(ok):
    if not ok:
        raise ValueError("invalid adjusted ETF input")


def provenance(synthetic=True):
    require(type(synthetic) is bool)
    source, feed = ("fixture:alpaca-etf", "synthetic") if synthetic else ("alpaca:stocks", "iex")
    return dict(source=source, feed=feed, timeframe="1d",
                adjustment="all", splits=True, dividends=True, total_return=True)


def check_provenance(value, synthetic=True):
    # JSON distinguishes booleans from the integers 0 and 1.
    require(lake.encode(value) == lake.encode(provenance(synthetic)))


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


def prefix_metadata(sessions):
    end = 4*len(sessions)//5
    return dict(start=sessions[0], end_exclusive=sessions[end],
                sessions_sha256=lake.digest(lake.encode(sessions[:end])))


def inventory(root, names, directories=()):
    """Provider directories are dedicated and contain only committed files."""
    remaining = set(names) | set(directories)
    for path in root.iterdir():
        require(path.name in remaining)
        remaining.remove(path.name)
    require(not remaining)
    for name in names:
        info = (root / name).lstat()
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1)
    for name in directories:
        require(stat.S_ISDIR((root / name).lstat().st_mode))


def source_catalog(schedule, calendar_pin, response, *, source_pin=None):
    """Return immutable source bytes for the first 80% of sessions only."""
    sessions = calendar(schedule, calendar_pin)
    prefix = sessions[:4*len(sessions)//5]
    require(type(response) is dict and set(response) == {"provenance", "bars"})
    synthetic = source_pin is None
    check_provenance(response["provenance"], synthetic)
    origin = response["provenance"]
    bars = response["bars"]
    require(type(bars) is dict and bars.keys() == set(SYMBOLS))
    series, objects = {}, {}
    for symbol in SYMBOLS:
        rows = normalize(bars[symbol], prefix)
        raw = lake.encode(dict(symbol=symbol, provenance=origin, bars=bars[symbol]))
        pin = lake.digest(raw)
        objects[pin] = raw
        series[symbol] = dict(sha256=pin, count=len(prefix), provenance=origin)
        if not synthetic:
            projected = lake.encode(dict(symbol=symbol, provenance=origin, bars=rows))
            series[symbol].update(prefix_metadata(sessions), trainval_sha256=lake.digest(projected))
    parent = dict(schema=SOURCE if synthetic else PROVIDER_SOURCE, synthetic=synthetic,
                  series=series, calendar=schedule, calendar_sha256=calendar_pin, provenance=origin)
    if not synthetic:
        require(lake.digest(lake.encode(parent)) == source_pin)
    return parent, objects


def source_details(parent, *, source_pin=None, calendar_pin=None):
    """Validate all series before constructing any object path."""
    require(type(parent) is dict and set(parent) == {
        "schema", "synthetic", "series", "calendar", "calendar_sha256", "provenance"}
        and type(parent["synthetic"]) is bool)
    synthetic = parent["synthetic"]
    if synthetic:
        require(parent["schema"] == SOURCE and source_pin is None and calendar_pin is None)
    else:
        require(parent["schema"] == PROVIDER_SOURCE and type(source_pin) is str
                and type(calendar_pin) is str and calendar_pin == parent["calendar_sha256"]
                and source_pin == lake.digest(lake.encode(parent)))
    check_provenance(parent["provenance"], synthetic)
    sessions = calendar(parent["calendar"], parent["calendar_sha256"])
    n = len(sessions)
    series = parent["series"]
    require(type(series) is dict and series.keys() == set(SYMBOLS))
    sources, projections = {}, set()
    prefix = {} if synthetic else prefix_metadata(sessions)
    fields = {"count", "sha256", "provenance"}
    if not synthetic:
        fields.update(prefix)
        fields.add("trainval_sha256")
    for symbol, entry in series.items():
        require(type(entry) is dict and set(entry) == fields
                and type(entry["count"]) is int and entry["count"] == 4*n//5
                and type(entry["sha256"]) is str and SHA.fullmatch(entry["sha256"]))
        check_provenance(entry["provenance"], synthetic)
        if not synthetic:
            require(all(type(entry[k]) is type(v) and entry[k] == v for k, v in prefix.items())
                    and type(entry["trainval_sha256"]) is str and SHA.fullmatch(entry["trainval_sha256"]))
            projections.add(entry["trainval_sha256"])
        sources[symbol] = entry["sha256"]
    require(len(set(sources.values())) == len(SYMBOLS))
    if not synthetic:
        require(len(projections) == len(SYMBOLS) and projections.isdisjoint(sources.values()))
    return sessions, sources


def metadata(parent, pins, *, source_pin=None, calendar_pin=None):
    """Derive the sole permitted projection from authenticated source metadata."""
    sessions, sources = source_details(parent, source_pin=source_pin, calendar_pin=calendar_pin)
    n = len(sessions)
    require(type(pins) is dict and pins.keys() == set(SYMBOLS)
            and all(type(pin) is str and SHA.fullmatch(pin) for pin in pins.values())
            and len(set(pins.values())) == len(SYMBOLS)
            and not set(sources.values()) & set(pins.values()))
    if not parent["synthetic"]:
        require(all(pins[s] == parent["series"][s]["trainval_sha256"] for s in SYMBOLS))
    return dict(schema="gelt.train-val.v1", venue=VENUE, timeframe="1d",
                source_sha256=lake.digest(lake.encode(parent)), source_objects=sources,
                start=sessions[0], validation=sessions[3*n//5], end=sessions[4*n//5],
                holdout_end=sessions[-1]+DAY, trainval=pins, provenance=parent["provenance"],
                calendar_sha256=parent["calendar_sha256"], sessions=sessions[:4*n//5])
