// Run by asset_tools_test.go with Node. The picture and 3D tools on the Models page
// (web/asset-tools.js): each state's row, what it offers, the room it needs, words that
// can't make tags, the shorter list on On this computer, the line when one is ready, and the
// ways there from elsewhere on the page: Edit on a 3D model, and words that need a tool.
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = web("app.js");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const durFrom = app.indexOf("function fmtDur(");
const durTo = app.indexOf("\n}\n", durFrom);
if (!escLine || durFrom < 0 || durTo < 0) throw new Error("app.js has moved: esc or fmtDur isn't where this check looks");
const editLines = app.split("\n").filter((l) => /^const edit3d(OK|Shown) = /.test(l));
if (editLines.length !== 2) throw new Error("app.js has moved: edit3dOK and edit3dShown aren't where this check looks");
const boxes = {}, toasts = [], went = [], places = [], asked = [], sent = [];
let remote = false, clicked = null, answer = true;
const document = {
  getElementById: (id) => (boxes[id] = boxes[id] || { id, hidden: false, html: "" }),
  addEventListener: (type, fn) => { clicked = fn; },
  querySelectorAll: () => places,
  querySelector: (sel) => ({ scrollIntoView: () => went.push(sel) }),
  documentElement: { classList: { contains: (c) => c === "remote" && remote } },
};
const setHTML = (el, html) => { el.html = html; };
const toast = (m) => toasts.push(m);
const api = async (method, path) => { sent.push(`${method} ${path}`); return {}; };
const setView = (v) => went.push(v), setModelsTab = (t) => went.push(t);
const confirm = (words) => { asked.push(words); return answer; };
const later = [];
const page = new Function("document", "setHTML", "toast", "api", "setView", "setModelsTab", "confirm", "setTimeout",
  "let S = null;\n" + escLine + "\n" + editLines.join("\n") + "\n" + app.slice(durFrom, durTo + 2) + "\n" + web("asset-tools.js") +
  "\nreturn { setS: (v) => { S = v; }, renderAssetTools, atoolRow, edit3dShown, getEdit, toolPlace, noBrowser };")(document, setHTML, toast, api, setView, setModelsTab, confirm, (fn) => later.push(fn));

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const has = (html, words, what) => { for (const w of words) check(html.includes(w), `${what}: no ${JSON.stringify(w)} in ${html}`); };

const base = { id: "zimage", name: "Z-Image Turbo pictures", what: "Draws pictures.", size_gb: 34, license: "Apache 2.0.", where: "this Mac" };
const row = (t, compact) => page.atoolRow({ ...base, ...t }, compact);

