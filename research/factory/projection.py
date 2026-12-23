"""Read only externally pinned, physically separate Train+Validation objects."""
from datetime import datetime, timezone
from fractions import Fraction
import os
import re
import stat

from research.datalake import alpaca_etf as etf
from research.intake.v5_1 import UNIVERSE, PRICE
from .ledger import decode, digest, identity

SHA = re.compile("[a-f0-9]{64}")
DAY = 86400
STEP = {"1d": DAY, "1h": 3600}
COINBASE = "84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761"
ALPACA = "28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7"


def read(path, limit):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        if not stat.S_ISREG(os.fstat(fd).st_mode):
            raise ValueError("expected regular file")
        raw = stream.read(limit + 1)
    if len(raw) > limit:
        raise ValueError("oversized factory input")
    return raw


class Panel(dict):
    """Keep the full pinned universe even when proposals use a subset."""

    def __init__(self, rows, meta):
        super().__init__(rows)
        self.universe = frozenset(meta["trainval"])


class Overlap(Panel):
    """Observed rows only, with the pinned calendar including any edge gaps."""

    def __init__(self, rows, meta, gaps):
        super().__init__(rows, meta)
        self.start, self.validation, self.end = (meta[k] for k in ("start", "validation", "end"))
        self.gaps = gaps


def calendar_gaps(meta):
    """Bound missing UTC buckets on the union, never dilute by symbol count."""
    fields = {"missing_buckets", "gap_timestamps"} & meta.keys()
    if not fields:  # Legacy projections must still be completely dense.
        return {s: set() for s in meta["trainval"]}
    gaps = meta.get("gap_timestamps")
    count = meta.get("missing_buckets")
    if (meta["venue"] != "alpaca" or type(count) is not int or type(gaps) is not dict
            or gaps.keys() != meta["trainval"].keys()):
        raise ValueError("invalid gap metadata")
    expected = range(meta["start"], meta["end"], STEP[meta["timeframe"]])
    missing = set()
    for times in gaps.values():
        if (type(times) is not list or any(type(t) is not int or t not in expected for t in times)
                or times != sorted(set(times))):
            raise ValueError("invalid gap timestamps")
        missing.update(times)
    if count != len(missing) or 200 * count > len(expected):
        raise ValueError("invalid or excessive overlap gaps")
    return {s: set(times) for s, times in gaps.items()}


class _ProviderHeader(dict):
    """Keep the checked metadata bound to its external pins through load()."""

    def __init__(self, manifest):
        super().__init__(manifest, synthetic=False)
        self.checked = identity(self)


