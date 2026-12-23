// cable.js: computers joined by a Thunderbolt cable, running one model as one (cable.go,
// cable_pair.go). Models → Advanced → Cable pairs sets a pair up, much as the Drives panel
// makes a stripe: the computer at the other end, a model here (or one copied from there over
// the cable), how much of it each one holds, and whether the network may use it. The Network
// page draws a pair's two computers as one (rackWithPairs, from renderRack). Loaded after
// app.js, whose helpers it uses (S, api, esc, setHTML, toast, plural, fmtDisk, fmtRate,
// fmtDur, driveDialog, unitHTML).

const cab = { view: null, timer: 0, loading: false, job: "" };

const CAB_LINK = chi("link"), CAB_PLUG = chi("plug"), CAB_TRANSFER = chi("transfer"); // icons.js
// The loaders' 16 px animations (chimera-handoff/loaders-batch3/micro): borrow on the computer
// using the other's memory, lend on the one holding layers, orbit while they join up, standby
// while they rest, error when it stopped. Resting, which can be all day, its middle is a picture of its own that
// fades in and out (cable.css): a drawing that moves inside is drawn again for every frame.
const cabMicro = (name, label) => {
  const img = (n, cls, alt) => `<img${cls} src="icons/chimera-micro-${n}-onDark.svg" width="16" height="16" alt="${esc(alt || "")}">`;
  return name === "standby" ? `<span class="cab-micro rest">${img("standby", "", label)}${img("standby-lit", "")}</span>` : img(name, ' class="cab-micro"', label);
};
const cabGB = (gb) => (gb >= 10 ? `${Math.round(gb)} GB` : `${(Math.round(gb * 10) / 10).toFixed(1)} GB`);

async function loadCable() {
  if (cab.loading) return;
  cab.loading = true;
  try { cab.view = await api("GET", "/api/cable"); }
  catch (e) { cab.view = { supported: true, error: e.message, links: [], peers: [], pairs: [], models: [] }; }
  finally { cab.loading = false; }
  renderCable();
}
function cablePoll(on) {
  clearInterval(cab.timer);
  cab.timer = 0;
  cab.on = on;
  if (!on || !awake()) return;
  loadCable();
  cab.timer = setInterval(loadCable, 4000);
}
if (typeof onAwake === "function") onAwake(() => cablePoll(!!cab.on)); // awake.js: not while nobody can see it

// ---------- the panel ----------
function renderCable() {
  const wrap = document.getElementById("cable-wrap"), box = document.getElementById("cable");
  if (!wrap || !box) return;
  const V = cab.view;
  wrap.hidden = !V || !V.supported;
  if (wrap.hidden) return;
  renderCableJob();
  if (V.error) { setHTML(box, `<p class="fine err">${esc(V.error)}</p>`); return; }
  setHTML(box, [cableLinksHTML(V), ...(V.pairs || []).map((p) => cablePairHTML(V, p)), cableLendHTML(V), cableProgramsHTML(V)].join(""));
}

