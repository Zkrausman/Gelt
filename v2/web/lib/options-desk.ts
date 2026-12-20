export const M29_DESK_MAX_BYTES = 8 << 20;
export const M30_DESK_MAX_BYTES = 16 << 20;
export const M31_DESK_MAX_BYTES = 8 << 20;
export const M31_DESK_MAX_ENTRIES = 4_096;
export const M18_CONTROL_MAX_BYTES = 16 << 10;

export class OptionsDeskError extends Error {
  constructor(readonly code: 'too_large' | 'invalid_encoding' | 'invalid_report') {
    super(code);
    this.name = 'OptionsDeskError';
  }
}

export type ChainOption = {
  symbol: string;
  expiration: string;
  type: 'call' | 'put';
  strike: number;
  bid: number | null;
  ask: number | null;
  midpoint: number | null;
  quote_at: string | null;
  flags: string[];
  implied_volatility: number | null;
  delta: number | null;
  gamma: number | null;
  vega: number | null;
  theta: number | null;
  rho: number | null;
};

export type M29DeskReport = {
  data_basis: 'caller_supplied_unverified';
  as_of: string;
  spot: number;
  risk_free_rate: number;
  max_quote_age: string;
  options: ChainOption[];
  source_quotes: Record<string, { bid: number; ask: number; bid_size: number; ask_size: number; quote_at: string } | null>;
};

export type SpreadDefinition = {
  id: string;
  kind: string;
  legs: Array<{ symbol: string; quantity: number; multiplier: number }>;
};

export type SpreadLeg = {
  symbol: string;
  quantity: number;
  multiplier: number;
  bid: number | null;
  ask: number | null;
  midpoint: number | null;
  quote_at: string | null;
  liquidity_status: string;
  model_status: string;
  flags: string[];
  reasons: string[];
};

export type MetricCoverage = { required: number; available: number };
export type RiskMetric = {
  value: number | null;
  coverage: { required_count: number; available_count: number; missing_items: string[] };
};
export type RiskReport = {
  data_basis: 'caller_supplied_unverified';
  position_count: number;
  net_greeks: Record<'delta' | 'gamma' | 'theta' | 'vega', RiskMetric>;
  exposure: Record<string, RiskMetric>;
  drawdown_pct: RiskMetric;
  limit_evaluations: Array<{ metric: string; value: number | null; limit: number | null; status: string; coverage: RiskMetric['coverage'] }>;
};

export type SpreadResult = {
  id: string;
  kind: string;
  status: 'analyzed' | 'partial' | 'unavailable' | 'invalid';
  reasons: string[];
  quote_coverage: MetricCoverage;
  model_coverage: MetricCoverage;
  legs: SpreadLeg[];
  expiration_payoff: null | {
    premium_basis: string;
    max_profit_pnl: { value: number; unbounded: boolean };
    max_loss_pnl: { value: number; unbounded: boolean };
    break_even_regions: Array<{ LowerSpot: number; UpperSpot: number; UpperUnbounded: boolean }>;
  };
  net_model_value: number | null;
  net_greeks: null | { Delta: number; Gamma: number; Vega: number; Theta: number; Rho: number };
  risk_check: RiskReport | null;
};

export type M30DeskReport = {
  data_basis: 'caller_supplied_unverified';
  interpretation: string;
  chain: M29DeskReport;
  definitions: SpreadDefinition[];
  structures: SpreadResult[];
};

export type M31Observation = {
  id: string;
  observed_at: string;
  source_kind: 'm29_options_chain' | 'm30_scan_spreads';
  source_sha256: string;
  risk_status: 'within_limits' | 'limit_exceeded' | 'unavailable';
  circuit_breaker_status: 'clear' | 'halted' | 'unavailable';
  data_basis: 'caller_supplied_unverified';
};

// This display model intentionally excludes account IDs, equity values, and
// pending client-order IDs from the selected M18 control file.
export type M18PaperControlView = {
  data_basis: 'caller_supplied_unverified';
  initialized: boolean;
  updated_at: string;
  session_date: string | null;
  breaker_tripped: boolean | null;
  lockout_latched: boolean | null;
  lockout_reason: string | null;
  reconciliation_pending: boolean | null;
};

type Point = { x: number; y: number | null; label: string; title: string };
export type PayoffPoint = { spot: number; pnl: number };
export type RiskBar = { label: string; value: number | null; available: number; required: number };

const fail = (): never => { throw new OptionsDeskError('invalid_report'); };
const isRecord = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value);
const finite = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value);
const safeInteger = (value: unknown): value is number => Number.isSafeInteger(value);
const exact = (value: Record<string, unknown>, keys: readonly string[]) => Object.keys(value).length === keys.length && Object.keys(value).every(key => keys.includes(key));
const exactWithOptional = (value: Record<string, unknown>, required: readonly string[], optional: readonly string[] = []) =>
  required.every(key => Object.hasOwn(value, key)) && Object.keys(value).every(key => required.includes(key) || optional.includes(key));
