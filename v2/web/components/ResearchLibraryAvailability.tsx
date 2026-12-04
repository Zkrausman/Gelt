import React from 'react';
import type { ResearchListResponse } from '../lib/research-response';

type ListedItem = Extract<ResearchListResponse, { state: 'available' }>['items'][number];

/** Summarize only the states supplied by a successful library-list response. */
export function ResearchLibraryAvailability({ items }: { items: readonly ListedItem[] }) {
  if (items.length === 0) return <p>The provisioned research store is empty. No evidence has been imported.</p>;
  const total = items.length;
  const available = items.filter(item => item.state === 'available').length;
  const noun = total === 1 ? 'record' : 'records';
  if (available === 0) return <p>{`${total} listed ${noun}; none marked available for inspection.`} This returned list is not empty; this summary does not verify the evidence.</p>;
  return <p>{`${available} of ${total} listed ${noun} marked available for inspection.`} Availability is checked again on selection; this summary does not verify the evidence.</p>;
}
