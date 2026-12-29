"use strict";

// long-run.js: the block of a long run (long_run.go): all of its computers in one, however many steps it takes (the user's
// asks, Dec 27 2026: "is it possible to move all the steps for these longer turn runs into 1 chat with the thinking drop
// down", and "the drop down plan that merges all the computers thinking into the one block"; approved as a mock-up on Dec
// 28). It looks like a long task's card: the run's phases are its numbered steps, each box grey until its step is done.
// Three levels: the steps; under a step its prompts, one row each, which are chats that the list leaves out; under a prompt
// its log (run-log.js). At the foot a row for each computer with its mark, which turns into what it's doing (marks.js). The
// whole can be minimized to one line. Loaded before app.js, whose fillAssistant draws the block with it.

const lrRunOf = (el) => (el._m && el._m._session) || chat.current || "";
const lrKey = (el, r = el._m.long_run) => (r.hydra ? `${lrRunOf(el)}@${r.began}` : lrRunOf(el)); // Hydra can have answered several messages of a chat (hydra.js)
const lrId = (s) => (s.from ? `${s.chat}@${s.from}` : s.chat); // a prompt's name: a chat that went on for something else holds several
const lrUis = new Map();  // what's open in a run's block, by the run
const lrRead = new Map(); // the prompts read, by their chat: { sess, at }, null for one that's gone
const lrNow = new Map();  // what each run's prompts are at now, by the run (GET /api/runs/{id}/now)
const LR_QUIET = 600;     // seconds without a prompt at work before the block says so
const LR_SHOWN = 40;      // how many prompts of a step stand there at first, the newest: a run has had 569 in one
let lrTimer = 0, lrBeat = 0;

// lrUi is what's open in a run's block. folded: null as long as nobody has said: then a run that's done is one line.
function lrUi(run) {
  if (!lrUis.has(run)) lrUis.set(run, { folded: null, steps: new Set(), prompts: new Set(), whole: new Set(), all: new Set() });
  return lrUis.get(run);
}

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
const lrTime = (s) => (s < 50 ? "less than a minute" : lrSpan(s));
// lrSpan is how long something took.
function lrSpan(s) {
  if (s < 59.5) return `${Math.max(1, Math.round(s))} s`;
  const m = Math.round(s / 60), rest = m % 60;
  return s < 5400 ? `${m} min` : `${Math.floor(m / 60)} h${rest ? ` ${rest} min` : ""}`;
}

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

// ---------- the steps ----------
// lrBlocks is a run's phases as the block's steps, each with its prompts. The rounds of one thing ("Critics, round 1",
// "Critics, round 2") are one step. What came without a phase of its own ("more") goes to the one at work when it began.
function lrBlocks(r) {
  const out = [], of = new Map(), phases = r.phases || [], loose = (p) => p.id === "more" && phases.length > 1;
  for (const p of phases) {
    if (loose(p)) continue;
    const m = /^(.*?)[,:]? *\bround (\d+)$/i.exec(p.name || ""), name = (m && m[1]) || p.name, last = out[out.length - 1];
    let b = m && m[1] && last && last.rounds && last.name === name ? last : null;
    if (!b) out.push(b = { id: p.id, name, rounds: m && m[1] ? 1 : 0, phases: [], prompts: [] }); else b.rounds++;
    b.phases.push(p);
    of.set(p.id, { b, round: m && m[1] ? +m[2] : 0 });
  }
  const last = new Map(); // by its chat, the prompt that was in it last: the next one begins where it ends
  for (const x of r.steps || []) {
    const s = { ...x }, was = last.get(s.chat), began = lrMs(s.began), p = of.has(s.phase) ? s.phase : (phases.filter((p) => !loose(p) && p.began && lrMs(p.began) <= began).pop() || phases[0] || {}).id, at = of.get(p);
    if (was && s.from) was.to = s.from;
    last.set(s.chat, s);
    if (!at) continue;
    if (at.round) s.round = at.round;
    at.b.prompts.push(s);
  }
  for (const b of out) {
    const at = b.phases.map((p) => lrStands(r, p)), times = (k) => b.phases.map((p) => lrMs(p[k])).filter(Boolean);
    b.stands = at.includes("now") || (r.state === "working" && at.includes("done") && at.includes("next")) ? "now" : at.includes("done") ? "done" : "next";
    b.of = Math.max(b.prompts.length, b.phases.reduce((n, p) => n + Math.max(p.of || 0, lrSteps(r, p.id).length), 0));
    b.over = b.prompts.filter(lrOver).length;
    b.failed = b.prompts.filter((s) => s.status === "failed").length;
    b.tokens = b.prompts.reduce((n, s) => n + (s.tokens || 0), 0);
    b.secs = times("began").length && times("ended").length ? (Math.max(...times("ended")) - Math.min(...times("began"))) / 1000 : 0;
    b.usual = b.phases.every((p) => p.usual_s) ? b.phases.reduce((n, p) => n + p.usual_s, 0) : 0;
    b.round = b.phases.filter((p) => p.began).length;
  }
  return out;
}

