'use client';

import { useState } from 'react';
import styles from './ReportDirectoryView.module.css';
import { loadReportDirectory, ReportDirectoryError, type LoadedLocalReport, type OptionsChainReport, type ShadowStatusReport } from '../lib/report-directory';
import type { M20PortfolioRiskReport, PortfolioMetric } from '../lib/backtest-risk';
import type { M23StressReport, StressCoverage } from '../lib/payoff-stress';

type DirectoryHandle = Parameters<typeof loadReportDirectory>[0];
type DirectoryWindow = Window & { showDirectoryPicker?: (options: { mode: 'read' }) => Promise<DirectoryHandle> };

function errorMessage(error: unknown): string {
  if (error instanceof ReportDirectoryError) {
    if (error.code === 'unsupported') return 'This browser does not support safe local directory reading. No file fallback is enabled.';
    if (error.code === 'too_large') return 'A report exceeds its size limit. No report from this directory was loaded.';
    if (error.code === 'invalid_encoding') return 'A report is not valid UTF-8. No report from this directory was loaded.';
    if (error.code === 'entry_unavailable') return 'A selected report could not be read. No report from this directory was loaded.';
    return 'A report is malformed or does not match its saved CLI schema. No report from this directory was loaded.';
  }
  if (error instanceof DOMException && error.name === 'AbortError') return 'Directory selection was cancelled.';
  return 'The selected directory could not be read. No report from this directory was loaded.';
}

function Metric({ label, metric }: { label: string; metric: PortfolioMetric }) {
  return <div className={styles.metric}>
    <dt>{label}</dt><dd>{metric.value === null ? 'N/A — unavailable' : String(metric.value)}</dd>
    <small>Coverage {metric.coverage.available_count}/{metric.coverage.required_count}</small>
    {metric.coverage.missing_items.length > 0 && <small>Missing: {metric.coverage.missing_items.join(', ')}</small>}
  </div>;
}

function ChainPanel({ report }: { report: OptionsChainReport }) {
  const missingFields = report.rows.reduce((sum, row) => sum + [row.quote, row.trade, row.iv, row.delta, row.gamma, row.theta, row.vega, row.rho].filter(value => value === 'N/A').length, 0);
  return <article className={styles.panel} aria-labelledby="options-chain-heading">
    <h2 id="options-chain-heading">Options chain</h2>
    <p className={styles.provenance}>Saved CLI metadata: {report.underlying} · {report.expiry} · {report.feed} feed. Feed entitlement, freshness, and report authenticity are not independently verified.</p>
    <dl className={styles.facts}>
      <div><dt>Records</dt><dd>{report.records}</dd></div><div><dt>Completed pages</dt><dd>{report.pages}</dd></div>
      <div><dt>Missing snapshot records</dt><dd>{report.missing_snapshots}</dd></div><div><dt>Unavailable quote / trade / Greek fields</dt><dd>{missingFields}</dd></div>
      {report.strike_min !== undefined && <div><dt>Minimum strike filter</dt><dd>{report.strike_min}</dd></div>}
      {report.strike_max !== undefined && <div><dt>Maximum strike filter</dt><dd>{report.strike_max}</dd></div>}
      {report.type !== undefined && <div><dt>Option type filter</dt><dd>{report.type}</dd></div>}
    </dl>
    <p className={styles.note}>N/A remains unavailable, never zero. Pages, record count, feed and requested filters were checked against the saved report text.</p>
    {report.rows.length > 0 ? <div className={styles.tableScroll} role="region" aria-label="Saved options chain rows" tabIndex={0}>
      <table><caption>Saved read-only observations</caption><thead><tr><th scope="col">Contract</th><th scope="col">Quote</th><th scope="col">Trade</th><th scope="col">IV</th><th scope="col">Delta</th><th scope="col">Gamma</th><th scope="col">Theta</th><th scope="col">Vega</th><th scope="col">Rho</th></tr></thead>
        <tbody>{report.rows.map(row => <tr key={row.symbol}><th scope="row">{row.symbol}</th><td>{row.quote}</td><td>{row.trade}</td><td>{row.iv}</td><td>{row.delta}</td><td>{row.gamma}</td><td>{row.theta}</td><td>{row.vega}</td><td>{row.rho}</td></tr>)}</tbody>
      </table>
    </div> : <p className={styles.note}>The saved report contains zero matching records.</p>}
  </article>;
}