let h = row({ state: "missing", needs: "mflux and the model (33 GB)", need_gb: 35.3, free_gb: 370.9 });
has(h, ["Not installed · Draws pictures.", "Needs mflux and the model (33 GB).", 'data-atool-install="zimage">Install<', "Takes about 35.3 GB of space here; this Mac has 371 GB free.", "Apache 2.0.", "about 34 GB"], "missing");
check(!h.includes("warn"), "room enough: no warning");
h = row({ state: "missing", needs: "the model (33 GB)", need_gb: 35.3, free_gb: 36 });
check(h.includes('class="atool-room warn"'), "too little room (with 2 GB to spare) is marked");
h = row({ state: "missing", id: "rembg", needs: "the u2net model (176 MB)", need_gb: 0.176, free_gb: 371, size_gb: 0.18 });
has(h, ["Takes about 176 MB of space here", "about 180 MB"], "a small one in MB");
h = row({ state: "missing", needs: "the model (33 GB)", need_gb: 35.3, free_gb: 0, where: "this PC" });
has(h, ["Takes about 35.3 GB of space here."], "free space not known (a PC Chimera can't ask)");
check(!h.includes("free") && !h.includes("warn"), `no free-space words or warning when it isn't known: ${h}`);
h = row({ state: "missing", needs: "Blender 5.2.5 (346 MB download)", need_gb: 1.6, free_gb: 120, where: "this PC" });
has(h, ["Takes about 1.6 GB of space here; this PC has 120 GB free."], "a PC says so");
h = row({ state: "ready", id: "blender", name: "Blender", size_gb: 1.3, note: "Chimera uses Blender 5.2.2: /Applications/Blender 3.app." });
has(h, ["Ready · Draws pictures.", "Chimera uses Blender 5.2.2: /Applications/Blender 3.app.", "about 1.3 GB"], "a ready Blender says which it is");
h = row({ state: "ready", id: "blender", name: "Blender", size_gb: 1.3, note: "Chimera uses Blender 5.2.2: /Applications/Blender 3.app." }, true);
has(h, ["<b>Blender</b><span class=\"sub\">Ready</span>", "Chimera uses Blender 5.2.2", "about 1.3 GB"], "and on On this computer");
h = row({ state: "ready" }, true);
check(h.includes("Picture and 3D tool · ready") && !h.includes("atool-line"), `a ready tool with nothing to say has no line: ${h}`);
h = row({ state: "unsupported", id: "zimage", note: "These need an NVIDIA graphics card, and Chimera found none on this PC." });
has(h, ["Not for this computer", "These need an NVIDIA graphics card"], "one row unsupported among others");
check(!h.includes("<button") && !h.includes("Takes about"), "nothing to press or room to count for one that can't be here");
h = row({ state: "missing", needs: "", note: "the model download lacks vae/", need_gb: 2 });
has(h, ["Not ready", "the model download lacks vae/", ">Check again<"], "nothing missing on disk, but its Head says no");
h = row({ state: "missing", id: "chrome", needs: "Google's Chrome for Testing 159 (202 MB download)", note: "It didn't start the last time, so Chimera uses your own <Chrome> for now.", need_gb: 0.6, free_gb: 100 });
has(h, ["Not ready · ", "It didn&#39;t start the last time, so Chimera uses your own &lt;Chrome&gt; for now. Needs Google&#39;s Chrome for Testing 159 (202 MB download).", ">Install<", "Takes about 600 MB"], "one that's here and doesn't start says so, and what another takes");

h = row({ state: "running", job: { state: "running", phase: "Downloading Z-Image Turbo's model from Hugging Face", done: 12.3e9, total: 32.9e9, rate: 48e6, secs: 300 } });
has(h, ["Installing", "Downloading Z-Image Turbo&#39;s model from Hugging Face: 12.3 GB of 32.9 GB at 48 MB/s, about", "to go", 'style="width:37%"', 'data-atool-stop="zimage">Stop<'], "downloading");
check(!h.includes("data-atool-install") && !h.includes("Takes about"), "no Install or room line while it runs");
for (const [rate, words] of [[4.2e5, "at 420 KB/s, about"], [2.44e6, "at 2.4 MB/s, about"], [1.3e9, "at 1.3 GB/s, about"]]) {
  has(row({ state: "running", job: { state: "running", phase: "Downloading", done: 1e9, total: 9e9, rate } }), [words], "a slow line's speed isn't 0 MB/s");
}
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
for (const job of [{ state: "running", phase: "Downloading" }, { state: "stopped" }]) { // an update that's stopped: the one that was there still works
  page.setS({ asset_tools: [{ ...tools[1], state: job.state === "running" ? "running" : "ready", needs: "its newer version", job }] });
  page.renderAssetTools();
}
check(toasts.length === 1, `nothing was installed: ${JSON.stringify(toasts)}`);
page.setS({ asset_tools: tools.map((t) => ({ ...t, state: "unsupported", note: "These installs are for Macs. On Windows, <ComfyUI>…" })) });
page.renderAssetTools();
check(boxes["asset-tools"].html.startsWith('<p class="fine">These installs are for Macs. On Windows, &lt;ComfyUI&gt;') && !boxes["asset-tools"].html.includes("atool"), "elsewhere: what's needed, no rows");
page.setS({ asset_tools: [{ ...base, state: "unsupported", note: "These need an NVIDIA graphics card." }, { ...base, id: "blender", name: "Blender", state: "missing", needs: "Blender 5.2.5 (384 MB download)", need_gb: 1.7, free_gb: 0, where: "this PC" }] });
page.renderAssetTools();
check((boxes["asset-tools"].html.match(/class="own atool"/g) || []).length === 2, "a PC with no NVIDIA card still offers Blender: two rows, not the one line");
check(boxes["asset-tools"].html.includes('data-atool-install="blender"') && !boxes["asset-tools"].html.includes('data-atool-install="zimage"'), "Blender can be installed, the GPU tool can't");
page.setS({ asset_tools: [] });
page.renderAssetTools();
check(boxes["asset-tools-wrap"].hidden === true, "an older Chimera's state: the part hides");

