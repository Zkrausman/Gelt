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
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "-e", cobaltPixels, srv.URL, dir) // #nosec G204 -- fixed script with test-generated loopback URL and temporary directory.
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
const [base, dir] = process.argv.slice(1);
(async()=>{
 const browser = await chromium.launch({channel:"chrome"});
 try {
  for(const [width,height] of [[1366,768],[390,844]]) {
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
