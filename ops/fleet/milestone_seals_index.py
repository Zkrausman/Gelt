#!/usr/bin/env python3
"""Check six offline milestone artifacts. Readiness grants no trading authority."""
import argparse
from contextlib import ExitStack
from datetime import time, timedelta
from fractions import Fraction
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import stat
import sys

# Use the checkout's stdlib-only producers, never modules from the seals directory.
sys.dont_write_bytecode = True
if not __package__:
    sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from ops.fleet import batch21_vintage_seal as batch21
from ops.fleet import binary_slimming_audit as slimming
from ops.paper import stage2_gate as gate
from research.datalake.vintage_alfred_cpi import month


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
COLLAR_FIELDS = ("schema synthetic tier3_locked quote_units_normalized quotes_sha256 "
                 "observations_sha256 orders fills full_fills fill_rate_bps full_fill_rate_bps "
                 "intended_notional_usd filled_notional_usd unfinished_notional_usd "
                 "exposure_completion_bps exposure_shortfall_bps").split()
LIMIT = 16 << 20
UNLOCK = "2500.00"


def require(ok):
    if not ok:
        raise ValueError("invalid seal")


def safe(text):
    require("sealed-holdout-" not in text.casefold())


def directory(stack, name):
    # Apply producer path refusals before opening any component. Batch 21 also
    # checks dated paths and walks the directory with O_NOFOLLOW at every step.
    path = gate.path(str(Path(name).absolute()))
    require(name and ":" not in str(path) and "\\" not in str(path))
    return batch21.directory(stack, str(path))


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


def stage2(doc, raw):
    gate.digest(doc["git_rev"], 40)
    require(doc["sha256"].keys() == gate.SOURCES.keys())
    for digest in doc["sha256"].values():
        pin(digest)
    # Match the complete unsigned report used by verify_packet2_seal, including locks.
    expected = dict(schema=SEALS["M1"][1], verdict=gate.READY, signoff="UNSIGNED", activation=False,
                    git_rev=doc["git_rev"], sha256=doc["sha256"], locks=gate.LOCKS,
                    gates=dict.fromkeys(gate.GATES, "PASS"),
                    options=dict(status="shadow_only", options_live_unlock_usd=UNLOCK))
    require(raw == gate.morning.encoded(expected))


def amount(text):
    # Limit-price products are finite, nonnegative money.Decimal.String values.
    require(isinstance(text, str) and len(text) <= 128
            and re.fullmatch(r"(?:0|[1-9][0-9]*)(?:\.[0-9]*[1-9])?", text))
    return Fraction(text)


def bps(part, total):
    # big.Rat.FloatString(12) rounds each nonnegative ratio independently, ties up.
    scaled = Fraction(part, total) * 10**16
    units, remainder = divmod(scaled.numerator, scaled.denominator)
    units += int(2 * remainder >= scaled.denominator)
    return f"{units // 10**12}.{units % 10**12:012d}"


def collar(doc, raw):
    require(list(doc) == COLLAR_FIELDS and raw.removesuffix(b"\n") == compact(doc, ordered=True))
    require(doc["synthetic"] is True and doc["quote_units_normalized"] is True)
    pin(doc["quotes_sha256"])
    pin(doc["observations_sha256"])
    orders, fills, full = (doc[k] for k in ("orders", "fills", "full_fills"))
    require(all(type(n) is int for n in (orders, fills, full)) and 0 <= full <= fills <= orders
            and 0 < orders <= 16 << 10)  # Each order occupies bytes in a 16 KiB evidence file.
    target, done, missing = (amount(doc[k + "_notional_usd"]) for k in ("intended", "filled", "unfinished"))
    require(target > 0 and done + missing == target
            and (fills == 0) == (done == 0) and (full == orders) == (missing == 0))
    require(doc["fill_rate_bps"] == bps(fills, orders)
            and doc["full_fill_rate_bps"] == bps(full, orders)
            and doc["exposure_completion_bps"] == bps(done, target)
            and doc["exposure_shortfall_bps"] == bps(missing, target))


def vintage(receipt):
    require(receipt.keys() == {"schema", *batch21.LOCKS, "activation", "historical_verified", "causal",
                               "index_sha256", "inputs_sha256", "evidence", "clocks", "release_counts"})
    for key, value in batch21.LOCKS.items():
        require(receipt[key] == value)
    require(receipt["causal"] is True and receipt["activation"] is False
            and receipt["historical_verified"] is False)
    pin(receipt["index_sha256"])
    require(receipt["inputs_sha256"].keys() == batch21.FILES)
    for digest in receipt["inputs_sha256"].values():
        pin(digest)
    source = receipt["evidence"]["cftc"]
    require(source in ("SYNTHETIC", "SUPPLIED_UNVERIFIED"))
    evidence = dict(cftc=source, alfred=source, sloos=source, dol="SYNTHETIC")
    require(receipt["evidence"] == evidence)
    clocks, counts = receipt["clocks"], receipt["release_counts"]
    require(clocks.keys() == counts.keys() == evidence.keys())
    for name, rows in clocks.items():
        require(type(rows) is list and type(counts[name]) is int and counts[name] == len(rows) > 0)
        previous = last_week = None
        for row in rows:
            require(row.keys() == {"known_at", "effective_from"})
            known = batch21.utc(row["known_at"])
            require(known <= batch21.utc(row["effective_from"]) and (previous is None or previous < known))
            if name == "alfred":
                # CPI known_at is midnight following each consecutive first-print date.
                require(known.time() == time.min)
                if previous is not None:
                    require(month(known - timedelta(days=1)) == month(previous - timedelta(days=1)) + 1)
            elif name == "cftc":
                require(known.time() != time.min)
            elif name == "dol":
                # Each publication follows a distinct, consecutive Saturday by 1..6 days.
                saturday = known.date() - timedelta(days=(known.weekday() - 5) % 7)
                require(saturday < known.date() and (last_week is None or saturday - last_week == timedelta(days=7)))
                last_week = saturday
            previous = known


def verify(milestone, raw, digest, expected):
    # A receipt checksum alone does not authenticate the file or its embedded claims.
    pin(expected)
    require(expected == digest)
    doc = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                     parse_constant=reject_number, parse_float=reject_number)
    require(isinstance(doc, dict))
    scan(doc)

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
        stage2(body, raw)
        return
    require(body["tier3_locked"] is True)
    if milestone == "M2":
        collar(body, raw)
    elif milestone == "M3":
        vintage(body)
    elif milestone == "M4":
        slimming.validate(body)
        for profile in ("architecture", "default", "legacy_batches"):
            pin(body[profile]["graph_sha256"])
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
    except (OSError, ValueError, TypeError, KeyError, AttributeError, RecursionError, OverflowError):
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
        parser.add_argument("--" + key.lower() + "-sha256", dest=key, metavar="HEX", action=Once,
                            help="independent file SHA-256 required for readiness")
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
