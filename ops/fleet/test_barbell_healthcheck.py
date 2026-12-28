"""Disposable receipt, unit and compiled command checks. No systemd manager."""
from configparser import ConfigParser
from contextlib import redirect_stdout
from datetime import date, datetime, timedelta, timezone
import hashlib
import io
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import healthcheck as h


UNITS = Path(__file__).with_name("systemd")
NOW = datetime(2025, 7, 3, 0, 15, tzinfo=timezone.utc)
NAMES = ("barbell.forward.json", "barbell.invvol.forward.json")


def encoded(value):
    return json.dumps(value, separators=(",", ":")).encode()


def write(path, raw):
    path.write_bytes(raw)
    path.chmod(0o600)


def receipt(inverse=False):
    return dict(schema="gelt.barbell.forward.v1", crypto_tape_sha256="c"*64, etf_tape_sha256="e"*64,
                strategy="barbell500-volcap-lowvol" + ("-invvol" if inverse else ""),
                mode="invvol" if inverse else "fixed", state="active", as_of="2025-07-03T00:00:00Z",
                tier3_locked=True, route="ROUTE_SHADOW_ONLY", status="NOT_QUALIFIED",
                equity="535.61", reserve_cash="50.00", etf_cap="150.00" if inverse else "225.00",
                crypto_cap="300.00" if inverse else "225.00", max_dd_pct="0.112219",
                breaker_trips=0, etf_held="GLD", crypto_held="BTC/USD", bars_processed=91,
                etf_bars_processed=124, crypto_first_date="2025-04-03T00:00:00Z",
                etf_first_date="2025-01-02T00:00:00Z")


def boundary_receipt(trough, depth, trips=0, equity="425.00", dd="15.000000"):
    episode = dict(peak_date="2025-07-01", trough_date="2025-07-02", recovery_date="",
                   recovered=False, peak_equity="500", trough_equity=trough, drawdown_pct=depth,
                   peak_to_trough_sessions=1, duration_sessions=1)
    return dict(receipt(), equity=equity, max_dd_pct=dd, drawdown_episodes=[episode],
                breaker_trips=trips, state="breaker_halted" if trips else "active")


def service_command(home, unit="gelt-shadow-barbell.service"):
    config = ConfigParser(interpolation=None)
    config.read_string((UNITS / unit).read_text().replace("\\\n", " "))
    args = shlex.split(config["Service"]["ExecStart"])
    if args[:4] != [":/usr/bin/env", "-i", "/bin/sh", "-ec"]:
        raise AssertionError("expected isolated shell")
    args[0] = args[0][1:]
    return [arg.replace("%%", "%") if i == 4 else arg.replace("%h", str(home)) for i, arg in enumerate(args)]


