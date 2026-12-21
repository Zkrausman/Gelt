"""Offline corpus registry. A claim link records an upstream result only."""
import json
import re
import sqlite3
from abc import ABC, abstractmethod
from collections import Counter
from dataclasses import dataclass
from datetime import datetime
from urllib.parse import urlsplit

from research.datalake.lake import UTC, digest, encode, parse, stamp

STAGES = ("discovered", "screened", "extracted", "compiled", "qualified",
          "rejected", "not_representable")
TAGS = frozenset("daily_clock signed_position joint_weights ma_pair rsi14 log_ma_spread "
                 "cash_yield intrabar_stop hourly_clock multi_asset futures_leverage".split())


@dataclass(frozen=True)
class PacketResult:
    status: str
    packet: dict | None = None


class ExtractorAdapter(ABC):
    @abstractmethod
    def extract(self, paper: dict) -> PacketResult:
        """Return an intake packet or an explicit disposition."""


class NullOfflineAdapter(ExtractorAdapter):
    def extract(self, paper):
        # Deliberately conservative. No performance objectives in instructions.
        if re.search(r"sharpe|returns?", str(paper.get("prompt", "")), re.I):
            raise ValueError("performance target forbidden")
        return PacketResult("QUEUED_FOR_CLOUD_AGENT")


def fingerprints(packet):
    """Exact identity and a window-free family hint (never a merge key)."""
    p = packet.get("packet", packet)
    if isinstance(p.get("feature"), dict) and "cadence" in p:
        if (p["entry"]["signal"], p["exit"]["signal"]) != ("BUY", "SELL"):
            raise ValueError("unsupported intake position")
        p = dict(symbol=p["symbol"], timeframe=p["cadence"], position="LONG",
                 kind=p["feature"]["name"], n=p["feature"]["lookback_bars"], m=0)
    common = (p["symbol"].strip().upper(), p["timeframe"].strip().lower(),
              p["position"].strip().upper())
    signals = p["signals"] if "signals" in p else [p]
    if not signals or not all(common):
        raise ValueError("incomplete strategy")
    parts = []
    for signal in signals:
        kind = signal["kind"].strip().lower()
        windows = ((signal["fast"], signal["slow"]) if "fast" in signal
                   else (signal["n"], signal["m"]))
        if not kind or any(type(w) is not int or w < 0 for w in windows):
            raise ValueError("invalid kind or inexact window")
        parts.append((kind, *windows))
    parts.sort()
    return digest(encode((*common, parts))), digest(encode((*common, [s[0] for s in parts])))


def arxiv_id(url):
    target = urlsplit(url)
    if target.hostname in ("arxiv.org", "www.arxiv.org", "export.arxiv.org"):
        match = re.fullmatch(r"/(?:abs|pdf)/([0-9]{4}\.[0-9]{4,5}|[\w.-]+/\d{7})"
                             r"(?:v\d+)?(?:\.pdf)?/?", target.path, re.I)
        if match:
            return match[1].lower()


def now():
    return stamp(datetime.now(UTC))


def open_db(path):
    db = sqlite3.connect(path)
    db.row_factory = sqlite3.Row
    db.execute("PRAGMA foreign_keys=ON")
    db.execute("PRAGMA recursive_triggers=ON")
    if db.execute("PRAGMA user_version").fetchone()[0] not in (0, 1):
        db.close()
        raise ValueError("unsupported corpus version")
    db.execute("PRAGMA journal_mode=WAL")
    db.executescript(f"""
    BEGIN IMMEDIATE;
    CREATE TABLE IF NOT EXISTS papers (
        paper_id TEXT PRIMARY KEY NOT NULL, canonical_url TEXT NOT NULL,
        doi TEXT, arxiv_id TEXT, title TEXT NOT NULL, content_sha256 TEXT,
        published_utc TEXT, stage TEXT NOT NULL CHECK(stage IN {STAGES}),
        blocker_tags_json TEXT NOT NULL DEFAULT '[]', trace_sha256 TEXT,
        claim_check TEXT, structural_fp TEXT, duplicate_of TEXT REFERENCES papers,
        discovered_utc TEXT NOT NULL, updated_utc TEXT NOT NULL, last_error_class TEXT
    );
    CREATE TABLE IF NOT EXISTS stage_events (
        event_id INTEGER PRIMARY KEY, paper_id TEXT NOT NULL REFERENCES papers,
        from_stage TEXT, to_stage TEXT NOT NULL, at_utc TEXT NOT NULL
    );
    CREATE TRIGGER IF NOT EXISTS initial_stage AFTER INSERT ON papers BEGIN
        SELECT RAISE(ABORT, 'invalid initial stage') WHERE NEW.stage <> 'discovered';
        INSERT INTO stage_events VALUES(NULL, NEW.paper_id, NULL, NEW.stage, NEW.updated_utc);
    END;
    CREATE TRIGGER IF NOT EXISTS transition AFTER UPDATE OF stage ON papers BEGIN
        SELECT RAISE(ABORT, 'invalid stage transition') WHERE NOT (
            (OLD.stage, NEW.stage) IN (('discovered','screened'), ('screened','extracted'),
                ('extracted','compiled'), ('compiled','qualified'))
            OR (OLD.stage IN {STAGES[:4]} AND NEW.stage IN ('rejected','not_representable'))
        );
        INSERT INTO stage_events VALUES(NULL, NEW.paper_id, OLD.stage, NEW.stage, NEW.updated_utc);
    END;
    CREATE TRIGGER IF NOT EXISTS no_rewrite BEFORE UPDATE ON stage_events BEGIN
        SELECT RAISE(ABORT, 'immutable audit');
    END;
    CREATE TRIGGER IF NOT EXISTS no_delete BEFORE DELETE ON stage_events BEGIN
        SELECT RAISE(ABORT, 'immutable audit');
    END;
    PRAGMA user_version=1;
    COMMIT;
    """)
    return db


