"""Offline custodian for physically separated UTC daily native-volume objects."""
import argparse
from contextlib import contextmanager
from datetime import datetime, timezone
from decimal import Decimal
import json
import os
from pathlib import Path
import stat
import sys

from research.campaigns import batch7_barbell_trainval as prior
from research.datalake import crypto_volume_projection as volume, lake
from research.factory.ledger import decode, digest, encode, identity

require = volume.require
START, END, DAY = 1677974400, volume.END, volume.DAY
SYMBOLS = {"coinbase": volume.UNIVERSE, "alpaca": prior.PAIR}
# These physical partitions end at the exclusive cutoff. Batch 7's raw
# catalogs also describe later dates and must never be used as fallbacks.
ROOTS = {v: prior.BASE / f"raw-{v}-pre20250911" for v in SYMBOLS}
PINS = {
    "coinbase": "85e5bc9135e4fb0325bf2ae5df27d304661faa949b3449a04e6e2d561c6f79e3",
    "alpaca": "d0f3b782efbc8e7f6339fe1b14430a57650cdb0c87beecfa4a2f0ada54cbbe34",
}
STAGE = Path("/home/zack/.local/state/gelt-research-staging")
BLOCKED = "AWAITING_CUTOFF_SAFE_OBJECTS"


@contextmanager
def root_fd(path):
    require(path.anchor == "/" and ".." not in path.parts and
            not any(s.upper().startswith("SEALED-HOLDOUT") for s in path.parts), "unsafe path")
    flags = os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY
    fd = os.open("/", flags)
    try:
        for name in path.parts[1:]:
            child = os.open(name, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        info = os.fstat(fd)
        require(info.st_uid == os.geteuid() and stat.S_IMODE(info.st_mode) == 0o700,
                "private partition directory required")
        yield fd
    finally:
        os.close(fd)


def read(fd, name, limit):
    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
    require(info.st_mode == (stat.S_IFREG | 0o600) and info.st_nlink == 1
            and info.st_uid == os.geteuid() and 0 < info.st_size <= limit, "private input")
    handle = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    with os.fdopen(handle, "rb") as f:
        opened = os.fstat(handle)
        require(os.path.samestat(info, opened) and info.st_ctime_ns == opened.st_ctime_ns,
                "input replaced")
        raw = f.read(limit+1)
        require(len(raw) == info.st_size and os.fstat(handle).st_ctime_ns == info.st_ctime_ns,
                "input changed")
        return raw


def midnight(text):
    dt = datetime.strptime(text, "%Y-%m-%dT00:00:00Z").replace(tzinfo=timezone.utc)
    require(dt.strftime("%Y-%m-%dT00:00:00Z") == text, "noncanonical UTC date")
    return (dt.date()-datetime(1970, 1, 1).date()).days*DAY


def preflight(venue):
    """Metadata only. Never open the object directory to determine coverage."""
    with root_fd(ROOTS[venue]) as fd:
        doc = decode(read(fd, "manifest.json", 1 << 20))
    require(type(doc) is dict and doc.keys() == {"manifest", "sha256"}, "invalid envelope")
    meta = doc["manifest"]
    require(type(meta) is dict and meta.keys() == {"schema_version", "series"}
            and type(meta["series"]) is dict
            and type(meta["schema_version"]) is int and meta["schema_version"] == 1
            and doc["sha256"] == identity(meta) == PINS[venue], "untrusted manifest")
    require(meta["series"].keys() == {s+":1Day" for s in SYMBOLS[venue]}, "partition roster")
    refs, crossing = {}, []
    for symbol in SYMBOLS[venue]:
        entry = meta["series"][symbol+":1Day"]
        require(type(entry) is dict and entry.keys() == {
            "symbol", "timeframe", "source", "feed", "count", "minimum", "maximum",
            "start", "end", "sha256", "fetched_at"} and entry["symbol"] == symbol
            and entry["timeframe"] == "1Day"
            and (entry["source"], entry["feed"]) == lake.PROVIDERS[venue]
            and volume.SHA.fullmatch(entry["sha256"]), "daily source metadata")
        first, last, start, end = (midnight(entry[k]) for k in ("minimum", "maximum", "start", "end"))
        if last >= END or end > END:
            crossing.append(symbol)
        else:
            require(first == start == START and last == END-DAY and end == END
                    and type(entry["count"]) is int and entry["count"] == (END-START)//DAY,
                    "incomplete daily partition")
        refs[symbol] = entry["sha256"]
    require(len(set(refs.values())) == len(refs), "duplicate source object")
    return dict(venue=venue, manifest_sha256=PINS[venue], required=len(refs),
                crossing_cutoff=crossing), None if crossing else refs


def number(value):
    require(type(value) is Decimal and value.is_finite() and value > 0
            and -18 <= value.as_tuple().exponent <= 17 and value.adjusted() < 18,
            "native decimal")
    return format(value, "f")


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs), "duplicate bar field")
    return result


