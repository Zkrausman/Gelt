"""Offline CLI tests with synthetic producer fixtures and two public M6 receipts."""
from functools import cache
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

if not __package__:
    sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from ops.fleet import batch21_vintage_seal as batch21
from ops.fleet import binary_slimming_audit as slimming
from ops.fleet.test_batch21_vintage_seal import packet
from ops.fleet.test_binary_slimming_audit import synthetic


CLI = Path(__file__).resolve().with_name("milestone_seals_index.py")
NAMES = {"M1": "stage2-gate.json", "M2": "collar-calibration.seal.json",
         "M3": "batch21-vintage.seal.json", "M4": "core-binary-slimming.seal.json",
         "M5": "tier3-fee-audit.seal.json", "M6": "m6-equities-tbill-carry.seal.json"}

# Frozen independently of the directory under inspection. A fixture change needs review.
PINS = {
    "M1": "ecb25e503658ff09cfae73723c33f56becee967148978b129a88ac2b920ba758",
    "M2": "61a39134f0066d05db0b4ab37cffee00766a7f0ca317f14acc72621dcde6024c",
    "M3": "b78936031e4174cc1e112a2c18f18e1b4cacb5546f64d91a15d61b1982ed5ec8",
    "M4": "fd3e55b0d7c5bdf3a076bd5dda75368313cff52fa7e0dec4ffd3ccd4ee9b5432",
    "M5": "189f1bb7bc7751bd4cb9a4bd40c813c8bffd1e15989faf413f70ccf005f8f62a",
    "M6": "ef4cd8d0acafc79408d467be7ca42ca6fade7bd77626e378ce180ad607e1f2a4",
}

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


@cache
def vintage_seal(evidence="SYNTHETIC"):
    with tempfile.TemporaryDirectory() as folder:
        index = batch21.encode(dict(packet(Path(folder)), evidence=evidence))
        (Path(folder) / "index.json").write_bytes(index)
        fd = os.open(folder, os.O_RDONLY | os.O_DIRECTORY)
        try:
            return batch21.seal(fd, digest(index))
        finally:
            os.close(fd)


@cache
def graph_seal():
    # Run the real receipt builder and validator with synthetic source listings.
    with patch.object(slimming, "list_graph", side_effect=synthetic), \
            patch.object(slimming, "declarations", side_effect=lambda paths: {p: [] for p in paths}):
        return slimming.seal()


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
    return {"M1": encode(stage) + b"\n", "M2": encode(collar, sort=False) + b"\n",
            "M3": vintage_seal(), "M4": graph_seal(), "M5": FEES, "M6": envelope(carry())}


