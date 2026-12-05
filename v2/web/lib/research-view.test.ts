import { describe, expect, it } from 'vitest';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { readFileSync } from 'node:fs';
import { EvidenceDetail } from '../app/research/evidence-detail';
import { researchFixture } from '../../worker/src/research-fixture';
import { researchEvidenceSchema, researchRecordSchema, type ResearchRecord } from '../../worker/src/research-contract';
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

describe('blank named research result rows', () => {
  const row = (name: string, actual: number, expected: number) => ({ name, actual, expected, absoluteTolerance: 0, relativeTolerance: 0 });
  const renderRows = (rows: ResearchRecord['evidence']['results']) => {
    const record = fixture();
    record.evidence = researchEvidenceSchema.parse({ ...record.evidence, results: rows });
    const retained = JSON.stringify(record);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(JSON.stringify(record)).toBe(retained);
    const table = html.slice(html.indexOf('<table>'), html.indexOf('</table>') + '</table>'.length);
    return table;
  };
  it('labels a schema-valid blank result name without altering its supplied values', () => {
    const table = renderRows([row('\t\n', 0, 2)]);
    expect(table).toContain('<tr><th scope="row">Blank result name (listed row 1)</th><td>0</td><td>2</td><td>0</td><td>0</td></tr>');
  });
  it('distinguishes multiple distinct whitespace-only names by existing displayed row order', () => {
    const table = renderRows([row(' ', 1, 2), row('Fictional panel count', 3, 3), row('\u00a0', 4, 5)]);
    const headers = [...table.matchAll(/<th scope="row">([^<]*)<\/th>/g)].map(match => match[1]);
    expect(headers).toEqual(['Blank result name (listed row 1)', 'Fictional panel count', 'Blank result name (listed row 3)']);
    expect(table).toContain('<th scope="row">Blank result name (listed row 1)</th><td>1</td><td>2</td><td>0</td><td>0</td>');
    expect(table).toContain('<th scope="row">Fictional panel count</th><td>3</td><td>3</td><td>0</td><td>0</td>');
    expect(table).toContain('<th scope="row">Blank result name (listed row 3)</th><td>4</td><td>5</td><td>0</td><td>0</td>');
  });
  it('preserves a nonblank supplied row label including leading or trailing whitespace', () => {
    const table = renderRows([row('  Fictional result  ', 0, 0)]);
    expect(table).toContain('<th scope="row">  Fictional result  </th><td>0</td><td>0</td><td>0</td><td>0</td>');
    expect(table).not.toContain('Blank result name');
  });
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
    expect(details).toContain(`<p><strong>Positions 1–13:</strong> ${values.join(', ')}</p>`);
  });

  it('R06 preserves the maximum-length sequence and explicit omitted-preview count', () => {
    const values = Array.from({ length: 4096 }, (_, index) => index - 20);
    const [preview, details] = renderValues(values).split('<details>');
    expect(preview).toContain('Showing first 12 of 4096 supplied values in original order.');
    expect(preview).toContain(`<p>${values.slice(0, 12).join(', ')}</p>`);
    expect(preview).not.toContain('4075');
    expect(details).toContain('4084 additional beyond preview');
    expect(details).toContain('<p><strong>Positions 1–32:</strong> ' + values.slice(0, 32).join(', ') + '</p>');
    expect(details).toContain('<p><strong>Positions 4065–4096:</strong> ' + values.slice(4064).join(', ') + '</p>');
    expect(details.match(/<strong>Positions /g)).toHaveLength(128);
  });

  it.each([13, 32, 33, 64, 65, 4096])('labels every supplied position exactly once in a %i-value expanded sequence', count => {
    const values = Array.from({ length: count }, (_, i) => i % 7 - 3);
    const [preview, details] = renderValues(values).split('<details>');
    expect(preview).toContain('<p>' + values.slice(0, 12).join(', ') + '</p>');
    expect(preview).not.toContain('Positions ');
    expect(details).toContain('All ' + count + ' supplied values in original order (includes preview).');
    expect(details).toContain((count - 12) + ' additional beyond preview');
    const groups = [...details.matchAll(/<p><strong>(Position(?:s)? [^<]+):<\/strong> ([^<]*)<\/p>/g)];
    const expected: string[][] = [];
    for (let start = 0; start < count; start += 32) {
      const end = Math.min(start + 32, count);
      expected.push([start + 1 === end ? 'Position ' + end : 'Positions ' + (start + 1) + '–' + end, values.slice(start, end).join(', ')]);
    }
    expect(groups.map(group => [group[1], group[2]])).toEqual(expected);
    expect(groups.flatMap(group => group[2].split(', ').map(Number))).toEqual(values);
    expect(details).not.toMatch(/<(?:button|a|input|form)\b/i);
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


describe('explicit blank input labels and producer explanations', () => {
  const nameBlank = 'Blank input name (listed item 1; no non-whitespace text)';
  const unitBlank = 'Blank measurement unit (no non-whitespace text)';
  const detailBlank = 'Blank (no non-whitespace explanation)';
  const renderValidated = (record: ResearchRecord) => {
    record.evidence = researchEvidenceSchema.parse(record.evidence);
    const original = JSON.stringify(record);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(JSON.stringify(record)).toBe(original);
    return html;
  };
  it('uses the explicit blank name in both the input label and native disclosure summary', () => {
    const record = fixture();
    const values = [2, 7, 1, 9, 0, 4, 4, 10, 6, 3, 8, 5, 99];
    record.evidence.inputs = [{ name: '\t\n', units: 'centimetres', values }];
    const html = renderValidated(record);
    expect(html).toContain(`<dt>${nameBlank} (centimetres)</dt>`);
    expect(html).toContain(`<summary>${nameBlank}: full sequence (13 supplied values; 1 additional beyond preview)</summary>`);
    expect(html).toContain(`<p>${values.slice(0, 12).join(', ')}</p>`);
    expect(html).toContain(`<p><strong>Positions 1–13:</strong> ${values.join(', ')}</p>`);
  });
  it('distinguishes a blank measurement unit from an explicitly supplied unitless value', () => {
    const record = fixture();
    record.evidence.inputs = [
      { name: 'Fictional panel count', units: '\u00a0', values: [0, 2] },
      { name: 'Fictional unitless score', units: 'unitless', values: [3] },
    ];
    const html = renderValidated(record);
    expect(html).toContain(`<dt>Fictional panel count (${unitBlank})</dt>`);
    expect(html).toContain('<dt>Fictional unitless score (unitless)</dt>');
    expect(html).toContain('<p>0, 2</p>');
    expect(html).toContain('<p>3</p>');
  });
  it('marks blank reported explanations while retaining passed, failed, blocked and not-run status meaning', () => {
    const record = fixture();
    record.evidence.producerClaims.reference = { status: 'passed', detail: ' ' };
    record.evidence.producerClaims.mcp = { status: 'failed', detail: '\t' };
    record.evidence.producerClaims.reproduction = { status: 'blocked', detail: '\n' };
    record.evidence.producerClaims.historical = { status: 'not_run', detail: '\u00a0' };
    const html = renderValidated(record);
    for (const [stage, status] of [['reference', 'passed'], ['mcp', 'failed'], ['reproduction', 'blocked'], ['historical', 'not_run']]) {
      expect(html).toContain(`<dt>${stage}: ${status}</dt><dd>${detailBlank}</dd>`);
    }
    expect(html).toContain('<dt>shadow: not_run</dt><dd>Not financial evidence</dd>');
    expect(html).toContain('passed claims are not independent verification.');
  });
  it('preserves all nonblank supplied labels and explanation text exactly', () => {
    const record = fixture();
    record.evidence.inputs = [{ name: '  Fictional name  ', units: '  units  ', values: [1] }];
    record.evidence.producerClaims.reference = { status: 'passed', detail: '  Fictional explanation  ' };
    const html = renderValidated(record);
    expect(html).toContain('<dt>  Fictional name   (  units  )</dt>');
    expect(html).toContain('<dt>reference: passed</dt><dd>  Fictional explanation  </dd>');
    expect(html).not.toContain(nameBlank);
    expect(html).not.toContain(unitBlank);
    expect(html).not.toContain(detailBlank);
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
    if (count > 12) expect(section).toContain('<p><strong>Positions 1–' + count + ':</strong> ' + record.evidence.inputs[0].values.join(', ') + '</p>');
    expect(section).not.toContain('9007199254740993');
    expect(section).not.toContain('1e-400');
  });
});

describe('blank citation text in schema-valid recorded research', () => {
  const blank = 'Blank (no non-whitespace text)';
  const sourceSection = (record: ResearchRecord) => {
    record.evidence = researchEvidenceSchema.parse(record.evidence);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    return html.slice(html.indexOf('aria-labelledby="source-pins"'), html.indexOf('aria-labelledby="actual-results"'));
  };
  it('distinguishes blank supplied citation title, identifier and license from meaningful text', () => {
    const record = fixture();
    record.evidence.source.paper = { title: ' ', identifier: '\t\n', license: '\u00a0' };
    record.evidence.source.code = { ...record.evidence.source.code, identifier: '  ' };
    const html = sourceSection(record);
    expect(html).toContain(`<dt>paper: ${blank}</dt><dd>${blank}</dd><dd>License: ${blank}</dd>`);
    expect(html).toContain(`<dt>code: Synthetic test citation</dt><dd>${blank}</dd><dd>License: CC0-1.0</dd><dd>Commit: ${'a'.repeat(40)}</dd>`);
    expect(html).toContain('<dt>paper2agent: Synthetic test citation</dt>');
    expect(html.match(/Blank \(no non-whitespace text\)/g)).toHaveLength(4);
    expect(html).not.toContain('href=');
  });
  it('labels blank data-citation fields without inventing a source or license', () => {
    const record = fixture();
    record.evidence.provenance.data = [
      { title: '\t', identifier: ' ', license: '\n' },
      { title: 'Fictional register', identifier: 'fictional-register-v2', license: 'CC0-1.0' },
    ];
    const html = sourceSection(record);
    expect(html).toContain(`<li>${blank}: ${blank}. License: ${blank}</li>`);
    expect(html).toContain('<li>Fictional register: fictional-register-v2. License: CC0-1.0</li>');
    expect(html.match(/Blank \(no non-whitespace text\)/g)).toHaveLength(3);
    expect(html).not.toContain('href=');
  });
  it('preserves all nonblank supplied citation strings and existing inert pin text exactly', () => {
    const record = fixture();
    record.evidence.source.paper = { title: '  Fictional title  ', identifier: '  fictional-id  ', license: '  CC0-1.0  ' };
    const html = sourceSection(record);
    expect(html).toContain('<dt>paper:   Fictional title  </dt><dd>  fictional-id  </dd><dd>License:   CC0-1.0  </dd>');
    expect(html).toContain('Commit: ' + 'a'.repeat(40));
    expect(html).toContain('Source identifiers below are inert text. Gelt has not fetched or executed them.');
    expect(html).not.toContain(blank);
    expect(html).not.toContain('href=');
  });
});

describe('schema-valid blank evidence article title', () => {
  it.each([' \t\n', '\u00a0'])('gives the blank supplied title a readable heading without changing record identity', title => {
    const record = fixture();
    record.evidence = researchEvidenceSchema.parse({ ...record.evidence, title });
    const retained = JSON.stringify(record);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(html).toContain('<h2>Blank evidence title (no non-whitespace text)</h2>');
    expect(html).toContain('Evidence ID: synthetic-reference-test.');
    expect(html).toContain('Reference computation / non-market evidence');
    expect(JSON.stringify(record)).toBe(retained);
  });
  it('retains nonblank supplied article heading text including surrounding whitespace', () => {
    const record = fixture();
    record.evidence = researchEvidenceSchema.parse({ ...record.evidence, title: '  Fictional exhibit record  ' });
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(html).toContain('<h2>  Fictional exhibit record  </h2>');
    expect(html).not.toContain('Blank evidence title');
    expect(html).toContain('Evidence ID: synthetic-reference-test.');
  });
});

describe('schema-valid blank reproducibility metadata', () => {
  const renderMetadata = (record: ResearchRecord) => {
    record.evidence = researchEvidenceSchema.parse(record.evidence);
    const retained = JSON.stringify(record);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(JSON.stringify(record)).toBe(retained);
    return html.slice(html.indexOf('aria-labelledby="inputs-runtime"'), html.indexOf('aria-labelledby="recommendation"'));
  };
  it('labels blank adapter and runtime text while preserving supplied zero seed and hashes', () => {
    const record = fixture();
    record.evidence.provenance.adapterVersion = ' \t';
    record.evidence.provenance.runtime = '\u00a0';
    const html = renderMetadata(record);
    expect(html).toContain('<p>Adapter: Blank adapter version (no non-whitespace text). Runtime: Blank runtime (no non-whitespace text). Seed: 0.</p>');
    expect(html).toContain('Producer input SHA-256: ' + 'd'.repeat(64));
    expect(html).toContain('Producer output SHA-256: ' + 'e'.repeat(64));
    expect(html).toContain('Dependency lock SHA-256: ' + 'c'.repeat(64));
  });
  it('labels blank package names and versions without inventing package identities or changing list order', () => {
    const record = fixture();
    record.evidence.dependencyLock.packages = [
      { name: ' ', version: '\t' },
      { name: 'fictional-package', version: '2' },
      { name: '\u00a0', version: '3' },
      { name: 'other-fictional-package', version: '\n' },
    ];
    const html = renderMetadata(record);
    expect(html).toContain('<ul><li>Blank package name (listed item 1): Blank package version (no non-whitespace text)</li><li>fictional-package: 2</li><li>Blank package name (listed item 3): 3</li><li>other-fictional-package: Blank package version (no non-whitespace text)</li></ul>');
  });
  it('preserves nonblank reproducibility strings and package entries exactly', () => {
    const record = fixture();
    record.evidence.provenance.adapterVersion = '  fictional adapter  ';
    record.evidence.provenance.runtime = '  fictional runtime  ';
    record.evidence.dependencyLock.packages = [{ name: '  fictional package  ', version: '  1.0  ' }];
    const html = renderMetadata(record);
    expect(html).toContain('<p>Adapter:   fictional adapter  . Runtime:   fictional runtime  . Seed: 0.</p>');
    expect(html).toContain('<li>  fictional package  :   1.0  </li>');
    expect(html).not.toContain('Blank adapter version');
    expect(html).not.toContain('Blank runtime');
    expect(html).not.toContain('Blank package');
  });
});

describe('schema-valid blank evidence list entries', () => {
  it('labels blank assumptions, reasons and limitations in their original listed positions', () => {
    const record = fixture();
    record.evidence = researchEvidenceSchema.parse({
      ...record.evidence,
      provenance: { ...record.evidence.provenance, assumptions: [' \t', '  Fictional exhibit assumption  ', '\u00a0'] },
      recommendation: { ...record.evidence.recommendation, reasons: ['Fictional reason', '\n', '  Second fictional reason  '] },
      limitations: ['\u00a0', '  Fictional limitation  ', '\t'],
    });
    const retained = JSON.stringify(record);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(html).toContain('<h4>Assumptions</h4><ul><li>Blank assumption (listed item 1)</li><li>  Fictional exhibit assumption  </li><li>Blank assumption (listed item 3)</li></ul>');
    expect(html).toContain('<ul><li>Fictional reason</li><li>Blank recommendation reason (listed item 2)</li><li>  Second fictional reason  </li></ul><h4>Limitations</h4>');
    expect(html).toContain('<h4>Limitations</h4><ul><li>Blank limitation (listed item 1)</li><li>  Fictional limitation  </li><li>Blank limitation (listed item 3)</li></ul>');
    expect(html).toContain('Recommendation: insufficient_evidence');
    expect(JSON.stringify(record)).toBe(retained);
  });

  it('retains each supplied entry even when all three lists contain only whitespace', () => {
    const record = fixture();
    record.evidence = researchEvidenceSchema.parse({
      ...record.evidence,
      provenance: { ...record.evidence.provenance, assumptions: [' ', '\u00a0'] },
      recommendation: { ...record.evidence.recommendation, reasons: ['\t', '\n'] },
      limitations: ['\n', ' '],
    });
    const retained = JSON.stringify(record);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(html).toContain('<h4>Assumptions</h4><ul><li>Blank assumption (listed item 1)</li><li>Blank assumption (listed item 2)</li></ul>');
    expect(html).toContain('<ul><li>Blank recommendation reason (listed item 1)</li><li>Blank recommendation reason (listed item 2)</li></ul><h4>Limitations</h4>');
    expect(html).toContain('<h4>Limitations</h4><ul><li>Blank limitation (listed item 1)</li><li>Blank limitation (listed item 2)</li></ul>');
    expect(JSON.stringify(record)).toBe(retained);
  });

  it('renders nonblank list text verbatim without adding blank labels', () => {
    const record = fixture();
    record.evidence = researchEvidenceSchema.parse({
      ...record.evidence,
      provenance: { ...record.evidence.provenance, assumptions: ['  Fictional assumption  ', 'Second assumption'] },
      recommendation: { ...record.evidence.recommendation, reasons: ['  Fictional explanation  '] },
      limitations: ['  Fictional limit  '],
    });
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(html).toContain('<h4>Assumptions</h4><ul><li>  Fictional assumption  </li><li>Second assumption</li></ul>');
    expect(html).toContain('<ul><li>  Fictional explanation  </li></ul><h4>Limitations</h4>');
    expect(html).toContain('<h4>Limitations</h4><ul><li>  Fictional limit  </li></ul>');
    expect(html).not.toContain('Blank assumption');
    expect(html).not.toContain('Blank recommendation reason');
    expect(html).not.toContain('Blank limitation');
  });
});

describe('recorded evidence UTC timestamp semantics', () => {
  it('labels produced and imported roles as UTC and preserves exact validated timestamps and milliseconds', () => {
    const source = fixture();
    source.evidence.createdAt = '2026-10-06T23:59:59.001Z';
    source.importedAt = '2026-10-07T00:00:00.987Z';
    const record = researchRecordSchema.parse(source);
    const retained = JSON.stringify(record);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(html).toContain('Evidence ID: synthetic-reference-test. Produced (UTC): <time dateTime="2026-10-06T23:59:59.001Z">2026-10-06T23:59:59.001Z</time>. Imported (UTC): <time dateTime="2026-10-07T00:00:00.987Z">2026-10-07T00:00:00.987Z</time>.');
    expect(JSON.stringify(record)).toBe(retained);
  });

  it('keeps the two supplied roles distinct when their timestamp values happen to be identical', () => {
    const source = fixture();
    source.evidence.createdAt = '2026-10-07T00:00:00.000Z';
    source.importedAt = source.evidence.createdAt;
    const record = researchRecordSchema.parse(source);
    const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
    expect(html).toContain('Produced (UTC): <time dateTime="2026-10-07T00:00:00.000Z">2026-10-07T00:00:00.000Z</time>. Imported (UTC): <time dateTime="2026-10-07T00:00:00.000Z">2026-10-07T00:00:00.000Z</time>.');
  });
});

it('distinguishes schema-valid distinct blank input names using their original listed positions', () => {
  const record = fixture();
  const first = [2, 7, 1, 9, 0, 4, 4, 10, 6, 3, 8, 5, 99];
  const second = [8, 0, 3, 1, 6, 5, 2, 7, 10, 4, 9, 7, 42];
  record.evidence = researchEvidenceSchema.parse({
    ...record.evidence,
    inputs: [
      { name: ' \t', units: 'unitless', values: first },
      { name: 'Fictional supplied input', units: 'unitless', values: [0] },
      { name: '\u00a0', units: 'unitless', values: second },
    ],
  });
  const before = JSON.stringify(record);
  const html = renderToStaticMarkup(createElement(EvidenceDetail, { record }));
  const firstLabel = 'Blank input name (listed item 1; no non-whitespace text)';
  const secondLabel = 'Blank input name (listed item 3; no non-whitespace text)';
  expect(html).toContain('<dt>'+firstLabel+' (unitless)</dt>');
  expect(html).toContain('<dt>'+secondLabel+' (unitless)</dt>');
  expect(html).toContain('<summary>'+firstLabel+': full sequence (13 supplied values; 1 additional beyond preview)</summary>');
  expect(html).toContain('<summary>'+secondLabel+': full sequence (13 supplied values; 1 additional beyond preview)</summary>');
  const firstIndex = html.indexOf('<dt>'+firstLabel);
  const middleIndex = html.indexOf('<dt>Fictional supplied input (unitless)</dt>');
  const secondIndex = html.indexOf('<dt>'+secondLabel);
  expect(firstIndex).toBeLessThan(middleIndex);
  expect(middleIndex).toBeLessThan(secondIndex);
  expect(html.slice(firstIndex, middleIndex)).toContain('<p><strong>Positions 1–13:</strong> '+first.join(', ')+'</p>');
  expect(html.slice(secondIndex)).toContain('<p><strong>Positions 1–13:</strong> '+second.join(', ')+'</p>');
  expect(JSON.stringify(record)).toBe(before);
});