const record = (value: unknown): Record<string, unknown> => isRecord(value) ? value : fail();
const string = (value: unknown, max = 512): string => typeof value === 'string' && value.length > 0 && value.length <= max ? value : fail();
const nullableNumber = (value: unknown): number | null => value === null ? null : finite(value) ? value : fail();
const number = (value: unknown, min = -1e24, max = 1e24): number => finite(value) && value >= min && value <= max ? value : fail();
const stringArray = (value: unknown, max: number): string[] => {
  if (!Array.isArray(value) || value.length > max) return fail();
  return value.map(item => string(item, 128));
};

function assertStrictJSON(source: string): void {
  let index = 0, nodes = 0;
  const failJSON = (): never => fail();
  const whitespace = () => { while (source[index] === ' ' || source[index] === '\t' || source[index] === '\r' || source[index] === '\n') index++; };
  function readString(): string {
    if (source[index] !== '"') return failJSON();
    const start = index++;
    while (index < source.length) {
      const code = source.charCodeAt(index++);
      if (code === 0x22) {
        try { return JSON.parse(source.slice(start, index)) as string; } catch { return failJSON(); }
      }
      if (code < 0x20) return failJSON();
      if (code === 0x5c) {
        const escaped = source[index++];
        if (escaped === 'u') {
          if (!/^[\da-fA-F]{4}$/.test(source.slice(index, index + 4))) return failJSON();
          index += 4;
        } else if (!'"\\/bfnrt'.includes(escaped ?? '')) return failJSON();
      }
    }
    return failJSON();
  }
  function value(depth: number): void {
    whitespace();
    if (depth > 32 || ++nodes > 100_000) return failJSON();
    const token = source[index];
    if (token === '{') {
      index++;
      whitespace();
      if (source[index] === '}') { index++; return; }
      const keys = new Set<string>();
      while (true) {
        whitespace();
        const key = readString();
        if (keys.has(key)) return failJSON();
        keys.add(key);
        whitespace();
        if (source[index++] !== ':') return failJSON();
        value(depth + 1);
        whitespace();
        if (source[index] === '}') { index++; return; }
        if (source[index++] !== ',') return failJSON();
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
        if (source[index++] !== ',') return failJSON();
      }
    }
    if (token === '"') { readString(); return; }
    const start = index;
    while (index < source.length && !/[\s,\]}]/.test(source[index])) index++;
    if (!/^(?:true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?)$/.test(source.slice(start, index))) return failJSON();
  }
  value(0);
  whitespace();
  if (index !== source.length) failJSON();
}

function parseRoot(source: string, maxBytes: number): unknown {
  if (typeof source !== 'string') return fail();
  const size = new TextEncoder().encode(source).byteLength;
  if (size > maxBytes) throw new OptionsDeskError('too_large');
  try { assertStrictJSON(source); return JSON.parse(source) as unknown; }
  catch (error) { if (error instanceof OptionsDeskError) throw error; return fail(); }
}

// JSON.parse normalizes 1, 1.0, and 1e0 to the same Number. Go's integer
// schema_version decoder accepts only the integer token, so retain its raw
// top-level spelling for the cross-language schema check.
function rawTopLevelValue(source: string, target: string): string | null {
  let index = 0;
  const whitespace = () => { while (/[\t\n\r ]/.test(source[index] ?? '')) index++; };
  whitespace();
  if (source[index++] !== '{') return null;
  while (index < source.length) {
    whitespace();
    if (source[index] === '}') return null;
    if (source[index] !== '"') return null;
    const keyStart = index++;
    let escaped = false;
    while (index < source.length) {
      const char = source[index++];
      if (escaped) escaped = false;
      else if (char === '\\') escaped = true;
      else if (char === '"') break;
    }
    const key = JSON.parse(source.slice(keyStart, index)) as string;
    whitespace();
    if (source[index++] !== ':') return null;
    whitespace();
    const valueStart = index;
    let depth = 0, inString = false;
    escaped = false;
    while (index < source.length) {
      const char = source[index];
      if (inString) {
        if (escaped) escaped = false;
        else if (char === '\\') escaped = true;
        else if (char === '"') inString = false;
      } else if (char === '"') inString = true;
      else if (char === '{' || char === '[') depth++;
      else if (char === '}' || char === ']') {
        if (depth === 0) break;
        depth--;
      } else if (char === ',' && depth === 0) break;
      index++;
    }
    if (key === target) return source.slice(valueStart, index).trim();
    if (source[index] === ',') index++;
    else return null;
  }
  return null;
}

export async function readOptionsDeskFile(file: File, maxBytes: number): Promise<string> {
  if (!Number.isSafeInteger(maxBytes) || maxBytes < 1 || file.size > maxBytes) throw new OptionsDeskError('too_large');
  let bytes: ArrayBuffer;
  try { bytes = await file.arrayBuffer(); } catch { throw new OptionsDeskError('invalid_encoding'); }
  try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes); }
  catch { throw new OptionsDeskError('invalid_encoding'); }
}

function validTimestamp(value: unknown): value is string {
  if (typeof value !== 'string' || value.length > 64 || !/^\d{4}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01])T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?(?:Z|[+-](?:0\d|1\d|2[0-3]):[0-5]\d)$/.test(value)) return false;
  const date = value.slice(0, 10);
  return new Date(`${date}T00:00:00Z`).toISOString().slice(0, 10) === date && Number.isFinite(Date.parse(value));
}

