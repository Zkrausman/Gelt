import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import SimulationWorkspace from '../components/SimulationWorkspace';
import { simulationViewTestFixture } from '../../worker/src/fixtures/simulation-view';
import { recordedSimulationSchema, type RecordedSimulation } from '../../worker/src/simulation-view-contract';

// Existing static recorded-detail seam; no viewer session, transport or effects.
const display = vi.hoisted(() => ({ run: null as RecordedSimulation | null, call: 0 }));
vi.mock('react', async importOriginal => {
  const React = await importOriginal<typeof import('react')>();
  return {
    ...React,
    useState: (initial: unknown) => {
      if (++display.call === 6) {
        if (initial !== null) throw new Error('Recorded detail state seam changed');
        return React.useState(display.run);
      }
      return React.useState(initial);
    },
  };
});
const render = (run: RecordedSimulation | null) => {
  display.run = run; display.call = 0;
  return renderToStaticMarkup(createElement(SimulationWorkspace));
};
const empty = 'No recorded events were supplied for this fixture. No event outcome is inferred.';
it('distinguishes a schema-valid zero-event recorded fixture from unavailable details', () => {
  const original = simulationViewTestFixture().runs[0];
  const run = recordedSimulationSchema.parse({ ...original, history: { ...original.history, eventCount: 0, facts: [] } });
  const html = render(run);
  expect(html).toContain('Unit fixture');
  expect(html).toContain(empty);
  expect(html).not.toContain('<ol>');
  expect(html).not.toContain('No recorded fixture details displayed.');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});
it('preserves existing populated event text and order without a false empty label', () => {
  const run = recordedSimulationSchema.parse(simulationViewTestFixture().runs[0]);
  const html = render(run);
  expect(html).toContain('<ol><li>Event time (UTC): <time dateTime="2026-10-12T00:00:00.000Z">2026-10-12T00:00:00.000Z</time> · UNKNOWN — fenced; no automatic redispatch</li></ol>');
  expect(html).not.toContain(empty);
  expect(html).not.toContain('No recorded fixture details displayed.');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});
it('preserves unavailable detail state without claiming a zero-event recorded fixture', () => {
  const html = render(null);
  expect(html).toContain('No recorded fixture details displayed. Protected data is cleared while loading or unavailable.');
  expect(html).not.toContain(empty);
  expect(html).not.toContain('Unit fixture');
  expect(html).not.toContain('<ol>');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});

it('labels supplied recorded and event times as UTC, preserving precision and listed event order', () => {
  const original = simulationViewTestFixture().runs[0];
  const run = recordedSimulationSchema.parse({
    ...original,
    recordedAt: '2026-10-12T00:00:00.123456Z',
    history: {
      ...original.history,
      eventCount: 2,
      facts: [
        { ...original.history.facts[0], occurredAt: '2026-10-12T00:00:00.987Z' },
        { ...original.history.facts[0], occurredAt: '2026-10-11T23:59:59Z', syntheticType: 'reconciliation-unavailable' },
      ],
    },
  });
  const retained = JSON.stringify(run);
  const html = render(run);
  expect(html).toContain('Unit fixture · Recorded time (UTC): <time dateTime="2026-10-12T00:00:00.123456Z">2026-10-12T00:00:00.123456Z</time> · view ID recorded-unit');
  expect(html).toContain('<ol><li>Event time (UTC): <time dateTime="2026-10-12T00:00:00.987Z">2026-10-12T00:00:00.987Z</time> · UNKNOWN — fenced; no automatic redispatch</li><li>Event time (UTC): <time dateTime="2026-10-11T23:59:59Z">2026-10-11T23:59:59Z</time> · Mock observation unavailable; no result inferred</li></ol>');
  expect(JSON.stringify(run)).toBe(retained);
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});

it('retains the recorded UTC role on a zero-event fixture without inventing an event time', () => {
  const original = simulationViewTestFixture().runs[0];
  const run = recordedSimulationSchema.parse({ ...original, recordedAt: '2026-10-12T00:00:00Z', history: { ...original.history, eventCount: 0, facts: [] } });
  const html = render(run);
  expect(html).toContain('Recorded time (UTC): <time dateTime="2026-10-12T00:00:00Z">2026-10-12T00:00:00Z</time>');
  expect(html).toContain(empty);
  expect(html).not.toContain('Event time (UTC):');
  expect(render(null)).not.toContain('<time');
});
