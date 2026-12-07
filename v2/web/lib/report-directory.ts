import { OFFLINE_ANALYTICS_MAX_BYTES, parseM20PortfolioRiskReport, type M20PortfolioRiskReport } from './backtest-risk';
import { M23_STRESS_REPORT_MAX_BYTES, parseM23StressReport, type M23StressReport } from './payoff-stress';

export const OPTIONS_CHAIN_REPORT_MAX_BYTES = 4 << 20;
export const SHADOW_STATUS_REPORT_MAX_BYTES = OFFLINE_ANALYTICS_MAX_BYTES;
export const SHADOW_STATUS_REPORT_MAX_ENTRIES = 4096;
export const REPORT_DIRECTORY_MAX_TOTAL_BYTES = OPTIONS_CHAIN_REPORT_MAX_BYTES + OFFLINE_ANALYTICS_MAX_BYTES + M23_STRESS_REPORT_MAX_BYTES + SHADOW_STATUS_REPORT_MAX_BYTES;
export const REPORT_DIRECTORY_MAX_ENTRIES = 4096;

export type OptionsChainReport = {
  underlying: string;
  expiry: string;
  feed: 'indicative' | 'opra';
  strike_min?: string;
  strike_max?: string;
  type?: 'call' | 'put';
  records: number;
  pages: number;
  missing_snapshots: number;
  rows: Array<{ symbol: string; quote: string; trade: string; iv: string; delta: string; gamma: string; theta: string; vega: string; rho: string }>;
};

export type ShadowStatusReport = {
  data_basis: 'recorded_simulation_only';
  entry_count: number;
  open_count: number;
  closed_count: number;
  open_simulated_pnl_usd: number | null;
  open_pnl_known_count: number;
  closed_simulated_pnl_usd: number | null;
  closed_pnl_known_count: number;
};

export type LoadedLocalReport =
  | { kind: 'options-chain'; fileName: 'options-chain.json'; report: OptionsChainReport }
  | { kind: 'risk-report'; fileName: 'risk-report.json'; report: M20PortfolioRiskReport }
  | { kind: 'stress-test'; fileName: 'stress-test.json'; report: M23StressReport }
  | { kind: 'shadow-status'; fileName: 'shadow-status.json'; report: ShadowStatusReport };

export class ReportDirectoryError extends Error {
  constructor(readonly code: 'unsupported' | 'invalid_report' | 'too_large' | 'invalid_encoding' | 'entry_unavailable') {
    super(code);
    this.name = 'ReportDirectoryError';
  }
}

type ReportFileHandle = { kind: 'file'; name: string; getFile(): Promise<File> };
type ReportDirectoryHandle = {
  kind: 'directory';
  values(): AsyncIterable<ReportFileHandle | { kind: 'directory'; name: string }>;
  resolve?(handle: ReportFileHandle): Promise<string[] | null>;
};

const FILES = {
  'options-chain.json': { kind: 'options-chain', maximum: OPTIONS_CHAIN_REPORT_MAX_BYTES },
  'risk-report.json': { kind: 'risk-report', maximum: OFFLINE_ANALYTICS_MAX_BYTES },
  'stress-test.json': { kind: 'stress-test', maximum: M23_STRESS_REPORT_MAX_BYTES },
  'shadow-status.json': { kind: 'shadow-status', maximum: SHADOW_STATUS_REPORT_MAX_BYTES },
} as const;

type FileName = keyof typeof FILES;
const invalid = (): never => { throw new ReportDirectoryError('invalid_report'); };
const isRecord = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value);
const exactKeys = (value: Record<string, unknown>, required: readonly string[], optional: readonly string[] = []) => {
  const allowed = new Set([...required, ...optional]);
  return required.every(key => Object.hasOwn(value, key)) && Object.keys(value).every(key => allowed.has(key));
};
const integer = (value: unknown, min: number, max: number): value is number => Number.isSafeInteger(value) && (value as number) >= min && (value as number) <= max;
const finite = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value);

