// Run by asset_tools_test.go with Node. The picture and 3D tools on the Models page
// (web/asset-tools.js): each state's row, what it offers, the room it needs, words that
// can't make tags, the shorter list on On this computer, and the line when one is ready.
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = web("app.js");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const durFrom = app.indexOf("function fmtDur(");
const durTo = app.indexOf("\n}\n", durFrom);
if (!escLine || durFrom < 0 || durTo < 0) throw new Error("app.js has moved: esc or fmtDur isn't where this check looks");
const boxes = {}, toasts = [];
const document = {
  getElementById: (id) => (boxes[id] = boxes[id] || { id, hidden: false, html: "" }),
  addEventListener: () => {},
};
const setHTML = (el, html) => { el.html = html; };
const toast = (m) => toasts.push(m);
const api = async () => ({});
const page = new Function("document", "setHTML", "toast", "api",
  "let S = null;\n" + escLine + "\n" + app.slice(durFrom, durTo + 2) + "\n" + web("asset-tools.js") +
  "\nreturn { setS: (v) => { S = v; }, renderAssetTools, atoolRow };")(document, setHTML, toast, api);

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const has = (html, words, what) => { for (const w of words) check(html.includes(w), `${what}: no ${JSON.stringify(w)} in ${html}`); };

const base = { id: "zimage", name: "Z-Image Turbo pictures", what: "Draws pictures.", size_gb: 34, license: "Apache 2.0." };
const row = (t, compact) => page.atoolRow({ ...base, ...t }, compact);

let h = row({ state: "missing", needs: "mflux and the model (33 GB)", need_gb: 35.3, free_gb: 370.9 });
has(h, ["Not installed · Draws pictures.", "Needs mflux and the model (33 GB).", 'data-atool-install="zimage">Install<', "Takes about 35.3 GB of space here; this Mac has 371 GB free.", "Apache 2.0.", "about 34 GB"], "missing");
check(!h.includes("warn"), "room enough: no warning");
h = row({ state: "missing", needs: "the model (33 GB)", need_gb: 35.3, free_gb: 36 });
check(h.includes('class="atool-room warn"'), "too little room (with 2 GB to spare) is marked");
h = row({ state: "missing", id: "rembg", needs: "the u2net model (176 MB)", need_gb: 0.176, free_gb: 371, size_gb: 0.18 });
has(h, ["Takes about 176 MB of space here", "about 180 MB"], "a small one in MB");
h = row({ state: "missing", needs: "", note: "the model download lacks vae/", need_gb: 2 });
has(h, ["Not ready", "the model download lacks vae/", ">Check again<"], "nothing missing on disk, but its Head says no");

h = row({ state: "running", job: { state: "running", phase: "Downloading Z-Image Turbo's model from Hugging Face", done: 12.3e9, total: 32.9e9, rate: 48e6, secs: 300 } });
has(h, ["Installing", "Downloading Z-Image Turbo&#39;s model from Hugging Face: 12.3 GB of 32.9 GB at 48 MB/s, about", "to go", 'style="width:37%"', 'data-atool-stop="zimage">Stop<'], "downloading");
check(!h.includes("data-atool-install") && !h.includes("Takes about"), "no Install or room line while it runs");
h = row({ state: "running", job: { state: "running", phase: "Installing its Python packages", phase_secs: 75 } });
has(h, ["Installing its Python packages…", "so far."], "a step without bytes, after a while");
check(!h.includes("pull-bar"), "no bar without bytes");
h = row({ state: "running", job: { state: "running", phase: "Getting uv", phase_secs: 3 } });
check(!h.includes("so far"), "no clock in the first seconds");

h = row({ state: "waiting", job: { state: "waiting", after: "Hunyuan3D 3D shapes" } });
has(h, ["Waiting", "Starts when Hunyuan3D 3D shapes is done.", ">Stop<"], "waiting");
h = row({ state: "failed", note: "its Python packages didn't install: <b>pymeshlab</b>", needs: "Python 3.11 and its packages", need_gb: 7 });
has(h, ["Didn&#39;t finish", '<span class="err">its Python packages didn&#39;t install: &lt;b&gt;pymeshlab&lt;/b&gt;</span>', ">Try again<"], "failed");
check(!h.includes("<b>pymeshlab"), "an error can't make tags");
h = row({ state: "stopped", needs: "the model (20 GB)", need_gb: 22, free_gb: 300 });
has(h, ["Stopped", "What it downloaded is kept, and Install goes on from there. Still needs the model (20 GB).", ">Install<"], "stopped");
h = row({ state: "checking" });
has(h, ["led amber", "Checking…"], "just started");
check(!h.includes("<button"), "nothing to press while it's being looked at");
h = row({ state: "allow", note: "Installed. Windows has no sandbox Chimera trusts, so Heads run on this PC only once you allow them: Settings \u2192 Advanced \u2192 Heads \u2192 Run Heads without a sandbox." });
has(h, ["led amber", "Installed: waiting for your OK", "Run Heads without a sandbox", 'data-atool-settings="zimage">Open Settings<'], "installed on a PC, waiting for the OK");
check(!h.includes("data-atool-install"), "nothing to install when it waits for the OK");
h = row({ state: "ready" });
has(h, ['led ice', "<b>Z-Image Turbo pictures</b>", "Ready · Draws pictures."], "ready");
check(!h.includes("<button"), "nothing to press when it's ready");

// The page: all of them in Browse, the ones there or coming in On this computer.
const tools = [
  { ...base, state: "ready" },
  { ...base, id: "hunyuan3d", name: "Hunyuan3D 3D shapes", state: "running", job: { state: "running", phase: "Downloading", done: 1, total: 2 } },
];
page.setS({ asset_tools: tools });
page.renderAssetTools();
check(boxes["asset-tools-wrap"].hidden === false, "the Browse part shows");
check((boxes["asset-tools"].html.match(/class="own atool"/g) || []).length === 2, "both in Browse");
check((boxes["asset-tools-mine"].html.match(/class="own atool"/g) || []).length === 2, "both in On this computer");
check(boxes["asset-tools-mine"].html.includes("Picture and 3D tool · ready"), "On this computer says what a ready one is");
check(toasts.length === 0, "no line yet");
tools[1] = { ...tools[1], state: "ready", job: { state: "done" } };
tools[0] = { ...tools[0], state: "missing", needs: "the model (33 GB)" };
page.setS({ asset_tools: tools });
page.renderAssetTools();
check(toasts.length === 1 && toasts[0] === "Hunyuan3D 3D shapes is installed and ready", `the line when one is done: ${JSON.stringify(toasts)}`);
check((boxes["asset-tools-mine"].html.match(/class="own atool"/g) || []).length === 1, "a missing one isn't on On this computer");
page.setS({ asset_tools: tools.map((t) => ({ ...t, state: "unsupported", note: "These installs are for Macs. On Windows, <ComfyUI>…" })) });
page.renderAssetTools();
check(boxes["asset-tools"].html.startsWith('<p class="fine">These installs are for Macs. On Windows, &lt;ComfyUI&gt;') && !boxes["asset-tools"].html.includes("atool"), "elsewhere: what's needed, no rows");
page.setS({ asset_tools: [] });
page.renderAssetTools();
check(boxes["asset-tools-wrap"].hidden === true, "an older Chimera's state: the part hides");

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
