'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { observerResponse, type ObserverStatus } from '../../worker/src/observer-contract';
import { controls } from './observer-view';

type Action = 'start' | 'stop';
type Access = 'checking' | 'locked' | 'offline' | 'unknown' | 'available';

const clock = () => ({ monotonic: performance.now(), wall: Date.now() });
type Sample = ReturnType<typeof clock>;
const elapsed = (start: Sample, end: Sample) =>
  Math.max(end.monotonic - start.monotonic, end.wall - start.wall);

export function useObserver() {
  const [access, setAccess] = useState<Access>('checking');
  const [snapshot, setSnapshot] = useState<{ data: ObserverStatus; received: Sample; validFor: number }>();
  const [attempt, setAttempt] = useState<{ run: string; action: Action; at: Sample }>();
  const [tick, setTick] = useState<Sample>();
  const pending = useRef<{ action: Action | 'status'; abort: AbortController } | null>(null);
  const sent = useRef(new Set<string>());
  const request = useCallback(async (action: 'status' | Action, run?: string) => {
    if (pending.current && (action === 'status' || pending.current.action === 'stop' || pending.current.action === action)) return;
    let csrf = '';
    try { csrf = sessionStorage.getItem('gelt-csrf') ?? ''; } catch { /* No protected access. */ }
    if (window.top !== window || !/^[A-Za-z0-9_-]{43}$/.test(csrf)) { setSnapshot(undefined); setAccess('locked'); return; }
    if (action !== 'status') {
      if (!run || sent.current.has(action + run)) return;
      sent.current.add(action + run);
      setAttempt({ run, action, at: clock() });
    }
    pending.current?.abort.abort();
    const abort = new AbortController();
    pending.current = { action, abort };
    const began = clock();
    const timeout = window.setTimeout(() => abort.abort(), 5000);
    try {
      const response = await fetch('/api/connection/observer-' + action, {
        method: 'POST', credentials: 'same-origin', cache: 'no-store', redirect: 'error', signal: abort.signal,
        headers: { 'Content-Type': 'application/json', 'X-Gelt-CSRF': csrf },
        body: JSON.stringify(run ? { run } : {}),
      });
      if (pending.current?.abort !== abort) return;
      if (response.status === 401 || response.status === 403) { setSnapshot(undefined); setAccess('locked'); return; }
      if (!response.ok) throw new Error();
      const data = observerResponse.parse(await response.json());
      if (pending.current?.abort !== abort) return;
      if (data.source === 'unavailable') { setSnapshot(undefined); setAccess('offline'); return; }
      if (run && run !== data.run) throw new Error();
      const validFor = Number(response.headers.get('x-gelt-session-remaining-ms'));
      if (!Number.isSafeInteger(validFor) || validFor > 3600000 || validFor <= elapsed(began, clock())) {
        setSnapshot(undefined); setAccess('locked'); return;
      }
      setSnapshot({ data, received: began, validFor });
      setTick(clock());
      setAccess('available');
    } catch {
      // Retain the handle for Emergency Stop. Poll status only, never retry a mutation.
      if (pending.current?.abort === abort) setAccess('unknown');
    } finally {
      clearTimeout(timeout);
      if (pending.current?.abort === abort) pending.current = null;
    }
  }, []);

  useEffect(() => {
    const read = () => { if (!document.hidden) void request('status'); };
    read();
    const timer = window.setInterval(read, 3000);
    const ticks = window.setInterval(() => setTick(clock()), 1000);
    document.addEventListener('visibilitychange', read);
    return () => {
      clearInterval(timer); clearInterval(ticks);
      document.removeEventListener('visibilitychange', read);
      pending.current?.abort.abort(); pending.current = null;
    };
  }, [request]);

  const expired = !!snapshot && elapsed(snapshot.received, tick ?? snapshot.received) >= snapshot.validFor;
  useEffect(() => {
    if (!expired) return;
    setSnapshot(undefined);
    setAccess('locked');
  }, [expired]);
  const data = expired ? undefined : snapshot?.data;
  const state = snapshot && controls(snapshot.data, elapsed(snapshot.received, tick ?? snapshot.received));
  const trying = attempt?.run === data?.run ? attempt?.action : undefined;
  const unresolved = attempt && trying && tick && elapsed(attempt.at, tick) >= 5000 &&
    (trying === 'stop' ? !state?.closed && data?.phase !== 'stopping' : data?.phase === 'ready' || data?.phase === 'blocked');
  const stale = access !== 'available' || state?.stale || !!unresolved;
  const start = !expired && !!state?.canStart && !stale && !trying;
  const stop = !!data && trying !== 'stop' && (state?.canStop || (trying === 'start' && (data.phase === 'ready' || data.phase === 'blocked')));
  function issue(action: Action) {
    if (!snapshot || elapsed(snapshot.received, clock()) >= snapshot.validFor || (action === 'start' ? !start || !controls(snapshot.data, elapsed(snapshot.received, clock())).canStart : !stop)) return;
    void request(action, snapshot.data.run);
  }
  return { data, access: expired ? 'locked' as const : access, state, trying, stale, start, stop, issue };
}
