"use strict";

// hydra.js: the switch called Hydra (hydra_lead.go). On, Chimera looks at each message first (hydra_way.go). Most are best
// from one computer, and their reply comes just as it does without the switch, with a word on it in the line below. The
// others become a run of all your computers, which stands where the reply would (long-run.js). So it can stay on for
// everything (the user's wish, Dec 28 2026: "make 'hydra' more the swarm toggle"; their yes the day after). Here are the
// button by the message box, the switch with its option in Session under Model, who takes part, and what the message box does
// while they're at work. An older long task keeps the card it had. Loaded before app.js, which starts it with hydraStart.

const HYDRA_KEY = "chimera.hydra", HYDRA_BETTER = "chimera.hydra.better"; // how the switch and its option were last left
const HYDRA_BIG = "a pixel game with many worlds, a big table, a pile of mails, a set of texts"; // what goes to all of them
const HYDRA_SEATS = 4; // answers at once at one computer, at most (hydraSeatsMost)
const HYDRA_ALIKE = 0.97; // of the biggest one's size: such a model is as good as that (hydraAlike)
const hydraTooSmall = (b, top) => (b < 10 && b < top / 4) || (b < 6 && top >= 9); // billions of parameters, beside the biggest (tooSmallBeside)

// hydraCant is why nothing can go to all your computers now, "" when it can.
const hydraCant = () => (offline() ? "Offline keeps everything on this computer. Pick Network to use Hydra." : "");
const hydraOn = () => $("#chk-hydra").checked && !hydraCant();
const hydraBetter = () => $("#chk-better").checked;

// ---------- who takes part ----------
const hydraEngineUp = (e) => ["starting", "ready", "stopping"].includes(e.status);
const hydraNeeded = () => (S.network.devices || []).some((d) => d.id === S.device.id && d.gives_way); // this computer, by its person

// hydraWho is the computers that take part now, each with the model it uses and how many answers that gives at once. It's
// hydraLanesOf in Go once more, rule for rule: TestThePageKnowsWhoTakesPart holds the two against each other.
function hydraWho() {
  const pick = pickedModel(), want = normModel(pick.model), top = (who) => Math.max(0, ...who.map((w) => w.size));
  const fit = (who) => { const most = top(who); return who.filter((w) => !hydraTooSmall(w.size, most)); };
  const who = hydraWith(want, pick.target), asked = who.filter((w) => normModel(w.model) === want), left = fit(who);
  if (!asked.length || !asked.every((w) => hydraTooSmall(w.size, top(who)))) return left;
  const all = fit(hydraWith("", "")); // the picked one is far too small for a big job: each has its biggest, unless that leaves fewer of them
  return all.length >= left.length ? all : left;
}
function hydraWith(want, target) {
  const only = $("#chk-private").checked, up = (S.engines || []).some(hydraEngineUp), speed = (m) => m.tok_s || m.est_tok_s || 0;
  const best = (list, takes, named) => {
    const asked = (m) => want && normModel(m.name) === want, size = (m) => m.params_b || 0;
    const can = (list || []).filter((m) => forChat(m) && (!m.by_name_only || (named && asked(m))) && takes(m) && !m.remote && !m.fault && m.fits !== "too_big");
    const top = Math.max(0, ...can.map(size)), quicker = (b, a) => (!!b.loaded === !!a.loaded ? speed(b) > speed(a) : b.loaded); // of two alike the one that's loaded
    return can.find(asked) || can.filter((m) => size(m) >= HYDRA_ALIKE * top).reduce((a, b) => (!a || quicker(b, a) ? b : a), null);
  };
  const row = (name, m, n, here) => ({ name, model: m.name, seats: Math.min(Math.max(n || 1, 1), HYDRA_SEATS), here, size: m.params_b || 0 });
  const seats = (d, m, here) => { const slots = Math.max(d.slots || 0, 1); return row(deviceLabel(d.name, d.owner), m, m.places > 0 ? Math.min(slots, m.places) : slots, here); };
  const layers = (d) => (d.pairs || []).some((p) => ["starting", "ready", "stopping", "holding"].includes(p.state)); // its memory is full of a cable pair's model
  const takesPart = (d) => d.online && d.lending && !d.draining && !d.gives_way && !layers(d) && (d.ollama_ok || (d.models || []).some((m) => m.engine));
  const all = hydraReached() ? S.network.devices || [] : [], me = all.find((d) => d.id === S.device.id), out = [];
  let at = 0; // where this computer stands among them
  for (const d of all) {
    if (d === me) { at = out.length; continue; }
    if (!takesPart(d) || (only && !sameOwner(d.owner, S.device.owner))) continue;
    const named = target === d.id, m = best(d.models, (x) => x.engine || d.ollama_ok, named);
    if (!m || (named && normModel(m.name) !== want && (d.models || []).some((x) => normModel(x.name) === want))) continue; // the picked one doesn't take part, and another would push it out there
    out.push(seats(d, m, false));
  }
  const own = () => { // this computer: an engine that's up, if it's lent; nothing beside the chat's own engine or a cable pair's layers; else its Ollama, lending or not
    const lends = me && takesPart(me);
    if (engineFor($("#sel-model").value) || S.device.holding || (me && layers(me))) return null;
    if (up) { const m = lends && best(me.models, (x) => x.engine && (S.engines || []).some((e) => e.id === x.name && hydraEngineUp(e))); return m ? seats(me, m, true) : null; }
    if (me && me.gives_way && out.length) return null;
    const m = best(ollamaModels(), (x) => !x.engine, true);
    if (!m) return null;
    const lent = lends && (me.models || []).find((x) => !x.engine && normModel(x.name) === normModel(m.name)); // through the network, whose host then knows that it's busy
    return lent ? seats(me, lent, true) : row(S.device.name || "This computer", m, m.places, true);
  };
  const mine = own();
  if (mine) out.splice(at, 0, mine);
  return out;
}
const hydraReached = () => !!S.network.joined && !S.network.away; // with the host out of reach nobody gets anything (askHub)

