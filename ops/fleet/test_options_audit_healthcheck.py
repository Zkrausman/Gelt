"""Offline template, private publication and compiled options audit checks."""
from configparser import ConfigParser
import hashlib
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import healthcheck as h


UNITS = Path(__file__).with_name("systemd")
SERVICE = "gelt-options-audit.service"
TIMER = "gelt-options-audit.timer"
COMMAND = ["/usr/bin/env", "-i", "./gelt-shadow-fleet", "-op", "audit-options-corpus",
           "-dir", "%h/.local/state/gelt-shadow/options-snapshots",
           "-observed-at-file", "%h/.local/state/gelt-shadow/options-audit/observed-at.txt",
           "-out", "%h/.local/state/gelt-shadow/options-audit/options.audit.json"]


def config(name):
    unit = ConfigParser(interpolation=None)
    unit.read(UNITS / name)
    return unit


def encode(value):
    return json.dumps(value, separators=(",", ":")).encode()


class AuditHealth(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name).resolve()
        self.enterContext(patch.object(Path, "home", return_value=self.home))
        self.root = self.home / ".local/state/gelt-shadow"
        self.folder = self.root / "options-audit"
        self.path = self.folder / "options.audit.json"
        self.clock = self.folder / "observed-at.txt"

    def publish(self, path, raw=b"private-canary"):
        self.folder.mkdir(parents=True, mode=0o700, exist_ok=True)
        path.write_bytes(raw)
        path.chmod(0o600)

    def test_template_contract(self):
        svc = config(SERVICE)["Service"]
        self.assertEqual(shlex.split(svc["ExecStart"]), COMMAND)
        self.assertEqual(dict(svc), dict(type="oneshot", workingdirectory="%h/.local/state/gelt-shadow",
                         statedirectory="gelt-shadow/options-audit", statedirectorymode="0700",
                         execstart=" ".join(COMMAND), umask="0077", nonewprivileges="yes",
                         protectsystem="strict", privatetmp="yes", privatenetwork="yes",
                         restrictaddressfamilies="AF_UNIX", standardoutput="null"))
        timer = config(TIMER)
        self.assertEqual(dict(timer["Timer"]), dict(oncalendar="Mon..Fri *-*-* 21:15:00 UTC",
                         persistent="false", unit=SERVICE))
        self.assertEqual(timer["Install"]["WantedBy"], "timers.target")
        units = self.home / "units"
        shutil.copytree(UNITS, units)
        self.assertTrue(h.templates(units))
        for name in (SERVICE, TIMER, "gelt-options-snapshot.service",
                     "gelt-barbell-lifecycle.service", "gelt-barbell-lifecycle.timer"):
            path = units / name
            raw = path.read_bytes()
            self.assertEqual(hashlib.sha256(raw).hexdigest(), h.UNITS[name])
            path.unlink()
            self.assertFalse(h.templates(units))
            path.write_bytes(raw + b"\n")
            self.assertFalse(h.templates(units))
            path.write_bytes(raw)
        self.assertTrue(h.templates(units))

    def test_cobalt_repin(self):
        name = "gelt-shadow-cobalt.service"
        raw = (UNITS / name).read_bytes()
        self.assertEqual(raw.count(b"GELT_COBALT_"), 8)
        for key, leaf in (("LEADERBOARD", "bench/barbell500-unified-trainval-leaderboard.json"),
                          ("OPTIONS_AUDIT", "options-audit/options.audit.json")):
            flag = f'"GELT_COBALT_{key}=%h/.local/state/gelt-shadow/{leaf}"'.encode()
            self.assertEqual(raw.count(flag), 1)
            for bad in (b"", flag + b" " + flag, flag.replace(b"%h/", b""), flag.replace(b"%h", b"/tmp"),
                        flag.replace(b"gelt-shadow/", b"gelt-shadow/../")):
                changed = raw.replace(flag, bad)
                (self.home / name).write_bytes(changed)
                self.assertFalse(h.pinned_unit(self.home, name, hashlib.sha256(changed).hexdigest()))

    def test_optional_cli_evidence(self):
        env = self.home / "env"
        env.touch(mode=0o600)

        def check(**expected):
            # Other clocks are deliberately absent. Inspect the actual CLI's
            # individual audit flag and the independent template exit code.
            for args in (["--all-clocks", self.root, "--env-file", env], ["--templates", UNITS]):
                result = subprocess.run([sys.executable, "-IS", h.__file__, *args], cwd=self.home,
                                        env={"HOME": str(self.home)}, capture_output=True)
                self.assertEqual(result.stderr, b"")
                self.assertNotIn(bytes(self.home), result.stdout)
                self.assertNotIn(b"private-canary", result.stdout)
                checks = json.loads(result.stdout)["checks"]
                if args[0] == "--templates":
                    self.assertEqual(result.returncode, int(False in expected.values()))
                    self.assertEqual(checks, {"templates": False not in expected.values()})
                else:
                    self.assertEqual(result.returncode, 1)
                    keys = ("options_audit", "options_observed_at")
                    self.assertEqual({k: checks[k] for k in keys if k in checks}, expected)

        check()
        self.assertFalse(self.folder.exists())
        self.publish(self.clock)
        check(options_observed_at=True)
        self.publish(self.path)
        check(options_observed_at=True, options_audit=True)
        self.clock.chmod(0o640)
        check(options_observed_at=False, options_audit=True)
        self.clock.unlink()
        check(options_audit=True)
        self.assertEqual(self.path.read_bytes(), b"private-canary")

    def test_lifecycle_publication(self):
        from ops.fleet.test_barbell_healthcheck import NOW, NAMES, receipt, write

        tick = NOW.replace(minute=25)
        self.assertEqual(h.lifecycle_check(self.root, tick), {})
        directory = self.root / "barbell-lifecycle"
        path = directory / "barbell.lifecycle.json"
        directory.mkdir(mode=0o700, parents=True)
        self.assertEqual(h.lifecycle_check(self.root, tick), {})
        forward = self.root / "barbell-forward"
        forward.mkdir(mode=0o700)
        lock = dict(tier3_locked=True, qualification="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY")
        books = []
        for inverse, name in enumerate(NAMES):
            doc = receipt(inverse)
            raw = encode(doc)
            write(forward / name, raw)
            books.append(dict(lock, mode=doc["mode"], verified=True, receipt_sha256=hashlib.sha256(raw).hexdigest(),
                              state="SHADOW", action="OBSERVE", transitions=[]))
        report = dict(lock, schema="gelt.barbell.lifecycle.v1", as_of=doc["as_of"], books=books,
                      etf_tape_sha256=doc["etf_tape_sha256"], crypto_tape_sha256=doc["crypto_tape_sha256"])
        valid = encode(report) + b"\n"

        def check(ok):
            self.assertEqual(h.lifecycle_check(self.root, tick), {"barbell_lifecycle": ok})

        write(path, valid.ljust(65536))
        check(True)
        with patch.object(h, "bounded", side_effect=AssertionError("opened environment file")):
            self.assertEqual(h.lifecycle_check(self.root, tick, path.stat()), {"barbell_lifecycle": False})
        for raw in (b"", b"[]", b"\xff", valid.ljust(65537), b'{"tier3_locked":false,' + valid[1:]):
            write(path, raw)
            check(False)
        for change in (dict(schema="other"), dict(as_of="2025-07-02T00:00:00Z"),
                       dict(as_of="2025-07-04T00:00:00Z"), dict(tier3_locked=1),
                       dict(route="other"), dict(qualification="other"), dict(crypto_tape_sha256="a"*64),
                       dict(etf_tape_sha256="a"*64), dict(books=books[::-1]), dict(books=books[:1])):
            with self.subTest(change=change):
                write(path, encode(dict(report, **change)))
                check(False)
        for change in (dict(verified=1), dict(tier3_locked=False), dict(route="other"),
                       dict(action="other"), dict(state="DEMOTED"), dict(transitions=None),
                       dict(receipt_sha256="a"*64), dict(mode="fixed")):
            write(path, encode(dict(report, books=[books[0], dict(books[1], **change)])))
            check(False)
        write(path, valid)
        path.chmod(0o640)
        check(False)
        path.chmod(0o600)
        directory.chmod(0o750)
        check(False)
        directory.chmod(0o700)
        with patch("os.geteuid", return_value=os.geteuid()+1):
            check(False)
        check(True)
        alias = self.home / "alias"
        os.link(path, alias)
        check(False)
        path.unlink()
        path.symlink_to(alias)
        check(False)
        path.unlink()
        os.mkfifo(path, 0o600)
        check(False)
        path.unlink()
        directory.rmdir()
        directory.symlink_to(self.home)
        check(False)

    def test_metadata_and_env_exclusion(self):
        for key, path, limit in (("options_observed_at", self.clock, 32768),
                                 ("options_audit", self.path, 65536)):
            with self.subTest(key=key):
                self.publish(path, b"x" * limit)
                self.assertTrue(h.templates(UNITS))
                with patch("builtins.open", side_effect=AssertionError("opened private file")):
                    self.assertEqual(h.audit.check(self.root, h.publication_directory), {key: True})
                    self.assertEqual(h.audit.check(self.root, h.publication_directory, path.stat()), {key: False})
                for raw in (b"", b"x" * (limit + 1)):
                    self.publish(path, raw)
                    self.assertFalse(h.templates(UNITS))
                self.publish(path)
                path.chmod(0o640)
                self.assertFalse(h.templates(UNITS))
                path.chmod(0o600)
                other = self.home / path.name
                os.link(path, other)
                self.assertFalse(h.templates(UNITS))
                path.unlink()
                path.symlink_to(other)
                self.assertFalse(h.templates(UNITS))
                path.unlink()
                os.mkfifo(path, 0o600)
                self.assertFalse(h.templates(UNITS))
                path.unlink()
        self.folder.chmod(0o750)
        self.assertFalse(h.templates(UNITS))
        self.folder.rmdir()
        self.folder.symlink_to(self.home)
        self.assertFalse(h.templates(UNITS))