// The cable, and the computers at the other end of it.
const cableCopying = () => typeof S !== "undefined" && !!S && !!S.cable_job && S.cable_job.state === "running";
function cableLinksHTML(V) {
  const links = V.links || [], peers = V.peers || [];
  if (!links.length) {
    return `<div class="cab none"><div class="cab-head"><span class="chi-led" data-state="disconnected"></span><span class="cab-name">No cable to another computer</span></div>
      <div class="cab-line">Join two Macs with a Thunderbolt cable (Thunderbolt 4 or 5): they find each other here in a few seconds. Then one of them can run a model too big for either alone, with part of its layers in the other's memory.</div></div>`;
  }
  if (!peers.length) {
    return `<div class="cab none"><div class="cab-head"><span class="chi-led" data-state="waiting"></span><span class="cab-name">A cable is plugged in</span><span class="cab-kind">this computer is ${esc(links.map((l) => l.ip).join(", "))} on it</span></div>
      <div class="cab-line">No computer of your network answers at the other end yet. Chimera has to be open there, in this network, and as new as this one. It's looked for every few seconds.</div></div>`;
  }
  return peers.map((p) => {
    const checks = [], llama = p.llama || {}; // (cable_llama.go; a Chimera older than that says nothing of it)
    checks.push(p.lends_memory ? `<li class="ok">${esc(p.name)} lends its memory over the cable.</li>`
      : `<li class="no">${esc(p.name)} doesn't lend its memory over the cable yet: in Chimera on ${esc(p.name)}, turn on <b>Lend this computer's memory over the cable</b> in Models → Advanced → Cable pairs.</li>`);
    if (p.layers) checks.push(`<li class="ok">It has llama.cpp's layer server.</li>`);
    else if (V.programs.layers && V.programs.servers && !p.server) checks.push(`<li class="no">It doesn't have llama.cpp's layer server: in Chimera on ${esc(p.name)}, Cable pairs gets it from ${esc(V.me)}.</li>`);
    else checks.push(`<li class="no">It doesn't have llama.cpp's layer server: ${llama.gets ? `in Chimera on ${esc(p.name)}, press <b>Get llama.cpp</b> in Models → Advanced → Cable pairs` : `put this Chimera on ${esc(p.name)} too, then press <b>Get llama.cpp</b> in Cable pairs there`}.</li>`);
    if (!V.programs.server) {
      checks.push(p.server && (llama.sends || !llama.gets)
        ? `<li class="no">This computer doesn't have llama.cpp's llama-server. <button class="btn small" data-cab="get-programs" data-peer="${esc(p.id)}">Get it from ${esc(p.name)}</button></li>`
        : `<li class="no">This computer doesn't have llama.cpp's llama-server, so it can't run a pair: press <b>Get llama.cpp</b> below.</li>`);
    }
    if (p.differs) checks.push(`<li class="no">${esc(p.differs)}</li>`);
    if (p.holding) checks.push(`<li>${cabMicro("lend", "Holding")} It's holding ${esc(p.holding)}'s layers now.</li>`);
    const copying = cableCopying();
    const can = !!V.programs.server && !copying;
    const mem = [p.chip, p.ram_gb ? `${Math.round(p.ram_gb)} GB` : "", p.usable_gb ? `${cabGB(p.usable_gb)} for models` : ""].filter(Boolean).join(", ");
    return `<div class="cab peer"><div class="cab-head"><span class="chi-led" data-state="connected"></span><span class="cab-ico">${CAB_PLUG}</span><span class="cab-name">${esc(p.name)}</span>
        <span class="cab-kind">at the other end of the cable${mem ? ` · ${esc(mem)}` : ""}</span>
        <span class="cab-acts"><button class="btn small${can ? " primary" : ""}" data-cab="setup" data-peer="${esc(p.id)}" ${can ? "" : "disabled"}>Share a model with ${esc(p.name)}…</button></span></div>
      <ul class="cab-checks">${checks.join("")}</ul></div>`;
  }).join("");
}

// This computer's memory, for the computer at the other end.
function cableLendHTML(V) {
  if (!(V.links || []).length && !V.lend_memory) return "";
  const line = V.holding
    ? `${cabMicro("lend", "Holding")} Holding ${esc(V.holding)}'s layers now: your own models are paused until it lets them go.`
    : "A computer at the other end of the cable may hold part of a model in this computer's memory while it runs one: only a computer of your network, over the cable, can ask. Your own models pause while it does, and come back when it lets go (when it stops, or after 20 minutes unused).";
  return `<div class="cab lend"><label class="cab-switch"><input type="checkbox" data-cab-lend ${V.lend_memory ? "checked" : ""}><span>Lend this computer's memory over the cable</span></label>
    <div class="cab-line">${line}</div></div>`;
}

