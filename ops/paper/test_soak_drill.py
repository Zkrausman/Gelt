"""Exercise the actual offline commands and corrupt individual handoffs."""
from contextlib import redirect_stderr, redirect_stdout
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.paper import soak_drill as drill
from ops.paper import stage2_assemble as assembler


def build_binaries(base):
    bins = drill.directory(base/"bin")
    keys = ("HOME", "PATH", "GOTOOLCHAIN", "GOCACHE", "GOTMPDIR", "GOPATH")
    env = {k: os.environ[k] for k in keys if k in os.environ}
    env.update(GOWORK="off", GOPROXY="off", GOMAXPROCS="2", GOFLAGS="-buildvcs=false")
    subprocess.run(["go", "build", "-p", "2", "-o", bins,
                    "./cmd/gelt-barbell-paper", "./cmd/gelt-execsim"],
                   cwd=drill.HERE.parents[1], env=env, check=True)
    for path in bins.iterdir():
        path.chmod(0o700)
    return bins


class SessionRefusals(unittest.TestCase):
    def test_crash_temp_count_after_kill_and_intent_checks(self):
        expected = {"fills": 1}
        entries = [{"Summary": expected}]
        history = dict(Entries=entries, Digest=drill.digest(drill.encode(entries)))
        marker = {"etf-buy.json": b"private-canary"}
        for count, fail_invoke, code in (
            (0, True, "CRASH"),
            (0, False, "CRASH_TEMP_NONE"),
            (2, False, "CRASH_TEMP_MULTI"),
            (1, False, None),
        ):
            before = {**marker, drill.HISTORY: drill.encode(dict(Entries=[]))}
            after = {**marker, drill.HISTORY: drill.encode(history)}
            after.update({f".budget-private-canary-{i}": b"pending" for i in range(count)})
            side_effect = drill.gate.Refusal("CRASH") if fail_invoke else subprocess.CompletedProcess([], 0, b"{}", b"")
            with self.subTest(count=count, fail_invoke=fail_invoke), redirect_stdout(io.StringIO()) as out, \
                    redirect_stderr(io.StringIO()) as err, \
                    patch.object(drill, "invoke", side_effect=side_effect if fail_invoke else None,
                                 return_value=None if fail_invoke else side_effect) as invoke, \
                    patch.object(drill, "inventory", side_effect=[before, after]) as inventory:
                args = (None, Path("/synthetic"), Path("publisher"), expected)
                if code:
                    with self.assertRaises(drill.gate.Refusal) as caught:
                        drill.crash_before_rename(*args)
                    self.assertEqual(caught.exception.args, (code,))
                else:
                    self.assertEqual(drill.crash_before_rename(*args), (b"pending", history))
                self.assertEqual(inventory.call_count, 1 if code == "CRASH" else 2)
                self.assertEqual((out.getvalue(), err.getvalue()), ("", ""))
                invoke.assert_called_once()
                self.assertTrue(invoke.call_args.kwargs.get("crash"))

    def test_invoke_crash_never_uses_strace_and_fails_closed(self):
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            cwd = Path(tmp)
            journal = drill.directory(cwd/"publisher")
            drill.put(journal/drill.HISTORY, b'{"Entries":[]}', drill.NOW)
            drill.put(journal/drill.BUDGET, b'{"old":1}', drill.NOW)
            drill.put(journal/"etf-buy.json", b'{"order":1}', drill.NOW)

            def fail_run(cmd, **kwargs):
                self.assertFalse(any("strace" in str(part) for part in cmd))
                return subprocess.CompletedProcess(cmd, 1, b"", b"boom")

            with patch.object(subprocess, "run", side_effect=fail_run) as run:
                with self.assertRaises(drill.gate.Refusal) as caught:
                    drill.invoke(0, cwd, "-reconcile-fills", journal, crash=True)
            self.assertEqual(caught.exception.args, ("CRASH",))
            run.assert_called_once()
            self.assertFalse((cwd/".torn-stage").exists())
            self.assertEqual(drill.read(journal/drill.HISTORY), b'{"Entries":[]}')
            self.assertEqual(drill.read(journal/drill.BUDGET), b'{"old":1}')
            self.assertNotIn(".budget-torn", drill.inventory(journal))

            def ok_run(cmd, **kwargs):
                self.assertFalse(any("strace" in str(part) for part in cmd))
                staged = Path(cmd[-1])
                drill.replace_file(staged/drill.HISTORY, b'{"Entries":[{"new":1}]}')
                drill.replace_file(staged/drill.BUDGET, b'{"new":2}')
                return subprocess.CompletedProcess(cmd, 0, b'{"ok":true}', b"")

            with patch.object(subprocess, "run", side_effect=ok_run) as run:
                res = drill.invoke(0, cwd, "-reconcile-fills", journal, crash=True)
            self.assertEqual(res.stdout, b'{"ok":true}')
            run.assert_called_once()
            self.assertFalse((cwd/".torn-stage").exists())
            self.assertEqual(drill.read(journal/drill.HISTORY), b'{"Entries":[{"new":1}]}')
            self.assertEqual(drill.read(journal/drill.BUDGET), b'{"old":1}')
            self.assertEqual(drill.read(journal/".budget-torn"), b'{"new":2}')
            self.assertEqual(drill.read(journal/"etf-buy.json"), b'{"order":1}')

    def test_drift_count_and_decode_are_distinct(self):
        for raw, code in (
            (b'{"fills":[]}', "DRIFT_FILL_COUNT"),
            (b'{"fills":[{},{"private-canary":1}]}', "DRIFT_FILL_COUNT"),
            (b'{"fills":[{"strategy_id":"wrong"}]}', "DRIFT_ID"),
            (b'{"fills":private-canary', "SESSION_DECODE"),
            (b'{"fills":[],"fills":[]}', "INVALID_INPUT"),
        ):
            result = subprocess.CompletedProcess([], 0, raw, b"")
            with self.subTest(code=code), tempfile.TemporaryDirectory(dir="/tmp") as tmp, \
                    redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()) as err, \
                    patch.object(drill, "invoke", return_value=result) as invoke:
                root = Path(tmp)
                state = drill.directory(root/"state")
                with self.assertRaises(drill.gate.Refusal) as caught:
                    drill.health(None, root, state, "pin", drill.demo.OPEN, {}, b"", b"", False)
                self.assertEqual(caught.exception.args, (code,))
                self.assertEqual((out.getvalue(), err.getvalue()), ("", ""))
                invoke.assert_called_once()

    def test_session_diagnostics_are_exact_and_opt_in(self):
        for failure, code in (
            (drill.gate.Refusal("CRASH_TEMP_NONE"), "CRASH_TEMP_NONE"),
            (drill.gate.Refusal("CRASH_TEMP_MULTI"), "CRASH_TEMP_MULTI"),
            (drill.gate.Refusal("DRIFT_FILL_COUNT"), "DRIFT_FILL_COUNT"),
            (None, "SESSION_DECODE"),  # Decode the malformed child result.
            (ValueError("private-canary"), "EXC_VALUE_ERROR"),  # Invocation failed before decode.
            (drill.gate.Refusal("SESSION_DECODE\nprivate-canary"), "EXC_REFUSAL_OTHER"),
        ):
            for enabled in (False, True):
                with self.subTest(code=code, enabled=enabled), tempfile.TemporaryDirectory(dir="/tmp") as tmp:
                    bins = drill.directory(Path(tmp)/"bin")
                    for name in ("gelt-barbell-paper", "gelt-execsim"):
                        (bins/name).touch(mode=0o700)
                    root = Path(tmp)/"private-canary"
                    child = subprocess.CompletedProcess([], 0, b"/private-canary", b"")
                    flags = ["--diagnostic-reason"] if enabled else []
                    with patch.object(assembler.drill, "invoke", side_effect=failure, return_value=child) as invoke, \
                            patch.object(assembler.gate.morning, "revision", return_value="1"*40), \
                            redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()) as err:
                        status = assembler.main(["--bin-dir", str(bins), "--out-dir", str(root), *flags])
                    invoke.assert_called_once()
                    expected = "Synthetic Stage 2 assembly refused\n"
                    if enabled:
                        expected += f"stage=soak_adverse_sessions reason={code}\n"
                    self.assertEqual((status, out.getvalue(), err.getvalue()), (1, "", expected))
                    self.assertFalse((root/assembler.MANIFEST).exists())


