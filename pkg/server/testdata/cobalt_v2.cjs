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

// Invented percentages only. Exercise the same private file and decoder as
// the real console, including nonterminating ratios and an explicit zero.
function benchFixture(dir) {
  const name=path.join(dir,"private-bench.json");
  const summary={
    schema:"gelt.cobalt.bench.v1", evidence:"synthetic", status:"NOT_QUALIFIED",
    tier3_locked:true, route:"ROUTE_SHADOW_ONLY", owner_btc_floor:"0.000207247",
    lead_id:"f8dc7ebc", holdout_result:"FAIL", bench_scope:"Train+Val only",
    bench:"volcap + lowvol",
    results:{
      lead:{net_pct:"-50/3",max_dd_pct:"19.25"},
      batch17:{net_pct:"35.75",max_dd_pct:"20/3"},
      batch18:{net_pct:"0",max_dd_pct:"7.21"},
      batch20:{net_pct:"42.10",max_dd_pct:"8.52"}
    }
  };
  fs.writeFileSync(name,JSON.stringify(summary),{mode:0o600});
  return name;
}

async function checkBench(page,loaded,source="Synthetic fixture") {
  const card=page.getByRole("complementary",{name:"Qualification & Bench Status"});
  const text=await card.innerText();
  for(const label of ["tier3_locked: true","ROUTE_SHADOW_ONLY","OwnerBTCFloor · separate"])
    assert(text.includes(label),text);
  assert.equal(await card.locator("button,input,form,select,textarea,a,[contenteditable],[onclick],[role=button]").count(),0);
  assert.doesNotMatch(text,/private-bench|50\/3|NaN|undefined/);
  if(loaded){
    for(const label of ["NOT_QUALIFIED",source,"f8dc7ebc","Strict Unseen Holdout FAIL",
      "Volcap + lowvol","Train+Val only","Batch 17","Batch 18","Batch 20"])
      assert(text.includes(label),text);
    assert.deepEqual(await card.locator(".result b").allTextContents(),
      ["-16.67%","19.25%","35.75%","6.67%","0.00%","7.21%","42.10%","8.52%"]);
  }else{
    assert.match(text,/UNAVAILABLE/);
    assert.doesNotMatch(text,/%|FAIL|Batch |f8dc7ebc|NOT_QUALIFIED/);
    assert.equal(await card.locator(".missing").evaluate(el=>getComputedStyle(el).borderStyle),"dashed");
  }
  const bounds=await card.evaluate(el=>{
    const {top,bottom,left,right}=el.getBoundingClientRect();
    const overflow=[...el.querySelectorAll("*")].filter(n=>n.scrollWidth>n.clientWidth+1);
    return {top,bottom,left,right,overflow:overflow.map(n=>n.className)};
  });
  assert(bounds.bottom<=page.viewportSize().height,JSON.stringify(bounds));
  assert.deepEqual(bounds.overflow,[]);
  assert(bounds.top>=0 && bounds.left>=0 && bounds.right<=page.viewportSize().width);
}

