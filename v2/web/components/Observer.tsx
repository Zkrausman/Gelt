'use client';

import React from 'react';
import Link from 'next/link';
import { MAX_AGE, SLOTS } from '../../worker/src/observer-contract';
import { closePrice, countdown, usdMicros, utc } from '../lib/observer-view';
import { useObserver } from '../lib/use-observer';
import css from './Observer.module.css';

const phaseTitles = {
  blocked: 'Start blocked', ready: 'Ready', starting: 'Start requested', running: 'Observing',
  stopping: 'Confirming stop', unconfirmed: 'Status unconfirmed', expired: 'Stopped at expiry', halted: 'Stopped early',
};
const accessTitles = { checking: 'Checking access', locked: 'Owner session required', offline: 'Runner unavailable',
  unknown: 'Status unconfirmed', available: '' };

function label({ data, access, state, trying, stale, start }: ReturnType<typeof useObserver>) {
  if (!data) return accessTitles[access];
  if (stale || data.phase === 'unconfirmed') return 'Status unconfirmed';
  if (state?.closed) return phaseTitles[data.phase];
  if (trying === 'stop' || (state?.deadline && data.phase !== 'blocked')) return 'Confirming stop';
  if (data.phase === 'ready' && trying === 'start') return 'Start requested';
  if (data.phase === 'ready' && !start) return 'Start blocked';
  return phaseTitles[data.phase];
}

function guidance(title: string) {
  switch (title) {
    case 'Owner session required': return <>Open an <Link href="/connect" prefetch={false}>owner session</Link> in this tab. If a run may be active, keep the operator stop procedure ready.</>;
    case 'Checking access': return 'Checking the protected runner connection.';
    case 'Runner unavailable': return 'No approved runner is connected. Controls are locked.';
    case 'Status unconfirmed': return 'If a run may be active, use the operator stop procedure immediately.';
    case 'Stopped at expiry': case 'Stopped early': return 'Drain and both safety latches verified. This window cannot restart.';
    case 'Confirming stop': return 'Waiting for drain and both latches. Use emergency rollback if uncertain.';
    case 'Start blocked': return 'Launch requires verified readiness and an open start window.';
    case 'Start requested': return 'Waiting for the watch and timer to confirm startup.';
    default: return 'Stops automatically at the approved end time. No automatic restart.';
  }
}

function Coin({ symbol }: { symbol: 'BTC' | 'ETH' }) {
  return <span aria-hidden className={symbol === 'BTC' ? css.btc : css.eth}>
    {symbol === 'BTC' ? '₿' : <svg width="18" height="25" viewBox="0 0 20 32" fill="currentColor">
      <path d="M10 0 1 16l9 5 9-5L10 0Zm0 24-9-5 9 13 9-13-9 5Z" /></svg>}
  </span>;
}