function assertNoDuplicateJSONKeys(source: string): void {
  let index = 0;
  let values = 0;
  const whitespace = () => { while (source[index] === ' ' || source[index] === '\t' || source[index] === '\n' || source[index] === '\r') index++; };
  const fail = (): never => { throw new ReportDirectoryError('invalid_report'); };
  function stringToken(): string {
    if (source[index] !== '"') return fail();
    const start = index++;
    while (index < source.length) {
      const code = source.charCodeAt(index++);
      if (code === 0x22) {
        try { return JSON.parse(source.slice(start, index)) as string; } catch { return fail(); }
      }
      if (code < 0x20) return fail();
      if (code === 0x5c) {
        if (index >= source.length) return fail();
        const escaped = source[index++];
        if (escaped === 'u') {
          if (!/^[0-9a-fA-F]{4}$/.test(source.slice(index, index + 4))) return fail();
          index += 4;
        } else if (!'"\\/bfnrt'.includes(escaped)) return fail();
      }
    }
    return fail();
  }
  function value(depth: number): void {
    whitespace();
    if (depth > 24 || ++values > 30_000) return fail();
    const token = source[index];
    if (token === '{') {
      index++;
      whitespace();
      if (source[index] === '}') { index++; return; }
      const seen = new Set<string>();
      while (true) {
        whitespace();
        const key = stringToken();
        if (seen.has(key)) return fail();
        seen.add(key);
        whitespace();
        if (source[index++] !== ':') return fail();
        value(depth + 1);
        whitespace();
        if (source[index] === '}') { index++; return; }
        if (source[index++] !== ',') return fail();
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
        if (source[index++] !== ',') return fail();
      }
    }
    if (token === '"') { stringToken(); return; }
    const start = index;
    while (index < source.length && !/[\s,\]}]/.test(source[index])) index++;
    if (!/^(?:true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?)$/.test(source.slice(start, index))) return fail();
  }
  value(0);
  whitespace();
  if (index !== source.length) fail();
}

function parseJSON(source: string): unknown {
  try {
    assertNoDuplicateJSONKeys(source);
    return JSON.parse(source) as unknown;
  } catch (error) {
    if (error instanceof ReportDirectoryError) throw error;
    return invalid();
  }
}

