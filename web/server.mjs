import http from "node:http";
import https from "node:https";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const ROOT = path.dirname(fileURLToPath(import.meta.url));
const PUBLIC_DIR = path.join(ROOT, "public");
const API_PREFIX = "/api/v1/public/dashboard/";
const DASHBOARD_ROUTES = new Set(["overview","timeseries","verdicts","providers","comparison","analytics","analytics/verdicts","analytics/providers","analytics/comparison","analytics/heatmap","analytics/provider-anomalies"]);
const MIME = new Map([
  [".html","text/html; charset=utf-8"],[".css","text/css; charset=utf-8"],
  [".js","text/javascript; charset=utf-8"],[".svg","image/svg+xml"],
  [".png","image/png"],[".jpg","image/jpeg"],[".ico","image/x-icon"],
  [".json","application/json; charset=utf-8"],[".txt","text/plain; charset=utf-8"]
]);

function headers(res) {
  res.setHeader("X-Content-Type-Options","nosniff");
  res.setHeader("X-Frame-Options","DENY");
  res.setHeader("Referrer-Policy","strict-origin-when-cross-origin");
  res.setHeader("Permissions-Policy","camera=(), microphone=(), geolocation=()");
  res.setHeader("Content-Security-Policy",[
    "default-src 'self'","script-src 'self'","style-src 'self' 'unsafe-inline'",
    "img-src 'self' data:","font-src 'self' data:","connect-src 'self'",
    "object-src 'none'","base-uri 'none'","frame-ancestors 'none'","form-action 'self'"
  ].join("; "));
}
function send(res,status,body,type="text/plain; charset=utf-8") {
  res.writeHead(status,{"Content-Type":type,"Cache-Control":"no-store"});
  res.end(body);
}
function proxy(req,res,upstream) {
  if(req.method!=="GET" && req.method!=="HEAD") return send(res,405,"Method Not Allowed");
  const target=new URL(req.url,upstream);
  const transport=target.protocol==="https:" ? https : http;
  const p=transport.request(target,{
    method:req.method,timeout:6500,
    headers:{accept:req.headers.accept || "application/json","x-forwarded-for":req.socket.remoteAddress || ""}
  },r=>{
    res.writeHead(r.statusCode || 502,r.headers);
    r.pipe(res);
  });
  p.on("timeout",()=>p.destroy(new Error("upstream timeout")));
  p.on("error",()=>{
    if(!res.headersSent) send(res,502,"Dashboard API unavailable");
    else res.destroy();
  });
  p.end();
}

export function createAppServer({publicDir=PUBLIC_DIR,upstream=process.env.GO_API_ORIGIN || "http://127.0.0.1:8080"}={}) {
  const upstreamURL=new URL(upstream);
  if(!["http:","https:"].includes(upstreamURL.protocol)) throw new Error("GO_API_ORIGIN must use http or https");
  return http.createServer((req,res)=>{
    headers(res);
    let url;
    try { url=new URL(req.url || "/", "http://localhost"); }
    catch { return send(res,400,"Bad Request"); }
    if(url.pathname==="/healthz") return send(res,200,JSON.stringify({status:"ok"}),"application/json; charset=utf-8");
    if(url.pathname.startsWith(API_PREFIX)) {
      const endpoint=url.pathname.slice(API_PREFIX.length);
      if(!DASHBOARD_ROUTES.has(endpoint)) return send(res,404,"Not Found");
      return proxy(req,res,upstreamURL);
    }
    if(url.pathname==="/dashboard") {
      res.writeHead(308,{Location:"/dashboard/","Cache-Control":"no-store"}); return res.end();
    }
    let decoded;
    try { decoded=decodeURIComponent(url.pathname); }
    catch { return send(res,400,"Bad Request"); }
    if(req.method!=="GET" && req.method!=="HEAD") return send(res,405,"Method Not Allowed");
    const root=path.resolve(publicDir);
    let relative=decoded==="/" ? "index.html" : decoded.slice(1);
    if(decoded!=="/" && decoded.endsWith("/")) relative=path.join(relative,"index.html");
    const candidate=path.resolve(root,relative);
    if(candidate!==path.join(root,"index.html") && !candidate.startsWith(root+path.sep)) return send(res,404,"Not Found");
    fs.stat(candidate,(err,stat)=>{
      if(err || !stat.isFile()) return send(res,404,"Not Found");
      const type=MIME.get(path.extname(candidate).toLowerCase()) || "application/octet-stream";
      res.writeHead(200,{"Content-Type":type,"Cache-Control":type.startsWith("text/html") ? "no-cache" : "public, max-age=3600"});
      if(req.method==="HEAD") res.end(); else fs.createReadStream(candidate).pipe(res);
    });
  });
}
const main=process.argv[1] && import.meta.url===pathToFileURL(path.resolve(process.argv[1])).href;
if(main) {
  const host=process.env.HOST || "127.0.0.1";
  const port=Number.parseInt(process.env.PORT || "3000",10);
  if(!Number.isInteger(port) || port<1 || port>65535) throw new Error("PORT must be 1..65535");
  const app=createAppServer();
  app.listen(port,host,()=>process.stdout.write("CheckRKNTools web listening on "+host+":"+port+"\n"));
  const stop=()=>app.close(()=>process.exit(0));
  process.on("SIGTERM",stop); process.on("SIGINT",stop);
}
