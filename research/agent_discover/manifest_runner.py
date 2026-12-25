"""Compare a dedicated directory of Train+Val manifests with local gelt-qualify."""
import argparse
from contextlib import contextmanager
from datetime import date
from fractions import Fraction
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile

from research.factory.ledger import decode, digest, encode
from . import manifest_bridge
from .digest_pipeline import DIRECTORY, window

CUTOFF = 1757548800
LOCKS = dict(tier3_locked=True, route="ROUTE_SHADOW_ONLY")
SAFETY = dict(LOCKS, status="NOT_QUALIFIED", split="trainval")
TAPE_KEYS = {"source", "sessions", "bars", *LOCKS}


def require(condition):
    if not condition:
        raise ValueError("invalid batch input or evaluator report")


def local_path(path):
    # Inputs must be explicitly isolated files, never a lake or sealed catalog.
    path = Path(path).absolute()
    require(path.name and ".." not in path.parts)
    for part in path.parts:
        label = part.casefold().replace("_", "-")
        require("holdout" not in label and label != "gelt-datalake")
    return path


@contextmanager
def directory(path):
    fd = os.open("/", DIRECTORY)
    try:
        for part in path.parts[1:]:
            child = os.open(part, DIRECTORY, dir_fd=fd)
            os.close(fd)
            fd = child
        yield fd
    finally:
        os.close(fd)


def read_file(fd, name, limit):
    flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(name, flags, dir_fd=fd), "rb") as stream:
        info = os.fstat(stream.fileno())
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1)
        raw = stream.read(limit + 1)
    require(len(raw) <= limit)
    return raw


def check_digest(files):
    """Accept a #540 window only if its two sidecars bind the entire JSON set."""
    if "proposals.json" not in files:
        return
    queue = decode(files["proposals.json"])
    require(type(queue) is dict)
    if queue.get("schema") != "gelt.digest.v1":
        return  # A standalone candidate can also be called proposals.json.
    require(set(queue) == {"schema", "proposals", "evidence", "manifests", "status",
                          "tier3_locked", "holdout_materialized", "emitted"})
    queue_hash = digest(files.pop("proposals.json"))
    require("receipt.json" in files)
    receipt = decode(files.pop("receipt.json"))
    require(type(receipt) is dict and set(receipt) == {
        "status", "tier3_locked", "holdout_materialized", "emitted", "proposals_sha256",
        "proposal_ids", "cards", "missing", "factory_input_sha256", "manifests"})
    require(receipt["proposals_sha256"] == queue_hash)
    pins = {name: digest(data) for name, data in files.items()}
    for doc in (queue, receipt):
        require(doc["manifests"] == pins and doc["tier3_locked"] is True
                and doc["status"] == "NOT_QUALIFIED" and doc["holdout_materialized"] is False
                and doc["emitted"] == 0)
    require(all(name == f"barbell-{pin}.json" for name, pin in pins.items()))


def candidates(path):
    files = {}
    with directory(path) as fd:
        for name in sorted(os.listdir(fd)):
            if name.endswith(".json"):
                local_path(path / name)
                files[name] = read_file(fd, name, 1 << 20)
    check_digest(files)
    require(files)
    batch = []
    for name, data in files.items():
        doc = decode(data)
        require(type(doc) is dict)
        # Go defaults only an omitted split. Never repair an invalid input
        # with bridge defaults or reserialize bytes before checking the pins.
        doc.setdefault("split", "trainval")
        manifest_bridge.validate_manifest(doc)
        batch.append((name, data, doc))
    return batch


def tape(path):
    with directory(path.parent) as fd:
        raw = read_file(fd, path.name, 16 << 20)
    doc = decode(raw)
    require(type(doc) is dict and doc.keys() == TAPE_KEYS and doc["tier3_locked"] is True
            and doc["route"] == LOCKS["route"])
    # Go Tape stores the timestamp once per session, shared by every symbol.
    sessions = doc["sessions"]
    require(type(sessions) is list and sessions)
    previous = 0
    for ts in sessions:
        require(type(ts) is int and previous < ts < CUTOFF)
        previous = ts
    bars = doc["bars"]
    require(type(bars) is dict and bars)
    for rows in bars.values():
        require(type(rows) is list and len(rows) == len(sessions))
        for row in rows:
            require(type(row) is list and len(row) == 2 and all(type(p) is str for p in row))
    return raw, doc["source"]


