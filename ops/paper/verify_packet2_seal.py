#!/usr/bin/env python3
"""Read-only verification of a synthetic, unsigned Stage 2 assembly."""
from datetime import timezone
import hashlib
import importlib.util
from pathlib import Path
import re
import sys

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("stage2_gate", Path(__file__).with_name("stage2_gate.py"))
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)

check, exact = gate.check, gate.exact
MANIFEST = "packet2-manifest.json"
RECOVERY = "945a6378775f9a25fd014bedcca3e1d506e11125a3afb5d3b243bbfe5dba34f1"
SELECTOR = "5c54b59bfb78d501ebf579542329246c5623634cf3d10d5bcbb38b14d88e08d4"
CLOCK = "2025-07-03T00:15:00Z"


class Packet(gate.Evidence):
    """Derive the inventory from admitted reads, never from manifest paths."""

    def __init__(self, root):
        super().__init__()
        self.root = root
        self.hashes = {}
        self.versions = set()
        self.directory(root)

    def read(self, path, limit=4 << 20):
        raw = super().read(path, limit)
        name = str(path.relative_to(self.root))
        digest = hashlib.sha256(raw).hexdigest()
        check(self.hashes.setdefault(name, digest) == digest)
        return raw

    def header(self, name):
        raw = self.read(self.root/name)
        doc = gate.packet.decode(raw)
        check(type(doc) is dict and gate.morning.encoded(doc) == raw)
        # Only the carrying headers may extend the original schemas.
        if "build_version" in doc:
            version = doc.pop("build_version")
            check(type(version) is str and version.isprintable() and version.strip() == version and version)
            self.versions.add(version)
        return doc


def instant(text):
    """Explicit UTC with optional nanoseconds. Never round a future instant down."""
    match = re.fullmatch(r"(.{19})(?:[.]([0-9]{1,9}))?(?:Z|[+]00:00)", text)
    check(match)
    at = gate.packet.utc(match[1]+"Z").replace(tzinfo=timezone.utc)
    return gate.stage.seconds(at)*10**9 + int((match[2] or "").ljust(9, "0"))


def age_check(seal, reference, hours):
    check(re.fullmatch(r"[1-9][0-9]{0,7}", hours))
    now = instant(reference) if reference is not None else None
    fields = seal.keys() & {"generated_at_utc", "generated_at", "generated_utc", "generation_utc"}
    check(len(fields) <= 1)
    if not fields:
        return False
    generated = instant(seal.pop(fields.pop()))
    if now is None:
        return False
    check(0 <= now-generated <= int(hours)*3600*10**9)
    return True


def confirmed_cycles(cycles, soak):
    gate.packet.fields(cycles, "adverse healthy")
    for track, amount in (("adverse", "225.00"), ("healthy", "75.00")):
        order = soak[track]["sessions"][-1]["intent"]["order"]
        ten, zero = "10.000000000000", "0.000000000000"
        fill = dict(idempotency_key=order["client_order_id"], strategy_id=gate.private.CAPPED,
                    symbol="GLD", bar_utc=gate.DAYS[-1]+"T00:00:00Z", side="sell",
                    fill_bps="-"+ten, abs_fill_bps=ten, fee_bps=zero, abs_fee_bps=zero,
                    slippage_bps="-"+ten, abs_slippage_bps=ten)
        exact(cycles[track], dict(fail_closed=False, threshold_bps=ten, median_abs_drift_bps=ten,
              matched=1, unmatched_shadow=0, fills=[fill], intended_notional_usd=amount,
              filled_notional_usd=amount, unfinished_notional_usd="0.00",
              exposure_completion_bps="10000.00", exposure_shortfall_bps="0.00"))


