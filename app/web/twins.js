// Romulus & Remus (twins.go): two agents that take turns on a message. Romulus writes the reply, Chimera runs what
// he made, and Remus goes over it with fresh eyes; Romulus puts right what he found. Here are the switch in Session
// → Model with its badge by the message box, and the panel under a reply: who the two were, whose turn it is, what
// was found and what became of it.

const TWINS_KEY = "chimera.twins"; // how the switch was last left
const twinsOn = () => $("#chk-twins").checked && !$("#twins-set").hidden;

// syncTwins shows the switch as it stands. A long task has a review of its own, so it's away then.
function syncTwins() {
  $("#twins-set").hidden = $("#chk-task").checked;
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

// twinSteps is what happened: a step for each time the work was gone over, with what Romulus did then.
function twinSteps(t) {
  const took = (x) => (x.secs >= 1 ? ` (${fmtDur(x.secs)})` : "");
  let h = "";
  for (const x of t.turns || []) {
    const n = (x.finds || []).length, out = !x.out ? "" : ` (${x.out} more left out: ${x.out === 1 ? "it quotes" : "they quote"} what isn't there)`;
    const head = x.by === "run" ? (n ? `Chimera ran it, and it broke${took(x)}:` : "Chimera ran it: no errors.")
      : `Remus read it through${took(x)} and found ${n ? plural(n, "thing") : "nothing wrong"}${out}${n ? ":" : "."}`;
    h += `<div class="tw-step"><p>${esc(head)}</p>${n ? `<ol>${x.finds.map(twinFindHTML).join("")}</ol>` : ""}`
      + (x.fixed ? `<p class="tw-did">Romulus: ${esc(x.fixed)}</p>` : x.not ? `<p class="tw-did">${esc(x.not)}</p>` : "") + "</div>";
  }
  return h;
}

// twinEnds is how it all ended, in a line, when there's something to say of it.
function twinEnds(t) {
  if (t.old) return "You went back to the first version.";
  if (t.back) return "The last change broke what worked, so it was taken back.";
  if (t.over === "unread") return `Remus couldn't read it${t.why ? `: ${t.why}` : ""}.`;
  return { broken: "It still breaks.", stopped: "It was stopped before they were done." }[t.over] || "";
}

function twinsHTML(t, live) {
  const turns = t.turns || [], count = (xs) => xs.reduce((n, x) => n + (x.finds || []).length, 0);
  const his = turns.filter((x) => x.by === "remus"), found = count(turns), did = turns.filter((x) => x.fixed).length;
  const last = turns[turns.length - 1] || {}, saw = his[his.length - 1] || {};
  const sum = [found ? `${plural(found, "thing")} found` : !live && t.over === "clean" ? "nothing wrong" : "", did ? plural(did, "change") : "", t.secs >= 1 ? fmtDur(t.secs) : "", !live && t.tokens ? `${fmtNum(t.tokens)} tokens` : ""].filter(Boolean).join(" · ");
  const row = (name, w, hue, st, x) => helperRowHTML(`twin:${name}`, st, hue, { icon: twinIcon(w), who: name, model: twinModel(w) }, { live, ...x }, "");
  const he = live && t.doing === "fixes", other = live && t.doing === "reads", unread = !live && t.over === "unread";
  let h = `<div class="helpers-head">${chi("users")}<b>Romulus &amp; Remus</b><span class="helpers-sum">${esc(sum)}</span></div>`;
  h += row("Romulus", t.romulus || {}, twinHue(t.romulus || {}, HERE_HUE), he ? "running" : live ? "waiting" : "done", {
    words: he ? "putting it right" : live ? (t.doing === "runs" ? "Chimera is running it" : "waiting") : "done", doing: "writing",
    does: he ? "Goes through what was found" : last.fixed || last.not || (did ? turns.filter((x) => x.fixed).pop().fixed : "Wrote it"), fact: did ? plural(did, "change") : "" });
  h += row("Remus", t.remus || {}, twinHue(t.remus || {}, REMUS_HUE), other ? "running" : live ? "waiting" : unread ? "failed" : "done", {
    words: other ? "reading it" : live ? "waiting" : unread ? "not read" : his.length > 1 ? "read it twice" : his.length ? "read it" : "not needed", doing: "reading",
    does: (saw.finds || []).length ? saw.finds.map((f) => f.wrong).join(" ") : his.length ? (his.length > 1 ? "Nothing more to find" : "Nothing wrong with it") : "Goes over it with fresh eyes", fact: count(his) ? `${count(his)} found` : "" });
  const steps = found ? twinSteps(t) : "", end = live ? "" : twinEnds(t);
  if (end) h += `<p class="tw-end">${esc(end)}</p>`;
  if (steps) {
    h += `<details class="tw-more"><summary>What they found and changed</summary>${steps}`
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
  if (live) playScreens();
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
