'use client';

import React, { useMemo, useRef, useState } from 'react';
import styles from './OptionsDesk.module.css';
import {
  M29_DESK_MAX_BYTES, M30_DESK_MAX_BYTES, M31_DESK_MAX_BYTES, OptionsDeskError,
  buildChainMetricPoints, buildExpirationCurve, buildRiskBars, parseM29OptionsReport,
  parseM30SpreadReport, parseM31ObservationJournal, readOptionsDeskFile,
  type ChainMetric, type M29DeskReport, type M30DeskReport, type M31Observation,
} from '../lib/options-desk';

type Loaded<T> = { name: string; report: T } | null;
const fmt = (value: number | null, digits = 4) => value === null ? 'Unavailable' : new Intl.NumberFormat('en-US', { maximumFractionDigits: digits, maximumSignificantDigits: 8 }).format(value);
const safeName = (name: string) => name.replace(/[\u0000-\u001f\u007f]/g, '?').slice(0, 100) || 'local JSON';

function FilePicker<T>({ id, label, loaded, maximum, onLoad, onClear }: {
  id: string; label: string; loaded: Loaded<T>; maximum: number;
  onLoad: (file: File) => Promise<void>; onClear: () => void;
}) {
  const [error, setError] = useState('');
  return <div className={styles.fileCard}>
    <label htmlFor={id}>{label}</label>
    <input id={id} type="file" accept="application/json,.json" onChange={async event => {
      const file = event.currentTarget.files?.[0]; event.currentTarget.value = '';
      if (!file) return;
      setError(''); try { await onLoad(file); } catch (cause) {
        setError(cause instanceof OptionsDeskError && cause.code === 'too_large' ? 'File exceeds this view’s local size limit.' : cause instanceof OptionsDeskError && cause.code === 'invalid_encoding' ? 'File is not valid UTF-8.' : 'Report was not accepted. Check its schema and values.');
      }
    }} />
    <small>Local file read · limit {Math.round(maximum / (1024 * 1024))} MiB</small>
    {loaded && <div className={styles.fileName}><span>{safeName(loaded.name)}</span><button type="button" onClick={() => { onClear(); setError(''); }}>Clear</button></div>}
    {error && <p className={styles.error} role="alert">{error}</p>}
  </div>;
}

function ChainChart({ report, metric, expiry, type }: { report: M29DeskReport; metric: ChainMetric; expiry: string; type: 'all' | 'call' | 'put' }) {
  const points = buildChainMetricPoints(report.options, metric, expiry, type);
  const available = points.filter(point => point.y !== null);
  if (!available.length) return <div className={styles.emptyChart}>No {metric.replace('_', ' ')} values are available for this selection.</div>;
  const width = 720, height = 250, pad = 38;
  const minX = Math.min(...points.map(point => point.x)), maxX = Math.max(...points.map(point => point.x));
  const minY = Math.min(...available.map(point => point.y!)), maxY = Math.max(...available.map(point => point.y!));
  const sx = (x: number) => pad + (maxX === minX ? 0.5 : (x - minX) / (maxX - minX)) * (width - 2 * pad);
  const sy = (y: number) => height - pad - (maxY === minY ? 0.5 : (y - minY) / (maxY - minY)) * (height - 2 * pad);
  return <div className={styles.chartScroll}><svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label={`${metric.replace('_', ' ')} by strike`}>
    <line x1={pad} x2={width - pad} y1={height - pad} y2={height - pad} className={styles.axis} />
    <line x1={pad} x2={pad} y1={pad} y2={height - pad} className={styles.axis} />
    <text x={pad} y={height - 8} className={styles.axisText}>{fmt(minX, 2)}</text><text x={width - pad} y={height - 8} textAnchor="end" className={styles.axisText}>{fmt(maxX, 2)}</text>
    {points.map(point => point.y === null ? <g key={point.label}><circle cx={sx(point.x)} cy={height / 2} r="4" className={styles.missingPoint}><title>{point.title} · unavailable</title></circle></g> : <circle key={point.label} cx={sx(point.x)} cy={sy(point.y)} r="5" className={styles.point}><title>{point.title}</title></circle>)}
  </svg></div>;
}

function PayoffChart({ points }: { points: Array<{ spot: number; pnl: number }> | null }) {
  if (!points) return <div className={styles.emptyChart}>Payoff curve unavailable: this view requires complete fresh quote-quality midpoint coverage and supported OCC contract symbols.</div>;
  const width = 720, height = 250, pad = 38;
  const minY = Math.min(...points.map(p => p.pnl)), maxY = Math.max(...points.map(p => p.pnl));
  const sx = (i: number) => pad + i / Math.max(points.length - 1, 1) * (width - 2 * pad);
  const sy = (y: number) => height - pad - (maxY === minY ? 0.5 : (y - minY) / (maxY - minY)) * (height - 2 * pad);
  const d = points.map((p, i) => `${i ? 'L' : 'M'} ${sx(i)} ${sy(p.pnl)}`).join(' ');
  return <div className={styles.chartScroll}><svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label="Hypothetical expiration payoff curve"><line x1={pad} x2={width - pad} y1={height - pad} y2={height - pad} className={styles.axis} /><path d={d} className={styles.payoffLine} /><text x={pad} y={height - 8} className={styles.axisText}>Lower terminal spot</text><text x={width - pad} y={height - 8} textAnchor="end" className={styles.axisText}>Higher terminal spot</text></svg></div>;
}

