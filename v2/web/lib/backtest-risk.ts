export const OFFLINE_ANALYTICS_MAX_BYTES = 1 << 20;
export const M20_PORTFOLIO_REPORT_MAX_BYTES = 16 * OFFLINE_ANALYTICS_MAX_BYTES;

export type M19BacktestResult = {
  TotalBars: number;
  TotalTrades: number;
  WinningTrades: number;
  WinRate: number;
  NetPnL: number;
  ProfitFactor: number | null;
  MaxDrawdownPct: number;
};

export type PortfolioMetric = {
  value: number | null;
  coverage: {
    required_count: number;
    available_count: number;
    missing_items: string[];
  };
};

export type M20PortfolioRiskReport = {
  data_basis: 'caller_supplied_unverified';
  position_count: number;
  net_greeks: {
    delta: PortfolioMetric;
    gamma: PortfolioMetric;
    theta: PortfolioMetric;
    vega: PortfolioMetric;
  };
  exposure: {
    gross_option_market_value_usd: PortfolioMetric;
    net_option_market_value_usd: PortfolioMetric;
    gross_delta_adjusted_exposure_usd: PortfolioMetric;
    net_delta_adjusted_exposure_usd: PortfolioMetric;
    absolute_net_delta_adjusted_exposure_usd: PortfolioMetric;
  };
  drawdown_pct: PortfolioMetric;
  limit_evaluations: Array<{
    metric: string;
    value: number | null;
    limit: number | null;
    status: 'not_configured' | 'within_limit' | 'exceeded' | 'unavailable';
    coverage: PortfolioMetric['coverage'];
  }>;
};

export class OfflineAnalyticsError extends Error {
  constructor(readonly code: 'too_large' | 'invalid_encoding' | 'invalid_json' | 'invalid_report') {
    super(code);
    this.name = 'OfflineAnalyticsError';
  }
}

const fail = (code: ConstructorParameters<typeof OfflineAnalyticsError>[0]): never => {
  throw new OfflineAnalyticsError(code);
};