def compiled_audit(binary):
    """Run the exact offline command against two synthetic intraday captures."""
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp) / "audit home"
        svc = config(SERVICE)["Service"]
        root = Path(svc["WorkingDirectory"].replace("%h", str(home)))
        args = shlex.split(svc["ExecStart"])
        if args != COMMAND:
            raise AssertionError("unexpected audit command")
        args = [arg.replace("%h", str(home)) for arg in args]
        captures, clock, target = map(Path, args[-5::2])
        captures.mkdir(mode=0o700, parents=True)
        target.parent.mkdir(mode=0o700)
        shutil.copy(binary, root / "gelt-shadow-fleet")

        def capture(at, bid="5.99"):
            quotes = [dict(symbol=s, bid=bid, ask="6.00", timestamp="2025-02-06T" + at)
                      for s in ("SPY250221C00100000", "SPY250221C00102000")]
            raw = encode(dict(utc_date="2025-02-06", feed="indicative", quotes=quotes))
            path = captures / (hashlib.sha256(raw).hexdigest() + ".json")
            path.write_bytes(raw)
            path.chmod(0o600)
            return path

        first = capture("15:00:00Z")
        second = capture("19:45:00Z", "5.98")
        row = first.name + "=2025-02-06T15:00:01Z\n"
        other = second.name + "=2025-02-06T19:45:01.123456789Z\n"
        clock.write_text(row + other)
        clock.chmod(0o600)
        result = subprocess.run(args, cwd=root, capture_output=True, check=True)
        report = json.loads(result.stdout)
        if (target.read_bytes() != result.stdout or report["aggregate"]["captures"] != 2
                or report["aggregate"]["rejected_stale"] != 0 or not report["tier3_locked"]
                or report["route"] != "ROUTE_SHADOW_ONLY" or report["qualification"] != "NOT_QUALIFIED"):
            raise AssertionError("invalid compiled publication")
        for bad in (row, row + other + row, row + other + "x", "x" * 32769, None):
            if bad is None:
                clock.unlink()
            else:
                clock.write_text(bad)
            failed = subprocess.run(args, cwd=root, capture_output=True)
            if not failed.returncode or failed.stdout or target.read_bytes() != result.stdout:
                raise AssertionError("failed audit changed publication")


if __name__ == "__main__":
    compiled_audit(Path(sys.argv[1]).resolve())
