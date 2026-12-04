import React from 'react';
import type { ResearchListResponse } from '../lib/research-response';

type ListedItem = Extract<ResearchListResponse, { state: 'available' }>['items'][number];

/** Summarize only the states supplied by a successful library-list response. */
export function ResearchLibraryAvailability({ items }: { items: readonly ListedItem[] }) {
  const counts = { available: 0, missing: 0, corrupt: 0, unavailable: 0 };
  for (const item of items) counts[item.state]++;
  const total = items.length;
  const noun = total === 1 ? 'record' : 'records';
  const summary = total === 0
    ? 'The provisioned research store is empty. No evidence has been imported.'
    : counts.available === 0
      ? `${total} listed ${noun}; none marked available for inspection. This returned list is not empty; this summary does not verify the evidence.`
      : `${counts.available} of ${total} listed ${noun} marked available for inspection. Availability is checked again on selection; this summary does not verify the evidence.`;
  return <>
    <p>{summary}</p>
    <p>{`Returned list state counts: Available: ${counts.available}; Missing: ${counts.missing}; Corrupt: ${counts.corrupt}; Unavailable: ${counts.unavailable}.`}</p>
  </>;
}
