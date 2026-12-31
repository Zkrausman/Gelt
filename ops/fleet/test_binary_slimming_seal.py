"""FLEET-927 exercises the v1 envelope with synthetic graphs and local files only."""
from contextlib import redirect_stderr, redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import stat
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from ops.fleet import binary_slimming_seal as seal
from ops.fleet.test_binary_slimming_audit import BRIDGE, ISLAND, synthetic


audit = seal.audit


class SlimmingSeal(unittest.TestCase):
    def setUp(self):
        self.folder = Path(self.enterContext(TemporaryDirectory()))
        self.path = self.folder / "core-binary-slimming.seal.json"
        self.write = ["--out-dir", str(self.folder)]
        self.check = ["--verify-dir", str(self.folder)]
        self.enterContext(redirect_stderr(io.StringIO()))
        self.enterContext(patch.object(audit, "ROOT", self.folder))
        self.debt = self.folder / "testdata/wiring_debt.txt"
        self.debt.parent.mkdir()
        self.debt.write_text("# maximum three\n\n")
        layers = self.folder / "test/archcheck/graph_test.go"
        layers.parent.mkdir(parents=True)
        layers.write_text('var packageLayers = map[string]int{\n'
                          f'"{audit.BARBELL}": 1, "{BRIDGE}": 2, "{ISLAND}": 3,\n'
                          '}\n')
        self.graphs = {tags: synthetic(tags) for tags in ("", "legacy_batches", audit.ARCH_TAGS)}
        self.listing = self.enterContext(patch.object(audit, "list_graph", side_effect=self.graphs.__getitem__))

    def test_v1_round_trip_and_exclusive_publish(self):
        expected = audit.seal()
        with redirect_stdout(io.TextIOWrapper(io.BytesIO())) as output:
            self.assertEqual(seal.main([]), 0)
            self.assertEqual(output.buffer.getvalue(), expected)
            self.assertEqual(seal.main(self.write), 0)
            self.assertEqual(seal.main(self.check), 0)
            self.assertEqual(output.buffer.getvalue(), expected)
        self.assertEqual(stat.S_IMODE(self.path.stat().st_mode), 0o600)
        self.assertEqual(self.path.read_bytes(), expected)
        envelope = json.loads(expected)
        payload = json.dumps(envelope["receipt"], sort_keys=True, separators=(",", ":")).encode()
        self.assertEqual(envelope["sha256"], hashlib.sha256(payload).hexdigest())
        self.assertEqual(envelope["receipt"]["wiring_debt_rows"], 0)
        self.assertEqual(seal.main(self.write), 1)
        self.assertEqual(self.path.read_bytes(), expected)

    def test_digest_encoding_and_framing(self):
        raw = audit.seal()
        doc = json.loads(raw)
        wrong = ("1" if doc["sha256"][0] == "0" else "0") + doc["sha256"][1:]
        for bad in (raw.replace(doc["sha256"].encode(), wrong.encode()),
                    b'{"sha256":"ignored",' + raw[1:], raw[:-1], raw + b" ", b"", b"\xff"):
            with self.subTest(length=len(bad)):
                self.path.write_bytes(bad)
                self.assertEqual(seal.main(self.check), 1)
                self.assertEqual(self.path.read_bytes(), bad)

    def test_rehashed_forgery_and_previously_valid_graph(self):
        raw = audit.seal()
        receipt = json.loads(raw)["receipt"]
        for key, value in (("wiring_debt_rows", 1), ("layer_inversions", 1), ("tier3_locked", False)):
            with self.subTest(key=key):
                changed = dict(receipt, **{key: value})
                forged = dict(receipt=changed, sha256=audit.digest(changed))
                self.path.write_bytes(audit.canonical(forged) + b"\n")
                self.assertEqual(seal.main(self.check), 1)
        self.path.write_bytes(raw)
        # Same counts, different selected source. Both receipts pass the v1 schema.
        self.graphs[""][BRIDGE]["files"] = ["renamed.go"]
        self.assertNotEqual(audit.seal(), raw)
        self.assertEqual(seal.main(self.check), 1)

    def refuse_both(self):
        self.assertEqual(seal.main(self.check), 1)
        self.path.unlink()
        self.assertEqual(seal.main(self.write), 1)
        self.assertFalse(self.path.exists())

    def test_first_debt_row_and_outer_limit(self):
        raw = audit.seal()
        self.listing.reset_mock()
        for rows in (1, 3, 4):
            with self.subTest(rows=rows):
                self.path.write_bytes(raw)
                self.debt.write_text("".join(f"gelt/pkg/lib{i} # debt\n" for i in range(rows)))
                self.refuse_both()
        self.listing.assert_not_called()

    def test_source_leaks_inversions_and_missing_evidence(self):
        raw = audit.seal()
        for package, inventory in audit.QUARANTINE.items():
            with self.subTest(package=package):
                self.path.write_bytes(raw)
                self.graphs[""][package]["files"].append(min(inventory))
                self.refuse_both()
                self.graphs[""] = synthetic("")
        for tags, graph in self.graphs.items():
            with self.subTest(profile=tags):
                self.path.write_bytes(raw)
                graph[audit.BARBELL]["imports"].append(ISLAND)
                self.refuse_both()
                self.graphs[tags] = synthetic(tags)
        self.path.write_bytes(raw)
        self.listing.side_effect = subprocess.CalledProcessError(1, "go")
        self.refuse_both()

    def test_missing_alias_and_special_file_refused(self):
        self.assertEqual(seal.main(self.check), 1)
        other = self.folder / "original"
        other.write_bytes(audit.seal())
        self.path.symlink_to(other)
        self.assertEqual(seal.main(self.check), 1)
        self.path.unlink()
        self.path.hardlink_to(other)
        self.assertEqual(seal.main(self.check), 1)
        self.path.unlink()
        os.mkfifo(self.path)
        self.assertEqual(seal.main(self.check), 1)
        self.path.unlink()
        other.rename(self.path)
        alias = self.folder / "alias"
        alias.symlink_to(self.folder, target_is_directory=True)
        self.assertEqual(seal.main(["--verify-dir", str(alias)]), 1)


if __name__ == "__main__":
    unittest.main()
