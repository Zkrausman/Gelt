'use client';

import React, { useRef, useState } from 'react';
import { inspectSuppliedEvidence, suppliedEvidenceMaxBytes, type SuppliedEvidence } from '../lib/supplied-options-evidence';

export default function SuppliedOptionsEvidence() {
  const [report, setReport] = useState<SuppliedEvidence | null>(null);
  const [message, setMessage] = useState('No report supplied. Recorded data is unavailable.');
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null), generation = useRef(0);
  const clear = () => {
    generation.current++; setReport(null); setBusy(false); setMessage('No report supplied. Recorded data is unavailable.');
    if (input.current) input.current.value = '';
  };
  async function read(file: File | undefined) {
    const token = ++generation.current;
    setReport(null); setBusy(false);
    if (!file) { setMessage('No report supplied. Recorded data is unavailable.'); return; }
    if (file.size > suppliedEvidenceMaxBytes) { setMessage('Report exceeds the local 256 KiB limit. Nothing displayed.'); return; }
    setBusy(true); setMessage('Reading supplied local report…');
    try {
      const text = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
      if (token !== generation.current) return;
      const result = inspectSuppliedEvidence(text);
      if (result.state === 'available') { setReport(result.report); setMessage('Supplied report format recognized. Source and accuracy remain unverified.'); }
      else setMessage(result.reason === 'empty' ? 'Supplied report is empty. No result displayed.' : result.reason === 'too-large' ? 'Report exceeds the local 256 KiB limit. Nothing displayed.' : 'Unsupported or malformed report. Nothing displayed.');
    } catch { if (token === generation.current) setMessage('Unsupported or malformed report. Nothing displayed.'); }
    finally { if (token === generation.current) setBusy(false); }
  }
  return <section className="gelt-result-panel gelt-supplied-evidence" aria-labelledby="supplied-options-evidence-heading" aria-busy={busy}>
    <div className="gelt-result-title"><h2 id="supplied-options-evidence-heading" className="font-bold">Supplied read-only evidence</h2><span className="dim">LOCAL FILE ONLY</span></div>
    <p className="mt-3">Choose a saved CLI report from <code>shadow-status</code>, <code>shadow-metrics</code>, <code>shadow-receipt</code>, <code>options-chain</code>, or the fixed <code>paper-account</code> confirmation. Do not choose credentials or raw account files.</p>
    <p className="dim mt-2">Files are read in this view only, not uploaded or persisted. No account or provider operation is invoked. Recognized text is not independently verified.</p>
    <div className="gelt-supplied-controls mt-3">
      <label htmlFor="supplied-options-file">Choose report file (up to 256 KiB)</label>
      <input id="supplied-options-file" ref={input} type="file" accept=".txt,.json,text/plain,application/json" onChange={e => void read(e.target.files?.[0])} />
      <button type="button" onClick={clear}>Clear supplied report</button>
    </div>
    <p role="status" className="mt-3">{message}</p>
    {report && <article className="space-y-3 mt-3" aria-labelledby="supplied-report-heading">
      <h3 id="supplied-report-heading" className="font-bold">{report.source}</h3>
      <p>{report.boundary}</p>
      <dl><dt className="font-bold">Report timestamp (UTC)</dt><dd>N/A — not supplied by this CLI output.</dd>
        <dt className="font-bold mt-2">Embedded recorded times (UTC)</dt><dd>{report.times.length ? <ul className="gelt-supplied-times">{report.times.map(time => <li key={time}><time dateTime={time}>{time}</time></li>)}</ul> : 'N/A — no embedded recorded time recognized.'}</dd></dl>
      <h4 id="supplied-text-heading" className="font-bold">Supplied report text</h4>
      <pre className="gelt-supplied-text" tabIndex={0} aria-labelledby="supplied-text-heading">{report.text}</pre>
    </article>}
  </section>;
}
