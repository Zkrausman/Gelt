"""Synthetic private forward trios. No tapes or host service state."""
from contextlib import redirect_stderr, redirect_stdout
from decimal import localcontext
from fractions import Fraction
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import er20_companion_audit as audit
from ops.fleet.test_barbell_healthcheck import encoded, receipt, write


AS_OF = "2025-07-03T00:00:00Z"
NAMES = {
    "fixed": ("barbell.forward.json", "barbell.cappedcore.forward.json",
              "barbell.er20.cappedcore.forward.json"),
    "invvol": ("barbell.invvol.forward.json", "barbell.cappedcore.invvol.forward.json",
               "barbell.er20.cappedcore.invvol.forward.json"),
}


def trio(mode):
    v1 = dict(receipt(mode == "invvol"), max_dd_pct="0.000000", drawdown_episodes=[])
    capped = dict(v1, strategy="barbell500-lowvol-capped-core-"+mode, equity="520.10",
                  etf_cap="225.00", crypto_cap="160.00" if mode == "invvol" else "225.00")
    er = dict(capped, strategy="barbell500-er20-capped-core-"+mode, equity="520.11",
              owner_btc_floor="0.000207247", hard_stop_usd="425.00")
    return v1, capped, er


class Companion(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(dir="/tmp")
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.folder = self.base/"forward"
        self.folder.mkdir(mode=0o700)
        self.paths = [self.folder/name for name in NAMES["fixed"]]
        self.publish()

    def publish(self, mode="fixed", docs=None):
        for name, doc in zip(NAMES[mode], docs or trio(mode), strict=True):
            write(self.folder/name, encoded(doc))

    def args(self, mode="fixed", cutoff=AS_OF, folder=None):
        return ["--forward-dir", str(folder or self.folder), "--mode", mode, "--as-of", cutoff]

    def cli(self, success=False, **kwargs):
        result = subprocess.run([sys.executable, "-IS", audit.__file__, *self.args(**kwargs)],
                                env={}, cwd=self.base, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=10)
        self.assertEqual(result.returncode, 0 if success else 1, result.stderr)
        if success:
            self.assertEqual(result.stderr, b"")
            return json.loads(result.stdout)
        self.assertEqual(result.stdout, b"")
        self.assertEqual(result.stderr, b"ER20 companion audit refused\n")

    def refused(self, **kwargs):
        with redirect_stdout(io.StringIO()) as stdout, redirect_stderr(io.StringIO()) as stderr:
            self.assertEqual(audit.main(self.args(**kwargs)), 1)
        self.assertEqual(stdout.getvalue(), "")
        self.assertEqual(stderr.getvalue(), "ER20 companion audit refused\n")

    def test_both_modes_match_original_readers(self):
        self.publish("invvol")
        for mode, names in NAMES.items():
            raw = [(self.folder/name).read_bytes() for name in names]
            h = audit.health
            original = h.barbell_document(raw[0], mode)
            capped = h.audit.capped_receipt(raw[1], mode, h.unique, original)
            self.assertEqual((original, capped), trio(mode)[:2])
            for legacy in (original, capped):
                self.assertNotIn("owner_btc_floor", legacy)
                self.assertNotIn("hard_stop_usd", legacy)
            result = self.cli(True, mode=mode)
            self.assertEqual(result, audit.audit(self.folder, mode, AS_OF))
            self.assertEqual(result["mode"], mode)
            self.assertEqual(result["verdict"], "ALIGNED")
            self.assertEqual(result["status"], "NOT_QUALIFIED")
            self.assertEqual(result["route"], "ROUTE_SHADOW_ONLY")
            self.assertIs(result["tier3_locked"], True)
            self.assertEqual(result["er20_policy"], dict(owner_btc_floor="0.000207247", hard_stop_usd="425.00"))
            self.assertEqual(result["er20_minus_v1_usd"], "-15.50")
            self.assertEqual(result["er20_minus_lowvol_capped_core_usd"], "0.01")
            self.assertEqual(result["receipt_sha256"],
                             {name: hashlib.sha256(data).hexdigest() for name, data in zip(names, raw)})
            self.assertEqual(raw, [(self.folder/name).read_bytes() for name in names])

    def test_exact_even_under_small_decimal_context(self):
        docs = trio("fixed")
        for doc, tail in zip(docs, ("01", "00", "00")):
            doc["equity"] = "9"*120+"."+tail
        self.publish(docs=docs)
        with localcontext() as ctx:
            ctx.prec = 2
            report = audit.audit(self.folder, "fixed", AS_OF)
        self.assertEqual(report["er20_minus_v1_usd"], "-0.01")
        self.assertEqual(report["er20_minus_lowvol_capped_core_usd"], "0.00")

    def test_no_host_or_unselected_book(self):
        other = self.folder/NAMES["invvol"][0]
        os.mkfifo(other, 0o600)
        (self.folder/"unrelated").symlink_to(self.base/"absent")
        with patch.object(Path, "home", side_effect=AssertionError), \
                patch("socket.socket", side_effect=AssertionError), \
                patch.object(audit.health, "probe", side_effect=AssertionError), \
                patch("subprocess.run", side_effect=AssertionError):
            self.assertEqual(audit.audit(self.folder, "fixed", AS_OF)["verdict"], "ALIGNED")

    def test_missing_or_wrong_mode(self):
        for i, path in enumerate(self.paths):
            path.unlink()
            self.cli()
            write(path, encoded(trio("invvol")[i]))
            self.cli()
            self.publish()
        self.cli(mode="invvol")
        self.publish("invvol")
        for i, name in enumerate(NAMES["invvol"]):
            write(self.folder/name, encoded(trio("fixed")[i]))
            self.refused(mode="invvol")
            self.publish("invvol")

    def test_ambiguous_or_relative_arguments(self):
        for key, value in (("--mode", "fixed"), ("--as-of", AS_OF), ("--forward-dir", str(self.folder))):
            with self.subTest(key=key), redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as exit:
                audit.main([*self.args(), key, value])
            self.assertEqual(exit.exception.code, 2)
        self.cli(folder="forward")

    def test_legacy_v1_without_episodes(self):
        old = receipt()
        write(self.paths[0], encoded(old))
        self.assertEqual(self.cli(True)["equity_usd"]["v1"], old["equity"])

    def test_generation_and_history(self):
        self.cli(cutoff="2025-07-04T00:00:00Z")
        self.cli(cutoff="2025-07-02T00:00:00Z")
        self.cli(cutoff="2025-07-03T00:00:00+00:00")
        for i, path in enumerate(self.paths):
            for field, value in (("as_of", "2025-07-04T00:00:00Z"), ("etf_tape_sha256", "a"*64),
                                 ("crypto_tape_sha256", "f"*64), ("bars_processed", 90),
                                 ("etf_bars_processed", 125), ("crypto_first_date", "2025-04-04T00:00:00Z"),
                                 ("etf_first_date", "2025-01-03T00:00:00Z")):
                with self.subTest(i=i, field=field):
                    write(path, encoded(dict(trio("fixed")[i], **{field: value})))
                    self.refused()
            self.publish()
        for value in ("A"*64, "x"*64, "f"*63):
            self.publish(docs=[dict(doc, etf_tape_sha256=value) for doc in trio("fixed")])
            self.refused()

    def test_policy_and_schema_bindings(self):
        for i, path in enumerate(self.paths):
            doc = trio("fixed")[i]
            for key, value in (("schema", "other"), ("strategy", "barbell500-er20-capped-core-invvol"),
                               ("mode", "invvol"), ("status", "QUALIFIED"), ("route", "other"),
                               ("tier3_locked", 1), ("tier3_locked", False), ("tier3_locked", "true"),
                               ("state", "breaker_halted"), ("breaker_trips", 1), ("breaker_trips", False),
                               ("equity", "425.00"), ("equity", "520.110"), ("equity", "-1.00"),
                               ("etf_cap", "226.00"), ("reserve_cash", "49.99"), ("crypto_held", "DOGE"),
                               ("etf_held", "SPY"), ("owner_btc_floor", "0.000207246"),
                               ("hard_stop_usd", "424.99"), ("OwnerBTCFloor", "0.000207247")):
                with self.subTest(i=i, key=key, value=value):
                    write(path, encoded(dict(doc, **{key: value})))
                    self.refused()
            for key in doc:
                if i == 0 and key == "drawdown_episodes":
                    continue
                with self.subTest(missing=key, index=i):
                    write(path, encoded({k: v for k, v in doc.items() if k != key}))
                    self.refused()
            if i < 2:
                write(path, encoded(dict(doc, owner_btc_floor="0.000207247", hard_stop_usd="425.00")))
                self.refused()
            self.publish()

    def test_invvol_caps(self):
        for i in (1, 2):
            for etf, crypto in (("225.00", "149.99"), ("226.00", "224.00"),
                                ("200.00", "240.00"), ("225.00", "226.00")):
                docs = trio("invvol")
                docs[i].update(etf_cap=etf, crypto_cap=crypto)
                self.publish("invvol", docs)
                self.refused(mode="invvol")

    def test_json_aliases_and_nonfinite(self):
        path = self.paths[2]
        raw = path.read_bytes()
        for data in (b"", b"\xff", raw+b"\n", raw+b"{}", b"[]", b"null", b"{"*2000,
                     b'{"mode":"fixed",'+raw[1:], raw.replace(b'"fixed"', b'"fix\\u0065d"'),
                     raw.replace(b"[]", b'[{"x":1,"x":2}]'), b"x"*(audit.LIMIT+1)):
            with self.subTest(prefix=data[:10]):
                write(path, data)
                self.refused()
        for token in (b"NaN", b"Infinity", b"-Infinity", b"520.11", b"5e2", b"null", b"true"):
            write(path, raw.replace(b'"520.11"', token))
            self.refused()

    def test_episode_and_entry_exception(self):
        # Exactly 121+ ETF closes precede the first synthetic crypto day.
        docs = trio("fixed")
        for doc in docs:
            doc.update(as_of="2025-08-29T00:00:00Z", crypto_first_date="2025-07-02T00:00:00Z",
                       bars_processed=58, etf_bars_processed=164)

        def ratio(value):
            return dict(numerator=str(value.numerator), denominator=str(value.denominator))

        low = 275+225/Fraction("1.0005")
        episode = dict(peak_date="2025-07-02", trough_date="2025-07-02", recovery_date="2025-07-03",
                       recovered=True, peak_equity="500", trough_equity=ratio(low),
                       drawdown_pct=ratio((500-low)/500), peak_to_trough_sessions=0, duration_sessions=1)
        docs[2].update(drawdown_episodes=[episode], max_dd_pct="0.022489")
        self.publish(docs=docs)
        self.cli(True, cutoff=docs[0]["as_of"])
        for key, value in (("trough_equity", "499.99"), ("drawdown_pct", "0.01"),
                           ("duration_sessions", False), ("recovered", 1), ("recovery_date", "")):
            docs[2]["drawdown_episodes"] = [dict(episode, **{key: value})]
            self.publish(docs=docs)
            self.refused(cutoff=docs[0]["as_of"])
        docs[2]["drawdown_episodes"] = [episode]
        docs[1].update(drawdown_episodes=[episode], max_dd_pct="0.022489")
        self.publish(docs=docs)
        self.refused(cutoff=docs[0]["as_of"])

    def test_episode_summary_and_open_trough(self):
        row = dict(peak_date="2025-07-01", trough_date="2025-07-02", recovery_date="",
                   recovered=False, peak_equity="500", trough_equity="495", drawdown_pct="0.01",
                   peak_to_trough_sessions=1, duration_sessions=1)
        docs = trio("fixed")
        for doc in docs:
            doc.update(drawdown_episodes=[row], equity="495.00", max_dd_pct="1.000000")
        self.publish(docs=docs)
        self.assertEqual(self.cli(True)["er20_minus_v1_usd"], "0.00")
        for i, doc in enumerate(docs):
            for change in (dict(equity="495.01"), dict(max_dd_pct="1.000001"),
                           dict(drawdown_episodes=[dict(row, trough_date="2025-07-01")]),
                           dict(drawdown_episodes=[dict(row, peak_to_trough_sessions=True)]),
                           dict(drawdown_episodes=[dict(row, peak_equity="600", trough_equity="510",
                                                       drawdown_pct="0.15")],
                                equity="510.00", max_dd_pct="15.000000")):
                with self.subTest(index=i, change=change):
                    write(self.paths[i], encoded(dict(doc, **change)))
                    self.refused()
            self.publish(docs=docs)

    def test_open_episode_bounds_the_current_mark(self):
        row = dict(peak_date="2025-06-30", trough_date="2025-07-01", recovery_date="",
                   recovered=False, peak_equity="550", trough_equity="495", drawdown_pct="0.1",
                   peak_to_trough_sessions=1, duration_sessions=2)
        docs = trio("fixed")
        for doc in docs:
            doc.update(drawdown_episodes=[row], max_dd_pct="10.000000")
        self.publish(docs=docs)
        self.cli(True)
        for i, doc in enumerate(docs):
            for mark in ("494.99", "550.01"):
                write(self.paths[i], encoded(dict(doc, equity=mark)))
                self.refused()
            self.publish(docs=docs)

    def test_permissions_links_and_nonregular_files(self):
        alias = self.base/"alias"
        alias.symlink_to(self.folder)
        self.cli(folder=alias)
        parent = self.base/"parent"
        parent.symlink_to(self.base)
        self.cli(folder=parent/"forward")
        self.folder.chmod(0o750)
        self.cli()
        self.folder.chmod(0o700)
        for path in self.paths:
            path.chmod(0o640)
            self.cli()
            path.chmod(0o600)
            saved = self.base/"original"
            path.rename(saved)
            path.symlink_to(saved)
            self.cli()
            path.unlink()
            os.link(saved, path)
            self.refused()
            path.unlink()
            os.mkfifo(path, 0o600)
            self.refused()
            path.unlink()
            saved.rename(path)

    def test_replacement_or_mutation_during_validation(self):
        original = audit.companion
        for attack in ("replace", "same_size", "permission", "parent"):
            self.publish()
            path = self.paths[0]

            def change(*args):
                original(*args)
                if not args[-1]:
                    return
                if attack == "replace":
                    copy = self.base/"new"
                    write(copy, path.read_bytes())
                    copy.replace(path)
                elif attack == "same_size":
                    info = path.stat()
                    path.write_bytes(path.read_bytes().replace(b"535.61", b"535.62"))
                    os.utime(path, ns=(info.st_atime_ns, info.st_mtime_ns))
                elif attack == "permission":
                    path.chmod(0o644)
                else:
                    real = self.base/"moved"
                    self.folder.rename(real)
                    self.folder.symlink_to(real)

            with self.subTest(attack=attack), patch.object(audit, "companion", change):
                self.refused()


if __name__ == "__main__":
    unittest.main()