export default function OptionsDesk() {
  const [chain, setChain] = useState<Loaded<M29DeskReport>>(null);
  const [spreads, setSpreads] = useState<Loaded<M30DeskReport>>(null);
  const [journal, setJournal] = useState<Loaded<M31Observation[]>>(null);
  const [metric, setMetric] = useState<ChainMetric>('implied_volatility');
  const [expiry, setExpiry] = useState('all');
  const [type, setType] = useState<'all' | 'call' | 'put'>('all');
  const [structure, setStructure] = useState(0);
  const [latency, setLatency] = useState<{ parse: number | null; interaction: number | null }>({ parse: null, interaction: null });
  const selectRef = useRef<HTMLSelectElement>(null);
  const expires = useMemo(() => [...new Set(chain?.report.options.map(option => option.expiration) ?? [])].sort(), [chain]);
  const selectedStructure = spreads?.report.structures[structure] ?? null;
  const payoff = spreads ? buildExpirationCurve(spreads.report, structure) : null;
  const riskBars = buildRiskBars(selectedStructure?.risk_check ?? null);
  const timedLoad = async <T,>(file: File, parser: (source: string) => T, setter: (value: Loaded<T>) => void, limit: number) => {
    const start = performance.now(); const source = await readOptionsDeskFile(file, limit); const report = parser(source);
    setter({ name: file.name, report }); setLatency(previous => ({ ...previous, parse: performance.now() - start }));
  };
  const loadSpreads = async (file: File) => {
    await timedLoad(file, parseM30SpreadReport, setSpreads, M30_DESK_MAX_BYTES);
    setStructure(0);
  };
  const interact = (action: () => void) => { const start = performance.now(); action(); requestAnimationFrame(() => setLatency(previous => ({ ...previous, interaction: performance.now() - start }))); };
  return <main className={styles.desk}>
    <header className={styles.hero}><div><p className={styles.kicker}>GELT / LOCAL ANALYTICS</p><h1>Options desk</h1><p className={styles.lede}>Inspect supplied chain marks, hypothetical structure reports, and recorded observations in one offline workspace.</p></div><div className={styles.status}><span className={styles.statusDot} />Trading disabled<span className={styles.separator}>·</span>Local files only</div></header>
    <section className={styles.provenance} aria-label="Data provenance"><strong>Caller-supplied evidence · unverified</strong><span>Nothing here is a live quote, current system status, recommendation, or execution instruction.</span></section>
    <section className={styles.inputs} aria-label="Local report inputs">
      <FilePicker id="desk-chain-file" label="M29 · Enriched option chain" loaded={chain} maximum={M29_DESK_MAX_BYTES} onClear={() => setChain(null)} onLoad={file => timedLoad(file, parseM29OptionsReport, setChain, M29_DESK_MAX_BYTES)} />
      <FilePicker id="desk-spreads-file" label="M30 · Spread analysis" loaded={spreads} maximum={M30_DESK_MAX_BYTES} onClear={() => { setSpreads(null); setStructure(0); }} onLoad={loadSpreads} />
      <FilePicker id="desk-journal-file" label="M31 · Observation journal" loaded={journal} maximum={M31_DESK_MAX_BYTES} onClear={() => setJournal(null)} onLoad={file => timedLoad(file, parseM31ObservationJournal, setJournal, M31_DESK_MAX_BYTES)} />
    </section>
    <section className={styles.section} aria-labelledby="chain-title"><div className={styles.sectionHead}><div><p className={styles.kicker}>01 / CHAIN</p><h2 id="chain-title">Greeks &amp; implied volatility</h2></div><p>{chain ? `${chain.report.options.length} supplied contracts · spot ${fmt(chain.report.spot, 3)}` : 'Select an M29 report to inspect its supplied values.'}</p></div>
      {chain && <><div className={styles.controls}><label>Measure<select value={metric} onChange={event => interact(() => setMetric(event.target.value as ChainMetric))}><option value="implied_volatility">Implied volatility</option><option value="delta">Delta</option><option value="gamma">Gamma</option><option value="vega">Vega</option><option value="theta">Theta</option><option value="rho">Rho</option></select></label><label>Expiration<select value={expiry} onChange={event => interact(() => setExpiry(event.target.value))}><option value="all">All expirations</option>{expires.map(value => <option key={value}>{value}</option>)}</select></label><label>Option type<select value={type} onChange={event => interact(() => setType(event.target.value as typeof type))}><option value="all">Calls &amp; puts</option><option value="call">Calls</option><option value="put">Puts</option></select></label></div><ChainChart report={chain.report} metric={metric} expiry={expiry} type={type} /><p className={styles.caption}>Hover a point for contract and value. Missing values are shown as unavailable; values are not interpolated.</p>
      <div className={styles.tableWrap} role="region" aria-label="Supplied option chain" tabIndex={0}><table><thead><tr><th>Contract</th><th>Expiry</th><th>Type</th><th>Strike</th><th>Bid / ask</th><th>Midpoint</th><th>IV</th><th>Delta</th><th>Flags</th></tr></thead><tbody>{chain.report.options.slice(0, 200).map(option => <tr key={option.symbol}><td>{option.symbol}</td><td>{option.expiration}</td><td>{option.type}</td><td className={styles.num}>{fmt(option.strike, 3)}</td><td className={styles.num}>{fmt(option.bid)} / {fmt(option.ask)}</td><td className={styles.num}>{fmt(option.midpoint)}</td><td className={styles.num}>{fmt(option.implied_volatility)}</td><td className={styles.num}>{fmt(option.delta)}</td><td>{option.flags.length ? option.flags.join(', ') : 'none recorded'}</td></tr>)}</tbody></table></div></>}
      {!chain && <div className={styles.empty}>No chain loaded. Choose a local M29 JSON report above.</div>}
    </section>
    <section className={styles.section} aria-labelledby="spread-title"><div className={styles.sectionHead}><div><p className={styles.kicker}>02 / STRUCTURES</p><h2 id="spread-title">Payoff &amp; supplied risk checks</h2></div><p>{spreads ? `${spreads.report.structures.length} explicitly supplied structures` : 'No structures selected'}</p></div>
      {spreads && selectedStructure ? <><div className={styles.controls}><label>Structure<select ref={selectRef} value={structure} onChange={event => interact(() => setStructure(Number(event.target.value)))}>{spreads.report.structures.map((item, index) => <option key={item.id} value={index}>{item.id} · {item.kind} · {item.status}</option>)}</select></label></div><div className={styles.metricRow}><article><span>Quote coverage</span><strong>{selectedStructure.quote_coverage.available}/{selectedStructure.quote_coverage.required}</strong></article><article><span>Model coverage</span><strong>{selectedStructure.model_coverage.available}/{selectedStructure.model_coverage.required}</strong></article><article><span>Net model value</span><strong>{fmt(selectedStructure.net_model_value)}</strong></article><article><span>Max loss</span><strong>{selectedStructure.expiration_payoff?.max_loss_pnl.unbounded ? 'Unbounded' : fmt(selectedStructure.expiration_payoff?.max_loss_pnl.value ?? null)}</strong></article></div><PayoffChart points={payoff} /><p className={styles.caption}>Expiration payoff uses reported fresh quote-quality midpoints and explicit hypothetical leg quantities and multipliers. It is a descriptive curve, not a forecast.</p><div className={styles.riskGrid}><h3>Descriptive risk report</h3>{selectedStructure.risk_check ? <><p>{selectedStructure.risk_check.position_count} reported positions · data basis unverified.</p><div className={styles.bars}>{riskBars.map(item => { const fraction = item.required ? item.available / item.required : 0; return <div className={styles.barRow} key={item.label}><span>{item.label}</span><b>{item.value === null ? 'Unavailable' : fmt(item.value)} <small>· {item.available}/{item.required}</small></b><div><i style={{ width: `${Math.round(fraction * 100)}%` }} /></div></div>; })}</div><p className={styles.caption}>Coverage bars indicate available inputs only; they do not encode risk severity or a trading action.</p></> : <div className={styles.empty}>Risk report unavailable for this structure.</div>}{selectedStructure.reasons.length > 0 && <p className={styles.reason}>Recorded reasons: {selectedStructure.reasons.join(' · ')}</p>}</div></> : <div className={styles.empty}>Select a local M30 report to inspect the explicitly supplied structures.</div>}
    </section>
    <section className={styles.section} aria-labelledby="journal-title"><div className={styles.sectionHead}><div><p className={styles.kicker}>03 / JOURNAL</p><h2 id="journal-title">Recorded observation</h2></div><p>{journal ? `${journal.report.length} entries · supplied status` : 'No journal loaded'}</p></div>
      {journal?.report.length ? <div className={styles.timeline}>{journal.report.slice(0, 80).map(entry => <article key={entry.id}><time>{new Date(entry.observed_at).toLocaleString()}</time><span>{entry.source_kind}</span><b>Risk · {entry.risk_status.replaceAll('_', ' ')}</b><b>Circuit breaker · {entry.circuit_breaker_status}</b><code>{entry.source_sha256.slice(0, 14)}…</code></article>)}</div> : <div className={styles.empty}>{journal ? 'The selected journal contains no observations.' : 'Choose a local M31 JSON journal to inspect recorded observations.'}</div>}
      <p className={styles.caption}>These are historical values supplied in the selected file. They do not describe current runtime state.</p>
    </section>
    <footer className={styles.footer}><span>Local interaction timing</span><span>Report parse {fmt(latency.parse, 2)} ms</span><span>Control update {fmt(latency.interaction, 2)} ms</span><small>Measured in this browser session on selected local files; timing varies by device and report size.</small></footer>
  </main>;
}