// What a pair is doing, in a few words, a light and an animation.
function pairStateWords(v, host, peer) {
  switch (v.state) {
    case "ready": return { led: "connected", micro: "borrow", text: `Running${v.tok_s ? ` · ${v.tok_s.toFixed(1)} tokens a second` : ""}`, cls: "ice" };
    case "starting": return { led: "loading", micro: "orbit", text: `Joining up: loading it across ${host} and ${peer}…`, cls: "ice" };
    case "stopping": return { led: "waiting", micro: "standby", text: "Letting go…", cls: "" };
    case "error": return { led: "error", micro: "error", text: v.why || "It stopped.", cls: "brick" };
    default:
      if (v.why) return { led: "warning", micro: "standby", text: v.why, cls: "amber" };
      return { led: "idle", micro: "standby", text: v.lent ? "Resting: it starts when someone asks for it, and stops after 20 minutes unused." : "Resting: it starts when you pick it in a chat.", cls: "" };
  }
}

// A pair set up here.
function cablePairHTML(V, p) {
  const v = p.view || {}, peer = v.peer_name || p.peer_name, w = pairStateWords(v, V.me, peer);
  const gpu = (p.gpu_bytes || 0) / 1e9, mine = 100 - p.share;
  let act = "";
  if (v.state === "ready" || v.state === "starting") act = `<button class="btn small quiet" data-engine-stop="${esc(p.id)}">Stop</button>`;
  else if (v.state !== "stopping") act = `<button class="btn small" data-engine-start="${esc(p.id)}" ${v.why && v.state !== "error" ? "disabled" : ""}>Start</button>`;
  return `<div class="cab pair s-${esc(v.state || "stopped")}">
    <div class="cab-head"><span class="chi-led" data-state="${w.led}"></span><span class="cab-ico">${CAB_LINK}</span><span class="cab-name">${esc(p.model_name || p.name)}</span>
      <span class="cab-kind">${esc(V.me)} + ${esc(peer)}</span><span class="cab-acts">${act}<button class="btn small quiet danger" data-cab="remove" data-id="${esc(p.id)}" data-label="${esc(p.model_name || p.name)}">Remove…</button></span></div>
    ${splitBarHTML(V.me, peer, mine, p.share, gpu)}
    <div class="cab-line ${w.cls}">${cabMicro(w.micro, "")} ${esc(w.text)}</div>
    <div class="cab-opts"><label><input type="checkbox" data-cab-pair="lend" data-id="${esc(p.id)}" ${p.lend ? "checked" : ""}> Share it with your network</label>
      <label><input type="checkbox" data-cab-pair="by_name_only" data-id="${esc(p.id)}" ${p.by_name_only ? "checked" : ""} ${p.lend ? "" : "disabled"}> Only when someone picks it by name</label></div>
  </div>`;
}

// How a model's layers are split between the two: a bar, each side's share and what it holds.
function splitBarHTML(host, peer, mine, theirs, gpu) {
  const gb = (s) => (gpu ? ` · ${cabGB((gpu * s) / 100)}` : "");
  return `<div class="cab-split" title="${esc(`${host} holds ${mine}% of its layers, ${peer} ${theirs}%`)}"><i style="flex:${mine}">${esc(host)} ${mine}%${gb(mine)}</i><i class="peer" style="flex:${theirs}">${esc(peer)} ${theirs}%${gb(theirs)}</i></div>`;
}

// llama.cpp's programs here.
function cableProgramsHTML(V) {
  const p = V.programs || {};
  const line = (what, path, needed) => (path ? `${what}: <span class="cab-path" title="${esc(path)}">${esc(path)}</span>`
    : needed ? `${what}: <span class="amber">not found</span>` : `${what}: not here`);
  const notes = [];
  if (p.server && !p.binds) notes.push("This llama-server can't send its connections from the cable's own address, so Chimera passes them on for it.");
  if (!p.server && !p.layers) notes.push("Pairs run with llama.cpp's programs: llama-server on the computer that runs the model, its layer server (ggml-rpc-server) on the other.");
  else if (!p.layers) notes.push("The layer server is only needed to lend this computer's memory to the computer at the other end.");
  if (p.get_note) notes.push(p.get_note);
  return `<div class="cab progs"><div class="cab-head"><span class="cab-name">llama.cpp on this computer</span><span class="cab-acts">${p.get ? `<button class="btn small" data-cab="get-llama" ${cableCopying() ? "disabled" : ""}>${esc(p.get)}</button>` : ""}<button class="btn small quiet" data-cab="programs">Use a folder…</button></span></div>
    <div class="cab-line">${line("llama-server", p.server, !V.lend_memory || (V.pairs || []).length)}<br>${line("Layer server", p.layers, V.lend_memory)}</div>${notes.map((n) => `<div class="fine">${esc(n)}</div>`).join("")}</div>`;
}

