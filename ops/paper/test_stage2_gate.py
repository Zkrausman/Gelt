"""Synthetic contract fixtures only. No real account, service, or execution binary."""
from contextlib import redirect_stdout, redirect_stderr
from decimal import Decimal as D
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

from ops.paper import stage2_gate as gate
from ops.paper import soak_drill as drill
from ops.fleet import test_stage2_readiness as fixture
from ops.fleet.test_export_evidence_bundle import reports, tree, STAMP

REV = "abcdef1234"*4
LOCKS = dict(tier3_locked=True, owner_btc_floor="0.000207247", etf_cap="225.00",
             crypto_cap="225.00", reserve_cash="50.00", breaker_usd="425.00", drift_bps=10)
COMMON = dict(git_rev=REV, locks=LOCKS, activation=False, tier3_locked=True)
sha = fixture.sha


def synthetic_kpi(adverse):
    n = 4 if adverse else 5

    def stats(count):
        bps = "10.000000000000" if count else None
        return dict(matched_fills=count, median_drift_bps=bps, p95_drift_bps=bps,
                    max_drift_bps=bps, fee_delta_bps="0.000000000000")

    return dict(stats(n), verdict="FAIL" if adverse else "PASS", min_fills=n,
                by_sleeve=dict(crypto=stats(0), etf=stats(n)), by_side=dict(buy=stats(3), sell=stats(n-3)),
                unmatched_shadow=0, unmatched_paper=0, partial_fills=int(adverse), rejected=0,
                tier3_locked=True, btc_floor_held=True, **({"reason": "partial_or_rejected"} if adverse else {}))


def synthetic_sessions(folder, adverse):
    before, rows, bars = D(0), [], []
    amounts = ("1", "1.25", "1.5", "1.5", "0") if adverse else ("1", "1.5", "1", "1.5", "1")
    for i, day in enumerate(drill.DAYS):
        after = D(amounts[i])
        stop, closed, crash = adverse and i >= 3, adverse and i == 3, adverse and i == 1
        at = day+("T21:00:00Z" if closed else "T13:30:00Z")
        mark = D(100 if closed else 150)
        receipt = drill.forward(day, 225 if crash or stop else after*150)
        intent = drill.order_for(receipt, before, stop, closed)
        ledger = drill.ledger(before, i != 0)
        seed = drill.ledger(before, False)
        if before == 1:
            seed["positions"][0]["qty"] = "1.0"
        seed_hash = sha(drill.encode(seed))
        manifest = dict(origin=drill.gate.ORIGIN, OwnerBTCFloor=drill.FLOOR,
                        route="ROUTE_SHADOW_ONLY", tier3_locked=True, receipt_sha256=sha(drill.encode(receipt)),
                        snapshot_sha256=sha(drill.encode(drill.snapshot(at, before, mark))),
                        sleeve_budget_sha256=seed_hash)
        evidence = drill.directory(folder/day)
        for name, doc in (("manifest.json", manifest), ("receipt.json", receipt), ("publisher.json", ledger),
                          (drill.BUDGET, seed), ("snapshot.json", drill.snapshot(at, before, mark))):
            fixture.write(evidence/name, drill.encode(doc))
        projection = dict(current=drill.balances(before, mark), seed_sha256=seed_hash,
                          publisher_sha256=sha(drill.encode(ledger)), manifest_sha256=sha(drill.encode(manifest)))
        close = drill.balances(after, mark)
        rows.append(dict(at=at, units=str(after), equity=close["virtual_equity"], breaker=stop,
                         crash_replayed=crash, intent=intent, accounting_drift_usd="0.00", projection=projection,
                         preflight="BREAKER" if closed else "READY", health="BREAKER" if stop else "HEALTHY"))
        etf = dict(status="PARTIAL" if crash else "FILLED", side="buy" if after > before else "sell",
                   mid_usd=mark, price_usd=150, filled_qty=abs(after-before), fee_usd=0,
                   drift_bps=0, strategy_units=after)
        if closed:
            etf.update(status="DEFERRED", reason="NYSE_CLOSED", price_usd=0)
        crypto = dict(status="HOLD", mid_usd=100000, price_usd=0, filled_qty=0, fee_usd=0, drift_bps=0,
                      strategy_units=0)
        bars.append(dict(ts_utc=at, etf=etf, crypto=crypto, cash_usd=D(close["virtual_cash"]),
                         equity_usd=D(close["virtual_equity"]), inventory_btc=D(drill.FLOOR), halted=stop))
        before = after
    tiers = [dict(spread_multiplier=i, fills=4 if adverse else 5, partial=int(adverse), deferred=int(adverse),
                  breaker_trips=int(adverse), median_drift_bps=0, p95_drift_bps=0, max_drift_bps=0,
                  within_10bps_kpi=True, spread_drag_usd=0, fees_usd=0, total_drag_usd=0, bars=bars)
             for i in (1, 2, 3)]
    return rows, dict(schema="gelt.execsim.barbell_drag.v1", tier3_locked=True,
                      owner_btc_floor=D(drill.FLOOR), tiers=tiers)


