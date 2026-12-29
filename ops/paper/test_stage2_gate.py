"""Exercise real offline producers on synthetic inputs. No account or service access."""
from contextlib import redirect_stdout, redirect_stderr
import io
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.paper import stage2_gate as gate
from ops.paper import soak_drill as drill
from ops.paper.test_soak_drill import build_binaries
from ops.fleet.test_export_evidence_bundle import reports, tree, digest

LOCKS = dict(tier3_locked=True, owner_btc_floor="0.000207247", etf_cap="225.00",
             crypto_cap="225.00", reserve_cash="50.00", breaker_usd="425.00", drift_bps=10)


def command(script, *args, cwd, success=True):
    result = subprocess.run([sys.executable, "-IS", script, *args], env={}, cwd=cwd,
                            stdin=subprocess.DEVNULL, capture_output=True, timeout=45)
    if result.returncode != int(not success) or (success and result.stderr):
        raise AssertionError((script, result.returncode, result.stderr))
    return result.stdout


def summary_args(root, revision):
    return ["--stage2-summary", "--git-rev", revision,
            "--morning-sha256", digest(root/"morning/morning.json"), "--soak-sha256", digest(root/"soak.json"),
            "--manifest-sha256", digest(root/"sessions/healthy/2025-07-02/manifest.json"),
            "--out", root/"healthcheck.json"]


