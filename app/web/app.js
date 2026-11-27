"use strict";

/* Chimera interface. State streams in from the local app at /api/stream. */

const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

let S = null;            // latest state from the app
let view = "network";

async function api(method, path, body) {
  const r = await fetch(path, {
    method,
    headers: { "X-Chimera": "1", "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let data = null;
  try { data = await r.json(); } catch { /* no body */ }
  if (!r.ok) throw new Error((data && data.error) || `Something went wrong (${r.status}).`);
  return data;
}

// Reads a server-sent event stream from a fetch() response.
async function readSSE(res, onEvent) {
  const reader = res.body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += dec.decode(value, { stream: true });
    let i;
    while ((i = buf.indexOf("\n\n")) >= 0) {
      const chunk = buf.slice(0, i);
      buf = buf.slice(i + 2);
      const data = chunk.split("\n").filter((l) => l.startsWith("data:")).map((l) => l.slice(5).replace(/^ /, "")).join("\n");
      if (data) {
        let ev;
        try { ev = JSON.parse(data); } catch { continue; }
        onEvent(ev);
      }
    }
  }
}

// ---------- small helpers ----------
let toastTimer;
function toast(msg, bad = false) {
  const t = $("#toast");
  t.textContent = msg;
  t.classList.toggle("bad", bad);
  t.classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove("show"), bad ? 6500 : 2400);
}
function setHTML(el, html) {
  if (el._html !== html) { el.innerHTML = html; el._html = html; }
}
const normModel = (s) => { s = String(s || "").trim().toLowerCase(); return s && !s.includes(":") ? s + ":latest" : s; };
const sameOwner = (a, b) => String(a || "").trim().toLowerCase() !== "" && String(a || "").trim().toLowerCase() === String(b || "").trim().toLowerCase();
const canChat = (m) => (m.caps && m.caps.length ? m.caps.includes("completion") : !/embed/i.test(m.name));
// Hydra 1.0, the helper model, only plans long tasks, reviews them and decides when a Head should run:
// it's never offered for chats.
const isHelper = (m) => /^hydra:/.test(normModel(m.name).split("/").pop());
const forChat = (m) => canChat(m) && !isHelper(m);
const fmtGB = (bytes) => { const gb = (bytes || 0) / 1e9; return gb >= 10 ? `${Math.round(gb)} GB` : `${gb.toFixed(1)} GB`; };
const fmtNum = (n) => Number(n || 0).toLocaleString();
const fmtCredits = (n) => { n = Number(n || 0); return Math.abs(n) >= 100 ? n.toFixed(1) : n.toFixed(2); };
const plural = (n, one, many) => `${n} ${n === 1 ? one : many || one + "s"}`;
const gb = (v) => { v = Number(v || 0); return v >= 10 ? `${Math.round(v)} GB` : `${v.toFixed(1)} GB`; };
const ctxWord = (n) => (n >= 1024 ? `${Math.round(n / 1024)}K` : String(n || 0));
const FIT = {
  comfortable: { word: "Fits well", led: "ice" },
  tight: { word: "Tight fit", led: "amber" },
  too_big: { word: "Too big", led: "brick" },
  unsupported: { word: "Not on this computer", led: "off" },
  unknown: { word: "Checking…", led: "off" },
};
const fitOf = (f) => FIT[f] || FIT.unknown;
function listWords(items) {
  items = items.filter(Boolean);
  if (items.length <= 1) return items.join("");
  return items.slice(0, -1).join(", ") + " and " + items[items.length - 1];
}
const STAR = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2.6l2.9 6.1 6.7.8-4.9 4.6 1.3 6.6L12 17.4l-5.9 3.3 1.3-6.6-4.9-4.6 6.7-.8z"/></svg>';
function agoSec(sec) {
  if (sec < 60) return "just now";
  if (sec < 3600) return `${Math.floor(sec / 60)}m ago`;
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ago`;
  return `${Math.floor(sec / 86400)}d ago`;
}
const ago = (iso) => agoSec(Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000));
// "fx's M3 Ultra", or just "M3 Ultra" when it's one of yours.
const deviceLabel = (device, owner) => (owner && S && !sameOwner(owner, S.device.owner) ? `${owner}'s ${device}` : device);

function hwLine(info) {
  if (!info || !info.os) return null;
  const ram = info.ram_gb ? `${Math.round(info.ram_gb)} GB` : "";
  const gpu = (info.gpus || [])[0];
  if (info.os === "macOS") {
    return { main: info.chip || "Mac", sub: [ram && `${ram} unified memory`, gpu && gpu.name && gpu.name !== info.chip ? gpu.name : ""].filter(Boolean).join(", ") };
  }
  if (gpu && gpu.name) {
    const name = gpu.name.replace(/^NVIDIA GeForce /, "").replace(/^NVIDIA /, "").replace(/^AMD Radeon\(TM\) /, "Radeon ").replace(/^AMD /, "");
    return { main: name, sub: [gpu.vram_gb ? `${Math.round(gpu.vram_gb)} GB VRAM` : "", ram && `${ram} RAM`].filter(Boolean).join(", ") };
  }
  return { main: info.chip || info.os, sub: ram ? `${ram} RAM` : "" };
}

// ---------- views ----------
function setView(v) {
  view = v;
  $$(".mode").forEach((b) => (b.dataset.view === v ? b.setAttribute("aria-current", "page") : b.removeAttribute("aria-current")));
  $$(".view").forEach((s) => (s.hidden = s.id !== `view-${v}`));
  try { localStorage.setItem("chimera.view", v); } catch { /* private mode */ }
  if (v === "chat") enterChat();
  if (v === "library") loadLibrary();
  if (v === "models" && S) renderModels();
  drivePoll(v === "models");
}

// ---------- state stream ----------
let missed = 0;
function connectStream() {
  const es = new EventSource("/api/stream");
  es.addEventListener("state", (e) => {
    missed = 0;
    $("#gone").hidden = true;
    S = JSON.parse(e.data);
    render();
  });
  es.onerror = () => {
    missed++;
    if (missed >= 2) $("#gone").hidden = false;
  };
}

function render() {
  if (!S) return;
  renderBar();
  renderDeck();
  renderRack();
  renderHelp();
  renderMine();
  renderModels();
  renderActivity();
  renderSettings();
  renderSetupGate();
  refreshPickers();
  libraryStatsChanged();
  paintDownloads();
  if (drv.view) renderDrives();
}

function renderBar() {
  const n = S.network;
  let led = "led off", name = "Not in a network";
  if (n.joined) {
    name = n.name || "Network";
    led = n.ok ? "led ice" : "led brick";
    if (!n.ok) name += ", can't reach the hub";
  } else if (S.hosting.enabled) {
    name = S.hosting.name || "Your network";
  }
  $("#bar-led").className = led;
  $("#bar-net-name").textContent = name;
  $("#bar-net").title = n.error || name;
  $("#bar-credits").hidden = !(n.joined && n.ok);
  $("#bar-credit-num").textContent = fmtCredits(n.balance);
}

// ---------- the deck: connect / disconnect ----------
function lendState() {
  const L = S.lending;
  if (L.state === "connected" && L.running.length) return "busy";
  return L.state;
}

function renderDeck() {
  const L = S.lending, st = lendState(), sw = $("#switch");
  sw.dataset.state = st;
  const net = S.network.name || "the network";
  $("#state-word").textContent = {
    disconnected: "Disconnected", connecting: "Connecting…", connected: "Connected",
    busy: "Connected", draining: "Finishing up", paused: "Paused",
  }[st] || "Disconnected";

  let line = "", err = false;
  if (st === "disconnected") {
    if (L.error) { line = L.error; err = true; }
    else if (!S.network.joined) line = "Your GPU is all yours. Host or join a network to start lending.";
    else line = `Your GPU is all yours. Connect to lend it to ${net}.`;
  } else if (st === "connecting") {
    line = S.ollama.status === "starting" ? "Opening Ollama…" : "Getting your models ready…";
  } else if (st === "connected") {
    line = `Lending ${plural(L.shared, "model")} to ${net}. Keep using this computer for lighter things.`;
  } else if (st === "busy") {
    line = `Lending ${plural(L.shared, "model")} to ${net}, and working on a step right now.`;
  } else if (st === "draining") {
    line = `Finishing ${L.running.length === 1 ? "the current step" : plural(L.running.length, "step")}, then disconnecting.`;
  } else if (st === "paused") {
    line = L.reason || "Paused.";
  }
  const el = $("#state-line");
  el.textContent = line;
  el.classList.toggle("error", err);

  const b = $("#btn-connect");
  b.disabled = st === "connecting";
  if (st === "disconnected") { b.textContent = "Connect"; b.className = "btn primary"; }
  else if (st === "connecting") { b.textContent = "Connecting…"; b.className = "btn"; }
  else if (st === "draining") { b.textContent = "Keep lending"; b.className = "btn"; }
  else { b.textContent = "Disconnect"; b.className = "btn"; }
  $("#btn-stop-now").hidden = st !== "draining";
  sw.disabled = st === "connecting";
  sw.setAttribute("aria-label", st === "disconnected" ? "Connect" : st === "draining" ? "Keep lending" : "Disconnect");

  setHTML($("#running"), L.running.map((r) => {
    const what = r.purpose ? `${esc(r.purpose)} for <strong>${esc(r.requester)}</strong>` : `Running a step for <strong>${esc(r.requester)}</strong>`;
    const toks = r.tokens ? `, ${fmtNum(r.tokens)} tokens so far` : "";
    return `<li><span class="led ice pulse"></span><span>${what} on ${esc(r.model)}${toks}</span></li>`;
  }).join(""));
  renderOllama();
}

function renderOllama() {
  const o = S.ollama;
  let status = "", sub = "", buttons = "";
  switch (o.status) {
    case "running":
      status = `<span class="led ice"></span><span>Running, version ${esc(o.version || "?")}</span>`;
      sub = o.models.length ? `${plural(o.models.length, "model")} downloaded` : "No models downloaded yet";
      break;
    case "starting":
      status = `<span class="led amber pulse"></span><span>Opening Ollama…</span>`;
      break;
    case "stopped":
      status = `<span class="led brick"></span><span>Not running</span>`;
      sub = "Chimera needs Ollama to lend your GPU.";
      buttons = `<button class="btn primary small" data-act="open-ollama">Open Ollama</button>`;
      break;
    case "missing":
      status = `<span class="led brick"></span><span>Not installed</span>`;
      sub = "Install Ollama, open it once, then come back.";
      buttons = `<a class="btn small" href="https://ollama.com/download" target="_blank" rel="noopener">Get Ollama</a>`;
      break;
    default:
      status = `<span class="led off"></span><span>Checking…</span>`;
  }
  setHTML($("#ollama-status"), `<p class="ollama-status">${status}</p>` + (sub ? `<p class="ollama-sub">${esc(sub)}</p>` : ""));
  setHTML($("#ollama-actions"), buttons);
}

async function toggleLending() {
  if (!S) return;
  const st = lendState();
  if (st === "connecting") return;
  if (st === "disconnected") {
    if (!S.network.joined) { openSetup("first"); return; }
    try { await api("POST", "/api/connect"); } catch (e) { toast(e.message, true); }
    return;
  }
  if (st === "draining") {
    try { await api("POST", "/api/connect"); } catch (e) { toast(e.message, true); }
    return;
  }
  if (S.lending.running.length) { openDisconnectDialog(); return; }
  try { await api("POST", "/api/disconnect", { mode: "finish" }); } catch (e) { toast(e.message, true); }
}

function openDisconnectDialog() {
  const r = S.lending.running;
  $("#dd-title").textContent = r.length === 1 ? "A step is still running" : `${r.length} steps are still running`;
  $("#dd-text").textContent = r.length === 1
    ? `Your GPU is writing a reply for ${r[0].requester} with ${r[0].model}.`
    : `Your GPU is working for ${[...new Set(r.map((x) => x.requester))].join(" and ")}.`;
  $("#dd-finish").textContent = r.length === 1 ? "Finish it, then disconnect" : "Finish them, then disconnect";
  $("#dlg-disconnect").hidden = false;
  $("#dd-finish").focus();
}

// ---------- rack of devices ----------
function deviceStatus(d) {
  if (!d.online) return { led: "brick", text: d.last_seen_sec < 0 ? "Never connected" : `Offline, ${agoSec(d.last_seen_sec)}`, cls: "brick", off: true };
  if (!d.ollama_ok) return { led: "amber", text: "Ollama off", cls: "amber" };
  if (d.draining) return { led: "amber pulse", text: "Finishing up", cls: "amber" };
  if (d.lending && d.busy > 0) return { led: "ice pulse", text: d.slots > 1 ? `Busy, ${d.busy} of ${d.slots}` : "Running a step", cls: "ice" };
  if (d.lending) return { led: "ice", text: "Lending", cls: "ice" };
  return { led: "off", text: "Not lending", cls: "" };
}

function unitHTML(d) {
  const s = deviceStatus(d), me = d.id === S.device.id, hw = hwLine(d.info);
  const models = (d.models || []).filter(canChat);
  const chips = models.slice(0, 4).map((m) =>
    `<span class="chip" title="${esc(m.name)}: ${esc(m.param_size)} ${esc(m.quant)}${m.loaded ? ", loaded in memory" : ""}">${m.loaded ? '<span class="dot"></span>' : ""}${esc(m.name)}<em>${fmtGB(m.size)}</em></span>`).join("");
  const more = models.length > 4 ? `<span class="chip more">${models.length - 4} more</span>` : "";
  let slots = "";
  if (d.online) slots = chips + more || `<span class="chip more">No models shared</span>`;
  return `<div class="unit${s.off ? " offline" : ""}">
    <span class="led ${s.led}"></span>
    <div class="who"><div class="name" title="${esc(d.name)}">${esc(d.name)}</div><div class="owner">${me ? '<span class="you">This computer</span>, ' : ""}${esc(d.owner)}</div></div>
    <div class="hw">${hw ? `<b title="${esc(hw.main)}">${esc(hw.main)}</b>${esc(hw.sub)}` : ""}${bestForLine(d)}</div>
    <div class="slots">${slots}</div>
    <div class="status ${s.cls}">${esc(s.text)}${d.app_version && S.version && d.app_version !== S.version ? `<span class="ver" title="Everyone should run the same Chimera version">Chimera ${esc(d.app_version)}</span>` : ""}</div>
  </div>`;
}

function bestForLine(d) {
  const best = (d.online && d.profile && d.profile.best_for) || [];
  if (!best.length) return "";
  return `<span class="bestfor" title="${esc("Best for " + listWords(best.map((b) => b.toLowerCase())))}">Best for ${esc(listWords(best.slice(0, 3).map((b) => b.toLowerCase())))}</span>`;
}

function renderRack() {
  const n = S.network;
  $("#rack-title").textContent = n.joined ? (n.name || "Network") : "Network";
  renderInvite();
  const rack = $("#rack");
  if (!n.joined) {
    $("#rack-note").textContent = "";
    setHTML(rack, `<div class="empty"><p>You're not in a network yet. Host one on this computer, or join a friend's with their address and invite code.</p>
      <div class="btns"><button class="btn primary" data-act="host">Host a network</button><button class="btn" data-act="join">Join a network</button></div></div>`);
    return;
  }
  if (!n.ok && !n.devices.length) {
    $("#rack-note").textContent = "";
    setHTML(rack, `<div class="empty"><p>${esc(n.error || "Can't reach the hub right now.")}</p><div class="btns"><button class="btn" data-act="join">Join a different network</button></div></div>`);
    return;
  }
  const online = n.devices.filter((d) => d.online).length;
  const lending = n.devices.filter((d) => d.lending).length;
  $("#rack-note").textContent = `${online} online, ${lending} lending${n.queue ? `, ${n.queue} waiting` : ""}${n.ok ? "" : ", hub unreachable"}`;
  const ordered = [...n.devices].sort((a, b) => (b.id === S.device.id) - (a.id === S.device.id));
  let html = ordered.map(unitHTML).join("");
  if (n.devices.length <= 1) {
    html += `<p class="fine">${S.hosting.enabled ? "Only you so far. Send a friend the address and invite code above." : "Only you so far."}</p>`;
  }
  setHTML(rack, html);
}

function renderInvite() {
  const h = S.hosting, box = $("#invite");
  if (!h.enabled) { box.hidden = true; return; }
  box.hidden = false;
  const addrs = (h.addresses || []).map((a) =>
    `<button class="copy" data-copy="${esc(a.ip)}:${h.port}" title="Copy">${esc(a.ip)}:${h.port} <small>${esc(a.label)}</small></button>`).join("")
    || `<span class="fine">No network address found. Check your Wi-Fi.</span>`;
  setHTML(box, `<span class="k">Address</span><div class="v">${addrs}</div>
    <span class="k">Invite code</span><div class="v"><button class="copy code" data-copy="${esc(h.invite)}" title="Copy">${esc(h.invite)}</button><span class="fine">Friends choose Join a network in their Chimera and enter these.</span></div>`);
}

// ---------- help wanted ----------
function renderHelp() {
  const box = $("#help"), items = (S.network.joined && S.help) || [];
  if (!items.length) { box.hidden = true; setHTML(box, ""); return; }
  box.hidden = false;
  const limit = S.settings.max_model_gb;
  setHTML(box, `<div class="section-head"><h2 class="section-title">Help wanted</h2><span class="section-note">What the network waited for in the last hour</span></div>` +
    items.map((h, i) => {
      let btn = "";
      if (h.action === "connect") btn = `<button class="btn small primary" data-help="${i}">Connect</button>`;
      else if (h.action === "share") {
        const m = S.ollama.models.find((x) => normModel(x.name) === normModel(h.model));
        btn = m && limit > 0 && m.size / 1e9 > limit
          ? `<button class="btn small" data-goto="settings">Raise limit</button>`
          : `<button class="btn small" data-help="${i}">Share it</button>`;
      } else if (h.action === "download") btn = downloadButton(h.model);
      return `<div class="help-item"><span class="led amber"></span><div><b>${esc(h.title)}</b><p>${esc(h.detail)}</p></div>${btn}</div>`;
    }).join(""));
}

async function doHelp(i) {
  const h = (S.help || [])[i];
  if (!h) return;
  if (h.action === "connect") toggleLending();
  else if (h.action === "share") setShared(h.model, true);
  else if (h.action === "download") queuePull(h.model);
}

// ---------- this computer ----------
function renderMine() {
  const o = S.ollama, set = S.settings, hw = hwLine(S.device.info), p = S.profile;
  $("#mine-hw").textContent = hw ? `${S.device.name}: ${hw.main}${hw.sub ? ", " + hw.sub : ""}` : S.device.name;
  const box = $("#mine-models");
  if (o.status !== "running") {
    $("#mine-note").textContent = "";
    setHTML(box, `<p class="blank">Your models show up here once Ollama is running.</p>`);
    return;
  }
  if (!o.models.length) {
    $("#mine-note").textContent = "";
    setHTML(box, `<p class="blank">No models yet. Models has picks that fit this computer.</p>`);
    return;
  }
  const unshared = new Set((set.unshared || []).map(normModel));
  let lent = 0;
  const html = o.models.map((m) => {
    const overLimit = set.max_model_gb > 0 && m.size / 1e9 > set.max_model_gb;
    const chatty = canChat(m);
    const tooBig = chatty && m.fits === "too_big";
    const on = chatty && !overLimit && !tooBig && !unshared.has(normModel(m.name));
    if (on) lent++;
    const caps = (m.caps || []).filter((c) => c !== "completion" && c !== "tools");
    const meta = [m.param_size, fmtGB(m.size), chatty && m.ctx_max ? `up to ${ctxWord(m.ctx_max)} context` : "", caps.join(", ")].filter(Boolean).join(", ");
    const fit = chatty && m.fits === "tight" ? ` <span class="fitnote tight" title="Close to this computer's memory limit">Tight fit</span>` : "";
    let right;
    if (!chatty) right = `<span class="why muted">Not a chat model</span>`;
    else if (tooBig) right = `<span class="why" title="It would spill out of GPU memory, run slowly and time out">Too big to lend</span>`;
    else if (overLimit) right = `<span class="why">Over your ${set.max_model_gb} GB limit</span>`;
    else right = `<label><input type="checkbox" data-share="${esc(m.name)}" ${on ? "checked" : ""}><span>${on ? "Shared" : "Not shared"}</span></label>`;
    return `<div class="model${on ? "" : " off"}"><div><div class="mname"><span>${esc(m.name)}</span>${m.loaded ? '<span class="loaded">in memory</span>' : ""}${fit}</div><div class="mmeta">${esc(meta)}</div></div>${right}</div>`;
  }).join("");
  $("#mine-note").textContent = `${lent} of ${o.models.length} shared when you connect`;
  setHTML(box, html);
}

async function setShared(model, on) {
  const cur = (S.settings.unshared || []).filter((m) => normModel(m) !== normModel(model));
  if (!on) cur.push(model);
  try { await api("POST", "/api/settings", { unshared: cur }); }
  catch (e) { toast(e.message, true); }
}

// ---------- downloads ----------
// One download at a time; buttons anywhere can queue more.
const dl = { queue: [], active: null, progress: {} };

function queuePull(tag) {
  tag = String(tag || "").trim();
  if (!tag) return;
  const k = normModel(tag);
  if (dl.active && normModel(dl.active) === k) return;
  if (dl.queue.some((t) => normModel(t) === k)) return;
  if (!S || S.ollama.status !== "running") { toast("Start Ollama first, then download.", true); return; }
  dl.queue.push(tag);
  dl.progress[k] = { pct: 0, text: "Waiting…" };
  if (S) render();
  runPulls();
}

async function runPulls() {
  if (dl.active || !dl.queue.length) return;
  const tag = dl.queue.shift(), k = normModel(tag);
  dl.active = tag;
  dl.progress[k] = { pct: 0, text: "Starting…" };
  render();
  let failed = null, last = 0;
  try {
    const res = await fetch("/api/ollama/pull", { method: "POST", headers: { "X-Chimera": "1", "Content-Type": "application/json" }, body: JSON.stringify({ model: tag }) });
    if (!res.ok) { const j = await res.json().catch(() => ({})); throw new Error(j.error || "Download failed."); }
    await readSSE(res, (ev) => {
      if (ev.type === "progress") {
        const pct = ev.total ? Math.floor((ev.completed / ev.total) * 100) : 0;
        dl.progress[k] = { pct, text: ev.total ? `${pct}% of ${fmtGB(ev.total)}` : ev.status };
        if (Date.now() - last > 150) { last = Date.now(); paintDownloads(); }
      } else if (ev.type === "error") failed = ev.error;
    });
    if (failed) throw new Error(failed);
    toast(`Downloaded ${tag}`);
    if (normModel($("#pull-name").value) === k) $("#pull-name").value = "";
  } catch (e) {
    toast(`${tag}: ${e.message}`, true);
  } finally {
    delete dl.progress[k];
    dl.active = null;
    if (S) render();
    runPulls();
  }
}

// Progress is painted in place (paintDownloads) so lists don't re-render, and
// their buttons don't move under the pointer, on every progress tick.
function downloadButton(tag, label = "Download") {
  const p = dl.progress[normModel(tag)];
  if (p) return `<span class="dl" data-dl="${esc(normModel(tag))}"><span class="dl-text"></span><span class="pull-bar"><span></span></span></span>`;
  const off = !S || S.ollama.status !== "running";
  return `<button class="btn small" data-pull="${esc(tag)}" ${off ? 'disabled title="Ollama isn\'t running"' : ""}>${esc(label)}</button>`;
}

function paintDownloads() {
  $$("[data-dl]").forEach((el) => {
    const p = dl.progress[el.dataset.dl];
    if (!p) return;
    const t = $(".dl-text", el), bar = $(".pull-bar span", el);
    if (t.textContent !== p.text) t.textContent = p.text;
    bar.style.width = `${p.pct}%`;
  });
}

// ---------- models tab ----------
function renderModels() {
  renderFitPanel();
  renderPicks();
  renderCatalog();
  renderInstalled();
  renderTools();
  $("#pull-btn").disabled = S.ollama.status !== "running";
}

function renderFitPanel() {
  const p = S.profile, info = S.device.info || {}, box = $("#fit-panel");
  if (!info.os || !p.usable_gb) { setHTML(box, `<p class="blank">Checking this computer…</p>`); return; }
  const ram = Math.round(info.ram_gb || 0), gpu = (info.gpus || [])[0] || {};
  let where;
  if (info.os === "macOS") where = `${info.chip || "This Mac"} with ${ram} GB of unified memory.`;
  else if (p.accel === "CPU only") where = `No graphics card found, so models run on the processor using ${ram} GB of RAM. Small models only.`;
  else where = `${(gpu.name || "Graphics card").replace(/^NVIDIA GeForce /, "")} with ${Math.round(gpu.vram_gb || 0)} GB of video memory.`;
  const sub = `${where} Models that need up to ${gb(p.comfort_gb)} (with an 8K context) run with room to spare. Past ${gb(p.max_gb)} they spill onto the CPU, slow down and time out.`;
  const best = (p.best_for || []).map((b) => b.toLowerCase());
  const usable = p.usable_gb, pos = (v) => Math.max(0, Math.min(100, (v / usable) * 100));
  const comfortPct = pos(p.comfort_gb), maxPct = pos(p.max_gb);
  const models = S.ollama.models.filter((m) => canChat(m) && m.need_gb).sort((a, b) => a.need_gb - b.need_gb);
  const notches = models.map((m) => `<span class="notch ${esc(m.fits)}" style="left:${pos(m.need_gb)}%" title="${esc(m.name)}: needs about ${gb(m.need_gb)}, ${fitOf(m.fits).word.toLowerCase()}"></span>`).join("");
  // Labels go in up to three lanes so neighbours don't overlap.
  const lanes = [-99, -99, -99];
  const labels = models.map((m) => {
    const x = pos(m.need_gb);
    const lane = lanes.findIndex((end) => x - end > 22);
    if (lane < 0) return "";
    lanes[lane] = x;
    const edge = x < 10 ? " edge-l" : x > 90 ? " edge-r" : "";
    return `<span class="l${lane}${edge}" style="left:${x}%"><b>${esc(m.name)}</b> ${gb(m.need_gb)}</span>`;
  }).join("");
  const limit = S.settings.max_model_gb > 0 ? `<span class="limit" style="left:${pos(S.settings.max_model_gb)}%" title="Your lending limit: ${gb(S.settings.max_model_gb)}"></span>` : "";
  setHTML(box, `<div class="fit-text">
      <h2 class="fit-title">${gb(usable)}<small>for models</small></h2>
      <p class="fit-sub">${esc(sub)}</p>
      ${best.length ? `<p class="fit-best">Best for ${esc(listWords(best))}.</p>` : ""}
    </div>
    <div class="gauge">
      <div class="gauge-track">
        <span class="zone comfort" style="width:${comfortPct}%"></span>
        <span class="zone tight" style="left:${comfortPct}%;width:${maxPct - comfortPct}%"></span>
        <span class="zone over" style="width:${100 - maxPct}%"></span>
        ${limit}${notches}
      </div>
      <div class="gauge-labels">${labels || `<span class="edge-l" style="left:0">No chat models installed yet</span>`}</div>
      <div class="gauge-scale"><span>0</span><span>${gb(usable)}</span></div>
      <div class="gauge-key"><span><i class="comfort"></i>Room to spare</span><span><i class="tight"></i>Tight: works, but slows the computer</span><span><i class="over"></i>Spills onto the CPU</span>${limit ? '<span><i class="limit"></i>Your lending limit</span>' : ""}</div>
    </div>`);
}

// Hydra 1.0 comes from the network's host, not from ollama.com: the host hands out its own copy.
function helperPick() {
  const h = S.helper;
  if (!h) return "";
  const what = "Plans long tasks, reviews their results and decides when a Head should run. Every computer can run it, so long tasks don't wait for the biggest model.";
  const off = S.ollama.status !== "running";
  let act;
  if (h.installed) act = `<span class="have" title="${h.sharing ? "The computers in your network can get it from this one" : ""}"><span class="led ice"></span>${h.sharing ? "Installed, shared" : "Installed"}</span>`;
  else if (dl.progress.helper) act = `<span class="dl" data-dl="helper"><span class="dl-text"></span><span class="pull-bar"><span></span></span></span>`;
  else if (h.installing) act = `<span class="fine" title="Started from another window, or before this page was reloaded">Getting it from the host…</span>`;
  else if (h.offered) act = `<button class="btn small" data-act="get-helper" title="Copies it from your network's host${h.size_gb ? ` (${gb(h.size_gb)})` : ""}" ${off ? "disabled" : ""}>Get from host</button>`;
  else act = `<span class="fine" title="Its host needs Chimera ${esc(S.version)} and Hydra 1.0 in its Ollama">${S.network.joined ? "Host doesn't have it" : "Join a network"}</span>`;
  const where = h.devices && h.devices.length ? ` On ${h.devices.length === 1 ? h.devices[0] : h.devices.length + " computers"} now.` : "";
  return `<div class="pick"><span class="role">Helper</span><span class="pname" title="${esc(what + where)}">Hydra 1.0<em>${esc(h.model)}</em></span><span class="psize">${h.size_gb ? gb(h.size_gb) : ""}</span><span class="pact">${act}</span></div>`;
}

async function getHelper() {
  if (dl.progress.helper || (S.helper && S.helper.installing)) return;
  dl.progress.helper = { pct: 0, text: "Starting…" };
  render();
  let failed = null, last = 0;
  try {
    const res = await fetch("/api/helper/install", { method: "POST", headers: { "X-Chimera": "1" } });
    if (!res.ok) { const j = await res.json().catch(() => ({})); throw new Error(j.error || "Couldn't get it."); }
    await readSSE(res, (ev) => {
      if (ev.type === "progress") {
        const pct = ev.total ? Math.floor((ev.completed / ev.total) * 100) : 0;
        dl.progress.helper = { pct, text: ev.total && ev.completed < ev.total ? `${pct}% of ${fmtGB(ev.total)}` : ev.status };
        if (Date.now() - last > 150) { last = Date.now(); paintDownloads(); }
      } else if (ev.type === "error") failed = ev.error;
    });
    if (failed) throw new Error(failed);
    toast("Hydra 1.0 is set up on this computer");
  } catch (e) {
    toast(`Hydra 1.0: ${e.message}`, true);
  } finally {
    delete dl.progress.helper;
    if (S) render();
  }
}

function renderPicks() {
  const items = S.catalog.items || [], box = $("#picks");
  const isMac = (S.device.info || {}).os === "macOS";
  setHTML(box, helperPick() + (S.catalog.roles || []).map((r) => {
    const c = items.find((x) => x.tag === r.tag);
    if (!c) {
      const why = r.role === "images" && !isMac ? "Ollama's image models are Mac only for now. On an Nvidia PC, install the comfyui-image Head (Settings → Heads) and the whole pool can use it."
        : r.role === "planner" ? "Planning needs a big model. Long tasks plan with Hydra 1.0 when a computer has it, or on the biggest model in the network."
        : "Nothing in the list fits well here.";
      return `<div class="pick none"><span class="role">${esc(r.name)}</span><span class="pname">${esc(why)}</span></div>`;
    }
    const act = c.installed ? `<span class="have"><span class="led ice"></span>Installed</span>` : downloadButton(c.tag);
    return `<div class="pick"><span class="role">${esc(r.name)}</span><span class="pname" title="${esc(c.blurb)}">${esc(c.label)}<em>${esc(c.tag)}</em></span><span class="psize">${gb(c.size_gb)}</span><span class="pact">${act}</span></div>`;
  }).join(""));
}

const ROLE_WORDS = { planner: "planning", general: "general", coding: "coding", reasoning: "reasoning", vision: "images in", audio: "audio in", fast: "quick replies", embeddings: "search", images: "making images" };

function renderCatalog() {
  const items = S.catalog.items || [], box = $("#catalog");
  const bestTags = new Set((S.catalog.roles || []).map((r) => r.tag).filter(Boolean));
  setHTML(box, items.map((c) => {
    const f = fitOf(c.fit);
    const speed = c.est_tok_s ? `about ${Math.round(c.est_tok_s)} tokens/s here` : "";
    const fitSub = c.fit === "tight" ? "close to the limit" : c.fit === "too_big" ? `needs ${gb(c.need_gb)}` : speed;
    let net = "";
    if (S.network.joined) {
      const n = c.net_devices.length;
      net = n ? `<span title="${esc(c.net_devices.join(", "))}">On ${n === 1 ? esc(c.net_devices[0]) : n + " devices"}</span>` : "Not on the network yet";
      if (c.net_mixed) net += `<span class="warn" title="Devices have different versions of this model. Download it again on each to match.">Versions differ</span>`;
    }
    let act;
    if (c.installed) act = c.net_mixed ? downloadButton(c.tag, "Update") : `<span class="have"><span class="led ice"></span>Installed</span>`;
    else if (c.fit === "unsupported") act = `<span class="fine">${c.no_mac ? "Nvidia/AMD only" : "Mac only"}</span>`;
    else if (c.fit === "too_big") act = `<span class="fine">Too big here</span>`;
    else act = downloadButton(c.tag);
    const roles = listWords((c.roles || []).map((r) => ROLE_WORDS[r] || r));
    const dim = c.fit === "too_big" || c.fit === "unsupported";
    return `<div class="cat${dim ? " dim" : ""}">
      <div class="cname"><b>${esc(c.label)}</b><span class="tag">${esc(c.tag)}</span>${bestTags.has(c.tag) && !dim ? '<span class="best">Recommended</span>' : ""}<p>${esc(c.blurb)}${roles ? ` Good for ${esc(roles)}.` : ""}${c.over_limit ? " Bigger than your lending limit." : ""}</p></div>
      <div class="csize">${gb(c.size_gb)}</div>
      <div class="cfit"><span class="led ${f.led}"></span>${esc(f.word)}${fitSub ? `<small>${esc(fitSub)}</small>` : ""}</div>
      <div class="cnet">${net}</div>
      <div class="cact">${act}</div>
    </div>`;
  }).join(""));
}

const bench = { running: null };
function renderInstalled() {
  const o = S.ollama, box = $("#installed");
  if (o.status !== "running") { $("#installed-note").textContent = ""; setHTML(box, `<p class="blank">Start Ollama to see your models.</p>`); return; }
  if (!o.models.length) { $("#installed-note").textContent = ""; setHTML(box, `<p class="blank">Nothing yet. Download a recommended model.</p>`); return; }
  const total = o.models.reduce((a, m) => a + m.size, 0);
  $("#installed-note").textContent = `${plural(o.models.length, "model")}, ${fmtGB(total)} on disk`;
  setHTML(box, o.models.map((m) => {
    const chatty = canChat(m), f = fitOf(m.fits);
    const bits = [];
    if (chatty) {
      if (isHelper(m)) bits.push("the network's helper: plans long tasks, reviews them, picks Heads");
      bits.push(`needs about <b>${gb(m.need_gb)}</b>`);
      if (m.ctx_max) bits.push(`up to <b>${ctxWord(m.ctx_max)}</b> context here`);
      if (m.tok_s) bits.push(`<b>${Math.round(m.tok_s)}</b> tokens/s measured`);
      else if (m.est_tok_s) bits.push(`about ${Math.round(m.est_tok_s)} tokens/s (estimate)`);
    } else bits.push(esc(fmtGB(m.size)), "not a chat model");
    const caps = (m.caps || []).filter((c) => !["completion", "tools", "thinking"].includes(c));
    if (caps.length) bits.push(esc(caps.join(", ")));
    const testing = bench.running === m.name;
    const btn = chatty && m.fits !== "too_big"
      ? `<button class="btn small quiet" data-bench="${esc(m.name)}" ${bench.running ? "disabled" : ""}>${testing ? "Testing…" : "Test speed"}</button>` : "";
    return `<div class="inst"><span class="iname">${esc(m.name)}${m.loaded ? ' <span class="loaded">in memory</span>' : ""}</span>
      <span>${chatty ? `<span class="ifit"><span class="led ${f.led}"></span>${esc(f.word)}</span> ` : ""}${btn}</span>
      <span class="imeta">${bits.join(", ")}</span></div>`;
  }).join(""));
}

async function runBench(name) {
  if (bench.running) return;
  bench.running = name;
  renderInstalled();
  try {
    const r = await api("POST", "/api/benchmark", { model: name });
    toast(`${name}: ${r.tok_s} tokens per second on this computer`);
  } catch (e) { toast(e.message, true); }
  bench.running = null;
  if (S) renderInstalled();
}

function renderTools() {
  const tools = (S.profile && S.profile.tools) || [], box = $("#tools");
  setHTML(box, tools.map((t) => {
    let sub = t.have ? (t.via ? `Using ${t.via}` : "Ready") : (t.note || "Not found on this computer");
    if (t.id === "comfyui" && t.note) sub = `Running. Can make ${t.note}.`;
    let tag = "";
    if (!t.lendable && t.id === "computer_use") tag = `<span class="tagline never" title="${esc(t.note || "")}">Never lent</span>`;
    else if (!t.lendable && t.id === "python") tag = `<span class="tagline">Library tests</span>`;
    else if (!t.have && t.get_url) tag = `<a class="btn small quiet" href="${esc(t.get_url)}" target="_blank" rel="noopener">Get it</a>`;
    if (t.id === "computer_use") sub = t.have ? `Possible with ${t.via}, but only for you: a friend's job never controls your computer.` : (t.note || "");
    return `<div class="tool"><span class="led ${t.have ? "ice" : "off"}"></span><div><b>${esc(t.name)}</b><p>${esc(sub)}</p></div>${tag}</div>`;
  }).join("") || `<p class="blank">Checking…</p>`);
}

// ---------- activity ----------
function renderActivity() {
  const n = S.network;
  if (!n.joined) {
    setHTML($("#ledger"), `<li class="blank">Join a network to see what it's been doing.</li>`);
    setHTML($("#balances"), `<p class="blank">No credits yet.</p>`);
    return;
  }
  const rows = n.recent.map((r) => {
    const asker = r.requester === "network" ? "The network" : esc(r.requester);
    const who = r.status === "failed"
      ? `<b>${asker}</b>${r.requester === "network" ? "'s library job" : "'s request"} <span class="bad">didn't finish</span>`
      : r.requester === "network"
        ? `<b>The library</b> used ${esc(r.worker)}'s <b>${esc(r.worker_device || "device")}</b>`
        : `<b>${asker}</b> used ${r.worker && !sameOwner(r.worker, r.requester) ? `${esc(r.worker)}'s ` : "their "}<b>${esc(r.worker_device || "device")}</b>`;
    const bits = [r.purpose, r.model, r.tokens ? `${fmtNum(r.tokens)} tokens` : "", r.tok_s ? `${r.tok_s} per second` : "", r.wait_s >= 5 ? `waited ${Math.round(r.wait_s)}s` : "", r.status === "cancelled" ? "stopped early" : ""].filter(Boolean);
    const detail = esc(bits.join(", ")) + (r.error ? `. <span class="bad">${esc(r.error)}</span>` : "");
    let amt = `<span class="amt free">0</span>`;
    if (r.free) amt = `<span class="amt free">free</span>`;
    else if (r.credits && sameOwner(r.worker, S.device.owner)) amt = `<span class="amt plus" title="You earned this">+${fmtCredits(r.credits)}</span>`;
    else if (r.credits && sameOwner(r.requester, S.device.owner)) amt = `<span class="amt" title="You spent this">−${fmtCredits(r.credits)}</span>`;
    else if (r.credits) amt = `<span class="amt">${fmtCredits(r.credits)}</span>`;
    return `<li><span class="what">${who}</span>${amt}<span class="detail">${detail}</span><span class="when">${ago(r.at)}</span></li>`;
  }).join("");
  setHTML($("#ledger"), rows || `<li class="blank">Nothing yet. Send a prompt from Chat to try the network.</li>`);
  const entries = Object.entries(n.balances).sort((a, b) => b[1] - a[1]);
  const max = Math.max(1, ...entries.map(([, v]) => Math.abs(v)));
  setHTML($("#balances"), entries.map(([name, v]) =>
    `<div class="bal${sameOwner(name, S.device.owner) ? " me" : ""}"><span class="bname" title="${esc(name)}">${esc(name)}</span><div class="track"><div class="fill" style="width:${Math.max(2, (Math.max(0, v) / max) * 100)}%"></div></div><span class="bnum">${fmtCredits(v)}</span></div>`).join("") || `<p class="blank">No credits yet.</p>`);
}

// ---------- settings ----------
function renderSettings() {
  const set = S.settings;
  renderNetworkSettings();
  renderLibrarySettings();
  renderMemorySettings();
  $$("[data-setting]").forEach((el) => {
    if (document.activeElement === el) return;
    const v = set[el.dataset.setting];
    if (el.type === "checkbox") el.checked = !!v;
    else if (String(el.value) !== String(v ?? "")) el.value = v ?? "";
  });
  const canCheck = !!(S.profile && S.profile.can_check);
  const cr = $('[data-setting="check_results"]');
  if (cr) {
    cr.disabled = !canCheck;
    if (!canCheck) cr.checked = false; // it can't run here, whatever the setting says
  }
  const crNo = $("#check-results-no");
  if (crNo) crNo.hidden = canCheck;
  const owner = $('[data-setting="owner"]');
  owner.disabled = S.network.joined;
  $("#owner-hint").textContent = S.network.joined
    ? "Your name is tied to your credits in this network. Leave the network to change it."
    : "Friends see this next to your credits.";
  $("#data-dir").textContent = S.data_dir;
  $("#version").textContent = `Chimera ${S.version}`;
  const idle = $("[data-netsetting]");
  if (idle && document.activeElement !== idle && String(idle.value) !== String(S.network.verify_idle_min || "")) idle.value = S.network.verify_idle_min || "";
}

function renderLibrarySettings() {
  const n = S.network, box = $("#settings-library");
  let html = `<h2 class="section-title">Library</h2>`;
  if (!n.joined) {
    html += `<p class="fine">Join a network to share what works. Replies you rate 4 or 5 stars become reusable code, Blender scripts and lessons for everyone's long tasks.</p>`;
  } else if (n.admin) {
    const st = n.library || {};
    html += `<p class="fine">This computer hosts the network, so it reviews the library. ${plural(st.total || 0, "entry", "entries")}: ${st.verified || 0} verified, ${st.unverified || 0} being checked, ${st.flagged || 0} flagged.</p>
      <label class="row toggle"><span>Test library scripts on this computer</span><input type="checkbox" data-setting="run_tests" ${(S.profile&&S.profile.can_test)?"":"disabled"}></label>
      <p class="fine">When this computer is lending and idle, it test-runs Python and Blender scripts from the library to make sure they work. Each one runs in a sandbox with no network, your home folder hidden and writes allowed only in a throwaway folder; anything that deletes files, reaches the network or starts other programs is refused before it runs.${(S.profile&&S.profile.can_test)?"":" This computer can&#39;t make that sandbox (it needs macOS, or bwrap on Linux), so test runs stay off and entries wait for a computer that can."}</p>`;
  } else {
    html += `<p class="fine">${esc(n.host || "The host")} hosts this network and reviews the library on the hosting computer. Rate replies 4 or 5 stars and say what worked to add to it.</p>`;
  }
  const plugins = (S.profile && S.profile.plugins) || [], made = S.made_heads || [];
  html += `<h2 class="section-title spaced">Heads</h2>
    <label class="row toggle"><span>Let the pool use my Heads</span><input type="checkbox" data-setting="lend_plugins"></label>
    <p class="fine">A Head is a tool installed on this computer that the whole pool can call — Perspective's studio shadows, an image generator in ComfyUI, a 3D-mesh maker. <b>Make a Head</b> turns a program or a server on this computer into one, no code needed; or drop a Head's folder (it has a <code>plugin.json</code>) into Chimera's heads folder. It shows up here when it can run. When someone asks for what a Head makes — with a picture, or just in words — it runs here in a sandbox: no internet (a Head may talk to a server on this computer if it says so), your home folder hidden except the Head's own folders. Their star ratings decide which Head the pool picks when several could do a job, and you earn bonus credits every time your Head does a job for someone else, plus more when they rate it 4 or 5 stars.</p>
    ${plugins.length ? `<ul class="plugin-list">${plugins.map((p) => `<li><span class="led ${p.have ? "ice" : "off"}"></span><span class="grow"><b>${esc(p.name)}</b> ${esc(p.version || "")}<span class="detail">${esc(p.have ? p.summary : "Can't run here: " + (p.note || ""))}</span></span><span class="head-btns">${made.includes(p.id) ? `<button class="btn small quiet" data-head-edit="${esc(p.id)}">Change</button>` : ""}<button class="btn small quiet" data-head-try="${esc(p.id)}">Try</button></span></li>`).join("")}</ul>` : `<p class="fine">No Heads installed yet.</p>`}
    ${(S.profile && S.profile.can_test === false) ? `<label class="row toggle"><span>Run Heads without a sandbox on this computer</span><input type="checkbox" data-setting="unsandboxed_heads" ${S.settings.unsandboxed_heads ? "checked" : ""}></label>
    <p class="fine warn">This computer (Windows) has no sandbox Chimera trusts, so Heads are off here unless you allow this. With it on, a Head runs with your normal permissions — only install Heads you trust, from people you trust. The Head's code is always yours, installed by hand; what arrives from the pool is just the picture or words it works on.</p>` : ""}
    <div class="btn-row"><button class="btn" data-act="make-head">Make a Head</button><button class="btn" data-act="open-plugins">Open heads folder</button></div>`;
  setHTML(box, html);
}

function renderNetworkSettings() {
  const h = S.hosting, n = S.network, box = $("#settings-network");
  let html = `<h2 class="section-title">Network</h2>`;
  if (h.enabled) {
    html += `<p class="fine">You're hosting ${esc(h.name)}. Keep Chimera open on this computer so friends can stay connected.</p>
      <label class="row toggle"><span>Let anyone join this pool (open pool)</span><input type="checkbox" data-setting="auto_join" ${S.settings.auto_join ? "checked" : ""}></label>
      <p class="fine">Anyone who can reach this hub — on your Wi-Fi, or from any network via the Pool address below — joins with no code typed. Credits, not codes, keep people contributing: out of credits, they can't use others' GPUs. Turn off to require the invite code instead${S.settings.auto_join ? "" : " (off now)"}.</p>
      <dl class="kv"><dt>Invite code</dt><dd><button class="copy code" data-copy="${esc(h.invite)}">${esc(h.invite)}</button></dd>
      <dt>Port</dt><dd>${h.port}</dd>
      <dt>Addresses</dt><dd>${(h.addresses || []).map((a) => `${esc(a.ip)}:${h.port} (${esc(a.label)})`).join("<br>") || "None found"}</dd></dl>
      <div class="btn-row"><button class="btn" data-act="new-invite">New invite code</button><button class="btn danger" data-act="stop-hosting">Stop hosting</button></div>`;
  } else if (n.joined) {
    html += `<dl class="kv"><dt>Network</dt><dd>${esc(n.name || "Unnamed")}</dd><dt>Hub</dt><dd class="mono">${esc(n.address)}</dd>
      <dt>Status</dt><dd>${n.ok ? "Connected" : `<span style="color:var(--brick)">${esc(n.error || "Can't reach the hub")}</span>`}</dd></dl>
      <div class="btn-row"><button class="btn" data-act="join">Join a different network</button><button class="btn danger" data-act="leave">Leave network</button></div>`;
  } else {
    html += `<p class="fine">Not in a network.</p><div class="btn-row"><button class="btn primary" data-act="host">Host a network</button><button class="btn" data-act="join">Join a network</button></div>`;
    if (h.error) html += `<p class="fine" style="color:var(--brick)">${esc(h.error)}</p>`;
  }
  // Pool address: a hub every device joins on its own, from any network.
  html += `<label class="row stack" style="margin-top:16px"><span>Pool address</span><input class="field mono" data-setting="pool_addr" value="${esc(S.settings.pool_addr || "")}" placeholder="e.g. 100.x.x.x:7480 (the Studio over Tailscale)" spellcheck="false"></label>
    <p class="fine">A hub every device joins automatically when Chimera opens, from any network. Point it at one always-on host (your Studio over Tailscale works from anywhere). Leave blank to just use the local Wi-Fi.</p>`;
  setHTML(box, html);
}

// ---------- your memory (memory.go) ----------
// Short notes about you that new chats start with (chat_notes.go). They come from
// their own route, not the state, which goes to every window on each change.
let mem = null, memAt = null, memBusy = false;
async function loadMemory() {
  if (memBusy) return;
  memBusy = true;
  const at = S ? S.memory_updated : null;
  try { mem = await api("GET", "/api/memory"); } catch (e) { mem = { error: e.message }; }
  memAt = at; // also after a failure, so it isn't asked again on every refresh
  memBusy = false;
  renderMemorySettings();
}
function renderMemorySettings() {
  const box = $("#settings-memory");
  if (!box) return;
  if (!mem || (S && S.memory_updated !== memAt)) {
    loadMemory();
    if (!mem) { setHTML(box, `<h2 class="section-title">Memory</h2><p class="fine">Loading…</p>`); return; }
  }
  if (mem.error) { setHTML(box, `<h2 class="section-title">Memory</h2><p class="fine err">${esc(mem.error)}</p>`); return; }
  const pct = Math.min(100, Math.round((100 * mem.used) / mem.limit));
  const rows = mem.entries.map((e) => `<li class="mem-row"><span class="grow">${esc(e.text)}${e.source === "remember" ? `<span class="detail">From “remember that…” in a chat</span>` : ""}</span>`
    + `<span class="mem-btns"><button type="button" class="btn quiet" data-mem="change" data-id="${esc(e.id)}">Change</button><button type="button" class="btn quiet" data-mem="delete" data-id="${esc(e.id)}">Delete</button></span></li>`).join("");
  setHTML(box, `<h2 class="section-title">Memory</h2>
    <label class="row toggle"><span>New chats start with my memory</span><input type="checkbox" id="mem-on" ${mem.off ? "" : "checked"}></label>
    <p class="fine">Short notes about you and how you work, for the models you chat with: DeepSeek gets them in Chimera's note to it, Ollama models and your other computers' models as a first message. New chats start with them. A chat you already have gets a line with what changed at the end of your next message, so DeepSeek doesn't read it all again. Long tasks and Heads never get them. A project's own rules go in its group's notes instead (the group's menu, Notes).</p>
    ${rows ? `<ul class="mem-list">${rows}</ul>` : `<p class="fine">Nothing yet. Add a line here, or start a message with “remember that…”.</p>`}
    <div class="mem-add"><input class="field" id="mem-new" maxlength="600" placeholder="Something to remember, like “I model machines in Blender 5.2”"><button type="button" class="btn" data-mem="add">Add</button></div>
    <div class="mem-use"><span class="ctx-bar ${pct >= 90 ? "tight" : ""}" title="${pct}% full"><span style="width:${pct}%"></span></span><span class="fine">${fmtNum(mem.used)} of ${fmtNum(mem.limit)} characters</span>${mem.entries.length ? `<button type="button" class="btn quiet" data-mem="reset">Reset…</button>` : ""}</div>
    <label class="row toggle mem-folder"><span>New chats read a notes file from their folder</span><input type="checkbox" id="mem-folder" ${mem.folder_files_off ? "" : "checked"}></label>
    <p class="fine">A file called CHIMERA.md, AGENTS.md or CLAUDE.md at the top of a chat's folder, up to 20,000 characters. To keep one chat free of all your notes, use the Notes button at the top of that chat.</p>`);
}
// Saves an entry, asking first when its words read like instructions to a model.
async function saveMemoryEntry(method, path, body) {
  let r = await api(method, path, body);
  if (r.warn) {
    if (!confirm(`${r.warn}\n\nSave it anyway?`)) return null;
    r = await api(method, path, { ...body, confirm: true });
  }
  if (r.memory) mem = r.memory;
  return r;
}
async function memAction(act, id) {
  try {
    if (act === "add") {
      const inp = $("#mem-new"), text = inp.value.trim();
      if (!text) return;
      if (await saveMemoryEntry("POST", "/api/memory/entries", { text })) inp.value = "";
    } else if (act === "change") {
      const e = mem.entries.find((x) => x.id === id);
      if (!e) return;
      const text = prompt("Change this entry:", e.text);
      if (text === null || !text.trim() || text.trim() === e.text) return;
      await saveMemoryEntry("PATCH", `/api/memory/entries/${encodeURIComponent(id)}`, { text });
    } else if (act === "delete") {
      mem = await api("DELETE", `/api/memory/entries/${encodeURIComponent(id)}`);
    } else if (act === "reset") {
      if (!confirm("Delete everything in your memory? New chats start without it. This can't be undone.")) return;
      mem = await api("POST", "/api/memory/reset");
    }
  } catch (e) { toast(e.message, true); }
  renderMemorySettings();
}
// "remember that …" alone in the message box: saved to your memory, not sent to the model.
async function rememberFromChat(text) {
  let words = text.replace(/^remember that\s+/i, "").trim();
  words = words.charAt(0).toUpperCase() + words.slice(1);
  try {
    const r = await saveMemoryEntry("POST", "/api/memory/entries", { text: words, source: "remember" });
    if (!r) return false;
    toast("Saved to your memory, not sent to the model. Change it in Settings, Memory.");
    return true;
  } catch (e) { toast(e.message, true); return false; }
}

// ---------- notes for a group of chats (chat_notes.go) ----------
function editGroupNotes(g) {
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog notes-dialog" role="dialog" aria-modal="true" aria-labelledby="gn-title">
    <h2 class="dialog-title" id="gn-title">Notes for ${esc(g.name)}</h2>
    <p>New chats in this group start with these: what the project is, its rules, names and paths a model should know. A chat you already have gets a line with what changed at the end of your next message.</p>
    <textarea class="field gn-text" maxlength="3000" rows="10" placeholder="For example: the Acme Rentals site. Pages go in site/, pictures in site/assets. Keep the dark grey look."></textarea>
    <p class="fine gn-count"></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-gn="cancel">Cancel</button><button type="button" class="btn primary" data-gn="save">Save</button></div></div>`;
  document.body.appendChild(box);
  const ta = $(".gn-text", box), count = $(".gn-count", box);
  ta.value = g.notes || "";
  const upd = () => { count.textContent = `${fmtNum(ta.value.length)} of 3,000 characters`; };
  upd();
  ta.addEventListener("input", upd);
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); });
  $('[data-gn="cancel"]', box).addEventListener("click", close);
  $('[data-gn="save"]', box).addEventListener("click", async () => {
    try {
      let r = await api("PATCH", `/api/chat-groups/${g.id}`, { notes: ta.value });
      if (r.warn) {
        if (!confirm(`${r.warn}\n\nSave the notes anyway?`)) return;
        r = await api("PATCH", `/api/chat-groups/${g.id}`, { notes: ta.value, confirm: true });
      }
      close();
      toast("Saved");
      loadSessions();
    } catch (e) { toast(e.message, true); }
  });
  ta.focus();
}

// What a chat gets of your notes (chat_notes.go), and a switch for them in this chat.
async function openChatNotes() {
  const id = chat.current;
  let sess = null;
  if (id) { try { sess = await api("GET", `/api/sessions/${id}`); } catch (e) { toast(e.message, true); return; } }
  if (!mem || mem.error) await loadMemory();
  const groupId = sess ? sess.group : chat.group, group = chat.groups.find((g) => g.id === groupId);
  let off = sess ? !!sess.no_notes : !!chat.noNotes;
  const part = (title, body) => `<details class="cn-part"><summary>${title}</summary>${body}</details>`;
  const listOf = (n, fresh) => {
    let h = "";
    const m = n.memory || [];
    if (m.length) h += part(`Your memory: ${plural(m.length, "entry", "entries")}`, `<ul>${m.map((x) => `<li>${esc(x)}</li>`).join("")}</ul>`);
    if (n.group) h += part(`Notes for ${esc(n.group_name || "its group")}`, `<pre>${esc(n.group)}</pre>`);
    if (n.folder) h += part(`${esc(n.folder_file)} from its folder`, `<pre>${esc(n.folder)}</pre>`);
    else if (n.folder_skip) h += `<p class="fine">${esc(n.folder_file)} in its folder was left out: ${esc(n.folder_skip)}</p>`;
    if (fresh && !(mem && mem.folder_files_off)) h += `<p class="fine">And a notes file from its folder (CHIMERA.md, AGENTS.md or CLAUDE.md), if it has one.</p>`;
    return h || `<p class="fine">Nothing: ${fresh ? "you have no memory or group notes yet" : "there were no notes when it started"}.</p>`;
  };
  let what;
  if (sess && sess.start) what = `<h3 class="cn-head">It started with</h3>${listOf(sess.start.notes || {}, false)}`;
  else if (sess) what = `<p class="fine">This chat is from before notes, so it didn't start with any. Unless you switch them off, it gets your notes as a line at the end of your next message.</p>`;
  else what = `<h3 class="cn-head">A new chat here starts with</h3>${listOf({ memory: mem && !mem.off && !mem.error ? mem.entries.map((e) => e.text) : [], group: group ? group.notes || "" : "", group_name: group ? group.name : "" }, true)}`;
  const lines = sess ? (sess.messages || []).filter((m) => m.role === "user" && m.notes_line).length : 0;
  if (lines) what += `<p class="fine">Told about a change ${plural(lines, "time")} since. Each one is shown under the message it went with.</p>`;
  const why = () => sess
    ? (off ? "It keeps what it started with and isn't told about changes. To start it again without notes, pick Update this chat in its menu (DeepSeek then reads the whole chat again)."
      : "Changes to your notes reach it as a line at the end of your next message.")
    : (off ? "It starts without your notes: none of your memory, group notes or folder file." : "It starts with your notes as they are when you send the first message.");
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog notes-dialog" role="dialog" aria-modal="true" aria-labelledby="cn-title">
    <h2 class="dialog-title" id="cn-title">Your notes in this chat</h2>
    <label class="row toggle cn-switch"><span>${sess ? "Send my notes to this chat" : "Start this chat with my notes"}</span><input type="checkbox" id="cn-on" ${off ? "" : "checked"}></label>
    <p class="fine cn-why"></p>
    <div class="cn-what">${what}</div>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-cn="memory">Edit my memory</button>${group ? `<button type="button" class="btn quiet" data-cn="group">Edit the group's notes</button>` : ""}<button type="button" class="btn primary" data-cn="done">Done</button></div></div>`;
  document.body.appendChild(box);
  $(".cn-why", box).textContent = why();
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); });
  $("#cn-on", box).addEventListener("change", async (e) => {
    const want = !e.target.checked;
    if (sess) {
      try { await api("PATCH", `/api/sessions/${sess.id}`, { no_notes: want }); }
      catch (err) { toast(err.message, true); e.target.checked = !off; return; }
      sess.no_notes = want;
      if (chat.sess && chat.sess.id === sess.id) chat.sess.no_notes = want;
      toast(want ? "Your notes are off for this chat" : "Your notes are on for this chat");
    } else chat.noNotes = want;
    off = want;
    $(".cn-why", box).textContent = why();
    renderChatHead();
    if (S) renderContext(engineFor($("#sel-model").value));
  });
  $('[data-cn="done"]', box).addEventListener("click", close);
  $('[data-cn="memory"]', box).addEventListener("click", () => { close(); setView("settings"); $("#settings-memory").scrollIntoView({ block: "start" }); });
  if (group) $('[data-cn="group"]', box).addEventListener("click", () => { close(); editGroupNotes(group); });
}

// Update this chat: it starts again with the note, tools and notes a new chat gets now.
async function updateChatStart(id) {
  let sess;
  try { sess = await api("GET", `/api/sessions/${id}`); } catch (e) { toast(e.message, true); return; }
  let chars = 0;
  for (const m of sess.messages || []) chars += (m.content || "").length + (m.files_note || "").length;
  const tokens = Math.round(chars / 3), mins = Math.max(1, Math.round(tokens / 28 / 60));
  const what = sess.legacy
    ? "It gets an engine's tools (reading its folder, having pictures there looked at) and your notes as they are now"
    : "It starts again with Chimera's note, the tools and your notes as they are now";
  if (!confirm(`${what}. An engine like DeepSeek then reads the whole chat again on your next message: about ${fmtNum(tokens)} tokens, roughly ${plural(mins, "minute")}.\n\nUpdate “${sess.title}”?`)) return;
  try {
    await api("POST", `/api/sessions/${id}/update-start`);
    toast("Updated: your next message goes with it");
    if (chat.current === id) openSession(id);
  } catch (e) { toast(e.message, true); }
}

async function saveSetting(el) {
  const key = el.dataset.setting;
  let v = el.type === "checkbox" ? el.checked : el.value;
  if (el.dataset.type === "int") v = parseInt(v, 10) || 1;
  if (el.dataset.type === "float") v = Math.max(0, parseFloat(v) || 0);
  try {
    await api("POST", "/api/settings", { [key]: v });
    toast("Saved");
  } catch (e) {
    toast(e.message, true);
    if (S) renderSettings();
  }
}

// ---------- setup and joining ----------
let setupStep = null;   // null means not shown yet this session
function renderSetupGate() {
  const needs = !S.settings.setup_done && !S.network.joined && !S.hosting.enabled;
  if (needs && setupStep === null) openSetup("first");
  const o = S.ollama;
  let line = "";
  if (o.status === "running") line = `<span class="led ice"></span><span>Ollama is running with ${plural(o.models.length, "model")}.</span>`;
  else if (o.status === "missing") line = `<span class="led brick"></span><span>Ollama isn't installed. You'll need it to lend your GPU.</span><a class="btn small" href="https://ollama.com/download" target="_blank" rel="noopener">Get Ollama</a>`;
  else if (o.status === "starting") line = `<span class="led amber pulse"></span><span>Opening Ollama…</span>`;
  else line = `<span class="led brick"></span><span>Ollama isn't running. You'll need it to lend your GPU.</span><button class="btn small" data-act="open-ollama">Open Ollama</button>`;
  setHTML($("#su-ollama"), line);
}

function openSetup(step) {
  setupStep = step;
  $("#setup").hidden = false;
  $("#setup-step-1").hidden = step !== "first";
  $("#setup-join").hidden = step !== "join";
  $("#setup-hosted").hidden = step !== "hosted";
  $("#su-error").textContent = "";
  $("#su-join-error").textContent = "";
  if (S) {
    if (!$("#su-owner").value) $("#su-owner").value = S.settings.owner || "";
    if (!$("#su-device").value) $("#su-device").value = S.settings.device_name || "";
  }
  const focus = step === "first" ? ($("#su-owner").value ? $("#su-host") : $("#su-owner")) : step === "join" ? $("#su-address") : $("#su-done");
  setTimeout(() => focus.focus(), 30);
  if (step === "join") scanNetworks();
}

// ---------- LAN discovery ----------
async function scanNetworks() {
  const box = $("#su-found");
  if (!box) return;
  box.innerHTML = `<p class="found-head">Looking for networks on your Wi-Fi…</p>`;
  let nets = [];
  try { nets = (await api("GET", "/api/discover")).networks || []; } catch { /* ignore */ }
  if (!nets.length) { box.innerHTML = `<p class="found-head">No networks found on your Wi-Fi yet. <button class="link" data-act="rescan">Look again</button></p>`; return; }
  box.innerHTML = `<p class="found-head">On your Wi-Fi:</p>` + nets.map((n, i) =>
    `<button class="found-net" data-found="${i}"><span class="fn-name">${esc(n.name || "Chimera network")}</span><span class="fn-sub">${esc(n.address)}${n.auto_join ? " · joins automatically" : " · needs invite code"}</span></button>`).join("");
  scanNetworks._nets = nets;
}

async function joinFound(i) {
  const n = (scanNetworks._nets || [])[i];
  if (!n) return;
  const names = namesOrError($("#su-join-error"));
  if (!names) { openSetup("first"); $("#su-error").textContent = $("#su-join-error").textContent; return; }
  if (n.auto_join && n.invite) {
    const err = $("#su-join-error"); err.textContent = "";
    try {
      await api("POST", "/api/network/join", { address: n.address, invite: n.invite, owner: names.owner, device_name: names.device });
      await api("POST", "/api/settings", { setup_done: true });
      closeSetup(); toast(`Joined ${n.name}. Press Connect to start lending.`); setView("network");
    } catch (e) { err.textContent = e.message; }
  } else {
    $("#su-address").value = n.address;
    $("#su-invite").focus();
  }
}
function closeSetup() {
  setupStep = "closed";
  $("#setup").hidden = true;
}
function namesOrError(errEl) {
  const owner = $("#su-owner").value.trim(), device = $("#su-device").value.trim();
  if (!owner) { errEl.textContent = "Enter your name first. It's how friends see your credits."; $("#su-owner").focus(); return null; }
  if (!device) { errEl.textContent = "Give this computer a name."; $("#su-device").focus(); return null; }
  return { owner, device };
}

async function hostNetwork() {
  const names = namesOrError($("#su-error"));
  if (!names) return;
  $("#su-host").disabled = true;
  try {
    const h = await api("POST", "/api/network/host", { enabled: true, owner: names.owner, device_name: names.device });
    await api("POST", "/api/settings", { setup_done: true });
    const addrs = (h.addresses || []).map((a) => `<button class="copy" data-copy="${esc(a.ip)}:${h.port}">${esc(a.ip)}:${h.port} <small>${esc(a.label)}</small></button>`).join(" ");
    setHTML($("#su-hosted-details"), `<dl class="kv"><dt>Address</dt><dd>${addrs || "No address found"}</dd><dt>Invite code</dt><dd><button class="copy code" data-copy="${esc(h.invite)}">${esc(h.invite)}</button></dd></dl>
      <p class="fine">Same Wi-Fi: use the local network address. Different houses: install Tailscale on both computers and use the Tailscale address.</p>`);
    openSetup("hosted");
  } catch (e) {
    $("#su-error").textContent = e.message;
  } finally {
    $("#su-host").disabled = false;
  }
}

async function joinNetwork() {
  const err = $("#su-join-error");
  const names = namesOrError(err);
  if (!names) { openSetup("first"); $("#su-error").textContent = err.textContent; return; }
  const address = $("#su-address").value.trim(), invite = $("#su-invite").value.trim();
  if (!address) { err.textContent = "Enter the host's address."; return; }
  if (!invite) { err.textContent = "Enter the invite code."; return; }
  const btn = $("#su-join-go");
  btn.disabled = true; btn.textContent = "Joining…"; err.textContent = "";
  try {
    await api("POST", "/api/network/join", { address, invite, owner: names.owner, device_name: names.device });
    await api("POST", "/api/settings", { setup_done: true });
    closeSetup();
    toast("Joined the network. Press Connect to start lending.");
    setView("network");
  } catch (e) {
    err.textContent = e.message;
  } finally {
    btn.disabled = false; btn.textContent = "Join";
  }
}

// ---------- chat ----------
const chat = {
  sessions: [], groups: [], current: null, sess: null, busy: null, count: 0,
  files: [], // attached, not sent yet: {file, path, url}
  turnOff: false, describeOff: false, glbOff: false, // the switches for those files: turntables, what pictures show, GLBs for pages (on unless switched off)
  uploadCtl: null, // the copying of a message's files, while it lasts (Stop ends it)
  q: "", found: null, selecting: false, selected: new Set(),
  folder: "", group: "", // for a chat that doesn't exist yet: its folder and group, set on the first send
  stream: null, // the fetch of the reply this window follows (detachStream stops following it)
};

// ---------- attached files ----------
// One of this computer's engines (DeepSeek) takes any files, and whole folders:
// Chimera copies them into the chat's folder, where the chat's pages are shown
// and saved, and tells the model each file's path and what it is. Every other
// model takes one picture, for a Head to work on.
const IMAGE_MAX = 25 * 1024 * 1024, ATTACH_MAX = 2000, ATTACH_FILE_MAX = 4 * 1024 ** 3;
function fileURL(f, m) {
  return f.url || `/api/files/${encodeURIComponent((m && m._session) || chat.current || "")}/${encodeURIComponent(f.id)}`;
}
function isImage(f) { return !f.mime || /^image\//.test(f.mime); }
function filesHTML(m) {
  const fs = (m._previews || []).concat(m.files || []);
  if (!fs.length) return "";
  const mine = m.role === "user";
  return `<div class="files${mine ? " sent" : ""}">${fs.map((f) => {
    const u = fileURL(f, m), dims = f.width && f.height ? `${f.width} × ${f.height}` : "";
    if (!isImage(f)) return `<a class="file-link" href="${esc(u)}" download="${esc(f.name)}">${esc(f.name)}</a>`;
    return `<figure><a href="${esc(u)}" target="_blank" rel="noopener"><img src="${esc(u)}" alt="${esc(f.name)}" loading="lazy"></a>
      ${mine ? "" : `<figcaption><span>${esc(f.name)}${dims ? ` · ${dims}` : ""}</span><a class="btn small quiet" href="${esc(u)}" download="${esc(f.name)}">Save</a></figcaption>`}</figure>`;
  }).join("")}</div>`;
}
const fmtBytes = (n) => n >= 1024 ** 3 ? `${(n / 1024 ** 3).toFixed(1)} GB` : n >= 1024 ** 2 ? `${(n / 1024 ** 2).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : `${n} bytes`;
const isPicFile = (f) => /^image\/(png|jpeg|webp|gif|avif|svg\+xml)$/.test(f.type);
const headPicture = (f) => /^image\/(png|jpeg|webp)$/.test(f.type) && f.size <= IMAGE_MAX;
const attachEngine = () => engineFor($("#sel-model").value);
const extOf = (p) => { const m = /\.([a-z0-9]{1,5})$/i.exec(p); return m ? m[1].toUpperCase() : "FILE"; };
// Whether what's attached can go with the model picked now: anything with an
// engine, else one picture (for a Head).
function attachFits() {
  const fs = chat.files;
  return !fs.length || !!attachEngine() || (fs.length === 1 && headPicture(fs[0].file) && !fs[0].path.includes("/"));
}
function attachHint() {
  const e = (S && S.engines || [])[0];
  return `${e ? `Files go to ${e.name} (this computer's own): pick it in Model.` : "Files go to this computer's own models, and there are none here yet."} Other models take one picture, for a Head.`;
}

// list: [{file, path}], path being where it is in what was attached ("logo.png", "site/img/logo.png").
function addFiles(list) {
  list = list.filter((x) => x.file && !x.path.split("/").some((seg) => seg.startsWith(".")));
  if (!list.length) return;
  if (chat.files.length + list.length > ATTACH_MAX) { toast(`Attach up to ${fmtNum(ATTACH_MAX)} files with one message.`, true); return; }
  const big = list.find((x) => x.file.size > ATTACH_FILE_MAX);
  if (big) { toast(`${big.path} is over 4 GB: that's too big to attach.`, true); return; }
  for (const x of list) {
    if (chat.files.some((y) => y.path === x.path && y.file.size === x.file.size && y.file.lastModified === x.file.lastModified)) continue;
    chat.files.push({ file: x.file, path: x.path, url: isPicFile(x.file) && !x.path.includes("/") ? URL.createObjectURL(x.file) : "" });
  }
  renderAttachments();
  $("#prompt").focus();
}
// For a Head, one picture at a time: a new one takes the old one's place.
function takeFiles(list) {
  if (!attachEngine() && list.length === 1 && headPicture(list[0].file)) clearFiles();
  addFiles(list);
}
function clearFiles() {
  chat.files.forEach((x) => x.url && URL.revokeObjectURL(x.url));
  chat.files = [];
  renderAttachments();
}

// What was dropped: its files, and the files in its folders (each with its folder's path).
async function droppedFiles(dt) {
  const entries = [...dt.items].filter((i) => i.kind === "file").map((i) => (i.webkitGetAsEntry ? i.webkitGetAsEntry() : null));
  const plain = [...dt.files].map((f) => ({ file: f, path: f.name }));
  if (!entries.length || entries.some((en) => !en)) return plain;
  const out = [];
  const walk = async (en, prefix) => {
    if (en.name.startsWith(".") || out.length > ATTACH_MAX) return;
    if (en.isFile) { out.push({ file: await new Promise((ok, no) => en.file(ok, no)), path: prefix + en.name }); return; }
    const rd = en.createReader();
    for (;;) {
      const batch = await new Promise((ok, no) => rd.readEntries(ok, no));
      if (!batch.length) break;
      for (const c of batch) await walk(c, `${prefix}${en.name}/`);
    }
  };
  for (const en of entries) await walk(en, "");
  if (out.length > ATTACH_MAX) throw new Error(`That's over ${fmtNum(ATTACH_MAX)} files: attach a smaller folder.`);
  return out;
}

const ATTACH_CHIPS = 12;
// Chips for what's attached: a folder is one chip, a file on its own is one.
function attachGroups() {
  const groups = new Map();
  for (const x of chat.files) {
    const key = x.path.includes("/") ? x.path.split("/")[0] + "/" : x.path;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(x);
  }
  return [...groups];
}
function renderAttachments() {
  const box = $("#attachments"), fs = chat.files, eng = attachEngine();
  box.hidden = !fs.length;
  let groups = attachGroups(), rest = [];
  if (groups.length > ATTACH_CHIPS) { rest = groups.slice(ATTACH_CHIPS - 1); groups = groups.slice(0, ATTACH_CHIPS - 1); }
  const size = (xs) => fmtBytes(xs.reduce((n, x) => n + x.file.size, 0));
  const rm = (key, label) => `<button class="link small" type="button" data-act="remove-attachment" data-key="${esc(key)}" aria-label="Remove ${esc(label)}">×</button>`;
  const chips = groups.map(([key, xs]) => {
    if (key.endsWith("/")) return `<span class="attachment folder" title="${esc(key)}">${FOLDER_ICON}<span>${esc(key.slice(0, -1))}</span><span class="fine">${plural(xs.length, "file")} · ${size(xs)}</span>${rm(key, key.slice(0, -1))}</span>`;
    const x = xs[0];
    return `<span class="attachment" title="${esc(x.path)}">${x.url ? `<img src="${esc(x.url)}" alt="">` : `<span class="ext">${esc(extOf(x.path))}</span>`}<span>${esc(x.path)}</span><span class="fine">${size(xs)}</span>${rm(key, x.path)}</span>`;
  });
  if (rest.length) {
    const xs = rest.flatMap(([, v]) => v);
    chips.push(`<span class="attachment more"><span>and ${plural(xs.length, "more file")}</span><span class="fine">${size(xs)}</span>${rm("*rest*", "the rest")}</span>`);
  }
  let hint = "";
  if (fs.length && !attachFits()) hint = `<p class="attach-hint warn">${esc(attachHint())}</p>`;
  else if (fs.length && eng) hint = `<p class="attach-hint">When you send, ${fs.length === 1 ? "it's" : "they're"} copied into this chat's folder (pages written here load from it), and ${esc(eng.name)} is told what each one is.</p>` + prepSwitches(fs);
  setHTML(box, chips.join("") + hint);
  $("#prompt").placeholder = !fs.length || !attachFits() ? "Ask something…" : eng ? "Ask about these files, or what to make with them…" : "What should a Head do with this picture? (e.g. add a soft studio shadow)";
}
// The switches for what an engine's files get first: GLBs for web pages and turntables
// of the 3D models, and a line on what each picture shows. On unless switched off for the message.
const MODEL_EXT = /\.(glb|gltf|obj|fbx|stl|ply)$/i, WEB_EXT = /\.(obj|fbx|stl|ply)$/i, PIC_EXT = /\.(png|jpe?g|webp|gif|heic|heif|tiff?|bmp|avif)$/i;
function prepSwitches(fs) {
  const t = (S && S.attach_tools) || {};
  const models = fs.filter((x) => MODEL_EXT.test(x.path)).length;
  const pics = new Set(fs.filter((x) => PIC_EXT.test(x.path)).map((x) => x.path.replace(/\d+(\.[^./]+)$/, "#$1"))).size; // a numbered run is one
  const sw = (key, on, can, label, why) => `<label class="check prep" title="${esc(why)}"><input type="checkbox" data-prep="${key}"${can && on ? " checked" : ""}${can ? "" : " disabled"}><span>${label}</span></label>`;
  const out = [], webs = fs.filter((x) => WEB_EXT.test(x.path)).length;
  if (webs) out.push(sw("glb", !chat.glbOff, !!t.turntables, `Web GLBs${webs > 1 ? ` (${Math.min(webs, 24)})` : ""}`,
    t.turntables ? "Blender saves each OBJ, FBX, STL or PLY beside it as a compressed GLB (Draco meshes, textures inside), a few seconds each, so a page can load the real model quickly: a 15 MB OBJ becomes about 1 MB" : `No GLBs here: ${t.no_turntables || "Blender isn't installed on this computer"}`));
  if (models) out.push(sw("turn", !chat.turnOff, !!t.turntables, `Turntables${models > 1 ? ` (${Math.min(models, 12)})` : ""}`,
    t.turntables ? `Blender renders each 3D model turning once (72 frames, 800 px, about a minute and a half each, in a sandbox) into the chat's folder, so a page can spin it without a 3D library` : `No turntables here: ${t.no_turntables || "Blender isn't installed on this computer"}`));
  if (pics) out.push(sw("describe", !chat.describeOff, !!t.describe, `Describe pictures${pics > 1 ? ` (${Math.min(pics, 40)})` : ""}`,
    t.describe ? `${t.describe} looks at each picture first (up to 40, a few seconds each) and writes what it shows, for a model that reads only text` : "No vision model here to describe pictures (qwen3.8 can be added in Models)"));
  return out.length ? `<div class="prep-switches">${out.join("")}</div>` : "";
}
function removeAttachment(key) {
  const groups = attachGroups();
  const drop = key === "*rest*" ? new Set(groups.slice(ATTACH_CHIPS - 1).map(([k]) => k)) : new Set([key]);
  chat.files = chat.files.filter((x) => {
    const k = x.path.includes("/") ? x.path.split("/")[0] + "/" : x.path;
    if (!drop.has(k)) return true;
    if (x.url) URL.revokeObjectURL(x.url);
    return false;
  });
  renderAttachments();
}

// The attach button: files or a folder for an engine, a picture for a Head.
function syncAttachButton() {
  const eng = attachEngine(), b = $("#btn-attach"), input = $("#file-attach");
  b.textContent = eng ? "+ Files" : "+ Picture";
  b.title = eng ? `Attach files or a folder (or drop them here): they're copied into this chat's folder, and ${eng.name} is told what each one is` : "Add a picture for a Head to work on (you can also paste or drop one)";
  input.multiple = !!eng;
  if (eng) input.removeAttribute("accept"); else input.accept = "image/png,image/jpeg,image/webp";
}

// uploadFiles copies a message's files into Chimera, four at a time, and gives
// what the message names them by.
async function uploadFiles(files, progress, signal) {
  const total = files.reduce((n, x) => n + x.file.size, 0);
  const out = new Array(files.length);
  let next = 0, done = 0, sent = 0, failed = false;
  const one = async () => {
    while (next < files.length && !failed) {
      const i = next++, x = files[i];
      let res;
      try {
        res = await fetch(`/api/uploads?name=${encodeURIComponent(x.path)}`, { method: "POST", headers: { "X-Chimera": "1", "Content-Type": "application/octet-stream" }, body: x.file, signal });
      } catch (e) {
        failed = true;
        throw signal && signal.aborted ? new Error("Stopped: nothing was sent.") : new Error(`Couldn't read ${x.path}: was it moved or deleted?`);
      }
      const j = await res.json().catch(() => ({}));
      if (!res.ok) { failed = true; throw new Error(`${x.path}: ${j.error || "it didn't arrive"}`); }
      out[i] = { upload: j.id, path: x.path };
      done++; sent += x.file.size;
      progress(done, files.length, sent, total);
    }
  };
  await Promise.all(Array.from({ length: Math.min(4, files.length) }, one));
  return out;
}

const readBase64 = (file) => new Promise((ok, no) => {
  const rd = new FileReader();
  rd.onload = () => ok(String(rd.result).split(",")[1] || "");
  rd.onerror = () => no(new Error("Couldn't read that picture."));
  rd.readAsDataURL(file);
});

// The files attached to a message of yours: a line saying how many and where,
// a few of its pictures, a few names, and what the model was told about them.
function attachedHTML(m) {
  const list = m.attached || m._attaching || [];
  if (!list.length) return "";
  const sid = m._session || chat.current || "";
  const src = (f) => f.url || (m.attached && sid ? `/api/sessions/${encodeURIComponent(sid)}/attached/${f.path.split("/").map(encodeURIComponent).join("/")}` : "");
  // One picture of each numbered run ("f00.webp" … "f71.webp", a turn's frames), eight at most.
  const runs = new Set();
  const pics = list.filter((f) => {
    if (f.kind !== "picture" || !/\.(png|jpe?g|webp|gif)$/i.test(f.path) || !src(f)) return false;
    if (f.made === "turntable" && !/\d\.[^./]+$/.test(f.path)) return false; // its poster is frame 0 again
    const run = f.path.replace(/\d+(\.[^./]+)$/, "#$1");
    if (run !== f.path && runs.has(run)) return false;
    runs.add(run);
    return true;
  }).slice(0, 8);
  // What Chimera made for them (turntables) is counted apart from what was attached.
  const attached = list.filter((f) => !f.made), made = list.filter((f) => f.made === "turntable");
  const names = attached.filter((f) => f.kind !== "picture").slice(0, 6), more = attached.length - pics.filter((f) => !f.made).length - names.length;
  const total = attached.reduce((n, f) => n + (f.bytes || 0), 0);
  const where = m.attached_in ? `<span title="${esc(m.attached_in)}">${esc(folderName(m.attached_in))}</span>` : "this chat's folder";
  const what = attached.length === 1 ? esc(attached[0].path) : plural(attached.length, "file");
  const madeLine = madeHTML(list);
  const tip = (f) => f.shows ? `${f.path}\n${f.shows}` : f.path;
  return `<div class="attached">
    <div class="att-head">${FOLDER_ICON}<span>${what} · ${fmtBytes(total)}, ${m._attaching ? "copied into" : "in"} ${where}</span></div>
    ${pics.length ? `<div class="att-pics">${pics.map((f) => f.made === "turntable" ? spinThumb(f, list, src) : `<a href="${esc(src(f))}" target="_blank" rel="noopener" title="${esc(tip(f))}"><img src="${esc(src(f))}" alt="${esc(f.shows || f.path)}" loading="lazy"></a>`).join("")}</div>` : ""}
    ${madeLine}
    ${list.length > 1 && (names.length || more > 0) ? `<ul class="att-names">${names.map((f) => `<li>${esc(f.path)}</li>`).join("")}${more > 0 ? `<li class="fine">and ${fmtNum(more)} more</li>` : ""}</ul>` : ""}
    ${m.files_note ? `<details class="att-told"><summary>What the model was told about ${list.length === 1 ? "it" : "them"}</summary><pre>${esc(m.files_note)}</pre></details>` : ""}
  </div>`;
}

// ---------- turntables you can turn ----------
// A turntable's frames, the same ones the model was told about: its thumbnail turns
// while the mouse rests on it and follows a drag (right turns it the way the frame
// numbers go up), and a click (or Enter) opens it large, playing, to drag or step.
const spinSets = new Map(); // id -> {urls, name, first, shows}
function spinThumb(first, list, src) {
  const frames = list.filter((x) => x.made === "turntable" && x.from === first.from && /\d\.[^./]+$/.test(x.path))
    .sort((a, b) => Number(/(\d+)\.[^./]+$/.exec(a.path)[1]) - Number(/(\d+)\.[^./]+$/.exec(b.path)[1]));
  const urls = frames.map(src).filter(Boolean);
  if (urls.length < 2) return `<a href="${esc(src(first))}" target="_blank" rel="noopener"><img src="${esc(src(first))}" alt="${esc(first.path)}" loading="lazy"></a>`;
  const id = urls[0], name = (first.from || first.path).split("/").pop();
  spinSets.set(id, { urls, name, first: first.path.split("/").pop(), shows: first.shows || "" });
  return `<button type="button" class="att-spin" data-spin="${esc(id)}" title="${esc(`The turntable of ${name}: ${urls.length} frames, as the model was told about them. Drag to turn it; click to open it.`)}">` +
    `<img src="${esc(urls[0])}" alt="${esc(first.shows || `turntable of ${name}`)}" loading="lazy" draggable="false"><span class="spin-badge">360°</span></button>`;
}
function spinState(el) {
  if (!el._spin) {
    const set = spinSets.get(el.dataset.spin) || { urls: [] };
    set.imgs = set.imgs || set.urls.map((u) => { const im = new Image(); im.decoding = "async"; im.src = u; return im; }); // all of them once, so turning never waits
    el._spin = { set, i: 0, timer: 0 };
  }
  return el._spin;
}
function spinTo(el, i) {
  const s = spinState(el), n = s.set.urls.length;
  if (!n) return;
  s.i = ((Math.round(i) % n) + n) % n;
  const img = el.querySelector("img");
  if (img) img.src = s.set.urls[s.i];
  el.dispatchEvent(new CustomEvent("spun", { detail: s.i }));
}
function spinPlay(el, on, ms = 60) {
  const s = spinState(el);
  clearInterval(s.timer);
  s.timer = on ? setInterval(() => {
    if (!el.isConnected) { clearInterval(s.timer); s.timer = 0; return; } // redrawn under the pointer
    spinTo(el, s.i + 1);
  }, ms) : 0;
}
const stillPlease = () => { try { return matchMedia("(prefers-reduced-motion: reduce)").matches; } catch { return false; } };
function openSpin(id, at) {
  const set = spinSets.get(id);
  if (!set) return;
  const n = set.urls.length, box = document.createElement("div");
  box.className = "overlay spin-view";
  box.innerHTML = `<div class="spin-panel" role="dialog" aria-modal="true" aria-label="${esc(`Turntable of ${set.name}`)}">
    <div class="spin-stage" data-spin="${esc(id)}" tabindex="0" title="Drag to turn it"><img alt="${esc(set.shows || `turntable of ${set.name}`)}" draggable="false"></div>
    <div class="spin-bar"><button class="btn small" type="button" data-spin-play>Pause</button><span class="spin-count"></span>
      <span class="fine">${esc(set.name)} · drag to turn it, ← → a frame at a time</span><button class="btn small quiet" type="button" data-spin-close>Close</button></div>
    ${set.shows ? `<p class="spin-shows" title="${esc(set.shows)}">The model was told ${esc(set.first)} shows: ${esc(set.shows)}</p>` : ""}</div>`;
  document.body.appendChild(box);
  const stage = $(".spin-stage", box), count = $(".spin-count", box), play = $("[data-spin-play]", box);
  stage.addEventListener("spun", (e) => { count.textContent = `${set.urls[e.detail].split("/").pop()} · ${Math.round(e.detail * 3600 / n) / 10}° on from frame 0`; });
  const playing = (on) => { spinPlay(stage, on); play.textContent = on ? "Pause" : "Play"; };
  stage.addEventListener("pointerdown", () => playing(false));
  spinTo(stage, at || 0);
  playing(!stillPlease());
  play.addEventListener("click", () => playing(!spinState(stage).timer));
  const close = () => { spinPlay(stage, false); box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => {
    if (e.key === "Escape") close();
    else if (e.key === "ArrowRight" || e.key === "ArrowLeft") { playing(false); spinTo(stage, spinState(stage).i + (e.key === "ArrowRight" ? 1 : -1)); }
    else if (e.key === " " && e.target === stage) playing(!spinState(stage).timer);
    else return;
    e.preventDefault(); e.stopPropagation();
  };
  document.addEventListener("keydown", key, true);
  $("[data-spin-close]", box).addEventListener("click", close);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); }); // not a double-click's second half
  stage.focus();
}
// Dragging any of them turns it; a thumbnail that wasn't dragged opens on its click.
document.addEventListener("pointerdown", (e) => {
  const el = e.target.closest && e.target.closest(".att-spin, .spin-stage");
  if (!el || e.button !== 0) return;
  e.preventDefault(); // no picture drag or text selection; it also keeps mousedown away, so:
  if ($("#menu")) closeMenu();
  const s = spinState(el), x0 = e.clientX, i0 = s.i, step = el.classList.contains("spin-stage") ? 6 : 3;
  spinPlay(el, false);
  el._dragged = false;
  el.setPointerCapture(e.pointerId);
  const move = (ev) => { const dx = ev.clientX - x0; if (Math.abs(dx) > 3) el._dragged = true; if (el._dragged) spinTo(el, i0 + dx / step); };
  const up = () => {
    el.removeEventListener("pointermove", move); el.removeEventListener("pointerup", up); el.removeEventListener("pointercancel", up);
    setTimeout(() => { el._dragged = false; }, 0); // after this release's click, wherever it went
  };
  el.addEventListener("pointermove", move);
  el.addEventListener("pointerup", up);
  el.addEventListener("pointercancel", up);
});
document.addEventListener("click", (e) => {
  const el = e.target.closest && e.target.closest(".att-spin");
  if (!el) return;
  e.preventDefault();
  if (el._dragged) { el._dragged = false; return; }
  spinPlay(el, false);
  openSpin(el.dataset.spin, spinState(el).i);
});
document.addEventListener("pointerover", (e) => {
  const el = e.target.closest && e.target.closest(".att-spin");
  if (el && e.pointerType === "mouse" && !el.contains(e.relatedTarget) && !stillPlease()) spinPlay(el, true, 70);
});
document.addEventListener("pointerout", (e) => {
  const el = e.target.closest && e.target.closest(".att-spin");
  if (el && !el.contains(e.relatedTarget)) spinPlay(el, false);
});
document.addEventListener("keydown", (e) => {
  const el = e.target.closest && e.target.closest(".att-spin");
  if (!el || (e.key !== "ArrowRight" && e.key !== "ArrowLeft")) return;
  e.preventDefault();
  spinTo(el, spinState(el).i + (e.key === "ArrowRight" ? 1 : -1));
});

// What Chimera made of a message's models: their GLBs for web pages and their
// turntables, and what it couldn't make (in amber).
function madeHTML(list) {
  const base = (p) => esc(p.split("/").pop()), byPath = new Map(list.map((f) => [f.path, f]));
  const glbs = list.filter((f) => f.made === "glb"), turned = list.filter((f) => f.turntable);
  const parts = [], fails = [];
  if (glbs.length) parts.push(`Web GLBs made here: ${glbs.map((g) => { const src = byPath.get(g.from); return `${base(g.path)} (${fmtBytes(g.bytes || 0)}${src ? `, from ${fmtBytes(src.bytes || 0)}` : ""})`; }).join(", ")}`);
  if (turned.length) parts.push(`Turntables made here: ${turned.map((f) => `${base(f.path)} (${list.filter((x) => x.made === "turntable" && x.from === f.path && /\d\.[^./]+$/.test(x.path)).length} frames, in ${esc(f.turntable)}/)`).join(", ")}`);
  for (const f of list) {
    if (f.no_turn && f.no_turn === f.no_glb) fails.push(`no turntable or GLB of ${base(f.path)} (${esc(f.no_turn)})`);
    else {
      if (f.no_glb) fails.push(`no GLB of ${base(f.path)} (${esc(f.no_glb)})`);
      if (f.no_turn) fails.push(`no turntable of ${base(f.path)} (${esc(f.no_turn)})`);
    }
  }
  if (fails.length) parts.push(`<span class="warn">${fails.join("; ")}</span>`);
  return parts.length ? `<div class="att-made">${parts.join("; ")}</div>` : "";
}

// Once the message is saved: its files as they are in the chat's folder, and
// what the model was told.
// The last one asked for wins: it was asked later, so it can't know less (the files
// are saved again once their turntables and descriptions are made).
const attachedAsks = new Map();
async function refreshAttached(sid, idx, el) {
  const key = `${sid}:${idx}`, my = (attachedAsks.get(key) || 0) + 1;
  attachedAsks.set(key, my);
  try {
    const sess = await api("GET", `/api/sessions/${sid}`);
    const m = sess.messages[idx];
    // The element may have been redrawn since (by an earlier answer): find it again.
    const cur = el.isConnected ? el : chat.current === sid ? $(`#messages .msg.user[data-index="${idx}"]`) : null;
    if (m && m.role === "user" && cur && attachedAsks.get(key) === my) { m._session = sid; cur.replaceWith(messageEl(m, idx)); }
  } catch { /* the reply goes on; the chat shows them when it's opened again */ }
  loadSessions(); // its folder, if one was just made for it
}

// ---------- markdown ----------
// A small Markdown renderer that's safe with any text: everything is escaped,
// and only these become HTML: headings, paragraphs, lists (nested by indent, with
// task boxes), quotes, tables, rules, code blocks (with their own toolbar), inline
// code, bold, italics, strikethrough, and http, https and mailto links.
function md(src, opts = {}) {
  let text = String(src || "").replace(/\r\n?/g, "\n");
  // A whole page written out without a code fence still gets shown as one.
  if (!/^\s{0,3}(```|~~~)/m.test(text)) {
    const doc = text.match(/<!doctype html[\s\S]*?<\/html>/i) || (opts.live ? text.match(/<!doctype html[\s\S]*$/i) : null);
    if (doc) text = text.slice(0, doc.index) + "\n```html\n" + doc[0] + (opts.live && !/<\/html>/i.test(doc[0]) ? "" : "\n```\n") + text.slice(doc.index + doc[0].length);
  }
  const lines = text.split("\n"), out = [];
  let buf = [], n = 0;
  const flush = () => { if (buf.length) { out.push(mdBlocks(buf.join("\n"))); buf = []; } };
  for (let i = 0; i < lines.length;) {
    const f = lines[i].match(/^(\s{0,3})(`{3,}|~{3,})\s*([\w+#.-]*)/);
    if (!f) { buf.push(lines[i++]); continue; }
    flush();
    const fence = f[2], lang = f[3].toLowerCase(), indent = f[1].length, code = [];
    const close = new RegExp(`^\\s{0,3}\\${fence[0]}{${fence.length},}\\s*$`);
    let closed = false;
    for (i++; i < lines.length; i++) {
      if (close.test(lines[i])) { closed = true; i++; break; }
      code.push(indent ? lines[i].replace(new RegExp(`^ {0,${indent}}`), "") : lines[i]);
    }
    out.push(codeBlock(code.join("\n"), lang, n++, closed, opts));
  }
  flush();
  return out.join("");
}
function mdInline(t) {
  const codes = [];
  t = String(t).replace(/`([^`\n]+)`/g, (_, c) => { codes.push(c); return `\u0000${codes.length - 1}\u0000`; });
  t = esc(t);
  t = t.replace(/\[([^\]\n]+)\]\(((?:https?:|mailto:)[^)\s]+)\)/g, '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>');
  t = t.replace(/(^|[\s(])(https?:\/\/[^\s<)]*[^\s<).,;:!?'"])/g, '$1<a href="$2" target="_blank" rel="noopener noreferrer">$2</a>');
  t = t.replace(/\*\*([^*\n]+)\*\*/g, "<strong>$1</strong>").replace(/(^|[^\w])__([^_\n]+)__(?!\w)/g, "$1<strong>$2</strong>");
  t = t.replace(/(^|[^*\w])\*([^*\n]+)\*(?!\w)/g, "$1<em>$2</em>").replace(/(^|[^_\w])_([^_\n]+)_(?!\w)/g, "$1<em>$2</em>");
  t = t.replace(/~~([^~\n]+)~~/g, "<del>$1</del>");
  return t.replace(/\u0000(\d+)\u0000/g, (_, k) => `<code>${esc(codes[+k])}</code>`);
}
const LIST_RE = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
function mdBlocks(text) {
  const lines = text.split("\n");
  let out = "", para = [];
  const flushPara = () => { if (para.length) { out += `<p>${mdInline(para.join("\n")).replace(/\n/g, "<br>")}</p>`; para = []; } };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    let m;
    if (!line.trim()) { flushPara(); continue; }
    if ((m = line.match(/^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/))) { flushPara(); const h = Math.min(6, m[1].length + 2); out += `<h${h}>${mdInline(m[2])}</h${h}>`; continue; }
    if (/^ {0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) { flushPara(); out += "<hr>"; continue; }
    if (/^ {0,3}>/.test(line)) {
      flushPara();
      const q = [];
      for (; i < lines.length && /^ {0,3}>/.test(lines[i]); i++) q.push(lines[i].replace(/^ {0,3}> ?/, ""));
      i--;
      out += `<blockquote>${mdBlocks(q.join("\n"))}</blockquote>`;
      continue;
    }
    if (line.includes("|") && i + 1 < lines.length && /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/.test(lines[i + 1])) {
      flushPara();
      const rows = [line];
      let j = i + 2;
      for (; j < lines.length && lines[j].includes("|") && lines[j].trim(); j++) rows.push(lines[j]);
      out += mdTable(rows, lines[i + 1]);
      i = j - 1;
      continue;
    }
    if (LIST_RE.test(line)) {
      flushPara();
      const items = [];
      for (; i < lines.length && (LIST_RE.test(lines[i]) || (items.length && /^\s{2,}\S/.test(lines[i]))); i++) items.push(lines[i]);
      i--;
      out += mdList(items);
      continue;
    }
    para.push(line);
  }
  flushPara();
  return out;
}
function mdList(lines) {
  const items = [];
  for (const l of lines) {
    const m = l.match(LIST_RE);
    if (m) items.push({ ind: m[1].replace(/\t/g, "    ").length, ol: /\d/.test(m[2]), start: parseInt(m[2], 10), text: m[3] });
    else if (items.length) items[items.length - 1].text += " " + l.trim();
  }
  let html = "";
  const stack = [];
  for (const it of items) {
    const tag = it.ol ? "ol" : "ul";
    while (stack.length && it.ind < stack[stack.length - 1].ind) html += `</li></${stack.pop().tag}>`;
    const top = stack[stack.length - 1];
    if (!top || it.ind > top.ind) {
      html += `<${tag}${it.ol && it.start > 1 ? ` start="${it.start}"` : ""}>`;
      stack.push({ ind: it.ind, tag });
    } else {
      html += "</li>";
      if (top.tag !== tag) { html += `</${stack.pop().tag}><${tag}>`; stack.push({ ind: it.ind, tag }); }
    }
    let t = it.text, box = "";
    const tm = t.match(/^\[([ xX])\]\s+(.*)$/);
    if (tm) { box = `<span class="task-box${tm[1] !== " " ? " on" : ""}" role="img" aria-label="${tm[1] !== " " ? "done" : "not done"}"></span>`; t = tm[2]; }
    html += `<li${box ? ' class="task-item"' : ""}>${box}${mdInline(t)}`;
  }
  while (stack.length) html += `</li></${stack.pop().tag}>`;
  return html;
}
function mdTable(rows, sep) {
  const cells = (r) => r.trim().replace(/^\|/, "").replace(/\|$/, "").split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
  const align = cells(sep).map((c) => (/^:-+:$/.test(c) ? "center" : /-:$/.test(c) ? "right" : ""));
  const al = (k) => (align[k] ? ` style="text-align:${align[k]}"` : "");
  const head = cells(rows[0]);
  let h = `<div class="table-wrap"><table><thead><tr>${head.map((c, k) => `<th${al(k)}>${mdInline(c)}</th>`).join("")}</tr></thead><tbody>`;
  for (const r of rows.slice(1)) {
    const cs = cells(r);
    h += `<tr>${head.map((_, k) => `<td${al(k)}>${mdInline(cs[k] || "")}</td>`).join("")}</tr>`;
  }
  return h + "</tbody></table></div>";
}

// ---------- code blocks ----------
const CODE_EXT = { html: "html", htm: "html", svg: "svg", css: "css", js: "js", javascript: "js", ts: "ts", typescript: "ts", json: "json", python: "py", py: "py", bash: "sh", sh: "sh", zsh: "sh", shell: "sh", go: "go", rust: "rs", c: "c", cpp: "cpp", java: "java", swift: "swift", sql: "sql", yaml: "yaml", yml: "yaml", xml: "xml", md: "md", markdown: "md", glsl: "glsl", lua: "lua", ruby: "rb", php: "php" };
const isPageCode = (lang, code) => lang === "html" || lang === "htm" || (!lang && /^\s*(<!doctype html|<html[\s>])/i.test(code));
const isSVGCode = (lang, code) => lang === "svg" || (lang === "xml" && /^\s*<svg[\s>]/i.test(code)) || (!lang && /^\s*<svg[\s>]/i.test(code));
function codeBlock(code, lang, n, closed, opts) {
  const lines = code ? code.split("\n").length : 0;
  const page = isPageCode(lang, code), svg = isSVGCode(lang, code);
  // A finished page or drawing can be shown; a whole page is shown straight away.
  const preview = closed && !opts.live && (page || svg) ? (svg || /<!doctype html|<html[\s>]/i.test(code) ? "auto" : "manual") : "";
  const long = lines > 24;
  const tabs = preview ? `<button type="button" class="code-tab on" data-code-act="code">Code</button><button type="button" class="code-tab" data-code-act="preview">${svg ? "Picture" : "Preview"}</button>` : "";
  return `<div class="code${long ? " long" : ""}" data-code="${n}" data-lang="${esc(lang)}"${preview ? ` data-preview="${preview}"` : ""}>
<div class="code-head"><span class="code-lang">${esc(lang || "code")}</span><span class="code-lines">${plural(lines, "line")}${closed || !opts.live ? "" : ", still writing"}</span><span class="code-tools">${tabs}<button type="button" data-code-act="copy">Copy</button><button type="button" data-code-act="download">Download</button></span></div>
<pre><code>${esc(code)}</code></pre>${long ? `<button type="button" class="code-more" data-code-act="more">Show all ${fmtNum(lines)} lines</button>` : ""}</div>`;
}
function codeText(block) { return $("pre code", block).textContent; }
async function copyText(text, what = "Copied") {
  try { await navigator.clipboard.writeText(text); toast(what); }
  catch { toast("Couldn't copy. Select it and copy by hand.", true); }
}
function downloadText(text, name, type = "text/plain") {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = document.createElement("a");
  a.href = url; a.download = name;
  document.body.appendChild(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
}
function slug(s) { return String(s || "chimera").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 40) || "chimera"; }
function codeFileName(block) {
  const lang = block.dataset.lang, ext = CODE_EXT[lang] || (isPageCode(lang, codeText(block)) ? "html" : "txt");
  const title = (chat.sess && chat.sess.title) || "chimera";
  return `${slug(title)}-${Number(block.dataset.code) + 1}.${ext}`;
}
const pageHTML = (block) => {
  const code = codeText(block);
  return isSVGCode(block.dataset.lang, code) && !/^\s*<!doctype|^\s*<html/i.test(code)
    ? `<!doctype html><meta charset="utf-8"><style>html,body{margin:0;height:100%;display:grid;place-items:center;background:#fff}svg{max-width:100%;max-height:100vh}</style>${code}` : code;
};

// Shows a finished page from a chat in a sandboxed frame. The page and the
// files next to it (in the chat's folder) are served from a one-off address
// that runs on an origin of its own, so it can't reach Chimera.
async function showPreview(block) {
  block.classList.add("previewing");
  $$(".code-tab", block).forEach((b) => b.classList.toggle("on", b.dataset.codeAct === "preview"));
  if ($(".preview", block)) return;
  const box = document.createElement("div");
  box.className = "preview";
  box.innerHTML = `<p class="blank">Opening the page…</p>`;
  block.appendChild(box);
  let r;
  try { r = await api("POST", "/api/preview", { session_id: chat.current || "", html: pageHTML(block) }); }
  catch (e) { box.innerHTML = `<p class="err">${esc(e.message)}</p>`; return; }
  const folderNote = r.folder ? "" : `<span class="fine">This chat has no folder, so pictures and files the page links to won't show. <button type="button" class="link small" data-chat-act="folder">Pick a folder</button></span>`;
  box.innerHTML = `<div class="preview-bar">${folderNote}<span class="grow"></span>
    <button type="button" class="btn small quiet" data-code-act="reload">Reload</button>
    <button type="button" class="btn small quiet" data-code-act="full">Full screen</button>
    <a class="btn small quiet" href="${esc(r.url)}" target="_blank" rel="noopener noreferrer">Open in a tab</a>
    ${chat.current ? `<button type="button" class="btn small quiet" data-code-act="save">Save to folder</button>` : ""}</div>
    <iframe sandbox="allow-scripts allow-forms allow-popups allow-modals allow-pointer-lock allow-downloads" src="${esc(r.url)}" title="Preview of the page"></iframe>`;
}
function showCode(block) {
  block.classList.remove("previewing");
  $$(".code-tab", block).forEach((b) => b.classList.toggle("on", b.dataset.codeAct === "code"));
}
function toggleFullscreen(p) {
  if (document.fullscreenElement) { document.exitFullscreen().catch(() => {}); return; }
  if (!p || !p.requestFullscreen) { toast("Full screen isn't available here.", true); return; }
  p.requestFullscreen().catch(() => toast("Full screen isn't available here.", true));
}
// A page shown full screen keeps its bar on top, with a way back out.
document.addEventListener("fullscreenchange", () => {
  const fs = document.fullscreenElement;
  $$('[data-code-act="full"]').forEach((b) => {
    const on = !!fs && fs.contains(b);
    b.textContent = on ? "Exit full screen (Esc)" : "Full screen";
    b.classList.toggle("exit-full", on);
  });
});
let previewSeen = null;
function watchPreviews(root) {
  const autos = $$('.code[data-preview="auto"]', root);
  if (!autos.length) return;
  if (!previewSeen) {
    previewSeen = new IntersectionObserver((entries) => {
      for (const en of entries) {
        if (!en.isIntersecting) continue;
        previewSeen.unobserve(en.target);
        if (!en.target.dataset.shown) { en.target.dataset.shown = "1"; showPreview(en.target); }
      }
    }, { rootMargin: "200px" });
  }
  autos.forEach((b) => previewSeen.observe(b));
}
async function savePage(block, overwrite = false, name = "index.html") {
  if (!chat.current) return;
  if (!chat.sess || !chat.sess.folder) { toast("Pick a folder for this chat first: the page is saved there.", true); openFolderMenu(); return; }
  try {
    const r = await api("POST", `/api/sessions/${chat.current}/save-page`, { name, html: pageHTML(block), overwrite });
    toast(`Saved ${r.name} in ${folderName(chat.sess.folder)}`);
    block.dataset.saved = r.name;
  } catch (e) {
    if (/already in that folder/.test(e.message)) {
      const choice = prompt(`${name} is already in ${folderName(chat.sess.folder)}. Type a new name, or keep this one to replace it:`, name);
      if (!choice) return;
      savePage(block, choice === name, choice);
      return;
    }
    toast(e.message, true);
  }
}
async function codeAction(t) {
  const block = t.closest(".code");
  if (!block) return;
  switch (t.dataset.codeAct) {
    case "copy": copyText(codeText(block), "Copied the code"); break;
    case "download": downloadText(codeText(block), codeFileName(block), /html/.test(block.dataset.lang) ? "text/html" : "text/plain"); break;
    case "more": block.classList.toggle("open"); t.textContent = block.classList.contains("open") ? "Show less" : `Show all ${fmtNum(codeText(block).split("\n").length)} lines`; break;
    case "code": showCode(block); break;
    case "preview": block.dataset.shown = "1"; showPreview(block); break;
    case "reload": { const f = $("iframe", block); if (f) f.src = f.src; break; }
    case "full": toggleFullscreen($(".preview", block)); break;
    case "save": savePage(block); break;
  }
}

// ---------- messages ----------
function fmtDur(s) {
  s = Math.max(0, Math.round(s || 0));
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60), h = Math.floor(m / 60);
  if (h) return `${h} h ${m % 60} min`;
  return s % 60 ? `${m} min ${s % 60} s` : `${m} min`;
}
function metaText(m) {
  if (m.status === "error") return "";
  const bits = [];
  if (m.device) {
    bits.push((m.local ? `Ran here with ${m.model}` : `Ran on ${deviceLabel(m.device, m.owner)} with ${m.model}`) + (m.think_level ? ` (thinking: ${m.think_level})` : ""));
  }
  if (m.tokens) bits.push(`${fmtNum(m.tokens)} tokens${m.tok_s ? ` at ${m.tok_s} per second` : ""}`);
  const calls = toolCalls(m), thought = (m.think_s || 0) + (m.rounds || []).reduce((n, r) => n + (r.think_s || 0), 0);
  if (calls) bits.push(`Used its tools ${calls === 1 ? "once" : `${fmtNum(calls)} times`}`);
  if (thought >= 1) bits.push(`Thought for ${fmtDur(thought)}`);
  if (m.cut) bits.push("Stopped at its token limit");
  if (m.status === "cancelled") bits.push("Stopped early");
  if (m.local) bits.push("Not through the network");
  else if (m.free) bits.push("Free, your own device");
  else if (m.credits) bits.push(`${fmtCredits(m.credits)} credits`);
  return bits.length ? bits.join(". ") + "." : "";
}

function messageEl(m, idx) {
  const el = document.createElement("div");
  el.className = `msg ${m.role}${m.task ? " task" : ""}`;
  if (idx !== undefined) el.dataset.index = idx;
  el._m = m;
  if (m.role === "user") {
    el.innerHTML = `<div class="bubble"></div><div class="msg-tools"><button type="button" class="tool-btn" data-msg-act="copy">Copy</button><button type="button" class="tool-btn" data-msg-act="edit" title="Change this message and send it again">Edit</button><button type="button" class="tool-btn" data-msg-act="save-files" hidden></button></div>`;
    const b = $(".bubble", el);
    b.textContent = m.content;
    setSaveFiles($(".msg-tools", el), m.content);
    const files = filesHTML(m);
    if (files) b.insertAdjacentHTML("beforeend", files);
    const att = attachedHTML(m);
    if (att) { b.insertAdjacentHTML("afterend", att); b.hidden = !m.content && !files; }
    if (m.notes_line) { // your notes had changed since the model was last told them (chat_notes.go)
      ($(".attached", el) || b).insertAdjacentHTML("afterend", `<details class="att-told notes-told"><summary>Your notes had changed, so the model was told</summary><pre>${esc(m.notes_line)}</pre></details>`);
    }
    const lines = (m.content || "").split("\n").length;
    if ((m.content || "").length > 1400 || lines > 18) {
      b.classList.add("folded");
      $(".msg-tools", el).insertAdjacentHTML("afterbegin", `<button type="button" class="tool-btn" data-msg-act="unfold">Show all ${fmtNum(lines)} lines</button>`);
    }
    return el;
  }
  el.innerHTML = `<div class="note" hidden></div><div class="plan" hidden></div><div class="rounds" hidden></div>
<details class="think" hidden><summary><span class="think-title">Thinking</span><span class="think-time"></span></summary><div class="think-body"></div></details>
<div class="body"></div><div class="meta"></div>
<div class="msg-tools" hidden><button type="button" class="tool-btn" data-msg-act="copy">Copy</button><button type="button" class="tool-btn" data-msg-act="regen" hidden title="Write this reply again, with the model picked below">Write again</button><button type="button" class="tool-btn" data-msg-act="save-files" hidden></button></div>
<div class="rate-wrap"></div>`;
  if (m.task) fillTask(el, m); else fillAssistant(el, m);
  return el;
}

function setNote(el, text) {
  const n = $(".note", el);
  n.hidden = !text;
  n.textContent = text || "";
}

// The model's thinking: open while it thinks, folded away once it answers
// (unless you opened or closed it yourself).
function fillThinking(el, m) {
  const det = $(":scope > details.think", el); // not a tool round's
  if (!det) return;
  if (!m.thinking) { det.hidden = true; return; }
  det.hidden = false;
  const live = m.status === "pending", answering = !!(m.content || "").trim();
  const body = $(".think-body", det);
  const atEnd = body.scrollHeight - body.scrollTop - body.clientHeight < 48;
  if (body._len !== m.thinking.length) { body.textContent = m.thinking; body._len = m.thinking.length; }
  if (live && !answering) {
    if (!m._thinkStart) m._thinkStart = Date.now();
    $(".think-title", det).textContent = "Thinking…";
    $(".think-time", det).textContent = `${fmtDur((Date.now() - m._thinkStart) / 1000)}, about ${fmtNum(Math.round(m.thinking.length / 4))} tokens`;
    if (det._mine === undefined) det.open = true;
    if (atEnd && det.open) body.scrollTop = body.scrollHeight;
  } else {
    if (live && answering && !m._answerAt) m._answerAt = Date.now();
    const secs = m.think_s || (m._thinkStart && m._answerAt ? (m._answerAt - m._thinkStart) / 1000 : 0);
    $(".think-title", det).textContent = secs >= 1 ? `Thought for ${fmtDur(secs)}` : secs ? "Thought for a moment" : "Thinking";
    $(".think-time", det).textContent = `about ${fmtNum(Math.round(m.thinking.length / 4))} tokens`;
    if (det._mine === undefined) det.open = false;
  }
}

function lastAssistant(el) {
  const all = $$(".msg.assistant", $("#messages"));
  return all[all.length - 1] === el;
}

// An engine's tool rounds before what it's writing now (engine_tools.go): each one's
// thinking and words, and its calls, each with what it gave back, folded. Rounds only
// ever get added, so the ones drawn stay as they are (opened or not).
function fillRounds(el, m) {
  const box = $(".rounds", el);
  if (!box) return;
  const rounds = m.rounds || [];
  if (box.children.length > rounds.length) box.innerHTML = "";
  for (let i = box.children.length; i < rounds.length; i++) box.insertAdjacentHTML("beforeend", roundHTML(rounds[i]));
  box.hidden = !rounds.length;
}

function roundHTML(r) {
  let h = '<div class="round">';
  if (r.thinking) {
    const secs = r.think_s || 0;
    h += `<details class="think"><summary><span class="think-title">${secs >= 1 ? `Thought for ${esc(fmtDur(secs))}` : "Thought"}</span>`
      + `<span class="think-time">about ${fmtNum(Math.round(r.thinking.length / 4))} tokens</span></summary><div class="think-body">${esc(r.thinking)}</div></details>`;
  }
  if ((r.text || "").trim()) h += `<div class="round-text">${md(r.text)}</div>`;
  if ((r.calls || []).length) {
    h += '<div class="tool-calls">';
    for (const c of r.calls) {
      h += `<details class="tool-call${c.error ? " err" : ""}"><summary><span class="tool-line">${toolLineHTML(c.shown || c.name)}</span>`
        + `${c.secs >= 1 ? `<span class="tool-secs">${esc(fmtDur(c.secs))}</span>` : ""}</summary><pre class="tool-result">${esc(c.result || "")}</pre></details>`;
    }
    h += "</div>";
  }
  return h + "</div>";
}

// A tool call's line for the page: its words, with `paths` as code.
function toolLineHTML(s) {
  return esc(s).replace(/`([^`]+)`/g, "<code>$1</code>");
}

function toolCalls(m) {
  return (m.rounds || []).reduce((n, r) => n + (r.calls || []).length, 0);
}

function fillAssistant(el, m) {
  const body = $(".body", el), meta = $(".meta", el), tools = $(".msg-tools", el);
  setNote(el, m.note);
  fillRounds(el, m);
  fillThinking(el, m);
  const live = m.status === "pending";
  const regen = $('[data-msg-act="regen"]', tools);
  if (m.status === "error") {
    body.innerHTML = m.content ? md(m.content) : "";
    meta.innerHTML = `<span class="err">${esc(m.error || "Something went wrong.")}</span>`;
    tools.hidden = false;
    $('[data-msg-act="copy"]', tools).hidden = !m.content;
    regen.hidden = !(lastAssistant(el) && !m.plugin && chat.current);
    setSaveFiles(tools, m.content);
    fillRate(el, m);
    return;
  }
  // A finished reply is drawn once: its pages may be showing in frames that a redraw would reload.
  const key = `${m.status}|${(m.content || "").length}|${(m.files || []).length}`;
  if (!live && el._drawn === key) { meta.textContent = metaText(m); fillRate(el, m); return; }
  el._drawn = live ? "" : key;
  let html = md(m.content, { live });
  if (live && !m.plugin && (m.content || !m.thinking)) {
    const caret = '<span class="caret"></span>';
    html = html.endsWith("</p>") ? html.slice(0, -4) + caret + "</p>" : html + caret;
  }
  if (live && m.plugin) {
    const pct = Math.round((m._fraction || 0) * 100);
    html += `<div class="plugin-progress"><span style="width:${pct}%"></span></div>`;
  }
  body.innerHTML = html + filesHTML(m);
  meta.textContent = live ? (m._runner || "Sending…") : metaText(m);
  tools.hidden = live;
  $('[data-msg-act="copy"]', tools).hidden = !m.content;
  regen.hidden = live || !(lastAssistant(el) && !m.plugin && chat.current);
  setSaveFiles(tools, live ? "" : m.content);
  if (!live) watchPreviews(body);
  fillRate(el, m);
}

// ---------- long tasks (Hydra) ----------
const openSteps = new Set();

function phaseText(t, pending) {
  const steps = t.steps || [];
  const done = steps.filter((s) => s.status === "done" || s.status === "library").length;
  // Round prefix only in iterate-until-done mode (rounds > 1).
  const rp = t.rounds > 1 && t.round && t.phase !== "done" ? `Round ${t.round}/${t.rounds} · ` : "";
  switch (t.phase) {
    case "planning":
      return rp + (t.planner_model ? `Planning on ${deviceLabel(t.planner_device, t.planner_owner)} with ${t.planner_model}…` : "Finding a model to plan with…");
    case "working": return rp + `Working: ${done} of ${plural(steps.length, "step")} done`;
    case "combining": return rp + (t.synth_model ? `Combining on ${deviceLabel(t.synth_device, t.synth_owner)} with ${t.synth_model}…` : "Combining the steps…");
    case "reviewing": return rp + (t.reviewer_model ? `Reviewing on ${deviceLabel(t.reviewer_device, t.reviewer_owner)} with ${t.reviewer_model}…` : "Reviewing the result…");
    case "checking": {
      const c = lastCheck(t);
      return rp + `Running the script in ${(c && c.runner) || "a sandbox"} here…`;
    }
    case "mending": return rp + (t.mend_model ? `Repairing the script on ${deviceLabel(t.mend_device, t.mend_owner)} with ${t.mend_model}…` : "Repairing the script…");
    case "done": {
      const devs = new Set(steps.filter((s) => s.device).map((s) => s.device));
      const r = t.rounds > 1 && t.round ? `${plural(t.round, "round")}, ` : "";
      const c = finalCheck(t);
      const tail = !c ? "" : c.outcome === "failed" ? " · the script still crashes" : c.outcome === "wrong_scene" ? " · the scene is wrong" : c.outcome === "cut_off" ? " · cut off" : "";
      const kept = t.kept ? ` · this is round ${t.kept}'s result` : "";
      return `Done: ${r}${plural(steps.length, "step")}${devs.size > 1 ? ` on ${devs.size} computers` : ""}${kept}${tail}`;
    }
    case "cancelled": return "Stopped";
    case "error": return t.error || "Didn't finish";
  }
  return pending ? "Starting…" : "";
}

