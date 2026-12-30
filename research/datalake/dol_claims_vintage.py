"""Offline, synthetic DOL weekly first prints and the fixed dual-claims veto."""
from datetime import timedelta

from research.datalake.vintage_cftc import CUTOFF, calendar_date, require, utc
from research.factory.ledger import decode

CUTOFF_TEXT = CUTOFF.strftime("%Y-%m-%dT%H:%M:%SZ")
WEEK = timedelta(weeks=1)


def _first_print(entry, published):
    require(type(entry) is dict and entry.keys() == {
        "week_ending", "release_kind", "vintage_utc", "claims"}
        and entry["release_kind"] == "first_print"
        and utc(entry["vintage_utc"]) == published, "expected first print at publication")
    count = entry["claims"]
    require(type(count) is int and 0 <= count < 10**18, "invalid claims count")
    return calendar_date(entry["week_ending"]), count


def _validate(bundle):
    require(type(bundle) is dict and bundle.keys() == {
        "schema", "evidence", "cutoff_utc", "holdout_materialized", "releases"}
        and bundle["schema"] == "gelt.dol.claims.vintage.v1"
        and bundle["evidence"] == "SYNTHETIC"
        and bundle["cutoff_utc"] == CUTOFF_TEXT and bundle["holdout_materialized"] is False
        and type(bundle["releases"]) is list and bundle["releases"], "invalid claims bundle")
    releases = []
    previous_week = None
    for row in bundle["releases"]:
        require(type(row) is dict and row.keys() == {"published_utc", "initial", "continuing"},
                "paired weekly publication required")
        published = utc(row["published_utc"])
        initial_week, initial = _first_print(row["initial"], published)
        continuing_week, continuing = _first_print(row["continuing"], published)
        # Identify a release by its observation weeks, even when publication shifts.
        require(initial_week.weekday() == 5 and initial_week - continuing_week == WEEK
                and 0 < (published.date() - initial_week).days < 7, "invalid observation weeks")
        require(previous_week is None or (initial_week - previous_week == WEEK
                and published > releases[-1][0]), "weekly gap or duplicate publication")
        releases.append((published, row["published_utc"], initial, continuing))
        previous_week = initial_week
    return releases


def _above(counts):
    if len(counts) < 13:
        return None
    return 13 * sum(counts[-4:]) > 4 * sum(counts[-13:])


def evaluate(bundle, *, as_of_utc=None):
    """Validate the full stream, then evaluate only publications before the decision."""
    end = CUTOFF if as_of_utc is None else utc(as_of_utc)
    initial, continuing = [], []
    readings, starts = [], []
    previous_dual = False
    for published, stamp, first, ongoing in _validate(bundle):
        if published >= end:
            break
        initial.append(first)
        continuing.append(ongoing)
        initial_above, continuing_above = _above(initial), _above(continuing)
        dual = initial_above is True and continuing_above is True
        veto = dual and previous_dual
        if veto and not readings[-1]["veto"]:
            starts.append(stamp)
        readings.append(dict(published_utc=stamp, initial_above=initial_above,
                             continuing_above=continuing_above, veto=veto))
        previous_dual = dual
    return dict(schema="gelt.dol.claims.veto.v1", evidence="SYNTHETIC",
                tier3_locked=True, holdout_materialized=False, status="NOT_QUALIFIED",
                route="ROUTE_SHADOW_ONLY", cutoff_utc=CUTOFF_TEXT,
                as_of_exclusive_utc=as_of_utc or CUTOFF_TEXT, readings=readings,
                episode_releases_utc=starts, veto_episode_count=len(starts),
                has_2022_episode=any(stamp.startswith("2022-") for stamp in starts))


def evaluate_json(raw, *, as_of_utc=None):
    """Accept UTF-8 bytes without losing duplicate keys to dictionary conversion."""
    require(type(raw) is bytes, "expected JSON bytes")
    return evaluate(decode(raw), as_of_utc=as_of_utc)
