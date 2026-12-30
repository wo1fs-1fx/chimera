// The tabs over a page's preview, and over a 3D model in a chat (page_tools.go): Effects, the looks of /fx with their
// sliders, and C3D assets, every 3D model in the scene with its size and a way into Chimera3D. Each opens a panel right
// over or under the picture, which stays in view and changes as one moves a slider: a script of Chimera's in the page does
// it there (page_tools.js), without a model. What's set is kept in the page: in the reply it's from, as Edit does, or in its
// file in the chat's folder. "As it is" and 100% take it out again.
"use strict";

const pageTools = new WeakMap(); // by .preview or .model3d: what its page told, and what's set by hand
const SIZE_SPAN = 4; // a thing can be made four times as large here, or a quarter
const FX_GROUPS = [["Light and colour", "exposure contrast saturation warmth tint fade tone shadows highlights"], ["Lens", "glow soft fringe vignette grain"],
  ["Pixels and print", "pixels dither palette pattern halftone print dotSize outline outlineColor bands"], ["Letters", "letters letterSize letterEdges signs letterColor ground"], ["Old screens", "scanlines curve tape"]];
const FX_COLOURS = { shadows: "Dark parts", highlights: "Light parts", outlineColor: "Line colour", letterColor: "Letter colour", ground: "Background" };
const FX_GOES_WITH = { shadows: "tone", highlights: "tone", palette: "dither", pattern: "dither", pixels: "dither", dotSize: "print halftone", outlineColor: "outline", letterSize: "letters", letterEdges: "letters", signs: "letters", letterColor: "letters", ground: "letters" };
const FX_LISTS = { palette: "Colours", pattern: "Pattern", signs: "Signs" };
const FX_CALLED = { own: "The picture's", "1bit": "1-bit", gameboy: "Game Boy", "green-crt": "Green screen", "noir-red": "Noir and red", thermal: "Heat", cga: "CGA", pico8: "PICO-8", binary: "0 and 1" };
const FX_PLAIN = { palette: "own", pattern: "bayer", signs: "classic", letterColor: "own", ground: "#0b0d10", shadows: "#16233c", highlights: "#ffe2b0", outlineColor: "#14161a", dotSize: 6, letterSize: 12, letterEdges: .6 }; // where they stand before anything is set (fx.js), the rest at 0

const toolFrame = (host) => host._frame || $("iframe", host);
const toolHost = (src) => $$(".preview").find((p) => { const f = $("iframe", p); return f && f.contentWindow === src; }) || $$(".model3d").find((b) => b._frame && b._frame.contentWindow === src);
function toolsOf(host) {
  if (!pageTools.has(host)) pageTools.set(host, { canvas: false, things: new Map(), sizes: {}, fx: null, look: "", set: {}, pics: {}, asked: new Set(), open: "", did: {} });
  return pageTools.get(host);
}
const toolSay = (host, m) => { const f = toolFrame(host); try { f.contentWindow.postMessage({ type: "chimera-do", ...m }, "*"); } catch { /* not loaded yet */ } };
const setRange = (r, v) => { setProp(r, "value", String(v)); if (window.rangeFill) rangeFill(r); }; // (webkit.js)
const thingName = (s) => { const w = s.replace(/[-_]+/g, " ").trim() || s; return w[0].toUpperCase() + w.slice(1); };

