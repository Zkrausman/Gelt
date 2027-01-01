"""Offline CLI tests with standalone fixtures and the two public M6 batch receipts."""
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


CLI = Path(__file__).resolve().with_name("milestone_seals_index.py")
NAMES = {"M1": "stage2-gate.json", "M2": "collar-calibration.seal.json",
         "M3": "batch21-vintage.seal.json", "M4": "core-binary-slimming.seal.json",
         "M5": "tier3-fee-audit.seal.json", "M6": "m6-equities-tbill-carry.seal.json"}

# Exact stdout of gelt-lifecycle -seal-tier3-fee-audit. Preserve Go field order.
FEES = (
    b'{"schema":"gelt.synthetic.tier3_fee_audit.seal.v1","synthetic":true,"tier3_locked":true,'
    b'"options_live_unlock_usd":"2500.00","route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED",'
    b'"live_allocated":"0.00","owner_btc_floor":"0.000207247","small500_reserve_usd":"50.00",'
    b'"small500_breaker_usd":"425.00","fixed_options_comparison":{"debit_usd":"105",'
    b'"contracts_per_side":2,"fee_per_contract_usd":"0.65","round_trip_spread_bps":"20",'
    b'"round_trip_cost_usd":"2.81","breakeven_bps":"5620/21"},"maker":{"venue":{"status":"PASS",'
    b'"tier3_locked":true,"crypto":{"exit_usd":"10","current":{"drag_bps":"14","drag_usd":"0.014",'
    b'"min_order_usd":"10","settlement_days":0},"candidate":{"drag_bps":"12","drag_usd":"0.012",'
    b'"min_order_usd":"10","settlement_days":0}},"etf":{"exit_usd":"1","current":{"drag_bps":"1",'
    b'"drag_usd":"0.0001","min_order_usd":"1","settlement_days":1},"candidate":{"drag_bps":"1",'
    b'"drag_usd":"0.0001","min_order_usd":"1","settlement_days":1}}},"crypto_fee_bps_per_side":"10",'
    b'"equal_cost_equity_usd":"281000/117","scaling":[{"equity_usd":"500","per_sleeve_usd":"225",'
    b'"barbell_round_trip_usd":"0.585","barbell_net_return_basis_usd":"449.7075",'
    b'"barbell_breakeven_bps":"260000/19987","barbell_cost_bps_of_equity":"11.7",'
    b'"fixed_options_cost_bps_of_equity":"56.2","options_minus_barbell_usd":"2.225"},'
    b'{"equity_usd":"1000","per_sleeve_usd":"450","barbell_round_trip_usd":"1.17",'
    b'"barbell_net_return_basis_usd":"899.415","barbell_breakeven_bps":"260000/19987",'
    b'"barbell_cost_bps_of_equity":"11.7","fixed_options_cost_bps_of_equity":"28.1",'
    b'"options_minus_barbell_usd":"1.64"},{"equity_usd":"1500","per_sleeve_usd":"675",'
    b'"barbell_round_trip_usd":"1.755","barbell_net_return_basis_usd":"1349.1225",'
    b'"barbell_breakeven_bps":"260000/19987","barbell_cost_bps_of_equity":"11.7",'
    b'"fixed_options_cost_bps_of_equity":"281/15","options_minus_barbell_usd":"1.055"},'
    b'{"equity_usd":"2000","per_sleeve_usd":"900","barbell_round_trip_usd":"2.34",'
    b'"barbell_net_return_basis_usd":"1798.83","barbell_breakeven_bps":"260000/19987",'
    b'"barbell_cost_bps_of_equity":"11.7","fixed_options_cost_bps_of_equity":"14.05",'
    b'"options_minus_barbell_usd":"0.47"},{"equity_usd":"2500","per_sleeve_usd":"1125",'
    b'"barbell_round_trip_usd":"2.925","barbell_net_return_basis_usd":"2248.5375",'
    b'"barbell_breakeven_bps":"260000/19987","barbell_cost_bps_of_equity":"11.7",'
    b'"fixed_options_cost_bps_of_equity":"11.24","options_minus_barbell_usd":"-0.115"}]},'
    b'"taker":{"venue":{"status":"PASS","tier3_locked":true,"crypto":{"exit_usd":"10",'
    b'"current":{"drag_bps":"29","drag_usd":"0.029","min_order_usd":"10","settlement_days":0},'
    b'"candidate":{"drag_bps":"27","drag_usd":"0.027","min_order_usd":"10","settlement_days":0}},'
    b'"etf":{"exit_usd":"1","current":{"drag_bps":"1","drag_usd":"0.0001","min_order_usd":"1",'
    b'"settlement_days":1},"candidate":{"drag_bps":"1","drag_usd":"0.0001","min_order_usd":"1",'
    b'"settlement_days":1}}},"crypto_fee_bps_per_side":"25","equal_cost_equity_usd":"70250/63",'
    b'"scaling":[{"equity_usd":"500","per_sleeve_usd":"225","barbell_round_trip_usd":"1.26",'
    b'"barbell_net_return_basis_usd":"449.37","barbell_breakeven_bps":"140000/4993",'
    b'"barbell_cost_bps_of_equity":"25.2","fixed_options_cost_bps_of_equity":"56.2",'
    b'"options_minus_barbell_usd":"1.55"},{"equity_usd":"1000","per_sleeve_usd":"450",'
    b'"barbell_round_trip_usd":"2.52","barbell_net_return_basis_usd":"898.74",'
    b'"barbell_breakeven_bps":"140000/4993","barbell_cost_bps_of_equity":"25.2",'
    b'"fixed_options_cost_bps_of_equity":"28.1","options_minus_barbell_usd":"0.29"},'
    b'{"equity_usd":"1500","per_sleeve_usd":"675","barbell_round_trip_usd":"3.78",'
    b'"barbell_net_return_basis_usd":"1348.11","barbell_breakeven_bps":"140000/4993",'
    b'"barbell_cost_bps_of_equity":"25.2","fixed_options_cost_bps_of_equity":"281/15",'
    b'"options_minus_barbell_usd":"-0.97"},{"equity_usd":"2000","per_sleeve_usd":"900",'
    b'"barbell_round_trip_usd":"5.04","barbell_net_return_basis_usd":"1797.48",'
    b'"barbell_breakeven_bps":"140000/4993","barbell_cost_bps_of_equity":"25.2",'
    b'"fixed_options_cost_bps_of_equity":"14.05","options_minus_barbell_usd":"-2.23"},'
    b'{"equity_usd":"2500","per_sleeve_usd":"1125","barbell_round_trip_usd":"6.3",'
    b'"barbell_net_return_basis_usd":"2246.85","barbell_breakeven_bps":"140000/4993",'
    b'"barbell_cost_bps_of_equity":"25.2","fixed_options_cost_bps_of_equity":"11.24",'
    b'"options_minus_barbell_usd":"-3.49"}]},"carry":[{"cash_usd":"50","hold_days":72,'
    b'"sweep_annual_bps":"350","tbill_net_annual_bps":"450","cost_bps_per_side":"10",'
    b'"net_difference_usd_x365":"-0.5","preferred":"broker_usd_sweep"},{"cash_usd":"50",'
    b'"hold_days":73,"sweep_annual_bps":"350","tbill_net_annual_bps":"450","cost_bps_per_side":"10",'
    b'"net_difference_usd_x365":"0","preferred":"broker_usd_sweep"},{"cash_usd":"50","hold_days":74,'
    b'"sweep_annual_bps":"350","tbill_net_annual_bps":"450","cost_bps_per_side":"10",'
    b'"net_difference_usd_x365":"0.5","preferred":"tbill_etf"}],'
    b'"sha256":"7e221556d22c4c34ddf64981f7f8adf218090bf45fd36acd8868411294e02555"}\n'
)


