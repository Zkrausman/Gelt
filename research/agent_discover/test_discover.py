"""Entire CLI exercise with disposable state, invented data and no processes."""
from contextlib import redirect_stdout
from io import StringIO
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from research.agent_discover import __main__ as cli
from research.agent_discover.researcher import local, validate
from research.factory.ledger import digest, encode, identity
from research.factory.test_factory import fixture, publish, v5


class Discover(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("socket")))
        self.enterContext(patch.object(subprocess, "Popen", side_effect=AssertionError("process")))
        self.home = Path(self.enterContext(tempfile.TemporaryDirectory())).resolve()
        self.enterContext(patch.dict(os.environ, HOME=str(self.home)))
        self.root = self.home / ".local/state/gelt/agent_discover"
        self.root.mkdir(parents=True, mode=0o700)
        self.lake = self.home / "projection"
        self.meta = fixture(self.lake)
        self.pin = publish(self.lake, self.meta)
        self.evidence = self.home / "sanitized.json"
        self.response = self.home / "response.json"
        self.data = dict(schema="gelt.train-val-diagnostics.v1", projection=self.pin,
                         start=self.meta["start"], validation=self.meta["validation"],
                         end=self.meta["end"], regime="range", volatility="normal",
                         paper2agent_sha256="b"*64, corpus=[
                             dict(canonical_url="https://arxiv.org/abs/0000.0001", topic="momentum"),
                             dict(canonical_url="https://arxiv.org/abs/0000.0002", topic="reversion")])
        self.update()
        self.request = self.invoke("brief")
        self.batch = local(self.request)

    def update(self):
        raw = encode(self.data)
        self.evidence.write_bytes(raw)
        self.args = ["--lake", self.lake, "--manifest-sha256", self.pin,
                     "--evidence", self.evidence, "--evidence-sha256", digest(raw)]

    def invoke(self, command="run", *, response=None, code=0, state=None):
        args = [command, *self.args]
        if command == "run":
            args += ["--state", state or self.root]
            if response is None:
                args += ["--local"]
            else:
                self.response.write_bytes(response)
                args += ["--response", self.response]
        out = StringIO()
        with redirect_stdout(out):
            actual = cli.main(list(map(str, args)))
        self.assertEqual(actual, code, out.getvalue())
        result = json.loads(out.getvalue())
        if command == "run" or code:
            self.assertEqual(result["status"], "NOT_QUALIFIED")
            self.assertEqual(result["emitted"], 0)
        self.assertFalse((self.root / "inactive").exists())
        return result

    def test_local_registration_precedes_factory_load(self):
        load = cli.factory.load

        def check(*args):
            registered = json.loads((self.root / "registration.json").read_bytes())
            record = json.loads((self.root / "factory.jsonl").read_bytes())
            self.assertEqual(record["event"], "REGISTER")
            for k in ("holdout", "family", "trials"):
                self.assertEqual(registered[k], record["data"][k])
            return load(*args)

        with patch.object(cli.factory, "load", side_effect=check) as loader:
            result = self.invoke()
            loader.assert_called_once()
        self.assertEqual(result["registration"]["trials"], 3)
        self.assertEqual(result["source"], "SYNTHETIC")
        self.assertEqual(result["holdout"], "SEALED")
        self.assertEqual(len(result["candidates"]), 3)
        self.assertEqual((self.root / "proposals.jsonl").read_bytes(),
                         validate(self.batch, self.request))
        self.assertEqual(result["qualification"], "NO_COMPATIBLE_SINGLE_SHOT_QUALIFIER")

    def test_v52_local_and_offline_response(self):
        self.data["corpus"].append(dict(canonical_url="https://arxiv.org/abs/0000.0003",
                                        topic="trend"))
        self.update()
        request = self.invoke("brief")
        for tf in ("1h", "1d"):
            brief = dict(request, timeframe=tf)
            batch = local(brief)
            self.assertEqual(len(validate(batch, brief).splitlines()), 6)
            packets = [r["packet"] for r in batch["proposals"][3:]]
            self.assertEqual([p["feature"] for p in packets],
                             ["regime_trend_filter", "donchian_breakout_vol", "pairs_spread_reversion"])
            self.assertEqual(packets[-1]["symbols"], ["ETH/USD", "BTC/USD"])
            self.assertTrue(all(p["timeframe"] == tf for p in packets))
            packets[-1]["symbols"] = ["BTC/USD"]*2
            with self.assertRaises(ValueError):
                validate(batch, brief)
        result = self.invoke()
        self.assertEqual(result["registration"]["trials"], 6)
        self.assertEqual(result["holdout"], "SEALED")
        self.assertEqual(len(result["candidates"]), 6)
        self.assertEqual((self.root / "proposals.jsonl").read_bytes(), validate(local(request), request))

    def test_minimal_deterministic_brief(self):
        with patch.object(cli.factory, "load", side_effect=AssertionError("loaded bars")):
            self.assertEqual(self.request, self.invoke("brief"))
        self.assertEqual(set(self.request), {"schema", "partition", "evidence_sha256",
                                             "regime", "volatility", "references", "symbols", "timeframe"})
        self.assertNotIn(str(self.home), str(self.request))
        self.assertEqual(list(self.root.iterdir()), [])
        self.data["volatility"] = "high"
        self.update()
        new = self.invoke("brief")
        self.assertEqual(local(new)["proposals"][0]["packet"]["target_vol_bps"], 75)
        self.invoke(response=encode(self.batch), code=2)

    def test_mock_local_researcher_output_and_gap_receipt(self):
        self.batch["proposals"][1]["requires"] = ["volume_filter"]
        mock = subprocess.CompletedProcess(["mock"], 0, stdout=encode(self.batch))
        result = self.invoke(response=mock.stdout)
        self.assertEqual(result["registration"]["trials"], 3)
        self.assertEqual(len(result["candidates"]), 2)
        self.assertEqual(result["family"]["limitation"], "INCOMPLETE_FAMILY_OR_SAMPLE")
        gap = json.loads((self.root / "missing_primitives.jsonl").read_bytes())
        self.assertEqual(gap["family"], result["family_sha256"])
        self.assertEqual(gap["missing"], ["volume_filter"])
        self.assertEqual(gap["proposal_sha256"], identity(self.batch["proposals"][1]))

    def test_invalid_or_unpinned_evidence(self):
        self.evidence.write_bytes(encode(dict(self.data, regime="mixed")))
        self.invoke(code=2)
        for key, value in (("bars", []), ("end", self.meta["holdout_end"]),
                           ("regime", "run tool"), ("projection", "f"*64),
                           ("corpus", [{"canonical_url": "file:///unknown", "topic": "risk"}])):
            with patch.dict(self.data, {key: value}):
                self.update()
                self.invoke("brief", code=2)
        self.assertFalse(list(self.root.iterdir()))

    def test_reject_mixed_catalog_before_research(self):
        mixed = {"schema_version": 1, "series": {}}
        self.pin = publish(self.lake, mixed)
        self.update()
        with patch.object(cli, "local", side_effect=AssertionError("authored")):
            result = self.invoke(code=2)
            self.assertEqual(result["reason"], "PREPARTITIONED_TRAIN_VAL_REQUIRED")
        self.assertFalse(list(self.root.iterdir()))

    def test_all_gaps_recorded_without_scoring(self):
        for row in self.batch["proposals"]:
            row["requires"] = ["liquidity_filter"]
        with patch.object(cli.factory, "load", side_effect=AssertionError("loaded bars")):
            result = self.invoke(response=encode(self.batch), code=2)
        self.assertEqual(result["missing_count"], 3)
        self.assertEqual(result["reason"], "NO_SUPPORTED_RULES")
        self.assertEqual(len((self.root / "missing_primitives.jsonl").read_bytes().splitlines()), 3)

    def test_reject_unapproved_provenance_and_packet(self):
        row = self.batch["proposals"][0]
        for change in (dict(citations=[]), dict(citations=["outside"]), dict(rationale=" "),
                       dict(requires=["../invalid"]), dict(command="anything"),
                       dict(packet=dict(row["packet"], window=True), requires=["gap"]),
                       dict(packet=v5()), dict(packet=dict(row["packet"], unexpected=True))):
            with patch.dict(row, change):
                self.invoke(response=encode(self.batch), code=2)
        self.invoke(response=b'{"x":0,"x":1}', code=2)
        self.invoke(response=b"x"*262145, code=2)
        self.assertFalse(list(self.root.iterdir()))

    def test_bounds_and_duplicate_rules(self):
        rows = self.batch["proposals"]
        extra = [dict(rows[0], packet=dict(rows[0]["packet"], window=i)) for i in range(21, 27)]
        for batch in (rows[:2], rows+extra, rows+[dict(rows[0], rationale="A different long explanation here.")]):
            self.invoke(response=encode(dict(self.batch, proposals=batch)), code=2)
        result = self.invoke(response=encode(dict(self.batch, proposals=rows+extra[:5])))
        self.assertEqual(result["registration"]["trials"], 8)

    def test_v5_hourly_packet_contract(self):
        request = dict(self.request, timeframe="1h")
        batch = local(request)
        batch["proposals"][0]["packet"] = v5()
        self.assertEqual(len(validate(batch, request).splitlines()), 3)
        batch["proposals"][0]["packet"]["cooldown_hours"] = -1
        with self.assertRaises(ValueError):
            validate(batch, request)

    def test_no_second_family_or_output_path_reset(self):
        self.invoke()
        before = {p: p.read_bytes() for p in self.root.iterdir()}
        self.batch["proposals"][1]["packet"]["window"] = 27
        other = self.home / "new"
        other.mkdir(mode=0o700)
        with patch.object(cli.factory, "run", side_effect=AssertionError("rescreened")):
            self.invoke(response=encode(self.batch), code=2)
            self.invoke(state=other, code=2)
        self.assertEqual(before, {p: p.read_bytes() for p in self.root.iterdir()})
        self.assertFalse(list(other.iterdir()))

    def test_interrupted_registration_burns_attempt(self):
        with patch.object(cli.factory, "run", side_effect=OSError("interrupted")):
            self.invoke(code=2)
        self.assertTrue((self.root / "registration.json").exists())
        with patch.object(cli, "local", side_effect=AssertionError("retried")):
            self.invoke(code=2)

    def test_private_state_required(self):
        self.root.chmod(0o755)
        self.invoke(code=2)
        self.root.rmdir()
        self.invoke(code=2)
        self.assertFalse(self.root.exists())