// ---------- what the page tells ----------
window.addEventListener("message", (e) => {
  const m = e.data;
  if (!m || m.type !== "chimera-tools") return;
  const host = toolHost(e.source);
  if (!host) return;
  const st = toolsOf(host);
  if (m.wrong) { toolNote(host, "The page couldn't do that.", true); return; }
  if (m.picture) {
    if (/^data:image\/png;base64,[\w+/=]+$/.test(m.picture.url || "")) { st.pics[String(m.picture.name)] = m.picture.url; for (const i of $$(".pt-thing img", host)) if (st.pics[i.dataset.of]) setProp(i, "src", st.pics[i.dataset.of]); }
    return;
  }
  const again = st.page !== m.id, f = m.fx && m.fx.numbers ? m.fx : null; // it's loaded, or loaded again
  const told = { look: "", set: {}, sizes: Object.fromEntries(Object.entries(m.sizes || {}).filter(([, k]) => +k > 0)) };
  if (f && f.values && f.base) { told.look = f.look || ""; for (const k in f.values) if (f.values[k] !== f.base[k] && /^(number|string)$/.test(typeof f.values[k])) told.set[k] = f.values[k]; }
  // Loaded again, a reply's page may be the one from before the last change, and a 3D model has nothing of its own: what's set
  // here counts, and the page hears it. A page in the folder is as its file says now, but for what isn't kept yet.
  const ours = again && st.page && !host.closest(".pagefile"), look = ours || (again && st.did.look), sizes = ours || !!st.did.sizes || !!st.moving;
  if (again) { st.page = m.id; st.pics = {}; st.asked.clear(); st.things.clear(); st.fx = null; }
  if (f) st.fx = f;
  if (!look && (f || again)) Object.assign(st, { look: told.look, set: told.set });
  if (!sizes) st.sizes = told.sizes;
  st.told = performance.now();
  st.canvas = !!m.canvas;
  for (const t of (Array.isArray(m.things) ? m.things : []).slice(0, 200)) {
    const name = String(t.name).slice(0, 120);
    st.things.set(name, { name, file: String(t.file || ""), n: +t.n || 0, big: +t.big || 0 });
  }
  drawTools(host);
  askPictures(host);
  if (!again) return;
  const same = (x, y) => { const s = (o) => JSON.stringify(Object.entries(o).sort()); return s(x) === s(y); };
  if (look && !same({ look: told.look, ...told.set }, { look: st.look, ...st.set })) sendEffects(host, { look: st.look || "none", ...st.set }, true);
  else if (st.open === "fx") sendEffects(host, {}, true);
  if (sizes && !same(told.sizes, st.sizes)) toolSay(host, { sizes: { ...Object.fromEntries(Object.keys(told.sizes).map((n) => [n, 1])), ...st.sizes } });
});
// A page has saved something, in the stand-in it has for the browser's storage (page_storage.js). How long that lasts is said
// under each page that does so, once: whoever uses the third version of a list doesn't look under the first. Below its frame, so
// that the page neither moves nor changes its size under the mouse of whoever is using it. (In a tab of its own the page says it.)
window.addEventListener("message", (e) => {
  if (!e.data || e.data.type !== "chimera-keeps") return;
  const host = toolHost(e.source);
  if (host && host.closest("#messages") && !(host.nextElementSibling && host.nextElementSibling.matches(".preview-keeps"))) host.insertAdjacentHTML("afterend", '<div class="fine preview-keeps">What this page saves is gone once it\'s loaded again here. Opened as a file in a browser, it keeps it.</div>');
});
function askPictures(host) { // of what's in the list and has none yet
  const st = toolsOf(host), lack = st.open === "c3d" ? [...st.things.keys()].filter((n) => !st.asked.has(n)) : [];
  if (!lack.length) return;
  lack.forEach((n) => st.asked.add(n));
  toolSay(host, { pictures: lack });
}
// A page that's loaded tells so itself. One without the script (a link was followed) tells nothing, and has no tabs.
document.addEventListener("load", (e) => {
  const host = e.target.tagName === "IFRAME" && e.target.closest(".preview, .model3d"), st = host && pageTools.get(host), at = performance.now();
  if (!st) return;
  clearTimeout(st.gone);
  st.gone = setTimeout(() => { if (st.told < at) { Object.assign(st, { canvas: false, open: "", look: "" }); st.things.clear(); drawTools(host); } }, 2500);
}, true);

