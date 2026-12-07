'use client';

import React, { useRef, useState } from 'react';
import {
  OfflineAnalyticsError,
  readOfflineAnalyticsFile,
} from '../lib/backtest-risk';
import {
  parseM22PayoffOutput,
  parseM23StressReport,
  M23_STRESS_REPORT_MAX_BYTES,
  type ExpirationPayoff,
  type M22StructureAnalysis,
  type M23StressReport,
  type StressCoverage,
  type StressGreeks,
  type StressValuation,
} from '../lib/payoff-stress';

type LoadState<T> =
  | { status: 'empty' | 'loading' }
  | { status: 'error'; message: string }
  | { status: 'loaded'; name: string; report: T };

const EMPTY = { status: 'empty' } as const;

function reportError(error: unknown): string {
  if (error instanceof OfflineAnalyticsError && error.code === 'too_large') return 'Report exceeds its local size limit.';
  if (error instanceof OfflineAnalyticsError && error.code === 'invalid_encoding') return 'File is not valid UTF-8 text.';
  return 'Report was not accepted. Check its schema and values, then select it again.';
}

function localFileName(name: string): string {
  const safe = name.replace(/[\u0000-\u001f\u007f]/g, '?').slice(0, 120);
  return safe || 'selected JSON file';
}

function formatNumber(value: number, digits = 5): string {
  return new Intl.NumberFormat('en-US', { maximumFractionDigits: digits, maximumSignificantDigits: 9 }).format(value);
}

function FileControl({ id, label, input, onChange, onClear, disabled }: {
  id: string; label: string; input: React.RefObject<HTMLInputElement | null>;
  onChange: (event: React.ChangeEvent<HTMLInputElement>) => void; onClear: () => void; disabled: boolean;
}) {
  const buttonName = id === 'm22-payoff-file' ? 'Clear payoff file' : 'Clear stress report';
  return <div className="gelt-risk-file-control">
    <label htmlFor={id}>{label}</label>
    <input ref={input} id={id} type="file" accept="application/json,.json" onChange={onChange} />
    <button type="button" onClick={onClear} disabled={disabled}>{buttonName}</button>
  </div>;
}

function Provenance({ name, kind }: { name: string; kind: 'm22' | 'm23' }) {
  return <p className="gelt-risk-provenance">
    <strong>Selected local file:</strong> <span>{name}</span><br />
    {kind === 'm22'
      ? 'M22 payoff output includes no source, underlying, expiration, or market assumptions. Origin and completeness are unverified.'
      : 'M23 data basis: caller_supplied_unverified. Positions, spot, rate, yield, IV inputs, and shock axes were not source-verified.'}
  </p>;
}

function PayoffLimitCard({ label, limit, units }: { label: string; limit: ExpirationPayoff['MaxProfit']; units: string }) {
  return <div className="gelt-risk-metric">
    <dt>{label}</dt>
    <dd>{limit.Unbounded ? <span className="gelt-risk-unavailable">Unbounded</span> : formatNumber(limit.Value)} <span>{units}</span></dd>
    <p>{limit.Unbounded ? 'The M22 output marks this tail as unbounded; its finite value field is ignored.' : 'Signed expiration payoff extremum from the selected M22 output.'}</p>
  </div>;
}

