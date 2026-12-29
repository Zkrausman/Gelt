#!/usr/bin/env python3
"""Seal a frozen shadow generation or stage independently pinned Packet #2 evidence."""
import argparse
from contextlib import ExitStack
from datetime import timezone
import hashlib
import importlib.util
import os
from pathlib import Path
import re
import sys

# As in the readers, support -IS without searching caller-controlled directories.
sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location(
    "decision_packet2", Path(__file__).resolve().parents[1]/"paper"/"decision_packet2.py")
packet = importlib.util.module_from_spec(spec)
spec.loader.exec_module(packet)
stage = packet.stage
require = stage.require
MANIFEST = "bundle_manifest.json"
DIRECTORY = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
CLOCK = Path("options-audit/observed-at.txt")


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def checked_path(path):
    path = stage.safe(path)
    require(path.anchor == "/" and path.name and all(
        part.lower() not in {"current", ".ssh", ".aws", ".gnupg", "credentials", "secrets"}
        for part in path.parts), "restricted_path")
    return path


def check_keys(value):
    # Never propagate credential fields smuggled into extensible receipts.
    if isinstance(value, dict):
        for key, child in value.items():
            name = re.sub("[^a-z0-9]", "", key.lower())
            require(not name.endswith(("apikey", "apikeyid", "accesskey", "accesskeyid",
                                       "secret", "secretkey", "password",
                                       "credential", "credentials", "token", "privatekey",
                                       "authorization")), "credential_field")
            check_keys(child)
    elif isinstance(value, list):
        for child in value:
            check_keys(child)


class Frozen:
    """Remember identities and content before writing anything, then reread by name."""

    def __init__(self, root):
        self.root = root
        self.evidence = stage.Evidence()
        self.evidence.directory(root)
        self.files = {}

    @staticmethod
    def fingerprint(info, raw):
        return dict(st_dev=info.st_dev, st_ino=info.st_ino, st_mtime_ns=info.st_mtime_ns,
                    st_size=info.st_size, sha256=sha(raw))

    def include(self, name, limit, decoder=stage.decode):
        path = self.root/name
        for folder in reversed(name.parents):
            parent = self.root/folder
            if parent not in self.evidence.seen:
                self.evidence.directory(parent)
        raw = self.evidence.read(path, limit)
        info = self.evidence.seen[path]
        if name != CLOCK:
            doc = decoder(raw)
            require(isinstance(doc, dict), "invalid_object")
            check_keys(doc)
        self.files[name] = self.fingerprint(info, raw)
        return raw

    def read(self, name):
        record = self.files[name]
        raw = self.evidence.read(self.root/name, record["st_size"])
        require(sha(raw) == record["sha256"], "source_changed")
        return raw

    def verify(self, destination, seal):
        after, copied = stage.Evidence(), stage.Evidence()
        copied.directory(destination)
        for name, record in self.files.items():
            original = self.root/name
            raw = after.read(original, record["st_size"])
            require(self.fingerprint(after.seen[original], raw) == record, "source_changed")
            if name != seal:
                path = destination/name
                require(copied.read(path, len(raw)) == raw and
                        copied.seen[path].st_mtime_ns == record["st_mtime_ns"], "copy_changed")
        copied.verify()
        after.verify()
        self.evidence.verify()


def shadow_inputs(source, stamp):
    now = packet.utc(stamp).replace(tzinfo=timezone.utc)
    close = stage.seconds(now.replace(hour=0, minute=0, second=0))
    folder = Path("state/forward")/f"close-{close}"
    for name in ("fleet.export.json", "snapshot.json", "routes.json"):
        source.include(folder/name, 16 << 20)
    for name in stage.health.BARBELL_NAMES + stage.audit.CAPPED_NAMES:
        source.include(Path("barbell-forward")/name, 512 << 10)
    for name in ("barbell.lifecycle.json", stage.audit.CAPPED_REPORT):
        source.include(Path("barbell-lifecycle")/name, 64 << 10)
    for _, name, limit in stage.audit.PUBLICATIONS:
        source.include(Path("options-audit")/name, limit)

    # Validate the entire clock before using any component as a filename.
    # The ledger selects the latest capture, but the reader needs all of them.
    clock = source.read(CLOCK)
    require(len(stage.audit.latest_sessions(clock)) >= 2, "missing_sessions")
    remaining = 128 << 20
    for line in clock.decode("ascii").splitlines():
        name, _ = line.split("=")
        raw = source.include(Path("options-snapshots")/name, min(8 << 20, remaining))
        require(sha(raw)+".json" == name, "capture_changed")
        remaining -= len(raw)
    manifest = dict(schema="gelt.shadow.bundle.v1", as_of_utc=stamp,
                    files={str(k): v for k, v in source.files.items()})
    return now, stage.canonical(manifest)+b"\n"


