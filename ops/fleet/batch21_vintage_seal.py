#!/usr/bin/env python3
"""Bind Batch 21 release clocks and FLEET-923 coordinates to a pinned offline packet."""
import argparse
from contextlib import ExitStack
import csv
from datetime import datetime, time, timedelta, timezone
import os
from pathlib import Path
import re
import stat
import sys

if not __package__:
    sys.dont_write_bytecode = True
    sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from research.datalake import alfred_cpi_adapter as alfred
from research.datalake import cftc_tff_adapter as tff
from research.datalake import dol_claims_vintage as dol
from research.datalake import sloos_vintage as sloos
from research.datalake import vintage_ingest as ingest
from research.datalake.vintage_cftc import calendar_date, require, utc
from research.datalake.vintage_eval_cli import check_path
from research.factory.ledger import decode, digest, encode


FILENAME = "batch21-vintage.seal.json"
FILES = {"cftc.csv", "alfred.csv", "cftc.csv.json", "alfred.csv.json", "releases.json",
         "normalized.json", "manifest.json", "sloos.json", "sloos-receipt.json",
         "dol.json", "dol-receipt.json"}
POLICY = dict(cutoff_utc=ingest.CUTOFF, tier3_locked=True, holdout_materialized=False)
LOCKS = dict(**POLICY, status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY")
PIN = re.compile("[0-9a-f]{64}")
FIELD = re.compile(rb'(?:"(?:[^"]|"")*"|[^",\r\n]*)(,|$)')


def directory(stack, name):
    path = Path(name).absolute()
    check_path(path)
    require(name and path.anchor == "/" and ".." not in path.parts and
            "holdout" not in str(path).casefold() and "gelt-datalake" not in path.parts, "staging")
    fd = None
    for part in path.parts:
        fd = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
        stack.callback(os.close, fd)
    return fd


def unchanged(before, after):
    require(os.path.samestat(before, after) and before.st_ctime_ns == after.st_ctime_ns
            and before.st_size == after.st_size, "changed input")


def read(folder, name, limit, pin=None, snapshots=None):
    if pin is not None:
        require(type(pin) is str and PIN.fullmatch(pin), "invalid digest")
    info = os.stat(name, dir_fd=folder, follow_symlinks=False)
    require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and 0 < info.st_size <= limit, "file")
    fd = os.open(name, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW, dir_fd=folder)
    with os.fdopen(fd, "rb") as stream:
        unchanged(info, os.fstat(fd))
        raw = stream.read(info.st_size + 1)
        unchanged(info, os.fstat(fd))
        require(len(raw) == info.st_size, "short read")
    require(pin is None or digest(raw) == pin, "digest mismatch")
    if snapshots is not None:
        snapshots[name] = info
    return raw


def csv_proof(raw, proof, required, optional):
    # TFF and ALFRED accept printable single-line values only. Scan original
    # bytes, counting opening quotes, escaped quotes and CRLF terminators.
    records = []
    start = 0
    for number, line in enumerate(raw.split(b"\n"), 1):
        end = start + len(line)
        if end == len(raw) and not line:
            break
        if end < len(raw):
            end += 1
            line = line.removesuffix(b"\r")
        require(line and b"\r" not in line, "invalid CSV line")
        fields = []
        pos = 0
        while True:
            match = FIELD.match(line, pos)
            require(match is not None, "invalid CSV quotes")
            fields.append(dict(line=number, column=pos+1))
            if not match[1]:
                break
            pos = match.end()
        if not records:
            header = next(csv.reader([line.decode("utf-8-sig")], strict=True))
            require(required <= set(header) <= required | optional and len(set(header)) == len(header),
                    "source columns")
        require(len(fields) == len(header), "record width")
        records.append(dict(byte_start=start, byte_end=end, fields=fields))
        start = end
    expected = dict(schema="gelt.vintage.csv.v1", tier3_locked=True, accepted=True,
                    source_bytes=len(raw), source_sha256=digest(raw), records=records)
    require(len(records) >= 2 and encode(decode(proof)) == encode(expected), "CSV provenance")


def vintage(files, pins):
    csv_proof(files["cftc.csv"], files["cftc.csv.json"], {tff.NAME, tff.CONTRACT, tff.DATE, *tff.COUNTS.values()},
              {tff.SHORT_DATE, "FutOnly_or_Combined"})
    csv_proof(files["alfred.csv"], files["alfred.csv.json"], alfred.FIELDS, {"series_id", "realtime_end"})
    ledger = decode(files["releases.json"])
    require(type(ledger) is dict and ledger.keys() == ingest.MANIFEST_FIELDS and ledger["schema"] == "gelt.vintage.releases.v1"
            and ledger["cutoff_utc"] == ingest.CUTOFF and ledger["holdout_materialized"] is False
            and ledger["cftc_sha256"] == pins["cftc.csv"] and ledger["alfred_sha256"] == pins["alfred.csv"],
            "release ledger")
    weekly = ingest.standard_reports(files["cftc.csv"], ledger["cftc_reports"])
    monthly = alfred.normalize(files["alfred.csv"], ledger["cpi_ledger"])
    bundle = dict(cutoff_utc=ingest.CUTOFF, holdout_materialized=False, cftc=weekly, cpi=monthly)
    inputs = dict(cftc=pins["cftc.csv"], alfred=pins["alfred.csv"], manifest=pins["releases.json"])
    receipt = dict(schema="gelt.vintage.receipt.v1", **LOCKS, evidence="SUPPLIED_UNVERIFIED",
                   paid_usd=0, inputs_sha256=inputs, cftc_reports=len(weekly),
                   cpi_first_prints=len(monthly), includes_opens=False, normalized_sha256=digest(encode(bundle)))
    require(files["normalized.json"] == encode(bundle) and files["manifest.json"] == encode(receipt),
            "vintage ingest mismatch")
    return weekly, monthly


