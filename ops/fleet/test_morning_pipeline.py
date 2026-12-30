"""Disposable frozen evidence only. Exercise the unchanged producer entry points."""
from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import morning_pipeline as morning
from ops.fleet import test_stage2_readiness as fixtures
from ops.fleet.test_export_evidence_bundle import STAMP, reports, tree
from ops.fleet.test_er20_companion_audit import NAMES, trio


class Morning(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.shadow, self.inputs = self.base/"source", self.base/"packet"
        for path in (self.shadow, self.inputs):
            path.mkdir(mode=0o700)
        self.daily = fixtures.make_daily(self.shadow)
        fixtures.make_books(self.shadow)
        fixtures.make_options(self.shadow)
        self.summary = self.inputs/"rehearsal-summary.json"
        reports.write(self.summary, fixtures.synthetic_summary())
        reports.write(self.inputs/"paper-soak-kpi.json", reports.soak())
        reports.write(self.inputs/"barbell-drag.json", reports.drag())
        self.ready = self.inputs/"readiness.json"
        self.manifest = self.inputs/morning.packet.MANIFEST
        self.bind(self.shadow)
        self.serial = 0

    def bind(self, root, stamp=STAMP):
        # This independent synthetic preparer runs before the pipeline.
        report = fixtures.brief.evaluate(root, self.summary, fixtures.NOW)
        self.assertEqual(report["verdict"], "READINESS_PASS")
        fixtures.write(self.ready, fixtures.brief.canonical(report)+b"\n")
        self.pin(stamp)

    def pin(self, stamp=STAMP):
        doc = dict(schema="gelt.paper.packet2.inputs.v1", synthetic=True, tier3_locked=True,
                   as_of_utc=stamp, route="ROUTE_SHADOW_ONLY", OwnerBTCFloor="0.000207247",
                   breaker_usd="425.00", sha256={name: fixtures.sha((self.inputs/name).read_bytes())
                                                for name in morning.packet.FILES.values()})
        self.digest = reports.write(self.manifest, doc)

    def forward(self, mode):
        folder = self.base/mode
        folder.mkdir(mode=0o700)
        for name in NAMES[mode][:2]:
            fixtures.write(folder/name, (self.shadow/"barbell-forward"/name).read_bytes())
        fixtures.write(folder/NAMES[mode][2], fixtures.encoded(trio(mode)[2]))
        return ["--er20-dir", str(folder), "--mode", mode]

    def args(self, *extra, out=None):
        self.serial += 1
        self.dest = out or self.base/f"out-{self.serial}"
        return ["--shadow-root", str(self.shadow), "--as-of-utc", STAMP,
                "--packet2-dir", str(self.inputs), "--manifest-sha256", self.digest,
                "--out-dir", str(self.dest), *extra]

    def cli(self, *extra, passed=False, out=None, published=True, readout=False):
        args = self.args(*extra, out=out)
        result = subprocess.run([sys.executable, "-IS", morning.__file__, *args], env={},
                                cwd=self.base, stdin=subprocess.DEVNULL, capture_output=True, timeout=10)
        self.assertEqual(result.returncode, 0 if passed else 1, (result.stdout, result.stderr))
        if readout:
            self.readout = result.stderr.decode()
        else:
            self.assertEqual(result.stderr, b"")
        report = json.loads(result.stdout)
        self.assertEqual(report["verdict"], "PASS" if passed else "HOLD")
        self.assertEqual(report["signoff"], "UNSIGNED")
        self.assertIs(report["activation"], False)
        if published:
            self.assertEqual(result.stdout, (self.dest/morning.JSON).read_bytes())
            self.assertEqual(morning.markdown(report), (self.dest/morning.MD).read_bytes())
        return report

    def test_repeatable_chain_private_and_unsigned(self):
        before = tree(self.shadow), tree(self.inputs)
        report = self.cli(passed=True)
        first = self.dest
        self.assertEqual(self.cli(passed=True), report)
        self.assertEqual((tree(self.shadow), tree(self.inputs)), before)
        self.assertEqual(report["as_of_utc"], STAMP)
        self.assertIsNone(report["failed_stage"])
        self.assertEqual(report["git_rev"], subprocess.check_output(
            ["git", "rev-parse", "HEAD"], cwd=Path(morning.__file__).parents[2], text=True).strip())
        self.assertEqual(report["locks"], dict(tier3_locked=True, owner_btc_floor="0.000207247",
                         etf_cap="225.00", crypto_cap="225.00", reserve_cash="50.00",
                         breaker_usd="425.00", drift_bps=10))
        self.assertIs(report["locks"]["tier3_locked"], True)
        self.assertEqual(report["stages"]["er20"], {"verdict": "NOT_RUN", "sha256": None})
        for key, name in (("shadow_export", "shadow/bundle_manifest.json"),
                          ("packet_export", "packet2/packet2-manifest.json"),
                          ("readiness", "reports/readiness.json"),
                          ("packet2", "reports/owner-decision-packet2.json")):
            self.assertEqual(report["stages"][key], dict(verdict="PASS",
                             sha256=fixtures.sha((first/name).read_bytes())))
        self.assertEqual(tree(first/"packet2"), before[1])
        self.assertEqual((first/"reports/readiness.json").read_bytes(), self.ready.read_bytes())
        for path in [first, *first.rglob("*")]:
            self.assertNotEqual(path.name, "OWNER_APPROVED")
            if path.is_dir():
                self.assertEqual(path.lstat().st_mode, stat.S_IFDIR | 0o700)
            else:
                self.assertEqual(path.lstat().st_mode, stat.S_IFREG | 0o600)
                self.assertEqual(path.lstat().st_nlink, 1)
                self.assertEqual(path.read_bytes(), (self.dest/path.relative_to(first)).read_bytes())

    def calibration(self):
        folder = self.shadow/"options-audit"
        audit = (folder/"options.audit.json").read_bytes()
        doc = json.loads(audit)
        del doc["aggregate"]
        empty = dict(samples=0, rejected_zero_bid=0, rejected_wide_spread=0, median_spread_drag_bps=None,
                     p90_spread_drag_bps=None, min_underlying_move_usd=None, natural_debit_usd=None,
                     natural_close_usd=None)
        spy = dict(empty, samples=4, median_spread_drag_bps="4000/7", p90_spread_drag_bps="2000/3",
                   min_underlying_move_usd=0.15, natural_debit_usd=0.5, natural_close_usd=0.35)
        doc.update(schema="gelt.options.calibration.v1", audit_sha256=fixtures.sha(audit),
                   input_sha256=fixtures.sha((folder/"observed-at.txt").read_bytes()),
                   roots=dict(SPY=spy, QQQ=empty, IBIT=empty))
        path = folder/"options.calibration.json"
        fixtures.write(path, fixtures.encoded(doc)+b"\n")
        return path, doc

    def test_optional_calibration_frozen_and_exact(self):
        def output_bytes():
            return {name: data for name, (data, _) in tree(self.dest).items()}

        baseline = self.cli("--calibration-readout", "json", passed=True)
        original = output_bytes()
        path, doc = self.calibration()
        os.utime(path, (1, 1))
        before = tree(self.shadow)
        self.assertEqual(self.cli(passed=True), baseline)
        self.assertEqual(self.cli("--calibration-readout", "json", passed=True, readout=True), baseline)
        summary = json.loads(self.readout)
        self.assertEqual(output_bytes(), original)
        self.assertEqual(summary["sha256"], fixtures.sha(path.read_bytes()))
        self.assertEqual(summary["last_session"], "2025-07-02")
        self.assertEqual(summary["roots"]["SPY"], dict(doc["roots"]["SPY"], min_underlying_move_usd="0.15",
                         natural_debit_usd="0.5", natural_close_usd="0.35"))
        self.assertEqual(self.cli("--calibration-readout", "markdown", passed=True, readout=True), baseline)
        md = self.readout
        self.assertEqual(output_bytes(), original)
        self.assertIn("| SPY | 4000/7 | 2000/3 | 0.15 |", md)
        for name in ("QQQ", "IBIT"):
            self.assertIn(f"| {name} | — | — | — |", md)
        self.assertEqual(tree(self.shadow), before)
        self.assertEqual((self.dest/"reports/readiness.json").read_bytes(), self.ready.read_bytes())

    def test_early_close_holiday_and_weekend_calibration(self):
        # July 3 is a short session. The options audit still runs at 21:15 UTC.
        path, doc = self.calibration()
        audit = (path.parent/"options.audit.json").read_bytes()
        clock = (path.parent/"observed-at.txt").read_bytes()
        captures = self.shadow/"options-snapshots"
        first, second = clock.decode().splitlines()
        old = captures/second.split("=")[0]
        raw = old.read_bytes().replace(b"2025-07-02T19:45", b"2025-07-03T16:59")
        raw = raw.replace(b"2025-07-02", b"2025-07-03")
        name = fixtures.sha(raw)+".json"
        fixtures.write(captures/name, raw)
        short = f"{first}\n{name}=2025-07-03T16:59:01Z\n".encode()
        updated = fixtures.encoded(dict(doc, input_sha256=fixtures.sha(short)))+b"\n"

        def summary(at, tape, companion):
            now, _ = morning.stage.audit.stamp(at)
            return morning.stage.audit.calibration_summary(
                self.shadow, audit, tape, companion, morning.stage.health.publication_directory, now)

        self.assertTrue(summary("2025-07-03T21:14:59Z", clock, path.read_bytes()))
        self.assertFalse(summary("2025-07-03T21:15:00Z", clock, path.read_bytes()))
        self.assertFalse(summary("2025-07-03T16:59:00Z", short, updated))
        for at in ("2025-07-03T20:00:00Z", "2025-07-03T21:15:00Z", "2025-07-04T21:15:00Z",
                   "2025-07-06T23:59:59Z", "2025-07-07T21:14:59Z"):
            self.assertEqual(summary(at, short, updated)["last_session"], "2025-07-03")
        self.assertFalse(summary("2025-07-07T21:15:00Z", short, updated))

        # A newer date must itself be an exchange session.
        holiday = raw.replace(b"2025-07-03", b"2025-07-04")
        filename = fixtures.sha(holiday)+".json"
        fixtures.write(captures/filename, holiday)
        tape = f"{first}\n{filename}=2025-07-04T16:59:01Z\n".encode()
        companion = fixtures.encoded(dict(doc, input_sha256=fixtures.sha(tape)))+b"\n"
        self.assertFalse(summary("2025-07-04T21:15:00Z", tape, companion))

    def test_calibration_preserves_stage2_morning_contract(self):
        from ops.paper import stage2_gate as gate

        # Stage 2 requires both books to use fixed caps, including inverse vol.
        self.shadow = self.base/"fixed-caps"
        self.shadow.mkdir(mode=0o700)
        fixtures.make_daily(self.shadow)
        receipt = fixtures.receipt
        with patch.object(fixtures, "receipt", lambda i: dict(receipt(i), etf_cap="225.00", crypto_cap="225.00")):
            fixtures.make_books(self.shadow)
        fixtures.make_options(self.shadow)
        self.bind(self.shadow)
        self.calibration()
        report = self.cli("--calibration-readout", "json", passed=True, readout=True)
        evidence = gate.Evidence()
        ready, _ = gate.morning_bundle(evidence, self.dest, report)
        evidence.verify()
        self.assertEqual(ready["verdict"], "READINESS_PASS")

    def test_invalid_calibration_holds_before_packet(self):
        path, doc = self.calibration()
        for change in (dict(schema="wrong"), dict(input_sha256="1"*64), dict(audit_sha256="0"*64),
                       dict(options_live_unlock_usd="500.00"), dict(tier3_locked=False),
                       dict(roots=dict(doc["roots"], SPY=dict(doc["roots"]["SPY"], min_underlying_move_usd=-1)))):
            fixtures.write(path, fixtures.encoded(dict(doc, **change))+b"\n")
            report = self.cli("--calibration-readout", "json")
            self.assertEqual(report["failed_stage"], "options_calibration")
            self.assertNotIn("options_calibration", report)
            self.assertFalse((self.dest/"reports/owner-decision-packet2.json").exists())
        path.unlink()
        path.symlink_to(self.base/"absent")
        self.assertEqual(self.cli()["failed_stage"], "options_calibration")

    def test_calibration_changed_after_validation(self):
        path, _ = self.calibration()
        original = morning.packet.main

        def change(argv):
            result = original(argv)
            path.write_bytes(b"{}")
            return result

        with patch.object(morning.packet, "main", change), redirect_stdout(io.StringIO()) as out:
            self.assertEqual(morning.main(self.args()), 1)
        report = json.loads(out.getvalue())
        self.assertEqual(report["failed_stage"], "integrity")
        self.assertNotIn("options_calibration", report)

    def test_revision_override_and_refusals(self):
        supplied = "1a"*20
        self.assertEqual(self.cli("--git-rev", supplied, passed=True)["git_rev"], supplied)
        for value in ("", "0"*40, "a"*39, "B"*40, "g"*40, supplied+"\n"):
            report = self.cli("--git-rev", value, published=False)
            self.assertIsNone(report["git_rev"])
            self.assertFalse(self.dest.exists())
        self.cli("--git-rev", supplied, "--git-rev", supplied, published=False)
        with patch("subprocess.run", side_effect=subprocess.TimeoutExpired("git", 5)), \
                redirect_stdout(io.StringIO()) as out:
            self.assertEqual(morning.main(self.args()), 1)
            self.assertIsNone(json.loads(out.getvalue())["git_rev"])

    def test_same_date_independently_passing_bundles_do_not_join(self):
        a = self.cli(passed=True)
        other = self.base/"other"
        other.mkdir(mode=0o700)
        fixtures.make_daily(other)
        fixtures.make_books(other)
        fixtures.make_options(other)
        name = fixtures.brief.audit.CAPPED_NAMES[0]
        receipt = other/"barbell-forward"/name
        doc = json.loads(receipt.read_bytes())
        doc["equity"] = "501.00"
        fixtures.write(receipt, fixtures.encoded(doc))
        lifecycle = other/"barbell-lifecycle"/fixtures.brief.audit.CAPPED_REPORT
        life = json.loads(lifecycle.read_bytes())
        life["books"][0]["receipt_sha256"] = fixtures.sha(receipt.read_bytes())
        fixtures.write(lifecycle, fixtures.encoded(life)+b"\n")
        original, self.shadow = self.shadow, other
        self.bind(other)
        b = self.cli(passed=True)
        self.assertNotEqual(a["stages"]["readiness"], b["stages"]["readiness"])
        self.shadow = original
        before = tree(self.inputs)
        mixed = self.cli()
        self.assertEqual(mixed["failed_stage"], "readiness")
        self.assertEqual(mixed["stages"]["readiness"]["sha256"], a["stages"]["readiness"]["sha256"])
        self.assertEqual(mixed["stages"]["packet_export"], b["stages"]["packet_export"])
        self.assertFalse((self.dest/"reports/owner-decision-packet2.json").exists())
        self.assertEqual(tree(self.inputs), before)

    def test_exact_bytes_common_clock_and_staged_rehearsal(self):
        reports.write(self.summary, dict(fixtures.synthetic_summary(), planner="external_dry_run"))
        self.bind(self.shadow)
        self.cli(passed=True)
        fixtures.write(self.ready, self.ready.read_bytes()+b" ")
        self.pin()
        self.assertEqual(morning.packet.evaluate(self.inputs, self.digest)["verdict"], "PASS")
        self.assertEqual(self.cli()["failed_stage"], "readiness")
        self.bind(self.shadow, "2025-07-03T00:16:00Z")
        self.assertEqual(self.cli()["failed_stage"], "packet_export")

    def test_er20_both_modes_and_aligned_but_wrong_baselines(self):
        for mode in NAMES:
            args = self.forward(mode)
            report = self.cli(*args, passed=True)
            audit = self.dest/"reports/er20.json"
            self.assertEqual(json.loads(audit.read_bytes())["verdict"], "ALIGNED")
            self.assertEqual(report["stages"]["er20"],
                             dict(verdict="PASS", sha256=fixtures.sha(audit.read_bytes())))
            for name in NAMES[mode][:2]:
                path = self.base/mode/name
                raw = path.read_bytes()
                doc = json.loads(raw)
                doc["equity"] = "530.00"
                fixtures.write(path, fixtures.encoded(doc))
                self.assertEqual(morning.er20.audit(path.parent, mode, STAMP[:10]+"T00:00:00Z")
                                 ["verdict"], "ALIGNED")
                failed = self.cli(*args)
                self.assertEqual(failed["failed_stage"], "er20")
                self.assertEqual(failed["stages"]["packet2"]["verdict"], "HOLD")
                fixtures.write(path, raw)

    def test_er20_bad_history_missing_and_partial_arguments(self):
        args = self.forward("fixed")
        path = self.base/"fixed"/NAMES["fixed"][2]
        er = json.loads(path.read_bytes())
        er["crypto_tape_sha256"] = "f"*64
        fixtures.write(path, fixtures.encoded(er))
        self.assertEqual(self.cli(*args)["failed_stage"], "er20")
        path.unlink()
        self.assertEqual(self.cli(*args)["stages"]["er20"]["verdict"], "HOLD")
        for half in (args[:2], args[2:]):
            self.assertEqual(self.cli(*half)["failed_stage"], "inputs")

    def test_missing_unsafe_and_stale_sources(self):
        path = self.daily/"snapshot.json"
        backup = self.base/"saved"
        path.rename(backup)
        self.cli()
        path.symlink_to(backup)
        self.cli()
        path.unlink()
        os.link(backup, path)
        self.cli()
        backup.unlink()
        path.chmod(0o640)
        self.cli()
        path.chmod(0o600)
        self.daily.parent.chmod(0o750)
        self.cli()
        self.daily.parent.chmod(0o700)
        self.cli(passed=True)
        os.utime(self.shadow/"options-audit/options.ledger.json", (1, 1))
        self.assertEqual(self.cli()["failed_stage"], "shadow_export")

    def test_packet_hash_and_failure_propagate(self):
        saved = self.digest
        self.digest = "0"*64
        self.assertEqual(self.cli()["failed_stage"], "packet_export")
        self.digest = saved
        reports.write(self.inputs/"paper-soak-kpi.json", dict(reports.soak(), verdict="HOLD"))
        self.cli()
        self.pin()
        self.assertEqual(self.cli()["stages"]["packet_export"]["verdict"], "HOLD")
        self.ready.chmod(0o644)
        self.cli()

    def test_refuse_output_alias_and_unsafe_parent(self):
        link = self.base/"link"
        link.symlink_to(self.base)
        self.cli(out=link/"alias", published=False)
        self.assertFalse((self.base/"alias").exists())
        self.cli(out=self.shadow/"inside", published=False)
        self.assertFalse((self.shadow/"inside").exists())
        self.cli(passed=True)
        before = tree(self.dest)
        self.cli(out=self.dest, published=False)
        self.assertEqual(tree(self.dest), before)
        self.base.chmod(0o755)
        self.cli(published=False)
        self.assertFalse(self.dest.exists())

    def test_reader_errors_and_post_check_mutation(self):
        for module, key in ((morning.stage, "readiness"), (morning.packet, "packet2")):
            with patch.object(module, "main", return_value=1), redirect_stdout(io.StringIO()) as out:
                self.assertEqual(morning.main(self.args()), 1)
                self.assertEqual(json.loads(out.getvalue())["failed_stage"], key)
        original = morning.packet.main
        def change(argv):
            result = original(argv)
            (self.dest/"shadow/barbell-forward/barbell.forward.json").write_bytes(b"{}")
            return result
        with patch.object(morning.packet, "main", change), redirect_stdout(io.StringIO()) as out:
            self.assertEqual(morning.main(self.args()), 1)
            self.assertEqual(json.loads(out.getvalue())["failed_stage"], "integrity")

    def test_no_probes_and_no_torn_pass_on_rename_error(self):
        self.calibration()
        args = self.args(*self.forward("fixed"), "--git-rev", "a"*40)
        with patch("socket.socket", side_effect=AssertionError), patch("subprocess.run", side_effect=AssertionError), \
                patch.object(Path, "home", side_effect=AssertionError), redirect_stdout(io.StringIO()), \
                patch.object(morning.stage.health, "probe", side_effect=AssertionError):
            self.assertEqual(morning.main(args), 0)
        rename = os.rename
        def fail(src, dst, **kwargs):
            if dst == morning.JSON.name:
                raise OSError("synthetic")
            rename(src, dst, **kwargs)
        with patch("os.rename", fail), redirect_stdout(io.StringIO()) as out:
            self.assertEqual(morning.main(self.args()), 1)
            self.assertEqual(json.loads(out.getvalue())["verdict"], "HOLD")
        for name in (morning.MD, morning.JSON):
            self.assertFalse((self.dest/name).exists())
        self.assertFalse(list(self.dest.rglob(".seal-*")))

    def test_invalid_inputs_and_ambiguous_invocations(self):
        self.digest = "-invalid"
        self.cli(published=False)
        self.digest = fixtures.sha(self.manifest.read_bytes())
        self.cli("--as-of-utc", STAMP, published=False)
        self.cli("--er20-dir", "", "--mode", "fixed", published=False)
        self.inputs.rename(self.base/"absent")
        self.assertEqual(self.cli()["failed_stage"], "packet_export")

    def test_changed_or_unsafe_outputs_never_seal_pass(self):
        original = morning.bundle.Output.write
        for filename in ("shadow/bundle_manifest.json", "morning.md"):
            def corrupt(output, name, *args, **kwargs):
                original(output, name, *args, **kwargs)
                if name == morning.MD:
                    (output.path/filename).chmod(0o640)
            with patch.object(morning.bundle.Output, "write", corrupt), redirect_stdout(io.StringIO()) as out:
                self.assertEqual(morning.main(self.args()), 1)
                self.assertEqual(json.loads(out.getvalue())["verdict"], "HOLD")
                self.assertFalse((self.dest/morning.JSON).exists())
                self.assertFalse((self.dest/morning.MD).exists())

    def test_export_replaced_before_readiness(self):
        original = morning.bundle.main
        def altered(argv):
            code = original(argv)
            if "--shadow-root" in argv:
                path = self.dest/"shadow/barbell-forward"/NAMES["fixed"][0]
                path.unlink()
                path.symlink_to(self.shadow/"barbell-forward"/path.name)
            return code
        with patch.object(morning.bundle, "main", altered), redirect_stdout(io.StringIO()) as out:
            self.assertEqual(morning.main(self.args()), 1)
            result = json.loads(out.getvalue())
            self.assertEqual(result["failed_stage"], "shadow_export")
            self.assertEqual(result["verdict"], "HOLD")
