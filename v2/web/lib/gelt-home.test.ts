import { expect, it } from 'vitest';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import Home from '../app/page';
import SimulationWorkspace from '../components/SimulationWorkspace';

it('renders an evidence-first home without exposing or inventing account, candidate or execution data', () => {
  const html = renderToStaticMarkup(createElement(Home));
  for (const text of ['Evidence before execution.', 'Qualification NOT_READY', 'production CLOSED', 'operations DEFER', 'UNKNOWN', '/research', '/orders', '/simulation', '/history', '/connect', '/payoff-stress']) expect(html).toContain(text);
  for (const prohibited of ['<input', '<iframe', 'OPENTERMINAL', 'portfolio balance', 'NYSE OPEN']) expect(html).not.toContain(prohibited);
  expect(html).toContain('not a live runtime or account-health report');
  expect(html).toContain('not a live shadow campaign');
  expect(html).toContain('<h2>Synthetic test results</h2>');
  expect(html).toContain('View synthetic test results');
  expect(html).toContain('candidates, readiness and synthetic test results');
});

it('exposes the three evidence workflow cards as an ordered list with unchanged destinations', () => {
  const html = renderToStaticMarkup(createElement(Home));
  const workflow = html.match(/<ol[^>]*aria-label="Evidence workflow"[^>]*>([\s\S]*?)<\/ol>/)?.[1];
  expect(workflow).toBeDefined();
  expect(html).toContain('<ol aria-label="Evidence workflow" role="list" class="gelt-steps">');
  const items = [...workflow!.matchAll(/<li[^>]*>([\s\S]*?)<\/li>/g)].map(match => match[1]);
  expect(items).toHaveLength(3);
  const expected = [
    ['01', 'Candidate &amp; evidence', '/research', 'Inspect research evidence'],
    ['02', 'Readiness', '/orders', 'Inspect protected status'],
    ['03', 'Synthetic test results', '/simulation', 'View synthetic test results'],
  ];
  items.forEach((item, i) => {
    const [number, title, href, action] = expected[i];
    expect(item).toContain('<article class="h-full">');
    expect(item).toContain(`>${number}</p>`);
    expect(item).toContain(`<h2>${title}</h2>`);
    expect(item).toContain(`href="${href}"`);
    expect(item).toContain(action);
  });
  expect(html).toContain('SAFETY GATE — trading is disabled');
  expect(html).toContain('Viewing evidence grants no order or promotion authority.');
});

it('renders all recorded-data sections without a viewer grant or persisted market widgets', () => {
  const html = renderToStaticMarkup(createElement(SimulationWorkspace));
  for (const text of ['Recorded simulation results', 'run', 'paper', 'data', 'decision', 'orders', 'results', 'No recorded fixture details displayed', 'Open viewer session']) expect(html).toContain(text);
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
  expect(html).not.toContain('<tbody');
  expect(html).not.toContain('AI Assistant');
  expect(html).not.toContain('OPENTERMINAL');
});

it('exposes the current recorded panel as a named region with a semantic heading', () => {
  const html = renderToStaticMarkup(createElement(SimulationWorkspace));
  const region = html.match(/<section[^>]*aria-labelledby="gelt-recorded-panel-heading"[^>]*>([\s\S]*?)<\/section>/)?.[1];
  expect(region).toBeDefined();
  expect(region).toContain('<h2 id="gelt-recorded-panel-heading" class="font-bold">RUN</h2>');
  expect(region).toContain('RECORDED / SYNTHETIC');
  expect(region).toContain('No recorded fixture details displayed.');
  expect(html).toMatch(/disabled=""[^>]*>Load recorded runs/);
});