// The primary is close to the $425 floor. Substituting the companion
// would trip it. Keep the exact crypto ratios through the Go reader.
function forwardFixture(dir, yesterday) {
  const date=yesterday>="2025-08-01" && yesterday<="2027-12-31" ? yesterday : "2026-12-23";
  const day=date+"T00:00:00Z";
  const fleet={
    Schema:"gelt.shadowfleet.forward.v1",Source:{Mode:"live-forward"},
    mode:"live-forward",expected_bar_ts:day,
    Fleet:["BTC","ETH"].map(symbol=>({
      strategy_id:symbol.toLowerCase()+"-donchian-55-20",mode:"live-forward",
      Freshness:"current",bar_ts:day,Bars:56,Initial:"10000",Peak:"10000",
      Equity:"80000/9",Drawdown:"-1/9",Legs:[{
        Symbol:symbol+"/USD",Cash:"80000/9",Initial:"10000",Qty:"0",Mark:"1",
        Basis:"0",Realized:"-10000/9",Unrealized:"0"
      }]
    }))
  };
  const primary=path.join(dir,"etf.forward.json");
  const companion=path.join(dir,"etf.lowvol.forward.json");
  const digest="a".repeat(64);
  function ledger(held,target,equity){
    return {
      schema:"gelt.etf.forward.v1",calendar:"NYSE-2025-2027-v1",
      as_of:date+"T22:06:00Z",tape_sha256:digest,tier3_locked:true,route:"ROUTE_SHADOW_ONLY",
      books:[450,225].flatMap(sleeve=>[15,10,5].map(bps=>({
        sleeve,bps,held,target,spy_equity:sleeve,
        equity:sleeve===225 && bps===5 ? equity : sleeve,
        latest_decision:{
          signal_session:date+"T05:00:00Z",held,target,cash:0,shares:1,
          sold_notional:0,bought_notional:0,fees:0
        }
      })))
    };
  }
  const main=ledger("GLD","SMH",176);
  const extra={...ledger("QQQ","TLT",174),schema:"gelt.etf.lowvol.forward.v1",
    strategy:"macro6_lowvol_60",status:"NOT_QUALIFIED"};
  fs.writeFileSync(primary,JSON.stringify(main),{mode:0o600});
  function publish(match){
    const tape_sha256=match ? digest : "b".repeat(64);
    fs.writeFileSync(companion,JSON.stringify({...extra,tape_sha256}),{mode:0o600});
  }
  publish(true);
  return {primary,companion,publish,fleet};
}

async function checkCompanion(page,available){
  const strip=page.getByRole("group",{name:"Macro-6 Low-Vol Companion"});
  await strip.getByText(available?"NOT_QUALIFIED":"UNAVAILABLE",{exact:true}).waitFor({timeout:15000});
  const text=await strip.innerText();
  for(const label of ["Macro-6 Low-Vol Companion","$225 · 5 bp","Outside NAV",
    "tier3_locked: true","ROUTE_SHADOW_ONLY"])assert(text.includes(label),text);
  assert.equal(await strip.locator("button,input,form,select,textarea,a,[contenteditable],[onclick],[role=button]").count(),0);
  assert.doesNotMatch(text,/\.json|NaN|undefined|80000\/9|\$176\.00/);
  if(available){
    for(const label of ["Holding QQQ","Target TLT","Equity $174.00"])assert(text.includes(label),text);
    assert.doesNotMatch(text,/UNAVAILABLE|GLD|SMH/);
  }else{
    assert.match(text,/Holding —.*Target —/);
    assert(text.includes("Equity —"),text);
    assert.doesNotMatch(text,/QQQ|TLT|\$174|NOT_QUALIFIED|cash/i);
    assert.equal(await strip.evaluate(el=>getComputedStyle(el).borderStyle),"dashed");
  }
  const bounds=await strip.evaluate(el=>{
    const {top,bottom,left,right}=el.getBoundingClientRect();
    const overflow=[el,...el.querySelectorAll("*")].filter(n=>n.scrollWidth>n.clientWidth+1);
    return {top,bottom,left,right,overflow:overflow.map(n=>n.className)};
  });
  assert(bounds.top>=0 && bounds.bottom<=page.viewportSize().height,JSON.stringify(bounds));
  assert(bounds.left>=0 && bounds.right<=page.viewportSize().width,JSON.stringify(bounds));
  assert.deepEqual(bounds.overflow,[]);
}

