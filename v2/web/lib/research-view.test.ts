import { describe, expect, it } from 'vitest';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { readFileSync } from 'node:fs';
import { EvidenceDetail } from '../app/research/evidence-detail';
import { researchFixture } from '../../worker/src/research-fixture';
import { researchEvidenceSchema, type ResearchRecord } from '../../worker/src/research-contract';
import { parseResearchEvidenceJSON } from '../../worker/src/research-json';
const fixture = (): ResearchRecord => ({ evidence: researchFixture(), originalSha256: 'a'.repeat(64), originalBytes: 3000, importedAt: '2026-10-07T00:00:00.000Z', geltChecks: { schema: 'passed', integrity: 'passed', numericComparison: { status: 'passed', detail: 'Producer numbers compared only.' }, scientificReproduction: 'not_run' } });
it('renders provenance, numbers, limits and producer/local checks as distinct inert sections', () => {
  const record = fixture(); record.evidence.title = '<script>window.pwned=true</script>';
  record.evidence.source.paper.identifier = 'javascript:alert(1)';
  const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
  for (const expected of ['Gelt local checks', 'Producer-reported claims', 'insufficient_evidence', 'not_run', 'Original SHA-256', 'Actual', 'Expected', 'Absolute tolerance', 'Relative tolerance', 'Commit:', 'License:', 'reference_computation']) {
    if (expected !== 'reference_computation') expect(html).toContain(expected);
  }
  expect(html).toContain('&lt;script&gt;'); expect(html).not.toContain('<script>');
  expect(html).toContain('javascript:alert(1)'); expect(html).not.toContain('href=');
  expect(html).not.toContain('<button'); expect(html).not.toContain('<iframe');
  expect(html).toContain('inner input/output hashes');
});
it('clears on session expiry, navigation, draft change, dismissal and read failure', () => {
  const source = readFileSync(new URL('../app/research/page.tsx', import.meta.url), 'utf8');
  for (const expected of ["window.addEventListener('pagehide', hide)", "window.addEventListener('pageshow', hide)", "document.addEventListener('visibilitychange', visible)", 'expiresAt - Date.now()', 'requests.current.current(read)', 'requests.current.finish(read)', 'clearEvidence();', 'setCsrf(value)', 'Clear evidence']) expect(source).toContain(expected);
  for (const prohibited of ['dangerouslySetInnerHTML', 'localStorage', 'window.open(', 'eval(', 'new Function']) expect(source).not.toContain(prohibited);
});

it('explains an exact raw mismatch even when decoded table values look identical', () => {
  const record = fixture();
  record.evidence.results[0] = { name: 'raw mismatch', actual: 9007199254740992, expected: 9007199254740992, absoluteTolerance: 0, relativeTolerance: 0 };
  record.geltChecks.numericComparison = { status: 'failed', detail: 'Zero-tolerance results compare exact original decimal values: 1 compared, 1 unequal.' };
  const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
  expect(html).toContain('Numeric comparison: failed');
  expect(html).toContain('1 compared, 1 unequal');
  expect(html).toContain('Identical displayed values can therefore fail the exact comparison');
  expect(html).toContain('including tolerances');
  expect(html).toContain('approximate finite-number formula');
  expect(html.match(/9007199254740992/g)).toHaveLength(2);
});