class KPIRefusals(unittest.TestCase):
    def test_expected_status_still_requires_matching_evidence(self):
        for adverse in (True, False):
            count = 4 if adverse else 5
            status = int(adverse)
            diagnostic = b"paper soak: partial_or_rejected\n" if adverse else b""
            doc = dict(tier3_locked=True, btc_floor_held=True, matched_fills=count,
                       partial_fills=status, verdict="FAIL" if adverse else "PASS",
                       unmatched_paper=0, unmatched_shadow=0, rejected=0,
                       min_fills=count, median_drift_bps="10.000000000000")
            if adverse:
                doc["reason"] = "partial_or_rejected"
            raw = drill.encode(doc)
            drill.check_kpi(subprocess.CompletedProcess([], status, raw, diagnostic), adverse, count)
            for rc, out, err, code in (
                (2, b"", b"private-canary", "KPI_EXIT_EMPTY"),
                (1-status, raw, diagnostic, "KPI_EXIT"),
                (status, b"", diagnostic, "KPI_EMPTY"),
                (status, raw, diagnostic+b"private-canary", "KPI_STDERR"),
                (status, b"private-canary", diagnostic, "KPI_DECODE"),
                (status, b'{"duplicate":1,"duplicate":2}', diagnostic, "KPI_DECODE"),
                (status, b"{}", diagnostic, "KPI_SCHEMA"),
                (status, drill.encode(dict(doc, median_drift_bps="invalid")), diagnostic, "KPI_SCHEMA"),
                (status, drill.encode(dict(doc, median_drift_bps="10.000000000001")), diagnostic, "KPI"),
                (status, drill.encode(dict(doc, tier3_locked=False)), diagnostic, "KPI"),
                (status, drill.encode(dict(doc, btc_floor_held=False)), diagnostic, "KPI"),
                (status, drill.encode(dict(doc, partial_fills=1-status)), diagnostic, "KPI"),
            ):
                result = subprocess.CompletedProcess([], rc, out, err)
                with self.subTest(adverse=adverse, code=code), patch.object(drill, "invoke", return_value=result) as invoke:
                    with self.assertRaises(drill.gate.Refusal) as caught:
                        drill.reports(Path("/synthetic"), None, adverse, [], count)
                    self.assertEqual(caught.exception.args, (code,))
                    self.assertEqual(invoke.call_count, 1)


