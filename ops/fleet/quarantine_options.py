#!/usr/bin/env python3
"""Offline Linux inventory and explicit quarantine of unclocked option captures."""

import argparse
from contextlib import ExitStack, contextmanager
import ctypes
from datetime import date, datetime
import fcntl
import hashlib
import json
import os
import re
import secrets
import stat
import sys


NAME = re.compile(r"[0-9a-f]{64}\.json")
# time.RFC3339Nano formatted by the collector removes trailing fractional zeros.
STAMP = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{0,8}[1-9])?Z")
CONTRACT = re.compile(r"(?:SPY|QQQ|IBIT)([0-9]{6})[CP]([0-9]{8})")
PRICE = re.compile(r"[0-9]{1,16}(?:\.[0-9]{1,16})?")
CLOCK = "observed-at.txt"
RECEIPT = "quarantine-receipt.json"
DIR_FLAGS = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
FILE_FLAGS = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK


class Refusal(Exception):
    """Only fixed diagnostics, never file contents or paths."""


def require(condition, message):
    if not condition:
        raise Refusal(message)


def check_paths(source, clock, dest):
    """Reject aliases and excluded paths before opening any directory."""
    for path in (source, clock, dest):
        if path is None:
            continue
        parts = path.split("/")
        require(parts[0] == "" and all(p not in ("", ".", "..") for p in parts[1:])
                and not any(p.lower() in (".git", "gelt-datalake") or "holdout" in p.lower()
                            for p in parts), "unsafe path")
    require(os.path.basename(clock) == CLOCK, "expected observed-at.txt")
    roots = [source, os.path.dirname(clock)]
    if dest is not None:
        roots.append(dest)
    for i, root in enumerate(roots):
        for other in roots[:i]:
            require(os.path.commonpath((root, other)) not in (root, other), "overlapping roots")


@contextmanager
def directory(path, *, create=False):
    """Walk absolute components relative to pinned descriptors, never via resolve()."""
    fd = os.open("/", DIR_FLAGS)
    try:
        parts = path.split("/")[1:]
        for i, part in enumerate(parts):
            parent = os.fstat(fd)
            require(parent.st_uid in (0, os.geteuid()) and
                    (not parent.st_mode & 0o022 or parent.st_mode & stat.S_ISVTX),
                    "unsafe parent directory")
            if create and i == len(parts) - 1:
                try:
                    os.mkdir(part, 0o700, dir_fd=fd)
                except FileExistsError:
                    pass
            child = os.open(part, DIR_FLAGS, dir_fd=fd)
            os.close(fd)
            fd = child
        info = os.fstat(fd)
        require(info.st_uid == os.geteuid() and info.st_mode == stat.S_IFDIR | 0o700,
                "expected owned private directory")
        yield fd
    finally:
        os.close(fd)


def unchanged_root(path, fd):
    with directory(path) as current:
        require(os.path.samestat(os.fstat(fd), os.fstat(current)), "directory changed")


def identity(info):
    return (info.st_dev, info.st_ino, info.st_mode, info.st_uid, info.st_nlink,
            info.st_size, info.st_mtime_ns, info.st_ctime_ns)


def metadata(fd, name):
    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
    require(info.st_mode == stat.S_IFREG | 0o600 and info.st_uid == os.geteuid()
            and info.st_nlink == 1, "expected owned private single-link file")
    return info


def read_private(fd, name, limit):
    before = metadata(fd, name)
    require(before.st_size <= limit, "input size limit exceeded")
    with os.fdopen(os.open(name, FILE_FLAGS, dir_fd=fd), "rb") as stream:
        require(identity(os.fstat(stream.fileno())) == identity(before), "input replaced")
        raw = stream.read(limit + 1)
        require(len(raw) == before.st_size and identity(os.fstat(stream.fileno())) == identity(before)
                and identity(metadata(fd, name)) == identity(before), "input changed")
    return raw, before


def observations(raw):
    """Match observationTimes in cmd/gelt-shadow-fleet/options_replay.go."""
    rows = raw.decode("ascii").removesuffix("\n").split("\n")
    require(len(rows) <= 256, "too many observation rows")
    times = {}
    seen = set()
    for row in rows:
        name, _, stamp = row.partition("=")
        require(NAME.fullmatch(name) and STAMP.fullmatch(stamp), "malformed observation")
        # Validate the calendar and time, keeping all nine digits for uniqueness.
        require(datetime.fromisoformat(stamp[:19]).isoformat() == stamp[:19],
                "noncanonical observation")
        require(stamp != "0001-01-01T00:00:00Z" and name not in times and stamp not in seen,
                "zero or duplicate observation")
        seen.add(stamp)
        times[name] = stamp
    return times


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate key")
        result[key] = value
    return result