// hydraAbsent is why this computer isn't among them, "" when there's nothing to say.
function hydraAbsent(who) {
  if (!S || who.some((w) => w.here)) return "";
  const eng = engineFor($("#sel-model").value) || (S.engines || []).find(hydraEngineUp);
  return eng ? `This computer isn't among them while ${eng.name} ${hydraEngineUp(eng) ? "is running on it" : "has this chat"}.` : hydraNeeded() ? "This computer isn't among them while another program of yours needs it." : "";
}

// ---------- the switch ----------
// hydraNote is the line under it: what stays with one computer, and what goes to all.
function hydraNote(on, who) {
  const cant = hydraCant();
  if (cant) return cant;
  if (!on) return `One computer does everything. With Hydra on, big jobs go to all of them: ${HYDRA_BIG}.`;
  if (!who.length) return !S ? "" : hydraAbsent(who) ? "No other computer is lending right now, so one computer does everything." : "No computer has a model for this yet.";
  return `You can leave it on: a question, a letter or a page still comes from one computer. Only big jobs go to all of them: ${HYDRA_BIG}.${who.length === 1 && who[0].here ? " No other computer is lending right now, so this one does those too." : ""}`;
}

// syncHydra shows the switch as it stands: by the message box, and in Session with its option.
function syncHydra() {
  const cant = hydraCant(), on = hydraOn(), who = S && !cant ? hydraWho() : [], badge = $("#hydra-badge"), more = $("#hydra-more"), absent = on ? hydraAbsent(who) : "";
  setProp($("#chk-hydra"), "disabled", !!cant);
  setText($("#hydra-note"), hydraNote(on, who));
  setProp($("#hydra-opts"), "hidden", !on);
  setAttr(badge, "aria-pressed", on);
  badge.classList.toggle("cant", !!cant);
  setProp(badge, "title", cant || (on ? "Hydra is on: big jobs go to all your computers, the rest to one. Click to switch it off" : "Hydra: have all your computers work on big jobs"));
  setProp(more, "hidden", !on || !who.length);
  setText(more, `${plural(who.length, "computer")}${hydraBetter() ? ", keeps improving" : ""}`);
  if (on) setHTML($("#hydra-who"), who.map((w) => `<li><span class="led ice"></span><span class="nm"><bdi>${esc(w.name)}</bdi></span><span class="how" title="${esc(w.model)}"><span>${esc(shortModel(w.model))}</span>${w.seats > 1 ? `<span>&nbsp;· ${w.seats} at once</span>` : ""}</span></li>`).join(""));
  setText($("#hydra-absent"), absent);
}

function setHydra(on) {
  $("#chk-hydra").checked = on;
  try { localStorage.setItem(HYDRA_KEY, on ? "1" : ""); } catch { /* private mode */ }
  syncHydra();
  if (typeof syncAttachButton === "function") { syncAttachButton(); renderAttachments(); } // what the paper clip takes, and whether what's attached can go
}