def digest(raw):
    return sha256(raw).hexdigest()


def encode(value, *, sort=True):
    return json.dumps(value, sort_keys=sort, separators=(",", ":")).encode()


def envelope(receipt, lf=False):
    payload = encode(receipt) + (b"\n" if lf else b"")
    return encode(dict(receipt=receipt, sha256=digest(payload))) + b"\n"


def carry():
    # Reconstruct the fixed public projection only. No lake or bars are read.
    bills, sectors = "trainval-tbill-etf-2-1d", "trainval-gics11-etf-16-1d"
    checks = ("private_directory manifest_digest pre_cutoff_manifest private_files "
              "bar_digests single_feed aligned_1288_pre_cutoff").split()
    datasets = {k: dict(healthy=True, checks=checks) for k in (bills, sectors)}
    audit = encode(dict(tier3_locked=True, healthy=True, datasets=datasets)) + b"\n"
    manifests = {}
    sources = {
        "m6-datalake-audit.json": dict(kind="audit_summary", sha256=digest(audit),
                                        manifest_sha256=manifests, datasets=datasets),
        "fleet-915.json": dict(kind="synthetic", synthetic=True, mode="bounded_sector_diversion",
                               sha256="d634d84b35b0a867db9cea9a29b5fdf725ecf07e3b5de7d812e0bf8e5792b8ee"),
    }
    for name, field, key, dataset in (
        ("batch51-tbill-carry.json", "tape_sha256", "tbill", bills),
        ("batch52-gics11-rotation.json", "manifest_sha256", "gics11", sectors),
    ):
        raw = (CLI.parents[2] / "docs/research" / name).read_bytes()
        batch = json.loads(raw)
        manifests[dataset] = batch[field][key]
        sources[name] = dict(kind="historical", synthetic=False, schema=batch["schema"],
                             sha256=digest(raw), rows=len(batch["rows"]), **{field: batch[field]})
    return dict(schema="gelt.m6-equities-tbill-carry.seal.v1", tier3_locked=True, sources=sources,
                activation=False, route="ROUTE_SHADOW_ONLY", status="NOT_QUALIFIED",
                holdout_materialized=False, end_exclusive=1757548800,
                unproven_single_stock_backtests=0, options_live_unlock_usd="2500.00")


