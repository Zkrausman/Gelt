import fsMutable from 'node:fs';
import { syncBuiltinESMExports } from 'node:module';
import { afterEach, expect, it, vi } from 'vitest';
import { request as post } from 'node:http';
import { createWorker } from './service.js';
import { observerReply, observerRequest } from './observer-auth.js';
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, renameSync, rmSync, statSync, unlinkSync } from 'node:fs';
import { join } from 'node:path';
import { storageFixture } from './storage-fixture.js';
import { readPrivate, replacePrivate, writePrivateNew } from './private-files.js';
import { ObserverControl, ownerObserver } from './observer.js';
import { DAY, FIRST_TICK, START_CUTOFF, observerResponse, SLOT, SLOTS, START_LEAD, validWindow } from './observer-contract.js';
import { acceptedPair, AUTHORITY, RELEASE } from './observer-receipt.js';

const roots: string[] = [];
afterEach(() => roots.splice(0).forEach(d => rmSync(d, { recursive: true, force: true })));
const from = Date.UTC(2026, 11, 18, 13, 58);
const until = from + DAY;
const run = 'r'.repeat(43);
const w = { run, from, until };
const config = { ...w, knownLocalMicros: 3135 };
const empty = { observations: 0, slots: [], lastSlot: 0, lastHash: null, receipt: null };
const zero = { calls: 0, settledMicros: 0, holdsMicros: 0 };
const local = { calls: 1, settledMicros: 3135, holdsMicros: 0 };
const budget = { month: '2026-12', run: zero, local };
const gates = { release: true, ownerApproval: true, supervision: true, rollback: true,
  clock: true, flatExclusivePaper: true, freeFeed: true, noLocalIncident: true, operatorConnected: true };
const admission = { ...w, authority: AUTHORITY, revision: RELEASE, source: 'fixture', state: 'prepared',
  gates, evidence: empty, budget, stop: null };
const drain = { reason: 'expiry', triggeredAt: until, verifiedAt: until + 30000, threeInactive: true, noJobsOrProcesses: true,
  unchangedInvocation: true, successfulExits: true, consumed: true, attempted: true, journalMatched: true,
  lockoutLatched: true, operatorKillLatched: true, stateVerified: true };

function fixture() {
  const dir = storageFixture('gelt-observer-test-');
  roots.push(dir);
  const snapshot = join(dir, 'snapshot.json');
  let now = from + START_LEAD;
  const bound = () => new ObserverControl(dir, config, 'fixture', () => now);
  const publish = (fields = {}) => replacePrivate(snapshot, JSON.stringify({ ...admission, asOf: now, ...fields }));
  publish();
  const control = bound();
  return { dir, snapshot, bound, control, publish, at(t: number) { now = t; } };
}

it('pins the 24h UTC plan, first trigger and all 288 UTC closes without sliding to the click', () => {
  expect(validWindow(w)).toBe(true);
  expect(new Date(from + START_LEAD).toISOString()).toBe('2026-12-18T14:00:00.000Z');
  expect(new Date(from + FIRST_TICK).toISOString()).toBe('2026-12-18T14:00:30.000Z');
  expect(new Date(until).toISOString()).toBe('2026-12-19T13:58:00.000Z');
  const slots = Array.from({ length: SLOTS }, (_, i) => from + START_LEAD + SLOT * i);
  expect(new Set(slots).size).toBe(288);
  expect(new Date(slots.at(-1)!).toISOString()).toBe('2026-12-19T13:55:00.000Z');
  expect(slots.at(-1)! + SLOT).toBeGreaterThan(until);
  expect(validWindow({ ...w, from: from + START_LEAD, until: until + START_LEAD })).toBe(false);
  expect(validWindow({ ...w, until: until + 1 })).toBe(false);
  const late = Date.UTC(2026, 11, 31, 13, 58);
  expect(validWindow({ run, from: late, until: late + DAY })).toBe(false);
  const f = fixture();
  expect(f.control.status().phase).toBe('ready');
  for (const t of [from - 1, from + START_CUTOFF, from + FIRST_TICK, until]) {
    f.at(t); f.publish();
    expect(() => f.control.request('start', run)).toThrow();
  }
});

