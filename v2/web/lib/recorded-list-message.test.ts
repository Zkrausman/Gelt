import { describe, expect, it } from 'vitest';
import { recordedListMessage } from '../components/SimulationWorkspace';

describe('recorded fixture list display copy (fictional counts only)', () => {
  it('L01 distinguishes a successfully loaded empty list without a selection prompt', () => {
    const message = recordedListMessage('available', 0);
    expect(message).toBe('Recorded fixture list loaded successfully; no fixtures were returned. No result inferred.');
    expect(message).not.toContain('Choose');
  });
  it.each([1, 2])('L02/L03 retains the selection prompt for %i supplied fixtures', count => {
    expect(recordedListMessage('available', count)).toBe('Choose a recorded fixture. No live run or agent decision is implied.');
  });
  it.each(['unavailable', 'corrupt'] as const)('L04/L05 distinguishes an empty %s list from a successful empty list', state => {
    expect(recordedListMessage(state, 0)).toBe(`Recorded fixtures ${state}.`);
  });
  it.each(['unavailable', 'corrupt'] as const)('L06 retains the %s status even for a defensive nonzero count', state => {
    expect(recordedListMessage(state, 2)).toBe(`Recorded fixtures ${state}.`);
  });
});
