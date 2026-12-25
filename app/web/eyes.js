// eyes.js: models that could see pictures but came without the file that does it, their vision file (eyes.go). Such a
// model's row on the Models page offers it, and on the page of the network's host so do the rows of its other computers.
// These lines are filled in by themselves: how far a download is changes every moment, and the rows around them
// shouldn't be drawn again for it. Loaded before app.js, which draws with it: a state may come between two scripts.

const eyesRowOf = (key) => (S && S.eyes && S.eyes.rows && S.eyes.rows[key]) || null;
const eyesSlot = (key) => (eyesRowOf(key) ? `<div class="eyes" data-eyes="${esc(key)}"></div>` : "");
const eyesPart = (done, of) => `${Math.min(100, Math.floor(((done || 0) * 100) / (of || 1)))}%`;
const eyesBtn = (act, key, word, cls = "btn small quiet") => `<button type="button" class="${cls}" data-eyes-act="${act}" data-key="${esc(key)}">${esc(word)}</button>`;

function eyesHTML(key) {
  const r = eyesRowOf(key), size = r ? fmtGB(r.bytes) : "";
  if (!r) return "";
  const say = (words, btn = "", bar = "") => `<span class="eyes-say">${esc(words)}</span>${btn}${bar}`;
  switch (r.state) {
    case "missing": return say("Can't see pictures: it came without its vision file.", eyesBtn("add", key, `Add it (${size})`, "btn small"));
    case "waiting": return say("Its vision file comes next.", eyesBtn("stop", key, "Stop"));
    case "getting": return say(`Getting its vision file: ${eyesPart(r.done, r.bytes)} of ${size}`, eyesBtn("stop", key, "Stop"), `<div class="pull-bar"><span style="width:${eyesPart(r.done, r.bytes)}"></span></div>`);
    case "adding": return say("Putting its vision file in…");
    case "failed": return say(`Its vision file couldn't be added. ${r.error || ""}`.trim(), eyesBtn("add", key, "Try again", "btn small"));
    case "added": return say("It has its vision file now, and sees pictures.", eyesBtn("take", key, "Take it out", "link small"));
    case "has": return say("Its vision file was added here.", eyesBtn("take", key, "Take it out", "link small"));
  }
  return "";
}

// A computer's row on the Network page: only the host can ask another computer for them.
function eyesNetSlot(d) {
  return S.eyes && S.eyes.host && d.id !== S.device.id && d.online && d.eyes ? `<div class="eyes net" data-eyes-net="${esc(d.id)}"></div>` : "";
}
function eyesNetHTML(d) {
  const e = d && d.eyes;
  if (!e) return "";
  const btn = (act, word, cls) => eyesBtn(act, d.id, word, cls);
  const say = (words, b = "", tip = "") => `<span class="eyes-say"${tip ? ` title="${esc(tip)}"` : ""}>${esc(words)}</span>${b}`;
  const lack = e.lack || 0, named = e.models || [], names = named.join(", ") + (lack > named.length ? " and more" : "");
  const offer = lack ? say(`${plural(lack, "model")} can't see pictures yet.`, btn("net-add", `Add ${lack === 1 ? "its vision file" : "vision files"} (${fmtGB(e.bytes)})`, "btn small"), names) : "";
  switch (e.state) {
    case "asked": return say("Asked to add its vision files…", btn("net-cancel", "Cancel", "link small"), names);
    case "getting": return say(e.total ? `Getting a vision file: ${eyesPart(e.done, e.total)}` : "Getting vision files…", btn("net-cancel", "Cancel", "link small"), names);
    case "adding": return say("Putting a vision file in…", "", names);
    case "failed": return lack ? say("A vision file couldn't be added.", btn("net-add", "Try again", "btn small"), e.error || "") : "";
    case "declined": return lack ? say("It takes nothing from the network: that's switched off in its Settings.") : "";
    case "done": return offer || say("Its models have their vision files now.");
  }
  return offer;
}

function renderEyes() {
  if (!S) return;
  for (const el of $$("[data-eyes]")) setHTML(el, eyesHTML(el.dataset.eyes));
  for (const el of $$("[data-eyes-net]")) setHTML(el, eyesNetHTML(((S.network && S.network.devices) || []).find((d) => d.id === el.dataset.eyesNet)));
}

// What each button asks for: the route, and what it names.
const EYES_POST = { add: ["add", "model"], stop: ["stop", "model"], take: ["take", "model"], "net-add": ["send", "devices"], "net-cancel": ["cancel", "devices"] };
document.addEventListener("click", async (ev) => {
  const b = ev.target.closest && ev.target.closest("[data-eyes-act]");
  if (!b || b.disabled) return;
  const act = b.dataset.eyesAct, key = b.dataset.key, [to, what] = EYES_POST[act] || [];
  if (!to) return;
  if (act === "take" && !confirm(`Take the vision file out of ${key.slice(key.indexOf(":") + 1)}? It can't see pictures then. You can add it again.`)) return;
  b.disabled = true;
  try { await api("POST", `/api/eyes/${to}`, { [what]: what === "devices" ? [key] : key }); } catch (e) { toast(e.message, true); }
  b.disabled = false;
});
