// asset-tools.js: the picture and 3D tools game assets are made with, on the Models
// page (asset_tools.go): what each still needs, Install and Stop, and how far an install
// is. The full list is at the top of Browse; On this computer lists the ones there or
// on their way. Loaded after app.js, whose helpers it uses (S, api, esc, setHTML, toast,
// fmtDur); renderModels draws it with the rest of the page.

const atoolSeen = {}; // id → the state last drawn, to say when an install has ended

const atoolGB = (n) => {
  const gb = Number(n || 0) / 1e9;
  return gb >= 100 ? `${Math.round(gb)} GB` : gb >= 1 ? `${gb.toFixed(1)} GB` : `${Math.max(1, Math.round(gb * 1000))} MB`; // a tenth of a GB shows a download moving
};
const atoolSize = (gb) => (gb >= 10 ? `${Math.round(gb)} GB` : gb >= 1 ? `${Math.round(gb * 10) / 10} GB` : `${Math.round(gb * 1000)} MB`); // an install's rough size
const atoolRate = (bps) => (bps >= 1e9 ? `${(bps / 1e9).toFixed(1)} GB/s` : bps >= 1e7 ? `${Math.round(bps / 1e6)} MB/s` : bps >= 1e6 ? `${(bps / 1e6).toFixed(1)} MB/s` : `${Math.max(1, Math.round(bps / 1e3))} KB/s`);

function renderAssetTools() {
  const tools = (typeof S !== "undefined" && S && S.asset_tools) || [];
  const wrap = document.getElementById("asset-tools-wrap"), box = document.getElementById("asset-tools");
  if (wrap && box) {
    if (wrap.hidden !== !tools.length) wrap.hidden = !tools.length;
    const why = tools.length && tools.every((t) => t.state === "unsupported") ? tools[0].note : "";
    setHTML(box, why ? `<p class="fine">${esc(why)}</p>` : tools.map((t) => atoolRow(t, false)).join(""));
  }
  const mine = document.getElementById("asset-tools-mine");
  if (mine) setHTML(mine, tools.filter((t) => ["ready", "running", "waiting", "allow"].includes(t.state)).map((t) => atoolRow(t, true)).join(""));
  assetToolsEnded();
}

// assetToolsEnded says when an install has ended, whichever view shows (render in app.js calls it for the others).
function assetToolsEnded() {
  toolPlaces();
  for (const t of (typeof S !== "undefined" && S && S.asset_tools) || []) {
    if (atoolSeen[t.id] === "running" && t.state === "ready" && !(t.job && t.job.state === "stopped")) toast(`${t.name} is installed and ready`); // (an update that's stopped leaves the one there)
    if (atoolSeen[t.id] === "running" && t.state === "allow") toast(`${t.name} is installed: it runs once you allow Heads in Settings`);
    atoolSeen[t.id] = t.state;
  }
}

