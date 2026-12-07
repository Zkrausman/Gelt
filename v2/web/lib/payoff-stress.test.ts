import { describe, expect, it } from 'vitest';
import { OfflineAnalyticsError } from './backtest-risk';
import { M23_STRESS_REPORT_MAX_BYTES, parseM22PayoffOutput, parseM23StressReport, type M23StressReport, type StressScenario, type StressValuation } from './payoff-stress';

const payoff = {
  MaxProfit: { Value: 250, Unbounded: false },
  MaxLoss: { Value: 0, Unbounded: true },
  BreakEvenRegions: [{ LowerSpot: 95, UpperSpot: 0, UpperUnbounded: true }],
};

const m23 = (): M23StressReport => {
  const coverage = { required_count: 2, available_count: 2, missing_position_ids: [] as string[] };
  const referenceValuation: StressValuation = {
    model_value_status: 'complete', net_model_value: 45.5,
    net_greeks: { delta: 0.6, gamma: -0.03, theta: -0.4, vega: 1.2, rho: 0.7 },
    value_coverage: coverage, greeks_coverage: coverage, issues: [],
  };
  const scenario: StressScenario = {
    spot_multiplier: 1, volatility_shift: 0, decay_days: 0, spot: 100, net_value_change: 0,
    ...referenceValuation,
  };
  const unavailable: StressScenario = {
    spot_multiplier: 1.1, volatility_shift: 0.1, decay_days: 30, spot: 100 * 1.1, net_value_change: null,
    model_value_status: 'unavailable', net_model_value: null, net_greeks: null,
    value_coverage: { required_count: 2, available_count: 1, missing_position_ids: ['position-b'] },
    greeks_coverage: { required_count: 2, available_count: 1, missing_position_ids: ['position-b'] },
    issues: [
      { position_id: 'position-b', metric: 'model_value', reason: 'volatility_outside_pricing_domain' },
      { position_id: 'position-b', metric: 'greeks', reason: 'volatility_outside_pricing_domain' },
    ],
  };
  return {
    data_basis: 'caller_supplied_unverified', underlying: 'FICT', as_of: '2026-12-07T15:00:00Z', reference_spot: 100, position_count: 2,
    iv_diagnostics: {
      skew: [{ expiration: '2027-03-07T15:00:00Z', option_type: 'call', distinct_strike_count: 1, minimum_iv: 0.2, median_iv: 0.2, maximum_iv: 0.2, slope_per_log_moneyness: null, status: 'insufficient_strikes' }],
      term_structure: { points: [{ expiration: '2027-03-07T15:00:00Z', days_to_expiration: 90, observation_count: 2, minimum_iv: 0.2, median_iv: 0.25, maximum_iv: 0.3 }], slope_per_year: null, status: 'insufficient_expirations' },
    },
    reference: { spot: 100, valuation: referenceValuation }, scenarios: [scenario, unavailable],
  };
};

describe('M22 payoff output parsing', () => {
  it('accepts a payoff profile and preserves unbounded loss and upper break-even interval', () => {
    expect(parseM22PayoffOutput(JSON.stringify(payoff))).toEqual({ kind: 'payoff', payoff });
  });

  it('accepts structure analysis and keeps expiration Greeks unavailable', () => {
    const analysis = { NetModelValue: -12.5, NetGreeks: null, Expiration: payoff };
    expect(parseM22PayoffOutput(JSON.stringify(analysis))).toEqual({ kind: 'analysis', analysis });
  });

  it('accepts complete Greeks but rejects unknown, duplicate, and malformed payoff fields', () => {
    const analysis = { NetModelValue: 1, NetGreeks: { Delta: 1, Gamma: 2, Vega: 3, Theta: 4, Rho: 5 }, Expiration: payoff };
    expect(parseM22PayoffOutput(JSON.stringify(analysis))).toMatchObject({ kind: 'analysis', analysis });
    expect(() => parseM22PayoffOutput(JSON.stringify({ ...payoff, Symbol: 'FICT' }))).toThrow(OfflineAnalyticsError);
    expect(() => parseM22PayoffOutput('{"MaxProfit":{"Value":1,"Value":1,"Unbounded":false},"MaxLoss":{"Value":0,"Unbounded":false},"BreakEvenRegions":[]}')).toThrow(/invalid_json/);
    expect(() => parseM22PayoffOutput(JSON.stringify({ ...payoff, BreakEvenRegions: [{ LowerSpot: 10, UpperSpot: 9, UpperUnbounded: false }] }))).toThrow(OfflineAnalyticsError);
    expect(() => parseM22PayoffOutput(JSON.stringify({ ...payoff, MaxProfit: { Value: 1e999, Unbounded: false } }))).toThrow(OfflineAnalyticsError);
    expect(() => parseM22PayoffOutput(' '.repeat((1 << 20) + 1))).toThrow(/too_large/);
  });
});

