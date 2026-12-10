// CDP screenshot helper for offline layout checks.
// usage: node shot.mjs <width> <height> <outfile> [evalScript]
const [width, height, out, evalScript, extra] = process.argv.slice(2);
const base = "http://127.0.0.1:9333";
// 预览服务端口默认 17399，与 `SKILLM_UI_ADDR` 对齐；换端口时用 SKILLM_PORT 覆盖
const uiPort = process.env.SKILLM_PORT || "17399";

const sleep = ms => new Promise(r => setTimeout(r, ms));
const list = await (await fetch(base + "/json/list")).json();
const page = list.find(t => t.type === "page");
const ws = new WebSocket(page.webSocketDebuggerUrl);

let seq = 0;
const pending = new Map();
ws.addEventListener("message", ev => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) {
    pending.get(m.id)(m.result || m.error);
    pending.delete(m.id);
  }
});
const send = (method, params = {}) =>
  new Promise(res => {
    const id = ++seq;
    pending.set(id, res);
    ws.send(JSON.stringify({ id, method, params }));
  });

await new Promise(r => ws.addEventListener("open", r));
await send("Page.enable");
await send("Emulation.setDeviceMetricsOverride", {
  width: +width, height: +height, deviceScaleFactor: 1, mobile: false,
});
await send("Page.navigate", { url: `http://127.0.0.1:${uiPort}/?v=` + Date.now() + (extra ? "&" + extra : "") });
await sleep(2200);
if (evalScript) {
  const r = await send("Runtime.evaluate", { expression: evalScript, awaitPromise: true, returnByValue: true });
  if (r?.exceptionDetails) console.error("eval error:", JSON.stringify(r.exceptionDetails).slice(0, 300));
  else if (r?.result?.value !== undefined) console.log("eval:", JSON.stringify(r.result.value).slice(0, 200));
  await sleep(900);
}
const shot = await send("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
const fs = await import("node:fs");
fs.writeFileSync(out, Buffer.from(shot.data, "base64"));
console.log("saved", out);
const metrics = await send("Runtime.evaluate", {
  returnByValue: true,
  expression: `JSON.stringify({innerW:innerWidth,innerH:innerHeight,docW:document.documentElement.scrollWidth,docH:document.documentElement.scrollHeight,bodyW:document.body.scrollWidth,scrollX:window.scrollX})`,
});
console.log("metrics:", metrics?.result?.value);
ws.close();
process.exit(0);
