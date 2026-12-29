"""Disposable fixtures only. The executable double has no broker adapter."""

from contextlib import redirect_stderr
from decimal import Decimal as D, localcontext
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

import preflight
import rehearse_100k as demo


# This stand-in independently checks the argument and packet contract. It
# has no source checkout on its import path and accepts only three dry runs.
FAKE = r'''#!/usr/bin/python3 -IBS
import hashlib, json, os, sys
from pathlib import Path
def sha(text):
    return hashlib.sha256(text.encode()).hexdigest()

assert set(os.environ) <= {"GOMAXPROCS", "LC_CTYPE"}
assert not any(k.startswith(("APCA_", "ALPACA_")) for k in os.environ)
assert sys.stdin.read() == ""
assert Path("paper.env").stat().st_size == 0
assert all(p.stat().st_mode == 0o100600 for p in Path.cwd().iterdir())
args = ["--dry-run=true", "--forward", "receipt.json", "--snapshot", "snapshot.json"]
receipt = json.loads(Path("receipt.json").read_bytes())
s = json.loads(Path("snapshot.json").read_bytes())
assert receipt["tier3_locked"] is True and receipt["as_of"] == "2025-07-02T00:00:00Z"
assert receipt["etf_cap"] == receipt["crypto_cap"] == "225.00"
assert receipt["reserve_cash"] == "50.00"
budget = Path("sleeve-budget.json")
if not budget.exists():
    assert sys.argv[1:] == args and s["equity"] == "99999.75"
    sys.exit("expected local JSON fixtures or --audit-paper-drift shadow.jsonl paper.jsonl")
assert sys.argv[1:] == args + ["--sleeve-budget", str(budget)]
ledger = json.loads(budget.read_bytes())
assert ledger["initial_usd"] == "500.00"
loss = s["equity"] == "99924.74"
assert s["equity"] in ("99999.75", "99924.74")
btc = s["positions"][-1]
assert btc["qty"] == btc["available"] == ("0.002202247" if loss else "0.000207247")
assert ledger["fees_paid_usd"] == ("0.50" if loss else "0.00")
plan = dict(schema="gelt.barbell.paper.plan.v1", origin="https://paper-api.alpaca.markets",
            tier3_locked=True, bar_utc=receipt["as_of"], at=s["at"], breaker=loss,
            unspent_cash="100.00" if loss else "50.00", intents=[])
for symbol in (["BTC/USD", "GLD"] if loss else ["GLD", "BTC/USD"]):
    crypto = symbol == "BTC/USD"
    sleeve = "crypto" if crypto else "etf"
    target = "0.00" if loss else "225.00"
    item = dict(sleeve=sleeve, symbol=symbol, target_usd=target, priority_flatten=loss)
    plan["intents"].append(item)
    if loss and not crypto:
        item["deferred"] = "NYSE_CLOSED"
        continue
    side = "sell" if loss else "buy"
    key = sha("|".join([receipt["as_of"], sleeve, symbol, side, sha(target)]))
    item["order"] = dict(client_order_id="bb-"+key[:40], symbol=symbol, side=side,
                         type="market", time_in_force="gtc" if crypto else "day")
    if loss:
        item["order"]["qty"] = "0.001995000"
    else:
        item["order"]["notional"] = "225.00"
plan["sleeve_budget"] = dict(initial_usd="500.00", realized_pnl_usd="0.00",
    fees_paid_usd=ledger["fees_paid_usd"], cost_basis_usd="399.50" if loss else "0.00",
    market_value_usd="324.99" if loss else "0.00", virtual_cash="100.00" if loss else "500.00",
    virtual_equity="424.99" if loss else "500.00")
print(json.dumps(plan))
'''