// What's being copied over the cable.
function renderCableJob() {
  const box = document.getElementById("cable-job");
  if (!box) return;
  const j = (typeof S !== "undefined" && S && S.cable_job) || (cab.view && cab.view.job);
  if (!j) { setHTML(box, ""); return; }
  if (cab.job && cab.job !== `${j.id}:${j.state}` && j.state !== "running") loadCable(); // it's done: look again
  cab.job = `${j.id}:${j.state}`;
  if (j.state === "running") {
    let line = esc(j.line || "Starting…"), bar = "";
    if (j.total) {
      const pct = Math.min(100, Math.floor((100 * j.done) / j.total));
      const left = j.rate > 0 ? ` · about ${fmtDur((j.total - j.done) / j.rate)} to go` : "";
      const rate = j.kind === "release" ? `${fmtDisk(j.rate)}/s` : fmtRate(j.rate); // from the internet, not over the cable
      line = `${fmtDisk(j.done)} of ${fmtDisk(j.total)}${j.rate ? ` at ${rate}` : ""}${left} · ${esc(j.line || "")}`;
      bar = `<span class="pull-bar"><span style="width:${pct}%"></span></span>`;
    }
    setHTML(box, `<div class="drv-job"><div class="drv-head"><span class="chi-led" data-state="busy"></span><span class="cab-ico">${CAB_TRANSFER}</span><span class="drv-name">${esc(j.title)}</span><span class="drv-acts"><button class="btn small quiet" data-cab="stop">Stop</button></span></div>
      <div class="drv-line">${line}</div>${bar}</div>`);
    return;
  }
  const led = j.state === "done" ? "ok" : j.state === "stopped" ? "paused" : "error";
  setHTML(box, `<div class="drv-job ${esc(j.state)}"><div class="drv-head"><span class="chi-led" data-state="${led}"></span><span class="drv-name">${esc(j.title)}</span><span class="drv-acts"><button class="btn small quiet" data-cab="dismiss" data-id="${j.id}">OK</button></span></div>
    <div class="drv-line${j.state === "failed" ? " err" : ""}">${esc(j.state === "done" ? j.result : j.error)}</div></div>`);
}

// ---------- setting a pair up ----------

// How much each computer holds of a model with the helper holding share percent of its layers:
// the layers' share of what goes on the GPUs, plus room for the work (the computer running the
// model also keeps its window and the last layers' output).
function pairFit(model, share, meGB, peerGB) {
  const gpu = (model.gpu_bytes || model.bytes || 0) / 1e9;
  const peerNeed = (gpu * share) / 100 + 0.6, meNeed = (gpu * (100 - share)) / 100 + 1.5;
  return { gpu, peerNeed, meNeed, peerOK: peerNeed <= peerGB, meOK: meNeed <= meGB, fits: gpu + 2.1 <= meGB + peerGB };
}
// The share the other computer holds, in proportion to what each has for models, then moved so
// both fit when they can.
function suggestShare(model, meGB, peerGB) {
  let s = Math.round((100 * peerGB) / Math.max(1, peerGB + meGB));
  s = Math.min(95, Math.max(5, s));
  for (let i = 0; i < 100; i++) {
    const f = pairFit(model, s, meGB, peerGB);
    if (!f.peerOK && f.meOK && s > 5) s--;
    else if (!f.meOK && f.peerOK && s < 95) s++;
    else break;
  }
  return s;
}