function timestampNanos(value: string): bigint | null {
  const match = /^(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d):(\d\d)(?:\.(\d{1,9}))?(Z|([+-])(\d\d):(\d\d))$/.exec(value);
  if (!match || !validTimestamp(value)) return null;
  const [, year, month, day, hour, minute, second, fraction = '', zone, sign, zoneHour, zoneMinute] = match;
  const date = new Date(0);
  date.setUTCFullYear(Number(year), Number(month) - 1, Number(day));
  date.setUTCHours(Number(hour), Number(minute), Number(second), 0);
  let milliseconds = date.getTime();
  if (zone !== 'Z') {
    const offset = (Number(zoneHour) * 60 + Number(zoneMinute)) * 60 * 1000;
    milliseconds += sign === '+' ? -offset : offset;
  }
  return BigInt(milliseconds) * 1_000_000n + BigInt(fraction.padEnd(9, '0'));
}

function parseQuoteAge(value: string): bigint | null {
  const part = /([0-9]+(?:\.[0-9]+)?)(ns|us|µs|μs|ms|s|m|h)/gy;
  const scales: Record<string, bigint> = { ns: 1n, us: 1_000n, 'µs': 1_000n, 'μs': 1_000n, ms: 1_000_000n, s: 1_000_000_000n, m: 60_000_000_000n, h: 3_600_000_000_000n };
  let offset = 0, nanoseconds = 0n;
  while (offset < value.length) {
    part.lastIndex = offset;
    const match = part.exec(value);
    if (!match) return null;
    const [whole, fraction = ''] = match[1].split('.');
    if (fraction.length > 9) return null;
    nanoseconds += BigInt(whole) * scales[match[2]];
    if (fraction) nanoseconds += BigInt(fraction.padEnd(9, '0')) * scales[match[2]] / 1_000_000_000n;
    offset = part.lastIndex;
  }
  return offset > 0 && nanoseconds >= 0n && nanoseconds <= 86_400_000_000_000n ? nanoseconds : null;
}

function hasFreshChainQuote(option: ChainOption, report: M29DeskReport): boolean {
  const source = report.source_quotes[option.symbol];
  if (option.flags.length !== 0 || option.bid === null || option.ask === null || option.midpoint === null || option.quote_at === null ||
      option.bid <= 0 || option.ask <= option.bid || option.midpoint !== option.bid + (option.ask - option.bid) / 2 ||
      option.implied_volatility === null || option.delta === null || option.gamma === null || option.vega === null || option.theta === null || !source ||
      source.bid !== option.bid || source.ask !== option.ask || source.bid_size <= 0 || source.ask_size <= 0) return false;
  const maxAge = parseQuoteAge(report.max_quote_age);
  const quoteAt = timestampNanos(source.quote_at), asOf = timestampNanos(report.as_of);
  const optionQuoteAt = timestampNanos(option.quote_at);
  return maxAge !== null && quoteAt !== null && optionQuoteAt !== null && quoteAt === optionQuoteAt && asOf !== null && quoteAt <= asOf && asOf - quoteAt <= maxAge;
}

function parseChainOption(value: unknown): ChainOption {
  const row = record(value);
  const keys = ['symbol', 'expiration', 'type', 'strike', 'bid', 'ask', 'midpoint', 'quote_at', 'flags', 'implied_volatility', 'delta', 'gamma', 'vega', 'theta', 'rho'];
  if (!exact(row, keys)) return fail();
  const quoteAt = row.quote_at;
  if (quoteAt !== null && !validTimestamp(quoteAt)) return fail();
  return {
    symbol: string(row.symbol, 21), expiration: string(row.expiration, 10),
    type: row.type === 'call' || row.type === 'put' ? row.type : fail(),
    strike: number(row.strike, 0.01, 1e6), bid: nullableNumber(row.bid), ask: nullableNumber(row.ask),
    midpoint: nullableNumber(row.midpoint), quote_at: quoteAt,
    flags: stringArray(row.flags, 32), implied_volatility: nullableNumber(row.implied_volatility),
    delta: nullableNumber(row.delta), gamma: nullableNumber(row.gamma), vega: nullableNumber(row.vega),
    theta: nullableNumber(row.theta), rho: nullableNumber(row.rho),
  };
}

