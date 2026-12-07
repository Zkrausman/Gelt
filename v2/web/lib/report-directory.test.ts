import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { loadReportDirectory, OPTIONS_CHAIN_REPORT_MAX_BYTES, ReportDirectoryError, type LoadedLocalReport } from './report-directory';
import type { M20PortfolioRiskReport } from './backtest-risk';
import type { M23StressReport } from './payoff-stress';

const largeOptionsChain = readFileSync(new URL('../../../pkg/broker/testdata/m26-mock-options-chain.json.fixture', import.meta.url));

function fileEntry(name: string, data: Uint8Array, reportedSize = data.byteLength, onRead: () => void = () => {}) {
  return { kind: 'file' as const, name, getFile: async () => {
    onRead();
    return { name, size: reportedSize, arrayBuffer: async () => data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength) } as File;
  } };
}

function directory(entries: Array<{ kind: string; name: string; getFile?: () => Promise<File> }>, resolve: (entry: { kind: 'file'; name: string }) => Promise<string[] | null> = async entry => [entry.name]) {
  return {
    kind: 'directory' as const,
    resolve,
    async *values() { for (const entry of entries) yield entry as never; },
  };
}

const complete = (value: number) => ({ value, coverage: { required_count: 2, available_count: 2, missing_items: [] } });
const partial = () => ({ value: null, coverage: { required_count: 2, available_count: 1, missing_items: ['position-b'] } });

function riskReport(): M20PortfolioRiskReport {
  return {
    data_basis: 'caller_supplied_unverified', position_count: 2,
    net_greeks: { delta: partial(), gamma: complete(0.45), theta: complete(-0.15), vega: complete(0.8) },
    exposure: {
      gross_option_market_value_usd: complete(250), net_option_market_value_usd: complete(125),
      gross_delta_adjusted_exposure_usd: complete(9000), net_delta_adjusted_exposure_usd: complete(-4000), absolute_net_delta_adjusted_exposure_usd: complete(4000),
    },
    drawdown_pct: { value: 2, coverage: { required_count: 2, available_count: 2, missing_items: [] } },
    limit_evaluations: [
      { metric: 'gross_option_market_value_usd', value: 250, limit: 300, status: 'within_limit', coverage: complete(250).coverage },
      { metric: 'gross_delta_adjusted_exposure_usd', value: 9000, limit: 8000, status: 'exceeded', coverage: complete(9000).coverage },
      { metric: 'absolute_net_delta_adjusted_exposure_usd', value: 4000, limit: null, status: 'not_configured', coverage: complete(4000).coverage },
      { metric: 'drawdown_pct', value: 2, limit: 5, status: 'within_limit', coverage: { required_count: 2, available_count: 2, missing_items: [] } },
    ],
  };
}

function stressReport(): M23StressReport {
  const coverage = { required_count: 2, available_count: 2, missing_position_ids: [] as string[] };
  const valuation = {
    model_value_status: 'complete' as const, net_model_value: 45.5,
    net_greeks: { delta: 0.6, gamma: -0.03, theta: -0.4, vega: 1.2, rho: 0.7 },
    value_coverage: coverage, greeks_coverage: coverage, issues: [],
  };
  const unavailable = {
    spot_multiplier: 1.1, volatility_shift: 0.1, decay_days: 30, spot: 100 * 1.1, net_value_change: null,
    model_value_status: 'unavailable' as const, net_model_value: null, net_greeks: null,
    value_coverage: { required_count: 2, available_count: 1, missing_position_ids: ['position-b'] },
    greeks_coverage: { required_count: 2, available_count: 1, missing_position_ids: ['position-b'] },
    issues: [
      { position_id: 'position-b', metric: 'model_value' as const, reason: 'volatility_outside_pricing_domain' },
      { position_id: 'position-b', metric: 'greeks' as const, reason: 'volatility_outside_pricing_domain' },
    ],
  };
  return {
    data_basis: 'caller_supplied_unverified', underlying: 'FICT', as_of: '2026-12-07T15:00:00Z', reference_spot: 100, position_count: 2,
    iv_diagnostics: {
      skew: [{ expiration: '2027-03-07T15:00:00Z', option_type: 'call', distinct_strike_count: 1, minimum_iv: 0.2, median_iv: 0.2, maximum_iv: 0.2, slope_per_log_moneyness: null, status: 'insufficient_strikes' }],
      term_structure: { points: [{ expiration: '2027-03-07T15:00:00Z', days_to_expiration: 90, observation_count: 2, minimum_iv: 0.2, median_iv: 0.25, maximum_iv: 0.3 }], slope_per_year: null, status: 'insufficient_expirations' },
    },
    reference: { spot: 100, valuation },
    scenarios: [{ spot_multiplier: 1, volatility_shift: 0, decay_days: 0, spot: 100, net_value_change: 0, ...valuation }, unavailable],
  };
}

const shadowReport = {
  data_basis: 'recorded_simulation_only', entry_count: 2, open_count: 1, closed_count: 1,
  open_simulated_pnl_usd: null, open_pnl_known_count: 0, closed_simulated_pnl_usd: -0.5, closed_pnl_known_count: 1,
};

function bytes(value: unknown): Uint8Array { return new TextEncoder().encode(typeof value === 'string' ? value : JSON.stringify(value)); }
function reportOf<T extends LoadedLocalReport['kind']>(items: LoadedLocalReport[], kind: T): Extract<LoadedLocalReport, { kind: T }> {
  return items.find(item => item.kind === kind) as Extract<LoadedLocalReport, { kind: T }>;
}

