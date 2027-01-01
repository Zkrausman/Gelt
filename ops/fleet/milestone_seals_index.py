#!/usr/bin/env python3
"""Check six offline milestone artifacts. Readiness grants no trading authority."""
import argparse
from contextlib import ExitStack
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import stat
import sys


SEALS = {
    "M1": ("stage2-gate.json", "gelt.paper.stage2_gate.v1"),
    "M2": ("collar-calibration.seal.json", "gelt.execsim.collar_calibration.seal.v1"),
    "M3": ("batch21-vintage.seal.json", "gelt.batch21.vintage.seal.v1"),
    "M4": ("core-binary-slimming.seal.json", "gelt.core-binary-slimming.v1"),
    "M5": ("tier3-fee-audit.seal.json", "gelt.synthetic.tier3_fee_audit.seal.v1"),
    "M6": ("m6-equities-tbill-carry.seal.json", "gelt.m6-equities-tbill-carry.seal.v1"),
}
# Fixed v1 evidence from FLEET-926 and the four frozen FLEET-931 projections.
FEE_PIN = "7e221556d22c4c34ddf64981f7f8adf218090bf45fd36acd8868411294e02555"
CARRY_PIN = "24ed1b4f80f2d3874cd24a6086f0810108f1ec045e4d171a7fdf426ba2f91521"
GATES = ("inputs pins revision locks morning options adverse healthy healthcheck "
         "redaction integrity publication").split()
VINTAGE_FILES = set(("cftc.csv alfred.csv cftc.csv.json alfred.csv.json releases.json normalized.json "
                     "manifest.json sloos.json sloos-receipt.json dol.json dol-receipt.json").split())
LIMIT = 16 << 20
UNLOCK = "2500.00"


def require(ok):
    if not ok:
        raise ValueError("invalid seal")


def safe(text):
    require("sealed-holdout-" not in text.casefold())


def directory(stack, name):
    path = Path(name).absolute()
    require(name and ".." not in path.parts)
    safe(str(path))
    fd = None
    for part in path.parts:
        fd = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
        stack.callback(os.close, fd)
    return fd


def read(folder, name):
    before = os.stat(name, dir_fd=folder, follow_symlinks=False)
    require(stat.S_ISREG(before.st_mode) and before.st_nlink == 1 and before.st_size <= LIMIT)
    fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=folder)
    with os.fdopen(fd, "rb") as stream:
        require(os.path.samestat(before, os.fstat(fd)))
        raw = stream.read(before.st_size + 1)
        require(len(raw) == before.st_size and os.fstat(fd).st_ctime_ns == before.st_ctime_ns)
        return raw


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs))
    return result


def reject_number(_):
    # Producer numbers are integers. Decimal quantities are strings.
    raise ValueError("unexpected number")


def scan(value):
    if isinstance(value, str):
        safe(value)
        value.encode("utf-8")  # Reject unpaired surrogates in escaped strings.
    elif isinstance(value, list):
        for item in value:
            scan(item)
    elif isinstance(value, dict):
        for key, item in value.items():
            scan(key)
            if key == "tier3_locked":
                require(item is True)
            if key in ("activation", "holdout_materialized"):
                require(item is False)
            if key == "options_live_unlock_usd":
                require(item == UNLOCK)
            scan(item)


def pin(text):
    require(isinstance(text, str) and re.fullmatch("[a-f0-9]{64}", text) and text != "0"*64)


def compact(value, *, ordered=False, vintage=False):
    return json.dumps(value, separators=(",", ":"), sort_keys=not ordered,
                      ensure_ascii=not vintage).encode()


def stage2(doc):
    require(re.fullmatch("[0-9a-f]{40}", doc["git_rev"]) and doc["git_rev"] != "0"*40)
    require(doc["verdict"] == "READY_FOR_OWNER_REVIEW" and doc["signoff"] == "UNSIGNED"
            and doc["activation"] is False and doc["gates"] == dict.fromkeys(GATES, "PASS")
            and doc["options"] == dict(status="shadow_only", options_live_unlock_usd=UNLOCK))
    require(doc["sha256"].keys() == {"morning", "soak", "healthcheck"})
    for digest in doc["sha256"].values():
        pin(digest)


