"""Explicit local files only. Publish one immutable Batch 21 input and its receipt."""
import argparse
import csv
import os
from pathlib import Path
import re
import stat
import sys
import tempfile

from research.campaigns import batch21_vintage_macro_signals as batch
from research.datalake import alfred_cpi_adapter, cftc_tff_adapter
from research.datalake.vintage_cftc import require
from research.factory.ledger import decode, digest, encode

CUTOFF = batch.POLICY["end_exclusive"]
RAW_LIMIT = 64 << 20
MANIFEST_FIELDS = {"schema", "cutoff_utc", "holdout_materialized", "cftc_sha256",
                   "alfred_sha256", "cftc_reports", "cpi_ledger"}


def local_path(path):
    # Never discover inputs, follow a directory alias, or traverse a data lake.
    require(".." not in path.parts and not any(
        s.upper().startswith("SEALED-HOLDOUT") or s in ("gelt-datalake", "etf-8-1d-catalog")
        for s in path.parts), "outside local staging")
    for parent in reversed(path.absolute().parents):
        require(stat.S_ISDIR(parent.lstat().st_mode), "unsafe ancestor")


def read(path, limit):
    local_path(path)
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and 0 < info.st_size <= limit, "input file")
        raw = stream.read(limit+1)
        after = os.fstat(fd)
        require(len(raw) == info.st_size and info.st_ctime_ns == after.st_ctime_ns, "changed input")
        return raw


def checked(path, pin, limit):
    require(type(pin) is str and re.fullmatch("[0-9a-f]{64}", pin), "invalid pin")
    raw = read(path, limit)
    require(digest(raw) == pin, "digest mismatch")
    return raw


def standard_reports(raw, reports):
    # The adapter filters unrelated markets. Check the entire pinned export
    # before it can silently discard Micro rows or strip contract identity.
    for row in cftc_tff_adapter.table(raw):
        require(row.get(cftc_tff_adapter.CONTRACT, "").strip() == batch.STANDARD_CODE
                and row.get(cftc_tff_adapter.NAME, "").strip() == cftc_tff_adapter.MARKET,
                "standard CME Bitcoin only")
    weekly = cftc_tff_adapter.normalize(raw, reports)
    return [dict(row, contract_code=batch.STANDARD_CODE, contract_size_btc=batch.STANDARD_SIZE)
            for row in weekly]


def prepare(args):
    manifest = decode(checked(args.manifest, args.manifest_sha256, batch.MAX_BYTES))
    require(type(manifest) is dict and manifest.keys() == MANIFEST_FIELDS
            and manifest["schema"] == "gelt.vintage.releases.v1"
            and manifest["cutoff_utc"] == CUTOFF and manifest["holdout_materialized"] is False,
            "release manifest")
    weekly = standard_reports(checked(args.cftc, manifest["cftc_sha256"], RAW_LIMIT),
                              manifest["cftc_reports"])
    monthly = alfred_cpi_adapter.normalize(checked(args.alfred, manifest["alfred_sha256"], RAW_LIMIT),
                                           manifest["cpi_ledger"])
    bundle = dict(cutoff_utc=CUTOFF, holdout_materialized=False, cftc=weekly, cpi=monthly)
    pins = dict(manifest=args.manifest_sha256, cftc=manifest["cftc_sha256"],
                alfred=manifest["alfred_sha256"])
    if args.opens is not None:
        opens = decode(checked(args.opens, args.opens_sha256, batch.MAX_BYTES))
        require(type(opens) is dict and opens.keys() == {"btc_opens", "etf_opens"}, "open bundle")
        batch.opens(opens["btc_opens"], batch.BTC)
        batch.opens(opens["etf_opens"], batch.ETF)
        bundle.update(opens)
        pins["opens"] = args.opens_sha256
    raw = encode(bundle)
    require(len(raw) <= batch.MAX_BYTES, "oversized normalized bundle")
    receipt = dict(schema="gelt.vintage.receipt.v1", cutoff_utc=CUTOFF, holdout_materialized=False,
                   status="NOT_QUALIFIED", tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                   evidence="SUPPLIED_UNVERIFIED", paid_usd=0, inputs_sha256=pins,
                   cftc_reports=len(weekly), cpi_first_prints=len(monthly),
                   includes_opens=args.opens is not None, normalized_sha256=digest(raw))
    return raw, encode(receipt)


def publish(out, normalized, receipt):
    """Stage both files on the destination filesystem and expose them in one rename."""
    local_path(out)
    require(not os.path.lexists(out), "existing destination")
    with tempfile.TemporaryDirectory(dir=out.parent) as folder:
        stage = Path(folder)
        for name, raw in (("normalized.json", normalized), ("manifest.json", receipt)):
            with (stage / name).open("xb") as stream:
                os.fchmod(stream.fileno(), 0o600)
                stream.write(raw)
                stream.flush()
                os.fsync(stream.fileno())
        require(not os.path.lexists(out), "existing destination")
        stage.rename(out)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cftc", type=Path, required=True, help="futures-only TFF CSV")
    parser.add_argument("--alfred", type=Path, required=True, help="CPIAUCNS CSV or JSON")
    parser.add_argument("--manifest", type=Path, required=True, help="independent release ledger")
    parser.add_argument("--manifest-sha256", required=True, help="trusted release ledger pin")
    parser.add_argument("--opens", type=Path, help="optional Batch 21 opens JSON")
    parser.add_argument("--opens-sha256", help="required with --opens")
    parser.add_argument("--out", type=Path, required=True, help="new private output directory")
    args = parser.parse_args(argv)
    try:
        require((args.opens is None) == (args.opens_sha256 is None), "incomplete price evidence")
        normalized, receipt = prepare(args)
        publish(args.out, normalized, receipt)
    except (OSError, ValueError, TypeError, OverflowError, RecursionError, csv.Error):
        sys.exit("NOT_INGESTED: invalid local files, release evidence or destination")
    sys.stdout.buffer.write(receipt)


if __name__ == "__main__":
    sys.addaudithook(batch.offline)
    main()
