# Educational guide: understanding the coverage of fictional observations

**Scope:** Static, human-facing teaching material. Every municipality, place, source, record, date and count below is invented. Nothing describes actual municipal records, financial data, providers or Gelt behavior. No execution or live activity is authorized.

## What does a record cover?

Coverage describes which intended observations are represented. Before interpreting a count, identify the target scope, the actual observed scope, and any evidence about what was not recorded.

- **Complete coverage of a defined scope:** All intended observation segments are represented. This does not establish that individual measurements are error-free or that a broader population was covered.
- **Partial coverage:** Some intended segments are unavailable. Report the observed portion and identify the gap; do not assume the unobserved portion is zero or behaves like the observed portion.
- **Sampled coverage:** A specified subset was selected for observation. An observed sample result describes that sample. A selection rule alone does not establish representativeness or justify extrapolation.
- **Unknown coverage:** The intended set or actual inclusion is not sufficiently documented to establish completeness or a coverage fraction.

Coverage of observation segments is not the same as the fraction of all events or people represented. A recorded zero in a covered segment and an unrecorded segment have different meanings.

## Six independent fictional examples

The municipality of Saffron Quay and all source labels below are fictional. Each example is a separate teaching case, not a component of an aggregate dataset. Observation periods are local calendar labels, not inferred time-zone settings. The classifications in this guide apply only to the supplied fictional scopes.

### V01 — Complete coverage of a defined set of sessions

- Record V01-A: Civic Help Desk Session Summary (CHD) v1, 2026-02-03; desk requests.
- Target: Morning and afternoon desk sessions on the stated date.
- Evidence K01: The source records 11 morning requests and 17 afternoon requests. Both sessions are the entire defined target; no request is assigned to both.

**Coverage:** COMPLETE for the specified two sessions.

**Supported reading:** Both intended segments, 2 of 2, are represented. The source records 28 requests within the defined scope.

**Limit:** Coverage is not an independent accuracy check, a distinct-person count or evidence about other dates.

### V02 — Partial coverage caused by an unavailable log

- Record V02-A: Community Repair Desk Daily Log (CRD) v1, 2026-03-09; repair-intake events.
- Target: The day's three intake sessions (morning, midday, afternoon).
- Evidence K02: Morning records 7 events; the midday log is unavailable; afternoon records 9 events. Sessions do not overlap and count events consistently.

**Coverage:** PARTIAL; 2 of the 3 intended session logs are represented.

**Supported reading:** There are 16 recorded events across the two covered sessions. The complete day's event count is NOT_AVAILABLE.

**Limit:** Neither zero midday events nor an estimate from the other sessions is supported. Two of three session logs does not mean two-thirds of all events were observed.

### V03 — Convenience sample: observed subset is not the population

- Record V03-A: Art Workshop Feedback Summary (AWF) v1, 2026-04-11; participants reporting that instructions were clear.
- Target: All 40 fictional workshop participants.
- Evidence K03: A facilitator received voluntary responses from 10 distinct participants; 8 of those respondents reported clear instructions. The other 30 participants did not respond.

**Coverage:** SAMPLED through voluntary response; 10 of 40 participants responded.

**Supported reading:** Eight of the ten respondents reported clear instructions. The response count is known; opinions of nonrespondents are not.

**Limit:** Response coverage is 10 of 40, but that does not establish that the respondents represent all participants. No count of satisfied participants across all 40 is inferred.

### V04 — Planned systematic subset: sampling is not completeness

- Record V04-A: Garden Activity Desk Observation Sheet (GAD) v1, May 2026; assistance requests.
- Target: 12 numbered scheduled activity sessions.
- Evidence K04: Before observation, every third session was designated: sessions 3, 6, 9 and 12. Those four sessions recorded 2, 5, 1 and 4 requests respectively. Other sessions were not observed.

**Coverage:** SAMPLED by a documented selection rule; 4 of 12 sessions observed.

**Supported reading:** The four selected sessions contain 12 recorded requests. The selection rule and observed session count are explicit.

**Limit:** The rule does not establish that the selected sessions represent the remaining eight. Multiplying the sample count by three would not be a verified monthly total.

### V05 — Complete within one site, incomplete evidence of a wider scope

- Record V05-A: Neighborhood Reading Corner Register (NRC) v1, June 2026; reading-corner visits.
- Target: Compare complete coverage of Harbor Corner with coverage of all three fictional reading corners.
- Evidence K05: Harbor Corner records every designated opening session and reports 56 visits. There are two other corners, but their registers were not included.

**Coverage:** COMPLETE for Harbor Corner's designated sessions; PARTIAL for the supplied three-corner evidence.

**Supported reading:** The supplied figure is 56 recorded Harbor Corner visits. Only one of the three sites provides a register.

**Limit:** No municipality-wide visit count follows. One of three sites is not necessarily one-third of all visits, and Harbor Corner's count cannot simply be multiplied by three.

### V06 — Unknown denominator: recorded count without coverage proof

- Record V06-A: Plaza Welcome Tally (PWT) v1, July 2026; welcome-desk visits.
- Target: The month's intended welcome-desk service observation segments.
- Evidence K06: The tally reports 42 recorded visits but does not state which segments were observed or how many segments were intended.

**Coverage:** UNKNOWN; neither the observation list nor the intended segment count is supplied.

**Supported reading:** The source reports 42 recorded visits. Coverage is not established.

**Limit:** No coverage fraction or complete monthly total can be verified. The count alone cannot establish which days or sessions are missing, whether any are missing, or what happened during them.

## Fixed static review checks

These checks evaluate the written teaching examples against their fictional evidence. They are not software tests or human assessment results.

| Check | Evidence | Acceptance criterion |
|---|---|---|
| C01 | V01 / K01 | Complete only for both defined sessions; 11 + 17 = 28 requests; does not assert measurement accuracy or a distinct-person count. |
| C02 | V02 / K02 | Partial 2 of 3 session logs; 7 + 9 = 16 recorded events; complete total unavailable; no missing-to-zero or event-coverage inference. |
| C03 | V03 / K03 | 10 of 40 voluntary respondents, 8 of 10 reporting clear instructions; no inference of representativeness or extrapolated population count. |
| C04 | V04 / K04 | Four stated sessions out of 12; 2 + 5 + 1 + 4 = 12 observed requests; no extrapolation from selection rule alone. |
| C05 | V05 / K05 | Complete for Harbor Corner only; 56 visits, one of three sites represented, no municipality-wide count or assumed event fraction. |
| C06 | V06 / K06 | Reports 42 recorded visits without inventing denominator, coverage classification other than UNKNOWN, or complete monthly total. |
| C07 | All six | Each case states source/version, target, evidence, coverage, supported reading and limitation; no cross-example total. |
| C08 | Entire guide | Fictional scope explicit; no real data, unsupported operational inference, human comprehension or accessibility claim. |

**Review limits:** Human comprehension, mobile rendering and assistive-technology compatibility are NOT_EVALUATED.
