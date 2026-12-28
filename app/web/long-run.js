"use strict";

// long-run.js: the card of a long run (long_run.go; the user's ask, Dec 27 2026: "is it possible to move all the steps
// for these longer turn runs into 1 chat with the thinking drop down and maybe like a turn phase for its planning so
// users can kinda estimate where its at?"). One chat for all of its steps, each of which is a chat of its own that the
// list leaves out. A row for each phase: its lights, one for each step in the colour of the computer that had it
// (pile.js), how many are done, and about how long is left. Under it a row for each computer, with the small screen of
// what it's at (screens.js). A click on a light or a computer opens the step: what it was asked, its thinking, and what it
// wrote. Loaded before app.js, whose fillAssistant draws the card with it.

const lrRunOf = (el) => (el._m && el._m._session) || chat.current || "";
const lrOpen = new Map(); // the step that's open, by its run
const lrRead = new Map(); // the steps read, by their chat: { sess, at }
const lrNow = new Map();  // what each run's steps are at now, by the run (GET /api/runs/{id}/now)
const LR_EVERY = 2000;    // how often that's asked while a run that's going on is in sight
const LR_QUIET = 600;     // seconds without a step at work before the card says so
let lrTimer = 0;

// ---------- the numbers ----------
const lrMs = (t) => (t ? Date.parse(t) || 0 : 0);
const lrOver = (s) => s.status !== "running";
const lrSteps = (r, id) => (r.steps || []).filter((s) => s.phase === id);

// lrLeft is about how many seconds a phase still takes: from its own steps once two are done and it's known how many
// there are, else from how long it took in earlier runs of its kind. Null when nobody can say.
function lrLeft(r, p, now) {
  if (p.ended || r.state !== "working") return 0;
  if (!p.began) return p.usual_s || null;
  const steps = lrSteps(r, p.id), done = steps.filter(lrOver).length, past = (now - lrMs(p.began)) / 1000;
  if (p.of && done >= p.of && done === steps.length) return 0;
  if (p.of && done >= 2) return (past / done) * Math.max(1, p.of - done);
  return p.usual_s ? Math.max(20, p.usual_s - past) : null;
}
// lrLeftWords is what's left of it, in words.
const lrLeftWords = (s, sure = true) => (s < 50 ? "less than a minute left" : `${sure ? "about" : "at least"} ${lrTime(s)} left`);
const lrTime = (s) => (s < 50 ? "less than a minute" : s < 5400 ? `${Math.max(1, Math.round(s / 60))} min` : `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min`);

// lrStands is a phase's place: done, now or next.
function lrStands(r, p) {
  if (!p.began) return "next";
  if (r.state !== "working" || p.ended) return "done";
  const steps = lrSteps(r, p.id);
  return p.of && steps.length >= p.of && steps.every(lrOver) ? "done" : "now";
}

// lrSums is a run in numbers.
function lrSums(r, now = Date.now()) {
  const steps = r.steps || [], ps = r.phases || [], at = ps.map((p) => ({ p, stands: lrStands(r, p), left: lrLeft(r, p, now) }));
  const open = at.filter((x) => x.stands !== "done"), known = open.filter((x) => x.left !== null);
  const left = known.reduce((n, x) => n + x.left, 0), past = ((r.ended ? lrMs(r.ended) : now) - lrMs(r.began)) / 1000;
  return { at, steps: steps.length, done: steps.filter(lrOver).length, devices: new Set(steps.map((s) => s.device).filter(Boolean)).size,
    past, left, sure: known.length === open.length, says: known.length > 0,
    share: r.state !== "working" ? 1 : known.length === open.length && past + left > 0 ? past / (past + left) : ps.length ? at.filter((x) => x.stands === "done").length / ps.length : 0 };
}

// lrHead is what the card's first line says: its title, and what's beside it.
function lrHead(r, now = Date.now()) {
  const n = lrSums(r, now), on = n.devices > 1 ? ` on ${n.devices} computers` : "", steps = plural(n.steps, "step");
  if (r.state === "stopped") return { title: "Stopped", words: `after ${lrTime(n.past)}: ${steps}${on}` };
  if (r.state === "done") return { title: "Done", words: r.folded ? `${steps}${on}` : `in ${lrTime(n.past)}: ${steps}${on}` };
  const now_ = n.at.filter((x) => x.stands === "now"), i = n.at.findIndex((x) => x.stands === "now");
  const next = n.at.find((x) => x.stands === "next"), which = now_.length ? now_.map((x) => x.p.name).join(" and ") : next ? `Next: ${next.p.name}` : n.steps ? "Every step is done" : "Not begun yet";
  // Whatever leads it may be gone, or may be at something of its own: how long nothing has happened says so.
  const idle = n.steps && n.done === n.steps ? (now - Math.max(...r.steps.map((s) => lrMs(s.ended)))) / 1000 : 0;
  return { title: now_.length === 1 ? `Phase ${i + 1} of ${n.at.length}: ${which}` : which,
    words: [`${fmtNum(n.done)} of ${fmtNum(n.steps)} steps done`, `${lrTime(n.past)} so far`, idle >= LR_QUIET ? `nothing for ${lrTime(idle)}` : n.says && n.left ? lrLeftWords(n.left, n.sure) : ""].filter(Boolean).join(" · ") };
}

