#!/usr/bin/env python3
"""Assemble one synthetic, unsigned Stage 2 review generation on Linux."""
from contextlib import ExitStack
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
from types import SimpleNamespace

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import stage2_gate as gate
import rehearse_100k as demo

check, sha, encoded = gate.check, gate.bundle.sha, gate.morning.encoded
ERRORS = gate.ERRORS + (demo.gate.Refusal, subprocess.SubprocessError)
SELECTOR = Path("recovery-selector.json")
RECOVERY = Path("recovery.json")
MANIFEST = Path("packet2-manifest.json")
# Go's canonical selector requires struct field order. The URL labels a mock GET.
FIXTURE = (b'{"schema":"gelt.synthetic.recovery_matrix.v1","tier3_locked":true,'
           b'"mock_lookup_prefix":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id="}\n')
# FLEET-852 v1 has a fixed transcript, including all eight closes and refusals.
RECOVERY_SHA256 = "945a6378775f9a25fd014bedcca3e1d506e11125a3afb5d3b243bbfe5dba34f1"


def run(cmd, cwd, *, env=None, pass_fds=()):
    result = subprocess.run(cmd, cwd=cwd, env=env or {}, pass_fds=pass_fds,
                            stdin=subprocess.DEVNULL, capture_output=True, timeout=60)
    check(result.returncode == 0 and not result.stderr and result.stdout)
    return result.stdout


def produce(script, root, *args):
    return run([sys.executable, "-IS", HERE/script, *args], root)


def recovery(folder, root):
    # The verifier creates and removes journals in TMPDIR. Give it write
    # permission only in disposable scratch, never in the evidence tree.
    with demo.executable(f"/proc/self/fd/{folder}/gelt-barbell-paper") as fd, \
            demo.network_filter() as rules, tempfile.TemporaryDirectory(dir=root) as scratch:
        info = os.fstat(fd)
        check(info.st_nlink == 1 and info.st_mode == stat.S_IFREG | 0o700)
        binary = f"/proc/self/fd/{fd}"
        cmd = ["/usr/bin/setpriv", "--no-new-privs", "--seccomp-filter", f"/proc/self/fd/{rules}",
               "--landlock-access", "fs", "--landlock-rule", "path-beneath:read-dir:/",
               "--landlock-rule", "path-beneath:read-file:/usr/share/zoneinfo",
               "--landlock-rule", "path-beneath:read-file,execute:/usr/lib",
               "--landlock-rule", f"path-beneath:execute,read-file:{binary}",
               "--landlock-rule", f"path-beneath:read-file:{SELECTOR}",
               "--landlock-rule", "path-beneath:read-file,write-file,make-reg,remove-file,"
                                  f"make-dir,remove-dir,refer:{scratch}",
               "--", binary, "-verify-recovery-matrix", SELECTOR]
        raw = run(cmd, root, env={"GOMAXPROCS": "1", "TMPDIR": scratch}, pass_fds=(fd, rules))
        check(not os.listdir(scratch))
        return raw


def producers(binaries, root, revision):
    evidence = root/"evidence"
    # Soak runs morning exactly once while its original healthy tree still exists.
    soak = produce("soak_drill.py", root, "--bin-dir", binaries, "--git-rev", revision,
                   "--out-dir", evidence)
    source = gate.Evidence()
    check(source.read(evidence/"soak.json") == soak)
    morning = source.read(evidence/"morning/morning.json")
    last = source.read(evidence/"sessions/healthy"/gate.DAYS[-1]/"manifest.json")
    flags = ["--morning-sha256", sha(morning), "--soak-sha256", sha(soak)]
    health = produce("healthcheck.py", root, "--stage2-summary", "--git-rev", revision,
                     *flags, "--manifest-sha256", sha(last), "--out", evidence/"healthcheck.json")
    check(gate.Evidence().read(evidence/"healthcheck.json") == health)
    return dict(morning=sha(morning), soak=sha(soak), healthcheck=sha(health))


