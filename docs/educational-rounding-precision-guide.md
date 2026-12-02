# Educational guide: reading rounded values and displayed precision

**Scope:** Static human-facing teaching material. Every municipality, source, observation, measurement and displayed value below is invented. No actual municipal records, financial data, provider behavior or Gelt behavior is represented. No execution or live activity is authorized.

## What does a displayed digit establish?

A recorded value is the number retained by the fictional source. A displayed value is the presentation of that number, which may be rounded or formatted. Neither necessarily establishes the exact physical quantity, the measurement instrument's accuracy or a documented error bound.

Rounding replaces a number with a nearby value at a stated decimal place according to a stated rule. Formatting can also change how many digits are shown without changing the numeric value. Trailing zeroes, a unit conversion or extra calculator digits do not independently establish additional measurement precision.

In the independent examples below, all quantities are nonnegative. When explicitly stated, **round half up to one decimal place** means select the nearest tenth, with an exact halfway value rounded toward the larger tenth. **Round half to even** selects the nearest tenth with an even final digit at an exact halfway value. These are example-specific declared conventions, not defaults attributed to any actual system.

## Six independent fictional examples

The municipality of Ambercove and all sources below are fictional. Each case is self-contained; the observations are not a combined dataset.

### P01 — A recorded value and its rounded display

- Record P01-A: Community Hall Visit Duration Note (CHD), v1, 2026-02-03; recorded duration 12.34 minutes.
- Display P01-D: CHD v1, same observation; 12.3 minutes.
- Evidence F01: The display rounds the retained recorded duration to the nearest tenth, half up.

**Supported reading:** The source retained 12.34 minutes and presents 12.3 minutes. Both refer to one observation; the display has fewer decimal places than the retained representation.

**Limit:** The retained value does not itself establish that the actual duration was known accurately to one-hundredth of a minute. The displayed number is not a second measurement.

### P02 — Only a rounded value is supplied

- Record P02-A: Reading Room Temperature Summary (RRT), v1, 2026-03-10; displayed 18.6 °C.
- Evidence F02: The source states it rounds a nonnegative recorded decimal temperature to the nearest tenth, half up. The unrounded recorded value is not supplied.

**Supported reading:** The display is compatible with a retained value at least 18.55 °C and less than 18.65 °C under the stated rule. The original recorded number cannot be recovered uniquely.

**Limit:** The interval describes possible inputs to the documented rounding rule, not a measurement error bound or a claim about the exact physical temperature. Do not reconstruct 18.60 °C as the known original.

### P03 — Rounded components and a rounded total can differ

- Record P03-A: Courtyard Opening Log (COL), v1, 2026-04-16; morning opening duration recorded as 2.44 hours, displayed as 2.4 hours.
- Record P03-B: COL v1, same date; afternoon opening duration recorded as 2.44 hours, displayed as 2.4 hours.
- Evidence F03: The two opening intervals are disjoint, use the same duration definition, and cover the defined combined scope. The source adds the retained numbers and then rounds the total to the nearest tenth, half up.

**Supported reading:** The retained total is 2.44 + 2.44 = 4.88 hours; the displayed total is 4.9 hours. Adding the displayed components instead gives 2.4 + 2.4 = 4.8 hours.

**Limit:** The difference between 4.9 and 4.8 is consistent with the documented rounding sequence, not proof of erroneous or missing records. It is not evidence that other totals may combine incompatible or overlapping quantities.

### P04 — A calculated rate from rounded inputs

- Record P04-A: Visitor Desk Display (VDD), v1, 2026-05-14; displayed average walking-route distance 12.4 metres per completed route segment.
- Record P04-B: VDD v1, same set of completed route segments; displayed average duration 3.1 seconds per completed route segment.
- Evidence F04: Both averages use the same set of segments with a positive recorded total duration. The two positive input averages are rounded to the nearest tenth, half up; the unrounded values are not supplied. The requested derived quantity is total recorded distance divided by total recorded duration for that set, not an average of individual segment speeds.

**Supported reading:** Dividing the displayed averages yields 12.4 ÷ 3.1 = 4 metres per second from the displayed inputs. Because both averages describe the same number of segments, their unrounded ratio would equal the total-distance/total-duration ratio for those segments, but the unrounded averages are unavailable.

**Limit:** Four is a calculation using rounded displays, not an established exact ratio of the retained underlying values. Writing 4.000000 does not recover additional information or establish the speed of every segment.

### P05 — A tie rule changes a displayed result

- Record P05-A: Community Workshop Timing Note (CWT), v1, 2026-06-08; one retained setup duration of 2.25 hours.
- Display P05-D1: Same record, nearest tenth with half-up rule; 2.3 hours.
- Display P05-D2: Same record, nearest tenth with half-to-even rule; 2.2 hours.
- Evidence F05: Both displays explicitly identify their different fictional rounding rules.

**Supported reading:** The retained value is exactly halfway between 2.2 and 2.3. The stated rules yield their respective displays, without any change to the retained number.

**Limit:** The display difference is not a documented revision or a second measured duration. Without a declared tie rule, the reader cannot assume which display convention a source intended.

### P06 — Extra digits and a unit conversion do not add measurement evidence

- Record P06-A: Meeting Room Dimension Note (MRD), v1, 2026-07-17; retained table width 2.0 metres. No instrument accuracy or error bound is supplied.
- Display P06-D1: Same retained value formatted as 2.00 metres.
- Display P06-D2: Same retained value expressed as 200 centimetres.
- Evidence F06: The formatter appends a zero in D1; the conversion in D2 uses 1 metre = 100 centimetres. No new measurement is taken.

**Supported reading:** The three presentations represent the same recorded numeric width in their respective units. The extra trailing zero and exact unit conversion do not establish an improved measurement.

**Limit:** The width is not newly known to the nearest centimetre merely because 200 centimetres is displayed. No physical accuracy or precision bound can be inferred from the formatting alone.

## Fixed static review checks

These criteria evaluate the written fictional evidence and arithmetic, not software, real measurements or human assessment results.

| Check | Evidence | Acceptance criterion |
|---|---|---|
| C01 | P01 / F01 | Distinguishes retained 12.34 from displayed 12.3 minutes; no inferred physical accuracy or second observation. |
| C02 | P02 / F02 | Applies declared half-up rule: compatible input interval includes 18.55 and excludes 18.65; no recovered exact input or physical error claim. |
| C03 | P03 / F03 | Compatible disjoint scope; retained sum 4.88 rounds to 4.9, sum of displays 4.8; no unsupported error or aggregation inference. |
| C04 | P04 / F04 | 12.4 ÷ 3.1 = 4 from rounded inputs; denominator scope explicitly compatible and positive; no extra exact ratio or constant segment speed claim. |
| C05 | P05 / F05 | Both stated tie rules applied correctly to 2.25; no inferred new measurement or revision. |
| C06 | P06 / F06 | 2.0 m, 2.00 m and 200 cm refer to the same recorded width; no new measurement accuracy or precision claim. |
| C07 | All six | Source/version, record identifiers, scope, rounding or formatting evidence, supported reading and limitation explicit; no cross-example total. |
| C08 | Entire guide | All examples fictional; no actual data, unsupported operational inference, human comprehension or accessibility claim. |

**Review limits:** Human comprehension, mobile rendering and assistive-technology compatibility remain NOT_EVALUATED.