def packet_inputs(source, pin):
    require(re.fullmatch("[0-9a-f]{64}", pin), "missing_pin")
    raw = source.include(Path(packet.MANIFEST), 64 << 10, packet.decode)
    require(sha(raw) == pin, "wrong_pin")
    doc = packet.decode(raw)
    packet.manifest(doc)
    for role, name in packet.FILES.items():
        report = source.include(Path(name), 4 << 20 if role == "drag" else 64 << 10, packet.decode)
        require(sha(report) == doc["sha256"][name], "unbound_report")
    require(packet.evaluate(source.root, pin)["verdict"] == "PASS", "packet_hold")
    return raw


class Output:
    """Create a new private tree. Keep directory descriptors pinned through sealing."""

    def __init__(self, stack, path):
        self.stack = stack
        self.path = path
        self.folders = {}
        parent = stack.enter_context(stage.health.publication_directory(path.parent))
        stage.private(os.fstat(parent), True)
        self.parent = self.open_dir(parent, ".")
        self.mkdir(Path("."))

    def open_dir(self, parent, leaf):
        fd = os.open(leaf, DIRECTORY, dir_fd=parent)
        self.stack.callback(os.close, fd)
        stage.private(os.fstat(fd), True)
        return fd

    def mkdir(self, folder):
        if folder not in self.folders:
            if folder == Path("."):
                parent, leaf = self.parent, self.path.name
            else:
                parent, leaf = self.mkdir(folder.parent), folder.name
            os.mkdir(leaf, 0o700, dir_fd=parent)
            self.folders[folder] = self.open_dir(parent, leaf)
            os.fsync(parent)
        return self.folders[folder]

    def check_tree(self, expected):
        for folder, fd in self.folders.items():
            with stage.health.publication_directory(self.path/folder) as current:
                require(os.path.samestat(os.fstat(fd), os.fstat(current)), "changed_directory")
            stage.private(os.fstat(fd), True)
            require(set(os.listdir(fd)) == {p.name for p in expected if p.parent == folder},
                    "unexpected_output")

    def write(self, name, raw, mtime=None, before_publish=None):
        fd = self.mkdir(name.parent)
        tmp = ".seal-"+os.urandom(12).hex()
        handle = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                         0o600, dir_fd=fd)
        try:
            with os.fdopen(handle, "wb") as stream:
                os.fchmod(handle, 0o600)
                stream.write(raw)
                stream.flush()
                if mtime is not None:
                    os.utime(handle, ns=(mtime, mtime))
                os.fsync(handle)
                info = os.fstat(handle)
            stage.private(info)
            require(stage.health.bounded(Path(tmp), len(raw), dir_fd=fd, expected=info) == raw,
                    "write_failed")
            if before_publish:
                before_publish(Path(tmp))
                require(stage.health.same_publication(
                    info, os.stat(tmp, dir_fd=fd, follow_symlinks=False)), "seal_changed")
            os.rename(tmp, name.name, src_dir_fd=fd, dst_dir_fd=fd)
            try:
                os.fsync(fd)
            except OSError:
                stage.discard(fd, name.name)
                raise
        finally:
            stage.discard(fd, tmp)


def export(args):
    root = checked_path(args.shadow_root or args.packet2_dir)
    out = checked_path(args.out_dir)
    require(root != out and root not in out.parents and out not in root.parents, "overlap")
    source = Frozen(root)
    if args.shadow_root:
        require(args.as_of_utc and args.manifest_sha256 is None, "shadow_arguments")
        now, raw = shadow_inputs(source, args.as_of_utc)
        seal = Path(MANIFEST)
    else:
        require(args.manifest_sha256 and args.as_of_utc is None, "packet_arguments")
        raw = packet_inputs(source, args.manifest_sha256)
        seal = Path(packet.MANIFEST)
    source.evidence.verify()

    with ExitStack() as stack:
        bundle = Output(stack, out)
        for name, record in source.files.items():
            if name != seal:
                bundle.write(name, source.read(name), record["st_mtime_ns"])
        if args.shadow_root:
            require(stage.evaluate(out, now=now)["verdict"] == "READINESS_PASS", "readiness_hold")

        def verify(tmp):
            entries = (set(source.files) | set(bundle.folders)) - {Path("."), seal}
            bundle.check_tree(entries | {tmp})
            source.verify(out, seal)
            bundle.check_tree(entries | {tmp})

        bundle.write(seal, raw, source.files.get(seal, {}).get("st_mtime_ns"), verify)
    return dict(manifest=str(seal), sha256=sha(raw), files=len(source.files.keys()-{seal}))


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--shadow-root", type=Path)
    source.add_argument("--packet2-dir", type=Path)
    parser.add_argument("--as-of-utc")
    parser.add_argument("--manifest-sha256")
    parser.add_argument("--out-dir", type=Path, required=True)
    args = parser.parse_args(argv)
    try:
        result = export(args)
    except stage.ERRORS:
        print("Evidence export refused", file=sys.stderr)
        return 1
    print(stage.canonical(result).decode())
    return 0


if __name__ == "__main__":
    sys.exit(main())
