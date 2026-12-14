import { parseDaemonFixture } from './daemon-evidence';

// No default screen or runtime clock. Only a demo caller supplies the fixture and time.
export function daemonFixtureView(mode: 'off' | 'synthetic-demo', text: string, asOfMs: number) {
  if (mode !== 'synthetic-demo') return null;

  const evidence = parseDaemonFixture(text, asOfMs);
  const fresh = evidence.state === 'fresh' ? evidence : null;
  return {
    heading: 'Synthetic daemon demo · Provisional',
    notice: 'Fixture time only. No live status or permission to run.',
    freshness: evidence.state,
    observedAt: fresh?.observedAt ?? 'Unavailable',
    reportedHealth: fresh?.health ?? 'Unavailable',
    inputCoverage: fresh ? `${fresh.coverage.covered} of ${fresh.coverage.expected}` : 'Unavailable',
    fixtureSpend: fresh ? `USD ${fresh.spentUsd}` : 'Unavailable',
    fixtureBudget: fresh ? `USD ${fresh.budgetUsd}` : 'Unavailable',
    // The fixture contains no proof of an external spending limit.
    providerCapEvidence: 'Unavailable',
    reportedLockout: fresh?.lockout ?? 'Unavailable',
  };
}