function lastCheck(t) {
  const cs = t.checks || [];
  return cs.length ? cs[cs.length - 1] : null;
}

// The check of the result the person got: the latest of the round it came
// from, leaving out repairs that were taken back.
function finalCheck(t) {
  const round = t.kept || t.round;
  return (t.checks || []).findLast((c) => c.round === round && !c.undone) || null;
}

const openChecks = new Set(); // check outputs the person opened, kept open across updates

// What running each round's result found: facts, shown apart from the review.
function checkLines(t) {
  const cs = t.checks || [];
  if (!cs.length) return "";
  const led = { running: "ice pulse", passed: "ice", failed: "brick", wrong_scene: "brick", cut_off: "brick" };
  const live = !["done", "cancelled", "error"].includes(t.phase);
  let lastSkip = "";
  const items = cs.map((c, i) => {
    if (c.outcome === "skipped") {
      if (c.summary === lastSkip) return "";
      lastSkip = c.summary;
    }
    const stale = c.outcome === "running" && !live; // the task ended without finishing the check
    const repair = c.mend ? `, repair ${c.mend}` : "";
    let text = (t.rounds > 1 ? `Round ${c.round}${repair}: ` : "") + (stale ? "The check didn't finish." : c.summary);
    const repaired = cs.slice(i + 1).some((x) => x.round === c.round && !x.undone); // this one wasn't the round's last word
    const mending = t.phase === "mending" && c.round === t.round;
    if (c.undone) text += " That made it worse, so it was taken back.";
    else if (["failed", "wrong_scene", "cut_off"].includes(c.outcome) && t.rounds > 1) {
      if (c.stopped) text += " It wasn't getting better, so Hydra stopped here.";
      else if (repaired || mending) text += " Sent for repair.";
      else if (c.round < t.round || live) text += " Sent back for another round.";
    }
    const key = `${t.started}:${c.round}:${c.mend || 0}`;
    const out = c.output ? `<details class="check-out" data-check="${esc(key)}"${openChecks.has(key) ? " open" : ""}><summary>Output</summary><pre>${esc(c.output)}</pre></details>` : "";
    return `<li><span class="led ${stale ? "off" : led[c.outcome] || "off"}"></span><div>${esc(text)}${out}</div></li>`;
  }).join("");
  return `<ul class="plan-checks">${items}</ul>`;
}

