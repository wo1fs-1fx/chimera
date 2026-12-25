// big-models.js: models bigger than the computer's memory, which InferSSD runs from the drive (bigmodels.go): their
// cards at the end of Models → Browse, a row for each one here or on its way under On this computer, the question
// where one should go, Remove, and the form for a model file the person has or a model's page on Hugging Face. Loaded
// after app.js, whose helpers it uses (S, api, esc, setHTML, toast, fitOf and the rest); renderModels and renderOwned
// draw it with the page.

const bigSeen = {}; // id → the state last seen, to say when a download has ended
const bigAt = new Set(); // ids a click is being answered for
let bigLook = null; // the page on Hugging Face somebody looked at last: {card, page, build, builds}
let bigPicking = ""; // the build of it that's being looked at now

const bigRows = () => (S && S.big_rows) || [];
const bigRow = (id) => bigRows().find((r) => r.id === id);
const bigGB = (n) => { // a tenth of a GB shows a download moving
  const v = Number(n || 0) / 1e9;
  return v >= 100 ? `${Math.round(v)} GB` : v >= 1 ? `${v.toFixed(1)} GB` : `${Math.max(1, Math.round(v * 1000))} MB`;
};
const bigRate = (v) => (v >= 1e9 ? `${(v / 1e9).toFixed(1)} GB/s` : v >= 1e7 ? `${Math.round(v / 1e6)} MB/s` : v >= 1e6 ? `${(v / 1e6).toFixed(1)} MB/s` : `${Math.max(1, Math.round(v / 1e3))} KB/s`);
const bigOS = () => ((S && S.device && S.device.info) || {}).os || "";
const bigMac = () => bigOS() === "macOS";
const bigWhere = (r) => r.drive || "this computer's drive";
const bigComing = (r) => ["waiting", "drive", "getting", "checking", "readying"].includes(r.state);

// How long it still takes, as roughly as anyone can know it.
function bigLeft(secs) {
  const min = Math.round(secs / 60), h = secs / 3600;
  if (min < 2) return "a minute";
  if (min < 60) return `${min} min`;
  const tens = Math.round(min / 10) * 10;
  if (h < 10) return tens % 60 ? `${Math.floor(tens / 60)} h ${tens % 60} min` : `${tens / 60} h`;
  return h < 48 ? `${Math.round(h)} h` : `${Math.round(h / 24)} days`;
}

// The line on one that's on its way, or that was stopped or couldn't go on.
function bigLine(r) {
  const of = `${bigGB(r.done)} of ${bigGB(r.bytes)}`;
  switch (r.state) {
    case "waiting": return r.after ? `Starts when ${esc(r.after)} is done.` : "Starting…";
    case "getting":
      if (r.say) return `${r.done > 0 ? `${of}. ` : ""}${esc(r.say)}`;
      if (r.rate > 0) return `${of} at ${bigRate(r.rate)}, about ${bigLeft(r.left)} to go`;
      return r.done > 0 ? of : "Starting…";
    case "checking": return `Checking what came: ${bigGB(r.done)} of ${bigGB(r.of)}`;
    case "stopped":
      if (r.done >= r.bytes) return "Stopped before it was checked. Go on does that.";
      return r.done > 0 ? `Stopped at ${of}. Go on picks it up from there.` : "Stopped before anything came.";
    case "failed": return `<span class="err">${esc(r.say)}</span>`;
  }
  return esc(r.say || (r.state === "readying" ? "Getting it ready…" : ""));
}
function bigPct(r) {
  const all = r.state === "checking" ? r.of : r.bytes;
  return r.state === "readying" ? 100 : all > 0 ? Math.max(0, Math.min(100, Math.floor((100 * (r.done || 0)) / all))) : 0;
}
// A bar where there's something to show: not for one that only waits, nor for one that ended before it began.
const bigBar = (r) => (["getting", "checking", "readying"].includes(r.state) || (r.state !== "waiting" && bigPct(r) > 0) ? `<span class="pull-bar"><span></span></span>` : "");
// Why this computer can't run any of them, as a sentence.
function bigCant() {
  const why = ((S && S.big_models) || {}).why_not || "";
  if (!why) return "";
  return (why.startsWith("Needs ") ? `Not on this computer: n${why.slice(1)}` : why) + (/[.!?]$/.test(why) ? "" : ".");
}
const bigTip = () => `It goes on when ${bigMac() ? "your Mac" : "this computer"} is awake and Chimera is open.`;
const bigBtn = (act, id, words, quiet = true) => `<button type="button" class="btn small${quiet ? " quiet" : ""}${act === "remove" ? " remove" : ""}" data-big="${act}" data-big-id="${esc(id)}"${bigAt.has(id) ? " disabled" : ""}>${words}</button>`;