// ---------- the phases and their lights ----------
const LR_LED = { running: "ice pulse", done: "ice", failed: "brick", stopped: "off" };
function lrSays(s) {
  const on = s.device ? ` on ${s.device}` : "", took = s.ended ? `, ${fmtDur((lrMs(s.ended) - lrMs(s.began)) / 1000)}` : "";
  const how = { running: "going on", done: "done", failed: "didn't come through", stopped: "called off" }[s.status] || s.status;
  return `${s.title}: ${how}${on}${took}${s.says ? `. ${s.says}` : ""}`;
}
function lrLights(steps, open) {
  return steps.map((s) => {
    const says = lrSays(s), hue = s.device && (s.status === "done" || s.status === "running") ? ` style="${hueVars(pileHue(s.device, s.model, s.local))};--lc:rgb(var(--h))"` : "";
    return `<button type="button" class="pile-light${open === s.chat ? " on" : ""}" data-lr-step="${esc(s.chat)}" title="${esc(says)}" aria-label="${esc(says)}" aria-expanded="${open === s.chat}"><span class="led ${LR_LED[s.status] || "off"}"${hue}></span></button>`;
  }).join("");
}
function lrPhases(r, open, now = Date.now()) {
  return lrSums(r, now).at.map(({ p, stands, left }) => {
    const steps = lrSteps(r, p.id), done = steps.filter(lrOver).length, bits = [];
    if (steps.length || p.of) bits.push(p.of && stands !== "done" ? `${fmtNum(done)} of ${fmtNum(Math.max(p.of, steps.length))}` : steps.length ? fmtNum(steps.length) : "");
    if (stands === "done" && p.began && p.ended) bits.push(lrTime((lrMs(p.ended) - lrMs(p.began)) / 1000));
    else if (stands === "now" && left) bits.push(lrLeftWords(left));
    else if (stands === "next" && r.state !== "working") bits.splice(0, 9, "not reached");
    else if (stands === "next" && p.usual_s) bits.push(`usually ${lrTime(p.usual_s)}`);
    return `<li class="${stands}"><span class="lr-mark" aria-hidden="true"></span><b>${esc(p.name)}</b><span class="lr-n">${esc(bits.filter(Boolean).join(" · "))}</span>${steps.length ? `<span class="pile-lights">${lrLights(steps, open)}</span>` : ""}</li>`;
  }).join("");
}

// ---------- the computers ----------
// lrWho is the computers of a run in the order they came to it, each with what it's at.
function lrWho(r) {
  const who = new Map();
  for (const s of r.steps || []) {
    if (!s.device) continue;
    if (!who.has(s.device)) who.set(s.device, { name: s.device, model: s.model, local: s.local, done: 0, tokens: 0, at: null });
    const w = who.get(s.device);
    if (s.status === "running") { w.at = s; w.model = s.model || w.model; } else if (s.status === "done") { w.done++; w.tokens += s.tokens || 0; }
  }
  return [...who.values()];
}
const LR_DOES = { reading: "reading", thinking: "thinking", writing: "writing", drawing: "drawing", modeling: "making 3D" };
// What a step is at now, else what it began with: a Head's picture stays drawing or making 3D.
const lrDoing = (s, now) => (now && now.doing) || s.doing || "writing";
function lrComputers(r, now = {}) {
  const live = r.state === "working", who = lrWho(r), names = Object.fromEntries((r.phases || []).map((p) => [p.id, p.name]));
  if (!who.length) return "";
  const at = who.filter((w) => w.at).length;
  let h = `<div class="helpers-head">${chi("pool")}<b>Computers</b><span class="helpers-sum">${esc(live ? `${at} of ${who.length} at work` : plural(who.length, "computer"))}</span></div>`;
  for (const w of who) {
    const s = live ? w.at : null, n = s && now[s.chat], hue = pileHue(w.name, w.model, w.local), doing = s ? lrDoing(s, n) : "";
    h += helperRowHTML("lr:" + w.name, !live ? "done" : s ? "running" : "waiting", hue, helperWho(w.name, w.model), {
      name: s ? names[s.phase] || "" : "", words: !live ? plural(w.done, "step") : s ? LR_DOES[doing] || "working" : "free", live, doing, began: s ? lrMs(s.began) : 0,
      does: s ? s.title : live ? "Waits for the next step" : `${w.tokens ? `${fmtNum(w.tokens)} tokens` : "Its part is done"}`,
      fact: live ? `${w.done} done` : "" }, "");
  }
  return h;
}

