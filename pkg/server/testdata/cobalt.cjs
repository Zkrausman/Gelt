// From the checkout root, pass an absolute path to a local cmd/gelt build.
// Use the repository's pinned browser package and synthetic files only.
const { chromium } = require("../../../tests/research-browser/node_modules/playwright");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { setTimeout: delay } = require("node:timers/promises");

const url = "http://127.0.0.1:8085/";
const fixture = name => path.join(__dirname, name);
function snapshots(dir) {
  const board = JSON.parse(fs.readFileSync(fixture("leaderboard.json")));
  const [base, , stress] = board.rows;
  base.fee_tier = "taker25-slip5";
  stress.fee_tier = "taker25-slip10";
  stress.strategy_id = base.strategy_id;
  const { curve, status, dataset_sha256, ...row } = base;
  const transfer = {
    schema: "daily-transfer/v1", dataset_sha256,
    rows: [{ ...row, strategy_id: "arXiv:fixture", qualification: "NOT_PROVED", rank: null }]
  };
  const save = (file, data) => {
    const target = path.join(dir, file);
    fs.writeFileSync(target, JSON.stringify(data));
    return target;
  };
  return {
    GELT_LEADERBOARD_FILE: save("benchmark", board),
    GELT_TRANSFER_FILE: save("transfer", transfer),
    GELT_OBSERVER_STATUS_FILE: save("observer", { View: {
      State: "expired", Now: "2026-01-01T00:00:00Z", Samples: 0, Gaps: 1
    }}),
    GELT_REPLAY_FILE: fixture("replay.json"),
    GELT_ROBUSTNESS_FILE: path.resolve("docs/research/strategy-robustness-report.json"),
    GELT_SWEEP_FILE: path.resolve("research/intake/public-sweep.jsonl")
  };
}

async function inspect(browser, loaded, width) {
  const page = await browser.newPage({
    viewport: { width, height: width === 390 ? 844 : 900 }, hasTouch: width === 390,
    isMobile: width === 390
  });
  const errors = [];
  const requests = [];
  page.on("pageerror", error => errors.push(error.message));
  page.on("console", msg => {
    if (["warning", "error"].includes(msg.type())) errors.push(msg.text());
  });
  await page.route("**/*", route => {
    const request = route.request();
    requests.push(request.method() + " " + request.url());
    if (request.method() !== "GET" || !request.url().startsWith(url) ||
        !["/", "/cobalt/terminal.css", "/cobalt/terminal.js", "/cobalt/jetbrains-mono.woff2"].includes(new URL(request.url()).pathname)) {
      errors.push(request.url());
      return route.abort();
    }
    return route.continue();
  });
  await page.goto(url);
  await page.evaluate(() => document.fonts.ready);
  const nav = page.locator("nav a");
  assert.equal(await nav.count(), 6);
  for (let i = 0; i < 6; i++) {
    const link = nav.nth(i);
    const box = await link.boundingBox();
    assert(box.width >= 44 && box.height >= 44);
    if (width === 390) {
      assert(box.y > 760 && box.y + box.height <= 844);
      await link.tap();
    } else await link.click();
    await page.waitForSelector(linkSelector(i));
    const body = await page.locator("main").innerText();
    assert.doesNotMatch(body, /NaN|undefined|50\/3|ZgotmplZ/);
    assert.match(body, (loaded ? [
      /16\.667/, /ROBUST_PLATEAU/, /16\.67/, /17 papers/, /Recorded state · expired/, /freshness unverified/
    ] : [
      /Benchmark unavailable/i, /No robustness/, /No replay books/, /No paper ledger/, /Unset/, /Unset/
    ])[i]);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    if (loaded && i === 0) {
      assert.match(body, /10 bp · -1\.00%/);
      await page.selectOption("#tier", "taker25-slip10");
      const points = await page.locator("polyline").evaluateAll(lines => lines.map(line => line.getAttribute("points").trim()));
      assert.deepEqual(points, ["0,6 600,82", "0,96 600,144"]);
    }
    if (loaded && i === 1) {
      assert.match(body, /arXiv:fixture/);
      assert.match(body, /FRAGILE_SPIKE/);
    }
    if (loaded && i === 3) {
      await page.fill("#search", "2511.00665");
      assert.equal(await page.locator("#papers details:visible").count(), 1);
      await page.fill("#search", "");
      await page.selectOption("#gap", "daily_clock");
      assert.equal(await page.locator("#papers details:visible").count(), 9);
    }
  }
  console.log({ loaded, width, requests, errors });
  assert.deepEqual(errors, []);
  await page.close();
}

function linkSelector(i) {
  return "section:nth-of-type(" + (i + 1) + "):visible";
}

async function run() {
  assert(path.isAbsolute(process.argv[2]));
  const probe = require("node:net").createServer();
  probe.listen(8085, "127.0.0.1");
  await once(probe, "listening");
  await new Promise(resolve => probe.close(resolve));
  const browser = await chromium.launch({ channel: "chrome", chromiumSandbox: true });
  try {
    for (const loaded of [false, true]) {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), "gelt-cobalt-"));
      // Empty executable search path suppresses the CLI's desktop opener.
      const server = spawn(process.argv[2], ["dashboard"], {
        cwd: dir, env: { HOME: dir, PATH: dir, DB_PATH: ":memory:", ...(loaded ? snapshots(dir) : {}) }
      });
      try {
        for (let i = 0; i < 50; i++) {
          assert.equal(server.exitCode, null);
          if (await fetch(url).then(r => r.ok, () => false)) break;
          await delay(100);
        }
        for (const width of [1440, 390]) await inspect(browser, loaded, width);
      } finally {
        if (server.kill()) await once(server, "exit");
        fs.rmSync(dir, { recursive: true, force: true });
      }
    }
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
