const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const corpus = require('../../testdata/wire_contracts.json');
const source = fs.readFileSync(path.join(__dirname, 'web/static/app.js'), 'utf8');

async function render(plan, position) {
    const pnl = { textContent: 'stale' };
    const rows = [];
    const positions = { appendChild(row) { rows.push(row.innerHTML); } };
    const context = vm.createContext({
        document: {
            addEventListener() {},
            createElement() { return {}; },
            getElementById(id) {
                return { 'shadow-pnl': pnl, 'positions-body': positions }[id];
            },
        },
        fetch: async url => {
            if (url === '/api/v1/shadow') return { json: async () => plan ? [plan] : [] };
            assert.equal(url, '/api/v1/risk');
            return { json: async () => ({ active_positions: [position] }) };
        },
        console: { error(...args) { assert.fail(args.join(' ')); } },
    });
    vm.runInContext(source, context);
    await context.fetchShadow();
    await context.fetchRisk();
    assert.equal(rows.length, 1);
    const cells = [...rows[0].matchAll(/<td[^>]*>([\s\S]*?)<\/td>/g)];
    return [pnl.textContent, cells[5][1], cells[2][1]];
}

test('fetchShadow and fetchRisk render wire strings and legacy numbers', async () => {
    for (const row of corpus.wire_decimals.slice(0, 3)) {
        const [n, d = 1] = row.input.split('/').map(Number);
        for (const value of [n / d, row.expected]) {
            const result = await render({ total_pnl_usd: value }, { unrealized_pnl: value, qty: '0.000207247' });
            assert.deepEqual(result, [row.dashboard, row.dashboard, '0.000207247']);
        }
    }
    assert.deepEqual(await render({ total_pnl_usd: '9007199254740993.01' },
        { unrealized_pnl: '-0.00', qty: 2 }), ['+$9007199254740993.01', '-$0.00', '2']);
});

test('missing and malformed amounts never render as money', async () => {
    const unavailable = ['--', '--', '--'];
    assert.deepEqual(await render(null, {}), unavailable);
    for (const value of [undefined, null, '', false, {}, [], Infinity, NaN, '50/3', '-50/3',
        '0', '1.0', '01.00', '+2.00', ' 1.00', '1e2', '1.23x', 'NaN', 'Infinity']) {
        assert.deepEqual(await render({ total_pnl_usd: value }, { unrealized_pnl: value, qty: value }), unavailable);
    }
});