async function openPairSetup(peerId) {
  await loadCable();
  const V = cab.view, peer = (V.peers || []).find((p) => p.id === peerId);
  if (!peer) { toast("That computer isn't at the other end of the cable now.", true); return; }
  const meGB = V.usable_gb || 0, peerGB = peer.usable_gb || 0;
  let models = (V.models || []).filter((m) => !m.error);
  let picked = "", share = 40;
  const ctxSteps = [8192, 16384, 32768, 65536, 131072, 262144];
  const box = driveDialog(`<h2 class="dialog-title">Share a model with ${esc(peer.name)}</h2>
    <p>${esc(V.me)} runs it and ${esc(peer.name)} holds part of its layers in its memory, over the cable: a model too big for either one alone runs on the two together.</p>
    <div class="cab-pick" data-dlg="models"></div>
    <div class="cab-more"><button type="button" class="btn small quiet" data-dlg-act="folder">Add a folder of models…</button></div>
    <div class="cab-copy" data-dlg="copy"><p class="fine">Looking at what ${esc(peer.name)} has…</p></div>
    <div class="cab-share" data-dlg="share" hidden>
      <label class="drv-field">How much ${esc(peer.name)} holds <input type="range" min="5" max="95" step="1" data-dlg="range"></label>
      <div data-dlg="split"></div><div data-dlg="fit"></div>
    </div>
    <label class="drv-field">Its window <select class="field" data-dlg="ctx"></select></label>
    <label class="cab-confirm"><input type="checkbox" data-dlg="lend" checked> Share it with your network</label>
    <label class="cab-confirm"><input type="checkbox" data-dlg="byname" checked> Only when someone picks it by name</label>
    <p class="fine">It ties up two computers, so Best available and long tasks leave it alone unless it's picked by name.</p>
    <p class="dlg-err err" hidden></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-dlg="cancel">Cancel</button><button type="button" class="btn primary" data-dlg="ok" disabled>Set it up</button></div>`,
  async (b) => {
    const m = models.find((x) => x.path === picked);
    if (!m) throw new Error("Pick a model first.");
    await api("POST", "/api/cable/pairs", { model: m.path, peer: peer.id, share, context: Number($('[data-dlg="ctx"]', b).value),
      lend: $('[data-dlg="lend"]', b).checked, by_name_only: $('[data-dlg="byname"]', b).checked });
    toast(`${m.name} is set up with ${peer.name}: pick it in a chat, or start it in Cable pairs.`);
    loadCable();
  });
  box.classList.add("cab-dialog");
  const ok = $('[data-dlg="ok"]', box), range = $('[data-dlg="range"]', box), ctx = $('[data-dlg="ctx"]', box);
  const lend = $('[data-dlg="lend"]', box), byname = $('[data-dlg="byname"]', box);
  lend.addEventListener("change", () => { byname.disabled = !lend.checked; });
  const drawFit = () => {
    const m = models.find((x) => x.path === picked);
    $('[data-dlg="share"]', box).hidden = !m;
    if (!m) return;
    const f = pairFit(m, share, meGB, peerGB);
    range.value = String(share);
    if (window.rangeFill) rangeFill(range); // (webkit.js)
    setHTML($('[data-dlg="split"]', box), splitBarHTML(V.me, peer.name, 100 - share, share, 0)); // the line under it gives each one's figure
    const lines = [`${esc(V.me)} holds about ${cabGB(f.meNeed)} of its ${cabGB(meGB)} for models; ${esc(peer.name)} about ${cabGB(f.peerNeed)} of its ${cabGB(peerGB)}.`];
    if (m.input_bytes > 1e9) lines.push(`Its ${cabGB(m.input_bytes / 1e9)} per-layer table stays in ${esc(V.me)}'s memory, read from its drive a little at a time.`);
    if (!f.fits) lines.push(`<span class="err">Together they have ${cabGB(meGB + peerGB)} for models, and it needs about ${cabGB(f.gpu + 2.1)}: it won't fit.</span>`);
    else if (!f.peerOK) lines.push(`<span class="amber">That's more than ${esc(peer.name)} has for models: move the slider left.</span>`);
    else if (!f.meOK) lines.push(`<span class="amber">That's more than ${esc(V.me)} has for models: move the slider right.</span>`);
    setHTML($('[data-dlg="fit"]', box), lines.map((l) => `<p class="fine">${l}</p>`).join(""));
    ok.disabled = !f.fits;
    // Its window: what the model takes, up to its own (a reply's room comes from it).
    const max = m.context || 32768, cur = Number(ctx.value) || 32768;
    setHTML(ctx, ctxSteps.filter((n) => n <= max).map((n) => `<option value="${n}" ${n === Math.min(cur, max) ? "selected" : ""}>${n / 1024}K tokens</option>`).join("") || `<option value="${max}">${max}</option>`);
  };
  const drawModels = () => {
    const box2 = $('[data-dlg="models"]', box);
    if (!models.length) { setHTML(box2, `<p class="fine">No models here that llama.cpp reads yet (GGUF files): add a folder that has some, or copy one from ${esc(peer.name)} below.</p>`); return; }
    // The models a pair is for come first: too big for this computer alone, biggest first.
    const alone = (m) => ((m.gpu_bytes || m.bytes || 0) / 1e9) + 1.5 <= meGB;
    const sorted = [...models].sort((a, b) => (alone(a) - alone(b)) || ((b.bytes || 0) - (a.bytes || 0)));
    setHTML(box2, sorted.map((m) => {
      const f = pairFit(m, suggestShare(m, meGB, peerGB), meGB, peerGB);
      const where = m.from === "ollama" ? "in Ollama" : m.from === "copied" ? "copied over a cable" : "in a folder";
      const sub = [fmtDisk(m.bytes), m.params_b ? `${m.params_b}B` : "", m.arch, where].filter(Boolean).join(" · ");
      const fit = m.reading ? "reading it…" : !f.fits ? "too big for the two" : alone(m) ? `fits on ${V.me} alone, which is faster` : `needs both computers`;
      return `<label class="cab-model${f.fits ? "" : " off"}${alone(m) ? " alone" : ""}"><input type="radio" name="cab-model" value="${esc(m.path)}" ${m.path === picked ? "checked" : ""} ${m.reading ? "disabled" : ""}>
        <span><b>${esc(m.name)}</b><span class="fine">${esc(sub)} · <span class="cab-fitword">${esc(fit)}</span></span></span></label>`;
    }).join(""));
    $$('input[name="cab-model"]', box2).forEach((r) => r.addEventListener("change", () => {
      picked = r.value;
      const m = models.find((x) => x.path === picked);
      if (m) share = suggestShare(m, meGB, peerGB);
      drawFit();
    }));
  };
  range.addEventListener("input", () => { share = Number(range.value); drawFit(); });
  $('[data-dlg-act="folder"]', box).addEventListener("click", async () => {
    try {
      const r = await api("POST", "/api/pick-folder", { for: "models" });
      if (!r.path) return;
      const v = await api("POST", "/api/cable/folders", { add: r.path });
      cab.view = v;
      models = (v.models || []).filter((m) => !m.error);
      drawModels();
    } catch (e) { toast(e.message, true); }
  });
  drawModels();
  // What the other computer has that this one doesn't, to copy over the cable.
  try {
    const theirs = await api("GET", `/api/cable/peer/${encodeURIComponent(peer.id)}/models`);
    const have = new Set(models.map((m) => `${m.bytes}|${m.name}`));
    const offer = (theirs || []).filter((m) => !m.error && !m.reading && !have.has(`${m.bytes}|${m.name}`));
    setHTML($('[data-dlg="copy"]', box), offer.length
      ? `<p class="fine">Or copy one of ${esc(peer.name)}'s here over the cable (about ${fmtRate(1.5e9)}, every byte checked):</p>` + offer.map((m) =>
        `<div class="cab-offer"><span><b>${esc(m.name)}</b><span class="fine">${esc([fmtDisk(m.bytes), m.params_b ? `${m.params_b}B` : "", m.arch].filter(Boolean).join(" · "))}</span></span><button type="button" class="btn small" data-dlg-copy="${esc(m.key)}">Copy here</button></div>`).join("")
      : "");
    $$("[data-dlg-copy]", box).forEach((btn) => btn.addEventListener("click", async () => {
      try {
        await api("POST", "/api/cable/copy", { peer: peer.id, key: btn.dataset.dlgCopy });
        box.remove();
        toast("Copying it over the cable: Cable pairs shows how far it is.");
        loadCable();
      } catch (e) { toast(e.message, true); }
    }));
  } catch (e) {
    setHTML($('[data-dlg="copy"]', box), `<p class="fine">Couldn't look at ${esc(peer.name)}'s models: ${esc(e.message)}</p>`);
  }
}