const lrHue = (s) => pileHue(s.device, "", s.local); // one colour for a computer, whichever of its models is at it
const lrName = (s) => `<span class="hl-who" style="${hueVars(lrHue(s))}">${esc(s.device)}</span>`;
const lrTokens = (list) => list.reduce((n, s) => n + (s.tokens || 0), 0);

// lrFar is what stands beside the title: how far it is and how long it still takes, or what it came to.
function lrFar(r, bs, folded, now = Date.now()) {
  const n = lrSums(r, now), on = n.devices > 1 ? ` on ${n.devices} computers` : "", all = lrTokens(r.steps || []), prompts = plural(n.steps, "prompt");
  if (r.state === "stopped") return `Stopped after ${lrTime(n.past)}: ${prompts}${on}`;
  if (r.state === "done") return [`Done: ${bs.length > 1 ? plural(bs.length, "step") : prompts}${on}`, r.folded ? "" : lrTime(n.past), all ? `${fmtNum(all)} tokens in total` : ""].filter(Boolean).join(" · ");
  const at = bs.filter((b) => b.stands === "now"), next = bs.find((b) => b.stands === "next"), i = bs.indexOf(at[0]) + 1;
  // Whatever leads it may be gone, or may be at something of its own: how long nothing has happened says so.
  const idle = n.steps && n.done === n.steps ? (now - Math.max(...r.steps.map((s) => lrMs(s.ended)))) / 1000 : 0;
  return [at.length ? `Step ${i} of ${bs.length}${folded ? `: ${at.map((b) => pileLower(b.name)).join(" and ")}` : ""}` : next ? (n.steps ? `Next: ${pileLower(next.name)}` : "Not begun yet") : n.steps ? "Every step is done" : "Not begun yet",
    folded || !n.steps ? "" : `${lrTime(n.past)} so far`, idle >= LR_QUIET ? `nothing for ${lrTime(idle)}` : n.says && n.left ? lrLeftWords(n.left, n.sure) : ""].filter(Boolean).join(" · ");
}