function RiskPanel({ report }: { report: M20PortfolioRiskReport }) {
  const metrics: Array<[string, PortfolioMetric]> = [
    ['Net delta', report.net_greeks.delta], ['Net gamma', report.net_greeks.gamma], ['Net theta', report.net_greeks.theta], ['Net vega', report.net_greeks.vega],
    ['Gross option market value (USD)', report.exposure.gross_option_market_value_usd], ['Net option market value (USD)', report.exposure.net_option_market_value_usd],
    ['Gross delta adjusted exposure (USD)', report.exposure.gross_delta_adjusted_exposure_usd], ['Net delta adjusted exposure (USD)', report.exposure.net_delta_adjusted_exposure_usd],
    ['Absolute net delta adjusted exposure (USD)', report.exposure.absolute_net_delta_adjusted_exposure_usd], ['Drawdown (%)', report.drawdown_pct],
  ];
  return <article className={styles.panel} aria-labelledby="risk-report-heading">
    <h2 id="risk-report-heading">Portfolio risk report</h2>
    <p className={styles.provenance}>Caller-supplied, unverified report · {report.position_count} positions. Limit labels are descriptive and do not enable or block any action.</p>
    <dl className={styles.metrics}>{metrics.map(([label, metric]) => <Metric key={label} label={label} metric={metric} />)}</dl>
    <h3>Informational limit evaluations</h3>
    <ul className={styles.list}>{report.limit_evaluations.map(item => <li key={item.metric}><strong>{item.metric.replaceAll('_', ' ')}: {item.status}</strong><span>Value {item.value === null ? 'N/A — unavailable' : item.value} · limit {item.limit === null ? 'not configured' : item.limit}</span>{item.coverage.missing_items.length > 0 && <span>Missing: {item.coverage.missing_items.join(', ')}</span>}</li>)}</ul>
  </article>;
}

function stressCoverage(coverage: StressCoverage): string {
  return `${coverage.available_count}/${coverage.required_count} available` + (coverage.missing_position_ids.length ? `; missing ${coverage.missing_position_ids.join(', ')}` : '');
}

function StressPanel({ report }: { report: M23StressReport }) {
  const missingScenarioCount = report.scenarios.filter(scenario => scenario.model_value_status === 'unavailable' || scenario.value_coverage.available_count < scenario.value_coverage.required_count || scenario.greeks_coverage.available_count < scenario.greeks_coverage.required_count).length;
  return <article className={styles.panel} aria-labelledby="stress-report-heading">
    <h2 id="stress-report-heading">Stress test</h2>
    <p className={styles.provenance}>Caller-supplied, unverified report · {report.underlying} · as of {report.as_of} · reference spot {report.reference_spot}.</p>
    <dl className={styles.facts}><div><dt>Positions</dt><dd>{report.position_count}</dd></div><div><dt>Scenarios</dt><dd>{report.scenarios.length}</dd></div><div><dt>Scenarios with unavailable coverage</dt><dd>{missingScenarioCount}</dd></div><div><dt>IV skew status</dt><dd>{report.iv_diagnostics.skew.map(item => `${item.expiration} ${item.option_type}: ${item.status}`).join('; ') || 'N/A'}</dd></div><div><dt>IV term structure status</dt><dd>{report.iv_diagnostics.term_structure.status}</dd></div></dl>
    <p>Reference model value: {report.reference.valuation.net_model_value === null ? 'N/A — unavailable' : report.reference.valuation.net_model_value}. Value coverage: {stressCoverage(report.reference.valuation.value_coverage)}. Greeks coverage: {stressCoverage(report.reference.valuation.greeks_coverage)}.</p>
    <div className={styles.tableScroll} role="region" aria-label="Saved stress scenarios" tabIndex={0}><table><caption>Scenario values and missingness</caption><thead><tr><th scope="col">Spot multiplier</th><th scope="col">IV shift</th><th scope="col">Decay days</th><th scope="col">Spot</th><th scope="col">Model value</th><th scope="col">Value coverage</th><th scope="col">Greeks coverage</th><th scope="col">Net change</th></tr></thead><tbody>{report.scenarios.map((row, index) => <tr key={`${row.spot_multiplier}-${row.volatility_shift}-${row.decay_days}-${index}`}><td>{row.spot_multiplier}</td><td>{row.volatility_shift}</td><td>{row.decay_days}</td><td>{row.spot}</td><td>{row.net_model_value === null ? 'N/A — unavailable' : row.net_model_value}</td><td>{stressCoverage(row.value_coverage)}</td><td>{stressCoverage(row.greeks_coverage)}</td><td>{row.net_value_change === null ? 'N/A — unavailable' : row.net_value_change}</td></tr>)}</tbody></table></div>
    <p className={styles.note}>Unavailable model values and Greeks remain unavailable. These caller-supplied scenarios are not recommendations.</p>
  </article>;
}

