#!/usr/bin/env python3
"""Join frozen shadow and independently pinned Packet #2 evidence. Never approve."""
import argparse
from contextlib import ExitStack, redirect_stderr, redirect_stdout
from datetime import timezone
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys


sys.dont_write_bytecode = True


def sibling(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).resolve().with_name(name+".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


bundle = sibling("export_evidence_bundle")
er20 = sibling("er20_companion_audit")
packet = bundle.packet
stage = packet.stage
require = stage.require
STAGES = ("shadow_export", "packet_export", "readiness", "er20", "packet2")
JSON = Path("morning.json")
MD = Path("morning.md")
# Required review policy. The gate independently checks the actual frozen receipts.
LOCKS = dict(tier3_locked=True, owner_btc_floor=packet.FLOOR, etf_cap="225.00",
             crypto_cap="225.00", reserve_cash="50.00", breaker_usd="425.00", drift_bps=10)


def revision(value):
    if value is None:
        # Anchor the fallback to this source tree, never the caller's evidence directory.
        root = Path(__file__).resolve().parents[2]
        require((root/".git").exists(), "missing_checkout")
        try:
            result = subprocess.run(["/usr/bin/git", "rev-parse", "--verify", "HEAD"],
                                    cwd=root, env={}, stdin=subprocess.DEVNULL,
                                    capture_output=True, timeout=5, check=True)
        except subprocess.SubprocessError:
            raise stage.Hold("missing_revision") from None
        value = result.stdout.decode("ascii").removesuffix("\n")
    require(re.fullmatch("[0-9a-f]{40}", value) and value != "0"*40, "invalid_revision")
    return value


def encoded(doc):
    return stage.canonical(doc)+b"\n"


def invoke(main, *args, **kwargs):
    # Packet #2 writes bytes, the other commands write text. Keep the exact
    # producer bytes and suppress all intermediate CLI diagnostics.
    with io.TextIOWrapper(io.BytesIO(), encoding="utf-8", write_through=True) as stream:
        with redirect_stdout(stream), redirect_stderr(io.StringIO()):
            status = main(list(map(str, args)), **kwargs)
        raw = stream.buffer.getvalue()
    require(status == 0 and raw, "reader_failed")
    doc = json.loads(raw, object_pairs_hook=stage.health.unique)
    require(raw == encoded(doc), "noncanonical_output")
    return doc, raw


def markdown(report):
    rows = [f"# Morning readiness · {report['verdict']}", "",
            f"{report['as_of_utc'] or 'Unverified UTC'} · UNSIGNED · no activation or spend",
            "", "| Stage | Verdict | SHA-256 |", "|---|---|---|"]
    for key in STAGES:
        item = report["stages"][key]
        rows.append(f"| {key} | {item['verdict']} | {item['sha256'] or '—'} |")
    if report["failed_stage"]:
        rows.append("\nStopped at "+report["failed_stage"]+".")
    return ("\n".join(rows)+"\n").encode()


def calibration_markdown(summary):
    rows = ["## Indicative options calibration · "+summary["last_session"],
            "", "Indicative != OPRA · "+summary["contract_terms_status"],
            "", "| Root | Median drag (bp) | p90 drag (bp) | Minimum move (USD/share) |",
            "|---|---:|---:|---:|"]
    for root in ("SPY", "QQQ", "IBIT"):
        stats = summary["roots"][root]
        values = [stats[k] for k in ("median_spread_drag_bps", "p90_spread_drag_bps",
                                     "min_underlying_move_usd")]
        rows.append("| "+root+" | "+" | ".join("—" if v is None else str(v) for v in values)+" |")
    rows.extend(["", "Spread-only breakeven bound · SHA-256 "+summary["sha256"]])
    return "\n".join(rows)


def initial():
    return dict(schema="gelt.morning.pipeline.v1", verdict="HOLD", failed_stage="inputs",
                git_rev=None, locks=LOCKS.copy(),
                as_of_utc=None, er20_mode=None, signoff="UNSIGNED", activation=False,
                tier3_locked=True, route="ROUTE_SHADOW_ONLY", status="NOT_QUALIFIED",
                stages={k: dict(verdict="HOLD", sha256=None) for k in STAGES})


class Chain:
    def __init__(self, args, report, output):
        self.args = args
        self.report = report
        self.out = output
        self.files = stage.Evidence()
        self.shadow = output.path/"shadow"
        self.inputs = output.path/"packet2"
        self.reports = output.path/"reports"
        self.results = {}

    def passed(self, key, raw):
        self.report["stages"][key].update(verdict="PASS", sha256=bundle.sha(raw))

    def seal(self, destination, receipt, name):
        require(receipt["manifest"] == name, "unexpected_manifest")
        raw = self.files.read(destination/name, 1 << 20)
        require(bundle.sha(raw) == receipt["sha256"], "changed_seal")
        return raw

    def export_shadow(self):
        self.report["failed_stage"] = "shadow_export"
        receipt, _ = invoke(bundle.main, "--shadow-root", self.args.shadow_root,
                            "--as-of-utc", self.args.as_of_utc, "--out-dir", self.shadow)
        raw = self.seal(self.shadow, receipt, bundle.MANIFEST)
        doc = stage.decode(raw)
        require(doc["as_of_utc"] == self.args.as_of_utc, "mixed_clock")
        self.baselines = doc["files"]
        entries = {Path(bundle.MANIFEST)}
        # Bind even the superseded captures that readiness doesn't consume.
        for name, record in self.baselines.items():
            relative = Path(name)
            require(not relative.is_absolute() and ".." not in relative.parts, "invalid_name")
            entries.add(relative)
            for folder in reversed(relative.parents):
                entries.add(folder)
                for root in (self.shadow, self.args.shadow_root):
                    if root/folder not in self.files.seen:
                        self.files.directory(root/folder)
            original = self.args.shadow_root/relative
            source = self.files.read(original, record["st_size"])
            require(bundle.Frozen.fingerprint(self.files.seen[original], source) == record,
                    "source_changed")
            data = self.files.read(self.shadow/relative, record["st_size"])
            copied = self.files.seen[self.shadow/relative]
            require(bundle.sha(data) == record["sha256"] and
                    copied.st_mtime_ns == record["st_mtime_ns"], "shadow_changed")
        # The exporter checked the inventory before sealing. Refuse an
        # extra entry introduced between sealing and this reader's snapshot.
        for folder in {p.parent for p in entries}:
            with stage.health.publication_directory(self.shadow/folder) as parent:
                fd = os.open(".", bundle.DIRECTORY, dir_fd=parent)
                try:
                    require(set(os.listdir(fd)) == {p.name for p in entries if p.parent == folder and p.name},
                            "unexpected_shadow_entry")
                finally:
                    os.close(fd)
        self.passed("shadow_export", raw)

    def calibration(self, now):
        # The optional file lives outside the sealed export. Pin its identity
        # through publication and reprice against the frozen inputs only.
        key, name, limit = stage.audit.CALIBRATION
        self.report["failed_stage"] = key
        source = self.args.shadow_root/"options-audit"/name
        with stage.health.publication_directory(source.parent) as fd:
            try:
                info = os.stat(name, dir_fd=fd, follow_symlinks=False)
            except FileNotFoundError:
                return None
        self.files.remember(source, info)
        raw = self.files.read(source, limit)
        audit = self.files.read(self.shadow/"options-audit/options.audit.json", 64 << 10)
        clock = self.files.read(self.shadow/bundle.CLOCK, 32 << 10)
        summary = stage.audit.calibration_summary(self.shadow, audit, clock, raw,
                                                  stage.health.publication_directory, now)
        require(summary, "invalid_calibration")
        return summary

    def export_packet(self):
        self.report["failed_stage"] = "packet_export"
        require(re.fullmatch("[0-9a-f]{64}", self.args.manifest_sha256), "invalid_pin")
        receipt, _ = invoke(bundle.main, "--packet2-dir", self.args.packet2_dir,
                            "--manifest-sha256", self.args.manifest_sha256, "--out-dir", self.inputs)
        raw = self.seal(self.inputs, receipt, packet.MANIFEST)
        require(bundle.sha(raw) == self.args.manifest_sha256, "wrong_pin")
        doc = packet.decode(raw)
        require(doc["as_of_utc"] == self.args.as_of_utc, "mixed_clock")
        self.hashes = doc["sha256"]
        for name, digest in {**self.hashes, packet.MANIFEST: self.args.manifest_sha256}.items():
            for root in (self.inputs, self.args.packet2_dir):
                require(bundle.sha(self.files.read(root/name, 4 << 20)) == digest, "packet_changed")
        self.passed("packet_export", raw)

    def readiness(self, now):
        self.report["failed_stage"] = "readiness"
        doc, raw = invoke(stage.main, "--shadow-root", self.shadow, "--rehearsal",
                          self.inputs/packet.FILES["rehearsal"], now=now)
        name = packet.FILES["readiness"]
        self.report["stages"]["readiness"]["sha256"] = bundle.sha(raw)
        require(doc["verdict"] == "READINESS_PASS" and doc["activation"] is False
                and raw == self.files.read(self.inputs/name, 64 << 10)
                and bundle.sha(raw) == self.hashes[name], "mixed_readiness")
        self.results[name] = raw
        self.out.write(Path("reports")/name, raw)
        self.passed("readiness", raw)

    def companion(self):
        self.report["failed_stage"] = "er20"
        mode = self.args.mode
        index = er20.MODES.index(mode)
        cutoff = self.args.as_of_utc[:10]+"T00:00:00Z"
        names = (stage.health.BARBELL_NAMES[index], stage.audit.CAPPED_NAMES[index],
                 er20.ER_NAMES[index])
        digests = {}
        for name in names:
            data = self.files.read(self.args.er20_dir/name, er20.LIMIT)
            bundle.check_keys(er20.decode(data))
            digests[name] = bundle.sha(data)
            if name != names[-1]:
                require(digests[name] == self.baselines["barbell-forward/"+name]["sha256"],
                        "mixed_companion")
            self.out.write(Path("forward")/name, data)
        for name, digest in digests.items():
            require(bundle.sha(self.files.read(self.out.path/"forward"/name, er20.LIMIT)) == digest,
                    "changed_companion")
        doc, raw = invoke(er20.main, "--forward-dir", self.out.path/"forward",
                          "--mode", mode, "--as-of", cutoff)
        require(doc["verdict"] == "ALIGNED" and doc["as_of"] == cutoff and doc["mode"] == mode
                and doc["receipt_sha256"] == digests, "mixed_companion")
        self.results["er20.json"] = raw
        self.out.write(Path("reports/er20.json"), raw)
        self.passed("er20", raw)

    def decision(self):
        self.report["failed_stage"] = "packet2"
        doc, raw = invoke(packet.main, "--evidence-dir", self.inputs, "--manifest-sha256",
                          self.args.manifest_sha256, "--out-dir", self.reports)
        require(doc["verdict"] == "PASS" and doc["as_of_utc"] == self.args.as_of_utc
                and doc["activation"] is False and doc["signoff"]["status"] == "UNSIGNED"
                and doc["sha256"] == {**self.hashes, packet.MANIFEST: self.args.manifest_sha256},
                "unsigned_packet_required")
        self.results[packet.OUTPUT+".json"] = raw
        # Markdown preserves gate evaluation order, unlike sorted JSON.
        ordered = packet.evaluate(self.inputs, self.args.manifest_sha256)
        require(encoded(ordered) == raw, "packet_changed")
        self.results[packet.OUTPUT+".md"] = packet.markdown(ordered)
        for name, expected in self.results.items():
            require(self.files.read(self.reports/name, len(expected)) == expected, "changed_result")
        self.passed("packet2", raw)

    def verify(self, extra=()):
        expected = {Path("shadow"), Path("packet2"), Path("reports"), *extra}
        expected.update(Path("reports")/name for name in self.results)
        if self.args.mode:
            expected.add(Path("forward"))
            expected.update(p.relative_to(self.out.path) for p in self.files.seen
                            if p.parent == self.out.path/"forward")
        self.out.check_tree(expected)
        self.files.verify()

    def run(self):
        require(bool(self.args.mode) == bool(self.args.er20_dir), "missing_companion_input")
        self.report["er20_mode"] = self.args.mode
        if self.args.er20_dir:
            require(all("holdout" not in part.lower() for part in self.args.er20_dir.parts),
                    "restricted_companion")
        if not self.args.mode:
            self.report["stages"]["er20"]["verdict"] = "NOT_RUN"
        now = packet.utc(self.args.as_of_utc).replace(tzinfo=timezone.utc)
        self.report["as_of_utc"] = self.args.as_of_utc
        self.export_shadow()
        calibration = self.calibration(now)
        self.export_packet()
        self.readiness(now)
        if self.args.mode:
            self.companion()
        self.decision()
        self.report["failed_stage"] = "integrity"
        self.verify()
        self.report.update(verdict="PASS", failed_stage=None)
        return calibration


def publish(out, chain, report):
    # JSON seals the generation last. If its publication fails, remove
    # the optimistic Markdown as well. Never reuse a prior output tree.
    passed = report["verdict"] == "PASS"
    brief = markdown(report)

    def check(*extra):
        with stage.health.publication_directory(out.path) as current:
            stage.private(os.fstat(current), True)
            require(os.path.samestat(os.fstat(current), os.fstat(out.folders[Path(".")])),
                    "changed_root")
        if passed:
            chain.verify(extra)
        if MD in extra:
            require(stage.Evidence().read(out.path/MD, len(brief)) == brief, "changed_markdown")

    check()
    out.write(MD, brief, before_publish=lambda tmp: check(tmp))
    try:
        raw = encoded(report)
        out.write(JSON, raw, before_publish=lambda tmp: check(MD, tmp))
        check(MD, JSON)
        require(stage.Evidence().read(out.path/JSON, len(raw)) == raw, "changed_rollup")
    except stage.ERRORS:
        for name in (JSON, MD):
            stage.discard(out.folders[Path(".")], name.name)
        raise


class Parser(argparse.ArgumentParser):
    def error(self, message):
        raise stage.Hold("invalid_arguments")


def arguments(argv):
    parser = Parser(description=__doc__, allow_abbrev=False)
    for key in ("shadow-root", "packet2-dir", "as-of-utc", "manifest-sha256", "out-dir"):
        parser.add_argument("--"+key, required=True, action=er20.Once)
    parser.add_argument("--er20-dir", action=er20.Once)
    parser.add_argument("--calibration-readout", choices=("json", "markdown"), action=er20.Once,
                        help="print verified optional calibration to stderr after PASS")
    parser.add_argument("--git-rev", action=er20.Once)
    parser.add_argument("--mode", choices=er20.MODES, action=er20.Once)
    args = parser.parse_args(argv)
    require(args.out_dir, "missing_output")
    args.out_dir = bundle.checked_path(args.out_dir)
    for key in ("shadow_root", "packet2_dir", "er20_dir"):
        value = getattr(args, key)
        if value is not None:
            require(value, "empty_input")
            path = bundle.checked_path(value)
            require(args.out_dir != path and args.out_dir not in path.parents
                    and path not in args.out_dir.parents, "overlap")
            setattr(args, key, path)
    return args


def main(argv=None):
    report = initial()
    calibration = None
    try:
        args = arguments(argv)
        report["git_rev"] = revision(args.git_rev)
        report["failed_stage"] = "publication"
        with ExitStack() as stack:
            out = bundle.Output(stack, args.out_dir)
            chain = Chain(args, report, out)
            report["failed_stage"] = "inputs"
            try:
                calibration = chain.run()
            except stage.ERRORS:
                report["verdict"] = "HOLD"
            publish(out, chain, report)
    except stage.ERRORS:
        if report["failed_stage"] != "inputs" or report["as_of_utc"]:
            report["failed_stage"] = "publication"
        report["verdict"] = "HOLD"
    # The Stage 2 gate pins the complete JSON, Markdown and directory inventory.
    if report["verdict"] == "PASS" and calibration and args.calibration_readout:
        text = (stage.canonical(calibration).decode() if args.calibration_readout == "json"
                else calibration_markdown(calibration))
        print(text, file=sys.stderr)
    print(stage.canonical(report).decode())
    return int(report["verdict"] != "PASS")


if __name__ == "__main__":
    sys.exit(main())
