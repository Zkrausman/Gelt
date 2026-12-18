import { START_CUTOFF, SNAPSHOT_TTL, type ObserverStatus } from '../../worker/src/observer-contract';

export function usdMicros(n?: number) {
  if (n === undefined) return 'Unavailable';
  const micros = BigInt(n);
  const tail = (micros % 1_000_000n).toString().padStart(6, '0').replace(/0+$/, '').padEnd(2, '0');
  return '$' + (micros / 1_000_000n).toLocaleString('en-US') + '.' + tail;
}

export function closePrice(v?: string) {
  if (!v) return 'Unavailable';
  const [whole, fraction = ''] = v.split('.');
  return '$' + BigInt(whole).toLocaleString('en-US') + '.' + fraction.padEnd(2, '0');
}

export function utc(t: number) {
  return new Date(t).toISOString().slice(0, 19).replace('T', ' ') + ' UTC';
}

export function countdown(ms: number) {
  const seconds = Math.max(0, Math.ceil(ms / 1000));
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(n => String(n).padStart(2, '0')).join(':');
}

export function controls(data: ObserverStatus, elapsed: number) {
  const now = data.now + Math.max(0, elapsed);
  const closed = data.phase === 'expired' || data.phase === 'halted';
  const stale = data.asOf === null || elapsed < 0 || (!(closed && data.verifiedAt) && now - data.asOf > SNAPSHOT_TTL);
  const deadline = now >= data.until;
  const canStart = !stale && !deadline && data.phase === 'ready' && now < data.from + START_CUTOFF;
  const canStop = !closed && ['starting', 'running', 'unconfirmed'].includes(data.phase);
  return { now, stale, closed, deadline, canStart, canStop };
}