// What changes every second or so (how far a download is) is written into the cards and rows that are there, so that
// the buttons beside it stay the same ones and none is gone from under a click.
function bigPaint(box) {
  for (const el of $$("[data-big-of]", box || document)) {
    const r = bigRow(el.dataset.bigOf);
    if (!r) continue;
    const line = $(".big-line", el), text = $(".dl-text", el), bar = $(".pull-bar span", el), pct = bigPct(r);
    if (line) setHTML(line, bigLine(r));
    if (text) setText(text, r.state === "readying" ? "Nearly done" : `${pct}%`);
    if (bar) bar.style.width = `${pct}%`;
  }
}

// ---------- Models → Browse: the cards ----------
function renderBigModels() {
  const box = $("#bigs");
  if (!box) return;
  const cards = ((S && S.big_models) || {}).cards || [], why = bigCant();
  setProp($("#bigs-wrap"), "hidden", !cards.length);
  setProp($("#bigs-brings"), "hidden", !!why || bigOS() === "Linux"); // there it's the one the person installed
  setText($("#bigs-why"), why);
  setProp($("#bigs-why"), "hidden", !why);
  setHTML(box, cards.map((c) => bigCard(c, bigRows().find((r) => r.offer === c.id), !!why)).join(""));
  setProp($("#big-form"), "hidden", !!why);
  setProp($("#big-path"), "placeholder", `e.g. ${{ Windows: "D:\\Models\\a-model.gguf", Linux: "/home/you/models/a-model.gguf" }[bigOS()] || "/Volumes/Fast/Models/a-model.gguf"}`);
  bigPaint(box);
  renderBigLook();
  bigModelsEnded();
}
// The card of a model on a page they gave, under the form.
function renderBigLook() {
  const box = $("#big-look"), l = bigCant() ? null : bigLook, r = l && bigRow(l.card.id);
  setProp(box, "hidden", !l);
  setHTML(box, l ? bigCard(l.card, r, false, r && r.state !== "ready" ? "" : bigBuilds(l)) : "");
  bigPaint(box);
}
// Which of the page's builds: the one that does best here, until they pick another.
function bigBuilds(l) {
  if (l.builds.length < 2) return "";
  const at = bigPicking || l.build, tip = "Builds are the same model, packed smaller or bigger. Smaller ones write faster, bigger ones keep more of it.";
  return `<label class="sel big-builds" title="${tip}">Build <select data-big-build${bigPicking ? " disabled" : ""}>${l.builds.map((b) => `<option value="${esc(b.name)}"${b.name === at ? " selected" : ""}>${esc(b.name)}, ${gb(b.bytes / 1e9)}</option>`).join("")}</select></label>`;
}