function stepSub(s, t) {
  if (s.status === "library") return `<span class="ssub lib">Reused from the library: ${esc(s.from_library)}. No model needed.</span>`;
  if (s.status === "failed" && s.error === "cancelled") return `<span class="ssub">Stopped</span>`;
  if (s.status === "failed") return `<span class="ssub bad">${esc(s.error || "Didn't finish")}</span>`;
  const where = s.device ? (s.local ? `Here with ${esc(s.model)}` : `On ${esc(deviceLabel(s.device, s.owner))} with ${esc(s.model)}`) : "";
  if (s.status === "running") return `<span class="ssub">${where ? where + ", writing…" : "Waiting for a free device…"}</span>`;
  if (s.status === "done") {
    const cut = t && (t.cut_steps || []).includes(s.id) ? ", cut off at its output limit" : "";
    return `<span class="ssub">${where}${s.tokens ? `, ${fmtNum(s.tokens)} tokens` : ""}${s.free ? ", free" : s.credits ? `, ${fmtCredits(s.credits)} credits` : ""}${cut}</span>`;
  }
  const deps = (s.depends_on || []).length ? `After step ${s.depends_on.map((d) => d.replace(/^s/, "")).join(" and ")}` : "Waiting";
  return `<span class="ssub">${esc(deps)}</span>`;
}