function assertNoDuplicateJSONKeys(source: string): void {
  let index = 0;
  let values = 0;
  const whitespace = () => { while (source[index] === ' ' || source[index] === '\t' || source[index] === '\n' || source[index] === '\r') index++; };
  const invalid = (): never => fail('invalid_json');

  function stringToken(): string {
    if (source[index] !== '"') return invalid();
    const start = index++;
    while (index < source.length) {
      const code = source.charCodeAt(index++);
      if (code === 0x22) {
        try { return JSON.parse(source.slice(start, index)) as string; }
        catch { return invalid(); }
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
    if (depth > 24 || ++values > 30_000) return invalid();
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
    const primitive = source.slice(start, index);
    if (!/^(?:true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?)$/.test(primitive)) return invalid();
  }

  value(0);
  whitespace();
  if (index !== source.length) invalid();
}

function parseJSONText(source: string, maximumBytes = OFFLINE_ANALYTICS_MAX_BYTES): unknown {
  if (source.length > maximumBytes) fail('too_large');
  if (new TextEncoder().encode(source).byteLength > maximumBytes) fail('too_large');
  try {
    assertNoDuplicateJSONKeys(source);
    return JSON.parse(source) as unknown;
  } catch (error) {
    if (error instanceof OfflineAnalyticsError) throw error;
    return fail('invalid_json');
  }
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === 'object' && !Array.isArray(value);

function exactKeys(value: Record<string, unknown>, keys: readonly string[]): boolean {
  return Object.keys(value).length === keys.length && Object.keys(value).every(key => keys.includes(key));
}

function finiteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function nonnegativeInteger(value: unknown, maximum: number): value is number {
  return Number.isSafeInteger(value) && (value as number) >= 0 && (value as number) <= maximum;
}

export function parseM19BacktestResult(source: string): M19BacktestResult {
  const value = parseJSONText(source);
  const keys = ['TotalBars', 'TotalTrades', 'WinningTrades', 'WinRate', 'NetPnL', 'ProfitFactor', 'MaxDrawdownPct'] as const;
  if (!isRecord(value) || !exactKeys(value, keys)) fail('invalid_report');
  const result = value as Record<typeof keys[number], unknown>;
  if (!nonnegativeInteger(result.TotalBars, 1_000_000_000) || result.TotalBars === 0 ||
      !nonnegativeInteger(result.TotalTrades, 100_000_000) ||
      !nonnegativeInteger(result.WinningTrades, 100_000_000) ||
      result.WinningTrades > result.TotalTrades ||
      !finiteNumber(result.WinRate) || result.WinRate < 0 || result.WinRate > 100 ||
      !finiteNumber(result.NetPnL) ||
      !(result.ProfitFactor === null || (finiteNumber(result.ProfitFactor) && result.ProfitFactor >= 0)) ||
      !finiteNumber(result.MaxDrawdownPct) || result.MaxDrawdownPct < 0) {
    fail('invalid_report');
  }
  const totalTrades = result.TotalTrades as number;
  const winningTrades = result.WinningTrades as number;
  const winRate = result.WinRate as number;
  const expectedWinRate = totalTrades === 0 ? 0 : (winningTrades / totalTrades) * 100;
  if (Math.abs(winRate - expectedWinRate) > 1e-9) fail('invalid_report');
  return result as M19BacktestResult;
}

const greekKeys = ['delta', 'gamma', 'theta', 'vega'] as const;
const exposureKeys = [
  'gross_option_market_value_usd', 'net_option_market_value_usd',
  'gross_delta_adjusted_exposure_usd', 'net_delta_adjusted_exposure_usd',
  'absolute_net_delta_adjusted_exposure_usd',
] as const;
const limitMetrics = [
  'gross_option_market_value_usd', 'gross_delta_adjusted_exposure_usd',
  'absolute_net_delta_adjusted_exposure_usd', 'drawdown_pct',
] as const;

function parseCoverage(value: unknown): PortfolioMetric['coverage'] | null {
  if (!isRecord(value) || !exactKeys(value, ['required_count', 'available_count', 'missing_items'])) return null;
  const { required_count: required, available_count: available, missing_items: missing } = value;
  if (!nonnegativeInteger(required, 1_000) || !nonnegativeInteger(available, required) ||
      !Array.isArray(missing) || missing.length !== required - available ||
      missing.length > 1_000 || missing.some(item => typeof item !== 'string' || item.length === 0 || item.length > 128)) return null;
  for (let index = 1; index < missing.length; index++) {
    if (missing[index - 1] >= missing[index]) return null;
  }
  return { required_count: required, available_count: available, missing_items: missing as string[] };
}

function parseMetric(value: unknown): PortfolioMetric | null {
  if (!isRecord(value) || !exactKeys(value, ['value', 'coverage'])) return null;
  const coverage = parseCoverage(value.coverage);
  if (!coverage || !(value.value === null || finiteNumber(value.value))) return null;
  const complete = coverage.available_count === coverage.required_count;
  if ((value.value !== null) !== complete) return null;
  return { value: value.value as number | null, coverage };
}

function sameCoverage(left: PortfolioMetric['coverage'], right: PortfolioMetric['coverage']): boolean {
  return left.required_count === right.required_count && left.available_count === right.available_count &&
    left.missing_items.length === right.missing_items.length && left.missing_items.every((item, index) => item === right.missing_items[index]);
}

export function parseM20PortfolioRiskReport(source: string): M20PortfolioRiskReport {
  const value = parseJSONText(source, M20_PORTFOLIO_REPORT_MAX_BYTES);
  const rootKeys = ['data_basis', 'position_count', 'net_greeks', 'exposure', 'drawdown_pct', 'limit_evaluations'] as const;
  if (!isRecord(value) || !exactKeys(value, rootKeys) || value.data_basis !== 'caller_supplied_unverified' ||
      !nonnegativeInteger(value.position_count, 1_000) || !isRecord(value.net_greeks) ||
      !exactKeys(value.net_greeks, greekKeys) || !isRecord(value.exposure) ||
      !exactKeys(value.exposure, exposureKeys) || !Array.isArray(value.limit_evaluations) || value.limit_evaluations.length !== limitMetrics.length) {
    fail('invalid_report');
  }

  const root = value as Record<string, unknown>;
  const positionCount = root.position_count as number;
  const rawGreeks = root.net_greeks as Record<string, unknown>;
  const rawExposure = root.exposure as Record<string, unknown>;
  const rawEvaluations = root.limit_evaluations as unknown[];
  const netGreeks = {} as M20PortfolioRiskReport['net_greeks'];
  for (const key of greekKeys) {
    const metric = parseMetric(rawGreeks[key]);
    if (!metric || metric.coverage.required_count !== positionCount) fail('invalid_report');
    netGreeks[key] = metric as PortfolioMetric;
  }
  const exposure = {} as M20PortfolioRiskReport['exposure'];
  for (const key of exposureKeys) {
    const metric = parseMetric(rawExposure[key]);
    if (!metric || metric.coverage.required_count !== positionCount) fail('invalid_report');
    exposure[key] = metric as PortfolioMetric;
  }
  for (const key of ['gross_option_market_value_usd', 'gross_delta_adjusted_exposure_usd', 'absolute_net_delta_adjusted_exposure_usd'] as const) {
    const metricValue = exposure[key].value;
    if (metricValue !== null && metricValue < 0) fail('invalid_report');
  }
  if (!sameCoverage(exposure.gross_option_market_value_usd.coverage, exposure.net_option_market_value_usd.coverage) ||
      !sameCoverage(exposure.gross_delta_adjusted_exposure_usd.coverage, exposure.net_delta_adjusted_exposure_usd.coverage) ||
      !sameCoverage(exposure.net_delta_adjusted_exposure_usd.coverage, exposure.absolute_net_delta_adjusted_exposure_usd.coverage) ||
      (exposure.net_delta_adjusted_exposure_usd.value !== null && exposure.absolute_net_delta_adjusted_exposure_usd.value !== Math.abs(exposure.net_delta_adjusted_exposure_usd.value))) {
    fail('invalid_report');
  }
  const parsedDrawdown = parseMetric(root.drawdown_pct);
  if (!parsedDrawdown || parsedDrawdown.coverage.required_count !== 2 || (parsedDrawdown.value !== null && parsedDrawdown.value < 0)) fail('invalid_report');
  const drawdown = parsedDrawdown as PortfolioMetric;

  const evaluations: M20PortfolioRiskReport['limit_evaluations'] = [];
  const seen = new Set<string>();
  for (const item of rawEvaluations) {
    if (!isRecord(item) || !exactKeys(item, ['metric', 'value', 'limit', 'status', 'coverage']) ||
        typeof item.metric !== 'string' || !limitMetrics.includes(item.metric as typeof limitMetrics[number]) || seen.has(item.metric) ||
        !(['not_configured', 'within_limit', 'exceeded', 'unavailable'] as const).includes(item.status as 'not_configured' | 'within_limit' | 'exceeded' | 'unavailable') ||
        !(item.value === null || finiteNumber(item.value)) || !(item.limit === null || (finiteNumber(item.limit) && item.limit >= 0))) fail('invalid_report');
    const evaluation = item as Record<string, unknown>;
    const metricName = evaluation.metric as string;
    const metricValue = evaluation.value as number | null;
    const limitValue = evaluation.limit as number | null;
    const coverage = parseCoverage(evaluation.coverage);
    const sourceMetric = metricName === 'drawdown_pct' ? drawdown : metricName === 'gross_option_market_value_usd'
      ? exposure.gross_option_market_value_usd : metricName === 'gross_delta_adjusted_exposure_usd'
        ? exposure.gross_delta_adjusted_exposure_usd : exposure.absolute_net_delta_adjusted_exposure_usd;
    if (!coverage || !sameCoverage(coverage, sourceMetric.coverage) || metricValue !== sourceMetric.value) fail('invalid_report');
    const validCoverage = coverage as PortfolioMetric['coverage'];
    const status = evaluation.status as M20PortfolioRiskReport['limit_evaluations'][number]['status'];
    if ((status === 'not_configured' && limitValue !== null) ||
        (status === 'unavailable' && (limitValue === null || metricValue !== null)) ||
        ((status === 'within_limit' || status === 'exceeded') &&
          (limitValue === null || metricValue === null ||
            (status === 'within_limit' && metricValue > limitValue) ||
            (status === 'exceeded' && metricValue <= limitValue)))) fail('invalid_report');
    seen.add(metricName);
    evaluations.push({ metric: metricName, value: metricValue, limit: limitValue, status, coverage: validCoverage });
  }
  if (seen.size !== limitMetrics.length) fail('invalid_report');
  evaluations.sort((left, right) => limitMetrics.indexOf(left.metric as typeof limitMetrics[number]) - limitMetrics.indexOf(right.metric as typeof limitMetrics[number]));
  return {
    data_basis: 'caller_supplied_unverified', position_count: positionCount,
    net_greeks: netGreeks, exposure, drawdown_pct: drawdown, limit_evaluations: evaluations,
  };
}

export async function readOfflineAnalyticsFile(file: File, maximumBytes = OFFLINE_ANALYTICS_MAX_BYTES): Promise<string> {
  if (!Number.isSafeInteger(maximumBytes) || maximumBytes < 1 || maximumBytes > 16 * OFFLINE_ANALYTICS_MAX_BYTES) fail('too_large');
  if (file.size > maximumBytes) fail('too_large');
  let bytes: ArrayBuffer;
  try { bytes = await file.arrayBuffer(); }
  catch { return fail('invalid_encoding'); }
  try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes); }
  catch { return fail('invalid_encoding'); }
}
