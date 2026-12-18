import { z } from 'zod';
import { opaque } from './connection-contract.js';

export const DAY = 86_400_000;
export const SLOT = 300_000;
export const SLOTS = DAY / SLOT;
export const START_LEAD = 120_000;
// The service triggers 30s AFTER each slot end. The window never moves with a click.
export const TRIGGER_OFFSET = 30_000;
export const FIRST_TICK = START_LEAD + TRIGGER_OFFSET;
// Leave time for the manager's 20-second watch startup and verification.
export const START_CUTOFF = FIRST_TICK - 25_000;
export const MAX_AGE = 120_000;
export const SNAPSHOT_TTL = 15_000;
export const LOCAL_LIMIT = 90_000_000;
const ms = z.number().int().safe().min(Date.UTC(2020, 0)).max(Date.UTC(2100, 0));
const count = z.number().int().safe().nonnegative();
const price = z.string().max(32).regex(/^(0|[1-9]\d*)(\.\d+)?$/).refine(v => /[1-9]/.test(v));
export const observerAction = z.object({ run: opaque }).strict();

export const samples = z.object({
  count: count.max(SLOTS),
  latest: z.object({
    slot: ms, admitted: ms,
    btc: z.object({ close: price, received: ms }).strict(),
    eth: z.object({ close: price, received: ms }).strict(),
  }).strict().nullable(),
}).strict();
const usage = z.object({ calls: count, settledMicros: count, holdsMicros: count }).strict();
export const budget = z.object({
  localAsOf: ms.optional(), month: z.string().regex(/^\d{4}-\d{2}$/), local: usage.nullable(), run: usage.nullable(),
}).strict();
export const windowFields = { run: opaque, from: ms, until: ms };
export type WindowSpec = { run: string; from: number; until: number };

export function utcMonth(t: number) { return new Date(t).toISOString().slice(0, 7); }
export function validWindow(w: WindowSpec) {
  return w.until - w.from === DAY && (w.from + START_LEAD) % SLOT === 0 &&
    utcMonth(w.from) === utcMonth(w.until - 1);
}
export function validSamples(data: z.infer<typeof samples>, w: WindowSpec, now: number) {
  const s = data.latest;
  if (!s) return data.count === 0;
  return data.count > 0 && s.slot % SLOT === 0 && s.slot >= w.from + START_LEAD + (data.count - 1) * SLOT &&
    s.slot + TRIGGER_OFFSET <= s.btc.received && s.btc.received <= s.eth.received && s.eth.received <= s.admitted &&
    s.admitted <= now && s.admitted < w.until && s.admitted - s.slot <= MAX_AGE;
}
export function zeroActivity(u: z.infer<typeof usage> | null) {
  return u !== null && u.calls === 0 && u.settledMicros === 0 && u.holdsMicros === 0;
}

// Known local evidence only. Never subtract this from the gross cap.
export function clearLocal(u: z.infer<typeof budget> | null) {
  return !!u?.local && u.local.holdsMicros === 0 && u.local.settledMicros < LOCAL_LIMIT &&
    (u.month !== '2026-12' || (u.local.settledMicros >= 3135 && u.local.calls > 0)) && zeroActivity(u.run);
}

// Public projection only. No paths, provider/account identity, approval digest or raw error.
export const observerResponse = z.discriminatedUnion('source', [
  z.object({ version: z.literal('v1'), source: z.literal('unavailable') }).strict(),
  z.object({
    version: z.literal('v1'), source: z.enum(['paper', 'fixture']), ...windowFields,
    now: ms, asOf: ms.nullable(), verifiedAt: ms.optional(), phase: z.enum(['blocked', 'ready', 'starting', 'running', 'stopping', 'unconfirmed', 'expired', 'halted']),
    samples: samples.nullable(), budget: budget.nullable(),
  }).strict(),
]).refine(v => {
  if (v.source === 'unavailable') return true;
  if (!validWindow(v)) return false;
  const terminal = v.phase === 'expired' || v.phase === 'halted';
  if (terminal !== (v.verifiedAt !== undefined)) return false;
  if (v.asOf === null) return v.phase === 'unconfirmed' && v.samples === null && v.budget === null;
  const fresh = v.asOf <= v.now && v.now - v.asOf <= SNAPSHOT_TTL;
  if (v.asOf > v.now || (!fresh && !terminal && v.phase !== 'unconfirmed')) return false;
  if (v.verifiedAt !== undefined && (v.verifiedAt < v.from || v.verifiedAt > v.asOf || v.verifiedAt > v.until + 30000 ||
      (v.phase === 'expired' && v.verifiedAt < v.until))) return false;
  if (v.samples && !validSamples(v.samples, v, v.asOf)) return false;
  if (v.budget && (v.budget.month !== utcMonth(v.from) ||
      (v.source === 'paper' && v.budget.localAsOf === undefined) ||
      (v.budget.localAsOf !== undefined && (v.budget.localAsOf < v.from || v.budget.localAsOf > v.asOf)))) return false;
  if (v.phase === 'blocked' || v.phase === 'unconfirmed' || v.phase === 'stopping') return true;
  if (!v.samples || !clearLocal(v.budget) || v.asOf < v.from) return false;
  if (v.phase === 'ready' || v.phase === 'starting') return v.now < v.from + FIRST_TICK && v.samples.count === 0;
  if (v.phase === 'expired') return v.asOf >= v.until;
  if (v.phase === 'running') return v.now < v.until;
  return true;
});
export type ObserverResponse = z.infer<typeof observerResponse>;
export type ObserverStatus = Exclude<ObserverResponse, {source: 'unavailable'}>;