function fillTask(el, m) {
  const t = m.task || {}, plan = $(".plan", el), body = $(".body", el), meta = $(".meta", el);
  const pending = m.status === "pending";
  setNote(el, m.note);
  const steps = t.steps || [];
  const led = { waiting: "off", running: "ice pulse", done: "ice", library: "ice", failed: "brick" };
  const key = (s) => `${m.task_id || t.started}:${s.id}`;
  const stepsHTML = steps.map((s) => {
    const open = openSteps.has(key(s)) && s.output;
    const l = s.status === "failed" && s.error === "cancelled" ? "off" : led[s.status] || "off";
    return `<li><span class="led ${l}"></span><div><b>${esc(s.title)}</b>${stepSub(s, t)}</div>
      ${s.output ? `<button class="link small" data-step="${esc(key(s))}">${open ? "Hide" : "Show"}</button>` : "<span></span>"}
      ${open ? `<div class="sout">${md(s.output)}</div>` : ""}</li>`;
  }).join("");
  const phase = phaseText(t, pending);
  const bad = t.phase === "error";
  const foot = t.phase === "planning" ? [] : [t.planner_model ? `Planned on ${deviceLabel(t.planner_device, t.planner_owner)} with ${t.planner_model}` : "",
    t.synth_model ? `combined on ${deviceLabel(t.synth_device, t.synth_owner)} with ${t.synth_model}` : "",
    t.mend_model && t.phase !== "mending" ? `repaired on ${deviceLabel(t.mend_device, t.mend_owner)} with ${t.mend_model}` : "",
    t.reviewer_model && t.phase !== "reviewing" ? `reviewed on ${deviceLabel(t.reviewer_device, t.reviewer_owner)} with ${t.reviewer_model}` : "",
    (t.refs || []).length ? `used ${plural(t.refs.length, "library entry", "library entries")} as references` : ""].filter(Boolean);
  plan.hidden = false;
  setHTML(plan, `<div class="plan-head">${pending ? '<span class="led ice pulse"></span>' : ""}<span class="plan-title">${esc(t.title || "Long task")}</span><span class="plan-phase${bad ? " bad" : ""}">${esc(phase)}</span></div>
    ${t.summary ? `<p class="plan-summary">${esc(t.summary)}</p>` : ""}
    ${steps.length ? `<ol class="steps">${stepsHTML}</ol>` : ""}
    ${checkLines(t)}
    ${t.note && !(m.note || "").includes(t.note) ? `<p class="plan-foot">${esc(t.note)}</p>` : ""}
    ${foot.length ? `<p class="plan-foot">${esc(foot.join(", ").replace(/^./, (c) => c.toUpperCase()))}.</p>` : ""}`);
  let html = md(m.content);
  if (pending && t.phase === "combining") {
    const caret = '<span class="caret"></span>';
    html = html.endsWith("</p>") ? html.slice(0, -4) + caret + "</p>" : html + caret;
  }
  body.innerHTML = html;
  if (m.status === "error") meta.innerHTML = `<span class="err">${esc(m.error || t.error || "The task didn't finish.")}</span>`;
  else if (pending) meta.textContent = "";
  else {
    const bits = [t.tokens || m.tokens ? `${fmtNum(t.tokens || m.tokens)} tokens in all` : "", m.status === "cancelled" ? "Stopped early" : "",
      (t.credits || m.credits) ? `${fmtCredits(t.credits || m.credits)} credits` : "Free"];
    meta.textContent = bits.filter(Boolean).join(". ") + ".";
  }
  fillRate(el, m);
}

// ---------- ratings ----------
function fillRate(el, m) {
  const box = $(".rate-wrap", el);
  if (!box) return;
  const idx = el.dataset.index;
  const finished = !m.status && (m.content || "").trim();
  if (!finished || idx === undefined || !chat.current) { setHTML(box, ""); return; }
  const r = m.rating || 0;
  const stars = [1, 2, 3, 4, 5].map((n) => `<button class="star${n <= r ? " on" : ""}" data-star="${n}" aria-label="${plural(n, "star")}" title="${plural(n, "star")}">${STAR}</button>`).join("");
  let after = "";
  const askNote = r >= 4 && !m.rating_sent && !m._noteDone && S && S.network.joined;
  if (m._rateMsg) after = `<span class="rdone">${esc(m._rateMsg)}</span>`;
  else if (m.rating_sent && m.plugin) after = `<span class="rdone">Counted toward the Head's rating</span>`;
  else if (m.rating_sent && r >= 4) after = `<span class="rdone">Shared with the library</span>`;
  else if (r) after = `<span class="rdone">Rated</span>`;
  let note = "";
  if (askNote) note = `<form class="rate-note" data-rate-note><input class="field" name="note" placeholder="${m.plugin ? "What worked well? The Head's owner sees it." : "What worked well? It helps the network reuse it."}" maxlength="2000"><button class="btn small" type="submit">Send</button><button class="btn small quiet" type="button" data-rate-skip>Skip</button></form>`;
  setHTML(box, `<div class="rate"><span class="rlabel">${r ? "Your rating" : "Rate this reply"}</span>${stars}${askNote ? "" : after}</div>${note}`);
}

async function rateMessage(el, n) {
  const m = el._m, idx = Number(el.dataset.index);
  if (!m || !chat.current) return;
  m.rating = n; m._rateMsg = ""; m._noteDone = false;
  fillRate(el, m);
  const f = $(".rate-note input", el);
  if (f) f.focus();
  try {
    const r = await api("POST", "/api/feedback", { session_id: chat.current, index: idx, rating: n, send: n <= 3 });
    if (n <= 3) { m.rating_sent = !!r.sent; m._rateMsg = "Thanks for rating"; fillRate(el, m); }
    else if (!r.joined) { m._rateMsg = "Saved. Join a network to share what works."; fillRate(el, m); }
  } catch (e) { toast(e.message, true); }
}

async function sendRateNote(el, note) {
  const m = el._m, idx = Number(el.dataset.index);
  m._noteDone = true;
  m._rateMsg = "Sending…";
  fillRate(el, m);
  try {
    const r = await api("POST", "/api/feedback", { session_id: chat.current, index: idx, rating: m.rating, note, send: true });
    m.rating_note = note; m.rating_sent = !!r.sent;
    m._rateMsg = r.queued ? "Thanks. The network's biggest model will save what worked to the library."
      : r.sent && m.plugin ? "Thanks. It counts toward the Head's rating." : r.sent ? "Thanks for rating" : (r.error || "Saved");
  } catch (e) { m._rateMsg = ""; m._noteDone = false; toast(e.message, true); }
  fillRate(el, m);
}

function syncRegen() {
  const all = $$(".msg.assistant", $("#messages"));
  all.forEach((el, i) => {
    const r = $('[data-msg-act="regen"]', el), m = el._m;
    if (r && m) r.hidden = !(i === all.length - 1 && m.status !== "pending" && !m.plugin && !m.task && chat.current);
  });
}

const EMPTY_CHAT = `<div class="chat-empty"><h2 class="section-title">Start a chat</h2><p>Pick a model below: one your network lends (each reply says which computer and model wrote it), or one of this computer's own, like an engine that runs only here. Turn on Long task for bigger jobs: Hydra splits them into steps that run on several computers at once.</p></div>`;

function renderMessages(sess) {
  const box = $("#messages");
  box.innerHTML = "";
  chat.count = sess ? sess.messages.length : 0;
  if (!sess || !sess.messages.length) { box.innerHTML = EMPTY_CHAT; renderChatHead(); return; }
  sess.messages.forEach((m, i) => { m._session = sess.id; box.appendChild(messageEl(m, i)); });
  syncRegen();
  renderChatHead();
  box.scrollTop = box.scrollHeight;
}

function painter(el, m, fill) {
  let raf = 0;
  const box = $("#messages");
  return () => {
    if (raf) return;
    raf = requestAnimationFrame(() => {
      raf = 0;
      const nearBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 120;
      fill(el, m);
      if (nearBottom) box.scrollTop = box.scrollHeight;
      else $("#to-bottom").hidden = false;
    });
  };
}

// A reply being written live.
function liveMessage(el) {
  const m = el._m || { role: "assistant", content: "", thinking: "", status: "pending" };
  el._m = m;
  m.content = m.content || ""; m.thinking = m.thinking || ""; m.status = "pending";
  const schedule = painter(el, m, fillAssistant);
  return {
    on(ev) {
      switch (ev.type) {
        case "started":
          chat.busy = { kind: "gen", id: ev.gen_id };
          if (!chat.current) { chat.current = ev.session_id; chat.folder = ""; chat.group = ""; }
          m._session = ev.session_id; m.content = ""; m.thinking = "";
          break;
        case "note": m.note = ev.reason; break;
        case "queued": m._runner = m.plugin ? "Waiting for a computer with that Head…" : "Waiting for a free device…"; break;
        case "plugin": m.plugin = ev.plugin; m.model = ev.model; m._runner = `Using ${ev.model}…`; break;
        case "assigned":
          m.device = ev.device_name; m.owner = ev.owner; m.model = ev.model; m.local = ev.local;
          if (m.plugin) m._runner = ev.local ? `Running ${ev.model} here…` : `Running ${ev.model} on ${deviceLabel(ev.device_name, ev.owner)}…`;
          else m._runner = ev.local ? `Writing here with ${ev.model}…` : `Writing on ${deviceLabel(ev.device_name, ev.owner)} with ${ev.model}…`;
          break;
        case "status": {
          m._fraction = ev.fraction || 0;
          const where = m.device && m.plugin ? (m.local ? "Here" : `On ${deviceLabel(m.device, m.owner)}`) : "";
          m._runner = `${where ? where + ": " : ""}${ev.reason || "Working"}${ev.fraction ? ` (${Math.round(ev.fraction * 100)}%)` : ""}`;
          break;
        }
        case "file": if (ev.file) m.files = (m.files || []).concat([ev.file]); break;
        case "attached": {
          // The message's files got their turntables and descriptions: show them.
          const u = el.previousElementSibling;
          if (u && u._m && u._m.role === "user" && (m._session || chat.current)) refreshAttached(m._session || chat.current, Number(u.dataset.index), u);
          break;
        }
        case "delta":
          if (ev.think_at) m._thinkStart = Date.parse(ev.think_at); // a replay: thinking began before this window opened the chat
          else if (ev.thinking && !m._thinkStart) m._thinkStart = Date.now();
          m.content += ev.content || ""; m.thinking += ev.thinking || "";
          if (ev.content && m._runner && /Thinking|Reading/.test(m._runner)) m._runner = m.local ? `Writing here with ${m.model}…` : m._runner;
          break;
        case "replay": m.content = ev.content || ""; m.thinking = ev.thinking || ""; break;
        case "round": { // an engine's tool calls ran: what it wrote before them goes with them
          if (ev.round) m.rounds = (m.rounds || []).concat([ev.round]);
          m.content = ""; m.thinking = ""; m._thinkStart = 0; m._answerAt = 0;
          const det = $(":scope > details.think", el); if (det) { det._mine = undefined; $(".think-body", det)._len = -1; }
          break;
        }
        case "rounds": m.rounds = ev.rounds || []; break;
        case "requeued": m.content = ""; m.thinking = ""; m.note = `Moved to another device: ${ev.reason}`; m._runner = "Finding another device…"; break;
        case "done": case "cancelled":
          m.status = ev.type === "cancelled" ? "cancelled" : "";
          Object.assign(m, { tokens: ev.tokens, tok_s: ev.tok_s, credits: ev.credits, free: ev.free, think_s: ev.think_s, cut: ev.done_reason === "length" });
          if (ev.local) m.local = true;
          break;
        case "error": m.status = "error"; m.error = ev.error; break;
      }
      schedule();
      if (ev.type === "done" || ev.type === "cancelled" || ev.type === "error") requestAnimationFrame(syncRegen);
    },
    fail(msg) { m.status = "error"; m.error = msg; schedule(); },
  };
}