async function capturePair(page,forward,url,width){
  const card=page.locator("#barbell");
  const primary=card.locator(".metrics");
  await primary.getByText("$176.00",{exact:true}).waitFor();
  const original=await primary.innerText();
  for(const label of ["$200.00","GLD → Target SMH","$50.00"])assert(original.includes(label),original);
  const state=async()=> (await (await fetch(url+"/api/state")).json()).barbell500;
  const before=await state();
  assert.equal(before.Breaker,"unknown");
  // On weekends, holidays and after the next clock boundary these fixed
  // closes can be stale or misaligned. Never manufacture alignment for a PNG.
  if(before.Status==="aligned"){
    assert.equal(before.NAV,"426.00");
    assert(original.includes("$426.00"),original);
  }else{
    assert.equal(before.NAV,"");
    assert.match(original,/Combined NAV\s+Unavailable/);
  }
  for(const available of [true,false]){
    if(!available)forward.publish(false);
    await checkCompanion(page,available);
    assert.equal(await primary.innerText(),original);
    assert.deepEqual(await state(),before);
    assert.doesNotMatch(await card.locator(".foot").innerText(),/floor hit|dd hit/i);
    await checkOptions(page,true,new Date().toISOString().slice(0,10));
    await checkBench(page,true);
    assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    if(process.argv[3]){
      const {height}=page.viewportSize();
      const name=(available?"populated":"unavailable")+"-"+width+"x"+height+".png";
      await page.screenshot({path:path.join(process.argv[3],name)});
    }
  }
  forward.publish(true);
  await checkCompanion(page,true);
  assert.equal(await primary.innerText(),original);
}

// The tagged Go test supplies the compiled producer's two private fixtures.
// Withdraw only our own temporary copies, leaving source files untouched.
async function captureBarbell(page, paths, requests) {
  const {width,height}=page.viewportSize();
  const card=page.locator("#barbell-forward");
  const fixed=card.locator(".fixed"), inverse=card.locator(".invvol");
  async function check(loaded) {
    const text=await card.innerText();
    for(const label of ["Live $500 Barbell Forward Shadow", "tier3_locked: true", "ROUTE_SHADOW_ONLY", "Owner BTC floor · separate",
        "Fixed","$225 / $225 + $50 reserve","Bounded InvVol","[$150, $300] + $50 reserve"]) assert(text.includes(label),text);
    assert.doesNotMatch(text,/undefined|NaN|Infinity|BTC\/USD|flat|\.json|50\/3/i);
    assert.equal(await card.locator("button, input, form, select, textarea, a, [contenteditable], [onclick], [role=button]").count(),0);
    if(loaded) {
      for(const [book,labels] of [
        [fixed,["$444.94","-11.012%","18.471964%","TRIPPED","Halted"]],
        [inverse,["$464.88","-7.024%","12.438438%","ARMED","Active"]]
      ]) {
        const body=await book.innerText();
        for(const label of [...labels,"NOT_QUALIFIED","90 bars","As of 2025-07-03 UTC"]) assert(body.includes(label),body);
      }
    } else {
      assert.equal(await card.getByText("UNAVAILABLE",{exact:true}).count(),2);
      assert.doesNotMatch(text,/NOT_QUALIFIED|ARMED|TRIPPED|%|bars|\d{4}-\d{2}-\d{2}/);
    }
    const anchor=page.locator(width===1366 ? "#options-clock" : "#bench");
    await anchor.evaluate(el=>window.scrollBy(0,el.getBoundingClientRect().top-(innerWidth===1366 ? 12 : 10)));
    const overflow=await card.evaluate(el=>{
      const bounds=el.getBoundingClientRect();
      if(bounds.top<0 || bounds.bottom>innerHeight || bounds.left<0 || bounds.right>innerWidth ||
         document.documentElement.scrollWidth>innerWidth) return ["viewport"];
      return [el,...el.querySelectorAll("*")].filter(n=>n.scrollWidth>n.clientWidth+1 ||
        n.scrollHeight>n.clientHeight+1).map(n=>n.tagName+" "+n.className);
    });
    assert.deepEqual(overflow,[]);
    const name="barbell-"+(loaded?"populated":"unavailable")+"-"+width+"x"+height+".png";
    await page.screenshot({path:path.join(process.argv[3],name)});
  }
  await check(true);
  for(const name of paths) fs.chmodSync(name,0o644);
  await inverse.getByText("UNAVAILABLE",{exact:true}).waitFor({timeout:15000});
  await check(false);
  fs.chmodSync(paths[0],0o600);
  await fixed.getByText("$444.94",{exact:true}).waitFor({timeout:15000});
  assert.equal(await inverse.getByText("UNAVAILABLE",{exact:true}).count(),1);
  fs.chmodSync(paths[1],0o600);
  await inverse.getByText("$464.88",{exact:true}).waitFor({timeout:15000});
  assert.equal(requests.some(url=>url.endsWith("/events")),width===1366);
  assert(requests.filter(url=>url.endsWith("/api/state")).length>=4);
}

