#!/usr/bin/env python3
"""Drill a pinned gelt-shadow-fleet replacement in a private /tmp fixture."""
import argparse
import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import tempfile


COBALT_URL = "http://127.0.0.1:8090/api/state"
NUMBER = r"(?:0|[1-9][0-9]*)"
IDENTIFIER = rf"(?:{NUMBER}|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)"
SEMVER = re.compile(
    rf"v?{NUMBER}\.{NUMBER}\.{NUMBER}(?:-{IDENTIFIER}(?:\.{IDENTIFIER})*)?"
    r"(?:\+[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*)?"
)


def require(condition):
    if not condition:
        raise ValueError("fixture check failed")


def check_path(path, kind, mode=0o700):
    info = path.lstat()
    require(info.st_uid == os.getuid() and kind(info.st_mode)
            and stat.S_IMODE(info.st_mode) == mode)
    if kind == stat.S_ISREG:
        require(info.st_nlink == 1)


def run(root, *command):
    return subprocess.run(
        command, cwd=root, env={"HOME": str(root), "PATH": "/usr/bin:/bin"},
        stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
        check=True, timeout=15,
    ).stdout


def verify(root, binary, version, commit):
    output = run(root, binary, "-version").decode("ascii")
    prefix = re.escape(f"gelt-shadow-fleet {version} (commit {commit}")
    require(re.fullmatch(prefix + r"(?:, built [^()\r\n]+)?\)\n?", output))


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs))
    return result


def cobalt(fixture):
    """Replay the injected loopback exchange without opening a socket."""
    with fixture.open("rb") as source:
        limit = 8 << 20
        data = source.read(limit + 1)
    require(len(data) <= limit)
    exchange = json.loads(data, object_pairs_hook=unique)
    require(exchange["method"] == "GET" and exchange["url"] == COBALT_URL
            and exchange["status"] == 200)
    return exchange["body"]


def drill(args, receipt):
    root = args.fixture_root
    require(root.parent == Path("/tmp") and re.fullmatch(r"gelt-upgrade-[\w-]+", root.name))
    check_path(root, stat.S_ISDIR)
    candidate = root / "candidate"
    installed = root / "gelt-shadow-fleet"
    backup = root / "gelt-shadow-fleet.previous"
    lock = os.open(root, os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        check_path(root / "state", stat.S_ISDIR)
        check_path(candidate, stat.S_ISREG)
        check_path(installed, stat.S_ISREG)
        require(not os.path.lexists(backup))
        if args.apply:
            healthcheck = root / "healthcheck.py"
            exchange = root / "cobalt.json"
            check_path(healthcheck, stat.S_ISREG)
            check_path(exchange, stat.S_ISREG, 0o600)
        receipt["phase"] = "version"
        version, commit = args.expected_version, args.expected_commit
        require(SEMVER.fullmatch(version) and re.fullmatch(r"[0-9a-f]{7,40}", commit))
        if not args.apply:
            verify(root, candidate, version, commit)
            receipt.update(status="dry_run", build_version=version, git_commit=commit)
            return

        receipt["phase"] = "stage"
        # Verify the exact private file that will be renamed into place.
        with tempfile.TemporaryDirectory(dir=root) as staging:
            staged = Path(staging) / installed.name
            shutil.copyfile(candidate, staged)
            staged.chmod(0o700)
            receipt["phase"] = "version"
            verify(root, staged, version, commit)
            receipt.update(phase="backup", build_version=version, git_commit=commit)
            # Retain the original inode, without overwriting any prior backup.
            os.link(installed, backup, follow_symlinks=False)
            receipt.update(phase="install", backup=backup.name)
            try:
                os.replace(staged, installed)
                receipt["phase"] = "healthcheck"
                health = run(root, sys.executable, "-IS", healthcheck, "--shadow-root", root)
                require(json.loads(health, object_pairs_hook=unique)["healthy"] is True)
                receipt["phase"] = "cobalt"
                state = cobalt(exchange)
                require(state["build_version"] == version and state["git_commit"] == commit)
            except (Exception, KeyboardInterrupt):
                receipt["status"] = "rollback_failed"
                if staged.exists() and os.path.samefile(backup, installed):
                    backup.unlink()  # The install itself failed before the swap.
                else:
                    os.replace(backup, installed)
                del receipt["backup"]
                receipt["status"] = "rolled_back"
                raise
            receipt.update(status="upgraded", phase="complete")
    finally:
        os.close(lock)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--fixture-root", type=Path, required=True)
    parser.add_argument("--expected-version", required=True)
    parser.add_argument("--expected-commit", required=True)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--apply", action="store_true")
    mode.add_argument("--dry-run", action="store_true")
    args = parser.parse_args(argv)
    receipt = {"status": "rejected", "phase": "preflight"}
    try:
        drill(args, receipt)
    except (Exception, KeyboardInterrupt) as error:
        receipt["error"] = type(error).__name__
    print(json.dumps(receipt, sort_keys=True))
    return int("error" in receipt)


if __name__ == "__main__":
    sys.exit(main())
