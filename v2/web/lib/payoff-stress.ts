import { OFFLINE_ANALYTICS_MAX_BYTES, OfflineAnalyticsError } from './backtest-risk';

export const M23_STRESS_REPORT_MAX_BYTES = 8 * OFFLINE_ANALYTICS_MAX_BYTES;

export type PayoffLimit = { Value: number; Unbounded: boolean };
export type BreakEvenRegion = { LowerSpot: number; UpperSpot: number; UpperUnbounded: boolean };
export type ExpirationPayoff = {
  MaxProfit: PayoffLimit;
  MaxLoss: PayoffLimit;
  BreakEvenRegions: BreakEvenRegion[];
};
export type M22StructureAnalysis = {
  NetModelValue: number;
  NetGreeks: { Delta: number; Gamma: number; Vega: number; Theta: number; Rho: number } | null;
  Expiration: ExpirationPayoff;
};

export type StressCoverage = { required_count: number; available_count: number; missing_position_ids: string[] };
export type StressGreeks = { delta: number; gamma: number; theta: number; vega: number; rho: number };
export type StressValuation = {
  model_value_status: 'complete' | 'unavailable';
  net_model_value: number | null;
  net_greeks: StressGreeks | null;
  value_coverage: StressCoverage;
  greeks_coverage: StressCoverage;
  issues: Array<{ position_id: string; metric: 'model_value' | 'greeks'; reason: string }>;
};
export type StressScenario = StressValuation & {
  spot_multiplier: number;
  volatility_shift: number;
  decay_days: number;
  spot: number;
  net_value_change: number | null;
};
export type M23StressReport = {
  data_basis: 'caller_supplied_unverified';
  underlying: string;
  as_of: string;
  reference_spot: number;
  position_count: number;
  iv_diagnostics: {
    skew: Array<{
      expiration: string;
      option_type: 'call' | 'put';
      distinct_strike_count: number;
      minimum_iv: number;
      median_iv: number;
      maximum_iv: number;
      slope_per_log_moneyness: number | null;
      status: 'available' | 'insufficient_strikes' | 'insufficient_moneyness_resolution';
    }>;
    term_structure: {
      points: Array<{
        expiration: string;
        days_to_expiration: number;
        observation_count: number;
        minimum_iv: number;
        median_iv: number;
        maximum_iv: number;
      }>;
      slope_per_year: number | null;
      status: 'available' | 'insufficient_expirations' | 'insufficient_time_resolution';
    };
  };
  reference: { spot: number; valuation: StressValuation };
  scenarios: StressScenario[];
};

const fail = (): never => { throw new OfflineAnalyticsError('invalid_report'); };
const isRecord = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value);
const finite = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value);
const exactKeys = (value: Record<string, unknown>, keys: readonly string[]) =>
  Object.keys(value).length === keys.length && Object.keys(value).every(key => keys.includes(key));

function compareUnicodeScalars(left: string, right: string): number {
  const a = Array.from(left, character => character.codePointAt(0)!);
  const b = Array.from(right, character => character.codePointAt(0)!);
  for (let index = 0; index < Math.min(a.length, b.length); index++) if (a[index] !== b[index]) return a[index] - b[index];
  return a.length - b.length;
}

