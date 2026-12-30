"""Stage bounded public Batch 21 releases against independently pinned evidence on stdin."""
import argparse
from contextlib import closing
import csv
from http.client import HTTPException, HTTPSConnection
from io import StringIO
import os
from pathlib import Path
import random
import re
import signal
import sys
import time
from urllib.parse import urlencode

from research.datalake import alfred_cpi_adapter as cpi
from research.datalake import cftc_tff_adapter as tff
from research.datalake import vintage_ingest as ingest
from research.datalake.alpaca import retry_after, timeout
from research.datalake.crypto_volume_projection import directory
from research.datalake.vintage_cftc import require
from research.factory.ledger import decode, digest, encode

CFTC = ("publicreporting.cftc.gov", "/resource/gpe5-46if.json")
ALFRED = ("alfred.stlouisfed.org", "/graph/alfredgraph.csv")
COLUMNS = {
    "market_and_exchange_names": tff.NAME,
    "cftc_contract_market_code": tff.CONTRACT,
    "report_date_as_yyyy_mm_dd": tff.DATE,
    "open_interest_all": tff.COUNTS["open_interest"],
    "lev_money_positions_long": tff.COUNTS["long"],
    "lev_money_positions_short": tff.COUNTS["short"],
}
LIMIT = 1 << 20
TIMEOUT = 12
REQUEST_BUDGET = 45
ATTEMPTS = 3
ERRORS = (OSError, ValueError, TypeError, KeyError, OverflowError, RecursionError,
          HTTPException, csv.Error)


def _request(endpoint, query):
    """Bound the complete read, including a peer that only trickles bytes."""
    require(endpoint in (CFTC, ALFRED), "source")
    host, path = endpoint
    require(not signal.getitimer(signal.ITIMER_REAL)[0], "timer already in use")
    previous = signal.signal(signal.SIGALRM, timeout)
    try:
        signal.setitimer(signal.ITIMER_REAL, TIMEOUT)
        with closing(HTTPSConnection(host, timeout=TIMEOUT)) as connection:
            connection.request("GET", path + "?" + query)
            with connection.getresponse() as response:
                if response.status != 200:
                    header = response.getheader("Retry-After")
                    # Never log arbitrary provider text or retry an auth refusal on a body timeout.
                    try:
                        short = response.read(128).strip()
                    except (OSError, HTTPException):
                        short = b""
                    safe = (b"Too Many Requests", b"Service Unavailable", b"Forbidden")
                    return response.status, header, short.decode() if short in safe else None
                require(response.getheader("Content-Encoding", "identity") == "identity",
                        "source encoding")
                length = response.getheader("Content-Length")
                raw = response.read(LIMIT + 1)
                require(0 < len(raw) <= LIMIT and (length is None or length == str(len(raw))),
                        "response length")
                return 200, None, raw
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, previous)


def _get(endpoint, params):
    """Direct TLS only. No redirects, proxy discovery, auth, cookies or alternative feeds."""
    require(endpoint in (CFTC, ALFRED), "source")
    query = urlencode(params)
    deadline = time.monotonic() + REQUEST_BUDGET
    for attempt in range(1, ATTEMPTS+1):
        status = header = body = None
        try:
            status, header, body = _request(endpoint, query)
        except (TimeoutError, ConnectionResetError, ConnectionAbortedError, BrokenPipeError) as exc:
            failure, transient = ("timeout" if isinstance(exc, TimeoutError) else "connection"), True
        except (OSError, HTTPException, ValueError):
            failure, transient = "refused", False
        else:
            if status == 200:
                require(time.monotonic() <= deadline, "request deadline")
                return body
            failure = "http"
            transient = status in (408, 429, 500, 502, 503, 504)
        retry = transient and attempt < ATTEMPTS
        if retry:
            delay = 2**(attempt-1) + random.random()
            if status in (429, 503):
                delay = max(delay, retry_after(header))
            retry = delay <= deadline - time.monotonic() - TIMEOUT
        diagnostic = dict(host=endpoint[0], status=status, failure=failure, body=body,
                          attempt=attempt, retry=retry, exhausted=transient and not retry)
        print(encode(diagnostic).decode().strip(), file=sys.stderr)
        require(retry, "public read failed")
        time.sleep(delay)
        require(time.monotonic() + TIMEOUT <= deadline, "request deadline")


def evidence(raw, pin):
    require(0 < len(raw) <= LIMIT and digest(raw) == pin, "independent evidence pin")
    doc = decode(raw)
    require(type(doc) is dict and doc.keys() == {
        "cutoff_utc", "holdout_materialized", "cftc_reports", "cpi_ledger"}
        and doc["cutoff_utc"] == ingest.CUTOFF == "2025-09-11T00:00:00Z"
        and doc["holdout_materialized"] is False, "release evidence")
    reports = tff.publications(doc["cftc_reports"])
    prints = cpi.originals(doc["cpi_ledger"])
    require(len(reports) <= 512 and len(prints) <= 120, "request budget")
    for day, (published, counts) in reports.items():
        require(counts["open_interest"] > 0 and max(counts["long"], counts["short"])
                <= counts["open_interest"],
                "invalid positions")
        if day.isoformat() == "2025-01-07":
            require(published.startswith("2025-01-13T"), "delayed publication")
    # August was first published on the cutoff day. Even a backdated ledger cannot admit it.
    require(doc["cpi_ledger"]["last_month"] < "2025-08-01", "unreleased CPI")
    for period, (release, _) in prints.items():
        if period.isoformat() == "2025-07-01":
            require(release.isoformat() == "2025-08-12", "July first publication")
    return doc