// A long task being worked on live.
function liveTask(el) {
  const m = el._m || { role: "assistant", content: "", status: "pending", task: { phase: "planning", steps: [] } };
  el._m = m;
  m.status = "pending"; m.content = m.content || "";
  el.classList.add("task");
  const schedule = painter(el, m, fillTask);
  return {
    on(ev) {
      switch (ev.type) {
        case "started": chat.busy = { kind: "task", id: ev.task_id }; m.task_id = ev.task_id; if (!chat.current) chat.current = ev.session_id; m.content = ""; break;
        case "task": m.task = ev.task; break;
        case "delta": m.content += ev.content || ""; break;
        case "replay": m.content = ev.content || ""; break;
        case "done": m.task = ev.task || m.task; m.status = ""; break;
        case "cancelled": m.task = ev.task || m.task; m.status = "cancelled"; break;
        case "error": m.task = ev.task || m.task; m.status = "error"; m.error = ev.error; break;
      }
      schedule();
    },
    fail(msg) { m.status = "error"; m.error = msg; schedule(); },
  };
}

async function enterChat() {
  await loadSessions();
  if (!chat.current && chat.sessions[0] && !chat.fresh) await openSession(chat.sessions[0].id);
  else if (!chat.current) { renderMessages(null); }
  $("#prompt").focus();
}

// ---------- the chat list ----------
async function loadSessions() {
  try {
    const [list, groups] = await Promise.all([api("GET", "/api/sessions"), api("GET", "/api/chat-groups")]);
    chat.sessions = list || []; chat.groups = groups || [];
  } catch { chat.sessions = chat.sessions || []; }
  const ids = new Set(chat.sessions.map((s) => s.id));
  chat.selected.forEach((id) => { if (!ids.has(id)) chat.selected.delete(id); });
  if (chat.current) {
    // The list's row, over what opening the chat loaded (its start, for the window line).
    const row = chat.sessions.find((s) => s.id === chat.current);
    if (row) chat.sess = chat.sess && chat.sess.id === row.id ? { ...chat.sess, ...row } : row;
  }
  if (chat.q) await runSearch(); else renderSessions();
  renderChatHead();
}

let searchSeq = 0;
async function runSearch() {
  const q = chat.q.trim(), seq = ++searchSeq;
  if (!q) { chat.found = null; renderSessions(); return; }
  let found = [];
  try { found = await api("GET", `/api/sessions/search?q=${encodeURIComponent(q)}`); } catch { /* keep the list */ }
  if (seq !== searchSeq) return;
  chat.found = found;
  renderSessions();
}

function dayBucket(iso) {
  const d = new Date(iso), now = new Date();
  const day = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(now) - day(d)) / 86400000);
  if (diff <= 0) return "Today";
  if (diff === 1) return "Yesterday";
  if (diff < 7) return "Previous 7 days";
  if (diff < 30) return "Previous 30 days";
  return d.getFullYear() === now.getFullYear() ? d.toLocaleString(undefined, { month: "long" }) : String(d.getFullYear());
}

const CHEVRON = '<svg class="chev" viewBox="0 0 12 12" aria-hidden="true"><path d="M4 2.5 7.5 6 4 9.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const DOTS = '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="3.5" cy="8" r="1.4"/><circle cx="8" cy="8" r="1.4"/><circle cx="12.5" cy="8" r="1.4"/></svg>';
const FOLDER_ICON = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M1.8 4.2c0-.8.6-1.4 1.4-1.4h3l1.4 1.5h5.2c.8 0 1.4.6 1.4 1.4v6.1c0 .8-.6 1.4-1.4 1.4H3.2c-.8 0-1.4-.6-1.4-1.4z" fill="none" stroke="currentColor" stroke-width="1.3"/></svg>';

function chatRow(s) {
  const on = s.id === chat.current, picked = chat.selected.has(s.id);
  return `<div class="chat-row${on ? " on" : ""}${picked ? " picked" : ""}" data-chat="${esc(s.id)}" draggable="${chat.selecting ? "false" : "true"}">
    ${chat.selecting ? `<input type="checkbox" class="pick" data-pick="${esc(s.id)}" ${picked ? "checked" : ""} aria-label="Select ${esc(s.title)}">` : ""}
    <button type="button" class="chat-open" data-session="${esc(s.id)}" title="${esc(s.title)}"><span class="chat-name">${esc(s.title)}</span>${s.snippet ? `<span class="chat-snip">${esc(s.snippet)}</span>` : ""}</button>
    ${s.pending ? `<span class="led ice pulse" title="A reply is being written"></span>` : ""}
    ${chat.selecting ? "" : `<button type="button" class="more" data-chat-menu="${esc(s.id)}" aria-label="More for ${esc(s.title)}">${DOTS}</button>`}
  </div>`;
}

function renderSessions() {
  const box = $("#chat-tree");
  if (!box) return;
  let html = "";
  if (chat.found) {
    html = chat.found.length ? `<div class="tree-label">${plural(chat.found.length, "chat")} found</div>${chat.found.map(chatRow).join("")}`
      : `<p class="blank">No chat has “${esc(chat.q)}”.</p>`;
  } else {
    const byGroup = new Map(chat.groups.map((g) => [g.id, []]));
    const loose = [];
    for (const s of chat.sessions) (byGroup.has(s.group) ? byGroup.get(s.group) : loose).push(s);
    for (const g of chat.groups) {
      const list = byGroup.get(g.id);
      html += `<div class="group${g.collapsed ? " folded" : ""}" data-group="${esc(g.id)}">
        <div class="group-head" data-drop="${esc(g.id)}"><button type="button" class="group-toggle" data-group-toggle="${esc(g.id)}" aria-expanded="${!g.collapsed}">${CHEVRON}<span class="group-name">${esc(g.name)}</span><span class="count">${list.length}</span></button>
        ${chat.selecting ? "" : `<button type="button" class="more" data-group-menu="${esc(g.id)}" aria-label="More for the group ${esc(g.name)}">${DOTS}</button>`}</div>
        <div class="group-chats">${list.length ? list.map(chatRow).join("") : `<p class="blank small">Drag chats here, or use a chat's ⋯ menu.</p>`}</div></div>`;
    }
    let last = "";
    html += `<div class="loose" data-drop="">`;
    for (const s of loose) {
      const b = dayBucket(s.updated);
      if (b !== last) { html += `<div class="tree-label">${esc(b)}</div>`; last = b; }
      html += chatRow(s);
    }
    if (!chat.sessions.length) html += `<p class="blank">No chats yet.</p>`;
    html += `</div>`;
  }
  setHTML(box, html);
  renderSelectBar();
}

function renderSelectBar() {
  const bar = $("#select-bar");
  bar.hidden = !chat.selecting;
  if (!chat.selecting) return;
  const n = chat.selected.size;
  setHTML(bar, `<div class="sel-count">${n ? plural(n, "chat") + " selected" : "Pick chats"}</div>
    <div class="sel-row"><button type="button" class="link small" data-sel-act="all">All</button><button type="button" class="link small" data-sel-act="old">Older than 30 days</button><button type="button" class="link small" data-sel-act="none">None</button></div>
    <div class="sel-row"><button type="button" class="btn small" data-sel-act="move" ${n ? "" : "disabled"}>Move to…</button><button type="button" class="btn small danger" data-sel-act="delete" ${n ? "" : "disabled"}>Delete</button><button type="button" class="btn small quiet" data-sel-act="done">Done</button></div>`);
}

function setSelecting(on) {
  chat.selecting = on;
  if (!on) chat.selected.clear();
  renderSessions();
}

async function deleteChats(ids) {
  if (!ids.length) return;
  const one = ids.length === 1 && chat.sessions.find((s) => s.id === ids[0]);
  const what = one ? `“${one.title}”` : plural(ids.length, "chat");
  if (!confirm(`Delete ${what}? This can't be undone.`)) return;
  try {
    const r = await api("POST", "/api/sessions/delete", { ids });
    toast(`Deleted ${plural(r.deleted, "chat")}`);
  } catch (e) { toast(e.message, true); return; }
  ids.forEach((id) => chat.selected.delete(id));
  if (ids.includes(chat.current)) { detachStream(); chat.current = null; chat.sess = null; renderMessages(null); }
  await loadSessions();
}

async function moveChats(ids, group) {
  for (const id of ids) {
    try { await api("PATCH", `/api/sessions/${id}`, { group }); } catch (e) { toast(e.message, true); break; }
  }
  await loadSessions();
}

async function newGroup(moveIDs = []) {
  const name = prompt("Name the new group:", "");
  if (!name || !name.trim()) return null;
  try {
    const g = await api("POST", "/api/chat-groups", { name, move: moveIDs });
    await loadSessions();
    return g;
  } catch (e) { toast(e.message, true); return null; }
}

function startRename(id) {
  const row = $(`.chat-row[data-chat="${CSS.escape(id)}"]`);
  const s = chat.sessions.find((x) => x.id === id);
  if (!row || !s) return;
  const open = $(".chat-open", row);
  const input = document.createElement("input");
  input.className = "field rename"; input.value = s.title; input.maxLength = 120;
  open.replaceWith(input);
  input.focus(); input.select();
  let done = false;
  const finish = async (save) => {
    if (done) return;
    done = true;
    const title = input.value.trim();
    if (save && title && title !== s.title) {
      try { await api("PATCH", `/api/sessions/${id}`, { title }); } catch (e) { toast(e.message, true); }
    }
    loadSessions();
  };
  input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); finish(true); } if (e.key === "Escape") { e.preventDefault(); finish(false); } });
  input.addEventListener("blur", () => finish(true));
}

function exportChat(sess) {
  const lines = [`# ${sess.title}`, ""];
  for (const m of sess.messages) {
    if (m.role === "user") {
      lines.push(`**You** (${new Date(m.at).toLocaleString()}):`, "", m.content, "");
      const att = (m.attached || []).filter((f) => !f.made), turned = (m.attached || []).filter((f) => f.turntable);
      if (att.length) lines.push(`_Attached: ${att.slice(0, 20).map((f) => f.path).join(", ")}${att.length > 20 ? `, and ${att.length - 20} more` : ""}_`, "");
      if (turned.length) lines.push(`_Turntables made here: ${turned.map((f) => `${f.turntable}/`).join(", ")}_`, "");
      const glbs = (m.attached || []).filter((f) => f.made === "glb");
      if (glbs.length) lines.push(`_GLBs made here for web pages: ${glbs.map((f) => f.path).join(", ")}_`, "");
    }
    else {
      lines.push(`**${m.model || "Reply"}**${m.device ? ` on ${m.device}` : ""}:`, "");
      for (const r of m.rounds || []) for (const c of r.calls || []) lines.push(`_Tool: ${c.shown || c.name}_`, "");
      lines.push(m.content || (m.error ? `_${m.error}_` : ""), "");
    }
  }
  downloadText(lines.join("\n"), `${slug(sess.title)}.md`, "text/markdown");
}

// ---------- menus ----------
function openMenu(anchor, items) {
  closeMenu();
  const menu = document.createElement("div");
  menu.className = "menu"; menu.id = "menu"; menu.setAttribute("role", "menu");
  menu.innerHTML = items.map((it) => it.sep ? `<div class="menu-sep"></div>` : it.label ? `<div class="menu-label">${esc(it.label)}</div>`
    : `<button type="button" role="menuitem" class="${it.danger ? "danger" : ""}${it.sub ? " sub" : ""}" data-menu="${it.n}" ${it.disabled ? "disabled" : ""}>${esc(it.text)}</button>`).join("");
  document.body.appendChild(menu);
  const r = anchor.getBoundingClientRect(), mw = menu.offsetWidth, mh = menu.offsetHeight;
  menu.style.left = `${Math.max(8, Math.min(window.innerWidth - mw - 8, r.right - mw))}px`;
  menu.style.top = `${r.bottom + mh + 8 > window.innerHeight ? Math.max(8, r.top - mh - 4) : r.bottom + 4}px`;
  menu._items = items;
  const first = $("button", menu); if (first) first.focus();
}
function closeMenu() { const m = $("#menu"); if (m) m.remove(); }
function menuChoose(n) {
  const m = $("#menu");
  if (!m) return;
  const it = m._items.find((x) => x.n === n);
  closeMenu();
  if (it && it.act) it.act();
}
let menuN = 0;
const mi = (text, act, more = {}) => ({ n: String(++menuN), text, act, ...more });

function chatMenu(anchor, id) {
  const s = chat.sessions.find((x) => x.id === id) || (chat.found || []).find((x) => x.id === id);
  if (!s) return;
  const items = [mi("Open", () => openSession(id)), mi("Rename", () => startRename(id))];
  items.push({ label: "Move to group" });
  for (const g of chat.groups) items.push(mi(g.name + (g.id === s.group ? "  ✓" : ""), () => moveChats([id], g.id), { sub: true, disabled: g.id === s.group }));
  items.push(mi("New group…", () => newGroup([id]), { sub: true }));
  if (s.group) items.push(mi("Out of its group", () => moveChats([id], ""), { sub: true }));
  items.push({ sep: true });
  items.push(mi(s.folder ? `Folder: ${folderName(s.folder)}…` : "Pick a folder for its pages…", () => { if (chat.current !== id) openSession(id).then(openFolderMenu); else openFolderMenu(); }));
  items.push(mi("Export as Markdown", async () => { try { exportChat(await api("GET", `/api/sessions/${id}`)); } catch (e) { toast(e.message, true); } }));
  items.push(mi("Update this chat…", () => updateChatStart(id)));
  items.push(mi("Select several…", () => { chat.selected.add(id); setSelecting(true); }));
  items.push({ sep: true }, mi("Delete", () => deleteChats([id]), { danger: true }));
  openMenu(anchor, items);
}

function groupMenu(anchor, gid) {
  const g = chat.groups.find((x) => x.id === gid);
  if (!g) return;
  const n = chat.sessions.filter((s) => s.group === gid).length;
  openMenu(anchor, [
    mi("New chat in this group", () => newChat(gid)),
    mi(g.notes ? "Notes…" : "Add notes…", () => editGroupNotes(g)),
    mi("Rename", async () => {
      const name = prompt("Rename the group:", g.name);
      if (!name || !name.trim()) return;
      try { await api("PATCH", `/api/chat-groups/${gid}`, { name }); } catch (e) { toast(e.message, true); }
      loadSessions();
    }),
    mi("Move up", () => api("PATCH", `/api/chat-groups/${gid}`, { at: Math.max(0, chat.groups.indexOf(g) - 1) }).then(loadSessions), { disabled: chat.groups.indexOf(g) === 0 }),
    mi("Move down", () => api("PATCH", `/api/chat-groups/${gid}`, { at: chat.groups.indexOf(g) + 1 }).then(loadSessions), { disabled: chat.groups.indexOf(g) === chat.groups.length - 1 }),
    { sep: true },
    mi("Delete the group, keep its chats", async () => {
      try { await api("DELETE", `/api/chat-groups/${gid}`); } catch (e) { toast(e.message, true); }
      loadSessions();
    }),
    mi(`Delete the group and its ${plural(n, "chat")}`, async () => {
      if (!confirm(`Delete “${g.name}” and the ${plural(n, "chat")} in it? This can't be undone.`)) return;
      try { const r = await api("DELETE", `/api/chat-groups/${gid}?chats=delete`); toast(`Deleted ${plural(r.deleted, "chat")}`); } catch (e) { toast(e.message, true); }
      if (chat.current && !chat.sessions.some((s) => s.id === chat.current && s.group !== gid)) { chat.current = null; renderMessages(null); }
      loadSessions();
    }, { danger: true, disabled: !n }),
  ]);
}

function listMenu(anchor) {
  openMenu(anchor, [
    mi("New group…", () => newGroup()),
    mi(chat.selecting ? "Stop selecting" : "Select chats…", () => setSelecting(!chat.selecting)),
  ]);
}

function moveMenu(anchor) {
  const ids = [...chat.selected];
  openMenu(anchor, [{ label: `Move ${plural(ids.length, "chat")} to` },
    ...chat.groups.map((g) => mi(g.name, () => moveChats(ids, g.id))),
    mi("New group…", () => newGroup(ids)), mi("No group", () => moveChats(ids, ""))]);
}

// ---------- the open chat: its title and folder ----------
const folderName = (p) => String(p || "").split("/").filter(Boolean).pop() || p;
function renderChatHead() {
  const s = chat.current ? chat.sess : null;
  const title = s ? s.title : "New chat";
  $("#chat-title").textContent = title;
  $("#chat-title").disabled = !s;
  const folder = s ? s.folder : chat.folder;
  const chip = $("#btn-folder");
  chip.innerHTML = `${FOLDER_ICON}<span>${folder ? esc(folderName(folder)) : "No folder"}</span>`;
  chip.title = folder ? `Pages in this chat load their pictures and files from ${folder}` : "Pick a folder: pages written in this chat can then load the pictures and files in it, and be saved there";
  const nf = s && s.start && s.start.notes && s.start.notes.folder_file;
  if (nf) chip.title += `\nThis chat started with ${nf} from that folder.`;
  // Your notes in this chat (chat_notes.go): on unless switched off for it.
  const off = s ? !!s.no_notes : !!chat.noNotes;
  const notes = $("#btn-notes");
  notes.textContent = off ? "Notes off" : "Notes";
  notes.classList.toggle("set", !off);
  notes.title = off ? "Your notes are switched off for this chat. Click to see or change that."
    : "What this chat gets of your notes (your memory, its group's notes, its folder's notes file). Click to see them or switch them off here.";
  chip.classList.toggle("set", !!folder);
  const g = s ? chat.groups.find((x) => x.id === s.group) : chat.groups.find((x) => x.id === chat.group);
  $("#chat-group").textContent = g ? g.name : "";
  $("#chat-group").hidden = !g;
}

async function setFolder(path) {
  if (!chat.current) { chat.folder = path; renderChatHead(); if (path) toast(`Pages in this chat will use ${folderName(path)}`); return; }
  try {
    const sum = await api("PATCH", `/api/sessions/${chat.current}`, { folder: path });
    chat.sess = sum;
    toast(path ? `Pages in this chat now load files from ${folderName(path)}` : "This chat has no folder now");
    // Pages already showing were opened with the old folder: show them again.
    $$("#messages .code.previewing").forEach((b) => { const p = $(".preview", b); if (p) p.remove(); showPreview(b); });
  } catch (e) { toast(e.message, true); }
  loadSessions();
}

function openFolderMenu() {
  const s = chat.current ? chat.sess : null, folder = s ? s.folder : chat.folder;
  openMenu($("#btn-folder"), [
    { label: folder ? folder : "No folder yet" },
    mi("Choose a folder…", async () => {
      try {
        const r = await api("POST", "/api/pick-folder");
        if (r.path) setFolder(r.path);
      } catch {
        const p = prompt("Type the folder's full path:", folder || "");
        if (p && p.trim()) setFolder(p.trim());
      }
    }),
    mi("Type a path…", () => { const p = prompt("The folder's full path (pages in this chat load files from it):", folder || ""); if (p && p.trim()) setFolder(p.trim()); }),
    mi("Show it in the Finder", () => api("POST", `/api/sessions/${chat.current}/open-page`, { name: "" }).catch((e) => toast(e.message, true)), { disabled: !folder || !chat.current }),
    mi("Open its index.html", () => api("POST", `/api/sessions/${chat.current}/open-page`, { name: "index.html" }).catch((e) => toast(e.message, true)), { disabled: !folder || !chat.current }),
    mi("No folder", () => setFolder(""), { disabled: !folder }),
  ]);
}

async function openSession(id) {
  if (chat.busy) detachStream(); // the reply goes on; this chat picks it up again when opened
  chat.current = id;
  chat.fresh = false;
  chat.sess = chat.sessions.find((s) => s.id === id) || null;
  renderSessions();
  let sess;
  try { sess = await api("GET", `/api/sessions/${id}`); } catch (e) { toast(e.message, true); return; }
  chat.sess = { ...(chat.sess || {}), id: sess.id, title: sess.title, folder: sess.folder || "", group: sess.group || "",
    start: sess.start || null, legacy: !!sess.legacy, note_for: sess.note_for || "", note_tokens: sess.note_tokens || 0,
    tools: !!sess.tools, notes_tokens: sess.notes_tokens || 0, no_notes: !!sess.no_notes, loaded: true };
  renderChatHead();
  renderMessages(sess);
  const pending = sess.messages.find((m) => m.status === "pending" && (m.gen_id || m.task_id));
  if (pending) {
    const els = $$(".msg.assistant", $("#messages"));
    const el = els[els.length - 1];
    if (pending.task_id) attachStream(`/api/task/${pending.task_id}/stream`, liveTask(el), { kind: "task", id: pending.task_id });
    else attachStream(`/api/chat/${pending.gen_id}/stream`, liveMessage(el), { kind: "gen", id: pending.gen_id });
  }
}

function newChat(group = "") {
  if (chat.busy) detachStream();
  chat.current = null; chat.sess = null; chat.fresh = true;
  chat.folder = ""; chat.group = group; chat.noNotes = false;
  renderSessions();
  renderMessages(null);
  $("#prompt").focus();
}

function setBusy(on) {
  const b = $("#btn-send");
  const task = $("#chk-task").checked, loop = task && $("#chk-loop").checked;
  b.textContent = on ? "Stop" : loop ? "Start loop" : task ? "Start task" : "Send";
  b.classList.toggle("primary", !on);
  if (!on) chat.busy = null;
}

// The reply this window is following. Leaving its chat only stops following it:
// the reply goes on in Chimera, and opening the chat again picks it up.
let streamSeq = 0;
function detachStream() {
  if (chat.stream) { chat.stream.abort(); chat.stream = null; }
  streamSeq++;
  chat.busy = null;
  setBusy(false);
}

async function attachStream(url, live, busy) {
  const ctl = new AbortController(), my = ++streamSeq;
  chat.stream = ctl; chat.busy = busy;
  setBusy(true);
  try {
    const res = await fetch(url, { signal: ctl.signal });
    if (res.ok) await readSSE(res, (ev) => live.on(ev));
  } catch { /* finished meanwhile, or left for another chat */ }
  if (my === streamSeq) { chat.stream = null; setBusy(false); }
  loadSessions();
}

// What a chat message goes with: the picked model, and where it may run.
function chatBody(extra) {
  const model = $("#sel-model").value;
  const b = { session_id: chat.current || "", model, target: $("#sel-device").value, private: $("#chk-private").checked, ...extra };
  if (engineFor(model)) { b.thinking = $("#sel-think").value; b.target = ""; b.private = false; }
  if (!chat.current) { if (chat.folder) b.folder = chat.folder; if (chat.group) b.group = chat.group; if (chat.noNotes) b.no_notes = true; }
  return b;
}

// Posts a chat request and streams its reply into el.
async function postReply(url, body, live, base) {
  const ctl = new AbortController(), my = ++streamSeq;
  chat.stream = ctl;
  chat.busy = { kind: url === "/api/task" ? "task" : "gen", id: "starting" };
  setBusy(true);
  try {
    const res = await fetch(url, { method: "POST", headers: { "X-Chimera": "1", "Content-Type": "application/json" }, body: JSON.stringify(body), signal: ctl.signal });
    if (!res.ok) {
      const j = await res.json().catch(() => ({}));
      if (base !== undefined) chat.count = base; // nothing was saved
      live.fail(j.error || "Couldn't send that.");
    } else {
      await readSSE(res, (ev) => live.on(ev));
    }
  } catch {
    if (!ctl.signal.aborted) live.fail("Lost the connection to Chimera.");
  }
  if (my === streamSeq) { chat.stream = null; setBusy(false); }
  loadSessions();
}

async function send() {
  const ta = $("#prompt");
  const text = ta.value.trim();
  const files = chat.files.slice();
  if (!files.length && text.length <= 280 && !text.includes("\n") && /^remember that\s+\S/i.test(text)) { // one short line: for your memory, not the model
    if (await rememberFromChat(text)) { ta.value = ""; autosize(); }
    return;
  }
  if ((!text && !files.length) || chat.busy) return;
  const asTask = $("#chk-task").checked && !$("#task-wrap").hidden;
  const eng = !asTask && attachEngine();
  if (asTask && files.length) { toast("Pictures go to Heads, and files to this computer's own models: untick Long task to send this one.", true); return; }
  if (!attachFits()) { toast(attachHint(), true); return; }
  const body = asTask
    ? { session_id: chat.current || "", goal: text, private: $("#chk-private").checked, loop: $("#chk-loop").checked }
    : chatBody({ message: text });
  if (files.length && !eng) {
    try { body.images = [{ name: files[0].file.name || "picture.png", data: await readBase64(files[0].file) }]; } catch (e) { toast(e.message, true); return; }
  }
  const switches = { turnOff: chat.turnOff, describeOff: chat.describeOff, glbOff: chat.glbOff };
  if (eng && files.length) {
    if (switches.turnOff) body.turntables = false;
    if (switches.describeOff) body.describe = false;
    if (switches.glbOff) body.web_glb = false;
  }
  ta.value = "";
  chat.files = [];
  chat.turnOff = chat.describeOff = chat.glbOff = false; // on again for the next message
  renderAttachments();
  autosize();
  const box = $("#messages");
  const wasEmpty = !!box.querySelector(".chat-empty");
  if (wasEmpty) { box.innerHTML = ""; chat.count = 0; }
  const base = chat.count;
  const mine = { role: "user", content: text };
  if (eng) mine._attaching = files.map((x) => ({ path: x.path, bytes: x.file.size, kind: isPicFile(x.file) ? "picture" : "", url: x.url }));
  else mine._previews = files.map((x) => ({ url: x.url || URL.createObjectURL(x.file), name: x.file.name }));
  const userEl = messageEl(mine, base);
  box.appendChild(userEl);
  const el = messageEl(asTask ? { role: "assistant", status: "pending", content: "", task: { phase: "planning", steps: [] } } : { role: "assistant", status: "pending", content: "", think_level: body.thinking }, base + 1);
  box.appendChild(el);
  chat.count = base + 2;
  box.scrollTop = box.scrollHeight;
  syncRegen();
  const live = asTask ? liveTask(el) : liveMessage(el);
  if (eng && files.length) {
    // Copy the files in first; nothing is sent until they're all there.
    chat.busy = { kind: "gen", id: "starting" };
    setBusy(true);
    const ctl = new AbortController();
    chat.uploadCtl = ctl;
    try {
      body.attachments = await uploadFiles(files, (d, n, sent, total) => live.on({ type: "status",
        reason: n > 1 ? `Copying your files: ${fmtNum(d)} of ${fmtNum(n)} (${fmtBytes(sent)} of ${fmtBytes(total)})…` : `Copying ${files[0].path}…` }), ctl.signal);
    } catch (e) {
      // Nothing was sent: the message and its files go back in the box.
      chat.uploadCtl = null;
      userEl.remove(); el.remove(); chat.count = base;
      if (wasEmpty) renderMessages(null);
      ta.value = text; chat.files = files; Object.assign(chat, switches); renderAttachments(); autosize();
      chat.busy = null; setBusy(false);
      toast(e.message, true);
      return;
    }
    chat.uploadCtl = null;
    const on = live.on;
    live.on = (ev) => { on(ev); if (ev.type === "started") refreshAttached(ev.session_id, base, userEl); };
  } else if (!asTask && !files.length) {
    // The saved message shows the line on your notes it went with, if it had one (chat_notes.go).
    const on = live.on;
    live.on = (ev) => { on(ev); if (ev.type === "started") refreshAttached(ev.session_id, base, userEl); };
  }
  await postReply(asTask ? "/api/task" : "/api/chat", body, live, base);
}

// Writes the last reply again, with the model and thinking picked now.
async function regenerate(el) {
  if (chat.busy || !chat.current) return;
  const body = chatBody({ regenerate: true });
  const fresh = messageEl({ role: "assistant", status: "pending", content: "", think_level: body.thinking }, Number(el.dataset.index));
  el.replaceWith(fresh);
  await postReply("/api/chat", body, liveMessage(fresh));
}

// Changes a message of yours and sends it again: what came after it goes.
function editMessage(el) {
  if (chat.busy || !chat.current) return;
  const m = el._m, idx = Number(el.dataset.index);
  const bubble = $(".bubble", el);
  if (!bubble || el.classList.contains("editing")) return;
  el.classList.add("editing");
  const form = document.createElement("form");
  form.className = "edit-form";
  form.innerHTML = `<textarea class="field" rows="3"></textarea><div class="btn-row"><button class="btn small primary" type="submit">Send again</button><button class="btn small quiet" type="button" data-edit-cancel>Cancel</button><span class="fine">The replies after it are replaced.</span></div>`;
  $("textarea", form).value = m.content;
  const wasHidden = bubble.hidden; // a message of files alone has no words to show
  bubble.hidden = true;
  el.insertBefore(form, bubble.nextSibling);
  const ta = $("textarea", form);
  ta.style.height = Math.min(320, ta.scrollHeight + 4) + "px";
  ta.focus();
  const cancel = () => { form.remove(); bubble.hidden = wasHidden; el.classList.remove("editing"); };
  $("[data-edit-cancel]", form).addEventListener("click", cancel);
  ta.addEventListener("keydown", (e) => { if (e.key === "Escape") cancel(); if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) form.requestSubmit(); });
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const text = ta.value.trim();
    if (!text) return;
    let n = el.nextSibling;
    while (n) { const next = n.nextSibling; n.remove(); n = next; }
    const user = messageEl({ role: "user", content: text, attached: m.attached, attached_in: m.attached_in, files_note: m.files_note, _session: m._session }, idx);
    el.replaceWith(user);
    const body = chatBody({ message: text, edit_at: idx });
    const reply = messageEl({ role: "assistant", status: "pending", content: "", think_level: body.thinking }, idx + 1);
    $("#messages").appendChild(reply);
    chat.count = idx + 2;
    await postReply("/api/chat", body, liveMessage(reply));
  });
}

