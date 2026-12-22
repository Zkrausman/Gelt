"""Exercise delivery functions using an invented, data-only inventory."""
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

if __package__:
    from . import delivery
else:  # Standalone discovery in the paper2agent project.
    import delivery


class SyntheticDelivery(unittest.TestCase):
    member = "artifacts/fixture.json"
    content = b'{"sample":1}\n'
    commit = "b" * 40

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.source = self.root / "input"
        self.artifact = self.source / self.member
        self.artifact.parent.mkdir(parents=True)
        self.artifact.write_bytes(self.content)
        self.pin = hashlib.sha256(self.content).hexdigest()
        inventory = patch.multiple(delivery, FILES=(self.member,), PINS={self.member: self.pin})
        inventory.start()
        self.addCleanup(inventory.stop)

    def test_missing_artifact(self):
        self.artifact.unlink()
        destination = self.root / "missing"
        with self.assertRaisesRegex(ValueError, "source file unavailable"):
            delivery.build(destination, self.commit, root=self.source)
        self.assertFalse(destination.exists())

    def test_corrupt_artifact(self):
        self.artifact.write_bytes(b'{"sample":2}\n')
        destination = self.root / "changed"
        with self.assertRaisesRegex(ValueError, "immutable reference pin mismatch"):
            delivery.build(destination, self.commit, root=self.source)
        self.assertFalse(destination.exists())

    def test_invalid_source_claim(self):
        for claim in ("", "short", "z" * 40):
            with self.subTest(claim=claim):
                destination = self.root / "invalid"
                with self.assertRaisesRegex(ValueError, "source commit required"):
                    delivery.build(destination, claim, root=self.source)
                self.assertFalse(destination.exists())

    def test_duplicate_manifest_field(self):
        with self.assertRaisesRegex(ValueError, "duplicate manifest key"):
            json.loads('{"format":"one","format":"two"}', object_pairs_hook=delivery.unique_object)

    def test_incomplete_manifest_schema(self):
        # Supply ordinary malformed metadata through the builder's serializer.
        canonical = delivery.canonical

        def incomplete(value):
            if value.get("format") == "gelt.paper-package.v1":
                value = dict(value)
                del value["support"]
            return canonical(value)

        package = self.root / "package"
        with patch.object(delivery, "canonical", incomplete):
            receipt = delivery.build(package, self.commit, root=self.source)
        destination = self.root / "output"
        with self.assertRaisesRegex(ValueError, "manifest fields invalid"):
            delivery.extract(package / "paper-package.zip", receipt["archive_sha256"], destination)
        self.assertFalse(destination.exists())

    def test_repeatable_delivery(self):
        first, second = self.root / "first", self.root / "second"
        receipt = delivery.build(first, self.commit, root=self.source)
        self.assertEqual(receipt, delivery.build(second, self.commit, root=self.source))
        for name in ("paper-package.zip", "package-receipt.json"):
            self.assertEqual((first / name).read_bytes(), (second / name).read_bytes())
        archive = first / "paper-package.zip"
        digest = hashlib.sha256(archive.read_bytes()).hexdigest()
        self.assertEqual(receipt["archive_sha256"], digest)
        destination = self.root / "output"
        result = delivery.extract(archive, digest, destination)
        self.assertEqual(result["verified_files"], 1)
        self.assertEqual((destination / self.member).read_bytes(), self.content)
        manifest = json.loads((destination / "manifest.json").read_bytes())
        self.assertEqual(manifest, receipt["manifest"])
        self.assertEqual(manifest["files"][self.member]["sha256"], self.pin)
