"use strict";

/* Chimera interface. State streams in from the local app at /api/stream. */

const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

let S = null;            // latest state from the app
let view = "network";
const inApp = window.chimeraApp || null; // Chimera's own window says what it is: { kind: "mac", version } (window/); a browser and a phone don't

async function api(method, path, body, signal) {
  const r = await fetch(path, {
    method, signal,
    headers: { "X-Chimera": "1", "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (r.status === 401) { location.replace("/pair"); return new Promise(() => {}); } // a phone that isn't paired any more (phone.go)
  let data = null;
  try { data = await r.json(); } catch { /* no body */ }
  if (!r.ok) throw Object.assign(new Error((data && data.error) || `Something went wrong (${r.status}).`), { status: r.status });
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
  if (el._html === html) return;
  const focus = liveStill(el);
  el.innerHTML = html; el._html = html;
  focus();
}
const normModel = (s) => { s = String(s || "").trim().toLowerCase(); return s && !s.includes(":") ? s + ":latest" : s; };
const sameOwner = (a, b) => String(a || "").trim().toLowerCase() !== "" && String(a || "").trim().toLowerCase() === String(b || "").trim().toLowerCase();
const canChat = (m) => (m.caps && m.caps.length ? m.caps.includes("completion") : !/embed/i.test(m.name));
// The small helper, hydra:1.0, only says whether a picture tool or another Head should take a message (headGate), and
// plans and reviews the long tasks from before Hydra was a switch: it's never offered for chats.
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
const STAR = chi("star");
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
let started = false, owed = false; // every script of the page is here (startPage, at the end); a view waits for that
function setView(v) {
  view = v;
  $$(".mode").forEach((b) => (b.dataset.view === v ? b.setAttribute("aria-current", "page") : b.removeAttribute("aria-current")));
  $$(".view").forEach((s) => (s.hidden = s.id !== `view-${v}`));
  try { localStorage.setItem("chimera.view", v); } catch { /* private mode */ }
  if (!started) { owed = true; return; } // it shows, and has what's in it once they are
  if (S) renderView(); // what changed while another one showed
  if (v === "chat") { for (const draw of [...paintLate]) draw(true); playMarks(); playHelperClocks(); enterChat(); }
  if (v === "library") { loadLibrary(); loadSkills(); loadShelf(); loadStyles(); loadDocs(); }
  if (v === "settings" && typeof loadAllowed === "function") loadAllowed(); // allowed.js
  if (v === "settings" && typeof loadApps === "function") loadApps(); // apps.js
  if (v === "settings" && typeof loadPrograms === "function") loadPrograms(); // programs.js
  drivePoll(v === "models" && modelsTab === "advanced");
  if (typeof cablePoll === "function") cablePoll(v === "models" && modelsTab === "advanced"); // Cable pairs (cable.js)
  tendMarks(); // the logo's clips play only in the view they're in
  liveEntered(v); // what changed meanwhile (live.js)
}

// ---------- the logo in 3D (chimera-3d/: pre-rendered clips with alpha) ----------
// WebM in Chrome, Edge and Firefox, HEVC in Safari. Anywhere else the SVG marks
// stay (the kit's WebP set isn't shipped). With reduced motion the player shows stills.
const L3D = "chimera-3d/";
const can3d = (() => { try { return !!window.ChimeraLogo3D && ChimeraLogo3D.pickFormat() !== "webp"; } catch { return false; } })();
let sw3d = null; // the switch's player (renderDeck)
function clip3d(el, name, loop) {
  if (!can3d || !el) return null;
  const p = mark3d(el, { base: L3D, state: null }); // awake.js: it plays only while it can be seen
  p.play(name, { loop: !!loop });
  return p;
}

// ---------- the state, drawn as it changes (live.js listens for it) ----------
// render draws what the state says, in the view that shows; the others are drawn as they're opened (setView). A page
// nobody can see isn't drawn at all, but for its first time: it is once it's seen again (awake.js).
let drawn = false, drawLate = false;
function render() {
  if (!S) return;
  drawLate = drawn && !awake();
  if (drawLate) return;
  readPulls(); // what's being downloaded: its buttons are in several places
  renderBar();
  renderView();
  if (!drawn && view !== "chat") refreshPickers(); // the message box knows its models before its page is first opened
  drawn = true;
  renderSetupGate();
  if (view !== "models" && typeof assetToolsEnded === "function") assetToolsEnded(); // an install that ended says so wherever you are
  hydraEnded();
  if (view !== "models" && typeof bigModelsEnded === "function") bigModelsEnded(); // a big model that's here now, too
  libraryStatsChanged();
  asksChanged(); // a chat waits for your answer (ask.js)
  if (typeof drawGoing === "function") drawGoing(); // servers and reminders it left going (going.js)
  paintDownloads();
}
onAwake((on) => { if (on && drawLate) render(); if (on) { playMarks(true); playHelperClocks(); } });

// What each view draws from the state. The library's lists come by themselves (loadLibrary and the rest).
function renderView() {
  if (view === "network") { renderDeck(); renderRack(); renderHelp(); renderMine(); if (typeof renderUpdates === "function") renderUpdates(); } // (outside a network too)
  else if (view === "models") {
    renderModels();
    if (drv.view) renderDrives();
    if (typeof renderCableJob === "function" && typeof cab !== "undefined" && cab.view) renderCableJob(); // a copy over a cable (cable.js)
  } else if (view === "chat") refreshPickers();
  else if (view === "activity") renderActivity();
  else if (view === "settings") { renderSettings(); if (typeof renderUpdates === "function") renderUpdates(); }
}

// When this build was made (build_stamp.go), as the logo's small text and Settings say it.
function builtWhen(iso, long) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  return d.toLocaleString(undefined, long ? { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" } : { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }).replace(" at ", ", "); // (WebKit's "Dec 22 at 08:34 PM")
}

function renderBar() {
  const ver = $("#brand-ver");
  if (ver && S) {
    setText(ver, S.version); // when the build was made is in its tooltip and Settings (the user's ask, Nov 28)
    setProp(ver, "title", `Chimera ${S.version}${S.built ? `, built ${builtWhen(S.built, true)}` : ""}`);
  }
  const n = S.network;
  // Just whether this computer is in its network (its name in the tooltip); no credits,
  // now that the network is only your own computers (the balances are in Activity's More).
  let led = "led off", name = "Not in a network", tip = "";
  if (n.joined) {
    led = n.ok ? "led ice" : "led brick";
    name = n.ok ? "Connected to network" : "Can't reach the network";
    tip = `${n.name || "Network"}${S.hosting.enabled ? ", hosted on this computer" : n.address ? ` at ${n.address}` : ""}`;
  } else if (S.hosting.enabled) {
    name = "Hosting a network";
    tip = S.hosting.name || "";
  }
  setProp($("#bar-led"), "className", led);
  setText($("#bar-net-name"), name);
  setProp($("#bar-net"), "title", n.error || tip || name);
  setProp($("#bar-credits"), "hidden", true);
}

// ---------- the deck: connect / disconnect ----------
// The fixed icons (index.html's data-chi).
$$("[data-chi]").forEach((e) => { const [name, cls] = e.dataset.chi.split(" "); e.outerHTML = chi(name, cls); });

function lendState() {
  const L = S.lending;
  if (L.state === "connected" && L.running.length) return "busy";
  return L.state;
}

function renderDeck() {
  const L = S.lending, st = lendState(), sw = $("#switch");
  setAttr(sw, "data-state", st);
  // The 3D switch plays each change of state, then that state's loop (chimera-logo-3d.js). It's made, its fifteen
  // clips with it, as the Network page first shows.
  if (can3d && !sw3d) {
    sw3d = mark3d($("#logo3d"), { base: L3D, state: st }, "network");
    sw.classList.add("has3d");
  } else if (sw3d && sw3d.state !== st) sw3d.setState(st);
  const net = S.network.name || "the network";
  setText($("#state-word"), {
    disconnected: "Disconnected", connecting: "Connecting…", connected: "Connected",
    busy: "Connected", draining: "Finishing up", paused: "Paused",
  }[st] || "Disconnected");

  let line = "", err = false;
  if (st === "disconnected") {
    if (L.error) { line = L.error; err = true; }
    else if (!S.network.joined) line = "Your GPU is all yours. Host or join a network to start lending.";
    else line = `Your GPU is all yours. Connect to lend it to ${net}.`;
  } else if (st === "connecting") {
    line = ollamaWords() || "Getting your models ready…";
  } else if (st === "connected") {
    line = `Lending ${plural(L.shared, "model")} to ${net}. Keep using this computer for lighter things.`;
  } else if (st === "busy") {
    line = `Lending ${plural(L.shared, "model")} to ${net}, and working on a step right now.`;
  } else if (st === "draining") {
    line = `Finishing ${L.running.length === 1 ? "the current step" : plural(L.running.length, "step")}, then disconnecting.`;
  } else if (st === "paused") {
    line = L.reason || "Paused.";
  }
  if ((st === "connected" || st === "busy") && L.note) line += ` ${L.note}`; // lending only an engine now (node.go)
  const el = $("#state-line");
  setText(el, line);
  el.classList.toggle("error", err);

  const b = $("#btn-connect");
  setProp(b, "disabled", st === "connecting");
  setText(b, { disconnected: "Connect", connecting: "Connecting…", draining: "Keep lending" }[st] || "Disconnect");
  setProp(b, "className", st === "disconnected" ? "btn primary" : "btn");
  setProp($("#btn-stop-now"), "hidden", st !== "draining");
  setProp(sw, "disabled", st === "connecting");
  setAttr(sw, "aria-label", st === "disconnected" ? "Connect" : st === "draining" ? "Keep lending" : "Disconnect");

  setHTML($("#running"), L.running.map((r) => {
    const what = r.purpose ? `${esc(r.purpose)} for <strong>${esc(r.requester)}</strong>` : `Running a step for <strong>${esc(r.requester)}</strong>`;
    const toks = r.tokens ? `, ${fmtNum(r.tokens)} tokens so far` : "";
    return `<li><span class="led ice pulse"></span><span>${what} on ${esc(r.model)}${toks}</span></li>`;
  }).join(""));
  renderOllama();
}

// What's being done about Ollama while none answers, "" when nothing is. Where Chimera has one of
// its own (ollama_builtin.go) it starts that itself, after unpacking or downloading it the first time.
function ollamaWords() {
  const o = S.ollama, g = o.getting || {};
  if (o.status === "starting") return o.can_start ? "Starting Ollama…" : "Opening Ollama…";
  if (o.status !== "installing") return "";
  return g.what === "download" && g.total ? `Getting Ollama ready: ${dlSize(g.done || 0)} of ${dlSize(g.total)}` : "Getting Ollama ready…";
}
// A size as downloads are given: 640 MB, 1.7 GB.
const dlSize = (n) => n >= 999.5e6 ? `${(n / 1e9).toFixed(1)} GB` : `${Math.round(n / 1e6)} MB`;
// Whether something that needs Ollama can go ahead: it's up, or Chimera starts it for that.
const ollamaReady = () => !!S && (S.ollama.status === "running" || !!S.ollama.can_start && S.ollama.status !== "installing");
// The folder the models are in, set in Ollama's own app, isn't there: its drive isn't plugged in.
const ollamaAway = (o) => o.away ? `The folder your models are in isn't there now (${o.away}). They're back once its drive is plugged in.` : "";
// Its download's Stop, and the button that has it downloaded after all.
const OLLAMA_STOP = `<button class="btn small" data-act="stop-ollama-download">Stop</button>`;
const OLLAMA_GET = `<button class="btn primary small" data-act="open-ollama">Get Ollama</button>`;

function renderOllama() {
  const o = S.ollama;
  let status = "", sub = "", buttons = "";
  switch (o.status) {
    case "running":
      status = `<span class="led ice"></span><span>Running, version ${esc(o.version || "?")}</span>`;
      sub = ollamaAway(o) || (o.models.length ? `${plural(o.models.length, "model")} downloaded` : "No models downloaded yet");
      break;
    case "starting":
      status = `<span class="led amber pulse"></span><span>${ollamaWords()}</span>`;
      break;
    case "installing":
      status = `<span class="led amber pulse"></span><span>${ollamaWords().replace("Ollama ready:", "it ready:")}</span>`;
      if (o.getting && o.getting.what === "download") { sub = "It runs your models, and is downloaded once."; buttons = OLLAMA_STOP; }
      break;
    case "stopped":
      status = `<span class="led brick"></span><span>Not running</span>`;
      sub = o.error ? `${o.error}.` : "Chimera needs Ollama to lend your GPU.";
      buttons = `<button class="btn primary small" data-act="open-ollama">${o.can_start ? "Start" : "Open"} Ollama</button>`;
      break;
    case "missing":
      if (o.get_bytes) { // none on this computer: Chimera downloads its own, unless that was stopped
        status = `<span class="led brick"></span><span>Not here yet</span>`;
        sub = o.error ? `${o.error}.` : `It runs your models. Chimera can get it for you: ${dlSize(o.get_bytes)}, once.`;
        buttons = OLLAMA_GET;
        break;
      }
      status = `<span class="led brick"></span><span>Not installed</span>`;
      sub = o.error ? `${o.error}.` : S.settings.auto_start_ollama ? "Install Ollama, open it once, then come back." : "Install Ollama, or switch on Chimera's own in Settings (Advanced).";
      buttons = o.error ? "" : `<a class="btn small" href="https://ollama.com/download" target="_blank" rel="noopener">Get Ollama</a>`;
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
  // A computer that's off is no fault (in a network of your own, the others are often off): grey, not red.
  if (!d.online) return { led: "off", text: d.last_seen_sec < 0 ? "Offline" : `Offline, ${agoSec(d.last_seen_sec)}`, cls: "", off: true };
  // Holding a cable pair's layers for the computer at the other end (cable.go): its memory is that one's now.
  const held = (d.pairs || []).find((p) => p.role === "helper" && p.state === "holding" && pairHostWants(d, p));
  if (held) return { led: "ice pulse", text: `Holding ${held.peer_name}'s layers`, cls: "ice" };
  if (!d.ollama_ok && !lendsEngine(d)) return { led: "amber", text: "Ollama not ready", cls: "amber" }; // off, or can't run models
  if (d.draining) return { led: "amber pulse", text: "Finishing up", cls: "amber" };
  if (d.lending && d.busy > 0) return { led: "ice pulse", text: d.slots > 1 ? `Busy, ${d.busy} of ${d.slots}` : "Running a step", cls: "ice" };
  if (d.lending) return { led: "ice", text: "Lending", cls: "ice" };
  return { led: "off", text: "Not lending", cls: "" };
}

// Whether the computer a helper holds layers for still runs that pair, as the network last heard:
// each says so in its own heartbeat, so for a moment after the pair stops one may say it still holds them.
function pairHostWants(helper, p) {
  const host = ((S.network && S.network.devices) || []).find((x) => x.id === p.peer);
  const hosted = host && (host.pairs || []).filter((q) => q.role === "host" && q.peer === helper.id);
  return !hosted || !hosted.length || hosted.some((q) => q.state === "ready" || q.state === "starting" || q.state === "stopping");
}

// A computer that lends an engine (engines.go) runs it without Ollama.
const lendsEngine = (d) => (d.models || []).some((m) => m.engine);
// A model a computer can run now: Ollama's need its Ollama ready, an engine doesn't.
const runnableOn = (d, m) => d.ollama_ok || m.engine;
// A model's name as lists show it: one from Hugging Face without its "hf.co/<who>/" (the
// whole name is in the tooltip, and long ones are cut with … where they're shown).
const shortModel = (n) => String(n || "").replace(/^(hf\.co|huggingface\.co)\/[^/]+\//, "");
// What kind of computer one is, by its icon (icons.js): a laptop, else a desktop. An older Chimera doesn't
// say, but a laptop's graphics card does ("RTX 3080 Ti Laptop GPU").
function deviceIcon(d) {
  const i = (d && d.info) || {};
  return i.laptop || (i.gpus || []).some((g) => /\b(laptop|mobile|max-q)\b/i.test(g.name || "")) ? "laptop" : "computer";
}
// How fast a model is on its computer, as Chimera timed it there and as it has been since (timing.go).
const perSec = (n) => (n >= 9.95 ? Math.round(n) : +Number(n).toFixed(1));
const speedTip = (m) => (m.tok_s ? `, writes ${perSec(m.tok_s)} tokens a second there${m.read_s ? ` and reads ${perSec(m.read_s)}` : ""}` : "") + (m.spill ? ", part of it on the processor" : "");
function unitHTML(d, icon = chi(deviceIcon(d), "unit-ic")) {
  const s = deviceStatus(d), me = d.id === S.device.id, hw = hwLine(d.info), away = awayWords(d);
  const models = (d.models || []).filter(canChat);
  const chips = models.slice(0, 4).map((m) =>
    `<span class="chip" title="${esc(m.name)}: ${esc(m.param_size)} ${esc(m.quant)}${m.engine ? ", an engine: it runs outside Ollama" : ""}${m.loaded ? (m.engine ? ", running" : ", loaded in memory") : ""}${speedTip(m)}">${m.loaded ? '<span class="dot"></span>' : ""}<span class="cn">${esc(shortModel(m.name))}</span><em>${fmtGB(m.size)}</em></span>`).join("");
  const more = models.length > 4 ? `<span class="chip more">${models.length - 4} more</span>` : "";
  let slots = "";
  if (d.online) slots = chips + more || `<span class="chip more">No models shared</span>`;
  return `<div class="unit${s.off ? " offline" : ""}">
    ${icon}
    <div class="who"><div class="name" title="${esc(d.name)}"><span class="led ${s.led}"></span><span class="nm">${esc(d.name)}</span><span class="load" data-load="${esc(d.id)}"></span></div><div class="owner">${me ? '<span class="you">This computer</span>, ' : ""}${esc(d.owner)}</div>${typeof cableTag === "function" ? cableTag(d) : ""}</div>
    <div class="hw">${hw ? `<b title="${esc(hw.main)}">${esc(hw.main)}</b>${esc(hw.sub)}` : ""}${bestForLine(d)}</div>
    <div class="slots">${slots}${eyesNetSlot(d)}</div>
    <div class="status ${s.cls}">${esc(s.text)}${away ? `<span class="elsewhere" title="Something that isn't the network's work is using its graphics, so steps go to a free computer first, and to this one when it's the only one or much the better">${esc(away)}</span>` : ""}${(typeof updateSlot === "function" ? updateSlot : (_, was) => was)(d, d.app_version && S.version && d.app_version !== S.version ? `<span class="ver" title="Everyone should run the same Chimera version">Chimera ${esc(d.app_version)}</span>` : "")}</div>
  </div>`;
}

// How hard a computer is working (load.go), beside its name: how busy its graphics and its processor are, each
// with an icon that fills with it, orange past 65% and red past 75%. What else there is to say is in each one's
// tip. They're filled in by themselves (fillLoads): they change every few seconds, and the rest of a row
// shouldn't be drawn again for it.
const LOAD_MINDS = 50; // load.go's loadMinds
const LOAD_WARM = 65, LOAD_HOT = 75;
// What fills in each one's icon as the load grows, a block at a time from the bottom: the bar on the card and the
// core of the chip (make_pixels.py's faint blocks): where it begins, its bottom, and how wide and high it is.
const LOAD_FILL = { gpu: [13, 12, 1, 8], chip: [5, 11, 6, 6] };
function loadIcon(icon, v) {
  const [x, y, w, h] = LOAD_FILL[icon], n = Math.round(Math.min(v, 100) * w * h / 100), full = Math.floor(n / w), rest = n % w;
  const lit = (full ? `M${x} ${y - full}h${w}v${full}h-${w}z` : "") + (rest ? `M${x} ${y - full - 1}h${rest}v1h-${rest}z` : "");
  return chi(icon).replace("</svg>", `${lit ? `<path d="${lit}"/>` : ""}</svg>`);
}
function loadHTML(d) {
  const l = d.online && d.load;
  if (!l) return ""; // offline, or an older Chimera that doesn't say
  const reading = (icon, v, tip) => {
    if (!(v >= 0)) return ""; // it can't be read there
    return `<span class="reading${v > LOAD_HOT ? " hot" : v > LOAD_WARM ? " warm" : ""}" title="${esc(tip)}">${loadIcon(icon, v)}<span>${v}<small>%</small></span></span>`;
  };
  // Past LOAD_MINDS and yet not busy elsewhere, says the hub: a Head's own server, at the network's work.
  const other = l.others > 0 && (l.others < LOAD_MINDS || d.elsewhere > 0) ? Math.min(l.others, l.gpu) : 0;
  let gpu = `Graphics: ${l.gpu}% busy`;
  if (l.others >= 0 && l.gpu > 0) gpu += `, ${other}% with programs that aren't Chimera's`;
  if (l.vram) gpu += `; its own memory ${l.vram}% full`;
  if (l.temp) gpu += `; ${l.temp} °C`;
  return reading("gpu", l.gpu, gpu) + reading("chip", l.cpu, `Processor: ${l.cpu}% busy${l.mem > 0 ? `; memory ${l.mem}% in use` : ""}`);
}
// What a lending computer is busy with that isn't the network's work, as the hub reads its load (load.go's
// elsewhereLocked): other programs, or a chat of its own person's.
function awayWords(d) {
  if (d.online && d.gives_way) return "Its own work first"; // what runs there waits for its person's programs (yours.go)
  if (!d.online || !d.lending || d.draining || !(d.elsewhere > 0) || (d.pairs || []).some((p) => p.role === "helper" && p.state === "holding")) return "";
  return d.load && d.load.others >= LOAD_MINDS ? "Busy with other work" : "Busy with own work"; // each fits its column
}
function fillLoads() {
  for (const el of $$("[data-load]")) {
    const d = S.network.devices.find((x) => x.id === el.dataset.load);
    setHTML(el, d ? loadHTML(d) : "");
  }
}

function bestForLine(d) {
  const best = (d.online && d.profile && d.profile.best_for) || [];
  if (!best.length) return "";
  return `<span class="bestfor" title="${esc("Best for " + listWords(best.map((b) => b.toLowerCase())))}">Best for ${esc(listWords(best.slice(0, 3).map((b) => b.toLowerCase())))}</span>`;
}

function renderRack() {
  const n = S.network;
  setText($("#rack-title"), n.joined ? (n.name || "Network") : "Network");
  renderInvite();
  const rack = $("#rack");
  if (!n.joined) {
    setText($("#rack-note"), "");
    setHTML(rack, `<div class="empty"><p>You're not in a network yet. Host one on this computer, or join a friend's with their address and invite code.</p>
      <div class="btns"><button class="btn primary" data-act="host">Host a network</button><button class="btn" data-act="join">Join a network</button></div></div>`);
    return;
  }
  if (!n.ok && !n.devices.length) {
    setText($("#rack-note"), "");
    setHTML(rack, `<div class="empty"><p>${esc(n.error || "Can't reach the hub right now.")}</p><div class="btns"><button class="btn" data-act="join">Join a different network</button></div></div>`);
    return;
  }
  const online = n.devices.filter((d) => d.online).length;
  const lending = n.devices.filter((d) => d.lending).length;
  setText($("#rack-note"), `${online} online, ${lending} lending${n.queue ? `, ${n.queue} waiting` : ""}${n.ok ? "" : ", hub unreachable"}`);
  const ordered = [...n.devices].sort((a, b) => (b.id === S.device.id) - (a.id === S.device.id));
  // A cable pair's two computers are drawn together, working as one (cable.js).
  let html = typeof rackWithPairs === "function" ? rackWithPairs(ordered) : ordered.map((d) => unitHTML(d)).join("");
  if (n.devices.length <= 1) {
    html += `<p class="fine">${S.hosting.enabled ? "Only you so far. Send a friend the address and invite code: <b>Advanced</b> shows them." : "Only you so far."}</p>`;
  }
  setHTML(rack, html);
  fillLoads();
  renderEyes(); // and on vision files its models lack (eyes.js)
  if (typeof renderUpdates === "function") renderUpdates(); // a row's word on its update (updates.js), empty in one just drawn
}

function renderInvite() {
  const h = S.hosting, box = $("#invite");
  setProp(box, "hidden", !h.enabled);
  if (!h.enabled) return;
  const addrs = (h.addresses || []).map((a) =>
    `<button class="copy" data-copy="${esc(a.ip)}:${h.port}" title="Copy">${esc(a.ip)}:${h.port} <small>${esc(a.label)}</small></button>`).join("")
    || `<span class="fine">No network address found. Check your Wi-Fi.</span>`;
  setHTML(box, `<span class="k">Address</span><div class="v">${addrs}</div>
    <span class="k">Invite code</span><div class="v"><button class="copy code" data-copy="${esc(h.invite)}" title="Copy">${esc(h.invite)}</button><span class="fine">Friends choose Join a network in their Chimera and enter these.</span></div>`);
}

// ---------- help wanted ----------
function renderHelp() {
  const box = $("#help"), items = (S.network.joined && S.help) || [];
  setProp(box, "hidden", !items.length);
  if (!items.length) { setHTML(box, ""); return; }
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
const BY_NAME_TIP = "Best available, long tasks and Chimera's own jobs then go to other models. As the biggest model in your network it would otherwise get every chat that names none, and a model read from the drive as it runs writes slowly.";
// An engine (a model outside Ollama, such as one read from an SSD as it runs) among this
// computer's models, with its Shared switch (SetLend, engines.go). A cable pair's is under Cable pairs.
function mineEngineHTML(e) {
  const grows = ladderOf(e) && e.ladder.every((v) => v.id === e.id); // its own window does, and the network gets that too
  const meta = e.status === "missing" ? e.error
    : ["outside Ollama", e.context ? `up to ${ctxWord(grows ? e.limit : e.context)} context` : "", e.tok_s ? `${perSec(e.tok_s)} tokens/s` : "", e.sees ? "sees pictures" : ""].filter(Boolean).join(", ");
  const word = e.lend ? "Shared" : "Not shared";
  const right = e.pair ? `<span class="why muted" title="It runs on two computers: share it under Models → Advanced → Cable pairs">${word}</span>`
    : `<label><input type="checkbox" data-engine-lend="${esc(e.id)}" ${e.lend ? "checked" : ""}><span>${word}</span></label>`;
  const byName = e.lend && !e.pair ? `<label class="by-name" title="${esc(BY_NAME_TIP)}"><input type="checkbox" data-engine-byname="${esc(e.id)}" ${e.by_name_only ? "checked" : ""}><span>Only when someone picks it by name</span></label>` : "";
  return `<div class="model${e.lend ? "" : " off"}"><div><div class="mname"><span title="${esc(e.name)}">${esc(e.name)}</span>${e.status === "ready" ? '<span class="loaded">running</span>' : ""}</div><div class="mmeta">${esc(meta)}</div>${byName}</div>${right}</div>`;
}
async function setEngineShared(el, id, what) {
  try {
    const v = await api("POST", `/api/engines/${id}/settings`, what);
    if (what.lend !== undefined) toast(v.lend ? `${v.name} is shared with your network, as ${v.id}` : `${v.name} is only for this computer now`);
  } catch (err) { toast(err.message, true); el.checked = !el.checked; }
}
function renderMine() {
  const o = S.ollama, set = S.settings, hw = hwLine(S.device.info), p = S.profile, engs = S.engines || [];
  setText($("#mine-hw"), hw ? `${S.device.name}: ${hw.main}${hw.sub ? ", " + hw.sub : ""}` : S.device.name);
  const box = $("#mine-models"), engRows = engs.map(mineEngineHTML).join(""), engLent = engs.filter((e) => e.lend).length;
  const note = (lent, all) => setText($("#mine-note"), all ? `${lent} of ${all} shared when you connect` : "");
  if (o.status !== "running") {
    note(engLent, engs.length);
    setHTML(box, `${engRows}<p class="blank">Your ${engs.length ? "Ollama models" : "models"} show up here once Ollama is running.</p>`);
    return;
  }
  if (!o.models.length) {
    note(engLent, engs.length);
    setHTML(box, `${engRows}<p class="blank">${esc(ollamaAway(o)) || `No ${engs.length ? "Ollama models" : "models"} yet. Models has picks that fit this computer.`}</p>`);
    return;
  }
  const unshared = new Set((set.unshared || []).map(normModel));
  let lent = 0;
  const html = o.models.map((m) => {
    const overLimit = m.over_limit;
    const chatty = canChat(m), wanted = !unshared.has(normModel(m.name));
    const tooBig = chatty && m.fits === "too_big";
    const on = chatty && !overLimit && !tooBig && !m.fault && wanted;
    if (on) lent++;
    const caps = (m.caps || []).filter((c) => c !== "completion" && c !== "tools");
    const meta = [m.param_size, fmtGB(m.size), chatty && m.ctx_max ? `up to ${ctxWord(m.ctx_max)} context` : "", chatty && m.tok_s ? `${perSec(m.tok_s)} tokens/s` : "", caps.join(", ")].filter(Boolean).join(", ");
    const fit = chatty && m.fits === "tight" ? ` <span class="fitnote tight" title="${m.spill ? "Bigger than the graphics card's memory: part of it runs on the processor" : "Close to this computer's memory limit"}">Tight fit</span>` : "";
    let right;
    if (!chatty) right = `<span class="why muted">Not a chat model</span>`;
    else if (tooBig && !m.spill) right = `<span class="why" title="It doesn't fit in this computer's memory">Too big to lend</span>`;
    else if (overLimit) right = `<span class="why">Over your ${set.max_model_gb} GB limit</span>`;
    else if (m.fault) right = `<span class="why" title="${esc(`${m.fault[0].toUpperCase()}${m.fault.slice(1)}. Try it again with Test speed, under Models, Advanced`)}">Didn't work</span>`;
    else if (tooBig && m.spill === "untimed") right = `<label title="It's bigger than the graphics card's memory, so part of it runs on the processor. Chimera times it while you lend and this computer has nothing else to do, and shares it if it writes 5 tokens a second or more"><input type="checkbox" data-share="${esc(m.name)}" ${wanted ? "checked" : ""}><span>${wanted ? "Shared once timed" : "Not shared"}</span></label>`;
    else if (tooBig) right = `<span class="why" title="Part of it runs on the processor, and it writes ${perSec(m.tok_s)} tokens a second here. From 5 on it would be shared">Too slow to lend</span>`;
    else right = `<label><input type="checkbox" data-share="${esc(m.name)}" ${on ? "checked" : ""}><span>${on ? "Shared" : "Not shared"}</span></label>`;
    return `<div class="model${on ? "" : " off"}"><div><div class="mname"><span title="${esc(m.name)}">${esc(shortModel(m.name))}</span>${S.timing === m.name ? `<span class="loaded" title="Chimera is finding out how fast it is here">being timed</span>` : m.loaded ? '<span class="loaded">in memory</span>' : ""}${fit}</div><div class="mmeta">${esc(meta)}</div></div>${right}</div>`;
  }).join("");
  note(lent + engLent, o.models.length + engs.length);
  setHTML(box, engRows + html);
}

async function setShared(model, on, box) {
  const cur = (S.settings.unshared || []).filter((m) => normModel(m) !== normModel(model));
  if (!on) cur.push(model);
  try { await api("POST", "/api/settings", { unshared: cur }); }
  catch (e) { toast(e.message, true); if (box) box.checked = !on; }
}

// ---------- downloads ----------
// Chimera downloads models one at a time, whatever page is open (pulls.go); buttons anywhere can add more.
const dl = { progress: {}, on: new Map() }; // on: the models this page has seen on their way, by their short names

function queuePull(tag) {
  tag = String(tag || "").trim();
  if (!tag) return;
  const k = normModel(tag);
  if (dl.progress[k]) return;
  if (!ollamaReady()) { toast(S && ollamaWords() ? "Ollama isn't ready yet. Download it once it is." : "Start Ollama first, then download.", true); return; }
  dl.progress[k] = { pct: 0, text: "Waiting…" };
  dl.on.set(k, { tag, asked: performance.now(), after: Math.max(0, ...((S.pulls || {}).ended || []).map((e) => e.id)) });
  if (S) render();
  api("POST", "/api/ollama/pull", { model: tag, list: true }).catch((e) => {
    delete dl.progress[k];
    dl.on.delete(k);
    toast(`${tag}: ${e.message}`, true);
    if (S) render();
  });
}
async function stopPull(tag) {
  try { await api("POST", "/api/ollama/pull/stop", { model: tag }); } catch (e) { toast(e.message, true); }
}
// readPulls takes how far they are from the state, before the page is drawn.
function readPulls() {
  const p = S.pulls || {}, now = new Map((p.now || []).map((m) => [normModel(m.model), m]));
  for (const [k, m] of now) {
    const pct = m.total ? Math.floor((m.done || 0) / m.total * 100) : 0;
    dl.progress[k] = { pct, text: m.waiting ? "Waiting…" : m.total ? `${pct}% of ${fmtGB(m.total)}` : m.status || "Starting…" };
    dl.on.set(k, { tag: m.model, id: m.id });
  }
  for (const [k, was] of dl.on) {
    if (now.has(k)) continue;
    const end = (p.ended || []).find((e) => normModel(e.model) === k && (was.id ? e.id === was.id : e.id > was.after));
    if (!was.id && !end && performance.now() - was.asked < 10000) continue; // just asked for: it's on the list in a moment
    dl.on.delete(k);
    delete dl.progress[k];
    if (!end || end.stopped) continue;
    if (end.error) { toast(`${end.model}: ${end.error}`, true); continue; }
    toast(`Downloaded ${end.model}`);
    if (normModel($("#pull-name").value) === k) $("#pull-name").value = "";
  }
}

// Progress is painted in place (paintDownloads) so lists don't re-render, and
// their buttons don't move under the pointer, on every progress tick.
function downloadButton(tag, label = "Download") {
  const p = dl.progress[normModel(tag)];
  if (p) return `<span class="dl" data-dl="${esc(normModel(tag))}"><span class="dl-line"><span class="dl-text"></span><button type="button" class="dl-stop" data-pull-stop="${esc(tag)}" title="Stop. What has come so far is kept for the next time" aria-label="Stop the download of ${esc(tag)}">${chi("close")}</button></span><span class="pull-bar"><span></span></span></span>`;
  const off = !ollamaReady();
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
  renderOwned();
  renderFitPanel();
  renderPicks();
  renderCatalog();
  if (typeof renderBigModels === "function") renderBigModels(); // models run from the SSD (big-models.js)
  renderInstalled();
  renderTools();
  if (typeof renderAssetTools === "function") renderAssetTools(); // the picture and 3D tools' installs (asset-tools.js)
  setProp($("#pull-btn"), "disabled", !ollamaReady());
  // One asked for by its name shows under the form, unless it's in one of the lists above.
  const listed = new Set((S.catalog.items || []).map((c) => normModel(c.tag)));
  const named = ((S.pulls || {}).now || []).filter((m) => !listed.has(normModel(m.model)));
  setHTML($("#pull-now"), named.map((m) => `<div class="pull-one"><span>${esc(m.model)}</span>${downloadButton(m.model)}</div>`).join(""));
  renderEngines();
}

// ---------- Models: what's on this computer, what you can get, and the rest behind Advanced ----------
let modelsTab = "mine";
try { const t = localStorage.getItem("chimera.models.tab"); if (["mine", "browse", "advanced"].includes(t)) modelsTab = t; } catch { /* private mode */ }
function setModelsTab(t) {
  modelsTab = t;
  $$("#view-models [data-mtab]").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.mtab === t)));
  $$("#view-models .mtab").forEach((p) => (p.hidden = p.id !== `mtab-${t}`));
  try { localStorage.setItem("chimera.models.tab", t); } catch { /* private mode */ }
  drivePoll(view === "models" && t === "advanced"); // the drives are only listed in Advanced
  if (typeof cablePoll === "function") cablePoll(view === "models" && t === "advanced"); // and the cable pairs (cable.js)
}
// Everything this computer has: its engines, then its Ollama models biggest first, each
// with what it's for, its size, whether it's in memory, and Remove.
const removing = new Set();
function renderOwned() {
  const box = $("#owned");
  if (!box) return;
  const o = S.ollama, engs = S.engines || [], rows = [];
  if (S.engines_say) rows.push(`<p class="own-say">${esc(S.engines_say)}</p>`); // what's wrong with engines.json
  for (const e of engs) {
    const big = typeof bigOwned === "function" && bigOwned(e); // one Chimera got with a click (big-models.js)
    if (big) { rows.push(big); continue; }
    let btn = "";
    if ((e.status === "ready" || e.status === "starting") && !e.external) btn = `<button type="button" class="btn small quiet" data-engine-stop="${esc(e.id)}">Stop</button>`;
    else if (e.status === "stopped" || e.status === "error" || e.status === "missing") btn = `<button type="button" class="btn small quiet" data-engine-start="${esc(e.id)}">Start</button>`;
    rows.push(`<div class="own"><span class="led ${engineLED(e)}"></span><div class="own-main"><b>${esc(e.name)}</b><span class="sub">This computer's own, outside Ollama · ${esc(e.status === "ready" && e.busy ? "writing" : e.status)}${e.context ? ` · ${ctxWordK(e.context)} window` : ""}${e.sees ? " · sees pictures" : ""}${e.lend ? " · shared with your network" : ""}</span>${eyesSlot(`engine:${e.id}`)}</div><span class="own-size"></span><span class="own-act">${btn}</span></div>`);
  }
  if (typeof bigOwnedRest === "function") rows.push(...bigOwnedRest()); // and those on their way
  let note = "";
  if (ollamaWords()) rows.push(`<p class="blank">${ollamaWords().replace(/([^…])$/, "$1.")} Its models show up here once it's running.</p>`);
  else if (o.status !== "running") rows.push(`<p class="blank">Ollama isn't running, so its models can't be listed. ${o.can_start ? "Start" : "Open"} it from Network.</p>`);
  else {
    const ms = [...o.models].sort((a, b) => (b.size || 0) - (a.size || 0));
    for (const m of ms) {
      const caps = m.caps || [];
      const kind = isHelper(m) ? `small helper: ${SMALL_HELPER_DOES}`
        : canChat(m) ? [m.param_size, caps.includes("vision") ? "chat, sees pictures" : "chat", m.remote ? `runs on ${m.remote}` : ""].filter(Boolean).join(", ")
          : caps.includes("embedding") ? "for search (embeddings)" : "not a chat model";
      const busy = removing.has(m.name);
      rows.push(`<div class="own"><span class="led ${m.loaded ? "ice" : "off"}" title="${m.loaded ? "In memory now" : "On disk"}"></span><div class="own-main"><b>${esc(m.name)}</b><span class="sub">${esc(kind)}${m.loaded ? " · in memory" : ""}</span>${eyesSlot(`ollama:${m.name}`)}</div><span class="own-size">${fmtGB(m.size)}</span><span class="own-act"><button type="button" class="btn small quiet remove" data-remove="${esc(m.name)}" ${busy ? "disabled" : ""}>${busy ? "Removing…" : "Remove"}</button></span></div>`);
    }
    if (o.away || !ms.length) rows.push(`<p class="blank">${esc(ollamaAway(o)) || "No Ollama models yet. Find one in Browse."}</p>`);
    note = `${plural(ms.length, "Ollama model")}, ${fmtGB(ms.reduce((n, m) => n + (m.size || 0), 0))} on disk`;
  }
  setText($("#owned-note"), engs.length ? `${plural(engs.length, "engine")}${note ? `, ${note}` : ""}` : note);
  setHTML(box, rows.join(""));
  if (typeof bigPaint === "function") bigPaint(box);
  renderEyes(); // what a row says of a missing vision file (eyes.js)
}
async function removeModel(name) {
  const m = S.ollama.models.find((x) => x.name === name);
  if (!m || removing.has(name)) return;
  const extra = isHelper(m) ? `\n\nThis is the small helper, which ${SMALL_HELPER_DOES}. ${SMALL_HELPER_ELSE}` : m.loaded ? "\n\nIt's in memory now, so it's let go first." : "";
  if (!confirm(`Remove ${name} from this computer? Its ${fmtGB(m.size)} on disk is freed for good. You can download it again from Browse.${extra}`)) return;
  removing.add(name); renderOwned();
  try { const r = await api("POST", "/api/ollama/remove", { name }); toast(`Removed ${r.removed}`); } catch (e) { toast(e.message, true); }
  removing.delete(name);
  if (S) renderModels();
}

function renderFitPanel() {
  const p = S.profile, info = S.device.info || {}, box = $("#fit-panel");
  if (!info.os || !p.usable_gb) { setHTML(box, `<p class="blank">Checking this computer…</p>`); return; }
  const ram = Math.round(info.ram_gb || 0), gpu = (info.gpus || [])[0] || {};
  let where;
  if (info.os === "macOS") where = `${info.chip || "This Mac"} with ${ram} GB of unified memory.`;
  else if (p.accel === "CPU only") where = `No graphics card found, so models run on the processor using ${ram} GB of RAM. Small models only.`;
  else where = `${(gpu.name || "Graphics card").replace(/^NVIDIA GeForce /, "")} with ${Math.round(gpu.vram_gb || 0)} GB of video memory.`;
  const past = info.os === "macOS" || p.accel === "CPU only" ? "they spill onto the CPU, slow down and time out"
    : "part of one runs on the processor: slower, and some are still quick enough to share";
  const sub = `${where} Models that need up to ${gb(p.comfort_gb)} (with an 8K context) run with room to spare. Past ${gb(p.max_gb)} ${past}.`;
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

// The small helper's row comes last, and its button is a quiet one: nobody needs it since the planner in it is retired (the
// user, Dec 29 2026). It's had from the network's host, not from ollama.com: the host hands out its own copy. Where there's
// none that has it, it comes from Chimera's page on GitHub: this computer's own download, which every window shows
// (helper_github.go).
const SMALL_HELPER_DOES = "decides whether a picture tool should take a message", SMALL_HELPER_ELSE = "Hydra doesn't need it, and without it the quickest model decides.";
function helperPick() {
  const h = S.helper;
  if (!h) return "";
  const g = h.get || {};
  let mid = `<span class="pdate"></span><span class="psize">${h.size_gb ? gb(h.size_gb) : ""}</span>`, why = "";
  const what = `The small helper ${SMALL_HELPER_DOES}. ${SMALL_HELPER_ELSE}`;
  const off = !ollamaReady();
  let act;
  if (h.installed) act = `<span class="have" title="${h.sharing ? "The computers in your network can get it from this one" : ""}"><span class="led ice"></span>${h.sharing ? "Installed, shared" : "Installed"}</span>`;
  else if (dl.progress.helper) act = `<span class="dl" data-dl="helper"><span class="dl-text"></span><span class="pull-bar"><span></span></span></span>`;
  else if (h.installing) act = `<span class="fine" title="${inApp ? "Started from your phone, or before this page was loaded again" : "Started from another window, or before this page was reloaded"}">Getting it from the host…</span>`;
  else if (g.state === "running") {
    dl.progress.hydra = hydraFigures(g);
    mid = `<span class="dl pget" data-dl="hydra"><span class="dl-text"></span><span class="pull-bar"><span></span></span></span>`;
    act = `<button class="btn small quiet" data-act="stop-hydra" title="What has come is kept, and you can go on from there">Stop</button>`;
  } else if (h.offered) act = `<button class="btn small quiet" data-act="get-helper" title="Copies it from your network's host${h.size_gb ? ` (${gb(h.size_gb)})` : ""}" ${off ? "disabled" : ""}>Get from host</button>`;
  else {
    const all = gb(g.total / 1e9), failed = g.state === "failed";
    const others = S.hosting.enabled ? " The other computers in your network can then copy it from this one." : S.network.joined ? " Your network's host doesn't have it: once it does, the other computers can copy it from there." : "";
    const tip = `Downloads it from Chimera's page on GitHub (${all})${g.done ? `, from where it was: ${dlSize(g.done)} of it is here` : ""}. It needs ${gb(g.need_gb)} free while it's set up.${others}`;
    mid = g.done ? `<span class="pget">${dlSize(g.done)} of ${all}</span>` : `<span class="pdate"></span><span class="psize">${all}</span>`;
    act = `<button class="btn small quiet" data-act="get-hydra" title="${off ? "Ollama isn't running" : esc(tip)}" ${off ? "disabled" : ""}>${failed ? "Try again" : g.done ? "Go on" : "Get it"}</button>`;
    if (failed) why = `<span class="fine warn perr">${esc(g.error)}</span>`;
  }
  const where = h.devices && h.devices.length ? ` On ${h.devices.length === 1 ? h.devices[0] : h.devices.length + " computers"} now.` : "";
  return `<div class="pick"><span class="role">Small helper</span><span class="pname" title="${esc(what + where)}">${esc(h.model)}<em>${SMALL_HELPER_DOES}</em></span>${mid}<span class="pact">${act}</span>${why}</div>`;
}

function hydraFigures(g) {
  if (g.doing !== "download") return g.doing === "setup" ? { pct: 100, text: "Setting it up…" } : { pct: 0, text: ollamaWords() || "Starting…" };
  const pct = Math.floor((100 * (g.done || 0)) / g.total);
  return { pct, text: `${pct}% of ${gb(g.total / 1e9)}` };
}

async function hydraAsk(what) { // "get" or "stop"
  const h = S.helper, g = h && h.get;
  try {
    await api("POST", `/api/helper/${what}`);
    hydraGoing = what === "get"; // it may be over before the page hears that it runs,
    if (hydraGoing && g && S.helper === h) g.state = "running"; // and how an earlier try ended isn't how this one did
  } catch (e) { toast(`Small helper: ${e.message}`, true); }
}

// Its download has ended: said wherever you are.
let hydraGoing = false;
function hydraEnded() {
  const h = S.helper || {}, g = h.get || {};
  if (hydraGoing && h.installed) toast("The small helper is set up on this computer");
  else if (hydraGoing && g.state === "failed") toast(`Small helper: ${g.error}`, true);
  hydraGoing = g.state === "running";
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
    toast("The small helper is set up on this computer");
  } catch (e) {
    toast(`Small helper: ${e.message}`, true);
  } finally {
    delete dl.progress.helper;
    if (S) render();
  }
}

function renderPicks() {
  const items = S.catalog.items || [], box = $("#picks");
  const isMac = (S.device.info || {}).os === "macOS";
  setHTML(box, (S.catalog.roles || []).map((r) => {
    const c = items.find((x) => x.tag === r.tag);
    if (!c) {
      const why = r.role === "images" && !isMac ? "Ollama makes pictures on Macs only. On a PC with an NVIDIA card Z-Image Turbo does: install it above, under Picture and 3D tools, and your whole network can use it."
        : "Nothing in the list fits well here.";
      return `<div class="pick none"><span class="role">${esc(r.name)}</span><span class="pname">${esc(why)}</span></div>`;
    }
    const act = c.installed ? `<span class="have"><span class="led ice"></span>Installed</span>` : downloadButton(c.tag);
    const month = releasedMonth(c.released);
    return `<div class="pick"><span class="role">${esc(r.name)}</span><span class="pname" title="${esc(c.blurb)}">${esc(c.label)}<em>${esc(c.tag)}</em></span><span class="pdate"${month ? ` title="Released ${esc(releasedDay(c.released))}"` : ""}>${esc(month)}</span><span class="psize">${gb(c.size_gb)}</span><span class="pact">${act}</span></div>`;
  }).join("") + helperPick());
}

const ROLE_WORDS = { general: "general", coding: "coding", reasoning: "reasoning", vision: "images in", audio: "audio in", fast: "quick replies", embeddings: "search", images: "making images" };

// ---------- when the catalog's models came out ----------
// catalog.go gives a model's release as "2026-12-04", or "2026-12" when only the month is
// known, and none when it couldn't be found.
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const NEW_DAYS = 60; // how long a model is marked New after it came out
function releasedDate(s) {
  const m = /^(\d{4})-(\d{2})(?:-(\d{2}))?$/.exec(String(s || ""));
  if (!m) return null;
  const y = +m[1], mo = +m[2] - 1, d = m[3] ? +m[3] : 1, t = new Date(Date.UTC(y, mo, d));
  return t.getUTCFullYear() === y && t.getUTCMonth() === mo && t.getUTCDate() === d ? t : null;
}
// "Dec 2026", or "" when it isn't known.
function releasedMonth(s) {
  const t = releasedDate(s);
  return t ? `${MONTHS[t.getUTCMonth()]} ${t.getUTCFullYear()}` : "";
}
// "December 4, 2026", or "December 2026" when only the month is known.
function releasedDay(s) {
  const t = releasedDate(s);
  if (!t) return "";
  // Spelled here: a browser takes a tenth of a millisecond over a date in words, and there are 30 cards.
  const month = "January February March April May June July August September October November December".split(" ")[t.getUTCMonth()];
  return `${month} ${/-\d{2}-\d{2}$/.test(s) ? `${t.getUTCDate()}, ` : ""}${t.getUTCFullYear()}`;
}
// Out in the last 60 days. A month alone counts from its first day, so a model is never marked
// new when it might not be; a day ahead is let through for time zones.
function releasedNew(s, now = Date.now()) {
  const t = releasedDate(s);
  if (!t) return false;
  const age = now - t.getTime();
  return age > -864e5 && age <= NEW_DAYS * 864e5;
}
const newMark = (c) => (releasedNew(c.released) ? `<span class="new" title="Out in the last ${NEW_DAYS} days">New</span>` : "");
// "Released Dec 2026 · Apache 2.0": when a model came out and its licence, whichever are known.
function releasedLine(c) {
  const month = releasedMonth(c.released);
  return [month && `Released ${month}`, c.license].filter(Boolean).join(" · ");
}
function releasedHTML(c) {
  const line = releasedLine(c), day = releasedDay(c.released);
  return line ? `<p class="cmeta"${day ? ` title="Released ${esc(day)}"` : ""}>${esc(line)}</p>` : "";
}
// The catalog newest first: those with no date last, and otherwise in its own order.
function catalogNewest(items) {
  const when = (c) => { const t = releasedDate(c.released); return t ? t.getTime() : -Infinity; };
  return items.map((c, i) => ({ c, i, t: when(c) })).sort((a, b) => b.t - a.t || a.i - b.i).map((x) => x.c);
}
// How the catalog is listed, kept between visits: by kind (its own order) or newest first.
let catalogOrder = "kind";
try { if (localStorage.getItem("chimera.catalog.order") === "newest") catalogOrder = "newest"; } catch { /* private mode */ }
function setCatalogOrder(o) {
  catalogOrder = o === "newest" ? "newest" : "kind";
  try { localStorage.setItem("chimera.catalog.order", catalogOrder); } catch { /* private mode */ }
  if (S) renderCatalog();
}
// The jobs this computer's picks are for, by model: "qwen4:35b-a3b" → ["general", "coding", …].
function pickedRoles(roles) {
  const m = new Map();
  for (const r of roles) if (r.tag) m.set(r.tag, [...(m.get(r.tag) || []), r.role]);
  return m;
}
// A card's Recommended mark is for this computer's picks, and for a model recommended for a job
// (catalog.go's recommended_for) that fits here with room to spare. Its tooltip says which.
function recommendTip(c, picked) {
  const jobs = (roles) => listWords(roles.map((r) => ROLE_WORDS[r] || r));
  const rec = c.fit === "comfortable" ? c.recommended_for || [] : [], mine = picked.get(c.tag) || [];
  return [rec.length && `Recommended for ${jobs(rec)}`, mine.length && `This computer's pick for ${jobs(mine)}`].filter(Boolean).join(". ");
}

function renderCatalog() {
  const box = $("#catalog");
  $$("#catalog-order [data-corder]").forEach((b) => setAttr(b, "aria-pressed", b.dataset.corder === catalogOrder));
  const items = catalogOrder === "newest" ? catalogNewest(S.catalog.items || []) : S.catalog.items || [];
  const picked = pickedRoles(S.catalog.roles || []);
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
    const tip = dim ? "" : recommendTip(c, picked);
    return `<div class="cat${dim ? " dim" : ""}">
      <div class="cname"><b>${esc(c.label)}</b><span class="tag">${esc(c.tag)}</span>${newMark(c)}${tip ? `<span class="best" title="${esc(tip)}.">Recommended</span>` : ""}<p>${esc(c.blurb)}${roles ? ` Good for ${esc(roles)}.` : ""}${c.over_limit ? " Bigger than your lending limit." : ""}</p>${releasedHTML(c)}</div>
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
  if (o.status !== "running") { setText($("#installed-note"), ""); setHTML(box, `<p class="blank">${ollamaWords() || "Start Ollama to see your models."}</p>`); return; }
  if (!o.models.length) { setText($("#installed-note"), ""); setHTML(box, `<p class="blank">${esc(ollamaAway(o)) || "Nothing yet. Download a recommended model."}</p>`); return; }
  const total = o.models.reduce((a, m) => a + m.size, 0);
  setText($("#installed-note"), `${plural(o.models.length, "model")}, ${fmtGB(total)} on disk`);
  setHTML(box, o.models.map((m) => {
    const chatty = canChat(m), f = fitOf(m.fits);
    const bits = [];
    if (chatty) {
      if (isHelper(m)) bits.push(`the small helper: ${SMALL_HELPER_DOES}`);
      if (m.remote) bits.push(`runs on <b>${esc(m.remote)}</b>, not on this computer`);
      else bits.push(`needs about <b>${gb(m.need_gb)}</b>`);
      if (m.ctx_max && !m.remote) bits.push(`up to <b>${ctxWord(m.ctx_max)}</b> context here`);
      if (m.tok_s) bits.push(`<b>${perSec(m.tok_s)}</b> tokens/s measured${m.read_s ? `, reads <b>${perSec(m.read_s)}</b>` : ""}`);
      else if (m.est_tok_s && m.fits !== "too_big") bits.push(`about ${Math.round(m.est_tok_s)} tokens/s (estimate)`);
      if (m.tok_s && m.start_s >= 1) bits.push(`ready in <b>${Math.round(m.start_s)} s</b>`);
      if (m.spill) bits.push("part of it runs on the processor");
      if (m.fault) bits.push(`<b class="err">didn't work</b>: ${esc(m.fault)}`);
    } else bits.push(esc(fmtGB(m.size)), "not a chat model");
    const caps = (m.caps || []).filter((c) => !["completion", "tools", "thinking"].includes(c));
    if (caps.length) bits.push(esc(caps.join(", ")));
    const testing = bench.running === m.name || S.timing === m.name;
    const btn = chatty && (m.fits !== "too_big" || m.spill)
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
    toast(r.tok_s ? `${name} writes ${perSec(r.tok_s)} tokens a second here${r.read_s ? ` and reads ${perSec(r.read_s)}` : ""}` : `${name} answered, too briefly to time it`);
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
    const bits = [r.purpose, r.model && String(r.purpose || "").endsWith(r.model) ? "" : r.model, r.tokens ? `${fmtNum(r.tokens)} tokens` : "", r.tok_s ? `${r.tok_s} per second` : "", r.wait_s >= 5 ? `waited ${Math.round(r.wait_s)}s` : "", r.status === "cancelled" ? "stopped early" : ""].filter(Boolean);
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
  renderWebSettings();
  renderNetworkSettings();
  renderLibrarySettings();
  renderMemorySettings();
  if (typeof renderPhoneSettings === "function") renderPhoneSettings(); // phone.js
  if (typeof renderAllowedSettings === "function") renderAllowedSettings(); // allowed.js
  if (typeof renderAppsSettings === "function") renderAppsSettings(); // apps.js
  if (typeof renderProgramsSettings === "function") renderProgramsSettings(); // programs.js
  $$("[data-setting]").forEach((el) => {
    if (document.activeElement === el) return;
    const v = set[el.dataset.setting];
    if (el.type === "checkbox") setProp(el, "checked", !!v);
    else if (String(el.value) !== String(v ?? "")) el.value = v ?? "";
  });
  const steps = $("#steps-say"), stepsSay = stepsWords(S.engines || [], set.max_slots || 1);
  setText(steps, stepsSay);
  setProp(steps, "hidden", !stepsSay);
  const canCheck = !!(S.profile && S.profile.can_check);
  const cr = $('[data-setting="check_results"]');
  if (cr) {
    setProp(cr, "disabled", !canCheck);
    if (!canCheck) cr.checked = false; // it can't run here, whatever the setting says
  }
  const crNo = $("#check-results-no");
  if (crNo) setProp(crNo, "hidden", canCheck);
  if (crNo && set.no_sandbox) setText(crNo, `This computer can't make that sandbox (${set.no_sandbox}), so its long tasks' scripts aren't run.`);
  const owner = $('[data-setting="owner"]');
  setProp(owner, "disabled", !!S.network.joined);
  setText($("#owner-hint"), S.network.joined
    ? "Your name is tied to your credits in this network. Leave the network to change it."
    : "Friends see this next to your credits.");
  // The network this computer hosts is named after it (Hub.FollowName).
  const named = $("#net-named"), netName = (S.network && S.network.name) || "";
  setProp(named, "hidden", !(S.hosting && S.hosting.enabled && netName));
  if (!named.hidden) setText(named, netName === `${set.device_name}'s network` ? `The network you host is named after it: ${netName}.` : `The network you host is called ${netName}.`);
  const o = S.ollama;
  setText($("#ollama-which"), o.status === "running" ? `Running now: version ${o.version || "?"}, ${o.ours ? "started by Chimera" : "started outside Chimera"}.` : "");
  renderOllamaPlaces();
  setText($("#data-dir"), S.data_dir);
  setText($("#version"), `Chimera ${S.version}${S.built ? `, built ${builtWhen(S.built, true)}` : ""}`);
  const idle = $("[data-netsetting]");
  if (idle && document.activeElement !== idle && String(idle.value) !== String(S.network.verify_idle_min || "")) idle.value = S.network.verify_idle_min || "";
}

// Below Steps at once: how many answers at once Ollama gives, and the button that has it give as many (ollama_places.go).
function renderOllamaPlaces() {
  const v = S.ollama.places;
  setProp($("#ollama-places"), "hidden", !v);
  if (!v) return;
  setText($("#ollama-places-say"), v.say);
  setProp($("#ollama-places-do"), "hidden", !v.button);
  setText($("#ollama-places-do"), v.button || "");
}

function renderLibrarySettings() {
  const n = S.network, box = $("#settings-library");
  let html = `<h2 class="section-title">Library</h2>`;
  if (!n.joined) {
    html += `<p class="fine">Join a network to share what works. Replies you give a thumbs up become reusable code, Blender scripts and lessons. For now only long tasks that a script starts reuse them.</p>`;
  } else if (n.admin) {
    const st = n.library || {};
    html += `<p class="fine">This computer hosts the network, so it reviews the library. ${plural(st.total || 0, "entry", "entries")}: ${st.verified || 0} verified, ${st.unverified || 0} being checked, ${st.flagged || 0} flagged.</p>
      <label class="row toggle"><span>Test library scripts on this computer</span><input type="checkbox" data-setting="run_tests" ${(S.profile&&S.profile.can_test)?"":"disabled"}></label>
      <p class="fine">When this computer is lending and idle, it test-runs Python and Blender scripts from the library to make sure they work. Each one runs in a sandbox with no network, your home folder hidden and writes allowed only in a throwaway folder; anything that deletes files, reaches the network or starts other programs is refused before it runs.${(S.profile&&S.profile.can_test)?"":" This computer can&#39;t make that sandbox ("+esc(S.settings.no_sandbox||"it needs macOS, or bwrap on Linux")+"), so test runs stay off and entries wait for a computer that can."}</p>`;
  } else {
    html += `<p class="fine">${esc(n.host || "The host")} hosts this network and reviews the library on the hosting computer. Give a reply a thumbs up and say what worked to add to it.</p>`;
  }
  const plugins = (S.profile && S.profile.plugins) || [], made = S.made_heads || [];
  html += `<h2 class="section-title spaced">Heads</h2>
    <label class="row toggle"><span>Let the pool use my Heads</span><input type="checkbox" data-setting="lend_plugins"></label>
    <p class="fine">A Head is a tool installed on this computer that the whole pool can call: an image generator, a 3D-mesh maker, a program of your own. <b>Make a Head</b> turns a program or a server on this computer into one, no code needed; or drop a Head's folder (it has a <code>plugin.json</code>) into Chimera's heads folder. It shows up here when it can run. When someone asks for what a Head makes — with a picture, or just in words — it runs here in a sandbox: no internet (a Head may talk to a server on this computer if it says so), your home folder hidden except the Head's own folders. Their ratings decide which Head the pool picks when several could do a job, and you earn bonus credits every time your Head does a job for someone else, plus more when they give it a thumbs up.</p>
    ${plugins.length ? `<ul class="plugin-list">${plugins.map((p) => `<li><span class="led ${p.have ? "ice" : "off"}"></span><span class="grow"><b>${esc(p.name)}</b> ${esc(p.version || "")}<span class="detail">${esc(p.have ? p.summary : "Can't run here: " + (p.note || ""))}</span></span><span class="head-btns"><label class="head-lend" title="${S.settings.lend_plugins ? "Lend this Head to the pool: other people's requests can run it here. Your own computers use it either way." : "Turn on Let the pool use my Heads first."}"><input type="checkbox" data-head-lend="${esc(p.id)}" ${S.settings.lend_plugins && (S.settings.head_lending || {})[p.id] !== false ? "checked" : ""} ${S.settings.lend_plugins ? "" : "disabled"}> Lend</label>${made.includes(p.id) ? `<button class="btn small quiet" data-head-edit="${esc(p.id)}">Change</button>` : ""}<button class="btn small quiet" data-head-try="${esc(p.id)}">Try</button></span></li>`).join("")}</ul>
    <p class="fine">Lend switches a single Head off for other people's requests while you lend the rest.${plugins.some((p) => p.id === "mixxer") ? " Some Heads start switched off because lending them lends a lot: Mixxer gives each job up to 2 hours of this computer's GPU, and the songs in its song folders." : ""}</p>` : `<p class="fine">No Heads installed yet. Models → Browse has some, for pictures and 3D.</p>`}
    ${(S.profile && S.profile.can_test === false) ? `<label class="row toggle"><span>Run Heads without a sandbox on this computer</span><input type="checkbox" data-setting="unsandboxed_heads" ${S.settings.unsandboxed_heads ? "checked" : ""}></label>
    <p class="fine warn">${S.settings.no_sandbox ? `This computer can't sandbox Heads (${esc(S.settings.no_sandbox)}), so they're off here unless you allow this.` : "This computer (Windows) has no sandbox Chimera trusts, so Heads are off here unless you allow this."} With it on, a Head runs with your normal permissions — only install Heads you trust, from people you trust. The Head's code is always yours, installed here by you; what arrives from the pool is just the picture or words it works on.</p>` : ""}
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
    // How it's reached (hub_reach.go): over Tailscale it works away from home too, and a
    // computer that can't reach its hub stays in the network and keeps looking for it.
    const via = n.via === "tailscale" ? " (Tailscale)" : n.via === "lan" ? " (home network)" : "";
    html += `<dl class="kv"><dt>Network</dt><dd>${esc(n.name || "Unnamed")}</dd><dt>Hub</dt><dd><span class="mono">${esc(n.address)}</span>${via}</dd>
      <dt>Status</dt><dd>${n.ok ? "Connected" : `<span style="color:var(--brick)">${esc(n.error || "Can't reach the hub")}</span>`}</dd></dl>
      <p class="fine">${n.via === "tailscale" ? "Reached over Tailscale, so it works away from home too. " : n.via === "lan" ? "Reached on your home network. With Tailscale on this computer and the host, it moves to the host's Tailscale address by itself. " : ""}${n.ok ? "" : "This computer stays in the network and keeps looking for the host; chats run on its own models meanwhile."}</p>
      <div class="btn-row"><button class="btn" data-act="join">Join a different network</button><button class="btn danger" data-act="leave">Leave network</button></div>`;
  } else {
    html += `<p class="fine">Not in a network.</p><div class="btn-row"><button class="btn primary" data-act="host">Host a network</button><button class="btn" data-act="join">Join a network</button></div>`;
    if (h.error) html += `<p class="fine" style="color:var(--brick)">${esc(h.error)}</p>`;
  }
  if (typeof updatesSetting === "function") html += updatesSetting(); // updates.js
  // Pool address: a hub every device joins on its own, from any network. Drawn once, beside the rest: an address
  // half typed was lost when the rest changed, or saved as far as it went.
  if (!$("#net-now")) box.innerHTML = `<div id="net-now"></div><label class="row stack" style="margin-top:16px"><span>Pool address</span><input class="field mono" data-setting="pool_addr" placeholder="e.g. 100.x.x.x:7480 (a computer's Tailscale address)" spellcheck="false"></label>
    <p class="fine">A hub every device joins automatically when Chimera opens, from any network. Point it at one always-on host (its Tailscale address works from anywhere). Leave blank to just use the local Wi-Fi.</p>`;
  setHTML($("#net-now"), html);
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
  railSoon(); // Session shows it too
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
  const typed = liveWords(box);
  const rows = mem.entries.map((e) => `<li class="mem-row"><span class="grow">${esc(e.text)}${e.source === "remember" ? `<span class="detail">From “remember that…” in a chat</span>` : ""}</span>`
    + `<span class="mem-btns"><button type="button" class="btn quiet" data-mem="change" data-id="${esc(e.id)}">Change</button><button type="button" class="btn quiet" data-mem="delete" data-id="${esc(e.id)}">Delete</button></span></li>`).join("");
  setHTML(box, `<h2 class="section-title">Memory</h2>
    <label class="row toggle"><span>New chats start with my memory</span><input type="checkbox" id="mem-on" ${mem.off ? "" : "checked"}></label>
    <p class="fine">Short notes about you and how you work, for the models you chat with, your other computers' too. New chats start with them. A chat you already have gets a line with what changed at the end of your next message, so its model doesn't read it all again. Long tasks and Heads never get them. A project's own rules go in its group's notes instead (the group's menu, Notes).</p>
    ${rows ? `<ul class="mem-list">${rows}</ul>` : `<p class="fine">Nothing yet. Add a line here, or start a message with “remember that…”.</p>`}
    <div class="mem-add"><input class="field" id="mem-new" maxlength="600" placeholder="Something to remember, like “I model machines in Blender 5.2”"><button type="button" class="btn" data-mem="add">Add</button></div>
    <div class="mem-use"><span class="ctx-bar ${pct >= 90 ? "tight" : ""}" title="${pct}% full"><span style="width:${pct}%"></span></span><span class="fine">${fmtNum(mem.used)} of ${fmtNum(mem.limit)} characters</span>${mem.entries.length ? `<button type="button" class="btn quiet" data-mem="reset">Reset…</button>` : ""}</div>
    <label class="row toggle mem-folder"><span>New chats read a notes file from their folder</span><input type="checkbox" id="mem-folder" ${mem.folder_files_off ? "" : "checked"}></label>
    <p class="fine">A file called CHIMERA.md, AGENTS.md or CLAUDE.md at the top of a chat's folder, up to 20,000 characters. To keep one chat free of all your notes, switch them off in that chat's Session, under Notes, where you can also see and change this memory and the folder's file.</p>`);
  typed();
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
async function memAction(act, id, inp = $("#mem-new")) {
  try {
    if (act === "add") {
      const text = inp.value.trim();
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
  railSoon();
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
// What the model is told before and beside your words (told.go): Chimera's note, what goes along with a message, and
// its tools. A new chat's is what it would be told now.
async function openTold() {
  const p = pickedModel(), engine = p.model.startsWith("engine:") ? p.model.slice(7) : "", q = new URLSearchParams();
  if (chat.current) q.set("chat", chat.current);
  else for (const [k, v] of [["group", chat.group], ["no_notes", chat.noNotes && "1"], ["no_web", chat.noWeb && "1"], ["tools", chatTools() && "1"]]) if (v) q.set(k, v);
  if (!chat.current && typeof chatWorkIn === "function") for (const id of chatWorkIn()) q.append("work_in", id); // programs.js
  const here = engine ? null : toolsEngine();
  if (engine) q.set("engine", engine);
  else if (here) q.set("ollama", here.id.slice(7));
  let t;
  try { t = await api("GET", `/api/told?${q}`); } catch (e) { toast(e.message, true); return; }
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = toldHTML(t);
  document.body.appendChild(box);
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => {
    const b = e.target.closest("[data-told]");
    if (e.target === box || (b && b.dataset.told === "close")) close();
    else if (b && b.dataset.told === "copy") writeClip([t.note, t.lines].filter(Boolean).join("\n\n")).then(() => toast("Copied"), () => toast("Couldn't copy it", true));
    else if (b && b.dataset.told === "memory") { close(); setView("settings"); $("#settings-memory").scrollIntoView({ block: "start" }); }
  });
  $("[data-told=close]", box).focus();
}
function toldHTML(t) {
  const part = (title, body, open) => `<details class="cn-part"${open ? " open" : ""}><summary>${title}</summary>${body}</details>`;
  const tools = t.tools || [];
  return `<div class="dialog notes-dialog told-dialog" role="dialog" aria-modal="true" aria-labelledby="told-title">
    <h2 class="dialog-title" id="told-title">What the model is told</h2>
    <p class="fine">${t.fresh ? "A new chat with this model starts with this, before your first words." : "Its model reads this before the chat, with every message. A chat keeps the note it began with."}${t.older ? " This one is from an earlier Chimera: <b>Update this chat</b> in its menu brings it up to date." : ""}</p>
    <div class="cn-what">${t.note ? part("Chimera's note", `<pre>${esc(t.note)}</pre>`, true) : '<p class="fine">No note: this chat is from before Chimera had one.</p>'}
    ${t.lines ? part(t.fresh ? "Along with your first message" : "Along with your newest message", `<pre>${esc(t.lines)}</pre>`, true) : ""}
    ${tools.length ? part(`Its ${plural(tools.length, "tool")}`, `<dl class="told-tools">${tools.map((x) => `<dt>${esc(x.name)}</dt><dd>${esc(x.what)}</dd>`).join("")}</dl>`) : ""}</div>
    <p class="fine">To tell your chats something yourself, add it to your memory or to a group's notes.</p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-told="memory">Edit my memory</button><button type="button" class="btn quiet" data-told="copy">Copy</button><button type="button" class="btn" data-told="close">Done</button></div>
  </div>`;
}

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
    ? (off ? "It keeps what it started with and isn't told about changes. To start it again without notes, pick Update this chat in its menu (its model then reads the whole chat again)."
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
  // An engine picked that sees pictures sees this chat's once it's updated (engine_pictures.go):
  // the pictures it was shown before go again as pictures.
  const eng = engineFor($("#sel-model").value) || (typeof toolsEngine === "function" ? toolsEngine() : null), sight = !!(eng && eng.sees);
  let chars = 0, pics = 0;
  const newestPics = sight ? vmcNewestBriefPics(sess.messages || []) : null; // only the newest brief's pictures go
  for (const m of sess.messages || []) {
    chars += (m.content || "").length + (m.files_note || "").length + (m.vmc_line || "").length + (m.jobs_line || "").length + (m.game_line || "").length + (m.orch_line || "").length; // a visual memory's brief goes with its message, what it was told of its jobs, and what its plan's pieces gave
    if (sight) for (const f of m.attached || []) if (f.seen && f.seen.sum) pics += f.seen.tokens || 0;
    if (sight && m === newestPics) for (const p of m.vmc_pictures || []) pics += (p && p.tokens) || 0;
  }
  const tokens = Math.round(chars / 3) + pics, mins = Math.max(1, Math.round(tokens / 28 / 60));
  const what = sess.legacy
    ? "It gets an engine's tools (reading and writing its folder, having pictures looked at, running scripts, checking pages, asking your other computers) and your notes as they are now"
    : "It starts again with Chimera's note, the tools and your notes as they are now";
  const sees = sight && !sess.sees ? `, and ${eng.name} sees the pictures you attach to it from then on` : "";
  if (!confirm(`${what}${sees}. ${eng ? eng.name : "Its model"} then reads the whole chat again on your next message: about ${fmtNum(tokens)} tokens${eng && eng.ollama ? "" : `, roughly ${plural(mins, "minute")}`}.\n\nUpdate “${sess.title}”?`)) return;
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
  if (el.dataset.type === "int0") v = parseInt(v, 10) || 0;
  if (el.dataset.type === "float") v = Math.max(0, parseFloat(v) || 0);
  try {
    const now = await api("POST", "/api/settings", { [key]: v }); // as it's kept: a name without its spaces, a limit that can't be under 0
    toast("Saved");
    if (S && now) S.settings = now;
  } catch (e) {
    if (el.type === "checkbox") el.checked = !v; // it stands as it's saved
    toast(e.message, true);
  }
  if (!S) return;
  renderSettings();
  if (document.activeElement === el) el.addEventListener("blur", () => S && renderSettings(), { once: true }); // the box you're still in is left alone until then
}

// ---------- setup and joining ----------
let setupStep = null;   // null means not shown yet this session
function renderSetupGate() {
  const needs = !S.settings.setup_done && !S.network.joined && !S.hosting.enabled;
  if (needs && setupStep === null) openSetup("first");
  const o = S.ollama;
  let line = "";
  if (o.status === "running" && o.error) line = `<span class="led amber"></span><span>${esc(o.error)}.</span>`;
  else if (o.status === "running") line = `<span class="led ice"></span><span>Ollama is running with ${plural(o.models.length, "model")}.</span>`;
  else if (ollamaWords()) line = `<span class="led amber pulse"></span><span>${ollamaWords()}</span>${o.getting && o.getting.what === "download" ? OLLAMA_STOP : ""}`;
  else if (o.status === "missing" && o.get_bytes) line = `<span class="led brick"></span><span>${o.error ? `${esc(o.error)}.` : `Chimera runs your models with Ollama, and can get it for you: ${dlSize(o.get_bytes)}, once.`}</span>${OLLAMA_GET}`;
  else if (o.status === "missing" && o.error) line = `<span class="led brick"></span><span>${esc(o.error)}.</span>`; // this Mac is too old for it
  else if (o.status === "missing") line = `<span class="led brick"></span><span>Ollama isn't installed. You'll need it to lend your GPU.</span><a class="btn small" href="https://ollama.com/download" target="_blank" rel="noopener">Get Ollama</a>`;
  else line = `<span class="led brick"></span><span>${o.error ? `${esc(o.error)}.` : "Ollama isn't running. You'll need it to lend your GPU."}</span><button class="btn small" data-act="open-ollama">${o.can_start ? "Start" : "Open"} Ollama</button>`;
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
  if (can3d && !openSetup.gathered) { // the plates gather once, in 3D, where the SVG's did
    openSetup.gathered = true;
    $("svg.setup-mark").setAttribute("hidden", "");
    $(".setup-mark3d").hidden = false;
    clip3d($(".setup3d"), "setup_gather");
  }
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
  turnOff: false, describeOff: false, glbOff: false, // the switches for those files: turntables, pictures (described, or shown to an engine that sees), GLBs for pages (on unless switched off)
  uploadCtl: null, // the copying of a message's files, while it lasts (Stop ends it)
  q: "", found: null, selecting: false, selected: new Set(),
  folder: "", group: "", // for a chat that doesn't exist yet: its folder and group, set on the first send
  stream: null, // the fetch of the reply this window follows (detachStream stops following it)
  vmcWanted: false, vmcPendingFor: "", // Keep a visual memory, ticked for a chat not made yet; the chat it goes on for once its first reply ends
};

// ---------- attached files ----------
// One of this computer's engines (DeepSeek) takes any files, and whole folders:
// Chimera copies them into the chat's folder, where the chat's pages are shown
// and saved, and tells the model each file's path and what it is. Every other
// model takes one picture, for a Head to work on.
const ATTACH_MAX = 2000, ATTACH_FILE_MAX = 4 * 1024 ** 3;
function fileURL(f, m) {
  return f.url || `/api/files/${encodeURIComponent((m && m._session) || chat.current || "")}/${encodeURIComponent(f.id)}`;
}
function isImage(f) { return !f.mime || /^image\//.test(f.mime); }
const isAudio = (f) => /^audio\//.test(f.mime || "") || (!f.mime && /\.(mp3|wav|ogg|opus|flac|aiff?)$/i.test(f.name || ""));
const isVideo = (f) => /^video\/(mp4|webm)$/.test(f.mime || "") || (!f.mime && /\.(mp4|webm)$/i.test(f.name || ""));
const isModel = (f) => f.mime === "model/gltf-binary" || /\.glb$/i.test(f.name || "");
const DOWNLOAD_ICON = chi("download");
const fileDownload = (u, name) => `<a class="btn small quiet file-get" href="${esc(u)}" download="${esc(name)}">${DOWNLOAD_ICON}<span>Download</span></a>`;
// The files with a message: a model a Head made (GLB) shows in 3D (model_viewer.go), then the
// pictures, then videos and sounds in a player, then the rest. Files download only from their own button, never from the space
// around them.
function filesHTML(m) {
  const fs = (m._previews || []).concat(m.files || []);
  if (!fs.length) return "";
  const mine = m.role === "user";
  const models = mine ? [] : fs.filter(isModel);
  const sounds = fs.filter((f) => !models.includes(f) && isAudio(f));
  const videos = fs.filter((f) => !models.includes(f) && isVideo(f));
  const rest = fs.filter((f) => !models.includes(f) && !sounds.includes(f) && !videos.includes(f));
  const views = models.map((f) => {
    const u = fileURL(f, m), sid = m._session || chat.current || "";
    // Edit: Chimera3D Studio over the chat (edit3d.go), which writes it where it's used.
    const edit = sid && edit3dShown() ? `<button type="button" class="btn small quiet" data-model-act="edit" data-edit-chat="${esc(sid)}" data-edit-file="${esc(f.id)}" title="Edit it by hand in Chimera3D Studio: saving puts it where it's used (the chat's game too)">${EDIT3D_ICON}<span>Edit</span></button>` : "";
    return `<figure class="model3d" data-src="${esc(u)}" data-file="${esc(f.id)}">
      <div class="model3d-stage"><div class="model3d-wait"><img src="icons/chimera-ui-loading-onDark.svg" width="16" height="16" alt=""><span>Loading the 3D preview…</span></div></div>
      <figcaption><span>${esc(f.name)}${f.bytes ? ` · ${fmtBytes(f.bytes)}` : ""}${f.was ? ` · <span class="edited" title="You changed it by hand in Chimera3D Studio">edited</span>` : ""}</span><span class="grow"></span>${edit}<button type="button" class="btn small quiet" data-model-act="full">Full screen</button>${fileDownload(u, f.name)}</figcaption>${f.note ? `<p class="model3d-note">${esc(f.note)}</p>` : ""}</figure>`;
  }).join("");
  const pictures = rest.filter(isImage).map((f) => {
    const u = fileURL(f, m), dims = f.width && f.height ? `${f.width} × ${f.height}` : "";
    const open = f.mime === "image/svg+xml" ? `download="${esc(f.name)}"` : `target="_blank" rel="noopener"`; // an SVG is only ever handed out as a file
    return `<figure><a href="${esc(u)}" ${open}><img src="${esc(u)}" alt="${esc(f.name)}" loading="lazy"${picRoom(f.width, f.height, ...(mine ? [220, 220] : [520, 520]))}></a>
      ${mine ? "" : `<figcaption><span>${esc(f.name)}${dims ? ` · ${dims}` : ""}</span>${fileDownload(u, f.name)}</figcaption>`}</figure>`;
  }).join("");
  const films = videos.map((f) => {
    const u = fileURL(f, m);
    return `<figure class="video"><video controls loop playsinline preload="metadata" src="${esc(u)}"></video>
      <figcaption><span>${esc(f.name)}${f.bytes ? ` · ${fmtBytes(f.bytes)}` : ""}</span>${fileDownload(u, f.name)}</figcaption></figure>`;
  }).join("");
  const players = sounds.map((f) => {
    const u = fileURL(f, m);
    return `<figure class="audio"><audio controls preload="metadata" src="${esc(u)}"></audio>
      <figcaption><span>${esc(f.name)}${f.bytes ? ` · ${fmtBytes(f.bytes)}` : ""}</span>${fileDownload(u, f.name)}</figcaption></figure>`;
  }).join("");
  const others = rest.filter((f) => !isImage(f)).map((f) =>
    `<div class="file-card"><span class="file-name">${esc(f.name)}${f.bytes ? `<span class="file-size"> · ${fmtBytes(f.bytes)}</span>` : ""}</span>${fileDownload(fileURL(f, m), f.name)}</div>`).join("");
  return `<div class="files${mine ? " sent" : ""}">${views}${pictures}${films}${players}${others ? `<div class="file-cards">${others}</div>` : ""}</div>`;
}

// 3D previews mount when they're near the screen and unmount far from it, so a long chat holds
// only a few WebGL views. Each is a sandboxed frame (model-viewer) that asks for its model's
// bytes; the chat fetches them and hands them over. One that's mounted but out of sight, or in a
// page nobody can see (awake.js), stands still: a character that walks is drawn at every refresh.
let modelsSeen = null, modelsShown = null;
function watchModels(root) {
  const boxes = $$(".model3d", root);
  if (!boxes.length) return;
  if (!modelsSeen) {
    modelsSeen = new IntersectionObserver((entries) => {
      for (const en of entries) (en.isIntersecting ? mountModel : unmountModel)(en.target);
    }, { root: $("#messages"), rootMargin: "600px 0px" }); // measured in the chat's own scroller
    modelsShown = new IntersectionObserver((entries) => {
      for (const en of entries) { en.target._shown = en.isIntersecting; tellModel(en.target); }
    }, { root: $("#messages") });
  }
  boxes.forEach((b) => { modelsSeen.observe(b); modelsShown.observe(b); });
}
const modelFull = (box) => box.contains(document.fullscreenElement) || box.classList.contains("pseudo-full"); // over the chat, which then doesn't show it
function tellModel(box) {
  if (box._frame && box._frame.contentWindow) box._frame.contentWindow.postMessage({ type: "chimera-3d-awake", on: awake() && (!!box._shown || modelFull(box)) }, "*");
}
const tellModels = () => $$(".model3d").forEach(tellModel);
onAwake(tellModels);
function modelWait(box, words) {
  const w = $(".model3d-wait span", box);
  if (w) w.textContent = words;
}
function mountModel(box) {
  const stage = $(".model3d-stage", box);
  if (box._frame || !stage || modelWaits(box)) return;
  ranPage(box); // held.js
  const f = document.createElement("iframe");
  f.setAttribute("sandbox", "allow-scripts");
  f.title = "3D preview";
  f.src = "model-viewer?in=chat";
  stage.appendChild(f);
  box._frame = f;
  box._late = setTimeout(() => modelFailed(box, "The 3D preview needs the internet: it loads three.js from jsDelivr."), 30000);
}
function unmountModel(box) {
  if (!box._frame || modelFull(box)) return;
  clearTimeout(box._late);
  box._frame.remove();
  box._frame = null;
  box.classList.remove("shown", "failed");
  modelWait(box, "Loading the 3D preview…");
}
function modelFailed(box, words) {
  clearTimeout(box._late);
  box.classList.remove("shown");
  box.classList.add("failed");
  modelWait(box, words);
}
window.addEventListener("message", async (e) => {
  const msg = e.data;
  if (!msg || typeof msg.type !== "string" || !msg.type.startsWith("chimera-3d-")) return;
  const box = $$(".model3d").find((b) => b._frame && b._frame.contentWindow === e.source);
  if (!box) return;
  if (msg.type === "chimera-3d-ready") {
    tellModel(box);
    try {
      const r = await fetch(box.dataset.src);
      if (!r.ok) throw new Error(`Chimera answered ${r.status}`);
      const data = await r.arrayBuffer();
      if (box._frame && box._frame.contentWindow === e.source) box._frame.contentWindow.postMessage({ type: "model", data }, "*", [data]);
    } catch (err) { modelFailed(box, `Couldn't open the model: ${err.message}`); }
  } else if (msg.type === "chimera-3d-shown") {
    clearTimeout(box._late);
    box.classList.remove("failed");
    box.classList.add("shown");
  } else modelFailed(box, `This model can't be shown in 3D: ${msg.message || ""}`);
});
// ---------- editing a 3D model by hand (edit3d.go) ----------
// Chimera3D Studio, the user's 3D tool, in a frame over the chat. It edits a copy; each Save there is
// written where the model is used: the file the chat's game loads, the reply's 3D preview, and the shelf's
// copy when that's ticked. Only on the Mac itself: the Studio listens on 127.0.0.1.
const EDIT3D_ICON = chi("model");
let edit3d = null; // the model open in the editor: { id, box, studio, name, chat, dirty, busy }
const edit3dOK = () => !!(S && S.edit3d && S.edit3d.ok) && !document.documentElement.classList.contains("remote");
const edit3dShown = () => edit3dOK() || (typeof canGetEdit === "function" && canGetEdit()); // with no Chimera3D yet, Edit leads to its Install (asset-tools.js)
async function openEdit3D(what) { // what: { chat, file } a reply's model, { chat, path } one in its folder, { shelf }
  if (edit3d && !closeEdit3D(true)) return;
  if (!edit3dOK()) { getEdit(); return; }
  const box = document.createElement("div");
  box.className = "overlay edit3d-view";
  box.innerHTML = `<div class="dialog edit3d-dlg" role="dialog" aria-modal="true" aria-label="Edit a 3D model">
    <div class="e3-head"><div class="e3-titles"><h2 class="dialog-title">Opening it in Chimera3D Studio…</h2><p class="e3-where"></p></div>
      <div class="e3-acts"><label class="e3-shelf" hidden><input type="checkbox" checked> <span></span></label>
        <button type="button" class="btn quiet small" data-e3="putback" hidden>Put back the original</button>
        <button type="button" class="btn small" data-e3="close">Done</button></div></div>
    <p class="e3-note" hidden></p>
    <div class="e3-frame"><p class="blank">Starting Chimera3D Studio…</p></div>
    <div class="e3-foot"><span class="e3-status fine"></span><span class="grow"></span><span class="fine">Save in the editor (⌘S) to use your version.</span></div></div>`;
  document.body.appendChild(box);
  edit3d = { id: "", box, studio: "", name: "", chat: what.chat || "", dirty: false, busy: false, what };
  const me = edit3d;
  box.addEventListener("click", (e) => {
    const b = e.target.closest("[data-e3]");
    if (b && b.dataset.e3 === "close") closeEdit3D(true);
    else if (b && b.dataset.e3 === "putback") putBackEdit3D();
    else if (b && b.dataset.e3 === "force") edit3dSaved(b.dataset.path || "", true);
  });
  let r;
  try {
    r = await api("POST", "/api/edit3d/open", what);
    if (r.unsaved) { // in another window: the Studio shows one model at a time
      if (edit3d !== me) return;
      if (!confirm(`${r.unsaved} is being edited in another window, with changes that aren't saved. Open this one instead? The changes to ${r.unsaved} are lost.`)) { closeEdit3D(); return; }
      r = await api("POST", "/api/edit3d/open", { ...what, force: true });
    }
  } catch (e) {
    if (edit3d !== me) return;
    $(".dialog-title", box).textContent = "Couldn't open it";
    $(".e3-frame", box).innerHTML = `<p class="err">${esc(e.message)}</p>`;
    return;
  }
  if (edit3d !== me) { api("POST", `/api/edit3d/${encodeURIComponent(r.id)}/close`).catch(() => {}); return; }
  fillEdit3D(r);
  me.line = new EventSource(`/api/edit3d/${encodeURIComponent(r.id)}/line`); // it stands as long as this page: Chimera closes the edit of one that crashed
  $(".e3-frame", box).innerHTML = `<iframe src="${esc(r.url)}" title="Chimera3D Studio: ${esc(r.name)}" allow="clipboard-read; clipboard-write; fullscreen"></iframe>`;
}
// The head: what's being edited, where a Save goes, a rigged model's warning, and Put back.
function fillEdit3D(r) {
  const box = edit3d.box, ts = r.targets || [];
  Object.assign(edit3d, { id: r.id, studio: r.studio, name: r.name });
  $(".dialog-title", box).textContent = `Editing ${r.name}`;
  const fixed = ts.filter((t) => !t.optional).map((t) => t.label), opt = ts.find((t) => t.optional);
  $(".e3-where", box).textContent = fixed.length ? `Saving puts it in ${listWords(fixed)}.` : "";
  const sh = $(".e3-shelf", box);
  sh.hidden = !opt;
  if (opt) $("span", sh).textContent = `Also ${opt.label}`;
  $('[data-e3="putback"]', box).hidden = !r.original;
  const note = $(".e3-note", box);
  note.hidden = !r.bones;
  note.classList.toggle("info", !!(r.bones && r.keeps_rig));
  const rig = r.bones ? `${r.name} is a rigged character (${plural(r.bones, "bone")}${r.animations ? `, ${plural(r.animations, "animation")}` : ""})` : "";
  if (r.bones && r.keeps_rig) note.textContent = `${rig}. Its skeleton is kept: the Rig section (select it) plays its animations, fits bones into the mesh and paints weights, and Save writes it back rigged, so the game animates your version.`;
  else if (r.bones) note.textContent = `${rig}. Chimera3D edits its mesh only: saved, it's a plain mesh with no skeleton, so a game can't animate it. Put back the original brings the rigged one back.`;
}
function edit3dStatus(text, bad = false) {
  if (!edit3d) return;
  const el = $(".e3-status", edit3d.box);
  el.textContent = text;
  el.classList.toggle("err", bad);
}
// The editor saved its copy: Chimera writes it everywhere the model is used.
async function edit3dSaved(path, force = false) {
  const me = edit3d;
  if (!me || !me.id) return;
  const shelfBox = $(".e3-shelf input", me.box);
  edit3dStatus("Putting your version where it's used…");
  let r;
  try { r = await api("POST", `/api/edit3d/${encodeURIComponent(me.id)}/saved`, { path, shelf: !!(shelfBox && !shelfBox.closest("[hidden]") && shelfBox.checked), force }); }
  catch (e) { edit3dStatus(e.message, true); return; }
  if (edit3d !== me) return;
  const note = $(".e3-note", me.box);
  if (!r.ok && (r.conflicts || []).length && !force) {
    note.hidden = false;
    note.innerHTML = `Not saved there yet: ${esc(listWords(r.conflicts.map((c) => `${c.label} (${c.why})`)))}. <button type="button" class="link small" data-e3="force" data-path="${esc(path)}">Write over it anyway</button>`;
    edit3dStatus("Saved in the editor only.", true);
    return;
  }
  const bits = [];
  if ((r.wrote || []).length) bits.push(`Saved to ${listWords(r.wrote)}`);
  if ((r.conflicts || []).length) bits.push(`couldn't write ${listWords(r.conflicts.map((c) => `${c.label} (${c.why})`))}`);
  if ((r.skipped || []).length) bits.push(listWords(r.skipped));
  if (r.size && r.size.some((v) => v > 0)) { // glTF's axes: x across, y up, z deep
    const [w, h, d] = r.size.map((v) => +v.toFixed(2));
    bits.push(`now ${w} m wide, ${h} m tall and ${d} m deep${r.triangles ? `, ${fmtNum(r.triangles)} triangles` : ""}`);
  }
  edit3dStatus(`${bits.join("; ")} · ${new Date().toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}`, !r.ok);
  if (r.rig_lost) { note.hidden = false; note.textContent = `${me.name} is a plain mesh now: its skeleton and animations are gone where it was saved, so a game can't animate it. Put back the original brings the rigged one back.`; }
  else if (note.querySelector("[data-e3='force']")) note.hidden = true;
  $('[data-e3="putback"]', me.box).hidden = false;
  edit3dRefresh(r);
}
// What shows the model now shows your version: the reply's 3D preview (a new file), the chat's pages
// (shown again: the game loads its models afresh), and the shelf.
function edit3dRefresh(r) {
  const swapped = r.files || {};
  for (const el of $$(".msg")) {
    const m = el._m;
    if (!m || !m.files) continue;
    m.files = m.files.map((f) => swapped[f.id] || f);
  }
  for (const [old, f] of Object.entries(swapped)) {
    for (const fig of $$(`.model3d[data-file="${CSS.escape(old)}"]`)) {
      const msg = fig.closest(".msg"), u = fileURL(f, msg && msg._m);
      fig.dataset.file = f.id;
      fig.dataset.src = u;
      const b = $('[data-model-act="edit"]', fig);
      if (b) b.dataset.editFile = f.id;
      const a = $(".file-get", fig);
      if (a) a.href = u;
      const cap = $("figcaption > span", fig);
      // (Put back gives the first file again, with no was: then it's as it was made, unmarked)
      if (cap) cap.innerHTML = `${esc(f.name)}${f.bytes ? ` · ${fmtBytes(f.bytes)}` : ""}${f.was ? ` · <span class="edited" title="You changed it by hand in Chimera3D Studio">edited</span>` : ""}`;
      if (fig._frame) { unmountModel(fig); mountModel(fig); }
    }
  }
  if (edit3d && edit3d.chat && edit3d.chat === chat.current) {
    for (const f of $$("#messages .preview iframe")) showAgain(f); // the game, with the model as it is now
  }
  if (view === "library") loadShelf();
}
async function putBackEdit3D() {
  const me = edit3d;
  if (!me || !me.id || me.busy) return;
  if (!confirm(`Put ${me.name} back as it was before it was first edited? Everywhere it's used gets the original again.`)) return;
  me.busy = true;
  edit3dStatus("Putting the original back…");
  try {
    const r = await api("POST", `/api/edit3d/${encodeURIComponent(me.id)}/putback`, {});
    if (edit3d !== me) return;
    fillEdit3D(r.edit);
    $('[data-e3="putback"]', me.box).hidden = true;
    const w = (r.saved && r.saved.wrote) || [];
    edit3dStatus(w.length ? `Put back the original in ${listWords(w)}` : "It was as it was made.");
    edit3dRefresh(r.saved || {});
  } catch (e) { edit3dStatus(e.message, true); }
  finally { me.busy = false; }
}
// Closing it from the page asks first when the editor holds changes not saved there. As Chimera quits, its window
// closes it with a bare closeEdit3D(): the person was asked about those changes then, and nobody waits for more.
function closeEdit3D(ask) {
  const me = edit3d;
  if (!me) return true;
  if (ask && me.dirty && !confirm(`Close the editor? The changes to ${me.name} you haven't saved there are lost.`)) return false;
  if (me.id) api("POST", `/api/edit3d/${encodeURIComponent(me.id)}/close`).catch(() => {});
  if (me.line) me.line.close();
  me.box.remove();
  edit3d = null;
  return true;
}
window.addEventListener("message", (e) => {
  const d = e.data;
  if (!edit3d || !d || d.source !== "chimera3d-studio" || e.origin !== edit3d.studio) return;
  const f = $(".e3-frame iframe", edit3d.box);
  if (!f || e.source !== f.contentWindow) return;
  if (d.type === "ready" || d.type === "changed") {
    edit3d.dirty = !!(d.doc && d.doc.dirty);
    const file = d.doc && (d.doc.source || d.doc.scene), other = !!file && !file.includes(edit3d.id); // (this edit's copies are in a folder of that name)
    if (other) edit3dStatus(`The editor shows ${d.doc.name} now: another window opened it, or its own Open. To go on with ${edit3d.name}, press Done and open it again.`, true);
    else if (edit3d.other || d.type === "ready" && !$(".e3-status", edit3d.box).textContent) edit3dStatus("Ready.");
    edit3d.other = other;
  } else if (d.type === "saved") edit3dSaved(typeof d.path === "string" ? d.path : "");
});
window.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && edit3d && !document.fullscreenElement && !$("#menu")) { e.preventDefault(); closeEdit3D(true); }
});
window.addEventListener("beforeunload", (e) => { if (edit3d && edit3d.dirty) { e.preventDefault(); e.returnValue = ""; } });
// The window going (closed, reloaded) closes its edit, so the Studio stops once no edit is open.
window.addEventListener("pagehide", () => {
  if (!edit3d || !edit3d.id) return;
  try { fetch(`/api/edit3d/${encodeURIComponent(edit3d.id)}/close`, { method: "POST", keepalive: true, headers: { "X-Chimera": "1" } }); } catch { /* the window is going anyway */ }
});

const fmtBytes = (n) => n >= 1024 ** 3 ? `${(n / 1024 ** 3).toFixed(1)} GB` : n >= 1024 ** 2 ? `${(n / 1024 ** 2).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : `${n} byte${n === 1 ? "" : "s"}`;
const isPicFile = (f) => /^image\/(png|jpeg|webp|gif|avif|svg\+xml)$/.test(f.type);
const attachEngine = () => { // or a model in Ollama with its tools (tools.js), unless it only has an open program's, which read no files
  const e = engineFor($("#sel-model").value) || (typeof toolsEngine === "function" ? toolsEngine() : null);
  return e && !e.only_programs ? e : null;
};
const extOf = (p) => { const m = /\.([a-z0-9]{1,5})$/i.exec(p); return m ? m[1].toUpperCase() : "FILE"; };
// fileIcon is the kit's icon for a file, by its name.
const FILE_KINDS = [["html", /^x?html?$/], ["css", /^s?css$/], ["js", /^([cm]?js|[jt]sx|[cm]?ts)$/], ["json", /^jsonl?$/], ["py", /^py$/], ["md", /^(md|mdx|markdown)$/],
  ["csv", /^(csv|tsv|xlsx?|numbers|ods)$/], ["zip", /^(zip|gz|tgz|tar|xz|7z|rar|dmg)$/], ["audio", /^(mp3|wav|aiff?|ogg|flac|m4a)$/], ["video", /^(mp4|webm|mov|m4v|mkv|avi)$/],
  ["text", /^(txt|pdf|docx?|rtf|odt|log)$/], ["code", /^(go|rs|c|cc|cpp|h|hpp|java|kt|swift|rb|php|sh|zsh|bat|cmd|command|ps1|toml|ya?ml|xml|glsl|wgsl|vert|frag|lua|sql|mtl)$/]];
function fileIcon(p) {
  const x = (String(p || "").match(/\.([a-z0-9]+)$/i) || ["", ""])[1].toLowerCase();
  if (/^(png|jpe?g|webp|gif|svg|heic|heif|avif|tiff?|bmp|psd|ico)$/.test(x)) return chi("image");
  if (/^(glb|gltf|obj|fbx|stl|ply|blend|usd[acz]?|abc)$/.test(x)) return chi("model");
  const k = FILE_KINDS.find(([, re]) => re.test(x));
  return chi(k ? "file-" + k[0] : "file");
}
// Whether what's attached can go with the model picked now: anything with an engine; else up
// to six pictures, which go to the model with the message (a model that sees gets them; one
// that doesn't, a line on what each shows), or, with Best available, maybe to a Head (Dec 2).
const MODEL_PIC_EXT = /\.(png|jpe?g|webp|gif|heic|heif|avif|tiff?|bmp)$/i, PICTURES_MAX = 6;
const modelPictures = (fs) => fs.length <= PICTURES_MAX && fs.every((x) => MODEL_PIC_EXT.test(x.path));
const textsGo = () => typeof hydraOn === "function" && hydraOn(); // with Hydra on, one text file goes to any model as well (hydra.js)
const textGoes = (fs) => textsGo() && hydraTakes(fs);
function attachFits(fs = chat.files) { // fs: the files a message goes with
  return !fs.length || !!attachEngine() || modelPictures(fs) || textGoes(fs);
}
function attachHint() {
  const e = (S && S.engines || [])[0];
  if (chat.files.every((x) => MODEL_PIC_EXT.test(x.path))) return `Send up to ${PICTURES_MAX} pictures with one message.`;
  const own = typeof toolsFilesNeed === "function" ? toolsFilesNeed() : ""; // a model in Ollama that takes them once it may use this computer (tools.js)
  const text = textsGo() ? hydraTakesSays(chat.files) + " " : "";
  if (own) return text ? text + own.replace(/^Files and folders/, "Other files and folders") : own;
  const best = (S && S.ollama_tools || {}).best; // the one here that can read them with its tools
  return `${text}${e ? `Other files go to ${e.name} (this computer's own): pick it in Model.` : best ? `Other files go to a model here that can read them, like ${shortModel(best)}: pick it in Model.` : "Other files go to a model on this computer that can read them, and there's none here yet."} Any model takes pictures, up to ${PICTURES_MAX}.`;
}
// What happens to pictures sent to the model picked now (not an engine).
function picturesHint(n) {
  const p = pickedOllama($("#sel-model").value), them = n === 1 ? "it" : "them", each = n === 1 ? "it shows" : "each shows";
  let to = `a model that sees gets ${them} with your words`;
  if (p) {
    const name = shortModel(p.m.name);
    to = !(p.m.caps || []).includes("vision") ? `${name} doesn't see pictures, so it gets a line on what ${each}`
      : p.noPictures ? `${p.device} runs an older Chimera that can't take pictures, so ${name} gets a line on what ${each}`
        : `${name} sees ${them} with your words`;
  } else if (!$("#sel-model").value && n === 1) to += ", unless your words ask a Head for its job (a 3D model, a studio shadow)";
  return `When you send, ${n === 1 ? "it's" : "they're"} copied into this chat's folder (pages written here can show ${them}), and ${to}.`;
}

// list: [{file, path}], path being where it is in what was attached ("logo.png", "site/img/logo.png").
function addFiles(list) {
  const some = list.length;
  list = list.filter((x) => x.file && !x.path.split("/").some((seg) => seg.startsWith(".")));
  if (!list.length) { toast(some ? "Hidden files are left out." : "That folder has no files in it.", true); return; }
  if (chat.files.length + list.length > ATTACH_MAX) { toast(`Attach up to ${fmtNum(ATTACH_MAX)} files with one message.`, true); return; }
  const big = list.find((x) => x.file.size > ATTACH_FILE_MAX);
  if (big) { toast(`${big.path} is over 4 GB: that's too big to attach.`, true); return; }
  const added = [];
  for (const x of list) {
    if (chat.files.some((y) => (y.as || y.path) === x.path && y.file.size === x.file.size && y.file.lastModified === x.file.lastModified)) continue;
    let path = x.path; // another file of a name that's there (pasted screenshots are all image.png) gets its own, as it would in the chat's folder
    for (let n = 2; chat.files.some((y) => y.path === path); n++) path = x.path.replace(/(\.[^./]*)?$/, `-${n}$1`);
    const f = { file: x.file, path, as: x.path, url: isPicFile(x.file) && !x.path.includes("/") ? URL.createObjectURL(x.file) : "" };
    chat.files.push(f);
    added.push(f);
  }
  renderAttachments();
  $("#prompt").focus();
  return sizePictures(added);
}
// The size of each picture just attached (PNG, JPEG, GIF or WebP), read from its first 64 KB
// as Chimera reads it (attach_facts.go; a JPEG whose size isn't there is read on, as Go reads it),
// kept on its entry: a numbered run is then one line of the list only when its pictures are alike
// in size, as the model's list has it (lineKeys), so Show pictures and the window line count four
// numbered pictures of different sizes as four. Drawn again once they're read; one that can't be
// read keeps no size, as before.
async function sizePictures(added) {
  const pics = added.filter((x) => /\.(png|jpe?g|gif|webp)$/i.test(x.path) || /^image\/(png|jpeg|gif|webp)$/.test((x.file && x.file.type) || ""));
  let sized = false;
  await Promise.all(pics.map(async (x) => {
    try {
      const head = new Uint8Array(await x.file.slice(0, 65536).arrayBuffer());
      const s = pictureSize(head) || (await jpegSizeOn(x.file, head));
      if (s) { x.kind = "picture"; x.width = s[0]; x.height = s[1]; sized = true; }
    } catch (err) { /* left as it was */ }
  }));
  if (sized && pics.some((x) => chat.files.includes(x))) renderAttachments();
}
// pictureSize is a picture's size in pixels from its first bytes, [width, height], as
// attach_facts.go reads it: a PNG's IHDR, a GIF's screen, a WebP's VP8X, VP8L or VP8 header, a
// JPEG's SOF0 to SOF2 (what Go reads), turned when its EXIF says the camera was held on its side
// (5 to 8), as a browser shows it. null for anything else, or a size it can't find there.
function pictureSize(b) {
  const u32 = (i) => ((b[i] << 24) >>> 0) + (b[i + 1] << 16) + (b[i + 2] << 8) + b[i + 3];
  const str = (i, n) => String.fromCharCode(...b.subarray(i, i + n));
  if (b.length >= 24 && str(0, 8) === "\x89PNG\r\n\x1a\n" && str(12, 4) === "IHDR") return [u32(16), u32(20)];
  if (b.length >= 10 && (str(0, 6) === "GIF87a" || str(0, 6) === "GIF89a")) return [b[6] | (b[7] << 8), b[8] | (b[9] << 8)];
  if (b.length >= 30 && str(0, 4) === "RIFF" && str(8, 4) === "WEBP") {
    const v = (b[21] | (b[22] << 8) | (b[23] << 16) | (b[24] << 24)) >>> 0;
    switch (str(12, 4)) {
      case "VP8X": return [1 + (b[24] | (b[25] << 8) | (b[26] << 16)), 1 + (b[27] | (b[28] << 8) | (b[29] << 16))];
      case "VP8L": return [(v & 0x3fff) + 1, ((v >>> 14) & 0x3fff) + 1];
      case "VP8 ": return [(b[26] | (b[27] << 8)) & 0x3fff, (b[28] | (b[29] << 8)) & 0x3fff];
    }
    return null;
  }
  if (b.length < 4 || b[0] !== 0xff || b[1] !== 0xd8 || b[2] !== 0xff) return null;
  const { turn, size } = jpegStart(b);
  return size && turn >= 5 && turn <= 8 ? [size[1], size[0]] : size;
}
// jpegStart walks a JPEG's segments up to its pixels as attach_facts.go's exifOrientation walks
// them (a byte that doesn't start a marker ends it): the first EXIF's turn (tiffOrientation) and
// the first SOF's size (null when it isn't there).
function jpegStart(b) {
  const u16 = (i) => (b[i] << 8) | b[i + 1], str = (i, n) => String.fromCharCode(...b.subarray(i, i + n));
  let turn = 0, exif = false, size = null;
  for (let i = 2; i + 4 <= b.length;) {
    if (b[i] !== 0xff) break;
    const m = b[i + 1];
    if (m === 0xd8 || m === 0x01 || (m >= 0xd0 && m <= 0xd7)) { i += 2; continue; }
    if (m === 0xda || m === 0xd9) break;
    const n = u16(i + 2);
    if (n < 2) break;
    if (m === 0xe1 && !exif && str(i + 4, 6) === "Exif\0\0") {
      exif = true;
      const t = b.subarray(i + 10, Math.min(b.length, i + 2 + n)), le = t[0] === 0x49 && t[1] === 0x49;
      const r16 = (k) => (le ? t[k] | (t[k + 1] << 8) : (t[k] << 8) | t[k + 1]);
      const r32 = (k) => (le ? (t[k] | (t[k + 1] << 8) | (t[k + 2] << 16) | (t[k + 3] << 24)) >>> 0 : ((t[k] << 24) >>> 0) + (t[k + 1] << 16) + (t[k + 2] << 8) + t[k + 3]);
      const ifd = t.length >= 8 && (le || (t[0] === 0x4d && t[1] === 0x4d)) ? r32(4) : 0;
      if (ifd >= 8 && ifd + 2 <= t.length) {
        for (let k = 0, c = r16(ifd); k < c && ifd + 2 + 12 * k + 12 <= t.length; k++) {
          if (r16(ifd + 2 + 12 * k) === 0x0112) { turn = r16(ifd + 10 + 12 * k); break; }
        }
      }
    }
    if (m >= 0xc0 && m <= 0xc2 && !size && i + 9 <= b.length) size = [u16(i + 7), u16(i + 5)];
    i += 2 + n;
  }
  return { turn, size };
}
// jpegSizeOn is the size of a JPEG whose first 64 KB (head) don't give it: its SOF lies past them,
// after a long XMP, ICC or EXIF header, or behind fill or stray bytes. Its segments are walked
// from its start as Go's image/jpeg walks them (DecodeConfig, which attach_facts.go asks): stray
// bytes, FF 00 and fill bytes before a marker skipped, read on in file, 400 segments at most. It's
// turned as head's EXIF says, where Go reads the turn. null for anything else, or a size Go
// wouldn't find.
async function jpegSizeOn(file, head) {
  if (head.length < 4 || head[0] !== 0xff || head[1] !== 0xd8 || head[2] !== 0xff) return null;
  const { turn } = jpegStart(head);
  for (let at = 2, n = 0; n < 400 && at < file.size; n++) {
    const b = new Uint8Array(await file.slice(at, at + 65536).arrayBuffer());
    let i = 0;
    while (i < b.length && b[i] !== 0xff) i++;
    while (i + 1 < b.length && b[i + 1] === 0xff) i++;
    if (i + 2 > b.length) return null;
    const m = b[i + 1];
    if (m === 0x00 || (m >= 0xd0 && m <= 0xd7)) { at += i + 2; continue; } // FF 00 is skipped as stray bytes; a restart marker has no length
    if (i + 4 > b.length) return null;
    const len = (b[i + 2] << 8) | b[i + 3];
    if (m >= 0xc0 && m <= 0xc2) {
      if (i + 9 > b.length) return null;
      const w = (b[i + 7] << 8) | b[i + 8], h = (b[i + 5] << 8) | b[i + 6];
      return turn >= 5 && turn <= 8 ? [h, w] : [w, h];
    }
    // Go skips APP0 to APP15, COM, DHT, DQT and DRI by their length: any other marker before a SOF
    // (its pixels, another kind of frame, an unknown one) leaves it with no size.
    if (len < 2 || !((m >= 0xe0 && m <= 0xef) || m === 0xfe || m === 0xc4 || m === 0xdb || m === 0xdd)) return null;
    at += i + 2 + len;
  }
  return null;
}
// Files dropped, pasted or picked join what's attached (pictures for any model, up to six; anything for an engine).
function takeFiles(list) {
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
  // One that isn't in a folder is taken as it came: WebKit has no file behind the entry of a picture dragged out of a page.
  for (const [i, en] of entries.entries()) {
    if (en.isFile && plain.length === entries.length) out.push(plain[i]);
    else await walk(en, "");
  }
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
  const rm = (key, label) => `<button class="link small" type="button" data-act="remove-attachment" data-key="${esc(key)}" aria-label="Remove ${esc(label)}">${CHI_CLOSE}</button>`;
  const chips = groups.map(([key, xs]) => {
    if (key.endsWith("/")) return `<span class="attachment folder" title="${esc(key)}">${FOLDER_ICON}<span>${esc(key.slice(0, -1))}</span><span class="fine">${plural(xs.length, "file")} · ${size(xs)}</span>${rm(key, key.slice(0, -1))}</span>`;
    const x = xs[0];
    return `<span class="attachment" title="${esc(x.path)}">${x.url ? `<img src="${esc(x.url)}" alt="">` : `<span class="ext">${fileIcon(x.path)}</span>`}<span>${esc(x.path)}</span><span class="fine">${size(xs)}</span>${rm(key, x.path)}</span>`;
  });
  if (rest.length) {
    const xs = rest.flatMap(([, v]) => v);
    chips.push(`<span class="attachment more"><span>and ${plural(xs.length, "more file")}</span><span class="fine">${size(xs)}</span>${rm("*rest*", "the rest")}</span>`);
  }
  let hint = "";
  if (fs.length && !attachFits()) hint = `<p class="attach-hint warn">${esc(attachHint())}</p>`;
  else if (fs.length && !eng) hint = `<p class="attach-hint">${esc(textGoes(fs) ? "When you send, it's copied into this chat's folder, and its words go with your message. A list in it, like mails to answer, can go to all your computers." : picturesHint(fs.length))}</p>`;
  else if (fs.length && eng) {
    const shows = chatSees(eng) && !chat.describeOff && showCount(fs, turning()) > 0; // the pictures go to it themselves
    hint = `<p class="attach-hint">When you send, ${fs.length === 1 ? "it's" : "they're"} copied into this chat's folder (pages written here load from it), and ${esc(eng.name)} is told what each one is${shows ? " and shown the pictures" : ""}.</p>` + prepSwitches(fs);
  }
  setHTML(box, chips.join("") + hint);
  $("#prompt").placeholder = !fs.length || !attachFits() ? idlePlaceholder() : eng ? "Ask about these files, or what to make with them…" : textGoes(fs) ? "Ask about this file, or say what to do with each thing in it…" : fs.length === 1 ? "Ask about the picture, or what to make with it…" : "Ask about the pictures, or what to make with them…";
  railSoon(); // the window line counts the pictures an engine that sees will be shown
  renderCalls(); // and files the model can't take yet have the chip that lets it (tools.js)
}
// The switches for what an engine's files get first: GLBs for web pages and turntables
// of the 3D models, and a line on what each picture shows, or, for an engine that sees
// (engine_pictures.go), the pictures themselves. On unless switched off for the message.
const MODEL_EXT = /\.(glb|gltf|obj|fbx|stl|ply)$/i, WEB_EXT = /\.(obj|fbx|stl|ply)$/i, PIC_EXT = /\.(png|jpe?g|webp|gif|heic|heif|tiff?|bmp|avif|psd)$/i, isPictureFile = (x) => PIC_EXT.test(x.path) || /^image\/(?!svg)/.test((x.file && x.file.type) || ""); // a pasted picture may have no name
const turning = () => !!((S && S.attach_tools) || {}).turntables && !chat.turnOff; // the 3D models get turntables
function prepSwitches(fs) {
  const t = (S && S.attach_tools) || {}, eng = attachEngine(), sees = chatSees(eng);
  const models = fs.filter((x) => MODEL_EXT.test(x.path)).length;
  const pics = showCount(fs, false); // one for each line of the list the model gets (a numbered run is one)
  const sw = (key, on, can, label, why) => `<label class="check prep" title="${esc(why)}"><input type="checkbox" data-prep="${key}"${can && on ? " checked" : ""}${can ? "" : " disabled"}><span>${label}</span></label>`;
  const out = [], webs = fs.filter((x) => WEB_EXT.test(x.path)).length;
  if (webs) out.push(sw("glb", !chat.glbOff, !!t.turntables, `Web GLBs${webs > 1 ? ` (${Math.min(webs, 24)})` : ""}`,
    t.turntables ? "Blender saves each OBJ, FBX, STL or PLY beside it as a compressed GLB (Draco meshes, textures inside), a few seconds each, so a page can load the real model quickly: a 15 MB OBJ becomes about 1 MB" : `No GLBs here: ${t.no_turntables || "Blender isn't installed on this computer"}`));
  if (models) out.push(sw("turn", !chat.turnOff, !!t.turntables, `Turntables${models > 1 ? ` (${Math.min(models, 12)})` : ""}`,
    t.turntables ? `Blender renders each 3D model turning once (72 frames, 800 px, about a minute and a half each, in a sandbox) into the chat's folder, so a page can spin it without a 3D library` : `No turntables here: ${t.no_turntables || "Blender isn't installed on this computer"}`));
  // An engine that sees is shown the pictures themselves (attach_prep.go's showPictures), the
  // same switch: no vision model needed, up to see_max a message, the rest by their facts.
  const n = sees ? showCount(fs, turning()) : 0, max = (eng && eng.see_max) || 6;
  if (n) out.push(sw("describe", !chat.describeOff, true, `Show pictures${n > 1 ? ` (${Math.min(n, max)}${n > max ? ` of ${n}` : ""})` : ""}`,
    `${eng.name} sees each picture itself: up to ${max} go with your message, before its words, as copies at most 1,024 px across, each taking up to about ${ctxNum(eng.picture_tokens || 0)} tokens of its window (a numbered run, or a 3D model's turntable, counts once, by its first frame). The rest go by their facts, and its look_at can show it any of them`));
  else if (pics && !sees) {
    let why = t.describe ? `${t.describe} looks at each picture first (up to 40, a few seconds each) and writes what it shows, for a model that reads only text` : "No vision model here to describe pictures (qwen3.8 can be added in Models)";
    if (eng && eng.no_sight) why += `. ${eng.name} can't see pictures now: ${eng.no_sight}`;
    else if (eng && eng.sees) why += `. This chat started before ${eng.name} could see pictures: Update this chat (Session, Connectors) to show it yours`;
    out.push(sw("describe", !chat.describeOff, !!t.describe, `Describe pictures${pics > 1 ? ` (${Math.min(pics, 40)})` : ""}`, why));
  }
  return out.length ? `<div class="prep-switches">${out.join("")}</div>` : "";
}
// showCount is how many pictures a message's files would show an engine that sees, as
// showPictures picks them: one per line of the list the model gets (a numbered run once,
// by its first frame; an SVG goes as its code), and a turntable's first frame for each 3D
// model Blender turns (12 at most), before see_max. The window line counts them at their
// most till they're made.
function showCount(fs, turns) {
  const pics = fs.filter(isPictureFile), keys = lineKeys(pics);
  return new Set(pics.map((x) => keys.get(x))).size + (turns ? Math.min(12, fs.filter((x) => MODEL_EXT.test(x.path)).length) : 0);
}
// lineKeys groups files as the list a model gets does (attachLines in attach.go): four or more
// whose names differ only by a number, one step apart and written one way (all padded to one
// width, or none), alike in kind and size, are a run, one line. It gives each file its line's key.
function lineKeys(files) {
  const keys = new Map(), runs = new Map();
  for (const f of files) {
    const cut = f.path.lastIndexOf("/") + 1, m = /^(.*?)(\d+)(\D*)$/.exec(f.path.slice(cut));
    keys.set(f, f.path);
    if (!m || m[2].length > 9) continue;
    const k = ["#", f.path.slice(0, cut), m[1], m[3], f.kind || "", f.width || 0, f.height || 0].join("\u0000");
    if (!runs.has(k)) runs.set(k, []);
    runs.get(k).push({ f, n: Number(m[2]), d: m[2] });
  }
  for (const [k, run] of runs) {
    if (run.length < 4) continue;
    run.sort((a, b) => a.n - b.n);
    const steps = run.every((x, j) => !j || x.n === run[j - 1].n + 1), width = new Set(run.map((x) => x.d.length)).size === 1;
    if (steps && (width || !run.some((x) => x.d.length > 1 && x.d[0] === "0"))) for (const x of run) keys.set(x.f, k);
  }
  return keys;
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

// The paperclip takes files and folders (for an engine), the picture button pictures (for any
// model, or a Head with Best available, or among an engine's files).
const filesNeed = () => (typeof toolsFilesNeed === "function" && toolsFilesNeed()) || `Files and folders go to ${(S && S.engines || []).length ? `this computer's engines, like ${S.engines[0].name}` : "a model on this computer that can read them"}: pick one below. Pictures work with any model.`;
function syncAttachButton() {
  const eng = attachEngine(), text = !eng && textsGo(), files = $("#btn-files"), pic = $("#btn-attach");
  files.classList.toggle("dim", !eng && !text);
  setProp(files, "title", eng ? `Attach files or a folder (or drop them here): they're copied into this chat's folder, and ${eng.name} is told what each one is`
    : text ? `Attach ${HYDRA_FILE_IS}, or drop it here: its words go with your message` : filesNeed());
  setProp(pic, "title", eng ? (chatSees(eng) ? `Add pictures: ${eng.name} sees them itself (or drop or paste them)` : "Add pictures (or drop or paste them)") : `Add pictures, up to ${PICTURES_MAX}: a model that sees gets them with your message (or drop or paste them)`);
}
function pickFiles(pictures) {
  const input = $("#file-attach");
  input.multiple = !!attachEngine() || pictures;
  if (pictures) input.accept = "image/png,image/jpeg,image/webp,image/gif,image/heic,image/heif,image/avif,image/tiff,image/bmp";
  else if (!attachEngine()) input.accept = HYDRA_FILE_PICK; else input.removeAttribute("accept");
  input.click();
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

// The files attached to a message of yours: a line saying how many and where,
// a few of its pictures, a few names, and what the model was told about them.
// Pictures an engine that sees was shown with it (engine_pictures.go: a file's seen)
// come first, as the copies it got (kept with the chat), marked with an eye.
function attachedHTML(m) {
  const list = m.attached || m._attaching || [];
  if (!list.length) return "";
  const sid = m._session || chat.current || "";
  const src = (f) => f.url || (m.attached && sid ? `/api/sessions/${encodeURIComponent(sid)}/attached/${f.path.split("/").map(encodeURIComponent).join("/")}` : "");
  const copy = (f) => (f.seen && f.seen.sum && sid ? `/api/files/${encodeURIComponent(sid)}/${encodeURIComponent(f.seen.sum)}` : "");
  // One picture of each numbered run ("f00.webp" … "f71.webp", a turn's frames), eight at most;
  // each the model was shown has its own (of a run, it takes the place of the others).
  const runs = new Map(), pics = [];
  for (const f of list) {
    if (f.kind !== "picture" || !((/\.(png|jpe?g|webp|gif)$/i.test(f.path) && src(f)) || copy(f))) continue;
    if (f.made === "turntable" && !/\d\.[^./]+$/.test(f.path)) continue; // its poster is frame 0 again
    const run = f.path.replace(/\d+(\.[^./]+)$/, "#$1"), at = run !== f.path ? runs.get(run) : undefined;
    if (copy(f) && at !== undefined && !copy(pics[at])) pics[at] = f;
    else if (copy(f) || at === undefined) { runs.set(run, pics.length); pics.push(f); }
  }
  const rank = (f) => (copy(f) ? f.seen.n || 0 : 1e9); // the ones it was shown first, in the order it saw them
  pics.sort((a, b) => rank(a) - rank(b));
  pics.splice(8);
  // What Chimera made for them (turntables) is counted apart from what was attached.
  const attached = list.filter((f) => !f.made), made = list.filter((f) => f.made === "turntable");
  const names = attached.filter((f) => f.kind !== "picture").slice(0, 6), more = attached.length - pics.filter((f) => !f.made).length - names.length;
  const total = attached.reduce((n, f) => n + (f.bytes || 0), 0);
  const where = m.attached_in ? `<span title="${esc(m.attached_in)}">${esc(folderName(m.attached_in))}</span>` : "this chat's folder";
  const what = attached.length === 1 ? esc(attached[0].path) : plural(attached.length, "file");
  const madeLine = madeHTML(list);
  const tip = (f) => f.shows ? `${f.path}\n${f.shows}` : f.path;
  const thumb = (f) => {
    const u = copy(f);
    if (!u) return `<a href="${esc(src(f))}" target="_blank" rel="noopener" title="${esc(tip(f))}"><img src="${esc(src(f))}" alt="${esc(f.shows || f.path)}" loading="lazy"></a>`;
    const s = f.seen, how = `${f.path}\nShown to the model as picture ${s.n || 1}: a copy ${s.w} × ${s.h}, about ${fmtNum(s.tokens)} tokens of its window${s.filled ? `, its see-through parts on ${s.filled} grey` : ""}`;
    return `<a href="${esc(u)}" target="_blank" rel="noopener" title="${esc(f.shows ? `${how}\n${f.shows}` : how)}"><img src="${esc(u)}" alt="${esc(f.shows || f.path)}" loading="lazy"><span class="seen-badge">${EYE_ICON}</span></a>`;
  };
  return `<div class="attached">
    <div class="att-head">${FOLDER_ICON}<span>${what} · ${fmtBytes(total)}, ${m._attaching ? "copied into" : "in"} ${where}</span></div>
    ${pics.length ? `<div class="att-pics">${pics.map((f) => f.made === "turntable" ? spinThumb(f, list, src) : thumb(f)).join("")}</div>` : ""}
    ${madeLine}${seenHTML(m, list)}
    ${list.length > 1 && (names.length || more > 0) ? `<ul class="att-names">${names.map((f) => `<li>${esc(f.path)}</li>`).join("")}${more > 0 ? `<li class="fine">and ${fmtNum(more)} more</li>` : ""}</ul>` : ""}
    ${m.files_note ? `<details class="att-told"><summary>What the model was told about ${list.length === 1 ? "it" : "them"}</summary><pre>${esc(m.files_note)}</pre></details>` : ""}
  </div>`;
}
// The line on what an engine that sees was shown of a message's pictures: how many, what they
// take of its window, and how many others went by their facts only. The engine is named as
// the files note names it ("were shown to Qwen3.8 Flash Next with this message").
function seenHTML(m, list) {
  const shown = list.filter((f) => f.seen && f.seen.sum);
  if (!shown.length) return "";
  // The lines of pictures the model got (a numbered run once; not a turntable's poster, nor an
  // SVG, which goes as its code), and whether each was shown.
  const pics = list.filter((f) => f.kind === "picture" && !/\.svg$/i.test(f.path)), keys = lineKeys(pics), lines = new Map();
  for (const f of pics) {
    const k = keys.get(f);
    if (f.made === "turntable" && k === f.path) continue; // its poster
    lines.set(k, lines.get(k) || !!(f.seen && f.seen.sum));
  }
  const others = [...lines.values()].filter((v) => !v).length, tokens = shown.reduce((n, f) => n + (f.seen.tokens || 0), 0);
  const to = (/(?:was|were) shown to (.+?) with this message/.exec(m.files_note || "") || [])[1] || "the model";
  return `<div class="att-seen">${EYE_ICON}<span>Shown to ${esc(to)} as ${shown.length === 1 ? "a picture" : `${fmtNum(shown.length)} pictures`}, about ${fmtNum(tokens)} tokens of its window${others ? `; ${plural(others, "other picture")} went by ${others === 1 ? "its" : "their"} facts only` : ""}</span></div>`;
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
  const seen = frames.find((x) => x.seen && x.seen.sum); // its first frame, shown to an engine that sees
  return `<button type="button" class="att-spin" data-spin="${esc(id)}" title="${esc(`The turntable of ${name}: ${urls.length} frames, as the model was told about them${seen ? `, and the first was shown to it as a picture (about ${fmtNum(seen.seen.tokens)} tokens of its window)` : ""}. Drag to turn it; click to open it.`)}">` +
    `<img src="${esc(urls[0])}" alt="${esc(first.shows || `turntable of ${name}`)}" loading="lazy" draggable="false"><span class="spin-badge">360°</span>${seen ? `<span class="seen-badge">${EYE_ICON}</span>` : ""}</button>`;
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
// are saved again once their turntables and descriptions, or the pictures an engine
// that sees was shown, are made).
const attachedAsks = new Map();
async function refreshAttached(sid, idx, el) {
  const key = `${sid}:${idx}`, my = (attachedAsks.get(key) || 0) + 1;
  attachedAsks.set(key, my);
  try {
    const sess = await api("GET", `/api/sessions/${sid}`);
    const m = sess.messages[idx];
    if (chat.current === sid) chat.sess = sessFields(sess); // its start as this message left it: the tools and sight it goes with
    // The element may have been redrawn since (by an earlier answer): find it again.
    const cur = el.isConnected ? el : chat.current === sid ? $(`#messages .msg.user[data-index="${idx}"]`) : null;
    if (m && m.role === "user" && cur && attachedAsks.get(key) === my) { m._session = sid; cur.replaceWith(messageEl(m, idx)); syncRegen(); railSoon(); } // the window line counts the pictures it was shown
  } catch { /* the reply goes on; the chat shows them when it's opened again */ }
  liveList(); // its folder, if one was just made for it
}

// ---------- markdown ----------
// A small Markdown renderer that's safe with any text: everything is escaped,
// and only these become HTML: headings, paragraphs, lists (nested by indent, with
// task boxes), quotes, tables, rules, code blocks (with their own toolbar), inline
// code, bold, italics, strikethrough, and http, https and mailto links.
// opts.edit offers Edit on its code blocks; opts.original is the reply as the model
// wrote it, when you've changed its code.
let mdPics = null; // the reply md() is drawing: its pictures (picOpts), for mdInline
let mdCode = { n: 0, live: false }; // and the code blocks among its words so far (mdFence)
function md(src, opts = {}) {
  const was = opts.edit && opts.original ? messageParts(opts.original).filter(isCodePart) : null;
  let n = 0;
  const before = mdPics, parts = [];
  mdPics = opts.pics || null; // a reply's pictures, drawn where its words ask for them
  mdCode = { n: 0, live: !!opts.live };
  // Two fences messageParts takes for the start of a block open none, and all up to the next was shown as code:
  // code on a line of its own (```npm install```), and the end of a block begun beside a list's marker (- ```js).
  // They're drawn with the words around them (mdBlocks).
  for (const p of messageParts(src, opts.live)) {
    const k = isCodePart(p) ? n++ : -1, last = parts[parts.length - 1], among = last && last.words !== undefined;
    const words = k < 0 ? p.text : p.raw && (!FENCE_RE.test(p.raw) || (among && begunInList(last.words) && /^\s*[`~]+\s*(\n|$)/.test(p.raw))) ? p.raw : undefined;
    if (words === undefined) parts.push({ p, k });
    else if (among) last.words += "\n" + words;
    else parts.push({ words });
  }
  try {
    return parts.map(({ p, k, words }) => (words !== undefined ? mdBlocks(words) : codeBlock(p.code, p.lang, k, p.closed, opts, was && was[k] ? was[k].code : undefined))).join("");
  } finally { mdPics = before; }
}
const isCodePart = (p) => p.code !== undefined;
// A message in parts: its words, and its code blocks with their fences as written.
// md() draws these and an edit writes one back, so both read a message the same way.
function messageParts(src, live = false) {
  const text = String(src || "").replace(/\r\n?/g, "\n");
  // A whole page written out without a code fence still gets shown as one.
  if (!/^\s{0,3}(```|~~~)/m.test(text)) {
    const doc = text.match(/<!doctype html[\s\S]*?<\/html>/i) || (live ? text.match(/<!doctype html[\s\S]*$/i) : null);
    if (doc) {
      return [{ text: text.slice(0, doc.index) }, { code: doc[0], lang: "html", closed: !live || /<\/html>/i.test(doc[0]), bare: true },
        { text: text.slice(doc.index + doc[0].length) }];
    }
  }
  const lines = text.split("\n"), parts = [];
  let buf = [];
  const flush = () => { if (buf.length) { parts.push({ text: buf.join("\n") }); buf = []; } };
  for (let i = 0; i < lines.length;) {
    const f = lines[i].match(/^(\s{0,3})(`{3,}|~{3,})\s*([\w+#.-]*)/);
    if (!f) { buf.push(lines[i++]); continue; }
    flush();
    const fence = f[2], lang = f[3].toLowerCase(), indent = f[1].length, code = [], start = i;
    const close = new RegExp(`^\\s{0,3}\\${fence[0]}{${fence.length},}\\s*$`);
    let closed = false;
    for (i++; i < lines.length; i++) {
      if (close.test(lines[i])) { closed = true; i++; break; }
      code.push(indent ? lines[i].replace(new RegExp(`^ {0,${indent}}`), "") : lines[i]);
    }
    parts.push({ code: code.join("\n"), lang, closed, fence, indent, raw: lines.slice(start, i).join("\n") });
  }
  flush();
  return parts;
}
// The message with its nth code block holding new code, the rest as it was written.
// A block that was cut off gets its closing fence: it's yours now, and whole.
function withCodeBlock(src, n, code) {
  const parts = messageParts(src);
  let k = -1;
  const i = parts.findIndex((p) => isCodePart(p) && ++k === n);
  if (i < 0) return null;
  const p = parts[i];
  code = code.replace(/\r\n?/g, "\n");
  // A line of the new code that would close the fence early gets a longer one.
  let fence = p.fence || "```";
  while (new RegExp(`^\\s{0,3}\\${fence[0]}{${fence.length},}\\s*$`, "m").test(code)) fence += fence[0];
  if (p.bare) { // written out with no fence: it gets one, so where it ends is clear
    const before = parts[0].text, after = parts[2].text;
    return `${before}${before && !before.endsWith("\n") ? "\n" : ""}${fence}html\n${code}\n${fence}${after && !after.startsWith("\n") ? "\n" : ""}${after}`;
  }
  const pad = " ".repeat(p.indent);
  const head = p.raw.split("\n", 1)[0].replace(p.fence, fence);
  const tail = p.closed && fence === p.fence ? p.raw.slice(p.raw.lastIndexOf("\n") + 1) : pad + fence;
  const block = `${head}\n${code.split("\n").map((l) => (l ? pad + l : l)).join("\n")}\n${tail}`;
  return parts.map((q, j) => (j === i ? block : isCodePart(q) ? q.raw : q.text)).join("\n");
}
// A link written out in a sentence: its address ends before the sentence's own marks (a full stop, a quote, the
// stars of bold words) and before a bracket it didn't open.
const MD_URL = /^https?:\/\/(?:[^\s"()<>*\u0000-\u0002]|\([^\s"()<>*\u0000-\u0002]*\))*(?:[^\s"()<>*\u0000-\u0002.,;:!?'\]_~]|\([^\s"()<>*\u0000-\u0002]*\))/;
function mdInline(t) {
  const codes = [], pics = [], links = [];
  t = String(t).replace(/(^|[^`])(`+)(?!`)([^\n]*?[^`\n])\2(?!`)/g, (_, b, q, c) => { codes.push(q[1] ? c.replace(/^ (.+) $/, "$1") : c); return `${b}\u0000${codes.length - 1}\u0000`; });
  t = esc(t);
  mdInline.layout = "";
  if (mdPics) {
    t = t.replace(PIC_RE, (all, alt, link) => {
      const pic = mdPicture(alt, link);
      if (pic === null) return all;
      pics.push(pic);
      return `\u0001${pics.length - 1}\u0001`;
    });
    if (pics.length) { // a picture that starts its line sits beside its words, one later in it to their right; ones alone on it, side by side
      const rest = t.replace(/\u0001\d+\u0001/g, "").trim();
      mdInline.layout = !rest ? "row" : /^\s*\u0001\d+\u0001/.test(t) ? "lead" : "in";
    }
  }
  // A link's address waits aside while bold and italics are read: a * or _ in it is neither.
  const link = (url, words) => `\u0002${links.push(`<a href="${url}" target="_blank" rel="noopener noreferrer">${words}`) - 1}\u0002`;
  t = t.replace(/\[([^\]\n]+)\]\(((?:https?:|mailto:)(?:[^\s()]|\([^\s()]*\))+|(?:https?:|mailto:)[^)\s]+)\)|(^|[\s(*])(https?:\/\/[^\s<]+)/g, (all, words, to, b, rest) => {
    if (words) return `${link(to, "")}${words}</a>`;
    const said = unesc(rest);
    let url = (MD_URL.exec(said) || [""])[0];
    while (url && said[url.length] === "]" && url.split("[").length > url.split("]").length) url += "]"; // one it opened itself: docs/[id]
    return url ? `${b}${link(esc(url), esc(url))}</a>${esc(said.slice(url.length))}` : all;
  });
  t = t.replace(/\*\*(?!\*)([^*\n]+|[^\s*](?:[^*\n]|\*(?!\*))*?[^\s*])\*\*/g, "<strong>$1</strong>").replace(/(^|[^\w])__([^_\n]+)__(?!\w)/g, "$1<strong>$2</strong>");
  t = t.replace(/(^|[^*\w])\*([^*\s](?:[^*\n]*[^*\s])?)\*(?!\w)/g, "$1<em>$2</em>").replace(/(^|[^_\w])_([^_\s](?:[^_\n]*[^_\s])?)_(?!\w)/g, "$1<em>$2</em>"); // (2 * 3 * 4 has none)
  t = t.replace(/~~([^~\n]+)~~/g, "<del>$1</del>");
  t = t.replace(/\u0002(\d+)\u0002/g, (_, k) => links[+k] || "");
  if (pics.length) {
    const layout = mdInline.layout;
    t = t.replace(/\u0001(\d+)\u0001/g, (_, k) => {
      const p = pics[+k], role = layout === "row" ? "row" : layout === "lead" && +k === 0 ? "lead" : "in";
      if (role === "row") return p.html(role); // alone on its line: a box even where none was found
      if (p.state === "none") return role === "in" ? p.words : ""; // beside words, nothing to show: the words alone
      return role === "in" ? p.html(role) + p.words : p.html(role); // in a sentence its words stay there
    });
  }
  return t.replace(/\u0000(\d+)\u0000/g, (_, k) => `<code>${esc(codes[+k])}</code>`);
}
// ---------- pictures a reply asked for (web_pictures.go) ----------
// A chat model asks for a picture with ![what it shows](picture); Chimera finds one on the web and
// keeps a copy with the chat. md() draws a reply that has them (opts.pics, from picOpts) with each
// such marker as its picture, a box while it's being found, or a quiet box where none was found.
// The link a model wrote is never loaded: only Chimera's copy is shown.
const PIC_RE = /!\[([^\]\n]{1,1200})\]\(([^)\n]{0,6000})\)/g; // web_pictures.go's picAskRe, on escaped words
// How a picture's words and what was found for it are matched (web_pictures.go's pictureKey).
const picKey = (s) => String(s || "").replace(/\s+/g, " ").trim().replace(/^["'*_ ]+|["'*_ ]+$/g, "").toLowerCase();
const unesc = (s) => String(s).replace(/&(amp|lt|gt|quot|#39);/g, (_, e) => ({ amp: "&", lt: "<", gt: ">", quot: '"', "#39": "'" }[e]));
// md()'s pictures for a reply: what was found for each (m.pictures, from its pictures events and
// then the saved chat). A reply being written draws ![…](picture) as being found until it's told.
// mdPicture gives a picture's words and its HTML for where it sits (mdInline): "lead" at the start
// of a line or a list item, "in" later in one, "row" alone on one.
function picOpts(m, live, chat) {
  if (!m || (!m.pictures && !live)) return null;
  const byKey = new Map();
  for (const p of m.pictures || []) byKey.set(picKey(p.desc), p);
  return { byKey, live: !!live, any: !!m.pictures, chat };
}
// While a picture comes in it has the room it will take, its line included: at most wide by tall (app.css). Without
// it a chat opened at its end stood far above it once its pictures were there.
function picRoom(w, h, wide, tall) {
  if (!(w > 0 && h > 0)) return "";
  const k = Math.min(1, (wide - 2) / w, (tall - 2) / h), px = (n) => +(n * k + 2).toFixed(2);
  return ` data-room style="width:${px(w)}px;height:auto;aspect-ratio:${px(w)}/${px(h)}"`;
}
function mdPicture(altEsc, link) {
  const desc = unesc(altEsc).replace(/\s+/g, " ").trim();
  const p = mdPics.byKey.get(picKey(desc));
  if (!p && !(mdPics.live && /^\s*picture\s*$/i.test(unesc(link))) && !mdPics.any) return null; // as before: its words
  const words = esc(desc.replace(/^["'*_ ]+|["'*_ ]+$/g, ""));
  if (p && p.state === "shown" && p.sum && mdPics.chat) {
    const src = `/api/files/${encodeURIComponent(mdPics.chat)}/${encodeURIComponent(p.sum)}`;
    const host = p.page ? hostOf(p.page) : "";
    const from = host ? `<a href="${esc(p.page)}" target="_blank" rel="noopener noreferrer" title="${esc(p.title || host)}">${esc(host)}</a>` : "";
    const tip = `${desc}${p.title && p.title !== desc ? ` (${p.title})` : ""}${host ? `, from ${host}` : ""}`;
    return { state: "shown", words, html: (role) => `<span class="pic shown ${role}"><a class="pic-img" href="${src}" target="_blank" rel="noopener" title="${esc(tip)}"><img src="${src}" alt="${words}" width="${+p.w || ""}" height="${+p.h || ""}" loading="lazy" decoding="async"${picRoom(p.w, p.h, ...(role === "row" ? [260, 360] : [112, 168]))}></a><span class="pic-cap"><span class="pic-desc">${words}${from ? " · " : ""}</span>${from}</span></span>` };
  }
  if (!p ? mdPics.live : p.state === "finding") return { state: "finding", words, html: (role) => `<span class="pic finding ${role}" title="Finding a picture of ${esc(desc)}…"><span class="pic-box"><i class="px picture"></i>Finding a picture…</span><span class="pic-cap"><span class="pic-desc">${words}</span></span></span>` };
  const why = p && p.why ? `: ${p.why}` : "";
  return { state: "none", words, html: (role) => `<span class="pic none ${role}" title="${esc(`No picture of ${desc}${why}`)}"><span class="pic-box">No picture found</span><span class="pic-cap"><span class="pic-desc">${words}</span></span></span>` };
}
const hostOf = (u) => { try { return new URL(u).hostname.replace(/^www\./, ""); } catch { return ""; } };
const LIST_RE = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const LIST_MARK = /^\s*(?:[-*+]|\d{1,9}[.)])\s+(?=(?:`{3,}(?!.*`)|~{3,})\s*[\w+#.-]*\s*$)/; // a list's marker with a block of code beginning beside it: "- ```js", not "- ``` opens a block"
const FENCE_RE = /^(\s*)(`{3,}(?!.*`)|~{3,})\s*([\w+#.-]*)/;
// A code block among a message's words, where messageParts takes none: deeper in a list, beside a list's marker, or
// in a quote. It's drawn like the reply's own, to copy and download; Edit and previews are for those. at is its first
// line, whose end it gives.
function mdFence(lines, i, at = lines[i]) {
  const [, lead, fence, lang] = at.match(FENCE_RE), ends = new RegExp(`^\\s*\\${fence[0]}{${fence.length},}\\s*$`);
  let end = i + 1;
  while (end < lines.length && !ends.test(lines[end])) end++;
  const closed = end < lines.length;
  if (!closed && !mdCode.live) for (end = i + 1; end < lines.length && (!lines[end].trim() || lines[end].search(/\S/) >= lead.length); end++); // cut off: as far as its lines go
  const code = lines.slice(i + 1, end).map((l) => l.replace(new RegExp(`^\\s{0,${lead.length}}`), "")).join("\n");
  return { html: codeBlock(code, lang.toLowerCase(), -(++mdCode.n), closed, { live: mdCode.live, among: true }), end: closed ? end : end - 1 };
}
// Whether words end inside a code block begun beside a list's marker.
function begunInList(words) {
  for (const l of words.split("\n").reverse()) {
    if (/^\s*(`{3,}|~{3,})\s*$/.test(l)) return false;
    if (LIST_MARK.test(l)) return true;
  }
  return false;
}
function mdBlocks(text) {
  const lines = text.replace(/[\u0002\u0003]/g, "").split("\n"), blocks = []; // a list's code blocks, put in once its words are drawn (where \u0003 marks them, as \u0002 does links: a reply's own go)
  let out = "", para = [];
  const flushPara = () => {
    if (!para.length) return;
    const h = mdInline(para.join("\n")).replace(/\n/g, "<br>");
    out += `<p${mdInline.layout ? ` class="pic-${mdInline.layout}"` : ""}>${h}</p>`;
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    let m;
    if (!line.trim()) { flushPara(); continue; }
    if (FENCE_RE.test(line)) { flushPara(); const b = mdFence(lines, i); out += b.html; i = b.end; continue; }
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
      for (; i < lines.length && (LIST_RE.test(lines[i]) || (items.length && /^\s{2,}\S/.test(lines[i]))); i++) {
        const mark = (LIST_MARK.exec(lines[i]) || [""])[0], rest = lines[i].slice(mark.length);
        if (!FENCE_RE.test(rest)) { items.push(lines[i]); continue; }
        const b = mdFence(lines, i, " ".repeat(mark.length) + rest);
        items.push(`${mark || "  "}\u0003${blocks.push(b.html) - 1}\u0003`);
        i = b.end;
      }
      i--;
      out += mdList(items);
      continue;
    }
    para.push(line);
  }
  flushPara();
  return blocks.length ? out.replace(/\u0003(\d+)\u0003/g, (_, k) => blocks[+k] || "") : out;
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
    const h = mdInline(t), cls = [box ? "task-item" : "", mdInline.layout ? `pic-${mdInline.layout}` : "", t[0] === "\u0003" ? "code-first" : ""].filter(Boolean).join(" ");
    html += `<li${cls ? ` class="${cls}"` : ""}>${box}${h}`;
  }
  while (stack.length) html += `</li></${stack.pop().tag}>`;
  return html;
}
function mdTable(rows, sep) {
  const cells = (r) => r.trim().replace(/^\|/, "").replace(/\|$/, "").replace(/\\\|/g, "\0").split("|").map((c) => c.trim().replaceAll("\0", "|")); // (no lookbehind: WebKit before 16.4 won't load a script with one)
  const align = cells(sep).map((c) => (/^:-+:$/.test(c) ? "center" : /-:$/.test(c) ? "right" : ""));
  const al = (k) => (align[k] ? ` style="text-align:${align[k]}"` : "");
  const cell = (c) => mdInline(c.replace(/`[^`]*`|<br\s*\/?>/gi, (x) => (x[0] === "`" || x === c ? x : "\n"))).replace(/\n/g, "<br>"); // <br> is how a cell has two lines
  const head = cells(rows[0]);
  let h = `<div class="table-wrap"><table><thead><tr>${head.map((c, k) => `<th${al(k)}>${cell(c)}</th>`).join("")}</tr></thead><tbody>`;
  for (const r of rows.slice(1)) {
    const cs = cells(r);
    h += `<tr>${head.map((_, k) => `<td${al(k)}>${cell(cs[k] || "")}</td>`).join("")}</tr>`;
  }
  return h + "</tbody></table></div>";
}

// ---------- code blocks ----------
const CODE_EXT = { html: "html", htm: "html", svg: "svg", css: "css", js: "js", javascript: "js", ts: "ts", typescript: "ts", json: "json", python: "py", py: "py", bash: "sh", sh: "sh", zsh: "sh", shell: "sh", go: "go", rust: "rs", c: "c", cpp: "cpp", java: "java", swift: "swift", sql: "sql", yaml: "yaml", yml: "yaml", xml: "xml", md: "md", markdown: "md", glsl: "glsl", lua: "lua", ruby: "rb", php: "php", d2: "d2" };
const isDiagram = (lang) => lang === "d2"; // diagrams.js draws it
const isPageCode = (lang, code) => lang === "html" || lang === "htm" || (!lang && /^\s*(<!doctype html|<html[\s>])/i.test(code));
const isSVGCode = (lang, code) => lang === "svg" || (lang === "xml" && /^\s*<svg[\s>]/i.test(code)) || (!lang && /^\s*<svg[\s>]/i.test(code));
function codeBlock(code, lang, n, closed, opts, was) {
  if (lang === "chimera-characters" && !opts.among) { // a request for characters (characters.go), read as a list
    let list = null;
    try { const j = JSON.parse(code); list = Array.isArray(j) ? j : j.characters; } catch { /* still being written, or not a list: shown as code */ }
    if (Array.isArray(list) && list.length && list.every((c) => c && (c.look || c.description))) {
      return `<div class="char-ask">${PEOPLE_ICON}<div><b>Asked Chimera for ${plural(list.length, "character")}</b><ul>${list.map((c) => `<li><code>${esc(c.name || "character")}</code> ${esc(c.look || c.description)}</li>`).join("")}</ul></div></div>`;
    }
  }
  const lines = code ? code.split("\n").length : 0;
  const page = isPageCode(lang, code), svg = isSVGCode(lang, code), diagram = isDiagram(lang);
  // A finished page or drawing can be shown; a whole page is shown straight away.
  // After the chat read the web (opts.held), it waits for a click instead (web_guard.go).
  const preview = closed && !opts.live && diagram ? "auto" : closed && !opts.live && !opts.among && (page || svg) ? (!opts.held && (svg || /<!doctype html|<html[\s>]/i.test(code)) ? "auto" : "manual") : "";
  const heldNote = preview && opts.held && !diagram ? `<span class="code-held" title="${esc(heldTip(opts.held))}">shown when you click ${svg ? "Picture" : "Preview"}</span>` : "";
  const long = lines > 24;
  const tabs = preview ? `<button type="button" class="code-tab on" data-code-act="code">${diagram ? "Text" : "Code"}</button><button type="button" class="code-tab" data-code-act="preview">${diagram ? "Diagram" : svg ? "Picture" : "Preview"}</button>` : "";
  // Colored as it's written too, however long (highlight.js): a long reply is drawn
  // again less often instead (painter), so the page stays quick.
  const colored = highlightCode(code, lang, closed);
  const edit = opts.edit ? `<button type="button" data-code-act="edit" title="Change this code yourself">Edit</button>` : "";
  const edited = opts.edit && was !== undefined && was !== code
    ? `<span class="code-edited">edited by you</span><button type="button" class="code-putback" data-code-act="putback" title="Put back the code the model wrote">Put back</button>` : "";
  return `<div class="code${long ? " long" : ""}" data-code="${n}" data-lang="${esc(lang)}"${preview ? ` data-preview="${preview}"` : ""}>
<div class="code-head"><span class="code-lang">${esc(diagram ? "diagram" : lang || "code")}</span><span class="code-lines">${plural(lines, "line")}${closed || !opts.live ? "" : ", still writing"}</span>${heldNote}${edited}<span class="code-tools">${tabs}${edit}<button type="button" data-code-act="copy">Copy</button><button type="button" data-code-act="download">Download</button></span></div>
<pre><code>${colored}</code></pre>${long ? `<button type="button" class="code-more" data-code-act="more">Show all ${fmtNum(lines)} lines</button>` : ""}</div>`;
}
function codeText(block) { return $(":scope > pre > code", block).textContent; }
async function copyText(text, what = "Copied") {
  if (await writeClip(text)) toast(what);
  else toast("Couldn't copy. Select it and copy by hand.", true);
}
// The clipboard: navigator.clipboard on this computer's own page; a phone on the Wi-Fi opens
// Chimera over plain http, where only the old way works (in the same tap, before any await).
async function writeClip(text) {
  if (navigator.clipboard && window.isSecureContext) {
    try { await navigator.clipboard.writeText(text); return true; } catch { /* the old way */ }
  }
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  ta.style.cssText = "position:fixed;top:0;left:-9999px;font-size:16px;border:0;padding:0;margin:0";
  document.body.appendChild(ta);
  const sel = document.getSelection(), had = sel && sel.rangeCount ? sel.getRangeAt(0) : null;
  ta.select();
  ta.setSelectionRange(0, text.length);
  let ok = false;
  try { ok = document.execCommand("copy"); } catch { ok = false; }
  ta.remove();
  if (had) { sel.removeAllRanges(); sel.addRange(had); }
  return ok;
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
  const n = Number(block.dataset.code);
  return `${slug(title)}-${n < 0 ? -n : n + 1}.${ext}`; // (one among the words is counted on its own, mdFence)
}
const pageHTML = (block) => {
  const code = codeText(block);
  return isSVGCode(block.dataset.lang, code) && !/^\s*<!doctype|^\s*<html/i.test(code)
    ? `<!doctype html><meta charset="utf-8"><style>html,body{margin:0;height:100%;display:grid;place-items:center;background:#fff}svg{max-width:100%;max-height:100vh}</style>${code}` : code;
};

// A page that loads its own scripts or styles by name (<script src="game.js">, <link href="style.css">)
// that the same reply wrote as blocks of their own: those blocks go into the page, so it plays here
// with no folder to load them from (Nov 27, the user's ask). A block is known by the path written
// above it (Save files' rules), else by a first line naming it ("// game.js"), else, when the page
// loads one script and the reply has one, that one.
function bundledPage(block) {
  let html = pageHTML(block);
  const msg = block.closest(".msg"), joined = [];
  if (!msg || !/<script[^>]*\bsrc=|<link[^>]*\bstylesheet/i.test(html)) return { html, joined };
  const labelled = fileBlocks((msg._m && msg._m.content) || "");
  const blocks = $$(".code", msg).filter((b) => b !== block && !(b.dataset.code < 0)).map((b) => {
    const code = codeText(b), lang = (b.dataset.lang || "").toLowerCase();
    const hit = labelled.find((f) => f.content.trim() === code.trim());
    const first = /^\s*(?:\/\/|\/\*|#|<!--)\s*([\w./-]+\.(?:m?js|css))\b/i.exec(code.split("\n", 1)[0]);
    const name = (hit && hit.path) || (first && first[1]) || "";
    const kind = /\.css$/i.test(name) || lang === "css" ? "css" : /\.m?js$/i.test(name) || /^(js|javascript|mjs)$/.test(lang) ? "js" : "";
    return { code, name: name.split("/").pop().toLowerCase(), kind, used: false };
  }).filter((b) => b.kind);
  const local = (u) => u && !/^[a-z][a-z0-9+.-]*:|^\/\//i.test(u);
  const pick = (kind, url, alone) => {
    const base = url.split(/[?#]/)[0].split("/").pop().toLowerCase();
    return blocks.find((b) => b.kind === kind && !b.used && b.name === base) || (alone ? blocks.find((b) => b.kind === kind && !b.used && !b.name) || blocks.find((b) => b.kind === kind && !b.used) : null);
  };
  const scripts = [...html.matchAll(/<script\b([^>]*)\bsrc=["']([^"']+)["']([^>]*)>\s*<\/script>/gi)].filter((m) => local(m[2]));
  for (const m of scripts) {
    const b = pick("js", m[2], scripts.length === 1 && blocks.filter((x) => x.kind === "js").length === 1);
    if (!b) continue;
    b.used = true; joined.push(b.name || m[2]);
    const type = /\btype=["']module["']/i.test(m[1] + m[3]) ? ' type="module"' : "";
    html = html.replace(m[0], () => `<script${type}>\n${b.code.replace(/<\/script/gi, "<\\/script")}\n</script>`);
  }
  const links = [...html.matchAll(/<link\b[^>]*\brel=["']?stylesheet["']?[^>]*>/gi)].map((m) => [m[0], (/\bhref=["']([^"']+)["']/i.exec(m[0]) || [])[1]]).filter(([, u]) => local(u));
  for (const [tag, url] of links) {
    const b = pick("css", url, links.length === 1 && blocks.filter((x) => x.kind === "css").length === 1);
    if (!b) continue;
    b.used = true; joined.push(b.name || url);
    html = html.replace(tag, () => `<style>\n${b.code.replace(/<\/style/gi, "<\\/style")}\n</style>`);
  }
  return { html, joined };
}

// The pages an engine wrote or changed with its tools in a reply (write_file, edit_file),
// by their path in the chat's folder, in the order it first touched them. They're shown
// under the reply from the folder itself (pagesHTML), so the model never writes one out
// again for the chat to show it (the user's ask, Nov 29). A long run's are those its leader named (long_run_made.go).
function pagesWritten(m) {
  const pages = new Map((m.pages || []).map((p) => [p.toLowerCase(), { path: p, wrote: true }]));
  for (const r of m.rounds || []) for (const c of r.calls || []) {
    if (c.error || (c.name !== "write_file" && c.name !== "edit_file") || /^(\/|[A-Za-z]:)/.test(c.file || "")) continue; // one past the chat's folder isn't shown from it
    let a = c.args;
    if (typeof a === "string") { try { a = JSON.parse(a); } catch { a = null; } }
    const p = String(c.file || (a && a.path) || "").trim().replace(/\\/g, "/").replace(/^(\.\/)+/, "");
    if (!/\.html?$/i.test(p)) continue;
    const k = p.toLowerCase(), had = pages.get(k) || { path: p, wrote: false };
    if (c.name === "write_file") had.wrote = true;
    pages.set(k, had);
  }
  return [...pages.values()];
}
// A page a later reply changed again is shown there; an earlier reply offers it with a button.
function markLaterPages(msgs) {
  const later = new Set();
  for (let i = msgs.length - 1; i >= 0; i--) {
    if (msgs[i].role !== "assistant") continue;
    msgs[i]._pagesLater = new Set(later);
    for (const p of pagesWritten(msgs[i])) later.add(p.path.toLowerCase());
  }
}
// What a message brought into the chat that may have steered its model: "web" for results searched for it
// (web_chat.go), or what a tool of its own had from there; "files" for a file from outside the chat's
// folder; "" for nothing. From then on a page a reply writes isn't shown by itself (web_guard.go): Show it
// shows it as before.
function readsWeb(m) {
  if (!m) return "";
  const pieces = m.orchestra || {}; // what the pieces of its plan had (orchestra_chat.go)
  if ((m.doc_hits || []).some((h) => h && h.collection === "web") || pieces.web || (m.long_run && m.long_run.web)) return "web";
  const calls = (m.rounds || []).flatMap((r) => (r && r.calls) || []).filter(Boolean);
  if (calls.some((c) => !c.error && (["web_search", "read_url", "download_file", "look_up", "find_pictures"].includes(c.name) || c.web)
    || c.name === "run_command" && String(c.result || "").slice(0, 600).includes("It could use the internet"))) return "web";
  return calls.some((c) => c.past) || pieces.past ? "files" : "";
}
// The page of a table that Hydra looked up is Chimera's own (hydra_table_page.html), and what's in it are only words to it.
const ownPage = (m) => !!(m && m.long_run && m.long_run.kind === "hydra-table");
function markHeldPages(msgs) {
  let seen = "";
  for (const m of msgs) { const was = seen; seen = seen === "web" ? seen : readsWeb(m) || seen; m._held = ownPage(m) ? was : seen; }
}
const heldTip = (held) => WAITS[held] ? WAITS[held][1] : held === "files" ? "This chat has read files from outside its folder, so a page written since runs only when you ask: what a file said may have steered it."
  : "This chat has read pages from the web, so a page written since runs only when you ask: what a page said may have steered it.";
const heldBy = (held) => WAITS[held] ? WAITS[held][0] : held === "files" ? "this chat has read files from outside its folder" : "this chat has read the web";
const RUN_PLAYS = 3; // how many of a run's pages play by themselves: it may have made a dozen games
function pagesHTML(m, held = "") {
  if (m.status === "pending") return ""; // shown once the reply is done with it
  const later = m._pagesLater || new Set(), run = m.long_run, going = !!run && run.state === "working";
  return pagesWritten(m).map((p, i) => {
    const again = later.has(p.path.toLowerCase()), ask = again || held || going || (run && i >= RUN_PLAYS);
    const what = `${run ? (going ? "What it has so far" : "What it made") : p.wrote ? "The page it wrote" : "The page it changed"}, from this chat's folder${again ? ": a later reply changed it again" : held ? `: ${heldBy(held)}, so it's shown when you ask` : ""}`;
    const tip = held ? ` title="${esc(heldTip(held))}"` : "";
    return `<div class="pagefile" data-preview="${ask ? "manual" : "auto"}" data-page-path="${esc(p.path)}">
<div class="pagefile-head"><span class="pagefile-name">${esc(p.path)}</span><span class="fine"${tip}>${what}</span><span class="grow"></span>${ask ? `<button type="button" class="btn small quiet" data-code-act="preview"${tip}>Show it</button>` : ""}</div></div>`;
  }).join("");
}
// A reply's page is shown once it's done, and one that goes on by itself may take two hours (ollama_goes_on.go). So once it has gone on,
// a link beside the status line opens the page as it is in the folder by then: in the reply it would be drawn anew with every word. Of
// several pages it's the first that it wrote, since what comes after is mostly a copy to test with, and never a template, which isn't a page yet.
const wentOn = (m) => manySteps(m) || (m.rounds || []).some((r) => /^\[Chimera: (?:your last call was cut off|before the person gets this, go on with it)/.test(r.pick_up || ""));
// So it is for a page whose facts other computers look up (hydra_facts_reply.go), from when it's written: it may be done long before they are, and waits for them.
const waitsFacts = (m) => ((m.orchestra || {}).pieces || []).some((p) => p.chat);
function pageSoFar(m) {
  const pages = m.status === "pending" && (wentOn(m) || waitsFacts(m)) ? pagesWritten(m).filter((p) => !/template/i.test(p.path)) : [];
  return (pages.find((p) => p.wrote) || pages[0] || { path: "" }).path;
}
async function syncSoFar(el, m) {
  const a = $(".so-far", el), at = m.status === "pending" ? (m.rounds || []).length : -1;
  if (!a || a._at === at) return; // looked at with each step, not with each word
  a._at = at;
  const page = pageSoFar(m);
  if (a._page !== page) { a._page = page; setProp(a, "hidden", true); }
  if (!page || a._asks) return;
  a._asks = true;
  try { // Chimera keeps the newest 40 such addresses, and each look a model takes at its page needs one: so is this one still there?
    if (!a.hidden && (await fetch(a.href, { method: "HEAD" })).ok) return;
    const r = await api("POST", "/api/preview", { session_id: m._session || chat.current || "", path: page });
    if (a._page !== page) return;
    const held = afterWeb(el, m); // as Show it says under a reply
    if (held) setProp(a, "title", heldTip(held));
    setAttr(a, "href", r.url);
    setProp(a, "hidden", false);
  } catch { if (a._page === page) a._page = ""; } // it's asked for again with the next step
  finally { a._asks = false; }
}
// What a page shown in Chimera may use besides scripts. (The stars: such a page has no address of its own, and
// Safari and Chimera's window on a Mac give a feature named without one only to the frame's address, so a game's
// own full-screen button did nothing there.)
const PAGE_MAY = "clipboard-write *; web-share *; fullscreen *";
const inChat = (url) => url + (url.includes("?") ? "&" : "?") + "in=chat"; // with the script the tabs over it need (page-tabs.js)
async function showAgain(f) { // as it was changed since (_next), with what was set just now
  lrTook(f); // what's newer under a run comes with it (long-run.js)
  await toolsKept(f.closest(".preview"));
  const g = f.cloneNode(); // a new frame, where the page finds nothing of what it saved before (page_storage.js)
  g.src = f._next || f.src;
  f.replaceWith(g);
}
// A page from the chat's folder: the server reads it, and what it loads, from there each
// time it's asked for, so Reload shows the newest version.
async function showPageFile(block, box) {
  const msg = block.closest(".msg");
  let r;
  try { r = await api("POST", "/api/preview", { session_id: (msg && msg._m && msg._m._session) || chat.current || "", path: block.dataset.pagePath }); }
  catch (e) { box.innerHTML = `<p class="err">${toolLineHTML(e.message)}</p>`; return; }
  box.innerHTML = `<div class="preview-bar"><span class="fine">As it is there now. Reload shows any later change.</span><span class="grow"></span>
    <button type="button" class="btn small quiet" data-code-act="reload">Reload</button>
    <button type="button" class="btn small quiet" data-code-act="full">Full screen</button>
    <a class="btn small quiet" href="${esc(r.url)}" target="_blank" rel="noopener noreferrer">Open in a ${inApp ? "window" : "tab"}</a></div>
    <iframe sandbox="allow-scripts allow-forms allow-popups allow-modals allow-pointer-lock allow-downloads" allow="${PAGE_MAY}" src="${esc(inChat(r.url))}" title="${esc(block.dataset.pagePath)}"></iframe>`;
}

// Shows a finished page from a chat in a sandboxed frame. The page and the
// files next to it (in the chat's folder) are served from a one-off address
// that runs on an origin of its own, so it can't reach Chimera.
async function showPreview(block) {
  if (isDiagram(block.dataset.lang) && !$(".preview", block)) { showDiagram(block); return; } // diagrams.js
  block.classList.add("previewing");
  $$(".code-tab", block).forEach((b) => b.classList.toggle("on", b.dataset.codeAct === "preview"));
  if ($(".preview", block)) return;
  ranPage(block); // held.js
  const box = document.createElement("div");
  box.className = "preview";
  box.innerHTML = `<p class="blank">Opening the page…</p>`;
  block.appendChild(box);
  if (block.dataset.pagePath) { await showPageFile(block, box); return; }
  let r;
  const page = bundledPage(block);
  try { r = await api("POST", "/api/preview", { session_id: chat.current || "", html: page.html }); }
  catch (e) { box.innerHTML = `<p class="err">${esc(e.message)}</p>`; return; }
  const joinedNote = page.joined.length ? `<span class="fine">Put together with ${esc(listWords(page.joined))} from this reply.</span>` : "";
  const needsFiles = /\b(?:src|href)=["'](?![a-z][a-z0-9+.-]*:|\/\/|#|["']|(?:\.\/)?(?:looks|fx)\.js["'])/i.test(page.html); // still loads files of its own (those two Chimera brings: page_tools.go)
  const folderNote = r.folder || !needsFiles ? "" : `<span class="fine">This chat has no folder, so pictures and files the page links to won't show. <button type="button" class="link small" data-chat-act="folder">Pick a folder</button></span>`;
  box.innerHTML = `<div class="preview-bar">${joinedNote}${folderNote}<span class="grow"></span>
    <button type="button" class="btn small quiet" data-code-act="reload">Reload</button>
    <button type="button" class="btn small quiet" data-code-act="full">Full screen</button>
    <a class="btn small quiet" href="${esc(r.url)}" target="_blank" rel="noopener noreferrer">Open in a ${inApp ? "window" : "tab"}</a>
    ${chat.current ? `<button type="button" class="btn small quiet" data-code-act="save">Save to folder</button>` : ""}</div>
    <iframe sandbox="allow-scripts allow-forms allow-popups allow-modals allow-pointer-lock allow-downloads" allow="${PAGE_MAY}" src="${esc(inChat(r.url))}" title="Preview of the page"></iframe>`;
}
function showCode(block) {
  block.classList.remove("previewing");
  $$(".code-tab", block).forEach((b) => b.classList.toggle("on", b.dataset.codeAct === "code"));
}
function toggleFullscreen(p) {
  if (document.fullscreenElement) { document.exitFullscreen().catch(() => {}); return; }
  const was = $(".pseudo-full");
  if (was) { pseudoFull(was, false); return; }
  if (!p) return;
  // An iPhone's Safari has no full screen for a part of a page: the part fills the window instead.
  if (!p.requestFullscreen || document.fullscreenEnabled === false) { pseudoFull(p, true); return; }
  p.requestFullscreen().catch(() => pseudoFull(p, true));
}
function pseudoFull(p, on) {
  p.classList.toggle("pseudo-full", on);
  document.documentElement.classList.toggle("has-pseudo-full", on);
  fullButtons(on ? p : null);
}
// A page shown full screen keeps its bar on top, with a way back out.
function fullButtons(fs) {
  let keys = true;
  try { keys = matchMedia("(hover: hover)").matches; } catch { /* keep it */ }
  $$('[data-code-act="full"], [data-model-act="full"]').forEach((b) => {
    const on = !!fs && fs.contains(b);
    b.textContent = on ? (keys ? "Exit full screen (Esc)" : "Exit full screen") : "Full screen";
    b.classList.toggle("exit-full", on);
  });
  tellModels();
}
document.addEventListener("fullscreenchange", () => fullButtons(document.fullscreenElement));
window.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  const p = $(".pseudo-full");
  if (p) { e.preventDefault(); e.stopPropagation(); pseudoFull(p, false); }
}, true);
let previewSeen = null;
function watchPreviews(root) {
  const autos = $$('.code[data-preview="auto"], .pagefile[data-preview="auto"]', root);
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
    const r = await api("POST", `/api/sessions/${chat.current}/save-page`, { name, html: bundledPage(block).html, overwrite }); // with the reply's own scripts and styles put in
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
  const block = t.closest(".code, .pagefile");
  if (!block) return;
  switch (t.dataset.codeAct) {
    case "copy": copyText(codeText(block), "Copied the code"); break;
    case "download": downloadText(await withEffects(codeText(block)), codeFileName(block), /html/.test(block.dataset.lang) ? "text/html" : "text/plain"); break;
    case "more": block.classList.toggle("open"); t.textContent = block.classList.contains("open") ? "Show less" : `Show all ${fmtNum(codeText(block).split("\n").length)} lines`; break;
    case "code": showCode(block); break;
    case "preview": block.dataset.shown = "1"; showPreview(block); break;
    case "reload": { const f = $("iframe", block); if (f) showAgain(f); break; }
    case "full": toggleFullscreen($(".preview", block)); break;
    case "save": savePage(block); break;
    case "edit": editCode(block); break;
    case "cancel-edit": cancelCode(block); break;
    case "save-edit": saveCode(block); break;
    case "putback": putBackCode(block); break;
    case "picture": saveDiagram(block); break; // diagrams.js, and the two below
    case "redraw": showDiagram(block); break;
    case "askdiagram": askDiagram(block); break;
  }
}

// ---------- changing a reply's code ----------
// Edit turns a block into an editor with the same colors. Save writes the code back into
// the reply (code_edit.go), so Copy, Download, the preview, Save files and the model on
// your next message all get your version; what the model wrote is kept, for Put back.
// Changes not saved yet are kept while this window is open, should the chat be redrawn.
const codeDrafts = new Map(); // "chat:message:block" → { from, text }
window.addEventListener("beforeunload", (e) => { if (codeDrafts.size && !live.leaving) { e.preventDefault(); e.returnValue = ""; } });
const replyAt = (msg) => ({ sid: (msg._m && msg._m._session) || chat.current, idx: Number(msg.dataset.index) });
// The reply as it's saved: an edit is written into exactly that.
async function savedReply(msg) {
  const { sid, idx } = replyAt(msg);
  const m = (await api("GET", `/api/sessions/${sid}`)).messages[idx];
  if (!m || m.role !== "assistant" || m.status === "pending") throw new Error("That reply is still being written.");
  return m;
}
const blockIn = (content, n) => messageParts(content).filter(isCodePart)[n];

async function editCode(block) {
  const msg = block.closest(".msg");
  if (!msg || !msg._m || block.classList.contains("editing") || block._opening) return;
  const n = Number(block.dataset.code), { sid, idx } = replyAt(msg);
  let m;
  block._opening = true;
  try { m = await savedReply(msg); }
  catch (e) { toast(e.message, true); return; }
  finally { block._opening = false; }
  if (!block.isConnected) return;
  const span = blockIn(m.content, n);
  if (!span || span.code !== codeText(block)) { toast("This reply has changed. Open the chat again, then edit it.", true); return; }
  Object.assign(msg._m, { content: m.content, as_written: m.as_written || "" });

  const from = span.code, key = `${sid}:${idx}:${n}`, draft = codeDrafts.get(key);
  const lang = codeLang(from, block.dataset.lang), unit = indentUnit(from, lang);
  const watching = block.classList.contains("previewing"); // back to the preview afterwards
  showCode(block);
  const pre = $(":scope > pre", block), top = pre.scrollTop, left = pre.scrollLeft;
  const box = document.createElement("div");
  box.className = "code-edit";
  box.innerHTML = `<div class="ce-scroll"><div class="ce-nums" aria-hidden="true"></div><div class="ce-stack"><div class="ce-paint" aria-hidden="true"></div><textarea class="ce-input" spellcheck="false" autocapitalize="off" autocomplete="off" autocorrect="off" wrap="off" aria-label="The code"></textarea></div></div>
<div class="ce-foot"><span class="ce-where"></span><span class="grow"></span><span>${/Mac/.test(navigator.platform) ? "⌘" : "Ctrl+"}S saves · Esc cancels · Tab indents</span></div>`;
  pre.after(box);
  $(":scope > .code-head", block).insertAdjacentHTML("beforeend", `<span class="ce-tools"><button type="button" class="btn small quiet" data-code-act="cancel-edit">Cancel</button><button type="button" class="btn small primary" data-code-act="save-edit">Save</button></span>`);
  block.classList.add("editing");
  const ta = $(".ce-input", box), paintEl = $(".ce-paint", box), nums = $(".ce-nums", box), where = $(".ce-where", box), scroll = $(".ce-scroll", box);
  ta.value = draft && draft.from === from ? draft.text : from;
  block._edit = { from, ta, key, watching };
  let count = 0;
  const paint = () => {
    const v = ta.value;
    // A very long file is typed plain, so every key stays quick.
    paintEl.innerHTML = (v.length > 150000 ? esc(v) : highlightCode(v, block.dataset.lang, false)) + (!v || v.endsWith("\n") ? " " : "");
    const lines = v.split("\n").length;
    if (lines !== count) { count = lines; nums.textContent = Array.from({ length: lines }, (_, i) => i + 1).join("\n"); }
    ta.scrollTop = ta.scrollLeft = 0; // the box around it scrolls, not the text box itself
  };
  const before = () => ta.value.slice(0, ta.selectionDirection === "backward" ? ta.selectionStart : ta.selectionEnd);
  const place = () => {
    const b = before();
    where.textContent = `Line ${fmtNum(b.split("\n").length)}, column ${fmtNum(b.length - b.lastIndexOf("\n"))}`;
  };
  // The cursor kept in view as you type or move it: the browser can't do it alone, since
  // the text box grows only after each key, and the line numbers cover its left side.
  let charW = 0, lineH = 0;
  const follow = () => {
    if (!charW) {
      const probe = document.createElement("span");
      probe.textContent = "0".repeat(40);
      probe.style.cssText = "position:absolute;visibility:hidden;white-space:pre";
      scroll.appendChild(probe);
      charW = probe.getBoundingClientRect().width / 40;
      probe.remove();
      lineH = parseFloat(getComputedStyle(scroll).lineHeight);
    }
    const b = before(), line = b.slice(b.lastIndexOf("\n") + 1);
    let col = 0;
    for (const ch of line) col += ch === "\t" ? 4 - (col % 4) : 1;
    const y = 12 + (b.split("\n").length - 1) * lineH, x = 12 + col * charW, room = scroll.clientWidth - nums.offsetWidth;
    if (y < scroll.scrollTop) scroll.scrollTop = y - 12;
    else if (y + lineH > scroll.scrollTop + scroll.clientHeight) scroll.scrollTop = y + lineH + 12 - scroll.clientHeight;
    if (x < scroll.scrollLeft + 4) scroll.scrollLeft = x - 40;
    else if (x > scroll.scrollLeft + room - 16) scroll.scrollLeft = x - room + 48;
  };
  ta.addEventListener("input", () => {
    paint(); place(); follow();
    if (ta.value === from) codeDrafts.delete(key); else codeDrafts.set(key, { from, text: ta.value });
  });
  for (const ev of ["keyup", "mouseup", "focus", "selectionchange"]) ta.addEventListener(ev, place);
  ta.addEventListener("keyup", (e) => { if (/^(Arrow|Home|End|Page)/.test(e.key)) follow(); });
  ta.addEventListener("scroll", () => { ta.scrollTop = ta.scrollLeft = 0; });
  ta.addEventListener("keydown", (e) => {
    if ((e.metaKey || e.ctrlKey) && !e.altKey && (e.key.toLowerCase() === "s" || e.key === "Enter")) { e.preventDefault(); e.stopPropagation(); saveCode(block); return; }
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); cancelCode(block); return; }
    if (e.metaKey || e.ctrlKey || e.altKey || e.isComposing) return;
    if (e.key === "Tab") { e.preventDefault(); indentLines(ta, unit, e.shiftKey); }
    else if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); newLine(ta, unit, lang); }
  });
  paint();
  ta.setSelectionRange(0, 0);
  ta.focus({ preventScroll: true });
  scroll.scrollTop = top; scroll.scrollLeft = left; // where you were reading
  place();
  if (draft && draft.from === from) toast("Your unsaved changes are still here.");
}

function closeCodeEditor(block) {
  if (block._edit) codeDrafts.delete(block._edit.key);
  block._edit = null;
  block.classList.remove("editing");
  $(":scope > .code-edit", block)?.remove();
  $(":scope > .code-head > .ce-tools", block)?.remove();
}
function cancelCode(block) {
  const ed = block._edit;
  if (!ed || (ed.ta.value !== ed.from && !confirm("Throw away your changes to this code?"))) return;
  closeCodeEditor(block);
  const msg = block.closest(".msg"), now = msg && msg._m && blockIn(msg._m.content || "", Number(block.dataset.code));
  if (now && now.code !== ed.from) { redrawCode(msg, msg._m, block.dataset.code, ed.watching); return; } // changed in another window meanwhile
  if (ed.watching) showPreview(block);
  $('[data-code-act="edit"]', block)?.focus({ preventScroll: true });
}
async function saveCode(block) {
  const ed = block._edit, msg = block.closest(".msg");
  if (!ed || !msg || ed.saving) return;
  if (ed.ta.value === ed.from) { cancelCode(block); return; }
  ed.saving = true;
  try {
    const m = await savedReply(msg), n = Number(block.dataset.code);
    // Another block of it may have been saved since: write into the reply as it is now.
    const span = blockIn(m.content, n);
    if (!span || span.code !== ed.from) throw new Error("This block has changed since you started. Copy your version, then open the chat again.");
    await changeReply(msg, block, { before: m.content, content: withCodeBlock(m.content, n, ed.ta.value) });
    toast("Saved. Your version is what the chat has now.");
  } catch (e) { toast(e.message, true); ed.saving = false; }
}
async function putBackCode(block) {
  const msg = block.closest(".msg");
  if (!msg || !confirm("Put back the code the model wrote here? Your change to it is lost.")) return;
  try {
    const m = await savedReply(msg), n = Number(block.dataset.code);
    const was = m.as_written && blockIn(m.as_written, n);
    if (!was) throw new Error("There's nothing to put back.");
    const content = withCodeBlock(m.content, n, was.code);
    // Nothing else of yours left in it: back to exactly what the model wrote.
    const codes = (s) => JSON.stringify(messageParts(s).filter(isCodePart).map((p) => p.code));
    await changeReply(msg, block, codes(content) === codes(m.as_written) ? { before: m.content, restore: true } : { before: m.content, content });
    toast("Put back what the model wrote.");
  } catch (e) { toast(e.message, true); }
}
async function changeReply(msg, block, change) {
  const { sid, idx } = replyAt(msg), watching = !!(block._edit && block._edit.watching);
  const r = await api("PUT", `/api/sessions/${sid}/messages/${idx}/content`, change);
  closeCodeEditor(block);
  redrawCode(msg, r, block.dataset.code, watching);
  if (r.summarized) toast("Saved. This reply is in the part the model only gets as a summary, so it won't see your change.");
  railSoon();
}
// The reply's code blocks as they are now, each drawn again in place (the rest of the
// reply stays as it is). Pages showing are shown again: one may load another's script.
function redrawCode(msg, r, changed, watching) {
  const m = msg._m;
  m.content = r.content;
  m.as_written = r.as_written || "";
  const was = m.as_written ? messageParts(m.as_written).filter(isCodePart) : null;
  const parts = messageParts(m.content).filter(isCodePart);
  const showing = [];
  for (const old of $$(":scope > .body > .code", msg)) {
    const k = Number(old.dataset.code), p = parts[k];
    if (!p || old.classList.contains("editing")) continue;
    const holder = document.createElement("div");
    holder.innerHTML = codeBlock(p.code, p.lang, k, p.closed, { edit: true, held: afterWeb(msg, m) }, was && was[k] ? was[k].code : undefined);
    const fresh = holder.firstElementChild;
    if (old.dataset.shown || old.dataset.code === changed) fresh.dataset.shown = old.dataset.shown || "1";
    if (old.classList.contains("open")) {
      fresh.classList.add("open");
      const more = $(".code-more", fresh);
      if (more) more.textContent = "Show less";
    }
    const shown = old.classList.contains("previewing") || (watching && old.dataset.code === changed);
    if (!shown && old.innerHTML === fresh.innerHTML) continue; // it's the same: where it's scrolled to and what's selected in it stay
    if (shown) showing.push(fresh);
    old.replaceWith(fresh);
  }
  for (const b of showing) if (b.dataset.preview) showPreview(b);
  msg._drawn = drawnKey(m);
  const phase = m.task && $(".plan-phase", msg);
  if (phase) phase.textContent = planPhase(m);
  const tools = $(".msg-tools", msg);
  setSaveFiles(tools, m.content);
  fillPageCheck(msg, m);
  watchPreviews($(".body", msg));
}

// The step this file indents by: its tabs, else the 2 or 4 spaces its lines go in by.
function indentUnit(code, lang) {
  if (/^\t/m.test(code)) return "\t";
  let twos = 0, fours = 0, prev = 0;
  for (const line of code.split("\n")) {
    if (!line.trim()) continue;
    const w = line.length - line.trimStart().length;
    if (w - prev === 2) twos++; else if (w - prev === 4) fours++;
    prev = w;
  }
  if (twos || fours) return twos > fours ? "  " : "    ";
  return /^(python|gdscript|c|cpp|csharp|java|kotlin|swift|rust|glsl)$/.test(lang) ? "    " : "  ";
}
// Typed in, so the editor's own Undo still works.
function typeIn(ta, text) {
  const ok = text ? document.execCommand("insertText", false, text) : ta.selectionStart === ta.selectionEnd || document.execCommand("delete");
  if (!ok) { ta.setRangeText(text, ta.selectionStart, ta.selectionEnd, "end"); ta.dispatchEvent(new Event("input")); }
}
// Tab: spaces to the next step, or the selected lines in by one (Shift+Tab: out).
function indentLines(ta, unit, out) {
  const { selectionStart: a, selectionEnd: b, value: v } = ta;
  const from = a ? v.lastIndexOf("\n", a - 1) + 1 : 0;
  if (!out && a === b) { typeIn(ta, unit === "\t" ? "\t" : " ".repeat(unit.length - ((a - from) % unit.length))); return; }
  let to = v.indexOf("\n", b > a && v[b - 1] === "\n" ? b - 1 : b);
  if (to < 0) to = v.length;
  const lines = v.slice(from, to).split("\n");
  const changed = lines.map((l) => (out ? l.replace(unit === "\t" ? /^\t/ : new RegExp(`^ {1,${unit.length}}`), "") : l ? unit + l : l));
  const text = changed.join("\n");
  if (text === v.slice(from, to)) return;
  ta.setSelectionRange(from, to);
  typeIn(ta, text);
  if (a === b) { const p = Math.max(from, a + changed[0].length - lines[0].length); ta.setSelectionRange(p, p); }
  else ta.setSelectionRange(from, from + text.length);
}
// Enter: the new line starts where this one did, a step further in after an opening
// bracket (or, in Python, a colon).
function newLine(ta, unit, lang) {
  const { selectionStart: a, selectionEnd: b, value: v } = ta;
  const line = v.slice(a ? v.lastIndexOf("\n", a - 1) + 1 : 0, a);
  const pad = /^[ \t]*/.exec(line)[0];
  const opens = /[{[(]\s*$/.test(line) || (/^(python|gdscript|yaml)$/.test(lang) && /:\s*(#.*)?$/.test(line));
  const closes = opens && /^[}\])]/.test(v.slice(b));
  typeIn(ta, `\n${pad}${opens ? unit : ""}${closes ? `\n${pad}` : ""}`);
  if (closes) { const p = ta.selectionStart - pad.length - 1; ta.setSelectionRange(p, p); }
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
  const bits = [], told = !!((m.rounds || []).length || m.thinking); // its bar says how long it thought, all its tokens and what it did (runWords)
  if (m.device) {
    bits.push((m.local ? `Ran here with ${m.model}` : `Ran on ${deviceLabel(m.device, m.owner)} with ${m.model}`) + (m.think_level ? ` (thinking: ${m.think_level})` : ""));
  }
  if (m.tokens && !told) bits.push(`${fmtNum(m.tokens)} token${m.tokens === 1 ? "" : "s"}${m.tok_s ? ` at ${m.tok_s} per second` : ""}`);
  else if (m.tokens && m.tok_s) bits.push(`${m.tok_s} tokens per second`);
  // It made room (engine_compact.go): sent without earlier thinking and tool results, which the chat keeps.
  if (m.left_out) bits.push(`Sent ${m.prompt_tokens ? `${ctxNum(m.prompt_tokens)} tokens, ` : ""}without ${ctxNum(m.left_out)} of earlier thinking and tool results`);
  if (m.compacted) bits.push("Sent with the chat's middle summed up");
  if (!told && m.think_s >= 1) bits.push(`Thought for ${fmtDur(m.think_s)}`); // what it thought isn't here to show
  if (m.cut) bits.push("Stopped at its token limit");
  if (m.status === "cancelled") bits.push("Stopped early");
  if (m.local) bits.push("Not through the network");
  else if (m.free) bits.push("Free, your own device");
  else if (m.credits) bits.push(`${fmtCredits(m.credits)} credits`);
  return bits.length ? bits.join(". ") + "." : "";
}
// fillMeta writes that under a finished reply, and that Hydra left it to one computer (hydra.js).
function fillMeta(meta, m) {
  if (m.hydra) meta.innerHTML = `<span>${esc(metaText(m))} ${hydraLine(m)}</span>`; else meta.textContent = metaText(m);
}

function messageEl(m, idx) {
  const el = document.createElement("div");
  el.className = `msg ${m.role}${m.task ? " task" : ""}`;
  if (idx !== undefined) el.dataset.index = idx;
  el._m = m;
  if (m.by === "chimera") { // Chimera's own message: the characters a reply asked for (characters.go)
    el.className = "msg user chimera";
    const n = (m.content.match(/^- characters\//gm) || []).length, k = (m.content.match(/^- assets\//gm) || []).length; // and props, plants, ground and sky (assets_reply.go)
    const its = [n ? plural(n, "character") : "", k ? plural(k, "asset") : ""].filter(Boolean).join(" and ") || "what it asked for";
    el.innerHTML = `<div class="by-chimera">${n || !k ? PEOPLE_ICON : chi("model", "chimera-ico")}<span>Chimera handed the model ${its} to build with</span></div><details class="att-told"><summary>What it was told</summary><pre></pre></details>`;
    $("pre", el).textContent = m.content;
    return el;
  }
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
    if ((m.skills || []).length) { // tested skills Chimera sent with it, or you called (skills_pick.go, skills_command.go)
      const link = (n) => `<button type="button" class="linkish" data-skill-open="${esc(n)}">${esc(n === m.style ? styleName(n) : n)}</button>`;
      const others = m.skills.filter((n) => n !== m.style), many = others.length > 1 ? "s" : "";
      const said = m.style ? `Sent with the ${link(m.style)} style${others.length ? ` and the skill${many} ${others.map(link).join(" and ")}` : ""}`
        : `Sent with Chimera's tested skill${many} ${others.map(link).join(" and ")}, to start from`;
      ($(".notes-told", el) || $(".attached", el) || b).insertAdjacentHTML("afterend", `<div class="skill-told">${SKILL_ICON}<span>${said}</span></div>`);
    }
    if (m.edit_line || m.edit_ask) { // a change to the page, or a message typed after edits (page_edit.go)
      const said = editTold(m);
      ($(".skill-told", el) || $(".notes-told", el) || $(".attached", el) || b).insertAdjacentHTML("afterend", `<details class="att-told edit-told"><summary>${esc(said)}</summary><pre></pre></details>`);
      $(".edit-told pre", el).textContent = m.edit_line || "";
      if (!m.edit_line) $(".edit-told pre", el).hidden = true;
    }
    if ((m.doc_hits || []).length) { // passages from your docs (docs_chat.go) and results from the web (web_chat.go) it went with
      const all = m.doc_hits, item = (h) => `<li><button type="button" class="linkish" data-doc-hit="${all.indexOf(h)}">[${h.n}] ${esc(docWhere(h))}</button></li>`;
      const mine = all.filter((h) => h.collection !== "web"), web = all.filter((h) => h.collection === "web"), qs = m.web_queries || [];
      let told = mine.length ? `<details class="att-told docs-told"><summary>Sent with ${plural(mine.length, "passage")} from your docs</summary><ol>${mine.map(item).join("")}</ol></details>` : "";
      if (web.length) told += `<details class="att-told docs-told web-told"><summary>Sent with ${plural(web.length, "result")} from the web${qs.length ? `, searched for ${qs.map((q) => `“${esc(q)}”`).join(", ")}` : ""}</summary><ol>${web.map((h) => `<li><button type="button" class="linkish" data-doc-hit="${all.indexOf(h)}">[${h.n}] ${esc(h.name)}</button> <a class="web-link" href="${esc(h.path)}" target="_blank" rel="noopener noreferrer">${esc(h.heading || h.path)}</a>${h.read ? ` <span class="fine">(its page read)</span>` : ""}${h.left ? ` <span class="fine" title="Words on it that told AI models what to do: Chimera leaves those out and says where">(left out ${plural(h.left, "part")} that spoke to AI models)</span>` : ""}</li>`).join("")}</ol></details>`;
      ($(".skill-told", el) || $(".notes-told", el) || $(".attached", el) || b).insertAdjacentHTML("afterend", told);
    }
    if (m.vmc_line) $(".msg-tools", el).insertAdjacentHTML("beforebegin", vmcSentHTML(m, m._session || chat.current)); // the visual memory's brief it went with (vmc_chat.go)
    const lines = (m.content || "").split("\n").length;
    if ((m.content || "").length > 1400 || lines > 18) {
      b.classList.add("folded");
      $(".msg-tools", el).insertAdjacentHTML("afterbegin", `<button type="button" class="tool-btn" data-msg-act="unfold">${allLines(lines)}</button>`);
    }
    return el;
  }
  el.innerHTML = `<div class="note" hidden></div><div class="plan" hidden></div><div class="helpers" hidden></div>
<div class="run"><div class="run-top" hidden><button type="button" class="run-bar" data-run><i class="fold" aria-hidden="true"></i><span class="think-title"></span><span class="think-time"></span>${FOLD_DO}</button></div><div class="run-in"><div class="rounds" hidden></div>
<details class="think" hidden><summary><span class="think-anim" hidden></span><span class="think-title">Thinking</span><span class="think-time"></span>${FOLD_DO}</summary><div class="think-body"></div></details></div></div>
<div class="body"></div><div class="docs-cited" hidden></div><div class="page-told" hidden></div><div class="vmc-box" hidden></div><details class="att-told edits-told" hidden><summary></summary><pre></pre></details><div class="undos file-cards" hidden></div><div class="ask" hidden></div><div class="meta-row"><span class="live3d" hidden></span><span class="writer" hidden><canvas class="mk" data-mk="writer" aria-hidden="true"></canvas></span><span class="room-anim" hidden></span><div class="meta"></div><button type="button" class="btn small answer-now" data-msg-act="answer-now" hidden title="End its thinking here: it goes on from what it has worked out">Answer now</button><a class="btn small quiet so-far" target="_blank" rel="noopener noreferrer" hidden title="The page it's working on, as it is in this chat's folder now. Open it again later to see what has changed.">Open the page so far</a></div>
<div class="reply-actions"><div class="msg-tools" hidden><button type="button" class="tool-btn" data-msg-act="copy">Copy</button><button type="button" class="tool-btn" data-msg-act="regen" hidden title="Write this reply again, with the model picked below">Write again</button><button type="button" class="tool-btn" data-msg-act="bymodel" hidden title="Send this message once more, to a model this time and to no tool. What the tool made stays here.">Have a model do it</button><button type="button" class="tool-btn" data-msg-act="change" hidden title="Ask for one or two changes to this page: the model answers with edits to it, not the whole page again">Change it</button><button type="button" class="tool-btn" data-msg-act="plan" hidden title="Drag the plan's steps about: the model is told what you changed">Change it as a drawing</button><button type="button" class="tool-btn" data-msg-act="save-files" hidden></button></div>
<div class="rate-wrap"></div></div>`;
  if (m.task) fillTask(el, m); else fillAssistant(el, m);
  return el;
}

// toolMade says at the top of a reply that a tool made it and no model, which tool, and on which computer ("" for a model's
// reply, and for what Chimera did itself). m.plugin is the tool's id, and m.model what it's called.
const TOOL_KINDS = [[/texture/i, "", "a texture tool"], [/3d|mesh|trellis|hunyuan|model/i, "model/", "a 3D tool"], [/video|animat/i, "video/", "a video tool"],
  [/song|music|audio/i, "audio/", "a music tool"], [/image|picture|photo|draw|paint|svg/i, "image/", "a picture tool"]];
function toolMade(m) {
  if (!m.plugin || m.plugin === "chimera-surfaces" || !m.model) return "";
  const made = (type) => type && (m.files || []).some((f) => (f.mime || "").startsWith(type)), called = `${m.plugin} ${m.model}`;
  const kind = (/texture/i.test(called) ? TOOL_KINDS[0] : TOOL_KINDS.find((k) => made(k[1])) || TOOL_KINDS.find((k) => k[0].test(called)) || [])[2] || "a tool";
  const on = m.local ? "this computer" : m.device ? deviceLabel(m.device, m.owner) : "", name = /\s[a-z]/.test(m.model) ? `“${m.model}”` : m.model; // some are called what they do
  const who = `${name}, ${kind}${on ? ` on ${on}` : ""},`;
  if (m.status === "pending") return `${who} is making this, not a model.`;
  if (m.status === "error" || m.status === "cancelled") return `This went to ${who} not to a model.`;
  return `Made by ${who} not by a model.`;
}

const allLines = (n) => (n > 1 ? `Show all ${fmtNum(n)} lines` : "Show all"); // a long message's button; one paragraph is one line
function setNote(el, text) {
  const n = $(".note", el);
  n.hidden = !text;
  n.textContent = text || "";
}

// A finished run folds into one bar (the user's ask, Dec 22 2026: "after a run has finished, to have the thinking
// and actions all go into a drop down menu"): all a reply thought and did on its way (its rounds, its own thinking)
// goes under it, just as it was while it ran, and the bar says how long it thought, its tokens and how many things
// it did. The answer, its files and pages and the Helpers panel stay out of it. A reply that only thought has its
// thinking box for one, and a long task its card's head.
const FOLD_DO = '<span class="fold-do"><span>Show</span><span>Minimize</span></span>'; // what a click does: app.css shows the one that fits
const runsOpen = new Set(); // the finished runs you've opened: chat:place, so they stay open when the chat is drawn again
const runKey = (el, m) => `${m._session || chat.current || ""}:${el.dataset.index}`;
// runFolded says whether a run is put away: once it's done, unless you opened it, or were reading further up in
// it as it finished.
function runFolded(el, m) {
  const key = runKey(el, m);
  if (m.status === "pending") { el._ran = true; runsOpen.delete(key); return false; }
  if (el._ran) {
    el._ran = false;
    const box = $("#messages");
    if (box.scrollHeight - box.scrollTop - box.clientHeight >= 120) runsOpen.add(key);
  }
  return !runsOpen.has(key);
}
// runWords is what a finished run's bar says.
function runWords(m) {
  const calls = toolCalls(m), did = calls ? plural(calls, "action") : "", rounds = m.rounds || [];
  const secs = rounds.reduce((n, r) => n + (r.think_s || 0), m.think_s || 0);
  const thinking = rounds.reduce((n, r) => n + (r.thinking || "").length, (m.thinking || "").length);
  const tokens = m.tokens ? `${fmtNum(m.tokens)} token${m.tokens === 1 ? "" : "s"} in total` : thinking ? `about ${fmtNum(Math.round(thinking / 4))} tokens of thinking` : "";
  const title = secs >= 1 ? `Thought for ${fmtDur(secs)}` : did || "What it did";
  return { title, facts: [tokens, title === did ? "" : did].filter(Boolean).join(" · ") };
}
function fillRun(el, m) {
  const run = $(":scope > .run", el);
  if (!run) return;
  const done = m.status !== "pending" && !!(m.rounds || []).length, folded = runFolded(el, m) && done;
  run.classList.toggle("done", done);
  run.classList.toggle("folded", folded);
  $(".run-top", run).hidden = !done;
  if (done) {
    const bar = $(".run-bar", run), w = runWords(m);
    $(".think-title", bar).textContent = w.title;
    $(".think-time", bar).textContent = w.facts;
    bar.setAttribute("aria-expanded", String(!folded));
  }
  if (!folded) fillRounds(el, m); // what's put away is drawn when it's opened
}
// toggleRun opens or folds the finished run whose bar was pressed. The bar stays where it is on the screen.
function toggleRun(el) {
  const m = el && el._m;
  if (!m) return;
  const key = runKey(el, m), box = $("#messages"), bar = () => $("[data-run]", el), at = bar().getBoundingClientRect().top;
  if (!runsOpen.delete(key)) runsOpen.add(key);
  if (m.task) fillTask(el, m); else fillRun(el, m);
  box.scrollTop += bar().getBoundingClientRect().top - at;
  bar().focus({ preventScroll: true });
}

// The model's thinking: open while it thinks, folded away once it answers
// (unless you opened or closed it yourself).
const ownThink = (el) => $(":scope > .run > .run-in > details.think", el); // not a tool round's
function fillThinking(el, m) {
  const det = ownThink(el);
  if (!det) return;
  if (!m.thinking) { det.hidden = true; syncMark($(".think-anim", det), false); return; }
  det.hidden = false;
  const live = m.status === "pending", answering = !!(m.content || "").trim();
  const whole = !live && !(m.rounds || []).length; // all it did on its way was think: this is the run's bar
  $(".fold-do", det).hidden = !whole;
  const body = $(".think-body", det);
  const atEnd = body.scrollHeight - body.scrollTop - body.clientHeight < 48;
  if (body._len !== m.thinking.length) { body.textContent = m.thinking; body._len = m.thinking.length; }
  syncMark($(".think-anim", det), live && !answering); // the plates move while it thinks
  if (live && !answering) {
    if (!m._thinkStart) m._thinkStart = Date.now();
    $(".think-title", det).textContent = "Thinking…";
    $(".think-time", det).textContent = `${fmtDur((Date.now() - m._thinkStart) / 1000)}, about ${fmtNum(Math.round(m.thinking.length / 4))} tokens`;
    if (det._mine === undefined) det.open = true;
    if (atEnd && det.open) body.scrollTop = body.scrollHeight;
  } else {
    if (live && answering && !m._answerAt) m._answerAt = Date.now();
    const secs = m.think_s || (m._thinkStart && m._answerAt ? (m._answerAt - m._thinkStart) / 1000 : 0);
    $(".think-title", det).textContent = secs >= 1 ? `Thought for ${fmtDur(secs)}` : secs ? "Thought for a moment" : "Thought";
    $(".think-time", det).textContent = whole && m.tokens ? `${fmtNum(m.tokens)} tokens in total` : `about ${fmtNum(Math.round(m.thinking.length / 4))} tokens`;
    if (det._mine === undefined) det.open = false;
  }
}

function lastAssistant(el) {
  const all = $$(".msg.assistant", $("#messages"));
  return all[all.length - 1] === el;
}

// The Helpers panel (Dec 21 2026, the user's ask): when an engine hands work to the models on
// the person's other computers (start_jobs and job_results, engine_tools_jobs.go; ask_computer,
// engine_tools_ask.go), its reply shows a panel at its top: each job, who does it, how it's
// going, how long it took and what it gave back. It's read from the reply's saved rounds, so
// it's there when the chat is opened again, and from the live "jobs" line while they work.
const HELPER_TOOLS = ["start_jobs", "job_results", "ask_computer"];
// What another computer's model reads through while the engine goes on, handed over by a check rather than by
// start_jobs: a site's words (proofread.go) and a page's code (code_read.go), by the name of their job.
const readerTask = (name) => /^proofread( \d+)?$/.test(name) ? "Reading the pages' words through for what doesn't agree."
  : /^code-read( \d+)?$/.test(name) ? "Reading the page's code through for what breaks it." : "";

// Who's who by color (the user's ask, the same day, when all of it was green): each computer that
// helps in a chat has a color of its own there, and a second model on it another, from the
// context grid's (CTX_PARTS) but the skills' and the tool calls'. What this computer thinks and does is the grid's
// blue, the one "Its thinking" has there.
const HERE_HUE = "#5d9db5";
const HELPER_HUES = ["#e2b062", "#b39ddb", "#c8d65f", "#5fc4b4", "#9fcf9f", "#dadde0"];
const helperHues = { chat: null, by: new Map(), first: new Map() };

// helperHue is the color of a helper in the open chat. The network's other computers have the
// first ones, in the order they joined it, so each keeps its color from chat to chat and when
// another joins (by their names, one had them all move along); what else turns up (a second model
// on one, a computer that has left) takes the next that's free.
function helperHue(device, model) {
  const open = (chat && chat.current) || "";
  if (helperHues.chat !== open) { helperHues.chat = open; helperHues.by.clear(); helperHues.first.clear(); }
  const net = (S && S.network && S.network.devices) || [], me = (S && S.device) || {};
  const since = (d) => Date.parse(d.joined) || 0; // a host on an older Chimera doesn't say: then by their names
  const known = [...new Set(net.filter((d) => d.id !== me.id && d.name !== me.name).sort((a, b) => since(a) - since(b) || a.name.localeCompare(b.name, "en", { numeric: true })).map((d) => d.name))];
  const name = known.find((n) => n.toLowerCase() === String(device || "").trim().toLowerCase()) || String(device || "").trim();
  if (!name) return "";
  model = String(model || "").trim().toLowerCase().replace(/:latest$/, "");
  const { by, first } = helperHues;
  if (model && !first.has(name)) first.set(name, model);
  const key = !model || first.get(name) === model ? name : `${name}\n${model}`;
  if (by.has(key)) return by.get(key);
  const kept = known.slice(0, HELPER_HUES.length).indexOf(key);
  let hue = HELPER_HUES[kept];
  if (kept < 0) {
    const taken = new Set([...by.values(), ...known.map((n, i) => HELPER_HUES[i])]);
    hue = HELPER_HUES.find((h) => !taken.has(h)) || HELPER_HUES.find((h) => ![...by.values()].includes(h)) || HELPER_HUES[by.size % HELPER_HUES.length];
  }
  by.set(key, hue);
  return hue;
}

// The style sheet's take on colors: --h one's red, green and blue, --ht a lighter one for words,
// and, for a frame around the work of one or more of them, --hl-edge and --hl-tint, which run from
// each to the next.
const mixHue = (hex, white) => [1, 3, 5].map((i) => { const v = parseInt(hex.slice(i, i + 2), 16); return Math.round(v + (255 - v) * white); }).join(", ");
const hueVars = (hex) => `--h:${mixHue(hex, 0)};--ht:${hex === HERE_HUE ? "147, 212, 238" : mixHue(hex, .3)}`;
const hueRun = (hues, a) => `linear-gradient(90deg, ${(hues.length > 1 ? hues : [hues[0], hues[0]]).map((h) => `rgba(${mixHue(h, 0)}, ${a})`).join(", ")})`;
const hueFrame = (hues) => `${hueVars(hues[0])};--hl-edge:${hueRun(hues, .6)};--hl-tint:${hueRun(hues, .1)}`;

// callHues is the colors of a call that has to do with helpers: those it gave jobs to, those it had
// something back from, the one it asked. None: this computer only looked, or waited.
function callHues(c) {
  const out = [], add = (h) => { if (h && !out.includes(h)) out.push(h); };
  if (c.name === "ask_computer") {
    const a = askWho(c);
    if (a.device !== "another computer") add(helperHue(a.device, a.model));
    return out;
  }
  const asked = c.name === "start_jobs" ? jobAsks(helperArgs(c).jobs) : [];
  jobResultLines(c.result || "").forEach((j, i) => {
    const a = asked[i] || {};
    if (c.name === "start_jobs") add(helperHue(j.device || a.computer, j.model || a.model));
    else if (j.state === "done" && !j.given) add(helperHue(j.device, j.model));
  });
  return out;
}

// helperArgs is a call's arguments (an older chat kept them as a string).
function helperArgs(c) {
  let a = c && c.args;
  if (typeof a === "string") { try { a = JSON.parse(a); } catch { a = {}; } }
  return a && typeof a === "object" && !Array.isArray(a) ? a : {};
}

// jobAsks is start_jobs' list as the model wrote it: a list, one job, or either as a string.
function jobAsks(v) {
  if (typeof v === "string") { try { v = JSON.parse(v); } catch { return []; } }
  if (v && !Array.isArray(v) && typeof v === "object") v = [v];
  return Array.isArray(v) ? v.filter((j) => j && typeof j === "object") : [];
}

// splitWho reads "model on computer", or a computer alone.
function splitWho(w) {
  const i = (w || "").lastIndexOf(" on ");
  return i > 0 ? { model: w.slice(0, i), device: w.slice(i + 4) } : { model: "", device: w || "" };
}

// jobLine reads one "name: …" line of start_jobs' or job_results' answer (remoteJob.line).
const JOB_DUR = "((?:\\d+ h )?\\d+ (?:s|min))";
// Since Dec 21 a line may say the thinking its job was asked for ("thinking low"), while it works,
// how fast it's writing, and what became of it on the way ("; on the way, …", job_think.go). Since Dec 24 also what it
// did ("after 13 searches and 7 pages read", job_hands.go), and that it went round in circles (job_circles.go).
const JOB_DONE_RE = new RegExp("^(.+?): done by (.+?) in " + JOB_DUR + "(?: \\(([\\d,]+) tokens?(?: at ([\\d.]+) a second)?(?:, thinking ([a-z]+))?\\))?(?:, after (.+?))?(?:, saved as `([^`]+)` \\(([\\d,]+) lines?\\))?(, cut off at its length limit)?(?:, (stopped where it began to say the same things over again))?(?:; (.*))?$");
const JOB_RUN_RE = /^(.+?): (.+?) is working on it \((.+?) so far(?:, (?!thinking |[\d.]+ tokens a second)(.+?))?(?:, thinking ([a-z]+))?(?:, ([\d.]+) tokens a second)?\)(?:, to be saved as `([^`]+)`)?(?:; (.*))?$/;
const JOB_FAIL_RE = /^(.+?): not done: (.*)$/;
const JOB_WAIT_RE = /^(.+?): waiting for (.+)$/;
function jobLine(line) {
  const s = (line || "").replace(/ \(you've had its answer; ask for it by name to have it again\)$/, "");
  const given = s !== (line || "") ? { given: true } : {};
  const num = (x) => (x ? +x.replace(/,/g, "") : 0);
  let g;
  if ((g = s.match(JOB_DONE_RE))) return { name: g[1], state: "done", ...splitWho(g[2]), took: g[3], tokens: num(g[4]), speed: g[5] ? +g[5] : 0, think: g[6] || "", saved: g[8] || "", lines: num(g[9]), cut: !!g[10], note: [g[11], g[12]].filter(Boolean).join("; "), ...(g[7] ? { did: g[7] } : {}), ...given };
  if ((g = s.match(JOB_RUN_RE))) return { name: g[1], state: "running", ...splitWho(g[2]), took: g[3], think: g[5] || "", speed: g[6] ? +g[6] : 0, saveAs: g[7] || "", ...(g[8] ? { note: g[8] } : {}), ...(g[4] ? { did: g[4] } : {}) };
  if ((g = s.match(JOB_FAIL_RE))) return { name: g[1], state: "failed", why: g[2] };
  if ((g = s.match(JOB_WAIT_RE))) return { name: g[1], state: "waiting", why: g[2] };
  return null;
}

// jobResultLines reads a start_jobs or job_results answer: each job's line, and the answer
// that came back with it (in a fence after its line).
function jobResultLines(text) {
  const out = [], lines = (text || "").split("\n");
  for (let i = 0; i < lines.length; i++) {
    if (!lines[i].startsWith("- ")) continue;
    const j = jobLine(lines[i].slice(2));
    if (!j) continue;
    let k = i + 1;
    // What walking through its page came to (job_mend.go), what its answer has from memory (job_memory.go), then its
    // words beside the file.
    const walk = [];
    while (/^  \S/.test(lines[k] || "") && lines[k].trim() !== "It said beside the file:") {
      const l = lines[k++].slice(2);
      if (l.startsWith("From memory, in nothing it read: ")) j.memory = l.slice(33).replace(/ Check these, or leave them out\.$/, "");
      else walk.push(l);
    }
    if (walk.length) j.walk = walk.join("\n");
    if ((lines[k] || "").trim() === "It said beside the file:") k++;
    const f = (lines[k] || "").match(/^(`{3,})\s*$/);
    if (f) {
      const end = lines.indexOf(f[1], k + 1);
      if (end > k) { j.answer = lines.slice(k + 1, end).join("\n"); i = end; }
    }
    out.push(j);
  }
  return out;
}

// liveJobs reads the line under a reply while its jobs work ("Your other computers: a on FX2 · b ✓").
function liveJobs(line) {
  const out = new Map(), head = "Your other computers: ";
  if (!(line || "").startsWith(head)) return out;
  for (const w of line.slice(head.length).split(" · ")) {
    const i = w.lastIndexOf(" on ");
    if (w.endsWith(" ✓")) out.set(w.slice(0, -2), { state: "done" });
    else if (w.endsWith(" ✗")) out.set(w.slice(0, -2), { state: "failed" });
    else if (w.endsWith(" waiting")) out.set(w.slice(0, -8), { state: "waiting" });
    else if (i > 0) out.set(w.slice(0, i), { state: "running", device: w.slice(i + 4) });
  }
  return out;
}

// askAnswer is the answer in ask_computer's result ("…The answer from X (…):\n<answer>").
function askAnswer(text) {
  const i = (text || "").indexOf("The answer from ");
  if (i < 0) return "";
  const nl = text.indexOf(":\n", i);
  return nl < 0 ? "" : text.slice(nl + 2);
}

// askWho is who an ask_computer call went to, from its line ("Asked FX4's qwen4: …"); nobody, when the chat has
// no such tool ("Asked for a tool this chat doesn't have: ask_computer").
function askWho(c) {
  const who = (c.shown || "").match(/^Asked (?!for a tool )(.+?): /);
  const w = who ? who[1] : helperArgs(c).computer || "another computer", ap = w.indexOf("'s ");
  return { who: w, device: ap > 0 ? w.slice(0, ap) : w, model: ap > 0 ? w.slice(ap + 3) : "" };
}

// What came back from the other computers while a tool ran, at the end of its result (engineJobs.back).
const JOBS_BACK = "\n\nMeanwhile, back from the other computers:";
const splitBack = (result) => { const s = result || "", i = s.indexOf(JOBS_BACK); return i < 0 ? [s, ""] : [s.slice(0, i), s.slice(i)]; };

// helperRows is everything the reply handed to other computers: its jobs by name, in the order
// they were handed over, and its questions (ask_computer), each as it last stood.
function helperRows(m) {
  const jobs = new Map(), asks = [];
  for (const r of (m && m.rounds) || []) {
    for (const call of r.calls || []) {
      const [own, back] = splitBack(call.result), c = { ...call, result: own };
      for (const j of back ? jobResultLines(back) : []) { // what came back from the others with it, whichever tool it is
        const was = jobs.get(j.name) || { name: j.name, task: readerTask(j.name) };
        jobs.set(j.name, { ...was, ...j, answer: j.answer !== undefined ? j.answer : was.answer, task: was.task || "", saveAs: was.saveAs || j.saveAs || "" });
      }
      if (c.name === "check_site" || c.name === "check_page") { // given to a reader on another computer
        for (const j of jobResultLines(c.result || "")) if (readerTask(j.name) && !(jobs.get(j.name) || {}).state) jobs.set(j.name, { ...j, task: readerTask(j.name), asked: "", askedModel: "", saveAs: "" });
        continue;
      }
      if (!HELPER_TOOLS.includes(c.name)) continue;
      if (c.name === "ask_computer") {
        asks.push({ task: String(helperArgs(c).task || ""), ...askWho(c),
          secs: c.secs || 0, error: !!c.error, answer: askAnswer(c.result || ""), why: c.error ? c.result || "" : "", pending: !c.result });
        continue;
      }
      if (c.error) continue;
      const lines = jobResultLines(c.result || "");
      if (c.name === "start_jobs") {
        const asked = jobAsks(helperArgs(c).jobs);
        lines.forEach((j, i) => {
          const a = asked[i] || {};
          jobs.set(j.name, { ...j, task: String(a.task || a.text || ""), asked: a.computer || "", askedModel: a.model || "", saveAs: a.save_as || a.path || j.saveAs || "" });
        });
        continue;
      }
      for (const j of lines) {
        const was = jobs.get(j.name) || { name: j.name };
        jobs.set(j.name, { ...was, ...j, answer: j.answer !== undefined ? j.answer : was.answer, task: was.task || "", saveAs: was.saveAs || j.saveAs || "" });
      }
    }
  }
  // What was looked up for its page meanwhile (hydra_facts_reply.go), a list each, with a chat that has all of it.
  const facts = ((m && m.orchestra && m.orchestra.pieces) || []).filter((p) => p.chat).map((p) => ({ id: p.id, name: p.title || p.id, chat: p.chat, by: p.by || [], state: p.state, says: p.says || "", began: p.began || 0, secs: p.secs || 0, file: Object.keys(p.files || {})[0] || "" }));
  if (m && m.status !== "pending") { // the reply is over: a job its last word left working wasn't waited for
    for (const [name, j] of jobs) if (j.state === "running" || j.state === "waiting") jobs.set(name, { ...j, state: "ended" });
  }
  if (m && m.status === "pending") {
    for (const [name, l] of liveJobs(m._jobs)) {
      const was = jobs.get(name) || { name, task: readerTask(name) };
      if (was.state === "done" || was.state === "failed") continue; // its line in a round said more
      jobs.set(name, { ...was, state: l.state, device: l.device || was.device || "", doing: (m._doing || {})[name] || "", began: (m._began || {})[name] || 0 });
    }
    for (const a of m._asks || []) asks.push({ ...a, who: a.device, secs: 0, error: false, answer: "", why: "", pending: !a.over });
  }
  return { jobs: [...jobs.values()], asks, makers: (m && m.makers) || [], facts };
}

// withAsking is the questions a reply has open (_asks) with what's new of one of them: several go at the same time, each known by
// its number. One that's over says no more than that (withAsking in helper_now.go).
function withAsking(asks, a) {
  if (!a) return asks || [];
  const all = (asks || []).slice(), i = all.findIndex((x) => x.id === a.id);
  if (a.over) { if (i >= 0) all[i] = { ...all[i], doing: "", over: true }; return all; }
  all.splice(i < 0 ? all.length : i, 1, { id: a.id, device: a.on, model: a.model || "", task: a.task || "", doing: a.doing || "" });
  return all;
}

// rowHue is the color of a job's or a question's row: its helper's, "" for one no computer has yet.
const rowHue = (x) => (/^(a free computer|another computer)$/.test(x.device || "") ? "" : helperHue(x.device || x.asked, x.model || x.askedModel));
const factHelpers = (rows) => rows.facts.flatMap((f) => f.by).map((device) => ({ device }));
const rowHues = (rows) => [...new Set([...rows.jobs, ...rows.asks, ...rows.makers.map((k) => ({ device: k.on })), ...factHelpers(rows)].map(rowHue).filter(Boolean))];

const HELPER_STATE = { running: "working", done: "done", failed: "not done", waiting: "waiting", ended: "still working when the reply ended" };
// How a list that's looked up stands (factNow in hydra_facts.go): its row's kind, and the words for it. One that was still going when its reply
// broke off, and Chimera with it, was stopped as well.
const FACT_STATE = { planning: ["running", "getting ready"], working: ["running", "looking things up"], waiting: ["waiting", "waiting"], done: ["done", "done"], nothing: ["failed", "nothing found"], stopped: ["ended", "stopped"] };
const factState = (f, live) => { const s = FACT_STATE[f.state] || FACT_STATE.stopped; return live || s[0] === "done" || s[0] === "failed" ? s : FACT_STATE.stopped; };
// What one at work does at this moment (helper_now.go), as its row says it; its mark turns into an icon for it (marks.js).
const HELPER_DOING = { reading: "reading", thinking: "thinking", writing: "writing", drawing: "drawing", modeling: "making 3D", checking: "being checked", fixing: "fixing", searching: "looking things up", trying: "trying it out" };

// What a job is, in a line: its task's first sentence, said of the helper ("You are writing the lore page"
// reads "Writing the lore page"); its name when nothing says more.
function jobDoes(task, name) {
  let s = (String(task || "").split("\n").find((l) => l.trim()) || "").replace(/`|\*\*|^\s*#+\s*/g, "").trim();
  const first = s.match(/^.{12,}?[.!?](?=\s|$)/);
  if (first) s = first[0];
  s = s.replace(/^you(?: are|'re|\u2019re) /i, "").replace(/[.:;,]+$/, "").slice(0, 300);
  return s ? s[0].toUpperCase() + s.slice(1) : name;
}

// Who a helper is, for its row: its computer and its model. A cable pair's model runs on two computers
// (cable_pair.go), so both are named.
function helperWho(device, model) {
  const d = ((S && S.network && S.network.devices) || []).find((x) => x.name === device);
  const p = d && model && (d.pairs || []).find((q) => q.role === "host" && normModel(q.engine) === normModel(model));
  return p ? { icon: deviceIcon(d), who: [d.name, p.peer_name].sort((a, b) => a.localeCompare(b, "en", { numeric: true })).join(" + "), model: `${shortModel(p.model || model)}, joined by cable` }
    : { icon: deviceIcon(d), who: device || "", model: shortModel(model) };
}

// A row: who does it and what, and on the right how it's going and the one fact that says most (x.fact); all
// else about it shows when it's opened. While the reply is being written (x.live) each has its computer's mark,
// which moves and turns into an icon for what it's doing (marks.js); after, that stands still, as it ended.
function helperRowHTML(key, st, hue, w, x, answer) {
  const { name = "", words = "", fact = "", facts = "", task = "", does = "", why = "", walk = "", memory = "", live = false, doing = "", began = 0, run = "" } = x;
  let h = `<details class="helper st-${st}" data-helper="${esc(key)}"${hue ? ` style="${hueVars(hue)}"` : ""}><summary>${chi(w.icon, "hl-dev")}`
    + `<span class="hl-top"><b class="hl-who">${esc(w.who)}</b>${w.model ? `<span class="hl-model">${esc(w.model)}</span>` : ""}</span>`
    + `<span class="hl-state"${began ? ` data-began="${+began}" data-say="${esc(words)}"` : ""}>${esc(began ? helperClock(words, began) : words)}</span>`
    + markHTML(key, st, hue, doing, live, x.mark)
    + `<span class="hl-does">${esc(does || jobDoes(task, name || "A question"))}</span>`
    + (name || fact ? `<span class="hl-fact">${name ? `<span class="hl-name">${esc(name)}</span>` : ""}${name && fact ? " · " : ""}${toolLineHTML(fact)}</span>` : "") + "</summary>";
  if (facts) h += `<div class="hl-facts">${toolLineHTML(facts)}</div>`;
  if (run) h += `<div class="hl-facts"><button type="button" class="link small" data-lr-run="${esc(run)}">Open all of it, with the words each value was taken from</button></div>`; // (long-run.js opens it)
  if (task) h += `<div class="hl-label">The job</div><pre class="hl-task">${esc(task)}</pre>`;
  if (why) h += `<div class="hl-label">Why not</div><pre class="hl-why">${esc(why)}</pre>`;
  if (walk) h += `<div class="hl-label">Its page, walked through</div><pre class="hl-walk">${esc(walk)}</pre>`;
  if (memory) h += `<div class="hl-label">From memory, in nothing it read</div><pre class="hl-walk">${esc(memory)}</pre>`;
  if (answer) h += `<div class="hl-label">What it gave back</div><pre class="hl-answer">${esc(answer)}</pre>`;
  return h + "</details>";
}

function helpersHTML(m, rows = helperRows(m)) {
  const { jobs, asks, makers } = rows, live = m.status === "pending";
  const facts = rows.facts.map((f) => { const [st, words] = factState(f, live); return { ...f, st, words }; });
  const devs = [...new Set([...jobs.map((j) => j.device), ...asks.map((a) => a.device), ...makers.map((k) => k.on), ...facts.flatMap((f) => f.by)].filter((d) => d && !/^(a free computer|another computer)$/.test(d)))];
  const done = jobs.filter((j) => j.state === "done").length + asks.filter((a) => a.answer || a.over).length + facts.filter((f) => f.st === "done").length;
  const working = jobs.filter((j) => j.state === "running").length + asks.filter((a) => a.pending).length + facts.filter((f) => f.st === "running").length;
  const made = makers.reduce((n, k) => n + (k.made || []).length, 0), making = makers.filter((k) => live && k.doing).length;
  const failed = jobs.filter((j) => j.state === "failed").length + asks.filter((a) => a.error).length + facts.filter((f) => f.st === "failed").length;
  const waiting = jobs.filter((j) => j.state === "waiting").length + facts.filter((f) => f.st === "waiting").length;
  const parts = [];
  if (jobs.length) parts.push(plural(jobs.length, "job"));
  if (asks.length) parts.push(plural(asks.length, "question"));
  if (makers.length) parts.push("pictures and models");
  if (facts.length) parts.push(plural(facts.length, "list of facts", "lists of facts"));
  // Each computer's name in its color (the first of them, where it has two models at work).
  const hueOf = new Map();
  for (const x of [...jobs, ...asks, ...makers.map((k) => ({ device: k.on })), ...factHelpers(rows)]) if (x.device && !hueOf.has(x.device)) hueOf.set(x.device, rowHue(x));
  let sum = esc(listWords(parts)) + (devs.length ? ` on ${devs.map((d) => (hueOf.get(d) ? `<span class="hl-who" style="${hueVars(hueOf.get(d))}">${esc(d)}</span>` : esc(d))).join(", ")}` : "");
  const st = [];
  if (done) st.push(`${done} done`);
  if (made) st.push(`${made} made`);
  if (working + making) st.push(`${working + making} working`);
  if (waiting) st.push(`${waiting} waiting`);
  if (failed) st.push(`${failed} not done`);
  const ended = jobs.filter((j) => j.state === "ended").length;
  if (ended) st.push(`${ended} not waited for`);
  const stopped = facts.filter((f) => f.st === "ended").length;
  if (stopped) st.push(`${stopped} stopped`);
  if (st.length) sum += esc(" · " + st.join(", "));
  let h = `<div class="helpers-head">${chi("pool")}<b>Helpers</b><span class="helpers-sum">${sum}</span></div>`;
  for (const f of facts) { // what's looked up for its page: one computer or several for each list, the one that did most first
    const w = f.by.length ? { ...helperWho(f.by[0], ""), who: listWords(f.by) } : { icon: "hourglass-small", who: "Any computer", model: "" };
    const cut = f.st === "ended" && f.state !== "stopped"; // Chimera was closed in the middle of it: of what it was at only its rows are left
    const says = f.says === f.words || cut && !/ so far$/.test(f.says) ? "" : f.says, none = f.st === "failed";
    h += helperRowHTML("facts:" + f.id, f.st, rowHue({ device: f.by[0] }), w, { words: f.words + (f.secs >= 1 ? ` · ${fmtDur(f.secs)}` : ""), does: `Facts about the ${f.name}`, fact: none ? "" : says,
      facts: f.file && !none ? `In \`${f.file}\`, beside the page` : "", why: none ? says : "", live, doing: "searching", began: f.st === "running" ? f.began : 0, run: f.chat }, "");
  }
  for (const j of jobs) {
    // One no computer has yet: whom it's for, or that it waits for any of them.
    const taken = j.device && j.device !== "a free computer";
    const w = taken ? helperWho(j.device, j.model) : { icon: "hourglass-small", who: j.asked ? `For ${j.asked}` : "Any computer", model: j.askedModel || "" };
    let words = (live && j.state === "running" && HELPER_DOING[j.doing]) || (j.state === "ended" && !taken && "still waiting when the reply ended") || HELPER_STATE[j.state] || j.state || "";
    const began = live && j.state === "running" ? j.began || 0 : 0; // its clock goes on by itself (tickHelpers)
    if ((j.state === "done" || j.state === "running") && !began) words += j.took ? ` · ${j.took}` : "";
    const facts = [];
    if (j.tokens) facts.push(`${fmtNum(j.tokens)} tokens${j.speed ? ` at ${j.speed} a second` : ""}`);
    else if (j.state === "running" && j.speed) facts.push(`${j.speed} tokens a second`);
    if (j.think) facts.push(`thinking ${j.think}`);
    if (j.did) facts.push(j.state === "done" ? `after ${j.did}` : `${j.did} so far`);
    if (j.saved) facts.push(`saved as \`${j.saved}\`${j.lines ? ` (${plural(j.lines, "line")})` : ""}`);
    else if (j.saveAs && j.state !== "done") facts.push(`to be saved as \`${j.saveAs}\``);
    if (j.cut) facts.push("cut off at its length limit");
    if (j.note) facts.push(j.note);
    const fact = j.cut ? "cut off" : j.saved ? `\`${j.saved}\`` : j.did ? j.did : j.state === "running" && j.speed ? `${j.speed} tokens a second` : j.tokens ? `${fmtNum(j.tokens)} tokens` : "";
    h += helperRowHTML("job:" + j.name, j.state || "waiting", rowHue(j), w,
      { name: j.name, words, fact, facts: facts.join(" · "), task: j.task, why: j.state === "failed" || j.state === "waiting" ? j.why || "" : "", walk: j.walk || "", memory: j.memory || "", live, doing: j.doing, began }, j.answer || "");
  }
  for (const k of makers) { // a computer drawing or making in 3D for the reply's game (assets_make.go)
    // What it couldn't make is said too, with why: another computer made it then, or none did.
    const n = (k.made || []).length, not = k.not || [], busy = live && k.doing, wait = live && !k.doing && !k.over, none = !busy && !wait && !n && not.length > 0;
    const words = busy ? HELPER_DOING[k.doing] || "working" : wait ? "waiting" : `${none ? HELPER_STATE.failed : "done"}${k.secs >= 1 ? ` · ${fmtDur(k.secs)}` : ""}`;
    const facts = [busy || wait ? listWords(k.made || []) : "", not.length && !none ? `Couldn't make: ${listWords(not)}` : ""].filter(Boolean).join(" · ");
    h += helperRowHTML("maker:" + k.on, busy ? "running" : wait ? "waiting" : none ? "failed" : "done", rowHue({ device: k.on }), helperWho(k.on, ""),
      { words, fact: [n && `${n} made`, not.length && `${not.length} failed`].filter(Boolean).join(", "), does: busy ? k.what : wait ? "Waiting for the next one to make" : listWords(n ? k.made : not) || "Nothing", facts, why: not.length ? k.why || "" : "", live, doing: k.doing }, "");
  }
  asks.forEach((a, i) => {
    const st = a.pending ? "running" : a.error ? "failed" : "done";
    const words = (a.pending ? (live && HELPER_DOING[a.doing]) || "working" : a.error ? "no answer" : "answered") + (a.secs >= 1 ? ` · ${fmtDur(a.secs)}` : "");
    h += helperRowHTML("ask:" + i, st, rowHue(a), helperWho(a.device, a.model), { words, task: a.task, why: a.error ? a.why : "", live, doing: a.doing }, a.answer);
  });
  return h;
}

// fillHelpers draws the Helpers panel, keeping what was opened in it as it changes.
function fillHelpers(el, m) {
  const box = $(".helpers", el);
  if (!box) return;
  const rows = helperRows(m);
  const any = rows.jobs.length || rows.asks.length || rows.makers.length || rows.facts.length;
  box.hidden = !any;
  if (!any) { box.innerHTML = ""; box._key = ""; return; }
  const hues = rowHues(rows), key = JSON.stringify(rows) + "|" + m.status + "|" + hues.join();
  if (box._key === key) return;
  box._key = key;
  const open = new Set($$("details.helper[open]", box).map((d) => d.dataset.helper));
  box.innerHTML = helpersHTML(m, rows);
  for (const d of $$("details.helper", box)) if (open.has(d.dataset.helper)) d.open = true;
  playMarks();
  playHelperClocks();
}

// The clocks of helpers at work go on by themselves, once a second, while the chat can be seen.
const helperClock = (words, began) => {
  const s = Math.max(0, Math.floor((Date.now() - began) / 1000)), m = Math.floor(s / 60);
  return `${words} · ${s < 60 ? `${s} s` : m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${m % 60} min`}`;
};
let helperTimer = 0;
function tickHelpers() {
  const all = $$(".helpers .hl-state[data-began]");
  for (const el of all) setText(el, helperClock(el.dataset.say, +el.dataset.began));
  return all.length > 0 && !document.hidden && view === "chat";
}
function playHelperClocks() {
  if (!helperTimer && tickHelpers()) helperTimer = setInterval(() => { if (!tickHelpers()) { clearInterval(helperTimer); helperTimer = 0; } }, 1000);
}

// jobsLineHTML is the line under a reply while its jobs work, each job in its helper's color.
function jobsLineHTML(m) {
  const head = "Your other computers: ", line = m._jobs || "";
  if (!line.startsWith(head)) return esc(line);
  const hue = new Map(helperRows(m).jobs.map((j) => [j.name, rowHue(j)]));
  return esc(head) + line.slice(head.length).split(" · ").map((w) => {
    const h = hue.get([...liveJobs(head + w).keys()][0]), end = w.slice(-2);
    const words = end === " ✓" ? `${esc(w.slice(0, -2))} ${chi("check")}<span class="vh">done</span>` : end === " ✗" ? `${esc(w.slice(0, -2))} ${chi("close")}<span class="vh">not done</span>` : esc(w);
    return h ? `<span class="hl-who" style="${hueVars(h)}">${words}</span>` : words;
  }).join(" · ");
}

// setWho gives a reply the color of the computer that wrote it: its thinking is outlined in it
// (this computer's blue, unless another computer's model answered).
function setWho(el, m) {
  const hue = m.device && !m.local && !m.plugin ? helperHue(m.device, m.model) : "";
  const s = hue ? hueVars(hue) : "";
  if (el._who === s) return;
  el._who = s;
  el.style.setProperty("--h", hue ? mixHue(hue, 0) : "");
  el.style.setProperty("--ht", hue ? mixHue(hue, .3) : "");
}
// End of the Helpers panel.

// An engine's tool rounds before what it's writing now (engine_tools.go): each one's
// thinking and words, and its calls, each with what it gave back, folded. Rounds only
// ever get added, so the ones drawn stay as they are (opened or not).
function fillRounds(el, m) {
  const box = $(".rounds", el);
  if (!box) return;
  const rounds = m.rounds || [];
  if (box.children.length > rounds.length) box.innerHTML = "";
  for (let i = box.children.length; i < rounds.length; i++) box.insertAdjacentHTML("beforeend", roundHTML(rounds[i], m._session || chat.current || ""));
  box.hidden = !rounds.length;
}

// sid is the chat's: a call that showed an engine that sees a picture (look_at, check_page's
// screenshot) has it kept with the chat, shown in its fold, with an eye on its line.
function roundHTML(r, sid) {
  let h = '<div class="round">';
  if (r.thinking) {
    const secs = r.think_s || 0;
    h += `<details class="think"><summary><span class="think-title">${secs >= 1 ? `Thought for ${esc(fmtDur(secs))}` : "Thought"}</span>`
      + `<span class="think-time">about ${fmtNum(Math.round(r.thinking.length / 4))} tokens</span></summary><div class="think-body">${esc(r.thinking)}</div></details>`;
  }
  if ((r.text || "").trim()) h += `<div class="round-text">${md(r.text)}</div>`;
  if (r.pick_up) { // it filled its window while still thinking, summed up what it had worked out and went on (pickup.go)
    // Or it stopped after its thinking with nothing done, and was asked to carry on (pickup.go's carryOnMark).
    const said = String(r.pick_up).startsWith("[Chimera: your reply to this stopped after your thinking")
      ? "It stopped after its thinking, with no call and no answer, so Chimera asked it to carry on from there"
      : String(r.pick_up).startsWith("[Chimera: that was enough thinking for this step, and the person") ? "You asked for the answer, so it went on from what it had worked out" // think_enough.go
      : String(r.pick_up).startsWith("[Chimera: that was enough thinking for this step") ? "It had thought for long enough, so Chimera had it go on from what it had worked out"
      : String(r.pick_up).startsWith("[Chimera: your reply was empty") ? "Its reply came back empty, so Chimera asked it once more" // a model in Ollama with its tools (ollama_slips.go)
      : String(r.pick_up).startsWith("[Chimera: no more tools in this reply: it has written") ? "It had written as much as one reply can, so Chimera had it finish and answer" // engines.go's lastWordLine
      : String(r.pick_up).startsWith("[Chimera: no more tools in this reply: you've worked at it for two hours") ? "It had worked at it for two hours, so Chimera had it stop and answer" // ollama_goes_on.go
      : String(r.pick_up).startsWith("[Chimera: no more tools in this reply: your window filled up") ? "Its window filled up before it had answered, so Chimera had it finish with what it had" // ollama_goes_on.go
      : String(r.pick_up).startsWith("[Chimera: no more tools in this reply") ? "It was going in circles with its tools, so Chimera had it stop and answer"
      : String(r.pick_up).startsWith("[Chimera: your window was nearly full") ? "Its window was nearly full, so it wrote down what it needed before Chimera made room" // engine_notes.go
      : String(r.pick_up).startsWith("[Chimera: you can look") ? "It said it can't look, so Chimera told it that it can"
      : String(r.pick_up).startsWith("[Chimera: your last call couldn't be read") ? "Its call to one of its tools couldn't be read, so Chimera asked for it again"
      : String(r.pick_up).startsWith("[Chimera: your last call was cut off") ? "Its step was too long for its window and was cut off, so Chimera had it do that in parts" // ollama_goes_on.go
      : String(r.pick_up).startsWith("[Chimera: that isn't done yet") ? "It answered before doing it, so Chimera asked it to do it"
      : String(r.pick_up).startsWith("[Chimera: nothing was changed in ") ? "It said something was changed there, but nothing was, so Chimera had it answer again" // in an open program (programs_slips.go)
      : String(r.pick_up).startsWith("[Chimera: nothing was changed") ? "It said something was changed, but nothing was, so Chimera asked it to do it"
      : String(r.pick_up).startsWith("[Chimera: before the person gets this, your page was") ? "Chimera tried its page out, and had it mend what broke" // hydra_tried.go
      : String(r.pick_up).startsWith("[Chimera: before the person gets this, your change was") ? "Its change was tried out too, and taken back"
      : String(r.pick_up).startsWith("[Chimera: before the person gets this, go on with it") ? "It had used up the pictures or 3D models one message can have, so Chimera gave it as many again" // ollama_goes_on.go
      : String(r.pick_up).startsWith("[Chimera: before the person gets this, its facts were looked over") ? (r.pick_up.includes("The page doesn't load ") ? "Its page didn't take what your other computers had looked up, so Chimera had it put that right" : "All that your other computers had looked up was there by then, so Chimera had it go over its page with that") // hydra_facts_out.go
      : String(r.pick_up).startsWith("[Chimera: that reply ended before you heard what the other computers had looked up") ? "It ended before it heard what your other computers had looked up, so it hears that with your next message"
      : String(r.pick_up).startsWith("[Chimera: before the person gets this, Remus") ? "Remus went over it before you got it, and Romulus went on from what he found" // twins_tools.go
      : String(r.pick_up).startsWith("[Chimera: before the person gets this") ? "Its page broke when Chimera ran it, so Romulus went on to put that right"
      : "Its window filled while it was still thinking, so it summed up what it had worked out and went on from there";
    h += `<details class="tool-call pick-up"><summary>${CHI_COMPACT}<span class="tool-line">${said}</span></summary>`
      + `<pre class="tool-result">${esc(r.pick_up)}</pre></details>`;
  }
  if ((r.calls || []).length) {
    h += '<div class="tool-calls">';
    for (const c of r.calls) {
      const saw = c.picture && c.picture.sum && sid ? c.picture : null; // it was shown this one
      const p = saw || (c.seen && c.seen.sum && sid ? c.seen : null), u = p ? `/api/files/${encodeURIComponent(sid)}/${encodeURIComponent(p.sum)}` : ""; // or got words on it, since it doesn't see (programs_chat.go)
      // A call to do with helpers is outlined in their colors, one that only looked or waited in this computer's.
      const hues = HELPER_TOOLS.includes(c.name) || splitBack(c.result)[1] ? callHues(c) : null, many = hues && hues.length > 1;
      h += `<details class="tool-call${c.error ? " err" : ""}${hues ? ` helper-call${many ? " many" : ""}` : ""}"${hues ? ` style="${hueFrame(hues.length ? hues : [HERE_HUE])}"` : ""}><summary>${callIcon(c)}<span class="tool-line">${toolLineHTML(c.shown || c.name)}</span>`
        + (many ? `<span class="helpers-dots">${hues.map((x) => `<span class="helpers-dot" style="${hueVars(x)}"></span>`).join("")}</span>` : "")
        + (p ? `<span class="tool-seen" title="${esc(saw ? `It was shown a picture with this: ${p.w} × ${p.h}, about ${fmtNum(p.tokens)} tokens of its window` : "There's a picture with this. The model doesn't see pictures, so it got words on it")}">${EYE_ICON}</span>` : "")
        + `${c.secs >= 1 ? `<span class="tool-secs">${esc(fmtDur(c.secs))}</span>` : ""}</summary>`
        + (p ? `<a class="tool-pic" href="${esc(u)}" target="_blank" rel="noopener"><img src="${esc(u)}" alt="${saw ? "The picture it was shown" : "The picture that came with it"}" loading="lazy"></a>` : "")
        + `<pre class="tool-result">${esc(c.result || "")}</pre>${c.error ? noBrowser(c.result) : ""}</details>`;
    }
    h += "</div>";
  }
  return h + "</div>";
}

// The icon before a tool call's line: what kind of thing it did, or the kind of file it wrote or read.
const CALL_ICONS = { list_files: "folder-open", search_files: "search", look_at: "eye", edit_file: "edit", run_script: "terminal", check_page: "window", check_site: "window",
  read_skill: "wrench", make_assets: "model", asset_status: "hourglass", web_search: "globe", read_url: "link", ask_computer: "computer", start_jobs: "pool", job_results: "borrow",
  organize_files: "folder", convert_file: "refresh", run_command: "terminal", computer: "computer", download_file: "download", look_up: "globe", find_pictures: "image", change_surface: "model" };
function callIcon(c) {
  if (c.name !== "write_file" && c.name !== "read_file") return chi(CALL_ICONS[c.name] || (/(^|_)blender_/.test(c.name) ? "model" : "wrench"));
  let a = c.args;
  if (typeof a === "string") { try { a = JSON.parse(a); } catch { a = null; } } // an older chat's
  return fileIcon(String((a && a.path) || ""));
}

// A tool call's line for the page: its words, with `paths` as code.
function toolLineHTML(s) {
  return esc(s).replace(/`([^`]+)`/g, "<code>$1</code>");
}

function toolCalls(m) {
  return (m.rounds || []).reduce((n, r) => n + (r.calls || []).length, 0);
}

function fillAssistant(el, m) {
  if (m.long_run) { fillLongRun(el, m); return; } // a long run's card (long-run.js)
  const body = $(".body", el), meta = $(".meta", el), tools = $(".msg-tools", el);
  fillRun(el, m); // what it thought and did on its way, first: it looks at where you are in the chat
  setNote(el, [toolMade(m), m.note].filter(Boolean).join(" "));
  $(".note", el).classList.toggle("room", !!(m.left_out || m.compacted)); // it made room (engine_compact.go)
  setWho(el, m);
  fillHelpers(el, m); // what its other computers did for it
  fillThinking(el, m);
  fillPageCheck(el, m);
  fillTwins(el, m); // what Romulus and Remus did with it (twins.js)
  fillVMC(el, m); // the round of the visual memory it became
  fillEdits(el, m);
  fillAsk(el, m); // a question its model's tools have for you (ask.js)
  fillUndos(el, m); // what it did to your files, with Undo (files.js)
  const live = m.status === "pending";
  // Making room (engine_ladder.go) shows apart from thinking, reading and writing: lavender lines that
  // press together while the chat is compacted, or move apart while its window grows.
  const phase = live ? m._phase || "" : "";
  syncWriter(el, m, live && !phase && !(m.thinking && !(m.content || "").trim())); // not while the thinking box has its own
  syncRoomAnim(el, phase);
  syncAnswerNow(el, m); // ask.js
  syncSoFar(el, m);
  $(".meta", el).classList.toggle("room-phase", !!phase);
  const regen = $('[data-msg-act="regen"]', tools);
  if (m.status === "error") {
    if (!$(".code.editing", body)) { const held = afterWeb(el, m); body.innerHTML = (m.content ? md(m.content, { ...editable(el, m), held, pics: picOpts(m, false, m._session || chat.current) }) : "") + pagesHTML(m, held); watchPreviews(body); }
    meta.innerHTML = `<span class="err">${esc(m.error || "Something went wrong.")}</span>`;
    tools.hidden = false;
    $('[data-msg-act="copy"]', tools).hidden = !m.content;
    regen.hidden = !(lastAssistant(el) && !m.plugin && (chat.current || liveUnsaved(el)));
    $('[data-msg-act="bymodel"]', tools).hidden = !(lastAssistant(el) && canBeModels(el));
    syncChange(); // a reply that broke holds no page: Change it stays under the one before
    setSaveFiles(tools, m.content);
    fillRate(el, m);
    return;
  }
  // A finished reply is drawn once: its pages may be showing in frames that a redraw would reload.
  const key = drawnKey(m);
  if (!live && (el._drawn === key || $(".code.editing", body))) { fillMeta(meta, m); fillRate(el, m); return; }
  el._drawn = live ? "" : key;
  const held = !live && afterWeb(el, m); // its pages wait for a click (web_guard.go)
  const pics = picOpts(m, live, m._session || chat.current);
  let html = md(m.content, live ? { live, pics } : { ...editable(el, m), held, pics });
  if (live && !m.plugin && (m.content || !m.thinking)) {
    const caret = '<span class="caret"></span>';
    html = html.endsWith("</p>") ? html.slice(0, -4) + caret + "</p>" : html + caret;
  }
  if (live && m.plugin) {
    const pct = Math.round((m._fraction || 0) * 100);
    html += `<div class="plugin-progress"><span style="width:${pct}%"></span></div>`;
  }
  const kept = heldCode(body); // and when it's done, as you left it
  body.innerHTML = html + filesHTML(m) + pagesHTML(m, held);
  holdCode(body, kept);
  citeChips(el, body, m.content || "");
  fillDocsCited(el, m);
  if (live && (m._assets || m._jobs)) meta.innerHTML = esc(runnerLine(m)) + [m._assets && esc(m._assets), m._jobs && jobsLineHTML(m)].filter(Boolean).map((s) => `<span class="assets-line">${s}</span>`).join("");
  else if (live) meta.textContent = runnerLine(m); else fillMeta(meta, m);
  tools.hidden = live;
  $('[data-msg-act="copy"]', tools).hidden = !m.content;
  regen.hidden = live || !(lastAssistant(el) && !m.plugin && chat.current);
  $('[data-msg-act="bymodel"]', tools).hidden = !(lastAssistant(el) && canBeModels(el));
  syncChange();
  setSaveFiles(tools, live ? "" : m.content);
  planButton(el, m); // plans.js
  if (!live) { watchPreviews(body); watchModels(body); }
  fillRate(el, m);
}

const drawnKey = (m) => `${m.status}|${(m.content || "").length}|${(m.files || []).length}|${(m.pictures || []).map((p) => p.state[0] + (p.sum || "").slice(0, 8)).join("")}`;
// Whether this reply's pages wait for a click, and why: it, or a message before it, brought in the web, or a
// file from past the chat's folder.
function afterWeb(el, m) {
  let why = m ? (!ownPage(m) && readsWeb(m)) || m._held || "" : "";
  for (let p = el && el.previousElementSibling; p && why !== "web"; p = p.previousElementSibling) if (p._m) why = readsWeb(p._m) || why;
  return why || pageWaits(m, el); // or it may keep Chimera from answering (held.js)
}
// md()'s choices for a finished reply: Edit on its code, and the code the model wrote
// where you've changed it (a reply's place in the chat is how a change is saved).
const editable = (el, m) => (el.dataset.index === undefined || m.status === "pending" ? {} : { edit: true, original: m.as_written });

// ---------- long tasks (Hydra) ----------
const openSteps = new Set();

function phaseText(t, pending) {
  const steps = t.steps || [], pile = t.pile && pilePhase(t); // pile.js
  if (pile) return pile;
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

// What a task's checks found was of the script as Hydra left it.
const changedSince = (m) => (m.as_written ? " · you've changed its code since" : "");
// planPhase is what a task's card says beside its title: how it's going, and once it's over what it took.
function planPhase(m) {
  const t = m.task || {}, over = m.status !== "pending", tokens = t.tokens || m.tokens;
  if (!over && m._says) return m._says;
  const took = over ? (Date.parse(t.finished) - Date.parse(t.started)) / 1000 : 0;
  return phaseText(t, !over) + changedSince(m) + (took >= 1 ? ` · ${fmtDur(took)}` : "") + (over && tokens ? ` · ${fmtNum(tokens)} tokens in total` : "");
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
  // The computer that has it, in its color in this chat (helperHue).
  const at = (words, hue) => `<span class="hl-who" style="${hueVars(hue || HERE_HUE)}">${esc(words)}</span>`;
  const where = s.device ? (s.local ? `${at("Here")} with ${esc(s.model)}` : `${at(`On ${deviceLabel(s.device, s.owner)}`, helperHue(s.device, s.model))} with ${esc(s.model)}`) : "";
  if (s.status === "running") return `<span class="ssub">${where ? where + (s.too ? `, and ${at("here")} too, writing…` : ", writing…") : "Waiting for a free device…"}</span>`;
  if (s.status === "done") {
    const cut = t && (t.cut_steps || []).includes(s.id) ? ", cut off at its output limit" : "";
    return `<span class="ssub">${where}${s.tokens ? `, ${fmtNum(s.tokens)} tokens` : ""}${s.free ? ", free" : s.credits ? `, ${fmtCredits(s.credits)} credits` : ""}${cut}</span>`;
  }
  const deps = (s.depends_on || []).length ? `After step ${s.depends_on.map((d) => d.replace(/^s/, "")).join(" and ")}` : "Waiting";
  return `<span class="ssub">${esc(deps)}</span>`;
}

function fillTask(el, m) {
  const t = m.task || {}, plan = $(".plan", el), body = $(".body", el), meta = $(".meta", el);
  const pending = m.status === "pending", folded = runFolded(el, m); // done, all but its head is put away (fillRun)
  syncLive3d(el, pending);
  setNote(el, m.note);
  fillVMC(el, m); // the round of the visual memory it became
  const steps = t.steps || [];
  const led = { waiting: "off", running: "ice pulse", done: "ice", library: "ice", failed: "brick" };
  const key = (s) => `${m.task_id || t.started}:${s.id}`;
  const stepsHTML = t.pile ? "" : steps.map((s) => {
    const open = openSteps.has(key(s)) && s.output;
    const l = s.status === "failed" && s.error === "cancelled" ? "off" : led[s.status] || "off";
    return `<li><span class="led ${l}"></span><div><b>${esc(s.title)}</b>${stepSub(s, t)}</div>
      ${s.output ? `<button class="link small" data-step="${esc(key(s))}">${open ? "Hide" : "Show"}</button>` : "<span></span>"}
      ${open ? `<div class="sout">${md(s.output)}</div>` : ""}</li>`;
  }).join("");
  const phase = planPhase(m), bad = t.phase === "error";
  const foot = t.phase === "planning" || t.pile ? [] : [t.planner_model ? `Planned on ${deviceLabel(t.planner_device, t.planner_owner)} with ${t.planner_model}` : "",
    t.synth_model ? `combined on ${deviceLabel(t.synth_device, t.synth_owner)} with ${t.synth_model}` : "",
    t.mend_model && t.phase !== "mending" ? `repaired on ${deviceLabel(t.mend_device, t.mend_owner)} with ${t.mend_model}` : "",
    t.reviewer_model && t.phase !== "reviewing" ? `reviewed on ${deviceLabel(t.reviewer_device, t.reviewer_owner)} with ${t.reviewer_model}` : "",
    (t.refs || []).length ? `used ${plural(t.refs.length, "library entry", "library entries")} as references` : ""].filter(Boolean);
  plan.hidden = false;
  plan.classList.toggle("folded", folded);
  const head = `<span class="plan-title">${esc(t.title || "Long task")}</span><span class="plan-phase${bad ? " bad" : ""}">${esc(phase)}</span>`;
  if (folded) setHTML(plan, `<button type="button" class="plan-head" data-run aria-expanded="false"><i class="fold" aria-hidden="true"></i>${head}${FOLD_DO}</button>`);
  else setHTML(plan, `${pending ? `<div class="plan-head"><span class="led ice pulse"></span>${head}</div>` : `<button type="button" class="plan-head" data-run aria-expanded="true"><i class="fold" aria-hidden="true"></i>${head}${FOLD_DO}</button>`}
    ${t.summary ? `<p class="plan-summary">${esc(t.summary)}</p>` : ""}
    ${t.pile ? pileCard(t, key, pending) : steps.length ? `<ol class="steps">${stepsHTML}</ol>` : ""}
    ${checkLines(t)}
    ${vmcTaskLines(t)}
    ${t.note && !(m.note || "").includes(t.note) ? `<p class="plan-foot">${esc(t.note)}</p>` : ""}
    ${foot.length ? `<p class="plan-foot">${esc(foot.join(", ").replace(/^./, (c) => c.toUpperCase()))}.</p>` : ""}`);
  let html = md(m.content, pending ? {} : editable(el, m));
  if (pending && t.phase === "combining" && !t.pile) {
    const caret = '<span class="caret"></span>';
    html = html.endsWith("</p>") ? html.slice(0, -4) + caret + "</p>" : html + caret;
  }
  if (!$(".code.editing", body)) { const held = heldCode(body); body.innerHTML = html; holdCode(body, held); }
  if (m.status === "error") meta.innerHTML = `<span class="err">${esc(m.error || t.error || "The task didn't finish.")}</span>`;
  else if (pending) meta.textContent = "";
  else {
    const bits = [m.status === "cancelled" ? "Stopped early" : "", // its card says its tokens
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
  // A thumb up is saved as 5 stars (so what worked can still go to the library), a thumb down as 1.
  const thumb = (n, up) => `<button type="button" class="thumb${(up ? r >= 4 : r && r <= 2) ? " on" : ""}" data-star="${n}" aria-pressed="${up ? r >= 4 : !!r && r <= 2}" aria-label="${up ? "Good reply" : "Bad reply"}" title="${up ? "Good reply" : "Bad reply"}">${up ? THUMB_UP : THUMB_DOWN}</button>`;
  const stars = thumb(5, true) + thumb(1, false);
  let after = "";
  // A reply written Offline is only rated here (handleFeedback): nothing is asked for sharing, or said of it.
  const askNote = r >= 4 && !m.offline && !m.rating_sent && !m._noteDone && S && S.network.joined;
  if (m.offline) after = r ? `<span class="rdone" title="Written Offline: rating it sends nothing to your network">Kept on this computer</span>` : "";
  else if (m._rateMsg) after = `<span class="rdone">${esc(m._rateMsg)}</span>`;
  else if (m.rating_sent && m.plugin) after = `<span class="rdone">Counted toward the Head's rating</span>`;
  else if (m.rating_sent && r >= 4) after = `<span class="rdone">Shared with the library</span>`;
  else if (r) after = `<span class="rdone">Rated</span>`;
  let note = "";
  if (askNote) note = `<form class="rate-note" data-rate-note><input class="field" name="note" placeholder="${m.plugin ? "What worked well? The Head's owner sees it." : "What worked well? It helps the network reuse it."}" maxlength="2000"><button class="btn small" type="submit">Send</button><button class="btn small quiet" type="button" data-rate-skip>Skip</button></form>`;
  setHTML(box, `<div class="rate">${stars}${askNote ? "" : after}</div>${note}`);
}
const THUMB_UP = chi("thumbs-up");
const THUMB_DOWN = chi("thumbs-down");

async function rateMessage(el, n) {
  const m = el._m, idx = Number(el.dataset.index);
  if (!m || !chat.current) return;
  m.rating = n; m._rateMsg = ""; m._noteDone = false;
  fillRate(el, m);
  const f = $(".rate-note input", el);
  if (f) f.focus();
  try {
    const r = await api("POST", "/api/feedback", { session_id: chat.current, index: idx, rating: n, send: n <= 3 });
    if (r.offline) { m.offline = true; fillRate(el, m); }
    else if (n <= 3) { m.rating_sent = !!r.sent; m._rateMsg = "Thanks"; fillRate(el, m); }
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
    if (r && m) r.hidden = !(i === all.length - 1 && m.status !== "pending" && !m.plugin && !m.task && (!m.long_run || lrNothing(m)) && (chat.current || liveUnsaved(el)));
    const b = $('[data-msg-act="bymodel"]', el);
    if (b && m) setProp(b, "hidden", !(i === all.length - 1 && canBeModels(el)));
  });
  // A message with a run after it stays as it's written: the run and its steps would go with it (GenManager.Start). One whose
  // box was open by then keeps the box, with what's typed in it, and says why it can't be sent any more.
  let run = false;
  for (const el of $$("#messages > .msg").reverse()) {
    run = run || !!(el._m && el._m.long_run && !lrNothing(el._m));
    const b = $('[data-msg-act="edit"]', el), form = $(":scope > .edit-form", el);
    if (b) setProp(b, "hidden", run);
    if (form) { setProp($("[type=submit]", form), "disabled", run); setText($(".fine", form), run ? EDIT_NOT : EDIT_SAYS); }
  }
  syncChange();
}

// Edits to the page (page_edit.go). A change goes into the newest page of what the chat sends
// (newestPage of compactedMessages), as pageBlock reads a reply's page, so pageIn reads it the
// same way, with Go's line ends: a closed ``` block tagged html, htm or "html" and more, its
// fences indented three spaces or fewer, as md() counts spaces (not U+0085, and U+FEFF: pageBlock
// counts them so too), with a whole page in it and no edits; or, in a reply with no fence at all,
// a page written bare. Not a ~~~ block, nor ```html:index.html.
function mdLead(s) { // the spaces a line begins with (leadSpace); a scan, not a pattern, which slows on a long run of them
  let a = 0;
  while (a < s.length && /\s/.test(s[a])) a++;
  return a;
}
const EDIT_MARKS = /(?:^|\n)[ \t]*(?:<{5,}[ \t]*(?:FIND|AFTER)\b|>{5,}[ \t]*END\b)/i;
const WHOLE_PAGE = /<html|<!doctype html|<body/i;
// A whole page apart from edits in another form, what their markers enclose aside (pageApart): a
// ```html block of a <<<<<<< SEARCH edit to <body> isn't one.
const EDIT_OPEN = /^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*<{4,}[ \t]*[A-Za-z0-9]/, EDIT_CLOSE = /^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*>{4,}[ \t]*[A-Za-z0-9]/;
function pageApart(body) {
  const kept = [];
  let inEdit = false;
  for (const l of body.split("\n")) {
    if (!inEdit && EDIT_OPEN.test(l)) inEdit = true;
    else if (inEdit) inEdit = !EDIT_CLOSE.test(l);
    else kept.push(l);
  }
  return WHOLE_PAGE.test(kept.join("\n"));
}
function pageIn(content) {
  const text = content.replaceAll("\r\n", "\n");
  if (!/(?:^|\n)[\t\n\f\r ]{0,3}(?:```|~~~)/.test(text)) return /<!doctype html[\s\S]*?<\/html>/i.test(text) && !EDIT_MARKS.test(text);
  const lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i].trim();
    if (!l.startsWith("```") || mdLead(lines[i]) > 3) continue;
    const fence = /^`+/.exec(l)[0], lang = l.slice(fence.length).trim().toLowerCase();
    let j = i + 1;
    for (; j < lines.length; j++) { const t = lines[j].trim(); if (t.startsWith(fence) && /^`+$/.test(t) && mdLead(lines[j]) <= 3) break; }
    if (j >= lines.length) return false; // never closed: cut off in it
    const body = lines.slice(i + 1, j).join("\n");
    if ((lang === "html" || lang === "htm" || lang.startsWith("html ")) && WHOLE_PAGE.test(body) && !EDIT_MARKS.test(body) && pageApart(body)) return true;
    i = j;
  }
  return false;
}
// A reply's page, read once for each version of it: held, as the server reads it (a long task's
// and a Head's replies too); and shown, as the chat shows one (md(): a closed html or htm block,
// or a page written bare). A reply still being written, or that broke off, holds none.
function replyPage(m) {
  if (!m || !m.content || m.status === "pending" || m.status === "error") return { held: false, shown: false };
  if (m._pageFor !== m.content) {
    m._pageFor = m.content;
    m._page = { held: pageIn(m.content), shown: messageParts(m.content).some((p) => isCodePart(p) && p.closed && (p.bare || /^html?$/.test(p.lang)) && WHOLE_PAGE.test(p.code) && !EDIT_MARKS.test(p.code) && pageApart(p.code)) };
  }
  return m._page;
}
const holdsPage = (m) => replyPage(m).held, showsPage = (m) => replyPage(m).shown;
// Change it shows under the reply whose page a change goes into: the newest that holds one, of
// those the model is sent (not one a compaction sums up), when that's also the newest page the
// chat shows. A newer page in a block Chimera doesn't take for one (~~~html), or one summed up,
// leaves it out, as does one Chimera takes that the chat shows as words, or one an engine wrote
// into the chat's folder, which no reply holds: the change would go into another page than the
// newest you see. A long task's reply shows no tool but this one. With an engine picked there's
// none: a box left open hides, with what was typed, until another model is.
function syncChange() {
  if (typeof drawGoing === "function") drawGoing(); // under the newest reply too (going.js)
  const all = $$(".msg.assistant", $("#messages"));
  const busy = !!chat.busy || all.some((el) => el._m && el._m.status === "pending");
  let newest = null;
  for (let i = all.length - 1; i >= 0 && !busy; i--) {
    const el = all[i], held = !el.classList.contains("compacted") && holdsPage(el._m), shown = showsPage(el._m);
    if (el._m && pagesWritten(el._m).length) break; // newestPage stops there too
    if (held || shown) { if (held && shown) newest = el; break; }
  }
  const on = !!newest && !!chat.current && !engineFor(pickedModel().model); // an engine edits files itself
  for (const el of all) {
    const b = $('[data-msg-act="change"]', el);
    if (b) setProp(b, "hidden", !(on && el === newest));
    const f = $(".change-form", el);
    if (f && (el === newest || busy)) setProp(f, "hidden", !on || el !== newest); // it waits, hidden, while a reply is on its way
    else if (f) f.remove();
    if (el._m && el._m.task) {
      const t = $(".msg-tools", el);
      if (t) { setProp(t, "hidden", !(on && el === newest)); for (const x of t.children) if (x !== b) setProp(x, "hidden", true); }
    }
  }
}

// The reply whose page a change goes into, as the server reads it: the newest that holds one, of
// those the model is sent (newestPage), whether or not the chat shows it as a page.
function changeBase() {
  const all = $$(".msg.assistant", $("#messages"));
  for (let i = all.length - 1; i >= 0; i--) {
    const m = all[i]._m;
    if (m && m.status !== "pending" && pagesWritten(m).length) return null; // an engine's page, which no reply holds
    if (!all[i].classList.contains("compacted") && holdsPage(m)) return all[i];
  }
  return null;
}
// How Ask it to fix that's message ends under a reply. Under the page a change goes into, Chimera asks
// for edits to it ("Fix that."). Under another, the words ask for the whole page, as they did before
// edits (fixWholeAsk, skills_pick.go): the edits went into the newest page, and the page that broke
// stayed as it was.
function fixAsk(el) {
  return el === changeBase() ? "Fix that." : "Fix that and send the whole page again, as one HTML file.";
}

// What a message's line on the page asked for (page_edit.go): edits, for a change to the page; the
// whole page, when edits weren't used; or, typed after edits, the whole page if the reply changes it.
function editTold(m) {
  if (!m.edit_line || /^Don't write the page out again/.test(m.edit_line)) return "Sent as a change to the page: it answers with edits, which Chimera puts in";
  if (/^If you change the page/.test(m.edit_line)) return "Sent asking for the whole page if it changes the page";
  return "Sent asking for the whole page again";
}

// What's sent of a reply (asked: the line on the page its message went with): to a chat model, an
// edited reply goes as the model wrote it when its message asked for edits; to an engine, with tools
// or not, and otherwise, as the chat shows it (page_edit.go, engineHistory in chat.go).
function replySent(m, asked, engine) {
  return !engine && m.edits && /^Don't write the page out again/.test(asked || "") ? m.edits : m.content;
}
// The line on the page a message is sent with: an engine is sent any but the one asking for edits.
function editLineSent(m, engine) {
  return engine && /^Don't write the page out again/.test(m.edit_line || "") ? "" : m.edit_line || "";
}

// What a reply's edits were, under it: Chimera showed the whole page they made, and later
// turns send the model these as it wrote them. Or the edits that didn't fit the page.
function fillEdits(el, m) {
  const det = $(".edits-told", el);
  if (!det) return;
  const raw = m.edits || m.edits_failed || "";
  det.hidden = !raw || m.status === "pending";
  if (det.hidden || det._raw === raw) return;
  det._raw = raw;
  // every edit it wrote, also one Chimera couldn't read ("1. <<<<<<< FIND", SEARCH, "<<<<<<< HEAD"), which kept them all out
  // (page_edit.go); not words naming the form in a sentence
  const n = raw.split("\n").filter((l) => /^[ \t]*<{4,}[ \t]*\w/.test(l) || /<{5,}[ \t]*(?:FIND|AFTER|SEARCH)\b[^A-Za-z]*$/i.test(l)).length;
  $("summary", det).textContent = m.edits ? `What it wrote: ${plural(n, "edit")} to the page, which Chimera put in` : `Its ${plural(n, "edit")} that didn't fit the page`;
  $("pre", det).textContent = raw;
}

// Change it: one or two changes to the newest page, typed under it. The model is asked for
// edits to the page, not the whole page again (page_edit.go); edits that don't fit it end
// in the whole page. Words in the message box are never taken for this: it's this box only.
function changePage(el) {
  if (chat.busy || !chat.current || $(".change-form", el)) return;
  const form = document.createElement("form");
  form.className = "edit-form change-form";
  form.innerHTML = `<textarea class="field" rows="2" placeholder="What should it change? One or two things, like “make the stars green”."></textarea><div class="btn-row"><button class="btn small primary" type="submit">Change it</button><button class="btn small quiet" type="button" data-change-cancel>Cancel</button><span class="fine">It answers with edits to this page, not the whole page again. For a rename everywhere or a bigger change, write below as usual.</span></div>`;
  $(".reply-actions", el).before(form);
  const ta = $("textarea", form);
  ta.focus();
  const cancel = () => form.remove();
  $("[data-change-cancel]", form).addEventListener("click", cancel);
  ta.addEventListener("keydown", (e) => {
    if (e.key === "Escape") cancel();
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); form.requestSubmit(); }
  });
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    const text = ta.value.trim();
    if (!text || chat.busy || needsModel() || engineFor(pickedModel().model)) return; // an engine has no Change it: the box waits, hidden
    send({ text, edits: true, form }); // the box goes once the change is sent: one that can't go keeps what you typed
  });
}

const EMPTY_CHAT = `<div class="chat-empty"><div class="empty3d" aria-hidden="true"></div><h2 class="section-title">Start a chat</h2><p>Pick a model below and send a message: one of your computers' models, or this computer's own, like an engine that reads the files you attach. Session, on the right, shows what the chat holds: its context, folder, the files it's seen, your notes and what it can reach.</p></div>`;

// The empty chat's mark: it flies in the first time, then a glint passes now and then.
let intro3d = false;
function mountEmpty3d() {
  const el = $("#messages .empty3d");
  if (!el) return;
  if (!can3d) { el.remove(); return; }
  const p = mark3d(el, { base: L3D, state: null }, "chat");
  const idle = () => { if (el.isConnected) p.play("logo_glint_loop", { loop: true }); };
  if (intro3d) { idle(); return; }
  intro3d = true;
  p.play("logo_intro").then(idle);
}

// A small moving mark while a reply is on its way, by the status line or in the thinking box:
// the 3D clips (the user's pick, Nov 27) one after another, each played once, round and
// round: the plates rolling, the mark turning, the switch's connecting roll and its breathing.
// Where the browser plays no clips, the mark's three plates drawn flat (MARK2D), which go
// through four motions in turn (app.css, "the flat mark"). With reduced motion the player
// shows a still.
const THINK_CLIPS = ["logo_roll_loop", "logo_spin_loop", "sw_connecting_loop", "sw_draining_loop"];
const MARK2D = '<svg class="mark2d" viewBox="90 130 820 620" aria-hidden="true"><g class="m"><g class="p1"><use href="#tri-top"/></g><g class="p2"><use href="#tri-right"/></g><g class="p3"><use href="#tri-left"/></g></g></svg>';
function syncMark(s, on) {
  if (!s) return;
  if (on && !s._on) {
    s._on = true;
    if (!can3d) s.innerHTML = MARK2D;
    else {
      const p = mark3d(s, { base: L3D, state: null }, "chat"), my = (s._run = (s._run || 0) + 1);
      s._p = p;
      let i = 0;
      // The first clip starts at once (the reply may not be on the page yet); later ones only while it is.
      // With reduced motion each is a still, over at once: one after another they'd never let go of the page.
      const next = (first) => { if (s._run !== my || (!first && !s.isConnected)) return; const played = p.play(THINK_CLIPS[i++ % THINK_CLIPS.length]); if (!p.reduced) played.then(() => next(false)); };
      next(true);
    }
  }
  if (!on && s._on) {
    s._on = false; s._run = (s._run || 0) + 1;
    if (s._p) { s._p.destroy(); s._p = null; }
    s.innerHTML = "";
  }
  s.hidden = !on;
}
// Beside a long task's status line, while it goes on.
function syncLive3d(el, on) { syncMark($(".live3d", el), on); }
// Beside an ordinary reply's: the mark of the computer that writes it, in its colour in this chat, which turns into an icon
// for what it's doing (marks.js; the user's pick, Dec 28 2026). While it thinks, the thinking box has the metal one.
function syncWriter(el, m, on) {
  const s = $(".writer", el), cv = s && s.firstElementChild;
  if (!s) return;
  s.hidden = !on;
  if (!on) return;
  setAttr(cv, "data-doing", writerDoes(m));
  setAttr(cv, "data-hue", (m.device && !m.local && helperHue(m.device, m.plugin ? "" : m.model)) || HERE_HUE);
  playMarks();
}
// writerDoes is what the computer that writes a reply does at this moment, going by its status line. "": it waits for you.
const WRITER_DOES = [[/^(searching|finding|looking (up|for)|fetching|holding it to|seeing whether this needs)/i, "searching"], [/^(running|playing|opening|scrolling|letting|starting a hidden|step \d)/i, "trying"],
  [/^(having|drawing|making|laying)/i, "drawing"], [/^checking/i, "checking"], [/^thinking/i, "thinking"]];
function writerDoes(m) {
  if (m._ask) return "";
  if (m.plugin) return /3d|mesh|model|rig/i.test(m.plugin) ? "modeling" : "drawing";
  const says = String(m._runner || ""), at = WRITER_DOES.find(([re]) => re.test(says));
  return at ? at[1] : (m.content || "").trim() ? "writing" : "reading";
}
// ---------- compaction, in 8-bit (the user's ask, Dec 17 2026) ----------
// ChimeraLink's language in the compaction's purple: 16-px pixel icons (.chi, crisp edges on a 16 × 16
// grid) and lights of 2-px blocks a pixel apart that step a whole block at a time (its .chi-led and mark).
const CHI_COMPACT = chi("defrag", "chi-compact");
const CHI_CLOSE = chi("close");
// roomAnim is the making-room mark (pixels.css's .px.defrag): the chat's blocks are read one after another
// while it's compacted, and come back while its window grows (.grow plays the same frames backwards).
const roomAnim = () => '<i class="px defrag"></i>';
// syncRoomAnim shows the making-room mark for a status's phase ("" hides it).
function syncRoomAnim(el, phase) {
  const s = $(".room-anim", el);
  if (!s) return;
  if (s._phase !== phase) {
    s._phase = phase;
    s.className = `room-anim ${phase === "growing" ? "grow" : "squeeze"}`;
    s.innerHTML = phase ? roomAnim() : "";
    s.title = phase === "growing" ? "Growing the window" : phase ? "Compacting the chat" : "";
  }
  s.hidden = !phase;
}

function renderMessages(sess) {
  const box = $("#messages");
  live.shown = sess ? sess.id : "";
  box.innerHTML = "";
  tendMarks(); // the clips of what was there are let go of
  chat.count = sess ? sess.messages.length : 0;
  if (!sess || !sess.messages.length) { box.innerHTML = EMPTY_CHAT; mountEmpty3d(); renderChatHead(); return; }
  markLaterPages(sess.messages);
  markHeldPages(sess.messages);
  sess.messages.forEach((m, i) => { m._session = sess.id; box.appendChild(messageEl(m, i)); });
  drawCompacted(sess);
  liveCited(box); // its citations: a reply is drawn before it's beside the message it answers
  syncRegen();
  hydraBusy();
  renderChatHead();
  box.scrollTop = box.scrollHeight;
  lrOpens(box); // what came of a run is in sight (long-run.js)
}

// drawCompacted marks a compacted chat: what the model gets as a summary is dimmed, and a line marks
// where it ends. Drawn with the chat, and at once when a reply's chat is compacted (engine_ladder.go).
function drawCompacted(sess) {
  const box = $("#messages");
  $$(".compact-mark", box).forEach((x) => x.remove());
  $$(".msg.compacted", box).forEach((x) => x.classList.remove("compacted"));
  const c = sess && sess.compact;
  if (!c || c.upto < 2) return;
  const at = $(`.msg[data-index="${c.upto}"]`, box); // none yet when all there is goes as the summary: its line is the last
  $$(".msg", box).forEach((el) => { const i = Number(el.dataset.index); if (i >= 1 && i < c.upto) el.classList.add("compacted"); });
  const mark = document.createElement("div");
  mark.className = "compact-mark";
  mark.title = `To make room, the model gets ${spanWords(1, c.upto)} above as one summary by ${c.model}. They're all still here.`;
  const sizes = c.before && c.after ? ` · ${ctxNum(c.before)} → ${ctxNum(c.after)} tokens` : "";
  mark.innerHTML = `<span class="cm-dots"></span><span class="cm-chip">${CHI_COMPACT}<span class="cm-text"><b>Summed up</b> ${spanWords(1, c.upto)} above${sizes} · ${esc(c.model)}</span><span class="cm-acts"><button type="button" class="link small" data-compact="show">Show the summary</button><button type="button" class="link small" data-compact="undo">Undo</button></span></span><span class="cm-dots"></span>`;
  box.insertBefore(mark, at);
}

// A reply being written is drawn again at most once a frame, and less often when a draw
// takes long (a long reply, its code colored): it waits three times as long as the last
// draw took, so drawing takes at most a quarter of the page's time. 1,500 lines of colored
// code take about 25 ms to draw on the Studio, so they're drawn about ten times a second.
// While another view shows it isn't drawn: once as the chat is opened again (paintLate), and when it's done.
const paintLate = new Set();
function painter(el, m, fill) {
  let raf = 0, timer = 0, quiet = 0;
  const box = $("#messages");
  const draw = (back) => {
    raf = 0;
    if (view !== "chat" && m.status === "pending") { paintLate.add(draw); return; }
    paintLate.delete(draw);
    if (back === true && !el.isConnected) return; // another chat was opened meanwhile
    const t0 = performance.now();
    const near = () => box.scrollHeight - box.scrollTop - box.clientHeight < 120;
    let nearBottom = near();
    fill(el, m);
    if (back === true) nearBottom = near(); // you find the chat where you left it
    const h = box.scrollHeight; // lays the page out now, so the time below counts it
    if (nearBottom) box.scrollTop = h;
    else $("#to-bottom").hidden = false;
    const took = performance.now() - t0;
    quiet = took > 4 ? performance.now() + Math.min(1000, took * 3) : 0;
  };
  return () => {
    if (raf || timer) return;
    const wait = quiet - performance.now();
    if (wait > 0) timer = setTimeout(() => { timer = 0; raf = requestAnimationFrame(draw); }, wait);
    else raf = requestAnimationFrame(draw);
  };
}
// A reply's blocks are drawn anew while it's written: one you opened (Show all) or
// scrolled stays as you left it, and one scrolled to its end follows the newest lines.
function heldCode(body) {
  return $$(".code", body).map((b) => {
    const pre = $(":scope > pre", b);
    if (!pre) return null;
    const end = pre.scrollTop > 0 && pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 8;
    return { n: b.dataset.code, open: b.classList.contains("open"), top: pre.scrollTop, left: pre.scrollLeft, end };
  }).filter((h) => h && (h.open || h.top || h.left));
}
function holdCode(body, held) {
  for (const h of held) {
    const b = $(`.code[data-code="${h.n}"]`, body), pre = b && $(":scope > pre", b);
    if (!pre) continue;
    if (h.open) { b.classList.add("open"); const more = $(":scope > .code-more", b); if (more) more.textContent = "Show less"; }
    pre.scrollTop = h.end ? pre.scrollHeight : h.top;
    pre.scrollLeft = h.left;
  }
}

// How a program tried a page out, with Hydra on (hydra_tried.go), in one line.
function triedWords(t) {
  const mended = [...new Set(t.mended)], broke = [...new Set(t.broke)], used = t.used ? `: ${plural(t.used, "button or field", "buttons and fields")}` : "";
  if (!mended.length && !broke.length) return t.bare ? "Opened at two sizes, and nothing broke. There was nothing on it to press or fill in." : `Tried out at two sizes${used}, nothing broke.`;
  let s = `Tried out at two sizes${used}.`;
  if (mended.length) s += ` ${plural(mended.length, "thing")} broke and ${mended.length === 1 ? "is" : "are"} mended: ${listWords(mended)}.`;
  if (broke.length) s += ` ${mended.length ? `${broke.length} more` : plural(broke.length, "thing")} broke: ${listWords(broke)}.`;
  if (t.back) return `${s} Its mend was taken back, since with it ${t.back}. So the page is as it was${mended.length ? " before that" : ""}.`;
  return t.not ? `${s} That isn't mended: ${t.not}.` : s;
}

// How the play of the page in a reply went (page_play.go): under the reply, with Ask it to
// fix that when it broke.
function fillPageCheck(el, m) {
  const box = $(".page-told", el), pc = m.page_check;
  if (!box) return;
  box.hidden = !pc;
  if (!pc) return;
  const key = JSON.stringify(pc) + (m.as_written ? "|changed" : "");
  if (box._key === key) return;
  box._key = key;
  const secs = pc.secs ? ` (${pc.secs.toFixed(0)} s)` : "", tried = pc.tried, fix = '<button type="button" class="btn small" data-msg-act="fixpage">Ask it to fix that</button>';
  if (tried) { // what it found stands last among the problems; the play may have met more, or something may look off
    const rest = (pc.problems || []).slice(0, Math.max(0, (pc.problems || []).length - (tried.broke || []).length)), more = [...rest, ...(pc.hints || [])];
    box.className = `page-told ${pc.ok ? "ok" : "bad"}`;
    box.innerHTML = `<span class="led ${pc.ok ? "ice" : "brick"}"></span><span>${esc(triedWords(tried))}${rest.length ? " But when it was played for a few seconds, something did:" : ""}${more.length ? `<span class="pt-more">${more.map((p) => `<span>${esc(p)}</span>`).join("")}</span>` : ""}${pc.ok && !more.length ? "" : fix}</span>`;
  } else if (pc.why) {
    box.className = "page-told off";
    box.innerHTML = `<span class="led off"></span><span>Chimera couldn't play the page it wrote: ${esc(pc.why)}.${noBrowser(pc.why)}</span>`;
  } else if (pc.ok) {
    box.className = "page-told ok";
    box.innerHTML = `<span class="led ice"></span><span>Chimera played the page it wrote in a hidden Chrome${secs}: it ran with no errors${(pc.hints || []).length ? `, but one thing looks off: ${esc(pc.hints[0])}` : "."}<span class="pt-what">${esc(pc.played || "")}</span>${(pc.hints || []).length ? `<button type="button" class="btn small" data-msg-act="fixpage">Ask it to fix that</button>` : ""}</span>`;
  } else {
    const probs = [...(pc.problems || []), ...(pc.hints || [])];
    box.className = "page-told bad";
    box.innerHTML = `<span class="led brick"></span><span>Chimera played the page it wrote in a hidden Chrome${secs}, and it broke: ${esc(probs[0] || "")}${probs.length > 1 ? `<span class="pt-more">${probs.slice(1).map((p) => `<span>${esc(p)}</span>`).join("")}</span>` : ""}<span class="pt-what">${esc(pc.played || "")}</span><button type="button" class="btn small" data-msg-act="fixpage">Ask it to fix that</button></span>`;
  }
  if (pc.held && (pc.kept || []).length) {
    const told = box.lastElementChild, btn = $(".btn", told), was = `<span class="pt-what" title="${esc(heldTip(pc.held_for))}">${heldBy(pc.held_for).replace("this", "This")}, so it was played reaching only its folder and code libraries: kept from ${esc(listWords(pc.kept))}.</span>`;
    if (btn) btn.insertAdjacentHTML("beforebegin", was); else told.insertAdjacentHTML("beforeend", was);
  }
  if (m.as_written) {
    const told = box.lastElementChild, btn = $('[data-msg-act="fixpage"]', told), was = `<span class="pt-what">That was before you changed its code.</span>`;
    if (btn) btn.insertAdjacentHTML("beforebegin", was); else told.insertAdjacentHTML("beforeend", was);
  }
}

// A reply being written live.
function liveMessage(el) {
  const m = el._m || { role: "assistant", content: "", thinking: "", status: "pending" };
  el._m = m;
  m.content = m.content || ""; m.thinking = m.thinking || ""; m.status = "pending";
  const schedule = painter(el, m, fillAssistant);
  return {
    on(ev) {
      if (ev.type === "done" && ev.hydra) { m._became = true; return; } // all your computers do it: the chat has a run in its place (hydraTook)
      switch (ev.type) {
        case "started":
          chat.busy = { kind: "gen", id: ev.gen_id };
          m.gen_id = ev.gen_id;
          if (!chat.current) {
            chat.current = live.shown = ev.session_id; chat.folder = ""; chat.group = "";
            chipsGoTo(ev.session_id);
            if (chat.vmcWanted) { chat.vmcPendingFor = ev.session_id; chat.vmcWanted = false; } // its visual memory goes on once this reply ends
          }
          m._session = ev.session_id; m.content = ""; m.thinking = "";
          if (ev.undos) m.undos = ev.undos; // what the reply it's written in place of did to your files (files.js)
          break;
        case "note": m.note = ev.reason; break;
        case "queued": m._runner = m.plugin ? "Waiting for a computer with that Head…" : "Waiting for a free device…"; break;
        case "plugin": m.plugin = ev.plugin; m.model = ev.model; m._runner = `Using ${ev.model}…`; break;
        case "assigned":
          m.device = ev.device_name; m.owner = ev.owner; m.model = ev.model; m.local = ev.local;
          if (m._gaveUp) { m.note = `Moved to another device: ${m._gaveUp}`; m._gaveUp = ""; }
          if (m.plugin) m._runner = ev.local ? `Running ${ev.model} here…` : `Running ${ev.model} on ${deviceLabel(ev.device_name, ev.owner)}…`;
          else m._runner = ev.local ? `Writing here with ${ev.model}…` : `Writing on ${deviceLabel(ev.device_name, ev.owner)} with ${ev.model}…`;
          break;
        case "status": {
          if (ev.ask) break; // for a page that can't show the question (permit.go)
          m._fraction = ev.fraction || 0;
          m._phase = ev.phase || ""; // making room (engine_ladder.go): compacting or growing
          m._canAnswer = !!ev.can_answer; // it thinks, and Answer now would end that (think_enough.go)
          const where = m.device && m.plugin ? (m.local ? "Here" : `On ${deviceLabel(m.device, m.owner)}`) : "";
          m._runner = `${where ? where + ": " : ""}${ev.reason || "Working"}${ev.fraction ? ` (${Math.round(ev.fraction * 100)}%)` : ""}`;
          break;
        }
        case "file": if (ev.file) m.files = (m.files || []).concat([ev.file]); break;
        case "assets": // how the models an engine asked for are coming along, beside what it writes
          m._assets = ev.reason ? `${ev.reason}${ev.fraction ? ` (${Math.round(ev.fraction * 100)}%)` : ""}` : "";
          break;
        case "jobs": m._jobs = ev.reason || ""; m._doing = ev.doing || {}; m._began = ev.began || {}; break; // the jobs an engine handed to your other computers, and what each does now
        case "makers": m.makers = ev.makers || []; break; // your other computers at a game's pictures and models
        case "orchestra": m.orchestra = ev.orchestra || null; break; // the pieces it's having made first (orchestra_chat.go)
        case "ask": m._ask = ev.ask || null; break; // a tool asks you before it goes past the chat's folder (permit.go)
        case "asking": m._asks = withAsking(m._asks, ev.asking); break; // whom ask_computer has answering, till its round says what came back
        case "folder": // its write_file made the chat a folder: the head and Session show it
          if (ev.reason && (m._session || chat.current) === chat.current) { chat.folder = ev.reason; renderChatHead(); }
          liveList();
          break;
        case "attached": {
          // The message's files got their turntables and descriptions: show them.
          const u = el.previousElementSibling;
          if (u && u._m && u._m.role === "user" && (m._session || chat.current)) refreshAttached(m._session || chat.current, Number(u.dataset.index), u);
          break;
        }
        case "delta":
          if (ev.think_at) m._thinkStart = Date.parse(ev.think_at); // a replay: thinking began before this window opened the chat
          else if (ev.thinking && !m._thinkStart) m._thinkStart = Date.now();
          if (ev.think_s) m.think_s = ev.think_s; // and how long it took, when its answer had begun by then
          m.content += ev.content || ""; m.thinking += ev.thinking || "";
          if (ev.content && m._runner && /Thinking|Reading/.test(m._runner)) m._runner = m.local ? `Writing here with ${m.model}…` : /^Thinking/.test(m._runner) && m.model ? `Writing on ${deviceLabel(m.device, m.owner)} with ${m.model}…` : m._runner;
          break;
        case "replay":
          m.content = ev.content || ""; m.thinking = ev.thinking || ""; m.edits = ev.edits || ""; m.edits_failed = ev.edits_failed || "";
          if (!m.content && !m.thinking) { m._thinkStart = 0; m._answerAt = 0; m.think_s = 0; } // it's written anew, its thinking too
          break;
        case "round": { // an engine's tool calls ran: what it wrote before them goes with them
          if (ev.round) m.rounds = (m.rounds || []).concat([ev.round]);
          m._asks = [];
          m.content = ""; m.thinking = ""; m._thinkStart = 0; m._answerAt = 0; m.think_s = 0;
          const det = ownThink(el); if (det) { det._mine = undefined; $(".think-body", det)._len = -1; }
          break;
        }
        case "rounds": m.rounds = ev.rounds || []; break;
        case "page_check": m.page_check = ev.page_check || null; break;
        case "twins": m.twins = ev.twins || null; break; // whose turn it is, and what was found (twins.js)
        case "pictures": m.pictures = ev.pictures || []; break; // what's been found for the pictures it asked for
        case "vmc": vmcEvent(el, m, ev); break; // the round of the visual memory its work became (vmc_chat.go)
        case "requeued": // another computer is to do it, or (device) the one that has it from its start again
          m.content = ""; m.thinking = ""; m._thinkStart = 0; m._answerAt = 0; m.think_s = 0;
          if (!ev.device) { m._gaveUp = ev.reason; m._runner = `${String(ev.reason).replace(/\.$/, "")}. Finding another device…`; }
          break;
        case "done": case "cancelled":
          m.status = ev.type === "cancelled" ? "cancelled" : ""; m._phase = "";
          Object.assign(m, { tokens: ev.tokens, tok_s: ev.tok_s, credits: ev.credits, free: ev.free, think_s: ev.think_s, cut: ev.done_reason === "length",
            left_out: ev.left_out, compacted: ev.compacted, prompt_tokens: ev.prompt_tokens || m.prompt_tokens });
          if (ev.local) m.local = true;
          if (ev.hydra_why) m.hydra = ev.hydra_why; // one computer did it, with Hydra on
          // Chimera's message and the next reply follow it, or the chat's middle was summed up for it
          // (engine_ladder.go): the chat is drawn again, with the summed-up part marked.
          if ((ev.next || ev.compacted) && el.isConnected) {
            const sid = chat.current;
            setTimeout(() => { if (sid && chat.current === sid && el.isConnected) syncOpenChat(sid); }, 250);
          }
          break;
        case "error": m.status = "error"; m.error = ev.error; break;
        case "compacted": { // the chat's middle was just summed up for this reply: marked at once
          m._phase = ""; m.compacted = true;
          const sid = m._session || chat.current;
          if (ev.compaction && chat.sess && chat.sess.id === sid && chat.current === sid) {
            chat.sess.compact = ev.compaction;
            drawCompacted(chat.sess);
            if (S) renderContext(engineFor($("#sel-model").value));
          }
          break;
        }
      }
      schedule();
      if (ev.type === "done" || ev.type === "cancelled" || ev.type === "error") { requestAnimationFrame(syncRegen); vmcReplyEnded(el, m, ev.type); }
      if (/^(started|assigned|round|rounds|attached|done|cancelled|error)$/.test(ev.type)) railSoon(); // what it read, and who wrote it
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
        case "started": chat.busy = { kind: "task", id: ev.task_id }; m.task_id = ev.task_id; if (!chat.current) { chat.current = live.shown = ev.session_id; chipsGoTo(ev.session_id); } m.content = ""; break;
        case "task": m.task = ev.task; m._says = ""; break;
        case "status": if (!ev.ask) m._says = ev.reason || ""; break; // what it waits for, or that another window follows it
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
  if (!skills.loaded) loadSkills().then(composeCalls); // the names / calls
  await loadSessions();
  for (let ms = 250; !live.listGot; ms = Math.min(2 * ms, 4000)) { // it couldn't be had: your chat opens from it, so it's asked for till it's here
    await new Promise((r) => setTimeout(r, ms));
    if (view !== "chat") return; // back on this page, it's looked for again
    if (!live.listGot) await loadSessions();
  }
  await live.given; // what the page before this one left (live.js)
  await liveNetwork();
  const unsent = !chat.current && $$("#messages > .msg.user").some(liveUnsaved); // a new chat's first message that couldn't be sent stays
  if (!chat.current && !unsent && chat.sessions[0] && !chat.fresh) await openSession(liveChatBefore() || chat.sessions[0].id);
  else if (!chat.current && !unsent) { renderMessages(null); }
  $("#prompt").focus();
  liveBackIn();
}

// ---------- calling a style or a skill with /name (skills_command.go) ----------
// Typing / opens a menu of both; what the message calls shows as chips under it. The
// server reads the same /names (anywhere as a word of its own, outside code).
const slash = { open: false, items: [], pick: 0, q: null, dismissed: -1 };
const styleName = (n) => (skills.list.find((s) => s.name === n) || {}).title || n.charAt(0).toUpperCase() + n.slice(1);
const swatchHTML = (colors) => ((colors || []).length ? `<span class="cmd-sw" aria-hidden="true">${colors.slice(0, 3).map((c) => `<i style="background:${esc(c)}"></i>`).join("")}</span>` : "");
const commandList = () => skills.list.filter((s) => !s.problem).map((s) => ({ name: s.name, style: !!s.style, adds: !!s.adds, title: s.title || "", colors: s.colors || [],
  about: s.about || String(s.description || "").split(/\.(?:\s|$)/)[0], keywords: s.keywords || [], off: !!s.off, failed: !!(s.check && s.check.status === "failed") }))
  .sort((a, b) => b.style - a.style || a.name.localeCompare(b.name));

// What a message calls, in order, once each: the same reading as commandSpans in Go.
const outsideCode = (text) => String(text || "").replace(/```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$)|`[^`\n]*`/g, (m) => " ".repeat(m.length));
function callsIn(text) {
  const plain = outsideCode(text);
  const known = new Map(commandList().map((c) => [c.name, c])), out = [];
  for (const m of plain.matchAll(/(?:^|\s)\/([A-Za-z0-9][A-Za-z0-9._-]*)/g)) {
    const name = m[1].replace(/\.+$/, ""), end = m.index + m[0].length - (m[1].length - name.length);
    if (end < plain.length && !/[\s.,;:!?)\]}"']/.test(plain[end])) continue; // a path, like /signal/x
    const c = known.get(name.toLowerCase());
    if (c && !out.includes(c)) out.push(c);
  }
  return out;
}
const draftCalls = () => callsIn($("#prompt").value);

// The /name being typed at the cursor: "/" at the start or after a space.
function slashAt() {
  const ta = $("#prompt");
  if (ta.selectionStart !== ta.selectionEnd || document.activeElement !== ta) return null;
  const before = ta.value.slice(0, ta.selectionStart), m = /(?:^|\s)\/([A-Za-z0-9._-]*)$/.exec(before);
  if (!m || /^[A-Za-z0-9._-]/.test(ta.value.slice(ta.selectionStart))) return null;
  return { from: before.length - m[1].length - 1, to: ta.selectionStart, q: m[1].toLowerCase() };
}
function slashRank(c, q) {
  if (!q || c.name === q) return 0;
  if (c.name.startsWith(q)) return 1;
  if (c.name.split("-").some((w) => w.startsWith(q)) || c.title.toLowerCase().startsWith(q)) return 2;
  if (c.keywords.some((k) => k.startsWith(q))) return 3;
  return c.name.includes(q) || c.keywords.some((k) => k.includes(q)) ? 4 : -1;
}
function closeSlash() { slash.open = false; slash.q = null; $("#slash-menu").hidden = true; }
function renderSlash() {
  const at = slashAt();
  if (!at) { slash.dismissed = -1; closeSlash(); return; }
  if (slash.dismissed === at.from) return;
  if (!skills.loaded) { loadSkills().then(composeCalls); return; }
  if (!slash.open) { slash.open = true; loadSkills().then(() => slash.open && renderSlash()); } // what's changed since
  if (slash.q !== at.q) { slash.pick = 0; slash.q = at.q; }
  slash.items = commandList().map((c) => [slashRank(c, at.q), c]).filter(([r]) => r >= 0)
    .sort((a, b) => a[0] - b[0] || b[1].style - a[1].style || a[1].name.localeCompare(b[1].name)).map(([, c]) => c);
  if (!slash.items.length && at.from > 0) { closeSlash(); return; } // a path, or a slash in passing
  slash.pick = Math.max(0, Math.min(slash.pick, slash.items.length - 1));
  drawSlash();
}
function drawSlash() {
  const menu = $("#slash-menu");
  let html = "", last = null;
  slash.items.forEach((c, i) => {
    if (!slash.q && c.style !== last) html += `<div class="sl-head">${(last = c.style) ? "Styles: the look of what you make" : "Skills: a tested starting point"}</div>`;
    html += `<button type="button" role="option" class="sl-item" data-cmd="${esc(c.name)}" aria-selected="${i === slash.pick}">${c.style ? swatchHTML(c.colors) : `<span class="sl-ico">${SKILL_ICON}</span>`}<span class="sl-name">/${esc(c.name)}</span><span class="sl-about">${esc(c.about)}</span>${c.off ? `<span class="sl-off">off</span>` : c.failed ? `<span class="sl-off">test failed</span>` : ""}</button>`;
  });
  html += `<div class="sl-foot">${slash.items.length ? "↑ ↓ to choose · Enter or Tab to put it in · Esc to close" : `No style or skill is called /${esc(slash.q)}: it'll be sent as written.`}</div>`;
  menu.innerHTML = html;
  menu.hidden = false;
  const on = menu.querySelector('[aria-selected="true"]');
  if (on) on.scrollIntoView({ block: "nearest" });
}
function slashKey(e) {
  if (!slash.open || e.target.id !== "prompt" || e.isComposing) return;
  const n = slash.items.length, stop = () => { e.preventDefault(); e.stopPropagation(); };
  if (e.key === "Escape") { stop(); const at = slashAt(); slash.dismissed = at ? at.from : -1; closeSlash(); return; }
  if (!n) return;
  if (e.key === "ArrowDown" || e.key === "ArrowUp") { stop(); slash.pick = (slash.pick + (e.key === "ArrowDown" ? 1 : n - 1)) % n; drawSlash(); return; }
  if (e.key !== "Tab" && e.key !== "Enter" || e.shiftKey) return;
  const c = slash.items[slash.pick];
  // Typed whole already, with words besides it: Enter sends.
  if (e.key === "Enter" && c.name === slash.q && $("#prompt").value.trim().toLowerCase() !== `/${c.name}`) { closeSlash(); return; }
  stop();
  slashPick(c.name);
}
function slashPick(name) {
  const at = slashAt(), ta = $("#prompt");
  if (!at) return;
  const after = ta.value.slice(at.to), insert = `/${name}${/^\s/.test(after) ? "" : " "}`;
  ta.value = ta.value.slice(0, at.from) + insert + after;
  const pos = at.from + insert.length + (/^\s/.test(after) ? 1 : 0);
  ta.setSelectionRange(pos, pos);
  closeSlash();
  ta.dispatchEvent(new Event("input", { bubbles: true }));
}
// A skill whose words fit the draft, suggested as a /name: skills go only when called, unless
// Settings → Chats lets Chimera pick them (Dec 2). The server says which (POST /api/skills/suggest).
const skillHint = { names: [], for: "", dismissed: new Set(), timer: 0, seq: 0 };
function suggestSkillSoon() {
  clearTimeout(skillHint.timer);
  const text = $("#prompt").value.trim();
  if (!text) skillHint.dismissed.clear(); // a new message: earlier "not this one"s are forgotten
  if (!S || S.settings.skills_auto || text.split(/\s+/).length < 3 || draftCalls().length) {
    if (skillHint.names.length) { skillHint.names = []; renderCalls(); }
    return;
  }
  if (text === skillHint.for) return;
  const my = ++skillHint.seq;
  skillHint.timer = setTimeout(async () => {
    try {
      const r = await api("POST", "/api/skills/suggest", { text, session_id: chat.current || "", offline: offline() });
      if (my !== skillHint.seq || $("#prompt").value.trim() !== text) return; // typed on meanwhile
      skillHint.names = (r.skills || []).filter((n) => !skillHint.dismissed.has(n));
      skillHint.for = text;
      if (!skills.loaded) await loadSkills();
      renderCalls();
    } catch { /* no suggestion */ }
  }, 600);
}
// Puts the suggested /name (or both) at the start of the message.
function takeSkillHint(names) {
  const ta = $("#prompt"), at = ta.selectionStart, add = names.split(" ").map((n) => `/${n} `).join("");
  ta.value = add + ta.value.replace(/^\s+/, "");
  skillHint.names = [];
  ta.focus();
  ta.setSelectionRange(at + add.length, at + add.length);
  autosize();
  composeCalls();
}
function hintHTML() {
  if (!$("#prompt").value.trim()) { skillHint.names = []; skillHint.for = ""; return ""; } // sent, or cleared
  const all = skillHint.names.filter((n) => !skillHint.dismissed.has(n)).map((n) => commandList().find((x) => x.name === n)).filter(Boolean); // two at most: a game, and what its pictures are drawn with
  if (!all.length || draftCalls().length) return "";
  const names = all.map((c) => c.name).join(" "), slashes = all.map((c) => `/${c.name}`).join(" "), one = all.length === 1;
  const adds = one && all[0].adds, fits = adds ? "This fits" : one ? "A tested starting point fits" : "Tested starting points fit"; // one that goes onto a page is nothing to start from
  return `<button type="button" class="task-badge cmd-chip cmd-hint" data-skill-hint="${esc(names)}" title="${esc(`${fits} what you're asking: ${all.map((c) => c.about || c.name).join("; and ")}. Click to ${adds ? "use" : "start from"} ${one ? "it" : "them"}, with ${slashes} in your message. Nothing is added unless you do.`)}">${SKILL_ICON}<span>${adds ? "Use" : "Start from"} ${esc(slashes)}?</span><span class="x" data-skill-nohint="${esc(names)}" title="Not ${one ? "this one" : "these"}" aria-label="Not ${one ? "this one" : "these"}">×</span></button>`;
}

// "Not in this chat" on a chip that offers something for the chat (tools.js, programs.js) holds for that chat and no other. One that its
// first message is still to make has no id: what was said there goes along with it once it has one, and not into the next new chat.
const chipsNot = new Map(); // the chips a chat wants none of, by its id, "" for the one that has none yet
const chipNot = (chip) => (chipsNot.get(chat.current || "") || []).includes(chip);
const chipNever = (chip) => { chipsNot.set(chat.current || "", [...(chipsNot.get(chat.current || "") || []), chip]); };
const chipsGoTo = (id) => { if (id && chipsNot.has("")) chipsNot.set(id, chipsNot.get("")); chipsNot.delete(""); };
// The chips for what the draft calls, and what it means for sending.
function renderCalls() {
  const calls = draftCalls();
  let styleCount = 0, skillCount = 0;
  setHTML($("#cmd-chips"), calls.map((c) => {
    const over = c.style ? ++styleCount > 1 : ++skillCount > 2;
    return `<button type="button" class="task-badge cmd-chip${over ? " over" : ""}" data-uncall="${esc(c.name)}" title="${over ? "Left out: a message takes one style and two skills. Click to take it out." : `Take /${esc(c.name)} out`}">${c.style ? swatchHTML(c.colors) : SKILL_ICON}<span>${esc(c.style ? `${styleName(c.name)} style` : c.name)}</span><span class="x">${CHI_CLOSE}</span></button>`;
  }).join("") + (calls.length ? "" : hintHTML()) + (typeof toolsHintHTML === "function" ? toolsHintHTML() : "") + (typeof programHintHTML === "function" ? programHintHTML() : ""));
}
function composeCalls() {
  if (!skills.loaded && $("#prompt").value.includes("/")) { loadSkills().then(composeCalls); return; }
  renderSlash();
  renderCalls();
  if (!chat.busy) sendFace(false);
}
// Takes /name out of the draft where it's a call, with the space after it: the rest, code in it too, stays as typed.
function removeCall(name) {
  const ta = $("#prompt"), plain = outsideCode(ta.value), re = new RegExp(`(^|\\s)/${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}(?=$|[\\s.,;:!?)\\]}"'])[ \\t]*`, "gi");
  ta.value = ta.value.replace(re, (m, before, at) => (plain[at + before.length] === "/" ? before : m));
  autosize();
  composeCalls();
  ta.focus();
}
function useCommand(name) {
  closeStyleDlg();
  if (skillDlg) closeSkillDialog();
  setView("chat");
  newChat();
  const ta = $("#prompt"), style = (commandList().find((c) => c.name === name) || {}).style;
  for (const c of draftCalls()) if (c.style === style) removeCall(c.name); // in place of the look picked before
  ta.value = `/${name} ${ta.value.replace(/^\s+/, "")}`; // what was typed already stays
  ta.focus();
  ta.setSelectionRange(ta.value.length, ta.value.length);
  autosize();
  composeCalls();
}

// ---------- the chat list ----------
async function loadSessions(held = null) { // held: it's asked for by itself, so it isn't drawn while that says so (live.js)
  const my = ++live.listAsk;
  try {
    const [list, groups] = await Promise.all([api("GET", "/api/sessions"), api("GET", "/api/chat-groups")]);
    while (held && held()) await new Promise((r) => setTimeout(r, 100));
    if (my > live.listGot) { // not one asked for before the list this window has
      live.listGot = my;
      const folded = new Map(chat.groups.map((g) => [g.id, g.collapsed])); // folded in another window, a group stays open here
      chat.sessions = list || []; chat.groups = groups || [];
      for (const g of chat.groups) if (folded.has(g.id)) g.collapsed = folded.get(g.id);
    }
  } catch { liveLater("list", 2000); }
  const ids = new Set(chat.sessions.map((s) => s.id));
  chat.selected.forEach((id) => { if (!ids.has(id)) chat.selected.delete(id); });
  if (chat.current) {
    // The list's row, over what opening the chat loaded (its start, for the window line).
    const row = chat.sessions.find((s) => s.id === chat.current);
    if (row) chat.sess = chat.sess && chat.sess.id === row.id ? { ...chat.sess, group: "", folder: "", no_notes: false, ...row } : row; // a row leaves out what a chat hasn't got
    if (row && !chat.sess.loaded) loadSessFields(chat.current); // a chat its first message just made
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

const CHEVRON = '<i class="fold" aria-hidden="true"></i>';
const DOTS = chi("more-h");
const FOLDER_ICON = chi("folder");

function chatRow(s) {
  const on = s.id === chat.current, picked = chat.selected.has(s.id);
  const many = s.run ? ` title="${esc(s.title)}: a run${s.steps ? ` of ${plural(s.steps, "step")}` : ""}"` : ` title="${esc(s.title)}"`; // a long run (long-run.js)
  return `<div class="chat-row${on ? " on" : ""}${picked ? " picked" : ""}" data-chat="${esc(s.id)}" draggable="${chat.selecting ? "false" : "true"}">
    ${chat.selecting ? `<input type="checkbox" class="pick" data-pick="${esc(s.id)}" ${picked ? "checked" : ""} aria-label="Select ${esc(s.title)}">` : ""}
    <button type="button" class="chat-open" data-session="${esc(s.id)}"${many}><span class="chat-name">${s.run ? chi("pool", "run-ico") : ""}${esc(s.title)}</span>${s.snippet ? `<span class="chat-snip">${esc(s.snippet)}</span>` : ""}</button>
    ${askedIn(s.id) ? `<span class="led amber pulse" title="It's waiting for your answer"></span>` : s.pending ? `<span class="led ice pulse" title="A reply is being written"></span>` : ""}
    ${chat.selecting ? "" : `<button type="button" class="more" data-chat-menu="${esc(s.id)}" aria-label="More for ${esc(s.title)}">${DOTS}</button>`}
  </div>`;
}

function renderSessions() {
  const box = $("#chat-tree");
  if (!box) return;
  if ($(".rename", box)) { liveMark("list"); return; } // a title is being typed in it: once that's done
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
  const same = liveSame("list", box, ".chat-row");
  setHTML(box, html);
  same();
  renderSelectBar();
}

function renderSelectBar() {
  const bar = $("#select-bar");
  bar.hidden = !chat.selecting;
  if (!chat.selecting) return;
  const n = chat.selected.size;
  setHTML(bar, `<div class="sel-count">${n ? plural(n, "chat") + " selected" : "Pick chats"}</div>
    <div class="sel-row"><button type="button" class="link small" data-sel-act="all">All</button><button type="button" class="link small" data-sel-act="old">Older than 30 days</button><button type="button" class="link small" data-sel-act="none">None</button></div>
    <div class="sel-row"><button type="button" class="btn small" data-sel-act="move" ${n ? "" : "disabled"}>Move to…</button><button type="button" class="btn small" data-sel-act="fold" ${n > 1 ? "" : "disabled"} title="One chat shows them all, each in a row you can open">Put into one</button><button type="button" class="btn small danger" data-sel-act="delete" ${n ? "" : "disabled"}>Delete</button><button type="button" class="btn small quiet" data-sel-act="done">Done</button></div>`);
}

function setSelecting(on) {
  chat.selecting = on;
  if (!on) chat.selected.clear();
  renderSessions();
}

async function deleteChats(ids) {
  if (!ids.length) return;
  const one = ids.length === 1 && chat.sessions.find((s) => s.id === ids[0]);
  const steps = chat.sessions.reduce((n, s) => n + (ids.includes(s.id) ? s.steps || 0 : 0), 0); // a long run takes its steps with it
  const what = (one ? `“${one.title}”` : plural(ids.length, "chat")) + (steps ? ` with ${plural(steps, "step")}` : "");
  if (!confirm(`Delete ${what}? This can't be undone.`)) return;
  try {
    const r = await api("POST", "/api/sessions/delete", { ids });
    toast(`Deleted ${plural(r.deleted, "chat")}`);
  } catch (e) { toast(e.message, true); return; }
  ids.forEach((id) => chat.selected.delete(id));
  if (ids.includes(chat.current)) { detachStream(); chat.current = null; chat.sess = null; renderMessages(null); }
  await loadSessions();
}

// foldChats puts chats into one, which has a row for each (long_run.go): nothing in them changes.
async function foldChats(ids) {
  const some = chat.sessions.filter((s) => ids.includes(s.id) && !s.run);
  if (some.length < 2) { toast("Pick two chats or more; one that's a run already stays as it is."); return; }
  const name = prompt(`Name the chat that shows these ${some.length}:`, some[some.length - 1].title);
  if (!name || !name.trim()) return;
  try {
    const r = await api("POST", "/api/runs/fold", { title: name.trim(), group: some[0].group || "", steps: some.map((s) => ({ chat: s.id, phase: "steps", title: s.title })), phases: [{ id: "steps", name: "Chats" }] });
    setSelecting(false);
    await loadSessions();
    openSession(r.id);
  } catch (e) { toast(e.message, true); }
}

// takeApart gives a run's steps back to the list, as the chats they are.
async function takeApart(s) {
  if (!confirm(`Put the ${plural(s.steps, "chat")} of “${s.title}” back into the list? The card that shows them together goes, and nothing else.`)) return;
  try {
    const r = await api("POST", `/api/runs/${s.id}/unfold`);
    toast(`${plural(r.chats, "chat")} back in the list`);
  } catch (e) { toast(e.message, true); return; }
  if (chat.current === s.id) { detachStream(); chat.current = null; chat.sess = null; renderMessages(null); }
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
      try { $(".chat-name", open).textContent = (await api("PATCH", `/api/sessions/${id}`, { title })).title; } catch (e) { toast(e.message, true); }
    }
    input.replaceWith(open); // with nothing changed the list isn't drawn again, and while the box is there it waits
    loadSessions();
  };
  input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); finish(true); } if (e.key === "Escape") { e.preventDefault(); finish(false); } });
  input.addEventListener("blur", () => finish(true));
}

function exportChat(sess) {
  const lines = [`# ${sess.title}`, ""];
  for (const m of sess.messages) {
    if (m.role === "user") {
      lines.push(`**${m.by ? "Chimera" : "You"}** (${new Date(m.at).toLocaleString()}):`, "", m.content, "");
      const att = (m.attached || []).filter((f) => !f.made), turned = (m.attached || []).filter((f) => f.turntable);
      if (att.length) lines.push(`_Attached: ${att.slice(0, 20).map((f) => f.path).join(", ")}${att.length > 20 ? `, and ${att.length - 20} more` : ""}_`, "");
      if (turned.length) lines.push(`_Turntables made here: ${turned.map((f) => `${f.turntable}/`).join(", ")}_`, "");
      const glbs = (m.attached || []).filter((f) => f.made === "glb");
      if (glbs.length) lines.push(`_GLBs made here for web pages: ${glbs.map((f) => f.path).join(", ")}_`, "");
      const shown = (m.attached || []).filter((f) => f.seen && f.seen.sum).sort((a, b) => (a.seen.n || 0) - (b.seen.n || 0));
      if (shown.length) lines.push(`_Shown to the model as pictures: ${shown.map((f) => f.path).join(", ")}_`, "");
    }
    else {
      lines.push(`**${m.model || "Reply"}**${m.device ? ` on ${m.device}` : ""}:`, "");
      for (const r of m.rounds || []) for (const c of r.calls || []) lines.push(`_Tool: ${c.shown || c.name}${c.picture ? " (it was shown the picture)" : ""}_`, "");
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
    : `<button type="button" role="menuitem" class="${it.danger ? "danger" : ""}${it.sub ? " sub" : ""}" data-menu="${it.n}" ${it.disabled ? "disabled" : ""}>${it.on ? chi("check") : ""}${esc(it.text)}</button>`).join("");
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
  for (const g of chat.groups) items.push(mi(g.name, () => moveChats([id], g.id), { sub: true, on: g.id === s.group, disabled: g.id === s.group }));
  items.push(mi("New group…", () => newGroup([id]), { sub: true }));
  if (s.group) items.push(mi("Out of its group", () => moveChats([id], ""), { sub: true }));
  items.push({ sep: true });
  items.push(mi(s.folder ? `Folder: ${folderName(s.folder)}…` : "Pick a folder for its pages…", () => { if (chat.current !== id) openSession(id).then(openFolderMenu); else openFolderMenu(); }));
  items.push(mi("Export as Markdown", async () => { try { exportChat(await api("GET", `/api/sessions/${id}`)); } catch (e) { toast(e.message, true); } }));
  items.push(mi("Update this chat…", () => updateChatStart(id)));
  items.push(mi("Select several…", () => { chat.selected.add(id); setSelecting(true); }));
  if (s.steps && !s.pending && !s.hydra) items.push(mi(`Take apart into ${plural(s.steps, "chat")}…`, () => takeApart(s)));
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
    mi("Move up", () => api("PATCH", `/api/chat-groups/${gid}`, { at: Math.max(0, chat.groups.indexOf(g) - 1) }).then(() => loadSessions(), (e) => toast(e.message, true)), { disabled: chat.groups.indexOf(g) === 0 }),
    mi("Move down", () => api("PATCH", `/api/chat-groups/${gid}`, { at: chat.groups.indexOf(g) + 1 }).then(() => loadSessions(), (e) => toast(e.message, true)), { disabled: chat.groups.indexOf(g) === chat.groups.length - 1 }),
    { sep: true },
    mi("Delete the group, keep its chats", async () => {
      try { await api("DELETE", `/api/chat-groups/${gid}`); } catch (e) { toast(e.message, true); }
      loadSessions();
    }),
    mi(`Delete the group and its ${plural(n, "chat")}`, async () => {
      if (!confirm(`Delete “${g.name}” and the ${plural(n, "chat")} in it? This can't be undone.`)) return;
      try { const r = await api("DELETE", `/api/chat-groups/${gid}?chats=delete`); toast(`Deleted ${plural(r.deleted, "chat")}`); } catch (e) { toast(e.message, true); loadSessions(); return; }
      if (chat.current && !chat.sessions.some((s) => s.id === chat.current && s.group !== gid)) { detachStream(); chat.current = chat.sess = null; renderMessages(null); }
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
  const g = s ? chat.groups.find((x) => x.id === s.group) : chat.groups.find((x) => x.id === chat.group);
  $("#chat-group").textContent = g ? g.name : "";
  $("#chat-group").hidden = !g;
  const run = s && s.step_of; // a step of a long run: back to it (long-run.js)
  $("#chat-run").hidden = !run;
  $("#chat-run").dataset.lrRun = run || "";
  setText($("#chat-run"), run ? `Back to “${s.run_title || "the run"}”` : "");
  syncAttachButton(); // whether this chat's engine is shown the pictures
  if (chat.files.length) renderAttachments();
  railSoon(); // its folder and notes are in Session
}

async function setFolder(path) {
  if (!chat.current) { chat.folder = path; renderChatHead(); if (path) toast(`Pages in this chat will use ${folderName(path)}`); return; }
  try {
    const sum = await api("PATCH", `/api/sessions/${chat.current}`, { folder: path });
    chat.sess = sum;
    toast(path ? `Pages in this chat now load files from ${folderName(path)}` : "This chat has no folder now");
    // Pages already showing were opened with the old folder: show them again.
    $$("#messages .code.previewing").forEach((b) => { const p = $(".preview", b); if (p) p.remove(); showPreview(b); });
    // The messages' pictures that weren't found, when this is their folder at its new place (setFolder in attach.go).
    $$("#messages .att-pics img").forEach((i) => { if (i.complete && !i.naturalWidth) i.src = i.src; });
  } catch (e) { toast(e.message, true); }
  loadSessions();
}

// The chat's folder is chosen and shown in Session.
function openFolderMenu() { showRailAt("rs-folder"); }
async function folderAction(act) {
  const s = chat.current ? chat.sess : null, folder = s ? s.folder : chat.folder;
  switch (act) {
    case "pick":
      try {
        const r = await api("POST", "/api/pick-folder");
        if (r.path) setFolder(r.path);
      } catch {
        const p = prompt("Type the folder's full path:", folder || "");
        if (p && p.trim()) setFolder(p.trim());
      }
      return;
    case "type": {
      const p = prompt("The folder's full path (pages in this chat load files from it):", folder || "");
      if (p && p.trim()) setFolder(p.trim());
      return;
    }
    case "show": api("POST", `/api/sessions/${chat.current}/open-page`, { name: "" }).catch((e) => toast(e.message, true)); return;
    case "index": api("POST", `/api/sessions/${chat.current}/open-page`, { name: "index.html" }).catch((e) => toast(e.message, true)); return;
    case "none": if (confirm("Take this folder off the chat? Nothing in it is deleted.")) setFolder(""); return;
  }
}

// ---------- Session: the rail beside a chat ----------
// What the open chat holds and reaches, and its less everyday settings: the model
// and where it runs, the context window, the folder, the files it's seen, your notes,
// its connectors (tools, Heads, computers) and Hydra. Open or closed is kept
// (on a narrow window it lies over the chat and isn't kept).
const rail = { open: false, timer: 0, closed: new Set() };
const railOver = () => { try { return matchMedia("(max-width: 1180px)").matches; } catch { return false; } };
function setRail(open, keep = !railOver()) {
  rail.open = open;
  $("#view-chat .chat").classList.toggle("rail-open", open);
  $("#btn-rail").setAttribute("aria-expanded", String(open));
  if (keep) { try { localStorage.setItem("chimera.rail", open ? "1" : "0"); } catch { /* private mode */ } }
  if (open) renderRail();
}
function railWanted() {
  if (railOver()) return false;
  try { const v = localStorage.getItem("chimera.rail"); if (v === "0") return false; } catch { /* private mode */ }
  return true;
}
// Opens Session at one of its parts and shows it.
function showRailAt(id) {
  if (!rail.open) setRail(true);
  const sec = $("#" + id);
  if (!sec || sec.hidden) return;
  sec.open = true;
  sec.scrollIntoView({ block: "nearest", behavior: stillPlease() ? "auto" : "smooth" });
  sec.classList.remove("flash"); void sec.offsetWidth; sec.classList.add("flash");
}
// railSoon draws it in a moment, once for all that changes at once. counted: how full the window is was just drawn.
function railSoon(counted) {
  rail.count = rail.count || counted !== true;
  clearTimeout(rail.timer);
  rail.timer = setTimeout(() => { const count = rail.count; rail.count = false; renderRail(count); }, 80);
}
function renderRail(count = true) {
  if (!S || view !== "chat" || !awake()) return; // drawn as the chat is seen again (refreshPickers, onAwake below)
  const eng = engineFor($("#sel-model").value);
  if (count) renderContext(eng); // the ring beside Send follows the chat as it changes, open or not
  syncDocsBadge();
  syncWebBadge();
  const at = chat.current || "new";
  if (rail.chat !== at) { rail.chat = at; $("#rail .rail-body").scrollTop = 0; } // another chat: back to its top
  if (!rail.open) return;
  railModel(eng);
  railFolder();
  railVMC();
  railFiles();
  railNotes();
  railDocs();
  railWeb();
  railConnectors(eng);
}
onAwake((on) => { if (on) railSoon(); }); // a reply may have gone on meanwhile
// The chat as this page has it: the open chat's messages, the one being written included.
const railMsgs = () => $$("#messages .msg").map((el) => el._m).filter(Boolean);
const railSess = () => (chat.current && chat.sess && chat.sess.loaded && chat.sess.id === chat.current ? chat.sess : null);

function railModel(eng) {
  let h = "";
  if (eng) {
    h = `<b>${esc(eng.name)}</b><span class="sub">This computer's own${eng.note ? `: ${esc(eng.note)}` : ""}. ${eng.lend ? `Your chats here use it, and so can your network${eng.by_name_only ? ", by its name" : ""}.` : "Only your chats here use it; it's never lent."}</span>`;
    // Whether it sees pictures in this chat (engine_pictures.go); why not shows on the engine's line.
    const s = railSess();
    if (chatSees(eng, s)) h += `<span class="sub">It sees pictures: yours go to it as pictures (copies up to 1,024 px across, up to ${eng.see_max || 6} a message, each up to about ${ctxNum(eng.picture_tokens || 0)} tokens of its window), and look_at and check_page show it pictures itself.</span>`;
    else if (eng.sees) h += `<span class="sub">It can see pictures, but this chat started before it could: Update this chat (Connectors) to show it yours.</span>`;
    else if (chatBlind(eng, s)) h += `<span class="sub">This chat's pictures go to it as a line saying they can't reach it, until it can see again.</span>`;
  } else {
    const p = pickedModel(), joined = S.network.joined, devs = lendingDevices();
    if (!p.model && offline()) {
      h = `<b>Pick a model</b><span class="sub">Offline uses the one you choose, from this computer's. A picture alone goes to a Head here.</span>`;
    } else if (!p.model) {
      const where = !joined ? "The biggest model in Ollama on this computer"
        : devs.length ? `The biggest model free among the ${plural(devs.length, "computer")} lending in your network`
          : "No computer is lending right now, so the biggest model in Ollama on this computer";
      h = `<b>Best available</b><span class="sub">${where}. A picture, or words a Head does better, goes to a Head.</span>`;
    } else if (p.device) {
      const d = (S.network.devices || []).find((x) => x.id === p.device);
      h = `<b>${esc(p.model)}</b><span class="sub">On ${esc(d ? deviceLabel(d.name, d.owner) : "another computer")}, through your network.</span>`;
    } else h = `<b>${esc(p.model)}</b><span class="sub">In Ollama on this computer: it runs here${joined && !offline() ? ", not through the network" : ""}.</span>`;
  }
  const last = railMsgs().filter((m) => m.role === "assistant" && m.model && m.status !== "pending").pop();
  if (last) h += `<span class="sub">Last reply: ${esc(last.model)}${last.local ? " here" : last.device ? ` on ${esc(deviceLabel(last.device, last.owner))}` : ""}${last.tok_s ? `, ${last.tok_s} tokens a second` : ""}.</span>`;
  setHTML($("#rail-model"), h);
}

// A path under your home folder, as ~/…
const homePath = (p) => String(p || "").replace(/^(\/(Users|home)\/[^/]+|[A-Za-z]:\\Users\\[^\\]+)(?=[/\\]|$)/, "~");
function railFolder() {
  const s = chat.current ? chat.sess : null, folder = s ? s.folder : chat.folder;
  const nf = s && s.start && s.start.notes && s.start.notes.folder_file;
  const b = (act, text, primary, off) => `<button type="button" class="btn small${primary ? "" : " quiet"}" data-folder-act="${act}"${off ? " disabled" : ""}>${text}</button>`;
  setHTML($("#rail-folder"), folder
    ? `<div class="rail-path" title="${esc(folder)}">${FOLDER_ICON}<span>${esc(folderName(folder))}<span class="full">${esc(homePath(folder))}</span></span></div>
      <p class="rail-note">Pages written here load their pictures and files from it, ${S.engines && S.engines.length ? "an engine's tools read it, " : ""}and Save files writes into it.${nf ? ` This chat started with its ${esc(nf)}.` : ""}</p>
      <div class="rail-btns">${b("show", "Show in Finder", true, !chat.current)}${b("index", "Open index.html", false, !chat.current)}${b("pick", "Change…")}${b("none", "Remove")}</div>`
    : `<p class="rail-note">No folder yet. With one, pages written here load the pictures and files in it, an engine's tools can read it, and Save files writes into it. Attaching files to an engine makes one in Documents/Chimera.</p>
      <div class="rail-btns">${b("pick", "Choose a folder…", true)}${b("type", "Type a path…")}</div>`);
}

// Files it's seen: what you attached, what Chimera made of them (turntables, web GLBs),
// what the model read, listed, searched and looked at with its tools, and a Head's results.
const RAIL_ROWS = 10;
function railFiles() {
  const s = railSess(), sid = chat.current || "";
  const attached = new Map(), made = new Map(), used = new Map(), searched = [], returned = [];
  const wrote = new Map(), tried = new Map(), asked = []; // write_file and edit_file; run_script and check_page; ask_computer
  const skillsUsed = new Map(); // skills Chimera sent with a message, or the engine read (skills.go)
  const runOf = (p) => p.replace(/\d+(\.[^./]+)$/, "#$1"); // a numbered run ("f00.webp" … "f71.webp") is one row
  for (const m of railMsgs()) {
    if (m.role === "user") {
      for (const n of m.skills || []) skillsUsed.set(n, n === m.style ? "the style you called" : "sent with your message");
      for (const f of m.attached || m._attaching || []) {
        const shown = !!(f.seen && f.seen.sum); // shown to an engine that sees (engine_pictures.go)
        if (f.made === "turntable") {
          const k = `turn:${f.from || runOf(f.path)}`;
          if (!made.has(k)) made.set(k, { label: `${folderName(f.from || f.path)} turntable`, frames: 0, path: f.path, from: f.from, m });
          if (/\d\.[^./]+$/.test(f.path)) made.get(k).frames++;
          if (shown) made.get(k).shown = true;
          continue;
        }
        if (f.made) { if (!made.has(f.path)) made.set(f.path, { label: f.path, glb: f.made === "glb", from: f.from, m }); continue; }
        const k = f.kind === "picture" ? runOf(f.path) : f.path;
        if (!attached.has(k)) attached.set(k, { f, m, n: 0, seenN: 0 });
        const row = attached.get(k);
        row.n++;
        if (shown) { row.seenN++; row.shown = row.shown || f; } // the first it was shown stands for the row
      }
      for (const p of m._previews || []) if (!attached.has(p.name)) attached.set(p.name, { f: { path: p.name, kind: "picture", url: p.url }, m, n: 1, head: true });
      for (const f of m.files || []) if (!attached.has(f.name)) attached.set(f.name, { f: { path: f.name, kind: isImage(f) ? "picture" : "", url: fileURL(f, m) }, m, n: 1, head: true });
      continue;
    }
    for (const r of m.rounds || []) for (const c of r.calls || []) {
      const a = c.args || {};
      if (c.name === "search_files") { searched.push({ text: a.text || "", path: a.path || "", err: c.error }); continue; }
      if (c.name === "list_files" && a.name) { searched.push({ text: a.name, path: a.path || "", err: c.error }); continue; } // files looked for by name
      if (c.name === "ask_computer") { asked.push({ line: (c.shown || "").replace(/^Asked (for a tool .*)?/, ""), err: c.error }); continue; }
      // Files jobs on other computers wrote into the folder (start_jobs), kept on the call that first knew of them.
      const by = c.name === "organize_files" ? ["moved", "Moved here"] : c.name === "find_pictures" ? ["found", "Found on the web"] : ["another computer", "Written by a job on another computer"];
      for (const p of Object.keys(c.saved || {})) wrote.set(`saved:${p}`, { p, verb: by[0], said: by[1], n: 1 });
      if (c.name === "start_jobs") { asked.push({ line: (c.shown || "").replace(/^Handed (.*) to your other computers: /, "$1: "), err: c.error }); continue; }
      if (c.name === "job_results" || c.name === "check_site") continue;
      if (c.name === "make_assets" || c.name === "asset_status") continue; // what they made is among the reply's files
      if (c.name === "read_skill") { const n = String(a.name || String(a.path || "").split("/")[0] || "?"); if (!c.error || !skillsUsed.has(n)) skillsUsed.set(n, c.error ? "couldn't read" : "read it"); continue; }
      if (c.name === "write_file" || c.name === "edit_file" || c.name === "run_script" || c.name === "check_page" || c.name === "change_surface") {
        // What it changed and tried: a file it wrote, a script it ran, a page it opened, with how it went.
        const p = String((c.name === "change_surface" && c.file) || a.path || (a.code && c.file) || "").replace(/^\.\/+/, "");
        const into = c.name === "write_file" || c.name === "edit_file" || c.name === "change_surface" ? wrote : tried;
        const verb = c.name === "write_file" ? ({ replace: "replaced", append: "added to" }[a.mode] || "wrote") : c.name === "edit_file" || c.name === "change_surface" ? "changed" : c.name === "run_script" ? "ran" : "checked";
        const said = String(c.shown || "").replace(/^[^`]*`[^`]*`:?\s*/, "").replace(/^\(|\)$/g, "");
        const was = into.get(`${verb}:${p}`), kept = into === wrote && was && !was.err;
        if (kept && c.error) continue; // an edit that missed, after others that worked
        into.set(`${verb}:${p}`, { p, verb, said, err: c.error, n: ((kept || into === tried) && was ? was.n : 0) + 1 });
        continue;
      }
      const verb = { read_file: "read", look_at: c.picture ? "saw" : "looked at", list_files: "listed" }[c.name]; // saw: shown the picture itself
      if (c.name === "convert_file" || c.name === "download_file") { // a new file
        const p = String(a.save_as || a.url || ""), v = c.name === "convert_file" ? "made" : "downloaded";
        wrote.set(`${v}:${p}`, { p, verb: v, said: String(c.shown || ""), err: c.error, n: ((wrote.get(`${v}:${p}`) || {}).n || 0) + 1 });
        continue;
      }
      if (!verb) continue; // what else it did on this computer (organize_files, run_command, computer, an app): the reply says it
      const path = String(a.path || (c.name === "list_files" ? "." : "")).replace(/^\.\/+/, "") || ".";
      if (!used.has(path)) used.set(path, { verbs: new Map(), ok: false, dir: c.name === "list_files" });
      const u = used.get(path);
      u.verbs.set(verb, (u.verbs.get(verb) || 0) + 1);
      if (!c.error) u.ok = true;
    }
    for (const f of m.files || []) if (!f.tool) returned.push({ f, m }); // what its tools made is listed as that
  }
  const box = $("#rail-files");
  const total = attached.size + made.size + used.size + returned.length + new Set([...wrote.values()].map((x) => x.p)).size + skillsUsed.size;
  setText($("#rail-files-count"), total ? ` · ${fmtNum(total)}` : "");
  if (!total && !searched.length && !tried.size && !asked.length) {
    setHTML(box, `<p class="rail-note">Nothing yet. Files you attach, what Chimera makes of them, the skills it starts from and the files the model reads with its tools show here.</p>`);
    return;
  }
  const src = (f, m) => f.url || (m.attached && (m._session || sid) ? `/api/sessions/${encodeURIComponent(m._session || sid)}/attached/${f.path.split("/").map(encodeURIComponent).join("/")}` : "");
  const badge = (p, pic) => pic ? `<span class="kind"><img src="${esc(pic)}" alt="" loading="lazy"></span>` : `<span class="kind">${fileIcon(p)}</span>`;
  const name = (p) => `<span class="nm" title="${esc(p)}"><bdi>${esc(p)}</bdi></span>`;
  const list = (rows, more) => `<ul class="rail-list">${rows.slice(0, RAIL_ROWS).join("")}${rows.length > RAIL_ROWS ? `<li class="more"><span></span><span>and ${fmtNum(rows.length - RAIL_ROWS)} more${more || ""}</span></li>` : ""}</ul>`;
  let h = "";
  const FAILED = { wrote: "couldn't write", replaced: "couldn't replace", "added to": "couldn't add to", changed: "couldn't change", ran: "couldn't run", checked: "couldn't check", made: "couldn't make", downloaded: "couldn't download" };
  const did = (map) => [...map.values()].map((x) => `<li${x.err ? ' class="off"' : ""} title="${esc(x.said)}">${badge(x.p)}${name(x.p || "?")}<span class="how">${esc(x.err ? FAILED[x.verb] : x.n > 1 ? `${x.verb} ${x.n}×` : x.verb)}</span></li>`);
  if (skillsUsed.size) {
    const rows = [...skillsUsed].map(([n, how]) => `<li${how === "couldn't read" ? ' class="off"' : ""}><span class="kind">${SKILL_ICON}</span><span class="nm"><button type="button" class="linkish" data-skill-open="${esc(n)}">${esc(n)}</button></span><span class="how">${esc(how)}</span></li>`);
    h += `<div class="rail-group"><div class="rail-sub">Skills it started from</div>${list(rows)}</div>`;
  }
  if (wrote.size) h += `<div class="rail-group"><div class="rail-sub">Wrote with its tools</div>${list(did(wrote))}</div>`;
  if (tried.size) h += `<div class="rail-group"><div class="rail-sub">Ran and checked</div>${list(did(tried))}</div>`;
  if (asked.length) {
    const rows = asked.map((x) => { const t = x.line.replace(/^Couldn't ask another computer:?\s*/, "") || "another computer";
      return `<li${x.err ? ' class="off"' : ""}><span class="kind">${chi("computer")}</span><span class="nm ltr" title="${esc(t)}">${esc(t)}</span><span class="how">${x.err ? "couldn't" : "asked"}</span></li>`; });
    h += `<div class="rail-group"><div class="rail-sub">Asked your other computers</div>${list(rows)}</div>`;
  }
  if (used.size) {
    const rows = [...used].map(([p, u]) => {
      const how = [...u.verbs].map(([v, n]) => (n > 1 ? `${v} ${n}×` : v)).join(", ");
      return `<li${u.ok ? "" : ' class="off" title="Refused: it isn\'t there or can\'t be read"'}>${u.dir ? `<span class="kind">${FOLDER_ICON}</span>` : badge(p)}${name(p === "." ? "the whole folder" : p)}<span class="how">${esc(u.ok ? how : "refused")}</span></li>`;
    });
    h += `<div class="rail-group"><div class="rail-sub">Read with its tools</div>${list(rows)}</div>`;
  }
  if (searched.length) {
    const rows = searched.map((x) => `<li${x.err ? ' class="off"' : ""}><span class="kind">${chi("search")}</span>${name(`“${x.text}”${x.path ? ` in ${x.path}` : ""}`)}<span class="how">searched</span></li>`);
    h += `<div class="rail-group"><div class="rail-sub">Searched for</div>${list(rows)}</div>`;
  }
  if (attached.size) {
    const rows = [...attached.values()].map(({ f, m, n, head, shown, seenN }) => {
      // A picture it was shown: the copy it got, which a browser can show even for a HEIC or TIFF.
      const pic = f.kind === "picture" && /\.(png|jpe?g|webp|gif)$/i.test(f.path) ? src(f, m) : shown && (m._session || sid) ? `/api/files/${encodeURIComponent(m._session || sid)}/${encodeURIComponent(shown.seen.sum)}` : "";
      const label = n > 1 ? f.path.replace(/\d+(\.[^./]+)$/, "…$1") : f.path;
      // How many of a row it was shown: "first" only when that's all (a numbered run, by its first frame).
      const many = !seenN ? "" : seenN === n ? ", all shown" : seenN === 1 && shown === f ? ", first shown" : `, ${fmtNum(seenN)} shown`;
      const how = n > 1 ? `${fmtNum(n)} files${many}` : head ? "to a Head" : `${f.bytes ? fmtBytes(f.bytes) : ""}${shown ? `${f.bytes ? ", " : ""}shown` : ""}`;
      // A model in the chat's folder can be edited by hand there (edit3d.go).
      const edit = !pic && !head && n === 1 && /\.(glb|ply|stl)$/i.test(f.path) && edit3dOK() && s && s.folder
        ? `<button type="button" class="linkish" data-edit-path="${esc(f.path)}" title="Edit it by hand in Chimera3D Studio">Edit</button>` : "";
      const row = `${badge(f.path, pic)}${name(label)}<span class="how">${how}${edit ? ` · ${edit}` : ""}</span>`;
      return pic ? `<li><a href="${esc(pic)}" target="_blank" rel="noopener" class="row">${row}</a></li>` : `<li>${row}</li>`;
    });
    h += `<div class="rail-group"><div class="rail-sub">You attached</div>${list(rows)}</div>`;
  }
  if (made.size) {
    const rows = [...made.values()].map((x) => `${x.glb ? badge(x.label) : `<span class="kind">${chi("refresh")}</span>`}${name(x.label)}<span class="how">${x.glb ? "web GLB" : `${fmtNum(x.frames)} frames${x.shown ? ", first shown" : ""}`}</span>`).map((r) => `<li>${r}</li>`);
    h += `<div class="rail-group"><div class="rail-sub">Chimera made for it</div>${list(rows)}</div>`;
  }
  if (returned.length) {
    const rows = returned.map(({ f, m }) => `<li><a href="${esc(fileURL(f, m))}" target="_blank" rel="noopener" class="row">${badge(f.name, isImage(f) ? fileURL(f, m) : "")}${name(f.name)}<span class="how">${esc(f.by || "from a Head")}</span></a></li>`);
    const byApps = returned.filter(({ f }) => f.by).length; // the person's apps (apps.go)
    h += `<div class="rail-group"><div class="rail-sub">${!byApps ? "Made by Heads" : byApps === returned.length ? "Made with your apps" : "Made by Heads and your apps"}</div>${list(rows)}</div>`;
  }
  setHTML(box, h);
}

// Your notes in this chat (chat_notes.go): a switch, what it started with, and how often it was told of a change.
function railNotes() {
  const s = railSess(), off = s ? !!s.no_notes : !!chat.noNotes;
  const g = chat.groups.find((x) => x.id === (s ? s.group : chat.group));
  const bits = [];
  if (s && s.start) {
    const n = s.start.notes || {};
    if ((n.memory || []).length) bits.push(`your memory (${plural(n.memory.length, "entry", "entries")})`);
    if (n.group) bits.push(`the notes for ${esc(n.group_name || "its group")}`);
    if (n.folder) bits.push(esc(n.folder_file));
  }
  let sum;
  if (off) sum = s ? "Off: it keeps what it started with and isn't told about changes." : "Off: this chat starts without your notes.";
  else if (s && s.start) sum = bits.length ? `It started with ${listWords(bits)}.` : "It started with no notes: there were none then.";
  else if (s) sum = "It's from before notes: it gets them as a line at the end of your next message.";
  else {
    const fresh = [], file = !(mem && mem.folder_files_off); // a folder's notes file, unless that's switched off in Settings
    if (S.memory_entries) fresh.push(`your memory (${plural(S.memory_entries, "entry", "entries")})`);
    if (g && g.notes) fresh.push(`the notes for ${esc(g.name)}`);
    sum = fresh.length ? `It starts with ${listWords(fresh)}${file ? ", and a notes file from its folder if it has one" : ""}.`
      : `It starts with ${file ? "a notes file from its folder, if it has one" : "no notes"}: nothing in your memory or group notes is on for it.`;
  }
  const told = s ? railMsgs().filter((m) => m.role === "user" && m.notes_line).length : 0;
  // What the notes are, to see and change right here: your memory, the group's notes and
  // the folder's notes file. A change reaches a chat that's going as a line on your next message.
  if (!mem || (S && S.memory_updated !== memAt)) loadMemory();
  loadNotesFile();
  const preview = (t) => { const ls = String(t || "").split("\n").filter((l) => l.trim()); return esc(ls.slice(0, 3).join("\n")) + (ls.length > 3 ? "\n…" : ""); };
  let memH = `<p class="rail-note">Loading…</p>`;
  if (mem && mem.error) memH = `<p class="rail-note err">${esc(mem.error)}</p>`;
  else if (mem) {
    const rows = mem.entries.map((e) => `<li><span class="t">${esc(e.text)}</span><button type="button" class="btn small quiet" data-mem="change" data-id="${esc(e.id)}">Edit</button><button type="button" class="btn small quiet" data-mem="delete" data-id="${esc(e.id)}" aria-label="Delete it" title="Delete it">${CHI_CLOSE}</button></li>`).join("");
    memH = `${rows ? `<ul class="rail-mem">${rows}</ul>` : `<p class="rail-note">Nothing yet. Add a line, or start a message with “remember that…”.</p>`}
      <div class="rail-mem-add"><input class="field" id="rail-mem-new" maxlength="600" placeholder="Something to remember"><button type="button" class="btn small" data-mem="add">Add</button></div>
      <label class="check"><input type="checkbox" id="rail-mem-on" ${mem.off ? "" : "checked"}><span>New chats start with my memory</span></label>`;
  }
  let fileH = "";
  const folder = s ? s.folder : "";
  if (s && folder) {
    const v = notesFile.for === `${s.id}|${folder}` ? notesFile.view : null;
    if (!v) fileH = `<p class="rail-note">Loading…</p>`;
    else if (v.error) fileH = `<p class="rail-note err">${esc(v.error)}</p>`;
    else fileH = (v.exists ? `<pre class="rail-preview">${preview(v.text) || "(empty)"}</pre>` : `<p class="rail-note">None yet. Chats in this folder read CHIMERA.md (else AGENTS.md or CLAUDE.md) when they start.</p>`)
      + (v.skip ? `<p class="rail-note warn">Chats leave it out: ${esc(v.skip)}</p>` : "")
      + (v.others ? `<p class="rail-note">${esc(v.others)} is here too, but ${esc(v.name)} comes first.</p>` : "")
      + `<div class="rail-btns"><button type="button" class="btn small quiet" data-rail-act="file">${v.exists ? "Edit…" : "Make CHIMERA.md…"}</button></div>`;
    fileH = `<div class="rail-group"><div class="rail-sub">${esc(v && v.exists ? v.name : "Notes file")} in its folder</div>${fileH}</div>`;
  }
  const groupH = g ? `<div class="rail-group"><div class="rail-sub">Notes for ${esc(g.name)}</div>${g.notes ? `<pre class="rail-preview">${preview(g.notes)}</pre>` : `<p class="rail-note">None yet: what the project is, its rules, names and paths.</p>`}
    <div class="rail-btns"><button type="button" class="btn small quiet" data-rail-act="group">${g.notes ? "Edit…" : "Add notes…"}</button></div></div>` : "";
  const typed = liveWords($("#rail-notes"));
  setHTML($("#rail-notes"), `<label class="check"><input type="checkbox" id="rail-notes-on" ${off ? "" : "checked"}><span>${s ? "Send my notes to this chat" : "Start this chat with my notes"}</span></label>
    <div class="rail-notes-sum"><span>${sum}</span>${told ? `<span>Told of a change ${plural(told, "time")} since.</span>` : ""}</div>
    <div class="rail-group"><div class="rail-sub">Your memory${mem && !mem.error ? `<span class="rail-count"> · ${fmtNum(mem.used)} of ${fmtNum(mem.limit)} characters</span>` : ""}</div>${memH}</div>
    ${groupH}${fileH}
    <div class="rail-btns"><button type="button" class="btn small quiet" data-rail-act="notes">${s ? "What it got…" : "What it gets…"}</button></div>`);
  typed();
}

// The open chat's folder's notes file (notes_file.go), asked for when Session shows it.
const notesFile = { for: "", view: null, busy: false };
async function loadNotesFile(force) {
  const s = railSess(), key = s && s.folder ? `${s.id}|${s.folder}` : "";
  if (!key || notesFile.busy || (!force && notesFile.for === key)) return;
  notesFile.busy = true; notesFile.for = key; notesFile.view = null;
  try { notesFile.view = await api("GET", `/api/sessions/${s.id}/notes-file`); } catch (e) { notesFile.view = { error: e.message }; }
  notesFile.busy = false;
  railSoon();
}
// Edit the folder's notes file in a box, and save it whole.
async function editNotesFile() {
  const s = railSess();
  if (!s || !s.folder) return;
  const read = () => api("GET", `/api/sessions/${s.id}/notes-file`);
  let v; // as it is on the disk now: an editor may have changed it since Session read it
  try { v = await read(); } catch (e) { toast(e.message, true); return; }
  if (chat.current !== s.id || (notesFile.box && notesFile.box.isConnected)) return; // (pressed twice)
  if (v.unread) { toast(v.unread, true); return; }
  const box = notesFile.box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog notes-dialog" role="dialog" aria-modal="true" aria-labelledby="nf-title">
    <h2 class="dialog-title" id="nf-title">${esc(v.exists ? v.name : "CHIMERA.md")} in ${esc(folderName(s.folder))}</h2>
    <p>Chats in this folder read it when they start (the first 20,000 characters), after your memory and the group's notes: what the project is, its rules, names and paths. A chat that's going is told what changed on your next message.</p>
    <textarea class="field gn-text" rows="14" spellcheck="true" placeholder="For example: the Acme Rentals site. Pages go in site/, pictures in site/assets. Keep the dark grey look."></textarea>
    <p class="fine gn-count"></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-nf="cancel">Cancel</button><button type="button" class="btn primary" data-nf="save">Save</button></div></div>`;
  document.body.appendChild(box);
  const ta = $(".gn-text", box), count = $(".gn-count", box);
  ta.value = v.text || "";
  const upd = () => { const n = ta.value.length; count.textContent = `${fmtNum(n)} characters${n > 20000 ? ": models read the first 20,000 and the last part" : ""}`; };
  upd();
  ta.addEventListener("input", upd);
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); });
  $('[data-nf="cancel"]', box).addEventListener("click", close);
  $('[data-nf="save"]', box).addEventListener("click", async () => {
    try {
      const now = await read();
      if (now.text !== v.text && !confirm(`${now.name} was changed since you opened it here. Save yours over it?`)) return;
      notesFile.view = await api("PUT", `/api/sessions/${s.id}/notes-file`, { text: ta.value });
      notesFile.for = `${s.id}|${s.folder}`;
      close();
      toast(`Saved ${notesFile.view.name}`);
      railSoon();
    } catch (e) { toast(e.message, true); }
  });
  ta.focus();
}

// What make_assets can do now: who makes the models, or why nothing can.
function makesWhat() {
  const a = S.assets || {}, can = a.character || a.mesh || a.picture;
  if (!can) return ["no picture or 3D tool is ready", false];
  const where = offline() ? "this computer" : (a.computers || []).join(", ") || "this computer";
  return [`${a.picture ? "has pictures made for pages, and models for games," : "has models made for games,"} on ${where}`, true];
}

// What the model can reach from this chat: an engine's tools and what readies your files
// for it, or the Heads and computers a chat through Ollama and the network can use.
function railConnectors(eng) {
  const local = !eng && typeof toolsEngine === "function" ? toolsEngine() : null; // a model in Ollama with its tools on (tools.js)
  const began = railSess(), t = S.attach_tools || {};
  // What a chat began with on another engine, or before tools, isn't such a model's: its own go with the next message.
  const s = local && began && began.note_for !== local.id ? { ...began, legacy: false, note_for: "" } : began;
  const row = (on, label, how) => `<li${on ? "" : ' class="off"'}><span class="led ${on ? "ice" : "off"}"></span><span class="nm"><bdi>${label}</bdi></span><span class="how">${how || ""}</span></li>`;
  let h = !eng && typeof toolsSwitchHTML === "function" ? toolsSwitchHTML() : "";
  const works = typeof programNames === "function" ? programNames(eng || local) : []; // the tools of the open programs it works in (programs.js)
  if (typeof programsSwitchHTML === "function") h += programsSwitchHTML(eng);
  if (local) eng = local;
  if (eng) {
    // Its tools: the set this chat started with (an older chat may have fewer), else the newest.
    let names = eng.tool_names || [], why = "";
    if (s && s.legacy) { names = []; why = "This chat is from before tools: updating it gives them to it."; }
    else if (s && s.note_for) names = s.tools ? s.tool_names || [] : [];
    const newest = eng.tool_names || [], missing = newest.filter((n) => !names.includes(n));
    names = [...names, ...works.filter((n) => !names.includes(n))]; // switched on since: they come with the next message
    const folder = s ? s.folder : chat.folder, where = folder ? esc(folderName(folder)) : "the chat's folder (it has none yet)";
    const others = offline() ? 0 : lendingDevices().filter((d) => d.id !== S.device.id).length;
    const webOn = ((S.settings || {}).web_search || {}).on !== false;
    const webTool = (how) => (offline() ? ["off while Offline", false] : webOn ? [how, true] : ["off: web search is off in Settings", false]);
    const sees = chatSees(eng, s); // it's shown pictures itself (engine_pictures.go), no vision model between
    const blind = chatBlind(eng, s); // begun seeing, and it can't see now: no vision model between either
    // Tool set 11 (Dec 21, later) has set 10's names, with a check_page that uses a page, at a phone's
    // size too (engine_tools_page_steps.go), and a job_results that gives each answer as it lands.
    const plays = (s && s.note_for ? s.tool_set || 0 : eng.tool_set || 0) >= 11;
    const WHAT = {
      list_files: ["lists the folder", true], read_file: ["reads files, PDFs too", true], search_files: ["searches them", true],
      look_at: sees ? ["shows it a picture itself", true] : blind ? [`can't show it pictures now: ${blindWhy(eng)}`, false]
        : [t.describe ? `pictures, through ${t.describe}` : "no vision model here", !!t.describe],
      write_file: ["writes and changes files (old versions kept)", true],
      edit_file: ["changes part of a file (old versions kept)", true],
      run_script: ["runs Python or Blender, sandboxed", true],
      check_page: [`opens its pages in a hidden Chrome${plays ? ", clicks and plays them" : ""}${sees ? " and sees a screenshot" : blind ? " (it can't see the screenshot now)" : ""}`, true],
      check_site: ["walks through every page of a site at every size, and presses and sends what's on it", true],
      ask_computer: [offline() ? "off while Offline" : others ? `hands jobs to your ${plural(others, "other computer")}` : "no other computer is lending", others > 0],
      start_jobs: [offline() ? "off while Offline" : others ? `gives jobs to your ${plural(others, "other computer")} while it goes on` : "no other computer is lending", others > 0],
      job_results: ["gets what they made", others > 0],
      make_assets: makesWhat(), asset_status: ["says how they're going", true],
      change_surface: ["gives a 3D model another material, such as marble or iron", true],
      web_search: webTool("searches the web itself"), read_url: webTool("reads pages it finds, or you link to"),
      read_skill: ["", true],
      organize_files: ["moves, renames, zips and bins files", true],
      convert_file: ["makes a picture, sound, video or document in another format or size", true],
      run_command: ["runs commands, asking you first", true],
      computer: ["opens things, uses the clipboard and takes screenshots, asking you first", true],
      download_file: webTool("saves what's at a link, asking you first"),
      look_up: webTool("looks many things up in Wikipedia at once"), find_pictures: webTool("finds pictures of real things and saves them in the folder"),
    };
    // Tool set 13 (Dec 22, night) works past the chat's folder once you say yes (engine_tools_desk.go).
    const deskSet = (s && s.note_for ? s.tool_set || 0 : eng.tool_set || 0) >= 13;
    if (deskSet) { WHAT.list_files = ["lists folders, and finds files by name", true]; WHAT.read_skill = ["starts from a tested skill", true]; }
    const rows = names.map((n) => { const [how, on] = WHAT[n] || (typeof programWords === "function" && programWords(n)) || (typeof appWords === "function" && appWords(n)) || [deskSet ? "one of your apps" : "", true]; return row(on, `<code>${esc(n)}</code>`, esc(how)); });
    // Updating gives a chat the newest tools, and sight when the engine sees now and the chat began without it.
    const sight = !!(s && !s.legacy && eng.sees && s.note_for === eng.id && !s.sees);
    // Tool set 7 (Dec 9) has set 6's names with a check_page that scrolls (engine_tools_page_scroll.go):
    // a chat on an older set is told by the set's number.
    const scrolls = !!(s && !s.legacy && s.tools && s.note_for === eng.id && names.includes("check_page") && (s.tool_set || 0) < 7 && (eng.tool_set || 0) >= 7);
    // Tool set 8 (Dec 16) has set 7's names, with a read_file and a look_at that say they read PDFs
    // (pdf_read.go): an older chat's read_file reads them too, but only set 8's look_at is told of pages.
    const pdfs = !!(s && !s.legacy && s.tools && s.note_for === eng.id && names.includes("look_at") && (s.tool_set || 0) < 8 && (eng.tool_set || 0) >= 8);
    const pages = pdfs ? ", lets look_at look at a PDF's pages" : "";
    // Tool set 10 (Dec 21) has set 9's names, with a start_jobs that sets how much each job thinks and a
    // check_page that opens a page with a query (engine_tools_jobs.go): a set 9 chat is told by its number.
    const thinks = !!(s && !s.legacy && s.tools && s.note_for === eng.id && names.includes("start_jobs") && (s.tool_set || 0) < 10 && (eng.tool_set || 0) >= 10);
    const uses = !!(s && !s.legacy && s.tools && s.note_for === eng.id && names.includes("check_page") && !plays && (eng.tool_set || 0) >= 11);
    const past = !!(s && !s.legacy && s.tools && s.note_for === eng.id && !deskSet && (eng.tool_set || 0) >= 13);
    // Tool set 14 (Dec 24) has set 13's names, with a look_at that shows a part of a picture larger (engine_tools_look_part.go).
    const closer = !!(s && !s.legacy && s.tools && s.note_for === eng.id && names.includes("look_at") && (s.tool_set || 0) < 14 && (eng.tool_set || 0) >= 14);
    const hands = (uses ? ", lets check_page click, type and press keys on a page" : "") + (past ? ", lets its tools work in other folders once you say yes" : "") + (closer ? ", lets look_at look closer at a part of a picture" : "");
    let upd = "";
    if (s && s.legacy) upd = eng.sees ? `Updating it also lets ${esc(eng.name)} see its pictures. ` : "";
    else if (s && names.length && missing.length) upd = `It started with ${plural(names.length, "tool")}: updating it adds ${esc(listWords(missing))}${scrolls ? ", lets check_page scroll down its pages" : ""}${pages}${hands}${sight ? ` and lets ${esc(eng.name)} see its pictures` : ""}. `;
    else if (scrolls) upd = `Its check_page sees only the top of a page: updating it lets check_page scroll down one${pages}${hands}${sight ? ` and lets ${esc(eng.name)} see its pictures` : ""}. `;
    else if (pdfs) upd = `Its look_at can't be asked for a PDF's page: updating it lets look_at look at a PDF's pages${hands}${sight ? ` and lets ${esc(eng.name)} see its pictures` : ""}. `;
    else if (thinks) upd = `Its start_jobs can't say how much a job thinks: updating it lets start_jobs set that for each job and check_page open a page with a ?query${hands}${sight ? `, and lets ${esc(eng.name)} see its pictures` : ""}. `;
    else if (uses) upd = `Its check_page can only look at a page: updating it lets check_page click, type and hold keys on one, at a phone's size too, and job_results give each answer as it lands${sight ? `, and lets ${esc(eng.name)} see its pictures` : ""}. `;
    else if (past) upd = `Its tools stay in its folder: updating it lets them work elsewhere on this computer, once you say yes${sight ? `, and lets ${esc(eng.name)} see its pictures` : ""}. `;
    else if (closer) upd = `Its look_at sees a picture only as a whole: updating it lets look_at look closer at a part of one${sight ? `, and lets ${esc(eng.name)} see its pictures` : ""}. `;
    else if (sight) upd = `It started before ${esc(eng.name)} could see pictures: updating it lets ${esc(eng.name)} see this chat's pictures. `;
    h += `<div class="rail-group"><div class="rail-sub">Its tools${names.length ? ` · ${names.length}` : ""}</div>
      ${rows.length ? `<ul class="rail-list tools">${rows.join("")}</ul><p class="rail-note">${eng.only_programs ? "It has no other tools on this computer: those take Let it use this computer. " + programsReach() : deskSet ? `In ${where}. Anywhere else on this computer it asks you first.` : `Only inside ${where}.`}${names.includes("write_file") ? ` What it writes ${deskSet ? "" : "there "}replaces the file; Chimera keeps the old version.` : ""}</p>`
        : `<p class="rail-note">${esc(why || `Off: ${eng.name}'s engines.json entry says "tools": false.`)}</p>`}
      ${s && (s.legacy || (names.length && missing.length) || sight || scrolls || pdfs || thinks || uses || past || closer) ? `<p class="rail-note">${upd}${esc(eng.name)} then reads the whole chat again once.</p><div class="rail-btns"><button type="button" class="btn small" data-rail-act="update">Update this chat…</button></div>` : ""}</div>`;
    if (typeof allowedHere === "function") h += allowedHere(s);
    if (!eng.ollama) h += `<div class="rail-group"><div class="rail-sub">Before it gets your files</div><ul class="rail-list">
      ${row(!!t.turntables, "Blender", t.turntables ? "turntables, web GLBs" : "not here")}
      ${sees ? row(true, esc(eng.name), `sees your pictures itself, up to ${eng.see_max || 6} a message`)
        : row(!!t.describe, esc(t.describe || "A vision model"), t.describe ? "describes pictures" : "not here")}</ul>
      ${t.turntables ? "" : `<p class="rail-note">${esc(t.no_turntables || "")}</p>`}</div>`;
  }
  if (!eng || eng.ollama) {
    const mine = ((S.profile && S.profile.plugins) || []).filter((p) => p.have);
    const devs = offline() ? [] : lendingDevices().filter((d) => d.id !== S.device.id);
    const theirs = [];
    for (const d of devs) for (const p of (d.profile && d.profile.plugins) || []) if (p.have) theirs.push({ p, d });
    const heads = mine.map((p) => row(true, esc(p.name), "here")).concat(theirs.map(({ p, d }) => row(true, esc(p.name), esc(deviceLabel(d.name, d.owner)))));
    h += `<div class="rail-group"><div class="rail-sub">Heads</div>${heads.length ? `<ul class="rail-list">${heads.slice(0, RAIL_ROWS).join("")}</ul>` : `<p class="rail-note">None yet. Models, Browse has some for pictures and 3D, and Settings, Heads makes one of your own.</p>`}</div>`;
    const comps = [row(S.ollama.status === "running", `${esc(S.device.name)} (this computer)`, S.ollama.status === "running" ? plural(S.ollama.models.filter(forChat).length, "model") : "Ollama is off")]
      .concat(devs.map((d) => row(true, esc(deviceLabel(d.name, d.owner)), `${plural((d.models || []).filter(forChat).length, "model")}${d.busy ? ", busy" : ""}`)));
    h += `<div class="rail-group"><div class="rail-sub">Computers</div><ul class="rail-list">${comps.join("")}</ul>
      ${offline() ? `<p class="rail-note">Offline: only this computer is used.</p>` : S.network.joined ? "" : `<p class="rail-note">Not in a network: chats run on this computer. Your other computers can help once they join (Network).</p>`}</div>`;
  }
  if (S.engines && S.engines.length && !eng) h += `<p class="rail-note">Pick ${esc(S.engines[0].name)} in Model for its file tools.</p>`;
  setHTML($("#rail-connectors"), h);
}

// What the page keeps of an open chat (GET /api/sessions/{id}: the chat and how it starts,
// sessionView in chat_notes.go), over its row in the list.
function sessFields(sess) {
  return { ...(chat.sess && chat.sess.id === sess.id ? chat.sess : {}), id: sess.id, title: sess.title, folder: sess.folder || "", group: sess.group || "",
    start: sess.start || null, legacy: !!sess.legacy, note_for: sess.note_for || "", note_tokens: sess.note_tokens || 0,
    tools: !!sess.tools, tool_names: sess.tool_names || [], tool_set: sess.tool_set || 0, tool_tokens: sess.tool_tokens || 0,
    sees: !!sess.sees, // its pictures go to its engine as pictures (engine_pictures.go)
    docs: sess.docs || [], no_web: !!sess.no_web, note_family: sess.note_family || "", // its Docs, whether it's kept off the web, and its engine's model
    notes_tokens: sess.notes_tokens || 0, no_notes: !!sess.no_notes, compact: sess.compact || null,
    vmc: sess.vmc || null, // its visual memory's switch and newest round (vmc_chat.go); none for a chat that never had it on
    step_of: sess.step_of || "", run_title: sess.run_title || "", // the long run it's a step of (long_run.go)
    compact_every: sess.compact_every || 0, // Auto compact, kept with the chat (Session.CompactEvery)
    tools_on: !!sess.tools_on, // Let it use this computer (tools.js)
    work_in: sess.work_in || [], free_in: sess.free_in || [], // Work in Blender, and where that needs no asking (programs.js)
    allowed: sess.allowed || [], // what was answered with "Allow in this chat" (allowed.js)
    loaded: true };
}
// A chat made by its first message: Session gets its start, folder and tools once it has them.
const sessAsks = new Set();
async function loadSessFields(id) {
  if (sessAsks.has(id)) return;
  sessAsks.add(id);
  try {
    const sess = await api("GET", `/api/sessions/${id}`);
    if (chat.current === id) { chat.sess = sessFields(sess); renderChatHead(); }
  } catch { /* the list's row will do */ }
  sessAsks.delete(id);
}

async function openSession(id) {
  if (chat.busy) detachStream(); // the reply goes on; this chat picks it up again when opened
  if (listNarrow() && chatBox().classList.contains("list-drawer")) setListShown(false); // a chat picked from the list over it
  chat.current = id;
  chipsGoTo("");
  chat.fresh = false;
  chat.sess = chat.sessions.find((s) => s.id === id) || null;
  renderSessions();
  let sess;
  live.opening = id;
  try { sess = await api("GET", `/api/sessions/${id}`); }
  catch (e) {
    if (e.status === 404) liveDeleted(id);
    else { toast(e.message, true); if (chat.current === id) liveLater("open", 1500); } // looked for again, till it's here
    return;
  } finally { if (live.opening === id) live.opening = ""; }
  if (chat.current !== id) return; // another was opened meanwhile
  chat.sess = sessFields(sess);
  renderChatHead();
  renderMessages(sess);
  followChat(sess); // the model it answers with
  if (S) refreshPickers();
  vmcChatOpened(sess); // its visual memory: the rounds under its replies, Session's part
  attachPending(sess); // a reply being written goes on here (live.js)
}

function newChat(group = "") {
  if (chat.busy) detachStream();
  chat.current = null; chat.sess = null; chat.fresh = true;
  chat.folder = ""; chat.group = group; chat.noNotes = false; chat.docs = []; chat.noWeb = false; chat.vmcWanted = false; chat.toolsHere = undefined; chat.workIn = [];
  chipsGoTo("");
  chatModelWait = null; chatModelSeq++; // this device's own pick, as before
  renderSessions();
  renderMessages(null);
  if (S) refreshPickers();
  $("#prompt").focus();
}

const SEND_ICON = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 13V3.25M3.75 7.5L8 3.25l4.25 4.25"/></svg>';
const STOP_ICON = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect class="solid" x="4" y="4" width="8" height="8" rx="1.75"/></svg>';
// The send button: an arrow; a stop square while a reply is written, or all your computers are at work here (hydra.js).
function sendFace(busy) {
  const b = $("#btn-send"), label = busy ? "Stop" : "Send";
  b.innerHTML = busy ? STOP_ICON : SEND_ICON;
  b.setAttribute("aria-label", label);
  b.title = label;
  b.classList.toggle("primary", !busy);
}
// Change it hides while a reply is on its way, so it's put back as the chat stands once none is:
// after a reply, also when a frame was drawn before its stream ended, and after a send that
// failed (a 409, a lost connection), which used to leave it hidden until the chat was opened again.
function setBusy(on) {
  sendFace(on);
  if (!on) { chat.busy = null; syncChange(); }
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

async function attachStream(url, reply, busy) {
  const ctl = Object.assign(new AbortController(), { reply }), my = ++streamSeq;
  chat.stream = ctl; chat.busy = busy;
  setBusy(true);
  let ended = false, lost = false;
  if (!(await liveMayFollow(ctl))) { liveLetGo(ctl); return; } // several windows of one browser (live.js)
  try {
    const res = await fetch(url, { signal: ctl.signal });
    if (res.ok) {
      await readSSE(res, (ev) => { if (streamEnds(ev)) ended = true; reply.on(ev); });
      lost = !ended && !ctl.signal.aborted;
    } else liveMark("open"); // it ended a while ago: the chat has it
  } catch { lost = !ctl.signal.aborted; /* else: left for another chat */ }
  ctl.abort(); // its place in the browser goes to another window
  if (my === streamSeq) { chat.stream = null; setBusy(false); hydraTook(); }
  liveList();
  if (lost && my === streamSeq && chat.current) pickUpAgain(chat.current);
}

// A reply's stream that broke before the reply ended: a phone that slept or left the app, or
// Wi-Fi that dropped. The reply goes on in Chimera, so once Chimera answers again the chat is
// brought up to date (live.js), which follows the reply where it is now, or shows it done.
const streamEnds = (ev) => ev.type === "done" || ev.type === "cancelled" || ev.type === "error";
const lostAt = [];
async function pickUpAgain(sid) {
  const seq = streamSeq, now = Date.now();
  while (lostAt.length && now - lostAt[0] > 60000) lostAt.shift();
  lostAt.push(now);
  if (lostAt.length > 6) { toast("Lost the connection to Chimera: open the chat again to follow the reply.", true); return; }
  for (let i = 0; i < 90; i++) {
    await new Promise((r) => setTimeout(r, Math.min(4000, 400 * (i + 1))));
    if (chat.current !== sid || streamSeq !== seq) return; // another chat, or a newer message
    if (document.hidden) continue;
    try { await api("GET", `/api/sessions/${sid}`); } catch { continue; } // not reachable yet
    if (chat.current === sid && streamSeq === seq) await syncOpenChat(sid);
    return;
  }
}

// What a chat message goes with: the picked model, and where it may run.
function chatBody(extra) {
  const p = pickedModel(), model = p.model;
  const b = { session_id: chat.current || "", model, target: p.target || "", private: $("#chk-private").checked, ...extra };
  if (p.here) b.here = true; // a model of this computer's own Ollama: run here, not through the network
  if (offline()) { b.offline = true; b.target = ""; b.private = false; }
  if (engineFor(model)) { b.thinking = $("#think-wrap").hidden ? "" : $("#sel-think").value; b.target = ""; if (!hydraOn()) b.private = false; } // (one without levels: not the last one's; with Hydra on, other computers may do pieces of it)
  else if (!$("#think-wrap").hidden && $("#sel-think").value) b.thinking = $("#sel-think").value; // the level you picked for an Ollama model that thinks; on auto nothing is sent, and it may only think for so long (think_enough.go)
  if (twinsOn()) b.twins = true; // Romulus & Remus (twins.js)
  if (hydraOn()) { b.hydra = true; b.better = hydraBetter(); } // Chimera looks who does it best (hydra.js)

  if (!chat.current) { if (chat.folder) b.folder = chat.folder; if (chat.group) b.group = chat.group; if (chat.noNotes) b.no_notes = true; if ((chat.docs || []).length) b.docs = chat.docs; if (chat.noWeb) b.no_web = true; if (newChatEvery()) b.compact_every = newChatEvery(); if (typeof chatTools === "function" && chatTools()) b.tools_on = true; if ((chat.workIn || []).length) b.work_in = chat.workIn; }
  return b;
}

// Posts a chat request and streams its reply into el.
async function postReply(url, body, reply, base) {
  const ctl = Object.assign(new AbortController(), { reply }), my = ++streamSeq;
  if (body.session_id && body.session_id === chat.current) keepChatModel(); // the model it goes with stands for the chat
  chat.stream = ctl;
  chat.busy = { kind: url === "/api/task" ? "task" : "gen", id: "starting" };
  setBusy(true);
  liveMayFollow(ctl);
  let ended = false, lost = false;
  try {
    const res = await fetch(url, { method: "POST", headers: { "X-Chimera": "1", "Content-Type": "application/json" }, body: JSON.stringify(body), signal: ctl.signal });
    if (!res.ok) {
      const j = await res.json().catch(() => ({}));
      if (base !== undefined) chat.count = base; // nothing was saved
      reply.fail(j.error || "Couldn't send that.");
    } else {
      await readSSE(res, (ev) => { if (streamEnds(ev)) ended = true; reply.on(ev); });
      lost = !ended && !ctl.signal.aborted;
    }
  } catch {
    lost = !ctl.signal.aborted;
  }
  ctl.abort();
  // Once the reply had started it goes on in Chimera: pick it up again rather than call it lost.
  const started = my === streamSeq && chat.busy && chat.busy.id && chat.busy.id !== "starting";
  if (lost && !started) { reply.fail("Lost the connection to Chimera."); lost = false; }
  if (my === streamSeq) { chat.stream = null; setBusy(false); hydraTook(); }
  liveList();
  if (lost && my === streamSeq && chat.current) pickUpAgain(chat.current);
}

// opts.text is a message typed elsewhere than the message box (Change it), which stays as it
// is, its files too; opts.form, the box it was typed in, goes once it's sent. opts.edits asks
// for edits to the page (page_edit.go); opts.again is the message to send once more, to a model (byModel).
async function send(opts = {}) {
  const ta = $("#prompt");
  const own = opts.text === undefined; // the message box's
  const text = own ? ta.value.trim() : opts.text;
  const files = own ? chat.files.slice() : [];
  if (own && !files.length && text.length <= 280 && !text.includes("\n") && /^remember that\s+\S/i.test(text)) { // one short line: for your memory, not the model
    if (await rememberFromChat(text)) { ta.value = ""; autosize(); composeCalls(); }
    return;
  }
  if ((!text && !files.length && !opts.again) || chat.busy) return;
  const eng = attachEngine();
  const up = files.length > 0; // an engine's files, or pictures for any model: copied in first
  if (!attachFits(files)) { toast(attachHint(), true); return; } // the files it goes with: none from the message box for Change it
  if (!(files.length && !eng && !textGoes(files)) && needsModel()) return; // pictures with Best available may go to a Head
  const body = chatBody(opts.again ? { by_model: Number(opts.again.dataset.index) } : opts.edits ? { message: text, edits: true } : { message: text });
  const switches = { turnOff: chat.turnOff, describeOff: chat.describeOff, glbOff: chat.glbOff };
  if (eng && files.length) {
    if (switches.turnOff) body.turntables = false;
    if (switches.describeOff) body.describe = false;
    if (switches.glbOff) body.web_glb = false;
  }
  if (own) {
    ta.value = "";
    chat.files = [];
    chat.turnOff = chat.describeOff = chat.glbOff = false; // on again for the next message
    renderAttachments();
    autosize();
    composeCalls();
  } else if (opts.form) opts.form.remove(); // what was typed shows as your message from here
  const box = $("#messages"), ending = hydraEnding(); // your computers were stopped a moment ago (hydra.js)
  const wasEmpty = !!box.querySelector(".chat-empty");
  if (wasEmpty) { box.innerHTML = ""; chat.count = 0; }
  const base = chat.count;
  const mine = { role: "user", content: text, edit_ask: !!opts.edits };
  if (opts.again) { const { attached, attached_in, files_note, _session } = opts.again._m; Object.assign(mine, { attached, attached_in, files_note, _session }); }
  if (up) mine._files = files;
  if (up) mine._attaching = files.map((x) => ({ path: x.path, bytes: x.file.size, kind: isPicFile(x.file) || isPictureFile(x) ? "picture" : "", url: x.url }));
  const userEl = messageEl(mine, base);
  box.appendChild(userEl);
  const el = messageEl({ role: "assistant", status: "pending", content: "", think_level: body.thinking, offline: body.offline }, base + 1);
  box.appendChild(el);
  chat.count = base + 2;
  box.scrollTop = box.scrollHeight;
  syncRegen();
  const live = liveMessage(el);
  if (up) {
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
      ta.value = text; chat.files = files; Object.assign(chat, switches); renderAttachments(); autosize(); composeCalls();
      chat.busy = null; setBusy(false);
      toast(e.message, true);
      return;
    }
    chat.uploadCtl = null;
    const on = live.on;
    live.on = (ev) => { on(ev); if (ev.type === "started") refreshAttached(ev.session_id, base, userEl); };
  } else if (!files.length) {
    // The saved message shows the line on your notes it went with, if it had one (chat_notes.go).
    const on = live.on;
    live.on = (ev) => { on(ev); if (ev.type === "started") refreshAttached(ev.session_id, base, userEl); };
  }
  if (ending) waitLine(live, el, HYDRA_ENDING);
  else if (vmcAwaited(body.session_id)) vmcWaitLine(live, el); // Chimera waits for that picture first (up to a minute)
  else if (typeof programsAwaited === "function" && programsAwaited().length) waitLine(live, el, `Getting ${listWords(programsAwaited().map((p) => p.name))}'s tools…`); // programs.js
  if (body.session_id) { // stopped while Chimera readied it: never sent, so it goes back in the box
    chat.vmcStopped = "";
    const fail = live.fail;
    live.fail = (msg) => {
      if (chat.vmcStopped !== body.session_id) { fail(msg); return; }
      chat.vmcStopped = "";
      userEl.remove(); el.remove(); chat.count = base;
      if (wasEmpty) renderMessages(null);
      if (own) { ta.value = text; chat.files = files; Object.assign(chat, switches); renderAttachments(); autosize(); composeCalls(); }
      toast("Stopped: that message wasn't sent.");
    };
  }
  await postReply("/api/chat", body, live, base);
}

// Writes the last reply again, with the model and thinking picked now.
async function regenerate(el) {
  if (chat.busy || (!chat.current && !liveUnsaved(el)) || needsModel()) return;
  const asked = el.previousElementSibling;
  if (liveUnsaved(el) && asked && asked._m && asked._m.role === "user" && liveUnsaved(asked)) { sendUnsent(asked, asked._m.content); return; }
  const body = chatBody({ regenerate: true });
  const fresh = messageEl({ role: "assistant", status: "pending", content: "", think_level: body.thinking, offline: body.offline }, Number(el.dataset.index));
  const ending = hydraEnding(), live = liveMessage(fresh);
  el.replaceWith(fresh);
  if (ending) waitLine(live, fresh, HYDRA_ENDING);
  await postReply("/api/chat", body, live);
  if (!fresh.isConnected || !liveUnsaved(fresh)) return;
  fresh.replaceWith(el); // refused (another window has it written again, say): the reply it was stands, and the chat is looked at
  syncRegen();
  toast(fresh._m.error, true);
  liveMark("open");
}

// A tool made this reply, and a model may do it instead: the message it answered goes once more, with its files, and no tool is
// asked about it (by_model, GenManager.Start). What the tool made stays above it. (Not a message from before Dec 2 2026 that
// holds its picture itself.)
function canBeModels(el) {
  const m = el._m, asked = el.previousElementSibling, a = asked && asked._m;
  return !!(chat.current && m && m.plugin && m.plugin !== "chimera-surfaces" && m.status !== "pending" && a && a.role === "user" && !(a.files || []).length && !liveUnsaved(el) && !liveUnsaved(asked));
}
function byModel(el) {
  if (chat.busy) { toast("A reply is being written here. Send it once that's done.", true); return; }
  if (canBeModels(el)) send({ text: el.previousElementSibling._m.content || "", again: el.previousElementSibling });
}

// A message that never got into the chat (another window's came first, or the connection was gone) goes as a new one:
// what has its place there by now is somebody else's message, and the chat's last reply isn't its own.
function sendUnsent(el, text) {
  const { edit_ask: edits, _files: files } = el._m, said = el.nextElementSibling, ta = $("#prompt");
  if (chat.busy) { toast("A reply is being written here. Send it once that's done.", true); return; }
  if (files && (ta.value.trim() || chat.files.length)) { toast("Its files go with it from the message box: send or clear what's there first.", true); return; }
  if (said && liveUnsaved(said)) said.remove();
  el.remove();
  if (!files) { send({ text, edits }); return; }
  ta.value = text;
  chat.files = files;
  renderAttachments(); autosize(); composeCalls(); // seen there when it can't go as things are (another model is picked by now)
  send();
}

// Changes a message of yours and sends it again: what came after it goes, once Chimera has taken it.
const EDIT_SAYS = "The replies after it are replaced.", EDIT_NOT = "What your computers made after it would go with it. Copy this into a new message instead.";
function editMessage(el) {
  if (chat.busy || (!chat.current && !liveUnsaved(el))) return;
  const m = el._m, idx = Number(el.dataset.index);
  const bubble = $(".bubble", el);
  if (!bubble || el.classList.contains("editing")) return;
  el.classList.add("editing");
  const form = document.createElement("form");
  form.className = "edit-form";
  form.innerHTML = `<textarea class="field" rows="3"></textarea><div class="btn-row"><button class="btn small primary" type="submit">Send again</button><button class="btn small quiet" type="button" data-edit-cancel>Cancel</button><span class="fine">${EDIT_SAYS}</span></div>`;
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
    if (chat.busy) { toast("A reply is being written here. Send it once that's done.", true); return; } // the box stays, with what you typed
    const text = ta.value.trim();
    if (!text || $("[type=submit]", form).disabled || needsModel()) return; // (a run after it: syncRegen)
    if (liveUnsaved(el)) { sendUnsent(el, text); return; }
    const after = [], count = chat.count, ending = hydraEnding(); // what came after it, till Chimera has taken the change
    while (el.nextSibling) { after.push(el.nextSibling); el.nextSibling.remove(); }
    const user = messageEl({ role: "user", content: text, attached: m.attached, attached_in: m.attached_in, files_note: m.files_note, _session: m._session }, idx);
    el.replaceWith(user);
    const body = chatBody({ message: text, edit_at: idx });
    const reply = messageEl({ role: "assistant", status: "pending", content: "", think_level: body.thinking, offline: body.offline }, idx + 1);
    $("#messages").appendChild(reply);
    chat.count = idx + 2;
    // A message a compaction summed up: once it's taken, the chat goes to the model whole again
    // (Start), so nothing shows dimmed, and Change it looks at all of it.
    const live = liveMessage(reply), c = chat.sess && chat.sess.compact;
    if (ending) waitLine(live, reply, HYDRA_ENDING);
    if (c && idx < c.upto) {
      const on = live.on;
      live.on = (ev) => { on(ev); if (ev.type === "started" && chat.sess && chat.sess.compact === c) { chat.sess.compact = null; $$(".msg.compacted", $("#messages")).forEach((x) => x.classList.remove("compacted")); } };
    }
    await postReply("/api/chat", body, live);
    if (!reply.isConnected || !liveUnsaved(reply)) return;
    reply.replaceWith(...after); // refused (a reply is being written in another window, say): all is as it was, with the box and what's typed in it, and the chat is looked at
    user.replaceWith(el);
    chat.count = count;
    syncRegen();
    toast(reply._m.error, true);
    liveMark("open");
  });
}

// ---------- the visual memory (vmc_chat.go): Session's part, the strip under a reply, a round opened ----------
// A chat's visual memory (docs/vmc-plan.md, sections 4 and 7): after each reply Chimera pictures what the
// chat is working on the same way, notes what changed, and keeps what the person accepted from being
// changed, in a ledger in the chat's folder (.vmc, which only Chimera writes). The page shows it without
// being asked: under each reply the round it became, what changed and what broke (with Ask it to put it
// back); in Session the switch, the subject, every round as a filmstrip, what's settled and the targets;
// a round opened large, alone or beside another; and under a message of yours the brief it went with.
// A chat with the switch off shows only the switch. Part names, requests and change words are the
// model's and the person's: everything from the ledger is escaped. The parts that only turn the ledger's
// JSON into words and HTML come first (testdata/web_vmc_test.js runs them in Node); the page's glue after.
const vmcInt = (v) => { const n = Math.floor(Number(v)); return Number.isFinite(n) && n > 0 ? n : 0; };
const vmcTrim = (s) => String(s || "").trim().replace(/[\s.,;:]+$/, "");
// A request or a note made short: whole words, at most max characters, … where it was cut.
function vmcShort(s, max = 60) {
  s = String(s || "").replace(/\s+/g, " ").trim();
  if (s.length <= max) return s;
  const cut = s.slice(0, max - 1), at = cut.lastIndexOf(" ");
  return (at > max * 0.6 ? cut.slice(0, at) : cut).replace(/[\s.,;:]+$/, "") + "…";
}

// A round's pictures come from the chat's ledger through Chimera (vmc_chat.go's file route, pictures
// only): views/<view>.<pass>.png and changes/<view>.png under the round's number, a target under
// "targets". A URL Chimera gave for a round's view is used as it is when it's one of its own.
function vmcFileURL(sid, round, rel) {
  return `/api/sessions/${encodeURIComponent(sid || "")}/vmc/file/${encodeURIComponent(String(round))}/${String(rel || "").split("/").map(encodeURIComponent).join("/")}`;
}
const vmcOwnURL = (u) => typeof u === "string" && /^\/api\/sessions\/[^/?#]+\/vmc\/file\//.test(u);
function vmcViewURL(sid, r, view, pass = "clay") {
  const given = pass === "clay" && r && r.views && typeof r.views === "object" ? r.views[view] : "";
  return vmcOwnURL(given) ? given : vmcFileURL(sid, vmcInt(r && r.round), `views/${view}.${pass}.png`);
}
function vmcTargetURL(sid, t) {
  for (const u of [t && t.url, t && t.image]) if (vmcOwnURL(u)) return u;
  const name = String((t && t.image) || "").replace(/^targets\//, "");
  return name && !/^[a-z]+:|^\//i.test(name) ? vmcFileURL(sid, "targets", name) : "";
}
// The targets: as GET gives them (with their pictures' URLs), else the rig's.
const vmcTargets = (st) => ((st && Array.isArray(st.targets) && st.targets.length ? st.targets : (st && st.rig && st.rig.targets) || []).filter((t) => t && t.view));

// What GET /api/sessions/{id}/vmc gives, read: its rounds in order, a round by its number, the rig's
// views (the lead one first in the brief, `main`), the passes a person can look at (ids is Chimera's own),
// and the units a value set by hand is in.
const vmcRounds = (st) => ((st && st.rounds) || []).filter((r) => r && Number.isFinite(Number(r.round))).slice().sort((a, b) => Number(a.round) - Number(b.round));
const vmcRoundIn = (st, n) => vmcRounds(st).find((r) => Number(r.round) === n) || null;
const vmcNewest = (st) => { const rs = vmcRounds(st); return rs.length ? vmcInt(rs[rs.length - 1].round) : -1; };
function vmcViewNames(st) {
  const list = st && Array.isArray(st.views) && st.views.length ? st.views : (st && st.rig && st.rig.views) || [];
  return list.map((v) => String((v && typeof v === "object" ? v.name : v) || "")).filter(Boolean);
}
function vmcMain(st) {
  const vs = vmcViewNames(st);
  return String((st && (st.main || (st.rig && st.rig.main))) || vs[0] || "");
}
const VMC_PASSES = { clay: "Clay", parts: "Parts", look: "Look" };
function vmcPasses(st) {
  const p = ((st && Array.isArray(st.passes) && st.passes.length ? st.passes : st && st.rig && st.rig.passes) || []).filter((x) => VMC_PASSES[x]);
  return p.length ? p : ["clay"];
}
const vmcUnits = (st) => (/^(page|picture)$/.test(String((st && (st.kind || (st.rig && st.rig.kind))) || "")) ? "px" : "m");
// Whether a target picture alone gets each round a score (vmc_diff.go's vmcScoreNotes): a page's or a picture's
// does; a Blender subject's is scored only against an outline (chimera vmc target --outline), so in a chat its
// target is a picture the brief shows beside each round.
const vmcScoresTargets = (st) => /^(page|picture)$/.test(String((st && (st.kind || (st.rig && st.rig.kind))) || ""));
// The round a round was compared with: the newest kept before it (Chimera says, as base), else the one before.
function vmcBase(r, rounds) {
  if (r && r.base !== undefined && r.base !== null && Number.isFinite(Number(r.base))) return Number(r.base) >= 0 ? Math.floor(Number(r.base)) : -1;
  const n = vmcInt(r && r.round), before = (rounds || []).filter((x) => Number(x.round) < n && !x.rejected);
  return before.length ? vmcInt(before[before.length - 1].round) : n - 1;
}
function vmcScoreOf(r, view) {
  const v = r && r.score && typeof r.score === "object" ? Number(r.score[view]) : NaN;
  return Number.isFinite(v) ? Math.max(0, Math.min(1, v)) : null;
}
// Whether a reply's round is one of this ledger's. Chimera says which reply each of its rounds pictures
// (rounds[].message), which settles it for the reply at idx: a reply saved while round 0 was being made
// whose own snap came after it is this ledger's, though it's older than round 0. Otherwise by time: picking
// another subject starts a new ledger (the old one is kept beside it), so a reply written before this
// ledger's round 0 went with an older one, and its round number isn't this ledger's round of that number.
// A reply with no time (one just written here) is this ledger's.
function vmcOfLedger(st, m, idx) {
  const n = vmcInt(m && (m.vmc_round || (m._vmc && m._vmc.round)));
  if (n && Number.isInteger(idx) && idx >= 0 && vmcRounds(st).some((r) => vmcInt(r.round) === n && Number(r.message) === idx)) return true;
  const r0 = vmcRoundIn(st, 0), began = r0 ? Date.parse(r0.at) : NaN, at = m ? Date.parse(m.at) : NaN;
  return !(began > 0 && at > 0 && at < began); // Go's zero time ("0001-01-01…") is no time
}
// A reply's round as the page has it: from the ledger (GET …/vmc), with what the reply's vmc event said
// where the ledger hasn't been read yet.
function vmcRoundFor(st, n, ev) {
  const r = vmcRoundIn(st, n), e = ev && vmcInt(ev.round) === n ? ev : null;
  if (r && e) return { ...e, ...r, views: { ...(e.views || {}), ...(r.views || {}) } };
  return r || e || { round: n };
}

// ---- words ----
// A change as one line: the part's name as it is, what was measured, and whether it was asked for. Only a
// request that named parts (by their names, or marked up) marks the rest as not asked: in a round asked for
// nothing in particular ("build an excavator", "go on", a model's own round) nothing is marked.
const vmcHadAsk = (r) => !!(r && ((r.asked && ((r.asked.parts || []).length || (r.asked.markup || []).length)) || (r.changes || []).some((c) => c && c.asked)));
function vmcChangeText(c, hadAsk) {
  const words = vmcShort(c.words || c.kind || "changed", 140);
  return `${c.part || "?"} ${words}${c.asked ? " (asked)" : c.followed ? ` (with ${c.followed})` : hadAsk ? " (not asked)" : ""}`;
}
function vmcChangeHTML(c, hadAsk) {
  const words = vmcShort(c.words || c.kind || "changed", 140);
  const tag = c.asked ? ` <span class="vmc-asked">(asked)</span>` : c.followed ? ` <span class="vmc-with">(with <bdi>${esc(c.followed)}</bdi>)</span>` : hadAsk ? ` <span class="vmc-na">(not asked)</span>` : "";
  return `<span class="vmc-ch"><bdi class="vmc-part">${esc(c.part || "?")}</bdi> ${esc(words)}${tag}</span>`;
}
// What changed, in a line or two: what the person asked for first, then the rest, then what moved with
// another part, as many as fit in about 150 characters (one at least), and how many more. A part changed
// in more ways than one is one item: "Boom moved 0.10 m along +X, X size 2.40 to 1.80 m".
const VMC_LINE_MAX = 150;
function vmcByPart(order) {
  const out = [], at = new Map();
  for (const c of order) {
    const key = `${c.part}\u0000${c.asked ? "a" : c.followed ? `f${c.followed}` : "n"}`;
    if (!at.has(key)) { at.set(key, out.length); out.push({ ...c, words: [] }); }
    const w = vmcShort(c.words || c.kind || "changed", 140);
    if (!out[at.get(key)].words.includes(w)) out[at.get(key)].words.push(w);
  }
  return out.map((c) => ({ ...c, words: c.words.join(", ") }));
}
function vmcChangesLine(changes, hadAsk, room = VMC_LINE_MAX) {
  const list = (changes || []).filter((c) => c && typeof c === "object");
  const order = vmcByPart(list.filter((c) => c.asked).concat(list.filter((c) => !c.asked && !c.followed), list.filter((c) => !c.asked && c.followed)));
  const shown = [];
  let len = "Changed: ".length;
  for (const c of order) {
    const n = vmcChangeText(c, hadAsk).length + (shown.length ? 3 : 0);
    if (shown.length && len + n > room) break;
    shown.push(c);
    len += n;
  }
  const more = order.length - shown.length;
  return {
    shown: shown.length, more,
    text: shown.length ? `Changed: ${shown.map((c) => vmcChangeText(c, hadAsk)).join(" · ")}${more ? ` · ${more} more` : ""}` : "",
    html: shown.map((c) => vmcChangeHTML(c, hadAsk)).join(`<span class="vmc-dot"> · </span>`) + (more ? `<span class="vmc-more"> · ${more} more</span>` : ""),
  };
}
// The words Ask it to put it back puts in the message box (it doesn't send them): the part, the round it
// was settled in with what was asked then, and what round n did to it, in the person's own voice.
const VMC_DID = { moved: "moved it", turned: "turned it", rotated: "rotated it", resized: "resized it", scaled: "scaled it", reshaped: "reshaped it",
  repainted: "repainted it", recolored: "recolored it", recoloured: "recoloured it", restyled: "restyled it", retexted: "changed its text",
  renamed: "renamed it", removed: "removed it", deleted: "deleted it", added: "added it", mirrored: "mirrored it", flipped: "flipped it", hidden: "hid it", shown: "showed it" };
// What a round did to a part, in the person's voice: "turned 180° about Z" is "turned it 180° about Z", and each
// change after the first as well ("moved it 0.10 m along +X and resized it (X size 2.40 to 1.80 m)"): a change
// said with a colon ("resized: X size …") has its amounts in brackets.
const VMC_DID_RE = new RegExp(`(^|, | and )(${Object.keys(VMC_DID).join("|")})\\b(:?)`, "gi");
function vmcDidIt(change) {
  const w = vmcTrim(change), first = /^([A-Za-z]+)/.exec(w);
  if (!w) return "changed it";
  if (!first || !VMC_DID[first[1].toLowerCase()]) return `changed it (${w})`;
  const at = [...w.matchAll(VMC_DID_RE)];
  let out = "";
  at.forEach((m, i) => {
    const rest = w.slice(m.index + m[0].length, i + 1 < at.length ? at[i + 1].index : w.length);
    const did = VMC_DID[m[2].toLowerCase()];
    out += m[1] + (m[3] ? `${did} (${rest.trim()})` : did + rest);
  });
  return out;
}
function vmcPutBackWords(b, n) {
  const asked = String((b && b.request) || "").trim() ? ` ("${vmcShort(b.request, 200)}")` : "";
  if (b && b.empty) { // a space kept empty (vmc_grid.go): what fills it comes out
    const why = String(b.request || "").trim() && b.request !== "kept empty by hand" ? ` ("${vmcShort(b.request, 200)}")` : "";
    return `Clear the space "${b.empty}" again: I kept it empty in round ${vmcInt(b.since)}${why}, and in round ${vmcInt(n)} ${vmcTrim(b.change) || "something"} filled it.`;
  }
  return `Put ${b.part} back the way it was in round ${vmcInt(b.since)}${asked}: it was settled then, and round ${vmcInt(n)} ${vmcDidIt(b.change)}.${b.back ? " That takes it back toward how it was before I asked." : ""}`;
}
const vmcBrokenOf = (r) => ((r && r.broken) || []).filter((b) => b && typeof b === "object" && b.part);
// undone: the round wasn't kept and Chimera put the files back, so there's nothing to ask for.
function vmcBrokenHTML(b, i, undone) {
  const asked = String(b.request || "").trim() ? ` (“${esc(vmcShort(b.request, 80))}”)` : "";
  if (b.empty) { // a space kept empty that something now fills
    const why = String(b.request || "").trim() && b.request !== "kept empty by hand" ? ` (“${esc(vmcShort(b.request, 80))}”)` : "";
    return `<div class="vmc-broke"><span class="led brick"></span><span class="vmc-broke-words">Filled a space kept empty, <bdi class="vmc-part">“${esc(b.empty)}”</bdi>: ${esc(vmcTrim(b.change) || "something")}. It was kept empty in round ${vmcInt(b.since)}${why}.${undone ? " Chimera put it back." : ""}</span>`
      + (undone ? "" : `<button type="button" class="btn small" data-vmc-act="putback" data-vmc-i="${i}" title="Put the words in the message box, to send as they are or change">Ask it to clear it</button>`) + `</div>`;
  }
  return `<div class="vmc-broke"><span class="led brick"></span><span class="vmc-broke-words">Broke a settled part: <bdi class="vmc-part">${esc(b.part || "?")}</bdi> ${esc(vmcTrim(b.change) || "changed")}. It was settled in round ${vmcInt(b.since)}${asked}${b.back ? ", and this takes it back toward how it was before" : ""}.${undone ? " Chimera put it back." : ""}</span>`
    + (undone ? "" : `<button type="button" class="btn small" data-vmc-act="putback" data-vmc-i="${i}" title="Put the words in the message box, to send as they are or change">Ask it to put it back</button>`) + `</div>`;
}

// ---- back and forth (the cube grid, vmc_grid.go) ----
// A place the round put back as an earlier round had it, after it was otherwise in between: amber, with how
// many times, since when and the round it's as again in its tooltip. The ones the request asked for say so.
const vmcOrdinal = (n) => { const k = vmcInt(n), t = k % 100, e = k % 10; return `${k}${t >= 11 && t <= 13 ? "th" : e === 1 ? "st" : e === 2 ? "nd" : e === 3 ? "rd" : "th"}`; };
const vmcBacksOf = (r) => ((r && r.back_and_forth) || []).filter((x) => x && typeof x === "object").slice().sort((a, b) => (a.asked ? 1 : 0) - (b.asked ? 1 : 0));
function vmcBackWords(bf) {
  const parts = (bf.parts || []).filter(Boolean).slice(0, 3);
  const around = parts.length ? `around ${listWords(parts.map((p) => `<bdi class="vmc-part">${esc(p)}</bdi>`))}` : "in the cube grid";
  return `Back and forth ${around}, the ${vmcOrdinal(Math.max(1, vmcInt(bf.times)))} time${bf.asked ? ", as asked" : ""}`;
}
function vmcBackTip(bf) {
  const since = Number.isInteger(bf.since) && bf.since >= 0 ? ` since round ${bf.since}` : "";
  return `As in round ${vmcInt(bf.back)} again: it has gone back and forth ${vmcInt(bf.times) === 1 ? "once" : `${vmcInt(bf.times)} times`}${since}.${bf.asked ? " The request asked about it." : " The next message's brief asks the model which version you want."}`;
}
function vmcBackHTML(r) {
  const backs = vmcBacksOf(r);
  if (!backs.length) return "";
  const shown = backs.slice(0, 2), more = backs.length - shown.length;
  return shown.map((bf) => `<div class="vmc-back${bf.asked ? " asked" : ""}" title="${esc(vmcBackTip(bf))}"><span class="led ${bf.asked ? "off" : "amber"}"></span><span class="vmc-back-words">${vmcBackWords(bf)}${more && bf === shown[shown.length - 1] ? `<span class="vmc-more"> · ${more} more</span>` : ""}</span></div>`).join("");
}

// ---- the strip under a reply ----
// The main view of the round the reply became, its number, what changed in a line or two, each settled
// part it broke in red with Ask it to put it back, Not kept when the ratchet undid it, and the score when
// the view has a target. o: { sid, main, base (the round it was compared with), page (the subject is a reply's
// page, which isn't written back: a round not kept still asks for what it broke) }.
const VMC_NOT_KEPT_PAGE = "It broke a settled part or looked less like the target, so it isn't kept: the next round is compared with the last round kept.";
// What the ratchet's undo of a round did (its put_back, vmc_chat.go): Chimera puts back only what the reply
// wrote itself, so a round not kept may have had nothing put back, or only some of its files.
function vmcUndoneWords(r) {
  const pb = r && r.put_back, files = ((pb && pb.files) || []).map((f) => f && f.path).filter(Boolean), left = ((pb && pb.left) || []).filter((f) => f && f.path);
  const head = "It broke a settled part or looked less like the target, so Chimera didn't keep it";
  if (files.length && !left.length) return `${head}: ${listWords(files)} ${files.length === 1 ? "is" : "are"} back as round ${vmcInt(pb.back)} had ${files.length === 1 ? "it" : "them"}.`;
  if (files.length) return `${head}: ${listWords(files)} went back; ${listWords(left.map((f) => f.path))} stayed as ${left.length === 1 ? "it was" : "they were"}.`;
  return `${head}, and put nothing back${pb && pb.why ? ` (${vmcTrim(pb.why)})` : left.length ? ": the reply didn't write it itself" : ""}.`;
}
// Whether a round's undo put back everything it changed: then what it broke is back, and there's nothing to ask for.
const vmcAllBack = (r) => !!(r && r.put_back && (r.put_back.files || []).length && !(r.put_back.left || []).length);
const VMC_SCORE = "How closely the main view matches its target: 1 is the same outline.";
function vmcStripHTML(r, o = {}) {
  if (!r) return "";
  const n = vmcInt(r.round), main = o.main || Object.keys(r.views || {})[0] || "", broken = vmcBrokenOf(r);
  const score = main ? vmcScoreOf(r, main) : null, base = Number.isFinite(o.base) ? o.base : n - 1;
  const head = [`<b>Round ${n}</b>`];
  if (r.rejected) head.push(`<span class="vmc-tag no" title="${esc(o.page ? VMC_NOT_KEPT_PAGE : vmcUndoneWords(r))}">Not kept</span>`);
  else if (r.best) head.push(`<span class="vmc-tag best" title="The best score against the target so far">Best so far</span>`);
  if (score !== null) head.push(`<span class="vmc-score" title="${esc(VMC_SCORE)}">Score ${score.toFixed(2)}</span>`);
  const ch = vmcChangesLine(r.changes, vmcHadAsk(r));
  const what = ch.shown ? `<div class="vmc-line">Changed: ${ch.html}</div>`
    : `<div class="vmc-line quiet">${n === 0 ? "The starting point." : `Nothing changed${base >= 0 ? ` since round ${base}` : ""}.`}</div>`;
  const pic = main ? `<button type="button" class="vmc-thumb" data-vmc-act="open" data-vmc-round="${n}" title="Open round ${n}"><img class="vmc-img" src="${esc(vmcViewURL(o.sid, r, main))}" alt="${esc(`Round ${n}, the ${main} view`)}" loading="lazy" draggable="false"></button>` : "";
  const undone = !!r.rejected && !o.page && vmcAllBack(r);
  const back = r.rejected ? "" : vmcBackHTML(r), seesaw = vmcBacksOf(r).some((x) => !x.asked) && !r.rejected;
  return `<div class="vmc-strip${broken.length ? " bad" : seesaw ? " seesaw" : ""}${r.rejected ? " rejected" : ""}${pic ? "" : " no-pic"}">${pic}<div class="vmc-main"><div class="vmc-head">${head.join("")}</div>${what}${back}${broken.map((b, i) => vmcBrokenHTML(b, i, undone)).join("")}</div></div>`;
}
// A reply whose snap found nothing new: the round an earlier reply became, given back.
const vmcSameHTML = (n) => `<div class="vmc-strip same"><span class="vmc-line quiet">Nothing changed since round ${vmcInt(n)}.</span></div>`;
// Which reply is being pictured now: the one Chimera says (snapping_message: -1 for round 0 or a snap by
// hand), else, for a Chimera that doesn't say, the newest reply with no round yet. replies: [{ idx, round,
// pending }] in order; forced: a Picture it now from this window is running.
function vmcPicturing(st, replies, forced) {
  if (!st || !st.snapping) return -1;
  if (Number.isInteger(st.snapping_message)) return st.snapping_message;
  const last = (replies || [])[(replies || []).length - 1];
  return !forced && vmcNewest(st) >= 0 && last && !last.pending && !last.round ? last.idx : -1;
}
// While a reply's work is being pictured.
function vmcPendingHTML(subject) {
  const s = String(subject || ""), name = s === "reply-page" ? "the page" : s.split("/").pop();
  return `<div class="vmc-strip pending"><span class="chi-led" data-state="loading" aria-hidden="true"></span><span>Picturing${name ? ` ${esc(name)}` : ""}…</span></div>`;
}

// ---- Session → Visual memory ----
// Every round of the main view, oldest first, small, with its number: a round that broke a settled part
// marked red, one where a part settled marked ice, one the ratchet didn't keep crossed and dimmed, the best
// ringed. A click opens it. o: { sid, main, current }.
function vmcNames(list, most = 3) {
  const names = [...new Set((list || []).filter(Boolean).map(String))];
  return listWords(names.slice(0, most).concat(names.length > most ? [`${names.length - most} more`] : []));
}
function vmcFilmHTML(rounds, o = {}) {
  if (!(rounds || []).length) return "";
  const tiles = rounds.map((r) => {
    const n = vmcInt(r.round), broken = (r.broken || []).map((b) => b && b.part), settled = r.settled || [];
    const cls = ["vmc-tile"], said = [`Round ${n}`];
    if (broken.length) { cls.push("broken"); said.push(`broke ${vmcNames(broken)}`); }
    else if (settled.length) cls.push("settled");
    if (settled.length) said.push(`settled ${vmcNames(settled)}`);
    if (r.rejected) { cls.push("rejected"); said.push("not kept"); }
    else if (r.best) { cls.push("best"); said.push("the best so far"); }
    if (n === o.current) cls.push("current");
    return `<button type="button" class="${cls.join(" ")}" data-vmc-act="open" data-vmc-round="${n}" title="${esc(said.join(", "))}" aria-label="${esc(said.join(", "))}"><img class="vmc-img" src="${esc(vmcViewURL(o.sid, r, o.main))}" alt="" loading="lazy" draggable="false"><span class="vmc-n">${n}</span>${r.rejected ? `<span class="vmc-x" aria-hidden="true">×</span>` : ""}</button>`;
  });
  return `<div class="vmc-film" role="group" aria-label="${esc(`Every round of the ${o.main} view`)}">${tiles.join("")}</div>`;
}
// What's settled: each part (or a value set by hand), since when, the request it answered, whether it
// holds; × unsettles it. units: "m" or "px".
function vmcValueWords(s, units) {
  const unit = /^angle/.test(String(s.key)) ? "°" : ` ${units}`, fmt = (v) => String(+Number(v || 0).toFixed(3));
  return `${s.key} ${fmt(s.want)}${unit}${Number(s.tol) ? ` ± ${fmt(s.tol)}${unit}` : ""}`;
}
function vmcSettledHTML(list, units = "m") {
  list = (list || []).filter((s) => s && s.part);
  if (!list.length) return `<p class="rail-note">Nothing settled yet. A part settles once it's fixed on your request and your next message doesn't ask about it again, or when you settle it yourself.</p>`;
  return `<ul class="vmc-settled">${list.map((s) => {
    const broken = s.state === "broken", space = s.empty && typeof s.empty === "object" ? String(s.empty.name || "") : "";
    if (space) { // a space kept empty (vmc_grid.go): unsettled as empty:NAME
      const why = String(s.request || "").trim() && s.request !== "kept empty by hand" ? `“${esc(vmcShort(s.request, 48))}”` : "";
      const between = (s.empty.between || []).length === 2 ? `between ${listWords(s.empty.between.map((p) => `<bdi>${esc(p)}</bdi>`))}` : "";
      const state = broken ? `<span class="err">something fills it${s.broken_in ? ` since round ${vmcInt(s.broken_in)}` : ""}</span>` : "empty";
      const more = [between, why, state].filter(Boolean).join(" · ");
      return `<li class="vmc-space${broken ? " broken" : ""}"><span class="led ${broken ? "brick" : "ice"}"></span><span class="nm" title="${esc(`The space ${space}, kept empty`)}">Space <bdi>“${esc(space)}”</bdi></span><span class="how">kept empty since round ${vmcInt(s.since)}</span>`
        + `<button type="button" class="vmc-x-btn" data-vmc-act="unsettle" data-vmc-part="${esc(s.part)}" data-vmc-space="${esc(space)}" aria-label="${esc(`Stop keeping ${space} empty`)}" title="Stop keeping it empty: anything may go there again">${CHI_CLOSE}</button><span class="vmc-req">${more}</span></li>`;
    }
    const req = String(s.request || "").trim() ? `“${esc(vmcShort(s.request, 48))}”` : s.by === "hand" ? "settled by hand" : "";
    const state = broken ? `<span class="err">broken${s.broken_in ? ` in round ${vmcInt(s.broken_in)}` : ""}</span>` : "holds";
    const more = [s.key ? esc(vmcValueWords(s, units)) : "", req, state].filter(Boolean).join(" · ");
    return `<li${broken ? ' class="broken"' : ""}><span class="led ${broken ? "brick" : "ice"}"></span><span class="nm" title="${esc(s.part)}"><bdi>${esc(s.part)}</bdi></span><span class="how">since round ${vmcInt(s.since)}</span>`
      + `<button type="button" class="vmc-x-btn" data-vmc-act="unsettle" data-vmc-part="${esc(s.part)}" aria-label="${esc(`Unsettle ${s.part}`)}" title="Unsettle it: it's free to change again">${CHI_CLOSE}</button><span class="vmc-req">${more}</span></li>`;
  }).join("")}</ul>`;
}
// Parts fixed on the person's request that settle unless the next message asks about them again.
function vmcCandidatesHTML(list) {
  const names = [...new Set((list || []).map((c) => c && c.part).filter(Boolean).map(String))];
  if (!names.length) return "";
  const shown = names.slice(0, 6).map((n) => `<bdi>${esc(n)}</bdi>`), more = names.length - shown.length, one = names.length === 1;
  return `<p class="rail-note vmc-cands">Fixed on your request: ${listWords(shown.concat(more ? [`${more} more`] : []))}. ${one ? "It settles" : "They settle"} unless your next message asks about ${one ? "it" : "them"} again.</p>`;
}
// The status line: the round and its counts, or the round being pictured.
function vmcStatusWords(st) {
  const last = vmcNewest(st), settled = ((st && st.settled) || []).filter((s) => s && s.part && !s.empty), broken = ((st && st.settled) || []).filter((s) => s && s.part && s.state === "broken").length;
  if (st && st.snapping) return last < 0 ? "Picturing round 0, the starting point…" : `Picturing round ${last + 1}…`;
  if (last < 0) return "No rounds yet.";
  return `Round ${last} · ${settled.length ? `${settled.length} settled` : "nothing settled"}${broken ? ` · ${broken} broken` : ""}`;
}
const vmcSubjectOf = (x) => (x && typeof x === "object" ? { path: String(x.path || x.subject || x.name || ""), kind: String(x.kind || "") } : { path: String(x || ""), kind: "" });
const vmcSubjectName = (p) => (p === "reply-page" ? "The page in its replies" : p);
// Session's part. st: the chat's visual memory as GET …/vmc gives it (null until it's read). o: { sid,
// on, legacy (a chat from before notes), fresh (a chat not made yet), starting (its first reply isn't done),
// err, busy, ratchet }.
function vmcRailHTML(st, o = {}) {
  if (o.legacy || (st && st.old)) {
    return `<p class="rail-note">Update this chat first: a chat from before notes can't keep a visual memory. Updating it starts it again with Chimera's note, the tools and your notes as they are now.</p>
      <div class="rail-btns"><button type="button" class="btn small" data-rail-act="update">Update this chat…</button></div>`;
  }
  const sw = `<label class="check"><input type="checkbox" id="rail-vmc-on"${o.on ? " checked" : ""}${o.busy ? " disabled" : ""}><span>Keep a visual memory</span></label>
    <p class="rail-note">After each reply, Chimera pictures what it's working on the same way, notes what changed, and keeps what you accepted from being changed.</p>`;
  if (!o.on) return sw;
  if (o.fresh || o.starting) return sw + `<p class="rail-note">It starts once this chat's first reply is done.</p>`;
  if (o.err) return sw + `<p class="rail-note err">Couldn't read it: ${esc(o.err)}</p><div class="rail-btns"><button type="button" class="btn small quiet" data-vmc-act="reload">Try again</button></div>`;
  if (!st) return sw + `<p class="rail-note">Loading…</p>`;
  const subjects = (st.subjects || []).map(vmcSubjectOf).filter((x) => x.path), cur = String(st.subject || "");
  let h = sw;
  if ((!cur || st.waiting) && !subjects.length) {
    h += `<p class="vmc-wait">Waiting for something to picture</p><p class="rail-note">A .blend file, a Blender script, a page, a 3D model or a picture in the chat's folder, or a page in a reply: the first that appears after a reply.</p>`;
  } else {
    const opts = (cur && !subjects.some((x) => x.path === cur) ? [{ path: cur }] : []).concat(subjects);
    h += `<label class="vmc-subject"><span>Subject</span><select class="field" data-vmc="subject"${o.busy || st.snapping ? " disabled" : ""}>`
      + `${cur ? "" : `<option value="" selected>Pick one…</option>`}${opts.map((x) => `<option value="${esc(x.path)}"${x.path === cur ? " selected" : ""}>${esc(vmcSubjectName(x.path))}</option>`).join("")}</select></label>`;
  }
  const rounds = vmcRounds(st), main = vmcMain(st);
  if (cur || rounds.length || st.snapping) {
    h += `<div class="vmc-status"><span>${st.snapping ? `<span class="chi-led" data-state="loading" aria-hidden="true"></span>` : ""}${esc(vmcStatusWords(st))}</span>`
      + `${cur && !st.snapping ? `<button type="button" class="btn small quiet" data-vmc-act="snap"${o.busy ? " disabled" : ""} title="Picture it now, without waiting for a reply: for changes you made yourself">Picture it now</button>` : ""}</div>`;
  }
  if (st.error) h += `<p class="rail-note warn">${esc(st.error)}${noBrowser(st.error)}</p>`;
  if (rounds.length && main) h += `<div class="rail-group"><div class="rail-sub">Rounds, ${esc(main)} view</div>${vmcFilmHTML(rounds, { sid: o.sid, main })}</div>`;
  if (!rounds.length) return h;
  const parts = (st.parts || []).filter(Boolean);
  const grid = !!(st.rig && st.rig.grid); // a Blender subject's cube grid (vmc_grid.go): spaces are kept empty in it
  h += `<div class="rail-group"><div class="rail-sub">Settled</div>${vmcSettledHTML(st.settled, vmcUnits(st))}${vmcCandidatesHTML(st.candidates)}`
    + `<div class="rail-btns"><button type="button" class="btn small quiet" data-vmc-act="settle"${parts.length && !o.busy ? "" : " disabled"}>Settle a part…</button>`
    + `${grid ? `<button type="button" class="btn small quiet" data-vmc-act="keep-empty"${parts.length && !o.busy ? "" : " disabled"} title="A space that should stay empty, such as between two parts: a later round that fills it is caught">Keep a space empty…</button>` : ""}</div></div>`;
  const targets = vmcTargets(st);
  const rows = vmcViewNames(st).map((v) => {
    const t = targets.find((x) => x.view === v), u = t ? vmcTargetURL(o.sid, t) : "";
    return `<li class="vmc-target" data-vmc-view="${esc(v)}"><span class="vmc-tpic">${u ? `<img class="vmc-img" src="${esc(u)}" alt="${esc(`The target for ${v}`)}" loading="lazy" draggable="false">` : `${chi("image", "vmc-none")}`}</span>`
      + `<span class="nm"><bdi>${esc(v)}</bdi>${t && t.note ? `<small>${esc(vmcShort(t.note, 80))}</small>` : ""}</span>`
      + `<button type="button" class="btn small quiet" data-vmc-act="target" data-vmc-view="${esc(v)}"${o.busy ? " disabled" : ""}>${t ? "Change…" : "Add a target…"}</button></li>`;
  });
  if (rows.length) h += `<div class="rail-group"><div class="rail-sub">Targets</div><ul class="vmc-targets">${rows.join("")}</ul><p class="rail-note">A photo or drawing of how a view should look: ${vmcScoresTargets(st) ? "each round is scored against it" : "the brief shows it beside each round"}. Add one from a file, or drop it on its view.</p></div>`;
  h += `<label class="check"><input type="checkbox" id="rail-vmc-ratchet"${o.ratchet ? " checked" : ""}${o.busy ? " disabled" : ""}><span>Keep only rounds that don't go backwards</span></label>
    <p class="rail-note">A round that breaks a settled part or looks less like the target is undone.</p>`;
  return h;
}

// ---- under a message of yours ----
// The brief a message went with, folded: its words and the pictures that went (vmc_line, vmc_pictures).
function vmcSentHTML(m, sid) {
  if (!m || !m.vmc_line) return "";
  const first = String(m.vmc_line).split("\n")[0], round = /\bround (\d+)\b/i.exec(first);
  const pics = (m.vmc_pictures || []).filter((p) => p && p.sum), tokens = pics.reduce((n, p) => n + (Number(p.tokens) || 0), 0);
  const pictures = pics.length && sid ? `<div class="vmc-sent-pics">${pics.map((p, i) => {
    const u = `/api/files/${encodeURIComponent(sid)}/${encodeURIComponent(p.sum)}`;
    return `<a href="${esc(u)}" target="_blank" rel="noopener"><img src="${esc(u)}" alt="${esc(`Picture ${p.n || i + 1} of the brief`)}" loading="lazy"></a>`;
  }).join("")}</div><p class="fine">${pics.length === 1 ? "The picture" : `The ${pics.length} pictures`} went with it as pictures${tokens ? `, about ${fmtNum(tokens)} tokens of the model's window` : ""}.</p>` : "";
  return `<details class="att-told vmc-sent"><summary>Sent with the visual memory${round ? ` (round ${round[1]})` : ""}</summary><pre>${esc(m.vmc_line)}</pre>${pictures}</details>`;
}

// ---- a long task's rounds, on its card (hydra_vmc.go) ----
// In a chat with the visual memory on, a long task in looping mode keeps one of its own: a line a round
// (TaskRecord.vmc, ready-made words such as "Round 3 · 2 settled · 1 broken"), lit as the check lines are:
// pulsing while it's pictured, red when it broke a settled part or wasn't kept, off when it couldn't be
// pictured; what went wrong folded under it. Nothing for a task without one.
function vmcTaskLines(t) {
  const rows = ((t && t.vmc) || []).filter((c) => c && typeof c === "object" && c.line);
  if (!rows.length) return "";
  const items = rows.map((c) => {
    const broken = (c.broken || []).filter(Boolean);
    const led = c.snapping ? "ice pulse" : broken.length || c.refused ? "brick" : Number(c.ledger) < 0 ? "off" : "ice";
    const names = broken.length ? ` (${listWords(broken.slice(0, 4).map((p) => `<bdi>${esc(p)}</bdi>`).concat(broken.length > 4 ? [`${broken.length - 4} more`] : []))})` : "";
    const why = c.error ? `<details class="check-out"><summary>Why</summary><pre>${esc(c.error)}</pre></details>` : "";
    return `<li><span class="led ${led}"></span><div>Visual memory: ${esc(c.line)}${names}${why}</div></li>`;
  }).join("");
  return `<ul class="plan-checks vmc-task">${items}</ul>`;
}

// ---- what the brief takes of the window (vmc_chat_brief.go) ----
// Whether a message's brief still goes as Chimera sends the chat now: a compaction drops the brief of every
// message from before it, since the next message's brief covers them (briefAfter: kept only when the
// message is newer than the compaction).
function vmcBriefSent(m, comp) {
  if (!m || !(m.vmc_line || (m.vmc_pictures || []).length)) return false;
  const c = comp && comp.at ? Date.parse(comp.at) : NaN;
  return !(c > 0) || Date.parse(m.at) > c;
}
// The newest of these messages whose brief has pictures: only its pictures go with the chat (an older brief's
// words go as they went, its pictures don't: vmc_chat_brief.go's briefPicturesNewest). null for none.
function vmcNewestBriefPics(msgs) {
  for (let i = (msgs || []).length - 1; i >= 0; i--) {
    const m = msgs[i];
    if (m && m.role === "user" && (m.vmc_pictures || []).some((p) => p && p.sum)) return m;
  }
  return null;
}
// A model's size in billions of parameters, as Chimera reads it (briefModelParams): params_b or its
// param_size ("27.8B", "600M"), else the size in its name ("qwen3.8:27b").
function vmcParamsB(m) {
  const scale = { B: 1, M: 0.001, K: 0.000001, T: 1000 };
  const size = /^\s*([0-9]+(?:\.[0-9]+)?)\s*([BMKT])?\s*$/i.exec(String((m && m.param_size) || ""));
  const b = Math.max(Number(m && m.params_b) || 0, size ? Number(size[1]) * scale[(size[2] || "B").toUpperCase()] : 0);
  if (b > 0) return b;
  const named = /[:\-_](\d+(?:\.\d+)?)b\b/.exec(String((m && m.name) || "").toLowerCase());
  return named ? Number(named[1]) : 0;
}
// Whether the model a message goes to gets the brief's pictures (briefBudget): an engine whose chat sees,
// or an Ollama model picked by name that sees, of 20B parameters or more, on a computer whose Chimera takes
// pictures. Best available never does: its model isn't known until the network picks it. The others get the
// brief's words alone, with nothing in the pictures' place. picked: pickedOllama's answer.
const VMC_BRIEF_PARAMS = 20;
function vmcBriefGetsPictures(sees, engine, picked) {
  if (engine) return sees === true;
  if (!picked || !picked.m || picked.noPictures) return false;
  return (picked.m.caps || []).includes("vision") && vmcParamsB(picked.m) >= VMC_BRIEF_PARAMS;
}

// ---- a round, opened ----
// Stepping through rounds: the round before (dir -1) or after (+1) n among those there are; n itself at
// either end. A round that isn't there steps to the nearest one that way.
function vmcStep(rounds, n, dir) {
  const ns = [...new Set((rounds || []).map((r) => vmcInt(r && r.round)))].sort((a, b) => a - b);
  if (!ns.length) return n;
  const i = ns.indexOf(n);
  if (i >= 0) return ns[Math.max(0, Math.min(ns.length - 1, i + (dir > 0 ? 1 : -1)))];
  const to = dir > 0 ? ns.find((x) => x > n) : [...ns].reverse().find((x) => x < n);
  return to === undefined ? n : to;
}
// A view's shape as the rig makes it ("1024 / 640"), so its picture's box has it; "" when it isn't known.
function vmcAspect(st, view) {
  const v = ((st && st.rig && st.rig.views) || []).find((x) => x && x.name === view), w = vmcInt(v && v.width), h = vmcInt(v && v.height);
  return w && h ? `${w} / ${h}` : "";
}
// One side of a round opened: the view in the pass picked, or the picture of what changed (changes/).
function vmcFigureHTML(st, sid, n, view, pass, changes) {
  const r = vmcRoundIn(st, n) || { round: n }, ar = vmcAspect(st, view);
  const given = changes && r.outlined && typeof r.outlined === "object" ? r.outlined[view] : "";
  const src = changes ? (vmcOwnURL(given) ? given : vmcFileURL(sid, n, `changes/${view}.png`)) : vmcViewURL(sid, r, view, pass);
  const what = changes ? "what changed" : (VMC_PASSES[pass] || pass).toLowerCase();
  const tags = [r.rejected ? "not kept" : r.best ? "the best so far" : "", (r.broken || []).length ? "broke a settled part" : ""].filter(Boolean);
  return `<figure class="vd-fig"><div class="vd-pic"${ar ? ` style="--ar: ${ar}"` : ""}><img class="vmc-img" src="${esc(src)}" alt="${esc(`Round ${n}, ${view}, ${what}`)}" draggable="false"></div>`
    + `<figcaption>Round ${n} · ${esc(view)} · ${esc(what)}${tags.length ? ` · ${esc(tags.join(", "))}` : ""}</figcaption></figure>`;
}
// What a round was asked and what it did, in words under its pictures.
function vmcRoundWordsHTML(st, r) {
  const out = [], a = r.asked || {}, n = vmcInt(r.round), changes = (r.changes || []).filter((c) => c && typeof c === "object"), hadAsk = vmcHadAsk(r);
  const by = a.by === "markup" || (a.markup || []).length ? " (with your markup)" : "";
  if (String(a.words || "").trim()) out.push(`<p class="vd-asked">Asked: “${esc(vmcShort(a.words, 400))}”${by}</p>`);
  else if ((a.parts || []).length) out.push(`<p class="vd-asked">Asked about ${listWords(a.parts.map((p) => `<bdi>${esc(p)}</bdi>`))}${by}</p>`);
  if (r.rejected) out.push(`<p class="vd-no">Not kept. ${esc(st && st.subject === "reply-page" ? VMC_NOT_KEPT_PAGE : vmcUndoneWords(r))}</p>`);
  for (const b of vmcBrokenOf(r)) {
    if (b.empty) { out.push(`<p class="vd-broke"><span class="led brick"></span><span>Filled the space kept empty <bdi class="vmc-part">“${esc(b.empty)}”</bdi>: ${esc(vmcTrim(b.change) || "something")}. It was kept empty in round ${vmcInt(b.since)}.</span></p>`); continue; }
    out.push(`<p class="vd-broke"><span class="led brick"></span><span>Broke <bdi class="vmc-part">${esc(b.part || "?")}</bdi>: ${esc(vmcTrim(b.change) || "changed")}. It was settled in round ${vmcInt(b.since)}${String(b.request || "").trim() ? ` (“${esc(vmcShort(b.request, 120))}”)` : ""}.</span></p>`);
  }
  if (!r.rejected) for (const bf of vmcBacksOf(r)) out.push(`<p class="vd-back"><span class="led ${bf.asked ? "off" : "amber"}"></span><span>${vmcBackWords(bf)}: ${esc(vmcBackTip(bf))}</span></p>`);
  if (changes.length) {
    const shown = changes.slice(0, 40);
    out.push(`<ul class="vd-changes">${shown.map((c) => `<li>${vmcChangeHTML(c, hadAsk)}</li>`).join("")}${changes.length > shown.length ? `<li class="fine">and ${changes.length - shown.length} more</li>` : ""}</ul>`);
  } else {
    const base = vmcBase(r, vmcRounds(st));
    out.push(`<p class="vd-quiet">${n === 0 ? "The starting point: nothing to compare with yet." : `Nothing changed${base >= 0 ? ` since round ${base}` : ""}.`}</p>`);
  }
  if ((r.settled || []).length) out.push(`<p>Settled in this round: ${listWords(r.settled.map((p) => `<bdi>${esc(p)}</bdi>`))}.</p>`);
  if ((r.unsettled || []).length) out.push(`<p>Your request freed ${listWords(r.unsettled.map((p) => `<bdi>${esc(p)}</bdi>`))} to change again.</p>`);
  const notDone = (r.claims || []).filter((c) => c && !c.done && c.said);
  if (notDone.length) out.push(`<p class="vd-said">Said but not done: ${notDone.map((c) => `“${esc(vmcShort(c.said, 100))}”${c.part ? ` (<bdi>${esc(c.part)}</bdi> didn't change)` : ""}`).join("; ")}.</p>`);
  const scores = Object.entries((r.score && typeof r.score === "object" && r.score) || {}).filter(([, v]) => Number.isFinite(Number(v)));
  if (scores.length) out.push(`<p class="vd-score" title="${esc(VMC_SCORE)}">Score: ${scores.map(([v, s]) => `${esc(v)} ${Number(s).toFixed(2)}`).join(", ")}${r.best ? ", the best so far" : ""}.</p>`);
  for (const x of (r.notes || []).filter(Boolean).slice(0, 4)) out.push(`<p class="fine">${esc(vmcShort(x, 240))}</p>`);
  return `<div class="vd-words">${out.join("")}</div>`;
}
// The dialog's inside. d: { sid, n, cmp (the round beside it, -1 for none), view, pass, changes }.
function vmcDialogHTML(st, d) {
  const rounds = vmcRounds(st), ns = rounds.map((r) => vmcInt(r.round)), n = d.n, cmp = Number.isFinite(d.cmp) && d.cmp >= 0 && d.cmp !== n ? d.cmp : -1;
  const r = vmcRoundIn(st, n) || { round: n }, views = vmcViewNames(st), view = views.includes(d.view) ? d.view : vmcMain(st) || views[0] || "";
  const passes = vmcPasses(st), pass = passes.includes(d.pass) ? d.pass : passes[0], i = ns.indexOf(n);
  const at = r.at ? ` · ${esc(typeof ago === "function" ? ago(r.at) : String(r.at))}` : "";
  const step = (dir, label, icon) => `<button type="button" class="btn quiet small vd-step" data-vd="${dir}"${vmcStep(rounds, n, dir === "next" ? 1 : -1) === n ? " disabled" : ""} aria-label="${label}" title="${label}">${chi("arrow-" + icon)}</button>`;
  const head = `<div class="vd-head"><div class="vd-titles"><h2 class="dialog-title">${cmp >= 0 ? `Round ${cmp} beside round ${n}` : `Round ${n}`}</h2>`
    + `<p class="vd-sub">${i >= 0 ? `${i + 1} of ${ns.length}` : `Round ${n}`}${cmp >= 0 ? "" : at}${cmp >= 0 ? " · ← and → step the round on the right" : ""}</p></div>`
    + `<div class="vd-nav">${step("prev", "The round before (←)", "left")}${step("next", "The round after (→)", "right")}`
    + `<button type="button" class="btn quiet small vd-close" data-vd="close" aria-label="Close (Esc)" title="Close (Esc)">${CHI_CLOSE}</button></div></div>`;
  const tabs = views.length > 1 ? `<div class="seg vd-views" role="group" aria-label="Views">${views.map((v) => `<button type="button" data-vd="view" data-vd-view="${esc(v)}" aria-pressed="${v === view}">${esc(v)}</button>`).join("")}</div>` : "";
  const noChanges = cmp < 0 && n === 0;
  const seg = `<div class="seg vd-passes" role="group" aria-label="What to show">${passes.map((p) => `<button type="button" data-vd="pass" data-vd-pass="${p}" aria-pressed="${!d.changes && p === pass}">${VMC_PASSES[p]}</button>`).join("")}`
    + `<button type="button" data-vd="changes" aria-pressed="${!!d.changes && !noChanges}"${noChanges ? " disabled" : ""} title="What changed since the round it was compared with, outlined">Changes</button></div>`;
  const others = ns.filter((x) => x !== n);
  const sel = others.length ? `<label class="vd-cmp"><span class="vh">Compare with another round</span><select class="field" data-vd="compare"><option value="">${cmp >= 0 ? "Just this round" : "Compare with…"}</option>${others.map((x) => `<option value="${x}"${x === cmp ? " selected" : ""}>Round ${x}</option>`).join("")}</select></label>` : "";
  const stage = cmp >= 0 ? `<div class="vd-stage two">${vmcFigureHTML(st, d.sid, cmp, view, pass, d.changes)}${vmcFigureHTML(st, d.sid, n, view, pass, d.changes)}</div>`
    : `<div class="vd-stage">${vmcFigureHTML(st, d.sid, n, view, pass, d.changes && !noChanges)}</div>`;
  return head + `<div class="vd-bar">${tabs}${seg}${sel}</div>` + stage + (cmp >= 0 ? "" : vmcRoundWordsHTML(st, r));
}

// ---------- the visual memory on the page (glue) ----------
// The open chat's visual memory as Chimera last gave it (GET …/vmc): read when a chat with it on opens,
// while Session shows it, after each reply and after every change made from Session, and every 1.5 s
// while a round is being pictured. follow holds the replies whose round is being pictured ("Picturing…").
const vmc = { sid: "", st: null, err: "", at: 0, loading: null, busy: false, poll: "", follow: new Map(), forced: "", stream: null }; // forced: a chat whose Picture it now is running
const vmcSleep = (ms) => new Promise((r) => setTimeout(r, ms));
const vmcCfg = (sid) => (sid && chat.sess && chat.sess.id === sid && chat.sess.vmc) || null;
const vmcIsOn = (sid) => !!(vmcCfg(sid) || {}).on;
const vmcState = (sid) => (sid && vmc.sid === sid ? vmc.st : null);
async function loadVMC(sid, force) {
  if (!sid) return null;
  if (vmc.sid !== sid) { vmc.sid = sid; vmc.st = null; vmc.err = ""; vmc.at = 0; vmc.loading = null; }
  if (vmc.loading) return vmc.loading;
  if (!force && vmc.st && Date.now() - vmc.at < 5000) return vmc.st;
  vmc.loading = (async () => {
    try {
      const st = await api("GET", `/api/sessions/${encodeURIComponent(sid)}/vmc`);
      if (vmc.sid === sid) { vmc.st = st; vmc.err = ""; vmc.at = Date.now(); }
      return st;
    } catch (e) {
      if (vmc.sid === sid) vmc.err = e.message;
      return null;
    } finally { if (vmc.sid === sid) vmc.loading = null; }
  })();
  const st = await vmc.loading;
  vmcShow(sid);
  return st;
}
// What Chimera gave goes on the page: the chat's switch as it stands, the strips, Session.
function vmcTake(sid, st) {
  if (!sid || !st) return;
  if (vmc.sid !== sid) { vmc.sid = sid; vmc.loading = null; }
  vmc.st = st; vmc.err = ""; vmc.at = Date.now();
  vmcShow(sid);
}
function vmcShow(sid) {
  if (chat.current !== sid) return;
  const st = vmcState(sid);
  if (st && chat.sess && chat.sess.id === sid) {
    const was = chat.sess.vmc || {};
    chat.sess.vmc = { ...was, on: st.on === undefined ? !!was.on : !!st.on, subject: st.subject || "", kind: st.kind || "", ratchet: st.ratchet === undefined ? !!was.ratchet : !!st.ratchet, round: Math.max(0, vmcNewest(st)) };
  }
  if (st && st.snapping) { // a reply's work being pictured: Picturing… under it until its round is saved on it
    const els = $$("#messages .msg.assistant").filter((e) => e._m && e.dataset.index !== undefined);
    const idx = vmcPicturing(st, els.map((e) => ({ idx: Number(e.dataset.index), round: vmcInt(e._m.vmc_round), pending: e._m.status === "pending" })), vmc.forced === sid);
    const el = els.find((e) => Number(e.dataset.index) === idx);
    if (el && el._m.status !== "pending" && !vmcInt(el._m.vmc_round) && !vmc.follow.has(el)) vmc.follow.set(el, { sid, idx, at: Date.now(), saw: true, before: vmcNewest(st) });
  }
  vmcRefill();
  railSoon();
  if (st && (st.snapping || [...vmc.follow.values()].some((f) => f.sid === sid))) vmcPoll(sid);
}
function vmcRefill() {
  const place = livePlace($("#messages")); // a chat opened at its end stays there as its rounds come in
  for (const el of $$("#messages .msg.assistant")) if (el._m) fillVMC(el, el._m);
  place();
}
// Under a reply: the round it became, or "Picturing…" while it's pictured. Nothing in a chat with it off.
function fillVMC(el, m) {
  const box = $(":scope > .vmc-box", el);
  if (!box) return;
  const sid = m._session || chat.current || "";
  let html = "";
  if (vmcIsOn(sid) && m.status !== "pending") {
    const st = vmcState(sid), n = vmcInt(m.vmc_round || (m._vmc && m._vmc.round));
    if (n && !st && !vmc.loading && !(vmc.sid === sid && vmc.err)) loadVMC(sid); // drawn once it's read: never another ledger's picture meanwhile
    if (n && (st ? vmcOfLedger(st, m, Number(el.dataset && el.dataset.index)) && (vmcRoundIn(st, n) || m._vmc) : m._vmc)) { // a round it doesn't have (a new one is being begun) says nothing
      if (vmcShownBefore(el, n, st)) html = vmcSameHTML(n);
      else {
        const r = vmcRoundFor(st, n, m._vmc);
        html = vmcStripHTML(r, { sid, main: vmcMain(st) || Object.keys((m._vmc && m._vmc.views) || {})[0] || "", base: vmcBase(r, vmcRounds(st)), page: (st ? st.subject : (vmcCfg(sid) || {}).subject) === "reply-page" });
      }
    } else if (!n && vmc.follow.has(el)) html = vmcPendingHTML(st ? st.subject : (vmcCfg(sid) || {}).subject);
  }
  box.hidden = !html;
  setHTML(box, html);
}
// Whether a reply before this one in the chat became round n of this ledger already.
function vmcShownBefore(el, n, st) {
  for (let p = el.previousElementSibling; p; p = p.previousElementSibling) {
    const m = p._m;
    if (m && m.role === "assistant" && vmcInt(m.vmc_round || (m._vmc && m._vmc.round)) === n && (!st || vmcOfLedger(st, m))) return true;
  }
  return false;
}
// A reply ended, done, stopped or failed. In a chat with the visual memory on, its work is pictured now
// (vmc_chat.go snaps after any reply that was saved, without holding it up: a stopped one may have written
// files already): "Picturing…" until its round is saved on it. A chat started with the switch ticked is
// turned on once its first reply ends, so its first round pictures what that reply made.
const vmcEnds = (type) => type === "done" || type === "cancelled" || type === "error";
function vmcReplyEnded(el, m, type) {
  const sid = m._session || chat.current || "";
  if (sid && chat.vmcPendingFor === sid) { chat.vmcPendingFor = ""; vmcSwitch(sid, true); return; }
  if (!vmcEnds(type) || !sid || !vmcIsOn(sid) || vmcInt(m.vmc_round)) return;
  const st = vmcState(sid);
  vmc.follow.set(el, { sid, idx: Number(el.dataset.index), at: Date.now(), saw: false, gen: m.gen_id, before: st ? vmcNewest(st) : vmcInt((vmcCfg(sid) || {}).round) });
  fillVMC(el, m);
  vmcPoll(sid);
}
// A vmc event on a reply (vmc_chat.go): its round, what changed and broke, its views.
function vmcEvent(el, m, ev) {
  m.vmc_round = vmcInt(ev.round) || m.vmc_round;
  m._vmc = ev;
  vmc.follow.delete(el);
  const sid = m._session || chat.current;
  if (sid && chat.current === sid) loadVMC(sid, true);
}
// The chat's visual memory as it happens (GET …/vmc/events, vmc_chat.go): each snap beginning and ending
// wakes the page's look at it, rather than its asking every second and a half. Open while a round is being
// pictured; a stream that can't be opened, or breaks, leaves the page asking every few seconds instead.
function vmcStream(sid) {
  if (vmc.stream && vmc.stream.sid === sid) return vmc.stream;
  vmcStreamStop();
  const s = { sid, ctl: new AbortController(), ok: true, wake: null, missed: false };
  vmc.stream = s;
  const wake = () => { const w = s.wake; s.wake = null; if (w) w(); else s.missed = true; }; // one that comes while the page reads isn't lost
  (async () => {
    try {
      const res = await fetch(`/api/sessions/${encodeURIComponent(sid)}/vmc/events`, { signal: s.ctl.signal });
      if (!res.ok) throw new Error(String(res.status));
      await readSSE(res, (ev) => {
        if (!ev || (ev.type !== "vmc" && ev.type !== "snapping")) return;
        if (ev.type === "vmc") for (const f of vmc.follow.values()) if (f.gen && f.gen === ev.gen_id) f.saw = true; // that reply's snap is over, whatever came of it: nothing changed, say
        wake();
      });
    } catch { /* stopped, or Chimera can't be reached: asked every few seconds instead */ }
    s.ok = false;
    wake();
    if (vmc.stream === s) vmc.stream = null;
  })();
  return s;
}
function vmcStreamStop() {
  const s = vmc.stream;
  vmc.stream = null;
  if (s) { s.ok = false; s.ctl.abort(); }
}
// vmcNext waits for the chat's next visual-memory event, ms at most (as long as ms when there's no stream).
function vmcNext(sid, ms) {
  const s = vmc.stream && vmc.stream.sid === sid && vmc.stream.ok ? vmc.stream : null;
  if (!s) return vmcSleep(ms);
  if (s.missed) { s.missed = false; return Promise.resolve(); }
  return new Promise((resolve) => {
    let t = 0;
    const done = () => { clearTimeout(t); if (s.wake === done) s.wake = null; resolve(); };
    t = setTimeout(done, ms);
    s.wake = done;
  });
}
// Read again while a round is being pictured (on each of the chat's events, and every 15 s in case one was
// missed); a reply waiting for its round gets it once the snap is over (from the saved chat, the one truth
// of which round a reply became).
function vmcPoll(sid) {
  if (!sid || vmc.poll === sid) return;
  vmc.poll = sid;
  vmcStream(sid);
  (async () => {
    const t0 = Date.now();
    let fails = 0;
    while (vmc.poll === sid && chat.current === sid && Date.now() - t0 < 10 * 60000 && fails < 5) {
      const live = vmc.stream && vmc.stream.sid === sid && vmc.stream.ok;
      await vmcNext(sid, live ? 15000 : document.hidden ? 4000 : 1500);
      if (vmc.poll !== sid || chat.current !== sid) break;
      const st = await loadVMC(sid, true);
      if (!st) { fails++; continue; }
      fails = 0;
      const newest = vmcNewest(st);
      for (const [el, f] of [...vmc.follow]) {
        if (f.sid !== sid) continue;
        if (st.snapping) { f.saw = true; continue; }
        if (f.saw || newest > f.before || Date.now() - f.at > 10000) vmcResolve(sid, el, f);
      }
      if (!st.snapping && ![...vmc.follow.values()].some((f) => f.sid === sid)) break;
    }
    if (vmc.poll === sid) vmc.poll = "";
    if (vmc.stream && vmc.stream.sid === sid && vmc.poll !== sid) vmcStreamStop();
    for (const [el, f] of [...vmc.follow]) if (f.sid === sid) { vmc.follow.delete(el); if (el.isConnected && el._m) fillVMC(el, el._m); }
  })();
}
async function vmcResolve(sid, el, f) {
  vmc.follow.delete(el);
  let saved = null;
  for (let i = 0; i < 3 && !(saved && saved.vmc_round); i++) {
    if (i) await vmcSleep(1000);
    try { const sess = await api("GET", `/api/sessions/${encodeURIComponent(sid)}`); saved = (sess.messages || [])[f.idx] || null; } catch { saved = null; }
  }
  const cur = el.isConnected ? el : chat.current === sid ? $(`#messages .msg.assistant[data-index="${f.idx}"]`) : null;
  if (!cur || !cur._m) return;
  const m = cur._m;
  if (saved && saved.role === "assistant") {
    if (saved.vmc_round) m.vmc_round = saved.vmc_round;
    if ((saved.note || "") !== (m.note || "")) { m.note = saved.note || ""; setNote(cur, m.note); } // a snap that failed says why there
  }
  fillVMC(cur, m);
}
// The chat as Chimera has it now: a folder given when the switch went on shows in its head and Session.
async function vmcRefreshSess(sid) {
  try {
    const sess = await api("GET", `/api/sessions/${encodeURIComponent(sid)}`);
    if (chat.current === sid) { chat.sess = sessFields(sess); renderChatHead(); vmcShow(sid); } // the ledger's answer stands for the switch
  } catch { /* the next look at the chat will do */ }
  loadSessions();
}
// A chat opened: its visual memory read when it's on (the rounds under its replies, Session's part, and
// Picturing… while a round is pictured). A chat started with the switch ticked whose first reply ended
// while this window wasn't following it goes on now.
function vmcChatOpened(sess) {
  const id = sess && sess.id;
  if (!id) return;
  if (chat.vmcPendingFor === id && !(sess.messages || []).some((m) => m.status === "pending")) { chat.vmcPendingFor = ""; vmcSwitch(id, true); return; }
  if (sess.vmc && sess.vmc.on) loadVMC(id, true);
}
// The switch, the subject and the ratchet (POST …/vmc): the answer is the chat's visual memory as it stands.
async function vmcSet(sid, body, said) {
  if (!sid) return;
  vmc.busy = true; railSoon();
  try {
    vmcTake(sid, await api("POST", `/api/sessions/${encodeURIComponent(sid)}/vmc`, body));
    if (said) toast(said);
    if (body.on) vmcRefreshSess(sid);
  } catch (e) { toast(e.message, true); $("#rail-vmc")._html = ""; } // drawn again as it stands: a switch that was refused goes back
  vmc.busy = false; railSoon();
}
function vmcSwitch(sid, on) {
  return vmcSet(sid, { on }, on ? "The visual memory is on: Chimera pictures this chat's work after each reply" : "The visual memory is off. What it kept stays in the chat's folder.");
}
// Settle, unsettle and snap (POST …/vmc/settle, unsettle, snap).
async function vmcPost(sid, what, body, said) {
  vmc.busy = true; railSoon();
  try {
    const res = await api("POST", `/api/sessions/${encodeURIComponent(sid)}/vmc/${what}`, body);
    if (res && Array.isArray(res.rounds)) vmcTake(sid, res); else await loadVMC(sid, true);
    if (said) toast(said);
  } catch (e) { toast(e.message, true); }
  vmc.busy = false; railSoon();
}
async function vmcSnapNow(sid) {
  const st = vmcState(sid);
  if (st) { st.snapping = true; railSoon(); } // a forced snap: picturing now, until Chimera says it's done
  vmc.forced = sid; // its round is no reply's: nothing under the newest reply says Picturing…
  vmcPoll(sid);
  try { await vmcPost(sid, "snap", { force: true }); } finally { if (vmc.forced === sid) vmc.forced = ""; }
}
// A target for a view: a picture from a file, or dropped on its row (POST …/vmc/target, the picture as it is).
async function vmcUploadTarget(sid, view, file) {
  if (!sid || !view || !file) return;
  if (!/^image\//.test(file.type || "") && !/\.(png|jpe?g|webp|gif|heic|tiff?|bmp)$/i.test(file.name || "")) { toast("A target is a picture: PNG, JPEG or WebP.", true); return; }
  if (file.size > 40 * 1024 * 1024) { toast(`That picture is ${fmtBytes(file.size)}: a target can be up to 40 MB.`, true); return; }
  vmc.busy = true; railSoon();
  try {
    const r = await fetch(`/api/sessions/${encodeURIComponent(sid)}/vmc/target?view=${encodeURIComponent(view)}`, { method: "POST", headers: { "X-Chimera": "1", "Content-Type": file.type || "application/octet-stream" }, body: file });
    if (r.status === 401) { location.replace("/pair"); return; }
    let j = null;
    try { j = await r.json(); } catch { /* no body */ }
    if (!r.ok) throw new Error((j && j.error) || `Something went wrong (${r.status}).`);
    if (j && Array.isArray(j.rounds)) vmcTake(sid, j); else await loadVMC(sid, true);
    toast(`The ${view} view has a target now: ${vmcScoresTargets(vmcState(sid)) ? "the next round is scored against it" : "the brief shows it beside each round"}`);
  } catch (e) { toast(e.message, true); }
  vmc.busy = false; railSoon();
}
function vmcPickTarget(sid, view) {
  const input = document.createElement("input");
  input.type = "file";
  input.accept = "image/png,image/jpeg,image/webp,image/gif,image/heic,image/tiff,image/bmp";
  input.hidden = true;
  input.addEventListener("change", () => { const f = input.files && input.files[0]; input.remove(); if (f) vmcUploadTarget(sid, view, f); });
  document.body.appendChild(input);
  input.click();
}
// Settle a part by hand: a picker of the newest round's parts, the list written again with those that match
// what's typed (WebKit, which draws Chimera's own window, goes on showing a list's hidden choices).
function vmcPartOptions(parts, find, was) {
  const q = String(find || "").trim().toLowerCase(), hits = parts.filter((p) => p.toLowerCase().includes(q));
  const sel = Math.max(0, hits.indexOf(was));
  return hits.map((p, i) => `<option value="${esc(p)}"${i === sel ? " selected" : ""}>${esc(p)}</option>`).join("");
}
function openVMCSettle(sid) {
  const st = vmcState(sid);
  if (!st) return;
  const settled = new Set((st.settled || []).map((s) => s && s.part)), parts = [...new Set((st.parts || []).filter(Boolean).map(String))].filter((p) => !settled.has(p)).sort((a, b) => a.localeCompare(b));
  if (!parts.length) { toast("Every part is settled already.", true); return; }
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog vmc-settle-dlg" role="dialog" aria-modal="true" aria-labelledby="vs-title">
    <h2 class="dialog-title" id="vs-title">Settle a part</h2>
    <p>A settled part stays as it is now: a later round that changes it without being asked is caught, and the model is asked to put it back. Unsettle it to free it again.</p>
    <input class="field vs-find" type="search" placeholder="Find a part" aria-label="Find a part" autocomplete="off" spellcheck="false">
    <select class="field vs-list" size="8" aria-label="Parts">${vmcPartOptions(parts)}</select>
    <input class="field vs-why" maxlength="300" placeholder="Why (optional)" aria-label="Why">
    <div class="sf-buttons"><button type="button" class="btn quiet" data-vs="cancel">Cancel</button><button type="button" class="btn primary" data-vs="go">Settle it</button></div></div>`;
  document.body.appendChild(box);
  const list = $(".vs-list", box), find = $(".vs-find", box);
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  find.addEventListener("input", () => { list.innerHTML = vmcPartOptions(parts, find.value, list.value); });
  const go = () => {
    const part = list.value;
    if (!part) return;
    close();
    vmcPost(sid, "settle", { part, key: "", want: 0, tol: 0, why: $(".vs-why", box).value.trim() }, `${part} is settled`);
  };
  list.addEventListener("dblclick", go);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); });
  $('[data-vs="cancel"]', box).addEventListener("click", close);
  $('[data-vs="go"]', box).addEventListener("click", go);
  find.focus();
}
// Keep a space empty (vmc_grid.go): a name, and the space between two parts (the empty cubes of the cube grid
// in the box round both) or a box of six numbers in metres. Chimera refuses one that isn't empty now, and says
// how full it is.
function vmcKeepEmptyHTML(parts) {
  const opts = (sel) => parts.map((p, i) => `<option value="${esc(p)}"${i === sel ? " selected" : ""}>${esc(p)}</option>`).join("");
  const num = (k, label) => `<label class="ke-num"><span>${label}</span><input class="field" type="number" step="any" data-ke="${k}" aria-label="${label}"></label>`;
  return `<div class="dialog vmc-settle-dlg vmc-keep-empty" role="dialog" aria-modal="true" aria-labelledby="ke-title">
    <h2 class="dialog-title" id="ke-title">Keep a space empty</h2>
    <p>A space that should stay empty, such as between two parts. Chimera measures it in the cube grid every round, and a round that fills it is caught as a broken settlement.</p>
    <input class="field ke-name" maxlength="80" placeholder="Its name, such as between the forks" aria-label="Its name">
    <div class="seg ke-how" role="group" aria-label="How to give the space"><button type="button" data-ke-how="between" aria-pressed="true">Between two parts</button><button type="button" data-ke-how="box" aria-pressed="false">A box</button></div>
    <div class="ke-between"><select class="field ke-a" aria-label="The first part">${opts(0)}</select><span>and</span><select class="field ke-b" aria-label="The second part">${opts(Math.min(1, parts.length - 1))}</select></div>
    <div class="ke-box" hidden><div class="ke-row">${num("x0", "x from")}${num("y0", "y from")}${num("z0", "height from")}</div><div class="ke-row">${num("x1", "x to")}${num("y1", "y to")}${num("z1", "height to")}</div><p class="fine">In metres, as Blender has them.</p></div>
    <input class="field ke-why" maxlength="300" placeholder="Why (optional)" aria-label="Why">
    <div class="sf-buttons"><button type="button" class="btn quiet" data-ke="cancel">Cancel</button><button type="button" class="btn primary" data-ke="go">Keep it empty</button></div></div>`;
}
// What the dialog asks Chimera for: { body: { name, between } } or { body: { name, box } }, with why; { error }
// saying what's missing when it's not ready.
function vmcKeepEmptyBody(f) {
  const name = String(f.name || "").trim();
  if (!name) return { error: "Give the space a name." };
  const why = String(f.why || "").trim();
  if (f.how === "box") {
    const box = ["x0", "y0", "z0", "x1", "y1", "z1"].map((k) => Number(String(f[k] === undefined ? "" : f[k]).trim() === "" ? NaN : f[k]));
    if (box.some((x) => !Number.isFinite(x))) return { error: "A box is six numbers in metres." };
    return { body: { name, box, why } };
  }
  if (!f.a || !f.b || f.a === f.b) return { error: "Pick two different parts." };
  return { body: { name, between: [f.a, f.b], why } };
}
function openVMCKeepEmpty(sid) {
  const st = vmcState(sid);
  if (!st) return;
  const parts = [...new Set((st.parts || []).filter(Boolean).map(String))].sort((a, b) => a.localeCompare(b));
  if (!parts.length) { toast("There are no parts to keep a space between yet.", true); return; }
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = vmcKeepEmptyHTML(parts);
  document.body.appendChild(box);
  let how = "between";
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => {
    if (e.target === box && e.detail < 2) { close(); return; }
    const h = e.target.closest("[data-ke-how]");
    if (h) {
      how = h.dataset.keHow;
      for (const b of box.querySelectorAll("[data-ke-how]")) b.setAttribute("aria-pressed", String(b === h));
      $(".ke-between", box).hidden = how !== "between";
      $(".ke-box", box).hidden = how !== "box";
      return;
    }
    const act = e.target.closest("[data-ke]");
    if (!act || !act.dataset.ke) return;
    if (act.dataset.ke === "cancel") { close(); return; }
    if (act.dataset.ke !== "go") return;
    const f = { how, name: $(".ke-name", box).value, why: $(".ke-why", box).value, a: $(".ke-a", box).value, b: $(".ke-b", box).value };
    for (const k of ["x0", "y0", "z0", "x1", "y1", "z1"]) f[k] = $(`[data-ke="${k}"]`, box).value;
    const got = vmcKeepEmptyBody(f);
    if (got.error) { toast(got.error, true); return; }
    close();
    vmcPost(sid, "keep-empty", got.body, `The space “${got.body.name}” is kept empty`);
  });
  $(".ke-name", box).focus();
}
// A message in a chat whose last reply is still being pictured waits for that picture first (Chimera holds
// it up to a minute, vmc_chat_brief.go), so its brief has that round: the reply says so until Chimera starts it.
const VMC_WAITING = "Waiting for the visual memory to finish picturing the last reply…";
const vmcAwaited = (sid) => !!sid && vmcIsOn(sid) && !!((vmcState(sid) || {}).snapping || [...vmc.follow.values()].some((f) => f.sid === sid));
const vmcWaitLine = (live, el) => waitLine(live, el, VMC_WAITING);
// waitLine says on a reply what its message waits for in Chimera, until it's started.
function waitLine(live, el, words) {
  live.on({ type: "status", reason: words });
  const on = live.on;
  live.on = (ev) => { if (ev.type === "started" && el._m && el._m._runner === words) el._m._runner = ""; on(ev); };
}
// Stop while a message is still being readied in a chat with the visual memory on (it waits for the last
// reply's picture, or its brief is being made): Chimera doesn't send it. false: nothing to stop.
function vmcStopWaiting(sid) {
  if (!sid || !vmcIsOn(sid)) return false;
  unsend(sid, `/api/sessions/${encodeURIComponent(sid)}/vmc/stop-waiting`);
  return true;
}
// unsend asks Chimera not to send a message that it still has waiting for something. The message's own POST answers why
// then, and the page puts it back in the box (vmcStopped says it was this).
function unsend(sid, door) {
  chat.vmcStopped = sid;
  api("POST", door).then((r) => { if (!(r && r.stopped) && chat.vmcStopped === sid) chat.vmcStopped = ""; }).catch(() => {});
}
// Ask it to put it back: the words go in the message box (after what's there), to send as they are or change.
function vmcPutBack(btn) {
  const el = btn.closest(".msg"), m = el && el._m;
  if (!m) return;
  const sid = m._session || chat.current, n = vmcInt(m.vmc_round || (m._vmc && m._vmc.round));
  const b = vmcBrokenOf(vmcRoundFor(vmcState(sid), n, m._vmc))[Number(btn.dataset.vmcI)];
  if (!b) return;
  const words = vmcPutBackWords(b, n), p = $("#prompt");
  p.value = !p.value.trim() ? words : p.value.includes(words) ? p.value : `${p.value.replace(/\s+$/, "")}\n\n${words}`;
  p.dispatchEvent(new Event("input", { bubbles: true }));
  p.focus();
}

// Session → Visual memory. Not redrawn while you're choosing in it.
function railVMC() {
  const el = $("#rail-vmc");
  if (!el || !S) return;
  const a = document.activeElement;
  if (a && el.contains(a) && /^(SELECT|INPUT)$/.test(a.tagName) && a.type !== "checkbox") { clearTimeout(railVMC._later); railVMC._later = setTimeout(railSoon, 1500); return; }
  const s = railSess(), sid = s ? s.id : "", fresh = !chat.current;
  const on = fresh ? !!chat.vmcWanted : !!(s && ((s.vmc && s.vmc.on) || chat.vmcPendingFor === sid));
  const st = vmcState(sid), starting = !!sid && chat.vmcPendingFor === sid;
  if (on && sid && !starting && !st && !vmc.loading && !(vmc.sid === sid && vmc.err)) loadVMC(sid);
  const film = $(".vmc-film", el), was = film ? { left: film.scrollLeft, end: film.scrollLeft + film.clientWidth >= film.scrollWidth - 4 } : null;
  setHTML(el, !fresh && !s ? `<p class="rail-note">Loading…</p>` : vmcRailHTML(st, {
    sid, on, fresh, starting, legacy: !!(s && s.legacy), busy: vmc.busy, err: vmc.sid === sid && !st ? vmc.err : "", // a read that failed while one is shown: that one stays
    ratchet: st && st.ratchet !== undefined ? !!st.ratchet : !!(s && s.vmc && s.vmc.ratchet),
  }));
  const now = $(".vmc-film", el);
  if (now && now !== film) now.scrollLeft = !was || was.end ? now.scrollWidth : was.left; // the newest end, or where you left it
  const n = st ? vmcNewest(st) : -1;
  $("#rail-vmc-count").textContent = on && !fresh && n >= 0 ? ` · round ${n}` : on ? " · on" : "";
}

// A round opened large: its views, passes and what changed, ← and → through the rounds, Esc to close,
// and Compare with… for another round beside it.
let vmcDlg = null; // { box, sid, n, cmp, view, pass, changes }
function openVMCRound(sid, n, opts = {}) {
  const st = vmcState(sid);
  if (!st) { loadVMC(sid).then((got) => { if (got) openVMCRound(sid, n, opts); }); return; }
  closeVMCRound();
  const box = document.createElement("div");
  box.className = "overlay vmc-view";
  box.innerHTML = `<div class="dialog vmc-dlg" role="dialog" aria-modal="true" tabindex="-1"></div>`;
  document.body.appendChild(box);
  vmcDlg = { box, sid, n: vmcInt(n), cmp: Number.isFinite(opts.cmp) ? opts.cmp : -1, view: opts.view || vmcMain(st), pass: "clay", changes: false };
  box.addEventListener("click", (e) => {
    if (e.target === box && e.detail < 2) { closeVMCRound(); return; }
    const b = e.target.closest("[data-vd]");
    if (!b || b.tagName === "SELECT") return;
    const d = vmcDlg, act = b.dataset.vd;
    if (act === "close") { closeVMCRound(); return; }
    if (act === "prev" || act === "next") d.n = vmcStep(vmcRounds(vmcState(d.sid)), d.n, act === "next" ? 1 : -1);
    else if (act === "view") d.view = b.dataset.vdView;
    else if (act === "pass") { d.pass = b.dataset.vdPass; d.changes = false; }
    else if (act === "changes") d.changes = !d.changes;
    drawVMCRound();
  });
  box.addEventListener("change", (e) => {
    const s = e.target.closest('[data-vd="compare"]');
    if (!s || !vmcDlg) return;
    vmcDlg.cmp = s.value === "" ? -1 : Number(s.value);
    drawVMCRound();
  });
  document.addEventListener("keydown", vmcDlgKey, true);
  drawVMCRound();
  $(".vmc-dlg", box).focus();
}
function drawVMCRound() {
  const d = vmcDlg, st = d && vmcState(d.sid);
  if (!st) return;
  if (d.cmp === d.n) d.cmp = -1;
  const dlg = $(".vmc-dlg", d.box), had = dlg.contains(document.activeElement) ? document.activeElement.dataset.vd : "";
  dlg.innerHTML = vmcDialogHTML(st, d);
  dlg.setAttribute("aria-label", d.cmp >= 0 ? `Round ${d.cmp} beside round ${d.n}` : `Round ${d.n}`);
  const back = had && $(`[data-vd="${had}"]:not([disabled])`, dlg);
  (back || dlg).focus();
}
function vmcDlgKey(e) {
  if (!vmcDlg) return;
  if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeVMCRound(); return; }
  if ((e.key === "ArrowLeft" || e.key === "ArrowRight") && !(e.target instanceof Element && e.target.closest("select, input, textarea"))) {
    e.preventDefault(); e.stopPropagation();
    const d = vmcDlg, to = vmcStep(vmcRounds(vmcState(d.sid)), d.n, e.key === "ArrowRight" ? 1 : -1);
    if (to !== d.n) { d.n = to; drawVMCRound(); }
  }
}
function closeVMCRound() {
  if (!vmcDlg) return;
  vmcDlg.box.remove();
  vmcDlg = null;
  document.removeEventListener("keydown", vmcDlgKey, true);
}

// A picture Chimera doesn't have (a view a round lacks, changes for round 0, a target the route doesn't
// serve) shows as missing rather than a broken image.
document.addEventListener("error", (e) => {
  const t = e.target;
  if (t && t.classList && t.classList.contains("vmc-img") && t.parentElement) t.parentElement.classList.add("vmc-missing");
}, true);
document.addEventListener("click", (e) => {
  const t = e.target.closest && e.target.closest("[data-vmc-act]");
  if (!t) return;
  const msg = t.closest(".msg"), sid = (msg && msg._m && msg._m._session) || chat.current || "";
  switch (t.dataset.vmcAct) {
    case "open": openVMCRound(sid, Number(t.dataset.vmcRound)); break;
    case "putback": vmcPutBack(t); break;
    case "reload": loadVMC(sid, true); break;
    case "snap": vmcSnapNow(sid); break;
    case "settle": openVMCSettle(sid); break;
    case "keep-empty": openVMCKeepEmpty(sid); break;
    case "target": vmcPickTarget(sid, t.dataset.vmcView); break;
    case "unsettle": {
      const part = t.dataset.vmcPart, space = t.dataset.vmcSpace;
      if (part && space) { if (confirm(`Stop keeping the space “${space}” empty? A later round that fills it isn't caught.`)) vmcPost(sid, "unsettle", { part }, `The space “${space}” isn't kept empty any more`); break; }
      if (part && confirm(`Unsettle ${part}? It's free to change again, and a later round that changes it isn't caught. It settles again once it's fixed on your request and accepted.`)) vmcPost(sid, "unsettle", { part }, `${part} is free to change again`);
      break;
    }
  }
});
document.addEventListener("change", (e) => {
  const t = e.target, sid = chat.current || "";
  if (t.id === "rail-vmc-on") {
    if (!sid) { chat.vmcWanted = t.checked; railSoon(); return; } // a chat not made yet: on once its first reply is done
    if (chat.vmcPendingFor === sid && !t.checked) { chat.vmcPendingFor = ""; railSoon(); return; }
    vmcSwitch(sid, t.checked);
  } else if (t.id === "rail-vmc-ratchet") {
    const st = vmcState(sid);
    vmcSet(sid, { ratchet: t.checked }, t.checked ? "Only rounds that don't go backwards are kept" : "Every round is kept"); // the ratchet alone: "on" would start it again
  } else if (t.dataset && t.dataset.vmc === "subject" && t.value) {
    const st = vmcState(sid), was = st && st.subject;
    if (was && !confirm(`Picture ${vmcSubjectName(t.value)} from now on? It starts a new visual memory; the one of ${vmcSubjectName(was)} is kept beside it, renamed with its date.`)) { t.value = was; return; }
    t.blur();
    vmcSet(sid, { on: true, subject: t.value }, `Picturing ${vmcSubjectName(t.value)}`);
  }
});
// A picture dropped on a view's row in Session is its target.
document.addEventListener("dragover", (e) => {
  const row = e.target.closest && e.target.closest(".vmc-target");
  if (!row || !e.dataTransfer || ![...e.dataTransfer.types].includes("Files")) return;
  e.preventDefault();
  row.classList.add("drop");
});
document.addEventListener("dragleave", (e) => {
  const row = e.target.closest && e.target.closest(".vmc-target");
  if (row && !row.contains(e.relatedTarget)) row.classList.remove("drop");
});
document.addEventListener("drop", (e) => {
  const row = e.target.closest && e.target.closest(".vmc-target");
  if (!row) return;
  e.preventDefault();
  row.classList.remove("drop");
  const f = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
  if (f && chat.current) vmcUploadTarget(chat.current, row.dataset.vmcView, f);
});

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
// Files agents read as the person's own instructions (web_guard.go's notesFileNames): one a
// reply wrote is ticked only when the person's own messages in this chat name it.
const NOTES_FILES = ["CHIMERA.md", "AGENTS.md", "CLAUDE.md", "CLAUDE.local.md", "GEMINI.md"];
function notesFileOf(p) {
  const base = String(p || "").replace(/\\/g, "/").split("/").pop().toLowerCase();
  return NOTES_FILES.find((n) => n.toLowerCase() === base) || "";
}
function unaskedNotes(p) {
  const n = notesFileOf(p);
  if (!n) return "";
  const words = $$("#messages .msg.user").map((e) => (e._m && !e._m.by ? e._m.content || "" : "")).join("\n").toLowerCase();
  return words.includes(n.toLowerCase()) ? "" : n;
}
function setSaveFiles(tools, content) {
  const btn = tools && $('[data-msg-act="save-files"]', tools);
  if (!btn) return;
  const fb = content ? fileBlocks(content) : [];
  btn.hidden = !fb.length;
  if (!fb.length) return;
  const sure = fb.filter((b) => !b.loose && b.closed && !unaskedNotes(b.path)).length;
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
    const r = state.get(b) || {}, can = b.closed && (r.status === "new" || r.status === "changed"), notes = can ? unaskedNotes(b.path) : "";
    const what = !b.closed ? `<span class="err">cut off before its end, so it can't be saved</span>`
      : r.status === "refused" ? `<span class="err">${esc(r.reason || "can't be saved there")}</span>`
      : r.status === "same" ? "already in the folder, the same"
      : r.status === "changed" ? `<span class="warn">replaces the different one there (${plural(r.lines || 0, "line")})</span>` : "new";
    const label = b.label.length > 110 ? b.label.slice(0, 107) + "…" : b.label;
    return `<li class="sf-row${can ? "" : " off"}" data-k="${k}">
      <label class="sf-main"><input type="checkbox" data-pick ${can && !b.loose && !notes ? "checked" : ""} ${can ? "" : "disabled"}>
        <code>${esc(b.path)}</code><span class="sf-meta">${plural(b.lines, "line")}${b.copies > 1 ? `, the later of ${b.copies} copies` : ""} · ${what}</span></label>
      ${b.loose && can ? `<p class="sf-why">Found in “${esc(label)}”: tick it if this block is the whole file.</p>` : ""}
      ${notes ? `<p class="sf-why">${esc(notes)} is a notes file: Chimera, Claude Code and other agents read it as your own instructions. Tick it only if you meant to have one.</p>` : ""}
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
    case "bymodel": byModel(el); break;
    case "edit": editMessage(el); break;
    case "save-files": openSaveFiles(el); break;
    case "change": changePage(el); break;
    case "plan": openPlan(el); break; // plans.js
    case "answer-now": answerNow(el); break; // ask.js
    case "fixpage": { // what the play found goes into the message box, to send as it is or change
      const pc = el._m.page_check || {}, p = $("#prompt"), typed = p.value.trim();
      if (pc.tried && pc.tried.file) { // a page in the chat's folder is mended there, with its tools
        p.value = `Chimera tried out \`${pc.tried.file}\` the way somebody would who has just got it, and this broke:\n${(pc.problems || []).map((x) => `- ${x}`).join("\n")}\n\nMend that in its files, and change nothing else.${typed ? `\n\n${typed}` : ""}`;
        p.dispatchEvent(new Event("input", { bubbles: true }));
        p.focus();
        break;
      }
      const kept = pc.held && (pc.kept || []).length ? `\n\nChimera kept it from reaching ${listWords(pc.kept)} while it played (that's Chimera's doing, not the page's), so leave alone what only that would explain.` : "";
      p.value = `The page you wrote ${(pc.problems || []).length ? "breaks when it runs" : "runs, but something in it looks off"}. Chimera played it in a hidden Chrome (${pc.played || "it pressed keys and tapped it"}) and found:\n${[...(pc.problems || []), ...(pc.hints || [])].map((x) => `- ${x}`).join("\n")}${kept}\n\n${fixAsk(el)}`; // edits to the page, or the whole page (page_edit.go)
      if (typed) p.value = typed.startsWith(p.value) ? typed : `${p.value}\n\n${typed}`; // what you had typed goes with it
      p.dispatchEvent(new Event("input", { bubbles: true }));
      p.focus();
      break;
    }
    case "unfold": {
      const b = $(".bubble", el), open = b.classList.toggle("folded") === false;
      t.textContent = open ? "Show less" : allLines((el._m.content || "").split("\n").length);
      break;
    }
  }
}

async function stopGen() {
  if (chat.uploadCtl) { chat.uploadCtl.abort(); return; }
  const b = chat.busy;
  if (b && b.kind === "run") { lrStop(b.id); return; } // all your computers are at it (hydra.js)
  if (b && b.id === "starting" && b.kind === "gen") { if (!hydraStopWaiting(chat.current)) vmcStopWaiting(chat.current); return; } // still being readied: it waits for a stopped game (hydra.js), or the visual memory (vmc_chat_brief.go)
  if (!b || b.id === "starting") return;
  const path = b.kind === "task" ? `/api/task/${b.id}/cancel` : `/api/chat/${b.id}/cancel`;
  if (chat.stream && await liveCrowd() > 2) liveLetGo(chat.stream, "Stopping…"); // the browser may have no other connection left for this
  try { await api("POST", path); } catch (e) { toast(e.message, true); }
}

function autosize() {
  const ta = $("#prompt");
  ta.style.height = "auto";
  ta.style.height = Math.min(240, ta.scrollHeight + 2) + "px";
}

function lendingDevices() {
  return S.network.joined ? S.network.devices.filter((d) => d.online && d.lending && (d.ollama_ok || lendsEngine(d))) : [];
}

// ---------- engines (this computer's own models outside Ollama) ----------
const engineFor = (value) => (S && S.engines || []).find((e) => e.model === value);
const typingStarts = {}; // engine id → when this page last started it as someone typed (typingStartFor)
// Another model picked, by hand or as the mode changed, after typing started an engine that
// nothing has used: it stops, so it doesn't hold the memory while another model answers (the
// server checks, ?when=unpicked).
function releaseTypedStarts() {
  const eng = engineFor($("#sel-model").value);
  for (const e of (S && S.engines) || []) {
    if (e.typed && !sameModel(eng, e)) api("POST", `/api/engines/${encodeURIComponent(e.id)}/stop?when=unpicked`).catch(() => {});
  }
}
// typingWould says whether typing to the picked engine e would start it now.
const typingWould = (e) => typingStartFor((S && S.engines) || [], e, "abc", chat.files, (S && S.attach_tools) || {}, chat, typingStarts, Date.now(), chat.busy, chatSees(e)) === e.id;
const driveName = (p) => (/^\/Volumes\/([^/]+)/.exec(p || "") || [])[1] || (p ? "this computer's drive" : "");
// engineLine says how an engine stands; typing: typing to it would start it now (typingWould).
function engineLine(e, typing) {
  switch (e.status) {
    case "stopped": return `${e.name} starts ${typing ? "as you type to it" : "when you send"}${e.model_path ? `, reading the model from ${driveName(e.model_path)}` : ""}. It stops after ${e.idle_minutes} minutes unused.`;
    case "starting": return `Starting ${e.name}…`;
    case "ready": return e.busy ? `${e.name} is writing${e.writes > 1 ? ` ${e.writes} replies` : ""}.` : `${e.name} is ready${e.external ? " (started outside Chimera)" : e.ready_secs ? ` (it took ${fmtDur(e.ready_secs)} to start)` : ""}. It stops after ${e.idle_minutes} minutes unused.`;
    case "stopping": return `Stopping ${e.name}…`;
    default: return e.error || "Something went wrong.";
  }
}
// How many chats at once an engine's server holds, as it said when it last started (engine_places.go), for its card: "" where
// that isn't known yet, or is one.
function placesWords(e, steps) {
  if (!(e.places > 1)) return "";
  if (steps < 2) return `could write ${e.places} replies at once, but “Steps at once” in Settings is 1`;
  return `writes up to ${Math.min(e.places, steps)} replies at once${e.shares ? ", as long as they fit in its window together" : ", each with that much context"}`;
}
// And beside “Steps at once” in Settings.
function stepsWords(engines, steps) {
  const many = engines.filter((e) => e.places > 1), one = engines.filter((e) => e.places === 1), say = [];
  for (const e of many) {
    if (steps < 2) { say.push(`${e.name} could write ${e.places} replies at once.`); continue; }
    say.push(`${e.name} writes up to ${Math.min(e.places, steps)} at once${e.shares ? ", as long as they fit in its window together" : ""}${e.places < steps ? ": the others wait" : ""}.`);
    const holds = e.running_context || e.context;
    if (e.shares && holds < 40960) say.push(`Its window of ${ctxWord(holds)} seldom holds more than one.`); // two with an answer of the usual length take that (placeAnswer)
  }
  if (steps > 1 && one.length) say.push(`${one.length > 2 ? `${one.length} engines here write` : `${listWords(one.map((e) => e.name))} ${one.length > 1 ? "write" : "writes"}`} one reply at a time, whatever this says.`);
  return say.join(" ");
}
const engineLED = (e) => (e.status === "ready" ? "ice" : e.status === "starting" || e.status === "stopping" ? "amber" : e.status === "stopped" ? "off" : "brick");
function renderEngineLine(e) {
  const box = $("#engine-line");
  setProp(box, "hidden", !e);
  if (!e) { composerWarn("engine", ""); return; }
  e = ladderUp(e) || e; // another version of the model runs: that's the one to show, and stop
  let btn = "";
  if ((e.status === "ready" || e.status === "starting") && !e.external) btn = `<button type="button" class="link small" data-engine-stop="${esc(e.id)}">Stop it now</button>`;
  else if (e.status === "stopped") btn = `<button type="button" class="link small" data-engine-start="${esc(e.id)}">Start it now</button>`;
  else if (e.status === "error" || e.status === "missing") btn = `<button type="button" class="link small" data-engine-start="${esc(e.id)}">Try again</button>`;
  const lending = S.lending && S.lending.state && S.lending.state !== "disconnected";
  // Set up to see pictures (a vision projector in engines.json) but it can't now: why (engine_pictures.go).
  const blind = e.no_sight ? `<span class="warn">${esc(`It can't see pictures now: ${e.no_sight}.`)}</span>` : "";
  // On a graphics card of its own an engine you use has it, so lending offers none of Ollama's models
  // then (holds_gpu, engine_giveway.go); a Mac's memory is shared, and they're lent beside it.
  const lentToo = e.lend ? "It's lent to your network too, so others can start it. " : "";
  const lendWord = !lending ? "" : e.holds_gpu ? (e.lend ? `${lentToo}While you use it, your Ollama models aren't lent.` : "While you use it, your Ollama models aren't lent: it has the GPU.")
    : `${lentToo}Lending is on, so someone's job could use this computer's memory while it runs.`;
  setHTML(box, `<span class="led ${engineLED(e)}"></span><span>${esc(engineLine(e, typingWould(e)))}</span>${btn}${e.waiting ? `<span class="warn">${esc(e.waiting)}</span>` : ""}${blind}${lendWord ? `<span class="warn">${esc(lendWord)}</span>` : ""}`);
  // What needs you shows under the message box too: the rest of it is in Session.
  const bad = e.status === "error" || e.status === "missing";
  composerWarn("engine", bad ? `<span class="err">${esc(engineLine(e))}</span>${btn}` : e.waiting ? `<span>${esc(e.waiting)}</span>` : "");
}
// The line under the message box, only for what needs you now (each part by who set it).
const warnParts = {};
function composerWarn(part, html) {
  warnParts[part] = html;
  const all = Object.values(warnParts).filter(Boolean);
  const box = $("#composer-warn");
  setProp(box, "hidden", !all.length);
  setHTML(box, all.join(""));
}
// ---------- an engine's window (the Context slider) ----------
// How long an engine takes to start again with another window: its server reads all of a chat once more.
const restartTakes = (sends) => (sends > 60000 ? "a minute or two, and several more to read this long chat again" : "about 1 to 2 minutes");
const ctxWordK = (n) => (n >= 1048576 ? `${+(n / 1048576).toFixed(2)}M` : `${Math.round(n / 1024)}K`);
// An engine's ladder (engine_ladder.go): the windows a chat on it can have, smallest first, with the
// version of its model that has each; null when it has only its own window.
// An engine that grows (grows) has one even when the slider is set down to its first window.
const ladderOf = (e) => (e && e.grows && e.ladder && e.ladder.length ? e.ladder : null);
// sameModel says whether engines a and b (views) are versions of one model: a chat moves between them.
const sameModel = (a, b) => !!(a && b && (a.id === b.id || (a.family && a.family === b.family)));
const engineById = (id) => ((S && S.engines) || []).find((x) => x.id === id);
// growRoom is the room a request should have in the window before it goes (Go's growRoom).
function growRoom(e, level) {
  if (!e || !(e.thinking || []).length) return 8192;
  const l = level || e.default_thinking;
  return l === "off" ? 4096 : l === "low" || l === "minimal" ? 8192 : l === "xhigh" || l === "max" ? 32768 : 16384;
}
// reserveRoom is growRoom held to a quarter of top, the most the model holds here (Go's reserveRoom).
const reserveRoom = (e, level, top) => Math.min(growRoom(e, level), Math.max(Math.floor(top / 4), 4096));
// ladderFit is the version and window a request that needs need tokens gets (Go's fitLocked): the
// first rung that holds it, at its server's window when it runs with one that holds it (the one
// it's set to, or one a chat grew it to), else the top.
function ladderFit(lad, need) {
  const run = (id) => {
    const x = engineById(id);
    if (!x || x.status !== "ready") return 0;
    if (x.external) return x.context;
    return x.running_context && (x.running_context === x.context || x.grown) ? x.running_context : 0;
  };
  for (const r of lad) {
    if (r.window < need) continue;
    const w = run(r.id);
    return w >= need ? { ...r, window: w } : r;
  }
  const top = lad[lad.length - 1], w = run(top.id);
  return w > top.window ? { ...top, window: w } : top;
}
// The model picker shows a model's versions as one entry: its first version's, which a chat starts
// on and moves up from, named for the model with the windows it spans (ladder_name).
const ladderLead = (e) => !ladderOf(e) || e.ladder[0].id === e.id;
const ladderLabel = (e) => {
  const lad = ladderOf(e);
  if (!lad) return e.name;
  const lo = ctxWordK(lad[0].window), hi = ctxWordK(lad[lad.length - 1].window);
  return `${e.ladder_name || e.name} (${lo === hi ? lo : `${lo}–${hi}`})`;
};
// leadModel is the picker's value for engine e: its model's entry when it's one of its versions.
const leadModel = (e) => (ladderOf(e) ? `engine:${e.ladder[0].id}` : e.model);
// leadValue is a picker value with any version of a model standing for the model's one entry.
const leadValue = (v) => { const e = typeof v === "string" ? engineFor(v) : null; return e ? leadModel(e) : v; };
// ladderUp is another version of e's model that's up (starting, running or stopping): with one entry
// for the model, the line under the message box shows that one, which is what runs.
function ladderUp(e) {
  if (!ladderOf(e) || !e.family) return null;
  const up = (x) => ["starting", "ready", "stopping"].includes(x.status);
  return up(e) ? null : ((S && S.engines) || []).find((x) => x.id !== e.id && x.family === e.family && up(x)) || null;
}
// ladderWords says how a chat on e grows: its model's windows in order, each version named once.
function ladderWords(e) {
  const lad = ladderOf(e);
  if (!lad) return "";
  return lad.map((r, i) => (i > 0 && lad[i - 1].id === r.id ? ctxWordK(r.window) : `${r.id === e.id ? "this one" : esc(r.name)} at ${ctxWordK(r.window)}`)).join(" → ");
}
const ctxNum = (n) => (n >= 1024 ? `${(n / 1024).toFixed(n >= 102400 ? 0 : 1)}K` : String(Math.max(0, n))); // K = 1,024, as the window's own label
// sliderAt is what the Context slider stands for: for an engine that grows, how far a chat on its
// model may grow before Chimera compacts it (limit); for another, its window.
const sliderAt = (e) => (ladderOf(e) ? e.limit || e.ladder_max : e.context);
function ctxSteps(e) {
  const grows = ladderOf(e), max = grows ? e.ladder_max : e.max_context || 1048576, at = sliderAt(e);
  const least = grows ? e.ladder[0].window : 0; // a chat starts there: it can't grow to less
  const steps = (e.context_steps || []).filter((n) => n <= max && n >= least);
  for (const n of grows ? [least, at, max] : [at]) if (!steps.includes(n)) steps.push(n);
  return steps.sort((a, b) => a - b);
}
// What the chat sends, part by part, counted the way Chimera counts it (3 characters a token,
// 64 more a message): your messages (with their notes, room lines and lines on the page), notes on
// your files, its replies, and only with tools its thinking and tool rounds (earlier thinking not
// with thinking off); a compaction's summary in place of what it sums up; the 40-message cut;
// and what you're typing. sees is how the pictures an engine was shown go (engine_pictures.go):
// true as pictures, at the tokens Chimera recorded for each; false as the line that takes their
// place; undefined for a model that isn't an engine, which never gets them. An engine (engine),
// with tools or not, is sent edited replies as the chat shows them, and no line asking for edits.
const PICS_LINE_TOKENS = 23, PIC_LINE_TOKENS = 19; // those lines for a message's pictures and a call's, as Chimera counts them
// How long a tool call's arguments are as JSON, counted once a call: a long chat's are megabytes, and it's counted at every state.
const argsLen = ((seen) => (a) => { if (!a || typeof a !== "object") return JSON.stringify(a || {}).length; if (!seen.has(a)) seen.set(a, JSON.stringify(a).length); return seen.get(a); })(new WeakMap());
// An answer that was gone over before you got it goes again with the line on what was found in it (goneOver in twins_tools.go).
const goneOver = (r) => !!r.text && String(r.pick_up || "").startsWith("[Chimera: before the person gets this, ");
// Of thinking that was ended, and of a call that was cut off, only the line goes again, without what it had thought. When the reply was
// stopped right after a line that has it go on, not even that goes: an answer before it does (enoughAlone and sentRounds in think_enough.go).
const wasEnough = (r) => /^\[Chimera: (?:that was enough thinking for this step|your last call was cut off|no more tools in this reply|before the person gets this, go on with it)/.test(r.pick_up || "");
const pickUpSent = (r) => (wasEnough(r) ? r.pick_up.replace(/\]\n\n[^]*$/, "]") : r.pick_up);
// (What a stopped reply's last step says of the facts that were being looked up for it asks for nothing: that goes.)
const sentRounds = (m) => { const all = m.rounds || []; let n = all.length; if ((m.content || "").trim() || !n) return all; if (/^\[Chimera: that reply ended before you heard/.test(all[n - 1].pick_up || "")) return [...sentRounds({ ...m, rounds: all.slice(0, -1) }), all[n - 1]]; while (n && wasEnough(all[n - 1])) if (goneOver(all[--n])) return [...all.slice(0, n), { ...all[n], pick_up: "" }]; return all.slice(0, n); };
function chatParts(tools, sees, engine) {
  const est = (s) => Math.floor((s || "").length / 3) + 64;
  const p = { mine: 0, files: 0, pictures: 0, skills: 0, vmc: 0, replies: 0, thinking: 0, calls: 0, summary: 0, draft: 0 };
  const cs = chat.sess && chat.sess.loaded && chat.sess.id === chat.current ? chat.sess : null;
  const comp = cs && cs.compact && cs.compact.upto >= 2 ? cs.compact : null;
  let list = $$("#messages .msg").filter((el) => el._m).map((el) => ({ m: el._m, i: Number(el.dataset.index) }))
    .filter(({ m }) => !(m.role === "assistant" && (m.status === "pending" || m.status === "error" || (!(m.content || "").trim() && !(tools && sentRounds(m).length)))));
  if (comp) { // its first message, the summary, then what comes after the part it sums up
    const head = list.filter((x) => x.i === 0), tail = list.filter((x) => x.i >= comp.upto);
    list = head.concat([{ m: { role: "assistant", _summary: true }, i: 1 }], tail);
  }
  let last = list.slice(-40);
  if (list.length > 40) while (last.length && last[0].m.role !== "user") last = last.slice(1); // as Chimera sends it (lastForty)
  const thinkOff = $("#sel-think").value === "off"; // the template leaves earlier thinking out then
  let asked = ""; // the line on the page the message before a reply went with
  let briefPics; // whether the model picked now gets the visual memory's pictures, worked out once it matters
  let newestPics; // and the newest message whose brief's pictures go (only its do), worked out once it matters
  for (const { m, i } of last) {
    if (m._summary) { p.summary += comp.after || 0; asked = ""; continue; }
    if (m.role === "user") {
      asked = m.edit_line || "";
      if (m.by) p.skills += est(m.content); // Chimera's message about the characters (characters.go)
      else p.mine += est((m.content || "") + (m.notes_line ? `\n\n${m.notes_line}` : "") + (m.time_line ? `\n\n${m.time_line}` : "") + (m.net_line ? `\n\n${m.net_line}` : "") + (m.game_line ? `\n\n${m.game_line}` : "") + (m.docs_line ? `\n\n${m.docs_line}` : "") + (editLineSent(m, engine) ? `\n\n${editLineSent(m, engine)}` : ""));
      if (m.files_note) p.files += est(m.files_note) - 64;
      if (m.orch_line && !(comp && i === 0)) p.calls += est(m.orch_line) - 64; // what the pieces of its plan gave (a summary has the first message's)
      if (m.skill_line) p.skills += est(m.skill_line) - 64; // a tested skill Chimera sent with it (skills_pick.go)
      // The visual memory's brief it went with (vmc_chat_brief.go), unless a compaction since drops it: its
      // words after the time line, and its pictures, at the tokens Chimera recorded for each, for a model
      // that gets them (an engine whose chat sees, a big Ollama model that sees, picked by name).
      if ((m.vmc_line || (m.vmc_pictures || []).length) && vmcBriefSent(m, comp)) { // only a message with a brief reaches its helpers
        if (m.vmc_line) p.vmc += Math.floor(`\n\n${m.vmc_line}`.length / 3);
        if ((m.vmc_pictures || []).length) {
          if (newestPics === undefined) newestPics = vmcNewestBriefPics(last.map((x) => x.m).filter((x) => vmcBriefSent(x, comp)));
          if (briefPics === undefined && m === newestPics) briefPics = vmcBriefGetsPictures(sees, engine, engine ? null : pickedOllama($("#sel-model").value));
          if (briefPics && m === newestPics) p.vmc += m.vmc_pictures.reduce((n, x) => n + ((x && x.tokens) || 0), 0);
        }
      }
      if (tools && m.room_line) p.mine += 64;
      const shown = sees === undefined ? [] : (m.attached || []).filter((f) => f.seen && f.seen.sum);
      if (shown.length && sees) p.pictures += shown.reduce((n, f) => n + (f.seen.tokens || 0), 0);
      else if (shown.length) p.mine += PICS_LINE_TOKENS;
      continue;
    }
    p.replies += est(replySent(m, asked, engine));
    if (!tools) continue;
    if (m.thinking && !thinkOff) p.thinking += est(m.thinking) - 64;
    for (const r of sentRounds(m)) {
      if (r.pick_up) { p.thinking += (goneOver(r) ? est((r.thinking || "") + r.text) : 0) + est(pickUpSent(r)); continue; } // the line it went on from goes again (pickup.go)
      p.thinking += est((r.thinking || "") + (r.text || ""));
      for (const c of r.calls || []) {
        p.calls += Math.floor((String(c.name).length + argsLen(c.args)) / 3) + 64 + est(c.result);
        if (c.picture && sees) p.pictures += c.picture.tokens || 0; // look_at's picture, check_page's screenshot
        else if (c.picture && sees !== undefined) p.calls += PIC_LINE_TOKENS;
      }
    }
  }
  const draft = $("#prompt").value;
  if (draft.trim()) p.draft = Math.floor(draft.length / 3) + 64;
  return p;
}

// The parts of a context window, as Claude shows them: a grid of a hundred squares, each a
// hundredth of the window (or of what's sent, for a model whose window isn't known here),
// coloured by what takes it, and a line for each part.
const CTX_PARTS = [
  ["system", "Chimera's note", "#7d848b"], ["tools", "Tool definitions", "#5a6168"], ["notes", "Your notes", "#e2b062"],
  ["summary", "Summary of earlier messages", "#b39ddb"], ["mine", "Your messages", "#93d4ee"], ["files", "Notes on your files", "#9fcf9f"],
  ["pictures", "Pictures it's shown", "#c8d65f"], ["skills", "Skills it was given", "#7572ee"], ["vmc", "Visual memory", "#5fc4b4"], ["replies", "Its replies", "#dadde0"], ["thinking", "Its thinking", "#5d9db5"], ["calls", "Tool calls and results", "#e39c7a"],
  ["draft", "What you're typing", "#f2f4f5"],
];
function ctxBreakHTML(vals, window) {
  const used = CTX_PARTS.reduce((n, [k]) => n + (vals[k] || 0), 0);
  const denom = window || used || 1, cells = 100;
  // a square for each part's share, rounded so they add up, any part there at all getting one
  const want = CTX_PARTS.map(([k]) => ((vals[k] || 0) / denom) * cells);
  const got = want.map((w) => (w > 0 ? Math.max(1, Math.floor(w)) : 0));
  let room = (window ? Math.min(cells, Math.round((used / denom) * cells)) : cells) - got.reduce((a, b) => a + b, 0);
  const order = want.map((w, k) => [w - Math.floor(w), k]).sort((a, b) => b[0] - a[0]);
  for (let j = 0; room > 0 && j < order.length; j++) if (want[order[j][1]] > got[order[j][1]]) { got[order[j][1]]++; room--; }
  for (let j = got.length - 1; room < 0 && j >= 0; j--) while (room < 0 && got[j] > 1) { got[j]--; room++; }
  const squares = [];
  got.forEach((n, k) => { for (let j = 0; j < n && squares.length < cells; j++) squares.push(`<i style="background:${CTX_PARTS[k][2]}" title="${esc(CTX_PARTS[k][1])}"></i>`); });
  while (squares.length < cells) squares.push(`<i class="free" title="Free"></i>`);
  const pct = (n) => { const v = (100 * n) / denom; return v >= 10 ? `${Math.round(v)}%` : v >= 0.1 ? `${v.toFixed(1)}%` : "<0.1%"; };
  const rows = CTX_PARTS.filter(([k]) => vals[k] > 0).map(([k, label, color]) => `<li><i style="background:${color}"></i><span>${label}</span><b>${ctxNum(vals[k])}</b><em>${pct(vals[k])}</em></li>`);
  if (window) rows.push(`<li class="free-row"><i class="free"></i><span>Free</span><b>${ctxNum(Math.max(0, window - used))}</b><em>${pct(Math.max(0, window - used))}</em></li>`);
  return `<div class="waffle" role="img" aria-label="${esc(`${ctxNum(used)} tokens${window ? ` of ${ctxWordK(window)}` : ""}`)}">${squares.join("")}</div><ul class="ctx-legend">${rows.join("")}</ul>`;
}

function renderContext(e, preview) {
  const wrap = $("#ctx-wrap"), line = $("#ctx-line"), range = $("#ctx-range"), mini = $("#ctx-mini");
  const cs = chat.current && chat.sess && chat.sess.loaded && chat.sess.id === chat.current ? chat.sess : null;
  const notesOff = cs ? !!cs.no_notes : !!chat.noNotes;
  if (!e && typeof toolsEngine === "function") e = toolsEngine(); // a model in Ollama with its tools has a window of its own, and counts like an engine (tools.js)
  setProp(wrap, "hidden", !e || !!e.ollama);
  for (const el of [line, mini]) setProp(el, "hidden", !e);
  if (!e) {
    composerWarn("ctx", "");
    // An Ollama chat, or one on another computer's model: Chimera's own note and your notes as a
    // system message (none for a chat from before notes), then the chat. Its window is the model's.
    const p = chatParts(false, ollamaSees(), false), legacy = cs && cs.legacy;
    const vals = { ...p, system: legacy ? 0 : S.chat_note_tokens || 0, notes: legacy || notesOff ? 0 : cs ? cs.notes_tokens || 0 : S.notes_tokens || 0 };
    const total = CTX_PARTS.reduce((n, [k]) => n + (vals[k] || 0), 0);
    setHTML($("#rail-ctx-break"), `<p class="rail-note">This chat sends about ${ctxNum(total)} tokens. How much of it a model holds depends on the model and the computer that answers.</p>${ctxBreakHTML(vals, 0)}`);
    renderCompact(cs);
    return;
  }
  const steps = ctxSteps(e);
  if (!preview && range._drag && range._steps) preview = range._steps[Number(range.value)]; // a refresh mid-drag keeps the drag
  const ctx = preview || e.context;
  if (!range._drag) {
    setProp(range, "max", String(steps.length - 1));
    setProp(range, "value", String(Math.max(0, steps.indexOf(sliderAt(e)))));
    range._steps = steps; range._for = e.id;
    if (window.rangeFill) rangeFill(range); // (webkit.js)
  }
  setText($("#ctx-val"), ctxWordK(preview || sliderAt(e)));
  // For an engine that grows, the slider is how far a chat's window grows before it's compacted.
  if (wrap._title === undefined) wrap._title = wrap.title;
  setText($("span", wrap), ladderOf(e) ? "Grows to" : "Window");
  setProp(wrap, "title", ladderOf(e) ? "How far a chat's window grows before Chimera sums up its middle. A chat starts small and grows as it needs; set it lower and chats compact sooner."
    + (e.own_context ? ` Past ${ctxWordK(e.own_context)}, the longest text its model was trained on, its sense of place is stretched to reach further.` : "") : wrap._title);
  // With Chimera's note to the model, as this chat sends it: a chat from before notes has
  // the old note and no tools; one that started has its own (chat_notes.go).
  let tools = !!e.tools, noteT = e.note_tokens || 0, toolT = e.tools ? e.tool_tokens || 0 : 0, notesT = 0;
  if (cs && cs.legacy && !e.ollama) { tools = false; noteT = e.legacy_note_tokens || 0; toolT = 0; }
  else if (startedWith(cs, e)) { tools = !!cs.tools; noteT = cs.note_tokens || 0; toolT = cs.tools ? cs.tool_tokens || 0 : 0; notesT = cs.notes_tokens || 0; }
  else { notesT = cs ? cs.notes_tokens || 0 : notesOff ? 0 : S.notes_tokens || 0; noteT += notesT; }
  if (typeof programTokens === "function" && tools) { const n = programTokens(startedWith(cs, e) ? cs : null); noteT += n; toolT += n; } // the open programs it's still to get (programs.js)
  // Pictures (engine_pictures.go): what this chat's engine was shown, as Chimera recorded them,
  // and those you're attaching, at the most they'll take.
  const sees = chatSees(e, cs), parts = chatParts(tools, sees, true);
  const drafted = sees && chat.files.length && !chat.describeOff ? Math.min(showCount(chat.files, turning()), e.see_max || 6) : 0;
  parts.pictures += drafted * (e.picture_tokens || 0);
  if (e.ollama) parts.thinking = Math.max(0, parts.thinking - chatLeftOut(sees).thinking); // it isn't sent what its earlier replies thought
  const used = Object.values(parts).reduce((a, b) => a + b, 0) + noteT; // the chat as it stands
  chat.ctxUsed = { id: e.id, used };
  const level = $("#sel-think").value;
  // Its ladder (engine_ladder.go): the version and window the next message gets, growing to the top
  // as the chat does. Without one, the window it's set to (or the one being dragged to).
  const lad = !preview && ladderOf(e);
  const most = lad ? lad[lad.length - 1].window : ctx; // the most it grows to: past that, room is made
  const room = reserveRoom(e, level, most);
  // Too big for that with room to answer: before the next message Chimera makes room by itself.
  // Earlier thinking and tool results stay in the chat but aren't sent again (chatLeftOut), and if
  // that's not enough, the chat's middle is summed up. What's sent is shown beside the whole.
  const tooBig = !preview && used + 512 + room > most;
  const lo = tooBig && tools ? chatLeftOut(sees) : { thinking: 0, calls: 0, pictures: 0, all: 0 };
  if (e.ollama) { lo.all -= lo.thinking; lo.thinking = 0; }
  const sends = used - lo.all, sums = tooBig && sends + 512 + room > most && sumsAlone();
  const fit = lad ? ladderFit(lad, Math.min(sends, most) + 512 + room) : null;
  const win = fit ? fit.window : ctx, top = lad ? Math.max(win, most) : ctx;
  const shows = sends; // what the bar and the ring count: what the next message sends, a summary to come aside
  const left = win - shows - 512;
  const pct = Math.min(100, Math.round((100 * shows) / win));
  let cls = "", warn = "";
  if (sums) { cls = "tight"; warn = `<span class="warn">Even without its earlier thinking and tool results, this chat (about ${ctxNum(sends)} as it's sent) leaves too little of ${ctxWordK(top)}, the most ${lad ? "this model" : esc(e.name)} holds here, for thinking and the answer: before your next message, Chimera sums up its middle. The messages stay here, and Undo brings them back.${lad || e.ollama ? "" : " Or give it a bigger window below."}</span>`; }
  else if (top - sends - 512 < 1024) { cls = "full"; warn = `<span class="err">${preview ? "Too" : "This chat is too"} long for a window of ${ctxWordK(top)}.</span>`; }
  else if (left < 32768 && win >= top && ["high", "xhigh", "max"].includes(level)) { cls = "tight"; warn = `<span class="warn">On ${level === "max" ? "Max" : level === "xhigh" ? "xhigh" : "High"}, thinking alone can take tens of thousands of tokens.</span>`; }
  const shown = !drafted ? "" : drafted === 1 ? ` (the picture it'll be shown is counted, at up to ${ctxNum(e.picture_tokens || 0)} tokens)` : ` (the ${drafted} pictures it'll be shown are counted, at up to ${ctxNum(e.picture_tokens || 0)} tokens each)`;
  const files = chat.files && chat.files.length ? `, plus notes on the files you attach${shown}` : "";
  let restart = "";
  const other = fit && fit.id !== e.id ? engineById(fit.id) : null;
  if (other) restart = ` Your next message goes to ${esc(other.name)}, the version of this model that holds it${other.status === "ready" ? "" : ": it starts, then reads the chat once"}.`;
  else if (e.running_context && e.running_context !== win) restart = ` ${esc(e.name)} is running with ${ctxWordK(e.running_context)}; your next message restarts it with ${ctxWordK(win)} (${restartTakes(sends)}).`;
  else if (preview && preview !== sliderAt(e)) restart = ladderOf(e) ? ` Let go to have chats grow to ${ctxWordK(preview)}, then compact.` : " Let go to set it.";
  const grows = lad && win < top && !sums ? ` The window grows as the chat does, up to ${ctxWordK(top)}.` : "";
  if (preview && ladderOf(e)) { // dragging the slider of an engine that grows: what the setting does
    setHTML(line, `<span>This chat: about ${ctxNum(used)} tokens. Let go to have chats on this model start at ${ctxWordK(e.ladder[0].window)} and grow to ${ctxWordK(Math.max(preview, e.ladder[0].window))} as they need, then compact.</span>`);
    return;
  }
  const room2 = left > 0 ? ` ${ctxNum(left)} left for thinking and the answer.` : " No room left.";
  const says = sums ? `This chat: about ${ctxNum(used)} tokens in all${files}.`
    : lo.all > 0 ? `This chat: about ${ctxNum(used)} tokens in all${files}. Your next message sends about ${ctxNum(sends)} of ${ctxWordK(win)}: ${ctxNum(lo.all)} of earlier thinking and tool results stay in the chat but aren't sent again.${left > 0 ? room2 : ""}`
    : `This chat: about ${ctxNum(used)} of ${ctxWordK(win)} tokens${files}.${room2}`;
  setHTML(line, `<span class="ctx-bar ${cls}" title="${pct}% of the window"><span style="width:${pct}%"></span></span>`
    + `<span>${says}${grows}${restart}</span>${warn}`);
  // The ring beside Send, and what needs you under the message box.
  setProp(mini, "className", `ctx-mini ${cls}`);
  setText($("#ctx-mini-val"), `${ctxNum(shows)} / ${ctxWordK(win)}`);
  const arc = `${shows > 0 ? Math.max(3, pct) : 0} 100`;
  if (mini._arc !== arc) { mini._arc = arc; $(".ctx-arc", mini).style.strokeDasharray = arc; }
  setProp(mini, "title", lo.all > 0 && !sums
    ? `Your next message sends about ${ctxNum(sends)} of ${ctxWordK(win)} tokens: this chat is about ${ctxNum(used)} in all, and its earlier thinking and tool results aren't sent again. Click for Session.`
    : sums ? `This chat: about ${ctxNum(used)} tokens in all, about ${ctxNum(sends)} as it's sent: before your next message, Chimera compacts it to fit ${ctxWordK(top)}. Click for Session.`
    : `This chat: about ${ctxNum(used)} of ${ctxWordK(win)} tokens (${pct}%). ${room2.trim()}${grows} Click for Session.`);
  const short = sums ? `<span class="warn">Before your next message, Chimera compacts this chat: its middle is summed up to fit ${ctxWordK(top)}. The messages stay here, and Undo brings them back.</span>` : warn;
  composerWarn("ctx", short ? `${short}<button type="button" class="link" data-rail-show="rs-context">Context</button>` : "");
  // Session's parts: as they're sent, with what's left out on a line of its own (still in the chat).
  const vals = { ...parts, system: Math.max(0, noteT - toolT - notesT), tools: toolT, notes: notesT };
  let after = "";
  if (lo.all > 0 && !sums) {
    vals.thinking = Math.max(0, vals.thinking - lo.thinking); vals.calls = Math.max(0, vals.calls - lo.calls); vals.pictures = Math.max(0, vals.pictures - lo.pictures);
    after = `<p class="rail-note ctx-leftout">Left out of what's sent: about ${ctxNum(lo.all)} tokens of earlier thinking and tool results. They're still in this chat, and the model can read a file again if it needs it.</p>`;
  } else if (sums) {
    after = `<p class="rail-note ctx-leftout">Too little of ${ctxWordK(top)}, the most it holds, is left for thinking and the answer: before your next message, Chimera sums up this chat's middle. Above, as the chat stands.</p>`;
  }
  setHTML($("#rail-ctx-break"), ctxBreakHTML(vals, sums ? 0 : win) + after);
  renderCompact(cs);
}

// chatLeftOut is about what Chimera leaves out of what it sends once a chat is too big for the most
// its model holds (engine_compact.go's compactChat): every earlier reply's thinking and, of their tool
// rounds, the thinking, each result or argument of more than 400 characters (a line saying what it
// was goes instead) and the pictures calls showed. Results it couldn't have again go whole (Go's
// staysWhole). The chat keeps them all. sees: pictures count.
const STAYS_WHOLE = ["start_jobs", "make_assets", "job_results", "asset_status"];
function chatLeftOut(sees) {
  const est = (s) => Math.floor((s || "").length / 3), out = { thinking: 0, calls: 0, pictures: 0, all: 0 };
  const cut = (v) => (typeof v === "string" ? (v.length > 400 ? Math.max(0, est(v) - 15) : 0) // strings at any depth, as compactArgs has them
    : v && typeof v === "object" ? Object.values(v).reduce((n, x) => n + cut(x), 0) : 0);
  const cs = chat.sess && chat.sess.loaded && chat.sess.id === chat.current ? chat.sess : null;
  const comp = cs && cs.compact && cs.compact.upto >= 2 ? cs.compact : null;
  const thinkOff = $("#sel-think").value === "off";
  let list = $$("#messages .msg").filter((el) => el._m).map((el) => ({ m: el._m, i: Number(el.dataset.index) }));
  if (comp) list = list.filter((x) => x.i === 0 || x.i >= comp.upto); // in the summary: not sent anyway
  for (const { m } of list.slice(-40)) {
    if (m.role !== "assistant" || m.status === "pending" || m.status === "error") continue;
    if (m.thinking && !thinkOff) out.thinking += Math.max(0, est(m.thinking) - 64);
    for (const r of m.rounds || []) {
      if (r.pick_up) { if (goneOver(r)) out.thinking += est((r.thinking || "") + r.text) + 64; continue; }
      out.thinking += est(r.thinking);
      for (const c of r.calls || []) {
        if ((c.result || "").length > 400 && (c.error || !STAYS_WHOLE.includes(c.name))) out.calls += Math.max(0, est(splitBack(c.result)[0]) - 45);
        if (c.args && typeof c.args === "object") out.calls += cut(c.args);
        if (c.picture && sees) out.pictures += c.picture.tokens || 0;
      }
    }
  }
  out.all = out.thinking + out.calls + out.pictures;
  return out;
}

// Compaction under Session → Context (compact.go): a button and a switch (the user's ask, Dec 22 2026: "all we
// need is a 'compact' button to compact the chat whenever with just a click; then an 'auto compact' feature that
// allows chats to get compacted after a set amount of chats"). Compact sums the chat up at once, all but its first
// message and its newest exchanges (compactPick), written by the chat's engine itself or, for another model's
// chat, by a model in Ollama here. Auto compact does it before your next message each time as many of yours as you
// set have been answered since the last summary. It's the chat's own (Session.CompactEvery), and a new chat starts
// the way you last left it on this computer.
const COMPACT_LEAST = 1000, COMPACT_STAYS = 4000; // compact.go's compactAskedLeast (less isn't worth a summary) and compactStays
const COMPACT_EVERY = [3, 5, 10, 15, 20, 30, 50];
const keptNumber = (key, other) => { const v = localStorage.getItem(key), n = Number(v); return v !== null && Number.isInteger(n) && n >= 0 && n <= 200 ? n : other; };
const newChatEvery = () => keptNumber("chimera.compactEvery", 0);
async function setCompactEvery(n) {
  try { localStorage.setItem("chimera.compactEvery", String(n)); if (n) localStorage.setItem("chimera.compactN", String(n)); } catch { /* private mode */ }
  const cs = railSess();
  if (cs) {
    const was = cs.compact_every || 0;
    cs.compact_every = n; // at once, so the switch doesn't jump back
    renderCompact(cs);
    try { await api("PATCH", `/api/sessions/${cs.id}`, { compact_every: n }); } catch (e) { cs.compact_every = was; toast(e.message, true); }
  }
  renderCompact(railSess());
}
// sinceCompacted is how many of your messages the open chat holds since its last summary (compact.go's own).
function sinceCompacted(cs) {
  const c = cs.compact, from = c ? Math.max(c.len || 0, c.upto) : 0;
  return $$("#messages .msg.user").filter((el) => el._m && el._m.by !== "chimera" && Number(el.dataset.index) >= from).length;
}
// spanWords names messages[from:upto], counted from 1: "messages 2–9", or "message 2".
const spanWords = (from, upto) => (upto - from <= 1 ? `message ${from + 1}` : `messages ${from + 1}–${upto}`);
// spanTokens is about what messages[from:upto] take as they're sent, as compact.go counts them: their
// words and lines, an engine's pictures as it's to get them next, a visual memory's brief as it's sent
// now (vmc_chat_brief.go: an earlier compaction dropped those before it; its pictures go only with the
// newest message that has any), and with work, the replies' thinking and tool rounds an engine is sent
// again until they're summed up (compactSentMost).
function spanTokens(els, from, upto, work) {
  const cs = railSess(), eng = cs && cs.note_for ? ((S && S.engines) || []).find((x) => x.id === cs.note_for) : null;
  const sees = cs && cs.note_for ? (cs.note_for.startsWith("ollama:") ? !!cs.sees : chatSees(eng, cs)) : undefined;
  const third = (t) => Math.floor((t || "").length / 3);
  const comp = cs && cs.compact && cs.compact.upto >= 2 ? cs.compact : null;
  let tokens = 0;
  let newestPics; // the newest message whose brief's pictures go (only its do), worked out once it matters
  for (const el of els) {
    const i = Number(el.dataset.index), m = el._m;
    if (i < from || i >= upto) continue;
    const brief = !!(m.vmc_line || (m.vmc_pictures || []).length) && vmcBriefSent(m, comp); // only a message with a brief reaches its helpers
    if (brief && (m.vmc_pictures || []).length && newestPics === undefined) newestPics = vmcNewestBriefPics(els.map((x) => x._m).filter((x) => x && vmcBriefSent(x, comp)));
    const briefTokens = brief && m === newestPics ? (m.vmc_pictures || []).reduce((n, x) => n + ((x && x.tokens) || 0), 0) : 0;
    // estimateTokens' 64, and compactBefore's own 64 a message
    tokens += third((m.content || "") + (m.files_note || "") + (m.notes_line || "") + (m.time_line || "") + (m.net_line || "") + (m.skill_line || "") + (m.docs_line || "") + (brief ? m.vmc_line || "" : "") + (m.jobs_line || "") + (m.orch_line || "")) + 128;
    if (sees === undefined) { tokens += briefTokens; continue; } // not an engine's chat: its pictures went only to a model that takes them
    const shown = (m.attached || []).filter((f) => f.seen && f.seen.sum);
    if (sees) tokens += shown.reduce((n, f) => n + (f.seen.tokens || 0), 0) + briefTokens;
    else if (shown.length) tokens += PICS_LINE_TOKENS;
    for (const r of m.rounds || []) for (const c of r.calls || []) if (cs.tools && c.picture) tokens += sees ? c.picture.tokens || 0 : PIC_LINE_TOKENS;
    if (!work || m.role !== "assistant") continue;
    tokens += third(m.thinking) + 64;
    for (const r of sentRounds(m)) {
      if (r.pick_up) { tokens += (goneOver(r) ? third((r.thinking || "") + r.text) + 64 : 0) + third(pickUpSent(r)) + 64; continue; }
      tokens += third((r.thinking || "") + (r.text || "")) + 64;
      for (const c of r.calls || []) tokens += Math.floor(((c.name || "").length + (c.args ? argsLen(c.args) : 0) + (c.result || "").length) / 3) + 80;
    }
  }
  return tokens;
}
// compactPlan is what your next message would have summed up, keeping k of the newest exchanges whole
// besides it: messages[from:upto] and about how many tokens they take now; null with nothing between.
function compactPlan(k) {
  const els = $$("#messages .msg").filter((el) => el._m && el._m.status !== "pending");
  if (!els.length) return null;
  const users = els.filter((el) => el._m.role === "user").map((el) => Number(el.dataset.index));
  let upto = Number(els[els.length - 1].dataset.index) + 1;
  if (k > 0) {
    if (users.length <= k) return null;
    upto = users[users.length - k];
  }
  if (upto < 2) return null;
  const c = chat.sess && chat.sess.compact, from = c && c.upto <= upto ? c.upto : 1;
  if (from >= upto) return { from, upto, tokens: 0, done: true };
  return { from, upto, tokens: spanTokens(els, from, upto, true) };
}
// manySteps says whether a reply has more steps than one by a model in Ollama had before it could go on by itself (ollama_goes_on.go).
const manySteps = (m) => (m.rounds || []).filter((r) => (r.calls || []).length).length > 60;
// sumsAlone says whether there's something for Chimera to sum up by itself before your next message, once a chat no
// longer fits (compact.go's compactable): 2,000 tokens or more after its first message, without the replies' work, but
// for results that go whole, and for the steps of its own model in Ollama when those are very many, in one reply or in all of them
// (manySteps in ollama_goes_on.go; another model's aren't sent: keepsReplyWork in chat_notes.go). A shorter chat goes as it is.
function sumsAlone() {
  const els = $$("#messages .msg").filter((el) => el._m && el._m.status !== "pending"), plan = compactPlan(0), cs = railSess();
  if (!plan || plan.done) return false;
  const since = Date.parse(((cs && cs.start) || {}).tools_since);
  const own = els.filter((el) => cs && cs.note_for === `ollama:${el._m.model}` && !(Date.parse(el._m.at) < since)).flatMap((el) => el._m.rounds || []);
  if (own.filter((r) => (r.calls || []).length).length > 60) return true;
  const whole = els.slice(1).flatMap((el) => el._m.rounds || []).flatMap((r) => r.calls || []).filter((c) => !c.error && STAYS_WHOLE.includes(c.name));
  return spanTokens(els, 1, plan.upto, false) + whole.reduce((n, c) => n + Math.floor((c.result || "").length / 3), 0) >= 2 * COMPACT_LEAST;
}
// compactPick is what pressing Compact sums up (compact.go's compactPick, which decides): all but the newest two
// exchanges, or one, while they're small beside the rest. Another model's chat always keeps its newest one: the
// page it's working on may be nowhere but there. null: too little to be worth a summary, or nothing new.
function compactPick(cs) {
  if (cs.compact && !sinceCompacted(cs)) return null;
  const least = cs.note_for && !cs.note_for.startsWith("ollama:") ? 0 : 1, all = compactPlan(least);
  if (!all || all.done || all.tokens < COMPACT_LEAST) return null;
  for (let keep = 2; keep > least; keep--) {
    const p = compactPlan(keep);
    if (p && cs.compact && p.upto < cs.compact.upto) continue; // what's summed up already stays so
    if (p && !p.done && p.tokens >= COMPACT_LEAST && all.tokens - p.tokens <= Math.max(COMPACT_STAYS, all.tokens / 4)) return p;
  }
  return all;
}
const compacting = new Map(); // the chats the button is compacting now: id → what stops it
function renderCompact(cs) {
  const box = $("#rail-compact");
  if (!box) return;
  const c = cs && cs.compact, every = cs ? cs.compact_every || 0 : newChatEvery();
  const eng = cs && cs.note_for ? ((S && S.engines) || []).find((x) => x.id === cs.note_for) : null;
  const writing = !!cs && $$("#messages .msg").some((el) => el._m && el._m.status === "pending");
  let h = "";
  if (cs && compacting.has(cs.id)) {
    h += `<div class="cc-now"><span class="room-anim squeeze">${roomAnim()}</span><span class="cc-say" title="${eng ? esc(eng.ladder_name || eng.name) : "A model in Ollama"} is writing the summary">Summing up the older messages…</span><button type="button" class="btn small quiet" data-compact="stop">Stop</button></div>`;
  } else {
    const plan = cs && !writing ? compactPick(cs) : null;
    const say = plan ? `Turns about ${ctxNum(plan.tokens)} tokens into a short summary` : writing ? "Ready once this reply is done" : c ? "Nothing new to sum up yet" : "Nothing to sum up yet";
    h += `<div class="cc-now"><button type="button" class="btn small" data-compact="now"${plan ? "" : " disabled"} title="The older messages go to the model as a short summary, so there's room for more. They all stay here, and Undo sends them whole again.">${CHI_COMPACT}Compact</button><span class="cc-say">${say}</span></div>`;
  }
  if (c && c.upto >= 2) {
    h += `<p class="cc-done">${spanWords(1, c.upto).replace(/^m/, "M")} ${c.upto > 2 ? "go" : "goes"} as a summary: ${ctxNum(c.before)} → ${ctxNum(c.after)} tokens. <button type="button" class="link small" data-compact="show">See it</button> <button type="button" class="link small" data-compact="undo">Undo</button></p>`;
  }
  const n = cs ? sinceCompacted(cs) : 0, steps = COMPACT_EVERY.includes(every) || !every ? COMPACT_EVERY : [...COMPACT_EVERY, every].sort((a, b) => a - b);
  h += `<label class="check cc-auto" title="Compacts the chat by itself, before your next message. It's kept with this chat, and new chats start the way you last left it."><input type="checkbox" data-auto-compact${every ? " checked" : ""}><span>Auto compact</span></label>`;
  if (every) {
    h += `<div class="cc-every">After every <select data-compact-every aria-label="How many messages">${steps.map((x) => `<option value="${x}"${x === every ? " selected" : ""}>${x}</option>`).join("")}</select> messages<span class="cc-count">${n >= every ? "Due with your next one" : `${n} so far`}</span></div>`;
  }
  setHTML(box, h);
}
document.addEventListener("change", (e) => {
  if (e.target.closest("[data-auto-compact]")) setCompactEvery(e.target.checked ? keptNumber("chimera.compactN", 10) || 10 : 0);
  else if (e.target.closest("[data-compact-every]")) setCompactEvery(Number(e.target.value));
});
// compactNow is the Compact button. Its chat may not be the open one any more by the time it's done.
async function compactNow() {
  const cs = railSess();
  if (!cs || compacting.has(cs.id)) return;
  const id = cs.id, ctl = new AbortController();
  compacting.set(id, ctl);
  renderCompact(cs);
  let sess = null;
  try {
    sess = await api("POST", `/api/sessions/${id}/compact`, {}, ctl.signal);
    toast(`Compacted: about ${ctxNum(sess.compact.before)} tokens down to ${ctxNum(sess.compact.after)}`);
  } catch (e) { if (!ctl.signal.aborted) toast(e.message, true); }
  compacting.delete(id);
  if (chat.current !== id || !chat.sess) return;
  if (sess) { chat.sess.compact = sess.compact; drawCompacted(chat.sess); }
  renderRail();
}
function showCompactSummary() {
  const c = chat.sess && chat.sess.compact;
  if (!c) return;
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog notes-dialog" role="dialog" aria-modal="true" aria-labelledby="cs-title">
    <h2 class="dialog-title cs-title" id="cs-title">${CHI_COMPACT}<span>What the model gets for ${spanWords(1, c.upto)}</span></h2>
    <p class="fine">Written by ${esc(c.model)} on ${esc(new Date(c.at).toLocaleString())}.</p>
    <div class="cs-body msg"><div class="body">${md(c.summary)}${c.asks ? `<h4>Your own messages in that part, newest first</h4>${md(c.asks)}` : ""}</div></div>
    <div class="sf-buttons"><button type="button" class="btn primary" data-cs="done">Done</button></div></div>`;
  document.body.appendChild(box);
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  box.addEventListener("click", (e) => { if (e.target === box && e.detail < 2) close(); });
  $('[data-cs="done"]', box).addEventListener("click", close);
}
async function compactAction(act) {
  const id = chat.current;
  if (!id) return;
  if (act === "now") compactNow();
  else if (act === "stop") { const ctl = compacting.get(id); if (ctl) ctl.abort(); }
  else if (act === "show") showCompactSummary();
  else if (act === "undo") {
    if (!confirm("Send the whole chat to the model again? The summary is dropped.")) return;
    try { await api("DELETE", `/api/sessions/${id}/compact`); toast("The whole chat goes to the model again"); openSession(id); } catch (e) { toast(e.message, true); }
  }
}
async function setContext(id, tokens) {
  try {
    const v = await api("POST", `/api/engines/${id}/settings`, { context: tokens });
    if (ladderOf(v)) { toast(`Chats on ${v.ladder_name || v.name} now grow to ${ctxWordK(v.limit)}, then compact.`); return; }
    toast(v.running_context && v.running_context !== v.context
      ? `Window set to ${ctxWordK(v.context)}. ${v.name} restarts with it on your next message.`
      : `Window set to ${ctxWordK(v.context)}.`);
  } catch (err) { toast(err.message, true); if (S) renderContext(engineFor($("#sel-model").value)); } // (the slider goes back to what's saved)
}

function renderEngines() {
  const box = $("#engines"), wrap = $("#engines-wrap");
  if (!box) return;
  const list = (S.engines || []);
  wrap.hidden = !list.length;
  setHTML(box, list.map((e) => {
    const bits = [`up to <b>${ctxWord(ladderOf(e) ? e.limit : e.context)}</b> context`, `answers up to ${ctxWord(e.max_tokens)} tokens`];
    if (ladderOf(e)) bits.push(`a chat moves up its model's windows as it grows (${ladderWords(e)}), then Chimera sums up its middle`);
    if (e.thinking && e.thinking.length) bits.push(`thinking ${esc(e.thinking.join(", "))}`);
    if (e.sees) bits.push("sees pictures (its vision projector loads with it)");
    const places = placesWords(e, (S.settings || {}).max_slots || 1);
    if (places) bits.push(places);
    let btn = "";
    if ((e.status === "ready" || e.status === "starting") && !e.external) btn = `<button class="btn small quiet" data-engine-stop="${esc(e.id)}">Stop</button>`;
    else if (e.status === "stopped" || e.status === "error" || e.status === "missing") btn = `<button class="btn small quiet" data-engine-start="${esc(e.id)}">Start</button>`;
    const share = e.pair ? `<span class="eng-opts">${e.lend ? "Shared" : "Not shared"} with your network: change that under Cable pairs.</span>`
      : `<span class="eng-opts"><label><input type="checkbox" data-engine-lend="${esc(e.id)}" ${e.lend ? "checked" : ""}> Share it with your network</label><label title="${esc(BY_NAME_TIP)}"><input type="checkbox" data-engine-byname="${esc(e.id)}" ${e.by_name_only ? "checked" : ""} ${e.lend ? "" : "disabled"}> Only when someone picks it by name</label></span>`;
    return `<div class="inst"><span class="iname">${esc(e.name)}</span><span><span class="ifit"><span class="led ${engineLED(e)}"></span>${esc(e.status !== "ready" || !e.busy ? e.status : e.writes > 1 ? `writing ${e.writes} replies` : "writing")}</span> ${btn}</span>
      <span class="imeta">${e.note ? esc(e.note) + ". " : ""}${esc(engineLine(e))}<br>${bits.join(", ")}. ${e.lend ? `Your network sees it as <b>${esc(e.id)}</b>, and other computers' chats can start it.` : "Only your own chats on this computer use it."}${e.waiting ? `<br><span class="warn">${esc(e.waiting)}</span>` : ""}${e.no_sight ? `<br><span class="warn">${esc(`It can't see pictures now: ${e.no_sight}.`)}</span>` : ""}</span>${share}</div>`;
  }).join(""));
}

// ---------- drives: stripes and fast drives for engines' models (drives.go) ----------
// The list is asked for while the Models page is open (every few seconds: drives
// come and go); what the drives are doing (a stripe being made, a model copied)
// streams in with the state, as S.drive_job.
const drv = { view: null, picked: new Map(), timer: 0, loading: false, job: "" };
const fmtDisk = (n) => { n = Number(n || 0); return n >= 1e12 ? `${(n / 1e12).toFixed(1)} TB` : n >= 1e9 ? `${Math.round(n / 1e9)} GB` : n >= 1e6 ? `${Math.round(n / 1e6)} MB` : n >= 1e3 ? `${Math.round(n / 1e3)} KB` : `${n} bytes`; };
const fmtRate = (bps) => `${(Number(bps || 0) / 1e9).toFixed(1)} GB/s`;
const fmtWhen = (iso) => { try { return new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }).replace(" at ", ", "); } catch { return ""; } };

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
  drv.on = on;
  if (!on || !awake()) return;
  loadDrives(false);
  drv.timer = setInterval(() => loadDrives(false), 4000);
}
onAwake(() => drivePoll(!!drv.on)); // asked at once when the page is seen again, and not while it can't be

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
    const off = typeof bigCopyBtn === "function" ? bigCopyBtn(D, m, v) : ""; // one Chimera got with a click, on another drive too (big-models.js)
    if (m.loads) return `<b>${esc(m.name)}</b> loads its model from here (${fmtDisk(m.bytes)})${e && e.running ? ", and it's running now" : ""}.${off}`;
    return `A copy of <b>${esc(m.name)}</b>'s model is here (${fmtDisk(m.bytes)}), used when ${esc(e && e.where || "its other drive")} isn't plugged in.${off}`;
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

// The model picker, one list by computer: this computer's own models (its engines, then
// its Ollama models, which run here without the network: "here:<model>"), then each other
// computer lending in the network ("dev:<device id>:<model>"). Best available lets Chimera
// choose. pickedModel turns the value back into what a chat sends.
function pickedModel(v = $("#sel-model").value) {
  let m = /^dev:([^:]+):(.+)$/.exec(v);
  if (m) return { model: m[2], target: m[1], device: m[1] };
  m = /^here:(.+)$/.exec(v);
  if (m) return { model: m[1], here: true };
  return { model: v };
}

// Each chat answers with its own model (Dec 2): opening a chat puts the picker on the model its
// newest reply came from, when that's still offered, so a chat continued on another device (a
// phone, whose picker starts on Best available) goes on with it rather than with whatever that
// device last picked. A pick made in a chat, or the one a message there was sent with, stands
// while the chat has the messages this window counted then; a new chat starts on this device's
// own pick (modelKey), as before. chatModels: chat id → {value, count}.
const chatModels = new Map();
let chatModelSeq = 0, chatModelWait = null; // bumped as the open chat's model is set; a chat loaded before the state came
// The picker value for the model a chat's newest reply came from, or null for none to follow:
// an engine ("engine:<id>", saved by its name), this computer's Ollama model ("here:", a reply
// written here) or another computer's ("dev:<its id>:", found by its name: the one lending now
// first, then the owner the reply was saved with, since a computer set up again keeps its name
// but gets a new id and maybe a new owner name, as FX4 did). Replies from Heads and long tasks
// are passed over, and so are ones with no computer yet (still waiting) and ones Best available
// sent to this computer through the network (a pick of its own model runs here without it):
// that chat was on Best available, so the reply before decides.
function replyModel(messages, engines, devices, self) {
  for (let i = (messages || []).length - 1; i >= 0; i--) {
    const m = messages[i];
    if (m.role !== "assistant" || m.plugin || m.task || m.task_id) continue;
    const e = (engines || []).find((x) => x.name === m.model || x.model === m.model);
    if (e) return e.ladder && e.ladder.length > 1 ? `engine:${e.ladder[0].id}` : e.model; // a model's versions are one entry (ladderLead)
    if (!m.model) continue;
    if (m.local) return `here:${m.model}`;
    if (!m.device || m.device === self) continue;
    const ds = (devices || []).filter((d) => d.name === m.device);
    const lends = (d) => d.online && d.lending, theirs = (d) => !m.owner || sameOwner(d.owner, m.owner);
    const d = ds.find((x) => lends(x) && theirs(x)) || ds.find(lends) || ds.find(theirs) || ds[0];
    return d ? `dev:${d.id}:${m.model}` : null;
  }
  return null;
}
// What a chat opened now answers with: this window's pick or send in it while the chat has the
// messages it had then, else what its newest reply came from (derive).
function chatModelEntry(had, messages, derive) {
  const n = (messages || []).length;
  return had && had.count === n ? had : { value: derive(messages), count: n };
}
// The value the picker takes: the open chat's model (own), else this device's own pick for the
// mode (kept), else what it holds now while the chat and the mode are the same, else Best
// available. has says whether a value is offered; off is Offline, which has no Best available.
function pickerValue(has, off, own, kept, now, moved, switched) {
  const ok = (v) => typeof v === "string" && (has(v) || (v === "" && !off));
  return ok(own) ? own : ok(kept) ? kept : has(now) && !moved && (off || !switched) ? now : "";
}
// The open chat's model, from the chat just loaded (openSession); refreshPickers applies it.
function followChat(sess) {
  if (!sess || chat.current !== sess.id) return;
  if (!S) { chatModelWait = sess; return; } // refreshPickers does this once the state is here
  chatModelWait = null;
  chatModels.set(sess.id, chatModelEntry(chatModels.get(sess.id), sess.messages, (ms) => replyModel(ms, S.engines, (S.network || {}).devices, (S.device || {}).name)));
  chatModelSeq++;
}
// A model picked in the open chat, or the one a message there goes with: it stands for the chat.
function keepChatModel() {
  if (chat.current) chatModels.set(chat.current, { value: $("#sel-model").value, count: chat.count });
}
const chatModel = () => { const c = chat.current && chatModels.get(chat.current); return c ? leadValue(c.value) : null; };

// This computer's Ollama models to pick from. While Chimera's own Ollama is coming up they're the ones
// it had when it was last seen: a chat keeps its model, and a message sent waits for it.
const ollamaModels = () => (S.ollama.status === "running" ? S.ollama.models : S.ollama.known) || [];

// The Ollama model a pick names (here: or dev:), the computer it's on and whether that
// computer's Chimera is too old to pass a Thinking choice on; null for Best available or an engine.
function pickedOllama(v) {
  const p = pickedModel(v);
  if (p.here) {
    const m = ollamaModels().find((x) => x.name === p.model);
    return m ? { m, device: S.device.name || "This computer", old: false } : null;
  }
  if (!p.device) return null;
  const d = (S.network.devices || []).find((x) => x.id === p.device);
  const m = d && (d.models || []).find((x) => x.name === p.model);
  return m ? { m, device: d.name, old: !(d.can || []).includes("think"), noPictures: !(d.can || []).includes("images") } : null;
}
// Whether the Ollama model picked now gets a chat's pictures themselves (ollama_pictures.go):
// one that sees, on a computer whose Chimera takes them; Best available picks one that sees.
function ollamaSees() {
  const v = $("#sel-model").value, p = pickedOllama(v);
  if (p) return (p.m.caps || []).includes("vision") && !p.noPictures;
  return !v;
}
// The levels its Ollama gives (think_levels, Ollama 0.40.21 and newer: Qwen4's off to max),
// none when that's one alone (a model that can't stop thinking); else by its name.
function ollamaThinkLevels(m) {
  if (!m || !(m.caps || []).includes("thinking")) return [];
  const own = m.think_levels || [];
  if (own.length) return own.length > 1 ? own : [];
  return /(^|\/)gpt-oss/i.test(m.name) ? ["low", "medium", "high"] : ["off", "on"];
}
// Session → Model: Network uses your network ("hydra" where it's kept: it was called Hydra 1.0 until Hydra became
// the switch under it, hydra.js); Offline keeps everything on this computer, its models and Heads.
let netMode = "hydra";
try { if (localStorage.getItem("chimera.mode") === "offline") netMode = "offline"; } catch { /* private mode */ }
const offline = () => netMode === "offline";
const modelKey = () => (offline() ? "chimera.model.offline" : "chimera.model");
// A menu as wide as what it shows, not as its longest choice.
let measure;
function fitSelect(sel) {
  const o = sel.options[sel.selectedIndex];
  if (!o) return;
  measure = measure || document.createElement("canvas").getContext("2d");
  const cs = getComputedStyle(sel);
  measure.font = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
  const w = `${Math.ceil(measure.measureText(o.textContent).width * 1.04) + 32}px`;
  if (sel.style.width !== w) sel.style.width = w;
}
if (document.fonts) document.fonts.ready.then(() => { if (S && view === "chat") refreshPickers(); }); // measured again in their own letters
const idlePlaceholder = () => `${offline() ? "Message this computer" : "Message the pool"}${innerWidth > 520 ? ", or type / for a style or skill" : ""}`; // a phone: one line
// Offline uses the model you choose: there's no "best" to fall back on.
function needsModel() {
  if (!offline() || $("#sel-model").value) return false;
  toast("Pick a model first: Offline uses the one you choose.", true);
  $("#sel-model").focus();
  try { $("#sel-model").showPicker(); } catch { /* not every browser */ }
  return true;
}
function setMode(mode) {
  netMode = mode === "offline" ? "offline" : "hydra";
  try { localStorage.setItem("chimera.mode", netMode); } catch { /* private mode */ }
  syncMode();
  if (S) refreshPickers();
  railSoon();
}
function syncMode() {
  for (const b of $$(".mode-seg button")) b.setAttribute("aria-pressed", String(b.dataset.mode === netMode));
  $("#mode-note").textContent = offline()
    ? "Only this computer's models and tools are used. Lending it to your network is the switch on the Network page."
    : "Your computers work as one: a message can go to any of them that's lending.";
  $("#mode-badge").hidden = !offline();
  if (!chat.files.length) $("#prompt").placeholder = idlePlaceholder();
}

function refreshPickers() {
  const selM = $("#sel-model"), priv = $("#chk-private"), selT = $("#sel-think");
  const joined = S.network.joined;
  const bySize = (a, b) => (b.params_b || 0) - (a.params_b || 0);
  const opt = (o) => `<option value="${esc(o.value)}">${esc(o.label)}</option>`;
  const groups = [];
  const local = ollamaModels().filter(forChat).filter((m) => !offline() || !m.remote).sort(bySize); // Offline: none that Ollama has run elsewhere
  const engines = (S.engines || []).filter(ladderLead).map((e) => ({ value: e.model, label: ladderLabel(e) })); // a model's versions as one (engine_ladder.go)
  const ollama = local.map((m) => ({ value: `here:${m.name}`, label: shortModel(m.name) }));
  if (offline()) { // you choose: an engine can be better but much slower than Ollama's models
    if (engines.length) groups.push(["Engines (bigger, slower)", engines]);
    if (ollama.length) groups.push(["Ollama", ollama]);
  } else if (engines.length || ollama.length) groups.push([`${S.device.name || "This computer"} (this computer)`, engines.concat(ollama)]);
  if (joined && !offline()) {
    for (const d of lendingDevices().filter((x) => x.id !== S.device.id)) {
      const ms = (d.models || []).filter((m) => forChat(m) && runnableOn(d, m)).sort(bySize);
      if (ms.length) groups.push([deviceLabel(d.name, d.owner), ms.map((m) => ({ value: `dev:${d.id}:${m.name}`, label: shortModel(m.name) }))]);
    }
  }
  const all = groups.flatMap(([, xs]) => xs);
  const first = offline() ? `<option value="" disabled>Choose a model</option>` : `<option value="">Best available</option>`;
  const htmlM = first + groups.map(([label, xs]) => `<optgroup label="${esc(label)}">${xs.map(opt).join("")}</optgroup>`).join("");
  if (chatModelWait) followChat(chatModelWait); // a chat opened before the state came
  const moved = selM._chat !== chatModelSeq; // another chat opened, or a new one
  if (selM._html !== htmlM || moved) {
    // The open chat's own model (chatModels); else each mode keeps its own pick; else what's
    // picked now, when this mode has it and it's the same chat.
    const has = (v) => all.some((o) => o.value === v);
    let kept = null;
    try { kept = leadValue(localStorage.getItem(modelKey())); } catch { /* private mode */ }
    const now = leadValue(selM.value), switched = selM._mode !== netMode; // a model's versions stand for its one entry
    if (selM._html !== htmlM) { selM.innerHTML = htmlM; selM._html = htmlM; }
    selM._mode = netMode; selM._chat = chatModelSeq;
    // Hydra with no pick of its own is Best available, not Offline's choice carried over.
    selM.value = pickerValue(has, offline(), chatModel(), kept, now, moved, switched);
    if (selM.value !== now) releaseTypedStarts();
  }
  syncChange(); // the model, picked by you or here (Offline or Hydra, a list that changed): an engine has no Change it
  const eng = engineFor(selM.value);
  // "Only my devices" matters only in an open pool with someone else's computer in it: in a
  // closed one every computer is yours, whatever owner name each was set up with.
  const others = joined && S.settings.auto_join && (S.network.devices || []).some((d) => d.owner && !sameOwner(d.owner, S.device.owner));
  setProp(priv.closest("label"), "hidden", !others || !!eng || offline());
  if (!others) priv.checked = false;
  syncHydra(); // not while Offline; and who takes part changes with the network
  if (typeof syncTwins === "function") syncTwins();
  // Thinking: an engine's levels, or an Ollama model's: the levels its Ollama gives, else off
  // and on (gpt-oss, which can't stop, low to high; chat_think.go). Kept per engine or model
  // name; an Ollama model starts on auto, its own setting, with a limit to it (think_enough.go).
  const om = eng ? null : pickedOllama(selM.value);
  const levels = eng ? eng.thinking || [] : ollamaThinkLevels(om && om.m);
  const wrapT = $("#think-wrap");
  setProp(wrapT, "hidden", !levels.length);
  if (levels.length) {
    const own = !eng && (om.m.think_levels || []).length > 1;
    const key = eng ? (ladderOf(eng) && eng.family ? `ladder:${eng.family}` : eng.id) : `m:${om.m.name}`; // a model's versions share it
    const def = eng ? eng.default_thinking : "";
    const htmlT = (eng ? "" : `<option value="">Thinking: auto</option>`) + levels.map((l) => `<option value="${esc(l)}">Thinking: ${esc(l)}</option>`).join("");
    if (selT._html !== htmlT || selT._for !== key) {
      let want = eng ? selT.value : ""; // another model's level isn't one you picked for this
      try { want = localStorage.getItem(`chimera.think.${key}`) || (eng && localStorage.getItem(`chimera.think.${eng.id}`)) || def || want; } catch { want = def || want; }
      selT.innerHTML = htmlT; selT._html = htmlT; selT._for = key;
      selT.value = levels.includes(want) ? want : eng ? levels[levels.length - 1] : def;
    }
    setProp(wrapT, "title", eng ? "How much the model thinks before it answers: more takes longer"
      : om.old ? `${om.device} runs an older Chimera that can't pass this on: update Chimera there to set its thinking`
      : levels.includes("on") ? "Whether the model thinks before it answers: off answers sooner, on can do better at hard things. On auto it thinks for about 45 seconds at most, then it has to answer"
      : own ? `How much it thinks before it answers: more takes longer. On auto it thinks its own way${om.m.think_default ? ` (${om.m.think_default})` : ""}, for about 45 seconds at most, then it has to answer`
      : "How much it thinks before it answers (gpt-oss can't stop thinking): more takes longer. On auto it goes by its own setting");
  }
  fitSelect(selM);
  if (levels.length) fitSelect(selT);
  renderEngineLine(eng);
  renderContext(eng);
  syncAttachButton();
  if (chat.files.length) renderAttachments();
  if (rail.chat) railSoon(true); else renderRail(false); // the first time at once: Session's bare headings would jump as they fill
}

// The shelf: assets made before (shelf.go), in the Library.
const shelf = { items: [], loaded: false, error: "" };
async function loadShelf() {
  try {
    const r = await api("GET", "/api/shelf");
    Object.assign(shelf, { items: r.items || [], loaded: true, error: "" });
  } catch (e) { if (liveKept("shelf", shelf)) return; Object.assign(shelf, { error: e.message, loaded: true }); }
  renderShelf();
}
function renderShelf() {
  const grid = $("#shelf-grid");
  if (!grid) return;
  if (!shelf.loaded) { setHTML(grid, `<p class="blank">Loading…</p>`); return; }
  if (shelf.error) { setHTML(grid, `<p class="blank">${esc(shelf.error)}</p>`); return; }
  if (!shelf.items.length) {
    setHTML(grid, `<div class="empty"><p>Nothing yet. When Chimera makes characters or props for a game, they're kept here.</p></div>`);
    return;
  }
  setHTML(grid, shelf.items.map((it) => {
    const img = `/api/shelf/${encodeURIComponent(it.id)}/file${it.thumb ? "?thumb=1" : ""}`;
    const drawn = it.thumb || !/\.glb$/i.test(it.file || ""); // a model without a picture of it has nothing to show here
    const size = it.size && !["character", "ground", "wall", "sky"].includes(it.kind) ? ` · ${it.size} m` : "";
    return `<figure class="shelf-card">${drawn ? `<img src="${img}" alt="" loading="lazy">` : `<div class="no-pic">No picture of it</div>`}
      <figcaption><b>${esc(it.name)}</b><span>${esc(it.kind)}${size}${it.uses ? ` · used ${plural(it.uses, "time")}` : ""}</span>
      <span class="sc-desc" title="${esc(it.look)}">${esc(it.look)}</span>${it.rig ? `<span class="sc-rig" title="${esc(it.rig)}">${esc(it.rig.replace(/\. .*/, "."))}</span>` : ""}
      <span class="sc-acts">${/\.glb$/i.test(it.file || "") && edit3dShown() ? `<button type="button" class="btn quiet small" data-shelf-edit="${esc(it.id)}" title="Edit it by hand in Chimera3D Studio: later games get your version">Edit</button>` : ""}<button type="button" class="btn quiet small" data-shelf-remove="${esc(it.id)}" data-shelf-name="${esc(it.name)}">Remove</button></span></figcaption></figure>`;
  }).join(""));
}
async function removeFromShelf(id, name) {
  if (!confirm(`Remove ${name} from the shelf? Chats that already use it keep their own copy.`)) return;
  try { await api("DELETE", `/api/shelf/${encodeURIComponent(id)}`); toast(`Removed ${name}`); } catch (e) { toast(e.message, true); }
  loadShelf();
}

// ---------- the style lab (styles.go) ----------
// Rounds of looks Claude made (styles/make_round.py), each shown live: stars, the parts liked
// or not, a note, and a side by side say what the next round keeps. The winner becomes the
// house style the models follow.
const styles = { rounds: [], grades: {}, pairs: [], round: "", loaded: false, error: "" };
let styleDlg = null; // a style open large, or two side by side: { box, kind, id, a, b }
const STYLE_W = 1280, STYLE_H = 860; // how wide and tall the frames lay a style's page out, before scaling it

async function loadStyles() {
  try {
    const r = await api("GET", "/api/styles");
    Object.assign(styles, { rounds: r.rounds || [], grades: r.grades || {}, pairs: r.pairs || [], loaded: true, error: "" });
  } catch (e) { if (liveKept("styles", styles)) return; Object.assign(styles, { error: e.message, loaded: true }); }
  if (!styles.rounds.some((x) => x.id === styles.round)) {
    let want = "";
    try { want = localStorage.getItem("chimera.styles.round") || ""; } catch { /* private mode */ }
    styles.round = styles.rounds.some((x) => x.id === want) ? want : styles.rounds.length ? styles.rounds[styles.rounds.length - 1].id : "";
  }
  renderStyles();
}
const styleRound = () => styles.rounds.find((x) => x.id === styles.round);
const styleGrade = (id) => styles.grades[`${styles.round}/${id}`] || {};
const styleURL = (id) => `/styles/${encodeURIComponent(styles.round)}/${encodeURIComponent(id)}.html`;
const styleFrame = (id) => `<iframe src="${styleURL(id)}" loading="lazy" sandbox="allow-scripts" title="${esc(id)}"></iframe>`;

function renderStyles() {
  const grid = $("#style-grid"), sel = $("#style-round");
  if (!grid) return;
  setProp($("#styles-panel"), "hidden", styles.loaded && !styles.error && !styles.rounds.length); // nothing to grade until a round is made (styles.go)
  const opts = styles.rounds.map((r) => `<option value="${esc(r.id)}">${esc(r.name)}</option>`).join("");
  if (sel._html !== opts) { sel.innerHTML = opts; sel._html = opts; }
  sel.value = styles.round;
  sel.hidden = styles.rounds.length < 2;
  const r = styleRound();
  $("#btn-style-compare").hidden = !r || r.styles.length < 2;
  drawStyleStatus();
  if (!styles.loaded) { setHTML(grid, `<p class="blank">Loading…</p>`); return; }
  if (styles.error) { grid._key = ""; setHTML(grid, `<p class="blank">${esc(styles.error)}</p>`); return; }
  if (!r) { grid._key = ""; setHTML(grid, ""); return; }
  const key = r.id + ":" + r.styles.map((s) => s.id).join(",");
  if (grid._key !== key) { // the cards and their frames only when the round changes, so grading doesn't reload them
    grid._key = key;
    grid.innerHTML = r.styles.map((s) => `<article class="style-card" data-style="${esc(s.id)}">
      <div class="stc-frame">${styleFrame(s.id)}<button type="button" class="stc-open" data-style-open="${esc(s.id)}" aria-label="Open ${esc(s.name)} large"></button></div>
      <div class="stc-body"><div class="stc-head"><b>${esc(s.name)}</b><span class="stc-stars"></span></div><div class="stc-cmd"></div>
        <p class="stc-desc">${esc(s.description || "")}</p><div class="stc-parts"></div>
        <textarea class="field stc-note" rows="2" placeholder="What works, what doesn't…" data-style-note="${esc(s.id)}"></textarea></div></article>`).join("");
    grid._html = undefined; // drawn here, not by setHTML
    fitStyleFrames(grid);
  }
  for (const card of grid.querySelectorAll(".style-card")) fillStyleControls(card, card.dataset.style);
  if (styleDlg && styleDlg.kind === "compare") drawCompareCount(); // graded or compared in another window
  else if (styleDlg) fillStyleControls($(".sd-grade", styleDlg.box), styleDlg.id);
}

function drawStyleStatus() {
  const r = styleRound(), el = $("#style-status");
  if (!el) return;
  if (!r) { el.textContent = ""; return; }
  const graded = r.styles.filter((s) => styleGrade(s.id).stars).length, pairs = styles.pairs.filter((p) => p.round === r.id).length;
  el.textContent = `${r.name}${r.about ? `: ${r.about}` : ""} ${graded} of ${r.styles.length} given stars${pairs ? `, ${plural(pairs, "pair")} compared` : ""}.`;
}

// A style's stars, its parts liked or not, and its note, wherever it's shown (a card, or opened large).
function fillStyleControls(el, id) {
  const g = styleGrade(id), r = styleRound();
  if (!r) return;
  const cmd = el.querySelector(".stc-cmd"), sk = cmd && skills.list.find((x) => x.style && !x.problem && x.from === `${styles.round}/${id}`);
  if (cmd) setHTML(cmd, sk ? `<code>/${esc(sk.name)}</code><button type="button" class="linkish" data-use-cmd="${esc(sk.name)}">Use in a new chat</button>` : "");
  setHTML(el.querySelector(".stc-stars"), [1, 2, 3, 4, 5].map((n) => `<button type="button" class="stc-star${n <= (g.stars || 0) ? " on" : ""}" data-style-star="${n}" aria-label="${plural(n, "star")}" aria-pressed="${n === g.stars}">${STAR}</button>`).join(""));
  setHTML(el.querySelector(".stc-parts"), r.parts.map((p) => {
    const v = (g.parts || {})[p.id] || 0;
    return `<button type="button" class="stc-part${v > 0 ? " up" : v < 0 ? " down" : ""}" data-style-part="${esc(p.id)}" title="Click to like it, again to dislike it, again for neither">${v > 0 ? "+ " : v < 0 ? "− " : ""}${esc(p.name)}</button>`;
  }).join(""));
  const note = el.querySelector(".stc-note");
  if (note && document.activeElement !== note && note.value !== (g.note || "")) note.value = g.note || "";
  el.classList.toggle("graded", !!g.stars);
}

// One change after the other, each from the grade the one before left: a star clicked right after its note was typed keeps the note.
let styleSaving = Promise.resolve();
function saveStyleGrade(id, change) {
  const round = styles.round, save = () => saveStyleChange(round, id, change);
  return (styleSaving = styleSaving.then(save, save));
}
async function saveStyleChange(round, id, change) {
  const key = `${round}/${id}`, was = styles.grades[key] || {}, g = { ...was, ...change(was) };
  try {
    const saved = await api("PUT", `/api/styles/${encodeURIComponent(round)}/${encodeURIComponent(id)}`, { stars: g.stars || 0, note: g.note || "", parts: g.parts || {} });
    if (saved.stars || saved.note || saved.parts) styles.grades[key] = saved; else delete styles.grades[key];
  } catch (e) { toast(e.message, true); }
  for (const el of document.querySelectorAll(`[data-style="${CSS.escape(id)}"]`)) fillStyleControls(el, id);
  drawStyleStatus();
}

// The frames lay each page out at STYLE_W wide and scale it to fit.
function fitStyleFrames(root = document) {
  for (const f of root.querySelectorAll(".stc-frame, .cmp-frame")) if (f.clientWidth) f.style.setProperty("--sc", String(f.clientWidth / STYLE_W));
}
new ResizeObserver(() => fitStyleFrames($("#style-grid"))).observe($("#style-grid"));
addEventListener("resize", () => { if (styleDlg) fitStyleFrames(styleDlg.box); });

function openStyle(id) {
  closeStyleDlg();
  const r = styleRound(), i = r ? r.styles.findIndex((s) => s.id === id) : -1;
  if (i < 0) return;
  const s = r.styles[i], box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog style-dlg" role="dialog" aria-modal="true" aria-label="${esc(s.name)}">
    <div class="sd-head"><div class="sd-titles"><h2 class="dialog-title">${esc(s.name)}</h2><p>${esc(s.description || "")}</p></div>
      <div class="sd-nav"><button type="button" class="btn quiet small" data-stdlg="prev" aria-label="The style before">${chi("arrow-left")}</button><span class="fine">${i + 1} of ${r.styles.length}</span><button type="button" class="btn quiet small" data-stdlg="next" aria-label="The next style">${chi("arrow-right")}</button><button type="button" class="btn quiet small" data-stdlg="close">Close</button></div></div>
    <div class="sd-frame">${styleFrame(s.id)}</div>
    <div class="sd-grade" data-style="${esc(s.id)}"><div class="stc-cmd"></div><span class="stc-stars"></span><div class="stc-parts"></div><textarea class="field stc-note" rows="2" placeholder="What works, what doesn't…" data-style-note="${esc(s.id)}"></textarea></div></div>`;
  document.body.appendChild(box);
  styleDlg = { box, kind: "open", id };
  box.addEventListener("click", (e) => { if (e.target === box) closeStyleDlg(); });
  document.addEventListener("keydown", styleKey, true);
  fillStyleControls(box.querySelector(".sd-grade"), s.id);
}

// Two styles side by side, each scrolling on its own; which is better goes to grades.json.
function openCompare(a, b) {
  closeStyleDlg();
  const r = styleRound();
  if (!r || r.styles.length < 2) return;
  if (!a || !b || a === b) [a, b] = nextStylePair();
  const opts = (v) => r.styles.map((s) => `<option value="${esc(s.id)}"${s.id === v ? " selected" : ""}>${esc(s.name)}</option>`).join("");
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog style-dlg cmp" role="dialog" aria-modal="true" aria-label="Compare two styles">
    <div class="sd-head"><div class="sd-titles"><h2 class="dialog-title">Which is better?</h2><p class="cmp-count"></p></div><button type="button" class="btn quiet small" data-stdlg="close">Close</button></div>
    <div class="cmp-sides">
      <div class="cmp-side"><select class="field" data-cmp="a" aria-label="The style on the left">${opts(a)}</select><div class="cmp-frame">${styleFrame(a)}</div></div>
      <div class="cmp-side"><select class="field" data-cmp="b" aria-label="The style on the right">${opts(b)}</select><div class="cmp-frame">${styleFrame(b)}</div></div>
    </div>
    <div class="cmp-buttons"><button type="button" class="btn" data-stdlg="pick-a">${chi("arrow-left")}<span>Left is better</span></button><button type="button" class="btn quiet" data-stdlg="pick-same">About the same</button><button type="button" class="btn" data-stdlg="pick-b"><span>Right is better</span>${chi("arrow-right")}</button></div></div>`;
  document.body.appendChild(box);
  styleDlg = { box, kind: "compare", a, b };
  box.addEventListener("click", (e) => { if (e.target === box) closeStyleDlg(); });
  box.addEventListener("change", (e) => { const s = e.target.closest("[data-cmp]"); if (s) showComparePair(s.dataset.cmp === "a" ? s.value : styleDlg.a, s.dataset.cmp === "b" ? s.value : styleDlg.b); });
  document.addEventListener("keydown", styleKey, true);
  fitStyleFrames(box);
  drawCompareCount();
}
function showComparePair(a, b) {
  const d = styleDlg;
  if (!d || d.kind !== "compare") return;
  for (const [side, id] of [["a", a], ["b", b]]) {
    if (d[side] === id) continue;
    d[side] = id;
    const sel = d.box.querySelector(`[data-cmp="${side}"]`);
    sel.value = id;
    sel.nextElementSibling.innerHTML = styleFrame(id);
  }
  fitStyleFrames(d.box);
  drawCompareCount();
}
function drawCompareCount() {
  const r = styleRound(), d = styleDlg, n = r.styles.length;
  const done = new Set(styles.pairs.filter((p) => p.round === r.id).map((p) => [p.a, p.b].sort().join("|")));
  d.box.querySelector(".cmp-count").textContent = `${plural(done.size, "pair")} of ${(n * (n - 1)) / 2} compared${d.a === d.b ? ". Pick two different styles." : ""}`;
}
// The next two not compared yet, the best-rated first, so the close calls at the top get settled.
function nextStylePair() {
  const r = styleRound(), ids = r.styles.map((s) => s.id).sort((x, y) => (styleGrade(y).stars || 0) - (styleGrade(x).stars || 0));
  const done = new Set(styles.pairs.filter((p) => p.round === r.id).map((p) => [p.a, p.b].sort().join("|")));
  for (let i = 0; i < ids.length; i++) for (let j = i + 1; j < ids.length; j++) if (!done.has([ids[i], ids[j]].sort().join("|"))) return [ids[i], ids[j]];
  return [ids[0], ids[1]];
}
async function pickStyle(winner) {
  const d = styleDlg;
  if (!d || d.a === d.b) return;
  try {
    await api("POST", `/api/styles/${encodeURIComponent(styles.round)}/compare`, { a: d.a, b: d.b, winner });
    styles.pairs.push({ round: styles.round, a: d.a, b: d.b, winner });
  } catch (e) { toast(e.message, true); return; }
  drawStyleStatus();
  const [a, b] = nextStylePair(), key = (x, y) => [x, y].sort().join("|");
  if (key(a, b) === key(d.a, d.b) || styles.pairs.some((p) => p.round === styles.round && key(p.a, p.b) === key(a, b))) { toast("Saved. That's every pair."); drawCompareCount(); return; }
  toast("Saved");
  showComparePair(a, b);
}

function styleDlgAction(what) {
  const d = styleDlg;
  if (!d) return;
  if (what === "close") closeStyleDlg();
  else if (what === "prev" || what === "next") {
    const r = styleRound(), i = r.styles.findIndex((s) => s.id === d.id), n = r.styles.length;
    openStyle(r.styles[(i + (what === "next" ? 1 : n - 1)) % n].id);
  } else if (what.startsWith("pick-")) pickStyle(what.slice(5));
}
function styleKey(e) {
  if (!styleDlg) return;
  if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeStyleDlg(); return; }
  const typing = e.target instanceof Element && e.target.closest("textarea, input, select");
  if (styleDlg.kind === "open" && (e.key === "ArrowLeft" || e.key === "ArrowRight") && !typing) {
    e.preventDefault();
    styleDlgAction(e.key === "ArrowRight" ? "next" : "prev");
  }
}
function closeStyleDlg() {
  if (!styleDlg) return;
  const at = document.activeElement;
  if (at && styleDlg.box.contains(at)) at.blur(); // a note being typed is saved: WebKit says nothing of a change in a box that's taken away
  styleDlg.box.remove();
  styleDlg = null;
  document.removeEventListener("keydown", styleKey, true);
}

document.addEventListener("click", (e) => {
  const t = e.target.closest("[data-style-star], [data-style-part], [data-style-open], [data-stdlg]");
  if (!t) return;
  const holder = t.closest("[data-style]"), id = holder ? holder.dataset.style : "";
  if (t.dataset.styleStar) { const n = Number(t.dataset.styleStar); saveStyleGrade(id, (g) => ({ stars: g.stars === n ? 0 : n })); }
  else if (t.dataset.stylePart) {
    const p = t.dataset.stylePart;
    saveStyleGrade(id, (g) => { const v = (g.parts || {})[p] || 0; return { parts: { ...g.parts, [p]: v === 0 ? 1 : v === 1 ? -1 : 0 } }; });
  } else if (t.dataset.styleOpen) openStyle(t.dataset.styleOpen);
  else if (t.dataset.stdlg) styleDlgAction(t.dataset.stdlg);
});
document.addEventListener("change", (e) => {
  const n = e.target.closest("[data-style-note]");
  if (n) { const note = n.value; saveStyleGrade(n.dataset.styleNote, () => ({ note })); }
});
$("#style-round").addEventListener("change", (e) => {
  styles.round = e.target.value;
  try { localStorage.setItem("chimera.styles.round", styles.round); } catch { /* private mode */ }
  renderStyles();
});
$("#btn-style-compare").addEventListener("click", () => openCompare());
$("#btn-style-folder").addEventListener("click", async () => { try { await api("POST", "/api/open-folder", { which: "styles" }); } catch (e) { toast(e.message, true); } });

// ---------- docs (docs.go, docs_chat.go) ----------
// Collections of your documents, indexed here; a chat with Docs on sends each message with
// the passages that answer it, numbered, and the reply cites them like [1].
const docs = { list: [], job: null, embed: "", loaded: false, error: "" };
const docsJobRunning = () => !!(docs.job && (!docs.job.ended || docs.job.ended.startsWith("0001")));
const docWhere = (h) => `${h.name}${h.page ? `, page ${h.page}` : ""}${h.heading ? ` · ${h.heading}` : ""}`;

async function loadDocs() {
  try {
    const r = await api("GET", "/api/docs");
    Object.assign(docs, { list: r.collections || [], job: r.job || null, embed: r.embed_model || "", loaded: true, error: "" });
  } catch (e) { if (liveKept("docs", docs)) return; Object.assign(docs, { error: e.message, loaded: true }); }
  renderDocs();
  syncDocsBadge();
  railSoon();
}

function renderDocs() {
  const list = $("#docs-list");
  if (!list) return;
  $("#docs-status").textContent = !docs.loaded ? "" : docs.embed ? `Searched by their words and their meaning, with ${docs.embed} on this computer.`
    : "There's no embedding model in Ollama here, so collections are searched by their words only. Get qwen3-embedding:0.6b on the Models page to search by meaning too, then index them again.";
  if (!docs.loaded) { setHTML(list, `<p class="blank">Loading…</p>`); return; }
  if (docs.error) { setHTML(list, `<p class="blank">${esc(docs.error)}</p>`); return; }
  $("#docs-try").hidden = !docs.list.some((c) => c.passages);
  if (!docs.list.length) { setHTML(list, `<div class="empty"><p>No collections yet. Make one with New collection, from the folders that hold your manuals, spec sheets or notes.</p></div>`); return; }
  const same = liveSame("docs", list);
  setHTML(list, docs.list.map(docCard).join(""));
  same();
}

function docCard(c) {
  const j = docs.job && docs.job.id === c.id ? docs.job : null, running = !!j && docsJobRunning();
  let state = "";
  if (running) state = j.phase === "numbering" ? `Numbering its passages: ${fmtNum(j.done)} of ${fmtNum(j.total)}…` : j.phase === "saving" ? "Saving…" : `Reading ${fmtNum(j.done)} of ${plural(j.total, "file")}${j.file ? `: ${esc(j.file)}` : ""}…`;
  else if (j && j.phase === "failed") state = `<span class="err">Indexing failed: ${esc(j.error)}</span>`;
  const indexed = c.indexed && !c.indexed.startsWith("0001");
  if (!running && j && j.phase === "stopped") state = indexed ? "Stopped: what was indexed before is kept." : "Stopped.";
  const facts = indexed ? `${plural(c.files, "file")} · ${plural(c.passages, "passage")} · indexed ${ago(c.indexed)}${c.model ? "" : " · words only"}` : "Not indexed yet";
  const skipped = c.skips ? `<details class="docs-skipped"><summary>${plural(c.skips, "file")} left out</summary><ul>${(c.skipped || []).map((s) => `<li><span class="mono">${esc(homePath(s.path))}</span>: ${esc(s.why)}</li>`).join("")}${c.skips > (c.skipped || []).length ? `<li>and ${fmtNum(c.skips - (c.skipped || []).length)} more</li>` : ""}</ul></details>` : "";
  return `<div class="docs-card" data-doc="${esc(c.id)}">
    <div class="dc-head"><b>${esc(c.name)}</b><span class="dc-facts">${facts}</span></div>
    <div class="dc-src">${c.sources.map((s) => `<span class="mono">${esc(homePath(s))}</span>`).join("")}</div>
    ${state ? `<p class="fine dc-state">${state}</p>` : ""}${c.note && !running ? `<p class="fine">${esc(c.note)}</p>` : ""}${skipped}
    <div class="dc-actions">${running ? `<button type="button" class="btn small" data-doc-act="stop">Stop</button>` : `<button type="button" class="btn small" data-doc-act="index" title="Reads the files again: only those that changed">Index again</button>`}<button type="button" class="btn quiet small" data-doc-act="add">Add a folder…</button><button type="button" class="btn quiet small" data-doc-act="rename">Rename</button><button type="button" class="btn quiet small" data-doc-act="remove">Remove</button></div></div>`;
}

async function docAction(act, id) {
  const c = docs.list.find((x) => x.id === id);
  if (!c) return;
  try {
    if (act === "index") await api("POST", `/api/docs/${id}/index`);
    else if (act === "stop") await api("POST", "/api/docs/stop");
    else if (act === "rename") {
      const n = prompt("Rename the collection", c.name);
      if (!n || n.trim() === c.name) return;
      await api("PATCH", `/api/docs/${id}`, { name: n });
    } else if (act === "add") {
      const r = await api("POST", "/api/pick-folder", { for: "docs" });
      if (!r.path) return;
      await api("PATCH", `/api/docs/${id}`, { sources: [...c.sources, r.path] });
    } else if (act === "remove") {
      if (!confirm(`Remove “${c.name}”? Its index is deleted; your documents stay where they are.`)) return;
      await api("DELETE", `/api/docs/${id}`);
    }
  } catch (e) { toast(e.message, true); }
  loadDocs();
}

function newDocsDialog() {
  const box = document.createElement("div"), sources = [];
  box.className = "overlay";
  box.innerHTML = `<div class="dialog docs-new" role="dialog" aria-modal="true" aria-labelledby="dn-title">
    <h2 class="dialog-title" id="dn-title">New collection</h2>
    <p>Pick the folders with the documents to answer from, or type their paths. Chimera reads the PDFs, Word files, Markdown, text, code and web pages in them, and leaves pictures and the like out.</p>
    <label class="row stack"><span>Name</span><input class="field" id="dn-name" placeholder="Machine manuals" spellcheck="false"></label>
    <div class="dn-sources" id="dn-sources"></div>
    <div class="dn-add"><button type="button" class="btn" data-dn="pick">Pick a folder…</button><input class="field mono" id="dn-path" placeholder="or type a path, like ~/Documents/Manuals" spellcheck="false"><button type="button" class="btn quiet" data-dn="addpath">Add</button></div>
    <p class="fine err" id="dn-err" hidden></p>
    <div class="dialog-buttons"><button type="button" class="btn primary" data-dn="make">Make it and index it</button><button type="button" class="btn quiet" data-dn="cancel">Cancel</button></div></div>`;
  document.body.appendChild(box);
  const draw = () => setHTML($("#dn-sources", box), sources.map((s, i) => `<span class="dn-src"><span class="mono">${esc(homePath(s))}</span><button type="button" class="linkish" data-dn-drop="${i}" aria-label="Leave it out">${CHI_CLOSE}</button></span>`).join(""));
  const fail = (msg) => { const e = $("#dn-err", box); e.hidden = !msg; e.textContent = msg || ""; };
  const close = () => { box.remove(); document.removeEventListener("keydown", onKey, true); };
  const onKey = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", onKey, true);
  box.addEventListener("click", async (e) => {
    if (e.target === box) { close(); return; }
    const drop = e.target.closest("[data-dn-drop]");
    if (drop) { sources.splice(Number(drop.dataset.dnDrop), 1); draw(); return; }
    const b = e.target.closest("[data-dn]");
    if (!b) return;
    const what = b.dataset.dn;
    if (what === "cancel") { close(); return; }
    if (what === "pick") {
      try { const r = await api("POST", "/api/pick-folder", { for: "docs" }); if (r.path && !sources.includes(r.path)) { sources.push(r.path); draw(); } } catch (err) { fail(err.message); }
    } else if (what === "addpath") {
      const p = $("#dn-path", box).value.trim();
      if (p && !sources.includes(p)) { sources.push(p); $("#dn-path", box).value = ""; draw(); }
    } else if (what === "make") {
      const typed = $("#dn-path", box).value.trim(), all = typed && !sources.includes(typed) ? [...sources, typed] : sources; // a typed one stays in its box, to be put right
      if (!all.length) { fail("Pick a folder or type a path first."); return; }
      try { await api("POST", "/api/docs", { name: $("#dn-name", box).value, sources: all }); close(); loadDocs(); } catch (err) { fail(err.message); }
    }
  });
  $("#dn-name", box).focus();
}

let docsTryTimer = 0;
async function tryDocs() {
  const q = $("#docs-q").value.trim(), out = $("#docs-hits");
  if (!q) { setHTML(out, ""); out._hits = []; return; }
  try {
    const r = await api("POST", "/api/docs/search", { ids: docs.list.filter((c) => c.passages).map((c) => c.id), query: q, k: 6 });
    out._hits = r.hits || [];
    setHTML(out, `<p class="fine">Found by ${esc(r.how)}${out._hits.length ? "" : ": nothing"}.</p>` + out._hits.map((h, i) => `<button type="button" class="docs-hit" data-try-hit="${i}"><span class="dh-where">${esc(docWhere(h))}</span><span class="dh-how">${[h.words ? "words" : "", h.meaning ? "meaning" : ""].filter(Boolean).join(" · ")}</span><span class="dh-text">${esc(h.text.length > 260 ? h.text.slice(0, 260) + "…" : h.text)}</span></button>`).join(""));
  } catch (e) { setHTML(out, `<p class="fine err">${esc(e.message)}</p>`); }
}

// A passage from your docs: what it says, where it's from, and the file to open.
function showPassage(h) {
  if (!h) return;
  const box = document.createElement("div");
  box.className = "overlay";
  const web = h.collection === "web";
  const where = web ? "" : [h.page ? `Page ${h.page}` : "", h.heading || "", h.line ? `lines ${h.line} to ${h.line + Math.max(0, (h.lines || 1) - 1)}` : ""].filter(Boolean).join(" · ");
  box.innerHTML = `<div class="dialog passage-dlg" role="dialog" aria-modal="true" aria-label="${web ? "A result from the web" : "A passage from your docs"}">
    <h2 class="dialog-title">${h.n ? `[${h.n}] ` : ""}${esc(h.name)}</h2>${where ? `<p>${esc(where)}</p>` : ""}${web ? `<p class="fine">From a web page, as a web search found it: <a href="${esc(h.path)}" target="_blank" rel="noopener noreferrer">${esc(h.path)}</a></p>` : ""}
    <div class="passage-text"></div>
    <div class="dialog-buttons psg-buttons">${web ? `<a class="btn" href="${esc(h.path)}" target="_blank" rel="noopener noreferrer">Open the page</a>` : `<button type="button" class="btn" data-psg="open">Open the file</button><button type="button" class="btn quiet" data-psg="reveal">Show in Finder</button>`}<button type="button" class="btn quiet" data-psg="close">Close</button></div></div>`;
  $(".passage-text", box).textContent = h.text;
  document.body.appendChild(box);
  const close = () => { box.remove(); document.removeEventListener("keydown", onKey, true); };
  const onKey = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", onKey, true);
  box.addEventListener("click", async (e) => {
    if (e.target === box) { close(); return; }
    const b = e.target.closest("[data-psg]");
    if (!b) return;
    if (b.dataset.psg === "close") { close(); return; }
    try { await api("POST", "/api/docs/open", { path: h.path, reveal: b.dataset.psg === "reveal" }); } catch (err) { toast(err.message, true); }
  });
}

// Session → Docs: which collections this chat answers from.
const chatDocs = () => { const s = railSess(); return s ? s.docs || [] : chat.docs || []; };
function railDocs() {
  const el = $("#rail-docs");
  if (!el) return;
  const eng = engineFor($("#sel-model").value), on = chatDocs();
  if (!docs.loaded) { setHTML(el, `<p class="rail-note">Loading…</p>`); return; }
  if (!docs.list.length) { setHTML(el, `<p class="rail-note">No collections yet. Make one in Library → Docs, from the folders that hold your manuals, spec sheets or notes.</p><button type="button" class="btn small" data-docs-go="library">Open Library</button>`); return; }
  setHTML(el, docs.list.map((c) => `<label class="check rail-doc"><input type="checkbox" data-rail-doc="${esc(c.id)}"${on.includes(c.id) ? " checked" : ""}><span>${esc(c.name)}</span><small>${plural(c.passages, "passage")}</small></label>`).join("")
    + `<p class="rail-note">${eng ? `${esc(eng.name)} doesn't use these yet: they go with chats on Ollama models, here or on your other computers.` : on.length ? "Each message goes with the passages that answer it, numbered, and the reply cites them like [1]." : "Tick a collection to have this chat answer from it."}</p>`);
}
function syncDocsBadge() {
  const b = $("#docs-badge");
  if (!b) return;
  const on = chatDocs(), names = docs.list.filter((c) => on.includes(c.id)).map((c) => c.name);
  setProp(b, "hidden", !names.length || !!engineFor($("#sel-model").value));
  setText(b, names.length ? `Docs: ${names.join(", ")}` : "Docs");
}

// Session → Web: whether this chat's messages that need the web are searched for first
// (web_chat.go), on unless switched off. Engines search for themselves, with web_search and
// read_url (engine_tools_web.go).
const chatWeb = () => { const s = railSess(); return s ? !s.no_web : !chat.noWeb; };
function railWeb() {
  const el = $("#rail-web");
  if (!el || !S) return;
  const eng = engineFor($("#sel-model").value), w = S.settings.web_search || {}, on = chatWeb();
  if (!w.on) { setHTML(el, `<p class="rail-note">Web search is switched off in Settings, under Web search.</p><button type="button" class="btn small" data-web-go="settings">Open Settings</button>`); return; }
  if (offline()) { setHTML(el, `<p class="rail-note">Offline chats stay off the web: nothing is searched for, and no page is read.</p>`); return; }
  setHTML(el, `<label class="check rail-doc"><input type="checkbox" id="rail-web-on"${on ? " checked" : ""}${eng ? " disabled" : ""}><span>Search the web when a message needs it</span></label>`
    + `<p class="rail-note">${eng ? `${esc(eng.name)} searches the web itself when it needs to, with its web_search tool (in chats it starts from now on), so this switch is for the other models.`
      : on ? "A small model here picks the messages that need current facts (news, weather, prices, versions), Chimera searches DuckDuckGo and reads the top pages, and what they say goes with your message, numbered: the reply cites it like [1]. Other messages go as they are."
        : "This chat's messages go without the web. Tick it to have those that need current facts searched for before the reply."}</p>`);
}
function syncWebBadge() {
  const b = $("#web-badge");
  if (b) setProp(b, "hidden", !S || chatWeb() || !!engineFor($("#sel-model").value) || !(S.settings.web_search || {}).on); // shown only when this chat is kept off the web
}
function renderWebSettings() {
  const el = $("#web-state");
  if (!el || !S) return;
  const w = S.settings.web_search || {}, on = $("#web-on");
  if (on && document.activeElement !== on) setProp(on, "checked", !!w.on);
  const used = w.searches || w.reads ? `Today: ${plural(w.searches || 0, "search", "searches")} and ${plural(w.reads || 0, "page")} read. ` : "";
  const out = $("#web-check-out"), said = out ? out.innerHTML : ""; // what a try said, kept across redraws
  setHTML(el, w.on
    ? `<div class="btn-row"><button type="button" class="btn small" id="web-check">Try a search</button><span class="fine" id="web-check-out">${said || used}</span></div>`
    : `<p class="fine">Web search is off: engines' web_search and read_url say so, and chats' Web switch does nothing.</p>`);
}
async function tryWebSearch() {
  const out = $("#web-check-out");
  if (out) out.textContent = "Searching…";
  try {
    const r = await api("POST", "/api/web/check", {});
    const o = $("#web-check-out");
    if (o) o.textContent = r.ok ? "It works: DuckDuckGo answered a search." : r.error;
  } catch (e) { const o = $("#web-check-out"); if (o) o.textContent = e.message; }
}
$("#web-on").addEventListener("change", async (e) => {
  const on = e.target.checked;
  try {
    await api("POST", "/api/settings", { web_off: !on });
    S.settings.web_search = { ...(S.settings.web_search || {}), on };
    toast(on ? "Web search is on" : "Web search is off");
    renderWebSettings();
    railSoon();
  } catch (err) { toast(err.message, true); e.target.checked = !on; }
});
document.addEventListener("click", async (e) => {
  const t = e.target.closest("#web-check, [data-web-go], #web-badge");
  if (!t) return;
  if (t.id === "web-check") tryWebSearch();
  else if (t.id === "web-badge") showRailAt("rs-web");
  else if (t.dataset.webGo) setView(t.dataset.webGo);
});
document.addEventListener("change", async (e) => {
  if (e.target.id !== "rail-web-on") return;
  const s = railSess(), on = e.target.checked;
  if (s) {
    try { await api("PATCH", `/api/sessions/${encodeURIComponent(s.id)}`, { web: on }); s.no_web = !on; } catch (err) { toast(err.message, true); e.target.checked = !on; }
  } else chat.noWeb = !on;
  syncWebBadge();
  railSoon();
});

// A reply's citations: [1] becomes a chip that shows the passage its message went with.
function prevHits(el) {
  let p = el.previousElementSibling;
  while (p && !(p._m && p._m.role === "user")) p = p.previousElementSibling;
  return p && p._m ? p._m.doc_hits || [] : [];
}
function expandCite(s) {
  const out = [];
  for (const part of s.split(",")) {
    const r = part.trim().replace("–", "-").split("-").map((x) => parseInt(x, 10));
    if (r.length === 2 && r[0] <= r[1] && r[1] - r[0] < 20) for (let k = r[0]; k <= r[1]; k++) out.push(k);
    else if (r.length === 1 && !Number.isNaN(r[0])) out.push(r[0]);
  }
  return out;
}
// Only the numbers its words cite outside its code (citesIn) become chips, and none inside code
// as it's drawn. A page written out without a fence that never got to its end is drawn as words
// once the reply is done, but it's code all the same: nothing from where it starts gets one.
function citeChips(el, body, text) {
  const hits = prevHits(el);
  if (!hits.length) return;
  const cited = citesIn(text, hits.length);
  if (!cited.length) return;
  const open = messageParts(text, true).some((p) => p.bare && !p.closed);
  const walk = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
  const nodes = [];
  while (walk.nextNode()) {
    const t = walk.currentNode, at = open ? t.data.search(/<!doctype html/i) : -1;
    if (!t.parentElement.closest("pre, code, a, .cite") && /\[\d/.test(at < 0 ? t.data : t.data.slice(0, at))) {
      if (at > 0) t.splitText(at); // the words before the page stay in t
      nodes.push(t);
    }
    if (at >= 0) break;
  }
  for (const t of nodes) {
    const parts = t.data.split(/(\[\d{1,3}(?:\s*[,–-]\s*\d{1,3})*\])/);
    if (parts.length < 2) continue;
    const frag = document.createDocumentFragment();
    for (const part of parts) {
      const mm = /^\[(.+)\]$/.exec(part), nums = mm ? expandCite(mm[1]) : [];
      if (!nums.length || nums.some((n) => !cited.includes(n))) { frag.append(part); continue; } // one it wasn't given stays as written (the note says so), as does one its words don't cite
      for (const n of nums) {
        const b = document.createElement("button");
        b.type = "button"; b.className = "cite"; b.dataset.cite = String(n); b.textContent = String(n); b.title = docWhere(hits[n - 1]);
        frag.append(b);
      }
    }
    t.replaceWith(frag);
  }
}
// The numbers a reply cites ([2], [1, 3], [2-4]; not a link's [1](…)), as the server reads them
// (docCites) when it saves the reply: until then, read here. Only its words count, as
// replyProse splits them: its code blocks (one left open runs to the end), a page written out
// without a fence, finished or not (messageParts as it's written), and inline code (mdInline's)
// are left out, so a script's a[1] cites nothing.
function citesIn(text, n) {
  const out = [];
  for (const p of messageParts(text, true)) {
    if (isCodePart(p)) continue;
    const words = p.text.replace(/`[^`\n]+`/g, " ");
    for (const mm of words.matchAll(/\[(\d{1,3}(?:\s*[,–-]\s*\d{1,3})*)\](?!\()/g)) for (const k of expandCite(mm[1])) if (k >= 1 && k <= n && !out.includes(k)) out.push(k);
  }
  return out;
}
function fillDocsCited(el, m) {
  const box = $(".docs-cited", el);
  if (!box) return;
  const hits = prevHits(el), live = m.status === "pending";
  box.hidden = !hits.length || live;
  if (box.hidden) return;
  const cited = (m.cites || citesIn(m.content || "", hits.length)).filter((n) => n >= 1 && n <= hits.length);
  const web = (h) => h && h.collection === "web", from = (list) => (list.every(web) ? "From the web:" : list.some(web) ? "From your docs and the web:" : "From your docs:");
  const given = hits.every(web) ? plural(hits.length, "result") + " from the web" : hits.some(web) ? plural(hits.length, "passage") + " from your docs and the web" : plural(hits.length, "passage") + " from your docs";
  setHTML(box, cited.length ? `<span class="dc-label">${from(cited.map((n) => hits[n - 1]))}</span>${cited.map((n) => `<button type="button" class="linkish" data-cite="${n}">[${n}] ${esc(docWhere(hits[n - 1]))}</button>`).join("")}`
    : `<span class="dc-label">It was given ${given} and cited none of them.</span>`);
}

document.addEventListener("click", (e) => {
  const t = e.target.closest("[data-doc-act], [data-cite], [data-doc-hit], [data-try-hit], [data-docs-go], #btn-docs-new, #docs-badge");
  if (!t) return;
  if (t.id === "btn-docs-new") newDocsDialog();
  else if (t.id === "docs-badge") showRailAt("rs-docs");
  else if (t.dataset.docAct) docAction(t.dataset.docAct, t.closest("[data-doc]").dataset.doc);
  else if (t.dataset.docsGo) setView(t.dataset.docsGo);
  else if (t.dataset.tryHit) showPassage(($("#docs-hits")._hits || [])[Number(t.dataset.tryHit)]);
  else if (t.dataset.docHit) { const msg = t.closest(".msg"); showPassage(msg && msg._m && (msg._m.doc_hits || [])[Number(t.dataset.docHit)]); }
  else if (t.dataset.cite) { const msg = t.closest(".msg"); if (msg) showPassage(prevHits(msg)[Number(t.dataset.cite) - 1]); }
});
document.addEventListener("change", async (e) => {
  const cb = e.target.closest("[data-rail-doc]");
  if (!cb) return;
  const s = railSess(), id = cb.dataset.railDoc, cur = [...chatDocs()];
  const next = cb.checked ? [...new Set([...cur, id])] : cur.filter((x) => x !== id);
  if (s) {
    try { await api("PATCH", `/api/sessions/${encodeURIComponent(s.id)}`, { docs: next }); s.docs = next; } catch (err) { toast(err.message, true); cb.checked = !cb.checked; }
  } else chat.docs = next;
  syncDocsBadge();
  railSoon();
});
$("#docs-q").addEventListener("input", () => { clearTimeout(docsTryTimer); docsTryTimer = setTimeout(tryDocs, 350); });

// ---------- skills (skills.go) ----------
// Tested starting points models build from: a folder each, SKILL.md and its templates.
// The Library page lists them; one opens in a dialog with its files, how its test went,
// its template playing live, and its notes and template to change.
const skills = { list: [], builtins: [], allOff: false, chrome: true, loaded: false, error: "" };
const PEOPLE_ICON = chi("users", "chimera-ico");
const EYE_ICON = chi("eye", "chimera-ico"); // what an engine that sees was shown
const SKILL_ICON = chi("wrench", "skill-ico");
let skillDlg = null; // the skill open in its dialog: { name, box, files, skill, cur, edits, play }

async function loadSkills() {
  try {
    const r = await api("GET", "/api/skills");
    Object.assign(skills, { list: r.skills || [], builtins: r.builtins || [], allOff: !!r.all_off, chrome: !!r.chrome, loaded: true, error: "" });
  } catch (e) { if (liveKept("skills", skills)) return; Object.assign(skills, { error: e.message, loaded: true }); }
  renderSkills();
  if (view === "library") renderStyles(); // their /names
  if (skillDlg) refreshSkillDialog();
}

function skillStatus(sk) {
  const c = sk.check;
  if (sk.problem) return { led: "brick", cls: "brick", text: "Can't be read" };
  if (sk.checking) return { led: "amber pulse", cls: "amber", text: "Testing…" };
  if (sk.off) return { led: "off", cls: "", text: "Off" };
  if (c && c.status === "failed") return { led: "brick", cls: "brick", text: "Test failed" };
  if (c && c.status === "passed") return { led: "ice", cls: "ice", text: "Tested" };
  if (c && c.status === "none") return { led: "ice", cls: "ice", text: "Nothing to test" };
  if (sk.builtin && !sk.edited) return { led: "ice", cls: "ice", text: "Tested by Chimera" };
  return { led: "amber", cls: "amber", text: c ? "Not tested here" : "Not tested yet" };
}
const skillWho = (sk) => (sk.builtin ? (sk.edited ? "Chimera's, changed by you" : "Chimera's own") : "Yours");

function renderSkills() {
  const grid = $("#skill-grid");
  if (!grid) return;
  $("#skills-on").checked = !skills.allOff;
  if (!skills.loaded) { setHTML(grid, `<p class="blank">Loading…</p>`); return; }
  if (skills.error) { setHTML(grid, `<p class="blank">${esc(skills.error)}</p>`); return; }
  if (!skills.list.length) {
    setHTML(grid, `<div class="empty"><p>No skills here yet. A skill is a folder with a SKILL.md that says when to use it, and a template that runs: make one with New skill, or bring one in with Import a folder.</p></div>`);
    return;
  }
  const cards = [...skills.list].sort((a, b) => !!b.style - !!a.style).map((sk) => {
    const st = skillStatus(sk), pages = (sk.files || []).filter((f) => f.path.startsWith("templates/")).length;
    return `<button type="button" class="skill-card${sk.offered ? "" : " dim"}" data-skill-open="${esc(sk.name)}">
      <span class="sc-top"><span class="led ${st.led}"></span><b>${esc(sk.name)}</b>${sk.style ? `${swatchHTML(sk.colors)}<span class="sc-tag">style</span>` : ""}<span class="estatus ${st.cls}">${esc(st.text)}</span></span>
      <span class="sc-desc">${esc(sk.problem || sk.description || "")}</span>
      <span class="sc-foot"><code>/${esc(sk.name)}</code> · ${esc(skillWho(sk))} · ${plural(pages, "template")} · ${sk.used ? `used ${plural(sk.used, "time")}` : "not used yet"}</span></button>`;
  }).join("");
  const gone = skills.builtins.filter((n) => !skills.list.some((sk) => sk.name === n));
  setHTML(grid, cards + (skills.chrome ? "" : `<p class="fine warn sk-wide">There's no Chrome on this computer, so a skill you make or change can't be tested here and isn't given to models. Chimera's own still go out as they came.${noBrowser()}</p>`)
    + (gone.length ? `<p class="fine sk-wide">Chimera's own that you removed: ${gone.map((n) => `<b>${esc(n)}</b> <button type="button" class="linkish" data-skill-back="${esc(n)}">put back</button>`).join(", ")}</p>` : ""));
}

async function openSkill(name) {
  let r;
  try { r = await api("GET", `/api/skills/${encodeURIComponent(name)}`); } catch (e) { toast(e.message, true); return; }
  closeSkillDialog();
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<div class="dialog skill-dialog" role="dialog" aria-modal="true" aria-labelledby="sk-title">
    <div class="sk-head"><div class="sk-titles"><h2 class="dialog-title" id="sk-title">${SKILL_ICON}<span></span></h2><p class="sk-desc"></p></div>
      <button type="button" class="btn quiet small" data-sk="close">Close</button></div>
    <div class="sk-status"></div>
    <div class="sk-body"><nav class="sk-files" aria-label="Its files"></nav><div class="sk-main"></div></div>
    <p class="fine err sk-err" hidden></p>
    <div class="sf-buttons sk-buttons"></div></div>`;
  document.body.appendChild(box);
  skillDlg = { name, box, files: r.files || [], skill: r.skill, cur: (r.files || []).some((f) => f.kind === "template") ? (r.files.find((f) => f.kind === "template")).path : "SKILL.md", edits: {}, play: false };
  skillDlg.play = skillDlg.cur !== "SKILL.md";
  box.addEventListener("click", (e) => { if (e.target === box && !Object.keys(skillDlg.edits).length) closeSkillDialog(); });
  box.addEventListener("input", (e) => { if (e.target.matches(".sk-edit")) { skillDlg.edits[skillDlg.cur] = e.target.value; drawSkillButtons(); } });
  box.addEventListener("click", (e) => { const b = e.target.closest("[data-sk]"); if (b) skillAction(b.dataset.sk, b); });
  document.addEventListener("keydown", skillKey, true);
  drawSkillDialog();
}
function skillKey(e) {
  if (e.key !== "Escape" || !skillDlg) return;
  e.preventDefault(); e.stopPropagation();
  if (Object.keys(skillDlg.edits).length && !confirm("Leave without saving your changes to this skill?")) return;
  closeSkillDialog();
}
function closeSkillDialog() {
  if (!skillDlg) return;
  skillDlg.box.remove();
  skillDlg = null;
  document.removeEventListener("keydown", skillKey, true);
}
async function refreshSkillDialog() {
  const d = skillDlg;
  try {
    const r = await api("GET", `/api/skills/${encodeURIComponent(d.name)}`);
    if (skillDlg !== d) return;
    d.skill = r.skill;
    const text = () => (skillFile(d.cur) || {}).text, was = text();
    if (!Object.keys(d.edits).length) d.files = r.files || [];
    drawSkillDialog(text() === was); // (changed in another window: shown as it is now, or saving from here would undo that)
  } catch { /* removed meanwhile */ }
}
function skillFile(p) { return (skillDlg.files || []).find((f) => f.path === p); }
function drawSkillDialog(keepMain) {
  const d = skillDlg, sk = d.skill, box = d.box, st = skillStatus(sk);
  $("#sk-title span", box).textContent = sk.name;
  $(".sk-desc", box).textContent = sk.description || "";
  const c = sk.check;
  let status = `<span class="led ${st.led}"></span><b class="${st.cls}">${esc(st.text)}</b><span class="sk-who">${esc(skillWho(sk))}${sk.used ? ` · given to models ${plural(sk.used, "time")}${sk.used_at ? `, last ${ago(sk.used_at)}` : ""}` : ""}</span>`;
  let detail = "";
  if (sk.problem) detail = `<p class="err">${esc(sk.problem)}</p>`;
  else if (c && c.pages && c.pages.length) {
    detail = `<ul class="sk-pages">${c.pages.map((p) => `<li class="${p.ok ? "" : "bad"}"><span class="led ${p.ok ? "ice" : "brick"}"></span><span><b>${esc(p.path)}</b> ${p.ok ? "passed" : "failed"} in ${p.secs.toFixed(1)} s${p.test ? ` (${esc(p.test)})` : ", with no test of its own"}${p.said ? `<span class="said">${esc(p.said)}</span>` : ""}${(p.problems || []).map((x) => `<span class="prob">${esc(x)}</span>`).join("")}</span></li>`).join("")}</ul>
      <p class="fine">Tested ${ago(c.at)} in a hidden Chrome, the way a chat shows pages: sandboxed, with its test playing it.</p>`;
  } else if (c && c.why) detail = `<p class="fine">${esc(c.why)}${noBrowser(c.why)}</p>`;
  else if (sk.builtin && !sk.edited) detail = `<p class="fine">Its test passed when Chimera was built; it's tested again on this computer shortly after Chimera starts.</p>`;
  else if (!sk.checking) detail = `<p class="fine">Not tested yet: models aren't given it until its test passes. Press Test again.</p>`;
  if (!sk.offered && sk.why && !sk.problem && !sk.checking) detail += `<p class="fine warn">Models aren't given it now: ${esc(sk.why)}.</p>`;
  setHTML($(".sk-status", box), `<div class="sk-line">${status}</div>${detail}`);
  // its files
  const groups = { notes: "Notes", template: "Templates", test: "Tests", asset: "Assets", other: "Other files" };
  let nav = "";
  for (const [k, title] of Object.entries(groups)) {
    const fs = d.files.filter((f) => f.kind === k);
    if (!fs.length) continue;
    nav += `<div class="sk-group">${esc(title)}</div>` + fs.map((f) => `<button type="button" class="sk-file${f.path === d.cur ? " on" : ""}" data-sk="file" data-path="${esc(f.path)}" title="${esc(f.path)} · ${fmtBytes(f.bytes)}"><span>${esc(f.path.replace(/^(templates|tests|assets)\//, ""))}${d.edits[f.path] !== undefined ? " •" : ""}</span><em>${fmtBytes(f.bytes)}</em></button>`).join("");
  }
  setHTML($(".sk-files", box), nav);
  if (!keepMain) drawSkillMain();
  drawSkillButtons();
}
async function drawSkillMain() {
  const d = skillDlg, main = $(".sk-main", d.box), f = skillFile(d.cur);
  if (!f) { setHTML(main, `<p class="blank">Pick a file.</p>`); return; }
  const text = d.edits[f.path] !== undefined ? d.edits[f.path] : f.text;
  const isPage = /\.html?$/i.test(f.path);
  const bar = `<div class="sk-bar"><code>${esc(f.path)}</code>${isPage ? `<div class="seg"><button type="button" data-sk="play" aria-pressed="${d.play}">Play it</button><button type="button" data-sk="code" aria-pressed="${!d.play}">Its code</button></div>` : ""}</div>`;
  if (isPage && d.play) {
    setHTML(main, `${bar}<div class="sk-play"><p class="blank">Starting it…</p></div>`);
    try {
      const r = await api("POST", "/api/preview", { html: text || "", skill: d.name });
      if (skillDlg !== d || !d.play || d.cur !== f.path) return;
      setHTML($(".sk-play", main), `<iframe title="${esc(f.path)}" sandbox="allow-scripts allow-forms allow-pointer-lock allow-modals allow-downloads" allow="${PAGE_MAY}" src="${esc(r.url)}"></iframe>`);
      const fr = $(".sk-play iframe", main);
      fr.addEventListener("load", () => { try { fr.focus(); } catch { /* sandboxed */ } });
    } catch (e) { setHTML($(".sk-play", main), `<p class="blank">${esc(e.message)}</p>`); }
    return;
  }
  if (f.text === undefined || f.text === null || (f.text === "" && f.bytes > 0)) { setHTML(main, `${bar}<p class="blank">${esc(f.path)} isn't text (${fmtBytes(f.bytes)}).</p>`); return; }
  setHTML(main, `${bar}<textarea class="field mono sk-edit" spellcheck="false" aria-label="${esc(f.path)}"></textarea>`);
  $(".sk-edit", main).value = text;
}
function drawSkillButtons() {
  const d = skillDlg, sk = d.skill, n = Object.keys(d.edits).length;
  const btns = [];
  if (n) btns.push(`<button type="button" class="btn quiet" data-sk="discard">Undo my changes</button>`, `<button type="button" class="btn primary" data-sk="save">Save ${plural(n, "change")} and test it</button>`);
  else {
    btns.push(`<button type="button" class="btn quiet" data-sk="folder">Show in Finder</button>`);
    if (sk.builtin && sk.edited) btns.push(`<button type="button" class="btn quiet" data-sk="restore">Put Chimera's back</button>`);
    btns.push(`<button type="button" class="btn quiet danger-text" data-sk="remove">Remove</button>`);
    btns.push(`<button type="button" class="btn quiet" data-sk="off">${sk.off ? "Turn on" : "Turn off"}</button>`);
    btns.push(`<button type="button" class="btn" data-sk="test"${sk.checking ? " disabled" : ""}>${sk.checking ? "Testing…" : "Test again"}</button>`);
  }
  setHTML($(".sk-buttons", d.box), btns.join(""));
}
async function skillAction(act, el) {
  const d = skillDlg;
  if (!d) return;
  const err = $(".sk-err", d.box);
  err.hidden = true;
  const fail = (e) => { err.textContent = e.message; err.hidden = false; };
  const name = encodeURIComponent(d.name);
  switch (act) {
    case "close":
      if (Object.keys(d.edits).length && !confirm("Leave without saving your changes to this skill?")) return;
      closeSkillDialog(); return;
    case "file": d.cur = el.dataset.path; d.play = /^templates\/.+\.html?$/i.test(d.cur); drawSkillDialog(); return;
    case "play": d.play = true; drawSkillMain(); return;
    case "code": d.play = false; drawSkillMain(); return;
    case "discard": d.edits = {}; drawSkillDialog(); return;
    case "save":
      try {
        await api("PUT", `/api/skills/${name}`, { files: d.edits });
        for (const f of d.files) if (d.edits[f.path] !== undefined) f.text = d.edits[f.path];
        d.edits = {};
        toast(`Saved. Chimera tests ${d.name} again now.`);
        await refreshSkillDialog();
        loadSkills();
      } catch (e) { fail(e); }
      return;
    case "test":
      try { await api("POST", `/api/skills/${name}/test`); d.skill.checking = true; drawSkillButtons(); loadSkills(); } catch (e) { fail(e); }
      return;
    case "off":
      try { await api("POST", `/api/skills/${name}/off`, { off: !d.skill.off }); loadSkills(); } catch (e) { fail(e); }
      return;
    case "folder":
      api("POST", "/api/open-folder", { which: "skill", id: d.name }).catch(fail);
      return;
    case "restore":
      if (!confirm(`Put Chimera's own ${d.name} back? Your changes to it go.`)) return;
      try { await api("POST", `/api/skills/${name}/restore`); toast(`${d.name} is Chimera's again`); d.edits = {}; await refreshSkillDialog(); drawSkillMain(); loadSkills(); } catch (e) { fail(e); }
      return;
    case "remove":
      if (!confirm(d.skill.builtin ? `Remove ${d.name}? It stays out until you put it back from the Skills list.` : `Remove ${d.name} and its files? This can't be undone.`)) return;
      try { await api("DELETE", `/api/skills/${name}`); toast(`Removed ${d.name}`); closeSkillDialog(); loadSkills(); } catch (e) { fail(e); }
      return;
  }
}

// A new skill: what it's for, the words that bring it up, how to use it and its template.
function newSkill() {
  const box = document.createElement("div");
  box.className = "overlay";
  box.innerHTML = `<form class="dialog skill-new" role="dialog" aria-modal="true" aria-labelledby="ns-title" autocomplete="off">
    <h2 class="dialog-title" id="ns-title">New skill</h2>
    <p>A tested starting point a model builds from. Chimera tests its template in a hidden Chrome before any model is given it.</p>
    <label class="row stack"><span>Name</span><input class="field" id="ns-name" placeholder="space-shooter" spellcheck="false" required pattern="[a-z0-9][a-z0-9._\\-]{0,63}"></label>
    <label class="row stack"><span>What it's for</span><input class="field" id="ns-desc" placeholder="A side-scrolling space shooter in one HTML file, with waves and a boss" required></label>
    <label class="row stack"><span>Words that bring it up</span><input class="field" id="ns-words" placeholder="shooter, space, spaceship, bullet hell" spellcheck="false"></label>
    <label class="row stack"><span>How to use it</span><textarea class="field" id="ns-how" rows="4" placeholder="Copy the template whole, change the settings at its top first, then…"></textarea></label>
    <label class="row stack"><span>Its template (a whole HTML page that runs)</span><textarea class="field mono" id="ns-page" rows="9" spellcheck="false" required placeholder="<!doctype html>…"></textarea></label>
    <p class="fine err ns-err" hidden></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-ns="cancel">Cancel</button><button type="submit" class="btn primary">Make it and test it</button></div></form>`;
  document.body.appendChild(box);
  $("#ns-name", box).focus();
  const close = () => { box.remove(); document.removeEventListener("keydown", key, true); };
  const key = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); } };
  document.addEventListener("keydown", key, true);
  $('[data-ns="cancel"]', box).addEventListener("click", close);
  $("form", box).addEventListener("submit", async (e) => {
    e.preventDefault();
    const name = $("#ns-name", box).value.trim(), desc = $("#ns-desc", box).value.trim().replace(/\s+/g, " ");
    const words = $("#ns-words", box).value.split(",").map((w) => w.trim().toLowerCase()).filter(Boolean).join(", ");
    const how = $("#ns-how", box).value.trim() || `Copy templates/${name}.html whole and change what the message asks for. Keep it one HTML file.`;
    const md = `---\nname: ${name}\ndescription: ${JSON.stringify(desc)}\n${words ? `metadata:\n  keywords: ${words}\n` : ""}---\n\n# ${name}\n\n## When to use\n${desc}\n\n## Procedure\n${how}\n`;
    try {
      await api("POST", "/api/skills", { files: { "SKILL.md": md, [`templates/${name}.html`]: $("#ns-page", box).value } });
      close();
      toast(`Made ${name}: Chimera is testing it`);
      await loadSkills();
      openSkill(name);
    } catch (err) { const el = $(".ns-err", box); el.textContent = err.message; el.hidden = false; }
  });
}

async function importSkill() {
  let path = "";
  try { path = (await api("POST", "/api/pick-folder", { for: "skill" })).path; }
  catch { path = prompt("The skill's folder (the one with its SKILL.md in it):") || ""; }
  if (!path) return;
  try {
    const r = await api("POST", "/api/skills", { import: path });
    toast(`Imported ${r.name}: Chimera is testing it`);
    await loadSkills();
    openSkill(r.name);
  } catch (e) { toast(e.message, true); }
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
    if (seq !== lib.seq || liveKept("library", lib)) return;
    lib.error = e.message; lib.loaded = true;
  }
  renderLibrary();
}

// Reload when the network's library counts change while it's on screen.
function libraryStatsChanged() {
  const st = JSON.stringify((S.network && S.network.library) || {}) + S.network.joined;
  if (st === lib.stats) return;
  lib.stats = st;
  liveMark("library");
}

function entryStatus(e) {
  if (e.status === "verified") return { led: "ice", cls: "ice", text: "Verified" };
  if (e.status === "flagged") return { led: "brick", cls: "brick", text: "Flagged" };
  return { led: "amber pulse", cls: "amber", text: e.waiting ? `Waiting for ${e.waiting}` : "Being checked" };
}

// A Head's ratings as the share that were a thumb up: a thumb is saved as 5 stars or 1, so the
// average maps straight onto it (older star ratings in between count part way).
const liked = (e) => Math.round(Math.max(0, Math.min(1, (e.stars / e.rated - 1) / 4)) * 100);
function sourceLine(e) {
  const src = e.source || {};
  const bits = [];
  if (e.kind === "plugin") {
    bits.push(`Head${e.version ? ` ${e.version}` : ""} installed on ${src.owner ? `${src.owner}'s ` : ""}${src.device || "a computer"}`);
    bits.push(e.rated ? `${liked(e)}% thumbs up from ${plural(e.rated, "rating")}` : "not rated yet");
    if (e.uses) bits.push(`ran ${plural(e.uses, "time")} for people`);
    const text = bits.join(", ");
    return text + ".";
  }
  if (src.from === "rating") bits.push(`From a reply ${src.owner} ${src.rating >= 4 ? "gave a thumbs up" : `rated ${src.rating} of 5`}${src.model ? `, written by ${src.model}` : ""}`);
  else if (src.owner) bits.push(`Added by ${src.owner}`);
  if (e.votes > 1) bits.push(`given a thumbs up ${plural(e.votes, "time")}`);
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
      <span><b>${esc(e.title)}</b><span class="kind">${esc(KIND_WORDS[e.kind] || e.kind)}</span>${e.kind === "plugin" && e.rated ? `<span class="kind stars" title="${liked(e)}% of ${plural(e.rated, "rating")} were a thumbs up">${THUMB_UP} ${liked(e)}% (${e.rated})</span>` : ""}<p>${esc(e.summary || "")}</p></span>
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
    $("#lib-sub").innerHTML = `${plural(total, "entry", "entries")}: <b>${st.verified || 0} verified</b>, ${st.unverified || 0} being checked${lib.admin ? `, ${st.flagged || 0} flagged` : ""}. Saved from replies you gave a thumbs up. For now only long tasks that a script starts reuse them.`;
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
      : `<div class="empty"><p>Nothing saved yet. Give a reply a thumbs up in Chat and say what worked: the network's biggest model turns it into a reusable entry and checks it. For now only long tasks that a script starts reuse them.</p></div>`;
  }
  setHTML(list, rest.map(entryHTML).join("") + empty);
}

async function toggleEntry(id) {
  const draw = () => { const focus = liveFocus($("#view-library")); renderLibrary(); focus(); }; // it's still what the keys are at
  if (lib.open.has(id)) { lib.open.delete(id); draw(); return; }
  lib.open.add(id);
  draw();
  try { lib.full[id] = await api("GET", `/api/library/${encodeURIComponent(id)}`); } catch (e) { toast(e.message, true); }
  draw();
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
    toast("Added. It's checked before it's used.");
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
  if (t.dataset.modelAct === "full") { toggleFullscreen(t.closest(".model3d")); return; }
  if (t.dataset.modelAct === "edit") { openEdit3D({ chat: t.dataset.editChat, file: t.dataset.editFile }); return; }
  if (t.dataset.shelfEdit) { openEdit3D({ shelf: t.dataset.shelfEdit }); return; }
  if (t.dataset.editPath && chat.current) { openEdit3D({ chat: chat.current, path: t.dataset.editPath }); return; }
  if (t.dataset.run !== undefined) { toggleRun(t.closest(".msg")); return; }
  if (t.dataset.msgAct) { msgAction(t); return; }
  if (t.dataset.chatMenu) { chatMenu(t, t.dataset.chatMenu); return; }
  if (t.dataset.groupMenu) { groupMenu(t, t.dataset.groupMenu); return; }
  if (t.dataset.groupToggle) { toggleGroup(t.dataset.groupToggle); return; }
  if (t.dataset.selAct) { selAction(t); return; }
  if (t.dataset.chatAct === "folder") { openFolderMenu(); return; }
  if (t.dataset.railShow) { showRailAt(t.dataset.railShow); return; }
  if (t.dataset.compact) { compactAction(t.dataset.compact); return; }
  if (t.dataset.remove) { removeModel(t.dataset.remove); return; }
  if (t.dataset.adv) { setAdvanced(t.dataset.adv, !$(`#view-${t.dataset.adv}`).classList.contains("show-adv")); return; }
  if (t.dataset.mtab) { setModelsTab(t.dataset.mtab === "advanced" && modelsTab === "advanced" ? "mine" : t.dataset.mtab); return; }
  if (t.dataset.corder) { setCatalogOrder(t.dataset.corder); return; }
  if (t.dataset.drv) { driveAction(t); return; }
  if (t.dataset.cab && typeof cableAction === "function") { cableAction(t); return; }
  if (t.dataset.engineStart) { api("POST", `/api/engines/${t.dataset.engineStart}/start`).catch((err) => toast(err.message, true)); return; }
  if (t.dataset.engineStop) {
    const en = (S.engines || []).find((x) => x.id === t.dataset.engineStop);
    if (en && en.busy && !confirm(`${en.name} is writing ${en.writes > 1 ? `${en.writes} replies. Stop it anyway? They end where they are.` : "a reply. Stop it anyway? The reply ends where it is."}`)) return;
    api("POST", `/api/engines/${t.dataset.engineStop}/stop`).catch((err) => toast(err.message, true));
    return;
  }
  if (t.dataset.session && chat.selecting) { togglePick(t.dataset.session); return; }
  if (t.dataset.copy) {
    if (await writeClip(t.dataset.copy)) toast(`Copied ${t.dataset.copy}`);
    else toast("Couldn't copy. Select it and copy by hand.", true);
    return;
  }
  if (t.dataset.session) { openSession(t.dataset.session); return; }
  if (t.dataset.goto) { setView(t.dataset.goto); return; }
  if (t.dataset.pull) { queuePull(t.dataset.pull); return; }
  if (t.dataset.pullStop) { stopPull(t.dataset.pullStop); return; }
  if (t.dataset.bench) { runBench(t.dataset.bench); return; }
  if (t.dataset.help !== undefined) { doHelp(Number(t.dataset.help)); return; }
  if (t.dataset.skillOpen) { openSkill(t.dataset.skillOpen); return; }
  if (t.dataset.shelfRemove) { removeFromShelf(t.dataset.shelfRemove, t.dataset.shelfName); return; }
  if (t.dataset.skillBack) {
    try { await api("POST", `/api/skills/${encodeURIComponent(t.dataset.skillBack)}/restore`); toast(`${t.dataset.skillBack} is back`); } catch (err) { toast(err.message, true); }
    loadSkills();
    return;
  }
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
    case "get-hydra": hydraAsk("get"); return;
    case "stop-hydra": hydraAsk("stop"); return;
    case "open-ollama":
      t.disabled = true;
      try { const r = await api("POST", "/api/ollama/start"); if (!r.getting) toast("Ollama is running"); } catch (err) { toast(err.message, true); }
      t.disabled = false;
      return;
    case "ollama-places":
      t.disabled = true;
      try { await api("POST", "/api/ollama/places"); } catch (err) { toast(err.message, true); }
      t.disabled = false;
      return;
    case "stop-ollama-download":
      t.disabled = true;
      try { await api("POST", "/api/ollama/stop-download"); } catch (err) { toast(err.message, true); }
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
  if (el.dataset.headLend !== undefined) { // lend one Head, or keep it to your own computers (Settings → Heads)
    try { await api("POST", "/api/settings", { head_lending: { [el.dataset.headLend]: el.checked } }); toast(el.checked ? "Lent to the pool" : "Kept to your own computers"); }
    catch (err) { toast(err.message, true); el.checked = !el.checked; }
    return;
  }
  if (el.dataset.netsetting !== undefined) {
    try { await api("POST", "/api/network/settings", { [el.dataset.netsetting]: parseInt(el.value, 10) || 10 }); toast("Saved"); }
    catch (err) { toast(err.message, true); }
    return;
  }
  if (el.dataset.share !== undefined) { setShared(el.dataset.share, el.checked, el); return; }
  if (el.dataset.engineLend !== undefined) { setEngineShared(el, el.dataset.engineLend, { lend: el.checked }); return; }
  if (el.dataset.engineByname !== undefined) { setEngineShared(el, el.dataset.engineByname, { by_name_only: el.checked }); return; }
  if (el.dataset.pick) { togglePick(el.dataset.pick); return; }
  if (el.id === "sel-think" && el._for) { fitSelect(el); try { localStorage.setItem(`chimera.think.${el._for}`, el.value); } catch { /* private mode */ } return; }
  if (el.id === "sel-model") { try { localStorage.setItem(modelKey(), el.value); } catch { /* private mode */ } keepChatModel(); }
  if (el.id === "sel-model" || el.id === "chk-private") refreshPickers();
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
$("#btn-skill-new").addEventListener("click", newSkill);
$("#btn-skill-import").addEventListener("click", importSkill);
$("#btn-skill-folder").addEventListener("click", () => api("POST", "/api/open-folder", { which: "skills" }).catch((e) => toast(e.message, true)));
$("#btn-shelf-folder").addEventListener("click", () => api("POST", "/api/open-folder", { which: "shelf" }).catch((e) => toast(e.message, true)));
$("#skills-on").addEventListener("change", async (e) => {
  try { await api("POST", "/api/skills/all/off", { off: !e.target.checked }); toast(e.target.checked ? "Skills are on" : "Skills are off: no model is given one"); }
  catch (err) { toast(err.message, true); }
  loadSkills();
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
// Session (the rail beside a chat)
$("#btn-rail").addEventListener("click", () => setRail(!rail.open));
$("#btn-rail-close").addEventListener("click", () => setRail(false));
$("#ctx-mini").addEventListener("click", () => showRailAt("rs-context"));
$("#mode-badge").addEventListener("click", () => showRailAt("rs-model"));
for (const b of $$(".mode-seg button")) b.addEventListener("click", () => setMode(b.dataset.mode));
syncMode();
$("#rail").addEventListener("click", (e) => {
  const f = e.target.closest("[data-folder-act]");
  if (f) { folderAction(f.dataset.folderAct); return; }
  const mb = e.target.closest("[data-mem]");
  if (mb) { memAction(mb.dataset.mem, mb.dataset.id, $("#rail-mem-new")); return; }
  const b = e.target.closest("[data-rail-act]");
  if (!b) return;
  if (b.dataset.railAct === "notes") openChatNotes();
  else if (b.dataset.railAct === "told") openTold();
  else if (b.dataset.railAct === "file") editNotesFile();
  else if (b.dataset.railAct === "update" && chat.current) updateChatStart(chat.current);
  else if (b.dataset.railAct === "memory") { setView("settings"); $("#settings-memory").scrollIntoView({ block: "start" }); }
  else if (b.dataset.railAct === "group") {
    const s = railSess(), g = chat.groups.find((x) => x.id === (s ? s.group : chat.group));
    if (g) editGroupNotes(g);
  }
});
$("#rail").addEventListener("keydown", (e) => { if (e.target.id === "rail-mem-new" && e.key === "Enter") { e.preventDefault(); memAction("add", null, e.target); } });
$("#rail").addEventListener("change", async (e) => {
  if (e.target.id === "rail-mem-on") { // your memory for new chats, as in Settings
    try { mem = await api("POST", "/api/memory", { off: !e.target.checked }); } catch (err) { toast(err.message, true); e.target.checked = !e.target.checked; }
    renderMemorySettings(); railSoon();
    return;
  }
  if (e.target.id !== "rail-notes-on") return;
  const box = e.target, want = !box.checked, id = chat.current;
  if (id) {
    try { await api("PATCH", `/api/sessions/${id}`, { no_notes: want }); }
    catch (err) { toast(err.message, true); box.checked = !box.checked; return; }
    if (chat.sess && chat.sess.id === id) chat.sess.no_notes = want;
    toast(want ? "Your notes are off for this chat" : "Your notes are on for this chat");
  } else chat.noNotes = want;
  renderRail();
  if (S) renderContext(engineFor($("#sel-model").value));
});
// Which of its parts are folded stays as you leave it.
try { rail.closed = new Set(JSON.parse(localStorage.getItem("chimera.rail.closed") || "[]")); } catch { /* private mode */ }
$$("#rail details.rail-sec").forEach((d) => {
  if (rail.closed.has(d.id)) d.open = false;
  d.addEventListener("toggle", () => {
    if (d.open) rail.closed.delete(d.id); else rail.closed.add(d.id);
    try { localStorage.setItem("chimera.rail.closed", JSON.stringify([...rail.closed])); } catch { /* private mode */ }
  });
});
// On a narrow window Session lies over the chat: a click on the chat or Esc puts it away.
$("#view-chat .chat-main").addEventListener("mousedown", (e) => {
  if (rail.open && railOver() && !e.target.closest("#btn-rail")) setRail(false);
  if (listNarrow() && chatBox().classList.contains("list-drawer") && !e.target.closest("#btn-list")) setListShown(false);
});
try { matchMedia("(max-width: 1180px)").addEventListener("change", () => setRail(railWanted(), false)); } catch { /* old browser */ }

// ---------- the chat's panes: your chats on the left and Session on the right ----------
// Drag a handle to resize either (double-click it for the usual width; arrow keys work too);
// the chat-list button at the top of a chat hides or shows your chats. Widths and a hidden
// list are kept. On a window 900 px or narrower the list comes in over the chat instead.
const PANE = { list: [200, 480], rail: [260, 620] }; // the least and the most; app.css has the usual, wider in a wide window
const chatBox = () => $("#view-chat .chat");
const listNarrow = () => { try { return matchMedia("(max-width: 900px)").matches; } catch { return false; } };
const paneWidth = (which) => $(which === "list" ? "#chat-list" : "#rail").getBoundingClientRect().width;
function setPaneWidth(which, w, keep) {
  const [least, most] = PANE[which], box = chatBox();
  const room = box.getBoundingClientRect().width;
  // the chat itself keeps at least 380 px between them
  const other = which === "list" ? (rail.open && !railOver() ? $("#rail").getBoundingClientRect().width : 0) : $("#chat-list").getBoundingClientRect().width;
  const cap = room ? Math.max(least, room - other - 380) : most;
  w = Math.round(Math.max(least, Math.min(most, cap, w)));
  box.style.setProperty(which === "list" ? "--list-w" : "--rail-w", `${w}px`);
  if (keep) keepPane(which, w);
}
function keepPane(which, w) { // 0: as the window has it
  let p = {};
  try { p = JSON.parse(localStorage.getItem("chimera.panes") || "{}") || {}; } catch { /* private mode */ }
  if (w) p[which] = w; else delete p[which];
  try { localStorage.setItem("chimera.panes", JSON.stringify(p)); } catch { /* private mode */ }
}
const listShown = () => (listNarrow() ? chatBox().classList.contains("list-drawer") : !chatBox().classList.contains("list-hidden"));
function setListShown(on) {
  const box = chatBox();
  if (listNarrow()) box.classList.toggle("list-drawer", on);
  else {
    box.classList.toggle("list-hidden", !on);
    try { localStorage.setItem("chimera.list", on ? "1" : "0"); } catch { /* private mode */ }
  }
  $("#btn-list").setAttribute("aria-expanded", String(on));
  $("#btn-list").title = on ? "Hide your chats" : "Show your chats";
}
$("#btn-list").addEventListener("click", () => setListShown(!listShown()));
$$("#view-chat .gutter").forEach((g) => {
  const which = g.dataset.gutter, sign = which === "list" ? 1 : -1;
  g.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const box = chatBox(), r = box.getBoundingClientRect();
    g.setPointerCapture(e.pointerId);
    box.classList.add("resizing"); g.classList.add("dragging");
    const move = (ev) => setPaneWidth(which, which === "list" ? ev.clientX - r.left : r.right - ev.clientX, false);
    const up = () => {
      g.removeEventListener("pointermove", move); g.removeEventListener("pointerup", up); g.removeEventListener("pointercancel", up);
      box.classList.remove("resizing"); g.classList.remove("dragging");
      setPaneWidth(which, paneWidth(which), true);
    };
    g.addEventListener("pointermove", move); g.addEventListener("pointerup", up); g.addEventListener("pointercancel", up);
  });
  g.addEventListener("dblclick", () => { chatBox().style.removeProperty(which === "list" ? "--list-w" : "--rail-w"); keepPane(which, 0); });
  g.addEventListener("keydown", (e) => {
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    e.preventDefault();
    setPaneWidth(which, paneWidth(which) + (e.key === "ArrowRight" ? 16 : -16) * sign, true);
  });
});
// As you left them: the widths, and a hidden list.
(() => {
  let p = {};
  try { p = JSON.parse(localStorage.getItem("chimera.panes") || "{}") || {}; } catch { /* private mode */ }
  if (p.list) chatBox().style.setProperty("--list-w", `${Math.max(PANE.list[0], Math.min(PANE.list[1], p.list))}px`);
  if (p.rail) chatBox().style.setProperty("--rail-w", `${Math.max(PANE.rail[0], Math.min(PANE.rail[1], p.rail))}px`);
  let hidden = false;
  try { hidden = localStorage.getItem("chimera.list") === "0"; } catch { /* private mode */ }
  chatBox().classList.toggle("list-hidden", hidden);
  $("#btn-list").setAttribute("aria-expanded", String(!hidden && !listNarrow()));
  $("#btn-list").title = hidden || listNarrow() ? "Show your chats" : "Hide your chats";
})();
try {
  matchMedia("(max-width: 900px)").addEventListener("change", () => {
    chatBox().classList.remove("list-drawer");
    $("#btn-list").setAttribute("aria-expanded", String(listShown()));
    $("#btn-list").title = listShown() ? "Hide your chats" : "Show your chats";
  });
} catch { /* old browser */ }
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
// A picture that's there, or can't be, is as big as it is: the room kept for it (picRoom) goes.
for (const came of ["load", "error"]) document.addEventListener(came, (e) => { if (e.target.matches && e.target.matches("img[data-room]")) { e.target.removeAttribute("style"); delete e.target.dataset.room; } }, true);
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
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k" && view === "chat") { e.preventDefault(); if (!listShown()) setListShown(true); $("#chat-search").focus(); $("#chat-search").select(); }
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
    case "fold": foldChats([...chat.selected]); return;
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
    if (!chat.busy) send(); else if (chat.busy.kind === "run") hydraWaits();
  }
});
$("#prompt").addEventListener("input", autosize);
$("#composer").addEventListener("keydown", slashKey, true); // before Enter sends
$("#prompt").addEventListener("input", () => { composeCalls(); suggestSkillSoon(); });
$("#prompt").addEventListener("click", () => renderSlash());
$("#prompt").addEventListener("keyup", (e) => { if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) renderSlash(); });
$("#prompt").addEventListener("blur", () => setTimeout(closeSlash, 120));
$("#slash-menu").addEventListener("mousedown", (e) => { e.preventDefault(); const b = e.target.closest("[data-cmd]"); if (b) slashPick(b.dataset.cmd); });
$("#cmd-chips").addEventListener("click", (e) => {
  const no = e.target.closest("[data-skill-nohint]");
  if (no) { for (const n of no.dataset.skillNohint.split(" ")) skillHint.dismissed.add(n); skillHint.names = []; renderCalls(); $("#prompt").focus(); return; }
  const hint = e.target.closest("[data-skill-hint]");
  if (hint) { takeSkillHint(hint.dataset.skillHint); return; }
  const b = e.target.closest("[data-uncall]");
  if (b) removeCall(b.dataset.uncall);
});
document.addEventListener("click", (e) => { const b = e.target.closest("[data-use-cmd]"); if (b) useCommand(b.dataset.useCmd); });
let ctxTimer = 0;
$("#prompt").addEventListener("input", () => { clearTimeout(ctxTimer); ctxTimer = setTimeout(() => S && renderContext(engineFor($("#sel-model").value)), 250); });
// Typing to an engine that's stopped starts it, so it's up by the time the message goes: 19 of
// 35 engine replies had waited 9-14 s for a start (Nov 30). typingStartFor decides; the server
// checks again (?when=typing), and such a start gives way if the message goes to another model,
// another model is picked, or the message's files need the memory first.
// typingStartFor is the engine typing should start now ("" for none): the one picked, stopped and
// not stopped by hand; no other engine starting, running or stopping (they share InferSSD's device
// lock, and two would not fit in memory together); no reply of this chat's being written (the
// server also waits while any model here works); three letters or more that aren't, and couldn't
// still become, a "remember that …" line (those go to the memory, see send()); no picture to
// describe or 3D model to turn attached (that's done with the memory free, before the engine
// starts); and none started from this page in five minutes, so a message typed and never sent
// costs one start at most. sees: this chat's pictures go to the engine itself (chatSees), as
// copies that load nothing, so pictures don't hold it back then (a 3D model's turntable still
// does: Blender renders it first).
function typingStartFor(engines, eng, text, files, tools, switches, starts, now, busy, sees) {
  if (!eng || eng.status !== "stopped" || eng.hand_stop || busy) return "";
  if (engines.some((e) => e.id !== eng.id && ["starting", "ready", "stopping"].includes(e.status))) return "";
  text = text.trim();
  const low = text.toLowerCase();
  if (text.length < 3) return "";
  if (text.length <= 280 && !text.includes("\n") && ("remember that ".startsWith(low) || low.startsWith("remember that"))) return "";
  if (files.some((x) => (!sees && tools.describe && !switches.describeOff && isPictureFile(x)) || (tools.turntables && !switches.turnOff && MODEL_EXT.test(x.path)))) return "";
  if (now - (starts[eng.id] || 0) < 5 * 60e3) return "";
  return eng.id;
}
// startedWith says whether chat cs began with engine e, or another version of its model (its ladder,
// engine_ladder.go), which goes on with what the chat began with.
const startedWith = (cs, e) => !!(cs && e && (cs.note_for === e.id || (cs.note_family && cs.note_family === e.family)));
// chatSees says whether this chat's pictures go to engine e as pictures (engine_pictures.go),
// as Chimera decides it for the next message (engineSend and EngineManager.Sees): e sees now,
// or would once started (sees), and the chat is new, moves to e (a new start, made seeing), or
// began with e seeing. A chat from before notes, or one begun with e before it could see,
// doesn't until it's updated. cs is the chat as Session has it (null for a new one).
function chatSees(e, cs = railSess()) {
  if (!e || !e.sees) return false;
  if (!cs) return true;
  if (cs.legacy) return false;
  return startedWith(cs, e) ? !!cs.sees : true;
}
// chatBlind says whether this chat began seeing with engine e, which can't see now (Go's blind in
// RunWith): its pictures go as a line in their place, and look_at and check_page say why, with
// no vision model in between. blindWhy is why, in Go's words.
const chatBlind = (e, cs = railSess()) => !!(e && cs && !cs.legacy && cs.sees && startedWith(cs, e) && !chatSees(e, cs));
const blindWhy = (e) => e.no_sight || (e.see_max ? "its server is running without its vision projector" : "engines.json names no vision projector for it now");
function startEngineAsTyping() {
  if (!S) return;
  const eng = engineFor($("#sel-model").value);
  const id = typingStartFor(S.engines || [], eng, $("#prompt").value, chat.files, S.attach_tools || {}, chat, typingStarts, Date.now(), chat.busy, chatSees(eng));
  if (!id) return;
  const at = Date.now();
  typingStarts[id] = at;
  // Refused (a model here busy, a message's files being readied…): it may try again 15 s on.
  const retry = () => { if (typingStarts[id] === at) typingStarts[id] = at - 5 * 60e3 + 15e3; };
  // What the chat takes, as the window line counted it, and its Thinking: an engine with a ladder
  // starts as the version and window the message is to get (engine_ladder.go).
  const need = chat.ctxUsed && chat.ctxUsed.id === id ? chat.ctxUsed.used : 0;
  api("POST", `/api/engines/${encodeURIComponent(id)}/start?when=typing&need=${need}&think=${encodeURIComponent($("#sel-think").value || "")}`).then((r) => { if (!r || !r.started) retry(); }, retry);
}
$("#prompt").addEventListener("input", startEngineAsTyping);
$("#sel-model").addEventListener("change", releaseTypedStarts);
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
  if (tokens !== sliderAt(eng)) await setContext(eng.id, tokens);
});
$("#btn-attach").addEventListener("click", () => pickFiles(true));
$("#btn-files").addEventListener("click", () => {
  if (!attachEngine()) { if (textsGo()) pickFiles(false); else toast(filesNeed()); return; }
  // An iPhone or iPad can't pick a folder from a page.
  const folders = !/iP(hone|ad|od)/.test(navigator.userAgent) && !(navigator.maxTouchPoints > 1 && /Macintosh/.test(navigator.userAgent));
  openMenu($("#btn-files"), [mi("Files…", () => pickFiles(false)), ...(folders ? [mi("A folder…", () => $("#folder-attach").click())] : [])]);
});
$("#attachments").addEventListener("change", (e) => {
  const k = e.target && e.target.dataset ? e.target.dataset.prep : "";
  if (k === "turn") chat.turnOff = !e.target.checked;
  if (k === "describe") chat.describeOff = !e.target.checked;
  if (k === "glb") chat.glbOff = !e.target.checked;
  if (!k) return;
  // For an engine that sees, the switches decide which pictures it's shown (a turntable's first
  // frame among them): the line above them, Show pictures' count and the window line follow.
  if (chatSees(attachEngine())) { renderAttachments(); const sw = $(`#attachments [data-prep="${k}"]`); if (sw) sw.focus(); }
  railSoon();
});
$("#file-attach").addEventListener("change", (e) => { takeFiles([...e.target.files].map((f) => ({ file: f, path: f.name }))); e.target.value = ""; });
$("#folder-attach").addEventListener("change", (e) => { addFiles([...e.target.files].map((f) => ({ file: f, path: f.webkitRelativePath || f.name }))); e.target.value = ""; });
$("#prompt").addEventListener("paste", (e) => {
  const had = e.clipboardData, fs = [...((had && had.files) || [])].filter((x) => attachEngine() || /^image\//.test(x.type) || textGoes([{ path: x.name || "", file: x }]));
  if (!fs.length) return;
  // A spreadsheet's cells come with a picture of themselves: they're pasted as their words. (A picture copied from a page has no words but its address.)
  const words = [...(had.types || [])].includes("text/html") ? had.getData("text/plain").trim() : "";
  if (words && !/^[a-z][a-z\d+.-]*:\S+$/i.test(words)) return;
  e.preventDefault();
  takeFiles(fs.map((f) => ({ file: f, path: f.name || "pasted" })));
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
  try { mem = await api("POST", "/api/memory", body); } catch (err) { toast(err.message, true); e.target.checked = !e.target.checked; }
  renderMemorySettings();
});
$("#btn-quit").addEventListener("click", async () => {
  if (S && S.lending.running.length && !confirm("A step is still running. Quit anyway? It moves to another device.")) return;
  const lost = inApp ? chimeraUnsaved() : ""; // a browser's window stays when Chimera goes, its own goes with it
  const { items = [] } = await api("GET", "/api/work").catch(() => ({})), never = items.find((x) => x.never), mine = items.filter((x) => !x.others).map((x) => x.what);
  if (never) { toast(`Chimera can't quit right now: ${never.what}.`, true); return; }
  const why = [...(lost ? [`You'd lose ${lost}.`] : []), ...(mine.length ? [`It's in the middle of something: ${mine.join("; ")}.`] : [])].join(" ");
  if (why && !confirm(`Quit Chimera? ${why}`)) return;
  try { await api("POST", "/api/quit"); } catch { /* already gone */ }
});

document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  if (!$("#dlg-disconnect").hidden) $("#dlg-disconnect").hidden = true;
  else if (!$("#head-maker").hidden && !$("#hm-try").hidden) closeMaker(); // not from the form: it would lose what's typed
  else if (!$("#setup").hidden && setupStep !== "hosted") closeSetup();
  else if (rail.open && railOver() && view === "chat" && !$(".overlay:not([hidden])")) setRail(false);
  else if (listNarrow() && chatBox().classList.contains("list-drawer") && view === "chat") setListShown(false);
});

// ---------- install to Dock (PWA) ----------
let deferredInstall = null;
if (inApp) { // it is the app: nothing to add to the Dock, and on a Mac no browser to pick for it (on Linux its window can be switched off, window.js)
  const row = $('[data-setting="app_window"]').closest(".row");
  for (const el of [...(inApp.kind === "linux" ? [] : [row, row.nextElementSibling]), $("#dock-row"), $("#dock-hint")]) el.remove();
}
if (inApp && inApp.kind === "mac") { // it starts Chimera's program itself, and again should it stop
  $("#gone .dialog-title").textContent = "Chimera is starting again";
  $("#gone p").textContent = "It stopped for a moment. This window goes on by itself as soon as it's back.";
}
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

// ---------- Advanced: a page's less everyday parts (.adv), behind its sliders button ----------
// Nothing is gone: Settings keeps lending, the network, the library and Heads and Ollama's
// address there, Activity its credits, Network the invite code. Open or not is kept per page.
function setAdvanced(v, on) {
  const sec = $(`#view-${v}`);
  if (!sec) return;
  sec.classList.toggle("show-adv", on);
  $$(`[data-adv="${v}"]`).forEach((b) => b.setAttribute("aria-pressed", String(on)));
  try { localStorage.setItem(`chimera.adv.${v}`, on ? "1" : ""); } catch { /* private mode */ }
}

// ---------- start ----------
setRail(railWanted(), false);
setModelsTab(modelsTab);
for (const v of ["network", "activity", "settings"]) {
  let on = false;
  try { on = localStorage.getItem(`chimera.adv.${v}`) === "1"; } catch { /* private mode */ }
  setAdvanced(v, on);
}
try {
  const v = localStorage.getItem("chimera.view");
  if (v && $(`#view-${v}`)) setView(v);
} catch { /* private mode */ }
hydraStart();
refreshDock();
// Chimera's state, the chats and what else a view shows are had once every script of the page is here. A chat that came
// between two of them was drawn up to the first thing only a later one knows (a reply's turns, twins.js), and stayed
// half there.
function startPage() {
  started = true;
  if (owed) setView(view);
  loadDocs(); // Session's Docs part lists them
  connectStream();
}
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", startPage, { once: true });
else startPage();
