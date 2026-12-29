// Tools for a model in this computer's Ollama (ollama_tools.go): the switch "Let it use this computer" under
// Session → Connectors, the chip that offers it when a message's words need it, and what app.js asks of a chat that
// has it on. Such a model then counts as one of this computer's engines where files, tools and the window are drawn
// (toolsEngine gives it as one), so a chat with it looks and is counted as an engine's chat does.
//
// The switch is the chat's own, and it's off until someone turns it on. A new chat starts the way the switch was
// last left, as Auto compact does. The chip turns it on for the chat it's in and nowhere else.

const TOOLS_KEY = "chimera.tools"; // how the switch was last left
const lastTools = () => { try { return localStorage.getItem(TOOLS_KEY) === "1"; } catch { return false; } };
// Whether the open chat, or the one the next message makes, lets such a model have its tools.
function chatTools() {
  const s = railSess();
  return s ? !!s.tools_on : chat.toolsHere === undefined ? lastTools() : chat.toolsHere;
}

// The model in Ollama here that the next message goes to, with what Chimera says of its tools ({m, name, window, why,
// small}); null for an engine, a long task, another computer's model or no model. With Best available it's the one
// that's used when tools are on.
function toolsModel() {
  const v = S && S.ollama_tools, sel = $("#sel-model").value;
  if (!v || engineFor(sel) || $("#chk-task").checked && !$("#task-wrap").hidden) return null;
  const p = pickedModel(sel), name = p.device ? "" : p.model || (offline() ? "" : v.best);
  const m = name && ollamaModels().find((x) => x.name === name), has = m && v.models[name]; // of one still coming up, too
  return has ? { m, name, window: has.window || 0, why: has.why || "", small: !!has.small } : null;
}

// toolsEngine is that model as one of the engines (engines.go's EngineView, as far as the page uses one), when the
// chat has its tools on and it can use them; null otherwise. A chat that works in an open program with those off has it as
// one too, with none of Chimera's own tools (only_programs; programs.js).
function toolsEngine() {
  const only = !chatTools() && typeof chatPrograms === "function" && chatPrograms().length > 0;
  const t = only || chatTools() ? toolsModel() : null;
  if (!t || t.why) return null;
  const v = S.ollama_tools, caps = t.m.caps || [], sees = caps.includes("vision"), levels = ollamaThinkLevels(t.m);
  const own = only ? { tool_names: [], tool_tokens: 0, note_tokens: 260, only_programs: true }
    : { tool_names: sees ? v.see_names : v.names, tool_tokens: sees ? v.see_tokens : v.tokens, note_tokens: sees ? v.see_note_tokens : v.note_tokens };
  return { id: `ollama:${t.name}`, ollama: true, model: `here:${t.name}`, name: shortModel(t.name), status: "ready", idle_minutes: 0,
    context: t.window, running_context: t.window, max_context: t.window, context_steps: [], thinking: levels, default_thinking: t.m.think_default || "",
    tools: true, tool_set: v.set, ...own, sees, see_max: 6, picture_tokens: 1026 };
}

// ---------- the switch ----------
// Its row at the top of Connectors, for a chat that isn't an engine's. What stands under it when it's on is the
// model's tools, drawn as an engine's are.
function toolsSwitchHTML() {
  const v = S && S.ollama_tools, on = chatTools(), p = pickedModel(), t = toolsModel();
  if (!v || !v.best && !t) return ""; // nothing in Ollama here to have them
  let note = "";
  if (p.device) note = "It's for models on this computer: the one you've picked runs on another.";
  else if (t && t.why) note = `${esc(shortModel(t.name))} ${esc(t.why)}.${v.best ? ` ${esc(shortModel(v.best))} can use them: pick it in Model.` : ""}`;
  else if (t) {
    const who = esc(p.model ? shortModel(t.name) : `Best available, ${shortModel(t.name)} here,`);
    note = on ? `${who} can use the tools below. A page or a game you ask for still comes in the reply.`
      : `${who} can then ${toolsMay((t.m.caps || []).includes("vision") ? v.see_names : v.names)}`;
    if (t.small) note += ` Small models often get this wrong: look at what it changed.`;
  }
  const off = !!p.device || !!(t && t.why) || !t; // it does nothing for the model picked, on or off
  return `<div class="rail-group"><label class="check rail-doc" title="Kept with this chat. New chats start the way you last left it."><input type="checkbox" data-tools-on${on ? " checked" : ""}${off && !on ? " disabled" : ""}><span>Let it use this computer</span></label>${note ? `<p class="rail-note">${note}</p>` : ""}</div>`;
}

// What a model may do with these tools: in the chat's folder, on the web and with the person's other computers by itself,
// the rest once it has asked.
function toolsMay(names) {
  const has = (n) => (names || []).includes(n), web = chatWeb() && !offline() && ((S.settings || {}).web_search || {}).on !== false;
  const list = (l, word) => { l = l.filter(Boolean); return l.length > 1 ? `${l.slice(0, -1).join(", ")} ${word} ${l[l.length - 1]}` : l[0]; };
  const does = list([`${has("organize_files") ? "read, write, move and delete files" : "read and write files"} in this chat's folder`, has("run_script") && "run small scripts", web && has("web_search") && "look things up",
    has("make_assets") && "have pictures and 3D models made", !offline() && has("ask_computer") && "ask your other computers' models"], "and");
  const asks = [has("run_command") && "runs commands", has("computer") && "opens apps", has("computer") && "reads your screen or clipboard"];
  return `${does}. ${asks.some(Boolean) ? `It asks you before it ${list(["goes to other folders", ...asks], "or")}.` : "Anywhere else on this computer it asks you first."}`;
}