function bigCard(c, r, cant, more) {
  const f = c.fit === "slow" ? { word: "Slow here", led: "amber" } : fitOf(c.fit);
  const speed = c.tok_s ? `about ${c.tok_s >= 9.95 ? Math.round(c.tok_s) : +c.tok_s.toFixed(1)} tokens/s here` : "";
  const small = c.fit === "slow" ? "fine for work you leave running" : speed;
  const coming = r && r.state !== "ready", dim = cant || (c.fit === "too_big" && !r && !c.here);
  let act = "";
  if (r && r.state === "ready") act = `<span class="have" title="It's in the model picker. Remove it under On this computer."><span class="led ice"></span>Installed</span>`;
  else if (c.here) act = `<span class="have" title="${c.here === "yours" ? `It's under On this computer, as ${esc(c.here_as)}.` : `It's set up on this computer already, in engines.json${c.here_as ? `: ${esc(c.here_as)}` : ""}.`}"><span class="led ice"></span>Here already</span>`;
  else if (cant) act = "";
  else if (coming && bigComing(r)) act = `${bigBar(r) ? `<span class="dl"><span class="dl-text"></span>${bigBar(r)}</span>` : ""}${bigBtn("stop", c.id, r.state === "readying" ? "Skip this" : "Stop")}`;
  else if (coming) act = `${bigBtn("on", c.id, "Go on", false)}${bigBtn("remove", c.id, "Remove")}`;
  else if (c.fit === "too_big") act = `<span class="fine">Too big here</span>`;
  else act = bigBtn("get", c.id, "Download", false);
  const note = c.licence_note ? `<p class="cmeta lic">${esc(c.licence_note)}</p>` : "";
  const line = coming && !cant ? `<p class="cmeta big-line"${bigComing(r) ? ` title="${esc(bigTip())}"` : ""}></p>` : "";
  return `<div class="cat big${dim ? " dim" : ""}"${coming ? ` data-big-of="${esc(r.id)}"` : ""}>
      <div class="cname"><b>${esc(c.name)}</b>${newMark(c)}<p>${esc(c.about)}</p>${releasedHTML({ released: c.released, license: c.licence })}${note}${more || ""}${line}</div>
      <div class="csize" title="What it takes on the drive">${gb(c.bytes / 1e9)}${c.eyes ? "<small>with its vision file</small>" : ""}</div>
      <div class="cfit">${cant ? "" : `<span class="led ${f.led}"></span>${esc(f.word)}${small ? `<small>${esc(small)}</small>` : ""}`}</div>
      <div class="cnet"><a href="https://huggingface.co/${esc(c.repo)}" target="_blank" rel="noopener" title="Its files on Hugging Face">${esc(c.repo)}</a></div>
      <div class="cact">${act}</div>
    </div>`;
}

// ---------- Models → On this computer ----------
// The row of an engine that's one of these ("" for the others: renderOwned draws those).
function bigOwned(e) {
  const r = bigRow(e.id);
  if (!r || !r.engine) return "";
  const at = /^\/Volumes\/([^/]+)\//.exec(e.model_path || ""); // where it's loaded from now: a copy may be on a faster drive
  const away = e.status === "missing";
  const bits = [away ? (r.away ? `On ${r.drive}, which isn't plugged in` : "Its file isn't where it was") : `${r.own ? "Your file, run from" : "Run from"} ${at ? at[1] : bigWhere(r)}`];
  if (!away) bits.push(e.status === "ready" && e.busy ? "writing" : e.status);
  if (e.context) bits.push(`${ctxWordK(e.context)} window`);
  if (e.sees) bits.push("sees pictures");
  if (e.lend) bits.push("shared with your network");
  let btn = "";
  if ((e.status === "ready" || e.status === "starting") && !e.external) btn = `<button type="button" class="btn small quiet" data-engine-stop="${esc(e.id)}">Stop</button> `;
  else if (e.status === "stopped" || e.status === "error") btn = `<button type="button" class="btn small quiet" data-engine-start="${esc(e.id)}">Start</button> `;
  return `<div class="own"><span class="led ${engineLED(e)}"></span><div class="own-main"><b>${esc(e.name)}</b><span class="sub">${esc(bits.join(" · "))}</span>${eyesSlot(`engine:${e.id}`)}</div><span class="own-size">${fmtGB(r.bytes)}</span><span class="own-act">${btn}${bigBtn("remove", r.id, "Remove")}</span></div>`;
}
// The rows of those that are no engine yet, or can't be one here.
function bigOwnedRest() {
  const led = { getting: "amber pulse", checking: "amber pulse", readying: "amber pulse", waiting: "amber", drive: "amber", failed: "brick" };
  const word = { waiting: "waiting for its turn", drive: "waiting for its drive", getting: "downloading", checking: "downloaded", readying: "downloaded", stopped: "stopped", failed: "can't go on" };
  const why = bigCant();
  return bigRows().filter((r) => !r.engine).map((r) => {
    const ready = r.state === "ready", sub = ready ? `${r.own ? "Your file, on" : "On"} ${bigWhere(r)}` : `Big model · ${word[r.state] || r.state}${r.drive ? ` · on ${r.drive}` : ""}`;
    const line = ready ? `<div class="big-said">${esc(why || "An engine of yours in engines.json has its name, so that one is used.")}</div>` : `<div class="big-line"${bigComing(r) ? ` title="${esc(bigTip())}"` : ""}></div>`;
    const bar = ready ? "" : bigBar(r);
    const act = ready ? bigBtn("remove", r.id, "Remove") : bigComing(r) ? bigBtn("stop", r.id, r.state === "readying" ? "Skip this" : "Stop") : `${why ? "" : `${bigBtn("on", r.id, "Go on", false)} `}${bigBtn("remove", r.id, "Remove")}`;
    return `<div class="own big"${ready ? "" : ` data-big-of="${esc(r.id)}"`}><span class="led ${led[r.state] || "off"}"></span><div class="own-main"><b>${esc(r.name)}</b><span class="sub">${esc(sub)}</span>${line}${bar}</div><span class="own-size">${fmtGB(r.bytes)}</span><span class="own-act">${act}</span></div>`;
  });
}

