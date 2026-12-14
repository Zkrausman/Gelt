// Provisional synthetic snapshots only. No daemon, account or log input.
const source = 'provisional-synthetic-daemon-v0';
const fields = ['source', 'observed_at', 'health', 'covered', 'expected', 'spent_usd', 'budget_usd', 'lockout'];
const fixtureLifetimeMs = 60_000;

export type DaemonEvidence =
  | { source: typeof source; state: 'unavailable' | 'unknown' | 'stale' }
  | {
      source: typeof source;
      state: 'fresh';
      observedAt: string;
      health: 'healthy' | 'degraded' | 'stopped';
      coverage: { covered: number; expected: number };
      spentUsd: string;
      budgetUsd: string;
      lockout: 'clear' | 'halted';
    };

function usd(value: unknown): value is string {
  return typeof value === 'string' && /^(0|[1-9]\d{0,11})\.\d{2}$/.test(value);
}

export function parseDaemonFixture(text: string, asOfMs: number): DaemonEvidence {
  const unavailable = { source, state: 'unavailable' } as const;
  if (typeof text !== 'string' || text.length > 1024 || !Number.isSafeInteger(asOfMs)) return unavailable;
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return unavailable;
  }
  if (!value || typeof value !== 'object' || Array.isArray(value)) return unavailable;
  const row = value as Record<string, unknown>;
  if (Object.keys(row).length !== fields.length || !fields.every(key => Object.hasOwn(row, key)) ||
      row.source !== source) return unavailable;
  // Match the fixture serializer to reject duplicate keys and lossy numeric coercion.
  const json = text.trim();
  if (json !== JSON.stringify(row) && json !== JSON.stringify(row, null, 2)) return unavailable;

  const { observed_at, health, covered, expected, spent_usd, budget_usd, lockout } = row;
  if (Object.values(row).includes('unavailable')) return unavailable;
  if (Object.values(row).includes('unknown')) return { source, state: 'unknown' };
  if (typeof observed_at !== 'string' || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/.test(observed_at)) return unavailable;
  const observedMs = Date.parse(observed_at);
  if (!Number.isFinite(observedMs) || new Date(observedMs).toISOString() !== observed_at || observedMs > asOfMs) return unavailable;
  if (asOfMs - observedMs >= fixtureLifetimeMs) return { source, state: 'stale' };

  if ((health !== 'healthy' && health !== 'degraded' && health !== 'stopped') ||
      typeof covered !== 'number' || !Number.isSafeInteger(covered) || covered < 0 ||
      typeof expected !== 'number' || !Number.isSafeInteger(expected) || expected < 1 || covered > expected ||
      !usd(spent_usd) || !usd(budget_usd) || (lockout !== 'clear' && lockout !== 'halted')) return unavailable;

  return {
    source, state: 'fresh', observedAt: observed_at, health,
    coverage: { covered, expected }, spentUsd: spent_usd, budgetUsd: budget_usd, lockout,
  };
}
