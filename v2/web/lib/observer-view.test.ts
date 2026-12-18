import { expect, it } from 'vitest';
import { closePrice, controls, countdown, usdMicros } from './observer-view';
import { DAY, START_CUTOFF, type ObserverStatus } from '../../worker/src/observer-contract';

it('renders exact decimal amounts, integer micros, unknown and zero distinctly', () => {
  expect(usdMicros()).toBe('Unavailable');
  expect(usdMicros(0)).toBe('$0.00');
  expect(usdMicros(1)).toBe('$0.000001');
  expect(usdMicros(3135)).toBe('$0.003135');
  expect(usdMicros(100000000)).toBe('$100.00');
  expect(usdMicros(Number.MAX_SAFE_INTEGER)).toBe('$9,007,199,254.740991');
  expect(closePrice('100023.45000001')).toBe('$100,023.45000001');
  expect(closePrice()).toBe('Unavailable');
});

it('disables stale starts, retains emergency access, and never infers stopped from a timer', () => {
  const from = Date.UTC(2026, 11, 18, 13, 58);
  const now = from + START_CUTOFF - 1000;
  const data: ObserverStatus = { version: 'v1', source: 'fixture', run: 'x'.repeat(43), phase: 'ready',
    from, until: from + DAY, now, asOf: now, samples: { count: 0, latest: null },
    budget: { month: '2026-12', local: { settledMicros: 3135, holdsMicros: 0, calls: 1 },
      run: { settledMicros: 0, holdsMicros: 0, calls: 0 } } };
  expect(controls(data, 999).canStart).toBe(true);
  expect(controls(data, 1000).canStart).toBe(false);
  expect(controls({ ...data, asOf: now - 15001 }, 0).canStart).toBe(false);
  expect(controls({ ...data, phase: 'running' }, DAY)).toMatchObject({
    stale: true, deadline: true, canStop: true, closed: false, canStart: false });
  expect(controls({ ...data, phase: 'unconfirmed', asOf: null }, 0).canStop).toBe(true);
  expect(controls({ ...data, phase: 'stopping' }, 0).closed).toBe(false);
  expect(controls({ ...data, phase: 'halted' }, 0).canStop).toBe(false);
  expect(countdown(DAY)).toBe('24:00:00');
  expect(countdown(DAY - 120000)).toBe('23:58:00');
  expect(countdown(1)).toBe('00:00:01');
  expect(countdown(-1)).toBe('00:00:00');
});
