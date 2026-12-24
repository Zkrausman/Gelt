"""Publish an explicitly pinned, normalized daily OHLCV envelope from stdin."""
import argparse
from contextlib import contextmanager
from fractions import Fraction as F
import os
from pathlib import Path
import re
import stat
import sys

from research.factory.ledger import decode, digest, encode
from research.intake.v5_1 import PRICE, UNIVERSE

DAY = 86400
END = 1757548800  # 2025-09-11 00:00 UTC, exclusive
LIMIT = 16 << 20
SHA = re.compile("[0-9a-f]{64}")
SOURCE = "gelt.crypto.native-volume.v1"
MANIFEST = "gelt.crypto.volume-projection.v1"
POLICY = dict(status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", tier3_locked=True,
              holdout_materialized=False)
FIELDS = {"schema", "venue", "timeframe", "volume_source", "volume_unit", "synthetic",
          "imputed", "holdout_materialized", "start", "end"}
ERRORS = (OSError, ValueError, TypeError, KeyError, RecursionError, OverflowError)


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def offline(event, args):
    if event.startswith("socket."):
        raise PermissionError("network disabled")


def header(meta):
    require(type(meta) is dict and meta.keys() == FIELDS and meta["schema"] == SOURCE
            and meta["venue"] in ("coinbase", "alpaca") and meta["timeframe"] == "1d"
            and meta["holdout_materialized"] is False, "source header")
    require(meta["volume_source"] == "venue_native" and meta["volume_unit"] == "base_asset"
            and meta["synthetic"] is False and meta["imputed"] is False, "volume provenance")
    start, end = meta["start"], meta["end"]
    require(type(start) is type(end) is int and 0 < start < end <= END
            and start % DAY == end % DAY == 0, "UTC interval")
    return range(start, end, DAY)


def numbers(row, ts):
    """Parse the wire values exactly. The window validator diagnoses zero totals."""
    require(type(row) is dict and type(row.get("ts")) is int and row["ts"] == ts
            and type(ts) is int and 0 < ts < END and ts % DAY == 0, "missing or misaligned bar")
    require("v" in row, "absent volume")
    require(row.keys() == {"ts", "o", "h", "l", "c", "v"}, "unexpected bar fields")
    require(all(type(row[k]) is str and PRICE.fullmatch(row[k]) for k in "ohlcv"),
            "invalid price or volume")
    o, h, low, c, volume = (F(row[k]) for k in "ohlcv")
    require(0 < low <= min(o, c) <= max(o, c) <= h, "OHLC bounds")
    return o, h, low, c, volume


def validate(source):
    require(type(source) is dict and source.keys() == FIELDS | {"bars"}, "source fields")
    dates = header({k: source[k] for k in FIELDS})
    panel = source["bars"]
    require(type(panel) is dict and panel and panel.keys() <= set(UNIVERSE), "universe")
    for rows in panel.values():
        require(type(rows) is list and len(rows) == len(dates), "missing or extra bar")
        for row, ts in zip(rows, dates, strict=True):
            require(numbers(row, ts)[-1] > 0, "explicit zero volume")
    return dates


def prepare(raw, source_pin):
    require(type(raw) is bytes and 0 < len(raw) <= LIMIT and digest(raw) == source_pin,
            "source pin or size")
    source = decode(raw)
    dates = validate(source)
    require(raw == encode(source), "noncanonical source")
    panel = source.pop("bars")
    objects = {s: encode(dict(symbol=s, bars=rows)) for s, rows in panel.items()}
    manifest = dict(**POLICY, schema=MANIFEST, evidence="SUPPLIED_UNVERIFIED",
                    source=source, source_sha256=source_pin, days=len(dates),
                    objects={s: digest(data) for s, data in objects.items()})
    return encode(manifest), objects