// ---------- the step that's open ----------
const lrStep = (r, id) => (r.steps || []).find((s) => s.chat === id);
function lrTurn(m, i, all) {
  if (m.role === "user") {
    const letters = (m.content || "").length;
    return `<details class="att-told lr-asked"><summary>${i ? "What it was told then" : "What it was asked"} (${fmtNum(letters)} letters)</summary><pre>${esc(m.content || "")}</pre></details>${attachedHTML(m)}`;
  }
  const think = m.thinking ? `<details class="think"><summary><span class="think-title">${m.think_s >= 1 ? `Thought for ${fmtDur(m.think_s)}` : m.status === "pending" && !m.content ? "Thinking…" : "Its thinking"}</span><span class="think-time">about ${fmtNum(Math.round(m.thinking.length / 4))} tokens</span>${FOLD_DO}</summary><div class="think-body">${esc(m.thinking)}</div></details>` : "";
  const err = m.status === "error" ? `<p class="err">${esc(m.error || "Something went wrong.")}</p>` : m.status === "cancelled" ? '<p class="lr-dim">Called off: somebody else was quicker, or it was stopped.</p>' : "";
  const last = i === all.length - 1, words = m.content ? md(m.content) : m.status === "pending" && !m.thinking ? '<p class="lr-dim">Reading what it was asked…</p>' : "";
  return `${think}<div class="lr-said${last ? "" : " before"}">${words}${err}</div>${filesHTML(m)}`;
}
function lrStepHTML(r, id) {
  const s = lrStep(r, id), read = lrRead.get(id);
  if (!s) return "";
  const took = ((s.ended ? lrMs(s.ended) : Date.now()) - lrMs(s.began)) / 1000;
  const sub = [s.model ? `with ${s.model}` : "", s.ended ? fmtDur(took) : "", s.tokens ? `${fmtNum(s.tokens)} tokens` : "", s.turns > 1 ? `${s.turns} replies` : ""].filter(Boolean).join(", ");
  const turns = read ? (read.sess.messages || []) : [];
  return `<div class="lr-step-head"><b>${esc(s.title)}</b><span class="grow"></span><button type="button" class="link small" data-lr-chat="${esc(id)}">Open as a chat</button><button type="button" class="link small" data-lr-hide>Hide</button>
    <span class="ssub">${s.device ? pileName(s.device, s.model, s.local) : ""} ${esc(sub)}${s.says ? ` · ${esc(s.says)}` : ""}</span></div>
    <div class="lr-turns">${read ? turns.map(lrTurn).join("") : read === null ? '<p class="lr-dim">That step is no longer there.</p>' : '<p class="lr-dim">Opening…</p>'}</div>`;
}
async function lrLoad(id) {
  try {
    const sess = await api("GET", `/api/sessions/${encodeURIComponent(id)}`);
    for (const m of sess.messages || []) m._session = id;
    lrRead.set(id, { sess, at: Date.now() });
  } catch (e) { if (e.status === 404) lrRead.set(id, null); }
  lrDrawAll();
}

