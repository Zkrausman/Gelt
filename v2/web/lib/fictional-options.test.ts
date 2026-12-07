import { describe, expect, it } from 'vitest';
import {
  fictionalFixtures,
  fictionalModelSnapshot,
  filterAndSortFictionalRows,
  inspectFictionalRows,
} from './fictional-options';

describe('fixed fictional option-chain examples', () => {
  it('preserves zero and missing quotes while exposing only generated model outputs', () => {
    const result = inspectFictionalRows(fictionalFixtures.populated);
    expect(result).toEqual({ state: 'available', rows: fictionalFixtures.populated });
    if (result.state !== 'available') throw Error('unexpected state');
    expect(fictionalModelSnapshot.asOf).toBe('2026-12-07');
    expect(result.rows[1].bid).toBe(0);
    expect(result.rows[0].model?.midpointPrice).toBe(4.25);
    expect(result.rows[0].model?.impliedVolatility).toBeCloseTo(0.35444958, 7);
    expect(result.rows[0].model?.delta).toBeCloseTo(0.53043969, 7);
    expect(result.rows[3].bid).toBeNull();
    expect(result.rows[3].model).toBeNull();
  });

  it('filters by exact expiration and inclusive strike range', () => {
    const inspected = inspectFictionalRows(fictionalFixtures.populated);
    if (inspected.state !== 'available') throw Error('unexpected state');
    const january = filterAndSortFictionalRows(inspected.rows, {
      expiration: '2027-01-15', minimumStrike: '', maximumStrike: '',
    }, 'strike', 'ascending');
    expect(january.map(row => row.id)).toEqual(['Fiction A', 'Fiction C']);
    const atLeast95 = filterAndSortFictionalRows(inspected.rows, {
      expiration: 'all', minimumStrike: '95', maximumStrike: '',
    }, 'strike', 'ascending');
    expect(atLeast95.map(row => row.id)).toEqual(['Fiction C', 'Fiction D']);
    expect(filterAndSortFictionalRows(inspected.rows, {
      expiration: 'all', minimumStrike: '101', maximumStrike: '99',
    }, 'strike', 'ascending')).toEqual([]);
  });

  it('sorts generated IV numerically and keeps unavailable values last in either direction', () => {
    const inspected = inspectFictionalRows(fictionalFixtures.populated);
    if (inspected.state !== 'available') throw Error('unexpected state');
    const ascending = filterAndSortFictionalRows(inspected.rows, {
      expiration: 'all', minimumStrike: '', maximumStrike: '',
    }, 'impliedVolatility', 'ascending');
    expect(ascending.map(row => row.id)).toEqual(['Fiction B', 'Fiction A', 'Fiction C', 'Fiction D']);
    const descending = filterAndSortFictionalRows(inspected.rows, {
      expiration: 'all', minimumStrike: '', maximumStrike: '',
    }, 'impliedVolatility', 'descending');
    expect(descending.map(row => row.id)).toEqual(['Fiction C', 'Fiction A', 'Fiction B', 'Fiction D']);
  });

  it('sorts expiration and option type deterministically', () => {
    const inspected = inspectFictionalRows(fictionalFixtures.populated);
    if (inspected.state !== 'available') throw Error('unexpected state');
    const base = { expiration: 'all', minimumStrike: '', maximumStrike: '' };
    expect(filterAndSortFictionalRows(inspected.rows, base, 'expiration', 'descending').map(row => row.id))
      .toEqual(['Fiction B', 'Fiction D', 'Fiction A', 'Fiction C']);
    expect(filterAndSortFictionalRows(inspected.rows, base, 'side', 'ascending').map(row => row.id))
      .toEqual(['Fiction A', 'Fiction C', 'Fiction B', 'Fiction D']);
  });

  it('fails closed to no matching rows for invalid strike bounds', () => {
    const inspected = inspectFictionalRows(fictionalFixtures.populated);
    if (inspected.state !== 'available') throw Error('unexpected state');
    for (const filters of [
      { expiration: 'all', minimumStrike: '-1', maximumStrike: '' },
      { expiration: 'all', minimumStrike: 'Infinity', maximumStrike: '' },
      { expiration: 'all', minimumStrike: '', maximumStrike: '1001' },
      { expiration: 'all', minimumStrike: '101', maximumStrike: '99' },
      { expiration: 'not-a-fixture-expiry', minimumStrike: '', maximumStrike: '' },
    ]) {
      expect(filterAndSortFictionalRows(inspected.rows, filters, 'strike', 'ascending')).toEqual([]);
    }
  });

  it('distinguishes valid empty and malformed fixtures', () => {
    expect(inspectFictionalRows([])).toEqual({ state: 'available', rows: [] });
    expect(inspectFictionalRows(fictionalFixtures.malformed)).toEqual({ state: 'malformed' });
    const row = fictionalFixtures.populated[0];
    for (const input of [
      null,
      {},
      [row, row],
      [{ ...row, bid: null }],
      [{ ...row, ask: Number.NaN }],
      [{ ...row, strike: -1 }],
      [{ ...row, side: 'unknown' }],
      [{ ...row, expiration: '2027-02-30' }],
      [{ ...row, model: { ...row.model!, impliedVolatility: 1.01 } }],
      [{ ...row, model: { ...row.model!, delta: Number.NaN } }],
      [{ ...row, model: { ...row.model!, midpointPrice: 9 } }],
      Array.from({ length: 17 }, (_, index) => ({ ...row, id: `Fiction ${String.fromCharCode(65 + index)}` })),
    ]) {
      expect(inspectFictionalRows(input)).toEqual({ state: 'malformed' });
    }
  });
});
