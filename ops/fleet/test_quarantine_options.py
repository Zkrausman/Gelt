"""Exercise the operator entry point exclusively on private synthetic roots."""

import fcntl
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import quarantine_options as q


AT = "2025-02-06T15:00:01.123456789Z"
LATER = "2025-02-06T19:45:01Z"


def private(path, raw):
    path.write_bytes(raw)
    path.chmod(0o600)
    return path


def signature(path):
    info = path.stat()
    return (path.read_bytes(), info.st_ino, info.st_mtime_ns, info.st_ctime_ns, info.st_mode)


class Quarantine(unittest.TestCase):
    def setUp(self):
        home = tempfile.TemporaryDirectory()
        self.addCleanup(home.cleanup)
        self.root = Path(home.name).resolve()
        self.source = self.root / "options-snapshots"
        self.audit = self.root / "options-audit"
        self.dest = self.root / "quarantine"
        for path in (self.source, self.audit):
            path.mkdir(mode=0o700)
        self.kept = self.capture(1)
        self.old = self.capture(2)
        self.row = f"{self.kept.name}={AT}"
        self.clock = private(self.audit / q.CLOCK, (self.row + "\n").encode())
        self.inputs = ["--dir", self.source, "--observed-at-file", self.clock]
        self.apply = ["--apply", "--dest", self.dest]

    def capture(self, n):
        quotes = [dict(symbol=s, bid=str(n), ask=str(n + 1), timestamp="2025-02-06T15:00:00Z")
                  for s in ("SPY250221C00100000", "SPY250221C00105000")]
        return self.add(json.dumps(dict(utc_date="2025-02-06", feed="indicative", quotes=quotes),
                                   separators=(",", ":")).encode())

    def add(self, raw):
        return private(self.source / (hashlib.sha256(raw).hexdigest() + ".json"), raw)

    def cli(self, *args, code=0, inputs=None):
        result = subprocess.run([sys.executable, "-IS", Path(q.__file__).resolve(),
                                 *(self.inputs if inputs is None else inputs), *args],
                                cwd=self.root, env={"HOME": str(self.root)}, timeout=10,
                                capture_output=True)
        self.assertEqual(result.returncode, code, result.stderr)
        if code == 2:
            self.assertTrue(result.stderr)
            self.assertFalse(result.stdout)
            self.assertNotIn(b"private-canary", result.stderr)
            return
        self.assertFalse(result.stderr)
        return json.loads(result.stdout)

    def test_default_and_explicit_dry_run(self):
        before = {p: signature(p) for p in (self.kept, self.old, self.clock)}
        report = dict(matched=[self.kept.name], missing_sidecar=[self.old.name], invalid_json=[])
        self.assertEqual(self.cli(), report)
        self.assertEqual(self.cli("--dry-run"), report)
        self.assertEqual(before, {p: signature(p) for p in before})
        self.assertEqual(set(self.root.iterdir()), {self.source, self.audit})
        self.assertEqual(set(self.source.iterdir()), {self.kept, self.old})
        self.assertEqual(list(self.audit.iterdir()), [self.clock])

    def test_apply_and_receipt(self):
        extra = self.capture(3)
        matched = self.capture(4)
        self.clock.write_text(self.row + "\n" + matched.name + "=" + LATER)
        before = {p: signature(p) for p in (self.kept, matched, self.clock)}
        moved = {p.name: signature(p) for p in (self.old, extra)}
        kept = sorted([self.kept.name, matched.name])
        result = self.cli(*self.apply)
        self.assertEqual(result, dict(moved=sorted(moved), kept=kept,
                                      reason="missing_observed_at_sidecar",
                                      sha256={n: n[:-5] for n in [*moved, *kept]}))
        self.assertEqual(sorted(os.listdir(self.source)), kept)
        self.assertEqual(before, {p: signature(p) for p in before})
        self.assertEqual(set(os.listdir(self.dest)), {*moved, q.RECEIPT})
        self.assertEqual(stat.S_IMODE(self.dest.stat().st_mode), 0o700)
        for name, original in moved.items():
            target = self.dest / name
            self.assertEqual(signature(target)[:3], original[:3])
            self.assertEqual(stat.S_IMODE(target.stat().st_mode), 0o600)
        receipt = self.dest / q.RECEIPT
        self.assertEqual(stat.S_IMODE(receipt.stat().st_mode), 0o600)
        self.assertEqual(json.loads(receipt.read_bytes()), result)
        self.assertEqual(self.cli(), dict(matched=kept, missing_sidecar=[], invalid_json=[]))
        saved = signature(receipt)
        self.cli(*self.apply, code=2)
        self.assertEqual(signature(receipt), saved)

    def test_clock_precision(self):
        # Distinct observations one nanosecond apart must stay distinct.
        self.clock.write_text(self.row + "\n" + self.old.name + "=" + AT.replace("789Z", "788Z"))
        self.assertEqual(self.cli()["matched"], sorted([self.kept.name, self.old.name]))
        self.clock.write_text(self.row + "\n" + self.old.name + "=" + AT)
        self.cli(*self.apply, code=2)
        self.assertFalse(self.dest.exists())

    def test_malformed_observation_fails_before_apply(self):
        bad_stamps = [
            "", "0001-01-01T00:00:00Z", "2025-02-29T00:00:00Z",
            "2025-02-06T24:00:00Z", "2025-02-06T15:00:60Z",
            "2025-02-06T15:00:00.1234567891Z", "2025-02-06T15:00:00.10Z",
            "2025-02-06T15:00:00+00:00", "2025-02-06T15:00:00",
            AT.lower(), " " + AT, AT + "\r", AT + "=extra",
        ]
        rows = ["", "private-canary", self.row + "\n\n", self.row + "\n" + self.row,
                self.row + "\n" + self.kept.name + "=" + LATER, self.row.replace(".json", ".JSON"),
                self.row.replace(self.kept.name, self.kept.name.upper()), "../" + self.row,
                "f"*64 + ".json=" + AT, "\n" + self.row, "a"*32769]
        rows.extend(self.kept.name + "=" + stamp for stamp in bad_stamps)
        for raw in rows:
            with self.subTest(row=raw[:110]):
                self.clock.write_text(raw)
                before = signature(self.clock)
                self.cli(*self.apply, code=2)
                self.assertEqual(signature(self.clock), before)
                self.assertFalse(self.dest.exists())
                self.assertTrue(self.old.exists())
        self.clock.unlink()
        self.cli(code=2)
        self.cli(*self.apply, code=2)
        self.assertFalse(self.clock.exists())
        self.assertTrue(self.old.exists())

    def test_invalid_inventory_is_reported_but_never_moved(self):
        invalid = [self.add(raw) for raw in (
            b"", b"{", b"null", b"[]", b'{"value":NaN}', b'{"x":Infinity}',
            b'{"a":{"x":1,"x":2}}', b'{"x":"\xff"}', b'{"utc_date":"2025-02-30"}')]
        invalid.append(private(self.source / "bad.json", b"{}"))
        invalid.append(private(self.source / ("a"*64 + ".json"), b"{}"))
        self.assertEqual(self.cli(code=1), dict(matched=[self.kept.name],
                         missing_sidecar=[self.old.name], invalid_json=sorted(p.name for p in invalid)))
        self.cli(*self.apply, code=2)
        self.assertFalse(self.dest.exists())
        self.assertTrue(self.old.exists())
        self.assertTrue(all(p.exists() for p in invalid))

    def test_missing_utc_date_blocks_both_clocked_and_unclocked(self):
        empty = self.add(b"{}")
        for observed in (False, True):
            with self.subTest(observed=observed):
                if observed:
                    self.clock.write_text(self.row + "\n" + empty.name + "=" + LATER)
                before = {p: signature(p) for p in (empty, self.old, self.kept, self.clock)}
                self.assertEqual(self.cli(code=1), dict(matched=[self.kept.name],
                                 missing_sidecar=[self.old.name], invalid_json=[empty.name]))
                self.cli(*self.apply, code=2)
                self.assertEqual(before, {p: signature(p) for p in before})
                self.assertFalse(self.dest.exists())

    def test_malformed_collector_records(self):
        record = json.loads(self.kept.read_bytes())
        first, second = record["quotes"]
        invalid = [dict(utc_date=record["utc_date"]), dict(record, feed="other"),
                   dict(record, quotes=None), dict(record, quotes=[first]),
                   dict(record, quotes=[first, first]), dict(record, quotes=[second, first])]
        for change in (dict(bid=None), dict(ask="NaN"), dict(symbol="SPY250230C00100000"),
                       dict(timestamp="2025-02-07T00:00:00Z")):
            invalid.append(dict(record, quotes=[first, dict(second, **change)]))
        files = [self.add(json.dumps(item, separators=(",", ":")).encode()) for item in invalid]
        self.assertEqual(self.cli(code=1)["invalid_json"], sorted(p.name for p in files))
        self.cli(*self.apply, code=2)
        self.assertFalse(self.dest.exists())
        self.assertTrue(self.old.exists())

    def test_quote_after_observation_by_one_nanosecond(self):
        raw = self.kept.read_bytes()
        for nanos, status in (("123456789", 0), ("12345679", 1)):
            path = self.add(raw.replace(b"15:00:00Z", ("15:00:01." + nanos + "Z").encode()))
            self.clock.write_text(path.name + "=" + AT)
            report = self.cli(code=status)
            self.assertEqual(report["invalid_json" if status else "matched"], [path.name])
            path.unlink()

    def test_wrong_day_and_changed_matched_bytes(self):
        self.clock.write_text(self.row.replace("02-06", "02-07"))
        self.assertEqual(self.cli(code=1)["invalid_json"], [self.kept.name])
        self.cli(*self.apply, code=2)
        self.clock.write_text(self.row)
        self.kept.write_bytes(b"{}")
        self.cli(*self.apply, code=2)
        self.assertTrue(self.old.exists())
        self.assertFalse(self.dest.exists())

    def test_collision_preflight(self):
        extra = self.capture(3)
        self.dest.mkdir(mode=0o700)
        last = max(self.old.name, extra.name)
        for name in (last, q.RECEIPT):
            for link in (False, True):
                with self.subTest(name=name, link=link):
                    target = self.dest / name
                    if link:
                        target.symlink_to(self.root / "absent")
                    else:
                        private(target, b"existing")
                    self.cli(*self.apply, code=2)
                    self.assertTrue(self.old.exists() and extra.exists())
                    self.assertEqual(list(self.dest.iterdir()), [target])
                    if link:
                        self.assertTrue(target.is_symlink())
                    else:
                        self.assertEqual(target.read_bytes(), b"existing")
                    target.unlink()

    def test_non_private_modes(self):
        self.dest.mkdir(mode=0o700)
        for path in (self.kept, self.old, self.clock, self.audit, self.source, self.dest):
            with self.subTest(path=path.name):
                original = stat.S_IMODE(path.stat().st_mode)
                path.chmod(original | 0o040)
                self.cli(*self.apply, code=2)
                self.assertTrue(self.old.exists())
                self.assertFalse(list(self.dest.iterdir()))
                path.chmod(original)

    def test_unsafe_leaves(self):
        for path in (self.kept, self.old, self.clock):
            with self.subTest(path=path.name):
                other = self.root / "private-canary"
                path.rename(other)
                for kind in ("hardlink", "symlink", "fifo"):
                    if kind == "hardlink":
                        os.link(other, path)
                    elif kind == "symlink":
                        path.symlink_to(other)
                    else:
                        os.mkfifo(path, 0o600)
                    self.cli(*self.apply, code=2)
                    self.assertFalse(self.dest.exists())
                    path.unlink()
                other.rename(path)
        private(self.source / "other.txt", b"private-canary")
        self.cli(*self.apply, code=2)
        self.assertTrue(self.old.exists())

    def test_path_confinement(self):
        alias = self.root / "link"
        alias.symlink_to(self.root, target_is_directory=True)
        for source, clock in ((alias / self.source.name, self.clock),
                              (self.source, alias / self.audit.name / q.CLOCK),
                              (self.source.name, self.clock),
                              (self.source, self.audit / "wrong.txt")):
            self.cli(*self.apply, code=2, inputs=["--dir", source, "--observed-at-file", clock])
        for dest in (self.audit, self.source, self.source / "nested", self.audit / "nested",
                     alias, alias / "child", str(self.root) + "/./child",
                     str(self.root) + "/../child", "relative", self.root):
            self.cli("--apply", "--dest", dest, code=2)
        self.assertFalse((self.root / "child").exists())
        self.assertFalse(self.dest.exists())
        self.assertTrue(self.old.exists())

    def test_locked_collector_and_audit(self):
        for directory in (self.source, self.audit):
            fd = os.open(directory, q.DIR_FLAGS)
            try:
                fcntl.flock(fd, fcntl.LOCK_EX)
                self.cli(*self.apply, code=2)
                self.assertFalse(self.dest.exists())
                self.assertTrue(self.old.exists())
            finally:
                os.close(fd)

    def test_no_partial_moves_on_late_collision(self):
        extra = self.capture(3)
        original = q.rename_exclusive
        for collision in (max(self.old.name, extra.name), q.RECEIPT):
            def race(src, name, dst, target):
                if target == collision:
                    private(self.dest / target, b"late writer")
                original(src, name, dst, target)

            with patch.object(q, "rename_exclusive", side_effect=race), self.assertRaises(FileExistsError):
                q.quarantine(str(self.source), str(self.clock), str(self.dest))
            self.assertEqual(set(self.source.iterdir()), {self.kept, self.old, extra})
            self.assertEqual(os.listdir(self.dest), [collision])
            self.assertEqual((self.dest / collision).read_bytes(), b"late writer")
            (self.dest / collision).unlink()

    def test_sidecar_replacement_during_move(self):
        original = q.rename_exclusive

        def replace(src, name, dst, target):
            original(src, name, dst, target)
            if name == self.old.name and (self.dest / name).exists():
                private(self.audit / "new", (self.row + "\n").encode()).replace(self.clock)

        with patch.object(q, "rename_exclusive", side_effect=replace), self.assertRaises(q.Refusal):
            q.quarantine(str(self.source), str(self.clock), str(self.dest))
        self.assertEqual(list(self.dest.iterdir()), [])
        self.assertTrue(self.old.exists())

    def test_private_inventory_limits(self):
        for n in range(3, 257):
            self.capture(n)
        self.assertEqual(len(self.cli()["missing_sidecar"]), 255)
        overflow = self.capture(257)
        self.cli(*self.apply, code=2)
        self.assertTrue(self.old.exists())
        self.assertFalse(self.dest.exists())
        overflow.unlink()
        with self.old.open("ab") as stream:
            stream.truncate((8 << 20) + 1)
        self.cli(*self.apply, code=2)
        self.assertFalse(self.dest.exists())

    def test_excluded_prefixes_rejected_before_open(self):
        for part in ("gelt-datalake", "sealed-holdout-fixture", ".git"):
            with patch.object(os, "open", side_effect=AssertionError("opened excluded path")):
                with self.assertRaises(q.Refusal):
                    q.quarantine(str(self.source), str(self.clock), str(self.root / part / "dest"))

    def test_unsafe_parent_and_replaced_directory(self):
        parent = self.root / "public"
        parent.mkdir(mode=0o700)
        parent.chmod(0o777)
        self.cli("--apply", "--dest", parent / "dest", code=2)
        self.assertFalse((parent / "dest").exists())
        self.assertTrue(self.old.exists())
        original = q.write_receipt
        other = self.root / "other"

        def swap(fd, name, data):
            original(fd, name, data)
            self.dest.rename(other)
            self.dest.symlink_to(self.source, target_is_directory=True)

        with patch.object(q, "write_receipt", side_effect=swap), self.assertRaises(OSError):
            q.quarantine(str(self.source), str(self.clock), str(self.dest))
        self.assertTrue(self.old.exists())
        self.assertFalse(list(other.iterdir()))
        self.assertEqual(set(self.source.iterdir()), {self.kept, self.old})

    def test_no_implicit_apply(self):
        for flags in (["--apply"], ["--dest", self.dest], ["--dry-run", *self.apply],
                      ["--app", "--dest", self.dest], ["--unknown"],
                      [*self.apply, "--dest=" + str(self.dest)], [*self.apply, "--apply"]):
            self.cli(*flags, code=2)
        self.assertFalse(self.dest.exists())
        self.assertTrue(self.old.exists())


if __name__ == "__main__":
    unittest.main()