function GreeksList({ values, source, coverage }: {
  values: M22StructureAnalysis['NetGreeks'] | StressGreeks | null; source: 'm22' | 'm23'; coverage?: StressCoverage;
}) {
  const missing = coverage?.missing_position_ids ?? [];
  const labels = source === 'm22'
    ? (() => {
      const item = values as M22StructureAnalysis['NetGreeks'];
      return [
        ['Delta', item?.Delta ?? null, 'quote units / underlying unit'],
        ['Gamma', item?.Gamma ?? null, 'quote units / underlying unit²'],
        ['Theta', item?.Theta ?? null, 'quote units / model year'],
        ['Vega', item?.Vega ?? null, 'quote units / absolute 1.0 IV'],
        ['Rho', item?.Rho ?? null, 'quote units / absolute 1.0 rate'],
      ] as const;
    })()
    : (() => {
      const item = values as StressGreeks | null;
      return [
        ['Delta', item?.delta ?? null, 'caller quote units / underlying unit'],
        ['Gamma', item?.gamma ?? null, 'caller quote units / underlying unit²'],
        ['Theta', item?.theta ?? null, 'caller quote units / model year'],
        ['Vega', item?.vega ?? null, 'caller quote units / absolute 1.0 IV'],
        ['Rho', item?.rho ?? null, 'caller quote units / absolute 1.0 rate'],
      ] as const;
    })();
  return <>
    <dl className="gelt-risk-metrics gelt-payoff-greeks">
      {labels.map(([label, value, unit]) => <div className="gelt-risk-metric" key={label}>
        <dt>{label}</dt><dd>{value === null ? <span className="gelt-risk-unavailable">Unavailable</span> : formatNumber(value)} <span>{unit}</span></dd>
        {value === null && <p>{coverage ? `${coverage.available_count} of ${coverage.required_count} positions available.` : 'M22 records Greeks as unavailable at exact expiration.'}</p>}
      </div>)}
    </dl>
    {missing.length > 0 && <p className="gelt-risk-missing">Missing position IDs: {missing.join(', ')}</p>}
  </>;
}

function ExpirationPayoffView({ payoff }: { payoff: ExpirationPayoff }) {
  const units = 'caller quote × quantity × multiplier units';
  return <>
    <dl className="gelt-risk-metrics">
      <PayoffLimitCard label="Maximum profit" limit={payoff.MaxProfit} units={units} />
      <PayoffLimitCard label="Maximum loss" limit={payoff.MaxLoss} units={units} />
    </dl>
    <section className="gelt-risk-metric-group" aria-labelledby="m22-breakeven-heading">
      <h3 id="m22-breakeven-heading">Break-even regions</h3>
      <p>Underlying terminal spot values in the M22 output&apos;s quote units. No currency or underlying label is included.</p>
      {payoff.BreakEvenRegions.length === 0
        ? <p className="gelt-risk-state">No break-even region is recorded in this output.</p>
        : <ul className="gelt-payoff-break-evens">{payoff.BreakEvenRegions.map((region, index) => <li key={`${region.LowerSpot}-${region.UpperSpot}-${index}`}>
          {region.LowerSpot === region.UpperSpot && !region.UpperUnbounded
            ? `Spot ${formatNumber(region.LowerSpot)}`
            : `[${formatNumber(region.LowerSpot)}, ${region.UpperUnbounded ? 'unbounded' : formatNumber(region.UpperSpot)}${region.UpperUnbounded ? ')' : ']'}`}
        </li>)}</ul>}
    </section>
  </>;
}

function M22Panel() {
  const [state, setState] = useState<LoadState<ReturnType<typeof parseM22PayoffOutput>>>(EMPTY);
  const input = useRef<HTMLInputElement>(null);
  const generation = useRef(0);
  async function selectFile(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    if (!file) return;
    const current = ++generation.current;
    setState({ status: 'loading' });
    try {
      const report = parseM22PayoffOutput(await readOfflineAnalyticsFile(file));
      if (current === generation.current) setState({ status: 'loaded', name: localFileName(file.name), report });
    } catch (error) {
      if (current === generation.current) setState({ status: 'error', message: reportError(error) });
    }
  }
  function clear() {
    generation.current++;
    if (input.current) input.current.value = '';
    setState(EMPTY);
  }
  return <section className="gelt-risk-card" aria-labelledby="m22-heading">
    <div className="gelt-risk-card-heading"><p className="gelt-eyebrow">M22 · RECORDED PAYOFF</p><h2 id="m22-heading">Expiration payoff</h2></div>
    <p className="gelt-risk-description">Load one <code>pricing.ExpirationPayoff</code> or <code>pricing.StructureAnalysis</code> JSON result. This viewer displays the recorded output and does not analyze legs again.</p>
    <FileControl id="m22-payoff-file" label="Select M22 payoff or structure JSON (up to 1 MiB)" input={input} onChange={selectFile} onClear={clear} disabled={state.status === 'empty'} />
    {state.status === 'empty' && <p className="gelt-risk-state" role="status">No M22 payoff output supplied. Profit, loss, break-even, model value, and Greeks are unavailable.</p>}
    {state.status === 'loading' && <p className="gelt-risk-state" role="status">Reading the selected file locally…</p>}
    {state.status === 'error' && <p className="gelt-risk-state" role="alert">{state.message}</p>}
    {state.status === 'loaded' && <>
      <Provenance name={state.name} kind="m22" />
      <ExpirationPayoffView payoff={state.report.kind === 'analysis' ? state.report.analysis.Expiration : state.report.payoff} />
      {state.report.kind === 'analysis' && <section className="gelt-risk-metric-group" aria-labelledby="m22-analysis-heading">
        <h3 id="m22-analysis-heading">Recorded model value and net Greeks</h3>
        <dl className="gelt-risk-metrics">
          <div className="gelt-risk-metric"><dt>Net model value</dt><dd>{formatNumber(state.report.analysis.NetModelValue)} <span>caller quote × quantity × multiplier units</span></dd>
            <p>Currency, spot, maturity, rates, yield, and per-leg IV assumptions are not embedded in this M22 result.</p></div>
        </dl>
        <GreeksList values={state.report.analysis.NetGreeks} source="m22" />
      </section>}
    </>}
  </section>;
}

