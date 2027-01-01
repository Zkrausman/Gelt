#!/usr/bin/env python3
"""Seal four frozen M6 receipts or verify the seal against the original receipts."""
import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import stat
import sys


FILENAME = "m6-equities-tbill-carry.seal.json"
AUDIT = "m6-datalake-audit.json"
BILLS = "batch51-tbill-carry.json"
SECTORS = "batch52-gics11-rotation.json"
CARRY = "fleet-915.json"

# Exact producer bytes including LF. A self-reported digest cannot authorize a
# different schema, strategy, universe, time window or synthetic comparison.
PINS = {
    AUDIT: "5a9e7e45db3e352ea0df2b6b2d21e10b9fcbe12502aadffabe60a7947d4cd321",
    BILLS: "ff6f67ef6f57edcef513e428293778355a4727a30abc05891899eaa369fc5fb2",
    SECTORS: "b1c5083cc95e799fe8743e5977883f424e96f2d657bf10fd9dc4804c240d2a8d",
    CARRY: "d634d84b35b0a867db9cea9a29b5fdf725ecf07e3b5de7d812e0bf8e5792b8ee",
}


def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def directory(stack, path):
    absolute = Path(path).absolute()
    if not path or absolute.anchor != "/" or ".." in absolute.parts or "holdout" in str(absolute).lower():
        raise ValueError("invalid directory")
    parent = None
    for part in absolute.parts:
        parent = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
        stack.callback(os.close, parent)
    return parent


def snapshot(folder, name):
    info = os.stat(name, dir_fd=folder, follow_symlinks=False)
    if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or not 0 < info.st_size <= 65536:
        raise ValueError("invalid file")
    return info


def unchanged(before, after):
    if (not os.path.samestat(before, after) or before.st_ctime_ns != after.st_ctime_ns
            or before.st_size != after.st_size):
        raise ValueError("file changed")


def read(folder, name, info):
    fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=folder)
    with os.fdopen(fd, "rb") as stream:
        unchanged(info, os.fstat(fd))
        raw = stream.read(info.st_size + 1)
        unchanged(info, os.fstat(fd))
        if len(raw) != info.st_size:
            raise ValueError("file changed")
        return raw


def seal(folder):
    before = os.fstat(folder)
    if set(os.listdir(folder)) != PINS.keys():
        raise ValueError("unexpected inventory")
    files = {name: snapshot(folder, name) for name in PINS}
    sources = {}
    for name, pin in PINS.items():
        raw = read(folder, name, files[name])
        if digest(raw) != pin:
            raise ValueError("receipt mismatch")
        sources[name] = json.loads(raw)
    for name, info in files.items():
        unchanged(info, snapshot(folder, name))
    unchanged(before, os.fstat(folder))

    # The audit reports checks, not manifest identities. Keep this separate
    # from the exact input digests authenticated by the two historical pins.
    evidence = {
        AUDIT: dict(sha256=PINS[AUDIT], kind="audit_summary", manifest_binding=False,
                    datasets=sources[AUDIT]["datasets"]),
        CARRY: dict(sha256=PINS[CARRY], kind="synthetic", synthetic=True,
                    mode=sources[CARRY]["selected"]["mode"]),
    }
    for name, field in ((BILLS, "tape_sha256"), (SECTORS, "manifest_sha256")):
        batch = sources[name]
        evidence[name] = dict(sha256=PINS[name], kind="historical", synthetic=batch["synthetic"],
                              schema=batch["schema"], rows=len(batch["rows"]),
                              **{field: batch[field]})

    # FLEET-913 fixes the exclusive boundary via the pinned T-Bill manifest.
    # FLEET-914 also emits it directly. Neither batch includes single stocks.
    receipt = dict(schema="gelt.m6-equities-tbill-carry.seal.v1", sources=evidence,
                   end_exclusive=sources[SECTORS]["end_exclusive"], holdout_materialized=False,
                   unproven_single_stock_backtests=0, tier3_locked=True, activation=False,
                   route="ROUTE_SHADOW_ONLY", status="NOT_QUALIFIED", options_live_unlock_usd="2500.00")
    return canonical(dict(receipt=receipt, sha256=digest(canonical(receipt)))) + b"\n"


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--evidence-dir", required=True, help="directory containing only the four receipts")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--out-dir", help="create " + FILENAME + " in a separate directory")
    mode.add_argument("--verify-dir", help="verify " + FILENAME + " in a separate directory")
    args = parser.parse_args(argv)
    try:
        with ExitStack() as stack:
            inputs = directory(stack, args.evidence_dir)
            expected = seal(inputs)
            if args.verify_dir is not None:
                # Comparing the complete regenerated envelope also rejects
                # duplicate keys, rehashed edits and noncanonical framing.
                output = directory(stack, args.verify_dir)
                if read(output, FILENAME, snapshot(output, FILENAME)) != expected:
                    raise ValueError("seal mismatch")
            elif args.out_dir is not None:
                output = directory(stack, args.out_dir)
                if os.path.samestat(os.fstat(inputs), os.fstat(output)):
                    raise ValueError("output inside evidence inventory")
                fd = os.open(FILENAME, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                             0o600, dir_fd=output)
                with os.fdopen(fd, "wb") as stream:
                    stream.write(expected)
            else:
                sys.stdout.buffer.write(expected)
    except (OSError, ValueError):
        print("M6 carry seal failed", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
