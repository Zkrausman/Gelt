import { describe, expect, it } from 'vitest';
import { inspectSuppliedEvidence, suppliedEvidenceMaxBytes } from './supplied-options-evidence';

const status = `GELT SHADOW STATUS (RECORDED SIMULATION ONLY; NOT LIVE)
Journal rows only; no market refresh, account or capital-integrity assertion.
Recorded entries: 0 (open=0 closed=0)
Recorded open simulated P&L (USD): unknown (0/0 known)
Recorded closed simulated P&L (USD): unknown (0/0 known)
`;
const metrics = `RETROSPECTIVE SHADOW JOURNAL (RECORDED SIMULATION ONLY; NOT LIVE)
Supplied rows; origin, benchmark completeness and account attribution unverified.
Recorded entries: 0
Recorded simulated slippage row sum (USD): N/A (0/0 supported)
Observed marked-equity drawdown: N/A (no compatible marked equity and cashflow series in journal)
Observed buying-power reduction: N/A (no comparable account capacity snapshots in journal)
Row sum is not account slippage, fees, package attribution, or a performance measure.
`;
const chain = `OFFLINE FIXTURE ONLY — live lookup, source and page linkage unverified
READ-ONLY OPTIONS INFORMATION — not execution authority or advice
Supplied fixture option chain — declared underlying=DEMO expiry=2026-08-21
Requested feed: indicative (entitlement and freshness unverified)
Indicative feed may contain delayed trades and modified quotes.
Returned records: 1 | completed pages: 1
DEMO260821C00200000 | quote bid=0 ask=0.25 bid-size=0 ask-size=2 at=2026-08-20T14:03:04.123456789Z | trade=N/A | IV=N/A | delta=N/A gamma=N/A theta=N/A vega=N/A rho=N/A
N/A means not supplied, not zero. No account or order permission verified.
`;
const lookup = chain.replace('OFFLINE FIXTURE ONLY — live lookup, source and page linkage unverified','EXPLICIT READ-ONLY MARKET-DATA LOOKUP — validated paper configuration; entitlement and freshness unverified').replace('Supplied fixture option chain — declared','Market-data option chain — requested');
const account = 'Paper account diagnostic: read validated (read-only; not execution authority).\n';
const receipt = JSON.stringify({source:'SYNTHETIC-FIXTURE-ONLY',state:'REQUEST_RECORDED',requested_quantity:2,acknowledgment_recorded:false,recorded_fill_quantity:0,records:[{synthetic:true,kind:'REQUEST',order_id:'SYNTH-ORDER-A',event_id:'SYNTH-REQUEST-A',recorded_at:'2026-08-20T14:00:00Z',instrument:'FICTION-A',side:'BUY',quantity:2,limit_cents:125}]});

describe('recognizes only supplied CLI report formats', () => {
  it.each([
    [status,'Recorded shadow status (shadow-status)',[]], [metrics,'Retrospective shadow metrics (shadow-metrics)',[]],
    [chain,'Offline options-chain fixture report',['2026-08-20T14:03:04.123456789Z']], [lookup,'Read-only options-chain lookup report',['2026-08-20T14:03:04.123456789Z']],
    [account,'Paper-account diagnostic confirmation',[]], [receipt,'Synthetic order-journal receipt (shadow-receipt)',['2026-08-20T14:00:00Z']],
  ] as const)('retains explicit text and actual embedded time only', (text, source, times) => {
    const value = inspectSuppliedEvidence(text);
    expect(value.state).toBe('available');
    if (value.state !== 'available') throw Error('expected report');
    expect(value.report.source).toBe(source); expect(value.report.text).toBe(text); expect(value.report.times).toEqual(times);
  });
  it('accepts populated status and metrics without inferring any value', () => {
    const populatedStatus = status.replace('Recorded entries: 0 (open=0 closed=0)', '  OPEN id="synthetic" plan="test" symbol="DEMO" simulated_pnl_usd=unknown\nRecorded entries: 1 (open=1 closed=0)').replace('(0/0 known)', '(0/1 known)');
    const populatedMetrics = metrics.replace('Recorded entries: 0', 'Recorded entries: 1\n  id="synthetic" status=OPEN recorded_simulated_slippage_usd=0').replace('N/A (0/0 supported)', '0 (1/1 supported)');
    expect(inspectSuppliedEvidence(populatedStatus).state).toBe('available');
    expect(inspectSuppliedEvidence(populatedMetrics).state).toBe('available');
    expect(inspectSuppliedEvidence(populatedStatus.replace('open=1','open=0')).state).toBe('unavailable');
    expect(inspectSuppliedEvidence(populatedMetrics.replace('recorded_simulated_slippage_usd=0','recorded_simulated_slippage_usd=private-canary')).state).toBe('unavailable');
  });
  it('preserves N/A and zeros as written', () => {
    const result = inspectSuppliedEvidence(chain);
    if (result.state !== 'available') throw Error('expected report');
    expect(result.report.text).toContain('bid=0 ask=0.25'); expect(result.report.text).toContain('trade=N/A');
  });
  it('rejects empty, oversized, truncated, unsupported and credential-like files', () => {
    expect(inspectSuppliedEvidence('')).toEqual({state:'unavailable',reason:'empty'});
    expect(inspectSuppliedEvidence('x'.repeat(suppliedEvidenceMaxBytes+1))).toEqual({state:'unavailable',reason:'too-large'});
    for (const text of ['APCA_API_KEY_ID=synthetic-canary', account+'balance=private\n', '{}', status.split('\n')[0], metrics.replace(' N/A (no comparable',' 0 (no comparable'), chain.replace('Returned records: 1','Returned records: 2'), chain.replace('2026-08-20T14:03:04','2026-02-30T14:03:04'), receipt.replace('2026-08-20T14:00:00Z','2026-02-30T14:00:00Z'), receipt.replace('"synthetic":true','"synthetic":false'), receipt.replace('"synthetic":true','"synthetic":false,"synthetic":true'), '<script>alert(1)</script>']) {
      expect(inspectSuppliedEvidence(text)).toEqual({state:'unavailable',reason:'unsupported'});
    }
  });
});
