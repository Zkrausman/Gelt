"""Invented Batch 21 release packets. No lake, fetcher, prices or service calls."""
from contextlib import redirect_stderr
from copy import deepcopy
from datetime import date, timedelta
import io
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from ops.fleet import batch21_vintage_seal as seal
from research.datalake import dol_claims_vintage as dol
from research.datalake import sloos_vintage as sloos
from research.datalake import vintage_ingest as ingest
from research.datalake.test_dol_claims_vintage import fixture as claims_fixture
from research.datalake.test_sloos_vintage import fixture as survey_fixture
from research.factory.ledger import decode, digest, encode


TFF = (b"Market_and_Exchange_Names,CFTC_Contract_Market_Code,Report_Date_as_YYYY-MM-DD,"
       b"Lev_Money_Positions_Long_All,Lev_Money_Positions_Short_All,Open_Interest_All,FutOnly_or_Combined\r\n"
       b'"BITCOIN - CHICAGO MERCANTILE EXCHANGE",133741,2023-02-28,20,10,100,FutOnly\r\n'
       b'BITCOIN - CHICAGO MERCANTILE EXCHANGE,133741,2023-03-07,40,10,100,FutOnly\r\n')
CPI = (b"observation_date,realtime_start,value\n"
       b"2023-01-01,2023-02-10,100\n2023-02-01,2023-03-10,104")
CUTOFF = "2025-09-11T00:00:00Z"


def provenance(raw):
    # Independent fixture builder for these single-line, comma-free values.
    records = []
    start = 0
    for n, line in enumerate(raw.splitlines(keepends=True), 1):
        columns = [1] + [i+2 for i, b in enumerate(line) if b == ord(",")]
        records.append(dict(byte_start=start, byte_end=start+len(line),
                            fields=[dict(line=n, column=c) for c in columns]))
        start += len(line)
    return encode(dict(schema="gelt.vintage.csv.v1", tier3_locked=True, accepted=True,
                       source_sha256=digest(raw), source_bytes=len(raw), records=records))


def packet(folder):
    reports = [dict(report_date=day, published_utc=stamp, evidence="actual_initial_publication",
                    long=count, short=10, open_interest=100) for day, stamp, count in (
        ("2023-02-28", "2023-03-03T20:30:00Z", 20), ("2023-03-07", "2023-03-10T20:30:00.125Z", 40))]
    prints = [dict(observation_date="2023-01-01", realtime_start="2023-02-10", value="100"),
              dict(observation_date="2023-02-01", realtime_start="2023-03-10", value="104")]
    ledger = dict(schema="gelt.vintage.releases.v1", cutoff_utc=CUTOFF, holdout_materialized=False,
                  cftc_sha256=digest(TFF), alfred_sha256=digest(CPI), cftc_reports=reports,
                  cpi_ledger=dict(series_id="CPIAUCNS", first_month="2023-01-01",
                                  last_month="2023-02-01", first_prints=prints))
    survey = survey_fixture()
    claims = claims_fixture(2)
    files = {"cftc.csv": TFF, "alfred.csv": CPI, "cftc.csv.json": provenance(TFF),
             "alfred.csv.json": provenance(CPI), "releases.json": encode(ledger),
             "sloos.json": encode(survey), "sloos-receipt.json": encode(sloos.evaluate(survey)),
             "dol.json": encode(claims), "dol-receipt.json": encode(dol.evaluate(claims))}
    for name, raw in files.items():
        (folder / name).write_bytes(raw)
    normalized, receipt = ingest.prepare(SimpleNamespace(
        cftc=folder / "cftc.csv", alfred=folder / "alfred.csv", manifest=folder / "releases.json",
        manifest_sha256=digest(files["releases.json"]), opens=None))
    (folder / "normalized.json").write_bytes(normalized)
    (folder / "manifest.json").write_bytes(receipt)
    published = dict(cftc=[r["published_utc"] for r in reports],
                     alfred=[(date.fromisoformat(r["realtime_start"])+timedelta(days=1)).isoformat()
                             + "T00:00:00Z" for r in prints],
                     sloos=[r["known_at_utc"] for r in survey["releases"]],
                     dol=[r["published_utc"] for r in claims["releases"]])
    return dict(schema="gelt.batch21.vintage.index.v1", tier3_locked=True, holdout_materialized=False,
                cutoff_utc=CUTOFF, evidence="SYNTHETIC",
                inputs_sha256={p.name: digest(p.read_bytes()) for p in folder.iterdir()},
                clocks={k: [dict(known_at=t, effective_from=t) for t in v] for k, v in published.items()})


