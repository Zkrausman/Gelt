'use client';

import React, { useState } from 'react';
import {
  fictionalFixtures,
  fictionalModelSnapshot,
  filterAndSortFictionalRows,
  inspectFictionalRows,
  type FictionalOptionRow,
  type FictionalSortDirection,
  type FictionalSortKey,
} from '../lib/fictional-options';
import SuppliedOptionsEvidence from './SuppliedOptionsEvidence';

const choices = { populated: 'Populated fixture', empty: 'Empty fixture', malformed: 'Malformed fixture' } as const;
const initialFilters = { expiration: 'all', minimumStrike: '', maximumStrike: '' };

function amount(value: number | null) { return value === null ? 'N/A' : value.toFixed(2); }

function modelSummary(row: FictionalOptionRow) {
  if (row.model === null) return <span>N/A</span>;
  const values = [
    ['IV', `${(row.model.impliedVolatility * 100).toFixed(2)}%`],
    ['Delta', row.model.delta.toFixed(4)],
    ['Gamma', row.model.gamma.toFixed(4)],
    ['Vega', row.model.vega.toFixed(4)],
    ['Theta', row.model.theta.toFixed(4)],
    ['Rho', row.model.rho.toFixed(4)],
  ];
  return <dl className="gelt-options-model-values">
    {values.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
  </dl>;
}

export default function FictionalOptionsView() {
  const [selected, setSelected] = useState<keyof typeof choices>('populated');
  const [filters, setFilters] = useState(initialFilters);
  const [sortKey, setSortKey] = useState<FictionalSortKey>('expiration');
  const [sortDirection, setSortDirection] = useState<FictionalSortDirection>('ascending');
  const result = inspectFictionalRows(fictionalFixtures[selected]);
  const rows = result.state === 'available' ? result.rows : null;
  const expirations = rows ? [...new Set(rows.map(row => row.expiration))].sort() : [];
  const visibleRows = rows === null ? null : filterAndSortFictionalRows(rows, filters, sortKey, sortDirection);

  function sortBy(key: FictionalSortKey) {
    if (sortKey === key) setSortDirection(current => current === 'ascending' ? 'descending' : 'ascending');
    else { setSortKey(key); setSortDirection('ascending'); }
  }

  function sortHeader(key: FictionalSortKey, label: string) {
    return <th scope="col" aria-sort={sortKey === key ? sortDirection : 'none'}>
      <button type="button" className="gelt-options-sort" onClick={() => sortBy(key)}>{label}</button>
    </th>;
  }

  function resetFilters() {
    setFilters(initialFilters);
    setSortKey('expiration');
    setSortDirection('ascending');
  }

  return <main className="gelt-recorded gelt-options-fixture space-y-5">
    <header className="gelt-intro">
      <p className="gelt-eyebrow">OFFLINE EDUCATIONAL FIXTURE</p>
      <h1>Fictional option-chain observations</h1>
      <p>Inspect a fixed example of how call and put observations may be displayed. These rows are invented, not instrument identifiers, current prices, or trading guidance.</p>
    </header>
    <section className="gelt-boundary" aria-label="Fixture safety boundary"><strong>Fictional example only · Trading disabled</strong><p>No provider connection, market refresh or order controls. The fixed table uses fictional display units; supplied reports below are separate and unverified.</p></section>
    <div className="gelt-panels" role="group" aria-label="Educational fixture examples">
      {Object.entries(choices).map(([key, label]) => <button type="button" key={key} aria-pressed={selected === key} onClick={() => { setSelected(key as keyof typeof choices); resetFilters(); }}>{label}</button>)}
    </div>
    <section className="gelt-result-panel" aria-labelledby="fictional-chain-heading">
      <div className="gelt-result-title"><h2 id="fictional-chain-heading" className="font-bold">Recorded fictional rows</h2><span className="dim">FIXED EXAMPLE</span></div>
      <p role="status" className="mt-3">
        {rows === null ? 'Malformed fixture rejected. No rows displayed or inferred.' : rows.length === 0 ? 'Valid empty fixture. No observations supplied.' : `${visibleRows?.length ?? 0} of ${rows.length} fictional rows shown.`}
      </p>
      {rows && rows.length > 0 && visibleRows && <>
        <div className="gelt-options-filters" aria-label="Filter fictional option rows">
          <label>Filter by expiration
            <select aria-label="Filter by expiration" value={filters.expiration} onChange={event => setFilters(current => ({ ...current, expiration: event.target.value }))}>
              <option value="all">All expirations</option>
              {expirations.map(expiration => <option key={expiration} value={expiration}>{expiration}</option>)}
            </select>
          </label>
          <label>Minimum strike (units)
            <input aria-label="Minimum strike" type="number" min="0" max="1000" step="any" value={filters.minimumStrike} onChange={event => setFilters(current => ({ ...current, minimumStrike: event.target.value }))} />
          </label>
          <label>Maximum strike (units)
            <input aria-label="Maximum strike" type="number" min="0" max="1000" step="any" value={filters.maximumStrike} onChange={event => setFilters(current => ({ ...current, maximumStrike: event.target.value }))} />
          </label>
          <button type="button" onClick={resetFilters}>Clear filters and sort</button>
        </div>
        <div className="gelt-options-counts" aria-label="Visible fictional record count summary">
          <p><strong>{visibleRows.filter(row => row.side === 'call').length}</strong> call rows</p>
          <p><strong>{visibleRows.filter(row => row.side === 'put').length}</strong> put rows</p>
          <p><strong>{visibleRows.filter(row => row.bid === null).length}</strong> missing quotes</p>
        </div>
        {visibleRows.length === 0 ? <p role="status">No fictional rows match the selected filters.</p> : <>
          <p className="gelt-options-scroll-hint dim" id="fictional-scroll-hint">On narrow screens, scroll the table sideways to see all columns.</p>
          <div className="gelt-options-table-scroll" role="region" aria-label="Fictional option-chain table" aria-describedby="fictional-scroll-hint" tabIndex={0}>
            <table className="gelt-options-table">
              <caption>Supplied fictional observations — not market quotes; model outputs are generated fixture calculations</caption>
              <thead><tr>
                <th scope="col">Example</th>
                {sortHeader('side', 'Type')}
                {sortHeader('expiration', 'Expiration')}
                {sortHeader('strike', 'Strike (units)')}
                <th scope="col">Bid (units)</th>
                <th scope="col">Ask (units)</th>
                {sortHeader('impliedVolatility', 'Fixture model (IV / Greeks)')}
              </tr></thead>
              <tbody>{visibleRows.map(row => <tr key={row.id}>
                <th scope="row">{row.id}</th>
                <td>{row.side === 'call' ? 'Call' : 'Put'}</td>
                <td>{row.expiration}</td>
                <td>{amount(row.strike)}</td>
                <td>{amount(row.bid)}</td>
                <td>{amount(row.ask)}</td>
                <td>{modelSummary(row)}</td>
              </tr>)}</tbody>
            </table>
          </div>
          <details className="gelt-options-assumptions">
            <summary>Fixture-only model assumptions</summary>
            <p>The fixture uses European Black–Scholes for calls and puts; it does not model early exercise.</p>
            <p>As of {fictionalModelSnapshot.asOf}; underlying spot {fictionalModelSnapshot.assumptions.underlyingSpot.toFixed(2)} fictional units; annual rate {(fictionalModelSnapshot.assumptions.annualRate * 100).toFixed(2)}%; continuous dividend yield {(fictionalModelSnapshot.assumptions.continuousDividendYield * 100).toFixed(2)}%; model years use expiration minus fixture as-of date on a 365-day basis.</p>
            <p>Implied volatility uses the arithmetic midpoint of the fictional bid and ask. The Go <code>pkg/pricing</code> package generated the static fixture model snapshot offline. N/A means required fixture inputs were absent or rejected by its bounded model; N/A is never zero.</p>
            <p>Delta and gamma are per underlying unit, vega and rho are per 1.0 absolute change, and theta is per elapsed model year. These outputs do not establish a market quote, forecast, recommendation, or execution value.</p>
          </details>
        </>}
      </>}
    </section>
    <SuppliedOptionsEvidence />
    <a href="/">Return to evidence workspace</a>
  </main>;
}