export function parseM29OptionsReport(source: string): M29DeskReport {
  const root = record(parseRoot(source, M29_DESK_MAX_BYTES));
  if (!exact(root, ['analysis', 'input']) || !isRecord(root.input)) return fail();
  const analysis = record(root.analysis);
  const keys = ['data_basis', 'model', 'as_of', 'spot', 'risk_free_rate', 'dividend_yield', 'max_quote_age', 'expiration_time_convention', 'options'];
  if (!exact(analysis, keys) || analysis.data_basis !== 'caller_supplied_unverified' ||
      analysis.model !== 'European Black-Scholes; descriptive only' || analysis.dividend_yield !== 0 ||
      analysis.expiration_time_convention !== '16:00 America/New_York on OCC expiration date' ||
      !validTimestamp(analysis.as_of) || !Array.isArray(analysis.options) || analysis.options.length > 2_000) return fail();
  const options = analysis.options.map(parseChainOption);
  const snapshots = isRecord(root.input.snapshots) ? root.input.snapshots : {};
  const sourceQuotes: M29DeskReport['source_quotes'] = {};
  for (const option of options) {
    const snapshot = recordOrNull(snapshots[option.symbol]);
    const quote = snapshot && recordOrNull(snapshot.latestQuote);
    if (!quote || !finite(quote.bp) || !finite(quote.ap) || !safeInteger(quote.bs) || !safeInteger(quote.as) ||
        typeof quote.t !== 'string' || !validTimestamp(quote.t)) {
      sourceQuotes[option.symbol] = null;
      continue;
    }
    sourceQuotes[option.symbol] = { bid: quote.bp, ask: quote.ap, bid_size: quote.bs, ask_size: quote.as, quote_at: quote.t };
  }
  return {
    data_basis: 'caller_supplied_unverified', as_of: analysis.as_of,
    spot: number(analysis.spot, 0.01, 1e6), risk_free_rate: number(analysis.risk_free_rate, -1, 1),
    max_quote_age: string(analysis.max_quote_age, 32), options, source_quotes: sourceQuotes,
  };
}

function recordOrNull(value: unknown): Record<string, unknown> | null { return isRecord(value) ? value : null; }

function parseCoverage(value: unknown): MetricCoverage {
  const row = record(value);
  if (!exact(row, ['required', 'available']) || !safeInteger(row.required) || !safeInteger(row.available) ||
      row.required < 0 || row.required > 200 || row.available < 0 || row.available > row.required) return fail();
  return { required: row.required, available: row.available };
}

function parseRiskMetric(value: unknown): RiskMetric {
  const row = record(value);
  if (!exact(row, ['value', 'coverage'])) return fail();
  const coverage = record(row.coverage);
  if (!exact(coverage, ['required_count', 'available_count', 'missing_items']) ||
      !safeInteger(coverage.required_count) || !safeInteger(coverage.available_count) ||
      coverage.required_count < 0 || coverage.required_count > 200 || coverage.available_count < 0 || coverage.available_count > coverage.required_count) return fail();
  const missing = stringArray(coverage.missing_items, 200);
  if (missing.length !== coverage.required_count - coverage.available_count) return fail();
  const metricValue = nullableNumber(row.value);
  if ((metricValue === null) !== (coverage.available_count !== coverage.required_count)) return fail();
  return { value: metricValue, coverage: { required_count: coverage.required_count, available_count: coverage.available_count, missing_items: missing } };
}

function parseRiskReport(value: unknown): RiskReport {
  const row = record(value);
  if (!exact(row, ['data_basis', 'position_count', 'net_greeks', 'exposure', 'drawdown_pct', 'limit_evaluations']) ||
      row.data_basis !== 'caller_supplied_unverified' || !safeInteger(row.position_count) || row.position_count < 0 || row.position_count > 200 ||
      !Array.isArray(row.limit_evaluations) || row.limit_evaluations.length > 8) return fail();
  const greeks = record(row.net_greeks);
  if (!exact(greeks, ['delta', 'gamma', 'theta', 'vega'])) return fail();
  const exposure = record(row.exposure);
  const exposureKeys = ['gross_option_market_value_usd', 'net_option_market_value_usd', 'gross_delta_adjusted_exposure_usd', 'net_delta_adjusted_exposure_usd', 'absolute_net_delta_adjusted_exposure_usd'];
  if (!exact(exposure, exposureKeys)) return fail();
  const parsedGreeks = Object.fromEntries(Object.entries(greeks).map(([key, metric]) => [key, parseRiskMetric(metric)])) as RiskReport['net_greeks'];
  const parsedExposure = Object.fromEntries(Object.entries(exposure).map(([key, metric]) => [key, parseRiskMetric(metric)])) as RiskReport['exposure'];
  const drawdown = parseRiskMetric(row.drawdown_pct);
  const limitEvaluations = row.limit_evaluations.map(item => {
    const evaluation = record(item);
    if (!exact(evaluation, ['metric', 'value', 'limit', 'status', 'coverage']) || !['not_configured', 'within_limit', 'exceeded', 'unavailable'].includes(String(evaluation.status))) return fail();
    const val = nullableNumber(evaluation.value), limit = nullableNumber(evaluation.limit);
    const coverage = record(evaluation.coverage);
    if (!exact(coverage, ['required_count', 'available_count', 'missing_items']) ||
        !safeInteger(coverage.required_count) || !safeInteger(coverage.available_count) ||
        coverage.required_count < 0 || coverage.required_count > 200 || coverage.available_count < 0 || coverage.available_count > coverage.required_count ||
        stringArray(coverage.missing_items, 200).length !== coverage.required_count - coverage.available_count) return fail();
    if ((evaluation.status === 'unavailable' && val !== null) ||
        (evaluation.status === 'not_configured' && limit !== null) ||
        ((evaluation.status === 'within_limit' || evaluation.status === 'exceeded') && (val === null || limit === null))) return fail();
    return { metric: string(evaluation.metric, 64), value: val, limit, status: evaluation.status as string,
      coverage: { required_count: coverage.required_count, available_count: coverage.available_count, missing_items: coverage.missing_items as string[] } };
  });
  return { data_basis: 'caller_supplied_unverified', position_count: row.position_count, net_greeks: parsedGreeks,
    exposure: parsedExposure, drawdown_pct: drawdown, limit_evaluations: limitEvaluations };
}