// ---------- a message's files (Save files) ----------
// Code blocks that are files: a block with its path alone on the line just above it
// (`src/main.js`, **src/main.js**, ### 9.3 `src/main.js`, File: src/main.js), the way
// an engine is asked to hand over files (modelNote in engines.go). A path a few
// lines further up, or in a line with more words ("## 10. Layouts: `src/layouts.js`
// (copy it)"), is offered too but not ticked: the block may be only part of a file.
// A path printed twice counts its later copy, and a block cut off before its closing
// fence can't be saved. The server checks every path again (save_files.go).
const FILE_NAMES = /^(Makefile|Dockerfile|Containerfile|Procfile|Gemfile|Rakefile|Vagrantfile|Jenkinsfile|Caddyfile|Brewfile|LICENSE)$/;
function pathLike(s, spaces) {
  if (!s || s.length > 300 || /^[/~]|^[A-Za-z]:|:\/\/|[\u0000-\u001f#?%:"<>|*`\\]/.test(s) || (!spaces && /\s/.test(s))) return false;
  const segs = s.split("/");
  if (segs.some((g) => !g || g !== g.trim() || g === "." || g === "..")) return false;
  const name = segs[segs.length - 1];
  return /^\.?[^.\s][^/]*\.(?=[A-Za-z0-9]*[A-Za-z])[A-Za-z0-9]{1,10}$/.test(name) || /^\.[\w-]+$/.test(name) || FILE_NAMES.test(name);
}
// The path a line gives the code block under it, if it gives one: { path, loose }.
function labelOf(line) {
  const s = line.trim();
  if (!s || s.length > 400 || /^(`{3,}|~{3,})/.test(s)) return null;
  let core = s.replace(/^#{1,6}\s+/, "").replace(/^(?:[-*+]|\d{1,3}[.)])\s+/, "").replace(/^\d+(?:\.\d+)+\.?\s+/, "")
    .replace(/^(?:file ?name|file|path)\s*:\s*/i, "").replace(/\s*:$/, "").trim();
  const bold = core.match(/^(\*\*|__)(.+)\1$/);
  if (bold) core = bold[2].trim();
  const tick = core.match(/^`([^`]+)`$/);
  if (tick) { if (pathLike(tick[1].trim(), true)) return { path: tick[1].trim(), loose: false }; }
  else if (pathLike(core, !!bold)) return { path: core, loose: false };
  // More words around one path, in backticks or bold.
  const named = [...s.matchAll(/`([^`\n]+)`|\*\*([^*\n]+)\*\*/g)].map((x) => (x[1] || x[2]).trim()).filter((p) => pathLike(p, true));
  return named.length && named.every((p) => p === named[0]) ? { path: named[0], loose: true } : null;
}
function fileBlocks(src) {
  const lines = String(src || "").replace(/\r\n?/g, "\n").split("\n"), found = [];
  let after = -1; // the last line of the block before: a label is never looked for past it
  for (let i = 0; i < lines.length;) {
    const f = lines[i].match(/^(\s{0,3})(`{3,}|~{3,})\s*([\w+#.-]*)/); // as md() reads fences
    if (!f) { i++; continue; }
    const fence = f[2], indent = f[1].length, start = i, code = [];
    const close = new RegExp(`^\\s{0,3}\\${fence[0]}{${fence.length},}\\s*$`);
    let closed = false;
    for (i++; i < lines.length; i++) {
      if (close.test(lines[i])) { closed = true; i++; break; }
      code.push(indent ? lines[i].replace(new RegExp(`^ {0,${indent}}`), "") : lines[i]);
    }
    let label = null, words = 0;
    for (let k = start - 1; k > after && words < 12; k--) {
      if (!lines[k].trim()) continue;
      const l = labelOf(lines[k]);
      if (l) { label = { ...l, loose: l.loose || words > 0, line: lines[k].trim() }; break; }
      if (/^ {0,3}#{1,6}\s/.test(lines[k])) break; // a heading with no path: another section's
      words++;
    }
    after = i - 1;
    if (label) found.push({ path: label.path, loose: label.loose, label: label.line, lang: f[3].toLowerCase(), content: code.join("\n") + "\n", lines: code.length, closed });
  }
  const key = (b) => b.path.replace(/\\/g, "/").toLowerCase(); // most Mac disks don't tell case apart
  return found.filter((b, k) => !found.slice(k + 1).some((x) => key(x) === key(b)))
    .map((b) => ({ ...b, copies: found.filter((x) => key(x) === key(b)).length }));
}
const isScriptPath = (p) => /\.(command|sh)$/i.test(p);
function setSaveFiles(tools, content) {
  const btn = tools && $('[data-msg-act="save-files"]', tools);
  if (!btn) return;
  const fb = content ? fileBlocks(content) : [];
  btn.hidden = !fb.length;
  if (!fb.length) return;
  const sure = fb.filter((b) => !b.loose && b.closed).length;
  btn.textContent = sure ? `Save ${plural(sure, "file")}` : "Save files…";
  btn.title = "Save the code blocks that have a file's path above them into this chat's folder";
}
async function openSaveFiles(el) {
  const m = el._m, sid = (m && m._session) || chat.current;
  const blocks = m ? fileBlocks(m.content) : [];
  if (!sid || !blocks.length) return;
  const box = document.createElement("div");
  box.className = "overlay save-files";
  box.innerHTML = `<div class="dialog files-dialog" role="dialog" aria-modal="true" aria-labelledby="sf-title">
    <h2 class="dialog-title" id="sf-title">Save files to the chat's folder</h2>
    <p class="sf-where">Looking in the chat's folder…</p><ul class="sf-list"></ul>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-sf="cancel">Cancel</button><button type="button" class="btn primary" data-sf="save" disabled>Save</button></div></div>`;
  document.body.appendChild(box);
  const where = $(".sf-where", box), list = $(".sf-list", box), save = $('[data-sf="save"]', box), cancel = $('[data-sf="cancel"]', box);
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); });
  cancel.addEventListener("click", close);
  const whole = blocks.filter((b) => b.closed);
  let check = { folder: (chat.sess && chat.sess.folder) || "", results: [] };
  if (whole.length) {
    try { check = await api("POST", `/api/sessions/${sid}/save-files`, { dry: true, files: whole.map((b) => ({ path: b.path, content: b.content })) }); }
    catch (e) { where.textContent = e.message; where.classList.add("err"); return; }
  }
  const state = new Map(whole.map((b, k) => [b, check.results[k] || {}]));
  where.innerHTML = check.folder ? `Into <code>${esc(check.folder)}</code>` : "This chat has no folder yet: saving makes one for it in Documents › Chimera.";
  list.innerHTML = blocks.map((b, k) => {
    const r = state.get(b) || {}, can = b.closed && (r.status === "new" || r.status === "changed");
    const what = !b.closed ? `<span class="err">cut off before its end, so it can't be saved</span>`
      : r.status === "refused" ? `<span class="err">${esc(r.reason || "can't be saved there")}</span>`
      : r.status === "same" ? "already in the folder, the same"
      : r.status === "changed" ? `<span class="warn">replaces the different one there (${plural(r.lines || 0, "line")})</span>` : "new";
    const label = b.label.length > 110 ? b.label.slice(0, 107) + "…" : b.label;
    return `<li class="sf-row${can ? "" : " off"}" data-k="${k}">
      <label class="sf-main"><input type="checkbox" data-pick ${can && !b.loose ? "checked" : ""} ${can ? "" : "disabled"}>
        <code>${esc(b.path)}</code><span class="sf-meta">${plural(b.lines, "line")}${b.copies > 1 ? `, the later of ${b.copies} copies` : ""} · ${what}</span></label>
      ${b.loose && can ? `<p class="sf-why">Found in “${esc(label)}”: tick it if this block is the whole file.</p>` : ""}
      ${can && isScriptPath(b.path) ? `<label class="sf-run"><input type="checkbox" data-run ${r.runs ? "checked" : ""}> Let it run when double-clicked${r.runs ? " (it does now)" : ""}</label>` : ""}
    </li>`;
  }).join("");
  const picked = () => $$(".sf-row", list).filter((li) => $("[data-pick]", li).checked).map((li) => blocks[Number(li.dataset.k)]);
  const count = () => {
    const p = picked(), replacing = p.filter((b) => state.get(b).status === "changed").length;
    save.disabled = !p.length;
    save.textContent = !p.length ? "Save" : `Save ${plural(p.length, "file")}${replacing ? `, replacing ${replacing}` : ""}`;
  };
  list.addEventListener("change", count);
  count();
  save.focus();
  save.addEventListener("click", async () => {
    const files = picked().map((b) => {
      const run = $(`.sf-row[data-k="${blocks.indexOf(b)}"] [data-run]`, list);
      return { path: b.path, content: b.content, replace: state.get(b).status === "changed", run: !!(run && run.checked) };
    });
    save.disabled = true; save.textContent = "Saving…";
    let res;
    try { res = await api("POST", `/api/sessions/${sid}/save-files`, { files }); }
    catch (e) { toast(e.message, true); count(); return; }
    const says = { saved: "saved", same: "already there, the same", skipped: "left as it was", refused: "not saved", failed: "not saved" };
    const done = res.results.filter((r) => r.status === "saved" || r.status === "same").length;
    where.innerHTML = `${done ? `Saved in <code>${esc(res.folder)}</code>` : "Nothing was saved."}`;
    list.innerHTML = res.results.map((r) => `<li class="sf-row${r.status === "saved" || r.status === "same" ? "" : " off"}"><span class="sf-main"><code>${esc(r.path)}</code>
      <span class="sf-meta">${esc(says[r.status] || r.status)}${r.runs ? ", runs when double-clicked" : ""}${r.reason ? `: <span class="${r.status === "saved" || r.status === "same" ? "warn" : "err"}">${esc(r.reason)}</span>` : ""}</span></span></li>`).join("");
    save.remove();
    cancel.textContent = "Done";
    cancel.insertAdjacentHTML("beforebegin", `<button type="button" class="btn quiet" data-sf="show">Show the folder</button>`);
    $('[data-sf="show"]', box).addEventListener("click", () => api("POST", `/api/sessions/${sid}/open-page`, {}).catch((e) => toast(e.message, true)));
    cancel.focus();
    if (chat.current === sid && chat.sess && chat.sess.folder !== res.folder) { chat.sess.folder = res.folder; renderChatHead(); loadSessions(); }
  });
}

async function msgAction(t) {
  const el = t.closest(".msg");
  if (!el || !el._m) return;
  switch (t.dataset.msgAct) {
    case "copy": copyText(el._m.content || "", "Copied"); break;
    case "regen": regenerate(el); break;
    case "edit": editMessage(el); break;
    case "save-files": openSaveFiles(el); break;
    case "unfold": {
      const b = $(".bubble", el), open = b.classList.toggle("folded") === false;
      t.textContent = open ? "Show less" : `Show all ${fmtNum((el._m.content || "").split("\n").length)} lines`;
      break;
    }
  }
}

async function stopGen() {
  if (chat.uploadCtl) { chat.uploadCtl.abort(); return; }
  const b = chat.busy;
  if (!b || b.id === "starting") return;
  const path = b.kind === "task" ? `/api/task/${b.id}/cancel` : `/api/chat/${b.id}/cancel`;
  try { await api("POST", path); } catch (e) { toast(e.message, true); }
}

function autosize() {
  const ta = $("#prompt");
  ta.style.height = "auto";
  ta.style.height = Math.min(240, ta.scrollHeight + 2) + "px";
}

function lendingDevices() {
  return S.network.joined ? S.network.devices.filter((d) => d.online && d.lending && d.ollama_ok) : [];
}

// ---------- engines (this computer's own models outside Ollama) ----------
const engineFor = (value) => (S && S.engines || []).find((e) => e.model === value);
const driveName = (p) => (/^\/Volumes\/([^/]+)/.exec(p || "") || [])[1] || (p ? "this computer's drive" : "");
function engineLine(e) {
  switch (e.status) {
    case "stopped": return `${e.name} starts when you send${e.model_path ? `, reading the model from ${driveName(e.model_path)}` : ""}. It stops after ${e.idle_minutes} minutes unused.`;
    case "starting": return `Starting ${e.name}…`;
    case "ready": return e.busy ? `${e.name} is writing.` : `${e.name} is ready${e.external ? " (started outside Chimera)" : e.ready_secs ? ` (it took ${fmtDur(e.ready_secs)} to start)` : ""}. It stops after ${e.idle_minutes} minutes unused.`;
    case "stopping": return `Stopping ${e.name}…`;
    default: return e.error || "Something went wrong.";
  }
}
const engineLED = (e) => (e.status === "ready" ? "ice" : e.status === "starting" || e.status === "stopping" ? "amber" : e.status === "stopped" ? "off" : "brick");
function renderEngineLine(e) {
  const box = $("#engine-line");
  if (!e) { box.hidden = true; return; }
  box.hidden = false;
  let btn = "";
  if (e.status === "ready" && !e.external) btn = `<button type="button" class="link small" data-engine-stop="${esc(e.id)}">Stop it now</button>`;
  else if (e.status === "stopped") btn = `<button type="button" class="link small" data-engine-start="${esc(e.id)}">Start it now</button>`;
  else if (e.status === "error" || e.status === "missing") btn = `<button type="button" class="link small" data-engine-start="${esc(e.id)}">Try again</button>`;
  const lending = S.lending && S.lending.state && S.lending.state !== "disconnected";
  setHTML(box, `<span class="led ${engineLED(e)}"></span><span>${esc(engineLine(e))}</span>${btn}${e.waiting ? `<span class="warn">${esc(e.waiting)}</span>` : ""}${lending ? `<span class="warn">Lending is on, so someone's job could use this computer's memory while it runs.</span>` : ""}`);
}
// ---------- an engine's window (the Context slider) ----------
const ctxWordK = (n) => (n >= 1048576 ? `${+(n / 1048576).toFixed(2)}M` : `${Math.round(n / 1024)}K`);
const ctxNum = (n) => (n >= 1024 ? `${(n / 1024).toFixed(n >= 102400 ? 0 : 1)}K` : String(Math.max(0, n))); // K = 1,024, as the window's own label
function ctxSteps(e) {
  const max = e.max_context || 1048576;
  const steps = (e.context_steps || []).filter((n) => n <= max);
  if (!steps.includes(e.context)) steps.push(e.context);
  return steps.sort((a, b) => a - b);
}
// About how many tokens the chat sends, counted the way Chimera counts it (3 characters
// a token, 64 more a message; a message's file notes; replies without their thinking,
// unless the engine has tools: then with it, their tool rounds and each message's room line).
function chatTokens(tools) {
  const est = (s) => Math.floor((s || "").length / 3) + 64;
  const msgs = $$("#messages .msg").map((el) => el._m).filter(Boolean)
    .filter((m) => !(m.role === "assistant" && (m.status === "pending" || m.status === "error" || (!(m.content || "").trim() && !(tools && (m.rounds || []).length)))));
  let n = 0, last = msgs.slice(-40);
  if (msgs.length > 40) while (last.length && last[0].role !== "user") last = last.slice(1); // as Chimera sends it (lastForty)
  const thinkOff = $("#sel-think").value === "off"; // the template leaves earlier thinking out then
  for (const m of last) {
    let t = m.content || "";
    if (m.role === "user" && m.files_note) t = t ? `${t}\n\n${m.files_note}` : m.files_note;
    if (m.role === "user" && m.notes_line) t = t ? `${t}\n\n${m.notes_line}` : m.notes_line;
    n += est(t);
    if (!tools) continue;
    if (m.role === "user" && m.room_line) n += 64;
    if (m.thinking && !thinkOff) n += est(m.thinking) - 64;
    for (const r of m.rounds || []) {
      n += est((r.thinking || "") + (r.text || ""));
      for (const c of r.calls || []) n += est(c.name + JSON.stringify(c.args || {})) + est(c.result);
    }
  }
  const draft = $("#prompt").value;
  if (draft.trim()) n += Math.floor(draft.length / 3) + 64;
  return n;
}
function renderContext(e, preview) {
  const wrap = $("#ctx-wrap"), line = $("#ctx-line"), range = $("#ctx-range");
  if (!e) { wrap.hidden = true; line.hidden = true; return; }
  wrap.hidden = false; line.hidden = false;
  const steps = ctxSteps(e);
  if (!preview && range._drag && range._steps) preview = range._steps[Number(range.value)]; // a refresh mid-drag keeps the drag
  const ctx = preview || e.context;
  if (!range._drag) {
    range.max = String(steps.length - 1);
    range.value = String(Math.max(0, steps.indexOf(e.context)));
    range._steps = steps; range._for = e.id;
  }
  $("#ctx-val").textContent = ctxWordK(ctx);
  // With Chimera's note to the model, as this chat sends it: a chat from before notes has
  // the old note and no tools; one that started has its own (chat_notes.go).
  const cs = chat.current && chat.sess && chat.sess.loaded && chat.sess.id === chat.current ? chat.sess : null;
  let tools = !!e.tools, noteT = e.note_tokens || 0;
  if (cs && cs.legacy) { tools = false; noteT = e.legacy_note_tokens || 0; }
  else if (cs && cs.note_for === e.id) { tools = !!cs.tools; noteT = cs.note_tokens || 0; }
  else noteT += cs ? cs.notes_tokens || 0 : chat.noNotes ? 0 : S.notes_tokens || 0;
  const used = chatTokens(tools) + noteT, left = ctx - used - 512;
  const pct = Math.min(100, Math.round((100 * used) / ctx));
  const level = $("#sel-think").value;
  let cls = "", warn = "";
  if (left < 1024) { cls = "full"; warn = `<span class="err">Too long for a ${ctxWordK(ctx)} window: raise Context.</span>`; }
  else if (left < 32768 && (level === "high" || level === "max")) { cls = "tight"; warn = `<span class="warn">On ${level === "max" ? "Max" : "High"}, thinking alone can take tens of thousands of tokens.</span>`; }
  const files = chat.files && chat.files.length ? ", plus notes on the files you attach" : "";
  let restart = "";
  if (e.running_context && e.running_context !== ctx) restart = ` ${esc(e.name)} is running with ${ctxWordK(e.running_context)}; your next message restarts it with ${ctxWordK(ctx)} (about 1 to 2 minutes).`;
  else if (preview && preview !== e.context) restart = " Let go to set it.";
  setHTML(line, `<span class="ctx-bar ${cls}" title="${pct}% of the window"><span style="width:${pct}%"></span></span>`
    + `<span>This chat: about ${ctxNum(used)} of ${ctxWordK(ctx)} tokens${files}. ${left > 0 ? `${ctxNum(left)} left for thinking and the answer.` : "No room left."}${restart}</span>${warn}`);
}
async function setContext(id, tokens) {
  try {
    const v = await api("POST", `/api/engines/${id}/settings`, { context: tokens });
    toast(v.running_context && v.running_context !== v.context
      ? `Window set to ${ctxWordK(v.context)}. ${v.name} restarts with it on your next message.`
      : `Window set to ${ctxWordK(v.context)}.`);
  } catch (err) { toast(err.message, true); }
}

function renderEngines() {
  const box = $("#engines"), wrap = $("#engines-wrap");
  if (!box) return;
  const list = (S.engines || []);
  wrap.hidden = !list.length;
  setHTML(box, list.map((e) => {
    const bits = [`up to <b>${ctxWord(e.context)}</b> context`, `answers up to ${ctxWord(e.max_tokens)} tokens`];
    if (e.thinking && e.thinking.length) bits.push(`thinking ${esc(e.thinking.join(", "))}`);
    let btn = "";
    if (e.status === "ready" && !e.external) btn = `<button class="btn small quiet" data-engine-stop="${esc(e.id)}">Stop</button>`;
    else if (e.status === "stopped" || e.status === "error" || e.status === "missing") btn = `<button class="btn small quiet" data-engine-start="${esc(e.id)}">Start</button>`;
    return `<div class="inst"><span class="iname">${esc(e.name)}</span><span><span class="ifit"><span class="led ${engineLED(e)}"></span>${esc(e.status === "ready" && e.busy ? "writing" : e.status)}</span> ${btn}</span>
      <span class="imeta">${e.note ? esc(e.note) + ". " : ""}${esc(engineLine(e))}<br>${bits.join(", ")}. Only your own chats on this computer use it: it's never lent.${e.waiting ? `<br><span class="warn">${esc(e.waiting)}</span>` : ""}</span></div>`;
  }).join(""));
}

// ---------- drives: stripes and fast drives for engines' models (drives.go) ----------
// The list is asked for while the Models page is open (every few seconds: drives
// come and go); what the drives are doing (a stripe being made, a model copied)
// streams in with the state, as S.drive_job.
const drv = { view: null, picked: new Map(), timer: 0, loading: false, job: "" };
const fmtDisk = (n) => { n = Number(n || 0); return n >= 1e12 ? `${(n / 1e12).toFixed(1)} TB` : n >= 1e9 ? `${Math.round(n / 1e9)} GB` : n >= 1e6 ? `${Math.round(n / 1e6)} MB` : n >= 1e3 ? `${Math.round(n / 1e3)} KB` : `${n} bytes`; };
const fmtRate = (bps) => `${(Number(bps || 0) / 1e9).toFixed(1)} GB/s`;
const fmtWhen = (iso) => { try { return new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }); } catch { return ""; } };

async function loadDrives(fresh) {
  if (drv.loading) return;
  drv.loading = true;
  try { drv.view = await api("GET", `/api/drives${fresh ? "?fresh=1" : ""}`); }
  catch (e) { drv.view = { supported: true, error: e.message, stripes: [], drives: [], engines: [] }; }
  finally { drv.loading = false; }
  renderDrives();
}
function drivePoll(on) {
  clearInterval(drv.timer);
  drv.timer = 0;
  if (!on) return;
  loadDrives(false);
  drv.timer = setInterval(() => { if (!document.hidden) loadDrives(false); }, 4000);
}

// A drive's line: what it is, how it's plugged in.
function linkWords(d) {
  const l = d.link || {};
  if (l.kind === "Thunderbolt") return `${l.device ? `in an ${esc(l.device)} ` : ""}on Thunderbolt bus ${l.bus}${l.speed ? `, ${esc(l.speed)}` : ""}${l.shared ? `, sharing it with ${plural(l.shared, "other device")}` : ""}`;
  if (l.kind === "USB") return "on USB";
  if (l.kind === "Disk Image") return "a test disk image";
  return l.kind ? `on ${esc(l.kind)}` : "";
}
// What's wrong with these drives together, in a stripe or about to be one.
function stripeWarnings(drives) {
  const out = [], buses = new Map();
  for (const d of drives) if (d.link && d.link.bus >= 0) buses.set(d.link.bus, (buses.get(d.link.bus) || 0) + 1);
  for (const [bus, n] of buses) if (n > 1) out.push(`${n} of them share Thunderbolt bus ${bus}, so together they read no faster than that one link. Plug each into its own port: on a Mac each Thunderbolt port is its own bus.`);
  const speeds = [...new Set(drives.map((d) => d.link && d.link.gbps).filter(Boolean))];
  if (speeds.length > 1) out.push(`They're linked at different speeds (${speeds.sort((a, b) => a - b).map((s) => `${s} Gb/s`).join(" and ")}): a stripe goes at the pace of the slowest one.`);
  if (drives.some((d) => d.link && d.link.kind === "USB")) out.push("USB drives read at about 1 GB/s: a stripe of them is still slower than one Thunderbolt drive.");
  if (drives.some((d) => !d.ssd && d.link && d.link.kind !== "Disk Image")) out.push("A spinning disk is far too slow for a model read from the drive.");
  const sizes = [...new Set(drives.map((d) => d.size))];
  if (sizes.length > 1) out.push(`They aren't the same size: a stripe uses only ${fmtDisk(Math.min(...sizes))} of each, the size of the smallest.`);
  return out;
}
function volumeWords(v) {
  if (!v.mount) return `${esc(v.name || v.device)}, not mounted${v.used ? `, ${fmtDisk(v.used)} on it` : ""}`;
  return `${fmtDisk(v.used)} used, ${fmtDisk(v.free)} free`;
}
function speedWords(v) {
  const r = v.speed;
  if (!r || !r.read) return "";
  return ` · reads <b>${fmtRate(r.read)}</b>${r.write ? `, writes ${fmtRate(r.write)}` : ""} <span class="drv-when" title="${esc(r.how)}${r.busy ? `, while ${esc(r.busy)} was reading from it` : ""}">(${esc(fmtWhen(r.at))})</span>`;
}
// The engines' models on a volume, and an offer to copy one there.
function modelWords(D, v, label) {
  const lines = (v.models || []).map((m) => {
    const e = (D.engines || []).find((x) => x.id === m.engine);
    if (m.loads) return `<b>${esc(m.name)}</b> loads its model from here (${fmtDisk(m.bytes)})${e && e.running ? ", and it's running now" : ""}.`;
    return `A copy of <b>${esc(m.name)}</b>'s model is here (${fmtDisk(m.bytes)}), used when ${esc(e && e.where || "its other drive")} isn't plugged in.`;
  });
  let offer = "";
  if (v.mount && v.mount !== "/") {
    for (const e of D.engines || []) {
      if (!e.path || (v.models || []).some((m) => m.engine === e.id)) continue;
      const margin = Math.min(2 ** 30, Math.max(2 ** 26, e.bytes / 100)); // as copyMargin in drives.go
      if (v.free && v.free < e.bytes + margin) { lines.push(`<span class="fine">There's no room here for ${esc(e.name)}'s model (${fmtDisk(e.bytes)}).</span>`); continue; }
      offer += `<button class="btn small" data-drv="copy" data-engine="${esc(e.id)}" data-mount="${esc(v.mount)}" data-label="${esc(label)}">Copy ${esc(e.name)} here</button>`;
    }
  }
  return (lines.length ? `<div class="drv-models">${lines.join("<br>")}</div>` : "") + (offer ? `<div class="drv-offer">${offer}</div>` : "");
}
const testBtn = (mount) => `<button class="btn small quiet" data-drv="test" data-mount="${esc(mount)}">Test speed</button>`;

function renderDrives() {
  const wrap = $("#drives-wrap"), box = $("#drives");
  if (!wrap) return;
  const D = drv.view;
  const has = D && (D.error || (D.engines || []).length || (D.drives || []).length || (D.stripes || []).length);
  wrap.hidden = !D || !(D.supported ? has : (S && S.engines && S.engines.length));
  if (wrap.hidden) return;
  renderDriveJob();
  if (!D.supported) { setHTML(box, `<p class="fine">${esc(D.why)}</p>`); return; }
  if (D.error) { setHTML(box, `<p class="fine err">${esc(D.error)}</p>`); return; }
  const running = S && S.drive_job && S.drive_job.state === "running";
  const parts = D.waiting ? [`<p class="fine warn">${esc(D.waiting)}</p>`] : [];
  for (const s of D.stripes || []) {
    const v = (s.volumes || [])[0];
    const led = s.status === "Online" ? "ice" : s.status === "Failed" ? "brick" : "amber";
    const n = s.members.length + s.missing;
    let acts = "";
    if (v && v.mount) acts += testBtn(v.mount) + `<button class="btn small quiet" data-drv="eject" data-stripe="${esc(s.uuid)}" data-key="${esc(s.key)}" data-label="${esc(s.name)}">Eject</button>`;
    else if (s.status === "Online" && s.device) acts += `<button class="btn small" data-drv="mount" data-stripe="${esc(s.uuid)}">Mount</button>`;
    if (s.status === "Online" && !s.missing && s.level === "Stripe") acts += `<button class="btn small quiet danger" data-drv="split" data-stripe="${esc(s.uuid)}">Take apart…</button>`;
    let state = "";
    if (s.status !== "Online") state = `<div class="warn">${s.missing ? `${plural(s.missing, "of its drives isn't", "of its drives aren't")} plugged in: plug ${s.missing === 1 ? "it" : "them"} in and ${esc(s.name)} comes back.` : `macOS says it's ${esc(s.status.toLowerCase())}.`}</div>`;
    else if (v && !v.mount) state = `<div class="warn">It's plugged in but not mounted.</div>`;
    const warns = stripeWarnings(s.members).map((w) => `<div class="warn">${esc(w)}</div>`).join("");
    parts.push(`<div class="drv stripe">
      <div class="drv-head"><span class="led ${led}"></span><span class="drv-name">${esc(s.name)}</span><span class="drv-kind">${s.level === "Stripe" ? `Stripe of ${plural(n, "drive")}` : esc(s.level)} · ${fmtDisk(s.size)}</span><span class="drv-acts">${running ? "" : acts}</span></div>
      ${v && v.mount ? `<div class="drv-line">${volumeWords(v)}${speedWords(v)}</div>` : ""}
      <ul class="drv-members">${s.members.map((m) => `<li>${esc(m.name)} ${linkWords(m)}</li>`).join("")}${s.missing ? `<li class="off">${plural(s.missing, "drive")} not plugged in</li>` : ""}</ul>
      ${state}${warns}${v && !running ? modelWords(D, v, s.name) : v ? modelWords(D, { ...v, mount: "" }, s.name) : ""}
    </div>`);
  }
  for (const a of D.away || []) {
    const e = (D.engines || []).filter((x) => a.engines.includes(x.name));
    const now = e.map((x) => x.path ? `${esc(x.name)} loads its model from ${esc(x.where)} until it is` : `${esc(x.name)} has no other copy of its model here, so it can't start until it is`).join("; ");
    parts.push(`<div class="drv away"><div class="drv-head"><span class="led off"></span><span class="drv-name">${esc(a.name)}</span><span class="drv-kind">isn't plugged in</span></div><div class="drv-line">${now}.</div></div>`);
  }
  // Drives on their own: pick two or more for a stripe.
  const free = (D.drives || []);
  for (const d of free) {
    const pick = drv.picked.get(d.id);
    if (pick && (!d.can_stripe || pick !== d.key)) drv.picked.delete(d.id);
  }
  for (const d of free) {
    const vols = d.volumes || [];
    const what = vols.length ? vols.map((v) => `${esc(v.name || v.device)}${v.mount ? `: ${volumeWords(v)}${speedWords(v)}` : `, not mounted${v.used ? ` (${fmtDisk(v.used)} on it)` : ""}`}`).join("<br>") : esc(d.note || "Nothing on it that macOS can read.");
    const ejectable = vols.some((v) => v.mount);
    const acts = running ? "" : (vols.filter((v) => v.mount).map((v) => testBtn(v.mount)).join("") + (ejectable ? `<button class="btn small quiet" data-drv="eject" data-drive="${esc(d.id)}" data-key="${esc(d.key)}" data-label="${esc(vols[0].name || d.name)}">Eject</button>` : ""));
    parts.push(`<div class="drv one${drv.picked.has(d.id) ? " picked" : ""}">
      <div class="drv-head">${d.can_stripe ? `<input type="checkbox" class="drv-pick" data-drv-pick="${esc(d.id)}" data-key="${esc(d.key)}" ${drv.picked.has(d.id) ? "checked" : ""} ${running ? "disabled" : ""} aria-label="Pick ${esc(d.name)} for a stripe">` : `<span class="led off"></span>`}
        <span class="drv-name">${esc(d.name)}</span><span class="drv-kind">${fmtDisk(d.size)}${linkWords(d) ? ` · ${linkWords(d)}` : ""}</span><span class="drv-acts">${acts}</span></div>
      <div class="drv-line">${what}</div>
      ${d.why ? `<div class="fine">Can't go into a stripe: ${esc(d.why)}.</div>` : ""}
      ${running ? "" : vols.filter((v) => v.mount).map((v) => modelWords(D, v, v.name || d.name)).join("")}
    </div>`);
  }
  if (D.internal) {
    const v = D.internal.volumes[0];
    parts.push(`<div class="drv internal">
      <div class="drv-head"><span class="led ice"></span><span class="drv-name">The internal drive</span><span class="drv-kind">${esc(D.internal.name)} · ${fmtDisk(v.size)}</span><span class="drv-acts">${running ? "" : testBtn("/")}</span></div>
      <div class="drv-line">${fmtDisk(v.free)} free${speedWords(v)}</div>${modelWords(D, v, "the internal drive")}</div>`);
  }
  const can = free.filter((d) => d.can_stripe);
  const n = drv.picked.size;
  let make;
  if (can.length >= 2) make = `<div class="drv-make"><span>${n >= 2 ? `${plural(n, "drive")} picked.` : n === 1 ? "Pick one more drive (or more)." : "Tick two drives or more to make them one stripe: together they read about as fast as all of them added up."}</span>
      <button class="btn small${n >= 2 ? " primary" : ""}" data-drv="make" ${n >= 2 && !running ? "" : "disabled"}>Make a stripe${n >= 2 ? ` of ${n}` : ""}…</button></div>`;
  else make = `<p class="fine">To make a stripe, plug in two drives or more that hold nothing you need, each into its own Thunderbolt port. Two fast drives striped read about twice as fast as one, so an engine that reads its model from the drive answers faster.</p>`;
  setHTML(box, parts.join("") + make);
}

function renderDriveJob() {
  const box = $("#drives-job");
  if (!box) return;
  const j = S && S.drive_job;
  if (!j) { setHTML(box, ""); return; }
  if (drv.job && drv.job !== `${j.id}:${j.state}` && j.state !== "running") loadDrives(true); // it's done: look again
  drv.job = `${j.id}:${j.state}`;
  if (j.state === "running") {
    let line = esc(j.line || "");
    let bar = "";
    if (j.total) {
      const pct = Math.min(100, Math.floor((100 * j.done) / j.total));
      const what = { copy: "Copying", read: "Reading the original", check: "Checking the copy" }[j.phase] || "Working";
      const left = j.rate > 0 ? ` · about ${fmtDur((j.total - j.done) / j.rate)} to go${j.phase === "copy" ? ", then the check" : ""}` : "";
      line = `${what}: ${fmtDisk(j.done)} of ${fmtDisk(j.total)}${j.rate ? ` at ${fmtRate(j.rate)}` : ""}${left}`;
      bar = `<span class="pull-bar"><span style="width:${pct}%"></span></span>`;
    }
    setHTML(box, `<div class="drv-job"><div class="drv-head"><span class="led amber pulse"></span><span class="drv-name">${esc(j.title)}</span><span class="drv-acts">${j.can_stop ? `<button class="btn small quiet" data-drv="stop">Stop</button>` : ""}</span></div>
      <div class="drv-line">${line}</div>${bar}</div>`);
    return;
  }
  let next = "";
  if (j.state === "done" && j.kind === "stripe" && j.volume && drv.view) {
    next = (drv.view.engines || []).filter((e) => e.path).map((e) => `<button class="btn small primary" data-drv="copy" data-engine="${esc(e.id)}" data-mount="${esc(j.volume)}" data-label="${esc(j.volume.split("/").pop())}">Copy ${esc(e.name)} onto it</button>`).join("");
  }
  const led = j.state === "done" ? "ice" : j.state === "stopped" ? "off" : "brick";
  setHTML(box, `<div class="drv-job ${esc(j.state)}"><div class="drv-head"><span class="led ${led}"></span><span class="drv-name">${esc(j.title)}</span><span class="drv-acts">${next}<button class="btn small quiet" data-drv="dismiss" data-id="${j.id}">OK</button></span></div>
    <div class="drv-line${j.state === "failed" ? " err" : ""}">${esc(j.state === "done" ? j.result : j.error)}</div></div>`);
}

// A name for a new stripe, after its drives ("Envoy Ultra" makes EnvoyStripe), not one in use.
function stripeName(drives) {
  const word = ((drives[0].link && drives[0].link.device) || drives[0].name || "Fast").split(/\s+/)[0].replace(/[^A-Za-z0-9]/g, "") || "Fast";
  const taken = new Set([...(drv.view.stripes || []).map((s) => s.name.toLowerCase()), ...(drv.view.away || []).map((a) => a.name.toLowerCase())]);
  for (const d of drv.view.drives || []) for (const v of d.volumes || []) taken.add(String(v.name || "").toLowerCase());
  let name = `${word}Stripe`;
  for (let i = 2; taken.has(name.toLowerCase()); i++) name = `${word}Stripe${i}`;
  return name;
}

function driveDialog(html, onOK) {
  const box = document.createElement("div");
  box.className = "overlay drv-dialog";
  box.innerHTML = `<div class="dialog" role="dialog" aria-modal="true">${html}</div>`;
  document.body.appendChild(box);
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); });
  $('[data-dlg="cancel"]', box).addEventListener("click", close);
  $('[data-dlg="ok"]', box).addEventListener("click", async () => {
    const ok = $('[data-dlg="ok"]', box);
    ok.disabled = true;
    try { await onOK(box); close(); }
    catch (e) { ok.disabled = false; const err = $(".dlg-err", box); if (err) { err.textContent = e.message; err.hidden = false; } else toast(e.message, true); }
  });
  return box;
}

function openMakeStripe() {
  const D = drv.view;
  const picked = (D.drives || []).filter((d) => drv.picked.has(d.id));
  if (picked.length < 2) return;
  const size = Math.min(...picked.map((d) => d.size)) * picked.length;
  const warns = stripeWarnings(picked);
  const lost = picked.map((d) => {
    const vols = (d.volumes || []).filter((v) => v.name);
    const on = vols.length ? vols.map((v) => `<b>${esc(v.name)}</b>${v.used ? `, ${fmtDisk(v.used)} used` : ""}`).join("; ") : "nothing on it";
    return `<li>${esc(d.name)} (${fmtDisk(d.size)}, ${linkWords(d)}): ${on}</li>`;
  }).join("");
  const box = driveDialog(`<h2 class="dialog-title">Make a stripe of ${plural(picked.length, "drive")}</h2>
    <label class="drv-field">Its name <input class="field" data-dlg="name" value="${esc(stripeName(picked))}" maxlength="30" spellcheck="false"></label>
    <p><b class="err">These drives are erased, and everything on them is lost:</b></p><ul class="drv-lost">${lost}</ul>
    <p>Together they make one ${fmtDisk(size)} drive that reads about ${picked.length}× as fast as one of them. If one of them fails, everything on the stripe is lost, and it works only with all ${picked.length} plugged in: keep the model on another drive too. Chimera goes on using that copy whenever the stripe isn't there.</p>
    ${warns.map((w) => `<p class="warn">${esc(w)}</p>`).join("")}
    <label class="drv-confirm"><input type="checkbox" data-dlg="erase"> Erase these ${plural(picked.length, "drive")}</label>
    <p class="dlg-err err" hidden></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-dlg="cancel">Cancel</button><button type="button" class="btn danger" data-dlg="ok" disabled>Erase and make the stripe</button></div>`,
  async (b) => {
    const name = $('[data-dlg="name"]', b).value.trim();
    await api("POST", "/api/drives/stripe", { name, erase: true, drives: picked.map((d) => ({ id: d.id, key: d.key })) });
    drv.picked.clear();
    renderDrives();
  });
  const ok = $('[data-dlg="ok"]', box), erase = $('[data-dlg="erase"]', box), name = $('[data-dlg="name"]', box);
  const check = () => { ok.disabled = !erase.checked || !/^[A-Za-z0-9][A-Za-z0-9 _-]{0,29}$/.test(name.value.trim()); };
  erase.addEventListener("change", check);
  name.addEventListener("input", check);
  name.focus(); name.select();
}

function openCopyModel(t) {
  const D = drv.view;
  const e = (D.engines || []).find((x) => x.id === t.dataset.engine);
  if (!e) return;
  const label = t.dataset.label, secs = (2 * e.bytes) / 4.5e9; // read and written, then read back: about 4.5 GB/s on fast drives
  driveDialog(`<h2 class="dialog-title">Copy ${esc(e.name)} to ${esc(label)}?</h2>
    <p>${fmtDisk(e.bytes)} in ${plural(e.files, "file")}, from ${esc(e.where)}. Every piece is read back from ${esc(label)} and compared with the original before it's used, so it takes ${secs < 60 ? "under a minute" : `about ${Math.round(secs / 60)} min${e.bytes > 1e11 ? " on fast drives" : ""}`}.</p>
    <p>Then ${esc(e.name)} loads its model from ${esc(label)}. The copy on ${esc(e.where)} stays, and it's used whenever ${esc(label)} isn't plugged in.</p>
    ${e.running ? `<p class="warn">${esc(e.name)} is running: the copy reads the same drive, so its replies slow down a little meanwhile.</p>` : ""}
    <p class="dlg-err err" hidden></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-dlg="cancel">Cancel</button><button type="button" class="btn primary" data-dlg="ok">Copy</button></div>`,
  async () => { await api("POST", "/api/drives/copy", { engine: e.id, to: t.dataset.mount }); });
}

function openSplit(t) {
  const D = drv.view;
  const s = (D.stripes || []).find((x) => x.uuid === t.dataset.stripe);
  if (!s) return;
  const v = (s.volumes || [])[0] || {};
  const vols = [...(D.stripes || []).flatMap((x) => x.volumes || []), ...(D.drives || []).flatMap((x) => x.volumes || []), ...(D.internal ? D.internal.volumes : [])];
  const only = (v.models || []).filter((m) => !vols.some((o) => o !== v && (o.models || []).some((x) => x.engine === m.engine)));
  const box = driveDialog(`<h2 class="dialog-title">Take ${esc(s.name)} apart?</h2>
    <p><b class="err">${esc(s.name)} is erased, and everything on it is lost</b>${v.used ? ` (${fmtDisk(v.used)})` : ""}.${(v.models || []).length ? ` That includes ${(v.models || []).map((m) => `${esc(m.name)}'s model`).join(" and ")}.` : ""}</p>
    ${only.length ? `<p class="warn">${only.map((m) => esc(m.name)).join(" and ")} has no other copy of its model here: you'd have to get it again.</p>` : ""}
    <p>Its ${plural(s.members.length, "drive")} come back as empty drives of their own: ${s.members.map((m, i) => esc(`${s.name} ${i + 1}`)).join(" and ")}.</p>
    <label class="drv-confirm"><input type="checkbox" data-dlg="erase"> Erase ${esc(s.name)}</label>
    <p class="dlg-err err" hidden></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-dlg="cancel">Cancel</button><button type="button" class="btn danger" data-dlg="ok" disabled>Erase and take apart</button></div>`,
  async () => { await driveAsk("/api/drives/split", { stripe: s.uuid, key: s.key, erase: true }, s.name); });
  const ok = $('[data-dlg="ok"]', box), erase = $('[data-dlg="erase"]', box);
  erase.addEventListener("change", () => { ok.disabled = !erase.checked; });
}

// driveAsk asks for something that may find an engine reading from the drive:
// then it asks whether to stop it, and asks again.
async function driveAsk(path, body, label) {
  const r = await fetch(path, { method: "POST", headers: { "X-Chimera": "1", "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const data = await r.json().catch(() => ({}));
  if (r.status === 409 && data.engines && data.engines.length) {
    if (!confirm(`${data.engines.join(" and ")} is reading its model from ${label}. Stop it and go on?`)) return null;
    return api("POST", path, { ...body, stop: true });
  }
  if (!r.ok) throw new Error(data.error || `Something went wrong (${r.status}).`);
  return data;
}

async function driveAction(t) {
  try {
    switch (t.dataset.drv) {
      case "refresh": await loadDrives(true); break;
      case "make": openMakeStripe(); break;
      case "copy": openCopyModel(t); break;
      case "split": openSplit(t); break;
      case "test": await api("POST", "/api/drives/test", { mount: t.dataset.mount }); break;
      case "mount": await api("POST", "/api/drives/mount", { stripe: t.dataset.stripe }); break;
      case "eject": await driveAsk("/api/drives/eject", { stripe: t.dataset.stripe || "", drive: t.dataset.drive || "", key: t.dataset.key }, t.dataset.label); break;
      case "stop": await api("POST", "/api/drives/stop"); break;
      case "dismiss": await api("POST", "/api/drives/dismiss", { id: Number(t.dataset.id) }); break;
    }
  } catch (e) { toast(e.message, true); }
}
document.addEventListener("change", (e) => {
  const c = e.target.closest("[data-drv-pick]");
  if (!c) return;
  if (c.checked) drv.picked.set(c.dataset.drvPick, c.dataset.key); else drv.picked.delete(c.dataset.drvPick);
  renderDrives();
});

function refreshPickers() {
  const selM = $("#sel-model"), selD = $("#sel-device"), priv = $("#chk-private"), selT = $("#sel-think");
  const joined = S.network.joined;
  let models = [];
  if (!joined) {
    models = S.ollama.models.filter(forChat).map((m) => ({ value: m.name, label: `${m.name} (this computer)` }));
  } else {
    const map = new Map();
    for (const d of lendingDevices()) {
      for (const m of (d.models || []).filter(forChat)) {
        const k = normModel(m.name);
        if (!map.has(k)) map.set(k, { value: m.name, devs: [], size: m.params_b || 0 });
        map.get(k).devs.push(d.name);
      }
    }
    models = [...map.values()].sort((a, b) => b.size - a.size)
      .map((x) => ({ value: x.value, label: `${x.value} (${x.devs.length === 1 ? x.devs[0] : x.devs.length + " devices"})` }));
  }
  const engines = (S.engines || []).map((e) => ({ value: e.model, label: `${e.name} (only here)` }));
  const opt = (o) => `<option value="${esc(o.value)}">${esc(o.label)}</option>`;
  const htmlM = `<option value="">Best available</option>`
    + (engines.length ? `<optgroup label="This computer's own">${engines.map(opt).join("")}</optgroup>` : "")
    + (models.length ? `<optgroup label="${joined ? "Lent in the network" : "Ollama on this computer"}">${models.map(opt).join("")}</optgroup>` : "");
  if (selM._html !== htmlM) {
    let prev = selM.value;
    if (!selM._html) { try { prev = localStorage.getItem("chimera.model") || ""; } catch { /* private mode */ } }
    selM.innerHTML = htmlM; selM._html = htmlM;
    selM.value = models.concat(engines).some((o) => o.value === prev) ? prev : "";
  }
  const eng = engineFor(selM.value);
  // An engine always runs here, as a plain chat: no device to pick, and no long task.
  $("#device-wrap").hidden = !!eng;
  priv.closest("label").hidden = !joined || !!eng;
  $("#task-wrap").hidden = !!eng;
  if (eng && $("#chk-task").checked) { $("#chk-task").checked = false; setTaskMode(false); }
  const levels = eng && eng.thinking ? eng.thinking : [];
  $("#think-wrap").hidden = !levels.length;
  if (levels.length) {
    const htmlT = levels.map((l) => `<option value="${esc(l)}">${esc(l === "off" ? "Off" : l[0].toUpperCase() + l.slice(1))}</option>`).join("");
    if (selT._html !== htmlT || selT._for !== eng.id) {
      let want = selT.value;
      try { want = localStorage.getItem(`chimera.think.${eng.id}`) || eng.default_thinking || want; } catch { want = eng.default_thinking || want; }
      selT.innerHTML = htmlT; selT._html = htmlT; selT._for = eng.id;
      selT.value = levels.includes(want) ? want : levels[levels.length - 1];
    }
  }
  renderEngineLine(eng);
  renderContext(eng);
  syncAttachButton();
  if (chat.files.length) renderAttachments();
  let devs = [];
  if (joined) {
    const want = normModel(selM.value);
    devs = lendingDevices().filter((d) => !want || (d.models || []).some((m) => normModel(m.name) === want))
      .filter((d) => !priv.checked || sameOwner(d.owner, S.device.owner))
      .map((d) => ({ value: d.id, label: d.id === S.device.id ? `${d.name} (this computer)` : deviceLabel(d.name, d.owner) }));
  }
  const htmlD = joined
    ? `<option value="">Any device</option>` + devs.map((o) => `<option value="${esc(o.value)}">${esc(o.label)}</option>`).join("")
    : `<option value="">This computer</option>`;
  if (selD._html !== htmlD) {
    const prev = selD.value;
    selD.innerHTML = htmlD; selD._html = htmlD;
    selD.value = devs.some((o) => o.value === prev) ? prev : "";
  }
  selD.disabled = !joined;
  renderEngines();
}

// ---------- library ----------
const lib = { q: "", status: "", entries: [], admin: false, joined: false, open: new Set(), full: {}, stats: "", seq: 0, loaded: false };
const KIND_WORDS = { snippet: "Code", blender: "Blender script", lesson: "Lesson", prompt: "Prompt", plugin: "Head" };

async function loadLibrary() {
  const seq = ++lib.seq;
  const qs = new URLSearchParams({ q: lib.q, status: lib.status, limit: "200" });
  try {
    const r = await api("GET", `/api/library?${qs}`);
    if (seq !== lib.seq) return;
    Object.assign(lib, { entries: r.entries || [], admin: !!r.admin, joined: !!r.joined, loaded: true, error: "" });
  } catch (e) {
    if (seq !== lib.seq) return;
    lib.error = e.message; lib.loaded = true;
  }
  renderLibrary();
}

// Reload when the network's library counts change while it's on screen.
function libraryStatsChanged() {
  const st = JSON.stringify((S.network && S.network.library) || {}) + S.network.joined;
  if (st === lib.stats) return;
  lib.stats = st;
  if (view === "library") loadLibrary();
}

function entryStatus(e) {
  if (e.status === "verified") return { led: "ice", cls: "ice", text: "Verified" };
  if (e.status === "flagged") return { led: "brick", cls: "brick", text: "Flagged" };
  return { led: "amber pulse", cls: "amber", text: e.waiting ? `Waiting for ${e.waiting}` : "Being checked" };
}

function sourceLine(e) {
  const src = e.source || {};
  const bits = [];
  if (e.kind === "plugin") {
    bits.push(`Head${e.version ? ` ${e.version}` : ""} installed on ${src.owner ? `${src.owner}'s ` : ""}${src.device || "a computer"}`);
    bits.push(e.rated ? `${(e.stars / e.rated).toFixed(1)} stars from ${plural(e.rated, "rating")}` : "not rated yet");
    if (e.uses) bits.push(`ran ${plural(e.uses, "time")} for people`);
    const text = bits.join(", ");
    return text + ".";
  }
  if (src.from === "rating") bits.push(`From ${src.owner}'s ${src.rating}-star reply${src.model ? ` written by ${src.model}` : ""}`);
  else if (src.owner) bits.push(`Added by ${src.owner}`);
  if (e.votes > 1) bits.push(`rated 4 or 5 stars ${plural(e.votes, "time")}`);
  if (e.uses) bits.push(`reused ${plural(e.uses, "time")} by long tasks`);
  const text = bits.join(", ");
  return text ? text[0].toUpperCase() + text.slice(1) + "." : "";
}

const CHECK_WORDS = { review: "Reviewed", run: "Test run", curate: "Written", vote: "Rated again" };
function entryHTML(e) {
  const st = entryStatus(e), open = lib.open.has(e.id), full = lib.full[e.id] || e;
  let body = "";
  if (open) {
    const checks = (full.checks || []).slice().reverse().map((c) =>
      `<li><span class="led ${c.verdict === "pass" ? "ice" : "brick"}"></span><span><b>${esc(CHECK_WORDS[c.kind] || c.kind)}</b> by ${esc(c.device)}${c.kind === "vote" || c.kind === "curate" ? "" : `: ${esc(c.verdict === "pass" ? "passed" : c.verdict)}`}${c.detail ? `<span class="detail">${esc(c.detail)}</span>` : ""}</span><span class="when">${ago(c.at)}</span></li>`).join("");
    const acts = lib.admin ? `<div class="entry-actions">
        ${e.status !== "verified" ? `<button class="btn small" data-lib-act="approve" data-id="${esc(e.id)}">Approve</button>` : ""}
        ${e.status !== "flagged" ? `<button class="btn small" data-lib-act="flag" data-id="${esc(e.id)}">Flag</button>` : ""}
        <button class="btn small" data-lib-act="recheck" data-id="${esc(e.id)}">Check again</button>
        <button class="btn small danger" data-lib-act="delete" data-id="${esc(e.id)}">Delete</button></div>` : "";
    body = `<div class="entry-body">
      ${e.flag ? `<p class="flag">${esc(e.flag)}</p>` : ""}
      <pre>${esc(full.content || "")}</pre>
      <p class="entry-foot"><span>${esc(sourceLine(full))}</span>${(full.tags || []).map((t) => `<span class="chip">${esc(t)}</span>`).join("")}</p>
      ${checks ? `<ul class="checks">${checks}</ul>` : ""}
      ${acts}</div>`;
  }
  return `<div class="entry"><button class="entry-head" data-lib-open="${esc(e.id)}" aria-expanded="${open}">
      <span class="led ${st.led}"></span>
      <span><b>${esc(e.title)}</b><span class="kind">${esc(KIND_WORDS[e.kind] || e.kind)}</span>${e.kind === "plugin" && e.rated ? `<span class="kind stars">★ ${(e.stars / e.rated).toFixed(1)} (${e.rated})</span>` : ""}<p>${esc(e.summary || "")}</p></span>
      <span class="estatus ${st.cls}">${esc(st.text)}</span></button>${body}</div>`;
}

function renderLibrary() {
  const list = $("#lib-list"), review = $("#lib-review");
  $("#lib-filter-flagged").hidden = !lib.admin;
  $$("#lib-filter button").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.status === lib.status)));
  $("#btn-lib-add").hidden = !lib.joined;
  $("#btn-lib-export").hidden = !lib.admin;
  const st = (S && S.network.library) || {};
  if (lib.joined) {
    const total = lib.admin ? st.total || 0 : (st.verified || 0) + (st.unverified || 0);
    $("#lib-sub").innerHTML = `${plural(total, "entry", "entries")}: <b>${st.verified || 0} verified</b>, ${st.unverified || 0} being checked${lib.admin ? `, ${st.flagged || 0} flagged` : ""}. Saved from 4 and 5 star replies; long tasks reuse them instead of asking a model again.`;
  }
  if (!lib.loaded) { setHTML(list, `<p class="blank">Loading…</p>`); setHTML(review, ""); return; }
  if (lib.error) { setHTML(list, `<div class="empty"><p>${esc(lib.error)}</p></div>`); setHTML(review, ""); return; }
  if (!lib.joined) {
    setHTML(review, "");
    setHTML(list, `<div class="empty"><p>The library lives on your network's host. Join or host a network to share code, Blender scripts and lessons that worked.</p><div class="btns"><button class="btn primary" data-act="host">Host a network</button><button class="btn" data-act="join">Join a network</button></div></div>`);
    return;
  }
  let flagged = [], rest = lib.entries;
  if (lib.admin && !lib.status) {
    flagged = lib.entries.filter((e) => e.status === "flagged");
    rest = lib.entries.filter((e) => e.status !== "flagged");
  }
  setHTML(review, flagged.length ? `<div class="review"><div class="section-head"><h2 class="section-title">Needs your review</h2><span class="section-note">These failed a check or look like spam. Approve the ones that are fine, delete the rest.</span></div><div class="lib-list">${flagged.map(entryHTML).join("")}</div></div>` : "");
  let empty = "";
  if (!rest.length) {
    empty = lib.q ? `<p class="blank">Nothing matches “${esc(lib.q)}”.</p>`
      : lib.status ? `<p class="blank">No entries here.</p>`
      : `<div class="empty"><p>Nothing saved yet. Rate a reply 4 or 5 stars in Chat and say what worked: the network's biggest model turns it into a reusable entry, checks it, and long tasks start reusing it.</p></div>`;
  }
  setHTML(list, rest.map(entryHTML).join("") + empty);
}

async function toggleEntry(id) {
  if (lib.open.has(id)) { lib.open.delete(id); renderLibrary(); return; }
  lib.open.add(id);
  renderLibrary();
  try { lib.full[id] = await api("GET", `/api/library/${encodeURIComponent(id)}`); } catch (e) { toast(e.message, true); }
  renderLibrary();
}

async function libraryAction(id, action) {
  if (action === "delete" && !confirm("Delete this entry from the library for everyone?")) return;
  try {
    await api("POST", `/api/library/${encodeURIComponent(id)}/review`, { action });
    toast({ approve: "Approved", flag: "Flagged", recheck: "It'll be checked again", delete: "Deleted" }[action] || "Done");
    delete lib.full[id];
    if (action === "delete") lib.open.delete(id);
  } catch (e) { toast(e.message, true); }
  loadLibrary();
}

async function addLibraryEntry() {
  const body = {
    kind: $("#la-kind").value, language: $("#la-lang").value.trim(), title: $("#la-title").value.trim(),
    summary: $("#la-summary").value.trim(), content: $("#la-content").value,
    tags: $("#la-tags").value.split(",").map((t) => t.trim()).filter(Boolean),
  };
  if (!body.title || !body.content.trim()) { toast("Give it a title and some content.", true); return; }
  try {
    await api("POST", "/api/library", body);
    toast("Added. It's checked before long tasks use it.");
    $("#lib-add").reset();
    $("#lib-add").hidden = true;
    loadLibrary();
  } catch (e) { toast(e.message, true); }
}

// ---------- Head maker ----------
// Settings → Heads → Make a Head: a form that turns a program or a server on
// this computer into a Head, with no code. "Try it" then runs any Head installed
// here once, in its sandbox, the way the pool would.
const hm = { editing: null, kind: "", options: [], lastField: null, tryId: null, tryInfo: null, tryImage: null, tryAbort: null };

const HM_PLACEHOLDERS = {
  program: [["prompt", "the words"], ["input", "the picture's file"], ["out", "folder for results"], ["name", "the picture's name"], ["cache", "folder kept between runs"], ["blender", "Blender"], ["seed", "a random number"]],
  server: [["prompt", "the words"], ["input_base64", "the picture, base64"], ["input_data_url", "the picture, data: URL"], ["name", "the picture's name"], ["seed", "a random number"]],
};

const HM_BLANK = { name: "", summary: "", when_to_use: "", when_not_to_use: "", tags: [], timeout_s: 1800, maker: { kind: "", input: "picture", output: [], options: [], typical_s: 60 } };

// Starting points: each fills the whole form, to change from there.
const HM_EXAMPLES = [
  { label: "Remove a picture's background (rembg)", name: "Background remover", summary: "Cuts the subject out of a picture and makes the background transparent, with rembg.",
    when_to_use: "Someone attaches a picture and asks to remove or delete the background, cut out the subject, isolate it, or make it transparent.",
    when_not_to_use: "Changing what's in the picture, or requests without a picture.", tags: ["background", "remove background", "cutout", "transparent"], timeout_s: 600,
    maker: { kind: "program", input: "picture", output: ["picture"], command: "rembg i {{input}} {{out}}/{{name}}_cutout.png", reads: ["~/.u2net"], typical_s: 15, options: [] } },
  { label: "Run my Blender script on a picture", name: "Blender picture script", summary: "Runs my Blender script on a picture and returns what it renders.",
    when_to_use: "Someone attaches a picture and asks for the effect my script makes.", when_not_to_use: "", tags: ["blender", "render"], timeout_s: 1800,
    maker: { kind: "program", input: "picture", output: ["picture"], command: "{{blender}} -b --python /path/to/your_script.py -- {{input}} {{out}}/{{name}}_render.png {{prompt}}", typical_s: 90, options: [] } },
  { label: "Turn a picture into a short video (ffmpeg)", name: "Picture to video clip", summary: "Makes a short MP4 clip from a picture, with ffmpeg.",
    when_to_use: "Someone attaches a picture and asks to turn it into a video or a clip of a few seconds.", when_not_to_use: "Animating what's in the picture.", tags: ["video", "mp4", "clip", "ffmpeg"], timeout_s: 600,
    maker: { kind: "program", input: "picture", output: ["video"], command: "ffmpeg -y -loop 1 -i {{input}} -t {{seconds}} -vf scale=trunc(iw/2)*2:trunc(ih/2)*2,format=yuv420p {{out}}/{{name}}.mp4", typical_s: 10,
      options: [{ name: "seconds", type: "integer", description: "how long the clip is, in seconds", default: 5, min: 1, max: 60 }] } },
  { label: "Read words out loud (Mac's say)", name: "Read it out loud", summary: "Reads the words out loud with the Mac's built-in voice and returns a sound file.",
    when_to_use: "Someone asks to read text out loud, say something, or turn words into speech or a voice recording.", when_not_to_use: "Questions about speech.", tags: ["speech", "voice", "read aloud", "tts"], timeout_s: 300,
    maker: { kind: "program", input: "words", output: ["sound"], command: "/usr/bin/say -o {{out}}/speech.aiff {{prompt}}", typical_s: 5, options: [] } },
  { label: "Pictures from words (AUTOMATIC1111 or Forge)", name: "Stable Diffusion pictures", summary: "Makes pictures from a description with the Stable Diffusion web UI running on this computer.",
    when_to_use: "Someone asks to generate, draw, paint or make a picture, image or illustration of something.", when_not_to_use: "Questions about images; editing an attached picture.", tags: ["image", "picture", "generate", "draw", "stable diffusion"], timeout_s: 900,
    maker: { kind: "server", input: "words", output: ["picture"], method: "POST", url: "http://127.0.0.1:7860/sdapi/v1/txt2img", result_field: "images", typical_s: 30,
      body: { prompt: "{{prompt}}", negative_prompt: "{{negative}}", steps: "{{steps}}", width: "{{width}}", height: "{{height}}", seed: "{{seed}}", cfg_scale: 7 },
      options: [
        { name: "steps", type: "integer", description: "sampling steps; more is slower and finer", default: 25, min: 10, max: 60 },
        { name: "width", type: "integer", description: "width in pixels", default: 768, min: 256, max: 2048 },
        { name: "height", type: "integer", description: "height in pixels", default: 768, min: 256, max: 2048 },
        { name: "negative", type: "text", description: "what the picture should not have", default: "blurry, low quality" }] } },
  { label: "3D mesh from a picture (Hunyuan3D server)", name: "3D mesh from a picture", summary: "Turns a picture of one object into a 3D mesh (GLB) with the Hunyuan3D server running on this computer.",
    when_to_use: "Someone attaches a picture of a single object and asks for a 3D model, mesh, GLB or asset of it.", when_not_to_use: "Pictures of whole scenes; 2D edits.", tags: ["3d", "mesh", "model", "glb", "hunyuan3d"], timeout_s: 3600,
    maker: { kind: "server", input: "picture", output: ["model"], method: "POST", url: "http://127.0.0.1:8080/generate", health_url: "http://127.0.0.1:8080/health", typical_s: 120,
      body: { image: "{{input_base64}}", seed: "{{seed}}", octree_resolution: "{{detail}}", num_inference_steps: "{{steps}}", guidance_scale: 5, texture: "{{texture}}", type: "glb" },
      options: [
        { name: "detail", type: "integer", description: "mesh detail: 256 is quick, 384 to 512 is finer and slower", default: 256, min: 128, max: 512 },
        { name: "steps", type: "integer", description: "diffusion steps", default: 30, min: 5, max: 50 },
        { name: "texture", type: "boolean", description: "also paint a texture (slower)", default: false }] } },
];

const fmtSize = (n) => n >= 1e6 ? `${(n / 1e6).toFixed(1)} MB` : n >= 1e3 ? `${Math.round(n / 1e3)} KB` : `${n} bytes`;

function hmFill(f) {
  const m = f.maker || {};
  $("#hm-name").value = f.name || "";
  $("#hm-summary").value = f.summary || "";
  $("#hm-when").value = f.when_to_use || "";
  $("#hm-not").value = f.when_not_to_use || "";
  $("#hm-tags").value = (f.tags || []).join(", ");
  $("#hm-input").value = m.input || "picture";
  $$("#hm-output .pill").forEach((c) => c.setAttribute("aria-pressed", String((m.output || []).includes(c.dataset.out))));
  $("#hm-command").value = m.command || "";
  $("#hm-command-noinput").value = m.command_no_input || "";
  $("#hm-url").value = m.url || "";
  $("#hm-method").value = m.method || "POST";
  $("#hm-body").value = m.body == null ? "" : typeof m.body === "string" ? m.body : JSON.stringify(m.body, null, 2);
  $("#hm-upload").value = m.upload_field || "";
  $("#hm-result").value = m.result_field || "";
  $("#hm-health").value = m.health_url || "";
  $("#hm-reads").value = (m.reads || []).join("\n");
  $("#hm-typical").value = m.typical_s || 60;
  $("#hm-timeout").value = Math.max(1, Math.round((f.timeout_s || 1800) / 60));
  hm.options = (m.options || []).map((o) => ({ ...o, choices: o.choices || [] }));
  setHMKind(m.kind || "");
}

function setHMKind(kind) {
  hm.kind = kind;
  $$(".maker-kinds .choice").forEach((c) => c.classList.toggle("on", c.dataset.kind === kind));
  $("#hm-program").hidden = kind !== "program";
  $("#hm-server").hidden = kind !== "server";
  $("#hm-common").hidden = !kind;
  $("#hm-reads").placeholder = kind === "server" ? "/Users/you/server/outputs" : "~/.u2net";
  $("#hm-reads-hint").textContent = kind === "server"
    ? "Only needed when the server answers with where it saved the file instead of the file itself: list that folder. Heads can't see your home folder otherwise."
    : "Heads can't see your home folder. The program's own folder and the paths written in the command are allowed already; list anything else it needs, like a folder of models.";
  syncHMInput();
  renderHMOptions();
}

function syncHMInput() {
  $("#hm-noinput-row").hidden = !(hm.kind === "program" && $("#hm-input").value === "either");
}

function renderHMChips() {
  const words = $("#hm-input").value === "words";
  const list = (HM_PLACEHOLDERS[hm.kind] || []).filter(([n]) => !(words && n.startsWith("input")));
  const opts = hm.options.map((o) => (o.name || "").trim()).filter((n) => /^[a-z][a-z0-9_]*$/.test(n)).map((n) => [n, "setting"]);
  const all = list.concat(opts);
  $("#hm-chips").innerHTML = all.length ? `<span class="lead">Click to insert:</span>` +
    all.map(([n, d]) => `<button type="button" class="pill" data-ph="${esc(n)}">{{${esc(n)}}}<span>${esc(d)}</span></button>`).join("") : "";
}

function renderHMOptions() {
  const types = [["number", "Number"], ["integer", "Whole number"], ["boolean", "Yes or no"], ["choice", "Choice"], ["text", "Text"]];
  $("#hm-options").innerHTML = hm.options.map((o, i) => {
    const t = o.type || "number";
    let extra = "";
    if (t === "number" || t === "integer") {
      extra = `<div class="pair"><label><span>Lowest <em>(optional)</em></span><input class="field" data-o="min" type="number" step="any" value="${esc(o.min ?? "")}"></label>
        <label><span>Highest <em>(optional)</em></span><input class="field" data-o="max" type="number" step="any" value="${esc(o.max ?? "")}"></label></div>`;
    } else if (t === "choice") {
      extra = `<label class="full"><span>Choices, separated by commas</span><input class="field" data-o="choices" value="${esc((o.choices || []).join(", "))}" placeholder="soft, hard, none"></label>`;
    } else if (t === "boolean" && hm.kind === "program") {
      extra = `<div class="pair"><label><span>When yes, the command gets</span><input class="field mono" data-o="yes" value="${esc(o.yes ?? "true")}" placeholder="(nothing)" spellcheck="false"></label>
        <label><span>When no, it gets</span><input class="field mono" data-o="no" value="${esc(o.no ?? "false")}" placeholder="(nothing)" spellcheck="false"></label></div>`;
    }
    const def = t === "boolean"
      ? `<select class="field" data-o="default"><option value="false"${o.default === true ? "" : " selected"}>Default: no</option><option value="true"${o.default === true ? " selected" : ""}>Default: yes</option></select>`
      : `<input class="field" data-o="default" value="${esc(o.default ?? "")}" placeholder="Default">`;
    return `<div class="opt" data-i="${i}">
      <input class="field mono" data-o="name" value="${esc(o.name || "")}" placeholder="name, like strength" spellcheck="false">
      <select class="field" data-o="type">${types.map(([v, l]) => `<option value="${v}"${v === t ? " selected" : ""}>${l}</option>`).join("")}</select>
      ${def}
      <button type="button" class="btn small quiet" data-o-rm="${i}">Remove</button>
      <input class="field full" data-o="description" value="${esc(o.description || "")}" placeholder="What it means, so the model knows when a request asks for it">
      ${extra}</div>`;
  }).join("");
  renderHMChips();
}

function hmOptionInput(e) {
  const el = e.target, box = el.closest(".opt");
  if (!box || !el.dataset.o) return;
  const o = hm.options[Number(box.dataset.i)];
  const k = el.dataset.o;
  if (k === "choices") o.choices = el.value.split(",").map((s) => s.trim()).filter(Boolean);
  else if (k === "default" && o.type === "boolean") o.default = el.value === "true";
  else o[k] = el.value;
  if (k === "type") {
    o.default = o.type === "boolean" ? false : "";
    renderHMOptions();
  } else if (k === "name") renderHMChips();
}

function hmInsert(name) {
  let el = hm.lastField;
  if (!el || el.closest("[hidden]")) el = hm.kind === "server" ? $("#hm-body") : $("#hm-command");
  const s = el.selectionStart ?? el.value.length, end = el.selectionEnd ?? el.value.length;
  // In the JSON, a placeholder goes in quotes unless the cursor is already inside some.
  const quote = el.id === "hm-body" && el.value[s - 1] !== '"';
  const text = quote ? `"{{${name}}}"` : `{{${name}}}`;
  el.value = el.value.slice(0, s) + text + el.value.slice(end);
  el.focus();
  el.selectionStart = el.selectionEnd = s + text.length;
}

function hmForm() {
  const v = (id) => $(id).value.trim();
  const num = (x) => (x === "" || x == null ? undefined : Number(x));
  const options = hm.options.map((o) => {
    const x = { name: (o.name || "").trim(), type: o.type || "number", description: (o.description || "").trim() };
    if (x.type === "number" || x.type === "integer") {
      const d = String(o.default ?? "").trim();
      x.default = d === "" ? null : Number.isNaN(Number(d)) ? d : Number(d);
      x.min = num(o.min);
      x.max = num(o.max);
    } else if (x.type === "boolean") {
      x.default = o.default === true;
      if (hm.kind === "program") { x.yes = o.yes ?? "true"; x.no = o.no ?? "false"; }
    } else if (x.type === "choice") {
      x.choices = o.choices || [];
      x.default = String(o.default ?? "");
    } else x.default = String(o.default ?? "");
    return x;
  });
  return {
    id: hm.editing || "", replace: !!hm.editing,
    name: v("#hm-name"), summary: v("#hm-summary"), when_to_use: v("#hm-when"), when_not_to_use: v("#hm-not"),
    tags: v("#hm-tags").split(",").map((s) => s.trim()).filter(Boolean),
    timeout_s: Math.round((Number($("#hm-timeout").value) || 30) * 60),
    body_text: $("#hm-body").value,
    maker: {
      kind: hm.kind, input: $("#hm-input").value,
      output: $$("#hm-output .pill").filter((c) => c.getAttribute("aria-pressed") === "true").map((c) => c.dataset.out),
      command: $("#hm-command").value, command_no_input: $("#hm-command-noinput").value,
      url: v("#hm-url"), method: $("#hm-method").value, upload_field: v("#hm-upload"), result_field: v("#hm-result"), health_url: v("#hm-health"),
      reads: $("#hm-reads").value.split("\n").map((s) => s.trim()).filter(Boolean),
      options, typical_s: Math.round(Number($("#hm-typical").value) || 60),
    },
  };
}

async function openMaker(id) {
  stopTry();
  hm.editing = null;
  $("#hm-error").textContent = "";
  if (id) {
    let h;
    try { h = await api("GET", `/api/heads/${encodeURIComponent(id)}`); } catch (e) { toast(e.message, true); return; }
    if (!h.editable) { toast(`${h.name} wasn't made here, so change its plugin.json by hand.`, true); return; }
    hm.editing = h.id;
    hmFill(h);
    $("#hm-title").textContent = `Change ${h.name}`;
  } else {
    hmFill(HM_BLANK);
    $("#hm-title").textContent = "Make a Head";
  }
  $("#hm-example-row").hidden = !!id;
  $("#hm-example").innerHTML = `<option value="">Nothing, I'll fill it in</option>` + HM_EXAMPLES.map((x, i) => `<option value="${i}">${esc(x.label)}</option>`).join("");
  showMakerForm();
  $("#hm-name").focus();
}

function showMakerForm() {
  $("#hm-form").hidden = false;
  $("#hm-try").hidden = true;
  $("#head-maker").hidden = false;
  $(".maker-card").scrollTop = 0;
}

async function saveHMHead() {
  const body = hmForm(), btn = $("#hm-save");
  $("#hm-error").textContent = "";
  btn.disabled = true;
  try {
    const r = await api("POST", "/api/heads", body);
    hm.editing = r.id; // saving again changes this Head
    $("#hm-title").textContent = `Change ${body.name}`;
    $("#hm-example-row").hidden = true;
    toast(`Saved ${body.name}${r.version ? " " + r.version : ""}. It's listed under Heads.`);
    openTry(r.id);
  } catch (e) {
    $("#hm-error").textContent = e.message;
  }
  btn.disabled = false;
}

async function openTry(id) {
  stopTry();
  hm.tryId = id;
  hm.tryImage = null;
  hm.tryInfo = null;
  $("#hm-form").hidden = true;
  $("#hm-try").hidden = false;
  $("#head-maker").hidden = false;
  $("#ht-out").innerHTML = "";
  $("#ht-pic-name").textContent = "";
  $("#ht-run").textContent = "Run it here";
  $("#ht-state").textContent = "Checking it…";
  let h;
  try { h = await api("GET", `/api/heads/${encodeURIComponent(id)}`); } catch (e) { $("#ht-state").textContent = e.message; return; }
  hm.tryInfo = h;
  $("#ht-title").textContent = `Try ${h.name}`;
  $("#ht-edit").hidden = !h.editable;
  const pic = (h.accepts || []).length > 0;
  $("#ht-pic-row").hidden = !pic;
  $("#ht-pic-row > span").textContent = h.optional_input ? "Picture (optional)" : "Picture";
  $("#ht-state").innerHTML = h.have
    ? "It runs here, in its sandbox, exactly as it would for someone in the pool. Only you see this try."
    : `<span class="bad">Can't run here yet: ${esc(h.note || "")}</span> Fix that and run it again; Chimera checks each time.`;
  $("#ht-request").focus();
}

function stopTry() {
  if (hm.tryAbort) hm.tryAbort.abort();
  hm.tryAbort = null;
}

async function runTry() {
  if (hm.tryAbort) { stopTry(); return; } // the button is Stop while it runs
  const h = hm.tryInfo;
  if (!h) return;
  if ((h.accepts || []).length && !h.optional_input && !hm.tryImage) { toast("Choose a picture for it to work on.", true); return; }
  const body = { request: $("#ht-request").value.trim() };
  if (hm.tryImage) body.image = hm.tryImage;
  const out = $("#ht-out");
  out.innerHTML = `<p class="said" id="ht-msg">Starting…</p><div class="plugin-progress"><span id="ht-bar" style="width:0%"></span></div>`;
  const ctl = new AbortController();
  hm.tryAbort = ctl;
  $("#ht-run").textContent = "Stop";
  let done = null, note = "";
  try {
    const res = await fetch(`/api/heads/${encodeURIComponent(hm.tryId)}/try`, {
      method: "POST", headers: { "X-Chimera": "1", "Content-Type": "application/json" }, body: JSON.stringify(body), signal: ctl.signal,
    });
    if (!res.ok) {
      let msg = `Something went wrong (${res.status}).`;
      try { msg = (await res.json()).error || msg; } catch { /* no body */ }
      throw new Error(msg);
    }
    await readSSE(res, (ev) => {
      if (ev.type === "status") {
        const m = $("#ht-msg"), bar = $("#ht-bar");
        if (m) m.textContent = ev.message;
        if (bar && ev.fraction >= 0) bar.style.width = `${Math.round(ev.fraction * 100)}%`;
      } else if (ev.type === "note") note = ev.message;
      else if (ev.type === "done") done = ev;
    });
    if (!done) throw new Error("It stopped without an answer.");
    out.innerHTML = tryResultHTML(done, note);
  } catch (e) {
    out.innerHTML = e.name === "AbortError" ? `<p class="said">Stopped.</p>` : `<p class="result bad">${esc(e.message)}</p>`;
  }
  if (hm.tryAbort === ctl) hm.tryAbort = null;
  $("#ht-run").textContent = "Run it again";
}

function tryResultHTML(d, note) {
  let html = note ? `<p class="said">${esc(note)}</p>` : "";
  if (!d.ok) return html + `<p class="result bad">${esc(d.error || "It didn't work.")}</p>`;
  html += `<p class="result">${esc(d.summary || "Done.")}</p>`;
  for (const f of d.files || []) {
    if (f.data_base64 && f.kept) html += `<img alt="${esc(f.name)}" src="data:${esc(f.mime)};base64,${f.data_base64}">`;
    const why = f.kept ? fmtSize(f.bytes) : `Left out: the Head says it makes ${(d.produces || []).join(", ")}, not ${f.mime}`;
    html += `<div class="tfile${f.kept ? "" : " dropped"}"><span>${esc(f.name)}</span><span>${esc(why)}</span></div>`;
  }
  if ((d.files || []).length) html += `<div><button type="button" class="btn small" data-act="head-try-files">Show the files</button></div>`;
  return html;
}

function closeMaker() {
  stopTry();
  $("#head-maker").hidden = true;
}

$("#hm-form").addEventListener("submit", (e) => { e.preventDefault(); saveHMHead(); });
$("#hm-form").addEventListener("keydown", (e) => { // Enter in a one-line box shouldn't save a half-filled Head
  if (e.key === "Enter" && e.target.tagName === "INPUT") e.preventDefault();
});
$("#hm-cancel").addEventListener("click", closeMaker);
$("#hm-add-option").addEventListener("click", () => {
  hm.options.push({ name: "", type: "number", description: "", default: "" });
  renderHMOptions();
  const last = $$("#hm-options .opt").pop();
  if (last) $('[data-o="name"]', last).focus();
});
$("#hm-options").addEventListener("input", hmOptionInput);
$("#hm-options").addEventListener("change", (e) => { if (e.target.tagName === "SELECT") hmOptionInput(e); });
$("#hm-input").addEventListener("change", () => { syncHMInput(); renderHMChips(); });
$("#hm-example").addEventListener("change", (e) => {
  const x = HM_EXAMPLES[Number(e.target.value)];
  if (e.target.value === "" || !x) return;
  if (($("#hm-name").value.trim() || $("#hm-command").value.trim() || $("#hm-url").value.trim()) && !confirm("Replace what you've filled in with this example?")) return;
  hmFill(x);
});
$("#head-maker").addEventListener("focusin", (e) => { if (e.target.matches("[data-template]")) hm.lastField = e.target; });
$("#ht-run").addEventListener("click", runTry);
$("#ht-request").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); if (!hm.tryAbort) runTry(); } });
$("#ht-pick").addEventListener("click", () => $("#ht-file").click());
$("#ht-file").addEventListener("change", (e) => {
  const f = e.target.files[0];
  e.target.value = "";
  if (!f) return;
  if (f.size > 40e6) { toast("That picture is too large (40 MB at most).", true); return; }
  const r = new FileReader();
  r.onload = () => {
    hm.tryImage = { name: f.name, data_base64: String(r.result).split(",")[1] || "" };
    $("#ht-pic-name").textContent = f.name;
  };
  r.readAsDataURL(f);
});
$("#ht-edit").addEventListener("click", () => {
  stopTry();
  if (hm.editing && hm.editing === hm.tryId && $("#hm-name").value) showMakerForm(); // the form still has it
  else openMaker(hm.tryId);
});
$("#ht-done").addEventListener("click", closeMaker);
$("#ht-folder").addEventListener("click", () => api("POST", "/api/open-folder", { which: "plugin", id: hm.tryId }).catch((e) => toast(e.message, true)));

