"""Offline companion publication, replacement, and lifecycle binding."""
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import healthcheck as h
from ops.fleet.test_barbell_healthcheck import NAMES, NOW, UNITS, encoded, receipt, service_command, write


class CappedCompanion(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name) / "fixture $home"
        self.enterContext(patch.object(Path, "home", return_value=self.home))
        self.root = self.home / ".local/state/gelt-shadow"
        self.forward = self.root / "barbell-forward"
        self.life = self.root / "barbell-lifecycle"
        for folder in (self.forward, self.life):
            folder.mkdir(mode=0o700, parents=True)
        self.report = self.life / h.audit.CAPPED_REPORT
        self.fixed, self.inverse = [self.forward / n for n in h.audit.CAPPED_NAMES]

    def publish(self, capped=True, **change):
        lock = dict(tier3_locked=True, route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED")
        books = []
        for inverse, name in enumerate(h.audit.CAPPED_NAMES if capped else NAMES):
            doc = receipt(inverse)
            if capped:
                doc.update(strategy="barbell500-lowvol-capped-core-" + doc["mode"],
                           drawdown_episodes=[], etf_cap="225.00", crypto_cap="160.00" if inverse else "225.00",
                           equity="500.00", max_dd_pct="0.000000", etf_held="", crypto_held="")
                if inverse:
                    doc.update(change)
            raw = encoded(doc)
            write(self.forward / name, raw)
            books.append(dict(lock, mode=doc["mode"], state="SHADOW", action="OBSERVE", verified=True,
                              transitions=[], receipt_sha256=hashlib.sha256(raw).hexdigest()))
        report = dict(lock, schema="gelt.barbell.lifecycle.v1", books=books,
                      **{k: doc[k] for k in h.audit.GENERATION})
        write(self.report if capped else self.life / "barbell.lifecycle.json", encoded(report) + b"\n")

    def check(self, ok):
        self.assertEqual(h.lifecycle_check(self.root, NOW), {"barbell_lifecycle": ok})

    def test_require_complete_generation(self):
        self.publish(False)
        self.check(True)
        self.publish()
        self.check(True)
        for path in (self.fixed, self.inverse, self.report, self.life / "barbell.lifecycle.json"):
            raw = path.read_bytes()
            path.unlink()
            self.check(False)
            path.symlink_to(self.forward / NAMES[0])
            self.check(False)
            path.unlink()
            write(path, raw)
            path.chmod(0o644)
            self.check(False)
            path.chmod(0o600)
            self.check(True)
        write(self.inverse, self.inverse.read_bytes() + b" ")
        self.check(False)

    def test_hash_alone_is_insufficient(self):
        self.publish(False)
        for change in (dict(strategy="barbell500-volcap-lowvol-invvol"), dict(tier3_locked=1),
                       dict(status="QUALIFIED"), dict(route="other"), dict(bars_processed=90),
                       dict(etf_cap="226.00", crypto_cap="224.00"), dict(crypto_cap="149.99"),
                       dict(etf_cap="200.00"), dict(reserve_cash="49.99"), dict(drawdown_episodes=None)):
            with self.subTest(change=change):
                self.publish(**change)
                self.check(False)
        self.publish()
        report = json.loads(self.report.read_bytes())
        for change in (dict(qualification="other"), dict(as_of="2025-07-02T00:00:00Z"),
                       dict(books=report["books"][::-1]), dict(books=[])):
            write(self.report, encoded(dict(report, **change)))
            self.check(False)

    def test_shell_failure_and_private_replacement(self):
        (self.root / "healthcheck.py").write_text("""import sys
if sys.argv[1] == "--barbell-inputs":
    print("a"*64)
else:
    assert sys.argv[1] == "--barbell-published"
    open("checked", "w").close()
""")
        program = self.root / "gelt-shadow-fleet"
        program.write_text("""#!/usr/bin/python3 -IS
import os, sys
assert "UNRELATED" not in os.environ
capped = "-strategy=lowvol-capped-core" in sys.argv
if sys.argv[2] == "eval-barbell-lifecycle":
    assert sys.argv[-2] == "-out"
    assert os.path.basename(sys.argv[-1]) == ("barbell.cappedcore.lifecycle.json" if capped else "barbell.lifecycle.json")
    with open(sys.argv[-1], "xb") as target:
        os.fchmod(target.fileno(), 0o600)
        target.write(b"new")
if capped and os.path.exists("fail"):
    sys.exit(8)
""")
        program.chmod(0o700)
        kwargs = dict(cwd=self.root, env={"UNRELATED": "discard"}, capture_output=True)
        (self.root / "fail").touch()
        self.assertEqual(subprocess.run(service_command(self.home), **kwargs).returncode, 8)
        self.assertFalse((self.root / "checked").exists())
        command = service_command(self.home, "gelt-barbell-lifecycle.service")
        write(self.report, b"prior")
        self.assertEqual(subprocess.run(command, **kwargs).returncode, 8)
        self.assertEqual(self.report.read_bytes(), b"prior")
        self.assertCountEqual(self.life.iterdir(), [self.report, self.life / "barbell.lifecycle.json"])
        (self.root / "fail").unlink()
        self.report.chmod(0o644)
        self.assertNotEqual(subprocess.run(command, **kwargs).returncode, 0)
        self.assertEqual(self.report.read_bytes(), b"prior")
        self.report.chmod(0o600)
        subprocess.run(command, check=True, **kwargs)
        self.assertEqual(self.report.read_bytes(), b"new")

    def test_pins_and_size(self):
        for name in ("gelt-shadow-barbell.service", "gelt-barbell-lifecycle.service"):
            self.assertEqual(hashlib.sha256((UNITS / name).read_bytes()).hexdigest(), h.UNITS[name])
        self.assertLessEqual(len(Path(h.__file__).read_bytes().splitlines()), 1000)