it('refuses every failed gate, stale or cross-bound evidence, budget ambiguity and uncleared exposure', () => {
  const f = fixture();
  for (const fields of [
    ...Object.keys(gates).map(k => ({ gates: { ...gates, [k]: false } })),
    { stop: {} }, { state: 'active' }, { run: 'q'.repeat(43) }, { until: until + 1 },
    { revision: 'a'.repeat(40) }, { source: 'paper' }, { authority: 'spend' },
    { asOf: from }, { asOf: from + START_LEAD + 1 }, { evidence: null }, { budget: null },
    { budget: { ...budget, month: '2026-11' } }, { budget: { ...budget, local: null } },
    ...[zero, { ...local, holdsMicros: 1 }, { ...local, settledMicros: 3136 }, { ...local, calls: 0 },
      { ...local, settledMicros: 90000000 }, { ...local, holdsMicros: 0.5 }, { ...local, settledMicros: 1e18 }]
      .map(changed => ({ budget: { ...budget, local: changed } })),
    ...[null, { ...zero, calls: 1 }, { ...zero, settledMicros: 1 }, { ...zero, holdsMicros: 1 }]
      .map(changed => ({ budget: { ...budget, run: changed } })),
  ]) {
    f.publish(fields);
    expect(() => f.control.request('start', run)).toThrow();
  }
  f.publish();
  expect(() => f.control.request('start', 'o'.repeat(43))).toThrow();
  expect(() => f.control.request('stop', 'o'.repeat(43))).toThrow();
  const raw = readPrivate(f.snapshot).toString();
  replacePrivate(f.snapshot, raw.replace('"state":"prepared"', '"state":"unknown","state":"prepared"'));
  expect(f.control.status().asOf).toBeNull();
  expect(() => f.control.request('start', run)).toThrow();
  expect(existsSync(join(f.dir, 'start.request'))).toBe(false);
  expect(() => new ObserverControl(f.dir, { ...config, knownLocalMicros: 3134 }, 'paper')).toThrow();
});

it.each(['emergency', 'expiry'])('shows lost operator proof immediately during %s', trigger => {
  const f = fixture();
  f.control.request('start', run); f.control.claimStart();
  if (trigger === 'emergency') f.control.request('stop', run);
  else f.at(until);
  f.publish({ state: 'unknown', evidence: null, budget: null });
  expect(f.bound().status()).toMatchObject({ phase: 'unconfirmed', asOf: null, samples: null, budget: null });
});

it('keeps durable Start and a single claim across worker replacement, never treating a request as running', () => {
  const f = fixture();
  const first = f.control.request('start', run);
  expect(first.phase).toBe('starting');
  const id = statSync(join(f.dir, 'start.request')).ino;
  expect(f.bound().request('start', run)).toEqual(first);
  expect(statSync(join(f.dir, 'start.request')).ino).toBe(id);
  f.publish({ state: 'active' });
  expect(f.control.status().phase).toBe('unconfirmed');
  f.publish();
  expect(f.bound().claimStart()).toBe(run);
  expect(() => f.control.claimStart()).toThrow();
  f.publish({ state: 'active' });
  expect(f.bound().status().phase).toBe('running');
  unlinkSync(join(f.dir, 'start.request'));
  f.publish();
  expect(() => f.bound().request('start', run)).toThrow();
  expect(f.control.status().phase).toBe('unconfirmed');
});

it('prefers the durable emergency veto to delayed or in-flight start, even across evidence loss', () => {
  for (const stage of ['before', 'pending', 'claimed']) {
    const f = fixture();
    if (stage !== 'before') f.control.request('start', run);
    if (stage === 'claimed') f.control.claimStart();
    unlinkSync(f.snapshot);
    expect(f.bound().status()).toMatchObject({ phase: 'unconfirmed', samples: null, budget: null, asOf: null });
    expect(f.control.request('stop', run).phase).toBe('unconfirmed');
    expect(f.bound().stopRequested()).toBe(true);
    f.publish();
    expect(f.bound().request('stop', run).phase).toBe('stopping');
    expect(() => f.control.claimStart()).toThrow();
    if (stage === 'before') expect(() => f.bound().request('start', run)).toThrow();
  }
  const delayed = fixture();
  delayed.control.request('start', run);
  delayed.at(from + START_LEAD + 5000);
  expect(() => delayed.control.claimStart()).toThrow();
  const boundary = fixture();
  boundary.at(from + START_CUTOFF - 1);
  boundary.control.request('start', run);
  boundary.at(from + START_CUTOFF);
  expect(() => boundary.control.claimStart()).toThrow();
  replacePrivate(join(delayed.dir, 'stop.request'), 'broken');
  expect(delayed.control.stopRequested()).toBe(true);
  expect(delayed.control.status().phase).toBe('unconfirmed');
});