class VintageSeal(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.folder = self.tmp / "packet"
        self.folder.mkdir()
        self.index = packet(self.folder)
        self.path = self.tmp / "batch21-vintage.seal.json"
        self.args = self.pin(self.index)
        self.enterContext(redirect_stderr(io.StringIO()))

    def pin(self, index):
        raw = encode(index)
        (self.folder / "index.json").write_bytes(raw)
        return ["--evidence-dir", str(self.folder), "--index-sha256", digest(raw)]

    def cli(self, status, *args):
        run = subprocess.run([sys.executable, "-IS", seal.__file__, *args], env={}, cwd=self.tmp,
                             capture_output=True, timeout=4)
        self.assertEqual(run.returncode, status, run.stderr)
        self.assertEqual(run.stderr, b"Batch 21 vintage seal failed\n" if status else b"")
        return run.stdout

    def refuse(self, args):
        self.assertEqual(seal.main([*args, "--out-dir", str(self.tmp)]), 1)
        self.assertFalse(self.path.exists())

    def test_isolated_runner_round_trip(self):
        raw = self.cli(0, *self.args)
        self.assertEqual(self.cli(0, *self.args, "--out-dir", self.tmp), b"")
        self.assertEqual(self.cli(0, *self.args, "--verify-dir", self.tmp), b"")
        self.assertEqual(self.cli(1, *self.args, "--out-dir", self.tmp), b"")
        self.assertEqual(self.path.read_bytes(), raw)
        self.assertEqual(stat.S_IMODE(self.path.stat().st_mode), 0o600)
        doc = decode(raw)
        receipt = doc["receipt"]
        self.assertEqual(raw, encode(dict(receipt=receipt, sha256=digest(encode(receipt)))))
        self.assertEqual(receipt["inputs_sha256"], self.index["inputs_sha256"])
        self.assertEqual(receipt["index_sha256"], self.args[-1])
        self.assertEqual(receipt["release_counts"], dict(cftc=2, alfred=2, sloos=6, dol=2))
        self.assertEqual(receipt["clocks"], self.index["clocks"])
        self.assertEqual(set(receipt["evidence"].values()), {"SYNTHETIC"})
        self.assertIs(receipt["tier3_locked"], True)
        self.assertIs(receipt["historical_verified"], False)
        self.assertIs(receipt["holdout_materialized"], False)
        self.assertIs(receipt["activation"], False)
        (self.folder / "dol.json").unlink()
        self.assertEqual(self.cli(1, *self.args, "--verify-dir", self.tmp), b"")

    def test_sources_remain_unverified(self):
        args = self.pin(dict(self.index, evidence="SUPPLIED_UNVERIFIED"))
        with patch("socket.socket", side_effect=AssertionError("network")):
            self.assertEqual(seal.main([*args, "--out-dir", str(self.tmp)]), 0)
        receipt = decode(self.path.read_bytes())["receipt"]
        self.assertEqual(receipt["evidence"], dict(dol="SYNTHETIC", cftc="SUPPLIED_UNVERIFIED",
                                                  alfred="SUPPLIED_UNVERIFIED", sloos="SUPPLIED_UNVERIFIED"))
        self.assertIs(receipt["historical_verified"], False)

    def test_clock_order_and_exact_publication(self):
        for series in self.index["clocks"]:
            for change in ({"effective_from": "2020-01-01T00:00:00Z"}, {"effective_from": CUTOFF},
                           {"known_at": CUTOFF}, {"known_at": "2020-01-01T00:00:00Z"},
                           {"known_at": "2020-01-01"}, {"effective_from": "2025-09-10T23:59:59-03:00"},
                           {"ts": CUTOFF}, {"known_at": None}):
                with self.subTest(series=series, change=change):
                    index = deepcopy(self.index)
                    index["clocks"][series][-1].update(change)
                    self.refuse(self.pin(index))
            index = deepcopy(self.index)
            index["clocks"][series].pop()
            self.refuse(self.pin(index))
        index = deepcopy(self.index)
        index["clocks"]["alfred"][0].update(known_at="2023-02-10T00:00:00Z",
                                             effective_from="2023-02-10T23:59:59Z")
        self.refuse(self.pin(index))
        index = deepcopy(self.index)
        index["clocks"]["cftc"][-1]["effective_from"] = "2023-03-10T20:30:00.124999Z"
        self.refuse(self.pin(index))

    def test_index_and_digest_requirements(self):
        for pin in ("", "f"*64, self.args[-1].upper()):
            self.refuse([*self.args[:-1], pin])
        for delta in (dict(tier3_locked=1), dict(holdout_materialized=0), dict(schema="other"),
                      dict(cutoff_utc="2025-09-12T00:00:00Z"), dict(evidence="VERIFIED"), dict(extra=True)):
            self.refuse(self.pin(dict(self.index, **delta)))
        for name in self.index["inputs_sha256"]:
            index = deepcopy(self.index)
            del index["inputs_sha256"][name]
            self.refuse(self.pin(index))
            for value in (None, "0"*64):
                index["inputs_sha256"][name] = value
                self.refuse(self.pin(index))
        self.pin(dict(self.index, evidence="SUPPLIED_UNVERIFIED"))
        self.refuse(self.args)

    def test_last_safe_instant_and_duplicate_pin(self):
        index = deepcopy(self.index)
        index["clocks"]["cftc"][-1]["effective_from"] = "2025-09-10T23:59:59.999999Z"
        args = self.pin(index)
        self.assertTrue(self.cli(0, *args))
        with self.assertRaises(SystemExit) as err:
            seal.main(["--index-sha256", self.args[-1], *args])
        self.assertEqual(err.exception.code, 2)

    def test_change_during_validation(self):
        validate = seal.validate_clocks

        def replace(clocks, releases):
            validate(clocks, releases)
            (self.folder / "index.json").write_bytes(b"{}")

        with patch.object(seal, "validate_clocks", replace):
            self.refuse(self.args)

    def test_rehashed_sources_fail(self):
        for name, keys, value in (
            ("cftc.csv.json", ["records", 1, "fields", 1, "column"], 99),
            ("alfred.csv.json", ["records", 0, "byte_start"], False),
            ("cftc.csv.json", ["records", 1, "byte_end"], 1),
            ("alfred.csv.json", ["source_sha256"], "0"*64),
            ("cftc.csv.json", ["accepted"], 1),
            ("alfred.csv.json", ["tier3_locked"], False),
            ("manifest.json", ["inputs_sha256", "manifest"], "1"*64),
            ("normalized.json", ["cftc", 0, "contract_size_btc"], "0.1"),
            ("releases.json", ["cftc_reports", 0, "published_utc"], CUTOFF),
            ("releases.json", ["cftc_reports", 0, "published_utc"], "2023-03-03T00:00:00Z"),
            ("releases.json", ["cftc_reports", 0, "report_date"], "2025-09-11"),
            ("releases.json", ["cftc_reports", 0, "evidence"], "scheduled"),
            ("releases.json", ["cpi_ledger", "first_prints", 0, "observation_date"], "2025-09-11"),
            ("releases.json", ["cpi_ledger", "first_prints", 0, "realtime_start"], "2025-09-11"),
            ("sloos.json", ["releases", -1, "obs_date"], "2025-09-11"),
            ("sloos.json", ["releases", -1, "known_at_utc"], CUTOFF),
            ("dol.json", ["releases", -1, "continuing", "week_ending"], "2025-09-11"),
            ("dol.json", ["releases", -1, "initial", "vintage_utc"], CUTOFF),
            ("dol.json", ["evidence"], "HISTORICAL"),
            ("dol-receipt.json", ["tier3_locked"], 1),
            ("sloos-receipt.json", ["lookahead"], True),
        ):
            with self.subTest(name=name, keys=keys):
                path = self.folder / name
                original = path.read_bytes()
                obj = decode(original)
                target = obj
                for key in keys[:-1]:
                    target = target[key]
                target[keys[-1]] = value
                path.write_bytes(encode(obj))
                index = deepcopy(self.index)
                index["inputs_sha256"][name] = digest(path.read_bytes())
                self.refuse(self.pin(index))
                path.write_bytes(original)

    def test_csv_structure_does_not_establish_vintage(self):
        for name, raw in (("cftc", TFF.replace(b"133741", b"133742", 1)),
                          ("cftc", TFF.replace(b"20,10,100", b"21,10,100")),
                          ("alfred", CPI.replace(b"104", b"105")),
                          ("alfred", CPI + b"\n2023-01-01,2025-09-11,101")):
            with self.subTest(name=name, raw=raw[-30:]):
                fields = {name+".csv": raw, name+".csv.json": provenance(raw)}
                ledger = decode((self.folder / "releases.json").read_bytes())
                ledger[name+"_sha256"] = digest(raw)
                fields["releases.json"] = encode(ledger)
                index = deepcopy(self.index)
                originals = {}
                for file, data in fields.items():
                    path = self.folder / file
                    originals[file] = path.read_bytes()
                    path.write_bytes(data)
                    index["inputs_sha256"][file] = digest(data)
                self.refuse(self.pin(index))
                for file, data in originals.items():
                    (self.folder / file).write_bytes(data)

    def test_forged_seal_and_duplicate_keys(self):
        raw = self.cli(0, *self.args)
        receipt = decode(raw)["receipt"]
        for change in (dict(tier3_locked=1), dict(causal=False), dict(historical_verified=True),
                       dict(inputs_sha256={}), dict(extra=0)):
            forged = dict(receipt, **change)
            self.path.write_bytes(encode(dict(receipt=forged, sha256=digest(encode(forged)))))
            self.assertEqual(seal.main([*self.args, "--verify-dir", str(self.tmp)]), 1)
        for invalid in (raw[:-1], raw + b"{}", encode(dict(receipt=receipt)), b'{"sha256":"",' + raw[1:]):
            self.path.write_bytes(invalid)
            self.assertEqual(seal.main([*self.args, "--verify-dir", str(self.tmp)]), 1)
        self.path.unlink()
        duplicate = b'{"tier3_locked":true,' + encode(self.index)[1:]
        (self.folder / "index.json").write_bytes(duplicate)
        self.refuse([*self.args[:-1], digest(duplicate)])

    def test_guarded_paths(self):
        with patch.object(os, "open", side_effect=AssertionError("restricted input")):
            self.refuse(["--evidence-dir", "/SEALED-HOLDOUT-fake", *self.args[2:]])
        alias = self.tmp / "alias"
        alias.symlink_to(self.tmp)
        self.refuse(["--evidence-dir", str(alias / "packet"), *self.args[2:]])
        file = self.folder / "cftc.csv"
        saved = file.rename(self.tmp / "original")
        file.symlink_to(saved)
        self.refuse(self.args)
        file.unlink()
        os.mkfifo(file)
        self.assertEqual(self.cli(1, *self.args), b"")


if __name__ == "__main__":
    unittest.main()
