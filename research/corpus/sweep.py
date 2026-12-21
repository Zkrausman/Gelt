"""Metadata only. One lock and persistent cooldown shared with intake RSS."""
import fcntl
import http.client
import logging
import math
import random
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


def request(start, size, timeout):
    query = urlencode(dict(search_query="cat:q-fin.TR OR cat:q-fin.ST",
                           start=start, max_results=size, sortBy="submittedDate",
                           sortOrder="descending"))
    conn = http.client.HTTPSConnection("export.arxiv.org", timeout=timeout)
    try:
        conn.request("GET", "/api/query?" + query, headers={"User-Agent": "GeltResearch/1.0"})
        with conn.getresponse() as response:
            status = response.status
            header = response.getheader("Retry-After", "").strip()
            try:
                body = response.read(feeds.LIMIT + 1 if status == 200 else 160)
            except (OSError, http.client.HTTPException):
                if status == 200:
                    raise
                body = b""
            return status, header, body
    finally:
        conn.close()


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
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            break
        feeds.defer(state, feeds.READ_SECONDS + 3)
        status, header, body = None, "", b""
        try:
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