async function cableAction(t) {
  try {
    switch (t.dataset.cab) {
      case "refresh": cab.view = await api("GET", "/api/cable?fresh=1"); renderCable(); break;
      case "setup": await openPairSetup(t.dataset.peer); break;
      case "stop": await api("POST", "/api/cable/stop"); break;
      case "dismiss": await api("POST", "/api/cable/dismiss", { id: Number(t.dataset.id) }); await loadCable(); break;
      case "get-programs": await api("POST", "/api/cable/get-programs", { peer: t.dataset.peer }); await loadCable(); break;
      case "get-llama": await api("POST", "/api/cable/get-llama"); await loadCable(); break;
      case "remove":
        if (!confirm(`Take ${t.dataset.label} off Cable pairs? It stops if it's running. The model itself stays where it is.`)) return;
        await api("DELETE", `/api/cable/pairs/${encodeURIComponent(t.dataset.id)}`);
        await loadCable();
        break;
      case "programs": {
        const r = await api("POST", "/api/pick-folder", { for: "llama" });
        if (r.path) { cab.view = await api("POST", "/api/cable/programs", { folder: r.path }); renderCable(); }
        break;
      }
    }
  } catch (e) { toast(e.message, true); }
}

document.addEventListener("change", async (e) => {
  const lend = e.target.closest && e.target.closest("[data-cab-lend]");
  if (lend) {
    try { cab.view = await api("POST", "/api/cable/lend", { on: lend.checked }); renderCable(); }
    catch (err) { lend.checked = !lend.checked; toast(err.message, true); }
    return;
  }
  const opt = e.target.closest && e.target.closest("[data-cab-pair]");
  if (opt) {
    try { await api("PATCH", `/api/cable/pairs/${encodeURIComponent(opt.dataset.id)}`, { [opt.dataset.cabPair]: opt.checked }); await loadCable(); }
    catch (err) { opt.checked = !opt.checked; toast(err.message, true); }
  }
});