// ---------- the tabs ----------
function drawTools(host) {
  const st = toolsOf(host), bar = $(".preview-bar, figcaption", host);
  if (!bar) return;
  let tabs = $(".pt-tabs", bar);
  const want = { fx: st.canvas || !!st.look, c3d: st.things.size > 0 };
  if (!tabs) {
    if (!want.fx && !want.c3d) return;
    tabs = document.createElement("span");
    tabs.className = "pt-tabs";
    tabs.innerHTML = `<button type="button" class="pt-tab" data-pt="fx" aria-expanded="false" title="Looks for this picture: film, ASCII, dither, old screens and more"><span>Effects</span><i class="fold"></i></button><button type="button" class="pt-tab c3d" data-pt="c3d" aria-expanded="false" title="The 3D models in this scene: make them larger or smaller, or edit them in Chimera3D"><span>C3D assets</span><i class="fold"></i></button>`;
    if (host.matches(".model3d")) $(".grow", bar).after(tabs); else bar.prepend(tabs);
  }
  for (const b of $$(".pt-tab", tabs)) {
    const k = b.dataset.pt;
    setProp(b, "hidden", !want[k]);
    setAttr(b, "aria-expanded", st.open === k);
    b.classList.toggle("set", k === "fx" ? !!st.look || Object.keys(st.set).length > 0 : Object.keys(st.sizes).length > 0);
  }
  let panel = $(":scope > .pt-panel", host);
  if (!want[st.open]) { if (panel) panel.remove(); return; } // (still open once there is something again: a page's models come after it)
  if (panel && panel.dataset.of !== st.open) { panel.remove(); panel = null; }
  if (!panel) {
    panel = document.createElement("div");
    panel.className = `pt-panel ${st.open}`;
    panel.dataset.of = st.open;
    bar.after(panel);
  }
  if (st.open === "fx") drawEffects(host, st, panel); else drawThings(host, st, panel);
}
let effectsCode = null; // the skill's files, fetched once a page needs them
async function openTools(host, which) {
  const st = toolsOf(host);
  st.open = st.open === which ? "" : which;
  drawTools(host);
  if (st.open === "c3d") { toolSay(host, { ask: true }); askPictures(host); }
  if (st.open === "fx") await sendEffects(host, {}, true);
}
async function sendEffects(host, set, ask) {
  const st = toolsOf(host);
  if (st.coded === st.page) { toolSay(host, { fx: { set }, ask }); return; }
  try { effectsCode ||= (await api("GET", "/api/effects")).code; } catch (e) { toolNote(host, e.message, true); return; }
  st.coded = st.page;
  toolSay(host, { fx: { code: effectsCode, set }, ask });
}
function toolNote(host, words, bad = false) {
  const n = $(".pt-note", host);
  if (!n) { if (bad) toast(words, true); return; }
  setText(n, words);
  n.classList.toggle("bad", bad);
}