// Add two synthetic leaders to the published aggregate. The VolCap
// badge must follow the center from first to second to third.
function boardFixture(dir) {
  const board=JSON.parse(fs.readFileSync("docs/research/barbell500-unified-trainval-leaderboard.json"));
  const file=path.join(dir,"comparison.json");
  const write=()=>fs.writeFileSync(file,JSON.stringify(board),{mode:0o600});
  const legacy=JSON.stringify(board);
  board.evaluator_sha256="3ee96f0e6651c893f9c8c1c553f45b6d678510c2138942804051e3ae12b8bf9b";
  const grid=fs.readFileSync("docs/research/batch31-120d-plateau-and-btc-var.json");
  const {neighbors,passed_neighbors}=JSON.parse(grid);
  board.plateau={candidate:"barbell500-120d-volcap-invvol",verified:true,neighbors,passed_neighbors,
    source_sha256:createHash("sha256").update(grid).digest("hex")};
  function addFamily(signal,net2x) {
    for(const row of board.rows)for(const score of Object.values(row.venues))score.rank++;
    for(const [i,[variant,allocator]] of [
      ["120d","invvol"],["120d","fixed_25bp"],["lowvol_60","invvol"],["lowvol_60","fixed_25bp"]
    ].entries()){
      const candidate="synthetic-" + variant + "-" + signal + "-" + allocator;
      const rank=i===0?1:board.rows.length+1;
      const venues={};
      for(const venue of board.venue_order){
        const runs={};
        for(const [tier,net] of [["1x","0"],["2x",String(i===0?net2x:20-rank)],["3x","-50/3"]]){
          runs[tier]={net_return_pct:net,max_dd_pct:"20/3",breaker_trips:0,hard:0,peak:0};
        }
        venues[venue]={cost_profile:"batch23_etf_5_5_crypto_25_25_bp",evaluation:"EVALUATED",
          report_sha256:"a".repeat(64),rank,runs};
      }
      board.rows.splice(rank-1,0,{candidate,manifest:candidate+".json",manifest_sha256:"b".repeat(64),
        crypto_variant:signal+"_55_20",etf_variant:"macro6_"+variant,allocator,enforce_breaker:true,venues});
    }
  }
  addFamily("signedvar",110);
  const batch31=JSON.stringify(board);
  addFamily("signedvar_volcap",112);
  write();
  return {file,legacy,batch31,board,write};
}