describe('read-only local report directory', () => {
  it('loads the actual 20-page mock M25 JSON above 256 KiB and verifies filter, feed, counts, and missingness', async () => {
    expect(largeOptionsChain.byteLength).toBeGreaterThan(256 * 1024);
    const loaded = await loadReportDirectory(directory([fileEntry('options-chain.json', largeOptionsChain)]));
    const report = reportOf(loaded, 'options-chain').report;
    expect({ underlying: report.underlying, expiry: report.expiry, feed: report.feed, strike_min: report.strike_min, strike_max: report.strike_max, type: report.type }).toEqual({
      underlying: 'AAPL', expiry: '2026-08-21', feed: 'opra', strike_min: '0.001', strike_max: '2.000', type: 'call',
    });
    expect([report.records, report.pages, report.missing_snapshots, report.rows.length]).toEqual([2000, 20, 0, 2000]);
    expect(report.rows[0]).toMatchObject({ symbol: 'AAPL260821C00000001', quote: 'N/A', trade: 'N/A', iv: 'N/A', delta: 'N/A', gamma: 'N/A' });
    expect(report.rows[1]).toMatchObject({ quote: 'bid=0 ask=0.25 bid-size=1 ask-size=2 at=2026-08-20T14:03:04.123456789Z', trade: 'price=0.10 size=1 at=2026-08-20T14:03:04.123456789Z', delta: '0.55' });
  });

  it('loads the four strict schemas and preserves risk, scenario, and journal missingness', async () => {
    const risk = await loadReportDirectory(directory([fileEntry('risk-report.json', bytes(riskReport()))]));
    const stress = await loadReportDirectory(directory([fileEntry('stress-test.json', bytes(stressReport()))]));
    const shadow = await loadReportDirectory(directory([fileEntry('shadow-status.json', bytes(shadowReport))]));
    expect(reportOf(risk, 'risk-report').report.net_greeks.delta.coverage.missing_items).toEqual(['position-b']);
    expect(reportOf(stress, 'stress-test').report.scenarios[1].net_model_value).toBeNull();
    expect(reportOf(shadow, 'shadow-status').report.open_simulated_pnl_usd).toBeNull();
  });

  it('rejects count or provenance changes, duplicate keys, extra fields, and inconsistent missingness', async () => {
    const valid = JSON.parse(largeOptionsChain.toString('utf8')) as Record<string, unknown>;
    const mismatch = { ...valid, records: 1999 };
    await expect(loadReportDirectory(directory([fileEntry('options-chain.json', bytes(mismatch))]))).rejects.toMatchObject({ code: 'invalid_report' });
    const wrongFeedText = { ...valid, feed: 'indicative' };
    await expect(loadReportDirectory(directory([fileEntry('options-chain.json', bytes(wrongFeedText))]))).rejects.toMatchObject({ code: 'invalid_report' });
    const duplicate = '{"data_basis":"recorded_simulation_only","data_basis":"recorded_simulation_only"}';
    await expect(loadReportDirectory(directory([fileEntry('shadow-status.json', bytes(duplicate))]))).rejects.toMatchObject({ code: 'invalid_report' });
    await expect(loadReportDirectory(directory([fileEntry('shadow-status.json', bytes({ ...shadowReport, unexpected: true }))]))).rejects.toMatchObject({ code: 'invalid_report' });
    await expect(loadReportDirectory(directory([fileEntry('shadow-status.json', bytes({ ...shadowReport, entry_count: 3 }))]))).rejects.toMatchObject({ code: 'invalid_report' });
    await expect(loadReportDirectory(directory([fileEntry('shadow-status.json', bytes({
      ...shadowReport, entry_count: 4097, open_count: 0, closed_count: 4097, open_simulated_pnl_usd: null, open_pnl_known_count: 0,
      closed_simulated_pnl_usd: null, closed_pnl_known_count: 0,
    }))]))).rejects.toMatchObject({ code: 'invalid_report' });
  });

  it('bounds files before reading, rejects symlink-like resolved paths, and never traverses unknown or nested entries', async () => {
    let reads = 0, nestedVisits = 0, unknownReads = 0;
    const huge = fileEntry('options-chain.json', new Uint8Array(), OPTIONS_CHAIN_REPORT_MAX_BYTES + 1, () => { reads++; });
    await expect(loadReportDirectory(directory([huge]))).rejects.toBeInstanceOf(ReportDirectoryError);
    expect(reads).toBe(1); // The directory entry is opened, but the oversized File bytes are never read.
    const symlinkLike = fileEntry('risk-report.json', bytes(riskReport()), undefined, () => { reads++; });
    await expect(loadReportDirectory(directory([symlinkLike], async () => ['outside', 'risk-report.json']))).rejects.toMatchObject({ code: 'invalid_report' });
    expect(reads).toBe(1);
    const nested = { kind: 'directory', name: 'nested', async *values() { nestedVisits++; } };
    const traversal = fileEntry('../risk-report.json', bytes(riskReport()), undefined, () => { unknownReads++; });
    const recognizedDirectory = { kind: 'directory', name: 'shadow-status.json', async *values() { nestedVisits++; } };
    await expect(loadReportDirectory(directory([nested, traversal]))).resolves.toEqual([]);
    await expect(loadReportDirectory(directory([recognizedDirectory]))).rejects.toMatchObject({ code: 'invalid_report' });
    expect(nestedVisits).toBe(0);
    expect(unknownReads).toBe(0);
  });

  it('rejects invalid UTF-8 and stress reports with unknown keys', async () => {
    await expect(loadReportDirectory(directory([fileEntry('risk-report.json', new Uint8Array([0xff]))]))).rejects.toMatchObject({ code: 'invalid_encoding' });
    const invalidStress = { ...stressReport(), extra: 'no' };
    await expect(loadReportDirectory(directory([fileEntry('stress-test.json', bytes(invalidStress))]))).rejects.toMatchObject({ code: 'invalid_report' });
  });
});