class ForwardPair(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve() / "fixture home $test"
        self.root = self.home / ".local/state/gelt-shadow"
        self.folder = self.root / "barbell-forward"
        self.folder.mkdir(mode=0o700, parents=True)
        self.fixed, self.inverse = (self.folder / name for name in NAMES)
        self.enterContext(patch.object(Path, "home", return_value=self.home))

    def publish(self):
        write(self.fixed, encoded(receipt()))
        write(self.inverse, encoded(receipt(True)))

    def status(self, expected, now=NOW):
        actual, states = h.barbell_report(self.root, now)
        self.assertEqual(actual, expected)
        return states

    def test_template_pins_and_sandbox(self):
        units = self.home / "units"
        shutil.copytree(UNITS, units)
        self.assertTrue(h.templates(units))
        for suffix in ("service", "timer"):
            path = units / ("gelt-shadow-barbell." + suffix)
            raw = path.read_bytes()
            self.assertEqual(hashlib.sha256(raw).hexdigest(), h.UNITS[path.name])
            path.unlink()
            self.assertFalse(h.templates(units))
            path.write_bytes(raw + b"\n")
            self.assertFalse(h.templates(units))
            path.write_bytes(raw)
        self.assertTrue(h.templates(units))
        config = ConfigParser(interpolation=None)
        config.read(units / "gelt-shadow-barbell.service")
        svc = config["Service"]
        self.assertEqual(svc["Type"], "oneshot")
        self.assertEqual(svc["WorkingDirectory"], "%h/.local/state/gelt-shadow")
        self.assertEqual(svc["StateDirectory"], "gelt-shadow/barbell-forward")
        for key, value in dict(UMask="0077", StateDirectoryMode="0700", PrivateNetwork="yes",
                               ProtectSystem="strict", PrivateTmp="yes", NoNewPrivileges="yes").items():
            self.assertEqual(svc[key], value)
        self.assertFalse({"environment", "environmentfile", "loadcredential"} & set(svc))
        timer = ConfigParser(interpolation=None)
        timer.read(units / "gelt-shadow-barbell.timer")
        self.assertEqual(dict(timer["Timer"]), dict(oncalendar="*-*-* 00:15:00 UTC",
                         persistent="true", unit="gelt-shadow-barbell.service"))
        self.assertEqual(timer["Install"]["WantedBy"], "timers.target")

    def test_lifecycle_clock(self):
        config = ConfigParser(interpolation=None)
        config.read(UNITS / "gelt-barbell-lifecycle.service")
        self.assertEqual(config["Unit"]["After"], "gelt-shadow-barbell.service")
        self.assertEqual(set(config["Unit"]), {"description", "after"})
        svc = dict(config["Service"])
        command = svc.pop("execstart")
        self.assertIn(" -op eval-barbell-lifecycle -receipts ", command)
        v1, companion = command.split("publish barbell.cappedcore.lifecycle.json")
        self.assertNotIn("-strategy", v1)
        self.assertIn("publish barbell.lifecycle.json;", v1)
        self.assertIn("-strategy=lowvol-capped-core", companion)
        self.assertEqual(svc, dict(type="oneshot", workingdirectory="%h/.local/state/gelt-shadow",
                         statedirectory="gelt-shadow/barbell-lifecycle", statedirectorymode="0700",
                         timeoutstartsec="15min", umask="0077", nonewprivileges="yes", protectsystem="strict",
                         privatetmp="yes", privatenetwork="yes", restrictaddressfamilies="AF_UNIX",
                         standardoutput="null"))
        timer = ConfigParser(interpolation=None)
        timer.read(UNITS / "gelt-barbell-lifecycle.timer")
        self.assertEqual(dict(timer["Timer"]), dict(oncalendar="*-*-* 00:25:00 UTC",
                         persistent="true", unit="gelt-barbell-lifecycle.service"))
        self.assertEqual(dict(timer["Install"]), {"wantedby": "timers.target"})

    def test_lifecycle_command_and_private_replacement(self):
        command = service_command(self.home, "gelt-barbell-lifecycle.service")
        folder = self.root / "barbell-lifecycle"
        folder.mkdir(mode=0o700)
        target = folder / "barbell.lifecycle.json"
        (self.root / "healthcheck.py").write_text("""import os, sys
assert "UNRELATED" not in os.environ and sys.argv[2:] == [os.getcwd()]
if sys.argv[1] == "--barbell-inputs":
    print("a"*64)
else:
    assert sys.argv[1] == "--barbell-published"
    sys.exit(int(os.path.exists("missed")))
""")
        program = self.root / "gelt-shadow-fleet"
        program.write_text("""#!/usr/bin/python3 -IS
import json, os, sys
assert "UNRELATED" not in os.environ
print(json.dumps(sys.argv[1:]))
with open(sys.argv[-1], "xb") as out:
    os.fchmod(out.fileno(), 0o600)
    out.write(b"replacement")
sys.exit(int(os.path.exists("fail")))
""")
        program.chmod(0o700)

        def run(ok):
            result = subprocess.run(command, cwd=self.root, env={"UNRELATED": "discard"}, capture_output=True)
            self.assertEqual(result.returncode == 0, ok, result.stderr)
            self.assertCountEqual(folder.iterdir(), [target, folder / "barbell.cappedcore.lifecycle.json"])
            return result.stdout

        self.assertEqual(json.loads(run(True)), [
            "-op", "eval-barbell-lifecycle", "-receipts", str(self.folder),
            "-etf-tape", str(self.root / "etf-snapshots" / ("a"*64 + ".json")),
            "-crypto-tape", str(self.root / "tape/bars.json"), "-out", str(target)])
        write(target, b"prior")
        missed = self.root / "missed"
        missed.touch()
        self.assertEqual(run(False), b"")
        missed.unlink()
        (self.root / "fail").touch()
        self.assertTrue(run(False))
        self.assertEqual(target.read_bytes(), b"prior")
        (self.root / "fail").unlink()
        target.chmod(0o644)
        self.assertEqual(run(False), b"")
        target.chmod(0o600)
        run(True)
        self.assertEqual(target.read_bytes(), b"replacement")

    def test_cobalt_install_and_assignments_survive_repin(self):
        name = "gelt-shadow-cobalt.service"
        path = self.home / name
        raw = (UNITS / name).read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), h.UNITS[name])
        self.assertTrue(h.pinned_unit(UNITS, name, h.UNITS[name]))
        install = b"[Install]\nWantedBy=default.target\n"
        self.assertTrue(raw.endswith(install))
        cases = [raw.replace(install, other) for other in
                 (b"", b"WantedBy=default.target\n", install * 2, install.replace(b"default", b"other"))]
        cases.append(raw.replace(b"127.0.0.1", b"0.0.0.0"))
        for key, leaf in zip(("FORWARD", "INVVOL"), NAMES):
            flag = f'"GELT_COBALT_BARBELL_{key}=%h/.local/state/gelt-shadow/barbell-forward/{leaf}"'.encode()
            self.assertEqual(raw.count(flag), 1)
            for bad in (b"", flag + b" " + flag, flag.replace(b"%h/", b""), flag.replace(b"%h", b"/tmp"),
                        flag.replace(b"barbell-forward/", b"barbell-forward/../")):
                cases.append(raw.replace(flag, bad))
        for changed in cases:
            write(path, changed)
            self.assertFalse(h.pinned_unit(self.home, name, hashlib.sha256(changed).hexdigest()))

    def test_command_arguments_and_failure(self):
        # Record the actual arguments after shell expansion, including a home
        # with spaces and a literal dollar. Never launch a service manager.
        program = self.root / "gelt-shadow-fleet"
        program.write_text("""#!/usr/bin/python3 -IS
import json, os, sys
if "UNRELATED" in os.environ:
    sys.exit(8)
with open("calls", "a") as trace:
    print(json.dumps(sys.argv[1:]), file=trace)
if os.path.exists("fail"):
    sys.exit(9)
""")
        program.chmod(0o700)
        (self.root / "healthcheck.py").write_text("""import os, sys
if "UNRELATED" in os.environ or sys.argv[2:] != [os.getcwd()]:
    sys.exit(8)
if sys.argv[1] == "--barbell-inputs":
    print("a"*64)
elif sys.argv[1] == "--barbell-published":
    open("checked", "x").close()
else:
    sys.exit(7)
""")
        kwargs = dict(cwd=self.root, env={"UNRELATED": "discard"}, capture_output=True)
        command = service_command(self.home)
        calls, checked = self.root / "calls", self.root / "checked"
        common = ["-etf-tape", str(self.root / "etf-snapshots" / ("a"*64+".json")),
                  "-crypto-tape", str(self.root / "tape/bars.json"), "-out", str(self.folder)]
        op = ["-op", "simulate-barbell-forward"]
        subprocess.run(command, check=True, **kwargs)
        self.assertEqual(list(map(json.loads, calls.read_text().splitlines())),
                         [op + common, op + ["-invvol"] + common,
                          op + ["-strategy=lowvol-capped-core"] + common,
                          op + ["-strategy=lowvol-capped-core", "-invvol"] + common])
        checked.unlink()
        calls.unlink()
        (self.root / "fail").touch()
        self.assertEqual(subprocess.run(command, **kwargs).returncode, 9)
        self.assertEqual(json.loads(calls.read_text()), op + common)
        self.assertFalse(checked.exists())

    def test_all_clocks_cli(self):
        def check(code, status):
            out = io.StringIO()
            args = ["healthcheck", "--all-clocks", str(self.root)]
            with patch.object(sys, "argv", args), patch.object(h, "datetime") as clock, \
                    patch.object(h, "shadow_inputs", return_value={"shadow_only": True}), \
                    patch.object(h, "options_clock", return_value=True), \
                    patch.object(h, "etf_report", return_value=("current", None)), redirect_stdout(out):
                clock.now.return_value = NOW
                self.assertEqual(h.main(), code, out.getvalue())
            result = json.loads(out.getvalue())
            self.assertEqual(result["barbell_status"], status)
            self.assertEqual(result["healthy"], code == 0)
            self.assertEqual(result["checks"].get("barbell_forward"),
                             None if status == "unavailable" else not code)
            self.assertNotIn(str(self.home), out.getvalue())
            return result["barbell_states"]

        env = self.home / ".config/gelt-shadow/marketdata.env"
        env.parent.mkdir(mode=0o700, parents=True)
        env.touch(mode=0o600)
        self.folder.rmdir()
        check(0, "unavailable")
        self.assertFalse(self.folder.exists())
        self.folder.mkdir(mode=0o700)
        check(0, "unavailable")
        self.publish()
        self.assertEqual(check(0, "current"), {"fixed": "active", "invvol": "active"})
        # Identical displays. Only the exact episode distinguishes the two states.
        for trough, depth, expected in (("425.000001", "0.149999998", 0), ("425", "0.15", 1)):
            for trips in (0, 1):
                with self.subTest(trough=trough, trips=trips):
                    doc = boundary_receipt(trough, depth, trips)
                    write(self.fixed, encoded(doc))
                    if trips == expected:
                        self.assertEqual(check(0, "current")["fixed"], doc["state"])
                    else:
                        self.assertEqual(check(1, "invalid"), {})
        self.publish()
        self.inverse.unlink()
        check(1, "invalid")
        self.publish()
        self.fixed.unlink()
        check(1, "invalid")
        self.publish()
        self.fixed.write_bytes(b"{}")
        check(1, "invalid")

    def etf_receipt(self, day):
        path = self.root / "etf-forward/etf.forward.json"
        path.parent.mkdir(mode=0o700, exist_ok=True)
        books = [dict(held="", target="", sleeve=cap, bps=fee, latest_decision=None,
                      equity=cap, spy_equity=cap) for cap in (225, 450) for fee in (5, 10, 15)]
        doc = dict(schema="gelt.etf.forward.v1", tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                   calendar="NYSE-2025-2027-v1", tape_sha256="a"*64, as_of=day+"T22:05:00Z", books=books)
        write(path, encoded(doc))
        return path

    def test_etf_holiday_and_next_deadline(self):
        # Previous session, closure, next session. Early closes still require a publication.
        for previous, closed, following in (
                ("2025-01-08", "2025-01-09", "2025-01-10"),
                ("2025-04-17", "2025-04-18", "2025-04-21"),
                ("2026-04-02", "2026-04-03", "2026-04-06"),
                ("2027-03-25", "2027-03-26", "2027-03-29"),
                ("2026-07-02", "2026-07-03", "2026-07-06"),
                ("2027-07-02", "2027-07-05", "2027-07-06"),
                ("2026-11-25", "2026-11-26", "2026-11-27"),
                ("2026-12-24", "2026-12-25", "2026-12-28"),
                ("2027-12-23", "2027-12-24", "2027-12-27"),
                ("2022-12-30", "2023-01-02", "2023-01-03")):
            with self.subTest(closure=closed):
                path = self.etf_receipt(previous)
                holiday = datetime.fromisoformat(closed+"T23:00:00+00:00")
                deadline = datetime.fromisoformat(following+"T22:05:00+00:00")
                self.assertEqual(h.etf_report(path, holiday, None), ("current", None))
                self.assertEqual(h.etf_clock(path, deadline-timedelta(microseconds=1), None), "current")
                self.assertEqual(h.etf_clock(path, deadline, None), "stale")
                self.etf_receipt(following)
                self.assertEqual(h.etf_clock(path, holiday, None), "invalid")
                self.assertEqual(h.etf_clock(path, deadline, None), "current")

    def test_etf_missed_session_stays_stale(self):
        for previous, check in (("2026-12-23", "2026-12-25"),  # missed Christmas Eve
                                ("2027-12-30", "2028-01-02"),  # Saturday New Year leaves Friday open
                                ("2021-06-17", "2021-06-18"),  # before NYSE adopted Juneteenth
                                ("2026-10-09", "2026-10-12"),  # federal holiday, exchange open
                                ("2026-11-10", "2026-11-11")):
            with self.subTest(check=check):
                now = datetime.fromisoformat(check+"T22:05:00+00:00")
                self.assertEqual(h.etf_clock(self.etf_receipt(previous), now, None), "stale")

    def test_etf_calendar_matches_pinned_barbell_sessions(self):
        day = date(2025, 1, 1)
        while day < date(2028, 1, 1):
            self.assertEqual(day.weekday() < 5 and not h.nyse_holiday(day), h.session(day), day)
            day += timedelta(days=1)

    def test_etf_christmas_all_clocks(self):
        path = self.etf_receipt("2026-12-24")
        env = self.home / ".config/gelt-shadow/marketdata.env"
        env.parent.mkdir(mode=0o700, parents=True)
        env.touch(mode=0o600)
        for day, status, healthy in ((25, "current", True), (27, "current", True),
                                     (28, "stale", False), (29, "invalid", False)):
            with self.subTest(day=day):
                if status == "invalid":
                    write(path, b"{}")
                output = io.StringIO()
                with patch.object(sys, "argv", ["healthcheck", "--all-clocks", str(self.root)]), \
                        patch.object(h, "datetime") as clock, redirect_stdout(output), \
                        patch.object(h, "shadow_inputs", return_value={"shadow_only": True}), \
                        patch.object(h, "options_clock", return_value=True):
                    clock.now.return_value = datetime(2026, 12, day, 22, 5, tzinfo=timezone.utc)
                    self.assertEqual(h.main(), int(not healthy), output.getvalue())
                result = json.loads(output.getvalue())
                self.assertEqual(result["etf_status"], status)
                self.assertIs(result["checks"]["etf_forward"], healthy)
                self.assertIs(result["healthy"], healthy)

    def test_wire_and_history(self):
        self.publish()
        self.status("current")
        self.status("invalid", NOW - timedelta(days=1))
        self.status("stale", NOW + timedelta(days=1))
        for field, value in (
                ("schema", "gelt.barbell.forward.v2"), ("route", "other"), ("tier3_locked", 1),
                ("status", "PASS"), ("mode", "invvol"), ("strategy", "wrong"), ("state", "unknown"),
                ("etf_tape_sha256", "F"*64), ("crypto_tape_sha256", "0"*63), ("unexpected", 1),
                ("as_of", "2025-07-03T00:00:00+00:00"), ("bars_processed", True),
                ("bars_processed", 92), ("etf_bars_processed", 123), ("etf_bars_processed", 124.0),
                ("crypto_first_date", "2025-04-03T01:00:00Z"), ("etf_first_date", "2025-01-01T00:00:00Z"),
                ("etf_held", "SPY"), ("crypto_held", "SOL/USD"), ("equity", 535.61),
                ("equity", "50/3"), ("equity", "535.6"), ("equity", "0535.61"), ("equity", "5e2"),
                ("equity", "490.00"), ("reserve_cash", "50.01"), ("etf_cap", "225.01"),
                ("max_dd_pct", "-0.000001"), ("max_dd_pct", "0.1122190"),
                ("breaker_trips", False), ("breaker_trips", 1), ("state", "breaker_halted")):
            with self.subTest(field=field, value=value):
                write(self.fixed, encoded({**receipt(), field: value}))
                self.status("invalid")
        original = receipt()
        for field in ("crypto_first_date", "etf_first_date", "etf_bars_processed"):
            legacy = original.copy()
            del legacy[field]
            write(self.fixed, encoded(legacy))
            self.status("invalid")
        for raw in (b"", b"[]", b"\xff", b"x"*65537, encoded(original)+b"{}",
                    b'{"tier3_locked":false,' + encoded(original)[1:]):
            write(self.fixed, raw)
            self.status("invalid")

    def test_drawdown_episodes(self):
        self.publish()
        first = dict(peak_date="2025-06-27", trough_date="2025-06-28", recovery_date="2025-06-30",
                     recovered=True, peak_equity="500", trough_equity="495", drawdown_pct="0.01",
                     peak_to_trough_sessions=1, duration_sessions=3)
        last = dict(first, peak_date="2025-06-30", trough_date="2025-07-01", recovery_date="",
                    recovered=False, peak_equity="525", trough_equity="500",
                    drawdown_pct=dict(numerator="1", denominator="21"), duration_sessions=2)
        doc = dict(receipt(), equity="512.50", max_dd_pct="4.761905", drawdown_episodes=[first, last])
        write(self.fixed, encoded(doc))
        self.status("current")
        for change in (dict(unexpected=True), dict(peak_date="20250630"), dict(peak_date="2025-06-29"),
                       dict(trough_date="2025-07-02"), dict(recovery_date="2025-07-02"),
                       dict(recovered=0), dict(recovered=True), dict(peak_to_trough_sessions=True),
                       dict(duration_sessions=2.0), dict(duration_sessions=1), dict(duration_sessions=3),
                       dict(peak_equity="525.0"), dict(peak_equity=525), dict(trough_equity="500.01"),
                       dict(drawdown_pct="1/21"), dict(drawdown_pct="0.04761905"),
                       dict(drawdown_pct=dict(numerator="2", denominator="42")),
                       dict(drawdown_pct=dict(numerator="1", denominator="0")),
                       dict(drawdown_pct=dict(numerator="1", denominator="21", extra=0))):
            with self.subTest(change=change):
                write(self.fixed, encoded(dict(doc, drawdown_episodes=[first, dict(last, **change)])))
                self.status("invalid")
        for rows in (None, {}, [], [None], [first], [last, first], [first, first, last],
                     [dict(first, recovery_date="2025-06-29"), last],
                     [dict(first, drawdown_pct=dict(numerator="1", denominator="100")), last],
                     [first, {k: v for k, v in last.items() if k != "recovered"}]):
            write(self.fixed, encoded(dict(doc, drawdown_episodes=rows)))
            self.status("invalid")
        raw = encoded(doc)
        for bad in (raw.replace(b'"recovered":true', b'"recovered":true,"recovered":true'),
                    raw.replace(b'"denominator":"21"', b'"denominator":"21","denominator":"21"'),
                    raw.replace(b"4.761905", b"4.761904"), raw.replace(b"2025-06-27", b"2025-04-02")):
            write(self.fixed, bad)
            self.status("invalid")

    def test_episode_history_size_and_precision(self):
        self.publish()
        # Retain a tiny exact perturbation beyond the displayed 1% depth.
        rows = []
        for i in range(16):
            peak = date(2025, 5, 30) + timedelta(days=2*i)
            rows.append(dict(peak_date=str(peak), trough_date=str(peak + timedelta(days=1)),
                             recovery_date=str(peak + timedelta(days=2)), recovered=True,
                             peak_equity="500", trough_equity="494." + "9"*2100,
                             drawdown_pct="0.01" + "0"*2100 + "2",
                             peak_to_trough_sessions=1, duration_sessions=2))
        doc = dict(receipt(), max_dd_pct="1.000000", drawdown_episodes=rows)
        self.assertGreater(len(encoded(doc)), 64 << 10)
        write(self.fixed, encoded(doc))
        self.status("current")
        rows[-1]["drawdown_pct"] = "0.01"
        write(self.fixed, encoded(doc))
        self.status("invalid")
        write(self.fixed, b"x" * ((512 << 10) + 1))
        with patch.object(h, "bounded", side_effect=AssertionError("opened oversized receipt")):
            self.status("invalid")

    def test_pair_identity(self):
        self.publish()
        for delta in (dict(crypto_tape_sha256="a"*64), dict(etf_tape_sha256="b"*64),
                      dict(bars_processed=90, crypto_first_date="2025-04-04T00:00:00Z"),
                      dict(etf_bars_processed=123, etf_first_date="2025-01-03T00:00:00Z")):
            other = encoded({**receipt(True), **delta})
            self.assertTrue(h.barbell_document(other, "invvol"))
            write(self.inverse, other)
            self.status("invalid")
        write(self.inverse, encoded(receipt()))
        self.status("invalid")

    def test_exact_caps_and_breaker(self):
        self.publish()
        for inverse, etf, crypto in ((False, "224.99", "225.01"), (True, "149.99", "300.01"),
                                     (True, "300.01", "149.99"), (True, "175.01", "275.00")):
            with self.subTest(etf=etf):
                write(self.inverse if inverse else self.fixed,
                      encoded(dict(receipt(inverse), etf_cap=etf, crypto_cap=crypto)))
                self.status("invalid")
                self.publish()
        for equity, dd, trips, state, expected in (
                ("425.01", "14.999999", 0, "active", "current"),
                ("425.00", "14.999999", 0, "active", "invalid"),
                ("500.00", "15.000000", 0, "active", "invalid"),
                ("425.00", "15.000000", 1, "breaker_halted", "current"),
                ("575.00", "18.000000", 1, "breaker_halted", "current"),
                ("425.00", "14.999999", 1, "breaker_halted", "invalid"),
                ("425.00", "15.000000", 2, "breaker_halted", "invalid"),
                ("49.99", "95.000000", 1, "breaker_halted", "invalid"),
                ("500.00", "100.000001", 1, "breaker_halted", "invalid")):
            with self.subTest(equity=equity, dd=dd, state=state):
                write(self.fixed, encoded(dict(receipt(), state=state, equity=equity,
                                               breaker_trips=trips, max_dd_pct=dd)))
                states = self.status(expected)
                if expected == "current":
                    self.assertEqual(states["fixed"], state)

    def test_rounded_breaker_boundaries(self):
        self.publish()
        for trough, depth, equity, dd, expected in (
                ("425.004", "0.149992", "425.00", "14.999200", 0),
                ("424.996", "0.150008", "425.00", "15.000800", 1),
                ("425.000005", "0.14999999", "425.00", "14.999999", 0),
                ("424.999995", "0.15000001", "425.00", "15.000001", 1),
                ("424.99", "0.15002", "424.99", "15.002000", 1),
                ("425.05", "0.1499", "425.05", "14.990000", 0),
                # Even an untripped account at 14.99% needs at least $425.05.
                ("425.05", "0.1499", "425.01", "14.990000", None)):
            for trips in (0, 1):
                with self.subTest(equity=equity, dd=dd, trips=trips):
                    write(self.fixed, encoded(boundary_receipt(trough, depth, trips, equity, dd)))
                    self.status("current" if trips == expected else "invalid")

        # A higher peak isolates the rounded drawdown from the equity floor.
        for trips in (0, 1):
            doc = boundary_receipt("510.0000024", "0.149999996", trips, equity="510.00")
            doc["drawdown_episodes"][0]["peak_equity"] = "600"
            write(self.fixed, encoded(doc))
            self.status("invalid" if trips else "current")

    def test_final_trough_must_round_to_equity(self):
        self.publish()
        doc = boundary_receipt("510.0000024", "0.149999996")
        doc["drawdown_episodes"][0]["peak_equity"] = "600"
        write(self.fixed, encoded(doc))
        self.status("invalid")
        for equity, expected in (("425.00", "invalid"), ("425.01", "current")):
            write(self.fixed, encoded(boundary_receipt("425.005", "0.14999", equity=equity, dd="14.999000")))
            self.status(expected)

    def test_recovered_breaker_stays_latched(self):
        self.publish()
        doc = boundary_receipt("495", "0.01", equity="495.00")
        earlier = dict(doc["drawdown_episodes"][0], peak_date="2025-06-29", trough_date="2025-06-30",
                       recovery_date="2025-07-01", recovered=True, duration_sessions=2,
                       trough_equity="425", drawdown_pct="0.15")
        doc["drawdown_episodes"].insert(0, earlier)
        write(self.fixed, encoded(doc))
        self.status("invalid")
        write(self.fixed, encoded(dict(doc, state="breaker_halted", breaker_trips=1)))
        self.status("current")

    def test_warmup(self):
        for inverse, name in enumerate(NAMES):
            doc = dict(receipt(inverse), state="warmup", equity="500.00", max_dd_pct="0.000000",
                       etf_held="", crypto_held="", bars_processed=54, crypto_first_date="2025-05-10T00:00:00Z",
                       etf_cap="225.00", crypto_cap="225.00", drawdown_episodes=[])
            write(self.folder / name, encoded(doc))
        self.status("current")
        for delta in (dict(state="active"), dict(etf_held="GLD"), dict(equity="500.01"),
                      dict(max_dd_pct="0.000001"), dict(etf_cap="200.00", crypto_cap="250.00")):
            write(self.inverse, encoded({**doc, **delta}))
            self.status("invalid")

    def test_active_before_first_eligible_trade(self):
        # Day 55 flips the state at the end of the day. No prior open
        # could trade even with extensive ETF pre-roll history.
        for inverse, name in enumerate(NAMES):
            write(self.folder / name, encoded(dict(receipt(inverse), bars_processed=55,
                                                   crypto_first_date="2025-05-09T00:00:00Z")))
        self.status("invalid")
        initial = dict(equity="500.00", max_dd_pct="0.000000", etf_held="", crypto_held="",
                       etf_cap="225.00", crypto_cap="225.00", bars_processed=55,
                       crypto_first_date="2025-05-09T00:00:00Z")
        for inverse, name in enumerate(NAMES):
            write(self.folder / name, encoded(dict(receipt(inverse), **initial)))
        self.status("current")
        for inverse, name in enumerate(NAMES):
            base = dict(receipt(inverse), **initial)
            for change in (dict(equity="500.01"), dict(max_dd_pct="0.000001"),
                           dict(etf_held="GLD"), dict(crypto_held="BTC/USD"),
                           dict(etf_cap="224.99", crypto_cap="225.01"),
                           dict(state="breaker_halted", breaker_trips=1, max_dd_pct="15.000000")):
                with self.subTest(mode=base["mode"], change=change):
                    write(self.folder / name, encoded({**base, **change}))
                    self.status("invalid")
            write(self.folder / name, encoded(base))
        # July 2 is a session. Day 56 may trade ETF with 121 prior closes,
        # but the crypto breakout needs another completed observation.
        for inverse, name in enumerate(NAMES):
            doc = dict(receipt(inverse), **initial)
            doc.update(bars_processed=56, crypto_first_date="2025-05-08T00:00:00Z",
                       etf_held="GLD", equity="499.89", max_dd_pct="0.022489")
            write(self.folder / name, encoded(doc))
        self.status("current")
        write(self.inverse, encoded(dict(doc, crypto_held="BTC/USD")))
        self.status("invalid")

    def test_unsafe_paths_and_env_alias(self):
        self.publish()
        for path in (self.folder, self.fixed, self.inverse):
            original = path.stat().st_mode
            path.chmod(0o755 if path == self.folder else 0o640)
            self.status("invalid")
            path.chmod(original)
        for path in (self.fixed, self.inverse, self.folder, self.root):
            saved = path.rename(path.with_name("original"))
            path.symlink_to(saved)
            self.status("invalid")
            path.unlink()
            saved.rename(path)
        alias = self.folder / "linked"
        os.link(self.fixed, alias)
        self.status("invalid")
        alias.unlink()
        with patch.object(h, "bounded", side_effect=AssertionError("opened protected input")):
            self.assertEqual(h.barbell_report(self.root, NOW, self.inverse.stat())[0], "invalid")
        self.inverse.unlink()
        os.mkfifo(self.inverse, 0o600)
        self.status("invalid")
        self.inverse.unlink()
        self.inverse.symlink_to("missing")
        self.status("invalid")
        with patch("os.open", side_effect=AssertionError("opened restricted root")):
            for part in ("..", ".gelt-brk150-paper", "gelt-datalake", "sealed-holdout-fixture"):
                self.assertEqual(h.barbell_report(self.root / part, NOW)[0], "invalid")

    def test_descriptor_open_and_pre_open_swap(self):
        self.publish()
        original = os.open
        opened = []

        def inspect(name, flags, *args, **kwargs):
            if str(name) in NAMES:
                self.assertIsNotNone(kwargs.get("dir_fd"))
                self.assertTrue(flags & os.O_NOFOLLOW)
                self.assertTrue(flags & os.O_NONBLOCK)
                self.assertEqual(flags & os.O_ACCMODE, os.O_RDONLY)
                opened.append(str(name))
            return original(name, flags, *args, **kwargs)

        with patch("os.open", side_effect=inspect):
            self.status("current")
        self.assertEqual(opened, list(NAMES))
        read = h.bounded

        def replace(*args, **kwargs):
            self.fixed.rename(self.folder / "prior")
            write(self.fixed, encoded(receipt()))
            with patch("builtins.open", side_effect=AssertionError("opened replacement")):
                return read(*args, **kwargs)

        with patch.object(h, "bounded", side_effect=replace):
            self.status("invalid")
        with patch("os.geteuid", return_value=os.geteuid()+1):
            self.status("invalid")

    def test_publication_races(self):
        read = h.bounded
        for change in ("rename", "remove", "edit", "repoint", "permissions"):
            self.publish()

            def swap(*args, **kwargs):
                raw = read(*args, **kwargs)
                if args[0].name == self.inverse.name:
                    if change == "repoint":
                        self.folder.rename(self.root / "old")
                        self.folder.mkdir(mode=0o700)
                        self.publish()
                    elif change == "remove":
                        self.fixed.unlink()
                    elif change == "rename":
                        self.fixed.rename(self.folder / "before")
                        write(self.fixed, encoded(receipt()))
                    elif change == "permissions":
                        self.fixed.chmod(0o644)
                    else:
                        self.fixed.write_bytes(encoded(dict(receipt(), equity="535.62")))
                return raw

            with self.subTest(change=change), patch.object(h, "bounded", side_effect=swap):
                self.status("invalid")
        self.publish()
        self.status("current")