async function captureBoard(page,fixture) {
  const {width,height}=page.viewportSize();
  const card=page.locator("#leaderboard");
  const rows=card.locator("tbody tr");
  const badge=rows.locator(".badge");
  const fees=card.locator("#board-fees");
  async function capture(state){
    for(const colorScheme of ["light","dark"]){
      await page.emulateMedia({colorScheme});
      assert(await page.evaluate(s=>matchMedia("(prefers-color-scheme: "+s+")").matches,colorScheme));
      await page.evaluate(()=>document.fonts.ready);
      await card.evaluate(el=>window.scrollBy(0,el.getBoundingClientRect().top-12));
      await page.mouse.move(0,0);
      const text=await card.innerText();
      for(const lock of ["NOT_QUALIFIED","Tier 3 locked","ROUTE_SHADOW_ONLY","BTC floor · 0.000207247"])
        assert(text.includes(lock),text);
      assert.doesNotMatch(text,/NaN|undefined|Infinity|50\/3|\.json|sha256/);
      const overflow=await card.evaluate(el=>{
        const r=el.getBoundingClientRect();
        if(r.top<0 || r.left<0 || r.right>innerWidth || document.documentElement.scrollWidth>innerWidth)
          return ["viewport"];
        return [el,...el.querySelectorAll("*")].filter(n=>n.scrollWidth>n.clientWidth+1)
          .map(n=>n.tagName+" "+n.className);
      });
      assert.deepEqual(overflow,[]);
      const indicator=card.locator(".badge");
      assert(await indicator.evaluate(el=>el.getBoundingClientRect().bottom<=innerHeight));
      const name="board-"+state+"-"+width+"x"+height+"-"+colorScheme+".png";
      await page.screenshot({path:path.join(process.argv[3],name)});
    }
  }
  await rows.nth(22).waitFor();
  assert.equal(await rows.count(),23);
  assert.equal(await rows.filter({hasText:"Signed variance + VolCap"}).count(),4);
  assert.match(await rows.first().innerText(),/synthetic-120d-signedvar_volcap-invvol/);
  assert.match(await rows.nth(1).innerText(),/synthetic-120d-signedvar-invvol/);
  assert.equal(await badge.count(),1);
  assert.equal(await badge.textContent(),"Plateau · 26/26 neighbors");
  assert.equal(await badge.locator("..").evaluate(el=>el.firstChild.textContent),fixture.board.plateau.candidate);
  assert.equal(await card.locator("input,a,select,textarea,form,[contenteditable],button").count(),3);
  assert.equal(await fees.locator('[aria-pressed=true]').getAttribute("value"),"2x");
  await capture("populated");
  for(const [tier,net] of [["3x","-16.67%"],["1x","0.00%"],["2x","+112.00%"]]){
    await fees.locator('[value="'+tier+'"]').click();
    assert.equal(await rows.first().locator("td").nth(1).innerText(),net);
    assert.equal(await rows.nth(2).locator(".badge").count(),1);
    assert.equal(await rows.last().locator("strong").first().textContent(),"#23");
  }
  const meta=fixture.board.plateau;
  delete fixture.board.plateau;
  fixture.write();
  await page.reload();
  await rows.nth(22).waitFor();
  assert.equal(await badge.count(),0);
  fs.writeFileSync(fixture.file,fixture.batch31);
  await page.reload();
  await rows.nth(18).waitFor();
  assert.equal(await rows.count(),19);
  assert.equal(await rows.nth(1).locator(".badge").count(),1);
  assert.equal(await rows.filter({hasText:"Signed variance + VolCap"}).count(),0);
  fs.writeFileSync(fixture.file,fixture.legacy);
  await page.reload();
  await rows.nth(14).waitFor();
  assert.equal(await rows.count(),15);
  assert.equal(await badge.count(),0);
  fixture.board.plateau=meta;
  fixture.write();
  await page.reload();
  await badge.waitFor();
  fs.unlinkSync(fixture.file);
  await card.getByText("UNAVAILABLE",{exact:true}).waitFor({timeout:15000});
  assert.equal(await rows.count(),0);
  assert(await fees.isHidden());
  await capture("unavailable");
  fixture.write();
}

