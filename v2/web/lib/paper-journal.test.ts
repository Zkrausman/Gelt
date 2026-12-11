import { describe, expect, it } from 'vitest';
import { M18_CONTROL_MAX_BYTES, OptionsDeskError, parseM18PaperControl } from './options-desk';

const validControl = () => ({
  schema_version: 1,
  initialized: true,
  account_id: 'f4a5c3d2-1b0e-4a79-8c61-2de30f7a914b',
  updated_at: '2026-12-10T14:22:31.123456789Z',
  session_date: '2026-12-10',
  day_start_equity_usd: 12345.67,
  high_water_equity_usd: 12789.01,
  breaker_tripped: true,
  lockout_latched: true,
  lockout_reason: 'breaker_tripped',
  reconciliation_pending: true,
  pending_client_order_id: 'PRIVATE_PENDING_SENTINEL_123',
});

describe('M18 paper-runner control snapshot view', () => {
  it('validates the durable schema and returns only the safe read-only view', () => {
    const view = parseM18PaperControl(JSON.stringify(validControl()));
    expect(view).toEqual({
      data_basis: 'caller_supplied_unverified', initialized: true,
      updated_at: '2026-12-10T14:22:31.123456789Z', session_date: '2026-12-10',
      breaker_tripped: true, lockout_latched: true, lockout_reason: 'breaker_tripped', reconciliation_pending: true,
    });
    expect(JSON.stringify(view)).not.toMatch(/f4a5c3d2|12345\.67|12789\.01|PRIVATE_PENDING_SENTINEL/);
  });

  it('accepts an uninitialized state with omitted zero values', () => {
    expect(parseM18PaperControl(JSON.stringify({
      schema_version: 1, initialized: false, updated_at: '2026-12-10T14:22:31Z',
      breaker_tripped: false, lockout_latched: false, reconciliation_pending: false,
    }))).toMatchObject({
      initialized: false, session_date: null, breaker_tripped: null,
      lockout_latched: null, lockout_reason: null, reconciliation_pending: null,
    });
  });

  it('preserves a recorded operator lockout before account initialization', () => {
    expect(parseM18PaperControl(JSON.stringify({
      schema_version: 1, initialized: false, updated_at: '2026-12-10T14:22:31Z',
      breaker_tripped: false, lockout_latched: true, lockout_reason: 'operator_kill_switch',
      reconciliation_pending: false,
    }))).toMatchObject({
      initialized: false, breaker_tripped: null, lockout_latched: true,
      lockout_reason: 'operator_kill_switch', reconciliation_pending: null,
    });
  });

  it('preserves a recorded breaker trip before account initialization', () => {
    expect(parseM18PaperControl(JSON.stringify({
      schema_version: 1, initialized: false, updated_at: '2026-12-10T14:22:31Z',
      breaker_tripped: true, lockout_latched: true, lockout_reason: 'breaker_tripped',
      reconciliation_pending: false,
    }))).toMatchObject({
      initialized: false, breaker_tripped: true, lockout_latched: true,
      lockout_reason: 'breaker_tripped', reconciliation_pending: null,
    });
  });

  it.each([
    ['unknown fields', { ...validControl(), secret: true }],
    ['non-UTC time', { ...validControl(), updated_at: '2026-12-10T14:22:31+00:00' }],
    ['invalid calendar date', { ...validControl(), session_date: '2026-02-30' }],
    ['high water below day start', { ...validControl(), high_water_equity_usd: 1 }],
    ['breaker without breaker lockout', { ...validControl(), lockout_latched: false, lockout_reason: '' }],
    ['breaker lockout reason without tripped breaker', { ...validControl(), breaker_tripped: false }],
    ['pending state without an ID', { ...validControl(), pending_client_order_id: '' }],
    ['uninitialized state with account identity', { ...validControl(), initialized: false }],
    ['pending reconciliation before initialization', {
      ...validControl(), initialized: false, account_id: '', session_date: '',
      day_start_equity_usd: 0, high_water_equity_usd: 0,
      breaker_tripped: false, lockout_latched: false, lockout_reason: '',
      reconciliation_pending: true, pending_client_order_id: 'PENDING-123',
    }],
  ])('rejects %s', (_label, invalid) => {
    expect(() => parseM18PaperControl(JSON.stringify(invalid))).toThrow(OptionsDeskError);
  });

  it('rejects duplicate JSON keys and documents beyond the Go control-file limit', () => {
    expect(() => parseM18PaperControl('{"schema_version":1,"schema_version":1}')).toThrow(OptionsDeskError);
    expect(() => parseM18PaperControl(' '.repeat(M18_CONTROL_MAX_BYTES + 1))).toThrowError('too_large');
  });

  it('rejects non-integer schema-version tokens that JSON.parse would normalize', () => {
    const source = JSON.stringify(validControl()).replace('"schema_version":1,', '"schema_version":1.0,');
    expect(() => parseM18PaperControl(source)).toThrow(OptionsDeskError);
  });
});