// lrStepHTML is a step's line: its box, its name, who had it, how far it is, and Show for its prompts.
function lrStepHTML(r, b, i, open, now = Date.now()) {
  const seen = new Map(b.prompts.filter((s) => s.device).map((s) => [s.device, s])), names = [...seen.values()].map(lrName), live = r.state === "working" && b.stands === "now";
  const on = names.length ? `On ${names.length > 1 ? `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}` : names[0]}` : "", left = live && b.phases.length === 1 ? lrLeft(r, b.phases[0], now) : 0;
  const says = b.stands === "done" ? [on, b.prompts.length ? plural(b.prompts.length, "prompt") : r.hydra ? "By Chimera, without a model" : plural(0, "prompt"), b.tokens ? `${fmtNum(b.tokens)} tokens` : "", b.secs ? lrSpan(b.secs) : ""]
    : live ? [on, b.rounds > 1 ? `round ${b.round} of ${b.rounds}` : "", `${fmtNum(b.over)} of ${plural(b.of, "prompt")} done`, left ? lrLeftWords(left) : ""]
    : r.state !== "working" ? ["Not reached"] : [i ? `After step ${i}` : "First", b.rounds > 1 ? plural(b.rounds, "round") : "", b.usual ? `usually ${lrTime(b.usual)}` : ""];
  const led = b.stands === "done" ? "ice" : live ? "wait pulse" : "wait", is = b.stands === "done" ? "done" : live ? "at work" : "not begun";
  return `<span class="led ${led}" role="img" aria-label="${is}"></span><div><b>${esc(b.name)}</b><span class="ssub">${says.filter(Boolean).join(", ")}${b.failed ? `, <span class="bad">${b.failed} failed</span>` : ""}</span></div>`
    + (b.prompts.length ? `<button type="button" class="link small" data-lr-step="${esc(b.id)}" aria-expanded="${open}" aria-label="${open ? "Hide" : "Show"} the prompts of ${esc(b.name)}">${open ? "Hide" : "Show"}</button>` : "");
}

// ---------- a step's prompts ----------
const LR_DOES = { reading: "reading", thinking: "thinking", writing: "writing", drawing: "drawing", modeling: "making 3D" };
// What a prompt is at now, else what it began with: a Head's picture stays drawing or making 3D.
const lrDoing = (s, now) => (now && now.doing) || s.doing || "writing";

// lrRows is a step's prompts, a row each. The same question to several computers ("Which plan is best") is one row.
function lrRows(b) {
  const out = [], by = new Map();
  for (const s of b.prompts) {
    const key = lrOver(s) ? `${s.title}\n${s.status}\n${s.round || 0}` : "", like = key && by.get(key);
    if (like) { like.push(s); continue; }
    const g = [s];
    out.push(g);
    if (key) by.set(key, g);
  }
  return out;
}

function lrRowHTML(g, open, now) {
  const s = g[0], live = !lrOver(s), doing = lrDoing(s, now[s.chat]), who = [...new Map(g.filter((x) => x.device).map((x) => [x.device, x])).values()];
  const hues = [...new Set(who.map(lrHue))].slice(0, 3).join(",") || MK_GREY;
  const pic = live ? markHTML("lr:" + s.device, "running", hues, doing, true) : markHTML("", s.status, s.status === "stopped" ? "#4a5157" : hues, "", false, { still: s.status === "failed" ? "failed" : s.status === "stopped" ? "rest" : s.doing || "writing" });
  let says = s.says || (s.status === "stopped" ? "called off" : "");
  if (g.length > 1) { // what most of them said, and how many
    const n = new Map();
    for (const x of g) if (x.says) n.set(x.says, (n.get(x.says) || 0) + 1);
    const best = [...n].sort((x, y) => y[1] - x[1])[0];
    says = best ? `${best[0]}, ${best[1]} of ${g.length}` : s.status === "stopped" ? `${g.length} called off` : s.status === "failed" ? `${g.length} failed` : plural(g.length, "answer");
  }
  const took = g.reduce((n, x) => n + (lrMs(x.ended) - lrMs(x.began)) / 1000, 0);
  return `<button type="button" class="lr-row" data-lr-prompt="${esc(lrId(s))}" aria-expanded="${open}">${pic}<span class="who">${who.map(lrName).join(" ")}</span><span class="t">${esc(s.title)}</span>`
    + `<span class="says${s.status === "failed" ? " bad" : ""}">${esc(live ? LR_DOES[doing] || "working" : s.status === "failed" ? says || "didn't come through" : says)}</span>`
    + (live ? `<span class="long" data-lr-began="${lrMs(s.began)}"></span>` : `<span class="long">${lrSpan(took)}</span>`) + (open ? "<i></i>" : '<i class="fold" aria-hidden="true"></i>') + "</button>";
}

