// Romulus & Remus (twins.go): two agents that take turns on a message. Romulus writes the reply, Chimera runs what
// he made, and Remus tries it out with checks of what was asked for, or goes over it with fresh eyes; Romulus puts
// right what came of it. Here are the switch in Session → Model with its badge by the message box, and the panel under
// a reply: who the two were, whose turn it is, what was found and what became of it.

const TWINS_KEY = "chimera.twins"; // how the switch was last left
const twinsOn = () => $("#chk-twins").checked && !$("#twins-set").hidden;

// syncTwins shows the switch as it stands. With Hydra on nobody goes over the whole of it but Hydra, so it's away then.
function syncTwins() {
  $("#twins-set").hidden = hydraOn();
  $("#twins-note").hidden = !twinsOn();
  $("#twins-badge").hidden = !twinsOn();
}

const REMUS_HUE = "#c8d65f"; // his color while he's on this computer; on another he has that one's
const twinHue = (w, here) => (w.device ? helperHue(w.device, w.model) || here : here);
const twinModel = (w) => [shortModel(w.model || ""), w.device || ""].filter(Boolean).join(" on ");
const twinIcon = (w) => deviceIcon(((S && S.network && S.network.devices) || []).find((d) => (w.device ? d.name === w.device : d.id === ((S && S.device) || {}).id)));
const firstUpper = (s) => s.charAt(0).toUpperCase() + s.slice(1);

// twinFindHTML is one thing that was found: where, the words it's about, what's wrong and what he'd change.
const twinFindHTML = (f) => `<li>${f.where ? `<span class="tw-where">${esc(firstUpper(f.where))}</span> ` : ""}${f.quote ? `<code>${esc(f.quote)}</code> ` : ""}${esc(f.wrong)}${f.fix ? `<span class="tw-fix">He'd change: ${esc(f.fix)}</span>` : ""}</li>`;

// twinTried is how Remus's checks came out, in a line.
function twinTried(x, took) {
  const n = (x.finds || []).length, right = (x.right || []).length, all = n + right;
  const cant = x.out ? ` (${x.out} more couldn't be made)` : "";
  const own = !x.own ? "" : `${all === 1 ? "" : `, ${x.own === 1 ? "one" : x.own} of them`} once he had put right ${x.own === 1 ? "a mistake" : "mistakes"} of his own`; // twins_doubt.go
  const how = !n ? (all === 1 ? "his check came out right" : `all ${all} checks came out right`) + own
    : !right ? (all === 1 ? "his check came out wrong" : `all ${all} checks came out wrong`) : `${right} of ${all} checks came out right${own}${own ? ", and" : ","} ${n === 1 ? "one" : n} didn't`;
  return `Remus tried it out${took}: ${how}${cant}${n ? ":" : "."}`;
}

// twinSteps is what happened: a step for each time the work was gone over, with what Romulus did then.
function twinSteps(t) {
  const took = (x) => (x.secs >= 1 ? ` (${fmtDur(x.secs)})` : "");
  let h = "";
  for (const x of t.turns || []) {
    const n = (x.finds || []).length, out = !x.out ? "" : ` (${x.out} more left out: ${x.out === 1 ? "it quotes" : "they quote"} what isn't there)`;
    const head = x.by === "run" ? (n ? `Chimera ran it, and it broke${took(x)}:` : "Chimera ran it: no errors.")
      : x.by === "tries" ? twinTried(x, took(x))
      : `Remus read it through${took(x)} and found ${n ? plural(n, "thing") : "nothing wrong"}${out}${n ? ":" : "."}`;
    h += `<div class="tw-step"><p>${esc(head)}</p>${n ? `<ol>${x.finds.map(twinFindHTML).join("")}</ol>` : ""}`
      + ((x.right || []).length ? `<p class="tw-right">Came out right: ${x.right.map((r) => esc(r)).join(" · ")}</p>` : "")
      + ((x.took || []).length ? `<p class="tw-right">He took ${x.took.length === 1 ? "one" : x.took.length} back, wrong ${x.took.length === 1 ? "itself" : "themselves"}: ${x.took.map((r) => esc(r)).join(" · ")}</p>` : "")
      + (x.fixed ? `<p class="tw-did">Romulus: ${esc(x.fixed)}${x.undone ? " <span>That made no difference, so it was taken out again.</span>" : ""}</p>` : x.not ? `<p class="tw-did">${esc(x.not)}</p>` : "") + "</div>";
  }
  return h;
}

// twinEnds is how it all ended, in a line, when there's something to say of it.
function twinEnds(t) {
  if (t.old) return "You went back to the first version.";
  const back = t.back ? "The last change made it no better, so it was taken back." : "";
  const how = t.over === "unread" ? `Remus couldn't read it${t.why ? `: ${t.why}` : ""}.`
    : t.over === "stopped" ? "It was stopped before they were done." : t.over === "broken" && !back ? "It still breaks." : "";
  const wrong = t.wrong ? `${plural(t.wrong, "check")} of Remus's still ${t.wrong === 1 ? "comes out wrong, which can be its own fault" : "come out wrong, which can be their own fault"}.` : "";
  return [back, how, wrong].filter(Boolean).join(" ");
}

// twinFound is how many things were found: a check that came out wrong again is still that one.
const twinFound = (xs) => new Set(xs.flatMap((x) => (x.finds || []).map((f) => (x.by === "tries" ? `tries ${String(f.wrong).split(": ")[0]}` : `${x.by} ${f.quote || ""} ${f.wrong}`)))).size;

