// CDP screenshot with device scale + optional clip.
// usage: node shot2.mjs <w> <h> <out> <dsf> [x,y,cw,ch] [evalScript] [extraQuery]
const [width, height, out, dsf, clipArg, evalScript, extra] = process.argv.slice(2);
const base = "http://127.0.0.1:9333";
const sleep = ms => new Promise(r => setTimeout(r, ms));
const list = await (await fetch(base + "/json/list")).json();
const page = list.find(t => t.type === "page");
const ws = new WebSocket(page.webSocketDebuggerUrl);
let seq = 0; const pending = new Map();
ws.addEventListener("message", ev => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m.result || m.error); pending.delete(m.id); }
});
const send = (method, params = {}) => new Promise(res => { const id = ++seq; pending.set(id, res); ws.send(JSON.stringify({ id, method, params })); });
await new Promise(r => ws.addEventListener("open", r));
await send("Page.enable");
await send("Emulation.setDeviceMetricsOverride", { width:+width, height:+height, deviceScaleFactor:+dsf, mobile:false });
await send("Page.navigate", { url: "http://127.0.0.1:17399/?v=" + Date.now() + (extra ? "&" + extra : "") });
await sleep(2200);
if (evalScript) {
  const r = await send("Runtime.evaluate", { expression: evalScript, awaitPromise: true, returnByValue: true });
  if (r?.exceptionDetails) console.error("eval error:", JSON.stringify(r.exceptionDetails).slice(0,300));
  else if (r?.result?.value !== undefined) console.log("eval:", JSON.stringify(r.result.value).slice(0,400));
  await sleep(800);
}
const params = { format: "png", captureBeyondViewport: false };
if (clipArg) { const [x,y,w,h] = clipArg.split(",").map(Number); params.clip = { x, y, width: w, height: h, scale: 1 }; }
const shot = await send("Page.captureScreenshot", params);
const fs = await import("node:fs");
fs.writeFileSync(out, Buffer.from(shot.data, "base64"));
console.log("saved", out);
ws.close(); process.exit(0);