def preflight(manifests, etf, crypto):
    left, right = local_path(etf), local_path(crypto)
    batch = candidates(local_path(manifests))
    funds, source = tape(left)
    spot, venue = tape(right)
    require((source == "synthetic" and venue == "synthetic") or
            (source == "macro" and venue in ("coinbase", "alpaca")))
    pins = dict(etf_tape_sha256=digest(funds), crypto_tape_sha256=digest(spot))
    for _, _, doc in batch:
        for key, pin in pins.items():
            require(key not in doc or doc[key].lower() == pin)
    return batch, funds, spot, venue, pins


def exact(value):
    """Go Decimal writes finite numbers as JSON and recurring values as n/d."""
    if type(value) in (int, Fraction):
        return Fraction(value)
    require(type(value) is str and len(value) <= 4096 and
            re.fullmatch(r"-?(?:0|[1-9][0-9]*)(?:\.[0-9]+|/[1-9][0-9]*)?", value))
    return Fraction(value)


def report_json(raw):
    def unique(items):
        obj = dict(items)
        require(len(obj) == len(items))
        return obj

    # Parse decimal tokens exactly without making numbers into string IDs.
    obj = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                     parse_float=exact, parse_constant=exact)
    require(type(obj) is dict)
    return obj


def events(values):
    require(type(values) is list and all(type(s) is str and date.fromisoformat(s).isoformat() == s
                                         and s < "2025-09-11" for s in values))
    require(values == sorted(set(values)))
    return set(values)


def metrics(report, code, expected):
    require(report["tier3_locked"] is True and report["route"] == LOCKS["route"]
            and report["qualification"] == "NOT_QUALIFIED" and report["split"] == "trainval")
    require(report["status"] == ("EVALUATED" if code == 0 else "FAIL")
            and report["gates"]["all_passed"] is (code == 0))
    require(all(type(report[k]) is type(v) and report[k] == v for k, v in expected.items()))
    runs = report["runs"]
    require(type(runs) is list and len(runs) == 3)
    by_stress = {}
    for row in runs:
        stress = row["stress"]
        require(type(stress) is int and stress in (1, 2, 3) and stress not in by_stress)
        final, dd = exact(row["final_equity"]), exact(row["max_dd"])
        require(final >= 50 and 0 <= dd <= 1)
        hard, peak = events(row["hard"]), events(row["peak"])
        by_stress[stress] = (final / 500 - 1, dd, hard, peak)
    return by_stress[2]


class EvaluatorError(Exception):
    """Propagate child failure without forwarding paths or stderr."""

    def __init__(self, code):
        self.code = code if code > 0 else 128 - code


def evaluate(binary, work, item, venue, pins, timeout):
    name, data, doc = item
    path = work / "candidates" / name
    path.write_bytes(data)
    cmd = [binary, "-barbell-manifest", path, "-etf-tape", work / "etf.json",
           "-crypto-tape", work / "crypto.json"]
    child = subprocess.run(cmd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                           stderr=subprocess.DEVNULL, timeout=timeout, cwd=work,
                           env={"PATH": "/usr/bin:/bin", "TZ": "UTC", "GOMAXPROCS": "2"})
    code = child.returncode
    if code not in (0, 1):
        raise EvaluatorError(code)
    expected = dict(pins, source=venue, manifest_sha256=digest(data),
                    candidate=doc["candidate"], enforce_breaker=doc["enforce_breaker"])
    try:
        report = report_json(child.stdout)
        net, dd, hard, peak = metrics(report, code, expected)
    except (ValueError, TypeError, KeyError, RecursionError, ArithmeticError) as exc:
        # Only a complete FAIL report denotes a scored exit 1.
        raise EvaluatorError(code or 2) from exc
    trips = len(hard | peak)
    entry = dict(candidate=doc["candidate"], manifest=name, manifest_sha256=digest(data),
                 enforce_breaker=doc["enforce_breaker"], evaluation=report["status"],
                 net_return_2x=str(net), max_dd_2x=str(dd), breaker_trips_2x=trips,
                 hard_2x=len(hard), peak_2x=len(peak), report_sha256=digest(child.stdout))
    return (-net, dd, trips, name), entry, child.stdout