// lrLog is the entries of a row's log: [its name, what it says, its computer's colour]. Several answers to one question stand under it once.
function lrLog(g, whole) {
  const wait = (words) => [["wait", `<p class="lr-dim">${words}</p>`]], first = g[0], read = g.map((s) => lrRead.get(s.chat));
  if (read.every((x) => x === undefined)) return wait("Opening…");
  if (read.every((x) => x === null)) return wait("That prompt's chat is no longer there.");
  const out = [], put = (e, s, i, who) => out.push([`${lrId(s)}:${i}`, rlHTML(e, `${lrId(s)}:${i}`, lrHue(s), whole.has(`${lrId(s)}:${i}`), who), lrHue(s)]), of = (i) => (read[i] ? rlEntries(read[i].sess, g[i].doing, g[i].from, g[i].to) : []);
  if (g.length === 1) of(0).forEach((e, i) => put(e, first, i));
  else {
    let asked = "";
    g.forEach((s, k) => of(k).forEach((e, i) => {
      if (e.kind !== "asked") put(e, s, i, e.kind === "said" || e.kind === "wrote" ? lrName(s) : "");
      else if (e.text !== asked) { asked = e.text; put(e, s, i); }
    }));
  }
  if (g.length === 1) out.push(["more", `<button type="button" class="link small" data-lr-chat="${esc(first.chat)}">Open as a chat</button>`]);
  return out;
}

async function lrLoad(id) {
  try {
    const sess = await api("GET", `/api/sessions/${encodeURIComponent(id)}`);
    for (const m of sess.messages || []) m._session = id;
    lrRead.set(id, { sess, at: Date.now() });
  } catch (e) { if (e.status === 404) lrRead.set(id, null); }
}
// lrFresh is whether a prompt's chat has been read since anything last changed in it.
const lrFresh = (s) => { const x = lrRead.get(s.chat); return x === null || (!!x && lrOver(s) && x.at >= lrMs(s.ended) + 1500); };

// ---------- the computers ----------
// lrWho is the computers of a run in the order they came to it, each with what it's at.
function lrWho(r) {
  const who = new Map();
  for (const s of r.steps || []) {
    if (!s.device) continue;
    if (!who.has(s.device)) who.set(s.device, { name: s.device, device: s.device, model: s.model, local: s.local, done: 0, tokens: 0, at: null });
    const w = who.get(s.device);
    if (s.status === "running") { w.at = s; w.model = s.model || w.model; } else if (s.status === "done") { w.done++; w.tokens += s.tokens || 0; }
  }
  return [...who.values()];
}
function lrComputers(r, now = {}, bs = lrBlocks(r)) {
  const live = r.state === "working", who = lrWho(r), name = (s) => (bs.find((b) => b.prompts.some((x) => lrId(x) === lrId(s))) || {}).name || "";
  if (!who.length) return "";
  const at = who.filter((w) => w.at).length;
  let h = `<div class="helpers-head">${chi("pool")}<b>Computers</b><span class="helpers-sum">${esc(live ? `${at} of ${who.length} at work` : plural(who.length, "computer"))}</span></div>`;
  for (const w of who) {
    const s = live ? w.at : null, n = s && now[s.chat], doing = s ? lrDoing(s, n) : "";
    h += helperRowHTML("lr:" + w.name, !live ? "done" : s ? "running" : "waiting", lrHue(w), helperWho(w.name, w.model), {
      name: s ? name(s) : "", words: !live ? plural(w.done, "prompt") : s ? LR_DOES[doing] || "working" : "free", live, doing, began: s ? lrMs(s.began) : 0, mark: live ? undefined : { still: "rest" },
      does: s ? s.title : live ? "Waits for the next step" : `${w.tokens ? `${fmtNum(w.tokens)} tokens` : "Its part is done"}`,
      fact: live ? `${w.done} done` : "" }, "");
  }
  return h;
}