function parseSpreadDefinition(value: unknown): SpreadDefinition {
  const row = record(value);
  if (!exact(row, ['id', 'kind', 'legs']) || !Array.isArray(row.legs) || row.legs.length > 200) return fail();
  const legs = row.legs.map(value => {
    const leg = record(value);
    if (!exact(leg, ['symbol', 'quantity', 'multiplier']) || !safeInteger(leg.quantity) || !safeInteger(leg.multiplier)) return fail();
    return { symbol: string(leg.symbol, 21), quantity: leg.quantity, multiplier: leg.multiplier };
  });
  return { id: string(row.id, 128), kind: string(row.kind, 64), legs };
}

function parseSpreadLeg(value: unknown): SpreadLeg {
  const row = record(value);
  const keys = ['symbol', 'quantity', 'multiplier', 'bid', 'ask', 'midpoint', 'quote_at', 'liquidity_status', 'model_status', 'flags', 'reasons'];
  if (!exact(row, keys) || !safeInteger(row.quantity) || !safeInteger(row.multiplier)) return fail();
  if (row.quote_at !== null && !validTimestamp(row.quote_at)) return fail();
  return {
    symbol: string(row.symbol, 21), quantity: row.quantity, multiplier: row.multiplier,
    bid: nullableNumber(row.bid), ask: nullableNumber(row.ask), midpoint: nullableNumber(row.midpoint), quote_at: row.quote_at,
    liquidity_status: string(row.liquidity_status, 64), model_status: string(row.model_status, 64),
    flags: row.flags === null ? [] : stringArray(row.flags, 32), reasons: stringArray(row.reasons, 32),
  };
}

function parseSpreadResult(value: unknown): SpreadResult {
  const row = record(value);
  const keys = ['id', 'kind', 'status', 'reasons', 'quote_coverage', 'model_coverage', 'legs', 'expiration_payoff', 'net_model_value', 'net_greeks', 'risk_check'];
  if (!exact(row, keys) || !['analyzed', 'partial', 'unavailable', 'invalid'].includes(String(row.status)) || !Array.isArray(row.legs) || row.legs.length > 200) return fail();
  let payoff: SpreadResult['expiration_payoff'] = null;
  if (row.expiration_payoff !== null) {
    const item = record(row.expiration_payoff);
    if (!exact(item, ['premium_basis', 'max_profit_pnl', 'max_loss_pnl', 'break_even_regions']) || !Array.isArray(item.break_even_regions) || item.break_even_regions.length > 16) return fail();
    const parseLimit = (input: unknown) => {
      const limit = record(input);
      if (!exact(limit, ['value', 'unbounded']) || typeof limit.unbounded !== 'boolean') return fail();
      return { value: number(limit.value), unbounded: limit.unbounded };
    };
    const regions = item.break_even_regions.map(input => {
      const region = record(input);
      if (!exact(region, ['LowerSpot', 'UpperSpot', 'UpperUnbounded']) || typeof region.UpperUnbounded !== 'boolean') return fail();
      return { LowerSpot: number(region.LowerSpot, 0), UpperSpot: number(region.UpperSpot, 0), UpperUnbounded: region.UpperUnbounded };
    });
    payoff = { premium_basis: string(item.premium_basis, 64), max_profit_pnl: parseLimit(item.max_profit_pnl), max_loss_pnl: parseLimit(item.max_loss_pnl), break_even_regions: regions };
  }
  let netGreeks: SpreadResult['net_greeks'] = null;
  if (row.net_greeks !== null) {
    const value = record(row.net_greeks);
    if (!exact(value, ['Delta', 'Gamma', 'Vega', 'Theta', 'Rho'])) return fail();
    netGreeks = { Delta: number(value.Delta), Gamma: number(value.Gamma), Vega: number(value.Vega), Theta: number(value.Theta), Rho: number(value.Rho) };
  }
  return {
    id: string(row.id, 128), kind: string(row.kind, 64), status: row.status as SpreadResult['status'],
    reasons: stringArray(row.reasons, 64), quote_coverage: parseCoverage(row.quote_coverage), model_coverage: parseCoverage(row.model_coverage),
    legs: row.legs.map(parseSpreadLeg), expiration_payoff: payoff, net_model_value: nullableNumber(row.net_model_value),
    net_greeks: netGreeks, risk_check: row.risk_check === null ? null : parseRiskReport(row.risk_check),
  };
}

