import generatedFixture from './fictional-options.generated.json';

// This snapshot is produced offline by cmd/options-fixture-generator through
// pkg/pricing. No browser or server pricing calculation is performed.
export const fictionalModelSnapshot = generatedFixture;

export type FictionalOptionSide = 'call' | 'put';
export type FictionalOptionModel = {
  midpointPrice: number;
  impliedVolatility: number;
  delta: number;
  gamma: number;
  vega: number;
  theta: number;
  rho: number;
};
export type FictionalOptionRow = {
  id: string;
  side: FictionalOptionSide;
  strike: number;
  expiration: string;
  bid: number | null;
  ask: number | null;
  model: FictionalOptionModel | null;
};

export const fictionalFixtures = {
  populated: generatedFixture.rows,
  empty: [],
  malformed: [{ id: 'Invalid example', side: 'call', strike: 100, expiration: '2027-01-15', bid: 4, ask: 3, model: null }],
} as const;

export type FictionalFixtureState = { state: 'available'; rows: FictionalOptionRow[] } | { state: 'malformed' };
export type FictionalSortKey = 'expiration' | 'side' | 'strike' | 'impliedVolatility';
export type FictionalSortDirection = 'ascending' | 'descending';
export type FictionalFilters = { expiration: string; minimumStrike: string; maximumStrike: string };

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function isDateOnly(value: unknown): value is string {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00.000Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

function isModel(value: unknown): value is FictionalOptionModel | null {
  if (value === null) return true;
  if (!value || typeof value !== 'object') return false;
  const model = value as Record<string, unknown>;
  return isFiniteNumber(model.midpointPrice) && model.midpointPrice > 0 &&
    isFiniteNumber(model.impliedVolatility) && model.impliedVolatility >= 0.01 && model.impliedVolatility <= 1 &&
    isFiniteNumber(model.delta) && isFiniteNumber(model.gamma) &&
    isFiniteNumber(model.vega) && isFiniteNumber(model.theta) && isFiniteNumber(model.rho);
}

export function inspectFictionalRows(value: unknown): FictionalFixtureState {
  if (!Array.isArray(value) || value.length > 16) return { state: 'malformed' };
  const rows: FictionalOptionRow[] = [], seen = new Set<string>();
  for (const row of value) {
    if (!row || typeof row !== 'object') return { state: 'malformed' };
    const { id, side, strike, expiration, bid, ask, model } = row as Record<string, unknown>;
    const quotePairValid = (bid === null && ask === null) ||
      (isFiniteNumber(bid) && bid >= 0 && bid <= 1000 && isFiniteNumber(ask) && ask >= bid && ask <= 1000);
    if (typeof id !== 'string' || !/^Fiction [A-Z]$/.test(id) || seen.has(id) ||
      (side !== 'call' && side !== 'put') || !isFiniteNumber(strike) || strike <= 0 || strike > 1000 ||
      !isDateOnly(expiration) || !quotePairValid || !isModel(model)) return { state: 'malformed' };
    if (model !== null && (bid === null || ask === null || Math.abs(model.midpointPrice - (bid + ask) / 2) > 1e-10)) {
      return { state: 'malformed' };
    }
    seen.add(id);
    rows.push({ id, side, strike, expiration, bid, ask, model });
  }
  return { state: 'available', rows };
}

function parseOptionalStrike(value: string): number | null | 'invalid' {
  if (value.trim() === '') return null;
  const number = Number(value);
  return Number.isFinite(number) && number >= 0 && number <= 1000 ? number : 'invalid';
}

function sortValue(row: FictionalOptionRow, key: FictionalSortKey): string | number | null {
  if (key === 'impliedVolatility') return row.model?.impliedVolatility ?? null;
  return row[key];
}

export function filterAndSortFictionalRows(
  rows: FictionalOptionRow[],
  filters: FictionalFilters,
  sortKey: FictionalSortKey,
  direction: FictionalSortDirection,
): FictionalOptionRow[] {
  const minimum = parseOptionalStrike(filters.minimumStrike);
  const maximum = parseOptionalStrike(filters.maximumStrike);
  if (minimum === 'invalid' || maximum === 'invalid' ||
    (minimum !== null && maximum !== null && minimum > maximum)) return [];

  return rows.filter(row =>
    (filters.expiration === 'all' || row.expiration === filters.expiration) &&
    (minimum === null || row.strike >= minimum) &&
    (maximum === null || row.strike <= maximum))
    .sort((left, right) => {
      const a = sortValue(left, sortKey), b = sortValue(right, sortKey);
      if (a === null || b === null) {
        if (a === null && b === null) return left.id.localeCompare(right.id);
        return a === null ? 1 : -1; // unavailable model values stay last in either direction.
      }
      const comparison = typeof a === 'number' && typeof b === 'number' ? a - b : String(a).localeCompare(String(b));
      return (direction === 'ascending' ? comparison : -comparison) || left.id.localeCompare(right.id);
    });
}
