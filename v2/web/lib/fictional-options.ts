// Fixed fictional teaching rows; no provider schema, symbols, or market values.
export type FictionalOptionRow = { id: string; side: 'Call' | 'Put'; strike: number; bid: number | null; ask: number | null };

export const fictionalFixtures = {
  populated: [
    { id: 'Fiction A', side: 'Call', strike: 90, bid: 4.1, ask: 4.4 },
    { id: 'Fiction B', side: 'Put', strike: 90, bid: 0, ask: 0.3 },
    { id: 'Fiction C', side: 'Call', strike: 100, bid: 2.2, ask: 2.5 },
    { id: 'Fiction D', side: 'Put', strike: 100, bid: null, ask: null },
  ],
  empty: [],
  malformed: [{ id: 'Invalid example', side: 'Call', strike: 100, bid: 4, ask: 3 }],
} as const;

export type FictionalFixtureState = { state: 'available'; rows: FictionalOptionRow[] } | { state: 'malformed' };

export function inspectFictionalRows(value: unknown): FictionalFixtureState {
  if (!Array.isArray(value) || value.length > 16) return { state: 'malformed' };
  const rows: FictionalOptionRow[] = [], seen = new Set<string>();
  for (const row of value) {
    if (!row || typeof row !== 'object') return { state: 'malformed' };
    const { id, side, strike, bid, ask } = row as Record<string, unknown>;
    const number = (n: unknown): n is number => typeof n === 'number' && Number.isFinite(n) && n >= 0 && n <= 1000;
    if (typeof id !== 'string' || !/^Fiction [A-Z]$/.test(id) || seen.has(id) ||
      (side !== 'Call' && side !== 'Put') || !number(strike) || strike === 0 ||
      !((bid === null && ask === null) || (number(bid) && number(ask) && bid <= ask))) return { state: 'malformed' };
    seen.add(id);
    rows.push({ id, side, strike, bid: bid as number | null, ask: ask as number | null });
  }
  return { state: 'available', rows };
}