it('expiry is autonomous, and a stopped label requires a timely complete independent receipt', () => {
  const f = fixture();
  f.control.request('start', run); f.control.claimStart();
  f.at(until); f.publish({ state: 'active' });
  expect(f.bound().status().phase).toBe('stopping');
  expect(existsSync(join(f.dir, 'stop.request'))).toBe(false);
  f.at(until + 30001);
  for (const stop of [null, {}, { ...drain, triggeredAt: until - 1 }, { ...drain, verifiedAt: until - 1 }, { ...drain, verifiedAt: until + 30001 },
    { ...drain, reason: 'emergency' }, ...Object.keys(drain).map(k => ({ ...drain, [k]: false }))]) {
    f.publish({ state: 'terminal', stop });
    expect(f.control.status().phase).toBe('unconfirmed');
  }
  f.publish({ state: 'terminal', stop: drain });
  expect(f.bound().status().phase).toBe('expired');
  expect(f.control.request('start', run).phase).toBe('expired');
  expect(f.control.request('stop', run).phase).toBe('expired');
  expect(existsSync(join(f.dir, 'stop.request'))).toBe(false);
  expect(() => f.bound().claimStart()).toThrow();
});

it('early stop remains unconfirmed without a request, a timely latch, state and accounting', () => {
  const f = fixture();
  f.control.request('start', run); f.control.claimStart();
  const t = from + SLOT;
  f.at(t);
  const terminal = { state: 'terminal', stop: { ...drain, triggeredAt: t, verifiedAt: t, reason: 'emergency' } };
  f.publish(terminal);
  expect(f.control.status().phase).toBe('unconfirmed');
  f.publish({ state: 'active' });
  expect(f.control.request('stop', run).phase).toBe('stopping');
  for (const fields of [{ budget: null }, { evidence: null }, { stop: { ...terminal.stop, verifiedAt: t - 1 } }]) {
    f.publish({ ...terminal, ...fields });
    expect(f.control.status().phase).toBe('unconfirmed');
  }
  f.publish(terminal);
  expect(f.bound().status().phase).toBe('halted');
});

it('rejects a substituted in-range emergency time after the operator verified drain', () => {
  const f = fixture();
  f.control.request('start', run); f.control.claimStart();
  const at = from + SLOT;
  f.at(at); f.control.request('stop', run);
  f.at(at + 4000);
  f.publish({ state: 'terminal', stop: { ...drain, reason: 'emergency', triggeredAt: at, verifiedAt: at + 4000 } });
  expect(f.bound().status().phase).toBe('halted');
  replacePrivate(join(f.dir, 'stop.request'), JSON.stringify({ ...w, issued: at - 1 }));
  expect(f.bound().status().phase).toBe('unconfirmed');
});

