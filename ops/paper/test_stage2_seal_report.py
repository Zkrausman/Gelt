"""Run the offline report and interrupt handoffs in disposable synthetic copies."""
from contextlib import redirect_stderr, redirect_stdout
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

from ops.paper import stage2_seal_report as runner
from ops.paper.test_soak_drill import build_binaries


def cli(bins, destination, *args):
    return subprocess.run([sys.executable, "-IS", runner.__file__, "--bin-dir", bins,
                           "--out-dir", destination, *args], cwd=bins.parent, env={},
                          stdin=subprocess.DEVNULL, capture_output=True, timeout=120)


class SealReport(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        work = tempfile.TemporaryDirectory(dir="/tmp")
        cls.addClassCleanup(work.cleanup)
        cls.base = Path(work.name)
        cls.bins = build_binaries(cls.base)
        cls.original = cls.base/"first"
        cls.result = cli(cls.bins, cls.original)
        cls.result.check_returncode()
        cls.packet = cls.original/"packet"

    def test_real_cli_preserves_verifiable_packet(self):
        self.assertEqual(self.result.stderr, b"")
        raw = (self.original/"owner-review-summary.json").read_bytes()
        self.assertEqual(raw, self.result.stdout)
        doc = json.loads(raw)
        manifest = (self.packet/"packet2-manifest.json").read_bytes()
        digest = hashlib.sha256(manifest).hexdigest()
        revision = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
        self.assertEqual(doc["manifest_sha256"], digest)
        self.assertEqual(doc["git_rev"], revision)
        self.assertEqual(doc["verdict"], "READY_FOR_OWNER_REVIEW")
        self.assertEqual(doc["packet2"], {"adverse": "HOLD", "healthy": "PASS"})
        self.assertIs(doc["synthetic"], True)
        self.assertIs(doc["activation"], False)
        self.assertIs(doc["tier3_locked"], True)
        self.assertEqual(doc["signoff"], "UNSIGNED")
        self.assertEqual(doc["capital_usd"], "500.00")
        self.assertEqual(doc["locks"]["breaker_usd"], "425.00")
        self.assertEqual(doc["locks"]["owner_btc_floor"], "0.000207247")
        source = json.loads((self.packet/"review/stage2-gate.json").read_bytes())
        self.assertEqual(doc["locks"], source["locks"])
        self.assertEqual(doc["gates"], source["gates"])
        self.assertEqual(len(doc["gates"]), 12)
        self.assertEqual(set(doc["gates"].values()), {"PASS"})
        brief = (self.original/"owner-review-summary.md").read_text()
        for value in (revision, digest, "UNSIGNED", "activation: false", "tier3_locked: true",
                      "$500.00", "$425.00", "0.000207247 BTC", "adverse HOLD", "healthy PASS"):
            self.assertIn(value, brief)
        for name, status in source["gates"].items():
            self.assertEqual(brief.count(f"| {name} | {status} |"), 1)
        self.assertLess(len(brief.splitlines()), 40)
        self.assertEqual({p.name: p.stat().st_mode & 0o777 for p in self.original.iterdir()},
                         {"packet": 0o700, "owner-review-summary.json": 0o600, "owner-review-summary.md": 0o600})
        receipt = runner.invoke("verify_packet2_seal.py", self.base, "--bundle-dir", self.packet)
        self.assertEqual(json.loads(receipt)["manifest_sha256"], digest)

    def test_cli_refuses_unsafe_inputs_and_failed_assembly(self):
        alias = self.base/"alias"
        alias.symlink_to(self.base)
        bad = self.base/"bad"
        bad.mkdir(mode=0o700)
        (bad/"gelt-barbell-paper").symlink_to(self.bins/"gelt-barbell-paper")
        empty = self.base/"empty"
        empty.mkdir(mode=0o700)
        fresh = self.base/"fresh"
        for bins, path, flags in ((self.bins, self.original, []), (self.bins, alias/"fresh", []),
                                  (alias/"bin", fresh, []), (bad, fresh, []),
                                  (self.bins, fresh, ["--out-dir", "sensitive-input"]),
                                  (self.bins, self.bins/"new", []), (empty, self.base/"failed", [])):
            with self.subTest(bins=bins, path=path):
                proc = cli(bins, path, *flags)
                self.assertEqual((proc.returncode, proc.stdout, proc.stderr),
                                 (1, b"", b"Unsigned Packet 2 seal report refused\n"))
        self.assertFalse(fresh.exists())
        self.assertFalse((self.bins/"new").exists())
        self.assertEqual((self.original/runner.JSON).read_bytes(), self.result.stdout)
        self.assertFalse(list((self.base/"failed").glob("owner-review-summary.*")))

    def interrupt(self, fault):
        destination = self.base/fault
        packet = destination/"packet"
        invoke = runner.invoke
        calls = []

        def intercept(script, cwd, *args):
            calls.append(script)
            if script == "stage2_assemble.py":
                shutil.copytree(self.packet, packet)
                manifest = packet/"packet2-manifest.json"
                if fault in ("sensitive", "breaker", "missing-gate"):
                    name = "review/stage2-gate.json"
                    review = packet/name
                    doc = json.loads(review.read_bytes())
                    if fault == "sensitive":
                        doc["api_key"] = "must-never-echo"
                    elif fault == "breaker":
                        doc["locks"]["breaker_usd"] = "424.99"
                    else:
                        del doc["gates"]["publication"]
                    review.write_bytes(runner.encoded(doc))
                    seal = json.loads(manifest.read_bytes())
                    seal["sha256"][name] = hashlib.sha256(review.read_bytes()).hexdigest()
                    manifest.write_bytes(runner.encoded(seal))
                if fault == "symlink":
                    (packet/"extra").symlink_to(self.packet)
                if fault == "stdout":
                    return manifest.read_bytes()+b" "
                return manifest.read_bytes()

            self.assertEqual(script, "verify_packet2_seal.py")
            if len(calls) == 3:
                self.assertTrue((destination/runner.MD).is_file())
                self.assertTrue((destination/runner.JSON).is_file())
                if fault == "late-change":
                    (packet/"recovery.json").write_bytes(b"{}")
                if fault == "late-link":
                    (destination/runner.MD).unlink()
                    (destination/runner.MD).symlink_to(self.original/runner.MD)
            receipt = invoke(script, cwd, *args)
            if fault == "forged":
                return runner.encoded(dict(json.loads(receipt), manifest_sha256="1"*64))
            if fault == "unlocked":
                return runner.encoded(dict(json.loads(receipt), tier3_locked=1))
            return receipt

        stdout, stderr = io.StringIO(), io.StringIO()
        with patch.object(runner, "invoke", intercept), redirect_stdout(stdout), redirect_stderr(stderr):
            code = runner.main(["--bin-dir", str(self.bins), "--out-dir", str(destination)])
        self.assertEqual((code, stdout.getvalue(), stderr.getvalue()),
                         (1, "", "Unsigned Packet 2 seal report refused\n"))
        self.assertEqual(calls, ["stage2_assemble.py"]+["verify_packet2_seal.py"]*(
            2 if fault.startswith("late-") else 1))
        self.assertEqual(os.listdir(destination), ["packet"])

    def test_refuse_before_or_after_publication(self):
        for fault in ("sensitive", "breaker", "missing-gate", "symlink", "stdout",
                      "forged", "unlocked", "late-change", "late-link"):
            with self.subTest(fault=fault):
                self.interrupt(fault)

    def test_second_write_failure_removes_first_summary(self):
        write = runner.gate.bundle.Output.write
        reached = []

        def fail(out, name, *args, **kwargs):
            if name == runner.JSON:
                reached.append((out.path/runner.MD).read_bytes())
                raise OSError("must-never-echo")
            return write(out, name, *args, **kwargs)

        with patch.object(runner.gate.bundle.Output, "write", fail):
            self.interrupt("interrupted")
        self.assertEqual(reached, [(self.original/runner.MD).read_bytes()])


if __name__ == "__main__":
    unittest.main()