function validDate(value: string): boolean {
  if (!/^20\d{2}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00.000Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

function decimalParts(value: string): { units: bigint; scale: number } | null {
  if (value.length > 32 || !/^(?:0|[1-9]\d*)(?:\.\d+)?$/.test(value)) return null;
  const [whole, fraction = ''] = value.split('.');
  return { units: BigInt(whole + fraction), scale: fraction.length };
}

function compareDecimals(left: string, right: string): number {
  const a = decimalParts(left), b = decimalParts(right);
  if (!a || !b) return 0;
  const scale = Math.max(a.scale, b.scale);
  const x = a.units * 10n ** BigInt(scale - a.scale);
  const y = b.units * 10n ** BigInt(scale - b.scale);
  return x < y ? -1 : x > y ? 1 : 0;
}

function chainRows(text: string, metadata: Record<string, unknown>, records: number, pages: number): OptionsChainReport['rows'] {
  const underlying = metadata.underlying as string;
  const expiry = metadata.expiry as string;
  const feed = metadata.feed as 'indicative' | 'opra';
  const min = metadata.strike_min as string | undefined;
  const max = metadata.strike_max as string | undefined;
  const optionType = metadata.type as 'call' | 'put' | undefined;
  let heading = `Market-data option chain — requested underlying=${underlying} expiry=${expiry}`;
  if (min !== undefined) heading += ` strike-min>=${min}`;
  if (max !== undefined) heading += ` strike-max<=${max}`;
  if (optionType !== undefined) heading += ` type=${optionType}`;
  const lines = text.split('\n');
  if (lines.at(-1) !== '') return invalid();
  lines.pop();
  const prelude = [
    'EXPLICIT READ-ONLY MARKET-DATA LOOKUP — validated paper configuration; entitlement and freshness unverified',
    'READ-ONLY OPTIONS INFORMATION — not execution authority or advice',
    heading,
    `Requested feed: ${feed} (entitlement and freshness unverified)`,
  ];
  if (feed === 'indicative') prelude.push('Indicative feed may contain delayed trades and modified quotes.');
  const countIndex = prelude.length;
  if (lines.length <= countIndex + 1 || prelude.some((line, i) => lines[i] !== line)) return invalid();
  const count = /^Returned records: (0|[1-9]\d*) \| completed pages: (0|[1-9]\d*)$/.exec(lines[countIndex]);
  if (!count || Number(count[1]) !== records || Number(count[2]) !== pages || lines.at(-1) !== 'N/A means not supplied, not zero. No account or order permission verified.') return invalid();
  const body = lines.slice(countIndex + 1, -1);
  if (records === 0) {
    if (body.length !== 1 || body[0] !== 'No records returned; coverage and eligibility are unverified.') return invalid();
    return [];
  }
  if (body.length !== records) return invalid();
  const number = '(?:-?(?:0|[1-9]\\d*)(?:\\.\\d+)?(?:[eE][+-]?\\d+)?)';
  const size = '(?:N/A|(?:0|[1-9]\\d*))';
  const quote = `quote(?:=N/A| bid=${number} ask=${number} bid-size=(?:N/A|(?:0|[1-9]\\d*)) ask-size=(?:N/A|(?:0|[1-9]\\d*)) at=(?:20\\d{2}-\\d{2}-\\d{2}T(?:[01]\\d|2[0-3]):[0-5]\\d:[0-5]\\d(?:\\.\\d{1,9})?Z))`;
  const trade = `trade(?:=N/A| price=${number} size=(?:N/A|(?:0|[1-9]\\d*)) at=(?:20\\d{2}-\\d{2}-\\d{2}T(?:[01]\\d|2[0-3]):[0-5]\\d:[0-5]\\d(?:\\.\\d{1,9})?Z))`;
  const rowRE = new RegExp(`^([A-Z]{1,6}\\d{6}[CP]\\d{8}) \\| (${quote}) \\| (${trade}) \\| IV=(N/A|${number}) \\| delta=(N/A|${number}) gamma=(N/A|${number}) theta=(N/A|${number}) vega=(N/A|${number}) rho=(N/A|${number})$`);
  const symbolRE = /^([A-Z]{1,6})(\d{2})(\d{2})(\d{2})([CP])(\d{8})$/;
  const rows: OptionsChainReport['rows'] = [];
  let prior = '';
  for (const line of body) {
    const match = rowRE.exec(line);
    if (!match) return invalid();
    const [, symbol, quote, trade, iv, delta, gamma, theta, vega, rho] = match;
    const identity = symbolRE.exec(symbol);
    if (!identity || identity[1] !== underlying || `20${identity[2]}-${identity[3]}-${identity[4]}` !== expiry ||
        (optionType !== undefined && (identity[5] === 'C' ? 'call' : 'put') !== optionType) || symbol <= prior) return invalid();
    prior = symbol;
    const strike = identity[6];
    if ((min !== undefined && compareStrikeToDecimal(strike, min) < 0) || (max !== undefined && compareStrikeToDecimal(strike, max) > 0)) return invalid();
    if (!validChainObservation(quote, trade, number, size)) return invalid();
    rows.push({ symbol, quote: quote === 'quote=N/A' ? 'N/A' : quote.slice('quote '.length), trade: trade === 'trade=N/A' ? 'N/A' : trade.slice('trade '.length), iv, delta, gamma, theta, vega, rho });
  }
  return rows;
}

function compareStrikeToDecimal(thousandths: string, bound: string): number {
  const parsed = decimalParts(bound);
  if (!parsed) return 0;
  const strike = BigInt(thousandths) * 10n ** BigInt(parsed.scale);
  const limit = parsed.units * 1000n;
  return strike < limit ? -1 : strike > limit ? 1 : 0;
}

function validChainObservation(quote: string, trade: string, number: string, size: string): boolean {
  const timestamp = '(?:20\\d{2}-\\d{2}-\\d{2}T(?:[01]\\d|2[0-3]):[0-5]\\d:[0-5]\\d(?:\\.\\d{1,9})?Z)';
  const quoteRE = new RegExp(`^quote(?:=N/A| bid=${number} ask=${number} bid-size=${size} ask-size=${size} at=${timestamp})$`);
  const tradeRE = new RegExp(`^trade(?:=N/A| price=${number} size=${size} at=${timestamp})$`);
  const quoteTime = /at=(20\d{2}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z)$/.exec(quote)?.[1];
  const tradeTime = /at=(20\d{2}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z)$/.exec(trade)?.[1];
  return quoteRE.test(quote) && tradeRE.test(trade) && (!quoteTime || validTimestamp(quoteTime)) && (!tradeTime || validTimestamp(tradeTime));
}

function validTimestamp(value: string): boolean {
  const day = value.slice(0, 10);
  if (!validDate(day)) return false;
  const normalized = value.replace(/\.(\d{1,3})\d*Z$/, (_match, fraction: string) => `.${fraction.padEnd(3, '0')}Z`);
  const date = new Date(normalized);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 19) === normalized.slice(0, 19);
}

function parseOptionsChain(source: string): OptionsChainReport {
  const value = parseJSON(source);
  const required = ['underlying', 'expiry', 'feed', 'records', 'pages', 'missing_snapshots', 'text'];
  const optional = ['strike_min', 'strike_max', 'type'];
  if (!isRecord(value) || !exactKeys(value, required, optional) || typeof value.underlying !== 'string' || !/^[A-Z]{1,6}$/.test(value.underlying) ||
      typeof value.expiry !== 'string' || !validDate(value.expiry) || (value.feed !== 'indicative' && value.feed !== 'opra') ||
      !integer(value.records, 0, 5000) || !integer(value.pages, 1, 50) || value.records > value.pages * 100 ||
      value.missing_snapshots !== 0 || typeof value.text !== 'string') return invalid();
  if (value.records === 0 && value.pages !== 1) return invalid();
  for (const key of ['strike_min', 'strike_max'] as const) if (Object.hasOwn(value, key) && (typeof value[key] !== 'string' || !decimalParts(value[key]))) return invalid();
  if (Object.hasOwn(value, 'type') && value.type !== 'call' && value.type !== 'put') return invalid();
  if (value.strike_min !== undefined && value.strike_max !== undefined && compareDecimals(value.strike_min as string, value.strike_max as string) > 0) return invalid();
  const metadata = value as Record<string, unknown>;
  const rows = chainRows(value.text, metadata, value.records, value.pages);
  return { underlying: value.underlying, expiry: value.expiry, feed: value.feed, ...(value.strike_min === undefined ? {} : { strike_min: value.strike_min as string }),
    ...(value.strike_max === undefined ? {} : { strike_max: value.strike_max as string }), ...(value.type === undefined ? {} : { type: value.type as 'call' | 'put' }),
    records: value.records, pages: value.pages, missing_snapshots: value.missing_snapshots, rows };
}

function parseShadowStatus(source: string): ShadowStatusReport {
  const value = parseJSON(source);
  const fields = ['data_basis', 'entry_count', 'open_count', 'closed_count', 'open_simulated_pnl_usd', 'open_pnl_known_count', 'closed_simulated_pnl_usd', 'closed_pnl_known_count'];
  if (!isRecord(value) || !exactKeys(value, fields) || value.data_basis !== 'recorded_simulation_only' ||
      !integer(value.entry_count, 0, SHADOW_STATUS_REPORT_MAX_ENTRIES) || !integer(value.open_count, 0, value.entry_count) || !integer(value.closed_count, 0, value.entry_count) ||
      value.entry_count !== value.open_count + value.closed_count ||
      !integer(value.open_pnl_known_count, 0, value.open_count) || !integer(value.closed_pnl_known_count, 0, value.closed_count) ||
      !(value.open_simulated_pnl_usd === null || finite(value.open_simulated_pnl_usd)) ||
      !(value.closed_simulated_pnl_usd === null || finite(value.closed_simulated_pnl_usd)) ||
      (value.open_simulated_pnl_usd !== null && value.open_pnl_known_count !== value.open_count) ||
      (value.closed_simulated_pnl_usd !== null && value.closed_pnl_known_count !== value.closed_count)) return invalid();
  return value as ShadowStatusReport;
}

function parseReport(fileName: FileName, source: string): LoadedLocalReport {
  switch (fileName) {
    case 'options-chain.json': return { kind: 'options-chain', fileName, report: parseOptionsChain(source) };
    case 'risk-report.json': return { kind: 'risk-report', fileName, report: parseM20PortfolioRiskReport(source) };
    case 'stress-test.json': return { kind: 'stress-test', fileName, report: parseM23StressReport(source) };
    case 'shadow-status.json': return { kind: 'shadow-status', fileName, report: parseShadowStatus(source) };
  }
}

export async function loadReportDirectory(handle: ReportDirectoryHandle): Promise<LoadedLocalReport[]> {
  if (!handle || handle.kind !== 'directory' || typeof handle.values !== 'function' || typeof handle.resolve !== 'function') {
    throw new ReportDirectoryError('unsupported');
  }
  const found = new Map<FileName, ReportFileHandle>();
  let entryCount = 0;
  for await (const entry of handle.values()) {
    if (++entryCount > REPORT_DIRECTORY_MAX_ENTRIES) throw new ReportDirectoryError('too_large');
    if (!Object.hasOwn(FILES, entry.name)) continue;
    if (entry.kind !== 'file') throw new ReportDirectoryError('invalid_report');
    const name = entry.name as FileName;
    if (found.has(name)) throw new ReportDirectoryError('invalid_report');
    const relativePath = await handle.resolve(entry);
    if (!relativePath || relativePath.length !== 1 || relativePath[0] !== name) throw new ReportDirectoryError('invalid_report');
    found.set(name, entry);
  }
  const reports: LoadedLocalReport[] = [];
  let totalBytes = 0;
  for (const [name, entry] of found) {
    const descriptor = FILES[name];
    let file: File;
    try { file = await entry.getFile(); } catch { throw new ReportDirectoryError('entry_unavailable'); }
    if (file.name !== name || !Number.isSafeInteger(file.size) || file.size < 0) throw new ReportDirectoryError('invalid_report');
    if (file.size > descriptor.maximum || totalBytes + file.size > REPORT_DIRECTORY_MAX_TOTAL_BYTES) throw new ReportDirectoryError('too_large');
    totalBytes += file.size;
    let bytes: ArrayBuffer;
    try { bytes = await file.arrayBuffer(); } catch { throw new ReportDirectoryError('entry_unavailable'); }
    if (bytes.byteLength !== file.size) throw new ReportDirectoryError('invalid_report');
    if (bytes.byteLength > descriptor.maximum) throw new ReportDirectoryError('too_large');
    let text: string;
    try { text = new TextDecoder('utf-8', { fatal: true }).decode(bytes); } catch { throw new ReportDirectoryError('invalid_encoding'); }
    try { reports.push(parseReport(name, text)); }
    catch (error) {
      if (error instanceof ReportDirectoryError) throw error;
      throw new ReportDirectoryError('invalid_report');
    }
  }
  return reports;
}