function atoolRow(t, compact) {
  const j = t.job || {};
  const btn = (attr, words, quiet = true) => `<button type="button" class="btn small${quiet ? " quiet" : ""}" ${attr}="${esc(t.id)}">${words}</button>`;
  const led = { ready: "ice", checking: "amber", allow: "amber", running: "amber pulse", waiting: "amber", failed: "brick" }[t.state] || "off";
  let state = "", line = "", bar = "", act = "";
  switch (t.state) {
    case "ready":
      state = compact ? (["blender", "chrome"].includes(t.id) ? "Ready" : "Picture and 3D tool · ready") : "Ready";
      line = esc(t.note || ""); // Blender's: which one Chimera uses
      if (t.needs) act = btn("data-atool-install", "Update", false); // an older one of Chimera's, which works until then
      break;
    case "checking": // Chimera just started and hasn't looked at its Head yet
      state = "Checking…";
      break;
    case "allow": // installed where Heads can't be sandboxed: one runs only once the person allows it
      state = "Installed: waiting for your OK";
      line = esc(t.note || "");
      act = btn("data-atool-settings", "Open Settings");
      break;
    case "running":
      state = "Installing";
      if (j.total > 0) {
        const pct = Math.min(100, Math.floor((100 * j.done) / j.total));
        const left = j.rate > 0 ? `, about ${fmtDur((j.total - j.done) / j.rate)} to go` : "";
        line = `${esc(j.phase)}: ${atoolGB(j.done)} of ${atoolGB(j.total)}${j.rate > 0 ? ` at ${atoolRate(j.rate)}` : ""}${left}`;
        bar = `<span class="pull-bar"><span style="width:${pct}%"></span></span>`;
      } else {
        line = `${esc(j.phase || "Starting")}…${j.phase_secs >= 20 ? ` ${fmtDur(j.phase_secs)} so far.` : ""}`;
      }
      act = btn("data-atool-stop", "Stop");
      break;
    case "waiting":
      state = "Waiting";
      line = `Starts when ${esc(j.after || "the other install")} is done.`;
      act = btn("data-atool-stop", "Stop");
      break;
    case "failed":
      state = "Didn't finish";
      line = `<span class="err">${esc(t.note || "It stopped with an error.")}</span>`;
      act = btn("data-atool-install", "Try again", false);
      break;
    case "unsupported": // not on this computer (the others may be)
      state = "Not for this computer";
      line = esc(t.note || "");
      break;
    case "stopped":
      state = "Stopped";
      line = `What it downloaded is kept, and Install goes on from there.${t.needs ? ` Still needs ${esc(t.needs)}.` : ""}`;
      act = btn("data-atool-install", "Install", false);
      break;
    default: // with a note beside what it needs, it's here and doesn't do: a browser that doesn't start, a Blender that's too old
      state = t.needs && !t.note ? "Not installed" : "Not ready";
      line = [esc(t.note || ""), t.needs ? `Needs ${esc(t.needs)}.` : ""].filter(Boolean).join(" ");
      act = btn("data-atool-install", t.needs ? "Install" : "Check again", !t.needs);
  }
  if (compact) {
    return `<div class="own atool" data-atool="${esc(t.id)}"><span class="led ${led}"></span><div class="own-main"><b>${esc(t.name)}</b><span class="sub">${esc(state)}</span>${t.state === "ready" && !line ? "" : `<div class="atool-line">${line}</div>${t.state === "ready" ? "" : bar}`}</div><span class="own-size">${t.state === "ready" ? `about ${atoolSize(t.size_gb)}` : ""}</span><span class="own-act">${act}</span></div>`;
  }
  let room = "";
  if (!["ready", "running", "waiting", "unsupported"].includes(t.state) && t.need_gb > 0) {
    const short = t.free_gb > 0 && t.free_gb < t.need_gb + 2; // an install leaves 2 GB free besides
    const has = t.free_gb > 0 ? `; ${esc(t.where || "this computer")} has ${atoolGB(t.free_gb * 1e9)} free` : ""; // 0: not known here
    room = `<div class="atool-room${short ? " warn" : ""}">Takes about ${atoolGB(t.need_gb * 1e9)} of space here${has}.</div>`;
  }
  return `<div class="own atool" data-atool="${esc(t.id)}"><span class="led ${led}"></span><div class="own-main"><b>${esc(t.name)}</b><span class="sub">${esc(state)} · ${esc(t.what)}</span>${line ? `<div class="atool-line">${line}</div>` : ""}${bar}${room}${t.license ? `<div class="atool-fine">${esc(t.license)}</div>` : ""}</div><span class="own-size">about ${atoolSize(t.size_gb)}</span><span class="own-act">${act}</span></div>`;
}

// ---------- from elsewhere on the page ----------

const atoolOf = (id) => ((typeof S !== "undefined" && S && S.asset_tools) || []).find((t) => t.id === id);

// showTool goes to a tool's row, for what can't work without it.
function showTool(id, why) {
  setModelsTab("browse");
  setView("models");
  renderAssetTools();
  const row = document.querySelector(`#asset-tools [data-atool="${id}"]`);
  if (row) row.scrollIntoView({ block: "center" });
  toast(why);
}

