"use strict";

/* Pages in chats that wait for a click because of what they do, not of what the model had read (that's app.js's
   readsWeb). In Chimera's own window a page in a chat runs in one process with Chimera's own page, so one with a
   loop that never ends leaves nothing of Chimera's answering, and showing itself again it would do the same after each
   start. So a page whose test run never ended (page_play.go) waits, and so do all of them once the window had to load
   Chimera's page again because it didn't answer (window/mac, window/linux: "stuck"), stopped ("ended"), or held a page
   that you stopped ("stopped"). The window says which as it loads the page (inApp.held). The ones that ran just then, and one
   you stopped, go on waiting at later starts. Loaded before app.js, whose inApp, chat, toast and mountModel it uses. */

// Each reason, as it goes on from "The page it wrote, from this chat's folder:", and at length.
const WAITS = {
  unfinished: ["its test run never ended", "Chimera tried this page out when it was written, and that never came to an end. It may keep Chimera from answering, so it runs only when you ask."],
  stuck: ["Chimera's window had stopped answering", "A page in a chat may be what kept Chimera's window from answering. So the pages that were there run only when you ask, until the window is loaded again."],
  ended: ["Chimera's page had stopped", "A page in a chat may be what stopped Chimera's page. So the pages that were there run only when you ask, until the window is loaded again."],
  stopped: ["you stopped a page that kept asking", "You stopped a page in a chat that kept asking. So the pages that were there run only when you ask, until the window is loaded again."],
  ran: ["Chimera's window had to be opened again while it ran", "This was running when Chimera's window had to be opened again, so it may be why. It waits for a click until it has run once without trouble."],
  halted: ["you stopped it before", "You stopped this page when it kept asking. It waits for a click until it has run once without being stopped."],
};

/* Which pages and 3D models run now, and which wait at later starts too: one that never ends would keep the window from
   answering every day anew. Kept by this window alone, in localStorage: without "chimera." in front of its name it's
   none of the picks that go along (page-settings.js). */
const RAN = "chimeraRan";
let ran = null;
const ranHere = () => !!inApp && inApp.held !== undefined; // only a window that says why it was opened again
// Its name there: the chat, the reply's place in it and how long that is. Written again, or changed by hand, it's another.
function ranName(x) {
  const el = x.closest(".msg"), m = el && el._m;
  return m ? `${m._session || chat.current}/${el.dataset.index ?? $$("#messages .msg").indexOf(el)}/${(m.content || "").length}${x.closest(".model3d") ? "/3d" : ""}` : "";
}
function ranKeep() {
  try { localStorage.setItem(RAN, JSON.stringify(ran)); } catch { /* it's full, or keeps nothing */ }
}
function ranBefore() {
  if (ran) return ran;
  let was = {};
  try { was = JSON.parse(localStorage.getItem(RAN)) || {}; } catch { /* nothing yet */ }
  const now = Array.isArray(was.now) ? was.now : [], wait = { ...was.wait };
  const bySelf = (performance.getEntriesByType("navigation")[0] || {}).type === "reload"; // a newer page (live.js): held is about the load before
  for (const n of now) {
    if (!inApp.held) delete wait[n]; // it ran, and the window was left as usual
    else if (!bySelf && (inApp.held === "ended" || !n.endsWith("/3d"))) wait[n] = "ran";
  }
  ran = { now: [], wait: Object.fromEntries(Object.entries(wait).slice(-60)) };
  ranKeep();
  return ran;
}
// A page or a 3D model is about to run (app.js).
function ranPage(box) {
  if (!ranHere()) return;
  const r = ranBefore(), now = [...new Set([...$$("#messages iframe"), box].map(ranName).filter(Boolean))];
  if (JSON.stringify(now) !== JSON.stringify(r.now)) { r.now = now; ranKeep(); }
}

// Why a message's pages wait, "" when they don't. A reply that was written since the window was loaded wasn't there.
function pageWaits(m, el) {
  if (((m && m.page_check && m.page_check.problems) || []).some((p) => /^the play didn't finish/.test(p))) return "unfinished";
  if (!m || !ranHere()) return "";
  if (inApp.held && (m.at ? Date.parse(m.at) < performance.timeOrigin : !m.gen_id)) return inApp.held;
  return (el && ranBefore().wait[ranName(el)]) || "";
}

// A 3D model waits too when the page had stopped: one that's too big for the memory would stop it again.
function modelWaits(box) {
  const why = !ranHere() || box.dataset.asked ? "" : inApp.held === "ended" ? "ended" : ranBefore().wait[ranName(box)] || "";
  if (!why) return false;
  const wait = $(".model3d-wait", box);
  if (wait && !$("button", wait)) {
    wait.classList.add("asks");
    wait.insertAdjacentHTML("beforeend", `<button type="button" class="btn small quiet" title="${esc(WAITS[why][1])}">Show the 3D preview</button>`);
    $("button", wait).addEventListener("click", (e) => { box.dataset.asked = "1"; wait.classList.remove("asks"); e.target.remove(); mountModel(box); });
  }
  return true;
}

// "Stop This Page", in the window's own dialog: the frame that runs it goes, and the page waits for a click again.
// Gives whether there was one.
function stopPage(address) {
  const key = (u) => (/\/preview\/[^/]+\//.exec(u) || [u])[0]; // it may have gone on to another page of its own
  const f = $$("iframe").find((x) => key(x.src || "about:srcdoc") === key(address));
  if (!f) return false;
  if (document.fullscreenElement && document.fullscreenElement.contains(f)) document.exitFullscreen().catch(() => {});
  const block = f.closest(".code, .pagefile"), box = block && f.closest(".preview"), name = ranHere() && ranName(f);
  if (name) {
    const r = ranBefore();
    r.wait[name] = "halted";
    r.now = r.now.filter((n) => n !== name);
    ranKeep();
  }
  if (!box) { f.remove(); return true; }
  box.remove();
  if (block.classList.contains("code")) showCode(block);
  else {
    block.classList.remove("previewing");
    const head = $(".pagefile-head", block);
    if (head && !$('[data-code-act="preview"]', head)) head.insertAdjacentHTML("beforeend", '<button type="button" class="btn small quiet" data-code-act="preview">Show it</button>');
  }
  toast("That page was stopped.");
  return true;
}

document.addEventListener("DOMContentLoaded", () => {
  if (ranHere()) ranBefore(); // also when no chat is opened
  const why = inApp && { stuck: "Chimera's window had stopped answering, so it was opened again.", ended: "Chimera's page had stopped, so it was opened again.", stopped: "That page was stopped." }[inApp.held];
  if (!why) return;
  setTimeout(() => {
    toast(`${why} Pages in chats wait for a click now.`, true); // shown as long as an error, but it isn't one
    $("#toast").classList.remove("bad");
  }, 700);
});
