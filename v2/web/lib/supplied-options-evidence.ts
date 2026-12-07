// Only recognises existing CLI output formats. Never verifies source custody,
// provider truth, account identity, or calculates metrics in the browser.
export const suppliedEvidenceMaxBytes = 256 * 1024;
export type SuppliedEvidence = { source: string; boundary: string; text: string; times: string[] };
export type SuppliedEvidenceResult = { state: 'available'; report: SuppliedEvidence } | { state: 'unavailable'; reason: 'empty' | 'too-large' | 'unsupported' };

const statusHeader = 'GELT SHADOW STATUS (RECORDED SIMULATION ONLY; NOT LIVE)';
const metricsHeader = 'RETROSPECTIVE SHADOW JOURNAL (RECORDED SIMULATION ONLY; NOT LIVE)';
const optionsHeader = 'READ-ONLY OPTIONS INFORMATION — not execution authority or advice';
const offlineOptionsHeader = 'OFFLINE FIXTURE ONLY — live lookup, source and page linkage unverified';
const lookupOptionsHeader = 'EXPLICIT READ-ONLY MARKET-DATA LOOKUP — validated paper configuration; entitlement and freshness unverified';
const optionsEnd = 'N/A means not supplied, not zero. No account or order permission verified.';
const accountConfirmation = 'Paper account diagnostic: read validated (read-only; not execution authority).';
const utc = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
function validUTC(value: string): boolean {
  if (!utc.test(value)) return false;
  const millis = Date.parse(value);
  return Number.isFinite(millis) && new Date(millis).toISOString().slice(0,19) === value.slice(0,19);
}
const numeral = '-?(?:0|[1-9]\\d*)(?:\\.\\d+)?(?:[eE][+-]?\\d+)?';
const quoted = '"(?:[^"\\\\]|\\\\.)*"';
const statusRow = new RegExp(`^  OPEN id=${quoted} plan=${quoted} symbol=${quoted} simulated_pnl_usd=(?:unknown|${numeral})$`);
const metricRow = new RegExp(`^  id=${quoted} status=(?:OPEN|CLOSED) recorded_simulated_slippage_usd=(?:N/A|${numeral})$`);
const pnlLine = (group: 'open' | 'closed') => new RegExp(`^Recorded ${group} simulated P&L \\(USD\\): (?:unknown|${numeral}) \\(\\d+/\\d+ known\\)$`);
const metricTotal = new RegExp(`^Recorded simulated slippage row sum \\(USD\\): (?:N/A|${numeral}) \\(\\d+/\\d+ supported\\)$`);
const countOf = (s: string | undefined, pattern: RegExp) => { const match = pattern.exec(s ?? ''); return match ? Number(match[1]) : -1; };
const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value);
const keys = (value: Record<string, unknown>, expected: string[]) => Object.keys(value).length === expected.length && expected.every(key => Object.hasOwn(value, key));
const integer = (value: unknown, min: number, max: number): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value >= min && value <= max;

function receiptTimes(text: string): string[] | null {
  try {
    const value: unknown = JSON.parse(text);
    const compact = text.trim();
    if (compact !== JSON.stringify(value) && compact !== JSON.stringify(value, null, 2)) return null;
    if (!object(value) || !keys(value, ['source','state','requested_quantity','acknowledgment_recorded','recorded_fill_quantity','records']) ||
      value.source !== 'SYNTHETIC-FIXTURE-ONLY' || typeof value.state !== 'string' || !['REQUEST_RECORDED','ACKNOWLEDGMENT_RECORDED','PARTIAL_FILL_RECORDED','FULL_FILL_RECORDED'].includes(value.state) ||
      !integer(value.requested_quantity, 1, 8) || typeof value.acknowledgment_recorded !== 'boolean' || !integer(value.recorded_fill_quantity, 0, value.requested_quantity) ||
      !Array.isArray(value.records) || value.records.length === 0 || value.records.length > 16) return null;
    const times: string[] = [];
    for (const row of value.records) {
      if (!object(row) || row.synthetic !== true || typeof row.order_id !== 'string' || !/^SYNTH-[A-Z0-9-]{1,32}$/.test(row.order_id) ||
        typeof row.event_id !== 'string' || !/^SYNTH-[A-Z0-9-]{1,32}$/.test(row.event_id) || typeof row.recorded_at !== 'string' || !validUTC(row.recorded_at)) return null;
      const base = ['synthetic','kind','order_id','event_id','recorded_at'];
      if (row.kind === 'REQUEST') {
        if (!keys(row, [...base,'instrument','side','quantity','limit_cents']) || typeof row.instrument !== 'string' || !/^FICTION-[A-Z0-9-]{1,24}$/.test(row.instrument) || (row.side !== 'BUY' && row.side !== 'SELL') || !integer(row.quantity,1,8) || !integer(row.limit_cents,1,1000)) return null;
      } else if (row.kind === 'ACKNOWLEDGMENT') {
        if (!keys(row, base)) return null;
      } else if (row.kind === 'FILL') {
        const fee = Object.hasOwn(row,'fee_cents');
        if (!keys(row, [...base,'quantity','fill_cents',...(fee ? ['fee_cents'] : [])]) || !integer(row.quantity,1,8) || !integer(row.fill_cents,1,1000) || (fee && !integer(row.fee_cents,0,1000))) return null;
      } else return null;
      times.push(row.recorded_at);
    }
    return times;
  } catch { return null; }
}

