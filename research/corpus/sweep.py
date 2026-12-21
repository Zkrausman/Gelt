"""Metadata only. One lock and persistent cooldown shared with intake RSS."""
import fcntl
import http.client
import json
import logging
import math
import multiprocessing
import random
import tempfile
import time
import xml.etree.ElementTree as ET
from urllib.parse import urlencode

from research.intake import feeds
from . import arxiv_id, discover

PAGE = 50


def ingest(db, body, limit):
    if len(body) > feeds.LIMIT:
        raise ValueError("oversized feed")
    xml = body.decode("utf-8")
    if "\0" in xml or "<!DOCTYPE" in xml or "<!ENTITY" in xml:
        raise ValueError("unsafe XML")
    root = ET.fromstring(xml)
    if root.tag != "{http://www.w3.org/2005/Atom}feed":
        raise ValueError("expected Atom feed")
    entries = root.findall("{*}entry")[:limit]
    for i, item in enumerate(entries):
        url = item.findtext("{*}id", "").strip()
        try:
            if not arxiv_id(url):
                raise ValueError("invalid arxiv identifier")
            discover(db, url, item.findtext("{*}title", ""), doi=item.findtext("{*}doi"),
                     published_utc=item.findtext("{*}published"))
        except ValueError:
            logging.warning("arXiv entry=%d invalid_metadata", i)
    return len(entries)


def _read(start, size, timeout, output):
    query = urlencode(dict(search_query="cat:q-fin.TR OR cat:q-fin.ST",
                           start=start, max_results=size, sortBy="submittedDate",
                           sortOrder="descending"))
    conn = http.client.HTTPSConnection("export.arxiv.org", timeout=timeout)
    try:
        conn.request("GET", "/api/query?" + query, headers={"User-Agent": "GeltResearch/1.0"})
        with conn.getresponse() as response:
            status = response.status
            header = response.getheader("Retry-After", "").strip()
            # Publish pacing evidence before a potentially stalled body read.
            output.write((json.dumps([status, header]) + "\n").encode())
            output.write(response.read(feeds.LIMIT + 1 if status == 200 else 160))
    except TimeoutError:
        raise SystemExit(2) from None
    except (OSError, http.client.HTTPException):
        raise SystemExit(1) from None
    finally:
        conn.close()


def request(start, size, timeout):
    """Bound DNS, connection and body together. Intake's RSS reader drops query strings."""
    deadline = time.monotonic() + timeout
    with tempfile.TemporaryFile(buffering=0) as output:
        worker = multiprocessing.get_context("fork").Process(
            target=_read, args=(start, size, timeout, output))
        worker.start()
        try:
            worker.join(max(0, deadline - time.monotonic()))
            expired = worker.is_alive()
        finally:
            if worker.is_alive():
                worker.kill()
            worker.join()
            code = worker.exitcode
            worker.close()
        output.seek(0)
        line = output.readline()
        if line.endswith(b"\n"):
            status, header = json.loads(line)
            if status != 200 or (not expired and code == 0):
                return status, header, output.read()
        if expired or code == 2:
            raise TimeoutError
        raise OSError


def page(state, start, size):
    deadline = time.monotonic() + feeds.BUDGET
    for attempt in range(3):
        state.seek(0)
        available = float(state.read() or 0)
        if not math.isfinite(available):
            raise ValueError("invalid pacing state")
        wait = max(0, available - time.time())
        if time.monotonic() + wait >= deadline:
            break
        time.sleep(wait)
        if time.monotonic() >= deadline:
            break
        feeds.defer(state, feeds.READ_SECONDS + 3)
        status, header, body = None, "", b""
        try:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError
            status, header, body = request(start, size, min(remaining, feeds.READ_SECONDS))
            reason = "http_error"
        except TimeoutError:
            reason = "timeout"
        except (OSError, http.client.HTTPException):
            reason = "transport_error"
        retry = feeds.retry_seconds(header)
        delay = max(3, retry if math.isfinite(retry) else feeds.BUDGET)
        transient = status in (429, None) or 500 <= status < 600
        if transient:
            delay = max(delay, 3 * 2**attempt + random.uniform(0, 1))
        feeds.defer(state, delay)
        if status == 200:
            return body
        logging.warning("arXiv start=%d %s status=%s %s", start, reason, status, feeds.excerpt(body))
        if not transient:
            raise ValueError("non-retryable arXiv response")
    logging.error("arXiv start=%d unreachable", start)


def sweep(db, maximum):
    complete = True
    with feeds.pacing_file().open("a+", encoding="ascii") as state:
        fcntl.flock(state, fcntl.LOCK_EX | fcntl.LOCK_NB)
        for start in range(0, maximum, PAGE):
            size = min(PAGE, maximum - start)
            body = page(state, start, size)
            if body is None:
                complete = False
                continue
            try:
                if ingest(db, body, size) < size:
                    break
            except (ET.ParseError, ValueError):
                logging.error("arXiv start=%d invalid_feed", start)
                complete = False
    return complete