// bigModelsEnded says when a download has ended, whichever view shows (render in app.js calls it for the others).
function bigModelsEnded() {
  const rows = bigRows();
  for (const r of rows) {
    const was = bigSeen[r.id];
    if (was && was !== r.state && r.state === "ready" && was !== "stopped") toast(`${r.name} is here. Pick it in a chat, and it starts with your first message.`);
    if (was && was !== r.state && r.state === "failed") toast(`${r.name}: ${r.say}`, true);
    bigSeen[r.id] = r.state;
  }
  for (const id of Object.keys(bigSeen)) if (!rows.some((r) => r.id === id)) delete bigSeen[id];
}

// ---------- Download: how much it takes, and where it goes ----------
const bigPost = (id, act, body) => api("POST", `/api/big-models/${encodeURIComponent(id)}/${act}`, body);

async function bigGet(id, name) {
  const p = await api("GET", `/api/big-models/${encodeURIComponent(id)}/places`);
  const own = p.places[0];
  if (own.why || p.places.some((x) => x.to && !x.why)) { bigAsk(id, name, p); return; }
  const has = own.free > 0 ? `, which has ${fmtDisk(own.free)} free` : "";
  if (!confirm(`Download ${name}? It takes ${bigGB(p.need)} on this computer's drive${has}. You can keep using Chimera meanwhile, and it goes on after a restart.`)) return;
  await bigPost(id, "download", { to: "" });
}
// More than one drive could take it, or this computer's own can't: one row each.
function bigAsk(id, name, p) {
  const can = p.places.filter((x) => !x.why), pick = can.find((x) => x.last) || can[0];
  const rows = p.places.map((x, i) => `<label class="own big-place${x.why ? " no" : ""}"><input type="radio" name="big-to" value="${i}"${x === pick ? " checked" : ""}${x.why ? " disabled" : ""}><div class="own-main"><b>${esc(x.name)}</b><span class="sub">${x.why ? esc(x.why) : `${fmtDisk(x.free)} free${x.read ? `, reads ${fmtRate(x.read)}` : x.link ? `, ${esc(x.link)}` : ""}`}</span></div></label>`).join("");
  driveDialog(`<h2 class="dialog-title">${can.length ? `Where should ${esc(name)} go?` : `There's no room for ${esc(name)} yet`}</h2>
    <p>It takes ${bigGB(p.need)}.${can.length ? " A faster drive writes faster. You can keep using Chimera meanwhile, and it goes on after a restart." : " Make some room, or plug in a drive that has it."}</p>
    <div class="big-places">${rows}</div>
    <p class="dlg-err err" hidden></p>
    <div class="sf-buttons"><button type="button" class="btn quiet" data-dlg="cancel">${can.length ? "Cancel" : "Close"}</button><button type="button" class="btn${can.length ? " primary" : ""}" data-dlg="ok">${can.length ? "Download" : "Check again"}</button></div>`,
  async (b) => {
    if (!can.length) { setTimeout(() => bigClick("get", id, name)); return; }
    await bigPost(id, "download", { to: p.places[Number($('input[name="big-to"]:checked', b).value)].to });
  });
}

// ---------- Remove ----------
async function bigRemove(id) {
  const r = bigRow(id), e = ((S && S.engines) || []).find((x) => x.id === id);
  if (!r) return;
  const more = [], again = `You can download it again from ${r.page ? `its page, huggingface.co/${r.page}` : "Browse"}.`;
  let ask;
  if (r.own) ask = `Take ${r.name} off Chimera? Its file stays where it is.`;
  else if (r.state === "ready") {
    ask = `Remove ${r.name} from this computer? Its ${bigGB(r.bytes)} on ${r.away ? r.drive : "disk"} is freed for good. ${again}`;
    if (r.away) ask = `Remove ${r.name} from this computer? ${r.drive} isn't plugged in, so its ${bigGB(r.bytes)} there stays until you delete it. ${again}`;
  } else if (r.done > 0) ask = r.away ? `Remove ${r.name}? ${r.drive} isn't plugged in, so the ${bigGB(r.done)} that came stays there until you delete it.` : `Remove ${r.name}? The ${bigGB(r.done)} that came is deleted.`;
  else ask = `Remove ${r.name}? Nothing of it is here yet.`;
  if (r.engine && e && (e.status === "ready" || e.status === "starting")) more.push("It's running now, so it's stopped first.");
  const away = r.copies_away || [], here = (r.copies || []).filter((c) => !away.includes(c));
  if (here.length) more.push(`Its ${here.length === 1 ? "copy" : "copies"} on ${listWords(here)} ${here.length === 1 ? "goes" : "go"} too.`);
  if (away.length) more.push(`${listWords(away)} ${away.length === 1 ? "isn't plugged in, so its copy there stays until you delete it" : "aren't plugged in, so its copies there stay until you delete them"}.`);
  const theirs = r.runs || [];
  if (theirs.length) more.push(`Your ${theirs.length === 1 ? "engine" : "engines"} ${listWords(theirs)} ${theirs.length === 1 ? "runs from its files too, and won't find its model any more" : "run from its files too, and won't find their model any more"}.`);
  if (!confirm(ask + (more.length ? `\n\n${more.join(" ")}` : ""))) return;
  const gone = await api("DELETE", `/api/big-models/${encodeURIComponent(id)}`);
  const freed = gone.freed > 0 ? `: ${bigGB(gone.freed)} is free again` : "";
  toast(gone.own ? `${gone.name} is off Chimera. Its file is where it was${gone.left ? `, and what was copied to ${gone.left} is still there` : ""}.`
    : gone.left ? `${gone.name} is removed${freed}. ${freed ? "Some of its" : "Its"} files are still on ${gone.left}.` : `Removed ${gone.name}${freed}`);
}