describe('M23 stress report parsing', () => {
  it('accepts caller-supplied report metadata, units data, diagnostics, and complete and missing scenario coverage', () => {
    const report = parseM23StressReport(JSON.stringify(m23()));
    expect(report.data_basis).toBe('caller_supplied_unverified');
    expect(report.reference.valuation.net_model_value).toBe(45.5);
    expect(report.scenarios[0].net_value_change).toBe(0);
    expect(report.scenarios[1].net_model_value).toBeNull();
    expect(report.scenarios[1].value_coverage.missing_position_ids).toEqual(['position-b']);
    expect(report.iv_diagnostics.skew[0].slope_per_log_moneyness).toBeNull();
    expect(report.iv_diagnostics.term_structure.slope_per_year).toBeNull();
  });

  it('keeps complete model value while Greeks alone are unavailable at expiration', () => {
    const report = m23();
    report.scenarios[0].net_greeks = null;
    report.scenarios[0].greeks_coverage = { required_count: 2, available_count: 1, missing_position_ids: ['position-b'] };
    report.scenarios[0].issues = [{ position_id: 'position-b', metric: 'greeks', reason: 'greeks_undefined_at_expiration' }];
    const parsed = parseM23StressReport(JSON.stringify(report));
    expect(parsed.scenarios[0].net_model_value).toBe(45.5);
    expect(parsed.scenarios[0].net_greeks).toBeNull();
    expect(parsed.scenarios[0].value_coverage.available_count).toBe(2);
    expect(parsed.scenarios[0].greeks_coverage.missing_position_ids).toEqual(['position-b']);
  });

  it('accepts Go-sorted Unicode position IDs and distinct nanosecond expirations', () => {
    const report = m23();
    const earlierCodePoint = '\uE000';
    const laterCodePoint = '\u{10000}';
    report.scenarios[1].value_coverage = { required_count: 2, available_count: 0, missing_position_ids: [earlierCodePoint, laterCodePoint] };
    report.scenarios[1].greeks_coverage = { required_count: 2, available_count: 0, missing_position_ids: [earlierCodePoint, laterCodePoint] };
    report.scenarios[1].issues = [
      { position_id: earlierCodePoint, metric: 'model_value', reason: 'volatility_outside_pricing_domain' },
      { position_id: laterCodePoint, metric: 'model_value', reason: 'volatility_outside_pricing_domain' },
      { position_id: earlierCodePoint, metric: 'greeks', reason: 'volatility_outside_pricing_domain' },
      { position_id: laterCodePoint, metric: 'greeks', reason: 'volatility_outside_pricing_domain' },
    ];
    report.iv_diagnostics.term_structure.points = [
      { expiration: '2027-03-07T15:00:00.000000001Z', days_to_expiration: 90, observation_count: 1, minimum_iv: 0.2, median_iv: 0.2, maximum_iv: 0.2 },
      { expiration: '2027-03-07T15:00:00.000000002Z', days_to_expiration: 90, observation_count: 1, minimum_iv: 0.3, median_iv: 0.3, maximum_iv: 0.3 },
    ];
    report.iv_diagnostics.term_structure.status = 'insufficient_time_resolution';
    expect(parseM23StressReport(JSON.stringify(report)).iv_diagnostics.term_structure.points).toHaveLength(2);
  });

  it('accepts M23 producer IV values through 500% and rejects values above that domain', () => {
    for (const volatility of [0.01, 1.5, 3, 5]) {
      const report = m23();
      report.iv_diagnostics.skew[0].minimum_iv = volatility;
      report.iv_diagnostics.skew[0].median_iv = volatility;
      report.iv_diagnostics.skew[0].maximum_iv = volatility;
      const point = report.iv_diagnostics.term_structure.points[0];
      point.minimum_iv = volatility;
      point.median_iv = volatility;
      point.maximum_iv = volatility;
      const parsed = parseM23StressReport(JSON.stringify(report));
      expect(parsed.iv_diagnostics.skew[0].maximum_iv).toBe(volatility);
      expect(parsed.iv_diagnostics.term_structure.points[0].maximum_iv).toBe(volatility);
    }
    const report = m23();
    report.iv_diagnostics.term_structure.points[0].maximum_iv = 5.01;
    expect(() => parseM23StressReport(JSON.stringify(report))).toThrow(OfflineAnalyticsError);
  });

  it.each([
    ['unknown root property', (report: ReturnType<typeof m23>) => { Object.assign(report, { Source: 'verified' }); }],
    ['incorrect caller data basis', (report: ReturnType<typeof m23>) => { report.data_basis = 'verified' as never; }],
    ['reference spot mismatch', (report: ReturnType<typeof m23>) => { report.reference.spot = 101; }],
    ['coverage and value mismatch', (report: ReturnType<typeof m23>) => { report.reference.valuation.value_coverage.available_count = 1; }],
    ['missing ID count mismatch', (report: ReturnType<typeof m23>) => { report.scenarios[1].value_coverage.missing_position_ids = []; }],
    ['non-finite aggregate', (report: ReturnType<typeof m23>) => { report.reference.valuation.net_greeks!.delta = Infinity; }],
    ['inconsistent net change', (report: ReturnType<typeof m23>) => { report.scenarios[0].net_value_change = 1; }],
    ['unknown unavailable reason', (report: ReturnType<typeof m23>) => { report.scenarios[1].issues[0].reason = 'estimated'; }],
    ['scenario spot mismatch', (report: ReturnType<typeof m23>) => { report.scenarios[1].spot = 111; }],
  ])('rejects %s', (_name, mutate) => {
    const report = m23();
    mutate(report);
    expect(() => parseM23StressReport(JSON.stringify(report))).toThrow(OfflineAnalyticsError);
  });

  it('rejects duplicate, trailing, oversized and noncanonical JSON', () => {
    expect(() => parseM23StressReport('{"data_basis":"caller_supplied_unverified","data_basis":"caller_supplied_unverified"}')).toThrow(/invalid_json/);
    expect(() => parseM23StressReport(`${JSON.stringify(m23())} {}`)).toThrow(/invalid_json/);
    expect(parseM23StressReport(`${JSON.stringify(m23())}${' '.repeat((1 << 20) + 1)}`).position_count).toBe(2);
    expect(() => parseM23StressReport(' '.repeat(M23_STRESS_REPORT_MAX_BYTES + 1))).toThrow(/too_large/);
    const aliased = m23() as unknown as Record<string, unknown>;
    aliased.DataBasis = 'caller_supplied_unverified';
    expect(() => parseM23StressReport(JSON.stringify(aliased))).toThrow(OfflineAnalyticsError);
  });

  it('rejects timestamps that JavaScript would otherwise normalize', () => {
    const report = m23();
    report.as_of = '2026-02-30T15:00:00Z';
    expect(() => parseM23StressReport(JSON.stringify(report))).toThrow(OfflineAnalyticsError);
    report.as_of = '2026-12-07T24:00:00Z';
    expect(() => parseM23StressReport(JSON.stringify(report))).toThrow(OfflineAnalyticsError);
  });
});