def frames(count):
    result = []
    for i in range(count):
        opened = date(2025, 4, 3) + timedelta(days=i)
        closed = opened + timedelta(days=1)
        bars = []
        for symbol in ("BTC", "ETH", "SOL", "AVAX", "LINK", "LTC"):
            price = str(100 + i if symbol == "BTC" else 100)
            bars.append(dict(Symbol=symbol+"/USD", T=str(opened)+"T00:00:00Z",
                             O=price, H=price, L=price, C=price, V="1", Timeframe="1d", Closed=True,
                             provenance=f"coinbase-exchange received_at={closed}T00:05:00Z"))
        result.append(dict(as_of=str(closed)+"T00:00:00Z", bars=bars))
    return result


def macro(through):
    # Independently enumerated 2025 sessions, including the July 3 early close.
    dates = []
    day = date(2025, 1, 1)
    while day <= through:
        if day.weekday() < 5 and (day.month, day.day) not in {
                (1, 1), (1, 9), (1, 20), (2, 17), (4, 18), (5, 26), (6, 19), (7, 4)}:
            dates.append(str(day) + ("T05:00:00Z" if day < date(2025, 3, 9) else "T04:00:00Z"))
        day += timedelta(days=1)
    bars = {s: [dict(t=t, o=100+i, c=100+i) for i, t in enumerate(dates)]
            for s in ("GLD", "QQQ", "SMH", "SPY", "TLT", "XLE")}
    return dict(as_of=str(through)+"T22:05:00Z", calendar="NYSE-2025-2027-v1",
                tier3_locked=True, route="ROUTE_SHADOW_ONLY", bars=bars)