// setTools switches the open chat's tools, or those of the chat the next message makes. last: new chats start this
// way from now on (the switch, not the chip).
async function setTools(on, last) {
  if (last) { try { localStorage.setItem(TOOLS_KEY, on ? "1" : "0"); } catch { /* private mode */ } }
  const s = railSess();
  if (s) {
    const was = !!s.tools_on;
    s.tools_on = on; // at once, so the switch doesn't jump back
    toolsChanged();
    try {
      await api("PATCH", `/api/sessions/${encodeURIComponent(s.id)}`, { tools_on: on });
      if (!on) await loadSessFields(s.id); // what it starts with is as it was before
    } catch (e) {
      s.tools_on = was;
      const box = $("#rail-connectors");
      if (box) box._html = ""; // drawn again as it stands, or the switch would stay as it was pressed
      toast(e.message, true);
    }
  } else chat.toolsHere = on;
  toolsChanged();
}
function toolsChanged() {
  toolsHint.offer = false;
  renderCalls();
  refreshPickers(); // the files button, the window line and Session go by it
}
document.addEventListener("change", (e) => { if (e.target.closest("[data-tools-on]")) setTools(e.target.checked, true); });

// ---------- offering it ----------
// A message that plainly asks for something on this computer (their downloads, a file by its name, a document made)
// has the chip under the message box, beside the one that suggests a skill, and so do files the model can't take
// without its tools. The server says which messages (POST /api/tools/suggest, ollama_tools_offer.go). Nothing is
// switched on unless it's clicked.
const toolsHint = { offer: false, for: "", what: "", no: new Set(), timer: 0, seq: 0 }; // what: which tool, when it isn't for something on this computer
const toolsCanOffer = () => { const t = toolsModel(); return !!t && !t.why && !chatTools(); };
function suggestToolsSoon() {
  clearTimeout(toolsHint.timer);
  const text = $("#prompt").value.trim();
  if (!text || !toolsCanOffer() || toolsHint.no.has(chat.current || "new")) {
    if (toolsHint.offer) { toolsHint.offer = false; renderCalls(); }
    toolsHint.for = "";
    return;
  }
  if (text === toolsHint.for) return;
  const my = ++toolsHint.seq;
  if (lrCards().some((el) => (el._m.pages || []).length)) { // what a long run made is in its chat's folder (long-run.js): whoever writes on there wants it changed
    const was = toolsHint.offer;
    Object.assign(toolsHint, { offer: true, what: "run", for: text });
    if (!was) renderCalls();
    return;
  }
  toolsHint.timer = setTimeout(async () => {
    try {
      const t = toolsModel(), r = await api("POST", "/api/tools/suggest", { text, sees: !!t && (t.m.caps || []).includes("vision"), named: !!pickedModel().model });
      if (my !== toolsHint.seq || $("#prompt").value.trim() !== text) return; // typed on meanwhile
      toolsHint.for = text;
      const was = toolsHint.offer;
      toolsHint.offer = !!r.offer && toolsCanOffer();
      toolsHint.what = r.for || "";
      if (was !== toolsHint.offer) renderCalls();
    } catch { /* no suggestion */ }
  }, 600);
}
function toolsHintHTML() {
  if (!toolsCanOffer() || toolsHint.no.has(chat.current || "new")) return "";
  const files = chat.files.length > 0 && !attachFits(); // attached, and it can't take them as it is
  if (!files && !(toolsHint.offer && $("#prompt").value.trim())) return "";
  const name = shortModel(toolsModel().name);
  const why = files ? `${name} can take these files once it may use this computer.`
    : toolsHint.what === "make_assets" ? `${name} can't paint. Once it may use this computer, it has pictures and 3D models made by the tools for that, here or on another of your computers.`
    : toolsHint.what === "run" ? `What this run made is in the chat's folder. ${name} can go on with it there once it may use this computer.`
    : toolsHint.what === "ask_computer" ? `${name} can ask the models on your other computers once it may use this one.`
    : `This seems to need your files or something else on this computer, which ${name} can't reach from here.`;
  return `<button type="button" class="task-badge cmd-chip cmd-hint" data-tools-hint title="${esc(`${why} Click to let it, in this chat: it works in the chat's folder, and asks you before anything else on this computer.`)}">${chi("wrench")}<span>Let it use this computer?</span><span class="x" data-tools-nohint title="Not in this chat" aria-label="Not in this chat">×</span></button>`;
}
$("#prompt").addEventListener("input", suggestToolsSoon);
$("#sel-model").addEventListener("change", suggestToolsSoon);
$("#cmd-chips").addEventListener("click", (e) => {
  if (e.target.closest("[data-tools-nohint]")) { toolsHint.no.add(chat.current || "new"); toolsHint.offer = false; renderCalls(); $("#prompt").focus(); return; }
  if (e.target.closest("[data-tools-hint]")) { setTools(true, false); $("#prompt").focus(); }
});

// ---------- files ----------
// Why a message's files, or the files button, don't work with the model picked now, when its tools would make them.
function toolsFilesNeed() {
  if (!toolsCanOffer()) return "";
  return `Files and folders go to a model that can use this computer: switch on Let it use this computer (Session, Connectors) for ${shortModel(toolsModel().name)}. Pictures work with any model.`;
}
