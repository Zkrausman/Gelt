#!/usr/bin/env python3
"""Seal the local Go build graph without compiling or running a product command."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys


ROOT = Path(__file__).resolve().parents[2]
FILENAME = "core-binary-slimming.seal.json"
SCHEMA = "gelt.core-binary-slimming.v1"
BARBELL = "gelt/internal/barbell500"
QUALIFY = "gelt/cmd/gelt-qualify"
PRODUCTION = (
    "gelt/cmd/gelt-shadow-fleet", "gelt/cmd/gelt-barbell-paper",
    "gelt/cmd/gelt-lifecycle", "gelt/cmd/gelt-execsim",
)
CONTROLS = (*PRODUCTION, QUALIFY)
ARCH_TAGS = "gelt_btc_paper,gelt_openai_costs"
ARCH_ROOTS = {*CONTROLS, "gelt/cmd/gelt-attended", "gelt/cmd/gelt-books-fixture",
              "gelt/cmd/gelt-btc-paper", "gelt/cmd/gelt-openai-costs"}
DISABLED = "legacy_dispatch_disabled.go"

# Independent inventories from FLEET-892 and FLEET-877. Computing these by
# subtracting the live builds would silently lose a screen if its tag fell off.
QUARANTINE = {
    BARBELL: {
        "combined_overlay.go", "crypto_compression.go", "crypto_deadband.go",
        "crypto_sizing_screen.go", "dd_scale.go", "efficiency_plateau.go",
        "plateau_120d.go", "plateau_conjunction.go", "plateau_signedvar.go",
        "rank_buffer.go", "shy_carry.go", "veto_crisis_overlay.go",
        "washout_plateau.go", "weekly_cadence.go",
    },
    QUALIFY: {
        "batch45_cmd.go", "batch46_cmd.go", "batch48_cmd.go", "batch49_cmd.go",
        "batch50_cmd.go", "capped_core.go", "combined_overlay.go",
        "crisis_convexity.go", "crypto_compression.go", "crypto_sizing_screen.go",
        "daily_manifest.go", "legacy_dispatch_enabled.go", "plateau.go",
        "shy_carry.go", "veto_crisis_overlay.go", "voltarget.go", "washout.go",
        "weekly_cadence.go",
    },
}


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def list_graph(tags):
    # Do not inherit build tags, overlays, workspace replacements or private
    # module bypasses. Cache misses must fail offline.
    keep = ("PATH", "HOME", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "TMPDIR")
    env = {key: os.environ[key] for key in keep if key in os.environ}
    env.update(GOWORK="off", GOENV="off", GOFLAGS="-buildvcs=false", GOMAXPROCS="2",
               GOPROXY="off", GONOPROXY="none", GOVCS="*:off", GOTOOLCHAIN="local",
               GOSUMDB="off")
    command = ["go", "list", "-deps", "-mod=readonly", "-json=ImportPath,Name,GoFiles,CgoFiles,Imports"]
    if tags:
        command.append("-tags=" + tags)
    command.extend(("./cmd/...", "./internal/...", "./pkg/..."))
    result = subprocess.run(command, cwd=ROOT, env=env, capture_output=True, check=True, timeout=10)
    return decode_graph(result.stdout.decode("utf-8"))


def decode_graph(raw):
    decoder = json.JSONDecoder()
    graph = {}
    pos = 0
    while pos < len(raw):
        if raw[pos].isspace():
            pos += 1
            continue
        package, pos = decoder.raw_decode(raw, pos)
        name = package["ImportPath"]
        if not name.startswith("gelt/"):
            continue
        require(name not in graph, "duplicate package")
        files = package.get("GoFiles", []) + package.get("CgoFiles", [])
        require(len(files) == len(set(files)), "duplicate source")
        graph[name] = dict(main=package["Name"] == "main", files=sorted(files),
                           imports=sorted(dep for dep in package.get("Imports", []) if dep.startswith("gelt/")))
    return graph


def layer_policy():
    # Read the authoritative literal table. Fail closed on syntax changes
    # instead of accepting a partially parsed layer policy.
    source = (ROOT / "test/archcheck/graph_test.go").read_text(encoding="utf-8")
    tables = re.findall(r"^var packageLayers = map\[string\]int\{([^}]*)\}", source, re.M)
    require(len(tables) == 1, "missing layer map")
    rule = re.compile(r'"(gelt/[a-zA-Z0-9_./-]+)"\s*:\s*([0-9]+)\s*,')
    pairs = rule.findall(tables[0])
    layers = {name: int(rank) for name, rank in pairs}
    require(layers and len(layers) == len(pairs) and not rule.sub("", tables[0]).strip(),
            "invalid layer map")
    return layers


def check_layers(graph, layers):
    for name, package in graph.items():
        require(name in layers or name in ARCH_ROOTS, "unclassified package")
        require(package["main"] == (name in ARCH_ROOTS), "unexpected command")
        for target in package["imports"]:
            require(target in graph, "incomplete dependency graph")
            require(layers.get(name, 5) >= layers.get(target, 5), "package layer inversion")


def reachable(graph, roots):
    todo = list(roots)
    seen = set()
    while todo:
        name = todo.pop()
        if name not in seen:
            require(name in graph, "missing command or dependency")
            seen.add(name)
            todo.extend(graph[name]["imports"])
    return seen


def profile(graph, legacy):
    for name, quarantine in QUARANTINE.items():
        require(name in graph, "missing quarantine package")
        selected = set(graph[name]["files"])
        require(selected & quarantine == (quarantine if legacy else set()), "quarantine mismatch")
    require((DISABLED in graph[QUALIFY]["files"]) != legacy, "dispatcher mismatch")
    commands = {}
    for root in CONTROLS:
        closure = reachable(graph, [root])
        require((QUALIFY in closure) == (root == QUALIFY), "qualification command linked")
        quarantined = sum(len(QUARANTINE[name].intersection(graph[name]["files"]))
                          for name in closure & QUARANTINE.keys())
        commands[root] = dict(packages=len(closure), go_files=sum(len(graph[p]["files"]) for p in closure),
                              barbell500=BARBELL in closure, quarantined_files=quarantined)
    return dict(graph_sha256=digest(graph), commands=commands)


def audit():
    debt = (ROOT / "testdata/wiring_debt.txt").read_text(encoding="utf-8")
    require(not any(line.partition("#")[0].strip() for line in debt.splitlines()), "nonzero wiring debt")
    layers = layer_policy()
    default = list_graph("")
    legacy = list_graph("legacy_batches")
    architecture = list_graph(ARCH_TAGS)
    for graph in (default, legacy, architecture):
        check_layers(graph, layers)
    for name, inventory in QUARANTINE.items():
        before = set(default[name]["files"])
        after = set(legacy[name]["files"])
        require(after - before == inventory and before - after == ({DISABLED} if name == QUALIFY else set()),
                "unexpected source delta")
    reached = reachable(architecture, ARCH_ROOTS)
    islands = sorted(architecture.keys() - reached)
    return dict(schema=SCHEMA, tier3_locked=True, wiring_debt_rows=0, layer_inversions=0,
                architecture=dict(graph_sha256=digest(architecture), roots=len(ARCH_ROOTS),
                                  libraries=len(architecture) - len(ARCH_ROOTS), islands=islands),
                quarantine={name: sorted(files) for name, files in QUARANTINE.items()},
                default=profile(default, False), legacy_batches=profile(legacy, True))


def fields(value, *keys):
    require(type(value) is dict and value.keys() == set(keys), "invalid receipt fields")


def count(value, minimum=0):
    return type(value) is int and value >= minimum


def checksum(value):
    return type(value) is str and re.fullmatch("[a-f0-9]{64}", value)


def validate(receipt):
    fields(receipt, "schema", "tier3_locked", "wiring_debt_rows", "layer_inversions",
           "architecture", "quarantine", "default", "legacy_batches")
    require(receipt["schema"] == SCHEMA and receipt["tier3_locked"] is True, "invalid schema or lock")
    for key in ("wiring_debt_rows", "layer_inversions"):
        require(count(receipt[key]) and receipt[key] == 0, "invalid guard count")
    require(receipt["quarantine"] == {k: sorted(v) for k, v in QUARANTINE.items()}, "invalid inventory")
    arch = receipt["architecture"]
    fields(arch, "graph_sha256", "roots", "libraries", "islands")
    islands = arch["islands"]
    require(checksum(arch["graph_sha256"]) and count(arch["roots"]) and arch["roots"] == len(ARCH_ROOTS)
            and count(arch["libraries"], 1) and type(islands) is list and len(islands) <= arch["libraries"]
            and all(type(item) is str and re.fullmatch(r"gelt/(?:pkg|internal)/[a-zA-Z0-9_/-]+", item)
                    for item in islands) and islands == sorted(set(islands)), "invalid architecture")
    for mode in ("default", "legacy_batches"):
        view = receipt[mode]
        fields(view, "graph_sha256", "commands")
        require(checksum(view["graph_sha256"]), "invalid graph digest")
        fields(view["commands"], *CONTROLS)
        for root, row in view["commands"].items():
            fields(row, "packages", "go_files", "barbell500", "quarantined_files")
            require(count(row["packages"], 1) and count(row["go_files"], row["packages"])
                    and type(row["barbell500"]) is bool, "invalid command metrics")
            expected = len(QUARANTINE[BARBELL]) if row["barbell500"] else 0
            if root == QUALIFY:
                expected += len(QUARANTINE[QUALIFY])
            require(count(row["quarantined_files"]) and
                    row["quarantined_files"] == (expected if mode == "legacy_batches" else 0),
                    "invalid quarantine count")


def seal():
    receipt = audit()
    validate(receipt)
    return canonical(dict(receipt=receipt, sha256=digest(receipt))) + b"\n"


def publish(folder, raw):
    # One new file only. Never truncate an existing receipt or follow a link.
    path = Path(folder).absolute()
    require(".." not in path.parts and "holdout" not in str(path).lower(), "invalid output path")
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    directory = os.open("/", flags)
    try:
        for part in path.parts[1:]:
            child = os.open(part, flags, dir_fd=directory)
            os.close(directory)
            directory = child
        fd = os.open(FILENAME, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600,
                     dir_fd=directory)
        with os.fdopen(fd, "wb") as stream:
            stream.write(raw)
    finally:
        os.close(directory)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--out-dir", help="write a new " + FILENAME + " in this existing directory")
    args = parser.parse_args(argv)
    try:
        raw = seal()
        if args.out_dir is None:
            sys.stdout.buffer.write(raw)
        else:
            require(args.out_dir, "missing output directory")
            publish(args.out_dir, raw)
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError):
        print("Binary slimming audit failed", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