it('verifies the exact cursor, raw last hash, decimal lexemes and nanosecond admission order', () => {
  const lastSlot = (from + START_LEAD + SLOT) / 1000;
  const raw = JSON.stringify({
    known_local_microusd: 3135, incremental_spend_microusd: 0, external_exposure: 'unknown', revision: RELEASE,
    slot_end_utc: '2026-12-18T14:05:00Z', started_utc: '2026-12-18T14:05:30Z', paper_flat_utc: '2026-12-18T14:05:31Z',
    btc_received_utc: '2026-12-18T14:05:32.012345678Z', eth_received_utc: '2026-12-18T14:05:32.012345679Z',
    collected_utc: '2026-12-18T14:05:34Z', admitted_utc: '2026-12-18T14:05:35Z',
  }).slice(0, -1) + ',"btc_usd":102030.0123456789012,"eth_usd":0.999900}';
  function pair(receipt: string, overrides = {}) {
    return acceptedPair({ observations: 2, slots: [lastSlot - 300, lastSlot], lastSlot,
      lastHash: createHash('sha256').update(receipt).digest('hex'), receipt, ...overrides }, w, lastSlot * 1000 + 125000, 3135);
  }
  expect(pair(raw.replace('14:05:35Z', '14:06:50Z'))?.count).toBe(2);
  expect(pair(raw.replace('14:05:35Z', '14:06:50.000000001Z'))).toBeNull();
  expect(pair(raw)?.latest?.btc.close).toBe('102030.0123456789012');
  expect(pair(raw)?.latest?.eth.close).toBe('0.999900');
  const f = fixture();
  f.control.request('start', run); f.control.claimStart();
  const at = lastSlot * 1000 + 35000;
  f.at(at);
  f.control.request('stop', run);
  f.at(at + 1000);
  const terminal = (receipt: string) => f.publish({ state: 'terminal', stop: { ...drain, reason: 'emergency', triggeredAt: at, verifiedAt: at },
    evidence: { observations: 2, slots: [lastSlot - 300, lastSlot], lastSlot,
      lastHash: createHash('sha256').update(receipt).digest('hex'), receipt } });
  terminal(raw);
  expect(f.control.status().phase).toBe('halted');
  terminal(raw.replace('14:05:35Z', '14:05:35.000000001Z'));
  expect(f.control.status().phase).toBe('unconfirmed');
  expect(pair(raw, { observations: 1, slots: [lastSlot] })?.count).toBe(1);
  for (const fields of [{ slots: [lastSlot, lastSlot] }, { observations: 3 }, { slots: [lastSlot - 299, lastSlot] },
    { lastSlot: lastSlot - 300 }, { lastHash: 'f'.repeat(64) }]) expect(pair(raw, fields)).toBeNull();
  for (const bad of [raw.replace('679Z', '677Z'), raw.replace('14:05:35Z', '14:07:00.000000001Z'),
    raw.replace('0.999900', '0'), raw.replace('3135', '3134'), raw.replace('unknown', 'none'),
    raw.replace('3135', '3135,"extra":1'), raw.replace(RELEASE, 'e'.repeat(40))]) expect(pair(bad)).toBeNull();
});

it('owner mode is fixed to the reviewed source, a separate binding, and no fixture switch', () => {
  const f = fixture();
  const path = join(f.dir, 'observer.json');
  const record = { authority: AUTHORITY, revision: RELEASE, version: 'gelt-observer-ui/v1',
    serviceSecret: 's'.repeat(43), window: config };
  writePrivateNew(path, JSON.stringify(record));
  const owner = ownerObserver(path);
  expect(owner.observer.status()).toMatchObject({ source: 'paper', phase: 'unconfirmed', budget: null, samples: null });
  expect(() => owner.observer.request('start', run)).toThrow();
  expect(() => owner.observer.claimStart()).toThrow();
  for (const alteration of [{ serviceSecret: run }, { source: 'fixture' }, { revision: 'e'.repeat(40) }, { authority: 'all' }]) {
    replacePrivate(path, JSON.stringify({ ...record, ...alteration }));
    expect(() => ownerObserver(path)).toThrow();
  }
  const ready = f.control.status();
  expect(observerResponse.safeParse({ ...ready, private: 'unsafe' }).success).toBe(false);
  expect(observerResponse.safeParse({ ...ready, budget: null }).success).toBe(false);
  expect(observerResponse.safeParse({ ...ready, phase: 'expired' }).success).toBe(false);
});

