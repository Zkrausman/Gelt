"""Public Coinbase Exchange candles. No redirects, credentials or host overrides."""
import json
import math
import random
import signal
import ssl
import sys
import time
from datetime import datetime, timezone
from http.client import HTTPException, HTTPSConnection
from urllib.parse import urlencode

from .alpaca import retry_after, timeout

HOST = "api.exchange.coinbase.com"
SOURCE = "https://" + HOST + "/products/{product}/candles"
PRODUCTS = {s + "/USD": s + "-USD" for s in ("BTC", "ETH", "SOL", "AVAX", "LTC", "LINK")}
SECONDS = {"1Hour": 3600, "1Day": 86400}


def request(product, query):
    if product not in PRODUCTS.values():
        raise ValueError("unsupported product")
    path = "/products/" + product + "/candles?" + urlencode(query)
    connection = HTTPSConnection(HOST, timeout=15)
    previous = signal.signal(signal.SIGALRM, timeout)
    try:
        signal.setitimer(signal.ITIMER_REAL, 15)
        connection.request("GET", path, headers={"User-Agent": "Gelt-Offline-Research/1.0"})
        response = connection.getresponse()
        body = response.read(262145)
        if len(body) > 262144:
            raise ValueError("oversized candle page")
        return response.status, response.getheader("Retry-After"), body
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, previous)
        connection.close()


def get(product, query):
    deadline = time.monotonic() + 90
    for attempt in range(4):
        status = header = message = None
        transient = True
        try:
            status, header, body = request(product, query)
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
                detail = json.loads(body).get("message")
                if detail in ("User-Agent header is required.", "Too many requests", "NotFound"):
                    message = detail
            except (ValueError, AttributeError):
                pass
        delay = max(2**attempt + random.random(), retry_after(header))
        retry = transient and attempt < 3 and time.monotonic() + delay + 15 <= deadline
        print(json.dumps(dict(product=product, failure=failure, status=status,
                              body={"message": message}, attempt=attempt+1, retry=retry)), file=sys.stderr)
        if not retry:
            raise RuntimeError("Coinbase candle request failed")
        time.sleep(delay)


def stamp(seconds):
    return datetime.fromtimestamp(seconds, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def bars(symbol, frame, start, end):
    """Aligned UTC datetimes, exclusive end. Missing buckets remain gaps for lake.audit."""
    product, step = PRODUCTS[symbol], SECONDS[frame]
    for t in (start, end):
        if t.tzinfo != timezone.utc or t.microsecond or t.timestamp() % step:
            raise ValueError("unaligned UTC boundary")
    cursor, stop = int(start.timestamp()), int(end.timestamp())
    if not 0 < stop - cursor <= 1000 * 300 * step:
        raise ValueError("invalid candle range")
    while cursor < stop:
        limit = min(stop, cursor + 300 * step)
        time.sleep(0.36)
        page = get(product, dict(start=stamp(cursor), end=stamp(limit-step), granularity=step))
        if not isinstance(page, list) or len(page) > 300:
            raise ValueError("invalid candle page")
        previous = limit
        rows = []
        for candle in page:
            if not isinstance(candle, list) or len(candle) != 6:
                raise ValueError("invalid candle shape")
            ts, low, high, opening, close, volume = candle
            if type(ts) is not int or ts % step or ts >= previous:
                raise ValueError("unordered or misaligned candle")
            previous = ts
            if (not all(type(x) in (int, float) and math.isfinite(x) for x in candle[1:])
                    or not 0 < low <= min(opening, close) <= max(opening, close) <= high
                    or volume < 0):
                raise ValueError("invalid OHLCV")
            # Exchange may include earlier buckets. Never fill gaps with those.
            if ts >= cursor:
                rows.append(dict(t=stamp(ts), o=opening, h=high, l=low, c=close, v=volume))
        yield from reversed(rows)
        cursor = limit
