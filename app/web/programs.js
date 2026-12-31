"use strict";

/* Programs you have open that a chat's model can work in (programs_chat.go), Blender the first. Session → Connectors has a
   switch for each, "Work in Blender", under Let it use this computer. It's the chat's own, and a new chat starts with it off,
   whatever the last one had. It's there only where the program's own server for this (MCP) is on this computer. Settings,
   Advanced, has the port the program listens on. Loaded after app.js and tools.js, whose functions it uses. */

const programs = { list: null, at: 0, busy: false, timer: 0 };

async function loadPrograms() {
  if (programs.busy) return;
  programs.busy = true;
  const was = JSON.stringify(programs.list);
  try { programsNow((await api("GET", "/api/programs")).programs || []); } catch { /* asked again later */ }
  programs.busy = false;
  programs.at = Date.now();
  drawProgramsSettings();
  if (JSON.stringify(programs.list) !== was) railSoon();
}
// The list as it is now. A program at another place is another one, which a yes for the open chat wasn't given for.
function programsNow(list) {
  const at = () => JSON.stringify((programs.list || []).map((p) => [p.id, p.server, p.port])), was = programs.list && at(), s = railSess();
  programs.list = list;
  if (was && was !== at() && s && (s.work_in || []).length) loadSessFields(s.id);
}

// Nothing tells Chimera that a program was opened or closed, so it's asked every few seconds, but only while the switch of
// one can be seen.
function watchPrograms() {
  const here = (programs.list || []).some((p) => p.server);
  clearTimeout(programs.timer);
  if (Date.now() - programs.at > (here ? 4000 : 60000)) loadPrograms();
  if (here) programs.timer = setTimeout(() => {
    const sec = $("#rs-connectors");
    if (view === "chat" && rail.open && awake() && (!sec || sec.open)) loadPrograms().then(watchPrograms);
  }, 5000);
}

// The programs the open chat works in, or the one the next message makes, by their ids. One counts once it's switched on for
// models too: a yes is for its server where it was then.
const chatWorkIn = () => { const s = railSess(); return s ? s.work_in || [] : chat.workIn || []; };
const chatPrograms = () => (programs.list || []).filter((p) => p.on && chatWorkIn().includes(p.id));

// Those whose tools aren't known yet, and that the chat is still to be given: its next message waits for their servers.
const programsAwaited = () => { const has = (((railSess() || {}).start || {}).programs || []).map((x) => x.id); return chatPrograms().filter((p) => !(p.tools || []).length && !has.includes(p.id)); };

// Their tools' names, for a model that can have them.
const programNames = (eng) => (eng && eng.tools ? chatPrograms().flatMap((p) => p.tools || []) : []);
// What a model does with one, for Session's list; null for another tool.
function programWords(name) {
  const p = [...chatPrograms(), ...(programs.list || [])].find((x) => (x.does || {})[name] || (x.tools || []).includes(name));
  return p ? [(p.does || {})[name] || `works in ${p.name}`, p.open] : null;
}
// What those it's still to get will add to each of its requests: a chat that has begun with some has them in its own count.
function programTokens(cs) {
  const has = ((cs && cs.start && cs.start.programs) || []).map((x) => x.id);
  return chatPrograms().reduce((n, p) => n + (has.includes(p.id) ? 0 : p.tokens || 1500), 0);
}

