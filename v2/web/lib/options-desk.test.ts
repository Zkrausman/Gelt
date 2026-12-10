import { describe, expect, it } from 'vitest';
import { OptionsDeskError, buildChainMetricPoints, buildExpirationCurve, parseM29OptionsReport, parseM30SpreadReport, parseM31ObservationJournal } from './options-desk';

const chain = {
  analysis: { data_basis: 'caller_supplied_unverified', model: 'European Black-Scholes; descriptive only', as_of: '2026-12-07T15:00:00Z', spot: 100, risk_free_rate: .03, dividend_yield: 0, max_quote_age: '5m0s', expiration_time_convention: '16:00 America/New_York on OCC expiration date', options: [
    { symbol: 'MOCK270115C00100000', expiration: '2027-01-15', type: 'call', strike: 100, bid: 4, ask: 4.2, midpoint: 4.1, quote_at: '2026-12-07T14:59:00Z', flags: [], implied_volatility: .25, delta: .5, gamma: .03, vega: .2, theta: -.04, rho: .1 },
    { symbol: 'MOCK270115C00105000', expiration: '2027-01-15', type: 'call', strike: 105, bid: null, ask: null, midpoint: null, quote_at: null, flags: ['missing_quote'], implied_volatility: null, delta: null, gamma: null, vega: null, theta: null, rho: null },
  ] }, input: { source: 'synthetic fixture', snapshots: {
    MOCK270115C00100000: { latestQuote: { bp: 4, ap: 4.2, bs: 5, as: 5, t: '2026-12-07T14:59:00Z' } },
    MOCK270115C00105000: { latestQuote: null },
  } },
};

function tightIronCondor() {
  const asOf = '2026-12-07T15:00:00Z';
  const quoteAt = '2026-12-07T14:59:00Z';
  const options = [
    { symbol: 'MOCK270115P00100500', expiration: '2027-01-15', type: 'put', strike: 100.5, bid: 0.5, ask: 0.7, midpoint: 0.6, quote_at: quoteAt, flags: [], implied_volatility: .25, delta: -.4, gamma: .03, vega: .2, theta: -.04, rho: .1 },
    { symbol: 'MOCK270115P00101000', expiration: '2027-01-15', type: 'put', strike: 101, bid: 0.9, ask: 1.1, midpoint: 1, quote_at: quoteAt, flags: [], implied_volatility: .25, delta: -.45, gamma: .03, vega: .2, theta: -.04, rho: .1 },
    { symbol: 'MOCK270115C00101500', expiration: '2027-01-15', type: 'call', strike: 101.5, bid: 0.9, ask: 1.1, midpoint: 1, quote_at: quoteAt, flags: [], implied_volatility: .25, delta: .55, gamma: .03, vega: .2, theta: -.04, rho: .1 },
    { symbol: 'MOCK270115C00102000', expiration: '2027-01-15', type: 'call', strike: 102, bid: 0.9, ask: 1.1, midpoint: 1, quote_at: quoteAt, flags: [], implied_volatility: .25, delta: .6, gamma: .03, vega: .2, theta: -.04, rho: .1 },
  ];
  const definitions = [{ id: 'tight-condor', kind: 'iron_condor', legs: [
    { symbol: options[0].symbol, quantity: 1, multiplier: 100 },
    { symbol: options[1].symbol, quantity: -1, multiplier: 100 },
    { symbol: options[2].symbol, quantity: -1, multiplier: 100 },
    { symbol: options[3].symbol, quantity: 1, multiplier: 100 },
  ] }];
  const sourceChain = {
    analysis: { data_basis: 'caller_supplied_unverified', model: 'European Black-Scholes; descriptive only', as_of: asOf, spot: 100, risk_free_rate: .03, dividend_yield: 0, max_quote_age: '5m0s', expiration_time_convention: '16:00 America/New_York on OCC expiration date', options },
    input: { source: 'synthetic fixture', snapshots: Object.fromEntries(options.map(option => [option.symbol, { latestQuote: { bp: option.bid, ap: option.ask, bs: 5, as: 5, t: quoteAt } }])) },
  };
  const m30 = {
    data_basis: 'caller_supplied_unverified', interpretation: 'explicit_hypothetical_structure_analysis; no candidate ranking or recommendation',
    chain: { data_basis: 'caller_supplied_unverified', as_of: asOf, spot: 100, risk_free_rate: .03, dividend_yield: 0, premium_basis: 'fresh_quote_quality_pass_midpoint' },
    chain_report: sourceChain, input: { structures: definitions },
    structures: [{ id: 'tight-condor', kind: 'iron_condor', status: 'analyzed', reasons: [], quote_coverage: { required: 4, available: 4 }, model_coverage: { required: 4, available: 4 }, legs: definitions[0].legs.map((leg, index) => ({ ...leg, bid: options[index].bid, ask: options[index].ask, midpoint: options[index].midpoint, quote_at: quoteAt, liquidity_status: 'fresh_quote_quality_pass', model_status: 'available', flags: [], reasons: [] })), expiration_payoff: { premium_basis: 'fresh_quote_quality_pass_midpoint', max_profit_pnl: { value: 40, unbounded: false }, max_loss_pnl: { value: -10, unbounded: false }, break_even_regions: [] }, net_model_value: .4, net_greeks: null, risk_check: null }],
  };
  return { sourceChain, m30 };
}