export default function Observer() {
  const observer = useObserver();
  const { data, state, stale, start, stop, issue } = observer;
  const latest = data?.samples?.latest;
  const count = data?.samples?.count;
  const budget = data?.budget;
  const now = state?.now ?? 0;
  const sampleOld = latest && (stale || now - latest.slot > MAX_AGE);
  const title = label(observer);
  const showCountdown = data && !stale && !state?.closed && !['blocked', 'unconfirmed'].includes(data.phase);
  return <main className={css.screen}>
    <header className={css.heading}>
      <div><p className={css.eyebrow}>PAPER OBSERVATION</p><h1>24h observer</h1></div>
      <p className={css.boundary}>Read only <span>·</span> No orders <span>·</span> No model calls</p>
    </header>
    {data?.source === 'fixture' && <p className={css.fixture}>Offline rehearsal · All prices, activity and spend are synthetic.</p>}
    <section className={css.hero} aria-label="Run controls">
      <div className={css.primary}>
        <div>
          <p className={css.status} role="status"><i data-on={title === 'Observing' || start} />{title}</p>
          <p className={css.note}>{guidance(title)}</p>
        </div>
        <div className={css.actions}>
          <button className={css.start} type="button" disabled={!start} onClick={() => issue('start')}>
            <span aria-hidden>▶</span> Start
          </button>
          <button className={css.stop} type="button" disabled={!stop} onClick={() => issue('stop')}>
            <span aria-hidden>■</span> Emergency Stop
          </button>
        </div>
      </div>
      <div className={css.metrics}>
        <div><h2>Time remaining</h2><p className={css.big} role="timer">{showCountdown ? countdown(data.until - now) : '—'}</p>
          <p className={css.note}>{data ? 'Auto-stop · ' + utc(data.until) : 'No confirmed UTC window'}</p></div>
        <div><h2>Paired observations</h2>
          <p className={css.big}>{count ?? '—'} <small>/ {SLOTS}</small></p>
          {count !== undefined && <progress aria-label="Paired observations" max={SLOTS} value={count} />}
          <p className={css.note}>{count === undefined ? 'Receipt count unavailable'
            : data?.phase === 'expired' && count < SLOTS ? (SLOTS - count) + ' missing pairs at expiry'
            : 'One BTC + ETH pair every 5 minutes'}</p>
        </div>
      </div>
    </section>
    <div className={css.panels}>
      <section className={css.panel} aria-labelledby="latest-pair">
        <h2 id="latest-pair">Latest accepted pair</h2>
        <p className={css.note}>{latest ? 'Slot closed · ' + utc(latest.slot) : count === 0 ? 'Waiting for the first paired receipt' : 'Paired receipts unavailable'}</p>
        {(['BTC', 'ETH'] as const).map(symbol => {
          const sample = symbol === 'BTC' ? latest?.btc : latest?.eth;
          return <div className={css.asset} key={symbol}>
            <Coin symbol={symbol} /><strong>{symbol}/USD</strong><b>{closePrice(sample?.close)}</b>
            <p>{sample && latest ? 'Received ' + utc(sample.received).slice(11) + ' · ' + ((sample.received - latest.slot) / 1000).toFixed(3) + 's after close' : 'No receipt time'}</p>
          </div>;
        })}
        {latest && <p className={css.note}>{sampleOld ? 'Stale' : 'Fresh'} · {stale ? 'Current age unknown' : Math.floor((now - latest.slot) / 1000) + 's since close'} · 120s freshness limit</p>}
      </section>
      <section className={css.panel} aria-labelledby="api-spend">
        <h2 id="api-spend">API spend</h2>
        <p className={css.note}>{stale && budget ? 'Last known · ' : ''}Expected this run · $0.00</p>
        <dl>
          <div><dt>This run · observed</dt><dd>{usdMicros(budget?.run?.settledMicros)}</dd></div>
          <div><dt>Model calls · this run</dt><dd>{budget?.run?.calls ?? 'Unavailable'}</dd></div>
          <div><dt>Month settled · local</dt><dd>{usdMicros(budget?.local?.settledMicros)}</dd></div>
          <div><dt>Model calls · local month</dt><dd>{budget?.local?.calls ?? 'Unavailable'}</dd></div>
          <div><dt>Month on hold · local</dt><dd>{usdMicros(budget?.local?.holdsMicros)}</dd></div>
        </dl>
        <p className={css.note}>{budget ? budget.month + ' UTC · ' : ''}$90 local stop · $100 gross cap<br />Outside usage unknown. No provider balance check.</p>
        {budget?.localAsOf && <p className={css.note}>Local totals checked · {utc(budget.localAsOf)}</p>}
      </section>
    </div>
    {data && <footer className={css.note}>{stale ? 'Snapshot unconfirmed' : data.verifiedAt ? 'Final stop receipt' : 'Runner snapshot'} · {data.asOf === null ? 'No trusted receipt time' : utc(data.verifiedAt ?? data.asOf)} · {data.source === 'fixture' ? 'Synthetic data' : 'Paper observer'}</footer>}
  </main>;
}
