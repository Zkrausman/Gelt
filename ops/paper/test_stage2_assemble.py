"""Assemble real synthetic generations and interrupt individual handoffs."""
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.paper import stage2_assemble as assembler
from ops.paper.test_soak_drill import build_binaries


def command(binaries, root, success=True):
    result = subprocess.run([sys.executable, "-IS", assembler.__file__, "--bin-dir", binaries,
                             "--out-dir", root], cwd=root.parent, env={}, stdin=subprocess.DEVNULL,
                            capture_output=True, timeout=90)
    if success:
        if result.returncode or result.stderr or result.stdout != (root/assembler.MANIFEST).read_bytes():
            raise AssertionError((result.returncode, result.stderr))
    elif (result.returncode, result.stdout, result.stderr) != (1, b"", b"Synthetic Stage 2 assembly refused\n"):
        raise AssertionError(result)
    return result.stdout


class Assembly(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory(dir="/tmp")
        cls.addClassCleanup(tmp.cleanup)
        cls.base = Path(tmp.name)
        cls.bins = build_binaries(cls.base)
        cls.original = cls.base/"first"
        cls.rev = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
        cls.raw = command(cls.bins, cls.original)

    def check_generation(self, root, raw):
        doc = json.loads(raw)
        self.assertEqual(doc["schema"], "gelt.paper.stage2_assembly.v1")
        self.assertEqual(doc["git_rev"], self.rev)
        self.assertIs(doc["synthetic"], True)
        self.assertIs(doc["activation"], False)
        self.assertIs(doc["tier3_locked"], True)
        self.assertEqual(doc["signoff"], "UNSIGNED")
        self.assertEqual(doc["verdict"], "READY_FOR_OWNER_REVIEW")
        self.assertEqual(doc["packet2"], {"adverse": "HOLD", "healthy": "PASS"})
        self.assertEqual(doc["sha256"], {
            str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest()
            for p in root.rglob("*") if p.is_file() and p != root/assembler.MANIFEST})
        for p in (root, *root.rglob("*")):
            self.assertEqual(p.stat().st_mode & 0o777, 0o700 if p.is_dir() else 0o600)
        recovery = json.loads((root/"recovery.json").read_bytes())
        self.assertIs(recovery["tier3_locked"], True)
        self.assertEqual((recovery["route"], recovery["qualification"], recovery["accounting_drift_usd"]),
                         ("ROUTE_SHADOW_ONLY", "NOT_QUALIFIED", "0.00"))
        self.assertEqual((len(recovery["cycles"]), len(recovery["refused"]), recovery["dust_deferred"]), (8, 8, 2))
        gate = (root/"review/stage2-gate.json").read_bytes()
        pins = json.loads(gate)["sha256"]
        for key, name in assembler.gate.SOURCES.items():
            self.assertEqual(pins[key], doc["sha256"]["evidence/"+name])
        frozen, report = assembler.verify(root, self.rev, pins, gate)
        self.assertEqual(report["gates"], dict.fromkeys(assembler.gate.GATES, "PASS"))
        for _ in range(2):
            self.assertEqual(assembler.manifest(root, frozen, report), raw)
        return doc

    def test_frozen_bytes_and_fresh_generations(self):
        other = self.base/"second"
        first = self.check_generation(self.original, self.raw)
        second = self.check_generation(other, command(self.bins, other))
        for key in ("verdict", "packet2", "git_rev", "activation", "tier3_locked", "signoff"):
            self.assertEqual(first[key], second[key])
        self.assertEqual((other/"recovery.json").read_bytes(), (self.original/"recovery.json").read_bytes())

    def test_no_reuse_or_links(self):
        alias = self.base/"alias"
        alias.symlink_to(self.original)
        for root in (self.original, alias/"new", self.bins/"new", self.base/"holdout"):
            command(self.bins, root, False)
        self.assertEqual((self.original/assembler.MANIFEST).read_bytes(), self.raw)
        self.assertFalse((self.original/"new").exists())

    def interrupted(self, failure, reached=None):
        # Replay only the first successful producer's retained files so each
        # fault starts from one real generation. Run all later CLIs normally.
        root = self.base/failure
        real = subprocess.run
        if reached is None:
            reached = []

        def intercept(cmd, **kwargs):
            script = Path(cmd[2]).name if cmd[0] == sys.executable else "recovery"
            if script == "soak_drill.py":
                shutil.copytree(self.original/"evidence", root/"evidence",
                                ignore=shutil.ignore_patterns("healthcheck.json"))
                result = subprocess.CompletedProcess(cmd, 0, (root/"evidence/soak.json").read_bytes(), b"")
            else:
                result = real(cmd, **kwargs)
                expected = int(failure == "lost-revision" and script == "healthcheck.py")
                self.assertEqual(result.returncode, expected, (script, result.stderr))
            if failure == script:
                result.returncode = 1  # even complete-looking stdout cannot rescue a failed process
            elif failure == "lost-revision" and script == "soak_drill.py":
                doc = json.loads(result.stdout)
                del doc["healthy"]["git_rev"]
                result.stdout = assembler.encoded(doc)
                (root/"evidence/soak.json").write_bytes(result.stdout)
            elif failure == "bad-recovery" and script == "recovery":
                result.stdout = result.stdout.replace(b'"dust_deferred":2', b'"dust_deferred":1')
            elif failure == "changed-health" and script == "healthcheck.py":
                (root/"evidence/healthcheck.json").write_bytes(result.stdout+b" ")
            elif failure == "tamper" and script == "stage2_gate.py":
                (root/"evidence/sessions/adverse/2025-06-27/publisher.json").unlink()
            elif failure == "changed-selector" and script == "stage2_gate.py":
                (root/assembler.SELECTOR).write_bytes(b"{}")
            elif failure == "hold" and script == "stage2_gate.py":
                result.stdout = result.stdout.replace(b"READY_FOR_OWNER_REVIEW", b"HOLD")
                (root/"review/stage2-gate.json").write_bytes(result.stdout)
            else:
                return result
            reached.append(failure)
            return result

        with patch.object(subprocess, "run", intercept), self.assertRaises(assembler.ERRORS):
            assembler.assemble(self.bins, root, self.rev)
        self.assertEqual(reached, [failure])
        self.assertFalse((root/assembler.MANIFEST).exists())

    def test_change_during_publication_removes_seal(self):
        write = assembler.gate.bundle.Output.write
        reached = []

        def change(out, name, *args, **kwargs):
            write(out, name, *args, **kwargs)
            if name == assembler.MANIFEST:
                reached.append("publication")
                (out.path/"review/stage2-gate.md").touch()

        with patch.object(assembler.gate.bundle.Output, "write", change):
            self.interrupted("publication", reached)

    def test_failed_producers_even_with_valid_output(self):
        for name in ("soak_drill.py", "healthcheck.py", "recovery", "stage2_gate.py"):
            with self.subTest(name=name):
                self.interrupted(name)

    def test_provenance_tampering_and_false_success(self):
        for name in ("lost-revision", "changed-health", "bad-recovery", "hold", "tamper", "changed-selector"):
            with self.subTest(name=name):
                self.interrupted(name)


if __name__ == "__main__":
    unittest.main()