export function parseM30SpreadReport(source: string): M30DeskReport {
  const root = record(parseRoot(source, M30_DESK_MAX_BYTES));
  if (!exact(root, ['data_basis', 'interpretation', 'chain', 'chain_report', 'input', 'structures']) ||
      root.data_basis !== 'caller_supplied_unverified' ||
      root.interpretation !== 'explicit_hypothetical_structure_analysis; no candidate ranking or recommendation' || !Array.isArray(root.structures) || root.structures.length > 50) return fail();
  const nested = parseM29OptionsReport(JSON.stringify({ analysis: record(record(root.chain_report).analysis), input: record(root.chain_report).input }));
  const basis = record(root.chain);
  if (!exact(basis, ['data_basis', 'as_of', 'spot', 'risk_free_rate', 'dividend_yield', 'premium_basis']) ||
      basis.data_basis !== nested.data_basis || basis.as_of !== nested.as_of || basis.spot !== nested.spot || basis.risk_free_rate !== nested.risk_free_rate ||
      basis.dividend_yield !== 0 || basis.premium_basis !== 'fresh_quote_quality_pass_midpoint') return fail();
  const input = record(root.input);
  if (!exact(input, ['structures']) || !Array.isArray(input.structures) || input.structures.length !== root.structures.length || input.structures.length === 0) return fail();
  const definitions = input.structures.map(parseSpreadDefinition);
  if (definitions.reduce((count, definition) => count + definition.legs.length, 0) > 200) return fail();
  const results = root.structures.map(parseSpreadResult);
  const ids = new Set<string>();
  for (let index = 0; index < definitions.length; index++) {
    if (ids.has(definitions[index].id) || definitions[index].id !== results[index].id || definitions[index].kind !== results[index].kind || definitions[index].legs.length !== results[index].legs.length) return fail();
    ids.add(definitions[index].id);
    for (let leg = 0; leg < definitions[index].legs.length; leg++) {
      if (definitions[index].legs[leg].symbol !== results[index].legs[leg].symbol ||
          definitions[index].legs[leg].quantity !== results[index].legs[leg].quantity ||
          definitions[index].legs[leg].multiplier !== results[index].legs[leg].multiplier) return fail();
    }
  }
  return { data_basis: 'caller_supplied_unverified', interpretation: root.interpretation, chain: nested, definitions, structures: results };
}

export function parseM31ObservationJournal(source: string): M31Observation[] {
  const root = parseRoot(source, M31_DESK_MAX_BYTES);
  if (!Array.isArray(root) || root.length > M31_DESK_MAX_ENTRIES) return fail();
  const entries = root.map(value => {
    const row = record(value);
    const keys = ['schema_version', 'id', 'observed_at', 'source_kind', 'source_sha256', 'source_report', 'risk_status', 'circuit_breaker_status', 'data_basis'];
    if (!exact(row, keys) || row.schema_version !== 1 || typeof row.id !== 'string' || !/^[a-f0-9]{64}$/.test(row.id) ||
        !validTimestamp(row.observed_at) || !['m29_options_chain', 'm30_scan_spreads'].includes(String(row.source_kind)) ||
        typeof row.source_sha256 !== 'string' || !/^[a-f0-9]{64}$/.test(row.source_sha256) ||
        !['within_limits', 'limit_exceeded', 'unavailable'].includes(String(row.risk_status)) ||
        !['clear', 'halted', 'unavailable'].includes(String(row.circuit_breaker_status)) || row.data_basis !== 'caller_supplied_unverified') return fail();
    const sourceReport = record(row.source_report);
    const serialized = JSON.stringify(sourceReport);
    if (row.source_kind === 'm29_options_chain') parseM29OptionsReport(serialized);
    else parseM30SpreadReport(serialized);
    const observedAt = timestampNanos(row.observed_at);
    if (observedAt === null) return fail();
    return { observedAt, item: {
      id: row.id, observed_at: row.observed_at, source_kind: row.source_kind as M31Observation['source_kind'],
      source_sha256: row.source_sha256, risk_status: row.risk_status as M31Observation['risk_status'],
      circuit_breaker_status: row.circuit_breaker_status as M31Observation['circuit_breaker_status'], data_basis: 'caller_supplied_unverified' as const,
    } };
  });
  const ids = new Set<string>();
  for (const { item } of entries) { if (ids.has(item.id)) return fail(); ids.add(item.id); }
  return entries.sort((left, right) => left.observedAt === right.observedAt ? 0 : left.observedAt > right.observedAt ? -1 : 1)
    .map(({ item }) => item);
}

