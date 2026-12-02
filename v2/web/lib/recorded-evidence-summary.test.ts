import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  RecordedEvidenceSummary,
  type RecordedEvidenceMetadata,
  type RecordedEvidenceSummaryProps,
} from '../components/RecordedEvidenceSummary';

const fictionalRecord: RecordedEvidenceMetadata = {
  title: 'Fictional museum exhibit-label inventory',
  recordId: 'fictional-panel-note-01',
  recordedAt: '2025-02-01T09:00:00Z',
  sourceLabel: 'Invented display panel register v1',
  checkStatus: 'passed',
  checkScope: 'Fictional room-label consistency only',
};

const render = (props: RecordedEvidenceSummaryProps) =>
  renderToStaticMarkup(createElement(RecordedEvidenceSummary, props));

const available = (
  overrides: Partial<RecordedEvidenceMetadata> = {},
): RecordedEvidenceSummaryProps => ({
  kind: 'research',
  state: 'available',
  record: { ...fictionalRecord, ...overrides },
});

describe('standalone recorded evidence summary', () => {
  it('T01 displays exact recorded research metadata with a read-only boundary', () => {
    const html = render(available());
    expect(html).toContain('Recorded research evidence');
    for (const value of [fictionalRecord.title, fictionalRecord.recordId, fictionalRecord.recordedAt, fictionalRecord.sourceLabel]) {
      expect(html).toContain(value);
    }
    expect(html).toContain('Available: A recorded item was supplied for display.');
    expect(html).toContain('Read only. This is not live data, a live run or execution authority.');
  });

  it('T02 identifies a recorded simulation without asserting a live run', () => {
    const html = render({ kind: 'simulation', state: 'available', record: {
      ...fictionalRecord,
      title: 'Fictional exhibit-label sorting exercise',
      recordId: 'fictional-paper-exercise-02',
    } });
    expect(html).toContain('Recorded simulation evidence');
    expect(html).toContain('Fictional exhibit-label sorting exercise');
    expect(html).toContain('not live data, a live run');
  });

  it('T03 presents an empty supplied scope without inventing a value', () => {
    const html = render({ kind: 'research', state: 'empty' });
    expect(html).toContain('Empty: No recorded items were supplied in the stated scope.');
    expect(html).not.toContain('Record ID');
    expect(html).not.toContain('Supplied check status');
  });

  it('T04 distinguishes unknown availability from a confirmed empty result', () => {
    const html = render({ kind: 'research', state: 'unknown' });
    expect(html).toContain('Unknown: Evidence availability has not been established.');
    expect(html).toContain('not a confirmed empty result');
    expect(html).not.toContain('Empty: No recorded');
  });

  it('T05 does not display record details in a stale state', () => {
    const html = render({ kind: 'simulation', state: 'stale' });
    expect(html).toContain('Stale: The supplied view is stale.');
    expect(html).toContain('No fresh read is established; record details are not displayed.');
    expect(html).not.toContain('Record ID');
    expect(html).not.toContain(fictionalRecord.recordId);
  });

  it('T06 presents a read error without a result or record details', () => {
    const html = render({ kind: 'research', state: 'error' });
    expect(html).toContain('Read error: The recorded item could not be read. No result is inferred.');
    expect(html).not.toContain('Record ID');
    expect(html).not.toContain('Passed (reported)');
  });

  it('T07 marks missing source and date explicitly unknown', () => {
    const html = render(available({ sourceLabel: null, recordedAt: null }));
    expect(html).toContain('<dt>Recorded at</dt><dd>Unknown (not supplied)</dd>');
    expect(html).toContain('<dt>Source label</dt><dd>Unknown (not supplied)</dd>');
    expect(html).not.toContain(fictionalRecord.recordedAt);
    expect(html).not.toContain(fictionalRecord.sourceLabel);
  });

  it('T08 scopes a reported pass and does not claim independent verification', () => {
    const html = render(available());
    expect(html).toContain('<dt>Supplied check status</dt><dd>Passed (reported)</dd>');
    expect(html).toContain(fictionalRecord.checkScope);
    expect(html).toContain('Reported checks apply only to their supplied scope.');
    expect(html).toContain('does not independently verify or reproduce evidence');
  });

  it('T09 displays a reported failed check while retaining the recorded metadata', () => {
    const html = render(available({ checkStatus: 'failed' }));
    expect(html).toContain('<dt>Supplied check status</dt><dd>Failed (reported)</dd>');
    expect(html).toContain(fictionalRecord.recordId);
    expect(html).not.toContain('Passed (reported)');
  });

  it('T10 labels an unevaluated check without a default pass', () => {
    const html = render(available({ checkStatus: 'not_evaluated' }));
    expect(html).toContain('<dt>Supplied check status</dt><dd>Not evaluated</dd>');
    expect(html).not.toContain('Passed (reported)');
  });

  it('T11 marks an unknown check and absent scope explicitly unknown', () => {
    const html = render(available({ checkStatus: 'unknown', checkScope: null }));
    expect(html).toContain('<dt>Supplied check status</dt><dd>Unknown (not supplied)</dd>');
    expect(html).toContain('<dt>Check scope</dt><dd>Unknown (not supplied)</dd>');
    expect(html).not.toContain('Passed (reported)');
  });

  it('T12 renders an inert recorded date without inferring freshness', () => {
    const html = render(available({ recordedAt: 'Earlier fictional observation' }));
    expect(html).toContain('<dt>Recorded at</dt><dd>Earlier fictional observation</dd>');
    expect(html).toContain('This does not establish current freshness.');
    expect(html).not.toContain('Freshness: current');
  });

  it('T13 exposes no interactive controls for any state', () => {
    const props: RecordedEvidenceSummaryProps[] = [
      available(),
      { kind: 'research', state: 'empty' },
      { kind: 'research', state: 'unknown' },
      { kind: 'simulation', state: 'stale' },
      { kind: 'simulation', state: 'error' },
    ];
    for (const state of props) {
      const html = render(state);
      expect(html).not.toMatch(/<(?:a|button|input|select|textarea|form)\b/i);
      expect(html).not.toContain('href=');
      expect(html).toContain('Read only.');
    }
  });

  it('T14 renders ordinary punctuation and Unicode as text', () => {
    const html = render(available({
      title: 'Panel <A> & card — café',
      sourceLabel: 'Fictional note > version 1',
    }));
    expect(html).toContain('Panel &lt;A&gt; &amp; card — café');
    expect(html).toContain('Fictional note &gt; version 1');
    expect(html).not.toContain('<A>');
  });
});
