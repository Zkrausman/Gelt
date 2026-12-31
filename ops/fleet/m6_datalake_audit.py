#!/usr/bin/env python3
"""Read-only pre-cutoff audit of the two M6 ETF datasets."""
from contextlib import ExitStack
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import sys


if __package__:
    from research.datalake import gics_etf_universe as gate
else:
    # Support direct, isolated execution without searching the lake for imports.
    sys.dont_write_bytecode = True
    source = Path(__file__).resolve().parents[2] / "research/datalake/gics_etf_universe.py"
    spec = importlib.util.spec_from_file_location("gics_etf_universe", source)
    gate = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(gate)


DATASETS = {
    "trainval-tbill-etf-2-1d": "gelt.tbill-etf-train-val.v1",
    "trainval-gics11-etf-16-1d": "gelt.gics11-etf-train-val.v1",
}
DIRECTORY = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
LIMIT = 1 << 20


class Refusal(Exception):
    """Only fixed codes may cross the CLI boundary."""


def require(condition, code):
    if not condition:
        raise Refusal(code)


def unsealed(path):
    require("sealed-holdout-" not in str(path).casefold(), "HOLDOUT_PATH_REFUSED")


def entry(parent, name):
    info = os.stat(name, dir_fd=parent, follow_symlinks=False)
    if stat.S_ISLNK(info.st_mode):
        unsealed(os.readlink(name, dir_fd=parent))
        raise Refusal("SYMLINK_REFUSED")
    return info


def private(info, mode):
    require(info.st_uid == os.geteuid() and info.st_mode == mode, "PERMISSIONS_REFUSED")


def unchanged(before, after):
    require(os.path.samestat(before, after) and before.st_ctime_ns == after.st_ctime_ns,
            "INPUT_CHANGED")


def lake_directory(stack, path):
    unsealed(path)
    require(path, "INVALID_ARGUMENTS")
    absolute = Path(path).absolute()
    unsealed(absolute)
    require(absolute.anchor == "/" and ".." not in absolute.parts, "PATH_REFUSED")
    parent = None
    for part in absolute.parts:
        entry(parent, part)
        parent = os.open(part, DIRECTORY, dir_fd=parent)
        stack.callback(os.close, parent)
    return parent


def read_object(directory, name, snapshots, pin=None):
    before = entry(directory, name)
    private(before, stat.S_IFREG | 0o600)
    require(before.st_nlink == 1 and 0 < before.st_size <= LIMIT, "FILE_REFUSED")
    fd = os.open(name, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW, dir_fd=directory)
    with os.fdopen(fd, "rb") as stream:
        unchanged(before, os.fstat(fd))
        raw = stream.read(before.st_size + 1)
        require(len(raw) == before.st_size, "INPUT_CHANGED")
        unchanged(before, os.fstat(fd))
    snapshots[name] = before
    if pin is not None:
        require(hashlib.sha256(raw).hexdigest() == pin, "BAR_DIGEST_MISMATCH")
    value = json.loads(raw.decode("utf-8"), object_pairs_hook=gate._unique,
                       parse_constant=gate._reject_number, parse_float=gate._reject_number)
    require(type(value) is dict, "INVALID_JSON_OBJECT")
    if pin is not None:
        require(raw == gate._canonical(value), "NONCANONICAL_BARS")
    return value


def validate(directory, schema, checks):
    snapshots = {}
    envelope = read_object(directory, "manifest.json", snapshots)
    require(envelope.keys() == {"manifest", "sha256"} and type(envelope["manifest"]) is dict,
            "INVALID_MANIFEST")
    manifest = envelope["manifest"]
    require(hashlib.sha256(gate._canonical(manifest)).hexdigest() == envelope["sha256"],
            "MANIFEST_DIGEST_MISMATCH")
    checks.append("manifest_digest")
    require(manifest.get("schema") == schema, "WRONG_UNIVERSE")
    require(manifest.get("holdout_materialized") is False and manifest.get("end") == gate.CUTOFF,
            "CUTOFF_REFUSED")
    try:
        gate._header(manifest)
    except ValueError:
        raise Refusal("INVALID_MANIFEST") from None
    checks.append("pre_cutoff_manifest")

    pins = manifest["trainval"]
    expected = {"manifest.json"} | {pin + ".json" for pin in pins.values()}
    require(set(os.listdir(directory)) == expected, "INVENTORY_MISMATCH")
    for symbol in manifest["symbols"]:
        pin = pins[symbol]
        payload = read_object(directory, pin + ".json", snapshots, pin)
        origin = payload.get("provenance")
        require(type(origin) is dict and origin.get("feed") == manifest["provenance"]["feed"],
                "FEED_REFUSED")
        # FLEET-912 checks every timestamp against the strictly pre-cutoff
        # manifest sessions, as well as symbol, full provenance and OHLC.
        try:
            gate._series(payload, symbol, manifest)
        except ValueError:
            raise Refusal("INVALID_SERIES") from None
    for name, before in snapshots.items():
        unchanged(before, entry(directory, name))
    checks.extend(["private_files", "bar_digests", "single_feed", "aligned_1288_pre_cutoff"])


def inspect_dataset(lake, name, schema):
    checks = []
    try:
        try:
            before = entry(lake, name)
        except FileNotFoundError:
            return None
        private(before, stat.S_IFDIR | 0o700)
        directory = os.open(name, DIRECTORY, dir_fd=lake)
        try:
            unchanged(before, os.fstat(directory))
            checks.append("private_directory")
            validate(directory, schema, checks)
            unchanged(before, entry(lake, name))
        finally:
            os.close(directory)
    except Refusal as error:
        return dict(healthy=False, checks=checks, error=str(error))
    except (ValueError, RecursionError):
        return dict(healthy=False, checks=checks, error="INVALID_JSON")
    except OSError:
        return dict(healthy=False, checks=checks, error="UNREADABLE_DATASET")
    return dict(healthy=True, checks=checks)


def audit(path):
    report = dict(tier3_locked=True, healthy=False, datasets={})
    results = report["datasets"]
    try:
        with ExitStack() as stack:
            lake = lake_directory(stack, path)
            before = os.fstat(lake)
            private(before, stat.S_IFDIR | 0o700)
            for name, schema in DATASETS.items():
                result = inspect_dataset(lake, name, schema)
                if result is not None:
                    results[name] = result
            unchanged(before, os.fstat(lake))
            require(results, "NO_M6_DATASET")
            report["healthy"] = all(result["healthy"] for result in results.values())
    except Refusal as error:
        report.update(healthy=False, error=str(error))
    except (OSError, ValueError):
        report.update(healthy=False, error="UNREADABLE_LAKE")
    return report


def main(argv=None):
    args = sys.argv[1:] if argv is None else argv
    report = audit(args[1] if len(args) == 2 and args[0] == "--lake-dir" else "")
    print(json.dumps(report, sort_keys=True, separators=(",", ":")))
    return 0 if report["healthy"] else 1


if __name__ == "__main__":
    sys.exit(main())
