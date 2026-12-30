#!/usr/bin/env python3
"""Assemble one synthetic, unsigned Stage 2 review generation on Linux."""
from contextlib import ExitStack, contextmanager
from decimal import Inexact, localcontext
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
import soak_drill as drill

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
DECISION = drill.decision.__code__
SESSIONS = drill.sessions.__code__
REPORTS = drill.reports.__code__


def soak_stage(stage, error):
    # Inspect code identities only on failure. Never format frames or read locals.
    # After sessions and reports, decision prepares and verifies the packet.
    frame = error.__traceback__
    while frame is not None:
        if frame.tb_frame.f_code is DECISION:
            child = frame.tb_next
            if child is not None and child.tb_frame.f_code is SESSIONS:
                return stage+"_sessions"
            if child is not None and child.tb_frame.f_code is REPORTS:
                return stage+"_reports"
            return stage+"_packet"
        frame = frame.tb_next
    return stage


class AssemblyRefusal(ValueError):
    """Only internal stage names and fixed reason codes cross the CLI boundary."""

    def __init__(self, stage, error):
        track = stage in ("soak_adverse", "soak_healthy")
        self.stage = soak_stage(stage, error) if track else stage
        self.code = reason(error, soak=track or stage in ("soak_adverse_setup", "soak_healthy_setup"))
        super().__init__("assembly refused")


def reason(error, *, soak=False):
    if isinstance(error, subprocess.TimeoutExpired):
        return "TIMEOUT"
    if isinstance(error, subprocess.SubprocessError):
        if soak and not isinstance(error, subprocess.CalledProcessError):
            return "EXC_SUBPROCESS_ERROR"
        return "CHILD_FAILED"
    if isinstance(error, FileExistsError):
        return "ALREADY_EXISTS"
    if isinstance(error, OSError):
        return "IO_ERROR"
    if isinstance(error, (gate.private.Refusal, demo.gate.Refusal)):
        # Never print the exception, child streams, argv or an arbitrary code.
        for code in ("UNSAFE_PATH", "UNSAFE_BINARY", "NO_SECCOMP", "COMPILED_GATE",
                     "CRASH", "INTENT", "TORN_COMMIT", "RECOVERY", "REPLAY", "PREFLIGHT",
                     "CRASH_TEMP_NONE", "CRASH_TEMP_MULTI", "DRIFT_FILL_COUNT", "SESSION_DECODE",
                     "PACKET_BYTES", "PACKET", "MORNING", "CHANGED_INPUT", "CHANGED_EVIDENCE",
                     "PLAN", "OFF_HOURS", "KPI", "KPI_EXIT", "KPI_EXIT_EMPTY", "KPI_EMPTY",
                     "KPI_STDERR", "KPI_DECODE", "KPI_SCHEMA", "DRAG",
                     "TRIP", "DRAG_REPLAY", "PLANNER_FAILED",
                     "PLAN_MISMATCH", "PLANNER_MODIFIED_FIXTURES",
                     "MISSING_BUDGET_ACCEPTED", "UNEXPECTED_PREFLIGHT",
                     "UNEXPECTED_HEALTH", "LOSS_MISMATCH", "OWNER_FLOOR",
                     "UNITS", "BALANCE", "CONSERVATION", "PUBLISHED_BUDGET",
                     "CLAIM", "PUBLICATION", "SETTLEMENT_INPUTS", "RELEASE",
                     "DRIFT_ID", "LATCH", "EARLY_LATCH", "SEQUENCE",
                     "ORDER_MARKERS", "EVIDENCE", "PROJECTION", "DUPLICATE",
                     "CASH", "FILL_LOG", "INVALID_INPUT", "INVENTORY"):
            if len(error.args) == 1 and type(error.args[0]) is str and error.args[0] == code:
                return code
        if soak:
            return "EXC_REFUSAL_OTHER"
    if soak:
        # The packet and gate load separate copies of the readiness module.
        for kind, code in (
            ((gate.stage.Hold, drill.packet.stage.Hold, drill.synthetic.brief.Hold), "EXC_HOLD"),
            (ValueError, "EXC_VALUE_ERROR"), (KeyError, "EXC_KEY_ERROR"),
            (TypeError, "EXC_TYPE_ERROR"), (RuntimeError, "EXC_RUNTIME_ERROR"),
            (ArithmeticError, "EXC_ARITHMETIC_ERROR"), (LookupError, "EXC_LOOKUP_ERROR"),
        ):
            if isinstance(error, kind):
                return code
    return "CHECK_FAILED"


@contextmanager
def phase(name):
    try:
        yield
    except AssemblyRefusal:
        raise  # Keep the innermost stage.
    except ERRORS as error:
        raise AssemblyRefusal(name, error) from error


