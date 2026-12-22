const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const corpus = require('../../testdata/wire_contracts.json');
const source = fs.readFileSync(path.join(__dirname, 'web/static/app.js'), 'utf8');

test('fetchShadow renders finite numbers and rejects string or null PnL', async () => {
    assert.equal(corpus.wire_decimals.length, 10);
    for (const row of corpus.wire_decimals.slice(0, 3)) {
        const [n, d = 1] = row.input.split('/').map(Number);
        for (const value of [n / d, row.input, row.expected, null]) {
            const pnl = {};
            const context = vm.createContext({
                document: {
                    addEventListener() {},
                    getElementById(id) { return id === 'shadow-pnl' ? pnl : null; },
                },
                fetch: async url => {
                    assert.equal(url, '/api/v1/shadow');
                    return { json: async () => [{ total_pnl_usd: value }] };
                },
                console: { error(...args) { assert.fail(args.join(' ')); } },
            });
            vm.runInContext(source, context);
            await context.fetchShadow();
            assert.equal(pnl.textContent, typeof value === 'number' ? row.dashboard : '--');
        }
    }
});
