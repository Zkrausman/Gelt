#!/usr/bin/env python3
"""Generate or verify a v1 graph seal after auditing this checkout's Go declarations."""
import argparse
import importlib.util
import os
from pathlib import Path
import stat
import subprocess
import sys


if __package__:
    from . import binary_slimming_audit as audit
else:
    # Load the sibling under python3 -IS without searching the input directory.
    sys.dont_write_bytecode = True
    source = Path(__file__).resolve().with_name("binary_slimming_audit.py")
    spec = importlib.util.spec_from_file_location("binary_slimming_audit", source)
    audit = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(audit)


def current_seal():
    # The pre-FLEET-928 audit emitted the same v1 schema without a declaration
    # scan. Its receipt alone cannot establish that the current sources pass.
    audit.require(callable(getattr(audit, "check_symbols", None)), "declaration audit unavailable")
    return audit.seal()


def verify(folder):
    """Match the complete canonical envelope, including the freshly computed SHA-256."""
    path = Path(folder).absolute()
    audit.require(folder and ".." not in path.parts and "holdout" not in str(path).lower(),
                  "invalid input path")
    expected = current_seal()
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    directory = os.open("/", flags)
    try:
        for part in path.parts[1:]:
            child = os.open(part, flags, dir_fd=directory)
            os.close(directory)
            directory = child
        fd = os.open(audit.FILENAME, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
                     dir_fd=directory)
        with os.fdopen(fd, "rb") as stream:
            info = os.fstat(fd)
            audit.require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1, "invalid seal file")
            # No parsing of untrusted JSON. Duplicate keys, suffixes and even
            # correctly rehashed receipts from another graph must all fail.
            audit.require(stream.read(len(expected) + 1) == expected, "seal mismatch")
    finally:
        os.close(directory)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--out-dir", help="create " + audit.FILENAME + " in an existing directory")
    mode.add_argument("--verify-dir", help="verify " + audit.FILENAME + " in an existing directory")
    args = parser.parse_args(argv)
    try:
        if args.verify_dir is not None:
            verify(args.verify_dir)
        elif args.out_dir is not None:
            audit.require(args.out_dir, "missing output directory")
            audit.publish(args.out_dir, current_seal())
        else:
            sys.stdout.buffer.write(current_seal())
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError):
        print("Binary slimming seal failed", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
