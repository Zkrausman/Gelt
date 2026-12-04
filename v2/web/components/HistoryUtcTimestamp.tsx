import React from 'react';

/** Preserve validated UTC history timestamps exactly as supplied. */
export function HistoryUtcTimestamp({ value }: { value: string | null | undefined }) {
  if (!value) return <span>Not supplied</span>;
  return <time dateTime={value}>{value}</time>;
}
