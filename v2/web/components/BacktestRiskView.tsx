'use client';

import React, { useRef, useState } from 'react';
import {
  M20_PORTFOLIO_REPORT_MAX_BYTES,
  OFFLINE_ANALYTICS_MAX_BYTES,
  OfflineAnalyticsError,
  parseM19BacktestResult,
  parseM20PortfolioRiskReport,
  readOfflineAnalyticsFile,
  type M19BacktestResult,
  type M20PortfolioRiskReport,
  type PortfolioMetric,
} from '../lib/backtest-risk';

type LoadState<T> =
  | { status: 'empty' | 'loading' }
  | { status: 'error'; message: string }
  | { status: 'loaded'; name: string; report: T };

const EMPTY = { status: 'empty' } as const;

function reportError(error: unknown, maximumBytes = OFFLINE_ANALYTICS_MAX_BYTES): string {
  if (error instanceof OfflineAnalyticsError && error.code === 'too_large') {
    const limitMiB = maximumBytes / (1 << 20);
    return `Report exceeds the local ${limitMiB} MiB limit.`;
  }
  if (error instanceof OfflineAnalyticsError && error.code === 'invalid_encoding') return 'File is not valid UTF-8 text.';
  return 'Report was not accepted. Check its schema and values, then select it again.';
}

function localFileName(name: string): string {
  const safe = name.replace(/[\u0000-\u001f\u007f]/g, '?').slice(0, 120);
  return safe || 'selected JSON file';
}

function formatNumber(value: number, digits = 4): string {
  return new Intl.NumberFormat('en-US', { maximumFractionDigits: digits, maximumSignificantDigits: 9 }).format(value);
}

function formatUSD(value: number): string {
  return new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 2 }).format(value);
}

function Metric({ label, value, unit, note }: { label: string; value: number | null; unit: string; note?: string }) {
  return <div className="gelt-risk-metric">
    <dt>{label}</dt>
    <dd>{value === null ? <><span className="gelt-risk-unavailable">Unavailable</span> <span>{unit}</span></> : <>{formatNumber(value)} <span>{unit}</span></>}</dd>
    {note && <p>{note}</p>}
  </div>;
}

function PortfolioMetricCard({ label, metric, unit, usd = false, unitNote }: {
  label: string; metric: PortfolioMetric; unit: string; usd?: boolean; unitNote?: string;
}) {
  const { coverage } = metric;
  const value = metric.value === null ? null : (usd ? formatUSD(metric.value) : formatNumber(metric.value));
  const coverageText = `Available for ${coverage.available_count} of ${coverage.required_count} required inputs.`;
  return <div className="gelt-risk-metric">
    <dt>{label}</dt>
    <dd>{value === null ? <><span className="gelt-risk-unavailable">Unavailable</span> <span>{unit}</span></> : <>{value} <span>{unit}</span></>}</dd>
    <p>{coverageText}{unitNote ? ` ${unitNote}` : ''}</p>
    {coverage.missing_items.length > 0 && <p className="gelt-risk-missing">Missing: {coverage.missing_items.slice(0, 5).join(', ')}{coverage.missing_items.length > 5 ? `, and ${coverage.missing_items.length - 5} more` : ''}</p>}
  </div>;
}

function Provenance({ name, kind }: { name: string; kind: 'm19' | 'm20' }) {
  return <p className="gelt-risk-provenance">
    <strong>Selected local file:</strong> <span>{name}</span><br />
    {kind === 'm19'
      ? 'The M19 Result type contains no source, symbol, strategy, or date provenance; origin is unverified.'
      : 'M20 data basis: caller_supplied_unverified. The supplied positions, chain values, and equity were not source-verified.'}
  </p>;
}