def _fetch_tff(reports):
    """Select only attested dates from Traders in Financial Futures, Futures Only."""
    dates = sorted(entry["report_date"] for entry in reports)
    stream = StringIO(newline="")
    writer = csv.DictWriter(stream, fieldnames=COLUMNS.values())
    writer.writeheader()
    for offset in range(0, len(dates), 24):
        group = dates[offset:offset+24]
        instants = ",".join(f"'{day}T00:00:00.000'" for day in group)
        rows = decode(_get(CFTC, {
            "$select": ",".join(COLUMNS),
            "$where": f"cftc_contract_market_code='{tff.CODE}' AND "
                      f"report_date_as_yyyy_mm_dd in ({instants})",
            "$order": "report_date_as_yyyy_mm_dd",
            "$limit": len(group)+1,
        }))
        require(type(rows) is list and len(rows) == len(group), "TFF coverage")
        for item, day in zip(rows, group, strict=True):
            require(type(item) is dict and item.keys() == COLUMNS.keys()
                    and all(type(value) is str for value in item.values()), "TFF source schema")
            row = {name: item[key] for key, name in COLUMNS.items()}
            require(row[tff.DATE] == day+"T00:00:00.000" and row[tff.CONTRACT] == tff.CODE
                    and row[tff.NAME] == tff.MARKET, "unexpected TFF series or report")
            row[tff.DATE] = day
            writer.writerow(row)
    data = stream.getvalue().encode()
    tff.normalize(data, reports)
    return data


def _fetch_cpi(ledger):
    """One observation per as-of request. Never supply a missing vintage from the request."""
    rows = []
    for expected in sorted(ledger["first_prints"], key=lambda r: r["observation_date"]):
        period, release = expected["observation_date"], expected["realtime_start"]
        raw = _get(ALFRED, dict(id="CPIAUCNS", vintage_date=release, cosd=period, coed=period))
        source = iter(tff.table(raw))
        row = next(source, None)
        require(row and next(source, None) is None, "CPI coverage")
        require(len(row) == 2 and row.get("observation_date") == period, "CPI observation")
        column, = row.keys() - {"observation_date"}
        match = re.fullmatch(r"CPIAUCNS_([0-9]{4})([0-9]{2})([0-9]{2})", column)
        require(match, "CPI series or vintage")
        vintage = "-".join(match.groups())
        rows.append(dict(observation_date=row["observation_date"], realtime_start=vintage,
                         value=row[column]))
        require(cpi.observation(rows[-1]) == cpi.observation(expected), "first-print mismatch")
    data = encode(dict(series_id="CPIAUCNS", observations=rows))
    cpi.normalize(data, ledger)
    return data


def _publish(parent, name, files):
    """Exclusive creation. The manifest is written last and removed on any write failure."""
    os.mkdir(name, 0o700, dir_fd=parent)
    fd = os.open(name, os.O_DIRECTORY | os.O_RDONLY | os.O_NOFOLLOW, dir_fd=parent)
    created = []
    try:
        for filename, raw in files:
            handle = os.open(filename, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                             0o600, dir_fd=fd)
            created.append(filename)
            with os.fdopen(handle, "wb") as output:
                os.fchmod(handle, 0o600)
                output.write(raw)
                output.flush()
                os.fsync(handle)
        os.fsync(fd)
        os.fsync(parent)
    except OSError:
        for filename in reversed(created):
            os.unlink(filename, dir_fd=fd)
        os.rmdir(name, dir_fd=parent)
        raise
    finally:
        os.close(fd)


def stage(raw, pin, out):
    doc = evidence(raw, pin)
    require(re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_-]{0,79}", out.name)
            and all("sealed-holdout" not in part.lower() and part.lower() not in
                    (".git", "gelt-datalake", "sys", "proc", "dev")
                    and not part.lower().startswith("trainval-") and not part.lower().endswith("-catalog")
                    for part in out.parts), "unsafe destination")
    with directory(out.parent) as parent:
        try:
            os.stat(out.name, dir_fd=parent, follow_symlinks=False)
        except FileNotFoundError:
            pass
        else:
            raise ValueError("existing destination")
        weekly = _fetch_tff(doc["cftc_reports"])
        monthly = _fetch_cpi(doc["cpi_ledger"])
        manifest = encode(dict(doc, schema="gelt.vintage.releases.v1",
                               cftc_sha256=digest(weekly), alfred_sha256=digest(monthly)))
        with directory(out.parent) as current:
            require(os.path.samestat(os.fstat(parent), os.fstat(current)), "changed staging root")
            _publish(parent, out.name, [("tff.csv", weekly), ("alfred.json", monthly),
                                       ("releases.json", manifest)])
    return digest(manifest)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--out", type=Path, required=True, help="new directory in private staging")
    parser.add_argument("--evidence-sha256", required=True, help="trusted SHA-256 of stdin")
    args = parser.parse_args(argv)
    try:
        pin = stage(sys.stdin.buffer.read(LIMIT+1), args.evidence_sha256, args.out)
    except ERRORS:
        sys.exit("UNAVAILABLE: invalid evidence, destination or public vintage response")
    print(pin)


if __name__ == "__main__":
    main()
