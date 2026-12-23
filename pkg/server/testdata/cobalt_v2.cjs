// Pass an absolute path to the standalone Cobalt v2 binary.
const { chromium } = require("../../../tests/research-browser/node_modules/playwright");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { setTimeout: delay } = require("node:timers/promises");

async function run() {
  const binary = process.argv[2];
  assert(path.isAbsolute(binary));
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "cobalt-ops-"));
  const fixture = file => path.join(__dirname, "ops", file);
  const fleet = path.join(dir, "fleet.json");
  const observer = path.join(dir, "observer.json");
  fs.writeFileSync(observer, JSON.stringify({View:{Now:"2024-01-01T00:00:00Z", Samples:0, Gaps:0, State:"expired"}}));
  const replay = JSON.parse(fs.readFileSync(fixture("fleet.export.json")));
  replay.Fleet[0].Legs[0].Realized = "-50/3";
  replay.Fleet[0].Legs[0].Cash = "1000000000000001/3";
  const browser = await chromium.launch({channel:"chrome", chromiumSandbox:true});
  try {
    for (const loaded of [false,true]) {
      const probe = require("node:net").createServer();
      probe.listen(0,"127.0.0.1");
      await once(probe,"listening");
      const port = probe.address().port;
      await new Promise(resolve=>probe.close(resolve));
      const url = "http://127.0.0.1:"+port;
      const args = loaded ? ["-fleet",fleet,"-audit",fixture("alerts.jsonl"),"-observer",observer,
        "-funnel",fixture("funnel.json"),"-lifecycle",fixture("snapshot.json"),
        "-benchmark",path.join(__dirname,"leaderboard.json")] : [];
      const child=spawn(binary,["-port",String(port),...args],{cwd:dir,env:{HOME:dir,PATH:dir}});
      try {
        for(let i=0;i<60;i++){
          if(child.exitCode!=null)throw Error("console exited");
          try { if((await fetch(url)).ok)break } catch {}
          await delay(100);
        }
        for(const width of [1366,390]){
          fs.writeFileSync(fleet,JSON.stringify(replay));
          const page=await browser.newPage({viewport:{width,height:width===390?844:768}});
          page.setDefaultTimeout(8000);
          if(width===390)await page.addInitScript(()=>{window.EventSource=undefined});
          const errors=[], requests=[];
          page.on("pageerror",e=>errors.push(e.message));
          page.on("console",m=>{if(["warning","error"].includes(m.type()))errors.push(m.text())});
          let preview=false;
          await page.route("**/*",async route=>{
            const req=route.request();
            requests.push(req.url());
            if(req.method()!=="GET" || !["/","/events","/api/state"].some(s=>req.url()===url+s)){
              errors.push(req.url());
              return route.abort();
            }
            if(preview && req.url()===url+"/api/state"){
              // Exercise a fixed pair of consecutive closes independent of wall time.
              const response=await route.fetch();
              const json=await response.json();
              json.barbell500={Status:"aligned",CryptoStatus:"current",ETFStatus:"current",
                CryptoAt:"2026-12-22",ETFAt:"2026-12-22T22:06:00Z",Held:"GLD",Target:"SMH",
                Crypto:"231.26",ETF:"218.34",NAV:"499.60",Since:"2026-12-21",Drawdown:"-1.42",Breaker:"unknown"};
              return route.fulfill({response,json});
            }
            return route.continue();
          });
          await page.goto(url);
          await page.waitForFunction(()=>!document.querySelector("#status").textContent.includes("Connecting"));
          const text=await page.locator("main").innerText();
          assert.doesNotMatch(text,/NaN|undefined|50\/3|ZgotmplZ/);
          assert.equal(await page.locator("section").count(),6);
          assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
          const card=page.locator("#barbell");
          assert.match(await card.innerText(),/Combined NAV\s+Unavailable/);
          if(loaded){
            for(const value of ["REPLAY"," ETH"," BTC","-16.67","333333333333333.67","paper_allocated",
              "daily_clock","$0 paid LLM spend","strategy_promoted","expired","-8.33%","tier3_locked: true"]){
              assert(text.toLowerCase().includes(value.toLowerCase()),value);
            }
            const points=await page.locator("polyline").evaluateAll(nodes=>nodes.map(n=>n.getAttribute("points").trim()));
            assert.deepEqual(points.slice(-2),["0,6 600,82","0,96 600,144"]);
            fs.copyFileSync(path.resolve("internal/shadowfleet/testdata/forward-gap.json"),fleet);
            await page.getByText("LIVE-FORWARD",{exact:true}).waitFor({timeout:15000});
            preview=true;
            await page.reload();
            await card.getByText("$499.60",{exact:true}).waitFor();
            assert.match(await card.innerText(),/GLD → Target SMH/);
            assert.match(await card.innerText(),/-1.42%/);
          } else {
            for(const node of await page.locator("section").all()) assert.match(await node.innerText(),/Unavailable/i);
          }
          assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
          if(process.argv[3])await page.screenshot({path:path.join(process.argv[3],
            (loaded?"populated":"unavailable")+"-"+width+".png")});
          console.log({loaded,width,requests,errors});
          assert.deepEqual(errors,[]);
          await page.close();
        }
      } finally {
        if(child.exitCode===null){const closed=once(child,"exit");child.kill();await closed}
      }
    }
  } finally {
    await browser.close();
    fs.rmSync(dir,{recursive:true,force:true});
  }
}
run().catch(e=>{console.error(e);process.exitCode=1});