class CompiledReplay:
    """The shell harness supplies its own freshly built offline binary."""

    def runTest(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        home = Path(temp.name).resolve() / "daily $fixture home"
        root = home / ".local/state/gelt-shadow"
        for folder in ("tape", "etf-snapshots", "etf-forward", "barbell-forward"):
            (root / folder).mkdir(mode=0o700, parents=True)
        binary = root / "gelt-shadow-fleet"
        shutil.copyfile(self.binary, binary)
        binary.chmod(0o700)
        # Exercise the reviewed CLI with a disposable clock. No runtime
        # date override exists in the production checker or the unit.
        shutil.copyfile(h.__file__, root / "reviewed.py")
        shutil.copyfile(h.audit.__file__, root / "options_audit_health.py")
        (root / "healthcheck.py").write_text('''import datetime, runpy
from pathlib import Path
class Clock(datetime.datetime):
    @classmethod
    def now(cls, tz=None):
        return cls.fromisoformat(Path("clock").read_text()).astimezone(tz)
datetime.datetime = Clock
runpy.run_path("reviewed.py", run_name="__main__")
''')
        command = service_command(home)
        tape = root / "tape/bars.json"
        output = root / "barbell-forward"
        paths = [output / name for name in NAMES]

        clocked = root / "clocked"
        shutil.copyfile(self.clocked, clocked)
        clocked.chmod(0o700)
        original = root / "original"
        life_command = service_command(home, "gelt-barbell-lifecycle.service")
        life = root / "barbell-lifecycle/barbell.lifecycle.json"
        life.parent.mkdir(mode=0o700)

        def lifecycle(day, ok):
            tick = day.replace(minute=25)
            (root / "clock").write_text(tick.isoformat())
            before = (life.stat().st_ino, life.read_bytes()) if life.exists() else None
            binary.rename(original)
            clocked.rename(binary)
            try:
                result = subprocess.run(life_command, cwd=root, env={"UNRELATED": "discard"},
                                        capture_output=True, timeout=15)
            finally:
                binary.rename(clocked)
                original.rename(binary)
            self.assertEqual(result.returncode == 0, ok, result.stderr)
            self.assertCountEqual(life.parent.iterdir(), [life, life.parent / h.audit.CAPPED_REPORT])
            if ok:
                self.assertEqual(result.stdout, life.read_bytes())
                capped = json.loads((life.parent / h.audit.CAPPED_REPORT).read_bytes())
                self.assertEqual([b["receipt_sha256"] for b in capped["books"]],
                                 [hashlib.sha256((output / n).read_bytes()).hexdigest() for n in h.audit.CAPPED_NAMES])
                doc = json.loads(result.stdout)
                self.assertEqual(doc["as_of"], str(tick.date()) + "T00:00:00Z")
                self.assertEqual([b["receipt_sha256"] for b in doc["books"]],
                                 [hashlib.sha256(p.read_bytes()).hexdigest() for p in paths])
            else:
                self.assertEqual(result.stdout, b"")
                self.assertEqual((life.stat().st_ino, life.read_bytes()), before)
            with patch.object(h, "datetime") as clock, patch.object(Path, "home", return_value=home):
                clock.now.return_value = tick
                report = h.all_clocks(root, home / "absent.env", 0)
                self.assertIs(report["checks"]["barbell_lifecycle"], ok)
                self.assertIs(h.templates(UNITS), ok)

        def publish_etf(day):
            data = encoded(macro(day))
            path = root / "etf-snapshots" / (hashlib.sha256(data).hexdigest()+".json")
            write(path, data)
            subprocess.run([binary, "-op", "simulate-etf-shadow", "-lowvol", "-tape", path,
                            "-out", root / "etf-forward"], cwd=root, env={}, capture_output=True, check=True)
            return path

        def read_pair():
            return [(p.stat().st_ino, p.read_bytes()) for p in paths]

        def run(at, ok, bars=None, sessions=None):
            (root / "clock").write_text(at.isoformat())
            before = read_pair() if paths[0].exists() else []
            result = subprocess.run(command, cwd=root, env={"UNRELATED": "discard"},
                                    capture_output=True, timeout=15)
            self.assertEqual(result.returncode == 0, ok, result.stderr)
            if not ok:
                self.assertEqual(read_pair() if before else list(output.iterdir()), before)
                return
            self.assertEqual(set(output.iterdir()), set(paths) | {output / name for name in h.audit.CAPPED_NAMES})
            self.assertEqual(h.barbell_report(root, at)[0], "current")
            for path, mode in zip(paths, ("fixed", "invvol")):
                doc = h.barbell_document(path.read_bytes(), mode)
                self.assertTrue(doc["drawdown_episodes"])
                self.assertTrue(doc["drawdown_episodes"][0]["recovered"])
                self.assertEqual(doc["bars_processed"], bars)
                self.assertEqual(doc["etf_bars_processed"], sessions)
                self.assertEqual(doc["crypto_first_date"], "2025-04-03T00:00:00Z")
                self.assertEqual(doc["etf_first_date"], "2025-01-02T00:00:00Z")
                self.assertEqual(doc["crypto_tape_sha256"], hashlib.sha256(tape.read_bytes()).hexdigest())

        write(tape, encoded(frames(91)))
        run(NOW, False)  # No ETF pointer, no publication.
        initial = publish_etf(date(2025, 7, 2))
        write(root / "etf-snapshots" / ("f"*64+".json"), b"not the selected snapshot")
        run(NOW, True, 91, 124)
        # Read the real producer pair from its scheduled directory. The
        # digest must neither rewrite receipts nor expose lossless journals.
        before = read_pair()
        result = subprocess.run([binary, "-op", "daily-digest", "-shadow-root", root],
                                cwd=root, env={}, capture_output=True, check=True)
        self.assertEqual(read_pair(), before)
        digest = json.loads(result.stdout)
        self.assertIs(digest["tier3_locked"], True)
        self.assertEqual(digest["route"], "ROUTE_SHADOW_ONLY")
        self.assertEqual([b["mode"] for b in digest["barbell_forward"]], ["fixed", "invvol"])
        for path, book in zip(paths, digest["barbell_forward"]):
            doc = json.loads(path.read_bytes())
            for key in ("as_of", "state", "status", "equity", "max_dd_pct"):
                self.assertEqual(book[key], doc[key])
            self.assertEqual(book["breaker_state"], "ARMED")
            self.assertNotIn("drawdown_episodes", book)
            broken = json.loads(path.read_bytes())
            broken["drawdown_episodes"][0]["trough_equity"] = "0"
            write(path, encoded(broken))
            self.assertEqual(h.barbell_report(root, NOW)[0], "invalid")
            write(path, encoded(doc))
        for path in paths:
            self.assertEqual(json.loads(path.read_bytes())["etf_tape_sha256"], initial.stem)
        previous = read_pair()
        lifecycle(NOW, True)
        run(NOW, True, 91, 124)
        self.assertEqual(read_pair(), previous)
        tomorrow = NOW + timedelta(days=1)
        write(tape, encoded(frames(92)))
        run(tomorrow, False)  # Missing required July 3 session.
        write(tape, encoded(frames(91)))
        updated = publish_etf(date(2025, 7, 3))
        run(NOW.replace(hour=22, minute=6), False)  # ETF alone cannot advance the account.
        run(tomorrow, False)  # Stale crypto is still ineligible at tomorrow's tick.
        self.assertEqual(read_pair(), previous)
        write(tape, encoded(frames(92)))
        # Interrupt the 00:15 job after the 00:24 fixed publication. At
        # 00:25 neither yesterday's inverse nor an absent one can advance it.
        (root / "clock").write_text(tomorrow.replace(minute=24).isoformat())
        subprocess.run([binary, "-op", "simulate-barbell-forward", "-etf-tape", updated,
                        "-crypto-tape", tape, "-out", output], cwd=root, env={}, capture_output=True, check=True)
        self.assertEqual(json.loads(paths[0].read_bytes())["as_of"], "2025-07-04T00:00:00Z")
        self.assertEqual(read_pair()[1], previous[1])
        lifecycle(tomorrow, False)
        paths[1].unlink()
        lifecycle(tomorrow, False)
        write(paths[1], previous[1][1])
        run(tomorrow.replace(minute=25), True, 92, 125)
        self.assertTrue(all(json.loads(p.read_bytes())["etf_tape_sha256"] == updated.stem for p in paths))
        # A matching pair with the wrong tape pin must also fail. A bad
        # snapshot exercises the compiled refusal after the Python preflight.
        write(tape, encoded(frames(92)) + b" ")
        lifecycle(tomorrow, False)
        write(tape, encoded(frames(92)))
        saved = updated.read_bytes()
        write(updated, saved + b" ")
        lifecycle(tomorrow, False)
        write(updated, saved)
        lifecycle(tomorrow, True)
        lifecycle(tomorrow, True)
        write(tape, encoded(frames(93)))
        run(NOW + timedelta(days=2), True, 93, 125)  # July 4 closure carries the prior close.
        write(tape, encoded(frames(94)[1:]))
        run(NOW + timedelta(days=3), False)  # Later cutoff, lost first day.
        write(tape, encoded(frames(94)))
        prior = json.loads(paths[0].read_bytes())
        del prior["etf_first_date"]
        write(paths[0], encoded(prior))
        run(NOW + timedelta(days=3), False)
        self.assertEqual(h.barbell_report(root, NOW + timedelta(days=3))[0], "invalid")


if __name__ == "__main__":
    suite = unittest.defaultTestLoader.loadTestsFromTestCase(ForwardPair)
    class CommandTest(CompiledReplay, unittest.TestCase):
        binary = Path(sys.argv[1]).resolve()
        clocked = Path(sys.argv[2]).resolve()

    suite.addTest(CommandTest())
    sys.exit(not unittest.TextTestRunner().run(suite).wasSuccessful())