def verify(args):
    root = gate.path(args.bundle_dir)
    packet = Packet(root)
    seal = packet.header(MANIFEST)
    aged = age_check(seal, args.as_of_utc, args.max_age_hours)
    gate.packet.fields(seal, "schema synthetic confirmed_cycle git_rev verdict activation signoff "
                             "tier3_locked sha256 packet2")
    check(seal["schema"] == "gelt.paper.stage2_assembly.v1" and seal["synthetic"] is True
          and seal["verdict"] == gate.READY and seal["signoff"] == "UNSIGNED"
          and seal["activation"] is False and seal["tier3_locked"] is True)
    exact(seal["packet2"], dict(adverse="HOLD", healthy="PASS"))
    revision = gate.digest(seal["git_rev"], 40)
    packet.read(root/"recovery-selector.json", 4096)
    packet.read(root/"recovery.json")
    check(packet.hashes["recovery.json"] == RECOVERY and packet.hashes["recovery-selector.json"] == SELECTOR)

    review = packet.header("review/stage2-gate.json")
    evidence = root/"evidence"
    packet.directory(evidence)
    docs = {k: packet.header("evidence/"+name) for k, name in gate.SOURCES.items()}
    hashes = {k: packet.hashes["evidence/"+name] for k, name in gate.SOURCES.items()}
    morning, soak, health = docs["morning"], docs["soak"], docs["healthcheck"]
    check(len(packet.versions) <= 1)
    if args.expected_build_version is not None:
        check(packet.versions == {args.expected_build_version})
    for doc in (review, morning, soak, health):
        check(doc["git_rev"] == revision and doc["activation"] is False)
        exact(doc["locks"], gate.LOCKS)
    check(morning["as_of_utc"] == CLOCK and morning["er20_mode"] is None)
    gate.packet.fields(soak, "git_rev locks synthetic tier3_locked OwnerBTCFloor activation adverse healthy")
    check(soak["synthetic"] is True and soak["OwnerBTCFloor"] == gate.packet.FLOOR)
    for track in ("healthy", "adverse"):
        check(soak[track]["git_rev"] == revision)

    # Replay the read-only semantic checks even when a changed file has been
    # rehashed. Never invoke the assembler, CLI publishers or recovery binary.
    ready, decision = gate.morning_bundle(packet, evidence/"morning", morning)
    gate.packet.readiness(ready, gate.packet.utc(CLOCK))
    for track in ("adverse", "healthy"):
        gate.track(packet, evidence, soak[track], morning, decision, track == "adverse")
    confirmed_cycles(seal["confirmed_cycle"], soak)
    last = soak["healthy"]["sessions"][-1]["projection"]["manifest_sha256"]
    exact(health, dict(healthy=True, git_rev=revision, tier3_locked=True, activation=False,
                       locks=gate.LOCKS, morning_sha256=hashes["morning"], soak_sha256=hashes["soak"],
                       manifest_sha256=last))
    expected = dict(schema="gelt.paper.stage2_gate.v1", signoff="UNSIGNED", activation=False,
                    verdict=gate.READY, git_rev=revision, locks=gate.LOCKS, sha256=hashes,
                    gates=dict.fromkeys(gate.GATES, "PASS"),
                    options=dict(status="shadow_only", options_live_unlock_usd="2500.00"))
    exact(review, expected)
    check(packet.read(root/"review/stage2-gate.md") == gate.markdown(expected))
    digest = packet.hashes.pop(MANIFEST)
    exact(seal["sha256"], packet.hashes)
    packet.inventory()
    return dict(verified=True, synthetic=True, signoff="UNSIGNED", activation=False, tier3_locked=True,
                manifest_sha256=digest, git_rev=revision, age_checked=aged)


def main(argv=None):
    parser = gate.morning.Parser(description=__doc__, allow_abbrev=False, add_help=False)
    for flag in ("bundle-dir", "expected-build-version", "max-age-hours", "as-of-utc"):
        parser.add_argument("--"+flag, action=gate.morning.er20.Once, required=flag == "bundle-dir")
    try:
        args = parser.parse_args(argv)
        if args.max_age_hours is None:
            args.max_age_hours = "24"
        result = verify(args)
    except gate.ERRORS:
        print("Unsigned Packet 2 verification refused", file=sys.stderr)
        return 1
    print(gate.stage.canonical(result).decode())
    return 0


if __name__ == "__main__":
    sys.exit(main())
