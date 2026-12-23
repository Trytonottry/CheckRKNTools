import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import {once} from "node:events";
import {createAppServer} from "../server.mjs";

async function listen(server) {
  server.listen(0,"127.0.0.1");
  await once(server,"listening");
  return "http://127.0.0.1:"+server.address().port;
}
test("serves website with security headers",async t=>{
  const app=createAppServer(); const base=await listen(app); t.after(()=>app.close());
  const r=await fetch(base+"/");
  assert.equal(r.status,200); assert.match(r.headers.get("content-type"),/text\/html/);
  assert.equal(r.headers.get("x-content-type-options"),"nosniff");
  assert.equal(r.headers.get("x-frame-options"),"DENY");
  assert.match(await r.text(),/CheckRKNTools/);
});
test("serves dashboard assets and analytics UI",async t=>{
  const app=createAppServer(); const base=await listen(app); t.after(()=>app.close());
  const page=await (await fetch(base+"/dashboard/")).text();
  assert.match(page,/Research Dashboard/);
  assert.match(page,/id="language-toggle"/);
  assert.match(page,/id="anomaly-rate"/);
  assert.match(page,/id="providers"/);
  assert.match(page,/id="jobs"/);
  const script=await (await fetch(base+"/dashboard/app.js")).text();
  assert.match(script,/checkrkn-dashboard-language/);
  assert.match(script,/renderAnomalyRate/);
  assert.match(script,/renderProviders/);
});
test("proxies only the public dashboard API",async t=>{
  const upstream=http.createServer((req,res)=>{res.writeHead(200,{"content-type":"application/json"});res.end(JSON.stringify({path:req.url,ip:req.headers["x-forwarded-for"]}));});
  const u=await listen(upstream); const app=createAppServer({upstream:u}); const base=await listen(app);
  t.after(()=>{app.close();upstream.close();});
  const r=await fetch(base+"/api/v1/public/dashboard/timeseries?range=7d");
  assert.deepEqual(await r.json(),{path:"/api/v1/public/dashboard/timeseries?range=7d",ip:"127.0.0.1"});
  assert.equal((await fetch(base+"/api/private/agents")).status,404);
  assert.equal((await fetch(base+"/api/v1/public/dashboard/unknown")).status,404);
});
test("rejects write methods on public dashboard API",async t=>{
  const app=createAppServer(); const base=await listen(app); t.after(()=>app.close());
  assert.equal((await fetch(base+"/api/v1/public/dashboard/overview",{method:"POST"})).status,405);
});
test("health endpoint does not depend on Go backend",async t=>{
  const app=createAppServer({upstream:"http://127.0.0.1:1"}); const base=await listen(app); t.after(()=>app.close());
  assert.deepEqual(await (await fetch(base+"/healthz")).json(),{status:"ok"});
});