// "Remove this copy" in Drives, for one that's on more than one drive: copied there and then removed here, it has moved.
function bigCopyBtn(D, m, v) {
  const r = bigRow(m.engine);
  if (!r || !r.engine || !v.mount || (r.own && !m.copied)) return "";
  const at = [...(D.stripes || []), ...(D.drives || []), D.internal || {}].flatMap((d) => d.volumes || []).flatMap((x) => x.models || []).filter((x) => x.engine === m.engine);
  return at.length > 1 ? ` <button type="button" class="link small" data-big="uncopy" data-big-id="${esc(r.id)}" data-big-at="${esc(m.path)}">Remove this copy</button>` : "";
}
async function bigUncopy(id, path) {
  const r = bigRow(id), e = ((S && S.engines) || []).find((x) => x.id === id), at = /^\/Volumes\/([^/]+)\//.exec(path);
  if (!r) return;
  const where = at ? at[1] : "this computer's drive", up = e && (e.status === "ready" || e.status === "starting");
  if (!confirm(`Remove ${r.name} from ${where}? Its ${bigGB(r.bytes)} there is freed for good, and it runs from its other copy.${up ? "\n\nIt's running now, so it's stopped first." : ""}`)) return;
  const { freed } = await api("POST", `/api/big-models/${encodeURIComponent(id)}/uncopy`, { path });
  toast(`Removed ${r.name} from ${where}: ${bigGB(freed)} is free again`);
  loadDrives(true);
}

