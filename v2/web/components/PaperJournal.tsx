'use client';

import React, { useState } from 'react';
import styles from './PaperJournal.module.css';
import {
  LIFECYCLE_MAX_BYTES, parseLifecycle, M18_CONTROL_MAX_BYTES, M31_DESK_MAX_BYTES, OptionsDeskError,
  parseM18PaperControl, parseM31ObservationJournal, readOptionsDeskFile,
  type M18PaperControlView, type M31Observation,
} from '../lib/options-desk';

function LocalFile({ id, label, accept, maximum, onLoad, loaded, onClear }: {
  id: string; label: string; accept: string; maximum: number;
  onLoad: (file: File) => Promise<void>; loaded: boolean; onClear: () => void;
}) {
  const [error, setError] = useState('');
  const load = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    setError('');
    if (!file) return;
    try { await onLoad(file); }
    catch (reason) {
      onClear();
      setError(reason instanceof OptionsDeskError && reason.code === 'too_large' ? 'File exceeds the local size limit.' : 'File is not a valid journal JSON document.');
    }
  };
  return <div className={styles.fileControl}>
    <input className={styles.visuallyHidden} id={id} type="file" accept={accept} aria-label={label} onChange={load} />
    <label className={styles.fileButton} htmlFor={id}>{label}</label>
    <span className={styles.fileStatus} role="status">{loaded ? 'Loaded local JSON' : 'No local file selected'}</span>
    {loaded && <button type="button" onClick={() => { onClear(); setError(''); }}>Clear</button>}
    {error && <span className={styles.error} role="alert">{error}</span>}
    <span className={styles.limit}>Maximum {maximum / 1024} KiB · file stays in this page</span>
  </div>;
}

function StateValue({ label, value }: { label: string; value: string | boolean | null }) {
  const display = value === null ? 'Not initialized' : typeof value === 'boolean' ? value ? 'Yes' : 'No' : value;
  return <div className={styles.stateValue}><dt>{label}</dt><dd>{display}</dd></div>;
}