function M19Panel() {
  const [state, setState] = useState<LoadState<M19BacktestResult>>(EMPTY);
  const input = useRef<HTMLInputElement>(null);
  const generation = useRef(0);
  async function selectFile(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    if (!file) return;
    const current = ++generation.current;
    setState({ status: 'loading' });
    try {
      const text = await readOfflineAnalyticsFile(file);
      const report = parseM19BacktestResult(text);
      if (current === generation.current) setState({ status: 'loaded', name: localFileName(file.name), report });
    } catch (error) {
      if (current === generation.current) setState({ status: 'error', message: reportError(error, OFFLINE_ANALYTICS_MAX_BYTES) });
    }
  }
  function clear() {
    generation.current++;
    if (input.current) input.current.value = '';
    setState(EMPTY);
  }
  return <section className="gelt-risk-card" aria-labelledby="m19-heading">
    <div className="gelt-risk-card-heading"><p className="gelt-eyebrow">M19 · RECORDED BACKTEST</p><h2 id="m19-heading">Backtest result</h2></div>
    <p className="gelt-risk-description">Load one M19 <code>backtest.Result</code> JSON snapshot. The viewer does not rerun a strategy or backtest.</p>
    <div className="gelt-risk-file-control">
      <label htmlFor="m19-result-file">Select M19 Result JSON (up to 1 MiB)</label>
      <input ref={input} id="m19-result-file" type="file" accept="application/json,.json" onChange={selectFile} />
      <button type="button" onClick={clear} disabled={state.status === 'empty'}>Clear backtest file</button>
    </div>
    {state.status === 'empty' && <p className="gelt-risk-state" role="status">No M19 result supplied. Backtest metrics are unavailable.</p>}
    {state.status === 'loading' && <p className="gelt-risk-state" role="status">Reading the selected file locally…</p>}
    {state.status === 'error' && <p className="gelt-risk-state" role="alert">{state.message}</p>}
    {state.status === 'loaded' && <>
      <Provenance name={state.name} kind="m19" />
      <dl className="gelt-risk-metrics">
        <Metric label="Bars" value={state.report.TotalBars} unit="bars" />
        <Metric label="Closed trades" value={state.report.TotalTrades} unit="trades" />
        <Metric label="Winning trades" value={state.report.WinningTrades} unit="trades" />
        <Metric label="Win rate" value={state.report.WinRate} unit="%" note="M19 records this as a percentage from 0 to 100." />
        <Metric label="Net P&L" value={state.report.NetPnL} unit="price × quantity units" note="Currency is not recorded by M19 Result." />
        <Metric label="Profit factor" value={state.report.ProfitFactor} unit="ratio" note={state.report.ProfitFactor === null ? 'The selected report marks this value unavailable.' : undefined} />
        <Metric label="Maximum drawdown" value={state.report.MaxDrawdownPct} unit="%" note="M19 uses a fixed 10,000 price × quantity unit synthetic starting balance; currency is not recorded, and this is not M20 supplied-equity drawdown." />
      </dl>
    </>}
  </section>;
}

const greekUnit = 'contract-adjusted caller Greek units';

function limitMetricName(metric: string): string {
  switch (metric) {
    case 'gross_option_market_value_usd': return 'Gross option market value';
    case 'gross_delta_adjusted_exposure_usd': return 'Gross delta-adjusted exposure';
    case 'absolute_net_delta_adjusted_exposure_usd': return 'Absolute net delta-adjusted exposure';
    case 'drawdown_pct': return 'Drawdown from supplied equity';
    default: return metric;
  }
}

function limitAmount(metric: string, value: number | null): string {
  if (value === null) return 'Value unavailable';
  return metric === 'drawdown_pct' ? `${formatNumber(value)} %` : `${formatUSD(value)} USD`;
}