// ---------- the Network page: two computers working as one ----------

// A pair is drawn as one while its cable joins the two (either end sees the other on it) or its
// model runs, and for 5 minutes after the cable was last seen, so a cable that's only moved
// doesn't make the rack jump; after that the two show as any other computers (the user's ask,
// Dec 21 2026: FX1 and FX2 showed as one all evening with no cable between them).
const PAIR_GRACE_MS = 5 * 60 * 1000;
const pairSeen = (() => {
  try { return JSON.parse(localStorage.getItem("chimera.cable.seen") || "{}") || {}; } catch { return {}; }
})();
let pairSeenKept = 0;

function cabledNow(a, b) {
  const sees = (x, y) => (x.cable || []).some((l) => (l.peers || []).some((p) => p.id === y.id));
  return sees(a, b) || sees(b, a);
}

function pairJoined(host, helper, p, now) {
  const key = host.id + ">" + helper.id;
  if (cabledNow(host, helper) || ["ready", "starting", "stopping"].includes(p.state)) {
    pairSeen[key] = now;
    if (Math.abs(now - pairSeenKept) > 15000) { // kept across a reload, a few times a minute at most
      pairSeenKept = now;
      try { localStorage.setItem("chimera.cable.seen", JSON.stringify(pairSeen)); } catch { /* no storage here */ }
    }
    return true;
  }
  return pairSeen[key] > 0 && now - pairSeen[key] < PAIR_GRACE_MS;
}