export default function PaperJournal() {
  const [lifecycle, setLifecycle] = useState<ReturnType<typeof parseLifecycle> | null>(null);
  const [control, setControl] = useState<M18PaperControlView | null>(null);
  const [observations, setObservations] = useState<M31Observation[] | null>(null);
  return <main className={styles.page}>
    <header className={styles.heading}>
      <p className={styles.eyebrow}>M18 · PAPER-RUNNER JOURNAL</p>
      <h1>Paper journal</h1>
      <p>Inspect selected local control and observation files. This page is read-only and does not contact a broker, runner, or account.</p>
    </header>

    <section className={styles.provenance} aria-label="Data provenance">
      <strong>Selected local snapshot · M18 schema · paper/mock origin unverified</strong>
      <p>The control file is checked against the M18 schema only. It does not authenticate paper or mock origin, account identity, or current runner health. Observation rows are historical supplied values.</p>
      <p>Account identifiers, equity baselines, pending client-order identifiers, and selected file names are withheld from this view.</p>
    </section>

    <section className={styles.panel} aria-labelledby="control-title">
      <div className={styles.sectionHeading}><div><p className={styles.eyebrow}>M18 CONTROL</p><h2 id="control-title">Breaker and lockout snapshot</h2></div></div>
      <p className={styles.intro}>Choose a local <code>.paper-runner-control.json</code> file. Schema-valid status remains caller-supplied evidence.</p>
      <LocalFile id="m18-control-file" label="Choose control snapshot" accept="application/json,.json" maximum={M18_CONTROL_MAX_BYTES} loaded={control !== null}
        onLoad={async file => setControl(parseM18PaperControl(await readOptionsDeskFile(file, M18_CONTROL_MAX_BYTES)))} onClear={() => setControl(null)} />
      {control ? <>
        <p className={styles.loadedNotice}>Schema checked · selected local control file · read only</p>
        <dl className={styles.stateGrid}>
          <StateValue label="Initialized" value={control.initialized} />
          <StateValue label="Snapshot updated at" value={control.updated_at} />
          <StateValue label="Recorded session date" value={control.session_date ?? (control.initialized ? 'Unavailable' : null)} />
          <StateValue label="Breaker tripped" value={control.breaker_tripped} />
          <StateValue label="Lockout latched" value={control.lockout_latched} />
          <StateValue label="Lockout reason" value={control.lockout_reason?.replaceAll('_', ' ') ?? (control.initialized ? 'None recorded' : null)} />
          <StateValue label="Reconciliation pending" value={control.reconciliation_pending} />
        </dl>
      </> : <p className={styles.empty}>No control snapshot loaded.</p>}
    </section>

    <section className={styles.panel} aria-labelledby="observations-title">
      <div className={styles.sectionHeading}><div><p className={styles.eyebrow}>M18 OBSERVATIONS</p><h2 id="observations-title">Recorded risk and breaker states</h2></div></div>
      <p className={styles.intro}>Choose a local M31 observation journal. Rows are shown as recorded and are not current runtime status.</p>
      <LocalFile id="m18-observations-file" label="Choose observation journal" accept="application/json,.json" maximum={M31_DESK_MAX_BYTES} loaded={observations !== null}
        onLoad={async file => setObservations(parseM31ObservationJournal(await readOptionsDeskFile(file, M31_DESK_MAX_BYTES)))} onClear={() => setObservations(null)} />
      {observations ? <>
        <p className={styles.loadedNotice}>{observations.length} {observations.length === 1 ? 'entry' : 'entries'} · supplied status · historical</p>
        {observations.length === 0 ? <p className={styles.empty}>No observations in this selected journal.</p> : <ol className={styles.observationList}>
          {observations.map(item => <li key={item.id}>
            <div className={styles.observationTop}><time dateTime={item.observed_at}>{item.observed_at}</time><span>{item.source_kind === 'm29_options_chain' ? 'Options chain' : 'Spread scan'}</span></div>
            <dl className={styles.observationStates}>
              <StateValue label="Risk" value={item.risk_status.replaceAll('_', ' ')} />
              <StateValue label="Circuit breaker" value={item.circuit_breaker_status} />
              <StateValue label="Evidence basis" value="Caller-supplied · unverified" />
            </dl>
          </li>)}
        </ol>}
      </> : <p className={styles.empty}>No observation journal loaded.</p>}
    </section>
    <section className={styles.panel} aria-labelledby="strategy-title">
      <div className={styles.sectionHeading}><div><p className={styles.eyebrow}>SYNTHETIC · OFFLINE</p><h2 id="strategy-title">Strategy lifecycle</h2></div></div>
      <p className={styles.intro}>Historical, unverified Gelt export. Current collection is unknown. Pause is unavailable in this viewer.</p>
      <LocalFile id="strategy-file" label="Choose lifecycle export" accept="application/json,.json" maximum={LIFECYCLE_MAX_BYTES} loaded={lifecycle !== null}
        onLoad={async file => setLifecycle(parseLifecycle(await readOptionsDeskFile(file, LIFECYCLE_MAX_BYTES)))} onClear={() => setLifecycle(null)} />
      {lifecycle ? <>
        <p className={styles.loadedNotice}>{lifecycle.stopped ? 'Global Stop recorded · all new intents blocked' : 'Global Stop not recorded in this snapshot'}</p>
        <ol className={styles.observationList}>{lifecycle.rows.map(row => <li key={row.id}>
          <div className={styles.observationTop}>{row.id} · revision {row.revision}<span>Generation {row.generation}</span></div>
          <dl className={styles.observationStates}>
            <StateValue label="Stage" value={row.stage} />
            <StateValue label="Manual pause" value={row.manual} />
            <StateValue label="Last transition" value={row.reason} />
            <StateValue label="Last qualified sample" value={`${row.sample} · ${row.status}`} />
            <StateValue label="Virtual" value={row.virtual} />
            <StateValue label="Synthetic Paper" value={row.paper} />
            <StateValue label="Hosted" value="Unknown" />
          </dl>
        </li>)}</ol>
      </> : <p className={styles.empty}>No lifecycle export loaded.</p>}
    </section>
    <footer className={styles.footer}>Trading disabled · local files only · no execution controls</footer>
  </main>;
}