function M20Panel() {
  const [state, setState] = useState<LoadState<M20PortfolioRiskReport>>(EMPTY);
  const input = useRef<HTMLInputElement>(null);
  const generation = useRef(0);
  async function selectFile(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    if (!file) return;
    const current = ++generation.current;
    setState({ status: 'loading' });
    try {
      const text = await readOfflineAnalyticsFile(file, M20_PORTFOLIO_REPORT_MAX_BYTES);
      const report = parseM20PortfolioRiskReport(text);
      if (current === generation.current) setState({ status: 'loaded', name: localFileName(file.name), report });
    } catch (error) {
      if (current === generation.current) setState({ status: 'error', message: reportError(error, M20_PORTFOLIO_REPORT_MAX_BYTES) });
    }
  }
  function clear() {
    generation.current++;
    if (input.current) input.current.value = '';
    setState(EMPTY);
  }
  return <section className="gelt-risk-card" aria-labelledby="m20-heading">
    <div className="gelt-risk-card-heading"><p className="gelt-eyebrow">M20 · CALLER-SUPPLIED PORTFOLIO REPORT</p><h2 id="m20-heading">Portfolio Greeks &amp; risk</h2></div>
    <p className="gelt-risk-description">Load a <code>gelt risk-report</code> JSON output. This view displays its recorded aggregation and informational limit comparisons only.</p>
    <div className="gelt-risk-file-control">
      <label htmlFor="m20-risk-file">Select M20 risk report JSON (up to 16 MiB)</label>
      <input ref={input} id="m20-risk-file" type="file" accept="application/json,.json" onChange={selectFile} />
      <button type="button" onClick={clear} disabled={state.status === 'empty'}>Clear portfolio report</button>
    </div>
    {state.status === 'empty' && <p className="gelt-risk-state" role="status">No M20 report supplied. Portfolio values and limit states are unavailable.</p>}
    {state.status === 'loading' && <p className="gelt-risk-state" role="status">Reading the selected file locally…</p>}
    {state.status === 'error' && <p className="gelt-risk-state" role="alert">{state.message}</p>}
    {state.status === 'loaded' && <>
      <Provenance name={state.name} kind="m20" />
      <p className="gelt-risk-scope">Supplied option positions: <strong>{state.report.position_count}</strong>. Zero values are shown only when present in the report; missing metrics stay unavailable.</p>
      <section className="gelt-risk-metric-group" aria-labelledby="m20-greeks-heading">
        <h3 id="m20-greeks-heading">Net Greeks</h3>
        <p>Inputs retain the caller&apos;s per-share convention and time units; values are scaled by signed quantity and contract multiplier.</p>
        <dl className="gelt-risk-metrics">
          <PortfolioMetricCard label="Delta" metric={state.report.net_greeks.delta} unit={greekUnit} />
          <PortfolioMetricCard label="Gamma" metric={state.report.net_greeks.gamma} unit={greekUnit} />
          <PortfolioMetricCard label="Theta" metric={state.report.net_greeks.theta} unit={greekUnit} />
          <PortfolioMetricCard label="Vega" metric={state.report.net_greeks.vega} unit={greekUnit} />
        </dl>
      </section>
      <section className="gelt-risk-metric-group" aria-labelledby="m20-exposure-heading">
        <h3 id="m20-exposure-heading">Exposure &amp; supplied-equity drawdown</h3>
        <dl className="gelt-risk-metrics">
          <PortfolioMetricCard label="Gross option market value" metric={state.report.exposure.gross_option_market_value_usd} unit="USD" usd />
          <PortfolioMetricCard label="Net option market value" metric={state.report.exposure.net_option_market_value_usd} unit="USD" usd />
          <PortfolioMetricCard label="Gross delta-adjusted exposure" metric={state.report.exposure.gross_delta_adjusted_exposure_usd} unit="USD" usd />
          <PortfolioMetricCard label="Net delta-adjusted exposure" metric={state.report.exposure.net_delta_adjusted_exposure_usd} unit="USD" usd />
          <PortfolioMetricCard label="Absolute net delta-adjusted exposure" metric={state.report.exposure.absolute_net_delta_adjusted_exposure_usd} unit="USD" usd />
          <PortfolioMetricCard label="Drawdown from supplied equity" metric={state.report.drawdown_pct} unit="%" unitNote="Calculated from the report's supplied current and peak equity; not an observed account metric." />
        </dl>
      </section>
      <section className="gelt-risk-metric-group" aria-labelledby="m20-limits-heading">
        <h3 id="m20-limits-heading">Supplied thresholds · informational</h3>
        <p>These recorded comparisons do not permit, block, recommend, or trigger any action.</p>
        <ul className="gelt-risk-limits">
          {state.report.limit_evaluations.map(item => <li key={item.metric}>
            <span>{limitMetricName(item.metric)}</span>
            <strong className={`gelt-risk-limit-${item.status}`}>{limitStatus(item.status)}</strong>
            <span>{limitAmount(item.metric, item.value)}{item.limit === null ? ' · no threshold supplied' : ` · threshold ${limitAmount(item.metric, item.limit)}`}</span>
          </li>)}
        </ul>
      </section>
    </>}
  </section>;
}

function limitStatus(status: M20PortfolioRiskReport['limit_evaluations'][number]['status']): string {
  switch (status) {
    case 'not_configured': return 'Not configured';
    case 'within_limit': return 'Within supplied limit';
    case 'exceeded': return 'Above supplied limit';
    case 'unavailable': return 'Unavailable';
  }
}

export default function BacktestRiskView() {
  return <main className="gelt-backtest-risk" aria-labelledby="backtest-risk-title">
    <header className="gelt-intro">
      <p className="gelt-eyebrow">OFFLINE ANALYTICS · READ ONLY</p>
      <h1 id="backtest-risk-title">Backtest &amp; Portfolio Greeks / Risk</h1>
      <p>Inspect explicitly selected M19 backtest results and M20 portfolio reports. No report is loaded by default.</p>
    </header>
    <section className="gelt-boundary" aria-label="Analytics source and authority">
      <strong>LOCAL FILES ONLY · NO TRADING AUTHORITY</strong>
      <p>Selected files are parsed in this browser tab and are not uploaded. Source, time range, and completeness remain unverified unless the report states otherwise. This page does not load account or market data, suggest strategies, or connect to decision or execution paths.</p>
    </section>
    <div className="gelt-offline-report-grid">
      <M19Panel />
      <M20Panel />
    </div>
  </main>;
}