def fixtures():
    gates = ("inputs pins revision locks morning options adverse healthy healthcheck "
             "redaction integrity publication").split()
    stage = dict(schema="gelt.paper.stage2_gate.v1", verdict="READY_FOR_OWNER_REVIEW",
                 signoff="UNSIGNED", activation=False, git_rev="a"*40, gates=dict.fromkeys(gates, "PASS"),
                 locks=dict(tier3_locked=True, owner_btc_floor="0.000207247", etf_cap="225.00",
                            crypto_cap="225.00", reserve_cash="50.00", breaker_usd="425.00", drift_bps=10),
                 options=dict(status="shadow_only", options_live_unlock_usd="2500.00"),
                 sha256={key: digest(key.encode()) for key in ("morning", "soak", "healthcheck")})
    collar = dict(schema="gelt.execsim.collar_calibration.seal.v1", synthetic=True, tier3_locked=True,
                  quote_units_normalized=True,
                  quotes_sha256="79f6e7da859c3b28aa32493abd5bc2a886f5126a87b1766e2e9486188e9ae6c5",
                  observations_sha256="f20154b4cb6b045cb55696645e570488b224a78fe1c370e669a68bc4aa194636",
                  orders=2, fills=1, full_fills=0, fill_rate_bps="5000.000000000000",
                  full_fill_rate_bps="0.000000000000", intended_notional_usd="300",
                  filled_notional_usd="100", unfinished_notional_usd="200",
                  exposure_completion_bps="3333.333333333333", exposure_shortfall_bps="6666.666666666667")
    names = ("cftc.csv alfred.csv cftc.csv.json alfred.csv.json releases.json normalized.json "
             "manifest.json sloos.json sloos-receipt.json dol.json dol-receipt.json").split()
    batch = dict(schema="gelt.batch21.vintage.seal.v1", tier3_locked=True, causal=True,
                 status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", historical_verified=False,
                 activation=False, holdout_materialized=False, index_sha256=digest(b"index"),
                 inputs_sha256={name: digest(name.encode()) for name in names})
    graph = dict(schema="gelt.core-binary-slimming.v1", tier3_locked=True, layer_inversions=0,
                 wiring_debt_rows=0, architecture=dict(graph_sha256=digest(b"architecture")),
                 default=dict(graph_sha256=digest(b"default")), legacy_batches=dict(graph_sha256=digest(b"legacy")))
    return {"M1": encode(stage) + b"\n", "M2": encode(collar, sort=False) + b"\n",
            "M3": envelope(batch, lf=True), "M4": envelope(graph), "M5": FEES, "M6": envelope(carry())}