def header(root, pin, venue, *, source_pin=None, calendar_pin=None):
    """Authenticate metadata before constructing any object path."""
    meta = decode(read(root / "manifest.json", 1 << 20))
    if type(meta) is not dict or set(meta) != {"manifest", "sha256"}:
        raise ValueError("invalid catalog")
    p = meta["manifest"]
    if not pin or meta["sha256"] != pin or identity(p) != pin:
        raise ValueError("catalog pin mismatch")
    if type(p) is not dict or p.get("schema") != "gelt.train-val.v1":
        raise ValueError("PREPARTITIONED_TRAIN_VAL_REQUIRED")
    if venue == etf.VENUE:
        parent = decode(read(root / "parent.json", 1 << 20))
        expected = etf.metadata(parent, p.get("trainval"), source_pin=source_pin, calendar_pin=calendar_pin)
        if identity(expected) != pin:
            raise ValueError("ETF projection disagrees with source")
        if not parent["synthetic"]:
            etf.inventory(root, {"parent.json", "manifest.json"} | {v+".json" for v in p["trainval"].values()})
            return _ProviderHeader(p)
        return dict(p, synthetic=True)
    if source_pin is not None or calendar_pin is not None:
        raise ValueError("unexpected ETF pins")
    optional = {"roster_sha256", "overlap_sha256", "missing_buckets", "gap_timestamps"}
    if (set(p) - optional != {"schema", "venue", "source_sha256", "source_objects",
                             "timeframe", "start", "validation", "end", "holdout_end", "trainval"}
            or p["venue"] != venue or p["timeframe"] not in STEP
            or not SHA.fullmatch(p["source_sha256"])
            or type(p["trainval"]) is not dict or not p["trainval"]
            or not p["trainval"].keys() <= set(UNIVERSE)
            or p["trainval"].keys() != p["source_objects"].keys()):
        raise ValueError("invalid projection")
    for name in ("trainval", "source_objects"):
        if not all(SHA.fullmatch(v) for v in p[name].values()):
            raise ValueError("invalid object pin")
    if set(p["trainval"].values()) & set(p["source_objects"].values()):
        raise ValueError("mixed source objects forbidden")
    times = [p[k] for k in ("start", "validation", "end", "holdout_end")]
    if (any(type(t) is not int or t <= 0 or t % DAY for t in times)
            or not times[0] < times[1] < times[2] < times[3]
            or (times[2] - times[0]) // STEP[p["timeframe"]] > 24000):
        raise ValueError("invalid or excessive projection interval")
    calendar_gaps(p)
    # The sidecar is only catalog metadata. Never open any parent object.
    parent = decode(read(root / "parent.json", 1 << 20))
    fixture = parent.get("synthetic") is True
    source_pin = COINBASE if venue == "coinbase" else ALPACA
    if (identity(parent) != p["source_sha256"] or parent["schema_version"] != 1 or
            not fixture and p["source_sha256"] != source_pin):
        raise ValueError("source catalog mismatch")
    frame = {"1d": "1Day", "1h": "1Hour"}[p["timeframe"]]
    series = parent["series"]
    feed, source = {
        "coinbase": ("exchange", "https://api.exchange.coinbase.com/products/{product}/candles"),
        "alpaca": ("us", "https://data.alpaca.markets/v1beta3/crypto/us/bars"),
    }[venue]
    if fixture:
        feed, source = "synthetic", "fixture:" + venue
    parent_pins = {entry["sha256"] for entry in series.values()}
    if parent_pins.intersection(p["trainval"].values()) or p.get("roster_sha256") in parent_pins:
        raise ValueError("parent object cannot be a projection")
    for symbol, key in p["source_objects"].items():
        entry = series[symbol + ":" + frame]
        if ((entry["symbol"], entry["timeframe"], entry["sha256"], entry["feed"], entry["source"])
                != (symbol, frame, key, feed, source)):
            raise ValueError("source identity mismatch")
        start, end = (datetime.fromisoformat(entry[k]) for k in ("start", "end"))
        if (start.tzinfo != timezone.utc or end.tzinfo != timezone.utc or
                start.timestamp() > times[0] or end.timestamp() < times[2] or
                venue == "coinbase" and (start.timestamp() != times[0] or end.timestamp() != times[3])):
            raise ValueError("projection outside source window")
    if venue == "coinbase":
        days = (times[3] - times[0]) // DAY
        if times[1:3] != [times[0] + (days*i//5)*DAY for i in (3, 4)]:
            raise ValueError("expected chronological 60/20/20 split")
    return dict(p, synthetic=fixture)


def load(root, meta, required):
    # No path supplied by a proposal. No legacy lake.read, slicing or fallback.
    step = STEP[meta["timeframe"]]
    is_etf = meta["venue"] == etf.VENUE
    if is_etf:
        if meta["synthetic"] is False or isinstance(meta, _ProviderHeader):
            if not isinstance(meta, _ProviderHeader) or meta.checked != identity(meta):
                raise ValueError("expected unchanged pinned ETF header")
        etf.check_provenance(meta["provenance"], meta["synthetic"])
    expected = meta["sessions"] if is_etf else range(meta["start"], meta["end"], step)
    gaps = calendar_gaps(meta)
    required = set(required)
    # A sparse manifest commits the whole panel. Verify even a gap assigned
    # to a symbol outside this proposal before accepting its calendar.
    verify = required | set(gaps) if is_etf or "gap_timestamps" in meta else required
    result = {}
    for symbol in sorted(verify):
        if symbol not in meta["trainval"]:
            raise ValueError("missing projected symbol " + symbol)
        pin = meta["trainval"][symbol]
        raw = read(root / (pin + ".json"), 8 << 20)
        if digest(raw) != pin:
            raise ValueError("projection object pin mismatch")
        rows = decode(raw)
        if is_etf:
            if set(rows) != {"symbol", "bars", "provenance"} or rows["symbol"] != symbol:
                raise ValueError("invalid ETF projection object")
            etf.check_provenance(rows["provenance"], meta["synthetic"])
            rows = rows["bars"]
        if type(rows) is not list or len(rows) + len(gaps[symbol]) != len(expected):
            raise ValueError("incomplete projection")
        observed = (ts for ts in expected if ts not in gaps[symbol])
        for ts, row in zip(observed, rows, strict=True):
            if (type(row) is not dict or set(row) != {"ts", "o", "h", "l", "c"}
                    or type(row["ts"]) is not int or row["ts"] != ts
                    or not all(PRICE.fullmatch(row[k]) for k in "ohlc")):
                raise ValueError("invalid timestamp, price or gap")
            o, h, low, close = (Fraction(row[k]) for k in "ohlc")
            if not 0 < low <= min(o, close) <= max(o, close) <= h:
                raise ValueError("invalid OHLC")
            row.update(symbol=symbol, known=ts+step)
        if symbol in required:
            result[symbol] = rows
    if meta["venue"] == "alpaca":
        return Overlap(result, meta, gaps)
    return Panel(result, meta)


def roster(root, meta):
    """Optional complete, externally pinned active-roster daily return projection."""
    pin = meta.get("roster_sha256")
    if not pin:
        return None
    if not SHA.fullmatch(pin) or pin in meta["source_objects"].values():
        raise ValueError("invalid roster pin")
    raw = read(root / (pin + ".json"), 8 << 20)
    if digest(raw) != pin:
        raise ValueError("roster pin mismatch")
    doc = decode(raw)
    if (set(doc) != {"active_ids", "returns", "start", "end"} or
            doc["start"] != meta["validation"] or doc["end"] != meta["end"] or
            not 1 <= len(doc["active_ids"]) <= 64 or sorted(doc["returns"]) != doc["active_ids"]):
        raise ValueError("missing or unaligned roster evidence")
    result = []
    for key in doc["active_ids"]:
        values = doc["returns"][key]
        if (not key or type(values) is not list or len(values)*DAY != doc["end"]-doc["start"] or
                not all(re.fullmatch(r"-?[0-9]{1,18}(?:\.[0-9]{1,18})?", x) and Fraction(x) >= -1
                        for x in values)):
            raise ValueError("invalid daily roster returns")
        result.append(list(map(float, values)))
    return result
