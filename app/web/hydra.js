"use strict";

// hydra.js: the switch called Hydra (hydra_lead.go). On, all your computers work on a message: the chat's own model cuts it
// into pieces, whoever is free takes the next, and a program puts them together. Off, one model answers. It took the place
// of "Send my messages as long tasks" (the user's wish, Dec 28 2026: "make 'hydra' more the swarm toggle"). Here are the
// button by the message box, the switch with its options in Session under Model, and the sending. The work itself shows
// as a long run's block (long-run.js). An older long task keeps the card it had.
// Loaded before app.js, which starts it with hydraStart.

const HYDRA_KEY = "chimera.hydra", HYDRA_BETTER = "chimera.hydra.better"; // how the switch and its option were last left

// hydraCant is why the next message can't go to all your computers, "" when it can.
function hydraCant() {
  if (offline()) return "Offline keeps everything on this computer. Pick Network to use Hydra.";
  const eng = S && engineFor($("#sel-model").value);
  return eng ? `${eng.name} answers by itself for now. Pick another model to use Hydra.` : "";
}
const hydraOn = () => $("#chk-hydra").checked && !hydraCant();
const hydraBetter = () => $("#chk-better").checked;

// hydraWho is the computers that would take pieces now, each with the model it does them with: the picked one where it's
// there, else its biggest (hydraLanes in Go).
function hydraWho() {
  const want = pickedModel().model, only = $("#chk-private").checked;
  const best = (ms) => ms.find((m) => want && normModel(m.name) === normModel(want)) || [...ms].sort((a, b) => (b.params_b || 0) - (a.params_b || 0))[0];
  const own = (ms) => (ms || []).filter((m) => forChat(m) && !m.engine && !m.remote && !m.by_name_only && !m.fault && m.fits !== "too_big");
  const out = [];
  for (const d of lendingDevices()) {
    const m = d.ollama_ok && !d.draining && !d.gives_way && (!only || sameOwner(d.owner, S.device.owner)) && best(own(d.models));
    if (m) out.push({ name: deviceLabel(d.name, d.owner), device: d.name, model: m.name, here: d.id === S.device.id });
  }
  if (!out.length) { const m = best(own(ollamaModels())); if (m) out.push({ name: S.device.name || "This computer", device: "", model: m.name, here: true, alone: true }); }
  return out;
}

// hydraNote is the line under the switch.
function hydraNote(on, who) {
  const cant = hydraCant();
  if (cant) return cant;
  if (!on) return "One model answers. Switch it on for work with many parts, like a report, a pile of mails or ten short texts.";
  if (!who.length) return "No computer has a model for this yet.";
  if (who[0].alone) return "No computer is lending right now, so this one does the pieces, one after the other.";
  return `Your model cuts the work into pieces, whoever is free takes the next one, and Chimera puts them together. A single program or page comes from one computer.${who.some((w) => w.here) ? "" : " This computer isn't lending, so it only does the cutting."}`;
}

// syncHydra shows the switch as it stands: by the message box, and in Session with its options.
function syncHydra() {
  const cant = hydraCant(), on = hydraOn(), who = S && !cant ? hydraWho() : [], badge = $("#hydra-badge"), more = $("#hydra-more");
  $("#composer").classList.toggle("hydra-mode", on);
  setProp($("#chk-hydra"), "disabled", !!cant);
  setText($("#hydra-note"), hydraNote(on, who));
  setProp($("#hydra-opts"), "hidden", !on);
  badge.setAttribute("aria-pressed", String(on));
  badge.classList.toggle("cant", !!cant);
  setProp(badge, "title", cant || (on ? "Hydra is on: all your computers work on your message. Click to switch it off" : "Hydra: have all your computers work on your message"));
  setProp(more, "hidden", !on || !who.length);
  setText(more, `${plural(who.length, "computer")}${hydraBetter() ? ", a few rounds" : ""}`);
  if (on) setHTML($("#hydra-who"), who.map((w) => `<li><span class="led ice"></span><span class="nm"><bdi>${esc(w.name)}</bdi></span><span class="how" title="${esc(w.model)}">${esc(shortModel(w.model))}</span></li>`).join(""));
}

// setHydra switches it. What it changes beside itself: the send button, the thinking menu, Romulus & Remus.
function setHydra(on) {
  $("#chk-hydra").checked = on;
  try { localStorage.setItem(HYDRA_KEY, on ? "1" : ""); } catch { /* private mode */ }
  hydraChanged();
}
function hydraChanged() {
  syncHydra();
  if (typeof syncTwins === "function") syncTwins();
  if (S) refreshPickers();
  if (!chat.files.length) $("#prompt").placeholder = idlePlaceholder();
  composeCalls(); // the send button's face with it
  railSoon();
}

// hydraFirst is a run's block before Chimera has said anything: the message is on its way.
const hydraFirst = (text, better) => ({ hydra: true, title: text.replace(/\s+/g, " ").slice(0, 60), state: "working", began: new Date().toISOString(), steps: [],
  phases: [{ id: "cut", name: "Cut into pieces", of: 1 }, { id: "pieces", name: "The pieces" }, ...(better ? [1, 2, 3].map((n) => ({ id: `improve ${n}`, name: `Improve it, round ${n}` })) : []), { id: "join", name: "Put together" }] });

// sendHydra sends what's in the message box to all your computers. A message that's refused goes back into the box.
async function sendHydra(text) {
  const body = chatBody({ message: text, better: hydraBetter() }), ta = $("#prompt"), box = $("#messages"), base = chat.count, empty = !!box.querySelector(".chat-empty"), at = chat.current || "";
  delete body.twins;
  delete body.thinking;
  if (empty) { box.innerHTML = ""; chat.count = 0; }
  const mine = messageEl({ role: "user", content: text }, chat.count), el = messageEl({ role: "assistant", content: "", long_run: hydraFirst(text, body.better) }, chat.count + 1);
  box.append(mine, el);
  chat.count += 2;
  box.scrollTop = box.scrollHeight;
  ta.value = "";
  autosize();
  composeCalls();
  if (at) keepChatModel(); // the model it goes with stands for the chat
  chat.busy = { kind: "hydra", id: "starting" }; // the chat isn't looked at anew until it's there
  setBusy(true);
  let made = null, why = "";
  try { made = await api("POST", "/api/hydra", body); } catch (e) { why = e.message; }
  chat.busy = null;
  setBusy(false);
  const here = (chat.current || "") === at && mine.isConnected;
  if (!made) {
    if (here) { mine.remove(); el.remove(); chat.count = base; if (empty) renderMessages(null); }
    if (!ta.value) { ta.value = text; autosize(); composeCalls(); }
    toast(why, true);
    return;
  }
  await loadSessions();
  if (here) await openSession(made.id);
}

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
  hydraChanged();
}
