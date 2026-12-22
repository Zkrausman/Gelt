#!/usr/bin/env bash
set -euo pipefail
umask 077
exec python3 -IS - "$@" <<'PY'
"""Offline directory archives. Never interpret a path from SHA256SUMS."""
import argparse
import ctypes
import hashlib
import os
from pathlib import Path
import shutil
import sqlite3
import stat
import sys
import tempfile


def require(condition, message):
    if not condition:
        raise ValueError(message)


def local(path):
    require(".." not in path.parts and not any(p.is_symlink() for p in
            (path, *path.parents)), "unsafe path")
    return path.resolve(strict=True)


def regular(path):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1, "unsafe file")


def inventory(root):
    require(stat.S_ISDIR(root.lstat().st_mode), "expected directory")
    files = []
    for path in sorted(root.iterdir()):
        require(not any(c in path.name for c in "\r\n\\"), "unsafe name")
        if stat.S_ISDIR(path.lstat().st_mode):
            files.extend(inventory(path))
        else:
            regular(path)
            require(path.suffix.lower() in {".json", ".jsonl", ".ledger", ".db",
                                            ".sqlite", ".sqlite3"}, "unexpected file or SQLite sidecar")
            files.append(path)
    require(files, "empty directory")
    return files


def scan(root, target=None):
    lines = []
    for path in inventory(root):
        name = path.relative_to(root)
        if path.suffix.lower() in {".db", ".sqlite", ".sqlite3"}:
            require(path.stat().st_size > 0, "empty database")
            db = sqlite3.connect(path.as_uri() + "?mode=ro&immutable=1", uri=True)
            try:
                require(db.execute("PRAGMA integrity_check").fetchall() == [("ok",)],
                        "database integrity failure")
            finally:
                db.close()
        with path.open("rb") as stream:
            digest = hashlib.file_digest(stream, "sha256").hexdigest()
        lines.append(f"{digest}  {name}\n")
        if target is not None:
            out = target / name
            out.parent.mkdir(parents=True, exist_ok=True)
            with path.open("rb") as src, out.open("xb") as dst:
                shutil.copyfileobj(src, dst)
    return "".join(lines).encode()


def verify(archive):
    require({p.name for p in archive.iterdir()} == {"data", "SHA256SUMS"},
            "invalid archive layout")
    sums = archive / "SHA256SUMS"
    regular(sums)
    expected = scan(archive / "data")
    require(sums.read_bytes() == expected, "checksum mismatch")
    return expected


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--dry-run", action="store_true")
    commands = parser.add_subparsers(required=True, dest="command")
    backup = commands.add_parser("backup")
    backup.add_argument("source", type=Path)
    backup.add_argument("archive", type=Path)
    for name in ("verify", "drill"):
        commands.add_parser(name).add_argument("archive", type=Path)
    args = parser.parse_args()
    if args.command == "backup":
        src = local(args.source)
        parent = local(args.archive.parent)
        dest = parent / args.archive.name
        require(src != parent and src not in parent.parents and not os.path.lexists(dest),
                "need a new archive outside source")
        if args.dry_run:
            scan(src)
        else:
            with tempfile.TemporaryDirectory(dir=parent) as tmp:
                stage = Path(tmp) / "archive"
                stage.mkdir()
                (stage / "SHA256SUMS").write_bytes(scan(src, stage / "data"))
                verify(stage)
                # Linux renameat2 with RENAME_NOREPLACE, including empty destinations.
                rename = ctypes.CDLL(None, use_errno=True).renameat2
                if rename(-100, os.fsencode(stage), -100, os.fsencode(dest), 1):
                    raise OSError(ctypes.get_errno(), "cannot publish archive")
    else:
        archive = local(args.archive)
        expected = verify(archive)
        if args.command == "drill" and not args.dry_run:
            with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
                restored = Path(tmp)
                scan(archive / "data", restored)
                require(scan(restored) == expected, "restore mismatch")
    print(args.command, "dry-run OK" if args.dry_run else "OK")


try:
    main()
except (ValueError, OSError, sqlite3.Error, RecursionError, AttributeError) as error:
    sys.exit(f"fleet archive failed: {error}")
PY