@contextmanager
def directory(path):
    """Walk a local staging path by descriptor. Never enumerate a parent."""
    require(path.anchor == "/" and ".." not in path.parts and all(
        part.lower() not in ("gelt-datalake", ".gelt-brk150-paper", "proc", "sys", "dev")
        and not part.lower().startswith(("trainval-", "sealed-holdout"))
        and not part.lower().endswith("-catalog") for part in path.parts), "outside local staging")
    flags = os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY
    fd = os.open("/", flags)
    try:
        for part in path.parts[1:]:
            child = os.open(part, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        info = os.fstat(fd)
        require(info.st_uid == os.geteuid() and stat.S_IMODE(info.st_mode) == 0o700,
                "private staging directory required")
        yield fd
    finally:
        os.close(fd)


def write_object(fd, data):
    pin = digest(data)
    out = os.open(pin+".json", os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW,
                  0o600, dir_fd=fd)
    with os.fdopen(out, "wb") as stream:
        os.fchmod(out, 0o600)
        stream.write(data)
        stream.flush()
        os.fsync(out)
    return pin


def project(raw, source_pin, out):
    manifest, objects = prepare(raw, source_pin)
    require(re.fullmatch(r"volume-[a-z0-9-]{1,64}", out.name), "new volume-* directory required")
    require(not any(part.startswith("volume-") for part in out.parent.parts),
            "cannot nest a projection in an existing volume destination")
    with directory(out.parent) as parent:
        os.mkdir(out.name, 0o700, dir_fd=parent)
        fd = os.open(out.name, os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY, dir_fd=parent)
        try:
            for data in objects.values():
                write_object(fd, data)
            # The manifest is the commit record. Never reuse a partial destination.
            pin = write_object(fd, manifest)
            os.fsync(fd)
        finally:
            os.close(fd)
        os.fsync(parent)
    return pin


def checked(fd, pin, limit):
    require(type(pin) is str and SHA.fullmatch(pin), "invalid object pin")
    name = pin+".json"
    before = os.stat(name, dir_fd=fd, follow_symlinks=False)
    require(before.st_mode == (stat.S_IFREG | 0o600) and before.st_uid == os.geteuid()
            and before.st_nlink == 1 and 0 < before.st_size <= limit, "unsafe object")
    handle = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    with os.fdopen(handle, "rb") as stream:
        opened = os.fstat(handle)
        require(os.path.samestat(before, opened) and before.st_ctime_ns == opened.st_ctime_ns,
                "object replacement")
        raw = stream.read(limit+1)
        after = os.stat(name, dir_fd=fd, follow_symlinks=False)
        require(os.path.samestat(before, after) and before.st_ctime_ns == after.st_ctime_ns
                and len(raw) == before.st_size and digest(raw) == pin, "object digest")
    return decode(raw)


def load(path, pin):
    """Resolve only authenticated content addresses, then revalidate the full envelope."""
    require(type(pin) is str and SHA.fullmatch(pin), "invalid manifest pin")
    with directory(path) as fd:
        manifest = checked(fd, pin, 64 << 10)
        require(type(manifest) is dict and manifest.keys() == POLICY.keys() | {
            "schema", "source", "source_sha256", "evidence", "days", "objects"}
            and manifest["schema"] == MANIFEST and manifest["evidence"] == "SUPPLIED_UNVERIFIED"
            and all(manifest[k] == v and type(manifest[k]) is type(v) for k, v in POLICY.items()),
            "projection contract")
        dates = header(manifest["source"])
        refs = manifest["objects"]
        require(type(refs) is dict and refs and refs.keys() <= set(UNIVERSE)
                and type(manifest["days"]) is int and manifest["days"] == len(dates)
                and all(type(v) is str and SHA.fullmatch(v)
                        for v in [manifest["source_sha256"], *refs.values()]), "projection pins")
        panel = {}
        for symbol, ref in refs.items():
            obj = checked(fd, ref, LIMIT)
            require(type(obj) is dict and obj.keys() == {"symbol", "bars"}
                    and obj["symbol"] == symbol, "object symbol")
            panel[symbol] = obj["bars"]
    source = dict(manifest["source"], bars=panel)
    validate(source)
    raw = encode(source)
    require(len(raw) <= LIMIT and digest(raw) == manifest["source_sha256"], "source mismatch")
    return source


def main():
    sys.addaudithook(offline)
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--source-sha256", required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    try:
        pin = project(sys.stdin.buffer.read(LIMIT+1), args.source_sha256, args.out)
        load(args.out, pin)
    except ERRORS:
        sys.exit("NOT_PROJECTED: invalid native input, pin or private destination")
    sys.stdout.buffer.write(encode(dict(**POLICY, manifest_sha256=pin, evidence="SUPPLIED_UNVERIFIED")))


if __name__ == "__main__":
    main()
