"""Offline partition and redacted diagnostics. No screening or release authority."""
import argparse
from contextlib import contextmanager, ExitStack
from datetime import datetime, timedelta, timezone
from decimal import Decimal
from fractions import Fraction
import json
import os
from pathlib import Path
import re

from research.agent_discover.researcher import ARXIV, TOPICS
from research.datalake import alpaca_etf as etf
from research.datalake.lake import PROVIDERS
from research.intake.v5_1 import PRICE, UNIVERSE
from . import projection
from .ledger import decode, digest, encode, identity
from .projection import DAY, SHA, STEP

REPO = Path(__file__).resolve().parents[2]
FRAMES = {"1d": "1Day", "1h": "1Hour"}
EPOCH = datetime(1970, 1, 1, tzinfo=timezone.utc)


def check(condition):
    if not condition:
        raise ValueError("invalid custodian input")


def location(value):
    check(value)
    path = Path(value).absolute()
    check(".." not in path.parts and path.anchor == "/" and path != path.parent)
    return path


def disjoint(left, right):
    return not (left.is_relative_to(right) or right.is_relative_to(left))


@contextmanager
def directory(path):
    """Pin each directory component. Consumer reads use this open directory."""
    flags = os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY
    fd = os.open("/", flags)
    try:
        for name in path.parts[1:]:
            child = os.open(name, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        yield Path("/proc/self/fd") / str(fd)
    finally:
        os.close(fd)


def publish(outputs, inputs):
    # Validate all destinations before creating any. Never reuse a directory.
    with ExitStack() as stack:
        targets = []
        for path, files in outputs:
            check(all(disjoint(path, other) for other in [REPO, *inputs]))
            inputs = [*inputs, path]
            target = stack.enter_context(directory(path.parent)) / path.name
            check(not os.path.lexists(target))
            targets.append((target, files))
        for target, files in targets:
            target.mkdir(mode=0o700)
            fd = os.open(target, os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY)
            try:
                for name, raw in files.items():
                    out = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                                  0o600, dir_fd=fd)
                    with os.fdopen(out, "wb") as stream:
                        stream.write(raw)
            finally:
                os.close(fd)


def utc(text, *, fetched=False):
    check(re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}"
                       + (r"(?:\.[0-9]{1,6})?" if fetched else "") + "Z", text))
    instant = datetime.fromisoformat(text)
    return (instant - EPOCH) // timedelta(seconds=1)


def catalog(root, pin, venue, frame):
    raw = projection.read(root / "manifest.json", 1 << 20)
    doc = decode(raw)
    parent = doc["manifest"]
    check(set(doc) == {"manifest", "sha256"} and raw == encode(doc)
          and doc["sha256"] == pin == identity(parent)
          and type(parent["schema_version"]) is int and parent["schema_version"] == 1)
    synthetic = parent.get("synthetic") is True
    source, feed = PROVIDERS[venue]
    if synthetic:
        source, feed = "fixture:" + venue, "synthetic"
    else:
        check(pin == {"coinbase": projection.COINBASE, "alpaca": projection.ALPACA}[venue])
    check(set(parent) == ({"schema_version", "series", "synthetic"} if synthetic
                          else {"schema_version", "series"}))
    selected = {}
    # parent.json must contain only catalog metadata, including unselected frames.
    for key, entry in parent["series"].items():
        check(set(entry) == {"symbol", "timeframe", "feed", "source", "start", "end",
                             "fetched_at", "sha256", "count", "minimum", "maximum"})
        symbol, period = entry["symbol"], entry["timeframe"]
        check(symbol in UNIVERSE and period in FRAMES.values() and key == symbol + ":" + period
              and (entry["source"], entry["feed"]) == (source, feed)
              and SHA.fullmatch(entry["sha256"]) and type(entry["count"]) is int
              and 0 < entry["count"] <= 100000)
        start, end = utc(entry["start"]), utc(entry["end"])
        check(0 < start <= utc(entry["minimum"]) <= utc(entry["maximum"]) < end
              <= utc(entry["fetched_at"], fetched=True))
        if period == FRAMES[frame]:
            selected[symbol] = entry
    check(selected)
    return parent, selected, synthetic