def reject_constant(_):
    raise ValueError("non-JSON number")


def instant(stamp):
    """Compare canonical UTC stamps without losing nanoseconds to datetime."""
    if not STAMP.fullmatch(stamp) or datetime.fromisoformat(stamp[:19]).isoformat() != stamp[:19]:
        raise ValueError("invalid UTC timestamp")
    return stamp[:19], stamp[20:-1].ljust(9, "0")


def valid_record(record, observed):
    # Match the collector fields and auditChain structure. Stale quotes
    # may be evidence. An unclocked record has no inferred capture instant.
    if (not isinstance(record, dict) or list(record) != ["utc_date", "feed", "quotes"]
            or record["feed"] != "indicative"):
        return False
    day = date.fromisoformat(record["utc_date"])
    quotes = record["quotes"]
    if (day.isoformat() != record["utc_date"] or observed and observed[:10] != record["utc_date"]
            or not isinstance(quotes, list) or not 2 <= len(quotes) <= 15064):
        return False
    cutoff = instant(observed) if observed else None
    previous = ""
    for quote in quotes:
        if not isinstance(quote, dict) or list(quote) != ["symbol", "bid", "ask", "timestamp"]:
            return False
        symbol = quote["symbol"]
        match = CONTRACT.fullmatch(symbol)
        if not match or symbol <= previous or match[2] == "00000000":
            return False
        expiry = date.fromisoformat("20" + match[1])
        if (not 1 <= (expiry - day).days <= 45 or not PRICE.fullmatch(quote["bid"])
                or not PRICE.fullmatch(quote["ask"])):
            return False
        stamp = quote["timestamp"]
        at = instant(stamp)
        if stamp[:10] > record["utc_date"] or cutoff and at > cutoff:
            return False
        previous = symbol
    return True


def valid_capture(raw, name, observed):
    if hashlib.sha256(raw).hexdigest() + ".json" != name:
        return False
    try:
        record = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                            parse_constant=reject_constant)
        return (valid_record(record, observed)
                and json.dumps(record, separators=(",", ":")).encode("ascii") == raw)
    except (ValueError, TypeError, RecursionError, OverflowError):
        return False


def inventory(source, times):
    report = {"matched": [], "missing_sidecar": [], "invalid_json": []}
    files = {}
    remaining = 128 << 20
    with os.scandir(source) as entries:
        for entry in entries:
            name = entry.name
            require(len(files) < 256 and name.endswith(".json"), "unexpected inventory")
            if not NAME.fullmatch(name):
                files[name] = metadata(source, name)
                report["invalid_json"].append(name)
                continue
            raw, files[name] = read_private(source, name, min(remaining, 8 << 20))
            remaining -= len(raw)
            if not valid_capture(raw, name, times.get(name)):
                report["invalid_json"].append(name)
            elif name in times:
                report["matched"].append(name)
            else:
                report["missing_sidecar"].append(name)
    require(times.keys() <= files.keys(), "orphan observation")
    for names in report.values():
        names.sort()
    return report, files


def rename_exclusive(src, name, dst, target):
    # os.rename can silently replace files. Use Linux RENAME_NOREPLACE for
    # every move, including receipt publication and any rollback.
    rename = getattr(ctypes.CDLL(None, use_errno=True), "renameat2", None)
    require(rename is not None, "atomic no-replace unavailable")
    rename.argtypes = (ctypes.c_int, ctypes.c_char_p, ctypes.c_int, ctypes.c_char_p, ctypes.c_uint)
    if rename(src, os.fsencode(name), dst, os.fsencode(target), 1):
        code = ctypes.get_errno()
        raise OSError(code, os.strerror(code))


def absent(fd, name):
    try:
        os.stat(name, dir_fd=fd, follow_symlinks=False)
    except FileNotFoundError:
        return
    raise Refusal("destination collision")


def write_receipt(dst, tmp, data):
    out = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=dst)
    try:
        with os.fdopen(out, "wb") as stream:
            os.fchmod(out, 0o600)
            stream.write(data)
            stream.flush()
            os.fsync(out)
    except BaseException:
        os.unlink(tmp, dir_fd=dst)
        raise