def run(cmd, cwd, *, env=None, pass_fds=()):
    result = subprocess.run(cmd, cwd=cwd, env=env or {}, pass_fds=pass_fds,
                            stdin=subprocess.DEVNULL, capture_output=True, timeout=60)
    if result.returncode != 0:
        raise subprocess.SubprocessError
    check(not result.stderr and result.stdout)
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


def confirmed_cycle(paper, track):
    # Only the last session's independent quote matches the current confirmed
    # cycle. The aggregate shadow includes earlier orders, including a partial.
    shadow = track/gate.DAYS[-1]/"shadow.jsonl"
    journal = track/"publisher"
    frozen = gate.stage.Evidence()
    frozen.read(shadow)
    with gate.private.root(str(journal)) as folder:
        names = gate.private.names(folder, 64)
        check({"cycle.json", "post.json", "terminal.json", "paper.jsonl", drill.HISTORY} <= names)
        for name in names:
            frozen.read(journal/name)
    binary = f"/proc/self/fd/{paper}"
    with demo.network_filter() as rules:
        cmd = ["/usr/bin/setpriv", "--no-new-privs", "--seccomp-filter", f"/proc/self/fd/{rules}",
               "--landlock-access", "fs", "--landlock-rule", "path-beneath:read-dir:/",
               "--landlock-rule", "path-beneath:read-file:/usr/share/zoneinfo",
               "--landlock-rule", "path-beneath:read-file,execute:/usr/lib",
               "--landlock-rule", f"path-beneath:execute,read-file:{binary}",
               "--landlock-rule", f"path-beneath:read-file:{shadow}",
               "--landlock-rule", f"path-beneath:read-file:{journal}",
               "--", binary, "--audit-paper-drift", shadow, "--confirmed-cycle", journal]
        raw = run(cmd, track, env={"GOMAXPROCS": "1"}, pass_fds=(paper, rules))
    frozen.verify()
    return gate.private.decode(raw)


def soak_generation(binaries, evidence, revision):
    # The standalone drill discards its journals on return. Use the same
    # producers once and retain their private scratch through both audits.
    with ExitStack() as stack, localcontext() as ctx:
        ctx.prec = 60
        ctx.traps[Inexact] = True
        root = Path(stack.enter_context(tempfile.TemporaryDirectory(dir="/tmp", prefix="gelt-drill-")))
        gate.private.private(root.lstat(), True)
        folder = stack.enter_context(gate.private.root(str(binaries)))
        handles = {name: stack.enter_context(demo.executable(f"/proc/self/fd/{folder}/{name}"))
                   for name in ("gelt-barbell-paper", "gelt-execsim")}

        def verify_binaries():
            with gate.private.root(str(binaries)) as current:
                check(os.path.samestat(os.fstat(folder), os.fstat(current)))
                for name, fd in handles.items():
                    info = os.fstat(fd)
                    check(os.path.samestat(info, os.stat(name, dir_fd=current, follow_symlinks=False))
                          and info.st_nlink == 1 and info.st_mode == stat.S_IFREG | 0o700)

        verify_binaries()
        paper, sim = handles["gelt-barbell-paper"], handles["gelt-execsim"]
        report = dict(synthetic=True, tier3_locked=True, OwnerBTCFloor=drill.FLOOR, activation=False,
                      git_rev=revision, locks=gate.morning.LOCKS.copy())
        audits = {}
        for track in ("adverse", "healthy"):
            with phase("soak_"+track+"_setup"):
                path = drill.directory(root/track)
            with phase("soak_"+track):
                report[track] = drill.decision(path, paper, sim, track == "adverse", revision)
            with phase("audit_"+track):
                audits[track] = confirmed_cycle(paper, path)
        verify_binaries()
        with phase("retain"):
            drill.retain(root, report, gate.bundle.Output(stack, evidence))
        return encoded(report), audits


def check_cycles(soak, audits):
    # Both frozen final orders sell GLD at $150 against a $149.85 shadow.
    # Require the exact fixture, including unrounded dollars and signed drift.
    gate.packet.fields(audits, "adverse healthy")
    ten, zero = "10.000000000000", "0.000000000000"
    for track, amount in (("adverse", "225.00"), ("healthy", "75.00")):
        order = soak[track]["sessions"][-1]["intent"]["order"]
        fill = dict(idempotency_key=order["client_order_id"], strategy_id=gate.private.CAPPED,
                    symbol="GLD", bar_utc=gate.DAYS[-1]+"T00:00:00Z", side="sell",
                    fill_bps="-"+ten, abs_fill_bps=ten, fee_bps=zero, abs_fee_bps=zero,
                    slippage_bps="-"+ten, abs_slippage_bps=ten)
        gate.exact(audits[track], dict(fail_closed=False, threshold_bps=ten, median_abs_drift_bps=ten,
                   matched=1, unmatched_shadow=0, fills=[fill], intended_notional_usd=amount,
                   filled_notional_usd=amount, unfinished_notional_usd="0.00",
                   exposure_completion_bps="10000.00", exposure_shortfall_bps="0.00"))


