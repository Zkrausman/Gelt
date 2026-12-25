"""Compare a dedicated directory of Train+Val manifests with local gelt-qualify."""
import argparse
from contextlib import contextmanager
from datetime import date, datetime, timezone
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
VENUES = ("coinbase", "alpaca")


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
        # Require the complete bridge document, including explicit split.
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

    def utc(ts):
        return datetime.fromtimestamp(ts, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

    return raw, doc["source"], dict(first_utc=utc(sessions[0]), last_utc=utc(sessions[-1]),
                                    sessions=len(sessions), sha256=digest(raw))


def preflight_all(manifests, etf, paths):
    """Snapshot every input and check every binding before the first child."""
    etf = local_path(etf)
    paths = {label: local_path(path) for label, path in paths.items()}
    batch = candidates(local_path(manifests))
    funds, source, history = tape(etf)
    inputs = {}
    for label, path in paths.items():
        spot, venue, dates = tape(path)
        require(label is None or venue == label)
        require((source == "synthetic" and venue == "synthetic") or
                (source == "macro" and venue in VENUES))
        pins = dict(etf_tape_sha256=history["sha256"], crypto_tape_sha256=dates["sha256"])
        for _, _, doc in batch:
            for key, pin in pins.items():
                require(key not in doc or doc[key].lower() == pin)
        inputs[venue] = spot, pins, dates
    return batch, funds, history, inputs


def preflight(manifests, etf, crypto):
    batch, funds, _, inputs = preflight_all(manifests, etf, {None: crypto})
    (venue, (spot, pins, _)), = inputs.items()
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
    return by_stress


class EvaluatorError(Exception):
    """Propagate child failure without forwarding paths or stderr."""

    def __init__(self, code):
        self.code = code if code > 0 else 128 - code


def evaluate(binary, work, item, venue, pins, timeout, *, named=False):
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
    if named:
        expected["cost_profile"] = ("batch23_etf_5_5_crypto_25_25_bp" if doc["allocator"] == "invvol"
                                    else "legacy_etf_5_5_crypto_15_25_bp")
    try:
        report = report_json(child.stdout)
        tiers = metrics(report, code, expected)
    except (ValueError, TypeError, KeyError, RecursionError, ArithmeticError) as exc:
        # Only a complete FAIL report denotes a scored exit 1.
        raise EvaluatorError(code or 2) from exc
    return report, tiers, child.stdout


def single_score(binary, work, item, venue, pins, timeout):
    name, data, doc = item
    report, tiers, raw = evaluate(binary, work, item, venue, pins, timeout)
    net, dd, hard, peak = tiers[2]
    trips = len(hard | peak)
    entry = dict(candidate=doc["candidate"], manifest=name, manifest_sha256=digest(data),
                 enforce_breaker=doc["enforce_breaker"], evaluation=report["status"],
                 net_return_2x=str(net), max_dd_2x=str(dd), breaker_trips_2x=trips,
                 hard_2x=len(hard), peak_2x=len(peak), report_sha256=digest(raw))
    return (-net, dd, trips, name), entry, raw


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
        scored = [single_score(binary, work, item, venue, pins, timeout) for item in batch]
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


def venue_score(report, tiers, raw):
    """Store exact percentage points. A date shared by both breakers counts once."""
    runs = {}
    for stress, (net, dd, hard, peak) in sorted(tiers.items()):
        runs[f"{stress}x"] = dict(net_return_pct=str(100 * net), max_dd_pct=str(100 * dd),
                                  breaker_trips=len(hard | peak), hard=len(hard), peak=len(peak))
    return dict(evaluation=report["status"], cost_profile=report["cost_profile"],
                report_sha256=digest(raw), runs=runs)


def rank_key(row, venue):
    score = row["venues"][venue]
    tier = score["runs"]["2x"]
    return (score["evaluation"] == "FAIL", -Fraction(tier["net_return_pct"]),
            Fraction(tier["max_dd_pct"]), tier["breaker_trips"], row["manifest"])


def comparison_markdown(board):
    venues = board["venue_order"]
    lines = ["# Train+Val barbell leaderboard", "",
             "NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true · holdout_materialized: false", "",
             "Each venue ranks EVALUATED ahead of FAIL, then uses higher 2× net return, "
             "lower 2× maximum drawdown, fewer 2× breaker dates and manifest filename. "
             f"Rows follow {venues[0].title()} rank. Equal results can have different ranks.", "",
             "## As-configured comparisons", "",
             "The $500 account includes a $50 reserve. ETF entry/exit fees are 5/5 bp. "
             "Crypto charges 25/25 bp for InvVol and 15/25 bp otherwise, before stress. "
             "Cross-allocator differences include fees. Enforce latches the breaker. Audit records breaches.", "",
             "| Candidate | ETF | Crypto | Allocator | Mode | " +
             " | ".join(v.title() + " rank · verdict" for v in venues) + " |",
             "|---|---|---|---|---|" + "---|" * len(venues)]
    for row in board["rows"]:
        mode = "Enforce" if row["enforce_breaker"] else "Audit"
        fields = [cell(row["candidate"]), row["etf_variant"], row["crypto_variant"], row["allocator"], mode]
        for venue in venues:
            score = row["venues"][venue]
            fields.append(f"{score['rank']} · {score['evaluation']}")
        lines.append("| " + " | ".join(fields) + " |")

    lines.extend(["", "## Cost sensitivity", "",
                  "Net return and maximum drawdown are percentages. Trips count distinct breach dates. "
                  "A simultaneous floor and peak breach counts once. Only display values are rounded.", "",
                  "| Candidate | Cost | " + " | ".join(
                      f"{v.title()} net | Max DD | Trips" for v in venues) + " |",
                  "|---|---:|" + "---:|---:|---:|" * len(venues)])
    for row in board["rows"]:
        for stress in ("1x", "2x", "3x"):
            fields = [cell(row["candidate"]), stress]
            for venue in venues:
                tier = row["venues"][venue]["runs"][stress]
                fields.extend([percent(Fraction(tier[key]) / 100)
                               for key in ("net_return_pct", "max_dd_pct")])
                fields.append(str(tier["breaker_trips"]))
            lines.append("| " + " | ".join(fields) + " |")

    lines.extend(["", "## Input windows", "",
                  "| Source | First UTC | Last UTC | Sessions |", "|---|---|---|---:|"])
    for source in ("etf", *venues):
        tape_info = board["tapes"][source]
        lines.append(f"| {source.upper() if source == 'etf' else source.title()} | "
                     f"{tape_info['first_utc']} | {tape_info['last_utc']} | {tape_info['sessions']} |")
    lines.extend(["", "ETF history includes warm-up. The cutoff is 2025-09-11 UTC, exclusive. "
                  "These historical comparisons confer no qualification or trading authority. "
                  "The JSON companion records exact fractions and SHA-256 identities for the "
                  "evaluator, tapes, manifests and fresh reports."])
    return ("\n".join(lines) + "\n").encode()


def evaluator_digest(binary):
    with directory(binary.parent) as fd:
        return digest(read_file(fd, binary.name, 128 << 20))


def run_comparison(binary, manifests, etf, paths, *, timeout=60):
    """Compare one or both named venues. Keep the legacy single-tape format separate."""
    require(type(timeout) is int and timeout > 0 and paths and set(paths) <= set(VENUES))
    binary = local_path(binary)
    ordered = {venue: paths[venue] for venue in VENUES if venue in paths}
    batch, funds, history, inputs = preflight_all(manifests, etf, ordered)
    binary_hash = evaluator_digest(binary)
    rows = [dict(manifest=name, manifest_sha256=digest(raw), venues={},
                 **{key: doc[key] for key in ("candidate", "enforce_breaker", *manifest_bridge.VARIANTS)})
            for name, raw, doc in batch]
    files, tapes = {}, {"etf": history}
    failed = False
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="barbell-") as scratch:
        work = Path(scratch)
        (work / "candidates").mkdir()
        (work / "etf.json").write_bytes(funds)
        for venue, (spot, pins, dates) in inputs.items():
            tapes[venue] = dates
            (work / "crypto.json").write_bytes(spot)
            for index, item in enumerate(batch):
                report, tiers, raw = evaluate(binary, work, item, venue, pins, timeout, named=True)
                rows[index]["venues"][venue] = venue_score(report, tiers, raw)
                failed |= report["status"] == "FAIL"
                files[f"report-{venue}-{index + 1:04d}.json"] = raw
            ranked = sorted(rows, key=lambda row: rank_key(row, venue))
            for rank, row in enumerate(ranked, 1):
                row["venues"][venue]["rank"] = rank
    # Refuse to publish if the trusted build was replaced during the batch.
    require(evaluator_digest(binary) == binary_hash)
    first = next(iter(inputs))
    rows.sort(key=lambda row: row["venues"][first]["rank"])
    board = dict(SAFETY, schema="gelt.barbell.comparison.v1", holdout_materialized=False,
                 evaluator_sha256=binary_hash, tapes=tapes, venue_order=list(inputs), rows=rows)
    files["leaderboard.json"] = (json.dumps(board, sort_keys=True, indent=2, ensure_ascii=False)
                                 + "\n").encode()
    files["leaderboard.md"] = comparison_markdown(board)
    return files, int(failed)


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
    for flag in ("gelt-qualify-bin", "manifest-dir", "etf-tape", "out"):
        parser.add_argument("--" + flag, type=Path, action="append", required=True)
    for flag in ("crypto-tape", "coinbase-crypto-tape", "alpaca-crypto-tape"):
        parser.add_argument("--" + flag, type=Path, action="append")
    parser.add_argument("--timeout-seconds", type=int, action="append")
    args = parser.parse_args(argv)
    for key, values in vars(args).items():
        if values is None:
            continue
        elif len(values) != 1:
            parser.error("duplicate argument")
        else:
            setattr(args, key, values[0])
    named = {venue: path for venue in VENUES if (path := getattr(args, venue + "_crypto_tape"))}
    if bool(named) == bool(args.crypto_tape):
        parser.error("choose named venues or one legacy tape")
    timeout = 60 if args.timeout_seconds is None else args.timeout_seconds
    try:
        out = local_path(args.out)
        if named:
            files, code = run_comparison(args.gelt_qualify_bin, args.manifest_dir, args.etf_tape,
                                         named, timeout=timeout)
        else:
            files, code = run_batch(args.gelt_qualify_bin, args.manifest_dir, args.etf_tape,
                                    args.crypto_tape, timeout=timeout)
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