// The pairs among the network's computers: a computer hosting a pair, and the computer at the
// other end of its cable holding its layers. Of a host's pairs with one helper, the one at work.
function pairGroups(devices, now = Date.now()) {
  const byId = new Map(devices.map((d) => [d.id, d])), used = new Set(), groups = [];
  const rank = (p) => ({ ready: 0, starting: 1, stopping: 2, error: 3 }[p.state] ?? 4);
  for (const d of devices) {
    if (!d.online || used.has(d.id)) continue;
    const hosted = (d.pairs || []).filter((p) => p.role === "host" && byId.has(p.peer) && byId.get(p.peer).online && !used.has(p.peer)
      && pairJoined(d, byId.get(p.peer), p, now));
    if (!hosted.length) continue;
    hosted.sort((a, b) => rank(a) - rank(b));
    const p = hosted[0];
    used.add(d.id);
    used.add(p.peer);
    groups.push({ host: d, helper: byId.get(p.peer), pair: p, more: hosted.length - 1 });
  }
  return { groups, used };
}

// A pair's computer, as pixels.css draws it: its screen fills with their work while they work as one, slower
// while they join up, and is dark at rest. cable.css runs the cable (.wire) from one down to the other.
const tetherHTML = (d, p) => `<span class="px tether ${deviceIcon(d)}${p.state === "ready" ? " on" : p.state === "starting" ? " on joining" : ""}"></span><span class="wire"><i></i><i></i></span>`;
function pairGroupHTML(g) {
  const p = g.pair, w = pairStateWords(p, g.host.name, g.helper.name);
  const working = p.state === "ready" || p.state === "starting";
  const head = working ? "Working as one" : "Joined by a cable";
  const share = p.share || 0;
  const lent = p.lent ? `<span class="pair-lent">Shared with the network${p.state === "ready" ? "" : " when it runs"}</span>` : "";
  return `<div class="pairing s-${esc(p.state || "stopped")}">
    <div class="pair-band">
      <span class="px cable" role="img" aria-label="${esc(g.host.name)} and ${esc(g.helper.name)}, joined by a cable"></span>
      <span class="pair-what"><b>${head}</b><span class="pair-model" title="${esc(p.model)}">${esc(p.model)}${g.more ? ` <em>+${g.more} more</em>` : ""}</span></span>
      ${splitBarHTML(g.host.name, g.helper.name, 100 - share, share, 0)}
      <span class="pair-state ${w.cls}"><span class="pair-now"><span class="chi-led" data-state="${w.led}"></span><span>${esc(w.text)}</span></span>${lent}</span>
    </div>
    <div class="pair-units">${unitHTML(g.host, tetherHTML(g.host, p))}${unitHTML(g.helper, tetherHTML(g.helper, p))}</div>
  </div>`;
}

// The rack in its order, each pair's two computers drawn together where the first of them is.
function rackWithPairs(ordered, now = Date.now()) {
  const { groups, used } = pairGroups(ordered, now);
  const at = new Map();
  for (const g of groups) at.set(g.host.id, g).set(g.helper.id, g);
  const done = new Set();
  let html = "";
  for (const d of ordered) {
    if (!used.has(d.id)) { html += unitHTML(d); continue; }
    const g = at.get(d.id);
    if (done.has(g)) continue;
    done.add(g);
    html += pairGroupHTML(g);
  }
  return html;
}

// A computer's cable, beside its name: the computers at the other end (one in a pair says so
// on the pair's band instead).
function cableTag(d) {
  const peers = [];
  for (const l of d.cable || []) for (const p of l.peers || []) if (!peers.includes(p.name)) peers.push(p.name);
  if (!peers.length || (d.pairs || []).length) return "";
  return `<span class="cable-tag" title="Joined by a Thunderbolt cable">${CAB_PLUG}Cabled to ${esc(peers.join(", "))}</span>`;
}