class Rehearsal(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(dir="/tmp")
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.out = self.base/"results"
        self.out.mkdir(mode=0o700)
        self.summary = self.out/demo.SUMMARY
        self.fake = self.base/"fake"
        self.fake.write_text(FAKE)
        self.fake.chmod(0o700)

    def invoke(self, *args, success=True):
        proc = subprocess.run([sys.executable, "-BES", Path(demo.__file__).absolute(), *args],
                              cwd=self.out, env={"APCA_API_KEY_ID": "SYNTHETIC_CANARY",
                                                 "HOME": str(self.base/"absent")},
                              timeout=15, capture_output=True)
        self.assertEqual(proc.returncode, 0 if success else 1, proc.stderr)
        self.assertNotIn(b"SYNTHETIC_CANARY", proc.stdout+proc.stderr)
        if success:
            self.assertEqual(proc.stderr, b"")
        else:
            self.assertEqual(proc.stdout, b"")
        return proc

    def test_deterministic_private_summary(self):
        for args, mode in [((), "python_only"), (("--bin", self.fake), "external_dry_run")]:
            first = self.invoke(*args)
            raw = self.summary.read_bytes()
            inode = self.summary.stat().st_ino
            self.assertEqual(self.invoke(*args).stdout, first.stdout)
            self.assertEqual(self.summary.read_bytes(), raw)
            self.assertNotEqual(self.summary.stat().st_ino, inode)
            self.assertEqual(self.summary.stat().st_mode, stat.S_IFREG | 0o600)
            self.assertEqual(list(self.out.iterdir()), [self.summary])
            report = json.loads(raw)
            self.assertEqual(report["planner"], mode)
            self.assertTrue(report["synthetic"] and report["tier3_locked"])
            self.assertEqual(report["OwnerBTCFloor"], "0.000207247")
            self.assertNotIn(b"SYNTHETIC_CANARY", raw)
            self.assertNotIn(os.fsencode(self.base), raw)
            self.assertIn(b"| loss | 99924.74 | 424.99 | BREAKER | BREAKER |", first.stdout)
            good, stop, missing = report["scenarios"]
            self.assertEqual((good["preflight"], good["health"], good["breaker"]), ("READY", "HEALTHY", False))
            self.assertEqual([good[k] for k in ("etf_usd", "crypto_usd", "unspent_cash")],
                             ["225.00", "225.00", "50.00"])
            self.assertEqual((stop["breaker"], stop["deferred"], stop["health_latch_on_recovery"]),
                             (True, "NYSE_CLOSED", "BREAKER"))
            self.assertEqual(stop["btc_exit_qty"], "0.001995000")
            self.assertEqual(missing, dict(name="missing_budget", equity="99999.75",
                             virtual_equity=None, preflight="SLEEVE_REQUIRED", health="SLEEVE_REQUIRED"))

    def test_conservation(self):
        with localcontext() as ctx:
            ctx.prec = 50
            start, _, initial = demo.account()
            end, ledger, loss = demo.account(True)
            self.assertEqual(initial["market_value_usd"], "0.00")
            self.assertEqual(D(start["equity"])-D(end["equity"]), D("75.01"))
            self.assertEqual(D(initial["virtual_equity"])-D(loss["virtual_equity"]), D("75.01"))
            self.assertEqual(D(start["free_cash"])-D(end["free_cash"]), D("400.00"))
            self.assertEqual(D(loss["cost_basis_usd"])+D(ledger["fees_paid_usd"]), D("400.00"))
            self.assertEqual(D(loss["virtual_cash"])+D(loss["market_value_usd"]), D("424.99"))
            coin = end["positions"][-1]
            for field in ("qty", "available"):
                self.assertEqual(D(coin[field])-D(ledger["positions"][-1]["qty"]), D("0.000207247"))
            ctx.prec = 3
            self.assertEqual(demo.rehearse()["scenarios"][1]["virtual_equity"], "424.99")
            self.assertEqual(ctx.prec, 3)

    def test_no_credentials_or_network(self):
        # Fail on an attempted credential read, even of the disposable stub.
        real_open = os.open
        def guard(path, flags, *args, **kwargs):
            if Path(path).name == "paper.env":
                self.assertTrue(flags & os.O_EXCL and flags & os.O_WRONLY)
                self.assertTrue(Path(path).parent.parent.name.startswith("gelt-rehearsal-"))
            return real_open(path, flags, *args, **kwargs)
        with patch("os.open", side_effect=guard), patch("socket.socket", side_effect=AssertionError), \
             patch("subprocess.run", side_effect=AssertionError), patch.dict(os.environ, {"HOME": "/absent"}):
            report = demo.rehearse()
        self.assertEqual(report["planner"], "python_only")

    def test_budget_path_and_mode(self):
        for fault in ("link", "public", "absent"):
            state = self.base/fault
            snapshot, budget, _ = demo.account()
            demo.packet(state, snapshot, budget)
            path = state/preflight.BUDGET
            if fault == "link":
                path.rename(self.base/"saved")
                path.symlink_to(self.base/"saved")
            elif fault == "public":
                path.chmod(0o644)
            else:
                path.unlink()
            with self.assertRaises(preflight.Refusal):
                demo.gates(state, demo.OPEN)
            for audit in (None, demo.healthcheck.audit):
                result = preflight.run(["--state-dir", str(state)], audit, preflight.timestamp(demo.OPEN))
                self.assertEqual(result["reason"], "SLEEVE_REQUIRED" if fault == "absent" else "UNSAFE_PATH")

    def test_reject_unsafe_summary_or_executable(self):
        other = self.base/"untouched"
        other.write_bytes(b"unchanged")
        self.summary.symlink_to(other)
        self.invoke(success=False)
        self.assertEqual(other.read_bytes(), b"unchanged")
        self.summary.unlink()
        self.summary.write_bytes(b"old")
        self.summary.chmod(0o644)
        self.invoke(success=False)
        self.assertEqual(self.summary.read_bytes(), b"old")
        self.summary.unlink()
        link = self.base/"link"
        link.symlink_to(self.fake)
        self.invoke("--bin", link, success=False)
        self.fake.chmod(0o777)
        self.invoke("--bin", self.fake, success=False)
        self.out.chmod(0o755)
        self.invoke(success=False)
        self.assertFalse(self.summary.exists())

    def test_bad_plans_never_publish(self):
        for old, new in [('breaker=loss', 'breaker=False'), ('"0.001995000"', '"0.002202247"'),
                         ('"NYSE_CLOSED"', '"UNKNOWN"'), ('"424.99"', '"425.00"'),
                         ('tier3_locked=True', 'tier3_locked=False'), ('sys.exit("expected', 'sys.exit(0) # expected'),
                         ('print(json.dumps(plan))', 'Path("snapshot.json").touch(); print(json.dumps(plan))')]:
            self.assertIn(old, FAKE)
            self.fake.write_text(FAKE.replace(old, new))
            self.invoke("--bin", self.fake, success=False)
            self.assertFalse(self.summary.exists())

    def test_planner_isolation(self):
        outside = self.base/"synthetic-canary"
        outside.write_text("private")
        probes = [
            f"assert Path({str(outside)!r}).read_text() == 'private'",
            "import socket; socket.socket(socket.AF_UNIX).close()",
            "Path('paper.env').read_bytes()",
            "Path('unexpected').write_text('forbidden')",
        ]
        for probe in probes:
            with self.subTest(probe=probe):
                self.fake.write_text(FAKE.replace("def sha(text):", probe+"\ndef sha(text):"))
                failure = self.invoke("--bin", self.fake, success=False)
                self.assertEqual(failure.stderr, b"PLANNER_FAILED\n")
                self.assertFalse(self.summary.exists())

    def test_atomic_failure_preserves_previous_summary(self):
        self.invoke()
        original = self.summary.read_bytes()
        with patch("os.replace", side_effect=OSError), redirect_stderr(io.StringIO()):
            self.assertEqual(demo.main(["--output-dir", str(self.out)]), 1)
        self.assertEqual(self.summary.read_bytes(), original)
        self.assertEqual(list(self.out.iterdir()), [self.summary])


if __name__ == "__main__":
    unittest.main()
