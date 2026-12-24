// Pass an absolute path to the standalone Cobalt v2 binary.
const { chromium } = require("../../../tests/research-browser/node_modules/playwright");
const { createHash } = require("node:crypto");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { setTimeout: delay } = require("node:timers/promises");

// Exercise the actual directory reader. File times and quote timestamps
// have no role in deciding which date should appear on the card.
function optionsFixture(dir){
  const folder = path.join(dir,"captures");
  fs.mkdirSync(folder,{mode:0o700});
  const today = new Date().toISOString().slice(0,10);
  function write(day,size,clock) {
    const expiry = new Date(Date.parse(day)+21*86400000).toISOString().slice(2,10).replaceAll("-","");
    const quotes = ["IBIT","QQQ","SPY"].flatMap(root =>
      Array.from({length:size},(_,i)=>({
        symbol:root+expiry+"C"+String(100000+i*1000).padStart(8,"0"),
        bid:"1.10",ask:"1.25",timestamp:day+"T"+clock+"Z"
      })));
    const raw=JSON.stringify({utc_date:day,feed:"indicative",quotes});
    const name=createHash("sha256").update(raw).digest("hex")+".json";
    fs.writeFileSync(path.join(folder,name),raw,{mode:0o600});
    return name;
  }
  const current=[write(today,200,"00:00:00"),write(today,228,"00:00:01")];
  const yesterday=new Date(Date.parse(today)-86400000).toISOString().slice(0,10);
  write(yesterday,1,"19:45:00");
  return {folder,today,yesterday,current};
}

async function checkOptions(page,loaded,today) {
  const card=page.locator("#options-clock");
  const text=await card.innerText();
  for(const label of ["Options Snapshot Clock","Indicative ≠ OPRA","SHADOW ONLY","Live locked · $2,500.00"]){
    assert(text.includes(label),text);
  }
  assert.equal(await card.locator("button,input,form,select,textarea,a,[contenteditable]").count(),0);
  if(loaded){
    for(const value of [today,"CURRENT","SPY","QQQ","IBIT","1,284","2 captures"])assert(text.includes(value),text);
    assert.doesNotMatch(text,/00:00|19:45|\.json|Unavailable/i);
  }else{
    assert.match(text,/UNAVAILABLE/);
    assert.doesNotMatch(text,/SPY|QQQ|IBIT|CURRENT|\d{4}-\d{2}-\d{2}|1,284/);
  }
  assert(await card.evaluate(el=>{
    const r=el.getBoundingClientRect();
    return r.top>=0 && r.bottom<=innerHeight && r.left>=0 && r.right<=innerWidth &&
      [...el.querySelectorAll("*")].every(n=>n.scrollWidth<=n.clientWidth+1);
  }),"clock must be fully visible without overflow");
}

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
  const {folder,today,yesterday,current}=optionsFixture(dir);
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
      const env={HOME:dir,PATH:dir};
      if(loaded)env.GELT_COBALT_OPTIONS_DIR=folder;
      const child=spawn(binary,["-port",String(port),...args],{cwd:dir,env});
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
          await checkOptions(page,loaded,today);
          if(process.argv[3])await page.screenshot({path:path.join(process.argv[3],
            (loaded?"populated":"unavailable")+"-"+width+".png")});
          if(loaded){
            // Only change the temporary fixture. Desktop refreshes through
            // events and mobile uses the existing polling fallback.
            for(const name of current)fs.renameSync(path.join(folder,name),path.join(dir,name));
            const clock=page.locator("#options-clock");
            await clock.getByText("stale",{exact:true}).waitFor({timeout:15000});
            const stale=await clock.innerText();
            assert(stale.includes(yesterday) && stale.includes("1 capture"),stale);
            assert.doesNotMatch(stale,/CURRENT|1,284/);
            for(const name of current)fs.renameSync(path.join(dir,name),path.join(folder,name));
          }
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
