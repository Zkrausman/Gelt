'use client';

import React, { useState } from 'react';
import { fictionalFixtures, inspectFictionalRows } from '../lib/fictional-options';
import SuppliedOptionsEvidence from './SuppliedOptionsEvidence';

const choices = { populated: 'Populated fixture', empty: 'Empty fixture', malformed: 'Malformed fixture' } as const;

export default function FictionalOptionsView() {
  const [selected, setSelected] = useState<keyof typeof choices>('populated');
  const result = inspectFictionalRows(fictionalFixtures[selected]);
  const rows = result.state === 'available' ? result.rows : null;
  const display = (value: number | null) => value === null ? 'N/A' : value.toFixed(2);
  return <main className="gelt-recorded gelt-options-fixture space-y-5">
    <header className="gelt-intro">
      <p className="gelt-eyebrow">OFFLINE EDUCATIONAL FIXTURE</p>
      <h1>Fictional option-chain observations</h1>
      <p>Inspect a fixed example of how call and put observations may be displayed. These rows are invented, not instrument identifiers, current prices, or trading guidance.</p>
    </header>
    <section className="gelt-boundary" aria-label="Fixture safety boundary"><strong>Fictional example only · Trading disabled</strong><p>No provider connection, market refresh or order controls. The fixed table uses fictional display units; supplied reports below are separate and unverified.</p></section>
    <div className="gelt-panels" role="group" aria-label="Educational fixture examples">
      {Object.entries(choices).map(([key, label]) => <button type="button" key={key} aria-pressed={selected === key} onClick={() => setSelected(key as keyof typeof choices)}>{label}</button>)}
    </div>
    <section className="gelt-result-panel" aria-labelledby="fictional-chain-heading">
      <div className="gelt-result-title"><h2 id="fictional-chain-heading" className="font-bold">Recorded fictional rows</h2><span className="dim">FIXED EXAMPLE</span></div>
      <p role="status" className="mt-3">{rows === null ? 'Malformed fixture rejected. No rows displayed or inferred.' : rows.length === 0 ? 'Valid empty fixture. No observations supplied.' : `${rows.length} fictional rows supplied.`}</p>
      {rows && rows.length > 0 && <>
        <div className="gelt-options-counts" aria-label="Fictional record count summary">
          <p><strong>{rows.filter(row => row.side === 'Call').length}</strong> call rows</p>
          <p><strong>{rows.filter(row => row.side === 'Put').length}</strong> put rows</p>
          <p><strong>{rows.filter(row => row.bid === null).length}</strong> missing quotes</p>
        </div>
        <p className="gelt-options-scroll-hint dim" id="fictional-scroll-hint">On narrow screens, scroll the table sideways to see all columns.</p>
        <div className="gelt-options-table-scroll" role="region" aria-label="Fictional option-chain table" aria-describedby="fictional-scroll-hint" tabIndex={0}>
          <table className="gelt-options-table">
            <caption>Supplied fictional observations — not market quotes</caption>
            <thead><tr><th scope="col">Example</th><th scope="col">Type</th><th scope="col">Strike (units)</th><th scope="col">Bid (units)</th><th scope="col">Ask (units)</th></tr></thead>
            <tbody>{rows.map(row => <tr key={row.id}><th scope="row">{row.id}</th><td>{row.side}</td><td>{display(row.strike)}</td><td>{display(row.bid)}</td><td>{display(row.ask)}</td></tr>)}</tbody>
          </table>
        </div>
        <p className="dim mt-3">N/A means not supplied, not zero. A fictional bid and ask do not establish an executable price or actual liquidity.</p>
      </>}
    </section>
    <SuppliedOptionsEvidence />
    <a href="/">Return to evidence workspace</a>
  </main>;
}