describe('offline fictional input sequence readability', () => {
  const neutralName = 'Fictional panel offsets';
  const neutralUnit = 'centimetres';
  const inputMarkup = (html: string, name = neutralName, units = neutralUnit) => {
    const start = html.indexOf(`<dt>${name} (${units})</dt>`);
    expect(start).toBeGreaterThanOrEqual(0);
    const end = html.indexOf('</dd>', start);
    expect(end).toBeGreaterThan(start);
    return html.slice(start, end + '</dd>'.length);
  };
  const renderInputs = (inputs: ResearchRecord['evidence']['inputs']) => {
    const record = fixture();
    record.evidence.inputs = inputs;
    return renderToStaticMarkup(createElement(EvidenceDetail, { record }));
  };
  const renderValues = (values: number[]) => inputMarkup(renderInputs([
    { name: neutralName, units: neutralUnit, values },
  ]));
  const threshold = [2, 7, 1, 9, 0, 4, 4, 10, 6, 3, 8, 5];

  it('R01 defensively distinguishes no supplied values from a numeric zero', () => {
    // An empty values array is outside the admitted record schema; the pure
    // presentation must not imply an observed zero if handed that shape.
    const html = renderValues([]);
    expect(html).toContain('0 supplied values. No values supplied; no numeric observation is inferred.');
    expect(html).not.toContain('<p>0</p>');
    expect(html).not.toContain('<details');
  });

  it('R02 preserves a single numeric zero and its unit', () => {
    const html = renderValues([0]);
    expect(html).toContain(`<dt>${neutralName} (${neutralUnit})</dt>`);
    expect(html).toContain('1 supplied value; all shown in original order.');
    expect(html).toContain('<p>0</p>');
    expect(html).not.toContain('<details');
  });

  it('R03 displays a single nonzero value in full', () => {
    const html = renderValues([3]);
    expect(html).toContain('1 supplied value; all shown in original order.');
    expect(html).toContain('<p>3</p>');
    expect(html).not.toContain('<details');
  });

  it('R04 displays exactly the threshold without truncation or expansion', () => {
    const html = renderValues(threshold);
    expect(html).toContain('12 supplied values; all shown in original order.');
    expect(html).toContain(`<p>${threshold.join(', ')}</p>`);
    expect(html).not.toContain('<details');
  });

  it('R05 discloses the preview boundary and retains all thirteen in order', () => {
    const values = [...threshold, 99];
    const html = renderValues(values);
    const [preview, details] = html.split('<details>');
    expect(preview).toContain('Showing first 12 of 13 supplied values in original order.');
    expect(preview).toContain(`<p>${threshold.join(', ')}</p>`);
    expect(preview).not.toContain('99');
    expect(details).toContain('1 additional beyond preview');
    expect(details).toContain(`<p>${values.join(', ')}</p>`);
  });

  it('R06 preserves the maximum-length sequence and explicit omitted-preview count', () => {
    const values = Array.from({ length: 4096 }, (_, index) => index - 20);
    const [preview, details] = renderValues(values).split('<details>');
    expect(preview).toContain('Showing first 12 of 4096 supplied values in original order.');
    expect(preview).toContain(`<p>${values.slice(0, 12).join(', ')}</p>`);
    expect(preview).not.toContain('4075');
    expect(details).toContain('4084 additional beyond preview');
    expect(details).toContain(`<p>${values.join(', ')}</p>`);
  });

  it('R07 preserves repeated, negative and zero values without sorting', () => {
    const values = [4, 0, -2, 4, 0, 1];
    const html = renderValues(values);
    expect(html).toContain(`<p>${values.join(', ')}</p>`);
    expect(html).toContain('6 supplied values');
  });

  it('R08 keeps source units, value counts and disclosures separate for multiple inputs', () => {
    const html = renderInputs([
      { name: 'Fictional panel count', units: 'panels', values: [0, 2] },
      { name: 'Fictional model measurements', units: 'centimetres', values: [...threshold, 99] },
    ]);
    const first = inputMarkup(html, 'Fictional panel count', 'panels');
    const second = inputMarkup(html, 'Fictional model measurements', 'centimetres');
    expect(first).toContain('2 supplied values');
    expect(first).toContain('<p>0, 2</p>');
    expect(first).not.toContain('<details');
    expect(second).toContain('Showing first 12 of 13');
    expect(second).toContain('<summary>Fictional model measurements: full sequence');
    expect(second).toContain('1 additional beyond preview');
  });

  it('R09 uses initially collapsed native details and a descriptive summary for the full sequence', () => {
    const html = renderValues([...threshold, 99]);
    expect(html).toContain(`<details><summary>${neutralName}: full sequence (13 supplied values; 1 additional beyond preview)</summary>`);
    expect(html).toContain('All 13 supplied values in original order (includes preview).');
    expect(html).not.toContain('<details open');
    expect(html).not.toMatch(/<(?:button|a|input|form)\b/i);
  });
});


describe('decoded synthetic input display precision', () => {
  const warning = 'Input sequences show decoded numbers, which may round or underflow. Exact original numeric text is not preserved in this display; a displayed zero does not establish that the original token was zero.';
  it.each([4, 13])('qualifies a decoded %i-value short or disclosed sequence without changing displayed values', count => {
    const record = fixture();
    // Existing neutral raw numeric examples exercise the actual worker parser;
    // inject literal tokens only after serialization to avoid fixture-side rounding.
    const tokens = ['9007199254740993', '1e-400', '0', '1e308', ...Array.from({ length: count - 4 }, (_, i) => String(i + 1))];
    const raw = JSON.stringify({ ...record.evidence, inputs: '__RAW_INPUTS__' }).replace('"__RAW_INPUTS__"',
      `[{"name":"Fictional panel input","units":"unitless","values":[${tokens.join(',')}]}]`);
    record.evidence = researchEvidenceSchema.parse(parseResearchEvidenceJSON(Buffer.from(raw)).value);
    expect(record.evidence.inputs[0].values.slice(0, 4)).toEqual([9007199254740992, 0, 0, 1e308]);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    const section = html.slice(html.indexOf('aria-labelledby="inputs-runtime"'), html.indexOf('aria-labelledby="recommendation"'));
    expect(section).toContain(warning);
    expect(section.indexOf(warning)).toBeLessThan(section.indexOf('<dt>Fictional panel input'));
    expect(section).toContain(`<p>${record.evidence.inputs[0].values.slice(0, 12).join(', ')}</p>`);
    if (count > 12) expect(section).toContain(`<p>${record.evidence.inputs[0].values.join(', ')}</p>`);
    expect(section).not.toContain('9007199254740993');
    expect(section).not.toContain('1e-400');
  });
});
