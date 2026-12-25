//go:build cobalt_pixels

package server

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestCobaltPixels is opt-in. It uses only the synthetic report fixture and a
// loopback server. Keep the temporary PNGs for visual inspection after the run.
func TestCobaltPixels(t *testing.T) {
	dir, err := os.MkdirTemp("", "cobalt-pixels-")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("Inspect screenshots in", dir)
	srv := httptest.NewServer(NewCobaltConsole(cobaltDrillFixture(t)))
	defer srv.Close()
	export := t.TempDir()
	journalFile(t, export, "terminal", journalFixture)
	loaded := httptest.NewServer(journalTerminal(t, export))
	defer loaded.Close()
	unavailable := httptest.NewServer(journalTerminal(t, ""))
	defer unavailable.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "-e", cobaltPixels, srv.URL, dir, loaded.URL, unavailable.URL) // #nosec G204 -- fixed script with test-generated loopback URL and temporary directory.
	cmd.Dir = "../../tests/research-browser"
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Playwright: %v\n%s", err, output)
	}
	t.Log(string(output))
}

const cobaltPixels = `
const assert = require("node:assert/strict");
const {chromium} = require("@playwright/test");
assert.equal(require("@playwright/test/package.json").version,"1.56.1");
const [base, dir, loaded, unavailable] = process.argv.slice(1);
(async()=>{
 const browser = await chromium.launch({channel:"chrome"});
 try {
  for(const [width,height] of [[1366,768],[390,844]]) {
   for (const [state,origin] of [["populated",loaded],["unavailable",unavailable]]) {
    const page=await browser.newPage({viewport:{width,height},deviceScaleFactor:1,serviceWorkers:"block"});
    const errors=[];
    page.on("pageerror",e=>errors.push(e.message));
    page.on("console",m=>{if(["warning","error"].includes(m.type())) errors.push(m.text())});
    await page.route("**/*",route=>{
     const req=route.request(), url=new URL(req.url());
     console.log(state,req.method(),url.pathname);
     if(url.origin!==origin || req.method()!=="GET" || !["/","/cobalt/terminal.js","/cobalt/terminal.css","/cobalt/jetbrains-mono.woff2"].includes(url.pathname)){
      errors.push("Unexpected request");return route.abort();
     }
     return route.continue();
    });
    await page.goto(origin);
    await page.getByRole("link",{name:"Safety & health"}).click();
    await page.mouse.move(0,0);
    const panel=page.locator("#paper-journal");
    await panel.waitFor();
    await page.evaluate(()=>document.fonts.ready);
    const body=await panel.innerText();
    assert.doesNotMatch(body,/private-marker|NaN|undefined|Infinity/);
    if(state==="populated"){
     for(const value of ["98.26%","283","1.74%","CASH","2026-05-09","11:55:43 UTC"]) assert.ok(body.includes(value),body);
    } else {
     assert.match(body,/UNAVAILABLE/);
     assert.doesNotMatch(body,/CASH|[0-9]%/);
    }
    assert.equal(await panel.locator("button,input,form,select,textarea").count(),0);
    assert.ok(await panel.evaluate(p=>document.documentElement.scrollWidth<=innerWidth &&
     p.getBoundingClientRect().bottom<=(innerWidth<850?document.querySelector("nav").getBoundingClientRect().top:innerHeight)));
    await page.screenshot({path:dir+"/journal-"+state+"-"+width+"x"+height+".png"});
    assert.deepEqual(errors,[]);
    await page.close();
   }
   const page=await browser.newPage({viewport:{width,height},deviceScaleFactor:1,serviceWorkers:"block"});
   const errors=[];
   page.on("pageerror",e=>errors.push(e.message));
   page.on("console",m=>{if(["warning","error"].includes(m.type())) errors.push(m.text())});
   await page.route("**/*",route=>{
    const url=new URL(route.request().url());
    if(url.origin!==base || route.request().method()!=="GET"){
     errors.push("Unexpected request");return route.abort();
    }
    console.log(url.pathname);
    return route.continue();
   });
   await page.goto(base);
   await page.waitForSelector("#fleet article a");
   await page.keyboard.press("/");
   await page.keyboard.type("btc-breakout");
   assert.equal(await page.locator("#fleet article:visible").count(),1);
   await page.locator("#fleet article:visible a").click();
   await page.waitForURL(base+"/strategies/btc-breakout");
   assert.ok(await page.locator("body").evaluate(body=>
    document.documentElement.scrollWidth<=innerWidth &&
    !/NaN|undefined|Infinity|50\/3/.test(body.innerText) &&
    body.innerText.includes("-16.666666666666666667") &&
    document.querySelectorAll("svg rect").length===8 &&
    document.querySelectorAll(".matrix b").length===9));
   await page.screenshot({path:dir+"/"+width+"x"+height+".png"});
   await page.keyboard.press("/");
   await page.keyboard.type("sell");
   assert.equal(await page.locator("tbody tr:visible").count(),19);
   assert.deepEqual(errors,[]);
   await page.close();
  }
 } finally {await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
`

// TestCobaltBarbellPixels exercises the standalone binary, including the
// startup environment and refresh paths. Both receipts share synthetic tapes.
func TestCobaltBarbellPixels(t *testing.T) {
	fixed, inverse := newForwardInputs(t).publish(t, 90, 118)
	console := buildCobaltFixtureTool(t, "pkg/server/cobalt_v2_cmd.go")
	dir, err := os.MkdirTemp("", "cobalt-forward-pixels-")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("Inspect screenshots in", dir)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "pkg/server/testdata/cobalt_v2.cjs", console, dir, fixed, inverse) // #nosec G204 -- compiled console and generated receipts.
	cmd.Dir = "../.."
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("forward Playwright: %v\n%s", err, output)
	}
	t.Log(string(output))
}
