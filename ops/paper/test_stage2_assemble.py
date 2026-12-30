"""Assemble real synthetic generations and interrupt individual handoffs."""
from contextlib import redirect_stderr, redirect_stdout
import hashlib
import io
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


def command(binaries, root, success=True, *, diagnostic=False):
    flags = ["--diagnostic-reason"] if diagnostic else []
    result = subprocess.run([sys.executable, "-IS", assembler.__file__, "--bin-dir", binaries,
                             "--out-dir", root, *flags], cwd=root.parent, env={}, stdin=subprocess.DEVNULL,
                            capture_output=True, timeout=90)
    if success:
        if result.returncode or result.stderr or result.stdout != (root/assembler.MANIFEST).read_bytes():
            raise AssertionError((result.returncode, result.stderr))
    elif (result.returncode, result.stdout, result.stderr) != (1, b"", b"Synthetic Stage 2 assembly refused\n"):
        raise AssertionError(result)
    return result.stdout


class Diagnostics(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(dir="/tmp")
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.bins = self.base/"bin"
        self.bins.mkdir(mode=0o700)

    def test_cli_refusal_bytes(self):
        unsafe = self.base/"shared"
        unsafe.mkdir(mode=0o700)
        unsafe.chmod(0o775)
        parent = unsafe/"private"
        parent.mkdir(mode=0o700)
        for leaf, extra, suffix in (
            (self.base/".private-canary", [], b"stage=paths reason=CHECK_FAILED\n"),
            (self.bins, [], b"stage=assembly reason=CHECK_FAILED\n"),
            (unsafe, [], b"stage=inputs reason=ALREADY_EXISTS\n"),
            (parent/"new", [], b"stage=inputs reason=UNSAFE_PATH\n"),
            (self.base/"unused", ["--unknown=private-canary"], b"stage=arguments reason=CHECK_FAILED\n"),
        ):
            for enabled in (False, True):
                with self.subTest(leaf=leaf.name, enabled=enabled):
                    flags = ["--diagnostic-reason"] if enabled else []
                    result = subprocess.run(
                        [sys.executable, "-IS", assembler.__file__, "--bin-dir", self.bins,
                         "--out-dir", leaf, *flags, *extra], cwd=self.base,
                        env={"PATH": "/usr/bin:/bin", "CANARY": "private-canary"},
                        stdin=subprocess.DEVNULL, capture_output=True, timeout=10)
                    expected = b"Synthetic Stage 2 assembly refused\n" + (suffix if enabled else b"")
                    self.assertEqual((result.returncode, result.stdout, result.stderr), (1, b"", expected))
        self.assertFalse((parent/"new").exists())

    def test_nested_failure_never_echoes_child_data(self):
        canary = "/private-canary TOKEN=must-not-appear"
        for i, (failure, code) in enumerate((
            (assembler.drill.gate.Refusal("CRASH"), "CRASH"),
            (assembler.drill.gate.Refusal(canary), "CHECK_FAILED"),
            (ValueError(canary), "CHECK_FAILED"),
            (OSError(canary), "IO_ERROR"),
            (subprocess.CalledProcessError(1, canary, output=canary, stderr=canary), "CHILD_FAILED"),
            (subprocess.TimeoutExpired(canary, 1, stderr=canary), "TIMEOUT"),
        )):
            root = self.base/f"generation-{i}"
            with self.subTest(code=code), patch.object(assembler, "soak_generation", side_effect=failure), \
                    patch.object(assembler.gate.morning, "revision", return_value="1"*40), \
                    redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()) as err:
                status = assembler.main(["--bin-dir", str(self.bins), "--out-dir", str(root), "--diagnostic-reason"])
                self.assertEqual((status, out.getvalue()), (1, ""))
                self.assertEqual(err.getvalue(), f"Synthetic Stage 2 assembly refused\nstage=soak reason={code}\n")
                self.assertFalse((root/assembler.MANIFEST).exists())

    def test_adverse_soak_diagnostic_is_opt_in(self):
        def adverse(*args):
            with assembler.phase("soak_adverse"):
                assembler.drill.reports(self.base, None, True, [], 4)

        diagnostic = b"paper soak: partial_or_rejected\n"
        for i, (rc, data, stderr, code) in enumerate((
            (2, b"", b"private-canary", "KPI_EXIT_EMPTY"),
            (0, b"{}", b"", "KPI_EXIT"),
            (1, b"", diagnostic, "KPI_EMPTY"),
            (1, b"{}", b"private-canary", "KPI_STDERR"),
            (1, b"private-canary", diagnostic, "KPI_DECODE"),
            (1, b"{}", diagnostic, "KPI_SCHEMA"),
            (1, b'{"tier3_locked":false,"btc_floor_held":true}', diagnostic, "KPI"),
        )):
            child = subprocess.CompletedProcess([], rc, data, stderr)
            for enabled in (False, True):
                root = self.base/f"adverse-{i}-{enabled}"
                flags = ["--diagnostic-reason"] if enabled else []
                with self.subTest(code=code, enabled=enabled), patch.object(assembler, "soak_generation", adverse), \
                        patch.object(assembler.drill, "invoke", return_value=child), \
                        patch.object(assembler.gate.morning, "revision", return_value="1"*40), \
                        redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()) as err:
                    status = assembler.main(["--bin-dir", str(self.bins), "--out-dir", str(root), *flags])
                    expected = "Synthetic Stage 2 assembly refused\n"
                    if enabled:
                        expected += f"stage=soak_adverse reason={code}\n"
                    self.assertEqual((status, out.getvalue(), err.getvalue()), (1, "", expected))
                    self.assertFalse((root/assembler.MANIFEST).exists())

    def test_soak_codes_require_exact_typed_refusals(self):
        for code in ("PLAN", "OFF_HOURS", "DRAG", "TRIP", "PLANNER_FAILED", "PLAN_MISMATCH", "INVENTORY"):
            with self.subTest(code=code):
                self.assertEqual(assembler.reason(assembler.drill.gate.Refusal(code)), code)
                self.assertEqual(assembler.reason(ValueError(code)), "CHECK_FAILED")
                self.assertEqual(assembler.reason(assembler.drill.gate.Refusal(code+"\nprivate-canary")), "CHECK_FAILED")

    def test_track_fallbacks_are_fixed_and_opt_in(self):
        canary = "/private-canary\nstage=soak_adverse reason=CRASH"
        refusal = assembler.drill.gate.Refusal
        for i, (failure, code) in enumerate((
            (refusal("INVENTORY"), "INVENTORY"),
            (assembler.gate.private.Refusal("INVENTORY"), "INVENTORY"),
            (refusal("INVENTORY"+canary), "EXC_REFUSAL_OTHER"),
            (refusal("INVENTORY", canary), "EXC_REFUSAL_OTHER"),
            (refusal(["INVENTORY"]), "EXC_REFUSAL_OTHER"),
            (ValueError("INVENTORY"), "EXC_VALUE_ERROR"),
            (json.JSONDecodeError(canary, canary, 0), "EXC_VALUE_ERROR"),
            (KeyError(canary), "EXC_KEY_ERROR"),
            (TypeError(canary), "EXC_TYPE_ERROR"),
            (RuntimeError(canary), "EXC_RUNTIME_ERROR"),
            (subprocess.SubprocessError(canary), "EXC_SUBPROCESS_ERROR"),
            (subprocess.CalledProcessError(1, canary, output=canary, stderr=canary), "CHILD_FAILED"),
            (subprocess.TimeoutExpired(canary, 1, output=canary, stderr=canary), "TIMEOUT"),
            (ZeroDivisionError(canary), "EXC_ARITHMETIC_ERROR"),
            (IndexError(canary), "EXC_LOOKUP_ERROR"),
            (assembler.gate.stage.Hold(canary), "EXC_HOLD"),
            (assembler.drill.packet.stage.Hold(canary), "EXC_HOLD"),
            (AttributeError(canary), "CHECK_FAILED"),
        )):
            stage = "soak_healthy" if i % 2 else "soak_adverse"

            def fail(*args):
                with assembler.phase(stage):
                    raise failure

            for enabled in (False, True):
                root = self.base/f"track-{i}-{enabled}"
                flags = ["--diagnostic-reason"] if enabled else []
                with self.subTest(code=code, enabled=enabled), patch.object(assembler, "soak_generation", fail), \
                        patch.object(assembler.gate.morning, "revision", return_value="1"*40), \
                        redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()) as err:
                    status = assembler.main(["--bin-dir", str(self.bins), "--out-dir", str(root), *flags])
                    expected = "Synthetic Stage 2 assembly refused\n"
                    if enabled:
                        expected += f"stage={stage} reason={code}\n"
                    self.assertEqual((status, out.getvalue(), err.getvalue()), (1, "", expected))
                    self.assertFalse((root/assembler.MANIFEST).exists())

    def test_track_subphases_follow_real_drill_frames(self):
        drill = assembler.drill
        for binary in ("gelt-barbell-paper", "gelt-execsim"):
            (self.bins/binary).touch(mode=0o700)
        with patch.object(drill, "directory", side_effect=ValueError("private-canary")), \
                self.assertRaises(assembler.AssemblyRefusal) as caught:
            assembler.soak_generation(self.bins, self.base/"unused", "1"*40)
        self.assertEqual((caught.exception.stage, caught.exception.code), ("soak_adverse_setup", "EXC_VALUE_ERROR"))

        for track in ("adverse", "healthy"):
            def check_stage(suffix, code="EXC_VALUE_ERROR"):
                with self.assertRaises(assembler.AssemblyRefusal) as caught, assembler.phase("soak_"+track):
                    drill.decision(self.base, None, None, track == "adverse", "1"*40)
                self.assertEqual(caught.exception.stage, "soak_"+track+suffix)
                self.assertEqual(caught.exception.code, code)

            with patch.object(drill, "directory", side_effect=ValueError("private-canary")):
                check_stage("_sessions")
            adverse = track == "adverse"
            count = 4 if adverse else 5
            kpi = dict(tier3_locked=True, btc_floor_held=True, matched_fills=count, partial_fills=int(adverse),
                       verdict="FAIL" if adverse else "PASS", unmatched_paper=0, unmatched_shadow=0, rejected=0,
                       min_fills=count, median_drift_bps="10.000000000000")
            if adverse:
                kpi["reason"] = "partial_or_rejected"
            result = subprocess.CompletedProcess([], int(adverse), drill.encode(kpi),
                                                 b"paper soak: partial_or_rejected\n" if adverse else b"")
            with patch.object(drill, "sessions", return_value=([], count, {}, b"")):
                for raw, code in ((b"private-canary", "EXC_VALUE_ERROR"), (b"{}", "EXC_KEY_ERROR"),
                                  (b'{"price":1.0}', "EXC_HOLD")):
                    child = subprocess.CompletedProcess([], 0, raw, b"")
                    with patch.object(drill, "invoke", side_effect=[result, child]):
                        check_stage("_reports", code)
                with patch.object(drill, "reports", return_value=(b"", b"")), \
                        patch.object(drill, "inventory", side_effect=ValueError("private-canary")):
                    check_stage("_packet")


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
        soak = json.loads((root/"evidence/soak.json").read_bytes())
        self.assertEqual(set(doc["confirmed_cycle"]), {"adverse", "healthy"})
        for track, amount in (("healthy", "75.00"), ("adverse", "225.00")):
            audit = doc["confirmed_cycle"][track]
            order = soak[track]["sessions"][-1]["intent"]["order"]
            self.assertIs(audit["fail_closed"], False)
            self.assertEqual((audit["matched"], audit["unmatched_shadow"]), (1, 0))
            self.assertEqual(audit["fills"][0]["idempotency_key"], order["client_order_id"])
            self.assertEqual(audit["median_abs_drift_bps"], "10.000000000000")
            self.assertEqual(audit["fills"][0]["fee_bps"], "0.000000000000")
            self.assertEqual((audit["intended_notional_usd"], audit["filled_notional_usd"]), (amount, amount))
            self.assertEqual(audit["exposure_completion_bps"], "10000.00")
            self.assertEqual(audit["unfinished_notional_usd"], "0.00")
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
            self.assertEqual(assembler.manifest(root, frozen, report, doc["confirmed_cycle"]), raw)
        return doc

    def test_frozen_bytes_and_fresh_generations(self):
        other = self.base/"second"
        first = self.check_generation(self.original, self.raw)
        second = self.check_generation(other, command(self.bins, other, diagnostic=True))
        for key in ("verdict", "packet2", "git_rev", "activation", "tier3_locked", "signoff", "confirmed_cycle"):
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

        def replay(binaries, evidence, revision):
            shutil.copytree(self.original/"evidence", evidence, ignore=shutil.ignore_patterns("healthcheck.json"))
            raw = (evidence/"soak.json").read_bytes()
            audits = json.loads(self.raw)["confirmed_cycle"]
            if failure == "soak":
                reached.append(failure)
                raise assembler.drill.gate.Refusal("SOAK")
            if failure == "lost-revision":
                doc = json.loads(raw)
                del doc["healthy"]["git_rev"]
                raw = assembler.encoded(doc)
                (evidence/"soak.json").write_bytes(raw)
            elif failure == "missing-audit":
                del audits["healthy"]
            elif failure == "residual":
                audits["adverse"]["unfinished_notional_usd"] = "0.0000000000001"
            elif failure == "swapped":
                audits["adverse"] = audits["healthy"]
            elif failure == "missing-exposure":
                del audits["healthy"]["exposure_completion_bps"]
            else:
                return raw, audits
            reached.append(failure)
            return raw, audits

        def intercept(cmd, **kwargs):
            script = Path(cmd[2]).name if cmd[0] == sys.executable else "recovery"
            result = real(cmd, **kwargs)
            expected = int(failure == "lost-revision" and script == "healthcheck.py")
            self.assertEqual(result.returncode, expected, (script, result.stderr))
            if failure == script:
                result.returncode = 1  # even complete-looking stdout cannot rescue a failed process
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

        with patch.object(assembler, "soak_generation", replay), patch.object(subprocess, "run", intercept), \
                self.assertRaises(assembler.ERRORS):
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
        for name in ("soak", "healthcheck.py", "recovery", "stage2_gate.py"):
            with self.subTest(name=name):
                self.interrupted(name)

    def test_failed_audit_cannot_publish_even_with_valid_stdout(self):
        root = self.base/"audit-failure"
        real = subprocess.run
        tracks = []

        def intercept(cmd, **kwargs):
            result = real(cmd, **kwargs)
            if "--confirmed-cycle" in cmd:
                journal = cmd[-1]
                self.assertEqual(cmd[-4:], ["--audit-paper-drift", journal.parent/"2025-07-02/shadow.jsonl",
                                            "--confirmed-cycle", journal])
                self.assertEqual(journal.name, "publisher")
                self.assertEqual(kwargs["env"], {"GOMAXPROCS": "1"})
                self.assertIn("--seccomp-filter", cmd)
                self.assertIn(f"path-beneath:read-file:{journal}", cmd)
                self.assertFalse(any("write-file" in str(arg) for arg in cmd))
                self.assertEqual(result.returncode, 0)
                self.assertEqual(json.loads(result.stdout)["unfinished_notional_usd"], "0.00")
                tracks.append(journal.parent.name)
                if tracks[-1] == "healthy":
                    result.returncode = 1
            return result

        with patch.object(subprocess, "run", intercept), self.assertRaises(assembler.ERRORS):
            assembler.assemble(self.bins, root, self.rev)
        self.assertEqual(tracks, ["adverse", "healthy"])
        self.assertFalse((root/assembler.MANIFEST).exists())

    def test_changed_journal_and_duplicate_audit_fields(self):
        for failure in ("changed-journal", "duplicate", "empty-journal"):
            with self.subTest(failure=failure):
                track = self.base/failure
                journal = track/"publisher"
                journal.mkdir(parents=True, mode=0o700)
                track.chmod(0o700)
                day = track/"2025-07-02"
                day.mkdir(mode=0o700)
                assembler.demo.put(day/"shadow.jsonl", b"{}", 1)
                if failure != "empty-journal":
                    for name in ("cycle.json", "post.json", "terminal.json", "paper.jsonl", "publications.json"):
                        assembler.demo.put(journal/name, b"{}", 1)

                def audit(*args, **kwargs):
                    if failure == "changed-journal":
                        (journal/"terminal.json").touch()
                    if failure == "duplicate":
                        return b'{"matched":0,"matched":1}'
                    return b'{"matched":1}'

                with patch.object(assembler, "run", audit), self.assertRaises(assembler.ERRORS):
                    assembler.confirmed_cycle(0, track)

    def test_unproven_completion_cannot_publish(self):
        for name in ("missing-audit", "residual", "swapped", "missing-exposure"):
            with self.subTest(name=name):
                self.interrupted(name)

    def test_inconsistent_or_excessive_drift_and_completion(self):
        soak = json.loads((self.original/"evidence/soak.json").read_bytes())
        for key, bad in (("matched", True), ("matched", 0), ("unmatched_shadow", 1),
                         ("median_abs_drift_bps", "10.000000000001"), ("fail_closed", True),
                         ("exposure_completion_bps", "9999.99"), ("unfinished_notional_usd", 0),
                         ("filled_notional_usd", "74.99"), ("reason", "SLIPPAGE_DRIFT")):
            audits = json.loads(self.raw)["confirmed_cycle"]
            audits["healthy"][key] = bad
            with self.subTest(key=key), self.assertRaises(assembler.ERRORS):
                assembler.check_cycles(soak, audits)
        for key, bad in (("fee_bps", "1.000000000000"), ("idempotency_key", "wrong"),
                         ("bar_utc", "2025-07-01T00:00:00Z"), ("abs_fill_bps", "11.000000000000")):
            audits = json.loads(self.raw)["confirmed_cycle"]
            audits["adverse"]["fills"][0][key] = bad
            with self.subTest(key=key), self.assertRaises(assembler.ERRORS):
                assembler.check_cycles(soak, audits)

    def test_provenance_tampering_and_false_success(self):
        for name in ("lost-revision", "changed-health", "bad-recovery", "hold", "tamper", "changed-selector"):
            with self.subTest(name=name):
                self.interrupted(name)


if __name__ == "__main__":
    unittest.main()
