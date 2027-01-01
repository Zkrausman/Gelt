"""Offline receipt checks. Only the two frozen historical reports come from research."""
from contextlib import redirect_stderr, redirect_stdout
import hashlib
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

from ops.fleet import m6_carry_seal as seal
from ops.fleet import test_m6_datalake_audit as fixtures


# Captured from the compiled -cross-sleeve-carry on the FLEET-915 example.
CARRY = (
    b'{"tier3_locked":true,"owner_btc_floor":"0.000207247","owner_btc_floor_segregated":true,'
    b'"total_equity_usd":"500.00","reserve_usd":"50.00","options_usd":"0.00","account_halted":false,'
    b'"conservation_ok":true,"sweep_apy_pct":"4.25","opening_settled_idle_usd":"225.00",'
    b'"settled_crypto_idle_usd":"225.00","crypto_entry_required_usd":"150.75",'
    b'"scheduled_reclaim_usd":"0.00","reclaim_latency_bars":0,'
    b'"selected":{"mode":"bounded_sector_diversion","action":"DIVERT_DEFENSIVE","allocated_usd":"225.00",'
    b'"crypto_budget_usd":"0.00","diverted_usd":"112.50","tbill_parked_usd":"0.00",'
    b'"free_cash_usd":"112.50","unsettled_usd":"0.00","sweep_principal_usd":"112.50",'
    b'"daily_sweep_accrual_usd":"153/11680","tbill_etf":"","tbill_bps_per_side":0,'
    b'"tbill_switch_drag_usd":"0.00","tbill_round_trip_drag_usd":"0.00"},'
    b'"mode_comparison":[{"mode":"broker_usd_sweep","action":"SWEEP","allocated_usd":"225.00",'
    b'"crypto_budget_usd":"0.00","diverted_usd":"0.00","tbill_parked_usd":"0.00","free_cash_usd":"225.00",'
    b'"unsettled_usd":"0.00","sweep_principal_usd":"225.00","daily_sweep_accrual_usd":"153/5840",'
    b'"tbill_etf":"","tbill_bps_per_side":0,"tbill_switch_drag_usd":"0.00",'
    b'"tbill_round_trip_drag_usd":"0.00"},{"mode":"tbill_etf_carry","action":"PARK_TBILL",'
    b'"allocated_usd":"225.00","crypto_budget_usd":"0.00","diverted_usd":"0.00",'
    b'"tbill_parked_usd":"225.00","free_cash_usd":"0.00","unsettled_usd":"0.00",'
    b'"sweep_principal_usd":"0.00","daily_sweep_accrual_usd":"0.00","tbill_etf":"BIL",'
    b'"tbill_bps_per_side":10,"tbill_switch_drag_usd":"0.225","tbill_round_trip_drag_usd":"0.45"},'
    b'{"mode":"bounded_sector_diversion","action":"DIVERT_DEFENSIVE","allocated_usd":"225.00",'
    b'"crypto_budget_usd":"0.00","diverted_usd":"112.50","tbill_parked_usd":"0.00",'
    b'"free_cash_usd":"112.50","unsettled_usd":"0.00","sweep_principal_usd":"112.50",'
    b'"daily_sweep_accrual_usd":"153/11680","tbill_etf":"","tbill_bps_per_side":0,'
    b'"tbill_switch_drag_usd":"0.00","tbill_round_trip_drag_usd":"0.00"}]}\n'
)


def encode(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":")).encode()


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


class CarrySealTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        lake = Path(cls.enterClassContext(tempfile.TemporaryDirectory()))
        cls.lake = lake
        for name in (fixtures.BILLS, fixtures.SECTORS):
            fixtures.dataset(lake / name, "sip")
        audit = subprocess.run([sys.executable, "-IS", fixtures.audit.__file__, "--lake-dir", lake],
                               capture_output=True, check=True, timeout=5, env={})
        research = Path(__file__).resolve().parents[2] / "docs/research"
        cls.frozen = {seal.AUDIT: audit.stdout, seal.CARRY: CARRY,
                      seal.BILLS: (research / seal.BILLS).read_bytes(),
                      seal.SECTORS: (research / seal.SECTORS).read_bytes()}

    def setUp(self):
        self.tmp = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.inputs = self.tmp / "evidence"
        self.inputs.mkdir()
        for name, raw in self.frozen.items():
            (self.inputs / name).write_bytes(raw)
        self.file = self.tmp / "m6-equities-tbill-carry.seal.json"
        self.args = ["--evidence-dir", str(self.inputs), "--lake-dir", str(self.lake)]
        self.write = [*self.args, "--out-dir", str(self.tmp)]
        self.check = [*self.args, "--verify-dir", str(self.tmp)]
        self.enterContext(redirect_stderr(io.StringIO()))

    def synthetic(self):
        # Only this test process can substitute pins. No fixture is labeled historical.
        self.originals = self.frozen.copy()
        for name, folder, field, key in (
            (seal.BILLS, fixtures.BILLS, "tape_sha256", "tbill"),
            (seal.SECTORS, fixtures.SECTORS, "manifest_sha256", "gics11"),
        ):
            pin = json.loads((self.lake / folder / "manifest.json").read_bytes())["sha256"]
            batch = dict(schema="synthetic.test", synthetic=True, end_exclusive=1757548800,
                         rows=[], **{field: {key: pin}})
            self.originals[name] = encode(batch) + b"\n"
            (self.inputs / name).write_bytes(self.originals[name])
        self.enterContext(patch.dict(seal.PINS, {k: digest(self.originals[k])
                                                for k in (seal.BILLS, seal.SECTORS)}))

    def cli(self, status, *args):
        run = subprocess.run([sys.executable, "-IS", seal.__file__, *args], cwd=self.tmp,
                             env={}, capture_output=True, timeout=3)
        self.assertEqual(run.returncode, status, run.stderr)
        self.assertEqual(run.stderr, b"M6 carry seal failed\n" if status else b"")
        return run.stdout

    def test_unbound_healthy_audit_cannot_certify_historical_receipts(self):
        for name, raw in self.frozen.items():
            self.assertEqual(digest(raw), seal.PINS[name])
        self.assertEqual(self.cli(1, *self.write), b"")
        self.assertFalse(self.file.exists())
        with patch.object(seal.audit, "inspect_dataset", side_effect=AssertionError("opened bars")):
            self.assertEqual(seal.main(self.args), 1)
        self.synthetic()
        self.assertEqual(seal.main(self.write), 0)
        other = self.tmp / "other"
        other.mkdir(mode=0o700)
        fixtures.dataset(other / fixtures.BILLS, "sip")
        fixtures.dataset(other / fixtures.SECTORS, "iex")
        self.assertEqual(encode(fixtures.audit.audit(other)) + b"\n", self.frozen[seal.AUDIT])
        self.assertEqual(seal.main([*self.args[:-1], str(other), "--verify-dir", str(self.tmp)]), 1)
        report = json.loads((other / fixtures.SECTORS / "manifest.json").read_bytes())
        self.assertNotEqual(report["sha256"], json.loads(self.originals[seal.SECTORS])["manifest_sha256"]["gics11"])
        # Both headers match again. A changed payload still invalidates the audit.
        with tempfile.TemporaryDirectory() as tmp:
            lake = Path(tmp)
            m = fixtures.dataset(lake / fixtures.BILLS, "sip")
            fixtures.dataset(lake / fixtures.SECTORS, "sip")
            (lake / fixtures.BILLS / (m["trainval"]["BIL"] + ".json")).write_bytes(b"{}")
            self.assertEqual(seal.main([*self.args[:-1], str(lake), "--verify-dir", str(self.tmp)]), 1)

    def test_entry_point_and_provenance(self):
        self.synthetic()
        with redirect_stdout(io.TextIOWrapper(io.BytesIO())) as stream:
            self.assertEqual(seal.main(self.args), 0)
            raw = stream.buffer.getvalue()
        self.assertEqual(seal.main(self.write), 0)
        self.assertEqual(self.file.read_bytes(), raw)
        self.assertEqual(stat.S_IMODE(self.file.stat().st_mode), 0o600)
        self.assertEqual(seal.main(self.check), 0)
        self.assertEqual(seal.main(self.write), 1)
        self.assertEqual(self.file.read_bytes(), raw)
        doc = json.loads(raw)
        r = doc["receipt"]
        self.assertEqual(raw, encode(dict(receipt=r, sha256=digest(encode(r)))) + b"\n")
        self.assertIs(r["tier3_locked"], True)
        self.assertIs(r["holdout_materialized"], False)
        self.assertIs(r["activation"], False)
        self.assertEqual(r["options_live_unlock_usd"], "2500.00")
        self.assertEqual(r["end_exclusive"], 1757548800)
        self.assertEqual(encode(r["unproven_single_stock_backtests"]), b"0")
        sources = r["sources"]
        self.assertEqual({k: v["sha256"] for k, v in sources.items()},
                         {k: digest(v) for k, v in self.originals.items()})
        audit = sources[seal.AUDIT]
        self.assertEqual(audit["manifest_sha256"], {
            fixtures.BILLS: sources[seal.BILLS]["tape_sha256"]["tbill"],
            fixtures.SECTORS: sources[seal.SECTORS]["manifest_sha256"]["gics11"]})
        self.assertEqual(set(audit["datasets"]), {fixtures.BILLS, fixtures.SECTORS})
        for dataset in audit["datasets"].values():
            self.assertIs(dataset["healthy"], True)
            self.assertEqual(len(dataset["checks"]), 7)
            self.assertEqual(dataset["checks"][-1], "aligned_1288_pre_cutoff")
        for name, field in ((seal.BILLS, "tape_sha256"), (seal.SECTORS, "manifest_sha256")):
            source = sources[name]
            self.assertIs(source["synthetic"], True)
            self.assertEqual((source["kind"], source["rows"]), ("synthetic", 0))
            self.assertEqual(source[field], json.loads(self.originals[name])[field])
        self.assertIs(sources[seal.CARRY]["synthetic"], True)
        self.assertEqual(sources[seal.CARRY]["kind"], "synthetic")

    def test_historical_pin_contract(self):
        bills = json.loads(self.frozen[seal.BILLS])
        sectors = json.loads(self.frozen[seal.SECTORS])
        self.assertEqual((len(bills["rows"]), len(sectors["rows"])), (36, 24))
        self.assertEqual(bills["tape_sha256"]["tbill"],
                         "06fd9d3d026a09182eef3c055311526c27a8257ce276f29d09f6154225260e96")
        self.assertEqual(sectors["manifest_sha256"]["gics11"],
                         "11457ee4b93b5847d386daaee65e8aee97683c51f8750cb0d6a9e4a68ee9eedb")
        self.assertEqual(sectors["end_exclusive"], 1757548800)
        funds = set(fixtures.SYMBOLS) | {"QQQ", "SMH"}
        for batch in (bills, sectors):
            self.assertIs(batch["tier3_locked"], True)
            self.assertIs(batch["holdout_materialized"], False)
            self.assertIs(batch["synthetic"], False)
            self.assertEqual((batch["status"], batch["route"]), ("NOT_QUALIFIED", "ROUTE_SHADOW_ONLY"))
            self.assertEqual(batch["aligned_sessions"], 1288)
            self.assertEqual({(r["window"], r["observations"], r["etf_sessions"]) for r in batch["rows"]},
                             {("bear_2022", 251, 251), ("trainval", 921, 632)})
        self.assertEqual({r["id"] for r in bills["rows"]}, {
            "idle_cash_0pct", "bil_idle_confirm_5d_minhold_10d",
            "sgov_idle_confirm_5d_minhold_10d", "bil_idle_confirm_10d_minhold_20d"})
        self.assertEqual({r["id"] for r in sectors["rows"]}, {
            "macro6_control", "gics11_def_top1_lowvol_spy200",
            "gics11_def_top2_invvol_spy200", "gics11_def_top2_hysteresis_10d"})
        for row in sectors["rows"]:
            self.assertLessEqual(set(row["top_held_symbols"]), funds)

    def test_earlier_input_replaced_during_read(self):
        self.synthetic()
        original_read = seal.read

        def replace(folder, name, info):
            if name == seal.CARRY:
                (self.inputs / seal.AUDIT).write_bytes(b"{}")
            return original_read(folder, name, info)

        with patch.object(seal, "read", replace):
            self.assertEqual(seal.main(self.write), 1)
        self.assertFalse(self.file.exists())

    def test_inventory_and_exact_producer_bytes(self):
        self.synthetic()
        self.assertEqual(seal.main(self.write), 0)
        valid = self.file.read_bytes()
        self.file.unlink()
        for name, raw in self.originals.items():
            path = self.inputs / name
            for bad in (None, raw[:-1], raw + b" ", b'{"tier3_locked":true,' + raw[1:]):
                with self.subTest(name=name, size=bad and len(bad)):
                    if bad is None:
                        path.unlink()
                    else:
                        path.write_bytes(bad)
                    self.assertEqual(seal.main(self.write), 1)
                    self.assertFalse(self.file.exists())
                    self.file.write_bytes(valid)
                    self.assertEqual(seal.main(self.check), 1)
                    self.file.unlink()
            path.write_bytes(raw)
        (self.inputs / "single-stock.json").write_text("{}")
        self.assertEqual(seal.main(self.write), 1)
        self.assertFalse(self.file.exists())

    def test_modified_receipts(self):
        self.synthetic()
        for name, old, new in (
            (seal.AUDIT, b'"healthy":true', b'"healthy":1'),
            (seal.AUDIT, b'"aligned_1288_pre_cutoff"', b'"unchecked"'),
            (seal.BILLS, b'"rows":[]', b'"rows":[{"holdout_materialized":true}]'),
            (seal.BILLS, b'"tape_sha256"', b'"missing"'),
            (seal.BILLS, b'"tbill":"', b'"tbill":"0'),
            (seal.SECTORS, b'"end_exclusive":1757548800', b'"end_exclusive":1757548801'),
            (seal.SECTORS, b'"rows":[]', b'"rows":[{"symbol":"AAPL"}]'),
            (seal.SECTORS, b'"synthetic":true', b'"synthetic":false'),
            (seal.CARRY, b'"conservation_ok":true', b'"conservation_ok":false'),
            (seal.CARRY, b'"tier3_locked":true', b'"tier3_locked":false'),
            (seal.CARRY, b'"selected":{', b'"selected":{"ts":1757548800,'),
        ):
            with self.subTest(name=name, old=old):
                path = self.inputs / name
                raw = self.originals[name]
                self.assertIn(old, raw)
                path.write_bytes(raw.replace(old, new, 1))
                self.assertEqual(seal.main(self.write), 1)
                self.assertFalse(self.file.exists())
                path.write_bytes(raw)

    def test_rehashed_forgery_and_missing_digest(self):
        self.synthetic()
        self.assertEqual(seal.main(self.write), 0)
        raw = self.file.read_bytes()
        for path, value in (
            (["tier3_locked"], 1), (["options_live_unlock_usd"], 2500),
            (["holdout_materialized"], 0), (["unproven_single_stock_backtests"], 1),
            (["ts"], 1757548800), (["sources", seal.CARRY, "synthetic"], False),
            (["sources", seal.BILLS, "sha256"], None),
            (["sources", seal.SECTORS, "manifest_sha256", "gics11"], "0" * 64),
            (["sources", seal.AUDIT, "manifest_sha256", fixtures.BILLS], None),
        ):
            with self.subTest(path=path):
                receipt = json.loads(raw)["receipt"]
                obj = receipt
                for key in path[:-1]:
                    obj = obj[key]
                if value is None:
                    del obj[path[-1]]
                else:
                    obj[path[-1]] = value
                self.file.write_bytes(encode(dict(receipt=receipt, sha256=digest(encode(receipt)))) + b"\n")
                self.assertEqual(seal.main(self.check), 1)
        for bad in (raw[:-1], raw + b"{}", raw.replace(b'"sha256":', b'"sha256":"", "sha256":', 1),
                    encode(dict(receipt=json.loads(raw)["receipt"])) + b"\n",
                    raw.replace(json.loads(raw)["sha256"].encode(), b"0" * 64)):
            self.file.write_bytes(bad)
            self.assertEqual(seal.main(self.check), 1)

    def test_paths_and_file_types(self):
        self.synthetic()
        with patch.object(os, "open", side_effect=AssertionError("restricted traversal")):
            self.assertEqual(seal.main(["--evidence-dir", "/SEALED-HoLdOuT-fake", *self.args[2:]]), 1)
        self.assertEqual(seal.main([*self.args, "--out-dir", str(self.inputs)]), 1)
        for path in (self.lake, self.lake / fixtures.BILLS, self.lake / fixtures.SECTORS):
            self.assertEqual(seal.main([*self.args, "--out-dir", str(path)]), 1)
            self.assertFalse((path / seal.FILENAME).exists())
        alias = self.tmp / "alias"
        alias.symlink_to(self.tmp)
        self.assertEqual(seal.main(["--evidence-dir", str(alias / "evidence"), *self.args[2:]]), 1)
        self.file.symlink_to(self.inputs / seal.CARRY)
        self.assertEqual(seal.main(self.write), 1)
        self.assertEqual(seal.main(self.check), 1)
        self.file.unlink()
        path = self.inputs / seal.CARRY
        original = path.rename(self.tmp / "original")
        path.symlink_to(original)
        self.assertEqual(seal.main(self.write), 1)
        path.unlink()
        os.link(original, path)
        self.assertEqual(seal.main(self.write), 1)
        path.unlink()
        os.mkfifo(path)
        self.assertEqual(self.cli(1, *self.args), b"")


if __name__ == "__main__":
    unittest.main()
