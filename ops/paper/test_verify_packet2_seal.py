"""Verify disposable output from the real offline synthetic assembler."""
from contextlib import redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.paper import verify_packet2_seal as verifier
from ops.paper.test_stage2_assemble import build_binaries, command


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def write(path, doc):
    path.write_bytes(verifier.gate.morning.encoded(doc))


class Seal(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        temp = tempfile.TemporaryDirectory(dir="/tmp")
        cls.addClassCleanup(temp.cleanup)
        cls.base = Path(temp.name)
        cls.original = cls.base/"assembled"
        command(build_binaries(cls.base), cls.original)

    def setUp(self):
        temp = tempfile.TemporaryDirectory(dir=self.base)
        self.addCleanup(temp.cleanup)
        self.root = shutil.copytree(self.original, Path(temp.name)/"packet")
        self.manifest = self.root/verifier.MANIFEST
        self.seal = json.loads(self.manifest.read_bytes())

    def cli(self, *flags, ok=False, root=None):
        proc = subprocess.run([sys.executable, "-IS", verifier.__file__, "--bundle-dir", root or self.root,
                               *flags], cwd=self.base, env={}, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=15)
        if not ok:
            self.assertEqual((proc.returncode, proc.stdout, proc.stderr),
                             (1, b"", b"Unsigned Packet 2 verification refused\n"))
            return
        self.assertEqual((proc.returncode, proc.stderr), (0, b""))
        result = json.loads(proc.stdout)
        self.assertIs(result["verified"], True)
        self.assertIs(result["activation"], False)
        self.assertIs(result["tier3_locked"], True)
        self.assertEqual(result["signoff"], "UNSIGNED")
        self.assertEqual(result["git_rev"], self.seal["git_rev"])
        self.assertEqual(result["manifest_sha256"], digest(self.manifest))
        return result

    def change(self, name, **updates):
        path = self.root/name
        write(path, dict(json.loads(path.read_bytes()), **updates))
        self.seal["sha256"][name] = digest(path)
        write(self.manifest, self.seal)

    def test_read_only_real_assembly(self):
        def snapshot():
            return {p: (p.stat().st_ctime_ns, digest(p) if p.is_file() else None)
                    for p in [self.root, *self.root.rglob("*")]}

        before = snapshot()
        result = self.cli("--max-age-hours", "24", ok=True)
        self.assertIs(result["age_checked"], False)
        with patch("socket.socket", side_effect=AssertionError), patch("subprocess.run", side_effect=AssertionError), \
                patch.object(Path, "home", side_effect=AssertionError), redirect_stdout(io.StringIO()) as output:
            self.assertEqual(verifier.main(["--bundle-dir", str(self.root)]), 0)
        self.assertEqual(json.loads(output.getvalue()), result)
        self.assertEqual(snapshot(), before)

    def test_file_tree_and_hash_inventory(self):
        name = "review/stage2-gate.md"
        path = self.root/name
        data = path.read_bytes()
        path.write_bytes(data+b" ")
        self.cli()
        path.unlink()
        self.cli()
        path.write_bytes(data)
        path.chmod(0o600)
        for bad in (name, "../unlisted", "/absolute"):
            pins = self.seal["sha256"].copy()
            pins[bad] = "1"*64
            write(self.manifest, dict(self.seal, sha256=pins))
            self.cli()
        pins = self.seal["sha256"].copy()
        del pins[name]
        write(self.manifest, dict(self.seal, sha256=pins))
        self.cli()
        write(self.manifest, self.seal)
        extra = self.root/"evidence/morning/reports/other.json"
        extra.write_bytes(b"{}")
        extra.chmod(0o600)
        self.cli()
        self.seal["sha256"][str(extra.relative_to(self.root))] = digest(extra)
        write(self.manifest, self.seal)
        self.cli()

    def test_unsafe_paths(self):
        link = self.root.parent/"alias"
        link.symlink_to(self.root)
        self.cli(root=link)
        path = self.root/"review/stage2-gate.json"
        path.chmod(0o644)
        self.cli()
        path.chmod(0o600)
        moved = self.root.parent/"outside"
        path.rename(moved)
        path.symlink_to(moved)
        self.cli()
        path.unlink()
        os.link(moved, path)
        self.cli()
        path.unlink()
        os.mkfifo(path, 0o600)
        self.cli()

    def test_manifest_locks_and_cycles(self):
        raw = self.manifest.read_bytes()
        for bad in (raw[:-1], b'{"synthetic":true,'+raw[1:], b"[]\n", b"{}\n"):
            self.manifest.write_bytes(bad)
            self.cli()
        for change in (dict(git_rev="a"*40), dict(schema="other"), dict(synthetic=1),
                       dict(activation=0), dict(tier3_locked=1), dict(signoff="SIGNED"),
                       dict(verdict="HOLD"), dict(packet2=dict(healthy="PASS", adverse="PASS"))):
            write(self.manifest, dict(self.seal, **change))
            self.cli()
        self.seal["confirmed_cycle"]["healthy"]["unfinished_notional_usd"] = "0.01"
        write(self.manifest, self.seal)
        self.cli()

    def test_rehashed_revision_and_policy_drift(self):
        for name in ("review/stage2-gate.json", "evidence/soak.json",
                     "evidence/morning/morning.json", "evidence/healthcheck.json"):
            original = json.loads((self.root/name).read_bytes())
            for change in (dict(git_rev="b"*40), dict(activation=True), dict(tier3_locked=False),
                           *(dict(locks=dict(original["locks"], **{k: "0.00"}))
                             for k in ("etf_cap", "crypto_cap", "reserve_cash", "breaker_usd", "owner_btc_floor"))):
                with self.subTest(name=name, change=change):
                    self.change(name, **change)
                    self.cli()
                    write(self.root/name, original)
                    self.seal["sha256"][name] = digest(self.root/name)
                    write(self.manifest, self.seal)
            self.cli(ok=True)

    def test_rehashed_recovery_and_selector(self):
        for name in ("recovery.json", "recovery-selector.json"):
            original = (self.root/name).read_bytes()
            self.change(name, tier3_locked=True, unexpected=True)
            self.cli()
            (self.root/name).write_bytes(original)
            self.seal["sha256"][name] = digest(self.root/name)
        write(self.manifest, self.seal)
        self.cli(ok=True)

    def test_session_clock_and_sensitive_fields(self):
        self.change("evidence/morning/morning.json", as_of_utc="2025-07-02T00:15:00Z")
        self.cli()
        self.change("evidence/morning/morning.json", as_of_utc=verifier.CLOCK)
        self.cli(ok=True)
        self.change("review/stage2-gate.json", build_version="synthetic-Bearer-canary")
        self.cli()

    def test_version_parity(self):
        flag = "--expected-build-version"
        self.cli(flag, "v1")
        # Exercise version-carrying headers with consistent inner and outer pins.
        self.change("evidence/morning/morning.json", build_version="v1")
        self.change("evidence/soak.json", build_version="v1")
        pins = self.seal["sha256"]
        self.change("evidence/healthcheck.json", build_version="v1",
                    morning_sha256=pins["evidence/morning/morning.json"], soak_sha256=pins["evidence/soak.json"])
        sources = {k: pins["evidence/"+name] for k, name in verifier.gate.SOURCES.items()}
        self.change("review/stage2-gate.json", build_version="v1", sha256=sources)
        report = json.loads((self.root/"review/stage2-gate.json").read_bytes())
        report["sha256"] = sources
        md = "review/stage2-gate.md"
        (self.root/md).write_bytes(verifier.gate.markdown(report))
        pins[md] = digest(self.root/md)
        write(self.manifest, self.seal)
        self.cli(flag, "v1", ok=True)
        self.cli(flag, "v2")
        for bad in ("v2", 1, "", " ", None):
            write(self.manifest, dict(self.seal, build_version=bad))
            self.cli()
        write(self.manifest, dict(self.seal, build_version="v1"))
        self.cli(ok=True)

    def test_explicit_age_only(self):
        flag = "--as-of-utc"
        now = "2025-07-04T00:00:00Z"
        os.utime(self.manifest, (1, 1))
        self.assertIs(self.cli(flag, now, ok=True)["age_checked"], False)
        for bad in ("", "2025-07-03", "2025-07-03T00:00:00-01:00", "2025-02-30T00:00:00Z", None):
            write(self.manifest, dict(self.seal, generated_at_utc=bad))
            self.cli()
        write(self.manifest, dict(self.seal, generated_at_utc="2025-07-03T00:00:00+00:00"))
        self.assertIs(self.cli(ok=True)["age_checked"], False)
        self.assertIs(self.cli(flag, now, ok=True)["age_checked"], True)
        self.cli(flag, now, "--max-age-hours", "23")
        self.cli(flag, "2025-07-04T00:00:00.000000001Z")
        self.cli(flag, "2025-07-02T23:59:59.999999999Z")
        self.cli(flag, "bad")
        self.cli(flag, now, flag, now)
        for bad in ("0", "-1", "NaN", "inf"):
            self.cli("--max-age-hours", bad)


if __name__ == "__main__":
    unittest.main()