// An older one of Chimera's own works until it's brought up to date.
const c3d = { ...base, id: "chimera3d", name: "Chimera3D Studio", what: "Puts Edit on every 3D model.", size_gb: 0.2, from: "GitHub and the Python package index" };
const older = { ...c3d, state: "ready", needs: "its newer version", need_gb: 0.115, free_gb: 75, note: "This Chimera has a newer one." };
h = page.atoolRow(older);
has(h, ["Ready · Puts Edit on every 3D model.", "This Chimera has a newer one.", 'data-atool-install="chimera3d">Update<', 'data-atool="chimera3d"', "led ice"], "an older one");
check(!h.includes("Takes about"), "no room line on one that's there");
has(page.atoolRow(older, true), ["Picture and 3D tool · ready", 'data-atool-install="chimera3d">Update<'], "an older one, on On this computer");
h = page.atoolRow({ ...c3d, state: "ready", note: "Chimera uses your own, in ~/Developer/Chimera3D." });
check(h.includes("Chimera uses your own, in ~/Developer/Chimera3D.") && !h.includes("<button"), `the person's own has nothing to press: ${h}`);

// What Install and Update ask first, and that a no is a no.
const press = async (id) => { const b = { dataset: { atoolInstall: id }, hasAttribute: (a) => a === "data-atool-install", closest: (sel) => (sel.includes("data-atool-install") ? b : null) }; await clicked({ target: b }); return b; };
(async () => {
  page.setS({ asset_tools: [{ ...c3d, state: "missing", needs: "its code and a small Python of its own", need_gb: 0.2, free_gb: 75 }] });
  answer = false;
  await press("chimera3d");
  check(sent.length === 0 && asked[0] === "Install Chimera3D Studio? It adds its code and a small Python of its own, about 200 MB of space in your home folder (this Mac has 75.0 GB free), downloaded from GitHub and the Python package index. You can keep using Chimera meanwhile.", `the question: ${asked[0]}`);
  answer = true;
  await press("chimera3d");
  check(sent[0] === "POST /api/asset-tools/chimera3d/install", `pressed: ${sent}`);
  page.setS({ asset_tools: [{ ...c3d, state: "failed", note: "GitHub can't be reached from this computer now." }] });
  const again = await press("chimera3d");
  check(again.disabled === true, "Try again rests as it's pressed");
  later.forEach((fn) => fn());
  check(again.disabled === false, "and can be pressed again, though the row says what it said");
  page.setS({ asset_tools: [older] });
  await press("chimera3d");
  check(asked[2].startsWith("Update Chimera3D Studio? It gets its newer version, about 115 MB of space"), `the question before an update: ${asked[2]}`);

  // Edit on a 3D model: there with Chimera3D, there as the way to its Install without, and not where it can't be.
  const state = (x, ok) => page.setS({ edit3d: { ok: !!ok }, asset_tools: x ? [x] : [] });
  const missing = { ...c3d, state: "missing", needs: "its code and a small Python of its own" };
  state(older, true);
  check(page.edit3dShown(), "Edit with Chimera3D here");
  state(missing);
  check(page.edit3dShown(), "Edit leads to the Install without it");
  toasts.length = went.length = 0;
  page.getEdit();
  check(went.join(" ") === 'browse models #asset-tools [data-atool="chimera3d"]', `where it leads: ${went}`);
  check(toasts[0] === "Edit opens Chimera3D Studio, which isn't on this Mac yet. Install is on its row here.", `and says: ${toasts}`);
  state({ ...c3d, state: "missing", note: "Chimera3D is in ~/chimera-tools/Chimera3D, but without the Python of its own." });
  toasts.length = 0;
  page.getEdit();
  check(toasts[0] === "Edit opens Chimera3D Studio, which can't run here yet. Its row here says why.", `with one that can't run: ${toasts}`);
  state({ ...c3d, state: "unsupported", note: "Not here." });
  check(!page.edit3dShown(), "no Edit where Chimera3D can't be installed");
  state(null);
  check(!page.edit3dShown(), "no Edit from a Chimera without the row");
  remote = true;
  state(missing);
  check(!page.edit3dShown(), "no Edit on a phone");
  state(older, true);
  check(!page.edit3dShown(), "no Edit on a phone, whatever the Mac has");
  remote = false;

  // A place in someone else's words that need a tool.
  const br = { ...base, id: "chrome", name: "Browser for checking pages", needs: "Google's Chrome for Testing 159 (202 MB download)" };
  const place = { dataset: { atoolHere: "chrome" }, html: "" };
  places.push(place);
  const at = (x) => { page.setS({ asset_tools: x ? [{ ...br, ...x }] : [] }); page.renderAssetTools(); return place.html; };
  check(at({ state: "missing" }) === '<button type="button" class="btn small" data-atool-install="chrome">Get one (202 MB)</button>', `a place where one is missing: ${place.html}`);
  check(page.toolPlace("chrome") === `<span class="atool-here" data-atool-here="chrome">${place.html}</span>`, "drawn as it is from the start");
  check(at({ state: "stopped" }).includes(">Get one (202 MB)<"), "stopped: again");
  check(at({ state: "waiting", job: { state: "waiting" } }) === "Getting one: it starts when the other install is done.", `waiting: ${place.html}`);
  check(at({ state: "running", job: { state: "running", done: 60e6, total: 202e6 } }) === "Getting one: 60 MB of 202 MB", `on its way: ${place.html}`);
  check(at({ state: "running", job: { state: "running" } }) === "Getting one…", `before its bytes are known: ${place.html}`);
  has(at({ state: "failed", note: "Google said <no>" }), ['<span class="err">Google said &lt;no&gt;</span>', ">Try again (202 MB)<"], "it didn't work");
  has(at({ state: "failed", note: "it didn't work here", needs: "Google's Chrome for Testing 159, which is downloaded already" }), [">Try again<"], "failed after its download");
  check(at({ state: "ready", needs: "" }) === "There's one now.", `once it's there: ${place.html}`);
  check(at({ state: "ready", needs: "its newer version (202 MB download)" }) === "There's one now.", "and there's a newer one");
  for (const state of ["missing", "stopped", "failed", "running"]) check(at({ state, there: true, note: "it didn't work here", job: { state } }) === "There's one now.", `with a browser of your own by now, whatever became of this one: ${place.html}`);
  check(at(null) === "", "nothing where there's no such row");
  place.dataset.atoolHere = "chimera3d";
  page.setS({ asset_tools: [{ ...c3d, state: "ready" }] });
  page.renderAssetTools();
  check(place.html === "", "nothing to say of a tool the words before don't speak of");

  // After words that say there's no Chrome here.
  const why = "there's no Chrome (or Chromium, or Edge) on this computer to open pages in", on = (os, tools) => page.setS({ device: { info: { os } }, asset_tools: tools });
  on("macOS", [{ ...br, state: "missing" }]);
  check(page.noBrowser(why) === ` ${page.toolPlace("chrome")}` && page.noBrowser(why).includes(">Get one (202 MB)<"), "a Mac without one gets its Install");
  check(page.noBrowser() === page.noBrowser(why), "where the page itself says so");
  check(page.noBrowser("Chrome couldn't start here (Chrome stopped as it started)") === "", "other words about Chrome get nothing");
  check(page.noBrowser("") === "", "no words, nothing");
  on("macOS", [{ ...br, state: "missing", there: true }]);
  check(page.noBrowser(why).replace(/<[^>]+>/g, "") === " There's one now.", `a Mac that has one by now: ${page.noBrowser(why)}`);
  on("macOS", []);
  check(page.noBrowser(why) === "", "a Mac that Chimera has none for");
  on("Linux", []);
  check(page.noBrowser(why).replace(/<[^>]+>/g, "") === " Install Google Chrome (google.com/chrome), and Chimera uses it." && page.noBrowser(why).includes('href="https://www.google.com/chrome/" target="_blank" rel="noopener"'), `on Linux: ${page.noBrowser(why)}`);
  check(page.noBrowser(`${why} (Google Chrome, from google.com/chrome, does it)`) === "", "said once");
  on("Windows", []);
  check(page.noBrowser(why) === "", "Windows has Edge");

  // Its row.
  h = page.atoolRow({ ...br, state: "ready", what: "Chimera plays the pages." }, true);
  check(h.includes('<span class="sub">Ready</span>'), `it isn't called a picture tool: ${h}`);

  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
})();
