"use strict";

// plans.js: a plan in a reply, changed as a drawing. The user's ask (Dec 26 2026): an agent makes an outline, you drag its
// boxes about, and the agent works out from that what you want. "Change it as a drawing" under a reply that holds a plan
// (plan-read.js) opens the drawing board over the chat (plan_board.go: Excalidraw, sealed off from Chimera). Beside it stands
// what the model will be told, in sentences, as you go. They go into the message box; sending them is yours. The drawing is
// kept with the reply, so the board opens as you left it.

let planView = null; // the one that's open

// The plan in a finished reply, or null. Read once: a chat is drawn again and again.
function planOf(el, m) {
  if (!m || m.role !== "assistant" || m.status === "pending" || m.status === "error" || m.plugin || !m.content || el.dataset.index === undefined) return null;
  const before = el.previousElementSibling, asked = before && before._m && before._m.role === "user" ? before._m.content || "" : "";
  if (m._planOf !== m.content || m._planFor !== asked) {
    m._plan = planRead.readPlan(m.content, asked);
    m._planOf = m.content;
    m._planFor = asked;
  }
  return m._plan;
}
function planButton(el, m) {
  const b = $('[data-msg-act="plan"]', el);
  if (b) b.hidden = !planOf(el, m);
}
// A reply as a short mark, so a drawing kept for another version of it isn't used.
function planMark(s) {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193) >>> 0;
  return h.toString(16) + "-" + s.length;
}

function openPlan(el) {
  const m = el._m, plan = planOf(el, m), sid = m._session || chat.current;
  if (!plan || planView || !sid) return;
  const box = document.createElement("div");
  box.className = "overlay plan-view";
  box.innerHTML = `<div class="dialog plan-dlg" role="dialog" aria-modal="true" aria-labelledby="plan-title">
    <div class="plan-head"><div class="plan-titles"><h2 class="dialog-title" id="plan-title">${esc(plan.title || "The plan as a drawing")}</h2>
      <p class="fine">Drag a step to where it belongs, or beside another to do both at once. Double-click one to change its words.</p></div>
      <div class="plan-acts"><button type="button" class="btn quiet small" data-plan="over" disabled>Start over</button><button type="button" class="btn small" data-plan="close">Close</button></div></div>
    <div class="plan-body"><div class="plan-board"><iframe sandbox="allow-scripts" src="plan-board" title="The plan as a drawing"></iframe></div>
      <aside class="plan-told"><h3>What the model will be told</h3><div class="plan-said" aria-live="polite"><p class="fine">Nothing has changed yet.</p></div>
        <button type="button" class="btn primary" data-plan="tell" disabled>Put it in the message box</button></aside></div></div>`;
  document.body.appendChild(box);
  planView = { box, el, m, sid, index: Number(el.dataset.index), was: { ...plan, links: [], notes: [] }, now: null, frame: $("iframe", box), late: 0, saving: 0, elements: null, focus: document.activeElement };
  planView.late = setTimeout(() => { if (planView && !planView.now) planSaid(`<p class="err">The drawing board didn't open. Close this and try again.</p>`); }, 15000);
  box.addEventListener("click", (e) => {
    const b = e.target.closest("[data-plan]");
    if (!b) return;
    if (b.dataset.plan === "close") closePlan();
    else if (b.dataset.plan === "over") { keepDrawing(false); tellBoard({ type: "chimera-plan-open", plan }); }
    else if (b.dataset.plan === "tell") tellPlan();
  });
}
const tellBoard = (msg) => planView.frame.contentWindow.postMessage(msg, "*"); // an origin of its own has no name to send to
const planSaid = (html) => { $(".plan-said", planView.box).innerHTML = html; };

window.addEventListener("message", (e) => {
  if (!planView || e.source !== planView.frame.contentWindow || !e.data || typeof e.data.type !== "string") return;
  const v = planView, msg = e.data;
  if (msg.type === "chimera-plan-ready") {
    const kept = v.m.drawing && v.m.drawing.of === planMark(v.m.content) ? v.m.drawing.elements : null;
    tellBoard({ type: "chimera-plan-open", plan: planOf(v.el, v.m), elements: kept });
    v.frame.focus();
  } else if (msg.type === "chimera-plan-shown") clearTimeout(v.late);
  else if (msg.type === "chimera-plan-escape") closePlan();
  else if (msg.type === "chimera-plan-drawn" && planLike(msg.plan)) {
    clearTimeout(v.late);
    v.now = msg.plan;
    v.elements = Array.isArray(msg.elements) ? msg.elements : null;
    const c = planRead.planChanges(v.was, v.now), some = c.changes.length + c.unclear.length > 0;
    planSaid((c.changes.length ? `<ul>${c.changes.map((s) => `<li>${esc(s)}</li>`).join("")}</ul>` : some ? "" : `<p class="fine">Nothing has changed yet.</p>`) +
      (c.unclear.length ? `<h4>Not clear, so it will ask</h4><ul>${c.unclear.map((s) => `<li>${esc(s)}</li>`).join("")}</ul>` : "") +
      (v.now.other ? `<p class="fine">What's drawn by hand isn't told: only steps, arrows and notes are.</p>` : ""));
    for (const a of ["over", "tell"]) $(`[data-plan="${a}"]`, v.box).disabled = !some;
    keepDrawing(some);
  }
});
// What comes out of the board is only looked at once it has the shape of a plan.
const planLike = (p) => !!p && Array.isArray(p.rows) && p.rows.every((r) => Array.isArray(r) && r.every((s) => s && typeof s.id === "string" && typeof s.name === "string" && Array.isArray(s.lines) && s.lines.every((l) => typeof l === "string"))) &&
  Array.isArray(p.links) && p.links.every((l) => l && typeof l.from === "string" && typeof l.to === "string" && typeof l.words === "string") && Array.isArray(p.notes) && p.notes.every((n) => n && typeof n.id === "string" && typeof n.words === "string");

// Keeps the drawing with the reply, a moment after the last change; none for a plan that's as it was.
function keepDrawing(some, soon = false) {
  const v = planView, had = v.m.drawing ? v.m.drawing.elements : null;
  clearTimeout(v.saving);
  v.saving = 0;
  const drawing = some && v.elements ? { of: planMark(v.m.content), elements: v.elements } : null;
  if (!drawing && !had) return;
  v.save = () => {
    clearTimeout(v.saving);
    v.saving = 0;
    v.save = null;
    v.m.drawing = drawing;
    api("PUT", `/api/sessions/${encodeURIComponent(v.sid)}/messages/${v.index}/drawing`, drawing || { elements: null }).catch((e) => toast(`Your drawing isn't kept: ${e.message}`, true));
  };
  if (soon) v.save(); else v.saving = setTimeout(v.save, 900);
}
function closePlan() {
  const v = planView;
  if (!v) return;
  if (v.save) v.save();
  clearTimeout(v.late);
  planView = null;
  v.box.remove();
  if (v.focus && v.focus.isConnected) v.focus.focus();
}
// The changes go into the message box, to send as they are or with more words.
function tellPlan() {
  const v = planView, words = planRead.planMessage(v.was, v.now), p = $("#prompt"), typed = p.value.trim();
  closePlan();
  if (!words) return;
  p.value = !typed || typed.startsWith(words) ? typed || words : `${words}\n\n${typed}`; // what you had typed goes with it
  p.dispatchEvent(new Event("input", { bubbles: true }));
  p.focus();
  p.setSelectionRange(p.value.length, p.value.length);
}
document.addEventListener("keydown", (e) => { if (e.key === "Escape" && planView) { e.preventDefault(); e.stopPropagation(); closePlan(); } }, true);