def unique(pairs):
    row = dict(pairs)
    check(len(row) == len(pairs))
    return row


class Numeric(str):
    """A validated JSON number, distinct from a quoted source string."""


def number(text):
    # Bound exponent expansion before converting the original decimal token.
    check(len(text) <= 48)
    value = Decimal(text)
    check(value.is_finite() and -18 <= value.as_tuple().exponent <= 18)
    s = format(value, "f")
    check(PRICE.fullmatch(s))
    return Numeric(s)


def bars(objects, entry, step):
    raw = projection.read(objects / (entry["sha256"] + ".json"), 16 << 20)
    # Bound expansion before constructing Python objects. Lake bars are
    # flat six-field records with only a UTC string and numeric tokens.
    count = entry["count"]
    check(digest(raw) == entry["sha256"] and raw.startswith(b"[{") and raw.endswith(b"}]\n")
          and raw.count(b"[") == 1 and raw.count(b"{") == count
          and raw.count(b",") == 6*count - 1)
    rows = json.loads(raw.decode("utf8"), parse_float=number, parse_int=number,
                      parse_constant=number, object_pairs_hook=unique)
    check(type(rows) is list and len(rows) == entry["count"]
          and rows[0]["t"] == entry["minimum"] and rows[-1]["t"] == entry["maximum"])
    previous = 0
    start, end = utc(entry["start"]), utc(entry["end"])
    check(start % step == end % step == 0)
    for row in rows:
        check(type(row) is dict and set(row) == set("tohlcv"))
        ts = utc(row["t"])
        check(previous < ts and start <= ts < end and ts % step == 0)
        previous = ts
        check(all(type(row[k]) is Numeric for k in "ohlcv"))
        o, h, low, close = (Fraction(row[k]) for k in "ohlc")
        check(0 < low <= min(o, close) <= max(o, close) <= h)
        yield dict(ts=ts, **{k: str(row[k]) for k in "ohlc"})


