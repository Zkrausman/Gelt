#!/usr/bin/env python3
"""Summarize a private synthetic shadow fixture tree on stdout only."""
import argparse
from fractions import Fraction
import importlib.util
import json
import os
from pathlib import Path
import re
import sys

# Reuse the bounded, no-follow reader and pure receipt validators. Never run a
# health probe or the readiness pipeline, or search the fixture tree for code.
if __package__:
    from . import stage2_readiness as stage
else:
    sys.dont_write_bytecode = True
    spec = importlib.util.spec_from_file_location("stage2_readiness", Path(__file__).with_name("stage2_readiness.py"))
    stage = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(stage)

health, audit = stage.health, stage.audit
MODES = ("fixed", "invvol")
ROOTS = ("SPY", "QQQ", "IBIT")
BASE_CHECKS = {"disk_ok", "books_conserved", "cobalt_inputs", "shadow_only"}
CLOCK_CHECKS = BASE_CHECKS | {"etf_forward", "options_snapshots", "env_permissions"}
CHECKS = CLOCK_CHECKS | set("""etf_lowvol cobalt_bench options_audit options_observed_at options_ledger
options_calibration barbell_forward barbell_lifecycle""".split())
LOCKS = dict(tier3_locked=True, activation=False, options_live_unlock_usd="2500.00",
             route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED")
NUMBER = r"(?:0|[1-9][0-9]*)"
IDENTIFIER = rf"(?:{NUMBER}|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)"
VERSION = re.compile(rf"v?{NUMBER}\.{NUMBER}\.{NUMBER}(?:-{IDENTIFIER}(?:\.{IDENTIFIER})*)?"
                     r"(?:\+[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*)?")
COMMIT = re.compile("[0-9a-f]{7,40}")


def require(ok):
    if not ok:
        raise ValueError("invalid morning fixture")


def inventory(files, folder, allowed):
    files.directory(folder)
    with health.publication_directory(folder) as parent:
        fd = os.open(".", os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
        try:
            names = set(os.listdir(fd))
        finally:
            os.close(fd)
    require(names <= allowed)
    return names


def binary(doc, version, commit):
    if "body" in doc:
        require(doc.keys() == {"method", "url", "status", "body"} and doc["method"] == "GET"
                and doc["url"] == "http://127.0.0.1:8090/api/state"
                and type(doc["status"]) is int and doc["status"] == 200)
        doc = doc["body"]
    require(doc.keys() == {"build_version", "git_commit"})
    observed, revision = doc["build_version"], doc["git_commit"]
    require(len(observed) <= 128 and (observed in ("dev", "dev-dirty") or VERSION.fullmatch(observed)))
    require(revision == "unknown" or COMMIT.fullmatch(revision))
    return dict(expected_version=version, expected_commit=commit, build_version=observed,
                git_commit=revision, version_matches=observed == version, commit_matches=revision == commit)


def forwards(files, folder):
    inventory(files, folder, set(health.BARBELL_NAMES + audit.CAPPED_NAMES))
    result = {"capped_core": {}}
    reference = None
    for mode, name, capped_name in zip(MODES, health.BARBELL_NAMES, audit.CAPPED_NAMES, strict=True):
        raw = files.read(folder / name)
        book = health.barbell_document(raw, mode)
        require(book["as_of"] < "2025-09-11T00:00:00Z")
        if reference is None:
            reference = book
        require(all(book[k] == reference[k] for k in audit.GENERATION + audit.HISTORY))
        raw = files.read(folder / capped_name)
        capped = audit.capped_receipt(raw, mode, health.unique, book)
        # As in stage2_readiness.barbell, the companion's clamp is checked
        # separately. Reuse the original state, breaker and episode checks.
        normalized = dict(capped, strategy=book["strategy"], etf_cap=book["etf_cap"],
                          crypto_cap=book["crypto_cap"])
        health.barbell_document(json.dumps(normalized, separators=(",", ":")).encode(), mode)
        result[mode] = book["state"]
        result["capped_core"][mode] = capped["state"]
    result["as_of"] = reference["as_of"]
    return result


def fleet(doc, books):
    checks = doc["checks"]
    require(all(type(v) is bool for v in checks.values()))
    require(doc["healthy"] is all(checks.values()))
    if doc.keys() == {"healthy", "checks"}:
        require(checks.keys() == BASE_CHECKS)
        return doc

    # All-clocks is a separate producer shape. Never accept selected good
    # checks from a partial result as a complete healthy observation.
    require(doc.keys() == {"healthy", "checks", "etf_status", "etf_lowvol_status",
                           "barbell_status", "barbell_states"})
    require(CLOCK_CHECKS <= checks.keys() <= CHECKS)
    etf, status = doc["etf_status"], doc["barbell_status"]
    require(etf in ("current", "stale", "invalid", "pending_first_tick"))
    require(checks["etf_forward"] == (etf == "current"))
    require(doc["etf_lowvol_status"] == (etf if checks.get("etf_lowvol") else "unavailable"))
    require(status in ("current", "stale", "invalid", "unavailable"))
    # The healthcheck's early permissions failure omits the barbell check
    # and reports every mandatory check false.
    if status == "invalid" and "barbell_forward" not in checks:
        require(checks.keys() == CLOCK_CHECKS and not any(checks.values()) and etf == "invalid")
    elif status == "unavailable":
        require("barbell_forward" not in checks)
    else:
        require(checks["barbell_forward"] == (status == "current"))
    expected = {mode: books[mode] for mode in MODES} if status in ("current", "stale") else {}
    require(doc["barbell_states"] == expected)
    return doc


def drag(value):
    if type(value) is str:
        require(re.fullmatch(r"[1-9][0-9]{0,255}/[1-9][0-9]{0,255}", value))
        require(str(Fraction(value)) == value)
    else:
        require(type(value) in (int, Fraction))
    return Fraction(value)


def calibration(raw, checked):
    if raw is None:
        return dict(status="absent")
    doc = audit.calibration_document(raw, companion=True)
    header = dict(schema="gelt.options.calibration.v1", tier3_locked=True, route=LOCKS["route"],
                  qualification=LOCKS["qualification"], options_live_unlock_usd=LOCKS["options_live_unlock_usd"],
                  feed="indicative", disclaimer="Indicative != OPRA")
    require(doc.keys() == header.keys() | {"audit_sha256", "input_sha256", "close_dte",
                                            "contract_terms_status", "roots"})
    require(audit.shadow_only(doc) and all(doc[k] == v for k, v in header.items()))
    require(all(re.fullmatch("[0-9a-f]{64}", doc[k]) for k in ("audit_sha256", "input_sha256")))
    require(type(doc["close_dte"]) is int and 2 <= doc["close_dte"] < 45)
    terms = doc["contract_terms_status"]
    require(terms in ("UNVERIFIED_CONTRACT_TERMS", "VERIFIED_STANDARD_CONTRACTS"))
    require(doc["roots"].keys() == set(ROOTS))
    counts = ("samples", "rejected_zero_bid", "rejected_wide_spread")
    spreads = ("median_spread_drag_bps", "p90_spread_drag_bps")
    pair = ("min_underlying_move_usd", "natural_debit_usd", "natural_close_usd")
    for row in doc["roots"].values():
        require(row.keys() == set(counts + spreads + pair))
        require(all(type(row[k]) is int and 0 <= row[k] < 10**18 for k in counts))
        require(row["rejected_wide_spread"] <= row["samples"])
        if row["samples"]:
            require(0 <= drag(row[spreads[0]]) <= drag(row[spreads[1]]) < 10000)
        else:
            require(all(row[k] is None for k in spreads))
        if any(row[k] is not None for k in pair):
            require(row["samples"] - row["rejected_wide_spread"] >= 2)
            require(all(type(row[k]) in (int, Fraction) for k in pair))
            move, debit, close = (row[k] for k in pair)
            require(0 <= close <= debit <= Fraction(5, 2) and debit > 0 and move == debit - close)
    # Preserve the producer's exact decimal tokens without binary floating point.
    roots = json.loads(raw, parse_float=str)["roots"]
    return dict(status={True: "check_passed", False: "check_failed", None: "unchecked"}[checked],
                contract_terms_status=terms, roots=roots)


def evaluate(root, version, commit):
    require(len(version) <= 128 and VERSION.fullmatch(version) and COMMIT.fullmatch(commit))
    root = stage.safe(root)
    require(root.name and root.anchor == "/")
    for part in root.parts:
        name = part.casefold()
        require(name not in (".ssh", ".aws", ".gnupg", ".config", "gelt-shadow", "credentials", "secrets"))
        require("holdout" not in name and "sealed" not in name)
        for y, m, d in re.findall(r"(?<![0-9])([0-9]{4})[-_]?([0-9]{2})[-_]?([0-9]{2})(?![0-9])", name):
            require(y + m + d < "20250911")
    files = stage.Evidence()
    names = inventory(files, root, {"healthcheck.json", "cobalt.json", "barbell-forward", "options-audit"})
    books = forwards(files, root / "barbell-forward")
    # Closed schemas at every level prevent credential fields from being
    # silently discarded or copied into either output.
    health_doc = fleet(stage.decode(files.read(root / "healthcheck.json", 64 << 10)), books)
    build = binary(stage.decode(files.read(root / "cobalt.json", 4096)), version, commit)
    raw = None
    if "options-audit" in names:
        folder = root / "options-audit"
        _, leaf, limit = audit.CALIBRATION
        if inventory(files, folder, {leaf}):
            raw = files.read(folder / leaf, limit)
    options = calibration(raw, health_doc["checks"].get("options_calibration"))
    files.verify()
    flags = []
    if not health_doc["healthy"]:
        flags.append("UNHEALTHY")
    if not (build["version_matches"] and build["commit_matches"]):
        flags.append("STALE_BINARY")
    if any(books[m] != "active" or books["capped_core"][m] != "active" for m in MODES):
        flags.append("BARBELL_INACTIVE")
    return dict(schema="gelt.morning.brief.v1", **LOCKS, flags=flags, healthcheck=health_doc,
                barbell=books, binary=build, options_calibration=options)


def markdown(report):
    fleet_doc, build, books = (report[k] for k in ("healthcheck", "binary", "barbell"))
    rows = ["# Shadow fleet morning brief", "", "Flags — " + (", ".join(report["flags"]) or "none"),
            "", "## Fleet health", "", "Healthy — " + json.dumps(fleet_doc["healthy"]),
            "", "| Check | Result |", "| --- | --- |"]
    for name, value in sorted(fleet_doc["checks"].items()):
        rows.append(f"| {name} | {json.dumps(value)} |")
    for name in ("etf_status", "etf_lowvol_status", "barbell_status"):
        if name in fleet_doc:
            rows.append(f"| {name} | {fleet_doc[name]} |")
    rows.extend(["", "## Binary", "", "| Stamp | Expected | Observed | Match |", "| --- | --- | --- | --- |"])
    for name, field in (("version", "build_version"), ("commit", "git_commit")):
        match = json.dumps(build[name + "_matches"])
        rows.append(f"| {name.title()} | {build['expected_' + name]} | {build[field]} | {match} |")
    rows.extend(["", "## Barbell · " + books["as_of"], "", "| Mode | Standard | Capped core |", "| --- | --- | --- |"])
    for mode in MODES:
        rows.append(f"| {mode} | {books[mode]} | {books['capped_core'][mode]} |")
    options = report["options_calibration"]
    rows.extend(["", "## Options calibration · " + options["status"]])
    if "roots" in options:
        rows.extend(["", "Indicative != OPRA · " + options["contract_terms_status"], "",
                     "| Root | Samples | Median (bp) | p90 (bp) | Min move (USD/share) |",
                     "| --- | ---: | ---: | ---: | ---: |"])
        fields = ("samples", "median_spread_drag_bps", "p90_spread_drag_bps", "min_underlying_move_usd")
        for root in ROOTS:
            data = options["roots"][root]
            values = [data[k] for k in fields]
            rows.append("| " + root + " | " + " | ".join("—" if v is None else str(v) for v in values) + " |")
    rows.extend(["", "## Safety", ""])
    for key in LOCKS:
        rows.append(f"- `{key}: {json.dumps(report[key])}`")
    return ("\n".join(rows) + "\n").encode()


class Parser(argparse.ArgumentParser):
    def error(self, message):
        self.exit(2, "Invalid morning brief arguments\n")


class Once(argparse.Action):
    def __call__(self, parser, namespace, value, option_string=None):
        if getattr(namespace, self.dest) is not None:
            parser.error("duplicate argument")
        setattr(namespace, self.dest, value)


def main(argv=None):
    parser = Parser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--fixture-root", required=True, action=Once)
    parser.add_argument("--expected-version", required=True, action=Once, help="TAG or TAG@COMMIT")
    parser.add_argument("--expected-commit", action=Once, help="exact revision when supplied separately")
    parser.add_argument("--format", choices=("json", "markdown"), action=Once)
    args = parser.parse_args(argv)
    try:
        version, sep, embedded = args.expected_version.partition("@")
        require(bool(sep) == (args.expected_commit is None))
        report = evaluate(args.fixture_root, version, embedded if sep else args.expected_commit)
        body = markdown(report) if args.format == "markdown" else stage.canonical(report) + b"\n"
    except stage.ERRORS:
        print("Invalid morning brief fixtures or target", file=sys.stderr)
        return 1
    sys.stdout.buffer.write(body)
    return 0


if __name__ == "__main__":
    sys.exit(main())
