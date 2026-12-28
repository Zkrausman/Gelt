// From the checkout root, pass absolute paths to the two compiled CLIs and
// a scratch output directory. All evidence is invented in a private temp dir.
const assert = require("node:assert/strict");
const {spawn, execFileSync} = require("node:child_process");
const {once} = require("node:events");
const fs = require("node:fs");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const {chromium} = require("../../../tests/research-browser/node_modules/playwright");
const {benchFixture, forwardFixture, optionsFixture} = require("./cobalt_v2.cjs");

async function run(dir) {
  const [binary, audit, output] = process.argv.slice(2);
  for (const name of [binary, audit, output]) assert(path.isAbsolute(name));
  const env = {HOME:dir, PATH:dir};
  const report = path.join(dir,"drift.json");
  const publish = (name, body) => {
    const file = path.join(dir,name);
    fs.writeFileSync(file,body,{mode:0o600});
    return file;
  };
  const fill = fee => JSON.stringify({idempotency_key:"synthetic-private",symbol:"BTC/USD",
    side:"buy",fill_price:"100",fee_bps:fee})+"\n";
  const shadow = publish("shadow.jsonl",fill("0"));
  function produce(fee) {
    const paper = publish("paper.jsonl",fill(fee));
    return execFileSync(audit,["--audit-paper-drift",shadow,paper],{cwd:dir,env,encoding:"utf8"});
  }
  const healthy = produce("6.25"), alert = produce("17.49");
  const boundary = produce("10"), epsilon = produce("10.0000000000001");
  assert.equal(JSON.parse(epsilon).median_abs_drift_bps,JSON.parse(boundary).median_abs_drift_bps);
  const fixture = forwardFixture(dir,"2026-12-23");
  const fleet = publish("fleet.json",JSON.stringify(fixture.fleet));
  const options = optionsFixture(dir);
  const probe = net.createServer().listen(0,"127.0.0.1");
  await once(probe,"listening");
  const {port} = probe.address();
  await new Promise(resolve=>probe.close(resolve));
  const origin = "http://127.0.0.1:"+port;
  const child = spawn(binary,["-port",String(port),"-fleet",fleet,"-benchmark",path.join(__dirname,"leaderboard.json")],
    {cwd:dir,env:{...env,GELT_COBALT_DRIFT_REPORT:report,GELT_COBALT_ETF_FORWARD:fixture.primary,
      GELT_COBALT_ETF_LOWVOL:fixture.companion,GELT_COBALT_BENCH_SUMMARY:benchFixture(dir),GELT_COBALT_OPTIONS_DIR:options.folder}});
  let browser;
  try {
    browser = await chromium.launch({channel:"chrome",chromiumSandbox:true});
    for (const [width,height] of [[1366,768],[390,844]]) {
      const page = await browser.newPage({viewport:{width,height},serviceWorkers:"block",reducedMotion:"reduce"});
      await page.clock.setFixedTime(new Date(options.today+"T12:00:00Z"));
      const requests=[], errors=[];
      page.on("console",m=>{if(["warning","error"].includes(m.type()))errors.push(m.text())});
      page.on("pageerror",e=>errors.push(e.message));
      await page.route("**/*",route=>{
        const req=route.request();
        requests.push(req.url());
        if(req.method()!=="GET" || !["/","/api/state","/events"].some(p=>req.url()===origin+p)){
          errors.push(req.url());
          return route.abort();
        }
        return route.continue();
      });
      const card=page.locator("#venue-drift");
      let first=true, reference;
      for(const [raw,state,name] of [
        [healthy,"healthy","healthy"], [alert,"slippage_drift","drift-alert"],
        [boundary,"healthy"], [epsilon,"slippage_drift"], [boundary,"healthy"],
        [healthy.replace('"6.250000000000"','"50/3"'),"fail_closed"], [produce("0"),"healthy"]
      ]){
        publish("drift.json",raw);
        if(first){
          const response=await page.goto(origin);
          assert.match(response.headers()["content-security-policy"],/connect-src 'self'/);
          first=false;
        }
        // Only the report changes. The same page must refresh through SSE.
        await page.locator('#venue-drift[data-state="'+state+'"]').waitFor({timeout:12000});
        const text=await card.innerText();
        if(state==="fail_closed") assert.match(text,/median unavailable/i);
        else assert(text.includes(JSON.parse(raw).median_abs_drift_bps.replace(/\.?0+$/,"")+" bps"),text);
        assert.equal(text.includes("Demotion recommended"),state==="slippage_drift");
        const stress=await page.locator("#bear-stress").innerText();
        for(const label of ["2022 bear stress","SPY > 200d veto","0 BREAKER TRIPS","NOT_QUALIFIED","ROUTE_SHADOW_ONLY"])
          assert(stress.includes(label),stress);
        assert.doesNotMatch(await page.locator("main").innerText(),/NaN|undefined|Infinity|50\/3|synthetic-private/);
        assert.equal(await page.locator(".signals :is(a,input,button,form,select)").count(),0);
        const bounds=await page.evaluate(()=>{
          const rect=s=>document.querySelector(s).getBoundingClientRect().toJSON();
          const nodes=[...document.querySelectorAll(".signals, .signals *")];
          return {width:document.documentElement.scrollWidth,overflow:nodes.filter(n=>n.scrollWidth>n.clientWidth+1).map(n=>n.id||n.className),
            top:rect(".signals").top,bottom:rect(".signals").bottom,bench:rect("#bench").bottom};
        });
        if(name) {
          console.log({width,height,state,bounds});
          await page.screenshot({path:path.join(output,width+"x"+height+"-"+name+".png"),animations:"disabled"});
          if(reference)assert.deepEqual(bounds,reference);
          reference=bounds;
        }
        assert.equal(bounds.width,width);
        assert.deepEqual(bounds.overflow,[]);
        assert(bounds.top>=0 && bounds.bottom<=height);
      }
      console.log({width,requests,errors});
      assert(requests.includes(origin+"/events"));
      assert.deepEqual(errors,[]);
      await page.close();
    }
  } finally {
    if(browser)await browser.close();
    if(child.exitCode===null){const closed=once(child,"exit");child.kill();await closed}
  }
}

const dir=fs.mkdtempSync(path.join(os.tmpdir(),"cobalt-drift-"));
run(dir).catch(e=>{console.error(e);process.exitCode=1}).finally(()=>fs.rmSync(dir,{recursive:true,force:true}));