class Gate(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(dir="/tmp")
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.root = drill.directory(self.base/"evidence")
        self.serial = 0
        self.prepare()

    def prepare(self):
        shadow = drill.directory(self.base/"source")
        fixture.make_daily(shadow)
        # Both modes use the exact Stage 2 caps in this synthetic population.
        with patch.object(fixture, "receipt", lambda inverse: dict(self.receipt(inverse),
                          etf_cap="225.00", crypto_cap="225.00")):
            fixture.make_books(shadow)
        fixture.make_options(shadow)
        sessions = drill.directory(self.root/"sessions")
        tracks = {}
        for name in ("adverse", "healthy"):
            adverse = name == "adverse"
            folder = drill.directory(self.root/"adverse" if adverse else self.base/"healthy")
            rows, drag = synthetic_sessions(drill.directory(sessions/name), adverse)
            kpi = synthetic_kpi(adverse)
            summary = folder/"rehearsal-summary.json"
            reports.write(summary, dict(fixture.synthetic_summary(), planner="external_dry_run"))
            ready = fixture.brief.evaluate(shadow, summary, fixture.NOW)
            reports.write(folder/"readiness.json", gate.morning.encoded(ready))
            reports.write(folder/"paper-soak-kpi.json", kpi)
            reports.write(folder/"barbell-drag.json", drag)
            hashes = {p.name: sha(p.read_bytes()) for p in folder.iterdir()}
            manifest = dict(schema="gelt.paper.packet2.inputs.v1", synthetic=True, tier3_locked=True,
                            as_of_utc=STAMP, route="ROUTE_SHADOW_ONLY", OwnerBTCFloor=drill.FLOOR,
                            breaker_usd="425.00", sha256=hashes)
            pin = reports.write(folder/gate.packet.MANIFEST, manifest)
            result = gate.packet.evaluate(folder, pin)
            self.assertEqual(result["verdict"], "HOLD" if adverse else "PASS")
            tracks[name] = dict(git_rev=REV, sessions=rows, unique_orders=kpi["min_fills"],
                                duplicates=0, accounting_drift_usd="0.00", soak=kpi, packet2=result)
        dest = self.root/"morning"
        with redirect_stdout(io.StringIO()):
            self.assertEqual(gate.morning.main(["--shadow-root", str(shadow), "--packet2-dir", str(folder),
                             "--as-of-utc", STAMP, "--manifest-sha256", pin, "--out-dir", str(dest)]), 0)
        self.original = (dest/"morning.json").read_bytes()
        self.paths = {k: self.root/v for k, v in gate.SOURCES.items()}
        # Future contract stand-ins live only in this disposable unit-test directory.
        self.docs = dict(morning=dict(json.loads(self.original), **COMMON),
                         soak=dict(COMMON, synthetic=True, OwnerBTCFloor=drill.FLOOR, **tracks),
                         healthcheck=dict(COMMON, healthy=True, manifest_sha256=
                             tracks["healthy"]["sessions"][-1]["projection"]["manifest_sha256"]))
        self.bind()

    receipt = staticmethod(fixture.receipt)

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
        self.docs["morning"] = json.loads(self.original)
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