// ---------- effects ----------
const fxShows = (k, v) => (/^(pixels|dotSize|letterSize)$/.test(k) ? `${Math.round(v)} px` : k === "bands" ? String(Math.round(v)) : k === "exposure" ? (v > 0 ? "+" : "") + (Math.round(v * 100) / 100) : `${Math.round(v * 100)}%`);
const fxStep = (k, lo, hi) => (/^(pixels|dotSize|letterSize|bands)$/.test(k) ? 1 : (hi - lo) / 100);
function fxField(f, k, v) {
  const id = `data-fx="${esc(k)}"`;
  if (FX_LISTS[k]) {
    const all = { palette: f.palettes, pattern: ["bayer", "fine", "noise", "lines"], signs: f.signs }[k] || [], says = (o) => FX_CALLED[o] || o.slice(0, 1).toUpperCase() + o.slice(1).replace(/-/g, " ");
    return `<label class="pt-num"><span>${FX_LISTS[k]}</span><select ${id}>${(all.includes(v) ? all : [v, ...all]).map((o) => `<option value="${esc(o)}"${o === v ? " selected" : ""}>${esc(says(String(o)))}</option>`).join("")}</select></label>`;
  }
  if (FX_COLOURS[k]) return `<label class="pt-num pt-colour"><span>${FX_COLOURS[k]}</span><input type="color" ${id} value="${/^#[0-9a-f]{6}$/i.test(v) ? v : "#ffffff"}">${k === "letterColor" ? `<button type="button" class="link small" data-pt="own"${v === "own" ? " hidden" : ""}>the picture's</button>` : ""}</label>`;
  const n = f.numbers[k];
  if (!n) return "";
  return `<label class="pt-num"><span>${esc(n[0])}</span><input type="range" ${id} min="${+n[1]}" max="${+n[2]}" step="${fxStep(k, +n[1], +n[2])}" value="${+v || 0}"><output>${fxShows(k, +v || 0)}</output></label>`;
}
function drawEffects(host, st, panel) {
  const f = st.fx;
  if (!f) { if (!panel.firstChild) panel.innerHTML = `<p class="fine">Fetching the effects…</p>`; return; }
  const v = f.values || {}, on = !!f.values && (!!st.look || Object.keys(st.set).length > 0), sig = JSON.stringify([f.looks, st.look, on]);
  if (panel.dataset.sig === sig || (st.busy && panel.contains(st.busy))) { fillEffects(st, panel); return; } // not under the finger
  const all = $(".pt-groups", panel), open = !!all && !all.hidden, base = f.base || {};
  panel.dataset.sig = sig;
  // the numbers this look is made of, and the few that go with them
  const main = on ? ["strength", ...FX_GROUPS.flatMap(([, ks]) => ks.split(" ")).filter((k) => (FX_GOES_WITH[k] ? FX_GOES_WITH[k].split(" ").some((w) => base[w] || v[w]) : base[k] || (k in st.set && v[k])))] : [];
  const chip = (name, words, is) => `<button type="button" class="pt-look" data-look="${esc(name)}" aria-pressed="${is}">${esc(words)}</button>`;
  const own = on && !st.look;
  panel.innerHTML = `<div class="pt-looks">${chip("none", "As it is", !on)}${own ? chip("", "Your own", true) : ""}${f.looks.map((n) => chip(n, n, n === st.look)).join("")}</div>
    ${main.length ? `<div class="pt-nums">${main.map((k) => fxField(f, k, v[k])).join("")}</div>` : ""}
    <div class="pt-foot"><button type="button" class="pt-more" data-pt="all" aria-expanded="${open}"><i class="fold"></i><span>All settings</span></button><span class="pt-note fine"></span><span class="grow"></span><button type="button" class="link small" data-pt="reset"${Object.keys(st.set).length ? "" : " hidden"}>${st.look ? "Reset this look" : "Reset"}</button></div>
    <div class="pt-groups"${open ? "" : " hidden"}>${FX_GROUPS.map(([t, ks]) => `<div><b>${t}</b>${ks.split(" ").map((k) => fxField(f, k, v[k] ?? FX_PLAIN[k] ?? 0)).join("")}</div>`).join("")}</div>`;
  if (window.rangeFill) $$('input[type="range"]', panel).forEach(rangeFill);
}
function fillEffects(st, panel) { // the same look: only what its sliders say
  const v = st.fx.values || {};
  for (const el of $$("[data-fx]", panel)) { const k = el.dataset.fx; if (k in v && el !== document.activeElement) showNumber(el, v[k]); }
  setProp($('[data-pt="reset"]', panel), "hidden", !Object.keys(st.set).length);
}
function showNumber(el, v) {
  if (el.type === "color") { if (/^#[0-9a-f]{6}$/i.test(v)) setProp(el, "value", v); const b = $('[data-pt="own"]', el.parentElement); if (b) setProp(b, "hidden", v === "own"); return; }
  if (el.type === "range") setRange(el, v); else setProp(el, "value", String(v));
  const o = el.nextElementSibling;
  if (o && o.tagName === "OUTPUT") setText(o, fxShows(el.dataset.fx, +v));
}
function pickLook(host, name) {
  const st = toolsOf(host);
  if (!name) return;
  Object.assign(st, { look: name === "none" ? "" : name, set: {} });
  st.did.look = true;
  sendEffects(host, { look: name }, true);
  keepSoon(host);
}
function setEffect(host, el, value) {
  const st = toolsOf(host), k = el.dataset.fx, f = st.fx;
  if (!f) return;
  const v = value !== undefined ? value : el.type === "range" ? +el.value : el.value;
  st.set[k] = v; st.did.look = true;
  const first = !f.values, set = { [k]: v };
  if (k === "palette" && !(f.values && f.values.dither)) set.dither = st.set.dither = 1; // colours alone would show nothing
  if (k === "signs" && !(f.values && f.values.letters)) set.letters = st.set.letters = 1;
  if (f.values) Object.assign(f.values, set);
  for (const t of $$(`[data-fx="${k}"]`, host)) if (t !== el || value !== undefined) showNumber(t, v); else { const o = t.nextElementSibling; if (o && o.tagName === "OUTPUT") setText(o, fxShows(k, +v)); }
  sendEffects(host, set, first);
  setProp($('[data-pt="reset"]', host), "hidden", false);
}

// ---------- C3D assets ----------
const sizeAt = (v) => { const k = Math.abs(v) < 4 ? 1 : SIZE_SPAN ** (v / 100); return Math.round(k * (k < 2 ? 100 : 20)) / (k < 2 ? 100 : 20); };
const placeOf = (k) => Math.max(-100, Math.min(100, Math.round(100 * Math.log(k) / Math.log(SIZE_SPAN))));
function drawThings(host, st, panel) {
  if (!panel.firstChild) panel.innerHTML = `<div class="pt-things"></div><div class="pt-foot"><span class="fine">${plural(st.things.size, "3D model")}. A slider changes every copy.</span><span class="pt-note fine"></span><span class="grow"></span><button type="button" class="link small" data-pt="made" hidden>All as they were</button></div>`;
  const list = $(".pt-things", panel), all = [...st.things.values()].sort((a, b) => b.big - a.big || a.name.localeCompare(b.name));
  const sid = toolChat(host), page = (host.closest(".pagefile") || { dataset: {} }).dataset.pagePath || "";
  for (const [i, t] of all.entries()) {
    let c = $$(".pt-thing", list).find((x) => x.dataset.thing === t.name);
    if (!c) {
      c = document.createElement("div");
      c.className = "pt-thing";
      c.dataset.thing = t.name;
      const path = thingPath(page, t.file), edit = sid && path && edit3dShown();
      c.innerHTML = `<button type="button" class="pt-pic" data-pt="point" title="Show which one it is in the scene"><img alt="" data-of="${esc(t.name)}">${chi("model")}</button>
        <div class="pt-what"><b title="${esc(t.name)}">${esc(thingName(t.name))}</b><span class="pt-n"></span>${edit ? `<button type="button" class="link small" data-pt="edit" data-path="${esc(path)}" title="Edit it by hand in Chimera3D: saving puts it into this scene">Edit</button>` : ""}</div>
        <label class="pt-size"><input type="range" min="-100" max="100" step="1" data-size="${esc(t.name)}" aria-label="Size of ${esc(thingName(t.name))}"><button type="button" data-pt="one" title="Back to 100%"></button></label>`;
    }
    if (list.children[i] !== c && !st.moving) list.insertBefore(c, list.children[i] || null); // the biggest first
    const k = +st.sizes[t.name] || 1, r = $("input", c);
    if (st.pics[t.name]) setProp($("img", c), "src", st.pics[t.name]);
    setText($(".pt-n", c), t.n === 1 ? "" : `× ${t.n}`);
    setAttr($(".pt-n", c), "title", t.n ? `${t.n} in the scene` : "Not in the scene now");
    if (r !== st.moving) setRange(r, placeOf(k));
    setText($('[data-pt="one"]', c), `${Math.round(k * 100)}%`);
    c.classList.toggle("set", k !== 1);
  }
  setProp($('[data-pt="made"]', panel), "hidden", !Object.keys(st.sizes).length);
}
const thingPath = (page, file) => { // its place in the chat's folder, as the page asks for it
  if (/^[a-z][a-z0-9+.-]*:|^\//i.test(file)) return "";
  const at = page.split("/").slice(0, -1);
  let f = file.split(/[?#]/)[0];
  try { f = decodeURIComponent(f); } catch { /* as it's written */ }
  for (const p of f.split("/")) if (p === "..") at.pop(); else if (p && p !== ".") at.push(p);
  return at.join("/");
};
function setSize(host, name, k) {
  const st = toolsOf(host);
  if (k === 1) delete st.sizes[name]; else st.sizes[name] = k;
  st.did.sizes = true;
  toolSay(host, { sizes: { [name]: k } });
  drawTools(host);
}

// ---------- kept in the page ----------
const toolChat = (host) => { const m = host.closest(".msg"); return (m && m._m && m._m._session) || chat.current || ""; };
function keepSoon(host) {
  const st = toolsOf(host);
  if (host.matches(".model3d")) return; // a model by itself has no page: it's for looking
  clearTimeout(st.later);
  st.later = setTimeout(() => toolsKept(host), 600);
}
/** What was set there last is kept now, not in a moment. */
async function toolsKept(host) {
  const st = pageTools.get(host);
  if (!st) return;
  if (st.later) { clearTimeout(st.later); st.later = 0; st.saving = (st.saving || Promise.resolve()).then(() => keepTools(host, st)); }
  await st.saving;
}
async function keepTools(host, st) {
  const block = host.closest(".code, .pagefile"), msg = block && block.closest(".msg"), sid = toolChat(host), did = st.did;
  if (!block || !sid || !block.isConnected || !(did.look || did.sizes)) return;
  st.did = {};
  const change = { look: did.look ? (st.look || Object.keys(st.set).length ? { look: st.look || "none", ...st.set } : {}) : null, sizes: did.sizes ? st.sizes : null };
  try {
    if (st.fx && st.fx.clash && did.look && change.look.look) throw new Error("This page calls something of its own \"fx\", so the look shows here and can't be kept in it.");
    if (block.dataset.pagePath) await api("POST", `/api/sessions/${sid}/page-change`, { path: block.dataset.pagePath, ...change });
    else {
      const n = Number(block.dataset.code), m = await savedReply(msg), span = blockIn(m.content, n);
      if (!span || span.code !== codeText(block)) throw new Error("This reply has changed since: open the chat again to keep it.");
      const r = await api("POST", `/api/sessions/${sid}/page-change`, { html: span.code, ...change });
      if (r.changed) {
        const { idx } = replyAt(msg), to = await api("PUT", `/api/sessions/${sid}/messages/${idx}/content`, { before: m.content, content: withCodeBlock(m.content, n, r.html) });
        renewBlock(msg, block, to);
        railSoon();
      }
      await renewPreview(host, block);
    }
    toolNote(host, "Kept in the page.");
  } catch (e) {
    st.did = { ...did, ...st.did };
    toolNote(host, `Shown here, not kept: ${e.message}`, true);
  }
}
// The reply's code as it is now, with the picture under it left standing.
function renewBlock(msg, block, r) {
  const m = msg._m, n = Number(block.dataset.code), codes = (s) => messageParts(s).filter(isCodePart);
  m.content = r.content;
  m.as_written = r.as_written || "";
  const p = codes(m.content)[n], was = m.as_written ? codes(m.as_written)[n] : null, holder = document.createElement("div");
  if (!p) return;
  holder.innerHTML = codeBlock(p.code, p.lang, n, p.closed, { edit: true, held: afterWeb(msg, m) }, was ? was.code : undefined);
  const fresh = holder.firstElementChild;
  for (const part of [".code-head", "pre"]) $(`:scope > ${part}`, block).replaceWith($(`:scope > ${part}`, fresh));
  const more = $(":scope > .code-more", fresh), old = $(":scope > .code-more", block);
  if (more && old && block.classList.contains("open")) more.textContent = "Show less";
  if (old) old.remove();
  if (more) $(":scope > pre", block).after(more);
  block.classList.toggle("long", fresh.classList.contains("long"));
  $$(":scope > .code-head .code-tab", block).forEach((b) => b.classList.toggle("on", (b.dataset.codeAct === "preview") === block.classList.contains("previewing")));
  msg._drawn = drawnKey(m);
  setSaveFiles($(".msg-tools", msg), m.content);
}
// Reload, and the page in a window of its own, show it as it is now.
async function renewPreview(host, block) {
  const a = $(".preview-bar a.btn", host);
  const r = await api("POST", "/api/preview", { session_id: toolChat(host), html: bundledPage(block).html, instead: a ? new URL(a.href).pathname : "" });
  const f = $("iframe", host); // the one that's there now: Reload brings a new one
  if (f) f._next = inChat(r.url);
  if (a) a.href = r.url;
}
// A page that's taken along alone has its effects in it: their files lie beside it only in the chat's folder.
async function withEffects(html) {
  const files = /<script\b[^>]*\bsrc\s*=\s*["'](?:\.\/)?(looks|fx)\.js["'][^>]*>\s*<\/script\s*>/gi;
  if (!files.test(html)) return html;
  try { effectsCode ||= (await api("GET", "/api/effects")).code; } catch { return html; }
  return html.replace(files, (_, name) => `<script>\n${effectsCode[name === "looks" ? 0 : 1].replace(/<\/script/gi, "<\\/script")}\n</script>`);
}

// ---------- by hand ----------
document.addEventListener("click", (e) => {
  const t = e.target.closest(".pt-tab, .pt-look, .pt-panel [data-pt]"), host = t && t.closest(".preview, .model3d");
  if (!host) return;
  if (t.matches(".pt-tab")) { openTools(host, t.dataset.pt); return; }
  if (t.matches(".pt-look")) { pickLook(host, t.dataset.look); return; }
  const st = toolsOf(host), card = t.closest(".pt-thing"), name = card && card.dataset.thing;
  switch (t.dataset.pt) {
    case "point": toolSay(host, { point: name }); break;
    case "edit": openEdit3D({ chat: toolChat(host), path: t.dataset.path }); break;
    case "one": e.preventDefault(); setSize(host, name, 1); keepSoon(host); break;
    case "made": for (const n of Object.keys(st.sizes)) setSize(host, n, 1); keepSoon(host); break;
    case "reset": pickLook(host, st.look || "none"); break;
    case "all": { const g = $(".pt-groups", host); g.hidden = !g.hidden; setAttr(t, "aria-expanded", !g.hidden); break; }
    case "own": e.preventDefault(); setEffect(host, $("input", t.parentElement), "own"); keepSoon(host); break;
  }
});
document.addEventListener("input", (e) => {
  const t = e.target, host = t.closest && t.closest(".pt-panel") && t.closest(".preview, .model3d");
  if (!host) return;
  if (t.dataset.fx) { toolsOf(host).busy = t; setEffect(host, t); }
  else if (t.dataset.size) { toolsOf(host).moving = t; setSize(host, t.dataset.size, sizeAt(+t.value)); }
});
document.addEventListener("change", (e) => {
  const t = e.target, host = t.closest && t.closest(".pt-panel") && t.closest(".preview, .model3d");
  if (!host) return;
  const st = toolsOf(host);
  if (t.dataset.size) { st.moving = null; setRange(t, placeOf(+st.sizes[t.dataset.size] || 1)); }
  if (t.dataset.fx) { st.busy = null; drawTools(host); }
  keepSoon(host);
});
