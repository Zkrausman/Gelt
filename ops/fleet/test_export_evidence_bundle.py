"""Exercise the offline exporter and both readers on disposable synthetic data."""
from contextlib import redirect_stderr, redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import socket
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import export_evidence_bundle as bundle
from ops.fleet import test_stage2_readiness as fixtures

# The sibling test helpers normally run under discovery with ops/paper on sys.path.
with patch.dict(sys.modules, decision_packet2=bundle.packet):
    from ops.paper import test_decision_packet2 as reports


STAMP = "2025-07-03T00:15:00Z"
# Run the original __main__ with only the wall clock fixed to the receipt time.
FROZEN_CLI = """
import datetime, runpy, sys
class Clock(datetime.datetime):
    @classmethod
    def now(cls, tz=None):
        return cls.fromisoformat(stamp).astimezone(tz)
stamp = sys.argv.pop(1)
sys.argv.pop(0)
datetime.datetime = Clock
runpy.run_path(sys.argv[0], run_name="__main__")
"""


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def tree(root):
    return {p.relative_to(root): (p.read_bytes(), p.stat().st_mtime_ns)
            for p in root.rglob("*") if p.is_file()}


class Export(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.src = self.base/"source"
        self.dst = self.base/"bundle"
        self.src.mkdir(mode=0o700)
        self.daily = fixtures.make_daily(self.src)
        fixtures.make_books(self.src)
        fixtures.make_options(self.src)
        self.audit = self.src/"options-audit"
        self.clock = self.audit/"observed-at.txt"
        self.captures = self.src/"options-snapshots"
        self.fleet = self.daily/"fleet.export.json"

    def add_intraday(self):
        # This earlier capture is absent from the ledger's latest-per-day digest.
        raw = (self.captures/self.clock.read_text().split("=")[0]).read_bytes()
        raw = raw.replace(b"19:45:00", b"18:45:00")
        path = self.captures/(fixtures.sha(raw)+".json")
        fixtures.write(path, raw)
        fixtures.write(self.clock, f"{path.name}=2025-07-01T18:45:01Z\n".encode()+self.clock.read_bytes())
        audit = self.audit/"options.audit.json"
        doc = json.loads(audit.read_bytes())
        for row in (doc["aggregate"], doc["roots"]["SPY"]):
            row.update(captures=3, quotes=6, debit_candidates=3, eligible_debit_pairs=3)
        fixtures.write(audit, fixtures.encoded(doc)+b"\n")
        nanos = fixtures.brief.seconds(fixtures.NOW)*10**9 - 123
        for file in (audit, self.clock):
            os.utime(file, ns=(nanos, nanos))
        return path

    def cli(self, *args, success=True):
        result = subprocess.run([sys.executable, "-IS", *args], env={}, cwd=self.base,
                                capture_output=True, timeout=10)
        self.assertEqual(result.returncode, 0 if success else 1, (result.stdout, result.stderr))
        if success:
            self.assertEqual(result.stderr, b"")
            return json.loads(result.stdout)
        self.assertEqual(result.stdout, b"")
        self.assertEqual(result.stderr, b"Evidence export refused\n")
        for seal in (bundle.MANIFEST, bundle.packet.MANIFEST):
            self.assertFalse((self.dst/seal).exists())

    def args(self, out=None):
        return ["--shadow-root", str(self.src), "--as-of-utc", STAMP, "--out-dir", str(out or self.dst)]

    def shadow(self, out=None, success=True):
        return self.cli(bundle.__file__, *self.args(out), success=success)

    def test_exact_tree_reproducible_and_readable(self):
        self.add_intraday()
        expected = tree(self.src)
        self.assertEqual(len(expected), 15)
        (self.daily.parent/"current").symlink_to("does-not-exist")
        (self.src/".env").write_text("excluded fixture")
        os.mkfifo(self.captures/"unreferenced")
        other = self.base/"repeat"
        receipt = self.shadow()
        self.assertEqual(receipt, self.shadow(other))
        seal = self.dst/bundle.MANIFEST
        self.assertEqual(receipt, dict(manifest=seal.name, files=15, sha256=digest(seal)))
        self.assertEqual(seal.read_bytes(), (other/seal.name).read_bytes())
        doc = json.loads(seal.read_bytes())
        self.assertEqual(doc["as_of_utc"], STAMP)
        self.assertEqual(set(doc["files"]), set(map(str, expected)))
        for name, record in doc["files"].items():
            info = (self.src/name).stat()
            self.assertEqual(record, dict(st_dev=info.st_dev, st_ino=info.st_ino,
                st_mtime_ns=info.st_mtime_ns, st_size=info.st_size, sha256=digest(self.src/name)))
        for folder in (self.dst, other):
            actual = tree(folder)
            del actual[Path(seal.name)]
            self.assertEqual(actual, expected)
            for p in [folder, *folder.rglob("*")]:
                self.assertFalse(p.is_symlink())
                self.assertEqual(stat.S_IMODE(p.stat().st_mode), 0o700 if p.is_dir() else 0o600)
        self.assertFalse((self.dst/"options-snapshots/unreferenced").exists())
        report = self.cli("-c", FROZEN_CLI, STAMP, fixtures.brief.__file__, "--shadow-root", self.dst)
        self.assertEqual(report["verdict"], "READINESS_PASS")
        self.assertTrue(report["options_audit_health"])
        self.assertEqual(report["options"]["live_allocated"], "0.00")

    def test_variable_inventory_and_offline(self):
        before = tree(self.src)
        with patch("socket.socket", side_effect=AssertionError), patch.object(Path, "home", side_effect=AssertionError), \
                patch("subprocess.run", side_effect=AssertionError):
            with redirect_stdout(io.StringIO()):
                self.assertEqual(bundle.main(self.args()), 0)
        self.assertEqual(tree(self.src), before)
        self.assertEqual(len(json.loads((self.dst/bundle.MANIFEST).read_bytes())["files"]), 14)

    def test_missing_superseded_capture_or_bad_digest(self):
        path = self.add_intraday()
        path.unlink()
        self.shadow(success=False)
        fixtures.write(path, b'{"quotes":[]}')
        self.shadow(success=False)

    def test_unsafe_inputs(self):
        raw = self.fleet.read_bytes()
        self.fleet.unlink()
        self.shadow(success=False)
        other = self.base/"other"
        fixtures.write(other, raw)
        self.fleet.symlink_to(other)
        self.shadow(success=False)
        self.fleet.unlink()
        os.link(other, self.fleet)
        self.shadow(success=False)
        self.fleet.unlink()
        os.mkfifo(self.fleet, 0o600)
        self.shadow(success=False)
        self.fleet.unlink()
        with socket.socket(socket.AF_UNIX) as sock:
            # Avoid the Unix socket path limit under a deep temporary root.
            leaf = self.base/"s"
            sock.bind(str(leaf))
            leaf.rename(self.fleet)
            self.shadow(success=False)
        self.fleet.unlink()
        fixtures.write(self.fleet, raw)
        self.fleet.chmod(0o640)
        self.shadow(success=False)
        self.fleet.chmod(0o600)
        self.daily.parent.chmod(0o755)
        self.shadow(success=False)
        self.daily.parent.chmod(0o700)
        self.daily.rename(self.base/"saved")
        self.daily.symlink_to(self.base/"saved")
        self.shadow(success=False)

    def test_paths_and_existing_output(self):
        alias = self.base/"alias"
        alias.symlink_to(self.base)
        self.shadow(alias/"bundle", success=False)
        self.shadow(self.src/"inside", success=False)
        self.shadow(self.base/"current", success=False)
        self.dst.mkdir(mode=0o700)
        fixtures.write(self.dst/"keep", b"unchanged")
        self.shadow(success=False)
        self.assertEqual((self.dst/"keep").read_bytes(), b"unchanged")

    def test_invalid_json_and_wire_types(self):
        raw = self.fleet.read_bytes()
        for bad in (b"", raw[:-1], b"\xff", b'{"a":{"x":1,"x":2}}',
                    b'{"a":NaN}', b'{"a":Infinity}', b'{"a":-Infinity}',
                    b'{"APCA-API-SECRET-KEY":"dummy",'+raw[1:]):
            with self.subTest(bad=bad[:18]):
                fixtures.write(self.fleet, bad)
                self.shadow(success=False)
                self.assertFalse(self.dst.exists())
        fixtures.write(self.fleet, raw.replace(b'"Cash":"9"', b'"Cash":9.0'))
        self.shadow(success=False)

    def test_nested_access_credentials_refused_before_copy(self):
        original = self.fleet.read_bytes()
        for name in ("AWS_SECRET_ACCESS_KEY", "AWS_ACCESS_KEY_ID", "secretAccessKey", "access-key-id"):
            with self.subTest(name=name):
                data = json.loads(original)
                data["Source"][name] = "dummy"
                fixtures.write(self.fleet, fixtures.encoded(data))
                self.shadow(success=False)
                self.assertFalse(self.dst.exists())

    def test_invalid_clock_and_stale_ledger(self):
        raw = self.clock.read_bytes()
        for bad in (b"../oops.json=2025-07-02T19:45:01Z\n", raw+raw, raw[:-3]):
            fixtures.write(self.clock, bad)
            self.shadow(success=False)
        fixtures.write(self.clock, raw)
        os.utime(self.audit/"options.ledger.json", (1, 1))
        self.shadow(success=False)

    def test_mid_copy_mutation_even_with_restored_mtime(self):
        original = bundle.Output.write
        info = self.fleet.stat()

        def change(output, name, *args):
            original(output, name, *args)
            if name.name == "routes.json":
                self.fleet.write_bytes(self.fleet.read_bytes().replace(b"synthetic", b"modified!"))
                os.utime(self.fleet, ns=(info.st_atime_ns, info.st_mtime_ns))

        with patch.object(bundle.Output, "write", change), redirect_stderr(io.StringIO()):
            self.assertEqual(bundle.main(self.args()), 1)
        self.assertEqual(self.fleet.stat().st_size, info.st_size)
        self.assertFalse((self.dst/bundle.MANIFEST).exists())
        self.assertFalse(list(self.dst.rglob(".seal-*")))

    def test_replaced_with_identical_bytes(self):
        original = bundle.Frozen.verify
        new = self.base/"replacement"
        fixtures.write(new, self.fleet.read_bytes())
        os.utime(new, ns=(self.fleet.stat().st_mtime_ns,)*2)

        def change(source, destination, seal):
            new.replace(self.fleet)
            original(source, destination, seal)

        with patch.object(bundle.Frozen, "verify", change), redirect_stderr(io.StringIO()):
            self.assertEqual(bundle.main(self.args()), 1)
        self.assertFalse((self.dst/bundle.MANIFEST).exists())

    def test_manifest_sync_failure(self):
        original = os.fsync
        seal = self.dst/bundle.MANIFEST
        synced = []

        def fail(fd):
            if seal.exists():
                synced.append(seal.read_bytes())
                raise OSError("synthetic sync failure")
            original(fd)

        with patch.object(os, "fsync", fail), redirect_stderr(io.StringIO()):
            self.assertEqual(bundle.main(self.args()), 1)
        self.assertEqual(len(synced), 1)
        self.assertFalse(seal.exists())
        self.assertFalse(list(self.dst.rglob(".seal-*")))

    def test_destination_mutation_before_seal(self):
        original = bundle.Frozen.verify

        def change(source, destination, seal):
            (destination/self.fleet.relative_to(self.src)).write_bytes(b"{}")
            original(source, destination, seal)

        with patch.object(bundle.Frozen, "verify", change), redirect_stderr(io.StringIO()):
            self.assertEqual(bundle.main(self.args()), 1)
        self.assertFalse((self.dst/bundle.MANIFEST).exists())

    def test_packet_reader_and_independent_pin(self):
        sample = reports.Packet()
        self.addCleanup(sample.doCleanups)
        sample.setUp()
        args = [bundle.__file__, "--packet2-dir", sample.root, "--out-dir", self.dst, "--manifest-sha256"]
        self.cli(*args, "0"*64, success=False)
        self.assertFalse(self.dst.exists())
        report = self.cli(*args, sample.pin)
        self.assertEqual(report, dict(files=4, manifest="packet2-manifest.json", sha256=sample.pin))
        self.assertEqual(tree(self.dst), tree(sample.root))
        self.assertEqual({p.name for p in self.dst.iterdir()},
                         {bundle.packet.MANIFEST, *bundle.packet.FILES.values()})
        result = self.cli(bundle.packet.__file__, "--evidence-dir", self.dst,
                          "--out-dir", sample.out, "--manifest-sha256", sample.pin)
        self.assertEqual(result["verdict"], "PASS")
        self.assertFalse(result["activation"])
        self.assertEqual(result["signoff"]["status"], "UNSIGNED")

    def test_packet_input_change_and_extra_report(self):
        sample = reports.Packet()
        self.addCleanup(sample.doCleanups)
        sample.setUp()
        args = [bundle.__file__, "--packet2-dir", sample.root, "--out-dir", self.dst,
                "--manifest-sha256", sample.pin]
        extra = sample.root/"extra.json"
        fixtures.write(extra, b"{}")
        self.cli(*args, success=False)
        extra.unlink()
        path = sample.paths["drag"]
        fixtures.write(path, path.read_bytes()+b" ")
        self.cli(*args, success=False)