class IndexTest(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.folder = self.root / "private-directory"
        self.folder.mkdir()
        self.files = fixtures()
        self.pins = {key: digest(self.files[key]) for key in ("M1", "M2")}
        for key, raw in self.files.items():
            self.path(key).write_bytes(raw)

    def path(self, key):
        return self.folder / NAMES[key]

    def run_cli(self, code, *, folder=None, pins=None):
        args = [sys.executable, "-IS", CLI, "--seals-dir", folder or self.folder]
        for key, value in (self.pins if pins is None else pins).items():
            args.extend(["--" + key.lower() + "-sha256", value])
        result = subprocess.run(args, env={}, cwd=self.root, capture_output=True, timeout=5)
        self.assertEqual(result.returncode, code, result)
        self.assertEqual(result.stderr, b"")
        report = json.loads(result.stdout)
        self.assertEqual(result.stdout, encode(report) + b"\n")
        self.assertIs(report["ready"], code == 0)
        return report

    def test_all_pass_exact_deterministic_redacted_read_only(self):
        def snapshot():
            return {p.name: (p.stat().st_mtime_ns, p.read_bytes()) for p in self.folder.iterdir()}

        before = snapshot()
        expected = {k: dict(file=NAMES[k], sha256=digest(raw), status="ready")
                    for k, raw in self.files.items()}
        for _ in range(2):
            self.assertEqual(self.run_cli(0), dict(ready=True, invalid=[], missing=[], artifacts=expected))
        self.assertEqual(snapshot(), before)

    def test_missing_and_mixed_failures(self):
        self.path("M4").unlink()
        report = self.run_cli(1)
        self.assertEqual(report["missing"], ["M4"])
        self.assertEqual(report["artifacts"]["M4"], dict(status="missing", file=NAMES["M4"], sha256=None))
        self.path("M3").write_bytes(b"{")
        self.path("M6").write_bytes(b"[]")
        report = self.run_cli(3)
        self.assertEqual(report["invalid"], ["M3", "M6"])
        self.assertEqual(report["missing"], ["M4"])
        self.assertEqual(report["artifacts"]["M5"]["status"], "ready")

    def test_report_pins_and_tampered_source_digests(self):
        self.assertEqual(self.run_cli(3, pins={})["invalid"], ["M1", "M2"])
        for key in ("M1", "M2"):
            raw = self.files[key]
            old = json.loads(raw)["sha256"]["morning"] if key == "M1" else json.loads(raw)["quotes_sha256"]
            self.path(key).write_bytes(raw.replace(old.encode(), b"a"*64))
        self.assertEqual(self.run_cli(3)["invalid"], ["M1", "M2"])
        self.assertEqual(self.run_cli(3, pins=dict(self.pins, M3="b"*64))["invalid"], ["M1", "M2", "M3"])

    def test_tampered_embedded_checksums(self):
        for key in ("M3", "M4", "M5", "M6"):
            raw = self.files[key]
            self.path(key).write_bytes(raw.replace(json.loads(raw)["sha256"].encode(), b"a"*64))
        self.assertEqual(self.run_cli(3)["invalid"], ["M3", "M4", "M5", "M6"])

    def test_changed_body_with_original_checksum(self):
        for key, before, after in (("M3", digest(b"index"), "f"*64), ("M4", digest(b"default"), "b"*64),
                                   ("M5", "281000/117", "281001/117"), ("M6", "1757548800", "1757548801")):
            self.path(key).write_bytes(self.files[key].replace(before.encode(), after.encode()))
        self.assertEqual(self.run_cli(3)["invalid"], ["M3", "M4", "M5", "M6"])

    def test_producer_framing_and_order(self):
        for key in ("M3", "M4", "M6"):
            self.path(key).write_bytes(envelope(json.loads(self.files[key])["receipt"], lf=key != "M3"))
        self.path("M5").write_bytes(encode(json.loads(FEES)) + b"\n")
        self.assertEqual(self.run_cli(3)["invalid"], ["M3", "M4", "M5", "M6"])

    def test_rehashed_fixed_evidence(self):
        receipt = carry()
        audit = receipt["sources"]["m6-datalake-audit.json"]
        audit["manifest_sha256"]["trainval-tbill-etf-2-1d"] = "c"*64
        self.path("M6").write_bytes(envelope(receipt))
        fees = json.loads(FEES)
        del fees["sha256"]
        fees["live_allocated"] = "1.00"
        fees["sha256"] = digest(encode(fees, sort=False))
        self.path("M5").write_bytes(encode(fees, sort=False) + b"\n")
        self.assertEqual(self.run_cli(3)["invalid"], ["M5", "M6"])

    def test_rehashed_bad_locks_and_schemas(self):
        for field, value in (("tier3_locked", False), ("tier3_locked", 1), ("tier3_locked", None),
                             ("options_live_unlock_usd", "2500"), ("options_live_unlock_usd", 2500),
                             ("schema", "gelt.wrong.v1")):
            with self.subTest(field=field, value=value):
                for key, raw in self.files.items():
                    doc = json.loads(raw)
                    body = doc.get("receipt", doc)
                    if key == "M1" and field != "schema":
                        body = doc["locks" if field == "tier3_locked" else "options"]
                    body[field] = value
                    if key == "M5":
                        del doc["sha256"]
                        doc["sha256"] = digest(encode(doc, sort=False))
                    data = envelope(body, key == "M3") if "receipt" in doc else encode(doc, sort=False) + b"\n"
                    self.path(key).write_bytes(data)
                    if key in self.pins:
                        self.pins[key] = digest(data)
                self.assertEqual(self.run_cli(3)["invalid"], list(NAMES))

    def test_incomplete_stage2_or_bad_input_pin(self):
        for section, key in (("gates", "redaction"), ("sha256", "healthcheck"),
                             ("locks", "tier3_locked"), ("options", "options_live_unlock_usd")):
            stage = json.loads(self.files["M1"])
            del stage[section][key]
            raw = encode(stage) + b"\n"
            self.path("M1").write_bytes(raw)
            self.assertEqual(self.run_cli(3, pins=dict(self.pins, M1=digest(raw)))["invalid"], ["M1"])
        batch = json.loads(self.files["M3"])["receipt"]
        batch["inputs_sha256"]["dol.json"] = "bad"
        self.path("M3").write_bytes(envelope(batch, True))
        self.assertEqual(self.run_cli(3)["invalid"], ["M1", "M3"])

    def test_bad_json_redacted_even_when_pinned(self):
        valid = self.files["M2"]
        for raw in (b"", b"\xff", b"null", valid + b"{}", b"["*1500 + b"]"*1500,
                    b'{"private-value":NaN}', b'{"\xff":1}',
                    b'{"tier3_locked":false,' + valid[1:]):
            self.path("M2").write_bytes(raw)
            report = self.run_cli(3, pins=dict(self.pins, M2=digest(raw)))
            self.assertEqual(report["invalid"], ["M2"])
            self.assertNotIn(b"private-value", encode(report))

    def test_holdout_directory_and_nested_paths(self):
        blocked = self.root / "Sealed-Holdout-secret"
        self.folder.rename(blocked)
        report = self.run_cli(3, folder=blocked)
        self.assertEqual(report["invalid"], list(NAMES))
        self.assertTrue(all(row["sha256"] is None for row in report["artifacts"].values()))
        self.assertNotIn(b"secret", encode(report))
        blocked.rename(self.folder)
        for value in (["/private/SEALED-HOLDOUT-secret"], {"sealed-holdout-key": 1}):
            graph = json.loads(self.files["M4"])["receipt"]
            graph["paths"] = [value]
            self.path("M4").write_bytes(envelope(graph))
            self.assertEqual(self.run_cli(3)["invalid"], ["M4"])
        raw = br'{"path":"sealed\u002dholdout\u002dx",' + self.files["M2"][1:]
        self.path("M2").write_bytes(raw)
        self.assertEqual(self.run_cli(3, pins=dict(self.pins, M2=digest(raw)))["invalid"], ["M2", "M4"])

    def test_links_fifo_and_oversize(self):
        alias = self.root / "link"
        alias.symlink_to(self.folder)
        self.assertEqual(self.run_cli(3, folder=alias)["invalid"], list(NAMES))
        outside = self.root / "outside"
        self.path("M1").rename(outside)
        self.path("M1").symlink_to(outside)
        os.link(self.path("M2"), self.root / "alias")
        self.path("M3").unlink()
        os.mkfifo(self.path("M3"))
        with self.path("M4").open("wb") as stream:
            stream.truncate((16 << 20) + 1)
        report = self.run_cli(3)
        self.assertEqual(report["invalid"], ["M1", "M2", "M3", "M4"])
        for key in report["invalid"]:
            self.assertIsNone(report["artifacts"][key]["sha256"])

    def test_usage_redacts_arguments(self):
        for args in (["--private-value"], ["--seals-dir", "private-value"],
                     ["--m1-sha256", "private-value", "--m1-sha256", self.pins["M1"]]):
            result = subprocess.run([sys.executable, "-IS", CLI, "--seals-dir", self.folder, *args],
                                    capture_output=True, timeout=5)
            self.assertEqual(result.returncode, 2)
            self.assertEqual(result.stdout, b"")
            self.assertNotIn(b"private-value", result.stderr)


if __name__ == "__main__":
    unittest.main()
