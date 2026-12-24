"""Run once in an explicitly provisioned local campaign. Never publish."""
import argparse
from fcntl import flock, LOCK_EX, LOCK_NB
import os
from pathlib import Path
import stat
import sys

from research.factory import __main__ as factory
from research.factory.generator import intake
from research.factory.ledger import decode, digest, encode, identity
from research.factory.projection import header, read
from .researcher import Rejected, brief, local, require, validate


def persist(path, raw):
    with path.open("xb") as stream:
        stream.write(raw)
        stream.flush()
        os.fsync(stream.fileno())


def handoff(args, request, meta):
    # Never select history via a run ID, output directory or input filename.
    root = Path.home() / ".local/state/gelt/agent_discover"
    require(args.state.absolute() == root and root.resolve() == root
            and not root.is_relative_to(args.lake.resolve()), "invalid campaign directory")
    fd = os.open(root, os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY)
    try:
        flock(fd, LOCK_EX | LOCK_NB)
        info = os.fstat(fd)
        require(info.st_uid == os.getuid() and stat.S_IMODE(info.st_mode) == 0o700,
                "expected private campaign directory")
        require(not os.listdir(fd), "campaign already reserved or incomplete")
        response = local(request) if args.local else decode(read(args.response, 262144))
        raw = validate(response, request)
        proposals = root / "proposals.jsonl"
        persist(proposals, raw)
        candidates, missing, trials = intake(proposals, None, 8)
        family = identity(sorted(c["sha256"] for c in candidates) +
                          sorted(identity(m) for m in missing))
        sealed = {k: meta[k] for k in ("source_sha256", "timeframe", "end", "holdout_end")}
        registration = dict(schema="gelt.discovery.v1", brief_sha256=identity(request),
                            projection=args.manifest_sha256, proposals_sha256=digest(raw),
                            family=family, trials=trials, holdout=identity(sealed),
                            adapter="local" if args.local else "offline-response")
        persist(root / "registration.json", encode(registration))
        os.fsync(fd)
        # Use the actual factory parser and run path, in process. No agent
        # controls a flag, a path or a command. The manifest path stays inert.
        argv = ["run", "--lake", args.lake, "--manifest-sha256", args.manifest_sha256,
                "--proposals", proposals, "--ledger", root / "factory.jsonl",
                "--out-manifests", root / "inactive", "--max-candidates", trials]
        result = factory.run(factory.arguments(list(map(str, argv))))
        require(result["family_sha256"] == family and result["status"] == "NOT_QUALIFIED"
                and result["emitted"] == 0 and not (root / "inactive").exists(),
                "unexpected factory response")
        os.fsync(fd)
        return dict(registration=registration, **result)
    finally:
        os.close(fd)


def main(argv=None):
    argv = sys.argv[1:] if argv is None else argv
    if any(arg.partition("=")[0] == "--ingest-digest" for arg in argv):
        from .digest_pipeline import ingest
        return ingest(argv)
    parser = argparse.ArgumentParser(
        allow_abbrev=False,
        epilog="Offline queue only: --ingest-digest [FILE] --out ABSOLUTE_WINDOW (default stdin).")
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("brief", "run"):
        cmd = commands.add_parser(name, allow_abbrev=False)
        cmd.add_argument("--lake", type=Path, required=True)
        cmd.add_argument("--manifest-sha256", required=True)
        cmd.add_argument("--evidence", type=Path, required=True)
        cmd.add_argument("--evidence-sha256", required=True)
    run = commands.choices["run"]
    run.add_argument("--state", type=Path, required=True)
    source = run.add_mutually_exclusive_group(required=True)
    source.add_argument("--local", action="store_true")
    source.add_argument("--response", type=Path)
    args = parser.parse_args(argv)
    try:
        meta = header(args.lake, args.manifest_sha256, "coinbase")
        request = brief(args.evidence, args.evidence_sha256, meta, args.manifest_sha256)
        if args.command == "brief":
            print(encode(request).decode().rstrip())
            return 0
        result = handoff(args, request, meta)
    except factory.BAD as error:
        # Never echo untrusted content or private input paths.
        reason = type(error).__name__
        if isinstance(error, Rejected) or str(error) == "PREPARTITIONED_TRAIN_VAL_REQUIRED":
            reason = str(error)
        result = dict(status="NOT_QUALIFIED", screening="BLOCKED", emitted=0, reason=reason)
    print(encode(result).decode().rstrip())
    return 0 if result["screening"] == "RETROSPECTIVE_TRAIN_VAL_ONLY" else 2


if __name__ == "__main__":
    sys.exit(main())
