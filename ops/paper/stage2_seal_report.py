#!/usr/bin/env python3
"""Assemble and independently verify a synthetic, unsigned Packet 2 for owner review."""
from contextlib import ExitStack
from decimal import Decimal
import os
from pathlib import Path
import stat
import subprocess
import sys

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import stage2_gate as gate

PACKET = Path("packet")
MANIFEST = Path("packet2-manifest.json")
JSON = Path("owner-review-summary.json")
MD = Path("owner-review-summary.md")
check, encoded = gate.check, gate.morning.encoded


def invoke(script, cwd, *args):
    result = subprocess.run([sys.executable, "-IS", HERE/script, *args], cwd=cwd, env={},
                            stdin=subprocess.DEVNULL, capture_output=True, timeout=90)
    check(result.returncode == 0 and not result.stderr and result.stdout)
    return result.stdout


def summarize(packet, manifest, revision, receipt, frozen):
    check(frozen.read(packet/MANIFEST) == manifest)
    seal = gate.packet.decode(manifest)
    digest = gate.bundle.sha(manifest)
    check(receipt == encoded(dict(verified=True, synthetic=True, signoff="UNSIGNED", activation=False,
                                  tier3_locked=True, git_rev=revision, manifest_sha256=digest,
                                  age_checked=False)))
    review = Path("review")/gate.JSON
    raw = frozen.read(packet/review)
    check(gate.bundle.sha(raw) == seal["sha256"][str(review)])
    report = gate.packet.decode(raw)
    for doc in (seal, report):
        check(doc["git_rev"] == revision and doc["signoff"] == "UNSIGNED"
              and doc["activation"] is False and doc["verdict"] == gate.READY)
    check(seal["synthetic"] is True and seal["tier3_locked"] is True)
    gate.exact(seal["packet2"], dict(adverse="HOLD", healthy="PASS"))
    gate.exact(report["gates"], dict.fromkeys(gate.GATES, "PASS"))
    locks = report["locks"]
    gate.exact(locks, gate.LOCKS)
    total = sum(Decimal(locks[key]) for key in ("etf_cap", "crypto_cap", "reserve_cash"))
    check(total == 500 and locks["breaker_usd"] == "425.00" and locks["owner_btc_floor"] == "0.000207247")
    return dict(schema="gelt.paper.owner_review_summary.v1", synthetic=seal["synthetic"],
                git_rev=revision, manifest_sha256=digest, signoff=seal["signoff"],
                activation=seal["activation"], tier3_locked=seal["tier3_locked"],
                verdict=report["verdict"], packet2=seal["packet2"], gates=report["gates"],
                capital_usd=str(total), locks=locks)


def markdown(summary):
    locks = summary["locks"]
    lines = ["# Packet 2 · Synthetic owner review", "",
             f"{summary['verdict']} · {summary['signoff']} · No trading or spending authority.",
             "", f"git_rev · `{summary['git_rev']}`", "",
             f"Manifest SHA-256 · `{summary['manifest_sha256']}`", "",
             f"tier3_locked: {str(summary['tier3_locked']).lower()} · activation: {str(summary['activation']).lower()}",
             "", f"${summary['capital_usd']} capital · ${locks['breaker_usd']} breaker · "
             f"{locks['owner_btc_floor']} BTC floor", "",
             f"Fixture decisions · adverse {summary['packet2']['adverse']} · healthy {summary['packet2']['healthy']}",
             "", "| Gate | Result |", "|---|---|"]
    lines.extend(f"| {name} | {summary['gates'][name]} |" for name in gate.GATES)
    return ("\n".join(lines)+"\n").encode()


def run(binaries, destination):
    check(binaries != destination and binaries not in destination.parents and destination not in binaries.parents)
    revision = gate.morning.revision(None)
    with ExitStack() as stack:
        stack.enter_context(gate.private.root(str(destination.parent)))
        folder = stack.enter_context(gate.private.root(str(binaries)))
        frozen = gate.Evidence()
        frozen.directory(binaries)
        for name in gate.private.names(folder, 512):
            info = os.stat(name, dir_fd=folder, follow_symlinks=False)
            check(stat.S_ISREG(info.st_mode) and info.st_nlink == 1)
            frozen.remember(binaries/name, info)
        out = gate.bundle.Output(stack, destination)
        packet = destination/PACKET
        # Only this invocation owns the new directory. Roll back through its
        # pinned descriptor even if a child fails or the path is replaced.
        rollback = stack.enter_context(ExitStack())
        for name in (MD, JSON):
            rollback.callback(gate.stage.discard, out.folders[Path(".")], name.name)

        def verify():
            return invoke("verify_packet2_seal.py", destination, "--bundle-dir", packet)

        manifest = invoke("stage2_assemble.py", destination, "--bin-dir", binaries, "--out-dir", packet)
        receipt = verify()
        summary = summarize(packet, manifest, revision, receipt, frozen)
        raw, brief = encoded(summary), markdown(summary)

        def confirm(*entries):
            out.check_tree({PACKET, *entries})
            frozen.verify()
            for name, expected in ((MD, brief), (JSON, raw)):
                if name in entries:
                    check(gate.stage.Evidence().read(destination/name) == expected)

        # Keep both summaries outside the verifier's exact packet inventory.
        out.write(MD, brief, before_publish=lambda tmp: confirm(tmp))
        out.write(JSON, raw, before_publish=lambda tmp: confirm(MD, tmp))
        check(verify() == receipt)
        confirm(MD, JSON)
        rollback.pop_all()
        return raw


def main(argv=None):
    parser = gate.morning.Parser(description=__doc__, allow_abbrev=False, add_help=False)
    for key in ("bin-dir", "out-dir"):
        parser.add_argument("--"+key, required=True, action=gate.morning.er20.Once)
    try:
        args = parser.parse_args(argv)
        raw = run(gate.path(args.bin_dir), gate.path(args.out_dir))
    except gate.ERRORS + (subprocess.SubprocessError,):
        print("Unsigned Packet 2 seal report refused", file=sys.stderr)
        return 1
    sys.stdout.buffer.write(raw)
    return 0


if __name__ == "__main__":
    sys.exit(main())
