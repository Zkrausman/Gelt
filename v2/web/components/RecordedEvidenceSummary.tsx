import React from 'react';

export type RecordedEvidenceKind = 'research' | 'simulation';
export type RecordedEvidenceCheckStatus = 'passed' | 'failed' | 'not_evaluated' | 'unknown';

export interface RecordedEvidenceMetadata {
  title: string;
  recordId: string;
  recordedAt: string | null;
  sourceLabel: string | null;
  checkStatus: RecordedEvidenceCheckStatus;
  checkScope: string | null;
}

export type RecordedEvidenceSummaryProps = { kind: RecordedEvidenceKind } & (
  | { state: 'available'; record: RecordedEvidenceMetadata }
  | { state: 'empty' | 'unknown' | 'stale' | 'error' }
);

const states: Record<RecordedEvidenceSummaryProps['state'], { label: string; detail: string }> = {
  available: {
    label: 'Available',
    detail: 'A recorded item was supplied for display. This does not establish current freshness.',
  },
  empty: {
    label: 'Empty',
    detail: 'No recorded items were supplied in the stated scope.',
  },
  unknown: {
    label: 'Unknown',
    detail: 'Evidence availability has not been established. This is not a confirmed empty result.',
  },
  stale: {
    label: 'Stale',
    detail: 'The supplied view is stale. No fresh read is established; record details are not displayed.',
  },
  error: {
    label: 'Read error',
    detail: 'The recorded item could not be read. No result is inferred.',
  },
};

const checkLabels: Record<RecordedEvidenceCheckStatus, string> = {
  passed: 'Passed (reported)',
  failed: 'Failed (reported)',
  not_evaluated: 'Not evaluated',
  unknown: 'Unknown (not supplied)',
};

function suppliedText(value: string | null): string {
  return value?.trim() ? value : 'Unknown (not supplied)';
}

/**
 * Standalone presentation only. The caller supplies the recorded metadata and
 * state; this component neither reads evidence nor infers freshness from dates.
 * Non-available states deliberately render no record details.
 */
export function RecordedEvidenceSummary(props: RecordedEvidenceSummaryProps) {
  const { label, detail } = states[props.state];
  return <section aria-label="Recorded evidence summary">
    <h2>Recorded evidence summary</h2>
    <p>{props.kind === 'research' ? 'Recorded research evidence' : 'Recorded simulation evidence'}</p>
    <p>Read only. This is not live data, a live run or execution authority.</p>
    <p role="status">{label}: {detail}</p>
    {props.state === 'available' && <>
      <h3>{suppliedText(props.record.title)}</h3>
      <dl>
        <dt>Record ID</dt><dd>{suppliedText(props.record.recordId)}</dd>
        <dt>Recorded at</dt><dd>{suppliedText(props.record.recordedAt)}</dd>
        <dt>Source label</dt><dd>{suppliedText(props.record.sourceLabel)}</dd>
        <dt>Supplied check status</dt><dd>{checkLabels[props.record.checkStatus]}</dd>
        <dt>Check scope</dt><dd>{suppliedText(props.record.checkScope)}</dd>
      </dl>
      <p>Reported checks apply only to their supplied scope. This summary does not independently verify or reproduce evidence.</p>
    </>}
  </section>;
}