function CoverageText({ coverage }: { coverage: StressCoverage }) {
  return <p>Coverage: {coverage.available_count} of {coverage.required_count} positions.
    {coverage.missing_position_ids.length > 0 && <span className="gelt-risk-missing"> Missing: {coverage.missing_position_ids.join(', ')}</span>}
  </p>;
}

function Valuation({ valuation, heading }: { valuation: StressValuation; heading: string }) {
  return <section className="gelt-risk-metric-group" aria-label={heading}>
    <h4>{heading}</h4>
    <dl className="gelt-risk-metrics">
      <div className="gelt-risk-metric"><dt>Net model value</dt><dd>{valuation.net_model_value === null ? <span className="gelt-risk-unavailable">Unavailable</span> : formatNumber(valuation.net_model_value)} <span>caller quote × quantity × multiplier units</span></dd>
        <CoverageText coverage={valuation.value_coverage} />
      </div>
    </dl>
    <h5>Net Greeks · caller quote units</h5>
    <GreeksList values={valuation.net_greeks} source="m23" coverage={valuation.greeks_coverage} />
    {valuation.issues.length > 0 && <details className="gelt-stress-issues"><summary>Unavailable reasons ({valuation.issues.length})</summary>
      <ul>{valuation.issues.map(issue => <li key={`${issue.position_id}-${issue.metric}`}>{issue.position_id} · {issue.metric}: {issue.reason}</li>)}</ul>
    </details>}
  </section>;
}