// Edit on a 3D model, where there's no Chimera3D yet: the button is there as it would be with one, and leads to its row.
const canGetEdit = () => !document.documentElement.classList.contains("remote") && !!atoolOf("chimera3d") && atoolOf("chimera3d").state !== "unsupported";
function getEdit() {
  const t = atoolOf("chimera3d") || {};
  showTool("chimera3d", t.needs ? `Edit opens Chimera3D Studio, which isn't on ${t.where || "this computer"} yet. Install is on its row here.`
    : "Edit opens Chimera3D Studio, which can't run here yet. Its row here says why.");
}

// toolPlace is a place in someone else's words that need a tool: its Install, how far that is, and nothing once it's there
// (or where there's no such row). The words before it were true when they were written: a browser that's there by now, this
// one or your own, is said. toolPlaces keeps them as the state is.
const toolPlace = (id) => `<span class="atool-here" data-atool-here="${esc(id)}">${toolHere(id)}</span>`;
function toolHere(id) {
  const t = atoolOf(id) || {}, j = t.job || {};
  const size = (String(t.needs || "").match(/\(([\d.]+ [MG]B)/) || [])[1]; // of its download, as its row says it
  const get = (words) => `<button type="button" class="btn small" data-atool-install="${esc(id)}">${words}${size ? ` (${esc(size)})` : ""}</button>`;
  if (id === "chrome" && (t.there || t.state === "ready")) return "There's one now.";
  switch (t.state) {
    case "missing": case "stopped": return t.needs ? get("Get one") : "";
    case "failed": return `<span class="err">${esc(t.note || "It didn't finish.")}</span> ${get("Try again")}`;
    case "waiting": return "Getting one: it starts when the other install is done.";
    case "running": return `Getting one${j.total > 0 ? `: ${atoolGB(j.done)} of ${atoolGB(j.total)}` : "…"}`;
  }
  return "";
}
// noBrowser goes after words that say there's no Chrome here: its Install on a Mac, and on Linux, where Chimera has none
// to give, what to do.
function noBrowser(words = "there's no Chrome (or Chromium, or Edge)") {
  if (!/there's no Chrome \(or Chromium, or Edge\)/.test(words)) return "";
  if (atoolOf("chrome")) return ` ${toolPlace("chrome")}`;
  return S && S.device && (S.device.info || {}).os === "Linux" && !words.includes("google.com/chrome")
    ? ' Install Google Chrome (<a href="https://www.google.com/chrome/" target="_blank" rel="noopener">google.com/chrome</a>), and Chimera uses it.' : "";
}
function toolPlaces() { for (const el of document.querySelectorAll("[data-atool-here]")) setHTML(el, toolHere(el.dataset.atoolHere)); }

document.addEventListener("click", async (e) => {
  const go = e.target && e.target.closest && e.target.closest("[data-atool-settings]");
  if (go) { // Settings → Advanced, where Heads are allowed: the person's own switch, never flipped here
    setView("settings");
    setAdvanced("settings", true);
    const box = document.getElementById("settings-library");
    if (box) box.scrollIntoView({ block: "start" });
    return;
  }
  const b = e.target && e.target.closest && e.target.closest("[data-atool-install],[data-atool-stop]");
  if (!b) return;
  const install = b.hasAttribute("data-atool-install");
  const id = install ? b.dataset.atoolInstall : b.dataset.atoolStop;
  const t = ((S && S.asset_tools) || []).find((x) => x.id === id);
  const has = t && t.free_gb > 0 ? ` (${t.where || "this computer"} has ${atoolGB(t.free_gb * 1e9)} free)` : "";
  if (install && t && t.needs && !confirm(`${t.state === "ready" ? `Update ${t.name}? It gets` : `Install ${t.name}? It adds`} ${t.needs}, about ${atoolGB(t.need_gb * 1e9)} of space in your home folder${has}, downloaded from ${t.from || "the internet"}. You can keep using Chimera meanwhile.`)) return;
  b.disabled = true;
  try {
    await api("POST", `/api/asset-tools/${encodeURIComponent(id)}/${install ? "install" : "stop"}`);
    setTimeout(() => { b.disabled = false; }, 1500); // a try that ended as the one before leaves the row as it is, this button too
  } catch (err) {
    toast(err.message, true);
    b.disabled = false;
  }
});
