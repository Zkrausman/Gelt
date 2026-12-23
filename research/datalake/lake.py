"""Immutable JSON objects, one atomic catalog, and UTC coverage checks."""
import csv
import hashlib
import json
import math
import os
import tempfile
from datetime import date, datetime, timedelta, timezone

from . import alpaca, coinbase

SYMBOLS = ("BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LTC/USD", "LINK/USD")
STEPS = {"1Day": timedelta(days=1), "1Hour": timedelta(hours=1)}
UTC = timezone.utc


def stamp(t):
    return t.isoformat().replace("+00:00", "Z")


def parse(value):
    t = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if t.tzinfo is None:
        raise ValueError("missing offset")
    return t.astimezone(UTC)


def boundary(now, step):
    return now - (now - datetime(1970, 1, 1, tzinfo=UTC)) % step


def encode(data):
    return (json.dumps(data, sort_keys=True, separators=(",", ":"), allow_nan=False)
            + "\n").encode()


def digest(data):
    return hashlib.sha256(data).hexdigest()


def write(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as out:
        out.write(data)
    os.replace(out.name, path)


class CatalogError(ValueError):
    """Catalog integrity or schema failure."""


def catalog(root):
    path = root / "manifest.json"
    if not path.exists():
        return {}
    try:
        envelope = json.loads(path.read_bytes())
        payload = envelope["manifest"]
        if payload["schema_version"] != 1 or digest(encode(payload)) != envelope["sha256"]:
            raise CatalogError
        return payload["series"]
    except (KeyError, TypeError, ValueError) as exc:
        raise CatalogError from exc


def publish(root, entries):
    payload = dict(schema_version=1, series=entries)
    write(root / "manifest.json", encode(dict(manifest=payload, sha256=digest(encode(payload)))))


def store(root, rows, **metadata):
    data = encode(rows)
    sha = digest(data)
    path = root / "objects" / (sha + ".json")
    if path.exists():
        if path.read_bytes() != data:
            raise ValueError("corrupt object")
    else:
        write(path, data)
    return dict(metadata, sha256=sha, count=len(rows), minimum=rows[0]["t"],
                maximum=rows[-1]["t"])


def read(root, entry):
    data = (root / "objects" / (entry["sha256"] + ".json")).read_bytes()
    if digest(data) != entry["sha256"]:
        raise ValueError("object checksum")
    return json.loads(data)


def finite(x):
    return type(x) in (float, int) and math.isfinite(x)


def inspect(rows, frame, start, end, now):
    errors = set()
    times = set()
    previous = None
    step = STEPS[frame]
    for row in rows:
        t = parse(row["t"])
        if t in times:
            errors.add("duplicate")
        if previous and t < previous:
            errors.add("non_monotonic")
        previous = t
        if t + step > now:
            errors.add("incomplete")
        if boundary(t, step) != t or not start <= t < end:
            errors.add("off_grid_or_range")
        else:
            times.add(t)
        o, h, low, c = (row[k] for k in "ohlc")
        if not all(finite(x) and x > 0 for x in (o, h, low, c)):
            errors.add("invalid_price")
        elif not low <= min(o, c) <= max(o, c) <= h:
            errors.add("invalid_ohlc")
        if not finite(row["v"]) or row["v"] < 0:
            errors.add("invalid_volume")
    gaps = []
    cursor = start
    for t in sorted(times):
        if t > cursor:
            gaps.append([stamp(cursor), stamp(t)])
        cursor = t + step
    if cursor < end:
        gaps.append([stamp(cursor), stamp(end)])
    return dict(status="INVALID" if errors else "GAP" if gaps else "PASS",
                errors=sorted(errors), gaps=gaps)


def yields(path):
    with path.open(encoding="utf-8", newline="") as stream:
        if path.suffix.lower() == ".csv":
            records = csv.DictReader(stream)
        elif path.suffix.lower() == ".json":
            records = json.load(stream)
        else:
            raise ValueError("unknown rate format")
        rows = []
        for record in records:
            day = date.fromisoformat(record["date"]).isoformat()
            value = record["yield"]
            if isinstance(value, bool) or not math.isfinite(float(value)):
                raise ValueError("invalid rate")
            if rows and rows[-1]["t"] >= day:
                raise ValueError("unordered rates")
            rows.append(dict(t=day, rate=float(value)))
        if not rows:
            raise ValueError("empty rates")
        return rows


PROVIDERS = {"alpaca": (alpaca.SOURCE, "us"), "coinbase": (coinbase.SOURCE, "exchange")}


def provenance(entries):
    identities = {(e["source"], e["feed"]) for k, e in entries.items() if k != "rates"}
    if len(identities) > 1 or not identities.issubset(PROVIDERS.values()):
        raise ValueError("mixed or unrecognized provider")
    return next(iter(identities), None)


def sync(root, entries, symbol, frame, start, now, provider="alpaca"):
    source, feed = PROVIDERS[provider]
    if provenance(entries) not in (None, (source, feed)):
        raise ValueError("provider mismatch")
    key = symbol + ":" + frame
    step = STEPS[frame]
    end = boundary(now, step)
    rows = []
    if key in entries:
        entry = entries[key]
        rows = read(root, entry)
        start = parse(entry["start"])
        if end < parse(entry["end"]):
            raise ValueError("clock regression")
    if start is None or boundary(start, step) != start or start >= end:
        raise ValueError("need aligned historical start")
    cursor = parse(rows[-1]["t"]) + step if rows else start
    if cursor >= end:
        return
    stream = (coinbase.bars(symbol, frame, cursor, end) if provider == "coinbase" else
              alpaca.bars(symbol, frame, stamp(cursor), stamp(end - timedelta(seconds=1))))
    for raw in stream:
        t = parse(raw["t"])
        if t >= end:
            continue
        if t < cursor:
            raise ValueError("unexpected overlap")
        rows.append(dict(t=stamp(t), **{k: raw[k] for k in "ohlcv"}))
    health = inspect(rows, frame, start, end, now)
    if health["errors"] or not rows:
        return health
    entries[key] = store(root, rows, symbol=symbol, timeframe=frame, feed=feed,
                         source=source, start=stamp(start), end=stamp(end),
                         fetched_at=stamp(datetime.now(UTC)))


def audit(root, entries, now):
    reports = {}
    for key, entry in entries.items():
        try:
            rows = read(root, entry)
        except (OSError, ValueError):
            reports[key] = dict(status="CHECKSUM")
            continue
        if key == "rates":
            reports[key] = dict(status="PASS")
        else:
            reports[key] = inspect(rows, entry["timeframe"], parse(entry["start"]),
                                   parse(entry["end"]), min(now, parse(entry["fetched_at"])))
        if (len(rows) != entry["count"] or not rows or rows[0]["t"] != entry["minimum"]
                or rows[-1]["t"] != entry["maximum"]):
            reports[key]["status"] = "INVALID"
    return reports


def split(entries):
    bars = [e for key, e in entries.items() if key != "rates"]
    step = max(STEPS[e["timeframe"]] for e in bars)
    start = max(parse(e["start"]) for e in bars)
    start = boundary(start + step - timedelta(microseconds=1), step)
    end = boundary(min(parse(e["end"]) for e in bars), step)
    n = (end - start) // step
    if n < 5:
        raise ValueError("need five common intervals")
    a, b = start + step * (3 * n // 5), start + step * (4 * n // 5)
    return dict(train=[stamp(start), stamp(a)], validation=[stamp(a), stamp(b)],
                untouched_holdout=[stamp(b), stamp(end)])


def common_days(entries, reports):
    """Longest complete UTC day run across every supplied series, earliest on ties."""
    start = max(parse(e["start"]) for e in entries.values())
    end = min(parse(e["end"]) for e in entries.values())
    day = STEPS["1Day"]
    gaps = []
    for key in entries:
        report = reports[key]
        if report["status"] not in ("PASS", "GAP"):
            raise ValueError("invalid source series")
        gaps.extend((parse(a), parse(b)) for a, b in report["gaps"])
    spans = []
    for a, b in sorted(gaps) + [(end, end)]:
        left = boundary(start + day - timedelta(microseconds=1), day)
        right = boundary(min(a, end), day)
        if right > left:
            spans.append((left, right))
        start = max(start, b)
    if not spans:
        raise ValueError("no full days in common")
    return max(spans, key=lambda span: span[1] - span[0])


def store_etf(root, schedule, calendar_pin, response, *, source_pin=None):
    """Exclusive offline intake. Never register this fixture with crypto sync."""
    from . import alpaca_etf

    parent, objects = alpaca_etf.source_catalog(schedule, calendar_pin, response, source_pin=source_pin)
    if ".." in root.parts or any(p.is_symlink() for p in root.parents):
        raise ValueError("unsafe ETF destination")
    root.mkdir(mode=0o700)
    for pin, raw in objects.items():
        write(root / "objects" / (pin + ".json"), raw)
    pin = digest(encode(parent))
    write(root / "manifest.json", encode(dict(manifest=parent, sha256=pin)))
    return pin