export function inspectSuppliedEvidence(text: string): SuppliedEvidenceResult {
  if (new TextEncoder().encode(text).length > suppliedEvidenceMaxBytes) return { state: 'unavailable', reason: 'too-large' };
  if (!text.trim()) return { state: 'unavailable', reason: 'empty' };
  // Accept CLI LF and ordinary Windows line endings, not embedded control bytes.
  const normalized = text.replace(/\r\n/g, '\n');
  if (/[\x00-\x08\x0b-\x1f\x7f]/.test(normalized)) return { state: 'unavailable', reason: 'unsupported' };
  const lines = normalized.endsWith('\n') ? normalized.slice(0,-1).split('\n') : normalized.split('\n');
  const first = lines[0], last = lines.at(-1);
  const statusCounts = /^Recorded entries: (\d+) \(open=(\d+) closed=(\d+)\)$/.exec(lines.at(-3) ?? '');
  const report = (source: string, boundary: string, times: string[] = []): SuppliedEvidenceResult => ({ state: 'available', report: { source, boundary, text: normalized, times: [...new Set(times)] } });
  if (first === statusHeader && lines[1] === 'Journal rows only; no market refresh, account or capital-integrity assertion.' &&
      lines.length >= 5 && statusCounts && Number.isSafeInteger(Number(statusCounts[1])) && Number(statusCounts[1]) === Number(statusCounts[2]) + Number(statusCounts[3]) &&
      pnlLine('open').test(lines.at(-2) ?? '') && pnlLine('closed').test(last ?? '') &&
      lines.slice(2,-3).every(line => statusRow.test(line)) && countOf(lines.at(-3), /open=(\d+)/) === lines.length-5) {
    return report('Recorded shadow status (shadow-status)', 'Supplied simulation journal report; no current account or capital-integrity assertion.');
  }
  if (first === metricsHeader && lines[1] === 'Supplied rows; origin, benchmark completeness and account attribution unverified.' &&
      lines.length >= 7 && /^Recorded entries: \d+$/.test(lines[2]) && metricTotal.test(lines.at(-4) ?? '') &&
      lines.at(-3) === 'Observed marked-equity drawdown: N/A (no compatible marked equity and cashflow series in journal)' &&
      lines.at(-2) === 'Observed buying-power reduction: N/A (no comparable account capacity snapshots in journal)' &&
      last === 'Row sum is not account slippage, fees, package attribution, or a performance measure.' && lines.slice(3,-4).every(line => metricRow.test(line)) && countOf(lines[2], /^Recorded entries: (\d+)$/) === lines.length-7) {
    return report('Retrospective shadow metrics (shadow-metrics)', 'Supplied simulation metrics; unknown and unsupported values remain as written.');
  }
  if ((first === offlineOptionsHeader || first === lookupOptionsHeader) && lines[1] === optionsHeader && last === optionsEnd &&
      lines[2]?.startsWith(first === offlineOptionsHeader ? 'Supplied fixture option chain — declared underlying=' : 'Market-data option chain — requested underlying=')) {
    const feed = /^Requested feed: (indicative|opra) \(entitlement and freshness unverified\)$/.exec(lines[3] ?? '');
    const countIndex = feed?.[1] === 'indicative' ? 5 : 4;
    const count = /^Returned records: (\d+) \| completed pages: ([1-3])$/.exec(lines[countIndex] ?? '');
    const rows = lines.slice(countIndex+1,-1);
    if (!feed || (feed[1] === 'indicative' && lines[4] !== 'Indicative feed may contain delayed trades and modified quotes.') || !count || Number(count[1]) > 150 ||
        (Number(count[1]) === 0 ? rows.length !== 1 || rows[0] !== 'No records returned; coverage and eligibility are unverified.' :
          rows.length !== Number(count[1]) || rows.some(row => !/^[A-Z]{1,6}\d{6}[CP]\d{8} \| quote(?:=N\/A| bid=[^|]+) \| trade(?:=N\/A| price=[^|]+) \| IV=[^|]+ \| delta=[^|]+ gamma=[^|]+ theta=[^|]+ vega=[^|]+ rho=[^|]+$/.test(row)))) {
      return { state: 'unavailable', reason: 'unsupported' };
    }
    const times = rows.flatMap(line => [...line.matchAll(/\bat=(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z)(?=\s|$)/g)].map(match => match[1]));
    if (times.some(time => !validUTC(time))) return { state: 'unavailable', reason: 'unsupported' };
    return first === offlineOptionsHeader ? report('Offline options-chain fixture report', 'Supplied fixture only; source, page linkage, entitlement and freshness are unverified.', times) :
      report('Read-only options-chain lookup report', 'Supplied lookup output; provider interoperability, entitlement, observation freshness and authenticity are not verified here.', times);
  }
  if (lines.length === 1 && first === accountConfirmation) return report('Paper-account diagnostic confirmation', 'Confirmation text only; balances, account identity, permissions and execution authority are unavailable.');
  if (first.trimStart().startsWith('{')) {
    const times = receiptTimes(normalized);
    if (times !== null) return report('Synthetic order-journal receipt (shadow-receipt)', 'Supplied fictional receipt; no broker or runtime status inferred. This view does not revalidate the journal.', times);
  }
  return { state: 'unavailable', reason: 'unsupported' };
}