it('enforces named authenticated observer-only HTTP and serializes concurrent clicks to one durable claim', async () => {
  const f = fixture(), secret = 's'.repeat(43), nonce = 'n'.repeat(43);
  const server = createWorker(undefined, secret, undefined, undefined, undefined, undefined, f.control);
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
  const port = (server.address() as { port: number }).port;
  const body = JSON.stringify({ run });
  function call(action: string, input = body, extra = {}, method = 'POST') {
    const path = '/v1/' + action, expiry = String(Date.now() + 5000);
    const auth = observerRequest(secret, path, nonce, expiry, input);
    return new Promise<{ code: number; valid: boolean; raw: string }>((resolve, reject) => {
      const req = post({ hostname: '127.0.0.1', port, path, method, headers: {
        'content-type': 'application/json', authorization: auth, 'x-gelt-session': nonce,
        'x-gelt-session-expires': expiry, 'content-length': Buffer.byteLength(input), ...extra,
      } }, res => {
        let raw = '';
        res.on('data', chunk => { raw += chunk; });
        res.on('end', () => resolve({ code: res.statusCode!, raw,
          valid: res.headers['x-gelt-observer-reply'] === observerReply(secret, auth, raw) }));
      });
      req.on('error', reject); req.end(input);
    });
  }
  try {
    for (const action of ['orders/status', 'connection/status', 'observer/claim', 'observer/start?run=abc']) {
      expect((await call(action)).code).toBe(404);
    }
    for (const extra of [{ authorization: 'Bearer ' + secret }, { authorization: '' }, { origin: 'null' },
      { 'x-gelt-session': 'wrong' }, { 'x-gelt-session-expires': '0' }, { host: 'elsewhere' },
      { 'x-forwarded-proto': 'http' }, { forwarded: 'host=other' }]) {
      expect((await call('observer/start', body, extra)).code).toBe(403);
    }
    expect((await call('observer/start', body, {}, 'GET')).code).toBe(405);
    expect((await call('observer/start', 'x'.repeat(257))).code).toBe(400);
    expect((await call('observer/start', body.replace('}', ',"run":"' + run + '"}'))).code).toBe(400);
    expect((await call('observer/start', JSON.stringify({ run, shell: true }))).code).toBe(409);
    expect((await call('observer/status', '{}')).valid).toBe(true);
    expect(existsSync(join(f.dir, 'start.request'))).toBe(false);
    const starts = await Promise.all(Array.from({ length: 6 }, () => call('observer/start')));
    expect(starts.every(r => r.code === 200 && r.valid && JSON.parse(r.raw).phase === 'starting')).toBe(true);
    expect(f.bound().claimStart()).toBe(run);
    expect(() => f.bound().claimStart()).toThrow();
    const stops = await Promise.all(Array.from({ length: 5 }, () => call('observer/stop')));
    expect(stops.every(r => r.code === 200 && r.valid && JSON.parse(r.raw).phase === 'stopping')).toBe(true);
    expect(f.bound().stopRequested()).toBe(true);
  } finally {
    server.closeAllConnections();
    await new Promise<void>(resolve => server.close(() => resolve()));
  }
});

it('vetoes launch and stops on disappearance or replacement of the bound private directory', () => {
  const f = fixture();
  const original = f.dir + '-original';
  renameSync(f.dir, original);
  roots.push(original);
  expect(f.control.stopRequested()).toBe(true);
  mkdirSync(f.dir, { mode: 0o700 });
  f.publish();
  expect(f.control.stopRequested()).toBe(true);
  expect(f.control.status().phase).toBe('unconfirmed');
  expect(() => f.control.request('start', run)).toThrow();
  expect(existsSync(join(f.dir, 'start.request'))).toBe(false);
});

it('cannot claim Start before durable publication or after any failed file or directory sync', () => {
  for (const failAt of [1, 2, 3, 4, 0]) {
    const f = fixture();
    const sync = fsMutable.fsyncSync;
    let calls = 0;
    const seen: string[] = [];
    const spy = vi.spyOn(fsMutable, 'fsyncSync').mockImplementation(fd => {
      // Inspect from an independent reader while the publishing writer is paused.
      calls++;
      seen.push(f.bound().status().phase);
      if (calls === failAt) throw new Error('synthetic sync failure');
      sync(fd);
    });
    syncBuiltinESMExports();
    try {
      if (failAt) expect(() => f.control.request('start', run)).toThrow();
      else expect(f.control.request('start', run).phase).toBe('starting');
    } finally { spy.mockRestore(); syncBuiltinESMExports(); }
    expect(seen).not.toContain('starting');
    if (failAt) {
      expect(f.bound().status().phase).toBe('unconfirmed');
      expect(() => f.bound().claimStart()).toThrow();
      expect(f.bound().request('start', run).phase).toBe('unconfirmed');
      expect(f.control.request('stop', run).phase).not.toBe('halted');
      expect(f.bound().stopRequested()).toBe(true);
    } else expect(f.bound().claimStart()).toBe(run);
  }
});