def percent(value):
    """Round only the displayed percentage, with exact ties to even."""
    units = round(Fraction(value) * 100_000_000)
    whole, remainder = divmod(abs(units), 1_000_000)
    return f"{'-' if units < 0 else ''}{whole}.{remainder:06d}%"


def cell(value):
    # Render candidate labels as plain text even with Markdown or HTML syntax.
    return "".join(c if c.isalnum() or c in " .-" else f"&#{ord(c)};" for c in value)


def markdown(rows):
    lines = ["# Train+Val barbell comparison at 2× costs", "",
             "NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true", "",
             "| Rank | Candidate | Gates | Net return | Max drawdown | Breaker dates | Mode | Report |",
             "|---:|---|---|---:|---:|---:|---|---|"]
    for rank, row in enumerate(rows, 1):
        mode = "Enforce" if row["enforce_breaker"] else "Audit"
        lines.append(f"| {rank} | {cell(row['candidate'])} | {row['evaluation']} | "
                     f"{percent(row['net_return_2x'])} | {percent(row['max_dd_2x'])} | "
                     f"{row['breaker_trips_2x']} | {mode} | [JSON]({row['report']}) |")
    return ("\n".join(lines) + "\n").encode()


def run_batch(binary, manifests, etf, crypto, *, timeout=60):
    """Return output files and aggregate exit code without publishing a partial batch."""
    require(type(timeout) is int and timeout > 0)
    binary = local_path(binary)
    batch, funds, spot, venue, pins = preflight(manifests, etf, crypto)
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="barbell-") as scratch:
        work = Path(scratch)
        # Run on snapshots, never reopen an input that could change after preflight.
        (work / "candidates").mkdir()
        (work / "etf.json").write_bytes(funds)
        (work / "crypto.json").write_bytes(spot)
        scored = [evaluate(binary, work, item, venue, pins, timeout) for item in batch]
    rows, files = [], {}
    for rank, (_, row, raw) in enumerate(sorted(scored), 1):
        row["rank"] = rank
        row["report"] = f"report-{rank:04d}.json"
        files[row["report"]] = raw
        rows.append(row)
    board = dict(SAFETY, **pins, source=venue, schema="gelt.barbell.leaderboard.v1", rows=rows)
    files["leaderboard.json"] = encode(board)
    files["leaderboard.md"] = markdown(rows)
    return files, int(any(row["evaluation"] == "FAIL" for row in rows))


def publish(out, files):
    with window(out) as root:
        os.mkdir(".pending", 0o700, dir_fd=root)
        stage = os.open(".pending", DIRECTORY, dir_fd=root)
        try:
            for name, raw in files.items():
                with os.fdopen(os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL,
                                       0o600, dir_fd=stage), "wb") as stream:
                    stream.write(raw)
                    stream.flush()
                    os.fsync(stream.fileno())
            os.fsync(stage)
        finally:
            os.close(stage)
        os.rename(".pending", "results", src_dir_fd=root, dst_dir_fd=root)
        os.fsync(root)


class Parser(argparse.ArgumentParser):
    def error(self, message):
        # Do not repeat untrusted values or local input paths.
        self.exit(2, "Invalid barbell comparison arguments\n")


def main(argv=None):
    parser = Parser(description=__doc__, allow_abbrev=False)
    for flag in ("gelt-qualify-bin", "manifest-dir", "etf-tape", "crypto-tape", "out"):
        parser.add_argument("--" + flag, type=Path, action="append", required=True)
    parser.add_argument("--timeout-seconds", type=int, action="append")
    args = parser.parse_args(argv)
    for key, values in vars(args).items():
        if values is None:
            args.timeout_seconds = 60
        elif len(values) != 1:
            parser.error("duplicate argument")
        else:
            setattr(args, key, values[0])
    try:
        out = local_path(args.out)
        files, code = run_batch(args.gelt_qualify_bin, args.manifest_dir, args.etf_tape,
                                args.crypto_tape, timeout=args.timeout_seconds)
        publish(out, files)
        sys.stdout.buffer.write(files["leaderboard.json"])
        return code
    except subprocess.TimeoutExpired:
        code = 124
    except EvaluatorError as exc:
        code = exc.code
    except (ValueError, TypeError, KeyError, OSError, RecursionError, ArithmeticError):
        code = 2
    print("Barbell comparison blocked", file=sys.stderr)
    return code


if __name__ == "__main__":
    sys.exit(main())
