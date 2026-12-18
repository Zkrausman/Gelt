import { observerReply, observerRequest } from '../../worker/src/observer-auth';
import { sessionSigner, signStart, verificationKey } from './observer-start';
import { observerAction, observerResponse, START_CUTOFF, validWindow, windowFields } from '../../worker/src/observer-contract';
import { randomBytes, createHash } from 'node:crypto';
import { listResearch, readResearch } from '../../worker/src/research-store';
import { MAX_RESEARCH_RESPONSE_BYTES } from '../../worker/src/research-contract';
import { researchDetailInput, researchListResponse, researchDetailResponse } from './research-response';
import { dirname, join } from 'node:path';
import { z } from 'zod';
import { readPrivate, consumePrivate } from '../../worker/src/private-files';
import { equalSecret } from '../../worker/src/security';
import { opaque, empty, selectionInput, statusSchema, initiatedSchema, callbackInput } from '../../worker/src/connection-contract';
import { historyPageInputSchema, historyDetailInputSchema, historyListResponseSchema, historyDetailResponseSchema } from '../../worker/src/history-contract';
import { orderSurfaceSchema } from '../../worker/src/contract';
import { handoffDraftSchema, handoffReviewInputSchema, handoffInvalidateInputSchema, handoffResponseSchema, handoffStatusSchema } from '../../worker/src/pi-handoff-contract';
import { readSimulationSnapshot } from '../../worker/src/simulation-view-reader';
import { simulationSelectionSchema, simulationListSchema, simulationDetailSchema } from '../../worker/src/simulation-view-contract';
const ORIGIN = 'http://127.0.0.1:3000';
const COOKIE = '__Host-gelt';
const headers = { 'Cache-Control': 'no-store', 'Referrer-Policy': 'no-referrer', 'X-Content-Type-Options': 'nosniff' };
const json = (value: Record<string, unknown>, status = 200, extra = {}) => Response.json({ version: 'v1', ...value }, { status, headers: { ...headers, ...extra } });
export class ConnectionBff {
  private session: { id: string; csrf: string; expires: number; signer?: ReturnType<typeof sessionSigner> } | null = null;
  constructor(private configPath?: string, private transport: typeof fetch = fetch, private now = Date.now, private ingressSecret = process.env.GELT_INGRESS_SECRET, private researchRoot = process.env.GELT_RESEARCH_ROOT,
    private simulation = process.env.GELT_SIMULATION_VIEW === 'recorded-fixture-only' ? { path: process.env.GELT_SIMULATION_FIXTURE, digest: process.env.GELT_SIMULATION_FIXTURE_SHA256 } : undefined) {}
  private config() {
    const raw = JSON.parse(readPrivate(this.configPath!).toString('utf8'));
    const observerWindow = z.object({ ...windowFields, startPublicKey: z.string().regex(/^[a-f0-9]{64}$/) }).strict().refine(validWindow);
    const config = z.object({ serviceSecret: opaque, observerWindow: observerWindow.optional() }).strict().parse(raw);
    if (config.observerWindow && process.env.GELT_OBSERVER_ONLY !== '1') throw new Error('observer mode required');
    return config;
  }
  async handle(req: Request, operation: string): Promise<Response> {
    let bootstrapStage = 'request';
    let bootstrapOutcome = 'unavailable';
    const respond = (value: Record<string, unknown>, status = 200, extra = {}) => json(value, status, {
      ...extra,
      ...(operation === 'bootstrap' && process.env.GELT_SIMULATION_DIAGNOSTICS === '1'
        ? { 'X-Gelt-Bootstrap-Stage': bootstrapStage, 'X-Gelt-Bootstrap-Outcome': bootstrapOutcome }
        : {}),
    });
    try {
      const url = new URL(req.url);
      // Next synthesizes request.url with localhost; authority comes from raw gated Host, never that synthetic origin.
      if (req.headers.get('host') !== '127.0.0.1:3000') return respond({ error: 'forbidden' }, 403);
      bootstrapStage = 'host-validated';
      if (!this.ingressSecret || !equalSecret(req.headers.get('x-gelt-ingress'), this.ingressSecret)) return respond({ error: 'forbidden' }, 403);
      bootstrapStage = 'ingress-validated';
      const generated: Record<string, string> = { 'x-forwarded-host': '127.0.0.1:3000', 'x-forwarded-port': '3000', 'x-forwarded-proto': 'http', 'x-forwarded-for': '127.0.0.1' };
      if ([...req.headers].some(([k, v]) => (k === 'forwarded' || k.startsWith('x-forwarded-')) && generated[k] !== v)) return respond({ error: 'forbidden' }, 403);
      const callback = operation === 'callback';
      const observer = operation === 'observer-status' || operation === 'observer-start' || operation === 'observer-stop';
      if (process.env.GELT_OBSERVER_ONLY === '1' && !observer && operation !== 'bootstrap' && operation !== 'disconnect') {
        return respond({ error: 'unsupported_operation' }, 404);
      }
      if (!callback && req.headers.get('origin') !== ORIGIN) return respond({ error: 'forbidden' }, 403);
      bootstrapStage = 'origin-validated';
      if (url.pathname !== `/api/connection/${operation}` || (!callback && url.search)) return respond({ error: 'invalid_request' }, 400);
      bootstrapStage = 'path-validated';
      if (callback ? req.method !== 'GET' : req.method !== 'POST') return respond({ error: 'method_not_allowed' }, 405);
      bootstrapStage = 'method-validated';
      if (!this.configPath) return respond({ error: 'setup_required' }, 503);
      const config = this.config();
      bootstrapStage = 'configuration-validated';
      let input: unknown = {};
      if (!callback) {
        if (req.headers.get('content-type') !== 'application/json') return respond({ error: 'invalid_request' }, 400);
        // Stream bound rather than trusting Content-Length from the browser.
        if (!req.body) return respond({ error: 'invalid_request' }, 400);
        const reader = req.body.getReader(); let bytes = 0; const parts: Uint8Array[] = [];
        let timedOut = false;
        const timeout = setTimeout(() => { timedOut = true; void reader.cancel(); }, 3000);
        try {
          while (true) {
            const { value, done } = await reader.read();
            if (done) break;
            bytes += value.length;
            if (bytes > (observer ? 128 : 4096)) throw new Error('input too large');
            parts.push(value);
          }
          if (timedOut) throw new Error('input timeout');
          const raw = Buffer.concat(parts).toString('utf8');
          input = JSON.parse(raw);
          if (observer && raw !== JSON.stringify(input)) return respond({ error: 'invalid_request' }, 400);
        }
        finally { clearTimeout(timeout); await reader.cancel(); }
      }
      if (operation === 'bootstrap') {
        bootstrapStage = 'body-validated';
        const { bootstrap } = z.object({ bootstrap: opaque }).strict().parse(input);
        if (config.observerWindow && (equalSecret(bootstrap, config.serviceSecret) ||
            equalSecret(bootstrap, config.observerWindow.run))) return respond({ error: 'forbidden' }, 403);
        const path = join(dirname(this.configPath), 'bootstrap.json');
        bootstrapStage = 'grant-read';
        const grantBytes = readPrivate(path);
        const grant = z.object({ digest: z.string().regex(/^[a-f0-9]{64}$/), expiresAt: z.number().int() }).strict().parse(JSON.parse(grantBytes.toString('utf8')));
        if (grant.expiresAt <= this.now()) { bootstrapOutcome = 'grant-expired'; return respond({ error: 'forbidden' }, 403); }
        if (!equalSecret(createHash('sha256').update(bootstrap).digest('hex'), grant.digest)) { bootstrapOutcome = 'grant-mismatch'; return respond({ error: 'forbidden' }, 403); }
        bootstrapStage = 'grant-validated';
        // Synchronous durable consumption before granting a session; restarts cannot replay.
        consumePrivate(path, grantBytes);
        bootstrapStage = 'grant-consumed';
        if (grant.expiresAt <= this.now()) { bootstrapOutcome = 'grant-expired-after-consumption'; return respond({ error: 'forbidden' }, 403); }
        this.session = { id: randomBytes(32).toString('base64url'), csrf: randomBytes(32).toString('base64url'), expires: this.now() + 3600000,
          ...(config.observerWindow ? { signer: sessionSigner(bootstrap) } : {}) };
        bootstrapStage = 'session-created';
        bootstrapOutcome = 'session-created';
        return respond({ version: 'v1', csrf: this.session.csrf }, 200, { 'Set-Cookie': `${COOKIE}=${this.session.id}; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=3600` });
      }
      const cookies = (req.headers.get('cookie') ?? '').split(';').map(s => s.trim()).filter(s => s.startsWith(COOKIE + '='));
      const s = this.session;
      if (!s || s.expires <= this.now() || cookies.length !== 1 || !equalSecret(cookies[0].slice(COOKIE.length + 1), s.id)) return respond({ error: 'unauthorized' }, 401);
      if (!callback && !equalSecret(req.headers.get('x-gelt-csrf'), s.csrf)) return respond({ error: 'forbidden' }, 403);
      if (operation === 'disconnect' && process.env.GELT_OBSERVER_ONLY === '1') {
        empty.parse(input);
        this.session = null;
        return respond({ state: 'disconnected', reason: 'offline', expiresAt: null, accounts: [], selected: null, execution: false },
          200, { 'Set-Cookie': COOKIE + '=; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=0' });
      }
      if (observer && process.env.GELT_OBSERVER_ONLY !== '1') {
        return operation === 'observer-status' ? respond({ source: 'unavailable' }) : respond({ error: 'unavailable' }, 409);
      }
      if (!observer && !['status', 'initiate', 'callback', 'discover', 'select', 'disconnect', 'history', 'intent', 'order-status', 'pi-status', 'pi-prepare', 'pi-review', 'pi-invalidate', 'research-list', 'research-detail', 'simulation-list', 'simulation-detail'].includes(operation)) return respond({ error: 'unsupported_operation' }, 404);
      if (operation === 'simulation-list' || operation === 'simulation-detail') {
        const selected = operation === 'simulation-detail' ? simulationSelectionSchema.parse(input) : (empty.parse(input), null);
        const result = readSimulationSnapshot(this.simulation?.path, this.simulation?.digest);
        if (this.session !== s || s.expires <= this.now()) return respond({ error: 'unauthorized' }, 401);
        if (!selected) return respond(simulationListSchema.parse({ version: 'v1', sessionExpiresAt: s.expires, state: result.state,
          items: result.state === 'available' ? result.snapshot.runs.map(({ id, label }) => ({ id, label })) : [] }));
        const run = result.state === 'available' ? result.snapshot.runs.find(r => r.id === selected.runId) : undefined;
        return respond(simulationDetailSchema.parse({ version: 'v1', sessionExpiresAt: s.expires,
          ...(run ? { state: 'available', run } : { state: result.state === 'available' ? 'missing' : result.state }) }));
      }
      // Research reads share only the owner-session boundary. No account lookup,
      // worker dispatch, provisioning, artifact execution or caller-chosen root.
      if (operation === 'research-list' || operation === 'research-detail') {
        const selected = operation === 'research-detail' ? researchDetailInput.parse(input) : (empty.parse(input), null);
        const result = !this.researchRoot ? { state: 'unavailable' as const } : selected
          ? readResearch(this.researchRoot, selected.evidenceId) : listResearch(this.researchRoot);
        if (this.session !== s || s.expires <= this.now()) return respond({ error: 'unauthorized' }, 401);
        const value = operation === 'research-list' && result.state === 'available' && 'items' in result
          ? { state: 'available', items: result.items.map(item => ({ evidenceId: item.evidenceId, state: item.result.state })) }
          : result;
        const schema = operation === 'research-list' ? researchListResponse : researchDetailResponse;
        const payload = schema.parse({ ...value, version: 'v1', sessionExpiresAt: s.expires });
        if (Buffer.byteLength(JSON.stringify(payload), 'utf8') > MAX_RESEARCH_RESPONSE_BYTES) throw new Error('research response too large');
        return respond(payload);
      }
      if (callback) {
        const keys = [...url.searchParams.keys()];
        if (keys.length !== 2 || new Set(keys).size !== 2 || (!keys.includes('code') && !keys.includes('error')) || !keys.includes('state')) throw new Error('callback rejected');
        input = callbackInput.parse(Object.fromEntries(url.searchParams));
      } else if (operation === 'observer-start' || operation === 'observer-stop') input = observerAction.parse(input);
      else if (operation === 'select') input = selectionInput.parse(input);
      else if (operation === 'history') input = historyPageInputSchema.parse(input);
      else if (operation === 'intent') input = historyDetailInputSchema.parse(input);
      else if (operation === 'pi-prepare') input = handoffDraftSchema.parse(input);
      else if (operation === 'pi-review') input = handoffReviewInputSchema.parse(input);
      else if (operation === 'pi-invalidate') input = handoffInvalidateInputSchema.parse(input);
      else empty.parse(input);
      let body = JSON.stringify(input);
      if (operation === 'observer-start' && config.observerWindow) {
        const { run, from, until, startPublicKey } = config.observerWindow;
        const issued = this.now(), expires = Math.min(s.expires, issued + 5000, from + START_CUTOFF);
        if (!s.signer || run !== observerAction.parse(input).run || verificationKey(s.signer) !== startPublicKey ||
            issued < from || issued >= expires) throw new Error('start unavailable');
        body = JSON.stringify(signStart(s.signer, { run, from, until, issued, expires }));
      }
      if (observer && (this.session !== s || s.expires <= this.now())) return respond({ error: 'unauthorized' }, 401);
      const workerPath = observer ? 'observer/' + operation.slice('observer-'.length) : operation === 'history' ? 'history/list' : operation === 'intent' ? 'history/intent' : operation === 'order-status' ? 'orders/status' : operation.startsWith('pi-') ? `pi-handoff/${operation.slice(3)}` : `connection/${operation}`;
      const session = observer ? randomBytes(32).toString('base64url') : s.id;
      const expires = String(observer ? Math.min(this.now() + 5000, s.expires) : s.expires);
      const authorization = observer
        ? observerRequest(config.serviceSecret, '/v1/' + workerPath, session, expires, body)
        : 'Bearer ' + config.serviceSecret;
      const response = await this.transport('http://127.0.0.1:4100/v1/' + workerPath, {
        method: 'POST', redirect: 'error', signal: AbortSignal.timeout(observer ? 4000 : 45000),
        headers: { 'Content-Type': 'application/json', Authorization: authorization,
          'X-Gelt-Session': session, 'X-Gelt-Session-Expires': expires }, body,
      });
      // Worker is private but output is still untrusted. Never relay raw errors.
      const reader = response.body?.getReader(); if (!reader) throw new Error('empty worker response');
      let size = 0; const parts: Uint8Array[] = [];
      const maxOutput = operation === 'history' || operation === 'intent' ? 131072 : 32768;
      try { while (true) { const { value, done } = await reader.read(); if (done) break; size += value.length; if (size > maxOutput) throw new Error('large worker output'); parts.push(value); } }
      finally { await reader.cancel(); }
      // History may finish after the authoritative owner session expires or is
      // replaced. Classify only that known denial; private-worker errors remain
      // generic and never become a claim about the browser's authenticated state.
      if ((operation === 'history' || operation === 'intent') && (this.session !== s || s.expires <= this.now())) return respond({ error: 'unauthorized' }, 401);
      if (!response.ok || this.session !== s || s.expires <= this.now()) throw new Error('worker unavailable');
      const raw = Buffer.concat(parts).toString('utf8');
      const value = JSON.parse(raw);
      if (observer) {
        if (Number(expires) <= this.now() || JSON.stringify(value) !== raw ||
            !equalSecret(response.headers.get('x-gelt-observer-reply'), observerReply(config.serviceSecret, authorization, raw))) {
          throw new Error('invalid observer response');
        }
        const status = observerResponse.parse(value);
        if (status.source === 'paper' && status.phase === 'ready') {
          const w = config.observerWindow;
          if (!w || !s.signer || verificationKey(s.signer) !== w.startPublicKey ||
              w.run !== status.run || w.from !== status.from || w.until !== status.until) status.phase = 'blocked';
        }
        if (operation !== 'observer-status' && (status.source === 'unavailable' || status.run !== observerAction.parse(input).run)) throw new Error('observer mismatch');
        const remaining = s.expires - this.now();
        if (remaining <= 0) return respond({ error: 'unauthorized' }, 401);
        return respond(status, 200, { 'X-Gelt-Session-Remaining-Ms': String(remaining) });
      }
      if (operation === 'history') return respond(historyListResponseSchema.parse(value) as unknown as Record<string, unknown>);
      if (operation === 'intent') return respond(historyDetailResponseSchema.parse(value) as unknown as Record<string, unknown>);
      if (operation === 'order-status') return respond(orderSurfaceSchema.parse(value) as unknown as Record<string, unknown>);
      if (operation.startsWith('pi-')) return respond((operation === 'pi-prepare' || operation === 'pi-review' ? handoffResponseSchema : handoffStatusSchema).parse(value) as unknown as Record<string, unknown>);
      const output = operation === 'initiate' ? initiatedSchema.parse(value) : statusSchema.parse(value);
      if ('expiresAt' in output && output.expiresAt !== null && output.expiresAt <= this.now()) throw new Error('expired output');
      if (callback) return new Response(null, { status: 303, headers: { ...headers, Location: '/connect' } });
      if (operation === 'disconnect') { this.session = null; return respond(output, 200, { 'Set-Cookie': `${COOKIE}=; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=0` }); }
      return respond(output);
    } catch {
      // Never include callback URLs, codes, Zod issues, transport errors or provider output.
      if (operation === 'callback') return new Response(null, { status: 303, headers: { ...headers, Location: '/connect' } });
      return respond({ version: 'v1', error: 'connection_unavailable' }, 409);
    }
  }
}
// Next production single-process deployment only. No persisted browser sessions.
const globals = globalThis as typeof globalThis & { geltBff?: ConnectionBff };
export function connectionBff() { return globals.geltBff ??= new ConnectionBff(process.env.GELT_BFF_CONFIG); }
