# Educational guide: interpreting rates and their denominators

**Scope:** Static human-facing teaching material. Every municipality, source, observation, period and value below is invented. Nothing represents real municipal records, financial data, providers or Gelt behavior. No execution or live activity is authorized.

## A rate is not just a count

A count describes the number of recorded events or entities in a stated scope. A rate or proportion relates a numerator to a denominator; the denominator must identify what is being counted or measured and over which scope. For example, visits per open hour and the proportion of respondents who selected an answer are different quantities.

A valid calculation requires a compatible numerator and denominator, matching scope, and a known positive denominator. Zero recorded events with a positive denominator can yield a zero rate; an unavailable or zero denominator does not support the same conclusion. Comparisons require compatible definitions, units and observation scope. A rate can describe the supplied records without establishing cause, quality or future outcomes.

## Six independent fictional cases

The municipality of Birchglass and all source labels below are fictional. Each case is self-contained; no observations from separate cases are combined.

### R01 — Count versus rate: visits per open hour

- Record R01-A: Reading Nook Daily Summary (RND), v1, 2026-02-04; 24 recorded entrance visits during four recorded public opening hours.
- Evidence D01: The visits and opening hours refer to the same four-hour scope. Repeat entrances count as separate visits.

**Supported reading:** The count is 24 visits. The average count per open hour is 24 ÷ 4 = 6 visits per open hour.

**Limit:** This does not establish six visits in every hour, six distinct people per hour, or the rate outside the recorded hours.

### R02 — Comparable rates with different denominators

- Record R02-A: Civic Help Desk Session Log (CHD), v1, 2026-03-12; East Desk, 18 requests during 3 open hours.
- Record R02-B: CHD v1, same date; West Desk, 24 requests during 6 open hours.
- Evidence D02: Both desks count incoming requests using the same definition, divide by recorded public opening hours, and record all opening hours in their stated scopes.

**Supported reading:** East recorded 18 ÷ 3 = 6 requests per open hour; West recorded 24 ÷ 6 = 4 requests per open hour. West has the larger recorded count, while East has the larger recorded rate in these scopes.

**Limit:** These are descriptive comparisons of the fictional observations. They establish neither service quality, cause, staffing suitability nor a future rate.

### R03 — Same percent symbol, different denominators

- Record R03-A: Workshop Feedback Summary (WFS), v1, April 2026; 15 of 20 distinct respondents said the workshop instructions were clear.
- Record R03-B: Workshop Task Sheet (WTS), v1, April 2026; 12 of 20 assigned tasks were marked complete.
- Evidence D03: R03-A divides respondent counts by respondents; R03-B divides task counts by tasks. The source does not link individual respondents to task completions.

**Supported reading:** R03-A reports 15 ÷ 20 = 75% of respondents; R03-B reports 12 ÷ 20 = 60% of assigned tasks. The denominators refer to different entities, so the percentages do not measure the same outcome.

**Limit:** Do not interpret the difference as a comparison of participant satisfaction or task completion between groups, or combine the two into one percentage.

### R04 — Unavailable denominator: a count alone does not establish a rate

- Record R04-A: Park Information Kiosk Note (PIK), v1, 2026-05-09; 32 recorded information requests.
- Record R04-B: PIK v1, same date and kiosk scope; opening duration: MISSING.
- Evidence D04: The requested measure is requests per open hour; no numeric opening duration is supplied.

**Supported reading:** The recorded count is 32 requests. Requests per open hour are NOT_AVAILABLE because the denominator is unavailable.

**Limit:** Do not assume a duration, substitute zero, or report the count of 32 as a rate.

### R05 — Zero numerator versus zero denominator

- Record R05-A: Community Room Opening Register (CRO), v1, 2026-06-15; 0 recorded entrance visits in 2 public opening hours.
- Record R05-B: CRO v1, 2026-06-16; room closed throughout the day, 0 recorded entrance visits and 0 public opening hours.
- Evidence D05: The measure requested for each date is recorded entrance visits per public opening hour. Both sets of values are numeric and cover their stated dates.

**Supported reading:** On June 15, 0 ÷ 2 = 0 visits per open hour. On June 16, 0 ÷ 0 is undefined; the rate is NOT_APPLICABLE because there were no open hours.

**Limit:** Zero visits is a recorded numeric count on both dates, but only the positive-duration observation supports a zero rate. The undefined rate is not another recorded zero rate.

### R06 — Combining compatible rates requires the underlying scopes

- Record R06-A: Community Service Counter Register (CSC), v1, 2026-07-13 morning; 10 service contacts during 2 open hours.
- Record R06-B: CSC v1, same date, afternoon; 12 service contacts during 6 open hours.
- Evidence D06: The two sessions are disjoint, cover the full defined two-session scope, and use identical contact and open-hour definitions. No contact or opening interval is counted twice.

**Supported reading:** Morning: 10 ÷ 2 = 5 contacts per open hour. Afternoon: 12 ÷ 6 = 2 contacts per open hour. For the specified combined scope, the rate is (10 + 12) ÷ (2 + 6) = 22 ÷ 8 = 2.75 contacts per open hour.

**Limit:** The arithmetic mean of the two session rates, (5 + 2) ÷ 2 = 3.5, gives each session equal weight and is not the combined contact-per-hour rate. The combined result is not a distinct-person count and does not imply a constant hourly rate.

## Fixed static review checks

These criteria review the written fictional evidence, not software, actual data or human assessment results.

| Check | Evidence | Acceptance criterion |
|---|---|---|
| C01 | R01 / D01 | Distinguishes 24 visits from 6 visits per open hour; no uniform hourly or distinct-person inference. |
| C02 | R02 / D02 | Calculates East 6 and West 4 requests per open hour; distinguishes count comparison from rate comparison, without quality or future claims. |
| C03 | R03 / D03 | Calculates 75% of respondents and 60% of tasks; identifies distinct denominators and rejects an unsupported same-outcome comparison. |
| C04 | R04 / D04 | Preserves 32 requests, marks rate NOT_AVAILABLE because opening duration is missing; invents no denominator. |
| C05 | R05 / D05 | Distinguishes 0 ÷ 2 = 0 from undefined 0 ÷ 0; does not treat NOT_APPLICABLE as an observed zero rate. |
| C06 | R06 / D06 | Calculates 5 and 2; uses disjoint compatible count/hour totals to obtain 22 ÷ 8 = 2.75; distinguishes from equal-session mean of 3.5. |
| C07 | All six | Each case identifies source/version, exact record IDs, scope, numerator and denominator or missing denominator, evidence, supported reading and limit; no cross-case aggregation. |
| C08 | Entire guide | Fictional scope explicit; no unsupported comparison, personalized advice, operational behavior, human comprehension or accessibility claim. |

**Review limits:** Human comprehension, mobile rendering and assistive-technology compatibility are NOT_EVALUATED.
