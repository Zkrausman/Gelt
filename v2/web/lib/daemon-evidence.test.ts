import { describe, expect, it } from 'vitest';
import { parseDaemonFixture } from './daemon-evidence';

const source = 'provisional-synthetic-daemon-v0';
const fixture = {
  source, observed_at: '2026-12-01T12:00:00.000Z', health: 'degraded',
  covered: 3, expected: 5, spent_usd: '10.01', budget_usd: '10.00', lockout: 'halted',
};
const at = Date.parse(fixture.observed_at);
const parse = (changes: Record<string, unknown>, now = at) =>
  parseDaemonFixture(JSON.stringify({ ...fixture, ...changes }), now);
const unavailable = { source, state: 'unavailable' };

describe('provisional synthetic daemon evidence', () => {
  it('preserves partial coverage, exact overspend and a halt without inferring policy', () => {
    expect(parseDaemonFixture(JSON.stringify(fixture, null, 2), at + 59_999)).toStrictEqual({
      source, state: 'fresh', observedAt: fixture.observed_at, health: 'degraded',
      coverage: { covered: 3, expected: 5 }, spentUsd: '10.01', budgetUsd: '10.00', lockout: 'halted',
    });
  });

  it('requires explicit fresh evidence for zero spend, healthy and clear', () => {
    const good = { health: 'healthy', covered: 5, spent_usd: '0.00', lockout: 'clear' };
    expect(parse(good)).toMatchObject({ state: 'fresh', health: 'healthy', spentUsd: '0.00', lockout: 'clear' });
    expect(parse(good, at + 60_000)).toStrictEqual({ source, state: 'stale' });
    expect(parse({ ...good, health: 'unknown', lockout: 'unavailable' })).toStrictEqual(unavailable);
    for (const key of Object.keys(fixture).filter(key => key !== 'source')) {
      expect(parse({ ...good, [key]: 'unknown' })).toStrictEqual({ source, state: 'unknown' });
      expect(parse({ ...good, [key]: 'unavailable' })).toStrictEqual(unavailable);
      expect(parse({ ...good, [key]: undefined })).toStrictEqual(unavailable);
      expect(parse({ ...good, [key]: null })).toStrictEqual(unavailable);
    }
  });

  it('rejects invalid clocks, future observations and normalized dates', () => {
    for (const now of [NaN, Infinity, at - 1, at + 0.5]) expect(parse({}, now)).toStrictEqual(unavailable);
    for (const observed_at of ['2026-02-30T12:00:00.000Z', '2026-12-01T12:00:00', 'invalid']) {
      expect(parse({ observed_at })).toStrictEqual(unavailable);
    }
  });

  it('rejects malformed values and extra fields without reflecting any input', () => {
    for (const change of [
      { source: 'daemon' }, { health: 'private-canary' }, { lockout: false },
      { covered: -1 }, { covered: 6 }, { covered: 0.5 }, { expected: '5' },
      { expected: 0, covered: 0 }, { expected: Number.MAX_SAFE_INTEGER + 1 },
      { spent_usd: 0 }, { spent_usd: '-1.00' }, { spent_usd: '01.00' },
      { budget_usd: '1e3' }, { budget_usd: '1.111' }, { budget_usd: '1000000000000.00' },
      ...['host', 'pid', 'account', 'logs', 'secret'].map(key => ({ [key]: 'private-canary' })),
    ]) expect(parse(change)).toStrictEqual(unavailable);

    const json = JSON.stringify(fixture);
    for (const text of ['', 'null', '[]', '{', json + ' '.repeat(1024),
      json.replace('"halted"', '"halted","lockout":"clear"'), json.replace('"covered":3', '"covered":1e-400')]) {
      expect(parseDaemonFixture(text, at)).toStrictEqual(unavailable);
    }
  });
});