function assertNoDuplicateJSONKeys(source: string): void {
  let index = 0;
  let values = 0;
  const invalid = (): never => { throw new OfflineAnalyticsError('invalid_json'); };
  const whitespace = () => { while (source[index] === ' ' || source[index] === '\t' || source[index] === '\n' || source[index] === '\r') index++; };
  function stringToken(): string {
    if (source[index] !== '"') return invalid();
    const start = index++;
    while (index < source.length) {
      const code = source.charCodeAt(index++);
      if (code === 0x22) {
        try { return JSON.parse(source.slice(start, index)) as string; } catch { return invalid(); }
      }
      if (code < 0x20) return invalid();
      if (code === 0x5c) {
        if (index >= source.length) return invalid();
        const escaped = source[index++];
        if (escaped === 'u') {
          if (!/^[0-9a-fA-F]{4}$/.test(source.slice(index, index + 4))) return invalid();
          index += 4;
        } else if (!'"\\/bfnrt'.includes(escaped)) return invalid();
      }
    }
    return invalid();
  }
  function value(depth: number): void {
    whitespace();
    if (depth > 24 || ++values > 1_000_000) return invalid();
    const token = source[index];
    if (token === '{') {
      index++;
      whitespace();
      if (source[index] === '}') { index++; return; }
      const keys = new Set<string>();
      while (true) {
        whitespace();
        const key = stringToken();
        if (keys.has(key)) return invalid();
        keys.add(key);
        whitespace();
        if (source[index++] !== ':') return invalid();
        value(depth + 1);
        whitespace();
        if (source[index] === '}') { index++; return; }
        if (source[index++] !== ',') return invalid();
      }
    }
    if (token === '[') {
      index++;
      whitespace();
      if (source[index] === ']') { index++; return; }
      while (true) {
        value(depth + 1);
        whitespace();
        if (source[index] === ']') { index++; return; }
        if (source[index++] !== ',') return invalid();
      }
    }
    if (token === '"') { stringToken(); return; }
    const start = index;
    while (index < source.length && !/[\s,\]}]/.test(source[index])) index++;
    if (!/^(?:true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?)$/.test(source.slice(start, index))) return invalid();
  }
  value(0);
  whitespace();
  if (index !== source.length) invalid();
}

function parseJSON(source: string, maximumBytes = OFFLINE_ANALYTICS_MAX_BYTES): unknown {
  if (source.length > maximumBytes || new TextEncoder().encode(source).byteLength > maximumBytes) {
    throw new OfflineAnalyticsError('too_large');
  }
  try {
    assertNoDuplicateJSONKeys(source);
    return JSON.parse(source) as unknown;
  } catch (error) {
    if (error instanceof OfflineAnalyticsError) throw error;
    throw new OfflineAnalyticsError('invalid_json');
  }
}

