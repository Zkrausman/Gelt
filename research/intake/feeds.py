"""Explicit public RSS metadata only. Links in a response are never fetched."""
import datetime
import email.utils
import fcntl
import hashlib
import http.client
import math
import multiprocessing
from pathlib import Path
import random
import re
import sys
import tempfile
import time
import xml.etree.ElementTree as ET
from typing import Protocol
from urllib.parse import urlsplit

FEEDS = {category: "https://rss.arxiv.org/rss/" + category
         for category in ("q-fin.TR", "q-fin.ST")}
LIMIT = 1 << 20
READ_SECONDS = 12
BUDGET = 36


class Extractor(Protocol):
    """Return bounded UTF-8 JSON for independent validation by the caller."""

    def extract(self, lead: dict, error: str | None) -> bytes: ...


def parse(raw, url):
    # Accept UTF-8 only and no entity declarations or external definitions.
    xml = raw.decode()
    if "\0" in xml or "<!DOCTYPE" in xml or "<!ENTITY" in xml:
        raise ValueError
    root = ET.fromstring(xml)
    if root.tag != "rss":
        raise ValueError
    channel = root.find("./channel")
    if channel is None or not 1 <= len(channel.findall("item")) <= 500:
        raise ValueError
    for field in ("lastBuildDate", "pubDate", "copyright"):
        if len(channel.findtext(field, "")) > 1024:
            raise ValueError
    sha = hashlib.sha256(raw).hexdigest()
    rows = []
    for item in channel.findall("item"):
        link = item.findtext("link", "").strip()
        title = item.findtext("title", "").strip()
        try:
            target = urlsplit(link)
            valid = (target.scheme == "https" and target.hostname and
                     target.username is None and not re.search(r"[\s\\]", link))
            _ = target.port
        except ValueError:
            valid = False
        if not title or not valid:
            rows.append(dict(feed=url, status="NOT_PROVED", reason="invalid_item"))
            continue
        rows.append(dict(feed=url, feed_sha256=sha,
                         status="LEAD", reason="no_validated_packet",
                         source_id=item.findtext("guid") or link, source_url=link,
                         title=title, author=item.findtext("{*}creator") or item.findtext("author"),
                         published=item.findtext("pubDate") or item.findtext("{*}date"),
                         feed_date=channel.findtext("lastBuildDate") or channel.findtext("pubDate"),
                         rights=item.findtext("{*}rights") or item.findtext("{*}license")
                         or channel.findtext("copyright")))
    return rows


def read(url, output):
    """One direct TLS connection. No proxy, cookies, redirects or auth handlers."""
    target = urlsplit(url)
    connection = http.client.HTTPSConnection(target.hostname, timeout=READ_SECONDS)
    try:
        connection.request("GET", target.path, headers={"User-Agent": "GeltResearch/1.0"})
        with connection.getresponse() as response:
            retry = response.getheader("Retry-After", "").strip()
            output.write(f"{response.status}\n{retry.replace(chr(10), ' ')}\n".encode())
            output.write(response.read(LIMIT + 1 if response.status == 200 else 160))
    except (OSError, http.client.HTTPException):
        sys.exit(1)
    finally:
        connection.close()


def bounded_read(url, seconds):
    # A socket timeout alone cannot bound DNS or a trickling response.
    with tempfile.TemporaryFile(buffering=0) as output:
        worker = multiprocessing.get_context("fork").Process(target=read, args=(url, output))
        worker.start()
        worker.join(seconds)
        expired = worker.is_alive()
        if expired:
            worker.kill()
            worker.join()
        output.seek(0)
        status, header = output.readline(), output.readline()
        # Honor server pacing even if an error body stalled or was truncated.
        if worker.exitcode and status not in (b"429\n", b"503\n"):
            if expired:
                raise TimeoutError
            raise OSError
        if not status or not header.endswith(b"\n"):
            raise OSError
        return int(status), header.decode().strip(), output.read()


def retry_seconds(header):
    if not header:
        return 0
    if re.fullmatch("[0-9]+", header):
        return float(header)
    try:
        stamp = email.utils.parsedate_to_datetime(header)
        return max(0, (stamp - datetime.datetime.now(datetime.timezone.utc)).total_seconds())
    except (TypeError, ValueError, OverflowError):
        return math.inf


def excerpt(body):
    # Never echo arbitrary response content, including identifiers or tokens.
    phrases = (b"too many requests", b"service unavailable", b"bad gateway",
               b"rate limit exceeded", b"not found", b"forbidden")
    return next((p.decode() for p in phrases if p in body.lower()), "[redacted]")


def pacing_file():
    directory = Path.home() / ".cache" / "gelt-research"
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    return directory / "arxiv.next"


def collect(names):
    if not names:
        return
    # One shared host across feeds and CLI invocations. Fail closed on contention
    # or inaccessible state so other work never waits on an unbounded lock.
    try:
        with pacing_file().open("a+", encoding="ascii") as state:
            fcntl.flock(state, fcntl.LOCK_EX | fcntl.LOCK_NB)
            state.seek(0)
            next_epoch = float(state.read(64) or 0)
            ready = time.monotonic() + max(0, next_epoch - time.time())
            rows = list(collect_locked(names, state, ready))
    except (OSError, ValueError):
        print("arXiv pacing_unavailable", file=sys.stderr)
        rows = [dict(feed=FEEDS[name], status="NOT_PROVED", reason="pacing_unavailable")
                for name in dict.fromkeys(names)]
    yield from rows


def defer(state, seconds):
    state.seek(0)
    state.truncate()
    state.write(str(time.time() + seconds))
    state.flush()
    return time.monotonic() + seconds


def collect_locked(names, state, ready):
    for name in dict.fromkeys(names):
        url = FEEDS[name]
        deadline = time.monotonic() + BUDGET
        reason = "retry_budget"
        for attempt in range(3):
            if ready >= deadline:
                break
            time.sleep(max(0, ready - time.monotonic()))
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                break
            # A killed parent may leave the reader holding the inherited lock.
            defer(state, READ_SECONDS + 3)
            status, header, body = None, "", b""
            try:
                status, header, body = bounded_read(url, min(READ_SECONDS, remaining))
                reason = "http_error"
            except TimeoutError:
                reason = "timeout"
            except OSError:
                reason = "transport_error"
            delay = 3
            if status in (429, 503):
                retry = retry_seconds(header)
                delay = max(delay, retry if math.isfinite(retry) else BUDGET)
            ready = defer(state, delay)
            if status == 200:
                if len(body) > LIMIT:
                    reason = "oversized_feed"
                else:
                    try:
                        rows = parse(body, url)
                        yield from rows
                        reason = None
                        break
                    except (ValueError, ET.ParseError):
                        reason = "invalid_feed"
            print(name, reason, status, excerpt(body), file=sys.stderr)
            if status not in (None, 429, 500, 502, 503, 504):
                break
            ready = max(ready, time.monotonic() + 3 * 2**attempt + random.uniform(0, 1))
        if reason:
            print(name, "source_stopped", reason, file=sys.stderr)
            yield dict(feed=url, status="NOT_PROVED", reason=reason)
