"""Offline FLEET-511 batch. Run with python3 -I -S from the checkout root."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
import emit
import feeds

LIMIT = 1 << 20
FIXTURE_PIN = "70549872302c4db19113e9e5708443e725bf9858b7248897e08247876f62737b"
BAD_INPUT = (ValueError, OverflowError, RecursionError, OSError)


def load(path, limit=LIMIT):
    with open(path, "rb") as stream:
        raw = stream.read(limit + 1)
    if len(raw) > limit:
        raise ValueError("oversized")
    return raw


def decode(raw):
    data = json.loads(raw.decode(), object_pairs_hook=emit.unique)
    # Reject unpaired surrogate escapes before copying provenance into a report.
    json.dumps(data, ensure_ascii=False, allow_nan=False).encode()
    stack = [(data, 0)]
    while stack:
        node, depth = stack.pop()
        if depth > 48:
            raise ValueError
        if isinstance(node, (list, dict)):
            children = node.values() if isinstance(node, dict) else node
            stack.extend((child, depth + 1) for child in children)
    return data


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def build(directory):
    subprocess.run(["go", "build", "-mod=readonly", "-buildvcs=false", "-o", str(directory),
                    "./research/intake/compile", "./cmd/gelt-qualify"],
                   env=dict(os.environ, GOPROXY="off", GOTOOLCHAIN="local",
                            GOWORK="off", GOFLAGS="-p=2", GOMAXPROCS="2"), check=True)


def packets(paths, directory, rows):
    pending = []
    for path in paths:
        row = dict(file=path, status="NOT_PROVED", reason="invalid_packet")
        rows.append(row)
        try:
            raw = load(path)
            row["packet_file_sha256"] = digest(raw)
            envelope = decode(raw)
            if isinstance(envelope, dict):
                packet = envelope.get("packet")
                if isinstance(packet, dict):
                    for key in ("strategy_id", "revision", "source_url", "pinpoint",
                                "expires_at", "rights", "known_at"):
                        if isinstance(packet.get(key), (str, int)):
                            row[key] = packet[key]
                row["provenance"] = {k: envelope[k] for k in (
                    "source_id", "source_note", "published_at", "retrieved_at", "timestamp",
                    "provenance", "citation", "license", "rights") if k in envelope}
            clean = emit.validate(envelope)
            pending.append((row, json.dumps(clean, sort_keys=True, allow_nan=False).encode()))
        except BAD_INPUT as exc:
            if isinstance(exc, OSError):
                row["reason"] = "unreadable_packet"
            elif str(exc).startswith("RESEARCH_ONLY missing "):
                row["reason"] = "missing_evidence"
            elif str(exc) in ("packet.source_url: required", "packet.pinpoint: required"):
                row["reason"] = "missing_citation"
            elif str(exc) == "oversized":
                row["reason"] = "oversized_packet"
    if not pending:
        return
    result = subprocess.run([directory / "compile"], input=b"\n".join(p for _, p in pending),
                            stdout=subprocess.PIPE, check=True)
    seen = set()
    for (row, packet), line in zip(pending, result.stdout.splitlines(), strict=True):
        receipt = json.loads(line)
        row["compiler"] = receipt
        if receipt["status"] != "ACCEPTED":
            row["reason"] = receipt["reason"]
        elif receipt["sha256"] in seen:
            row["reason"] = "duplicate_config"
        else:
            seen.add(receipt["sha256"])
            yield row, packet


def read_plans(inputs, rows):
    plans = {}
    for path, pin in inputs:
        try:
            raw = load(path)
            if digest(raw) != pin:
                raise ValueError
            data = decode(raw)
            if not isinstance(data, dict):
                raise ValueError
            plan = {k.lower(): v for k, v in data.items()}
            config = plan.get("configsha256")
            if not isinstance(config, str):
                raise ValueError
            if config in plans:
                plans[config] = None
            else:
                plans[config] = (raw, pin, plan)
        except BAD_INPUT:
            rows.append(dict(file=path, status="NOT_PROVED", reason="invalid_or_changed_plan"))
    return plans


def qualify(directory, row, packet, selection, tape, pin):
    raw, plan_pin, plan = selection
    (directory / "packet.json").write_bytes(packet)
    (directory / "plan.json").write_bytes(raw)
    proc = subprocess.run(["./gelt-qualify", "packet.json", "plan.json", plan_pin, pin],
                          cwd=directory, input=tape, stdout=subprocess.PIPE, timeout=60)
    receipt = json.loads(proc.stdout)
    status = receipt["Status"]
    if (status not in ("PASS", "FAIL", "NOT_PROVED") or proc.returncode != int(status != "PASS")
            or receipt["ConfigSHA256"] != row["compiler"]["sha256"]
            or receipt["PlanSHA256"] != plan_pin
            or receipt["DatasetSHA256"] not in ("", pin)):
        raise ValueError
    row.update(status=status, reason=receipt["Reason"], plan_sha256=plan_pin,
               dataset_sha256=receipt["DatasetSHA256"] or None, plan_source=plan.get("source"),
               source=receipt["Source"] or None,
               frozen_at=plan.get("frozenat"), scored_bars=receipt["ScoredBars"])
    if receipt["ScoredBars"]:
        if receipt["DatasetSHA256"] != pin:
            raise ValueError
        folds = [{key: fold[key] for key in ("Window", "ScoredBars", "Strategy", "Cash", "Passive")}
                 for fold in receipt["Folds"]]
        row.update(costs=plan["costs"], initial_cash=plan["initialcash"], folds=folds,
                   net_units=sum(int(f["Strategy"]["NetAccountingPnLUnits"]) for f in folds))
    return receipt


def run(args, directory):
    rows = []
    plans = read_plans(args.plan, rows)
    dataset = args.authorized_tape or args.fixture_tape
    tape, pin, error = None, None, "missing_tape"
    if dataset:
        path, pin = dataset
        try:
            tape = load(path, 16 << 20)
            if digest(tape) != pin:
                tape, error = None, "changed_dataset"
        except BAD_INPUT:
            error = "unreadable_tape"
    if args.packet:
        build(directory)
    for row, packet in packets(args.packet, directory, rows):
        config = row["compiler"]["sha256"]
        if row["rights"] == "synthetic-only":
            row["reason"] = "native_config_required"
        elif tape is None:
            row["reason"] = error
        elif config not in plans:
            row["reason"] = "missing_pinned_plan"
        elif plans[config] is None:
            row["reason"] = "ambiguous_plan"
        else:
            try:
                qualify(directory, row, packet, plans[config], tape, pin)
            except (ValueError, subprocess.SubprocessError, OSError, KeyError, TypeError):
                row.update(status="NOT_PROVED", reason="qualification_error")
    rows.extend(feeds.collect(args.feed))
    fixture = bool(args.fixture_tape) or pin == FIXTURE_PIN
    return summarize(rows, bool(args.authorized_tape) and not fixture, fixture)


def summarize(rows, authorized, fixture):
    # FLEET-499 sets Source only after matching the pinned tape to the plan.
    # An unverified plan_source is never evidence about the shared dataset.
    if any(row.get("source") == "invented-fixture" and row.get("dataset_sha256")
           for row in rows):
        fixture, authorized = True, False
    for row in rows:
        row["rank"] = None
        if fixture and "scored_bars" in row:
            row["fixture_receipt"] = {k: row[k] for k in ("status", "reason")}
            row.update(status="NOT_PROVED", reason="synthetic_fixture")
    ranked = [r for r in rows if authorized and r["status"] == "PASS" and r.get("scored_bars")]
    ranked.sort(key=lambda r: (-r["net_units"], r["strategy_id"], r["revision"],
                               r["compiler"]["sha256"]))
    for rank, row in enumerate(ranked, 1):
        row["rank"] = rank
    return dict(dataset="authorized_local" if authorized else "synthetic_fixture" if fixture else "none",
                ranking="PASS only, descending sum of fold net P&L in 1e-8 USD, then ID, revision, SHA",
                candidates=sorted(rows, key=lambda r: r["rank"] or len(rows)+1))


def markdown(report):
    lines = ["# Offline research", "", report["dataset"], "", report["ranking"], ""]
    for row in report["candidates"]:
        rank = row["rank"] or "Unranked"
        identity = row["strategy_id"] if "compiler" in row else "Input"
        lines.extend([f"## {rank} · {identity} · {row['status']} · {row['reason']}", "",
                      *("    " + line for line in json.dumps(row, sort_keys=True, indent=2).splitlines()), ""])
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("packet", nargs="*", help="FLEET-511 envelope(s), in revision pin order")
    parser.add_argument("--plan", nargs=2, action="append", default=[], metavar=("FILE", "SHA256"))
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--authorized-tape", nargs=2, metavar=("FILE", "SHA256"))
    group.add_argument("--fixture-tape", nargs=2, metavar=("FILE", "SHA256"))
    parser.add_argument("--feed", choices=feeds.FEEDS, action="append", default=[])
    parser.add_argument("--out", required=True, type=Path, help="new report directory")
    args = parser.parse_args()
    if not (args.packet or args.feed):
        parser.error("provide a local packet or explicit --feed")
    args.out.mkdir()
    with tempfile.TemporaryDirectory() as tmp:
        report = run(args, Path(tmp))
    (args.out / "candidates.json").write_text(json.dumps(report, sort_keys=True, indent=2) + "\n")
    (args.out / "candidates.md").write_text(markdown(report), encoding="utf-8")


if __name__ == "__main__":
    main()