// ---------- the switch ----------
function programsSwitchHTML(eng) {
  watchPrograms();
  return (programs.list || []).filter((p) => !p.of && (p.server || inOwnWay(p.id) || chatWorkIn().includes(p.id))).map((p) => programRow(p, eng)).join("");
}
function programRow(p, eng) {
  const own = !!inOwnWay(p.id), on = own || (p.on || !p.server) && chatWorkIn().includes(p.id); // its server gone, it can still be switched off
  const t = eng ? null : toolsModel(), picked = pickedModel(), name = esc(p.name);
  const best = ((S && S.ollama_tools) || {}).best;
  const other = best ? ` ${esc(shortModel(best))} can: pick it in Model.` : "";
  let can = true, note = "";
  if (!p.server) [can, note] = [false, `${name}'s own server for this (MCP) isn't on this computer any more.`];
  else if (!eng && picked.device) [can, note] = [false, "It's for models on this computer: the one you've picked runs on another."];
  else if (eng && !eng.tools) [can, note] = [false, `${esc(eng.name)} can't use tools here.${other}`];
  else if (t && t.why) [can, note] = [false, `${esc(shortModel(t.name))} ${esc(t.why)}.${other}`];
  else if (!eng && !t) [can, note] = [false, `It takes a model on this computer that can use tools.${other}`];
  else if (own || !on && wayIn(p.id) !== p.id) note = ownNote(p, eng ? esc(eng.name) : picked.model ? esc(shortModel(t.name)) : `Best available, ${esc(shortModel(t.name))} here,`, on, t && t.small);
  else if (!p.open) note = `<span class="warn">${name} isn't open, or its MCP add-on is off.</span> Open it, and switch the add-on on in its Preferences, under Add-ons.`;
  else {
    const who = eng ? esc(eng.name) : picked.model ? esc(shortModel(t.name)) : `Best available, ${esc(shortModel(t.name))} here,`;
    const s = railSess() || {}, free = (s.free_in || []).includes(p.id); // "Allow in this chat", as long as it holds
    const said = !free && (s.allowed || []).some((g) => g.kind === "program" && String(g.what).startsWith(`${p.id}:`)); // it did: for another one, or before the chat read the web
    note = !on ? `${who} can then see what's in the scene you have open, and build in it once you say yes.`
      : free ? `${who} works in the scene you have open without asking: you allowed that for this chat.`
      : `${who} sees what's in the scene you have open by itself, and asks you before it changes anything there${said ? `: your yes for this chat was for another ${name}, or from before it read the web` : ""}.`;
    if (t && t.small) note += " Small models often get this wrong: look at what it made.";
  }
  if (can && !own && (on || wayIn(p.id) === p.id) && p.usual_port && p.port !== p.usual_port) note += ` It's the ${name} on port ${p.port}, set in Settings, Advanced.`; // which may be a second one
  return `<div class="rail-group"><label class="check rail-doc" title="Kept with this chat. A new chat starts with it off."><input type="checkbox" data-work-in="${esc(p.id)}"${on ? " checked" : ""}${!can && !on ? " disabled" : ""}><span>Work in ${name}</span></label><p class="rail-note">${note}</p>${on ? ownWays(p) : ""}</div>`;
}

// setWorkIn has the open chat, or the one the next message makes, work in a program or not. Switching it on is your yes to
// the program for models here, too.
async function setWorkIn(id, on) {
  const s = railSess(), was = chatWorkIn(), now = [...was.filter((x) => wayOf(x) !== wayOf(id)), ...(on ? [id] : [])]; // the one way or the other (programs-own.js)
  try {
    if (s) {
      await api("PATCH", `/api/sessions/${encodeURIComponent(s.id)}`, { work_in: now });
      s.work_in = now;
      await loadSessFields(s.id); // what it starts with is another
    } else {
      if (on && !(programs.list || []).some((p) => p.id === id && p.on)) programsNow((await api("POST", `/api/programs/${encodeURIComponent(id)}`, { on: true })).programs || programs.list);
      chat.workIn = now;
    }
    if (on) await loadPrograms(); // it's switched on for models now
  } catch (e) { toast(e.message, true); }
  const box = $("#rail-connectors");
  if (box) box._html = ""; // drawn again as it stands, or the switch would stay as it was pressed
  refreshPickers(); // the files button, the window line and Session go by it
}

