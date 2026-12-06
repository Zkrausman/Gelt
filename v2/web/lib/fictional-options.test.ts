import { describe, expect, it } from 'vitest';
import { fictionalFixtures, inspectFictionalRows } from './fictional-options';

describe('fixed fictional option-chain examples', () => {
  it('preserves zeros and missing values without inference', () => {
    const result = inspectFictionalRows(fictionalFixtures.populated);
    expect(result).toEqual({ state: 'available', rows: fictionalFixtures.populated });
    if (result.state !== 'available') throw Error('unexpected state');
    expect(result.rows[1].bid).toBe(0);
    expect(result.rows[3].bid).toBeNull();
  });
  it('distinguishes valid empty and malformed fixtures', () => {
    expect(inspectFictionalRows([])).toEqual({ state: 'available', rows: [] });
    expect(inspectFictionalRows(fictionalFixtures.malformed)).toEqual({ state: 'malformed' });
    const row = fictionalFixtures.populated[0];
    for (const input of [null, {}, [row, row], [{ ...row, bid: null }], [{ ...row, ask: Number.NaN }], [{ ...row, strike: -1 }], [{ ...row, side: 'unknown' }]]) {
      expect(inspectFictionalRows(input)).toEqual({ state: 'malformed' });
    }
  });
});