def vintage(receipt):
    pin(receipt["index_sha256"])
    require(receipt["inputs_sha256"].keys() == VINTAGE_FILES)
    for digest in receipt["inputs_sha256"].values():
        pin(digest)
    require(receipt["causal"] is True and receipt["holdout_materialized"] is False
            and receipt["activation"] is False and receipt["historical_verified"] is False
            and receipt["status"] == "NOT_QUALIFIED" and receipt["route"] == "ROUTE_SHADOW_ONLY")


def verify(milestone, raw, digest, expected):
    doc = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                     parse_constant=reject_number, parse_float=reject_number)
    require(isinstance(doc, dict))
    scan(doc)
    if milestone in ("M1", "M2") or expected is not None:
        # M1 and M2 identify their inputs only. Neither hashes its own report.
        require(expected == digest)

    body = doc
    if milestone in ("M3", "M4", "M6"):
        require(doc.keys() == {"receipt", "sha256"})
        body = doc["receipt"]
        # Only Batch 21 includes LF in the *inner* receipt checksum.
        batch = milestone == "M3"
        payload = compact(body, vintage=batch) + (b"\n" if batch else b"")
        require(sha256(payload).hexdigest() == doc["sha256"])
        require(raw == compact(doc, vintage=batch) + b"\n")

    require(body["schema"] == SEALS[milestone][1])
    if milestone == "M1":
        require(body["locks"]["tier3_locked"] is True)
        stage2(body)
        return
    require(body["tier3_locked"] is True)
    if milestone == "M2":
        require(body["synthetic"] is True and body["quote_units_normalized"] is True
                and type(body["orders"]) is int and body["orders"] > 0)
        pin(body["quotes_sha256"])
        pin(body["observations_sha256"])
    elif milestone == "M3":
        vintage(body)
    elif milestone == "M4":
        for profile in ("architecture", "default", "legacy_batches"):
            pin(body[profile]["graph_sha256"])
        for key in ("layer_inversions", "wiring_debt_rows"):
            require(type(body[key]) is int and body[key] == 0)
    elif milestone == "M5":
        # Go marshals feeEvidence in declaration order, then appends sha256.
        require(body["options_live_unlock_usd"] == UNLOCK and next(reversed(body)) == "sha256")
        require(raw.removesuffix(b"\n") == compact(body, ordered=True))
        claimed = body.pop("sha256")
        require(claimed == sha256(compact(body, ordered=True)).hexdigest() == FEE_PIN)
    else:
        require(body["options_live_unlock_usd"] == UNLOCK and doc["sha256"] == CARRY_PIN)


def inspect(folder, milestone, expected):
    name = SEALS[milestone][0]
    row = dict(file=name, status="invalid", sha256=None)
    if folder is None:
        return row
    try:
        raw = read(folder, name)
        row["sha256"] = sha256(raw).hexdigest()
        verify(milestone, raw, row["sha256"], expected)
        row["status"] = "ready"
    except FileNotFoundError:
        row["status"] = "missing"
    except (OSError, ValueError, TypeError, KeyError, AttributeError, RecursionError):
        pass
    return row


class Parser(argparse.ArgumentParser):
    def error(self, message):
        self.exit(2, "Invalid arguments. See --help.\n")


class Once(argparse.Action):
    def __call__(self, parser, namespace, values, option_string=None):
        if getattr(namespace, self.dest) is not None:
            parser.error("repeated option")
        setattr(namespace, self.dest, values)


def main(argv=None):
    parser = Parser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--seals-dir", required=True, action=Once,
                        help="directory containing all six fixed names")
    for key in SEALS:
        policy = "needed for readiness" if key in ("M1", "M2") else "optional"
        parser.add_argument("--" + key.lower() + "-sha256", dest=key, metavar="HEX", action=Once,
                            help=f"trusted file SHA-256 ({policy})")
    args = parser.parse_args(argv)
    with ExitStack() as stack:
        try:
            folder = directory(stack, args.seals_dir)
        except (OSError, ValueError):
            folder = None
        rows = {key: inspect(folder, key, getattr(args, key)) for key in SEALS}
    missing = [key for key, row in rows.items() if row["status"] == "missing"]
    invalid = [key for key, row in rows.items() if row["status"] == "invalid"]
    report = dict(ready=not (missing or invalid), missing=missing, invalid=invalid, artifacts=rows)
    sys.stdout.buffer.write(compact(report) + b"\n")
    return 3 if invalid else int(bool(missing))


if __name__ == "__main__":
    sys.exit(main())
