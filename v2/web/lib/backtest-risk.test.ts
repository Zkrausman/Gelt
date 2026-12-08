import { describe, expect, it } from 'vitest';
import {
  M20_PORTFOLIO_REPORT_MAX_BYTES,
  parseM19BacktestResult,
  parseM20PortfolioRiskReport,
  readOfflineAnalyticsFile,
  type M20PortfolioRiskReport,
} from './backtest-risk';

const m19 = {
  TotalBars: 80,
  TotalTrades: 4,
  WinningTrades: 2,
  WinRate: 50,
  NetPnL: 125.5,
  ProfitFactor: 1.25,
  MaxDrawdownPct: 3.5,
};

const complete = (value: number) => ({ value, coverage: { required_count: 2, available_count: 2, missing_items: [] } });
const partial = () => ({ value: null, coverage: { required_count: 2, available_count: 1, missing_items: ['position-b'] } });

function m20Report(): M20PortfolioRiskReport {
  return {
    data_basis: 'caller_supplied_unverified',
    position_count: 2,
    net_greeks: { delta: partial(), gamma: complete(0.45), theta: complete(-0.15), vega: complete(0.8) },
    exposure: {
      gross_option_market_value_usd: complete(250),
      net_option_market_value_usd: complete(125),
      gross_delta_adjusted_exposure_usd: complete(9000),
      net_delta_adjusted_exposure_usd: complete(-4000),
      absolute_net_delta_adjusted_exposure_usd: complete(4000),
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

describe('offline backtest and portfolio risk report parsing', () => {
  it('accepts a complete M19 Result snapshot with its recorded units left explicit', () => {
    expect(parseM19BacktestResult(JSON.stringify(m19))).toEqual(m19);
  });

  it('accepts an unavailable M19 profit factor and an empty backtest result', () => {
    expect(parseM19BacktestResult(JSON.stringify({ ...m19, ProfitFactor: null } )).ProfitFactor).toBeNull();
    expect(parseM19BacktestResult(JSON.stringify({ ...m19, TotalTrades: 0, WinningTrades: 0, WinRate: 0, NetPnL: 0, ProfitFactor: 0, MaxDrawdownPct: 0 })).TotalTrades).toBe(0);
  });

  it.each([
    ['unknown M19 field', JSON.stringify({ ...m19, Symbol: 'ABC' })],
    ['case alias', JSON.stringify({ ...m19, totalBars: 80 })],
    ['duplicate field', '{"TotalBars":80,"TotalBars":80,"TotalTrades":4,"WinningTrades":2,"WinRate":50,"NetPnL":125.5,"ProfitFactor":1.25,"MaxDrawdownPct":3.5}'],
    ['inconsistent win rate', JSON.stringify({ ...m19, WinRate: 49 })],
    ['wins exceed trades', JSON.stringify({ ...m19, WinningTrades: 5 })],
    ['non-finite JSON number', '{"TotalBars":80,"TotalTrades":4,"WinningTrades":2,"WinRate":50,"NetPnL":1e999,"ProfitFactor":1,"MaxDrawdownPct":1}'],
    ['trailing JSON', `${JSON.stringify(m19)} {}`],
  ])('rejects %s', (_name, text) => {
    expect(() => parseM19BacktestResult(text)).toThrow();
  });

  it('rejects oversized report text before parsing', () => {
    expect(() => parseM19BacktestResult(' '.repeat((1 << 20) + 1))).toThrow(/too_large/);
  });

  it('decodes selected files as fatal UTF-8 and enforces their byte cap', async () => {
    const good = new File([JSON.stringify(m19)], 'result.json');
    await expect(readOfflineAnalyticsFile(good)).resolves.toBe(JSON.stringify(m19));
    const invalidUtf8 = new File([new Uint8Array([0xff])], 'invalid.json');
    await expect(readOfflineAnalyticsFile(invalidUtf8)).rejects.toThrow(/invalid_encoding/);
    const oversized = new File([new Uint8Array((1 << 20) + 1)], 'large.json');
    await expect(readOfflineAnalyticsFile(oversized)).rejects.toThrow(/too_large/);
    await expect(readOfflineAnalyticsFile(oversized, 2 << 20)).resolves.toHaveLength((1 << 20) + 1);
    await expect(readOfflineAnalyticsFile(good, (16 << 20) + 1)).rejects.toThrow(/too_large/);
  });

  it('accepts M20 coverage, unavailable Greeks, supplied units, drawdown and informational limit states', () => {
    const report = parseM20PortfolioRiskReport(JSON.stringify(m20Report()));
    expect(report.data_basis).toBe('caller_supplied_unverified');
    expect(report.net_greeks.delta.value).toBeNull();
    expect(report.net_greeks.delta.coverage.missing_items).toEqual(['position-b']);
    expect(report.exposure.gross_option_market_value_usd.value).toBe(250);
    expect(report.drawdown_pct.value).toBe(2);
    expect(report.limit_evaluations.map(item => item.status)).toEqual(['within_limit', 'exceeded', 'not_configured', 'within_limit']);
  });

  it.each([
    ['unverified source basis missing', (report: ReturnType<typeof m20Report>) => { Object.assign(report, { data_basis: 'verified' }); }],
    ['coverage value inconsistency', (report: ReturnType<typeof m20Report>) => { report.net_greeks.gamma.value = null; }],
    ['coverage count does not match portfolio', (report: ReturnType<typeof m20Report>) => { report.net_greeks.gamma.coverage.required_count = 1; }],
    ['unsorted missing item list', (report: ReturnType<typeof m20Report>) => { report.net_greeks.delta.coverage.missing_items = ['position-z', 'position-a']; report.net_greeks.delta.coverage.available_count = 0; }],
    ['negative gross exposure', (report: ReturnType<typeof m20Report>) => { report.exposure.gross_delta_adjusted_exposure_usd.value = -9000; report.limit_evaluations[1].value = -9000; report.limit_evaluations[1].status = 'within_limit'; }],
    ['absolute net exposure mismatch', (report: ReturnType<typeof m20Report>) => { report.exposure.absolute_net_delta_adjusted_exposure_usd.value = 5000; report.limit_evaluations[2].value = 5000; }],
    ['configured limit on an unconfigured state', (report: ReturnType<typeof m20Report>) => { report.limit_evaluations[2].limit = 10; }],
    ['exceeded state without an exceeded value', (report: ReturnType<typeof m20Report>) => { report.limit_evaluations[1].status = 'within_limit'; }],
    ['duplicate limit metric', (report: ReturnType<typeof m20Report>) => { report.limit_evaluations[2].metric = 'gross_option_market_value_usd'; }],
    ['unknown top-level field', (report: ReturnType<typeof m20Report>) => { (report as unknown as Record<string, unknown>).account = 'not allowed'; }],
  ])('rejects M20 report with %s', (_name, mutate) => {
    const report = m20Report();
    mutate(report);
    expect(() => parseM20PortfolioRiskReport(JSON.stringify(report))).toThrow();
  });

  it('rejects duplicate M20 keys before JSON.parse can apply last-key-wins behavior', () => {
    expect(() => parseM20PortfolioRiskReport('{"data_basis":"caller_supplied_unverified","data_basis":"caller_supplied_unverified"}')).toThrow();
  });

  it('accepts a valid M20 report above the previous generic 8 MiB ceiling', async () => {
    const missing = Array.from({ length: 1000 }, (_, index) => `p${String(index).padStart(4, '0')}` + '<'.repeat(123));
    const coverage = { required_count: 1000, available_count: 0, missing_items: missing };
    const unavailable = { value: null, coverage };
    const drawdown = {
      value: null,
      coverage: { required_count: 2, available_count: 0, missing_items: ['current_equity_usd', 'peak_equity_usd'] },
    };
    const report = {
      data_basis: 'caller_supplied_unverified', position_count: 1000,
      net_greeks: { delta: unavailable, gamma: unavailable, theta: unavailable, vega: unavailable },
      exposure: {
        gross_option_market_value_usd: unavailable, net_option_market_value_usd: unavailable,
        gross_delta_adjusted_exposure_usd: unavailable, net_delta_adjusted_exposure_usd: unavailable,
        absolute_net_delta_adjusted_exposure_usd: unavailable,
      },
      drawdown_pct: drawdown,
      limit_evaluations: [
        { metric: 'gross_option_market_value_usd', value: null, limit: null, status: 'not_configured', coverage },
        { metric: 'gross_delta_adjusted_exposure_usd', value: null, limit: null, status: 'not_configured', coverage },
        { metric: 'absolute_net_delta_adjusted_exposure_usd', value: null, limit: null, status: 'not_configured', coverage },
        { metric: 'drawdown_pct', value: null, limit: null, status: 'not_configured', coverage: drawdown.coverage },
      ],
    } satisfies M20PortfolioRiskReport;
    const source = JSON.stringify(report).replace(/</g, '\\u003c');
    const byteLength = new TextEncoder().encode(source).byteLength;
    expect(byteLength).toBeGreaterThan(8 << 20);
    expect(byteLength).toBeLessThanOrEqual(M20_PORTFOLIO_REPORT_MAX_BYTES);
    await expect(
      readOfflineAnalyticsFile(new File([source], 'large-risk.json'), M20_PORTFOLIO_REPORT_MAX_BYTES),
    ).resolves.toBe(source);
    expect(parseM20PortfolioRiskReport(source).position_count).toBe(1000);
  });
});
