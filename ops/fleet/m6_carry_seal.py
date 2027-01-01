#!/usr/bin/env python3
"""Seal four frozen M6 receipts or verify the seal against the original receipts."""
import argparse
from contextlib import ExitStack
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import sys

if __package__:
    from . import m6_datalake_audit as audit
else:
    sys.dont_write_bytecode = True
    source = Path(__file__).resolve().with_name("m6_datalake_audit.py")
    spec = importlib.util.spec_from_file_location("m6_datalake_audit", source)
    audit = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(audit)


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


def bound_audit(path, sources, output):
    # A healthy summary alone is identical for different valid lakes. Pin
    # both nested manifests before allowing the auditor to open any bars.
    pins = {
        "trainval-tbill-etf-2-1d": sources[BILLS]["tape_sha256"]["tbill"],
        "trainval-gics11-etf-16-1d": sources[SECTORS]["manifest_sha256"]["gics11"],
    }
    with ExitStack() as stack:
        lake = directory(stack, path)
        root = os.fstat(lake)
        audit.private(root, stat.S_IFDIR | 0o700)
        snapshots = {}
        for name, pin in pins.items():
            child = os.open(name, audit.DIRECTORY, dir_fd=lake)
            stack.callback(os.close, child)
            info = os.fstat(child)
            audit.private(info, stat.S_IFDIR | 0o700)
            files = {}
            envelope = audit.read_object(child, "manifest.json", files)
            if (envelope.keys() != {"manifest", "sha256"} or envelope["sha256"] != pin
                    or digest(canonical(envelope["manifest"])) != pin):
                raise ValueError("historical manifest mismatch")
            snapshots[name] = child, info, files["manifest.json"]

        protected = [lake] + [child for child, _, _ in snapshots.values()]
        if output is not None and any(os.path.sameopenfile(output, fd) for fd in protected):
            raise ValueError("audit directory is read only")
        results = {name: audit.inspect_dataset(lake, name, schema)
                   for name, schema in audit.DATASETS.items()}
        report = dict(tier3_locked=True, healthy=all(r and r["healthy"] for r in results.values()),
                      datasets=results)
        if canonical(report) != canonical(sources[AUDIT]):
            raise ValueError("audit mismatch")
        for name, (child, info, manifest) in snapshots.items():
            unchanged(info, audit.entry(lake, name))
            unchanged(manifest, audit.entry(child, "manifest.json"))
        unchanged(root, os.fstat(lake))
    return pins


def seal(folder, lake, output):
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
    manifests = bound_audit(lake, sources, output)
    for name, info in files.items():
        unchanged(info, snapshot(folder, name))
    unchanged(before, os.fstat(folder))

    evidence = {
        AUDIT: dict(sha256=PINS[AUDIT], kind="audit_summary", manifest_sha256=manifests,
                    datasets=sources[AUDIT]["datasets"]),
        CARRY: dict(sha256=PINS[CARRY], kind="synthetic", synthetic=True,
                    mode=sources[CARRY]["selected"]["mode"]),
    }
    for name, field in ((BILLS, "tape_sha256"), (SECTORS, "manifest_sha256")):
        batch = sources[name]
        evidence[name] = dict(sha256=PINS[name], kind="synthetic" if batch["synthetic"] else "historical",
                              synthetic=batch["synthetic"],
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
    parser.add_argument("--lake-dir", required=True, help="private offline M6 directory for the bound audit")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--out-dir", help="create " + FILENAME + " in a separate directory")
    mode.add_argument("--verify-dir", help="verify " + FILENAME + " in a separate directory")
    args = parser.parse_args(argv)
    try:
        with ExitStack() as stack:
            inputs = directory(stack, args.evidence_dir)
            output = directory(stack, args.out_dir) if args.out_dir is not None else None
            expected = seal(inputs, args.lake_dir, output)
            if args.verify_dir is not None:
                # Comparing the complete regenerated envelope also rejects
                # duplicate keys, rehashed edits and noncanonical framing.
                output = directory(stack, args.verify_dir)
                if read(output, FILENAME, snapshot(output, FILENAME)) != expected:
                    raise ValueError("seal mismatch")
            elif output is not None:
                if os.path.samestat(os.fstat(inputs), os.fstat(output)):
                    raise ValueError("output inside evidence inventory")
                fd = os.open(FILENAME, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                             0o600, dir_fd=output)
                with os.fdopen(fd, "wb") as stream:
                    stream.write(expected)
            else:
                sys.stdout.buffer.write(expected)
    except (OSError, ValueError, RecursionError, audit.Refusal):
        print("M6 carry seal failed", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