// ---------- on the page ----------
// lrPut changes a part of the block only where it's different. Who goes by keyboard keeps their place.
function lrPut(box, html, key = html) {
  if (box._html === key) return false;
  const on = document.activeElement, had = on && box.contains(on) && on.matches(":focus-visible") && Object.entries(on.dataset)[0];
  box._html = key;
  box.innerHTML = html;
  const b = had && [...box.querySelectorAll("button")].find((x) => x.dataset[had[0]] === had[1]);
  if (b) b.focus({ preventScroll: true });
  return true;
}
// lrKids has box hold a node for each of list, [key, how it's filled], in that order: those that are there stay.
function lrKids(box, list, make) {
  const had = new Map([...box.children].map((x) => [x._key, x]));
  list.forEach(([key, fill], i) => {
    let x = had.get(key);
    if (x) had.delete(key); else { x = make(key); x._key = key; }
    if (box.children[i] !== x) box.insertBefore(x, box.children[i] || null);
    fill(x);
  });
  for (const x of had.values()) x.remove();
}
const lrDiv = (cls = "") => () => { const d = document.createElement("div"); if (cls) d.className = cls; return d; };

// lrLine is the computers in the block's one line when it's minimized, where their names don't stand: each takes turns
// between itself, a laptop or a desktop with what it's doing on its screen, and the mark (the user's ask, Dec 28 2026).
function lrLine(r, now = {}) {
  return `<span class="lr-few">${lrWho(r).map((w) => `<span title="${esc(`${w.name}: ${w.at ? w.at.title : "free"}`)}"${w.at ? "" : ' class="free"'}>${markHTML("line:" + w.name, w.at ? "running" : "waiting", lrHue(w), w.at ? lrDoing(w.at, now[w.at.chat]) : "", true, { pool: "line", kind: helperWho(w.name, "").icon })}</span>`).join("")}</span>`;
}