export function parseM18PaperControl(source: string): M18PaperControlView {
  const row = record(parseRoot(source, M18_CONTROL_MAX_BYTES));
  const required = ['schema_version', 'initialized', 'updated_at', 'breaker_tripped', 'lockout_latched', 'reconciliation_pending'];
  const optional = ['account_id', 'session_date', 'day_start_equity_usd', 'high_water_equity_usd', 'lockout_reason', 'pending_client_order_id'];
  if (!exactWithOptional(row, required, optional) || row.schema_version !== 1 || rawTopLevelValue(source, 'schema_version') !== '1' || typeof row.initialized !== 'boolean' ||
      !validTimestamp(row.updated_at) || !row.updated_at.endsWith('Z') || typeof row.breaker_tripped !== 'boolean' ||
      typeof row.lockout_latched !== 'boolean' || typeof row.reconciliation_pending !== 'boolean') return fail();

  const accountID = row.account_id === undefined ? '' : typeof row.account_id === 'string' ? row.account_id : fail();
  const sessionDate = row.session_date === undefined ? '' : typeof row.session_date === 'string' ? row.session_date : fail();
  const dayStart = row.day_start_equity_usd === undefined ? 0 : finite(row.day_start_equity_usd) ? row.day_start_equity_usd : fail();
  const highWater = row.high_water_equity_usd === undefined ? 0 : finite(row.high_water_equity_usd) ? row.high_water_equity_usd : fail();
  const lockoutReason = row.lockout_reason === undefined ? '' : typeof row.lockout_reason === 'string' ? row.lockout_reason : fail();
  const pendingID = row.pending_client_order_id === undefined ? '' : typeof row.pending_client_order_id === 'string' ? row.pending_client_order_id : fail();
  const dateValid = /^\d{4}-\d{2}-\d{2}$/.test(sessionDate) &&
    Number.isFinite(Date.parse(`${sessionDate}T00:00:00Z`)) && new Date(`${sessionDate}T00:00:00Z`).toISOString().slice(0, 10) === sessionDate;
  if (row.initialized) {
    if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(accountID) || !dateValid ||
        dayStart <= 0 || highWater < dayStart) return fail();
  } else if (accountID !== '' || sessionDate !== '' || dayStart !== 0 || highWater !== 0) return fail();

  const reasons = ['', 'operator_kill_switch', 'breaker_tripped', 'reconciliation_unhealthy', 'risk_state_lockout'];
  if (row.reconciliation_pending !== (pendingID !== '') || (row.reconciliation_pending && !row.initialized) ||
      (pendingID !== '' && !/^[A-Za-z0-9_-]{1,48}$/.test(pendingID)) ||
      (row.breaker_tripped !== (lockoutReason === 'breaker_tripped')) ||
      (row.breaker_tripped && !row.lockout_latched) ||
      row.lockout_latched !== (lockoutReason !== '') || !reasons.includes(lockoutReason)) return fail();

  return {
    data_basis: 'caller_supplied_unverified',
    initialized: row.initialized,
    updated_at: row.updated_at,
    session_date: row.initialized ? sessionDate : null,
    breaker_tripped: !row.initialized && !row.breaker_tripped ? null : row.breaker_tripped,
    lockout_latched: !row.initialized && !row.lockout_latched ? null : row.lockout_latched,
    lockout_reason: lockoutReason || null,
    reconciliation_pending: row.initialized ? row.reconciliation_pending : null,
  };
}

export type ChainMetric = 'implied_volatility' | 'delta' | 'gamma' | 'vega' | 'theta' | 'rho';
export function buildChainMetricPoints(options: ChainOption[], metric: ChainMetric, expiry: string, optionType: 'all' | 'call' | 'put'): Point[] {
  return options.filter(item => (expiry === 'all' || item.expiration === expiry) && (optionType === 'all' || item.type === optionType))
    .sort((left, right) => left.strike - right.strike || left.symbol.localeCompare(right.symbol))
    .map(item => ({ x: item.strike, y: item[metric], label: item.symbol, title: `${item.symbol} · ${metric.replaceAll('_', ' ')}: ${item[metric] === null ? 'unavailable' : item[metric]}` }));
}

