"""Bounded, offline card intake. One private output directory per window."""
import argparse
from contextlib import contextmanager
from fcntl import LOCK_EX, LOCK_NB, flock
import os
from pathlib import Path
import stat
import sys

from research.factory import generator
from research.factory.ledger import decode, digest, encode, identity
from research.factory.projection import read
from . import intake_cards, manifest_bridge

LIMIT = intake_cards.LIMIT
SAFETY = dict(status="NOT_QUALIFIED", holdout_materialized=False,
              tier3_locked=True, emitted=0)
DIRECTORY = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW


def prepare(raw):
    """Keep unrepresentable rules in the trial set with explicit blockers."""
    if len(raw) > LIMIT:
        raise ValueError("oversized digest")
    cards = decode(raw)
    manifests = {}
    if type(cards) is dict:
        if cards.keys() == {"cards", "manifests"}:
            manifests = manifest_bridge.manifest_files(cards["manifests"])
        elif cards.keys() != {"cards"}:
            raise ValueError("invalid digest envelope")
        cards = cards["cards"]
    if type(cards) is not list or not 1 <= len(cards) <= 3:
        raise ValueError("expected one to three cards")

    tested = intake_cards.ledger_signatures()
    batch = {}
    for card in cards:
        proposal, missing = intake_cards.validate(card, tested)
        key = identity(proposal["packet"])
        if key in batch:
            raise ValueError("duplicate packet")
        if missing:
            # This includes etf_universe even for a known crypto primitive.
            proposal["requires"] = missing
        evidence = {k: card[k] for k in ("asset_class", "as_of", "entry_cents",
                                         "turnover_year", "gross_bps", "net_bps_2x")}
        batch[key] = (proposal, dict(evidence, packet_sha256=key))

    ids = sorted(batch)
    proposals, evidence = zip(*(batch[key] for key in ids))
    # Replay configurations are explicit comparators, never factory trials.
    # Bind them to the queue identity without changing legacy window bytes.
    pins = {}
    if manifests:
        pins["manifests"] = {name: digest(raw) for name, raw in manifests.items()}
    queue = encode(dict(SAFETY, schema="gelt.digest.v1", proposals=proposals,
                        evidence=evidence, **pins))
    receipt = dict(SAFETY, proposals_sha256=digest(queue), proposal_ids=ids,
                   cards=len(ids), missing=sum("requires" in p for p in proposals),
                   factory_input_sha256=None, **pins)
    files = {"proposals.json": queue, **manifests}
    # The existing factory accepts 3..8 JSONL rows only. Never pad, merge
    # windows or discard missing primitives to manufacture an eligible batch.
    if len(ids) == 3:
        lines = b"".join(map(encode, proposals))
        files["proposals.jsonl"] = lines
        receipt["factory_input_sha256"] = digest(lines)
    files["receipt.json"] = encode(receipt)
    return files, receipt


@contextmanager
def window(path):
    """Pin every component before creating or opening the output leaf."""
    if not path.is_absolute() or not path.name or ".." in path.parts:
        raise ValueError("expected absolute output directory")
    fd = os.open("/", DIRECTORY)
    try:
        for part in path.parts[1:-1]:
            child = os.open(part, DIRECTORY, dir_fd=fd)
            os.close(fd)
            fd = child
        try:
            os.mkdir(path.name, 0o700, dir_fd=fd)
            os.fsync(fd)
        except FileExistsError:
            pass
        child = os.open(path.name, DIRECTORY, dir_fd=fd)
        os.close(fd)
        fd = child
        info = os.fstat(fd)
        if info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o700:
            raise ValueError("expected private window")
        flock(fd, LOCK_EX | LOCK_NB)
        with os.scandir(fd) as entries:
            if next(entries, None) is not None:
                raise ValueError("window already used")
        yield fd
    finally:
        os.close(fd)


def publish(path, raw):
    files, receipt = prepare(raw)
    with window(path) as root:
        # A crash can leave a non-published staging directory. Never
        # overwrite or automatically retry a window in that state.
        os.mkdir(".pending", 0o700, dir_fd=root)
        stage = os.open(".pending", DIRECTORY, dir_fd=root)
        try:
            for name, data in files.items():
                flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW
                with os.fdopen(os.open(name, flags, 0o600, dir_fd=stage), "wb") as stream:
                    os.fchmod(stream.fileno(), 0o600)
                    stream.write(data)
                    stream.flush()
                    os.fsync(stream.fileno())
            if "proposals.jsonl" in files:
                # Check the real parser without loading a lake or registering
                # an experiment. Anchor the path to the locked staging inode.
                source = Path("/proc/self/fd") / str(stage) / "proposals.jsonl"
                candidates, gaps, count = generator.intake(source, None, 3)
                if count != 3 or len(gaps) != receipt["missing"] or len(candidates) + len(gaps) != count:
                    raise ValueError("factory intake mismatch")
            os.fsync(stage)
        finally:
            os.close(stage)
        os.rename(".pending", receipt["proposals_sha256"], src_dir_fd=root, dst_dir_fd=root)
        os.fsync(root)
    return receipt


class DigestParser(argparse.ArgumentParser):
    def error(self, message):
        # Argument text and input paths can be private.
        raise ValueError("invalid digest arguments")


def ingest(argv):
    parser = DigestParser(allow_abbrev=False, description=__doc__)
    parser.add_argument("--ingest-digest", nargs="?", const="-", required=True,
                        action="append", metavar="FILE", help="read one JSON digest (default stdin)")
    parser.add_argument("--out", type=Path, required=True, action="append",
                        help="absolute, empty private window directory")
    try:
        args = parser.parse_args(argv)
        if len(args.ingest_digest) != 1 or len(args.out) != 1:
            raise ValueError("duplicate flags")
        source = args.ingest_digest[0]
        raw = sys.stdin.buffer.read(LIMIT + 1) if source == "-" else read(Path(source), LIMIT)
        result = publish(args.out[0], raw)
    except (ValueError, TypeError, OSError, RecursionError, ArithmeticError, KeyError):
        print(encode(dict(SAFETY, screening="BLOCKED", reason="INVALID_DIGEST_OR_WINDOW")).decode().rstrip())
        return 2
    print(encode(result).decode().rstrip())
    return 0