describe('offline options desk report parsing and chart data', () => {
  it('samples every supplied iron-condor strike so narrow payoff regions remain visible', () => {
    const { m30 } = tightIronCondor();
    const report = parseM30SpreadReport(JSON.stringify(m30));
    const curve = buildExpirationCurve(report, 0);
    const sampledSpots = curve?.map(point => point.spot) ?? [];
    expect(sampledSpots).toEqual([...sampledSpots].sort((left, right) => left - right));
    for (const strike of [100.5, 101, 101.5, 102]) expect(sampledSpots).toContain(strike);
    expect(curve?.find(point => point.spot === 101)?.pnl).toBeCloseTo(40);
    expect(curve?.find(point => point.spot === 101.5)?.pnl).toBeCloseTo(40);
  });

  it('rejects nanosecond-mismatched source quote timestamps for payoff', () => {
    const { sourceChain, m30 } = tightIronCondor();
    const report = parseM30SpreadReport(JSON.stringify(m30));
    const changedSource = structuredClone(sourceChain);
    changedSource.input.snapshots.MOCK270115P00100500.latestQuote.t = '2026-12-07T14:59:00.000000001Z';
    const withNanosecondMismatch = { ...m30, chain_report: changedSource };
    expect(buildExpirationCurve(parseM30SpreadReport(JSON.stringify(withNanosecondMismatch)), 0)).toBeNull();

    expect(buildExpirationCurve(report, 0)).not.toBeNull();
  });

  it('rejects nonempty M30 leg flags for payoff even when the chain copy is unflagged', () => {
    const { m30 } = tightIronCondor();
    const report = parseM30SpreadReport(JSON.stringify(m30));
    report.structures[0].legs[0].flags = ['quote_flagged'];
    expect(buildExpirationCurve(report, 0)).toBeNull();
  });

  it('keeps unavailable chain marks and uses only complete fresh quote quality legs for payoff', () => {
    const report = parseM29OptionsReport(JSON.stringify(chain));
    expect(report.options[1].midpoint).toBeNull();
    expect(report.source_quotes['MOCK270115C00100000']?.bid_size).toBe(5);
    expect(buildChainMetricPoints(report.options, 'delta', 'all', 'all').map(point => point.y)).toEqual([.5, null]);
    const m30 = {
      data_basis: 'caller_supplied_unverified', interpretation: 'explicit_hypothetical_structure_analysis; no candidate ranking or recommendation',
      chain: { data_basis: 'caller_supplied_unverified', as_of: report.as_of, spot: report.spot, risk_free_rate: report.risk_free_rate, dividend_yield: 0, premium_basis: 'fresh_quote_quality_pass_midpoint' },
      chain_report: chain, input: { structures: [{ id: 'vertical', kind: 'vertical_spread', legs: [{ symbol: 'MOCK270115C00100000', quantity: 1, multiplier: 100 }, { symbol: 'MOCK270115C00105000', quantity: -1, multiplier: 100 }] }] },
      structures: [{ id: 'vertical', kind: 'vertical_spread', status: 'partial', reasons: ['missing_quote'], quote_coverage: { required: 2, available: 1 }, model_coverage: { required: 2, available: 1 }, legs: [
        { symbol: 'MOCK270115C00100000', quantity: 1, multiplier: 100, bid: 4, ask: 4.2, midpoint: 4.1, quote_at: '2026-12-07T14:59:00Z', liquidity_status: 'fresh_quote_quality_pass', model_status: 'available', flags: [], reasons: [] },
        { symbol: 'MOCK270115C00105000', quantity: -1, multiplier: 100, bid: null, ask: null, midpoint: null, quote_at: null, liquidity_status: 'missing_quote', model_status: 'unavailable', flags: ['missing_quote'], reasons: ['missing_quote'] },
      ], expiration_payoff: { premium_basis: 'fresh_quote_quality_pass_midpoint', max_profit_pnl: { value: 1, unbounded: false }, max_loss_pnl: { value: -2, unbounded: false }, break_even_regions: [] }, net_model_value: null, net_greeks: null, risk_check: null }],
    };
    const parsed = parseM30SpreadReport(JSON.stringify(m30));
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.structures[0].quote_coverage.available = 2;
    parsed.structures[0].model_coverage.available = 2;
    parsed.structures[0].status = 'analyzed';
    parsed.structures[0].reasons = [];
    Object.assign(parsed.chain.options[1], { bid: 1.9, ask: 2.1, midpoint: 2, quote_at: '2026-12-07T14:59:00Z', flags: [], implied_volatility: .3, delta: .4, gamma: .02, vega: .1, theta: -.03, rho: .08 });
    parsed.chain.source_quotes['MOCK270115C00105000'] = { bid: 1.9, ask: 2.1, bid_size: 5, ask_size: 5, quote_at: '2026-12-07T14:59:00Z' };
    Object.assign(parsed.structures[0].legs[1], { bid: 1.9, ask: 2.1, midpoint: 2, quote_at: '2026-12-07T14:59:00Z', liquidity_status: 'fresh_quote_quality_pass', model_status: 'available', flags: [], reasons: [] });
    const curve = buildExpirationCurve(parsed, 0, 3);
    expect(curve?.map(point => point.spot)).toEqual([0, 100, 105, 200]);
    expect(curve?.[0].pnl).toBeCloseTo(-210);
    expect(curve?.[1].pnl).toBeCloseTo(-210);
    expect(curve?.[2].pnl).toBeCloseTo(290);
    expect(curve?.[3].pnl).toBeCloseTo(290);
    parsed.chain.as_of = '2026-12-07T15:00:00.000000010Z';
    parsed.chain.max_quote_age = '1ns';
    parsed.chain.options[1].quote_at = '2026-12-07T15:00:00.000000008Z';
    parsed.structures[0].legs[1].quote_at = '2026-12-07T15:00:00.000000008Z';
    parsed.chain.source_quotes['MOCK270115C00105000']!.quote_at = '2026-12-07T15:00:00.000000008Z';
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.chain.as_of = '2026-12-07T15:00:00Z';
    parsed.chain.max_quote_age = '15m0s';
    parsed.chain.options[1].quote_at = '2026-12-07T14:59:00Z';
    parsed.structures[0].legs[1].quote_at = '2026-12-07T14:59:00Z';
    parsed.chain.source_quotes['MOCK270115C00105000']!.quote_at = '2026-12-07T14:59:00Z';
    parsed.structures[0].legs[1].model_status = 'unavailable';
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.structures[0].legs[1].model_status = 'available';
    parsed.structures[0].model_coverage.available = 1;
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.structures[0].model_coverage.available = 2;
    parsed.chain.options[1].quote_at = '2026-12-07T14:00:00Z';
    parsed.structures[0].legs[1].quote_at = '2026-12-07T14:00:00Z';
    parsed.chain.source_quotes['MOCK270115C00105000']!.quote_at = '2026-12-07T14:00:00Z';
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.chain.options[1].quote_at = '2026-12-07T14:59:00Z';
    parsed.structures[0].legs[1].quote_at = '2026-12-07T14:59:00Z';
    parsed.chain.source_quotes['MOCK270115C00105000']!.quote_at = '2026-12-07T14:59:00Z';
    parsed.chain.options[1].flags = ['crossed_market'];
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.chain.options[1].flags = [];
    parsed.chain.options[1].bid = 2.2;
    parsed.chain.options[1].ask = 2;
    parsed.structures[0].legs[1].bid = 2.2;
    parsed.structures[0].legs[1].ask = 2;
    parsed.chain.source_quotes['MOCK270115C00105000']!.bid = 2.2;
    parsed.chain.source_quotes['MOCK270115C00105000']!.ask = 2;
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.chain.options[1].bid = 1.9;
    parsed.chain.options[1].ask = 2.1;
    parsed.structures[0].legs[1].bid = 1.9;
    parsed.structures[0].legs[1].ask = 2.1;
    parsed.chain.source_quotes['MOCK270115C00105000']!.bid = 1.9;
    parsed.chain.source_quotes['MOCK270115C00105000']!.ask = 2.1;
    parsed.chain.source_quotes['MOCK270115C00105000']!.bid_size = 0;
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
    parsed.chain.source_quotes['MOCK270115C00105000']!.bid_size = 5;
    parsed.chain.options[0].strike = 101;
    expect(buildExpirationCurve(parsed, 0)).toBeNull();
  });

  it('rejects duplicate keys, malformed UTF-8 input, and non-JSON whitespace', () => {
    expect(() => parseM29OptionsReport('{"analysis":{},"analysis":{},"input":{}}')).toThrow(OptionsDeskError);
    expect(() => parseM29OptionsReport('\u00a0' + JSON.stringify(chain))).toThrow(OptionsDeskError);
    const localTime = structuredClone(chain);
    localTime.analysis.as_of = '2026-12-07T15:00:00';
    expect(() => parseM29OptionsReport(JSON.stringify(localTime))).toThrow(OptionsDeskError);
    localTime.analysis.as_of = '2026-02-31T15:00:00Z';
    expect(() => parseM29OptionsReport(JSON.stringify(localTime))).toThrow(OptionsDeskError);
  });

  it('accepts an empty journal and rejects duplicate observation IDs', () => {
    expect(parseM31ObservationJournal('[]')).toEqual([]);
    const observation = { schema_version: 1, id: 'a'.repeat(64), observed_at: '2026-12-07T15:00:00Z', source_kind: 'm29_options_chain', source_sha256: 'b'.repeat(64), source_report: chain, risk_status: 'unavailable', circuit_breaker_status: 'clear', data_basis: 'caller_supplied_unverified' };
    expect(() => parseM31ObservationJournal(JSON.stringify([observation, observation]))).toThrow(OptionsDeskError);
  });

  it('sorts observations by full RFC3339 nanosecond precision', () => {
    const observation = (id: string, observed_at: string) => ({
      schema_version: 1, id: id.repeat(64), observed_at, source_kind: 'm29_options_chain',
      source_sha256: 'b'.repeat(64), source_report: chain, risk_status: 'unavailable',
      circuit_breaker_status: 'clear', data_basis: 'caller_supplied_unverified',
    });
    const journal = parseM31ObservationJournal(JSON.stringify([
      observation('a', '2026-12-07T15:00:00.000000001Z'),
      observation('c', '2026-12-07T15:00:00.000000009Z'),
    ]));
    expect(journal.map(entry => entry.id)).toEqual(['c'.repeat(64), 'a'.repeat(64)]);
  });
});