def window(entries, frame, primary, synthetic):
    starts = {utc(e["start"]) for e in entries.values()}
    ends = {utc(e["end"]) for e in entries.values()}
    if primary is None:
        check(len(starts) == len(ends) == 1)
        start, stop = starts.pop(), ends.pop()
        days = (stop - start) // DAY
        check(start % DAY == stop % DAY == 0 and days >= 5)
        validation, end = [start + (days*i//5)*DAY for i in (3, 4)]
    else:
        check(primary["timeframe"] == frame and primary["synthetic"] == synthetic
              and entries.keys() == primary["trainval"].keys())
        validation, end, stop = (primary[k] for k in ("validation", "end", "holdout_end"))
        first = max(utc(e["minimum"]) for e in entries.values())
        start = max(primary["start"], (first + DAY - 1)//DAY * DAY)
        check(min(ends) >= end and validation - start >= 21 * STEP[frame])
    check((end - start) // STEP[frame] <= 24000)
    return start, validation, end, stop


def partition_etf(args):
    # The catalog contains no suffix object. Only the independent schedule
    # spans the whole window. Never send a session panel through UTC gap logic.
    check(args.timeframe == "1d" and args.primary is None and args.primary_sha256 is None
          and args.out_holdout is None)
    lake, dest = location(args.lake), location(args.out_trainval)
    files, pins = {}, {}
    with directory(lake) as root:
        raw = projection.read(root / "manifest.json", 1 << 20)
        doc = decode(raw)
        parent = doc["manifest"]
        check(set(doc) == {"manifest", "sha256"} and raw == encode(doc)
              and doc["sha256"] == args.source_sha256 == identity(parent))
        synthetic = parent.get("synthetic") is True
        evidence = dict(source_pin=None if synthetic else args.source_sha256,
                        calendar_pin=getattr(args, "calendar_sha256", None))
        sessions, sources = etf.source_details(parent, **evidence)
        if not synthetic:
            etf.inventory(root, {"manifest.json"}, {"objects"})
        expected = sessions[:4*len(sessions)//5]
        with directory(lake / "objects") as objects:
            if not synthetic:
                etf.inventory(objects, {pin + ".json" for pin in sources.values()})
            for symbol, pin in sources.items():
                raw = projection.read(objects / (pin + ".json"), 8 << 20)
                check(digest(raw) == pin)
                obj = decode(raw)
                check(set(obj) == {"symbol", "bars", "provenance"} and obj["symbol"] == symbol)
                etf.check_provenance(obj["provenance"], synthetic)
                rows = etf.normalize(obj["bars"], expected)
                raw = encode(dict(symbol=symbol, bars=rows, provenance=obj["provenance"]))
                pins[symbol] = digest(raw)
                files[pins[symbol] + ".json"] = raw
    meta = etf.metadata(parent, pins, **evidence)
    pin = identity(meta)
    files["parent.json"] = encode(parent)
    files["manifest.json"] = encode(dict(manifest=meta, sha256=pin))
    publish([(dest, files)], [lake])
    return dict(manifest_sha256=pin)


def partition(args):
    if args.venue == etf.VENUE:
        return partition_etf(args)
    check(getattr(args, "calendar_sha256", None) is None)
    lake, dest = location(args.lake), location(args.out_trainval)
    inputs = [lake]
    primary = None
    if args.venue == "alpaca":
        check(args.primary and args.primary_sha256)
        inputs.append(location(args.primary))
        check(disjoint(*inputs))
        with directory(inputs[-1]) as root:
            primary = projection.header(root, args.primary_sha256, "coinbase")
    else:
        check(args.primary is None and args.primary_sha256 is None)
    frame, step = args.timeframe, STEP[args.timeframe]
    holdout = location(args.out_holdout) if args.out_holdout is not None else None
    files, tape, pins, gaps = {}, {}, {}, {}
    with directory(lake) as root:
        parent, entries, synthetic = catalog(root, args.source_sha256, args.venue, frame)
        start, validation, end, stop = window(entries, frame, primary, synthetic)
        until = stop if primary is None or holdout else end
        with directory(lake / "objects") as objects:
            for symbol, entry in entries.items():
                prefix, suffix = [], []
                suffix_count = 0
                for row in bars(objects, entry, step):
                    if start <= row["ts"] < end:
                        prefix.append(row)
                    elif end <= row["ts"] < until:
                        suffix_count += 1
                        if holdout:
                            suffix.append(row)
                # bars() already enforces strictly increasing, aligned UTC
                # observations. Only the secondary Train+Val prefix may be sparse.
                observed = {row["ts"] for row in prefix}
                gaps[symbol] = [ts for ts in range(start, end, step) if ts not in observed]
                if primary is None:
                    check(not gaps[symbol])
                if until > end:
                    check(suffix_count == (until - end) // step)
                raw = encode(prefix)
                check(len(raw) <= 8 << 20)
                pins[symbol] = digest(raw)
                files[pins[symbol] + ".json"] = raw
                if holdout:
                    tape[symbol] = suffix
    check(set(pins.values()).isdisjoint(e["sha256"] for e in parent["series"].values()))
    meta = dict(schema="gelt.train-val.v1", venue=args.venue, source_sha256=args.source_sha256,
                timeframe=frame, start=start, validation=validation, end=end, holdout_end=stop,
                source_objects={s: e["sha256"] for s, e in entries.items()}, trainval=pins)
    if primary is not None:
        meta.update(missing_buckets=len(set().union(*gaps.values())), gap_timestamps=gaps)
        projection.calendar_gaps(meta)
    files["parent.json"] = encode(parent)
    pin = identity(meta)
    files["manifest.json"] = encode(dict(manifest=meta, sha256=pin))
    result = dict(manifest_sha256=pin)
    outputs = []
    if holdout:
        raw = encode(tape)
        sealed = dict(schema="gelt.custodian-holdout.v1", projection=pin,
                      start=end, end=stop, tape_sha256=digest(raw))
        result["holdout_manifest_sha256"] = identity(sealed)
        outputs.append((holdout, {
            "tape.json": raw, "manifest.json": encode(dict(manifest=sealed, sha256=identity(sealed)))}))
    publish([*outputs, (dest, files)], inputs)
    return result


def classify(panel, frame):
    """Equal symbol weights. Measure daily directional efficiency and movement."""
    stride = DAY // STEP[frame]
    efficiency = movement = Fraction()
    for rows in panel.values():
        prices = [Fraction(row["c"]) for row in rows[stride-1::stride]]
        check(len(prices) >= 2)
        distance = sum(abs(b - a) for a, b in zip(prices, prices[1:]))
        if distance:
            efficiency += abs(prices[-1] - prices[0]) / distance
        movement += distance / sum(prices[:-1])
    efficiency /= len(panel)
    movement /= len(panel)
    regime = "range" if efficiency <= Fraction(1, 4) else (
        "trend" if efficiency >= Fraction(3, 4) else "mixed")
    volatility = "low" if movement < Fraction(1, 100) else (
        "high" if movement >= Fraction(3, 100) else "normal")
    return regime, volatility


def diagnostics(args):
    raw = args.references.encode()
    check(len(raw) <= 16384)
    refs = decode(raw)
    check(set(refs) == {"corpus", "paper2agent_sha256"}
          and identity(refs) == args.references_sha256 and SHA.fullmatch(refs["paper2agent_sha256"]))
    papers = refs["corpus"]
    check(type(papers) is list and 1 <= len(papers) <= 32)
    seen = set()
    for row in papers:
        check(set(row) == {"canonical_url", "topic"} and ARXIV.fullmatch(row["canonical_url"])
              and row["topic"] in TOPICS and row["canonical_url"] not in seen)
        seen.add(row["canonical_url"])
    check({"momentum", "reversion"} <= {row["topic"] for row in papers})
    lake = location(args.lake)
    with directory(lake) as root:
        meta = projection.header(root, args.manifest_sha256, "coinbase")
        panel = projection.load(root, meta, meta["trainval"])
    regime, volatility = classify(panel, meta["timeframe"])
    sidecar = encode(dict(schema="gelt.train-val-diagnostics.v1", projection=args.manifest_sha256,
                          start=meta["start"], validation=meta["validation"], end=meta["end"],
                          regime=regime, volatility=volatility, **refs))
    pin = digest(sidecar)
    publish([(location(args.out_diagnostics), {"diagnostics.json": sidecar,
                                              "diagnostics.sha256": (pin + "\n").encode()})], [lake])
    return dict(evidence_sha256=pin)


def main(argv=None):
    parser = argparse.ArgumentParser(allow_abbrev=False)
    commands = parser.add_subparsers(required=True)
    for function in (partition, diagnostics):
        cmd = commands.add_parser(function.__name__, allow_abbrev=False)
        cmd.set_defaults(run=function)
        cmd.add_argument("--lake", required=True)
        if function is partition:
            cmd.add_argument("--venue", choices=(*PROVIDERS, etf.VENUE), required=True)
            cmd.add_argument("--timeframe", choices=tuple(STEP), required=True)
            cmd.add_argument("--source-sha256", required=True)
            cmd.add_argument("--calendar-sha256")
            cmd.add_argument("--out-trainval", required=True)
            cmd.add_argument("--out-holdout")
            cmd.add_argument("--primary")
            cmd.add_argument("--primary-sha256")
        else:
            cmd.add_argument("--manifest-sha256", required=True)
            cmd.add_argument("--references", required=True, help="approved reference JSON")
            cmd.add_argument("--references-sha256", required=True)
            cmd.add_argument("--out-diagnostics", required=True)
    args = parser.parse_args(argv)
    try:
        result = args.run(args)
    except (OSError, ValueError, TypeError, ArithmeticError, KeyError, AttributeError, RecursionError):
        parser.exit(2, "custodian refused invalid or inaccessible input or destination\n")
    print(encode(result).decode(), end="")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
