"""Opt-in public Alpaca download. No authentication, redirects or broker."""
import hashlib
import json
import random
import signal
import sys
import time
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
from http.client import HTTPSConnection, HTTPException
from pathlib import Path
from urllib.parse import urlencode

HOST = "data.alpaca.markets"
PATH = "/v1beta3/crypto/us/bars"
QUERY = dict(symbols="BTC/USD,ETH/USD", timeframe="1Day", start="2009-01-01",
             end="2026-12-20T23:59:59Z", limit=10000, sort="asc")


def delay(header):
    if not header:
        return 0
    try:
        return max(0, int(header))
    except ValueError:
        return max(0, parsedate_to_datetime(header).timestamp() - time.time())


def timeout(signum, frame):
    raise TimeoutError("read deadline exceeded")


def get(query):
    deadline = time.monotonic() + 65
    for attempt in range(4):
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise RuntimeError("read retries exhausted")
        conn = HTTPSConnection(HOST, timeout=15)
        wait = 0
        # Linux CLI main thread. Socket timeouts alone reset on every byte.
        previous = signal.signal(signal.SIGALRM, timeout)
        try:
            signal.setitimer(signal.ITIMER_REAL, min(15, remaining))
            conn.request("GET", PATH + "?" + urlencode(query))
            response = conn.getresponse()
            body = response.read(16_777_217)
            if time.monotonic() >= deadline:
                raise RuntimeError("read deadline exceeded")
            if len(body) > 16_777_216:
                raise ValueError("oversized response")
            if response.status == 200:
                return body
            # Never print provider text or opaque tokens. Retain numeric codes.
            try:
                code = json.loads(body).get("code")
            except (ValueError, AttributeError):
                code = None
            print("HTTP", response.status, {"code": code if type(code) is int else None},
                  file=sys.stderr)
            if response.status not in (408, 429, 500, 502, 503, 504):
                raise ValueError("non-transient response")
            wait = delay(response.getheader("Retry-After"))
        except (OSError, HTTPException) as exc:
            print(type(exc).__name__, file=sys.stderr)
        finally:
            signal.setitimer(signal.ITIMER_REAL, 0)
            signal.signal(signal.SIGALRM, previous)
            conn.close()
        wait = max(wait, 2**attempt + random.random())
        if attempt == 3 or time.monotonic() + wait + 15 > deadline:
            raise RuntimeError("read retries exhausted")
        time.sleep(wait)


def fetch(root):
    if datetime.now(timezone.utc).date().isoformat() <= QUERY["end"][:10]:
        raise ValueError("incomplete day")
    root.mkdir(mode=0o700)
    query = QUERY.copy()
    pins = []
    seen = set()
    for index in range(32):
        body = get(query)
        page = json.loads(body)
        (root / f"{index}.json").write_bytes(body)
        pins.append(hashlib.sha256(body).hexdigest())
        token = page["next_page_token"]
        if token is None:
            stamp = datetime.now(timezone.utc).isoformat()
            receipt = dict(host=HOST, path=PATH, query=QUERY, retrieved=stamp, pages=pins)
            (root / "receipt.json").write_text(json.dumps(receipt, indent=2))
            return
        if not isinstance(token, str) or not token or token in seen:
            raise ValueError("invalid pagination")
        seen.add(token)
        query["page_token"] = token
    raise ValueError("pagination exhausted")


if __name__ == "__main__":
    fetch(Path(sys.argv[1]))
