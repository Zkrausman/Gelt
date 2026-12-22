"""Canonical records and a single-writer, fsynced experiment chain (Linux)."""
from contextlib import contextmanager
from fcntl import flock, LOCK_EX
from hashlib import sha256
import json
import os
import stat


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


@contextmanager
def experiment(path, registration):
    """One batch per source and holdout in this ledger. A crash consumes the attempt."""
    flags = os.O_RDWR | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(path, flags, 0o600), "a+b") as stream:
        flock(stream, LOCK_EX)
        info = os.fstat(stream.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
            raise ValueError("expected private regular ledger")
        stream.seek(0)
        previous = "0" * 64
        prior = []
        pending = None
        for raw in stream:
            row = json.loads(raw)
            claimed = row.pop("sha256")
            if (row["previous"] != previous or identity(row) != claimed or
                    encode(dict(row, sha256=claimed)) != raw):
                raise ValueError("invalid experiment chain")
            previous = claimed
            if row["event"] == "REGISTER" and pending is None:
                prior.append(row["data"])
                pending = claimed
            elif row["event"] == "RESULT" and pending and row["registration"] == pending:
                pending = None
            else:
                raise ValueError("invalid experiment sequence")
        if pending:
            raise ValueError("unresolved registration")
        for old in prior:
            if registration["holdout"] == old["holdout"]:
                raise ValueError("holdout already reserved in this ledger")
            # A later projection must never relabel an earlier sealed date as
            # training/validation, even under another parent, family or frame.
            start = registration["projection"]["start"]
            end = registration["projection"]["end"]
            if start < old["sealed"]["holdout_end"] and end > old["sealed"]["end"]:
                raise ValueError("projection intersects previously sealed dates")

        def append(event, data):
            nonlocal previous
            row = dict(event=event, data=data, previous=previous)
            if event == "RESULT":
                row["registration"] = previous
            previous = identity(row)
            stream.write(encode(dict(row, sha256=previous)))
            stream.flush()
            os.fsync(stream.fileno())

        append("REGISTER", registration)
        result = {}
        yield result
        append("RESULT", result)