// ---------- on the page ----------
// lrDraw draws a run's card into its message. What's open in it stays open, and where you are in its text.
function lrDraw(el, m) {
  const r = m.long_run, run = lrRunOf(el), plan = $(".plan", el), box = $(".helpers", el), live = r.state === "working", now = Date.now();
  if (!plan) return;
  if (!$(".lr-phases", plan)) plan.innerHTML = '<div class="plan-head lr-head"></div><div class="lr-bar" aria-hidden="true"><span></span></div><p class="plan-summary" hidden></p><ol class="lr-phases"></ol><div class="lr-step" hidden></div>';
  plan.hidden = false;
  el.classList.add("long-run");
  let open = lrOpen.get(run) || "";
  if (open && !lrStep(r, open)) { open = ""; lrOpen.delete(run); }
  const h = lrHead(r, now);
  setHTML($(".lr-head", plan), `${live ? '<span class="led ice pulse"></span>' : ""}<span class="plan-title">${esc(h.title)}</span><span class="plan-phase">${esc(h.words)}</span>${live ? '<button type="button" class="link small lr-stop" data-lr-stop>Stop</button>' : ""}`);
  $(".lr-bar > span", plan).style.width = `${(100 * lrSums(r, now).share).toFixed(1)}%`;
  $(".lr-bar", plan).hidden = !live;
  setHTML($(".plan-summary", plan), esc(r.says || ""));
  $(".plan-summary", plan).hidden = !r.says;
  setHTML($(".lr-phases", plan), lrPhases(r, open, now));
  const pane = $(".lr-step", plan);
  pane.hidden = !open;
  if (open) {
    const kept = new Map($$("details", pane).map((d, i) => [i, d.open])), was = pane.dataset.step === open, turns = $(".lr-turns", pane);
    const at = turns ? turns.scrollTop : 0, end = turns ? turns.scrollHeight - turns.scrollTop - turns.clientHeight < 40 : false, html = lrStepHTML(r, open);
    if (pane._html !== html) {
      pane._html = html;
      pane.innerHTML = html;
      pane.dataset.step = open;
      if (was) $$("details", pane).forEach((d, i) => { if (kept.has(i)) d.open = kept.get(i); });
      const s = lrStep(r, open), t = $(".lr-turns", pane);
      if (t) t.scrollTop = was ? (end && s.status === "running" ? t.scrollHeight : at) : 0;
      watchModels(pane);
    }
  } else { pane._html = ""; pane.innerHTML = ""; }
  if (box) {
    const rows = lrComputers(r, (lrNow.get(run) || {}).steps || {});
    box.hidden = !rows;
    box.classList.add("lr-who");
    if (box._key !== rows) { box._key = rows; box.innerHTML = rows; }
    playScreens();
    playHelperClocks();
  }
  if (live) lrWatch();
}
const lrCards = () => $$("#messages > .msg.long-run").filter((el) => el._m && el._m.long_run);
function lrDrawAll() { for (const el of lrCards()) lrDraw(el, el._m); }

// While a run that's going on is in sight, what its steps are at is asked every two seconds, and the open step read again.
function lrWatch() { if (!lrTimer) lrTimer = setTimeout(lrLook, LR_EVERY); }
async function lrLook() {
  lrTimer = 0;
  const live = lrCards().filter((el) => el._m.long_run.state === "working");
  if (!live.length) return;
  if (!document.hidden && view === "chat") {
    for (const el of live) {
      const run = lrRunOf(el), open = lrOpen.get(run), s = open && lrStep(el._m.long_run, open), read = open && lrRead.get(open);
      try { lrNow.set(run, await api("GET", `/api/runs/${encodeURIComponent(run)}/now`)); } catch { /* asked again in a moment */ }
      if (s && (s.status === "running" || (read && read.at < lrMs(s.ended) + 1500))) await lrLoad(open);
    }
    lrDrawAll();
  }
  lrWatch();
}

// fillLongRun fills a run's message: the card, and under it what it came to.
function fillLongRun(el, m) {
  setNote(el, m.note);
  lrDraw(el, m);
  const body = $(".body", el), tools = $(".msg-tools", el);
  setHTML(body, m.content ? md(m.content) : "");
  tools.hidden = !m.content;
  $('[data-msg-act="regen"]', tools).hidden = true;
  $(".meta", el).textContent = "";
}

function lrShow(el, id) {
  const run = lrRunOf(el);
  if (!id || lrOpen.get(run) === id) lrOpen.delete(run);
  else {
    lrOpen.set(run, id);
    const s = lrStep(el._m.long_run, id), read = lrRead.get(id);
    if (!read || s.status === "running" || read.at < lrMs(s.ended)) lrLoad(id);
  }
  lrDraw(el, el._m);
  const pane = $(".lr-step", el);
  if (id && !pane.hidden) pane.scrollIntoView({ block: "nearest" });
}

document.addEventListener("click", async (ev) => {
  const t = ev.target.closest && ev.target.closest("[data-lr-step], [data-lr-hide], [data-lr-chat], [data-lr-stop], [data-lr-run], .helpers.lr-who summary");
  if (!t) return;
  const el = t.closest(".msg");
  if (t.dataset.lrRun !== undefined) { openSession(t.dataset.lrRun); return; }
  if (!el || !el._m || !el._m.long_run) return;
  if (t.matches("summary")) { // a computer: the step it's at, or the last one it had
    ev.preventDefault();
    const name = t.parentElement.dataset.helper.slice(3), of = (el._m.long_run.steps || []).filter((s) => s.device === name), s = of.filter((x) => x.status === "running").pop() || of.pop();
    if (s) lrShow(el, s.chat);
  } else if (t.dataset.lrStep) lrShow(el, t.dataset.lrStep);
  else if (t.dataset.lrHide !== undefined) lrShow(el, "");
  else if (t.dataset.lrChat) openSession(t.dataset.lrChat);
  else if (t.dataset.lrStop !== undefined) {
    if (!confirm("Stop this run? What its steps are writing now ends, and nothing more is begun. What's done stays here.")) return;
    try { await api("POST", `/api/runs/${encodeURIComponent(lrRunOf(el))}/stop`); } catch (e) { toast(e.message, true); }
  }
});