class Soak(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory(dir="/tmp")
        cls.addClassCleanup(tmp.cleanup)
        cls.base = Path(tmp.name)
        cls.bins = build_binaries(cls.base)

    def cli(self, bins, code, *args):
        proc = subprocess.run([sys.executable, "-IS", drill.__file__, "--bin-dir", bins, *args],
                              env={}, cwd=self.base, capture_output=True, timeout=30)
        self.assertEqual(proc.returncode, code, proc.stderr)
        if code:
            self.assertEqual(proc.stdout, b"")
            self.assertEqual(proc.stderr, b"Synthetic soak refused\n")
        else:
            self.assertEqual(proc.stderr, b"")
        return proc.stdout

    def test_reproducible_compiled_tracks(self):
        raw = self.cli(self.bins, 0)
        self.assertEqual(raw, self.cli(self.bins, 0))
        report = json.loads(raw)
        self.assertEqual(report["git_rev"], drill.morning.revision(None))
        self.assertEqual(report["locks"], drill.verifier.LOCKS)
        self.assertIs(report["locks"]["tier3_locked"], True)
        self.assertIs(report["tier3_locked"], True)
        self.assertEqual(report["OwnerBTCFloor"], "0.000207247")
        for name, count, verdict in (("adverse", 4, "HOLD"), ("healthy", 5, "PASS")):
            run = report[name]
            self.assertEqual(run["git_rev"], report["git_rev"])
            self.assertEqual(run["unique_orders"], count)
            self.assertEqual(run["duplicates"], 0)
            self.assertEqual(run["accounting_drift_usd"], "0.00")
            self.assertEqual(run["soak"]["median_drift_bps"], "10.000000000000")
            self.assertEqual(run["soak"]["matched_fills"], count)
            self.assertEqual(run["packet2"]["verdict"], verdict)
            self.assertIs(run["packet2"]["activation"], False)
            self.assertEqual(run["packet2"]["signoff"]["status"], "UNSIGNED")
            self.assertEqual([r["at"][:10] for r in run["sessions"]], list(drill.DAYS))
        bad = report["adverse"]
        self.assertEqual(bad["soak"]["reason"], "partial_or_rejected")
        self.assertEqual(bad["packet2"]["gates"]["drag"]["reason"], "drag_kpi_or_trip")
        rows = bad["sessions"]
        self.assertEqual([r["units"] for r in rows], ["1", "1.25", "1.5", "1.5", "0"])
        self.assertEqual([r["crash_replayed"] for r in rows], [False, True, False, False, False])
        self.assertEqual([r["health"] for r in rows], ["HEALTHY"]*3+["BREAKER"]*2)
        self.assertEqual(rows[3]["projection"]["publisher_sha256"], rows[4]["projection"]["publisher_sha256"])
        self.assertEqual(rows[3]["projection"]["current"]["virtual_equity"], "425.00")
        self.assertEqual(rows[4]["projection"]["current"]["virtual_equity"], "500.00")
        self.assertEqual(rows[4]["preflight"], "READY")
        self.assertEqual(report["healthy"]["soak"]["verdict"], "PASS")
        for row in report["healthy"]["sessions"]:
            self.assertIs(row["breaker"], False)
            self.assertEqual(row["health"], "HEALTHY")

    def test_invalid_revision_and_output(self):
        for rev in ("", "0"*40, "a"*39, "G"*40):
            self.cli(self.bins, 1, "--git-rev", rev)
        self.cli(self.bins, 1, "--git-rev", "1"*40, "--git-rev", "2"*40)
        for path in (self.bins/"inside", self.base/".hidden", self.base/"xHOLDOUTx"):
            self.cli(self.bins, 1, "--out-dir", path)
            self.assertFalse(path.exists())

    def test_missing_binary_permissions_and_links(self):
        for name in ("gelt-execsim", "gelt-barbell-paper"):
            path = self.bins/name
            saved = self.base/name
            path.rename(saved)
            try:
                self.cli(self.bins, 1)
                path.symlink_to(saved)
                self.cli(self.bins, 1)
                path.unlink()
                saved.chmod(0o722)
                saved.rename(path)
                self.cli(self.bins, 1)
            finally:
                if saved.exists():
                    saved.replace(path)
                path.chmod(0o700)
        alias = self.base/"alias"
        alias.symlink_to(self.bins)
        self.cli(alias, 1)

    def refused(self):
        out = io.TextIOWrapper(io.BytesIO(), encoding="utf-8")
        with redirect_stderr(io.StringIO()) as err, redirect_stdout(out):
            self.assertEqual(drill.main(["--bin-dir", str(self.bins)]), 1)
        self.assertEqual(out.buffer.getvalue(), b"")
        self.assertEqual(err.getvalue(), "Synthetic soak refused\n")

    def test_swapped_binary_parent(self):
        executable = drill.demo.executable
        real = self.base/"real"

        def swap(binary):
            if not real.exists():
                self.bins.rename(real)
                self.bins.symlink_to(real)
            return executable(binary)

        try:
            with patch.object(drill.demo, "executable", swap):
                self.refused()
            self.assertTrue(self.bins.is_symlink())
        finally:
            if real.exists():
                self.bins.unlink()
                real.rename(self.bins)

    def test_unsafe_drag_input(self):
        put = drill.put
        changed = []

        def expose(path, *args):
            pin = put(path, *args)
            if path.name == "tape.json":
                path.chmod(0o644)
                changed.append(path)
            return pin

        with patch.object(drill, "put", expose):
            self.refused()
        self.assertEqual(len(changed), 1)

    def test_cash_and_sub_satoshi_floor(self):
        original = drill.snapshot
        for field in ("free_cash", "qty", "available"):
            def changed(at, units, mark):
                book = original(at, units, mark)
                if field == "free_cash":
                    book[field] = str(drill.D(book[field])+drill.D("0.01"))
                else:
                    book["positions"][0][field] = "0.000207246999999999"
                return book
            with self.subTest(field=field), patch.object(drill, "snapshot", changed):
                self.refused()

    def test_no_reboot_cannot_claim_success(self):
        original = drill.replay
        missed = []

        def omit(paper, root, journal):
            if list(journal.glob(".budget-*")):
                self.assertTrue((journal/"etf-buy.json").exists())
                self.assertEqual(drill.decode(drill.read(journal/drill.BUDGET))["virtual_cash"], "350.00")
                missed.append(True)
                return drill.encode(drill.decode(drill.read(journal/drill.HISTORY))["Entries"][-1]["Summary"])
            return original(paper, root, journal)

        with patch.object(drill, "replay", omit):
            self.refused()
        self.assertEqual(missed, [True])

    def test_corrupt_prior_commit_during_crash(self):
        original = drill.invoke
        damaged = []

        def change(fd, root, *args, **kwargs):
            result = original(fd, root, *args, **kwargs)
            if kwargs.get("crash"):
                path = root/"publisher"/"paper.jsonl"
                path.write_bytes(path.read_bytes()*2)
                damaged.append(True)
            return result

        with patch.object(drill, "invoke", change):
            self.refused()
        self.assertEqual(damaged, [True])

    def test_no_partial_release_without_terminal_proof(self):
        original = drill.replies
        invoke = drill.invoke
        attempted = []

        def unresolved(order, day, qty, partial):
            start, terminal = original(order, day, qty, partial)
            if partial:
                del terminal[0]["body"]["closed"]
                attempted.append(day)
            return start, terminal

        def require_hold(fd, root, *args, **kwargs):
            try:
                return invoke(fd, root, *args, **kwargs)
            finally:
                if kwargs.get("crash"):
                    self.assertTrue((root/"publisher"/"etf-buy.json").is_file())
                    attempted.append("held")

        with patch.object(drill, "replies", unresolved), patch.object(drill, "invoke", require_hold):
            self.refused()
        self.assertEqual(attempted, [2, "held"])

    def test_changed_publisher_summary_not_projected(self):
        original = drill.stage
        damaged = []

        def corrupt(folder, receipt, opening, source, units, mark, first):
            if mark == 100:
                book = drill.decode(drill.read(source))
                damaged.append(book["virtual_equity"])
                book["virtual_equity"] = "499.99"
                source.write_bytes(drill.encode(book))
            return original(folder, receipt, opening, source, units, mark, first)

        with patch.object(drill, "stage", corrupt):
            self.refused()
        self.assertEqual(damaged, ["500.00"])

    def test_unlatched_at_boundary(self):
        original = drill.latch
        removed = []

        def erase(folder, stop):
            if stop:
                path = folder/drill.LATCH
                removed.append(drill.decode(drill.read(path))["trigger"]["trigger_equity"])
                path.unlink()
            return original(folder, stop)

        with patch.object(drill, "latch", erase):
            self.refused()
        self.assertEqual(removed, ["425.00"])

    def test_compiled_median_over_limit(self):
        original = drill.invoke
        verdicts = []

        def wider(fd, root, *args, **kwargs):
            inject = args[0] == "-paper-soak-kpi" and root.name == "healthy"
            if inject:
                path = root/"shadow.jsonl"
                path.write_bytes(path.read_bytes().replace(b"149.85", b"149.835"))
            proc = original(fd, root, *args, **kwargs)
            if inject:
                kpi = json.loads(proc.stdout)
                verdicts.append((proc.returncode, kpi["reason"], kpi["median_drift_bps"]))
            return proc

        with patch.object(drill, "invoke", wider):
            self.refused()
        self.assertEqual(verdicts, [(1, "median_drift", "11.000000000000")])

    def test_packet_tamper_after_pin(self):
        original = drill.put
        damaged = []

        def change(path, value, now):
            pin = original(path, value, now)
            if path.name == drill.packet.MANIFEST:
                report = path.parent/drill.packet.FILES["soak"]
                report.write_bytes(report.read_bytes()+b" ")
                damaged.append(pin)
            return pin

        with patch.object(drill, "put", change):
            self.refused()
        self.assertEqual(len(damaged), 1)


if __name__ == "__main__":
    unittest.main()