function timestampNanoseconds(value: unknown): bigint | null {
  if (typeof value !== 'string' || value.length > 40) return null;
  const match = /^(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d):(\d\d)(?:\.(\d{1,9}))?Z$/.exec(value);
  if (!match) return null;
  const [, yearText, monthText, dayText, hourText, minuteText, secondText, fraction = ''] = match;
  const year = Number(yearText), month = Number(monthText), day = Number(dayText);
  const hour = Number(hourText), minute = Number(minuteText), second = Number(secondText);
  const leapYear = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const daysInMonth = [31, leapYear ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  if (month < 1 || month > 12 || day < 1 || day > daysInMonth[month - 1] || hour > 23 || minute > 59 || second > 59) return null;
  const milliseconds = Date.parse(`${yearText}-${monthText}-${dayText}T${hourText}:${minuteText}:${secondText}Z`);
  if (!Number.isFinite(milliseconds)) return null;
  return BigInt(milliseconds) * 1_000_000n + BigInt(fraction.padEnd(9, '0'));
}

function validISODate(value: unknown): value is string {
  return timestampNanoseconds(value) !== null;
}

function parsePayoffLimit(value: unknown): PayoffLimit | null {
  if (!isRecord(value) || !exactKeys(value, ['Value', 'Unbounded']) || !finite(value.Value) || typeof value.Unbounded !== 'boolean') return null;
  return { Value: value.Value, Unbounded: value.Unbounded };
}

function parseExpirationPayoff(value: unknown): ExpirationPayoff | null {
  if (!isRecord(value) || !exactKeys(value, ['MaxProfit', 'MaxLoss', 'BreakEvenRegions'])) return null;
  const maxProfit = parsePayoffLimit(value.MaxProfit);
  const maxLoss = parsePayoffLimit(value.MaxLoss);
  if (!maxProfit || !maxLoss || !Array.isArray(value.BreakEvenRegions) || value.BreakEvenRegions.length > 20) return null;
  const regions: BreakEvenRegion[] = [];
  for (const item of value.BreakEvenRegions) {
    if (!isRecord(item) || !exactKeys(item, ['LowerSpot', 'UpperSpot', 'UpperUnbounded']) ||
        !finite(item.LowerSpot) || item.LowerSpot < 0 || !finite(item.UpperSpot) || item.UpperSpot < 0 ||
        typeof item.UpperUnbounded !== 'boolean' || (!item.UpperUnbounded && item.UpperSpot < item.LowerSpot)) return null;
    regions.push({ LowerSpot: item.LowerSpot, UpperSpot: item.UpperSpot, UpperUnbounded: item.UpperUnbounded });
  }
  return { MaxProfit: maxProfit, MaxLoss: maxLoss, BreakEvenRegions: regions };
}

export function parseM22PayoffOutput(source: string): { kind: 'payoff'; payoff: ExpirationPayoff } | { kind: 'analysis'; analysis: M22StructureAnalysis } {
  const value = parseJSON(source);
  if (!isRecord(value)) return fail();
  if (exactKeys(value, ['MaxProfit', 'MaxLoss', 'BreakEvenRegions'])) {
    const payoff = parseExpirationPayoff(value);
    if (!payoff) return fail();
    return { kind: 'payoff', payoff };
  }
  if (!exactKeys(value, ['NetModelValue', 'NetGreeks', 'Expiration']) || !finite(value.NetModelValue)) return fail();
  const expiration = parseExpirationPayoff(value.Expiration);
  if (!expiration) return fail();
  let netGreeks: M22StructureAnalysis['NetGreeks'] = null;
  if (value.NetGreeks !== null) {
    if (!isRecord(value.NetGreeks) || !exactKeys(value.NetGreeks, ['Delta', 'Gamma', 'Vega', 'Theta', 'Rho']) ||
        ![value.NetGreeks.Delta, value.NetGreeks.Gamma, value.NetGreeks.Vega, value.NetGreeks.Theta, value.NetGreeks.Rho].every(finite)) return fail();
    netGreeks = {
      Delta: value.NetGreeks.Delta as number, Gamma: value.NetGreeks.Gamma as number, Vega: value.NetGreeks.Vega as number,
      Theta: value.NetGreeks.Theta as number, Rho: value.NetGreeks.Rho as number,
    };
  }
  return { kind: 'analysis', analysis: { NetModelValue: value.NetModelValue, NetGreeks: netGreeks, Expiration: expiration } };
}

function parseCoverage(value: unknown, required: number): StressCoverage | null {
  if (!isRecord(value) || !exactKeys(value, ['required_count', 'available_count', 'missing_position_ids']) ||
      !Number.isSafeInteger(value.required_count) || value.required_count !== required ||
      !Number.isSafeInteger(value.available_count) || (value.available_count as number) < 0 || (value.available_count as number) > required ||
      !Array.isArray(value.missing_position_ids) || value.missing_position_ids.length !== required - (value.available_count as number) ||
      value.missing_position_ids.length > 200 || value.missing_position_ids.some(id => typeof id !== 'string' || id.length < 1 || id.length > 128)) return null;
  const missing = value.missing_position_ids as string[];
  for (let index = 1; index < missing.length; index++) if (compareUnicodeScalars(missing[index - 1], missing[index]) >= 0) return null;
  return { required_count: required, available_count: value.available_count as number, missing_position_ids: missing };
}

const stressReasons = new Set([
  'spot_outside_pricing_domain', 'volatility_outside_pricing_domain', 'time_outside_pricing_domain',
  'shock_beyond_expiration', 'greeks_undefined_at_expiration', 'model_unavailable',
]);

function parseValuation(value: unknown, required: number): StressValuation | null {
  const keys = ['model_value_status', 'net_model_value', 'net_greeks', 'value_coverage', 'greeks_coverage', 'issues'] as const;
  if (!isRecord(value) || !exactKeys(value, keys) || !['complete', 'unavailable'].includes(String(value.model_value_status)) ||
      !(value.net_model_value === null || finite(value.net_model_value))) return null;
  const valueCoverage = parseCoverage(value.value_coverage, required);
  const greeksCoverage = parseCoverage(value.greeks_coverage, required);
  if (!valueCoverage || !greeksCoverage || (value.model_value_status === 'complete') !== (valueCoverage.available_count === required) ||
      (value.net_model_value !== null) !== (valueCoverage.available_count === required)) return null;
  let netGreeks: StressGreeks | null = null;
  if (value.net_greeks !== null) {
    if (!isRecord(value.net_greeks) || !exactKeys(value.net_greeks, ['delta', 'gamma', 'theta', 'vega', 'rho']) ||
        ![value.net_greeks.delta, value.net_greeks.gamma, value.net_greeks.theta, value.net_greeks.vega, value.net_greeks.rho].every(finite)) return null;
    netGreeks = {
      delta: value.net_greeks.delta as number, gamma: value.net_greeks.gamma as number, theta: value.net_greeks.theta as number,
      vega: value.net_greeks.vega as number, rho: value.net_greeks.rho as number,
    };
  }
  if ((netGreeks !== null) !== (greeksCoverage.available_count === required) || !Array.isArray(value.issues) || value.issues.length > required * 2) return null;
  const issues: StressValuation['issues'] = [];
  const seenIssues = new Set<string>();
  for (const item of value.issues) {
    if (!isRecord(item) || !exactKeys(item, ['position_id', 'metric', 'reason']) || typeof item.position_id !== 'string' ||
        item.position_id.length < 1 || item.position_id.length > 128 || !['model_value', 'greeks'].includes(String(item.metric)) ||
        typeof item.reason !== 'string' || !stressReasons.has(item.reason)) return null;
    const issueKey = `${item.position_id}:${item.metric}`;
    if (seenIssues.has(issueKey)) return null;
    seenIssues.add(issueKey);
    issues.push({ position_id: item.position_id, metric: item.metric as 'model_value' | 'greeks', reason: item.reason });
  }
  for (const [metric, coverage] of [['model_value', valueCoverage], ['greeks', greeksCoverage]] as const) {
    const issueIDs = issues.filter(issue => issue.metric === metric).map(issue => issue.position_id).sort(compareUnicodeScalars);
    if (issueIDs.length !== coverage.missing_position_ids.length || issueIDs.some((id, index) => id !== coverage.missing_position_ids[index])) return null;
  }
  return {
    model_value_status: value.model_value_status as StressValuation['model_value_status'], net_model_value: value.net_model_value as number | null,
    net_greeks: netGreeks, value_coverage: valueCoverage, greeks_coverage: greeksCoverage, issues,
  };
}

function validIVStats(minimum: unknown, median: unknown, maximum: unknown): boolean {
  return finite(minimum) && finite(median) && finite(maximum) && minimum >= 0.01 && maximum <= 1 && minimum <= median && median <= maximum;
}

export function parseM23StressReport(source: string): M23StressReport {
  const value = parseJSON(source, M23_STRESS_REPORT_MAX_BYTES);
  const rootKeys = ['data_basis', 'underlying', 'as_of', 'reference_spot', 'position_count', 'iv_diagnostics', 'reference', 'scenarios'] as const;
  if (!isRecord(value) || !exactKeys(value, rootKeys) || value.data_basis !== 'caller_supplied_unverified' ||
      typeof value.underlying !== 'string' || value.underlying.length < 1 || value.underlying.length > 128 || !validISODate(value.as_of) ||
      !finite(value.reference_spot) || value.reference_spot < 0.01 || value.reference_spot > 1e6 ||
      !Number.isSafeInteger(value.position_count) || (value.position_count as number) < 1 || (value.position_count as number) > 200 ||
      !isRecord(value.reference) || !exactKeys(value.reference, ['spot', 'valuation']) || value.reference.spot !== value.reference_spot ||
      !Array.isArray(value.scenarios) || value.scenarios.length < 1 || value.scenarios.length > 729 || !isRecord(value.iv_diagnostics) ||
      !exactKeys(value.iv_diagnostics, ['skew', 'term_structure'])) return fail();
  const required = value.position_count as number;
  const referenceValuation = parseValuation(value.reference.valuation, required);
  if (!referenceValuation) return fail();

  if (!Array.isArray(value.iv_diagnostics.skew) || value.iv_diagnostics.skew.length > required ||
      !isRecord(value.iv_diagnostics.term_structure) || !exactKeys(value.iv_diagnostics.term_structure, ['points', 'slope_per_year', 'status'])) return fail();
  const skew: M23StressReport['iv_diagnostics']['skew'] = [];
  for (const item of value.iv_diagnostics.skew) {
    if (!isRecord(item) || !exactKeys(item, ['expiration', 'option_type', 'distinct_strike_count', 'minimum_iv', 'median_iv', 'maximum_iv', 'slope_per_log_moneyness', 'status']) ||
        !validISODate(item.expiration) || !['call', 'put'].includes(String(item.option_type)) || !Number.isSafeInteger(item.distinct_strike_count) ||
        (item.distinct_strike_count as number) < 1 || (item.distinct_strike_count as number) > required || !validIVStats(item.minimum_iv, item.median_iv, item.maximum_iv) ||
        !(item.slope_per_log_moneyness === null || finite(item.slope_per_log_moneyness)) ||
        !['available', 'insufficient_strikes', 'insufficient_moneyness_resolution'].includes(String(item.status)) ||
        ((item.status === 'available') !== (item.slope_per_log_moneyness !== null)) ||
        (((item.distinct_strike_count as number) === 1) !== (item.status === 'insufficient_strikes')) ||
        (((item.distinct_strike_count as number) > 1 && item.status === 'insufficient_strikes'))) return fail();
    const distinctStrikeCount = item.distinct_strike_count as number;
    const optionType = item.option_type as 'call' | 'put';
    if (skew.length > 0) {
      const prior = skew[skew.length - 1];
      const currentExpiration = timestampNanoseconds(item.expiration)!;
      const priorExpiration = timestampNanoseconds(prior.expiration)!;
      if (priorExpiration > currentExpiration || (priorExpiration === currentExpiration && prior.option_type >= optionType)) return fail();
    }
    skew.push({
      expiration: item.expiration, option_type: optionType, distinct_strike_count: distinctStrikeCount,
      minimum_iv: item.minimum_iv as number, median_iv: item.median_iv as number, maximum_iv: item.maximum_iv as number,
      slope_per_log_moneyness: item.slope_per_log_moneyness as number | null,
      status: item.status as M23StressReport['iv_diagnostics']['skew'][number]['status'],
    });
  }
  const term = value.iv_diagnostics.term_structure;
  if (!Array.isArray(term.points) || term.points.length > required || !(term.slope_per_year === null || finite(term.slope_per_year)) ||
      !['available', 'insufficient_expirations', 'insufficient_time_resolution'].includes(String(term.status)) ||
      ((term.status === 'available') !== (term.slope_per_year !== null)) ||
      ((term.points.length < 2) !== (term.status === 'insufficient_expirations')) ||
      (term.points.length >= 2 && term.status === 'insufficient_expirations')) return fail();
  const termPoints: M23StressReport['iv_diagnostics']['term_structure']['points'] = [];
  for (let index = 0; index < term.points.length; index++) {
    const item = term.points[index];
    if (!isRecord(item) || !exactKeys(item, ['expiration', 'days_to_expiration', 'observation_count', 'minimum_iv', 'median_iv', 'maximum_iv']) ||
        !validISODate(item.expiration) || !finite(item.days_to_expiration) || item.days_to_expiration < 0 ||
        !Number.isSafeInteger(item.observation_count) || (item.observation_count as number) < 1 || (item.observation_count as number) > required ||
        !validIVStats(item.minimum_iv, item.median_iv, item.maximum_iv) ||
        (index > 0 && timestampNanoseconds(termPoints[index - 1].expiration)! >= timestampNanoseconds(item.expiration)!)) return fail();
    termPoints.push({ expiration: item.expiration, days_to_expiration: item.days_to_expiration, observation_count: item.observation_count as number,
      minimum_iv: item.minimum_iv as number, median_iv: item.median_iv as number, maximum_iv: item.maximum_iv as number });
  }

  const scenarios: StressScenario[] = [];
  const seenScenarios = new Set<string>();
  for (let index = 0; index < value.scenarios.length; index++) {
    const item = value.scenarios[index];
    if (!isRecord(item) || !exactKeys(item, ['spot_multiplier', 'volatility_shift', 'decay_days', 'spot', 'net_value_change', 'model_value_status', 'net_model_value', 'net_greeks', 'value_coverage', 'greeks_coverage', 'issues']) ||
        !finite(item.spot_multiplier) || item.spot_multiplier < 0.1 || item.spot_multiplier > 10 || !finite(item.volatility_shift) || item.volatility_shift < -1 || item.volatility_shift > 1 ||
        !finite(item.decay_days) || item.decay_days < 0 || item.decay_days > 3650 || !finite(item.spot) || item.spot !== value.reference_spot * item.spot_multiplier ||
        !(item.net_value_change === null || finite(item.net_value_change))) return fail();
    const scenarioKey = `${item.spot_multiplier}|${item.volatility_shift}|${item.decay_days}`;
    if (seenScenarios.has(scenarioKey)) return fail();
    seenScenarios.add(scenarioKey);
    if (index > 0) {
      const prior = scenarios[index - 1];
      if (prior.spot_multiplier > item.spot_multiplier ||
          (prior.spot_multiplier === item.spot_multiplier && prior.volatility_shift > item.volatility_shift) ||
          (prior.spot_multiplier === item.spot_multiplier && prior.volatility_shift === item.volatility_shift && prior.decay_days >= item.decay_days)) return fail();
    }
    const valuation = parseValuation({
      model_value_status: item.model_value_status, net_model_value: item.net_model_value, net_greeks: item.net_greeks,
      value_coverage: item.value_coverage, greeks_coverage: item.greeks_coverage, issues: item.issues,
    }, required);
    if (!valuation) return fail();
    const shouldHaveChange = valuation.net_model_value !== null && referenceValuation.net_model_value !== null;
    if ((item.net_value_change !== null) !== shouldHaveChange ||
        (shouldHaveChange && item.net_value_change !== valuation.net_model_value! - referenceValuation.net_model_value!)) return fail();
    scenarios.push({
      spot_multiplier: item.spot_multiplier, volatility_shift: item.volatility_shift, decay_days: item.decay_days, spot: item.spot,
      net_value_change: item.net_value_change as number | null, ...valuation,
    });
  }
  return {
    data_basis: 'caller_supplied_unverified', underlying: value.underlying, as_of: value.as_of, reference_spot: value.reference_spot,
    position_count: required,
    iv_diagnostics: {
      skew,
      term_structure: { points: termPoints, slope_per_year: term.slope_per_year as number | null, status: term.status as M23StressReport['iv_diagnostics']['term_structure']['status'] },
    },
    reference: { spot: value.reference_spot, valuation: referenceValuation }, scenarios,
  };
}