function occIdentity(symbol: string): { strike: number; side: 'call' | 'put'; expiration: string } | null {
  const match = /^([A-Z]{1,6})(\d{2})(\d{2})(\d{2})([CP])(\d{8})$/.exec(symbol);
  if (!match) return null;
  const month = Number(match[3]), day = Number(match[4]);
  const date = new Date(Date.UTC(2000 + Number(match[2]), month - 1, day));
  if (date.getUTCFullYear() !== 2000 + Number(match[2]) || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return null;
  return { strike: Number(match[6]) / 1000, side: match[5] === 'C' ? 'call' : 'put', expiration: `${2000 + Number(match[2])}-${match[3]}-${match[4]}` };
}

export function buildExpirationCurve(report: M30DeskReport, structureIndex: number, samples = 61): PayoffPoint[] | null {
  if (!Number.isSafeInteger(samples) || samples < 3 || samples > 301 || structureIndex < 0 || structureIndex >= report.structures.length) return null;
  const structure = report.structures[structureIndex], definition = report.definitions[structureIndex];
  if (!structure.expiration_payoff || (structure.status !== 'analyzed' && structure.status !== 'partial') ||
      structure.quote_coverage.available !== structure.quote_coverage.required ||
      structure.model_coverage.available !== structure.model_coverage.required ||
      structure.legs.length !== definition.legs.length || structure.legs.length === 0) return null;
  const chain = new Map(report.chain.options.map(item => [item.symbol, item]));
  const legs = definition.legs.map((requested, index) => {
    const data = chain.get(requested.symbol), result = structure.legs[index], identity = occIdentity(requested.symbol);
    if (!data || !identity || identity.expiration !== data.expiration || identity.side !== data.type || identity.strike !== data.strike || !hasFreshChainQuote(data, report.chain) ||
        result.liquidity_status !== 'fresh_quote_quality_pass' || result.model_status !== 'available' || result.flags.length !== 0 || result.midpoint === null ||
        requested.quantity === 0 || requested.multiplier <= 0 || result.midpoint !== data.midpoint || result.bid !== data.bid || result.ask !== data.ask || result.quote_at !== data.quote_at) return null;
    return { identity, quantity: requested.quantity, multiplier: requested.multiplier, premium: result.midpoint };
  });
  if (legs.some(item => item === null)) return null;
  const validLegs = legs as Array<NonNullable<typeof legs[number]>>;
  const maxStrike = Math.max(...validLegs.map(item => item.identity.strike));
  const maxSpot = Math.max(report.chain.spot * 2, maxStrike * 1.5, 1);
  const sampleSpots = new Set<number>();
  const strikes = validLegs.map(leg => leg.identity.strike);
  for (let i = 0; i < samples; i++) {
    const sample = maxSpot * i / (samples - 1);
    const coincidentStrike = strikes.find(strike => Math.abs(sample - strike) <= Number.EPSILON * Math.max(1, Math.abs(sample), Math.abs(strike)) * 4);
    sampleSpots.add(coincidentStrike ?? sample);
  }
  for (const strike of strikes) sampleSpots.add(strike);
  const points: PayoffPoint[] = [];
  for (const terminal of [...sampleSpots].sort((left, right) => left - right)) {
    let pnl = 0;
    for (const leg of validLegs) {
      const intrinsic = leg.identity.side === 'call' ? Math.max(terminal - leg.identity.strike, 0) : Math.max(leg.identity.strike - terminal, 0);
      pnl += (intrinsic - leg.premium) * leg.quantity * leg.multiplier;
    }
    if (!Number.isFinite(pnl)) return null;
    points.push({ spot: terminal, pnl });
  }
  return points;
}

export function buildRiskBars(risk: RiskReport | null): RiskBar[] {
  if (!risk) return [];
  const names = [
    ['Net delta-adjusted exposure', 'net_delta_adjusted_exposure_usd'],
    ['Gross delta-adjusted exposure', 'gross_delta_adjusted_exposure_usd'],
    ['Net option market value', 'net_option_market_value_usd'],
    ['Gross option market value', 'gross_option_market_value_usd'],
  ] as const;
  return names.map(([label, key]) => {
    const metric = risk.exposure[key];
    return { label, value: metric.value, available: metric.coverage.available_count, required: metric.coverage.required_count };
  });
}

export const LIFECYCLE_MAX_BYTES = 64 << 10;

function realizedEvidence(value: unknown): string {
  if (value == null) return 'Unknown';
  const { net_micro_usd: net, drawdown_micro_usd: drawdown } = record(value);
  if (!safeInteger(net) || !safeInteger(drawdown) || drawdown < 0) return fail();
  const usd = (n: number) => {
    const digits = Math.abs(n).toString().padStart(7, '0');
    return `${n < 0 ? '-' : ''}$${digits.slice(0, -6)}.${digits.slice(-6)}`;
  };
  return `${usd(net)} P/L · ${usd(drawdown)} max drawdown`;
}

// Select only bounded display fields. Synthetic files cannot attest hosted activity.
export function parseLifecycle(source: string) {
  const root = record(parseRoot(source, LIFECYCLE_MAX_BYTES));
  if (root.schema !== 'gelt.synthetic.lifecycle.v1' || typeof root.global_stop !== 'boolean' ||
      !Array.isArray(root.strategies) || !root.strategies.length || root.strategies.length > 64) return fail();
  const ids = new Set<string>();
  const rows = root.strategies.map(value => {
    const row = record(value);
    const id = string(row.strategy_id, 64);
    const stage = string(row.stage, 24);
    const reason = string(row.reason, 40);
    const status = string(row.sample_status, 16);
    const sample = row.last_qualified_sample;
    if (!/^(?:BRK150|[a-z][a-z0-9._-]{0,63})$/.test(id) || ids.has(id) ||
        !safeInteger(row.revision) || row.revision < 1 || row.revision > 4294967295 ||
        !safeInteger(row.generation) || row.generation < 0 || typeof row.manual_pause !== 'boolean' ||
        !['candidate', 'backtest-gated', 'shadow', 'paper-allocated', 'paused'].includes(stage) ||
        !['unknown', 'manual pause', 'backtest gate passed', 'virtual allocation approved',
          'drawdown', 'slippage', 'drift', 'after-cost return'].includes(reason) ||
        !['unknown', 'gap', 'historical', 'stale'].includes(status) ||
        (sample == null ? !['unknown', 'gap'].includes(status) :
          !validTimestamp(sample) || !sample.endsWith('Z') || status === 'unknown')) return fail();
    ids.add(id);
    return { id, revision: row.revision, generation: row.generation, stage, manual: row.manual_pause,
      reason, status, sample: sample ?? 'Unknown', virtual: realizedEvidence(row.virtual),
      paper: realizedEvidence(row.synthetic_paper) };
  });
  return { stopped: root.global_stop, rows };
}