class IndexTest(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.folder = self.root / "private-directory"
        self.folder.mkdir()
        self.files = fixtures()
        self.pins = PINS.copy()
        for key, raw in self.files.items():
            self.path(key).write_bytes(raw)

    def path(self, key):
        return self.folder / NAMES[key]

    def repin(self, key, raw):
        # Deliberately match the outer pin so a negative control reaches schema checks.
        self.pins[key] = digest(raw)
        self.path(key).write_bytes(raw)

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

    def test_valid_alternate_producer_outputs_need_distinct_pins(self):
        for key in ("M2", "M5"):
            self.path(key).write_bytes(self.files[key].removesuffix(b"\n"))
        self.path("M3").write_bytes(vintage_seal("SUPPLIED_UNVERIFIED"))
        self.assertEqual(self.run_cli(3)["invalid"], ["M2", "M3", "M5"])
        alternative = dict(PINS,
                           M2="238c146da48cc3196d7ca7e0abd2be0363d82435fc1ec78e6ef707f288b94fb3",
                           M3="d5f7e2ba17417c4fec6411754eb442e54b75db32a6db4fe62b935cc456e263d2",
                           M5="e501efb277a23736418d75e9b4ea1386af22dc45b2e999848fc2637f07d86736")
        self.assertEqual(self.run_cli(0, pins=alternative)["invalid"], [])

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

    def test_independent_pin_required_for_every_seal(self):
        self.assertEqual(self.run_cli(3, pins={})["invalid"], list(NAMES))
        for key in NAMES:
            with self.subTest(key=key):
                pins = PINS.copy()
                del pins[key]
                self.assertEqual(self.run_cli(3, pins=pins)["invalid"], [key])
                pins[key] = "b"*64
                self.assertEqual(self.run_cli(3, pins=pins)["invalid"], [key])

    def test_report_pins_and_tampered_source_digests(self):
        for key in ("M1", "M2"):
            raw = self.files[key]
            old = json.loads(raw)["sha256"]["morning"] if key == "M1" else json.loads(raw)["quotes_sha256"]
            self.path(key).write_bytes(raw.replace(old.encode(), b"a"*64))
        for key in ("M3", "M4"):
            receipt = json.loads(self.files[key])["receipt"]
            if key == "M3":
                receipt["index_sha256"] = "f"*64
            else:
                receipt["default"]["graph_sha256"] = "b"*64
            self.path(key).write_bytes(envelope(receipt, key == "M3"))
        self.assertEqual(self.run_cli(3)["invalid"], ["M1", "M2", "M3", "M4"])

    def test_rehashed_quarantine_and_incomplete_graph(self):
        receipt = json.loads(self.files["M4"])["receipt"]
        slimming.validate(receipt)
        for mode, count in (("default", 1), ("legacy_batches", 0)):
            with self.subTest(mode=mode):
                changed = json.loads(self.files["M4"])["receipt"]
                changed[mode]["commands"][slimming.QUALIFY]["quarantined_files"] = count
                with self.assertRaisesRegex(ValueError, "invalid quarantine count"):
                    slimming.validate(changed)
                self.repin("M4", envelope(changed))
                self.assertEqual(self.run_cli(3)["invalid"], ["M4"])
        del receipt["quarantine"]
        self.repin("M4", envelope(receipt))
        self.assertEqual(self.run_cli(3)["invalid"], ["M4"])

    def test_repinned_gate_locks_and_collar_arithmetic(self):
        stage = json.loads(self.files["M1"])
        stage["locks"]["owner_btc_floor"] = "0"
        self.repin("M1", encode(stage) + b"\n")
        self.assertEqual(self.run_cli(3)["invalid"], ["M1"])
        self.repin("M1", self.files["M1"])
        for name, value in (("fills", True), ("full_fills", 2), ("fill_rate_bps", "4999.000000000000"),
                            ("unfinished_notional_usd", "199"), ("filled_notional_usd", "100.00"),
                            ("exposure_shortfall_bps", "6666.666666666666"), ("unexpected", True)):
            with self.subTest(field=name):
                collar = json.loads(self.files["M2"])
                collar[name] = value
                self.repin("M2", encode(collar, sort=False) + b"\n")
                self.assertEqual(self.run_cli(3)["invalid"], ["M2"])

    def test_repinned_vintage_policy_clocks_and_counts(self):
        for field, value in ((("evidence", "dol"), "SUPPLIED_UNVERIFIED"),
                             (("evidence", "alfred"), "SUPPLIED_UNVERIFIED"),
                             (("release_counts", "sloos"), 5),
                             (("clocks", "cftc", 0, "effective_from"), "2023-03-03T20:29:59Z"),
                             (("clocks", "alfred", 0, "known_at"), "2023-02-10T12:00:00Z"),
                             (("clocks", "alfred", 0, "known_at"), "2022-12-01T00:00:00Z"),
                             (("clocks", "dol", 0, "known_at"), "2020-01-02T12:00:00Z"),
                             (("cutoff_utc",), "2025-09-10T00:00:00Z")):
            with self.subTest(field=field):
                batch = json.loads(self.files["M3"])["receipt"]
                target = batch
                for key in field[:-1]:
                    target = target[key]
                target[field[-1]] = value
                self.repin("M3", envelope(batch, True))
                self.assertEqual(self.run_cli(3)["invalid"], ["M3"])

    def test_tampered_embedded_checksums(self):
        for key in ("M3", "M4", "M5", "M6"):
            raw = self.files[key]
            self.repin(key, raw.replace(json.loads(raw)["sha256"].encode(), b"a"*64))
        self.assertEqual(self.run_cli(3)["invalid"], ["M3", "M4", "M5", "M6"])

    def test_changed_body_with_original_checksum(self):
        batch = json.loads(self.files["M3"])["receipt"]
        graph = json.loads(self.files["M4"])["receipt"]
        for key, before, after in (("M3", batch["index_sha256"], "f"*64),
                                   ("M4", graph["default"]["graph_sha256"], "b"*64),
                                   ("M5", "281000/117", "281001/117"), ("M6", "1757548800", "1757548801")):
            self.repin(key, self.files[key].replace(before.encode(), after.encode()))
        self.assertEqual(self.run_cli(3)["invalid"], ["M3", "M4", "M5", "M6"])

    def test_producer_framing_and_order(self):
        for key in ("M3", "M4", "M6"):
            self.repin(key, envelope(json.loads(self.files[key])["receipt"], lf=key != "M3"))
        self.repin("M1", self.files["M1"].rstrip())
        self.repin("M2", encode(json.loads(self.files["M2"])) + b"\n")
        self.repin("M5", encode(json.loads(FEES)) + b"\n")
        self.assertEqual(self.run_cli(3)["invalid"], list(NAMES))

    def test_rehashed_fixed_evidence(self):
        receipt = carry()
        audit = receipt["sources"]["m6-datalake-audit.json"]
        audit["manifest_sha256"]["trainval-tbill-etf-2-1d"] = "c"*64
        self.repin("M6", envelope(receipt))
        fees = json.loads(FEES)
        del fees["sha256"]
        fees["live_allocated"] = "1.00"
        fees["sha256"] = digest(encode(fees, sort=False))
        self.repin("M5", encode(fees, sort=False) + b"\n")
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
                    self.repin(key, data)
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
        self.repin("M3", envelope(batch, True))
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

    def test_producer_directory_refusals_before_read(self):
        for name in ("Sealed-Holdout-secret", "holdout", "pre-HoLdOuT", "gelt-datalake",
                     "2025-09-11", ".hidden", "OWNER_APPROVED", "secret:alias", "secret\\alias"):
            with self.subTest(name=name):
                parent = self.root / name
                parent.mkdir()
                blocked = parent / "synthetic"
                self.folder.rename(blocked)
                try:
                    report = self.run_cli(3, folder=blocked)
                    self.assertEqual(report["invalid"], list(NAMES))
                    self.assertTrue(all(row["sha256"] is None for row in report["artifacts"].values()))
                    self.assertNotIn(b"secret", encode(report))
                finally:
                    blocked.rename(self.folder)
        self.assertEqual(self.run_cli(0)["invalid"], [])

    def test_holdout_nested_paths(self):
        for value in (["/private/SEALED-HOLDOUT-secret"], {"sealed-holdout-key": 1}):
            graph = json.loads(self.files["M4"])["receipt"]
            graph["paths"] = [value]
            self.repin("M4", envelope(graph))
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
