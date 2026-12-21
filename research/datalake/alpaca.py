"""Unauthenticated public data only. No redirects or configurable hosts."""
import json
import random
import signal
import ssl
import sys
import time
from email.utils import parsedate_to_datetime
from http.client import HTTPException, HTTPSConnection
from urllib.parse import urlencode

HOST = "data.alpaca.markets"
PATH = "/v1beta3/crypto/us/bars"
SOURCE = "https://" + HOST + PATH


def retry_after(value):
    if not value:
        return 0
    try:
        return int(value)
    except ValueError:
        try:
            return parsedate_to_datetime(value).timestamp() - time.time()
        except (ValueError, TypeError, OverflowError):
            return 0


def timeout(*_):
    raise TimeoutError


def request(query):
    connection = HTTPSConnection(HOST, timeout=15)
    previous = signal.signal(signal.SIGALRM, timeout)
    try:
        signal.setitimer(signal.ITIMER_REAL, 15)
        connection.request("GET", PATH + "?" + urlencode(query))
        response = connection.getresponse()
        body = response.read(16_777_217)
        if len(body) > 16_777_216:
            raise ValueError("oversized page")
        return response.status, response.getheader("Retry-After"), body
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, previous)
        connection.close()


def get(query):
    deadline = time.monotonic() + 90
    for attempt in range(4):
        status = code = header = None
        transient = True
        try:
            status, header, body = request(query)
        except ssl.SSLCertVerificationError:
            failure, transient = "certificate", False
        except TimeoutError:
            failure = "timeout"
        except (OSError, HTTPException):
            failure = "transport"
        else:
            if status == 200:
                return json.loads(body)
            transient = status in (408, 429) or 500 <= status < 600
            failure = "http" if transient else "permanent"
            try:
                value = json.loads(body).get("code")
                if type(value) is int and 0 <= value < 10**12:
                    code = value
            except (ValueError, AttributeError):
                pass
        wait = max(2**attempt + random.random(), retry_after(header))
        retry = transient and attempt < 3 and time.monotonic() + wait + 15 <= deadline
        print(json.dumps(dict(failure=failure, status=status, body={"code": code},
                              attempt=attempt + 1, retry=retry)), file=sys.stderr)
        if not retry:
            raise RuntimeError("read exhausted" if transient else "read refused")
        time.sleep(wait)


def bars(symbol, frame, start, end):
    query = dict(symbols=symbol, timeframe=frame, start=start, end=end,
                 limit=10000, sort="asc")
    seen = set()
    for _ in range(1000):
        time.sleep(0.35)
        page = get(query)
        data = page["bars"]
        if not isinstance(data, dict) or data.keys() - {symbol}:
            raise ValueError("unexpected bars")
        yield from data.get(symbol, [])
        token = page["next_page_token"]
        if token is None:
            return
        if not isinstance(token, str) or not token or token in seen:
            raise ValueError("invalid pagination")
        seen.add(token)
        query["page_token"] = token
    raise ValueError("page limit")