// ---------- wiring ----------
// A check's output stays open across task updates (toggle doesn't bubble).
document.addEventListener("toggle", (e) => {
  const d = e.target;
  if (!d.dataset || !d.dataset.check) return;
  if (d.open) openChecks.add(d.dataset.check);
  else openChecks.delete(d.dataset.check);
}, true);

document.addEventListener("click", async (e) => {
  const t = e.target.closest("button, a");
  if (!t) return;
  if (t.dataset.menu) { menuChoose(t.dataset.menu); return; }
  if (t.classList.contains("mode")) { setView(t.dataset.view); return; }
  if (t.dataset.codeAct) { codeAction(t); return; }
  if (t.dataset.msgAct) { msgAction(t); return; }
  if (t.dataset.chatMenu) { chatMenu(t, t.dataset.chatMenu); return; }
  if (t.dataset.groupMenu) { groupMenu(t, t.dataset.groupMenu); return; }
  if (t.dataset.groupToggle) { toggleGroup(t.dataset.groupToggle); return; }
  if (t.dataset.selAct) { selAction(t); return; }
  if (t.dataset.chatAct === "folder") { openFolderMenu(); return; }
  if (t.dataset.drv) { driveAction(t); return; }
  if (t.dataset.engineStart) { api("POST", `/api/engines/${t.dataset.engineStart}/start`).catch((err) => toast(err.message, true)); return; }
  if (t.dataset.engineStop) {
    const en = (S.engines || []).find((x) => x.id === t.dataset.engineStop);
    if (en && en.busy && !confirm(`${en.name} is writing a reply. Stop it anyway? The reply ends where it is.`)) return;
    api("POST", `/api/engines/${t.dataset.engineStop}/stop`).catch((err) => toast(err.message, true));
    return;
  }
  if (t.dataset.session && chat.selecting) { togglePick(t.dataset.session); return; }
  if (t.dataset.copy) {
    try { await navigator.clipboard.writeText(t.dataset.copy); toast(`Copied ${t.dataset.copy}`); }
    catch { toast("Couldn't copy. Select it and copy by hand.", true); }
    return;
  }
  if (t.dataset.session) { openSession(t.dataset.session); return; }
  if (t.dataset.goto) { setView(t.dataset.goto); return; }
  if (t.dataset.pull) { queuePull(t.dataset.pull); return; }
  if (t.dataset.bench) { runBench(t.dataset.bench); return; }
  if (t.dataset.help !== undefined) { doHelp(Number(t.dataset.help)); return; }
  if (t.dataset.libOpen) { toggleEntry(t.dataset.libOpen); return; }
  if (t.dataset.libAct) { libraryAction(t.dataset.id, t.dataset.libAct); return; }
  if (t.dataset.found !== undefined) { joinFound(Number(t.dataset.found)); return; }
  if (t.dataset.act === "rescan") { scanNetworks(); return; }
  if (t.dataset.act === "install-dock") { installToDock(); return; }
  if (t.dataset.status !== undefined && t.closest("#lib-filter")) { lib.status = t.dataset.status; loadLibrary(); return; }
  if (t.dataset.step) {
    if (openSteps.has(t.dataset.step)) openSteps.delete(t.dataset.step); else openSteps.add(t.dataset.step);
    const el = t.closest(".msg"); if (el && el._m) fillTask(el, el._m);
    return;
  }
  if (t.dataset.star) { const el = t.closest(".msg"); if (el) rateMessage(el, Number(t.dataset.star)); return; }
  if (t.dataset.rateSkip !== undefined) { const el = t.closest(".msg"); if (el) sendRateNote(el, ""); return; }
  if (t.dataset.headTry) { openTry(t.dataset.headTry); return; }
  if (t.dataset.headEdit) { openMaker(t.dataset.headEdit); return; }
  if (t.dataset.ph) { hmInsert(t.dataset.ph); return; }
  if (t.dataset.out) { t.setAttribute("aria-pressed", String(t.getAttribute("aria-pressed") !== "true")); return; }
  if (t.dataset.kind && t.closest(".maker-kinds")) { setHMKind(t.dataset.kind); return; }
  if (t.dataset.oRm !== undefined) { hm.options.splice(Number(t.dataset.oRm), 1); renderHMOptions(); return; }
  switch (t.dataset.act) {
    case "get-helper": getHelper(); return;
    case "open-ollama":
      t.disabled = true;
      try { await api("POST", "/api/ollama/start"); toast("Ollama is running"); } catch (err) { toast(err.message, true); }
      t.disabled = false;
      return;
    case "host": openSetup("first"); return;
    case "join": openSetup("join"); return;
    case "leave":
      if (S.lending.state !== "disconnected" && !confirm("Leave the network? Lending stops right away.")) return;
      try { await api("POST", "/api/network/leave"); toast("Left the network"); } catch (err) { toast(err.message, true); }
      return;
    case "stop-hosting":
      if (!confirm("Stop hosting? Everyone in this network gets disconnected until you host again.")) return;
      try { await api("POST", "/api/network/host", { enabled: false }); toast("Stopped hosting"); } catch (err) { toast(err.message, true); }
      return;
    case "new-invite":
      try { await api("POST", "/api/network/new-invite"); toast("New invite code made. Devices already in stay in."); } catch (err) { toast(err.message, true); }
      return;
    case "open-plugins":
      try { await api("POST", "/api/open-folder", { which: "plugins" }); } catch (err) { toast(err.message, true); }
      return;
    case "make-head": openMaker(); return;
    case "head-try-files":
      try { await api("POST", "/api/open-folder", { which: "head-try", id: hm.tryId }); } catch (err) { toast(err.message, true); }
      return;
    case "remove-attachment":
      removeAttachment(t.dataset.key);
      return;
  }
});

