"""Offline graph mutations, standard-library declaration scans and seal checks."""
from contextlib import redirect_stderr
from copy import deepcopy
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import binary_slimming_audit as audit


BRIDGE = "gelt/internal/barbellpaper"
ISLAND = "gelt/pkg/server/auth"


def node(*imports, main=False):
    return dict(main=main, files=["core.go"], imports=list(imports))


def synthetic(tags):
    tagged = tags == "legacy_batches"
    graph = {name: node(BRIDGE, main=True) for name in audit.CONTROLS}
    graph[BRIDGE] = node(audit.BARBELL)
    graph[audit.BARBELL] = node()
    graph[ISLAND] = node()
    if tagged:
        for name, files in audit.QUARANTINE.items():
            graph[name]["files"].extend(sorted(files))
    else:
        graph[audit.QUALIFY]["files"].append(audit.DISABLED)
    if tags == audit.ARCH_TAGS:
        for root in audit.ARCH_ROOTS - graph.keys():
            graph[root] = node(main=True)
    return graph


class Audit(unittest.TestCase):
    def setUp(self):
        self.graphs = {tags: synthetic(tags) for tags in ("", "legacy_batches", audit.ARCH_TAGS)}
        self.listing = self.enterContext(patch.object(audit, "list_graph", side_effect=self.graphs.__getitem__))
        self.symbols = {}
        self.enterContext(patch.object(audit, "declarations", side_effect=lambda paths: {
            f: self.symbols.get(Path(f).relative_to(audit.ROOT).as_posix(), []) for f in paths
        }))

    def test_leak_refuses_publication_across_the_default_graph(self):
        self.symbols["cmd/gelt-qualify/batch45_cmd.go"] = ["newTaggedHelper"]
        for pkg, name in ((audit.BARBELL, "pathPolicy.signedTiers"), (audit.QUALIFY, "batch45"),
                          (BRIDGE, "newTaggedHelper"), (ISLAND, "dispatchLegacy")):
            with self.subTest(pkg=pkg, name=name), tempfile.TemporaryDirectory() as tmp, \
                    redirect_stderr(io.StringIO()) as err:
                path = pkg.removeprefix("gelt/") + "/core.go"
                self.symbols[path] = [name]
                self.assertEqual(audit.main(["--out-dir", tmp]), 1)
                self.assertEqual(err.getvalue(), "SYMBOL_LEAK_REFUSED\n")
                self.assertEqual(list(Path(tmp).iterdir()), [])
                del self.symbols[path]

    def test_dispatcher_exception_requires_original_refusal_stub(self):
        with patch.object(Path, "read_bytes", return_value=b"package main\nconst legacyBatchTags = \"legacy_batches\""), \
                self.assertRaisesRegex(audit.SymbolLeak, "SYMBOL_LEAK_REFUSED"):
            audit.seal()

    def test_transitive_counts_and_canonical_seal(self):
        raw = audit.seal()
        self.assertEqual([call.args[0] for call in self.listing.call_args_list],
                         ["", "legacy_batches", "gelt_btc_paper,gelt_openai_costs"])
        envelope = json.loads(raw)
        receipt = envelope["receipt"]
        canonical = json.dumps(receipt, sort_keys=True, separators=(",", ":")).encode()
        self.assertEqual(hashlib.sha256(canonical).hexdigest(), envelope["sha256"])
        self.assertIs(receipt["tier3_locked"], True)
        self.assertEqual(receipt["architecture"]["islands"], [ISLAND])
        self.assertEqual(receipt["wiring_debt_rows"], 0)
        self.assertEqual(receipt["layer_inversions"], 0)
        for root in audit.CONTROLS:
            before = receipt["default"]["commands"][root]
            after = receipt["legacy_batches"]["commands"][root]
            self.assertEqual(before["packages"], 3)
            self.assertEqual(before["quarantined_files"], 0)
            self.assertEqual(after["quarantined_files"], 32 if root == audit.QUALIFY else 14)
            self.assertEqual(after["go_files"] - before["go_files"], 31 if root == audit.QUALIFY else 14)
        for tags in self.graphs:
            self.graphs[tags] = dict(reversed(self.graphs[tags].items()))
        self.assertEqual(audit.seal(), raw)

    def test_missing_tag_cannot_shrink_the_quarantine(self):
        for pkg, selected in audit.QUARANTINE.items():
            for name in sorted(selected):
                with self.subTest(package=pkg, file=name):
                    self.graphs[""][pkg]["files"].append(name)
                    with self.assertRaises(ValueError):
                        audit.seal()
                    self.graphs[""][pkg]["files"].remove(name)
                    self.graphs["legacy_batches"][pkg]["files"].remove(name)
                    with self.assertRaises(ValueError):
                        audit.seal()
                    self.graphs["legacy_batches"][pkg]["files"].append(name)

    def test_unexpected_delta_and_wrong_dispatcher(self):
        self.graphs["legacy_batches"][audit.BARBELL]["files"].append("new_screen.go")
        with self.assertRaises(ValueError):
            audit.seal()
        self.graphs["legacy_batches"] = synthetic("legacy_batches")
        self.graphs[""][audit.QUALIFY]["files"].remove(audit.DISABLED)
        with self.assertRaises(ValueError):
            audit.seal()

    def test_missing_root_unknown_dependency_inversion_and_wrong_main(self):
        for tags, graph in self.graphs.items():
            for root in audit.PRODUCTION:
                with self.subTest(tags=tags, root=root):
                    saved = graph.pop(root)
                    with self.assertRaises(ValueError):
                        audit.seal()
                    graph[root] = saved
            for name, bad in (
                (BRIDGE, node("gelt/internal/absent")),
                (audit.BARBELL, node(ISLAND)),
                (audit.PRODUCTION[0], node(BRIDGE)),
                (ISLAND, node(main=True)),
            ):
                with self.subTest(tags=tags, package=name):
                    saved = graph[name]
                    graph[name] = bad
                    with self.assertRaises(ValueError):
                        audit.seal()
                    graph[name] = saved
            graph["gelt/pkg/unknown"] = node()
            with self.assertRaises(ValueError):
                audit.seal()
            del graph["gelt/pkg/unknown"]

    def test_nonzero_debt_and_unparseable_policy(self):
        with patch.object(Path, "read_text", return_value="# comment\ngelt/pkg/foo FLEET-1 2099-01-01"):
            with self.assertRaisesRegex(ValueError, "wiring debt"):
                audit.seal()
        self.listing.assert_not_called()
        for text in ("", 'var packageLayers = map[string]int{"gelt/pkg/foo": 1, other,}'):
            with patch.object(Path, "read_text", return_value=text), self.assertRaises(ValueError):
                audit.layer_policy()

    def test_schema_rejects_bad_receipts(self):
        original = audit.audit()
        for keys, value in (
            (["extra"], "bad"), (["tier3_locked"], 1), (["schema"], "unknown"),
            (["layer_inversions"], False), (["wiring_debt_rows"], 1),
            (["quarantine", audit.BARBELL], []), (["architecture", "roots"], 8),
            (["architecture", "islands"], [ISLAND, ISLAND]),
            (["default", "graph_sha256"], "f" * 63), (["legacy_batches", "commands"], {}),
            (["default", "commands", audit.PRODUCTION[0], "quarantined_files"], 1),
            (["legacy_batches", "commands", audit.QUALIFY, "quarantined_files"], 0),
        ):
            with self.subTest(keys=keys):
                bad = deepcopy(original)
                obj = bad
                for key in keys[:-1]:
                    obj = obj[key]
                obj[keys[-1]] = value
                with self.assertRaises(ValueError):
                    audit.validate(bad)

    def test_new_receipt_only_and_no_publication_on_failure(self):
        with tempfile.TemporaryDirectory() as tmp, redirect_stderr(io.StringIO()):
            path = Path(tmp) / "core-binary-slimming.seal.json"
            args = ["--out-dir", tmp]
            self.listing.side_effect = subprocess.CalledProcessError(1, "go")
            self.assertEqual(audit.main(args), 1)
            self.assertFalse(path.exists())
            self.listing.side_effect = self.graphs.__getitem__
            self.assertEqual(audit.main(args), 0)
            self.assertEqual(path.read_bytes(), audit.seal())
            path.write_bytes(b"preserve")
            self.assertEqual(audit.main(args), 1)
            self.assertEqual(path.read_bytes(), b"preserve")
            path.unlink()
            path.symlink_to(Path(tmp) / "missing")
            self.assertEqual(audit.main(args), 1)
            self.assertFalse(path.exists())