def series(raw, pin):
    require(digest(raw) == pin, "object checksum")
    rows = json.loads(raw.decode("utf-8"), parse_float=Decimal, parse_int=Decimal,
                      object_pairs_hook=unique)
    require(type(rows) is list and len(rows) == (END-START)//DAY, "daily count")
    bars = []
    for ts, row in zip(range(START, END, DAY), rows, strict=True):
        require(type(row) is dict and row.keys() == set("tohlcv") and midnight(row["t"]) == ts,
                "daily alignment")
        bars.append(dict(ts=ts, **{k: number(row[k]) for k in "ohlcv"}))
    return bars


def extract(venue):
    # Resolve the selection internally. No caller-supplied object lookup or
    # object-level prefix filtering can bypass the partition boundary.
    evidence, refs = preflight(venue)
    require(refs is not None, BLOCKED)
    with root_fd(ROOTS[venue]/"objects") as fd:
        panel = {s: series(read(fd, pin+".json", volume.LIMIT), pin) for s, pin in refs.items()}
    source = dict(schema=volume.SOURCE, venue=venue, timeframe="1d", volume_source="venue_native",
                  volume_unit="base_asset", synthetic=False, imputed=False, holdout_materialized=False,
                  start=START, end=END, bars=panel)
    volume.validate(source)
    return encode(source), evidence


def staged(venue):
    raw, evidence = extract(venue)
    source_pin = digest(raw)
    out = STAGE/("volume-cmf28-"+venue+"-"+source_pin[:16])
    try:
        pin = volume.project(raw, source_pin, out)
    except FileExistsError:
        # No overwrite or repair. Recompute the expected manifest from
        # authenticated inputs before reusing a prior publication.
        pin = digest(volume.prepare(raw, source_pin)[0])
        with volume.directory(out) as fd:
            volume.checked(fd, source_pin, volume.LIMIT)
    else:
        with volume.directory(out) as fd:
            require(volume.write_object(fd, raw) == source_pin, "envelope mismatch")
            os.fsync(fd)
    source = volume.load(out, pin)
    require(encode(source) == raw, "projection disagreement")
    return source, dict(**volume.POLICY, **evidence, envelope_sha256=source_pin, projection_sha256=pin)


def selection(argv):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--root", type=Path, required=True, choices=tuple(ROOTS.values()))
    args = parser.parse_args(argv)
    return next(v for v in ROOTS if ROOTS[v] == args.root)


def main():
    sys.addaudithook(volume.offline)
    venue = selection(sys.argv[1:])
    try:
        evidence, refs = preflight(venue)
        if refs is None:
            sys.stdout.buffer.write(encode(dict(**volume.POLICY, **evidence, readiness=BLOCKED)))
            return 1
        sys.stdout.buffer.write(encode(staged(venue)[1]))
    except volume.ERRORS:
        sys.exit("NOT_EXTRACTED: invalid partition metadata, object or private staging")
    return 0


if __name__ == "__main__":
    sys.exit(main())