document.addEventListener("change", async (e) => {
  const el = e.target;
  if (el.dataset.setting !== undefined) { saveSetting(el); return; }
  if (el.dataset.netsetting !== undefined) {
    try { await api("POST", "/api/network/settings", { [el.dataset.netsetting]: parseInt(el.value, 10) || 10 }); toast("Saved"); }
    catch (err) { toast(err.message, true); }
    return;
  }
  if (el.dataset.share !== undefined) { setShared(el.dataset.share, el.checked); return; }
  if (el.dataset.pick) { togglePick(el.dataset.pick); return; }
  if (el.id === "sel-think" && el._for) { try { localStorage.setItem(`chimera.think.${el._for}`, el.value); } catch { /* private mode */ } return; }
  if (el.id === "sel-model") { try { localStorage.setItem("chimera.model", el.value); } catch { /* private mode */ } }
  if (el.id === "sel-model" || el.id === "chk-private") refreshPickers();
  if (el.id === "chk-task") setTaskMode(el.checked);
  if (el.id === "chk-loop" && !chat.busy) $("#btn-send").textContent = el.checked ? "Start loop" : "Start task";
});

document.addEventListener("submit", (e) => {
  const f = e.target;
  if (f.dataset.rateNote !== undefined) {
    e.preventDefault();
    const el = f.closest(".msg");
    if (el) sendRateNote(el, f.elements.note.value.trim());
  }
});

// Light up stars up to the one under the pointer.
document.addEventListener("mouseover", (e) => {
  const star = e.target.closest(".star");
  const rate = e.target.closest(".rate");
  $$(".rate.hovering").forEach((r) => { if (r !== rate) { r.classList.remove("hovering"); $$(".star", r).forEach((x) => x.classList.remove("hov")); } });
  if (!star || !rate) return;
  rate.classList.add("hovering");
  const n = Number(star.dataset.star);
  $$(".star", rate).forEach((x) => x.classList.toggle("hov", Number(x.dataset.star) <= n));
});

function setTaskMode(on) {
  $("#composer").classList.toggle("task-mode", on);
  $("#loop-wrap").hidden = !on;
  if (!on) $("#chk-loop").checked = false;
  const loop = on && $("#chk-loop").checked;
  $("#prompt").placeholder = on ? "Describe a bigger task. Hydra splits it into steps and runs them on several computers…" : "Ask something…";
  if (!chat.busy) $("#btn-send").textContent = loop ? "Start loop" : on ? "Start task" : "Send";
  try { localStorage.setItem("chimera.task", on ? "1" : ""); } catch { /* private mode */ }
}

$("#switch").addEventListener("click", toggleLending);
$("#btn-connect").addEventListener("click", toggleLending);
$("#btn-stop-now").addEventListener("click", async () => {
  try { await api("POST", "/api/disconnect", { mode: "now" }); } catch (e) { toast(e.message, true); }
});
$("#dd-finish").addEventListener("click", async () => {
  $("#dlg-disconnect").hidden = true;
  try { await api("POST", "/api/disconnect", { mode: "finish" }); } catch (e) { toast(e.message, true); }
});
$("#dd-now").addEventListener("click", async () => {
  $("#dlg-disconnect").hidden = true;
  try { await api("POST", "/api/disconnect", { mode: "now" }); } catch (e) { toast(e.message, true); }
});
$("#dd-cancel").addEventListener("click", () => { $("#dlg-disconnect").hidden = true; });

$("#pull-form").addEventListener("submit", (e) => {
  e.preventDefault();
  const name = $("#pull-name").value.trim();
  if (!name) { toast("Type a model name, like qwen3:8b.", true); $("#pull-name").focus(); return; }
  queuePull(name);
});
$("#btn-rescan").addEventListener("click", async () => {
  try { await api("POST", "/api/tools/rescan"); toast("Checking this computer's tools…"); } catch (e) { toast(e.message, true); }
});
let libTimer;
$("#lib-q").addEventListener("input", (e) => {
  clearTimeout(libTimer);
  libTimer = setTimeout(() => { lib.q = e.target.value.trim(); loadLibrary(); }, 250);
});
$("#btn-lib-add").addEventListener("click", () => { const f = $("#lib-add"); f.hidden = !f.hidden; if (!f.hidden) $("#la-title").focus(); });
$("#la-cancel").addEventListener("click", () => { $("#lib-add").hidden = true; });
$("#lib-add").addEventListener("submit", (e) => { e.preventDefault(); addLibraryEntry(); });

$("#su-host").addEventListener("click", hostNetwork);
$("#su-join").addEventListener("click", () => {
  if (namesOrError($("#su-error"))) openSetup("join");
});
$("#su-join-go").addEventListener("click", joinNetwork);
$("#su-back").addEventListener("click", () => openSetup("first"));
$("#su-skip").addEventListener("click", async () => {
  const owner = $("#su-owner").value.trim(), device = $("#su-device").value.trim();
  const body = { setup_done: true };
  if (owner) body.owner = owner;
  if (device) body.device_name = device;
  try { await api("POST", "/api/settings", body); } catch { /* fine */ }
  closeSetup();
});
$("#su-done").addEventListener("click", closeSetup);
$("#su-invite").addEventListener("keydown", (e) => { if (e.key === "Enter") joinNetwork(); });

$("#btn-new-chat").addEventListener("click", () => newChat());
$("#btn-list-menu").addEventListener("click", (e) => listMenu(e.currentTarget));
$("#btn-folder").addEventListener("click", () => openFolderMenu());
$("#chat-title").addEventListener("click", async () => {
  if (!chat.current || !chat.sess) return;
  const title = prompt("Rename this chat:", chat.sess.title);
  if (!title || !title.trim()) return;
  try { chat.sess = await api("PATCH", `/api/sessions/${chat.current}`, { title }); } catch (err) { toast(err.message, true); }
  loadSessions();
});
let searchTimer = 0;
$("#chat-search").addEventListener("input", (e) => {
  chat.q = e.target.value;
  clearTimeout(searchTimer);
  searchTimer = setTimeout(runSearch, 180);
});
$("#chat-search").addEventListener("keydown", (e) => { if (e.key === "Escape") { e.target.value = ""; chat.q = ""; runSearch(); } });
$("#to-bottom").addEventListener("click", () => { const b = $("#messages"); b.scrollTop = b.scrollHeight; $("#to-bottom").hidden = true; });
$("#messages").addEventListener("scroll", () => {
  const b = $("#messages");
  if (b.scrollHeight - b.scrollTop - b.clientHeight < 120) $("#to-bottom").hidden = true;
});
// The thinking box is open while a model thinks and folds when it answers, unless you open or close it yourself.
$("#messages").addEventListener("click", (e) => {
  const sum = e.target.closest(".think > summary");
  if (sum) sum.parentElement._mine = true;
});
// Drag a chat onto a group (or below the groups, for none).
$("#chat-tree").addEventListener("dragstart", (e) => {
  const row = e.target.closest(".chat-row");
  if (!row) return;
  e.dataTransfer.setData("text/x-chimera-chat", row.dataset.chat);
  e.dataTransfer.effectAllowed = "move";
});
$("#chat-tree").addEventListener("dragover", (e) => {
  const zone = e.target.closest("[data-drop]");
  if (!zone || ![...e.dataTransfer.types].includes("text/x-chimera-chat")) return;
  e.preventDefault();
  $$("#chat-tree .drop-on").forEach((z) => { if (z !== zone) z.classList.toggle("drop-on", false); });
  zone.classList.toggle("drop-on", true);
});
$("#chat-tree").addEventListener("dragleave", (e) => {
  const zone = e.target.closest("[data-drop]");
  if (zone && !zone.contains(e.relatedTarget)) zone.classList.toggle("drop-on", false);
});
$("#chat-tree").addEventListener("drop", (e) => {
  const zone = e.target.closest("[data-drop]");
  $$("#chat-tree .drop-on").forEach((z) => z.classList.toggle("drop-on", false));
  const id = e.dataTransfer.getData("text/x-chimera-chat");
  if (!zone || !id) return;
  e.preventDefault();
  const s = chat.sessions.find((x) => x.id === id);
  if (s && (s.group || "") !== zone.dataset.drop) moveChats([id], zone.dataset.drop);
});
document.addEventListener("mousedown", (e) => { const m = $("#menu"); if (m && !m.contains(e.target)) closeMenu(); });
window.addEventListener("resize", closeMenu);
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && $("#menu")) { closeMenu(); e.stopPropagation(); return; }
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k" && view === "chat") { e.preventDefault(); $("#chat-search").focus(); $("#chat-search").select(); }
}, true);

function togglePick(id) {
  if (chat.selected.has(id)) chat.selected.delete(id); else chat.selected.add(id);
  renderSessions();
}
async function toggleGroup(gid) {
  const g = chat.groups.find((x) => x.id === gid);
  if (!g) return;
  g.collapsed = !g.collapsed;
  renderSessions();
  try { await api("PATCH", `/api/chat-groups/${gid}`, { collapsed: g.collapsed }); } catch (err) { toast(err.message, true); }
}
function selAction(t) {
  const list = chat.found || chat.sessions;
  switch (t.dataset.selAct) {
    case "all": list.forEach((s) => chat.selected.add(s.id)); break;
    case "none": chat.selected.clear(); break;
    case "old": {
      const cut = Date.now() - 30 * 86400000;
      chat.selected.clear();
      list.forEach((s) => { if (new Date(s.updated).getTime() < cut) chat.selected.add(s.id); });
      if (!chat.selected.size) toast("No chat is older than 30 days.");
      break;
    }
    case "move": moveMenu(t); return;
    case "delete": deleteChats([...chat.selected]).then(() => { if (!chat.selected.size) setSelecting(false); }); return;
    case "done": setSelecting(false); return;
  }
  renderSessions();
}
$("#composer").addEventListener("submit", (e) => {
  e.preventDefault();
  if (chat.busy) stopGen(); else send();
});
$("#prompt").addEventListener("keydown", (e) => {
  if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
    e.preventDefault();
    if (!chat.busy) send();
  }
});
$("#prompt").addEventListener("input", autosize);
let ctxTimer = 0;
$("#prompt").addEventListener("input", () => { clearTimeout(ctxTimer); ctxTimer = setTimeout(() => S && renderContext(engineFor($("#sel-model").value)), 250); });
$("#sel-think").addEventListener("change", () => S && renderContext(engineFor($("#sel-model").value)));
$("#ctx-range").addEventListener("input", (e) => {
  const r = e.target, eng = engineFor($("#sel-model").value);
  if (!eng || !r._steps) return;
  r._drag = true;
  renderContext(eng, r._steps[Number(r.value)]);
});
$("#ctx-range").addEventListener("change", async (e) => {
  const r = e.target, eng = engineFor($("#sel-model").value);
  r._drag = false;
  if (!eng || !r._steps) return;
  const tokens = r._steps[Number(r.value)];
  if (tokens !== eng.context) await setContext(eng.id, tokens);
});
$("#btn-attach").addEventListener("click", () => {
  if (!attachEngine()) { $("#file-attach").click(); return; }
  openMenu($("#btn-attach"), [mi("Files…", () => $("#file-attach").click()), mi("A folder…", () => $("#folder-attach").click())]);
});
$("#attachments").addEventListener("change", (e) => {
  const k = e.target && e.target.dataset ? e.target.dataset.prep : "";
  if (k === "turn") chat.turnOff = !e.target.checked;
  if (k === "describe") chat.describeOff = !e.target.checked;
  if (k === "glb") chat.glbOff = !e.target.checked;
});
$("#file-attach").addEventListener("change", (e) => { takeFiles([...e.target.files].map((f) => ({ file: f, path: f.name }))); e.target.value = ""; });
$("#folder-attach").addEventListener("change", (e) => { addFiles([...e.target.files].map((f) => ({ file: f, path: f.webkitRelativePath || f.name }))); e.target.value = ""; });
$("#prompt").addEventListener("paste", (e) => {
  const fs = [...((e.clipboardData && e.clipboardData.files) || [])].filter((x) => attachEngine() || /^image\//.test(x.type));
  if (!fs.length) return;
  e.preventDefault();
  takeFiles((attachEngine() ? fs : fs.slice(0, 1)).map((f) => ({ file: f, path: f.name || "pasted" })));
});
$("#composer").addEventListener("dragover", (e) => { if ([...e.dataTransfer.types].includes("Files")) { e.preventDefault(); $("#composer").classList.add("drop"); } });
$("#composer").addEventListener("dragleave", () => $("#composer").classList.remove("drop"));
$("#composer").addEventListener("drop", (e) => {
  $("#composer").classList.remove("drop");
  if (![...e.dataTransfer.types].includes("Files")) return;
  e.preventDefault();
  droppedFiles(e.dataTransfer).then(takeFiles, (err) => toast(err.message, true));
});

$("#btn-open-folder").addEventListener("click", () => api("POST", "/api/open-folder").catch((e) => toast(e.message, true)));
$("#settings-memory").addEventListener("click", (e) => { const b = e.target.closest("[data-mem]"); if (b) memAction(b.dataset.mem, b.dataset.id); });
$("#settings-memory").addEventListener("keydown", (e) => { if (e.target.id === "mem-new" && e.key === "Enter") { e.preventDefault(); memAction("add"); } });
$("#settings-memory").addEventListener("change", async (e) => {
  const body = e.target.id === "mem-on" ? { off: !e.target.checked } : e.target.id === "mem-folder" ? { folder_files_off: !e.target.checked } : null;
  if (!body) return;
  try { mem = await api("POST", "/api/memory", body); } catch (err) { toast(err.message, true); }
  renderMemorySettings();
});
$("#btn-notes").addEventListener("click", () => openChatNotes());
$("#btn-quit").addEventListener("click", async () => {
  if (S && S.lending.running.length && !confirm("A step is still running. Quit anyway? It moves to another device.")) return;
  try { await api("POST", "/api/quit"); } catch { /* already gone */ }
});

document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  if (!$("#dlg-disconnect").hidden) $("#dlg-disconnect").hidden = true;
  else if (!$("#head-maker").hidden && !$("#hm-try").hidden) closeMaker(); // not from the form: it would lose what's typed
  else if (!$("#setup").hidden && setupStep !== "hosted") closeSetup();
});

// ---------- install to Dock (PWA) ----------
let deferredInstall = null;
const installed = () => { try { return matchMedia("(display-mode: standalone)").matches || navigator.standalone; } catch { return false; } };
function refreshDock() {
  const row = $("#dock-row"), hint = $("#dock-hint");
  if (!row) return;
  if (installed()) { row.hidden = true; if (hint) hint.hidden = true; return; }
  row.hidden = false; if (hint) hint.hidden = false;
}
if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => { /* fine; install just won't be offered */ });
}
window.addEventListener("beforeinstallprompt", (e) => { e.preventDefault(); deferredInstall = e; refreshDock(); });
window.addEventListener("appinstalled", () => { deferredInstall = null; toast("Added to your Dock. Open Chimera from there next time."); refreshDock(); });
async function installToDock() {
  if (deferredInstall) {
    deferredInstall.prompt();
    try { await deferredInstall.userChoice; } catch { /* dismissed */ }
    deferredInstall = null;
    refreshDock();
    return;
  }
  if (installed()) { toast("Chimera is already in your Dock."); return; }
  toast("In Chrome or Edge, open the ⋮ menu and choose “Install Chimera” (under Cast, save, and share).", false);
}

// ---------- start ----------
try {
  const v = localStorage.getItem("chimera.view");
  if (v && $(`#view-${v}`)) setView(v);
  if (localStorage.getItem("chimera.task")) { $("#chk-task").checked = true; setTaskMode(true); }
} catch { /* private mode */ }
refreshDock();
connectStream();