async function bigClick(act, id, name) {
  if (bigAt.has(id)) return;
  bigAt.add(id);
  if (S) renderModels(); // its buttons rest meanwhile
  try {
    if (act === "get") await bigGet(id, name || ([...(((S && S.big_models) || {}).cards || []), bigLook ? bigLook.card : {}].find((c) => c.id === id) || {}).name || "it");
    else if (act === "stop") await bigPost(id, "stop");
    else if (act === "on") await bigPost(id, "download", { to: "" });
    else if (act === "remove") await bigRemove(id);
    else if (act === "uncopy") await bigUncopy(id, name);
  } catch (err) { toast(err.message, true); }
  bigAt.delete(id);
  if (S) renderModels();
}
document.addEventListener("click", (e) => {
  const b = e.target && e.target.closest && e.target.closest("[data-big]");
  if (b) bigClick(b.dataset.big, b.dataset.bigId, b.dataset.bigAt);
});

// ---------- "Have a model file (GGUF)? Use it where it is", or its page on Hugging Face ----------
function bigSay(words, bad) {
  const p = $("#big-said");
  setText(p, words);
  p.classList.toggle("err", !!bad);
  p.hidden = !words;
}
// Whether what's in the field looks like a page rather than a file, for the words meanwhile: Chimera decides (bigPageOf).
const bigIsPage = (s) => /^(https?:\/\/|(www\.)?(huggingface\.co|hf\.co)\/)/i.test(s) || (/^[\w.-]+\/[^/\\\s]+$/.test(s) && !/^\.|\.gguf$/i.test(s));
async function bigAdd(path, anyway, build) {
  path = String(path || "").trim();
  if (!path) { bigSay(""); $("#big-path").focus(); return; }
  const parts = ["#big-path", "#big-pick", "#big-add"].map((q) => $(q)), page = bigIsPage(path);
  if (parts[2].disabled) return;
  parts.forEach((x) => (x.disabled = true));
  bigPicking = build || "";
  renderBigLook(); // its choice rests meanwhile
  bigSay(page ? "Looking at the page, and at how its model would do here…" : "Looking at the file…");
  const long = setTimeout(() => bigSay(page ? "Still looking: the lists at the beginning of its files take a moment…" : bigMac() ? "Looking at the file. If macOS asks whether Chimera may use that drive, click Allow." : "Still looking at the file…"), page ? 6000 : 2500);
  let ask = "", looked = false;
  try {
    const got = await api("POST", "/api/big-models/add", { path, build: build || "", anyway: !!anyway });
    ask = got.ask || "";
    bigSay("");
    if ((looked = !!got.look)) bigLook = got.look;
    else if (!ask) { bigLook = null; $("#big-path").value = ""; toast(`${got.name} is here. Pick it in a chat, and it starts with your first message.`); }
  } catch (err) { bigSay(err.message, true); }
  clearTimeout(long);
  parts.forEach((x) => (x.disabled = false));
  bigPicking = "";
  renderBigLook();
  if (looked) $("#big-look").scrollIntoView({ block: "nearest" }); // the form ends the page, so its card is below the window's edge
  if (ask && confirm(ask)) await bigAdd(path, true);
}
$("#big-form").addEventListener("submit", (e) => { e.preventDefault(); bigAdd($("#big-path").value); });
$("#big-path").addEventListener("input", () => {
  bigSay("");
  if (!$("#big-path").value.trim()) { bigLook = null; renderBigLook(); } // the field emptied puts the page away too
});
document.addEventListener("change", (e) => {
  const s = e.target && e.target.closest && e.target.closest("[data-big-build]");
  if (s && bigLook) bigAdd(bigLook.page, false, s.value);
});
$("#big-pick").addEventListener("click", async () => {
  const b = $("#big-pick");
  b.disabled = true;
  try {
    const { path } = await api("POST", "/api/pick-file");
    if (path) { $("#big-path").value = path; b.disabled = false; await bigAdd(path); }
  } catch (err) { bigSay(err.message, true); }
  b.disabled = false;
});
