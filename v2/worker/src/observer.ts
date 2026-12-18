import { lstatSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { z } from 'zod';
import { opaque } from './connection-contract.js';
import { privateDirectory, publishPrivateIntent, publishPrivateStop, readPrivate, writePrivateNew } from './private-files.js';
import { budget, clearLocal, LOCAL_LIMIT, observerResponse, SNAPSHOT_TTL, FIRST_TICK, START_CUTOFF,
  utcMonth, validWindow, windowFields, type ObserverStatus } from './observer-contract.js';
import { signedStart, verifyStart, type SignedStart } from './observer-auth.js';
import { readPublication } from './observer-publication.js';
import { acceptedPair, AUTHORITY, RELEASE } from './observer-receipt.js';

const time = z.number().int().safe().positive();
const binding = z.object({ ...windowFields, knownLocalMicros: z.number().int().nonnegative().lt(LOCAL_LIMIT) })
  .strict().refine(w => validWindow(w) && (utcMonth(w.from) !== '2026-12' || w.knownLocalMicros >= 3135));
const scope = { authority: z.literal(AUTHORITY), revision: z.literal(RELEASE) };
const request = z.object({ ...windowFields, issued: time }).strict();
const proof = z.object({
  reason: z.enum(['expiry', 'emergency']), triggeredAt: time, verifiedAt: time,
  threeInactive: z.literal(true), noJobsOrProcesses: z.literal(true), unchangedInvocation: z.literal(true),
  successfulExits: z.literal(true), consumed: z.literal(true), attempted: z.literal(true), journalMatched: z.literal(true),
  lockoutLatched: z.literal(true), operatorKillLatched: z.literal(true), stateVerified: z.literal(true),
}).strict();
const facts = z.object({
  ...scope, ...windowFields, source: z.enum(['paper', 'fixture']), asOf: time,
  state: z.enum(['prepared', 'active', 'draining', 'terminal', 'unknown']),
  gates: z.object({
    release: z.boolean(), ownerApproval: z.boolean(), supervision: z.boolean(), rollback: z.boolean(),
    clock: z.boolean(), flatExclusivePaper: z.boolean(), freeFeed: z.boolean(), noLocalIncident: z.boolean(),
    operatorConnected: z.boolean(),
  }).strict(),
  evidence: z.unknown(), budget: z.unknown(), stop: z.unknown(),
}).strict();

function decode(raw: Buffer) {
  const value = JSON.parse(raw.toString());
  if (!raw.equals(Buffer.from(JSON.stringify(value)))) throw new Error('noncanonical record');
  return value;
}

// Separate private directory per campaign. The existing supervisor alone can
// issue evidence and act on an intent. No browser input selects a path or time.
export class ObserverControl {
  private readonly window;
  private readonly identity;
  constructor(private readonly root: string, window: unknown, private readonly source: 'fixture' | 'paper',
    private readonly clock: () => number = Date.now) {
    this.window = binding.parse(window);
    privateDirectory(root);
    this.identity = lstatSync(root, { bigint: true });
  }

  private checkDirectory() {
    privateDirectory(this.root);
    const st = lstatSync(this.root, { bigint: true });
    if (st.dev !== this.identity.dev || st.ino !== this.identity.ino) throw new Error('changed custody');
  }

  private matches(candidate: Pick<ObserverStatus, 'run' | 'from' | 'until'>) {
    const w = this.window;
    return candidate.run === w.run && candidate.from === w.from && candidate.until === w.until;
  }

  private approvedStart(input: unknown) {
    const authority = z.object({ ...windowFields, start_public_key: z.string() }).strict()
      .parse(decode(readPublication(this.root, 'armed')));
    const record = signedStart.parse(input);
    if (!this.matches(authority) || !this.matches(record)) throw new Error('wrong campaign');
    return verifyStart(record, authority.start_public_key);
  }

  private read(name: 'start.request' | 'start.request.pending' | 'start.request.committed' | 'start.claimed' | 'stop.request') {
    this.checkDirectory();
    if (name === 'stop.request') {
      try {
        lstatSync(join(this.root, 'stop.request.pending'));
        throw new Error('publishing stop');
      } catch (e) { if ((e as NodeJS.ErrnoException).code !== 'ENOENT') throw e; }
    }
    try {
      const raw = name === 'start.claimed' && this.source === 'paper' ?
        readPublication(this.root, name) : readPrivate(join(this.root, name), 256, true);
      const value = this.source === 'paper' && name !== 'stop.request'
        ? this.approvedStart(decode(raw)) : request.parse(decode(raw));
      if (JSON.stringify(value) !== raw.toString()) throw new Error('noncanonical intent');
      if (!this.matches(value) || (name !== 'stop.request' &&
          (value.issued < value.from || value.issued >= value.from + START_CUTOFF))) throw new Error('request binding');
      return value;
    } catch (e) {
      if ((e as NodeJS.ErrnoException).code === 'ENOENT') {
        this.checkDirectory();
        return null;
      }
      throw e;
    }
  }

  status(): ObserverStatus {
    try { return this.verifiedStatus(); } catch {
      // Even on reload a lost snapshot cannot hide the bound emergency veto.
      const { run, from, until } = this.window;
      return { version: 'v1', source: this.source, run, from, until, now: this.clock(),
        asOf: null, phase: 'unconfirmed', samples: null, budget: null };
    }
  }

  private verifiedStatus(): ObserverStatus {
    this.checkDirectory();
    const { run, from, until, knownLocalMicros } = this.window;
    const f = facts.parse(decode(this.source === 'paper' ? readPublication(this.root, 'snapshot.json')
      : readPrivate(join(this.root, 'snapshot.json'), 16384, true)));
    const start = this.read('start.request'), claimed = this.read('start.claimed'), stop = this.read('stop.request');
    const committed = this.read('start.request.committed');
    if (this.read('start.request.pending') || JSON.stringify(committed) !== JSON.stringify(start)) throw new Error('unpublished intent');
    const now = this.clock();
    if (f.state === 'unknown' || !this.matches(f) || f.source !== this.source || f.asOf > now || (stop && stop.issued > now) ||
        (claimed && JSON.stringify(claimed) !== JSON.stringify(start))) throw new Error('snapshot binding');
    const verified = proof.safeParse(f.stop);
    // Bound raw admission nanoseconds before converting times for the screen.
    const cutoff = verified.success && f.state === 'terminal' ? Math.min(f.asOf, verified.data.verifiedAt) : f.asOf;
    const pair = acceptedPair(f.evidence, this.window, cutoff, knownLocalMicros);
    const history = pair?.count && (!claimed || f.state === 'prepared') ? null : pair;
    const spend = budget.safeParse(f.budget);
    const usage = spend.success && spend.data.month === utcMonth(from) ? spend.data : null;
    if (usage?.local && (usage.local.settledMicros < knownLocalMicros ||
        (knownLocalMicros > 0 && usage.local.calls === 0))) usage.local = null;
    const accounted = clearLocal(usage) && usage?.local?.settledMicros === knownLocalMicros;
    const safe = accounted && Object.values(f.gates).every(Boolean);
    const fresh = now - f.asOf <= SNAPSHOT_TTL;
    let phase: ObserverStatus['phase'] = 'unconfirmed';
    // A verified terminal receipt is historical evidence. Never refresh
    // its original verification timestamp or infer current host liveness.
    let recorded: number | undefined;
    if (claimed && f.state === 'terminal' && history && accounted &&
        f.gates.release && f.gates.clock && f.gates.noLocalIncident) {
      if (verified.success) {
        // Measure only from the operator's immutable receipt. A changed
        // inbox timestamp cannot move the deadline on a later reload.
        const { reason, triggeredAt: at, verifiedAt } = verified.data;
        const bound = reason === 'expiry' ? at === until && (!stop || stop.issued >= until) : at === stop?.issued && at < until;
        if (bound && at >= claimed.issued && verifiedAt >= at && verifiedAt - at <= 30000 && verifiedAt <= f.asOf) {
          phase = reason === 'expiry' ? 'expired' : 'halted';
          recorded = verifiedAt;
        }
      }
    } else if (fresh && f.stop === null && f.state !== 'terminal') {
      if (stop || f.state === 'draining' || (start && now >= until)) {
        const since = Math.min(stop?.issued ?? until, until);
        if (since <= now && now - since <= 30000) phase = 'stopping';
      } else if (f.state === 'prepared' && !start) {
        phase = safe && history?.count === 0 && f.asOf >= from && now < from + START_CUTOFF ? 'ready' : 'blocked';
      } else if (start && now >= start.issued && now < until && safe && history) {
        if (f.state === 'prepared' && now < from + FIRST_TICK && now - start.issued <= SNAPSHOT_TTL &&
            history.count === 0) phase = 'starting';
        if (f.state === 'active' && claimed && f.asOf >= claimed.issued) phase = 'running';
      }
    }
    const result = observerResponse.parse({ version: 'v1', source: this.source, run, from, until, now,
      asOf: f.asOf, phase, samples: history, budget: usage, ...(recorded ? { verifiedAt: recorded } : {}) });
    if (result.source === 'unavailable') throw new Error('missing observer');
    return result;
  }

  request(action: 'start' | 'stop', run: string, signed?: SignedStart) {
    if (run !== this.window.run) throw new Error('wrong campaign');
    const file = action === 'start' ? 'start.request' : 'stop.request';
    if (this.read(file)) return this.status();
    if (action === 'start') {
      if (this.status().phase !== 'ready') throw new Error('not ready');
    } else {
      // Stop is also a durable veto on an in-flight Start, even if evidence has failed.
      const status = this.status();
      if (status.phase === 'expired' || status.phase === 'halted') return status;
    }
    const { from, until } = this.window;
    const issued = this.clock();
    if (action === 'start' && (issued < from || issued >= from + START_CUTOFF)) throw new Error('closed window');
    this.checkDirectory();
    try {
      let bytes = JSON.stringify({ run, from, until, issued });
      if (action === 'start' && this.source === 'paper') {
        const record = this.approvedStart(signed);
        if (record.issued > issued || record.expires <= this.clock()) throw new Error('expired start');
        bytes = JSON.stringify(record);
      }
      if (action === 'start') publishPrivateIntent(join(this.root, file), bytes);
      else publishPrivateStop(join(this.root, file), bytes);
    } catch (e) {
      if ((e as NodeJS.ErrnoException).code !== 'EEXIST' || !this.read(file)) throw e;
    }
    return this.status();
  }

  // Operator-side handoff only. Never exposed as a worker route. A lost claim is
  // terminal. The operator must recheck real custody and stop veto at the timer.
  claimStart() {
    if (this.source !== 'fixture') throw new Error('operator required');
    const intent = this.read('start.request');
    if (!intent || this.status().phase !== 'starting' || this.clock() >= Math.min(intent.issued + 5000, intent.from + START_CUTOFF)) throw new Error('not armed');
    this.checkDirectory();
    writePrivateNew(join(this.root, 'start.claimed'), JSON.stringify(intent), true);
    if (this.status().phase !== 'starting' || this.clock() >= Math.min(intent.issued + 5000, intent.from + START_CUTOFF)) throw new Error('claim uncertain');
    return this.window.run;
  }

  stopRequested() {
    try { return !!this.read('stop.request'); } catch { return true; }
  }
}

// Opt-in owner mode is incompatible with the provider worker. Its only input
// is a private one-campaign handoff. There is no fixture selector on this path.
export function ownerObserver(path: string) {
  const config = z.object({ ...scope, version: z.literal('gelt-observer-ui/v1'), serviceSecret: opaque,
    window: binding }).strict().parse(decode(readPrivate(path, 2048, true)));
  if (config.window.run === config.serviceSecret) throw new Error('reused secret');
  return { serviceSecret: config.serviceSecret, observer: new ObserverControl(dirname(path), config.window, 'paper') };
}
