#!/usr/bin/env python3
"""Audit a frozen shadow release fixture without running any supplied program."""
import argparse
from datetime import datetime, timezone
import hashlib
import importlib.util
import os
from pathlib import Path
import re
import stat
import sys


# -IS excludes the script directory. Load reviewed code only, never fixture code.
if __package__:
    from . import morning_brief as brief
    from research.datalake import options_session_audit as calendar
else:
    sys.dont_write_bytecode = True

    def load(name, source):
        spec = importlib.util.spec_from_file_location(name, source)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module

    here = Path(__file__).resolve()
    brief = load("morning_brief", here.with_name("morning_brief.py"))
    calendar = load("options_session_audit", here.parents[2] / "research/datalake/options_session_audit.py")

stage, audit, require = brief.stage, brief.audit, brief.require
LOCKS = dict(tier3_locked=True, activation=False, shadow_only=True)
REQUIRED = brief.CLOCK_CHECKS | {"barbell_forward", "options_audit", "options_observed_at", "options_ledger"}
CALIBRATION = "options.calibration.json"
INPUTS = {"healthcheck.json", "cobalt_state.json", "observed-at.txt", CALIBRATION}


def fixture_path(value):
    require(value)
    path = calendar.local(value)
    for part in path.parts:
        name = part.casefold()
        require(name not in {".gnupg", ".netrc", ".pypirc", "id_rsa", "id_ed25519"})
        require(not name.endswith((".pem", ".key", ".p12")))
        require(not re.search(r"credential|secret|token|password|api[._-]?key|private[._-]?key", name))
    return path


def healthcheck(doc, calibrated):
    checks = doc["checks"]
    require(len(checks) == 12 and REQUIRED <= checks.keys() <= brief.CHECKS)
    require(("options_calibration" in checks) == calibrated)
    states = doc["barbell_states"]
    require(states.keys() == set(brief.MODES))
    require(all(state in ("active", "warmup", "breaker_halted") for state in states.values()))
    # Cross-check all-clocks statuses and the aggregate against the booleans.
    brief.fleet(doc, states)
    require(checks["shadow_only"] is True)
    return sorted(name for name, passed in checks.items() if not passed)


def identity(doc, target, separate):
    require(doc.keys() == LOCKS.keys() | {"build_version", "git_commit"})
    require(all(doc[k] is v for k, v in LOCKS.items()))
    version, sep, embedded = target.partition("@")
    require(not sep or separate is None)
    commit = embedded if sep else separate
    require(len(version) <= 128 and brief.VERSION.fullmatch(version))
    require(commit is None or brief.COMMIT.fullmatch(commit))
    require(brief.COMMIT.fullmatch(doc["git_commit"]))
    require(len(doc["build_version"]) <= 128 and brief.VERSION.fullmatch(doc["build_version"]))
    return dict(version_matches=doc["build_version"] == version,
                commit_matches=None if commit is None else doc["git_commit"] == commit)


def sessions(files, root, calibrated, as_of):
    if as_of is None:
        now = datetime.now(timezone.utc)
        as_of = now.strftime("%Y-%m-%dT%H:%M:%S")
        if now.microsecond:
            as_of += f".{now.microsecond:06d}".rstrip("0")
        as_of += "Z"
    clock = audit.stamp(as_of)
    due = calendar.required_session(clock[0])
    ordered = sorted(audit.observations(files.read(root / "observed-at.txt", 32 << 10)))
    require(ordered)
    for instant, _, _ in ordered:
        bounds = calendar.hours(instant[0].date())
        require(bounds and (bounds[0], 0) <= instant <= (bounds[1], 0) and instant <= clock)
    last = ordered[-1][0][0].date()
    if calibrated:
        raw = files.read(root / CALIBRATION, 16 << 10)
        brief.calibration(raw, True)
        # The producer commits to the chronological observation tape, not
        # the timestamp of the companion or the order of lines on disk.
        tape = "".join(f"{digest}.json={at}\n" for _, digest, at in ordered)
        digest = audit.calibration_document(raw, companion=True)["input_sha256"]
        require(digest == hashlib.sha256(tape.encode()).hexdigest())
    return dict(as_of_utc=as_of, required_session=due.isoformat(), latest_session=last.isoformat(),
                fresh=last == due, calibration="bound" if calibrated else "absent")


def rollback(files, path, pin):
    if path is None:
        require(pin is None)
        return "not_requested"
    files.directory(path.parent)
    with stage.health.publication_directory(path.parent) as fd:
        info = os.stat(path.name, dir_fd=fd, follow_symlinks=False)
        require(info.st_uid == os.geteuid() and stat.S_ISREG(info.st_mode)
                and info.st_nlink == 1 and 0 < info.st_size <= 128 << 20)
        unsafe = stat.S_ISUID | stat.S_ISGID | stat.S_ISVTX | stat.S_IWGRP | stat.S_IWOTH
        require(info.st_mode & stat.S_IXUSR and not info.st_mode & unsafe)
        files.remember(path, info)
        if pin is None:
            return "unverified"
        require(re.fullmatch("[0-9a-f]{64}", pin))
        raw = stage.health.bounded(Path(path.name), 128 << 20, dir_fd=fd, expected=info)
        return "verified" if hashlib.sha256(raw).hexdigest() == pin else "mismatch"


def evaluate(args):
    root = fixture_path(args.state_dir)
    binary = None if args.rollback_bin is None else fixture_path(args.rollback_bin)
    allowed = INPUTS
    if binary is not None and binary.parent == root:
        require(binary.name not in INPUTS)
        allowed = INPUTS | {binary.name}
    files = stage.Evidence()
    names = brief.inventory(files, root, allowed)
    calibrated = CALIBRATION in names
    failed = healthcheck(stage.decode(files.read(root / "healthcheck.json", 64 << 10)), calibrated)
    stamps = identity(stage.decode(files.read(root / "cobalt_state.json", 4096)),
                      args.expected_version, args.expected_commit)
    options = sessions(files, root, calibrated, args.as_of_utc)
    backup = rollback(files, binary, args.rollback_sha256)
    files.verify()
    passed = (not failed and stamps["version_matches"] and stamps["commit_matches"] is True
              and options["fresh"] and backup in ("not_requested", "verified"))
    return dict(schema="gelt.shadow.release.check.v1", **LOCKS, passed=passed, checks_passed=12 - len(failed),
                failed_checks=failed, **stamps, **options, rollback=backup)


class Parser(argparse.ArgumentParser):
    def error(self, message):
        self.exit(2, "Invalid shadow release arguments\n")


def main(argv=None):
    parser = Parser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--state-dir", required=True, action=brief.Once)
    parser.add_argument("--expected-version", required=True, action=brief.Once, help="TAG or TAG@COMMIT")
    parser.add_argument("--expected-commit", action=brief.Once, help="independent revision for a bare tag")
    parser.add_argument("--as-of-utc", action=brief.Once, help="freeze the NYSE decision clock (default UTC now)")
    parser.add_argument("--rollback-bin", action=brief.Once)
    parser.add_argument("--rollback-sha256", action=brief.Once, help="trusted digest of the prior executable")
    args = parser.parse_args(argv)
    try:
        report = evaluate(args)
    except stage.ERRORS:
        print("Invalid shadow release evidence or target", file=sys.stderr)
        return 1
    sys.stdout.buffer.write(stage.canonical(report) + b"\n")
    return int(not report["passed"])


if __name__ == "__main__":
    sys.exit(main())