def canonical_url(url):
    aid = arxiv_id(url)
    return "https://arxiv.org/abs/" + aid if aid else url.split("#")[0]


def discover(db, url, title, *, doi=None, content_sha256=None, published_utc=None):
    url, title = url.strip(), title.strip()
    if not title or not urlsplit(url).hostname or urlsplit(url).scheme not in ("http", "https"):
        raise ValueError("invalid source")
    if published_utc is not None:
        if not re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|\+00:00)", published_utc):
            raise ValueError("expected UTC RFC3339")
        published_utc = stamp(parse(published_utc))
    if content_sha256 is not None and not re.fullmatch("[0-9a-f]{64}", content_sha256):
        raise ValueError("invalid content digest")
    aid = arxiv_id(url)
    canonical = canonical_url(url)
    doi = re.sub(r"^(?:doi:\s*|https?://(?:dx\.)?doi.org/)", "", (doi or "").strip().lower())
    key = digest(encode([url, content_sha256]))
    at = now()
    with db:
        db.execute("""INSERT INTO papers
            (paper_id, canonical_url, doi, arxiv_id, title, content_sha256,
             published_utc, stage, discovered_utc, updated_utc)
            VALUES(?,?,?,?,?,?,?,'discovered',?,?) ON CONFLICT(paper_id) DO UPDATE
            SET doi=excluded.doi, updated_utc=excluded.updated_utc
            WHERE papers.doi IS NULL AND excluded.doi IS NOT NULL""",
                   (key, canonical, doi or None, aid, title, content_sha256, published_utc, at, at))
    return key


def advance(db, key, stage, *, blockers=(), packet=None, trace_line=None):
    """Link the exact JSONL record bytes without rerunning the claim checker."""
    tags = sorted({re.sub(r"[-\s]+", "_", tag.strip().lower()) for tag in blockers})
    if not set(tags) <= TAGS:
        raise ValueError("unknown blocker")
    trace = claim = error = None
    if trace_line is not None:
        row = json.loads(trace_line)
        trace, claim = digest(trace_line), row["claim_check_result"]["result"]
        if claim not in ("MATCH", "MISMATCH", "UNVERIFIABLE"):
            raise ValueError("unknown claim disposition")
        upstream = row.get("compiler_or_verifier_error")
        if upstream:
            error = upstream if upstream in ("compiler_error", "verification_error",
                                             "extractor_error") else "upstream_error"
        linked = (row.get("final_output_or_not_representable") or {})
        source = db.execute("SELECT canonical_url, content_sha256 FROM papers WHERE paper_id=?",
                            (key,)).fetchone()
        if source is None:
            raise KeyError(key)
        for metadata in (row, linked, linked.get("packet") if isinstance(linked, dict) else None):
            if not isinstance(metadata, dict):
                continue
            url, sha = metadata.get("source_url"), metadata.get("pdf_sha256")
            if url is not None and (not isinstance(url, str) or canonical_url(url.strip()) != source[0]):
                raise ValueError("trace source mismatch: URL")
            if sha is not None and source[1] is not None and sha != source[1]:
                raise ValueError("trace source mismatch: content")
        if isinstance(linked, dict) and "packet" in linked:
            if packet is not None and packet.get("packet", packet) != linked["packet"]:
                raise ValueError("trace packet mismatch")
            packet = linked["packet"]
    fp = fingerprints(packet)[0] if packet is not None else None
    with db:
        changed = db.execute("""UPDATE papers SET stage=?, updated_utc=?, blocker_tags_json=?,
            trace_sha256=coalesce(?, trace_sha256), claim_check=coalesce(?, claim_check),
            structural_fp=coalesce(?, structural_fp), last_error_class=? WHERE paper_id=?""",
                             (stage, now(), json.dumps(tags), trace, claim, fp, error, key))
        if not changed.rowcount:
            raise KeyError(key)


def dedupe(db):
    """Join transitive exact matches, retaining the earliest inserted source."""
    with db:
        db.execute("BEGIN IMMEDIATE")
        parents, seen = {}, {}

        def root(key):
            while parents[key] != key:
                parents[key] = parents[parents[key]]
                key = parents[key]
            return key

        rows = db.execute("""SELECT rowid, paper_id, duplicate_of, canonical_url, doi,
            arxiv_id, content_sha256, structural_fp FROM papers ORDER BY rowid""").fetchall()
        ids = {}
        for row in rows:
            index = row[0]
            ids[index] = row["paper_id"]
            parents[index] = index
            for field, value in enumerate(row[3:]):
                if value:
                    a, b = root(index), root(seen.setdefault((field, value), index))
                    parents[max(a, b)] = min(a, b)
        for row in rows:
            first = root(row[0])
            target = ids[first] if first != row[0] else None
            if target != row["duplicate_of"]:
                db.execute("UPDATE papers SET duplicate_of=?, updated_utc=? WHERE paper_id=?",
                           (target, now(), row["paper_id"]))


def funnel(db):
    counts = dict.fromkeys(STAGES, 0)
    blockers = Counter()
    duplicates = 0
    for stage, tags, duplicate in db.execute("SELECT stage, blocker_tags_json, duplicate_of FROM papers"):
        counts[stage] += 1
        blockers.update(json.loads(tags))
        duplicates += duplicate is not None
    return dict(schema="gelt.research.funnel.v1", stage_counts=counts,
                total_count=sum(counts.values()), duplicate_count=duplicates,
                top_blockers=[dict(tag=k, count=v) for k, v in
                              sorted(blockers.items(), key=lambda x: (-x[1], x[0]))],
                paid_llm_cost_usd="0")