function ShadowPanel({ report }: { report: ShadowStatusReport }) {
  const pnl = (value: number | null, known: number, count: number) => value === null ? `N/A — ${known}/${count} P&L values known` : `${value} (${known}/${count} known)`;
  return <article className={styles.panel} aria-labelledby="shadow-status-heading">
    <h2 id="shadow-status-heading">Recorded shadow status</h2>
    <p className={styles.provenance}>Recorded simulation journal summary only. No current account, market refresh, or capital-integrity state is asserted.</p>
    <dl className={styles.facts}><div><dt>Entries</dt><dd>{report.entry_count}</dd></div><div><dt>Open</dt><dd>{report.open_count}</dd></div><div><dt>Closed</dt><dd>{report.closed_count}</dd></div><div><dt>Open simulated P&amp;L (USD)</dt><dd>{pnl(report.open_simulated_pnl_usd, report.open_pnl_known_count, report.open_count)}</dd></div><div><dt>Closed simulated P&amp;L (USD)</dt><dd>{pnl(report.closed_simulated_pnl_usd, report.closed_pnl_known_count, report.closed_count)}</dd></div></dl>
  </article>;
}

function ReportPanel({ item }: { item: LoadedLocalReport }) {
  switch (item.kind) {
    case 'options-chain': return <ChainPanel report={item.report} />;
    case 'risk-report': return <RiskPanel report={item.report} />;
    case 'stress-test': return <StressPanel report={item.report} />;
    case 'shadow-status': return <ShadowPanel report={item.report} />;
  }
}

export default function ReportDirectoryView() {
  const [reports, setReports] = useState<LoadedLocalReport[]>([]);
  const [status, setStatus] = useState('Choose a local directory containing saved report JSON files. Only four exact top-level filenames are read; nested folders, other files and network sources are ignored.');
  const [busy, setBusy] = useState(false);

  async function chooseDirectory() {
    const picker = (window as DirectoryWindow).showDirectoryPicker;
    if (!picker) {
      setReports([]);
      setStatus(errorMessage(new ReportDirectoryError('unsupported')));
      return;
    }
    setBusy(true);
    setReports([]);
    try {
      const handle = await picker({ mode: 'read' });
      const next = await loadReportDirectory(handle);
      setReports(next);
      setStatus(next.length ? `Loaded ${next.length} validated local report${next.length === 1 ? '' : 's'}. Files were read in the browser and were not uploaded.` : 'No supported report JSON files were found at the selected directory level.');
    } catch (error) {
      setStatus(errorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  return <main className={styles.main} aria-labelledby="report-directory-title">
    <header className={styles.intro}><p className={styles.eyebrow}>LOCAL REPORT VIEWER</p><h1 id="report-directory-title">Saved reports</h1>
      <p>Inspect read-only JSON reports selected from your device. The browser reads only <code>options-chain.json</code>, <code>risk-report.json</code>, <code>stress-test.json</code>, and <code>shadow-status.json</code> from the selected directory’s top level.</p>
      <p>No files are uploaded or written. The viewer does not use network data, account credentials, or trading controls. N/A and partial coverage stay unavailable.</p>
      <button type="button" onClick={chooseDirectory} disabled={busy}>{busy ? 'Reading reports…' : 'Choose report directory'}</button>
      <p className={styles.limits}>Per-file limits: options chain 4 MiB, risk report 1 MiB, stress test 8 MiB, shadow status 1 MiB. Directory total limit: 14 MiB.</p>
    </header>
    <p className={styles.status} role="status" aria-live="polite">{status}</p>
    {reports.length > 0 && <section className={styles.reports} aria-label="Validated local reports">{reports.map(item => <ReportPanel key={item.kind} item={item} />)}</section>}
  </main>;
}