class Gate(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory(dir="/tmp")
        cls.addClassCleanup(tmp.cleanup)
        base = Path(tmp.name)
        cls.original = base/"generation"
        cls.revision = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
        cls.health = drill.HERE/"healthcheck.py"
        # The drill invokes the actual morning CLI on its original healthy packet before cleanup.
        cls.soak_raw = command(drill.__file__, "--bin-dir", build_binaries(base), "--git-rev", cls.revision,
                               "--out-dir", cls.original, cwd=base)
        cls.health_raw = command(cls.health, *summary_args(cls.original, cls.revision), cwd=base)

    def setUp(self):
        tmp = tempfile.TemporaryDirectory(dir="/tmp")
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.root = shutil.copytree(self.original, self.base/"evidence")
        self.serial = 0
        self.paths = {k: self.root/v for k, v in gate.SOURCES.items()}
        self.docs = {k: json.loads(path.read_bytes()) for k, path in self.paths.items()}
        self.pins = {k: digest(path) for k, path in self.paths.items()}

    def verify_cli(self, root, success=True):
        args = ["--evidence-dir", root, "--out-dir", self.base/("review-"+root.name)]
        for key, name in gate.SOURCES.items():
            args.extend(["--"+key+"-sha256", digest(root/name)])
        raw = command(gate.__file__, *args, cwd=self.base, success=success)
        result = json.loads(raw)
        self.assertEqual(result["verdict"], "READY_FOR_OWNER_REVIEW" if success else "HOLD")
        self.assertIs(result["activation"], False)
        self.assertEqual(result["signoff"], "UNSIGNED")
        if success:
            self.assertEqual(len(result["gates"]), 12)
            self.assertEqual(set(result["gates"].values()), {"PASS"})
            self.assertEqual(result["git_rev"], self.revision)
            self.assertEqual(result["locks"], LOCKS)
            self.assertIs(result["locks"]["tier3_locked"], True)
        return result

    def test_original_producers_and_missing_session(self):
        self.assertEqual(self.paths["soak"].read_bytes(), self.soak_raw)
        self.assertEqual(self.paths["healthcheck"].read_bytes(), self.health_raw)
        for key, doc in self.docs.items():
            self.assertEqual(self.paths[key].read_bytes(), gate.morning.encoded(doc))
            self.assertEqual(doc["git_rev"], self.revision)
            self.assertIs(doc["locks"]["tier3_locked"], True)
            self.assertEqual(doc["locks"], LOCKS)
        for name in gate.stage.health.BARBELL_NAMES + gate.stage.audit.CAPPED_NAMES:
            receipt = json.loads((self.original/"morning/shadow/barbell-forward"/name).read_bytes())
            self.assertEqual((receipt["etf_cap"], receipt["crypto_cap"], receipt["reserve_cash"]),
                             ("225.00", "225.00", "50.00"))
        for key, expected in (("adverse", "HOLD"), ("healthy", "PASS")):
            track = self.docs["soak"][key]
            self.assertEqual(track["git_rev"], self.revision)
            self.assertEqual(track["packet2"]["verdict"], expected)
            for day in drill.DAYS:
                folder = self.original/"sessions"/key/day
                self.assertEqual({p.name for p in folder.iterdir()},
                    {"manifest.json", "receipt.json", "snapshot.json", "publisher.json", "sleeve-budget.json"})
        self.assertTrue(self.docs["soak"]["adverse"]["sessions"][1]["crash_replayed"])
        self.assertEqual(self.docs["soak"]["adverse"]["sessions"][-1]["health"], "BREAKER")
        self.verify_cli(self.original)
        (self.root/"sessions/adverse/2025-06-27/publisher.json").unlink()
        self.assertEqual(self.verify_cli(self.root, False)["gates"]["adverse"], "FAIL")

    def test_real_morning_generations_cannot_exchange_health(self):
        other = shutil.copytree(self.original, self.base/"other",
                                ignore=shutil.ignore_patterns("morning", "healthcheck.json"))
        packet = self.docs["soak"]["healthy"]["packet2"]
        morning = self.original/"morning"
        raw = command(gate.morning.__file__, "--shadow-root", morning/"shadow",
                      "--packet2-dir", morning/"packet2", "--git-rev", self.revision,
                      "--manifest-sha256", packet["sha256"][gate.packet.MANIFEST],
                      "--as-of-utc", packet["as_of_utc"], "--out-dir", other/"morning", cwd=self.base)
        self.assertNotEqual(raw, self.paths["morning"].read_bytes())
        health = command(self.health, *summary_args(other, self.revision), cwd=self.base)
        self.verify_cli(other)
        self.paths["healthcheck"].write_bytes(health)
        self.assertEqual(self.verify_cli(self.root, False)["gates"]["healthcheck"], "FAIL")

    def test_summary_binds_files_and_refuses_overwrite(self):
        args = summary_args(self.root, self.revision)
        target = self.paths["healthcheck"]
        command(self.health, *args, cwd=self.base, success=False)
        self.assertEqual(target.read_bytes(), self.health_raw)
        target.unlink()
        for flag in ("--git-rev", "--morning-sha256", "--soak-sha256", "--manifest-sha256"):
            changed = args.copy()
            changed[args.index(flag)+1] = "a"*(40 if flag == "--git-rev" else 64)
            command(self.health, *changed, cwd=self.base, success=False)
            self.assertFalse(target.exists())
        target.symlink_to(self.paths["soak"])
        command(self.health, *args, cwd=self.base, success=False)
        self.assertTrue(target.is_symlink())
        target.unlink()
        self.root.chmod(0o750)
        command(self.health, *args, cwd=self.base, success=False)
        self.root.chmod(0o700)
        alias = self.base/"alias"
        alias.symlink_to(self.root)
        command(self.health, *args[:-1], alias/target.name, cwd=self.base, success=False)
        self.assertFalse(target.exists())
        self.docs["soak"]["healthy"]["git_rev"] = "b"*40
        self.paths["soak"].write_bytes(gate.morning.encoded(self.docs["soak"]))
        command(self.health, *summary_args(self.root, self.revision), cwd=self.base, success=False)
        self.assertFalse(target.exists())
        target.write_bytes(self.health_raw)
        target.chmod(0o600)
        self.assertEqual(self.verify_cli(self.root, False)["gates"]["revision"], "FAIL")

    def bind(self, join=True):
        self.pins = {}
        for key, doc in self.docs.items():
            if key == "healthcheck" and join:
                doc.update(morning_sha256=self.pins["morning"], soak_sha256=self.pins["soak"])
            self.pins[key] = reports.write(self.paths[key], gate.morning.encoded(doc))

    def args(self):
        self.serial += 1
        self.out = self.base/f"out-{self.serial}"
        args = ["--evidence-dir", str(self.root), "--out-dir", str(self.out)]
        for key, pin in self.pins.items():
            args.extend(["--"+key+"-sha256", pin])
        return args

    def invoke(self, failed=None, args=None):
        with redirect_stdout(io.StringIO()) as out, redirect_stderr(io.StringIO()) as err, \
                patch("socket.socket", side_effect=AssertionError), patch("subprocess.run", side_effect=AssertionError):
            status = gate.main(args or self.args())
        report = json.loads(out.getvalue())
        self.assertEqual(err.getvalue(), "")
        self.assertEqual(status, int(bool(failed)), report)
        self.assertEqual(report["verdict"], "HOLD" if failed else "READY_FOR_OWNER_REVIEW")
        if failed:
            self.assertEqual(report["gates"][failed], "FAIL", report)
        self.assertIs(report["activation"], False)
        self.assertEqual(report["signoff"], "UNSIGNED")
        return report

    def test_unsigned_repeatable_private_cli(self):
        before = tree(self.root)
        result = self.invoke()
        first = tree(self.out)
        self.assertEqual(set(first), {gate.JSON, gate.MD})
        self.assertEqual(set(result["gates"].values()), {"PASS"})
        self.assertEqual(result["sha256"], self.pins)
        self.assertEqual(result["options"], dict(status="shadow_only", options_live_unlock_usd="2500.00"))
        process = subprocess.run([sys.executable, "-IS", gate.__file__, *self.args()], env={}, cwd=self.base,
                                 capture_output=True, timeout=10)
        self.assertEqual((process.returncode, process.stderr), (0, b""))
        self.assertEqual(process.stdout, gate.morning.encoded(result))
        self.assertEqual(self.out.stat().st_mode, stat.S_IFDIR | 0o700)
        for name, (raw, _) in first.items():
            self.assertEqual((self.out/name).read_bytes(), raw)
            self.assertEqual((self.out/name).stat().st_mode, stat.S_IFREG | 0o600)
        self.assertEqual(tree(self.root), before)
        self.assertFalse(list(self.base.rglob("OWNER_APPROVED")))

    def test_current_unextended_producers_hold(self):
        del self.docs["morning"]["git_rev"], self.docs["morning"]["locks"]
        self.docs["healthcheck"] = {"healthy": True}
        soak = self.docs["soak"]
        for track in (soak["adverse"], soak["healthy"]):
            del track["git_rev"]
        del soak["git_rev"], soak["locks"]
        self.bind(join=False)
        report = self.invoke("revision")
        self.assertIsNone(report["git_rev"])
        self.assertIsNone(report["options"])

    def test_revision_and_exact_locks(self):
        for doc in (*self.docs.values(), self.docs["soak"]["adverse"], self.docs["soak"]["healthy"]):
            for bad in (None, "unknown", "abc1234", "0"*40, "B"*40, "f"*40):
                with patch.dict(doc, git_rev=bad):
                    self.bind()
                    self.invoke("revision")
        for doc in self.docs.values():
            for key, bad in (("tier3_locked", 1), ("owner_btc_floor", "0.000207246"),
                             ("etf_cap", "224.99"), ("crypto_cap", "225.01"), ("reserve_cash", "50"),
                             ("breaker_usd", "424.99"), ("drift_bps", 11), ("drift_bps", True)):
                with patch.dict(doc, locks=dict(LOCKS, **{key: bad})):
                    self.bind()
                    self.invoke("inputs" if key == "tier3_locked" else "locks")
            with patch.dict(doc, activation=True):
                self.bind()
                self.invoke("inputs")
            with patch.dict(doc):
                del doc["locks"]
                self.bind()
                self.invoke("locks")

    def test_mixed_individually_valid_generations(self):
        self.invoke()
        original = self.docs["healthcheck"].copy()
        # A separate valid, byte-distinct generation with the same revision and clock.
        data = self.paths["soak"].read_bytes()+b" "
        self.pins["soak"] = reports.write(self.paths["soak"], data)
        self.docs["healthcheck"]["soak_sha256"] = self.pins["soak"]
        self.pins["healthcheck"] = reports.write(self.paths["healthcheck"], self.docs["healthcheck"])
        self.invoke()
        self.pins["healthcheck"] = reports.write(self.paths["healthcheck"], original)
        self.invoke("healthcheck")

    def test_mixed_passing_packet_and_resealed_adverse_corruption(self):
        shutil.copytree(self.root/"morning/packet2", self.base/"healthy")
        # A valid alternate healthy Packet #2 with a different rehearsal byte stream.
        for track, folder, name in (("healthy", self.base/"healthy", "rehearsal-summary.json"),
                                    ("adverse", self.root/"adverse", "barbell-drag.json")):
            with self.subTest(track=track), patch.dict(self.docs["soak"][track]):
                path = folder/name
                manifest = folder/gate.packet.MANIFEST
                doc = json.loads(manifest.read_bytes())
                if track == "healthy":
                    data = path.read_bytes()+b" "
                else:
                    drag = gate.packet.decode(path.read_bytes())
                    drag["tiers"][0]["bars"][3]["cash_usd"] = 49
                    data = (reports.encode(drag)+"\n").encode()
                doc["sha256"][name] = reports.write(path, data)
                alternate = gate.packet.evaluate(folder, reports.write(manifest, doc))
                self.assertEqual(alternate["verdict"], "PASS" if track == "healthy" else "HOLD")
                self.docs["soak"][track]["packet2"] = alternate
                self.bind()
                self.invoke(track)

    def test_tamper_missing_and_false_green(self):
        for name in ("morning/reports/readiness.json", "morning/shadow/options-audit/options.audit.json",
                     "morning/packet2/packet2-manifest.json", "adverse/barbell-drag.json",
                     "morning/packet2/paper-soak-kpi.json", "morning/reports/owner-decision-packet2.md"):
            path = self.root/name
            raw = path.read_bytes()
            stamp = path.stat().st_mtime_ns
            path.write_bytes(raw+b" ")
            self.invoke("adverse" if name.startswith("adverse") else
                        "healthy" if "kpi" in name or name.endswith(".md") else "morning")
            path.write_bytes(raw)
            os.utime(path, ns=(stamp, stamp))
        soak = self.docs["soak"]
        for key in ("adverse", "healthy"):
            with patch.dict(soak):
                del soak[key]
                self.bind()
                self.invoke("revision")
            run = soak[key]
            adverse = key == "adverse"
            for obj, field, bad in (
                (run, "duplicates", False), (run, "sessions", run["sessions"][:4]),
                (run["sessions"][4], "breaker", not adverse),
                (run["sessions"][3], "health", "HEALTHY" if adverse else "BREAKER"),
                (run["sessions"][1], "crash_replayed", not adverse),
                (run["sessions"][2]["projection"], "seed_sha256", "4"*64),
                (run["sessions"][0]["projection"]["current"], "virtual_cash", "49.00"),
                (run["packet2"], "verdict", "PASS" if adverse else "HOLD"),
                (run["packet2"]["signoff"], "status", "SIGNED"),
                (run["packet2"]["sha256"], "readiness.json", "a"*64),
                (run["soak"], "median_drift_bps", "10.000000000001"),
                (run["soak"], "btc_floor_held", False),
            ):
                with self.subTest(key=key, field=field), patch.dict(obj, {field: bad}):
                    self.bind()
                    self.invoke(key)
        self.bind()
        for change in (dict(healthy=1), dict(healthy=False), dict(reason="BREAKER"),
                       dict(morning_sha256="a"*64), dict(manifest_sha256="b"*64)):
            with patch.dict(self.docs["healthcheck"], **change):
                self.bind(join=False)
                self.invoke("healthcheck")

    def test_no_secret_echo_or_parser_diagnostics(self):
        canary = "FIXTURE_VALUE_1589"
        for name in ("APCA_API_KEY_ID", "APCA_API_SECRET_KEY", "Api-Secret", "bearer", "access_token"):
            with patch.dict(self.docs["soak"]["adverse"]["sessions"][0], {name: canary}):
                self.bind()
                report = self.invoke("redaction")
                for raw, _ in tree(self.out).values():
                    for text in (canary, name):
                        self.assertNotIn(text.encode(), raw)
                self.assertFalse(report["sha256"])
        for raw in (b'{"note":"B\\u0065arer FIXTURE_VALUE_1589"}', b'{"a":1,"a":2}', b'{"a":NaN}', b'\xff'):
            self.paths["soak"].write_bytes(raw)
            self.invoke("redaction" if b"note" in raw else "inputs")
        self.invoke("inputs", self.args()+["--invalid", canary])
        self.assertFalse(self.out.exists())

    def test_unsafe_inputs_and_output(self):
        for name in (".hidden", "extra", "hOlDoUt", "OWNER_APPROVED"):
            path = self.root/name
            path.touch(mode=0o600)
            self.invoke("integrity")
            path.unlink()
        path = self.paths["soak"]
        saved = self.base/"saved"
        path.rename(saved)
        self.invoke("inputs")
        path.symlink_to(saved)
        self.invoke("inputs")
        path.unlink()
        os.mkfifo(path, 0o600)
        self.invoke("inputs")
        path.unlink()
        path.hardlink_to(saved)
        self.invoke("inputs")
        path.unlink()
        saved.rename(path)
        path.chmod(0o644)
        self.invoke("inputs")
        path.chmod(0o600)
        alias = self.base/"alias"
        alias.symlink_to(self.root)
        args = self.args()
        args[1] = str(alias)
        self.invoke("inputs", args)
        for restricted in ("preHOLDOuTpost", ".hidden", "OWNER_APPROVED"):
            args = self.args()
            args[3] = str(self.base/restricted)
            self.invoke("inputs", args)
            self.assertFalse((self.base/restricted).exists())
        args = self.args()
        args[3] = str(self.root/"new")
        self.invoke("inputs", args)
        self.assertFalse((self.root/"new").exists())
        args = self.args()
        self.out.mkdir(mode=0o700)
        self.invoke("publication", args)

    def test_external_pins_and_interrupted_publication(self):
        for key in self.pins:
            with patch.dict(self.pins, {key: "1"*64}):
                self.invoke("pins")
        args = self.args()
        self.invoke("inputs", args[:-2])
        self.invoke("inputs", args+args[-2:])
        original = gate.bundle.Output.write

        def change(out, name, *args, **kwargs):
            if name == gate.JSON:
                self.paths["soak"].touch()
            original(out, name, *args, **kwargs)

        with patch.object(gate.bundle.Output, "write", change):
            self.invoke("publication")
        self.assertEqual(tree(self.out), {})


if __name__ == "__main__":
    unittest.main()