class Listing(unittest.TestCase):
    def test_inventory_covers_all_tagged_declarations(self):
        paths = {str(audit.ROOT / pkg.removeprefix("gelt/") / name)
                 for pkg, files in audit.QUARANTINE.items() for name in files}
        parsed = audit.declarations(paths)
        self.assertEqual(set().union(*parsed.values()), audit.REJECTED)

    def test_scanner_failures_and_offline_environment(self):
        with patch.dict(os.environ, GOFLAGS="-overlay=/bad", GOPRIVATE="*", GOWORK="/bad"), \
                patch.object(subprocess, "run") as run:
            for bad in (b"{}", b"null", b'{"file.go":null}', b'{"file.go":[1]}', b"{"):
                run.return_value.stdout = bad
                with self.assertRaises(ValueError):
                    audit.declarations({"file.go"})
            opts = run.call_args.kwargs
            self.assertEqual(opts["env"], dict(audit.go_env(), GO111MODULE="off"))
            self.assertTrue(opts["check"])
            self.assertEqual(json.loads(opts["input"]), ["file.go"])
            run.side_effect = subprocess.CalledProcessError(1, "go")
            with self.assertRaises(subprocess.CalledProcessError):
                audit.declarations({"file.go"})

    def test_offline_profiles_and_ambient_flags(self):
        package = dict(ImportPath=audit.BARBELL, Name="barbell500", Imports=["fmt", ISLAND],
                       GoFiles=["z.go"], CgoFiles=["a.go"])
        raw = json.dumps(package).encode()
        with patch.dict(os.environ, GOFLAGS="-tags=legacy_batches", GOPRIVATE="*", GOWORK="/bad"), \
                patch.object(subprocess, "run") as run:
            run.return_value.stdout = raw
            for tag in ("", "legacy_batches", audit.ARCH_TAGS):
                graph = audit.list_graph(tag)
                command = run.call_args.args[0]
                opts = run.call_args.kwargs
                self.assertEqual(command[:4], ["go", "list", "-deps", "-mod=readonly"])
                self.assertEqual([arg for arg in command if arg.startswith("-tags")],
                                 ["-tags=" + tag] if tag else [])
                self.assertEqual(command[-3:], ["./cmd/...", "./internal/...", "./pkg/..."])
                self.assertTrue(opts["check"])
                env = opts["env"]
                for key in ("GOPROXY", "GOENV", "GOWORK", "GOSUMDB"):
                    self.assertEqual(env[key], "off")
                self.assertEqual(env["GOTOOLCHAIN"], "local")
                self.assertEqual(env["GONOPROXY"], "none")
                self.assertEqual(env["GOVCS"], "*:off")
                self.assertNotIn("GOPRIVATE", env)
                self.assertEqual(env["GOFLAGS"], "-buildvcs=false")
                self.assertEqual(graph[audit.BARBELL]["files"], ["a.go", "z.go"])
                self.assertEqual(graph[audit.BARBELL]["imports"], [ISLAND])
        for bad in (raw + raw, raw + b"{"):
            with self.assertRaises(ValueError):
                audit.decode_graph(bad.decode())


if __name__ == "__main__":
    unittest.main()