async function run() {
  const binary = process.argv[2];
  assert(path.isAbsolute(binary));
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "cobalt-ops-"));
  const leaderboard=process.argv[4]==="--leaderboard" ? boardFixture(dir) : null;
  const barbell=(leaderboard?[]:process.argv.slice(4)).map((src,index)=>{
    const target=path.join(dir,"synthetic-"+index+".json");
    fs.writeFileSync(target,fs.readFileSync(src),{mode:0o600});
    return target;
  });
  assert([0,2].includes(barbell.length));
  const fixture = file => path.join(__dirname, "ops", file);
  const fleet = path.join(dir, "fleet.json");
  const observer = path.join(dir, "observer.json");
  fs.writeFileSync(observer, JSON.stringify({View:{Now:"2024-01-01T00:00:00Z", Samples:0, Gaps:0, State:"expired"}}));
  const replay = JSON.parse(fs.readFileSync(fixture("fleet.export.json")));
  replay.Fleet[0].Legs[0].Realized = "-50/3";
  replay.Fleet[0].Legs[0].Cash = "1000000000000001/3";
  const {folder,today,yesterday,current}=optionsFixture(dir);
  const bench=benchFixture(dir);
  const forward=forwardFixture(dir,yesterday);
  const browser = await chromium.launch({channel:"chrome", chromiumSandbox:true});
  try {
    for (const loaded of (barbell.length || leaderboard ? [true] : [false,true])) {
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
      if(loaded){
        if(leaderboard)env.GELT_COBALT_LEADERBOARD=leaderboard.file;
        env.GELT_COBALT_ETF_FORWARD=forward.primary;
        env.GELT_COBALT_ETF_LOWVOL=forward.companion;
        env.GELT_COBALT_OPTIONS_DIR=folder;
        env.GELT_COBALT_BENCH_SUMMARY=bench;
        if(barbell.length) [env.GELT_COBALT_BARBELL_FORWARD,env.GELT_COBALT_BARBELL_INVVOL]=barbell;
      }
      const child=spawn(binary,["-port",String(port),...args],{cwd:dir,env});
      try {
        for(let i=0;i<60;i++){
          if(child.exitCode!=null)throw Error("console exited");
          try { if((await fetch(url)).ok)break } catch {}
          await delay(100);
        }
        for(const width of [1366,390]){
          fs.writeFileSync(fleet,JSON.stringify(replay));
          const page=await browser.newPage({serviceWorkers:"block",viewport:{width,height:width===390?844:768}});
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
          if(barbell.length || leaderboard){
            if(leaderboard)await captureBoard(page,leaderboard);
            else await captureBarbell(page,barbell,requests);
            console.log({width,requests,errors});
            assert.deepEqual(errors,[]);
            await page.close();
            continue;
          }
          assert.equal(await page.locator("#barbell-forward").getByText("UNAVAILABLE",{exact:true}).count(),2);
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
          await checkBench(page,loaded);
          const label=page.locator("#options-clock .source small");
          assert.equal(await label.textContent(),"Indicative ≠ OPRA");
          assert(await label.evaluate(el=>{
            const range=document.createRange();
            range.selectNodeContents(el);
            return range.getClientRects().length===1;
          }),"indicative label must stay on a single line");
          await checkCompanion(page,loaded);
          if(loaded){
            preview=false;
            fs.writeFileSync(fleet,JSON.stringify(forward.fleet));
            await page.reload();
            await page.waitForFunction(()=>!document.querySelector("#status").textContent.includes("Connecting"));
            await capturePair(page,forward,url,width);
            // Only change the temporary fixture. Desktop refreshes through
            // events and mobile uses the existing polling fallback.
            for(const name of current)fs.renameSync(path.join(folder,name),path.join(dir,name));
            const clock=page.locator("#options-clock");
            await clock.getByText("stale",{exact:true}).waitFor({timeout:15000});
            const stale=await clock.innerText();
            assert(stale.includes(yesterday) && stale.includes("1 capture"),stale);
            assert.doesNotMatch(stale,/CURRENT|1,284/);
            for(const name of current)fs.renameSync(path.join(dir,name),path.join(folder,name));

            // Wait for the options refresh before changing only the summary.
            // This isolates the bench fingerprint from the clock update.
            await clock.getByText("current",{exact:true}).waitFor({timeout:15000});
            fs.chmodSync(bench,0o644);
            const strip=page.locator("#bench");
            await strip.getByText("UNAVAILABLE",{exact:true}).waitFor({timeout:15000});
            await checkBench(page,false);
            // Even the published tag is only a claim. Reuse invented values.
            const original=fs.readFileSync(bench,"utf8");
            fs.writeFileSync(bench,original.replace('"synthetic"','"published"'));
            fs.chmodSync(bench,0o600);
            const label="Operator supplied · unverified";
            await strip.getByText(label,{exact:true}).waitFor({timeout:15000});
            await checkBench(page,true,label);
            fs.writeFileSync(bench,original);
            await strip.getByText("Synthetic fixture",{exact:true}).waitFor({timeout:15000});
            await checkBench(page,true);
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
module.exports={benchFixture,forwardFixture,optionsFixture};
if(require.main===module)run().catch(e=>{console.error(e);process.exitCode=1});