def producers(binaries, root, revision):
    evidence = root/"evidence"
    with phase("soak"):
        soak, audits = soak_generation(binaries, evidence, revision)
    source = gate.Evidence()
    check(source.read(evidence/"soak.json") == soak)
    check_cycles(gate.packet.decode(soak), audits)
    morning = source.read(evidence/"morning/morning.json")
    last = source.read(evidence/"sessions/healthy"/gate.DAYS[-1]/"manifest.json")
    flags = ["--morning-sha256", sha(morning), "--soak-sha256", sha(soak)]
    with phase("healthcheck"):
        health = produce("healthcheck.py", root, "--stage2-summary", "--git-rev", revision,
                         *flags, "--manifest-sha256", sha(last), "--out", evidence/"healthcheck.json")
        check(gate.Evidence().read(evidence/"healthcheck.json") == health)
    return dict(morning=sha(morning), soak=sha(soak), healthcheck=sha(health)), audits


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


def manifest(root, frozen, report, audits):
    hashes = {str(path.relative_to(root)): sha(frozen.read(path))
              for path, info in frozen.seen.items() if stat.S_ISREG(info.st_mode)}
    for name, expected in ((SELECTOR, sha(FIXTURE)), (RECOVERY, RECOVERY_SHA256)):
        digest = sha(gate.stage.Evidence().read(root/name))
        check(digest == expected)
        hashes[str(name)] = digest
    soak = gate.packet.decode(frozen.read(root/"evidence/soak.json"))
    check_cycles(soak, audits)
    return encoded(dict(schema="gelt.paper.stage2_assembly.v1", synthetic=True, confirmed_cycle=audits,
                        git_rev=report["git_rev"], verdict=report["verdict"],
                        activation=report["activation"], signoff=report["signoff"],
                        tier3_locked=report["locks"]["tier3_locked"], sha256=hashes,
                        packet2={k: soak[k]["packet2"]["verdict"] for k in ("adverse", "healthy")}))


def assemble(binaries, destination, revision):
    check(destination != binaries and binaries not in destination.parents and destination not in binaries.parents)
    with ExitStack() as stack:
        with phase("inputs"):
            folder = stack.enter_context(gate.private.root(str(binaries)))
            stack.enter_context(gate.private.root(str(destination.parent)))
            out = gate.bundle.Output(stack, destination)
        with phase("evidence"):
            pins, audits = producers(binaries, destination, revision)
        with phase("recovery"):
            out.write(SELECTOR, FIXTURE)
            raw = recovery(folder, destination)
            check(sha(raw) == RECOVERY_SHA256)
            out.write(RECOVERY, raw)
        flags = [arg for k, v in pins.items() for arg in ("--"+k+"-sha256", v)]
        with phase("gate"):
            raw = produce("stage2_gate.py", destination, "--evidence-dir", destination/"evidence",
                          *flags, "--out-dir", destination/"review")
        with phase("verify"):
            frozen, report = verify(destination, revision, pins, raw)
        with phase("manifest"):
            seal = manifest(destination, frozen, report, audits)

        def confirm(name):
            out.check_tree({Path("evidence"), Path("review"), SELECTOR, RECOVERY, name})
            frozen.inventory()
            check(manifest(destination, frozen, report, audits) == seal)

        try:
            with phase("publication"):
                out.write(MANIFEST, seal, before_publish=confirm)
                confirm(MANIFEST)
                check(gate.stage.Evidence().read(destination/MANIFEST) == seal)
        except ERRORS:
            gate.stage.discard(out.folders[Path(".")], MANIFEST.name)
            raise
        return seal


def main(argv=None):
    argv = sys.argv[1:] if argv is None else argv
    parser = gate.morning.Parser(description=__doc__, allow_abbrev=False, add_help=False)
    parser.add_argument("--diagnostic-reason", action="store_true")
    for key in ("bin-dir", "out-dir"):
        parser.add_argument("--"+key, required=True, action=gate.morning.er20.Once)
    try:
        with phase("arguments"):
            args = parser.parse_args(argv)
            check(argv.count("--diagnostic-reason") <= 1)
        with phase("paths"):
            binaries, destination = gate.path(args.bin_dir), gate.path(args.out_dir)
        with phase("revision"):
            revision = gate.morning.revision(None)
        with phase("assembly"):
            seal = assemble(binaries, destination, revision)
    except AssemblyRefusal as error:
        print("Synthetic Stage 2 assembly refused", file=sys.stderr)
        if "--diagnostic-reason" in argv:
            print(f"stage={error.stage} reason={error.code}", file=sys.stderr)
        return 1
    sys.stdout.buffer.write(seal)
    return 0


if __name__ == "__main__":
    sys.exit(main())