def publications(files, pins):
    weekly, monthly = vintage(files, pins)
    survey = decode(files["sloos.json"])
    claims = decode(files["dol.json"])
    require(files["sloos-receipt.json"] == encode(sloos.evaluate(survey)), "survey mismatch")
    require(files["dol-receipt.json"] == encode(dol.evaluate(claims)), "claims mismatch")
    # CPI realtime_start has no intraday clock. Its first safe instant is
    # the following UTC midnight, never a fabricated release-day time.
    return {
        "cftc": [utc(row["published_utc"]) for row in weekly],
        "alfred": [datetime.combine(calendar_date(row["realtime_start"]) + timedelta(days=1),
                                    time.min, timezone.utc) for row in monthly],
        "sloos": [utc(row["known_at_utc"]) for row in survey["releases"]],
        "dol": [utc(row["published_utc"]) for row in claims["releases"]],
    }


def validate_clocks(clocks, releases):
    require(type(clocks) is dict and clocks.keys() == releases.keys(), "missing series")
    for series, stamps in releases.items():
        rows = clocks[series]
        require(type(rows) is list and len(rows) == len(stamps) > 0, "incomplete clocks")
        for row, published in zip(rows, stamps, strict=True):
            require(type(row) is dict and row.keys() == {"known_at", "effective_from"}
                    and published == utc(row["known_at"]) <= utc(row["effective_from"]), "lookahead")


def seal(folder, index_pin):
    require(type(index_pin) is str and PIN.fullmatch(index_pin), "index pin")
    before = os.fstat(folder)
    snapshots = {}
    require(set(os.listdir(folder)) == FILES | {"index.json"}, "unexpected inventory")
    index = decode(read(folder, "index.json", 8 << 20, index_pin, snapshots))
    require(type(index) is dict and index.keys() == {"schema", *POLICY, "inputs_sha256", "clocks", "evidence"}
            and index["schema"] == "gelt.batch21.vintage.index.v1"
            and index["tier3_locked"] is True and index["holdout_materialized"] is False
            and index["cutoff_utc"] == ingest.CUTOFF
            and index["evidence"] in ("SYNTHETIC", "SUPPLIED_UNVERIFIED"), "index")
    pins = index["inputs_sha256"]
    require(type(pins) is dict and pins.keys() == FILES and
            all(type(pin) is str and PIN.fullmatch(pin) for pin in pins.values()), "pins")
    files = {}
    for name, pin in pins.items():
        limit = ingest.RAW_LIMIT if ".csv" in name else ingest.batch.MAX_BYTES
        files[name] = read(folder, name, limit, pin, snapshots)
    releases = publications(files, pins)
    validate_clocks(index["clocks"], releases)
    for name, info in snapshots.items():
        unchanged(info, os.stat(name, dir_fd=folder, follow_symlinks=False))
    unchanged(before, os.fstat(folder))
    # DOL v1 is synthetic only. No source attestation or trading eligibility
    # can be inferred from reproducing the other supplied receipts either.
    evidence = {name: index["evidence"] for name in ("cftc", "alfred", "sloos")}
    evidence["dol"] = "SYNTHETIC"
    receipt = dict(schema="gelt.batch21.vintage.seal.v1", **LOCKS, activation=False,
                   evidence=evidence, historical_verified=False, index_sha256=index_pin,
                   inputs_sha256=pins, clocks=index["clocks"], causal=True,
                   release_counts={name: len(stamps) for name, stamps in releases.items()})
    return encode(dict(receipt=receipt, sha256=digest(encode(receipt))))


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--evidence-dir", required=True, action=sloos.Once)
    parser.add_argument("--index-sha256", required=True, action=sloos.Once,
                        help="independently trusted digest of index.json")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--out-dir", action=sloos.Once, help="create " + FILENAME + " in a separate directory")
    mode.add_argument("--verify-dir", action=sloos.Once, help="verify " + FILENAME + " against original inputs")
    args = parser.parse_args(argv)
    try:
        with ExitStack() as stack:
            inputs = directory(stack, args.evidence_dir)
            expected = seal(inputs, args.index_sha256)
            if args.verify_dir is not None:
                actual = read(directory(stack, args.verify_dir), FILENAME, len(expected))
                require(expected == actual, "seal mismatch")
            elif args.out_dir is not None:
                output = directory(stack, args.out_dir)
                require(not os.path.sameopenfile(inputs, output), "separate output required")
                fd = os.open(FILENAME, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                             0o600, dir_fd=output)
                with os.fdopen(fd, "wb") as stream:
                    stream.write(expected)
            else:
                sys.stdout.buffer.write(expected)
    except (OSError, ValueError, KeyError, TypeError, ArithmeticError, RecursionError, csv.Error):
        print("Batch 21 vintage seal failed", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