it('requires a claimed Start and a scheduled trigger for the first accepted observation and terminal history', () => {
  const slot = from + START_LEAD;
  const f = fixture();
  const row = (started: string) => {
    const receipt = JSON.stringify({
      known_local_microusd: 3135, incremental_spend_microusd: 0, external_exposure: 'unknown', revision: RELEASE,
      slot_end_utc: '2026-12-18T14:00:00Z', started_utc: started, paper_flat_utc: '2026-12-18T14:00:31Z',
      btc_received_utc: '2026-12-18T14:00:32Z', eth_received_utc: '2026-12-18T14:00:33Z',
      collected_utc: '2026-12-18T14:00:34Z', admitted_utc: '2026-12-18T14:00:35Z',
      btc_usd: 85000, eth_usd: 3234,
    });
    return { observations: 1, slots: [slot / 1000], lastSlot: slot / 1000,
      lastHash: createHash('sha256').update(receipt).digest('hex'), receipt };
  };
  const valid = row('2026-12-18T14:00:30Z');
  const early = [row('2026-12-18T14:00:01Z'), row('2026-12-18T14:00:29.999999999Z')];
  const other = fixture();
  other.at(slot + 36000);
  other.publish({ state: 'active', evidence: valid });
  expect(other.control.status()).toMatchObject({ phase: 'unconfirmed', samples: null });
  f.at(slot + 4000);
  f.publish();
  f.control.request('start', run); f.control.claimStart();
  f.at(slot + 36000);
  f.publish({ evidence: valid });
  expect(f.control.status()).toMatchObject({ phase: 'unconfirmed', samples: null });
  f.publish({ state: 'active', evidence: valid });
  expect(f.control.status().phase).toBe('running');
  for (const evidence of early) {
    f.publish({ state: 'active', evidence });
    expect(f.control.status()).toMatchObject({ phase: 'unconfirmed', samples: null });
  }
  f.at(until + 30000);
  for (const evidence of early) {
    f.publish({ state: 'terminal', evidence, stop: drain });
    expect(f.control.status()).toMatchObject({ phase: 'unconfirmed', samples: null });
  }
  f.publish({ state: 'terminal', evidence: valid, stop: drain });
  expect(f.control.status().phase).toBe('expired');
});


it('retains only a fully verified historical stop without refreshing its timestamp', () => {
  const f = fixture();
  f.control.request('start', run);
  f.control.claimStart();
  f.at(until + 30000);
  f.publish({ state: 'terminal', stop: drain });
  f.at(until + DAY);
  expect(f.bound().status()).toMatchObject({ phase: 'expired', verifiedAt: until + 30000, asOf: until + 30000 });
  f.publish({ asOf: until + 30000, state: 'terminal', stop: { ...drain, journalMatched: false } });
  expect(f.control.status().phase).toBe('unconfirmed');
  f.publish({ asOf: until + 30000, state: 'active' });
  expect(f.control.status().phase).toBe('unconfirmed');
});

it('refuses a UI-writable projection even with otherwise valid paper fields', () => {
  const f = fixture();
  f.publish({ source: 'paper', budget: { ...budget, localAsOf: from } });
  const op = new ObserverControl(f.dir, config, 'paper', () => from + START_LEAD);
  expect(op.status()).toMatchObject({ phase: 'unconfirmed', asOf: null });
  expect(() => op.request('start', run)).toThrow();
  expect(() => op.claimStart()).toThrow();
  expect(op.request('stop', run).phase).toBe('unconfirmed');
  expect(op.stopRequested()).toBe(true);
});

it('blocks unverified monthly receipt times and closes Start with watch startup margin', () => {
  const f = fixture();
  f.at(from + START_CUTOFF - 1);
  f.publish({ budget: { ...budget, localAsOf: from } });
  const ready = f.control.status();
  expect(ready.phase).toBe('ready');
  for (const localAsOf of [undefined, from - 1, from + START_CUTOFF]) {
    expect(observerResponse.safeParse({ ...ready, source: 'paper', budget: { ...budget, localAsOf } }).success).toBe(false);
  }
  f.at(from + START_CUTOFF);
  expect(f.control.status().phase).toBe('blocked');
  expect(() => f.control.request('start', run)).toThrow();
});

it('never exposes an incomplete stop and never replaces a prior veto', () => {
  const f = fixture();
  const target = join(f.dir, 'stop.request');
  const original = fsMutable.writeFileSync;
  let sawIncomplete = false;
  const spy = vi.spyOn(fsMutable, 'writeFileSync').mockImplementation((...args) => {
    if (existsSync(target) && statSync(target).size === 0) sawIncomplete = true;
    return original(...args);
  });
  syncBuiltinESMExports();
  try { f.control.request('stop', run); }
  finally { spy.mockRestore(); syncBuiltinESMExports(); }
  expect(sawIncomplete).toBe(false);
  const first = readPrivate(target);
  f.at(from + 124000);
  f.control.request('stop', run);
  expect(first.equals(readPrivate(target))).toBe(true);
  expect(f.control.stopRequested()).toBe(true);
  const other = fixture();
  writePrivateNew(join(other.dir, 'stop.request.pending'), '');
  expect(other.control.stopRequested()).toBe(true);
  expect(() => other.control.request('start', run)).toThrow();
});