// ---------- offering it ----------
// A message that asks for something in Blender, in a chat that doesn't work there though it could, has a chip under the message
// box, as one that needs something on this computer has (tools.js). The server says which messages (POST /api/tools/suggest).
// It switches that on for this chat and nothing else, and only when it's clicked.
const programHint = { id: "", for: "", no: new Set(), timer: 0, seq: 0 };
// Whether the model the next message goes to could work in it now.
function programCan(p) {
  if (!p || !p.server || chatWorkIn().some((x) => wayOf(x) === p.id) || wayIn(p.id) === p.id && !p.open) return false;
  const eng = engineFor($("#sel-model").value), t = eng ? null : toolsModel();
  return eng ? !!eng.tools : !!t && !t.why;
}
function suggestProgramSoon() {
  clearTimeout(programHint.timer);
  const text = $("#prompt").value.trim(), my = ++programHint.seq;
  const show = (id) => { if (programHint.id !== id) { programHint.id = id; renderCalls(); } };
  if (!/blender/i.test(text) || programHint.no.has(chat.current || "new")) { programHint.for = ""; show(""); return; }
  if (text === programHint.for) return;
  programHint.timer = setTimeout(async () => {
    try {
      if (Date.now() - programs.at > 60000) await loadPrograms();
      const r = await api("POST", "/api/tools/suggest", { text });
      if (my !== programHint.seq || $("#prompt").value.trim() !== text) return; // typed on meanwhile
      programHint.for = text;
      show(r.program || "");
    } catch { /* no suggestion */ }
  }, 600);
}
function programHintHTML() {
  const p = (programs.list || []).find((x) => x.id === programHint.id);
  if (!p || !$("#prompt").value.trim() || !programCan(p) || programHint.no.has(chat.current || "new")) return "";
  const own = wayIn(p.id) !== p.id, why = own ? `It then builds in a ${p.name} of this chat's own, held to the chat's folder, and you get the scene and pictures of it.`
    : `It then builds in the scene you have open there, and asks you before it changes anything.`;
  return `<button type="button" class="task-badge cmd-chip cmd-hint" data-work-hint="${esc(p.id)}" title="${esc(`This asks for something in ${p.name}, and this chat doesn't work there yet. Click to switch that on for this chat. ${why}`)}">${chi("model")}<span>Work in ${esc(p.name)}?</span><span class="x" data-work-nohint title="Not in this chat" aria-label="Not in this chat">×</span></button>`;
}
$("#prompt").addEventListener("input", suggestProgramSoon);
$("#cmd-chips").addEventListener("click", (e) => {
  const chip = e.target.closest("[data-work-hint]");
  if (!chip) return;
  if (e.target.closest("[data-work-nohint]")) { programHint.no.add(chat.current || "new"); programHint.id = ""; renderCalls(); } else setWorkIn(wayIn(chip.dataset.workHint), true).then(renderCalls);
  $("#prompt").focus();
});

// ---------- Settings, Advanced ----------
const programsHTML = (list) => `<h2 class="section-title">Programs your chats can work in</h2>
    <p class="fine">A chat works in one once you switch that on in it (Session → Connectors). Chimera reaches the program through its MCP add-on, on the port the add-on listens on: change it here only if you've changed it in the program's own preferences.</p>
    ${list.map((p) => `<label class="row"><span>${esc(p.name)}'s port</span><input class="field" type="number" min="1024" max="65535" step="1" data-program-port="${esc(p.id)}" value="${p.port}"></label>`).join("")}`;

function drawProgramsSettings() {
  const box = $("#settings-programs");
  if (!box) return;
  const list = (programs.list || []).filter((p) => p.server && p.usual_port);
  box.hidden = !list.length;
  if (!box.contains(document.activeElement)) setHTML(box, list.length ? programsHTML(list) : "");
}
function renderProgramsSettings() {
  if (view === "settings" && Date.now() - programs.at > 5000) loadPrograms();
  drawProgramsSettings();
}

document.addEventListener("change", async (e) => {
  const sw = e.target.closest && e.target.closest("[data-work-in]"), port = e.target.closest && e.target.closest("[data-program-port]");
  if (sw) { setWorkIn(sw.checked ? wayIn(sw.dataset.workIn) : sw.dataset.workIn, sw.checked); return; }
  if (!port) return;
  try {
    programsNow((await api("POST", `/api/programs/${encodeURIComponent(port.dataset.programPort)}`, { port: Number(port.value) || 0 })).programs || programs.list);
    toast("Saved");
  } catch (err) { toast(err.message, true); }
  const p = (programs.list || []).find((x) => x.id === port.dataset.programPort);
  if (p) port.value = p.port;
});