function StressDiagnostics({ report }: { report: M23StressReport }) {
  return <section className="gelt-risk-metric-group" aria-labelledby="m23-diagnostics-heading">
    <h3 id="m23-diagnostics-heading">Descriptive supplied-IV diagnostics</h3>
    <p>These summaries describe supplied IV observations. They do not fit or interpolate a surface, forecast outcomes, or recommend trades.</p>
    <p className="gelt-options-scroll-hint">Scroll horizontally within each diagnostics table to inspect every column.</p>
    <div className="gelt-stress-table-scroll" role="region" aria-label="Implied volatility skew diagnostics" tabIndex={0}>
      <table className="gelt-stress-table">
        <caption>Skew by expiry and option type · IV values are annualized decimals; slope is decimal IV per unit log-moneyness.</caption>
        <thead><tr><th>Expiration</th><th>Type</th><th>Strikes</th><th>Min IV</th><th>Median IV</th><th>Max IV</th><th>Slope</th><th>Status</th></tr></thead>
        <tbody>{report.iv_diagnostics.skew.map((item, index) => <tr key={`${item.expiration}-${item.option_type}-${index}`}>
          <td>{item.expiration}</td><td>{item.option_type}</td><td>{item.distinct_strike_count}</td><td>{formatNumber(item.minimum_iv)}</td><td>{formatNumber(item.median_iv)}</td><td>{formatNumber(item.maximum_iv)}</td>
          <td>{item.slope_per_log_moneyness === null ? 'Unavailable' : formatNumber(item.slope_per_log_moneyness)}</td><td>{item.status}</td>
        </tr>)}</tbody>
      </table>
      {report.iv_diagnostics.skew.length === 0 && <p className="gelt-risk-state">No skew diagnostics are present in the report.</p>}
    </div>
    <div className="gelt-stress-table-scroll" role="region" aria-label="Implied volatility term structure" tabIndex={0}>
      <table className="gelt-stress-table">
        <caption>Term structure · days use the report&apos;s ACT/365 calendar convention; slope is decimal IV per year.</caption>
        <thead><tr><th>Expiration</th><th>Days</th><th>Observations</th><th>Min IV</th><th>Median IV</th><th>Max IV</th></tr></thead>
        <tbody>{report.iv_diagnostics.term_structure.points.map(point => <tr key={point.expiration}>
          <td>{point.expiration}</td><td>{formatNumber(point.days_to_expiration)}</td><td>{point.observation_count}</td><td>{formatNumber(point.minimum_iv)}</td><td>{formatNumber(point.median_iv)}</td><td>{formatNumber(point.maximum_iv)}</td>
        </tr>)}</tbody>
      </table>
      <p>Term slope: {report.iv_diagnostics.term_structure.slope_per_year === null ? 'Unavailable' : formatNumber(report.iv_diagnostics.term_structure.slope_per_year)} decimal IV / year · {report.iv_diagnostics.term_structure.status}</p>
    </div>
  </section>;
}

function StressGrid({ report }: { report: M23StressReport }) {
  return <section className="gelt-risk-metric-group" aria-labelledby="m23-grid-heading">
    <h3 id="m23-grid-heading">Stress-test grid</h3>
    <p>Spot and net values use caller quote units. Net Greeks use caller quote units: delta per underlying unit, gamma per squared underlying unit, theta per model year, vega per absolute 1.0 IV change, and rho per absolute 1.0 rate change. IV shifts are additive decimal changes; decay is elapsed 24-hour days. Change is scenario net model value minus the complete reference value.</p>
    <p className="gelt-options-scroll-hint">Scroll horizontally within the table to inspect every column.</p>
    <div className="gelt-stress-table-scroll" role="region" aria-label="Stress scenario grid" tabIndex={0}>
      <table className="gelt-stress-table gelt-stress-scenario-table">
        <caption>{report.scenarios.length} supplied scenarios · reference spot {formatNumber(report.reference_spot)} · unit labels come from M23 and no currency is encoded.</caption>
        <thead><tr><th>Spot</th><th>Spot ×</th><th>IV shift</th><th>Decay days</th><th>Net value</th><th>Change</th><th>Value coverage</th><th>Net Greeks · delta / gamma / theta / vega / rho</th><th>Recorded unavailable reasons</th></tr></thead>
        <tbody>{report.scenarios.map((scenario, index) => <tr key={`${scenario.spot_multiplier}-${scenario.volatility_shift}-${scenario.decay_days}`}>
          <td>{formatNumber(scenario.spot)}</td><td>{formatNumber(scenario.spot_multiplier)}</td><td>{formatNumber(scenario.volatility_shift)}</td><td>{formatNumber(scenario.decay_days)}</td>
          <td>{scenario.net_model_value === null ? <span className="gelt-risk-unavailable">Unavailable</span> : formatNumber(scenario.net_model_value)}<small>{scenario.model_value_status}</small></td>
          <td>{scenario.net_value_change === null ? <span className="gelt-risk-unavailable">Unavailable</span> : formatNumber(scenario.net_value_change)}</td>
          <td>{scenario.value_coverage.available_count}/{scenario.value_coverage.required_count}{scenario.value_coverage.missing_position_ids.length > 0 && <small>Missing: {scenario.value_coverage.missing_position_ids.join(', ')}</small>}</td>
          <td>{scenario.net_greeks === null ? <span className="gelt-risk-unavailable">Unavailable</span> : [scenario.net_greeks.delta, scenario.net_greeks.gamma, scenario.net_greeks.theta, scenario.net_greeks.vega, scenario.net_greeks.rho].map(formatNumber).join(' / ')}
            <small>{scenario.greeks_coverage.available_count}/{scenario.greeks_coverage.required_count} Greek inputs available{scenario.greeks_coverage.missing_position_ids.length > 0 ? ` · missing: ${scenario.greeks_coverage.missing_position_ids.join(', ')}` : ''}</small></td>
          <td>{scenario.issues.length === 0 ? 'None recorded' : scenario.issues.map(issue => `${issue.position_id} · ${issue.metric}: ${issue.reason}`).join('; ')}</td>
        </tr>)}</tbody>
      </table>
    </div>
  </section>;
}

