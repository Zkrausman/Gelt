import { describe, expect, it } from 'vitest';
import { daemonFixtureView } from './daemon-fixture-view';

const fixture = {
  source: 'provisional-synthetic-daemon-v0', observed_at: '2026-12-01T12:00:00.000Z',
  health: 'healthy', covered: 0, expected: 4, spent_usd: '0.00', budget_usd: '0.00', lockout: 'halted',
};
const at = Date.parse(fixture.observed_at);
const demo = (changes: Record<string, unknown>, age = 0) =>
  daemonFixtureView('synthetic-demo', JSON.stringify({ ...fixture, ...changes }), at + age);

describe('provisional synthetic daemon presentation', () => {
  it('requires an explicit demo selection', () => {
    expect(daemonFixtureView('off', JSON.stringify(fixture), at)).toBeNull();
  });

  it('separates fixture zeros from missing provider proof, health from coverage and lockout', () => {
    expect(demo({}, 59_999)).toStrictEqual({
      heading: 'Synthetic daemon demo · Provisional',
      notice: 'Fixture time only. No live status or permission to run.',
      freshness: 'fresh', observedAt: fixture.observed_at, reportedHealth: 'healthy',
      inputCoverage: '0 of 4', fixtureSpend: 'USD 0.00', fixtureBudget: 'USD 0.00',
      providerCapEvidence: 'Unavailable', reportedLockout: 'halted',
    });
  });

  it('preserves exact spend and the reported lockout without inferring either from freshness', () => {
    expect(demo({ health: 'stopped', covered: 4, spent_usd: '17.30', budget_usd: '10.00', lockout: 'clear' }))
      .toMatchObject({ freshness: 'fresh', reportedHealth: 'stopped', inputCoverage: '4 of 4',
        fixtureSpend: 'USD 17.30', fixtureBudget: 'USD 10.00', reportedLockout: 'clear',
        providerCapEvidence: 'Unavailable' });
  });

  it('withholds every reading on expiry, uncertainty or rejected input', () => {
    for (const [view, freshness] of [
      [demo({ lockout: 'clear' }, 60_000), 'stale'],
      [demo({ budget_usd: 'unknown' }), 'unknown'],
      [demo({ budget_usd: 'unavailable' }), 'unavailable'],
      [demo({ host: 'private-canary' }), 'unavailable'],
      [demo({ source: 'runtime' }), 'unavailable'],
    ] as const) {
      expect(view).toStrictEqual({
        heading: 'Synthetic daemon demo · Provisional',
        notice: 'Fixture time only. No live status or permission to run.',
        freshness, observedAt: 'Unavailable', reportedHealth: 'Unavailable',
        inputCoverage: 'Unavailable', fixtureSpend: 'Unavailable', fixtureBudget: 'Unavailable',
        providerCapEvidence: 'Unavailable', reportedLockout: 'Unavailable',
      });
    }
  });
});