// ---------- a text file ----------
// With Hydra on any model takes one text file (hydra_file.go): a list in it can go to all your computers, like one in the
// message, and for anything else its words go with the message to the one that answers.
const HYDRA_FILE = /\.(txt|text|md|markdown|csv|tsv|jsonl?)$/i, HYDRA_FILE_MAX = 300 * 1024;
const HYDRA_FILE_IS = "one text file (txt, md, csv, tsv or json, up to 300 KB)"; // hydraFileIs in Go
const HYDRA_FILE_PICK = ".txt,.text,.md,.markdown,.csv,.tsv,.json,.jsonl,text/plain"; // for the file dialog
const hydraTakes = (fs) => hydraOn() && fs.length === 1 && !fs[0].path.includes("/") && HYDRA_FILE.test(fs[0].path) && fs[0].file.size <= HYDRA_FILE_MAX;
// hydraTakesSays is what it takes, for when something else is attached: what's too big about a text file is said, too.
function hydraTakesSays(fs) {
  const big = fs.length === 1 && HYDRA_FILE.test(fs[0].path) && fs[0].file.size > HYDRA_FILE_MAX;
  return `${big ? `${fs[0].path} is too big for that at ${fmtBytes(fs[0].file.size)}: with` : "With"} Hydra on, any model takes ${HYDRA_FILE_IS}.`;
}

// ---------- the reply of one computer ----------
// hydraLine is what the line under it says of that, no louder than the rest: why shows when you point at it, or press it (on
// a phone there's nothing to point with).
const hydraWhy = (m) => { const s = String(m.hydra || "").trim(); return s && s[0].toUpperCase() + s.slice(1) + (/[.!?…]$/.test(s) ? "" : "."); };
const hydraLine = (m) => (m.hydra ? `<button type="button" class="hy-one" title="${esc(hydraWhy(m))}">Hydra: one computer.</button>` : "");

// ---------- at work in the open chat ----------
// hydraAtWork is whether all your computers are at a message of the open chat, which is its last one then: a new one waits
// until they're done (GenManager.Start). _became: its reply has just become a run, which the page hasn't got yet.
function hydraAtWork() {
  const el = chat.current && $$("#messages > .msg.assistant").pop(), m = el && el._m, r = m && m.long_run;
  return !!m && (m._session || chat.current) === chat.current && (!!m._became || (!!r && !!r.hydra && r.state === "working"));
}
// hydraBusy has the message box show Stop for as long as they are, as it does while a reply is written.
function hydraBusy() {
  const on = hydraAtWork(), b = chat.busy;
  if (on && !b) { chat.busy = { kind: "run", id: chat.current }; setBusy(true); }
  else if (!on && b && b.kind === "run") setBusy(false);
}
// hydraTook: the stream of the reply this window followed has ended. When a run took its place, the chat is looked at anew
// and shows that, here as in any other window (live.js).
function hydraTook() {
  if (!hydraAtWork()) return;
  hydraBusy();
  syncOpenChat(chat.current);
}
// hydraEnding is whether they were stopped at a pixel game and what was finished still goes into it, for some seconds: a message
// sent then waits for that in Chimera (afterRun in hydra_lead.go), and its reply says so (HYDRA_ENDING, waitLine).
const HYDRA_ENDS = "Stopped. What's finished is being put into the game"; // gameEnds in Go
const HYDRA_ENDING = "What was finished goes into the game first, then this is next…";
function hydraEnding() {
  const el = chat.current && $$("#messages > .msg.assistant").pop(), m = el && el._m, r = m && m.long_run;
  return !!r && !!r.hydra && r.state !== "working" && r.says === HYDRA_ENDS && (m._session || chat.current) === chat.current;
}
// hydraStopWaiting is Stop while a message still waits for that: it isn't sent, and its words go back in the box (unsend in app.js).
// false: none does.
function hydraStopWaiting(sid) {
  const el = $$("#messages > .msg.assistant").pop();
  if (!sid || !el || !el._m || el._m._runner !== HYDRA_ENDING) return false;
  unsend(sid, `/api/runs/${encodeURIComponent(sid)}/stop-waiting`);
  return true;
}
const hydraWaits = () => { if ($("#prompt").value.trim()) toast("Your computers are still at work in this chat. Stop them first, or write in a new chat."); };

function hydraStart() {
  try { $("#chk-hydra").checked = localStorage.getItem(HYDRA_KEY) === "1"; $("#chk-better").checked = localStorage.getItem(HYDRA_BETTER) === "1"; } catch { /* private mode */ }
  $("#chk-hydra").addEventListener("change", (e) => setHydra(e.target.checked));
  $("#chk-better").addEventListener("change", (e) => {
    try { localStorage.setItem(HYDRA_BETTER, e.target.checked ? "1" : ""); } catch { /* private mode */ }
    syncHydra();
  });
  $("#hydra-badge").addEventListener("click", () => {
    const cant = hydraCant();
    if (cant) { toast(cant); showRailAt("rs-model"); return; }
    setHydra(!$("#chk-hydra").checked);
  });
  $("#hydra-more").addEventListener("click", () => showRailAt("rs-model"));
  $("#messages").addEventListener("click", (e) => { const b = e.target.closest(".hy-one"); if (b) toast(b.title); });
  syncHydra();
}