function M23Panel() {
  const [state, setState] = useState<LoadState<M23StressReport>>(EMPTY);
  const input = useRef<HTMLInputElement>(null);
  const generation = useRef(0);
  async function selectFile(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    if (!file) return;
    const current = ++generation.current;
    setState({ status: 'loading' });
    try {
      const report = parseM23StressReport(await readOfflineAnalyticsFile(file, M23_STRESS_REPORT_MAX_BYTES));
      if (current === generation.current) setState({ status: 'loaded', name: localFileName(file.name), report });
    } catch (error) {
      if (current === generation.current) setState({ status: 'error', message: reportError(error) });
    }
  }
  function clear() {
    generation.current++;
    if (input.current) input.current.value = '';
    setState(EMPTY);
  }
  return <section className="gelt-risk-card gelt-stress-card" aria-labelledby="m23-heading">
    <div className="gelt-risk-card-heading"><p className="gelt-eyebrow">M23 · RECORDED OFFLINE STRESS REPORT</p><h2 id="m23-heading">Stress-test grid</h2></div>
    <p className="gelt-risk-description">Load one <code>gelt stress-test INPUT.json</code> report. This view displays its reference, supplied scenarios and IV diagnostics; it does not rerun pricing.</p>
    <FileControl id="m23-stress-file" label="Select M23 stress report JSON (up to 8 MiB)" input={input} onChange={selectFile} onClear={clear} disabled={state.status === 'empty'} />
    {state.status === 'empty' && <p className="gelt-risk-state" role="status">No M23 stress report supplied. Reference values, grid cells, diagnostics, and coverage are unavailable.</p>}
    {state.status === 'loading' && <p className="gelt-risk-state" role="status">Reading the selected file locally…</p>}
    {state.status === 'error' && <p className="gelt-risk-state" role="alert">{state.message}</p>}
    {state.status === 'loaded' && <>
      <Provenance name={state.name} kind="m23" />
      <p className="gelt-risk-scope">Underlying label: <strong>{state.report.underlying}</strong> · as-of: <strong>{state.report.as_of}</strong> · reference spot: <strong>{formatNumber(state.report.reference_spot)}</strong> · supplied positions: <strong>{state.report.position_count}</strong></p>
      <Valuation valuation={state.report.reference.valuation} heading={`Reference valuation at spot ${formatNumber(state.report.reference.spot)}`} />
      <StressGrid report={state.report} />
      <StressDiagnostics report={state.report} />
    </>}
  </section>;
}

export default function PayoffStressView() {
  return <main className="gelt-backtest-risk gelt-payoff-stress" aria-labelledby="payoff-stress-title">
    <header className="gelt-intro">
      <p className="gelt-eyebrow">OFFLINE ANALYTICS · READ ONLY</p>
      <h1 id="payoff-stress-title">Payoff &amp; Stress-Test Grid</h1>
      <p>Inspect explicitly selected M22 payoff and M23 stress outputs. No report is loaded by default; each displayed value comes from a selected local JSON file.</p>
    </header>
    <section className="gelt-boundary" aria-label="Analytics source and authority">
      <strong>LOCAL FILES ONLY · NO TRADING AUTHORITY</strong>
      <p>Selected files are parsed in this browser tab and are not uploaded. Source authenticity and completeness are unverified. This view does not load account or market data, calculate new values, recommend actions, or connect to decision or execution paths.</p>
    </section>
    <div className="gelt-offline-report-grid gelt-payoff-stress-panels">
      <M22Panel />
      <M23Panel />
    </div>
  </main>;
}
