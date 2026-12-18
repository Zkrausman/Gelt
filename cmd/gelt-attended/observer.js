'use strict';
(() => {
  const el = id => document.getElementById(id);
  const text = (id, value) => { el(id).textContent = value; };
  const fmt = t => new Date(t).toISOString().slice(0, 19).replace('T', ' ');
  const valid = t => Date.parse(t) > 0;
  const bootstrap = location.hash.slice(1);
  history.replaceState(null, '', '/observer');
  let token = '', nonce = '', pending, last, received, sentStart = false, sentStop = false;
  try { token = sessionStorage.getItem('attended') || ''; } catch { /* session only */ }
  const active = v => ['running', 'claiming', 'stopping'].includes(v.State);
  const elapsed = () => Math.max(0, Date.now() - received.wall, performance.now() - received.mono);
  function unavailable() {
    last = null;
    text('state', 'Status unconfirmed');
    text('detail', 'Check the attended terminal. Use Ctrl+C if the session may be active.');
    text('left', '—');
    text('health', 'No current confirmation');
    text('next', 'Schedule unavailable');
    el('start').disabled = true;
    el('light').dataset.on = 'false';
    el('stop').disabled = !token || sentStop;
  }
  function tick() {
    if (!last) return;
    if (elapsed() > 6000) { unavailable(); return; }
    if (last.State === 'ready' && elapsed() >= 4000) el('start').disabled = true;
    if (last.State !== 'running') return;
    const now = Date.parse(last.Now) + elapsed();
    const seconds = Math.ceil((Date.parse(last.End) - now) / 1000);
    if (seconds <= 0) { unavailable(); return; }
    text('left', [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60].map(x => String(x).padStart(2, '0')).join(':'));
    if (last.GapStreak) text('health', last.Latest ? 'Historical pair · Latest slot skipped' : 'No complete pair yet');
    else if (last.Latest) text('health', now - Date.parse(last.Latest.Slot) > 120000 ? 'Historical sample · More than two minutes old' : 'Paired sample · Within two minutes of close');
  }
  function render(v) {
    last = v;
    const ready = v.State === 'ready', running = v.State === 'running';
    const names = { ready: 'Ready', claiming: 'Starting', running: 'Observing', stopping: 'Stopping', stopped: 'Stopped early', expired: 'Stopped at expiry' };
    const degraded = running && v.GapStreak > 0;
    text('state', degraded ? 'Observing · Degraded' : names[v.State] || 'Halted · ' + v.State);
    el('light').dataset.on = String(ready || (running && !degraded));
    text('detail', ready ? 'Start replacement 1 for BTC/USD and ETH/USD. One use only.' :
      running ? (v.Busy ? 'Reading both markets…' : 'Supervisor active · Only complete pairs are counted.') :
      active(v) ? 'Waiting for the supervisor.' : 'Session closed. No further reads or automatic restart.');
    el('start').disabled = !ready || !nonce || sentStart || sentStop;
    el('stop').disabled = !(active(v) || ready) || sentStop;
    text('count', v.Samples);
    text('gets', v.GETs);
    text('gaps', v.Gaps + ' / ' + v.GapStreak);
    const gap = v.LastGap;
    text('gap', gap ? 'Last gap · ' + gap.Pair + ' · ' + gap.Reason + ' · ' + fmt(gap.Slot) + ' UTC' : 'No skipped slots');
    text('accepted', valid(v.Start) ? fmt(v.Start) : '—');
    text('heartbeat', fmt(v.Now));
    text('last', valid(v.Checked) ? fmt(v.Checked) : '—');
    text('next', valid(v.Next) ? 'Next check · ' + fmt(v.Next) + ' UTC' : running ? 'No more scheduled checks' : 'Completed five-minute bars only');
    if (valid(v.End)) text('end', 'Auto-stop · ' + fmt(v.End) + ' UTC');
    if (!running) text('left', '—');
    if (v.Latest) {
      text('slot', 'Slot closed · ' + fmt(v.Latest.Slot) + ' UTC');
      for (const asset of ['BTC', 'ETH']) {
        text(asset, '$' + v.Latest[asset].Close);
        text(asset + 'time', 'Received · ' + fmt(v.Latest[asset].Received) + ' UTC');
      }
      if (!running) text('health', 'Historical sample');
    }
    tick();
  }
  async function request(action) {
    if (pending && action !== 'stop') return;
    pending?.abort();
    const controller = new AbortController();
    pending = controller;
    const start = {wall: Date.now(), mono: performance.now()};
    const timer = setTimeout(() => controller.abort(), 4200);
    el('start').disabled = true;
    try {
      const headers = {'X-Owner': action === 'unlock' ? bootstrap : token};
      if (action === 'start') {
        headers['X-Attempt'] = 'replacement-1';
        headers['X-Start'] = nonce;
      }
      const res = await fetch('/' + action, {method: 'POST', credentials: 'omit', cache: 'no-store', redirect: 'error', headers, signal: controller.signal});
      if (!res.ok) throw Error();
      const data = await res.json();
      if (pending !== controller) return;
      if (data.Session) {
        token = data.Session;
        try { sessionStorage.setItem('attended', token); } catch { /* in memory */ }
      }
      nonce = data.Challenge;
      received = start;
      render(data.View);
    } catch { if (pending === controller) { if (action === 'stop') sentStop = false; unavailable(); } }
    finally { clearTimeout(timer); if (pending === controller) pending = null; }
  }
  el('start').onclick = () => { if (!sentStart && !pending && nonce) { sentStart = true; request('start'); } };
  el('stop').onclick = () => { if (!sentStop && token) { sentStop = true; el('stop').disabled = true; request('stop'); } };
  if (bootstrap || token) request(bootstrap ? 'unlock' : 'status');
  setInterval(() => { if (token && !document.hidden) request('status'); }, 2000);
  setInterval(tick, 250);
  document.addEventListener('visibilitychange', () => { tick(); if (token && !document.hidden) request('status'); });
})();
