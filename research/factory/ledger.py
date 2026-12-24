"""Canonical records and a single-writer, fsynced experiment chain (Linux)."""
from contextlib import contextmanager
from fcntl import flock, LOCK_EX
from hashlib import sha256
import json
import os
from pathlib import Path
import stat
import tempfile


def encode(value):
    return (json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False,
                       ensure_ascii=False) + "\n").encode()


def digest(raw):
    return sha256(raw).hexdigest()


def identity(value):
    return digest(encode(value))


def decode(raw):
    def unique(pairs):
        obj = dict(pairs)
        if len(obj) != len(pairs):
            raise ValueError("duplicate JSON key")
        return obj

    def reject(token):
        raise ValueError("expected canonical integers or strings")

    def integer(token):
        return reject(token) if token == "-0" else int(token)

    return json.loads(raw.decode("utf8"), object_pairs_hook=unique, parse_int=integer,
                      parse_float=reject, parse_constant=reject)


def _batch_id(data):
    # A family can be evaluated against distinct pinned projections. The
    # family alone identifies older packet-only registrations.
    family = data.get("family")
    if family is not None and "projection_pin" in data:
        return identity([family, data["projection_pin"]])
    return family


def _reserve(data, seen, batches):
    """trials is the local family size. dsr_trials counts all reserved attempts."""
    total = batches[-1]["dsr_trials"] if batches else 0
    if not {"trials", "family", "batch_id", "candidates", "packets", "protocol", "dsr_trials"} & data.keys():
        # A bare holdout reservation has no screen and consumes no trials.
        return total
    trials = data.get("trials")
    derived = _batch_id(data)
    batch = data.get("batch_id", derived)
    if type(trials) is not int or trials < 1:
        raise ValueError("invalid trial count")
    keys = (batch,) if derived is None else (batch, derived)
    for key in keys:
        if type(key) is not str or not key or key.strip() != key or key in seen:
            raise ValueError("invalid or duplicate batch ID")
    seen.update(keys)
    if "candidates" in data or data.get("protocol") == "factory.v1":
        candidates, missing = data["candidates"], data["missing"]
        # Corpus-only gaps have no proposed rule or trial. An unsupported
        # submitted proposal still counts, including when none can be scored.
        count = len(candidates) + sum("proposal_sha256" in row for row in missing)
        family = identity(sorted(c["sha256"] for c in candidates) +
                          sorted(identity(row) for row in missing))
        if trials != count or data["family"] != family:
            raise ValueError("invalid trial count or family")
    if "packets" in data and (len(data["packets"]) != trials or
                              identity(sorted(data["packets"])) != data["family"]):
        raise ValueError("invalid packet trial count or family")
    total += trials
    if "dsr_trials" in data and (type(data["dsr_trials"]) is not int or data["dsr_trials"] != total):
        raise ValueError("incorrect cumulative trial count")
    batches.append(dict(batch_id=batch, dsr_trials=total))
    return total


def _check_result(registration, result, total):
    for key, expected in (("trials", registration.get("trials")), ("dsr_trials", total)):
        if key in result and (type(result[key]) is not int or result[key] != expected):
            raise ValueError("result trial count mismatch")
    if ("batch_id" in result and result["batch_id"] != registration.get("batch_id", _batch_id(registration))
            or "family_sha256" in result and result["family_sha256"] != registration.get("family")):
        raise ValueError("result batch mismatch")
    if "trials" not in registration and ("screening" in result or "candidates" in result):
        raise ValueError("screen without registered trials")
    # Missing primitives can reduce the scored set, never enlarge it.
    if "candidates" in result and (type(result["candidates"]) is not list or
                                   len(result["candidates"]) > registration["trials"]):
        raise ValueError("screen exceeds registered trial count")


def _private(stream):
    info = os.fstat(stream.fileno())
    if (not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or
            info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o600):
        raise ValueError("expected private regular ledger")
    return info


def _verify_head(path, expected):
    # A hash chain alone accepts a valid prefix, even an empty one.
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        if expected is None:
            return
        raise ValueError("missing ledger checkpoint") from None
    with os.fdopen(fd, "rb") as stream:
        _private(stream)
        if expected is None or stream.read(len(expected) + 1) != expected:
            raise ValueError("ledger truncation or checkpoint mismatch")


def _publish_head(path, raw):
    fd, temp = tempfile.mkstemp(dir=path.parent, prefix=".ledger-")
    try:
        with os.fdopen(fd, "wb") as out:
            out.write(raw)
            out.flush()
            os.fsync(out.fileno())
        os.replace(temp, path)
        temp = None
        directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if temp is not None:
            os.unlink(temp)


def _head(previous, batches):
    # Keep the exact factory.v1 ledger wire shape consumed by Cobalt. This
    # independent record binds every cumulative count to the current tip.
    return encode(dict(sha256=previous, batches=batches))


def _history(stream, checkpoint):
    previous, total = "0" * 64, 0
    seen, prior, batches = set(), [], []
    pending = None
    stream.seek(0)
    for raw in stream:
        row = json.loads(raw)
        claimed = row.pop("sha256")
        if (row["previous"] != previous or identity(row) != claimed or
                encode(dict(row, sha256=claimed)) != raw):
            raise ValueError("invalid experiment chain")
        previous = claimed
        if row["event"] == "REGISTER" and pending is None:
            prior.append(row["data"])
            total = _reserve(row["data"], seen, batches)
            pending = claimed
        elif row["event"] == "RESULT" and pending and row["registration"] == pending:
            _check_result(prior[-1], row["data"], total)
            pending = None
        else:
            raise ValueError("invalid experiment sequence")
    head = _head(previous, batches) if prior else None
    _verify_head(checkpoint, head)
    if pending:
        raise ValueError("unresolved registration")
    return prior, seen, previous, batches


@contextmanager
def experiment(path, registration):
    """One batch per identity and holdout. A crash consumes the attempt."""
    # Freeze the scalar claims checked again after the caller's screen.
    registration = dict(registration)
    path = Path(path)
    checkpoint = path.with_name(path.name + ".head")
    flags = os.O_RDWR | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(path, flags, 0o600), "a+b") as stream:
        flock(stream, LOCK_EX)
        _private(stream)
        prior, seen, previous, batches = _history(stream, checkpoint)
        for old in prior:
            if registration["holdout"] == old["holdout"]:
                raise ValueError("holdout already reserved in this ledger")
            # A later projection must never relabel an earlier sealed date as
            # training/validation, even under another parent, family or frame.
            start = registration["projection"]["start"]
            end = registration["projection"]["end"]
            if start < old["sealed"]["holdout_end"] and end > old["sealed"]["end"]:
                raise ValueError("projection intersects previously sealed dates")

        total = _reserve(registration, seen, batches)

        def append(event, data):
            nonlocal previous
            row = dict(event=event, data=data, previous=previous)
            if event == "RESULT":
                row["registration"] = previous
            previous = identity(row)
            stream.write(encode(dict(row, sha256=previous)))
            stream.flush()
            os.fsync(stream.fileno())
            head = _head(previous, batches)
            _publish_head(checkpoint, head)

        append("REGISTER", registration)
        reserved = _private(stream)
        result = {}
        yield result
        # flock serializes cooperating writers. Detect a truncate or path
        # replacement during the screen before publishing any result.
        current = _private(stream)
        if (not os.path.samestat(current, path.lstat()) or current.st_size != reserved.st_size
                or current.st_ctime_ns != reserved.st_ctime_ns):
            raise ValueError("ledger changed during screen")
        _verify_head(checkpoint, _head(previous, batches))
        _check_result(registration, result, total)
        append("RESULT", result)