function twinsHTML(t, live) {
  const turns = t.turns || [], his = turns.filter((x) => x.by !== "run"), read = his.filter((x) => x.by === "remus").length, tried = his.length > read;
  const found = twinFound(turns), did = turns.filter((x) => x.fixed && !x.undone).length;
  const last = turns[turns.length - 1] || {}, saw = his[his.length - 1] || {};
  const sum = [found ? `${plural(found, "thing")} found` : !live && t.over === "clean" ? "nothing wrong" : "", did ? plural(did, "change") : "", t.secs >= 1 ? fmtDur(t.secs) : "", !live && t.tokens ? `${fmtNum(t.tokens)} tokens` : ""].filter(Boolean).join(" · ");
  const row = (name, w, hue, st, x) => helperRowHTML(`twin:${name}`, st, hue, { icon: twinIcon(w), who: name, model: twinModel(w) }, { live, ...x }, "");
  const he = live && t.doing === "fixes", at = live && { writes: "writing checks", tries: "trying it out", doubts: "looking again", reads: "reading it" }[t.doing], unread = !live && t.over === "unread" && !tried;
  let h = `<div class="helpers-head">${chi("users")}<b>Romulus &amp; Remus</b><span class="helpers-sum">${esc(sum)}</span></div>`;
  h += row("Romulus", t.romulus || {}, twinHue(t.romulus || {}, HERE_HUE), he ? "running" : live ? "waiting" : "done", {
    words: he ? "putting it right" : live ? (t.doing === "runs" ? "Chimera is running it" : "waiting") : "done", doing: "fixing",
    does: he ? "Goes through what was found" : last.fixed || last.not || (did ? turns.filter((x) => x.fixed && !x.undone).pop().fixed : "Wrote it"), fact: did ? plural(did, "change") : "" });
  h += row("Remus", t.remus || {}, twinHue(t.remus || {}, REMUS_HUE), at ? "running" : live ? "waiting" : unread ? "failed" : "done", {
    words: at || (live ? "waiting" : unread ? "not read" : tried ? (read ? "tried and read it" : "tried it out") : read > 1 ? "read it twice" : read ? "read it" : "not needed"), doing: { writes: "writing", tries: "trying" }[t.doing] || "reading",
    does: (saw.finds || []).length ? saw.finds.map((f) => f.wrong).join(" ") : !his.length ? "Goes over it with fresh eyes" : saw.by === "tries" ? twinTried(saw, "").replace("Remus tried it out: ", "").replace(/^./, (c) => c.toUpperCase())
      : his.length > 1 ? "Nothing more to find" : "Nothing wrong with it", fact: twinFound(his) ? `${twinFound(his)} found` : "" });
  const steps = found || tried ? twinSteps(t) : "", end = live ? "" : twinEnds(t);
  if (end) h += `<p class="tw-end">${esc(end)}</p>`;
  if (steps) {
    h += `<details class="tw-more"><summary>${found ? "What they found and changed" : "What was tried"}</summary>${steps}`
      + (!live && t.first ? '<p class="tw-first"><button type="button" class="btn quiet small" data-twins-swap>' + (t.old ? "Take the changed version again" : "Go back to the first version") + "</button></p>" : "") + "</details>";
  }
  return h;
}

// fillTwins draws the panel under a reply, keeping what was opened in it.
function fillTwins(el, m) {
  let box = $(".twins", el);
  if (!m.twins) {
    if (box) box.hidden = true;
    return;
  }
  if (!box) {
    box = document.createElement("div");
    box.className = "helpers twins";
    $(".page-told", el).before(box);
  }
  box.hidden = false;
  const live = m.status === "pending", key = `${JSON.stringify(m.twins)}|${live}|${m.as_written ? 1 : 0}`;
  if (box._key === key) return;
  box._key = key;
  const open = $$("details[open]", box).map((d) => d.dataset.helper || "more");
  box.innerHTML = twinsHTML(m.as_written ? { ...m.twins, first: "" } : m.twins, live); // changed by you since: it's yours
  for (const d of $$("details", box)) if (open.includes(d.dataset.helper || "more")) d.open = true;
  playMarks();
}

$("#chk-twins").addEventListener("change", (e) => {
  try { localStorage.setItem(TWINS_KEY, e.target.checked ? "1" : ""); } catch { /* private mode */ }
  syncTwins();
});
$("#twins-badge").addEventListener("click", () => showRailAt("rs-model"));
try { $("#chk-twins").checked = localStorage.getItem(TWINS_KEY) === "1"; } catch { /* private mode */ }
syncTwins();

// The reply as Romulus wrote it first takes the changed one's place, or the other way round.
document.addEventListener("click", async (e) => {
  const b = e.target.closest("[data-twins-swap]"), msg = b && b.closest(".msg");
  if (!msg || !msg._m || !msg._m.twins) return;
  b.disabled = true;
  try {
    const { sid, idx } = replyAt(msg);
    const r = await api("PUT", `/api/sessions/${sid}/messages/${idx}/content`, { before: msg._m.content, twins: true });
    Object.assign(msg._m, { content: r.content, twins: r.twins, page_check: r.page_check || null });
    msg._drawn = "";
    fillAssistant(msg, msg._m);
    railSoon();
  } catch (err) { toast(err.message, true); b.disabled = false; }
});