// lrDraw draws a run's block into its message. What's open in it stays open, and a log only changes where something came.
function lrDraw(el, m) {
  const r = m.long_run, run = lrRunOf(el), plan = $(".plan", el), live = r.state === "working", now = Date.now(), ui = lrUi(lrKey(el, r)), at = (lrNow.get(run) || {}).steps || {};
  if (!plan) return;
  const folded = ui.folded === null ? r.state === "done" : ui.folded, bs = lrBlocks(r);
  if (!$(".lr-in", plan)) plan.innerHTML = '<div class="plan-head"><span class="lr-logo" aria-hidden="true" hidden></span><div class="lr-head"></div></div><div class="lr-in"><p class="plan-summary" hidden></p><ol class="steps"></ol><div class="helpers lr-who" hidden></div></div>';
  plan.hidden = false;
  el.classList.add("long-run");
  syncMark($(".lr-logo", plan), live);
  const title = r.title || (chat.sess && chat.sess.id === run && chat.sess.title) || "Long run", few = folded && live ? lrLine(r, at) : "";
  lrPut($(".lr-head", plan), `${live ? "" : `<i class="fold${folded ? "" : " down"}" aria-hidden="true"></i>`}<span class="plan-title">${esc(title)}</span><span class="plan-phase">${esc(lrFar(r, bs, folded, now))}</span>${few}
    <span class="lr-acts">${live ? '<button type="button" class="lr-stop" data-lr-stop>Stop</button>' : ""}<button type="button" class="lr-do" data-lr-fold aria-expanded="${!folded}">${folded ? "Show" : "Minimize"}</button></span>`);
  $(".lr-in", plan).hidden = folded;
  if (!folded) {
    setHTML($(".plan-summary", plan), esc(r.says || ""));
    $(".plan-summary", plan).hidden = !r.says;
    lrKids($(".steps", plan), bs.map((b, i) => [b.id, (li) => {
      const open = ui.steps.has(b.id);
      li.className = b.stands;
      const box = li._box;
      if (lrPut(li, lrStepHTML(r, b, i, open, now)) && box) li.append(box);
      if (!open) { if (box) { box.remove(); li._box = null; } return; }
      if (!box) li.append(li._box = lrDiv("lr-prompts")());
      lrPrompts(li._box, b, ui, at);
    }]), () => document.createElement("li"));
    const rows = lrComputers(r, at, bs), box = $(".helpers", plan);
    box.hidden = !rows;
    lrPut(box, rows, rows.replace(/(data-say="[^"]*">)[^<]*/g, "$1")); // its clocks go on by themselves
  }
  lrClocks(plan);
  playMarks();
  playHelperClocks();
  if (live) lrWatch();
}

// lrPrompts fills a step that's open: a row for each prompt, the rounds apart, and under one that's open its log.
function lrPrompts(box, b, ui, at) {
  const all = lrRows(b), list = [], hidden = ui.all.has(b.id) ? 0 : all.length - LR_SHOWN;
  if (hidden > 0) list.push(["all", (x) => lrPut(x, `<button type="button" class="link small" data-lr-all="${esc(b.id)}">Show the ${hidden > 1 ? `${fmtNum(hidden)} prompts` : "one"} before these</button>`)]);
  let round = 0;
  for (const g of all.slice(Math.max(0, hidden))) {
    if (g[0].round && g[0].round !== round) { round = g[0].round; const n = round; list.push([`round ${n}`, (x) => lrPut(x, `<div class="lr-round">Round ${n}</div>`)]); }
    const open = g.some((s) => ui.prompts.has(lrId(s)));
    list.push([lrId(g[0]), (x) => {
      if (!x.firstChild) x.append(lrDiv()());
      lrPut(x.firstChild, lrRowHTML(g, open, at));
      let log = x.children[1];
      if (!open) { if (log) log.remove(); return; }
      if (!log) { x.append(log = lrDiv("lr-log")()); log.style.cssText = hueVars(lrHue(g[0])); }
      lrKids(log, lrLog(g, ui.whole).map(([key, html, hue]) => [key, (e) => { if (lrPut(e, html)) watchModels(e); if (hue) e.style.cssText = hueVars(hue); }]), (key) => lrDiv(key === "more" ? "lr-more" : key === "wait" ? "" : "rl")());
    }]);
  }
  lrKids(box, list, lrDiv());
}

const lrCards = () => $$("#messages > .msg.long-run").filter((el) => el._m && el._m.long_run);
function lrDrawAll() { for (const el of lrCards()) lrDraw(el, el._m); }
function lrClocks(root) { for (const t of $$("[data-lr-began]", root)) setText(t, lrSpan((Date.now() - t.dataset.lrBegan) / 1000)); }

// lrOpened is the prompts of a run whose logs are open.
function lrOpened(r, key) {
  const ui = lrUi(key);
  return ui.prompts.size ? lrBlocks(r).filter((b) => ui.steps.has(b.id)).flatMap(lrRows).filter((g) => g.some((s) => ui.prompts.has(lrId(s)))).flat() : [];
}
async function lrReadOpen(el) {
  const todo = lrOpened(el._m.long_run, lrKey(el)).filter((s) => !lrFresh(s)).slice(0, 24);
  await Promise.all(todo.map((s) => lrLoad(s.chat)));
  if (todo.length) lrDraw(el, el._m);
}

// While a run that's going on is in sight its clocks go on, and every other second what its prompts are at is asked, and
// the open ones read again.
function lrWatch() { if (!lrTimer) lrTimer = setTimeout(lrLook, 1000); }
async function lrLook() {
  const live = lrCards().filter((el) => el._m.long_run.state === "working");
  if (live.length && !document.hidden && view === "chat") {
    for (const el of live) {
      lrClocks(el);
      if (lrBeat % 2) continue;
      const run = lrRunOf(el);
      try { lrNow.set(run, await api("GET", `/api/runs/${encodeURIComponent(run)}/now`)); } catch { /* asked again in a moment */ }
      lrDraw(el, el._m);
      await lrReadOpen(el);
    }
    lrBeat++;
  }
  lrTimer = 0;
  if (live.length) lrWatch();
}

// fillLongRun fills a run's message: the block, and under it what it came to, which is drawn once for each version: a page
// that plays there goes on playing while the block above it changes.
function fillLongRun(el, m) {
  setNote(el, m.note);
  lrDraw(el, m);
  const body = $(".body", el), tools = $(".msg-tools", el), r = m.long_run, held = afterWeb(el, m);
  const key = JSON.stringify([m.content || "", r.made || 0, r.state === "working", held, (m.files || []).map((f) => [f.id, f.was || ""])]);
  if (el._lrMade !== key) {
    const on = new Set($$(".pagefile", body).filter((x) => x.dataset.shown).map((x) => x.dataset.pagePath)); // one you had it show stays, as it is now
    el._lrMade = key;
    body.innerHTML = (m.content ? md(m.content) : "") + pagesHTML(m, held) + filesHTML(m);
    for (const x of $$(".pagefile", body)) if (on.has(x.dataset.pagePath) && x.dataset.preview === "manual") { x.dataset.shown = "1"; showPreview(x); }
    watchPreviews(body);
    watchModels(body);
  }
  tools.hidden = !m.content;
  $('[data-msg-act="regen"]', tools).hidden = true;
  $(".meta", el).textContent = "";
}

const lrFlip = (set, x) => (set.has(x) ? set.delete(x) : set.add(x));
document.addEventListener("click", async (ev) => {
  const t = ev.target.closest && ev.target.closest("[data-lr-run], .long-run .plan button, .long-run .lr-who summary");
  if (!t) return;
  const el = t.closest(".msg"), d = t.dataset;
  if (d.lrRun !== undefined) { openSession(d.lrRun); return; }
  if (!el || !el._m || !el._m.long_run) return;
  const r = el._m.long_run, run = lrRunOf(el), ui = lrUi(lrKey(el)), keys = t.matches(":focus-visible");
  let to = null;
  if (t.matches("summary")) { // a computer: the prompt it's at, or the last one it had
    ev.preventDefault();
    const name = t.parentElement.dataset.helper.slice(3), of = (r.steps || []).filter((s) => s.device === name), s = of.filter((x) => x.status === "running").pop() || of.pop(), b = s && lrBlocks(r).find((x) => x.prompts.some((y) => lrId(y) === lrId(s)));
    if (!b) return;
    ui.steps.add(b.id);
    ui.prompts.add(lrId(s));
    to = lrId(s);
  } else if (d.lrFold !== undefined) ui.folded = !(ui.folded === null ? r.state === "done" : ui.folded);
  else if (d.lrStep) lrFlip(ui.steps, d.lrStep);
  else if (d.lrAll) ui.all.add(d.lrAll);
  else if (d.lrWhole) ui.whole.add(d.lrWhole);
  else if (d.lrChat) { openSession(d.lrChat); return; }
  else if (d.lrPrompt) {
    const g = lrBlocks(r).flatMap(lrRows).find((x) => x.some((s) => lrId(s) === d.lrPrompt)) || [], open = g.some((s) => ui.prompts.has(lrId(s)));
    for (const s of g) if (open) ui.prompts.delete(lrId(s));
    if (!open) ui.prompts.add(d.lrPrompt);
  } else if (d.lrStop !== undefined) {
    if (!confirm("Stop this run? What its computers are writing now ends, and nothing more is begun. What's done stays here.")) return;
    try { await api("POST", `/api/runs/${encodeURIComponent(run)}/stop`); } catch (e) { toast(e.message, true); }
    return;
  } else return;
  lrDraw(el, el._m);
  lrReadOpen(el);
  if (to) {
    const row = $$("[data-lr-prompt]", el).find((x) => lrBlocks(r).flatMap(lrRows).some((g) => lrId(g[0]) === x.dataset.lrPrompt && g.some((s) => lrId(s) === to)));
    if (row) { row.scrollIntoView({ block: "nearest" }); if (keys) row.focus({ preventScroll: true }); }
  }
});