def verify(root, revision, pins, raw):
    # Re-evaluate against the original pins to get exactly the names admitted by
    # the unchanged gate. Keep these file identities pinned through publication.
    inputs = SimpleNamespace(root=root/"evidence", **{k+"_sha256": v for k, v in pins.items()})
    frozen = gate.Evidence()
    report = dict(schema="gelt.paper.stage2_gate.v1", signoff="UNSIGNED", activation=False,
                  verdict="HOLD", gates={})
    gate.evaluate(inputs, frozen, report)
    check(report["verdict"] == gate.READY and report["git_rev"] == revision)
    review = root/"review"
    check(frozen.read(review/gate.JSON) == raw)
    actual = gate.packet.decode(raw)
    report["gates"]["publication"] = actual["gates"]["publication"]
    check(all(report["gates"][key] == "PASS" for key in gate.GATES))
    check(raw == encoded(report) and frozen.read(review/gate.MD) == gate.markdown(report))
    frozen.inventory()
    return frozen, actual


def manifest(root, frozen, report):
    hashes = {str(path.relative_to(root)): sha(frozen.read(path))
              for path, info in frozen.seen.items() if stat.S_ISREG(info.st_mode)}
    for name, expected in ((SELECTOR, sha(FIXTURE)), (RECOVERY, RECOVERY_SHA256)):
        digest = sha(gate.stage.Evidence().read(root/name))
        check(digest == expected)
        hashes[str(name)] = digest
    soak = gate.packet.decode(frozen.read(root/"evidence/soak.json"))
    return encoded(dict(schema="gelt.paper.stage2_assembly.v1", synthetic=True,
                        git_rev=report["git_rev"], verdict=report["verdict"],
                        activation=report["activation"], signoff=report["signoff"],
                        tier3_locked=report["locks"]["tier3_locked"], sha256=hashes,
                        packet2={k: soak[k]["packet2"]["verdict"] for k in ("adverse", "healthy")}))


def assemble(binaries, destination, revision):
    check(destination != binaries and binaries not in destination.parents and destination not in binaries.parents)
    with ExitStack() as stack:
        folder = stack.enter_context(gate.private.root(str(binaries)))
        stack.enter_context(gate.private.root(str(destination.parent)))
        out = gate.bundle.Output(stack, destination)
        pins = producers(binaries, destination, revision)
        out.write(SELECTOR, FIXTURE)
        raw = recovery(folder, destination)
        check(sha(raw) == RECOVERY_SHA256)
        out.write(RECOVERY, raw)
        flags = [arg for k, v in pins.items() for arg in ("--"+k+"-sha256", v)]
        raw = produce("stage2_gate.py", destination, "--evidence-dir", destination/"evidence",
                      *flags, "--out-dir", destination/"review")
        frozen, report = verify(destination, revision, pins, raw)
        seal = manifest(destination, frozen, report)

        def confirm(name):
            out.check_tree({Path("evidence"), Path("review"), SELECTOR, RECOVERY, name})
            frozen.inventory()
            check(manifest(destination, frozen, report) == seal)

        try:
            out.write(MANIFEST, seal, before_publish=confirm)
            confirm(MANIFEST)
            check(gate.stage.Evidence().read(destination/MANIFEST) == seal)
        except ERRORS:
            gate.stage.discard(out.folders[Path(".")], MANIFEST.name)
            raise
        return seal


def main(argv=None):
    parser = gate.morning.Parser(description=__doc__, allow_abbrev=False, add_help=False)
    for key in ("bin-dir", "out-dir"):
        parser.add_argument("--"+key, required=True, action=gate.morning.er20.Once)
    try:
        args = parser.parse_args(argv)
        seal = assemble(gate.path(args.bin_dir), gate.path(args.out_dir), gate.morning.revision(None))
    except ERRORS:
        print("Synthetic Stage 2 assembly refused", file=sys.stderr)
        return 1
    sys.stdout.buffer.write(seal)
    return 0


if __name__ == "__main__":
    sys.exit(main())