def apply_plan(source, dest, report, files, check_roots):
    require(os.fstat(source).st_dev == os.fstat(dest).st_dev, "cross-device quarantine")
    planned = report["missing_sidecar"]
    for name in [RECEIPT, *planned]:
        absent(dest, name)
    receipt = {"reason": "missing_observed_at_sidecar", "moved": planned,
               "kept": report["matched"], "sha256": {n: n[:-5] for n in sorted(files)}}
    data = (json.dumps(receipt, sort_keys=True) + "\n").encode("ascii")
    tmp = ".quarantine-" + secrets.token_hex(16)
    write_receipt(dest, tmp, data)
    moved = []
    try:
        staged = metadata(dest, tmp)
        for name in planned:
            check_roots()
            require(identity(metadata(source, name)) == identity(files[name]), "snapshot changed")
            rename_exclusive(source, name, dest, name)
            moved.append(name)
        check_roots()
        require(set(os.listdir(source)) == set(report["matched"]), "inventory changed")
        for name in report["matched"]:
            require(identity(metadata(source, name)) == identity(files[name]), "kept file changed")
        for name in moved:
            raw, info = read_private(dest, name, 8 << 20)
            require(os.path.samestat(info, files[name]) and hashlib.sha256(raw).hexdigest() + ".json" == name,
                    "moved file changed")
        os.fsync(source)
        os.fsync(dest)
        check_roots()
        require(identity(metadata(dest, tmp)) == identity(staged), "receipt changed")
        rename_exclusive(dest, tmp, dest, RECEIPT)
    except BaseException:
        # No replacement on rollback either. A conflicting writer requires
        # operator reconciliation rather than destroying either version.
        failed = False
        for name in reversed(moved):
            try:
                require(os.path.samestat(metadata(dest, name), files[name]), "file replaced")
                rename_exclusive(dest, name, source, name)
            except (OSError, Refusal):
                failed = True
        os.unlink(tmp, dir_fd=dest)
        require(not failed, "rollback incomplete, reconcile both directories")
        raise
    os.fsync(dest)
    return receipt


def quarantine(source_path, clock_path, dest_path=None):
    check_paths(source_path, clock_path, dest_path)
    audit_path = os.path.dirname(clock_path)
    with ExitStack() as stack:
        # Same nonblocking directory locks and order as collectObservedOptions.
        roots = {}

        def lock(path, create=False):
            fd = stack.enter_context(directory(path, create=create))
            fcntl.flock(fd, (fcntl.LOCK_EX if dest_path else fcntl.LOCK_SH) | fcntl.LOCK_NB)
            roots[path] = fd
            return fd

        source = lock(source_path)
        audit = lock(audit_path)
        raw, clock = read_private(audit, CLOCK, 32 << 10)
        report, files = inventory(source, observations(raw))

        def check_roots():
            for path, fd in roots.items():
                unchanged_root(path, fd)
            require(identity(metadata(audit, CLOCK)) == identity(clock), "sidecar changed")

        check_roots()
        if dest_path is None:
            return report
        require(not report["invalid_json"], "invalid snapshot inventory")
        dest = lock(dest_path, create=True)
        return apply_plan(source, dest, report, files, check_roots)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--dir", required=True, help="absolute options-snapshots directory")
    parser.add_argument("--observed-at-file", required=True, help="absolute path to observed-at.txt")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--dry-run", action="store_true")
    mode.add_argument("--apply", action="store_true")
    parser.add_argument("--dest", help="separate absolute quarantine directory, apply only")
    argv = sys.argv[1:] if argv is None else argv
    flags = [arg.partition("=")[0] for arg in argv if arg.startswith("--")]
    if len(flags) != len(set(flags)):
        parser.error("duplicate argument")
    args = parser.parse_args(argv)
    if args.apply != (args.dest is not None):
        parser.error("--apply and --dest must be supplied together")
    try:
        report = quarantine(args.dir, args.observed_at_file, args.dest)
    except (OSError, ValueError, Refusal) as err:
        message = str(err) if isinstance(err, Refusal) else "invalid or unavailable private input/output"
        print(json.dumps({"error": message}), file=sys.stderr)
        return 2
    print(json.dumps(report, sort_keys=True))
    return int(bool(report.get("invalid_json")))


if __name__ == "__main__":
    sys.exit(main())
