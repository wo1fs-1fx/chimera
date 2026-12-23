"use strict";

/* Pages in chats that wait for a click because of what they do, not of what the model had read (that's app.js's
   readsWeb). In Chimera's window on a Mac a page in a chat runs in one process with Chimera's own page, so one with a
   loop that never ends leaves nothing of Chimera's answering, and showing itself again it would do the same after each
   start. So a page whose test run never ended (page_play.go) waits, and so do all of them once the window had to load
   Chimera's page again because it didn't answer (window/mac: "stuck"), stopped ("ended"), or held a page that you
   stopped ("stopped"). The window says which as it loads the page (inApp.held). Loaded before app.js, whose inApp,
   toast and mountModel it uses. */

// Each reason, as it goes on from "The page it wrote, from this chat's folder:", and at length.
const WAITS = {
  unfinished: ["its test run never ended", "Chimera tried this page out when it was written, and that never came to an end. It may keep Chimera from answering, so it runs only when you ask."],
  stuck: ["Chimera's window had stopped answering", "A page in a chat may be what kept Chimera's window from answering. So the pages that were there run only when you ask, until the window is loaded again."],
  ended: ["Chimera's page had stopped", "A page in a chat may be what stopped Chimera's page. So the pages that were there run only when you ask, until the window is loaded again."],
  stopped: ["you stopped a page that kept asking", "You stopped a page in a chat that kept asking. So the pages that were there run only when you ask, until the window is loaded again."],
};

// Why a message's pages wait, "" when they don't. A reply that was written since the window was loaded wasn't there.
function pageWaits(m) {
  if (((m && m.page_check && m.page_check.problems) || []).some((p) => /^the play didn't finish/.test(p))) return "unfinished";
  if (!m || !inApp || !inApp.held) return "";
  return (m.at ? Date.parse(m.at) < performance.timeOrigin : !m.gen_id) ? inApp.held : "";
}

// A 3D model waits too when the page had stopped: one that's too big for the memory would stop it again.
function modelWaits(box) {
  if (!inApp || inApp.held !== "ended" || box.dataset.asked) return false;
  const wait = $(".model3d-wait", box);
  if (wait && !$("button", wait)) {
    wait.classList.add("asks");
    wait.insertAdjacentHTML("beforeend", `<button type="button" class="btn small quiet" title="${esc(WAITS.ended[1])}">Show the 3D preview</button>`);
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
  const block = f.closest(".code, .pagefile"), box = block && f.closest(".preview");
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
  const why = inApp && { stuck: "Chimera's window had stopped answering, so it was opened again.", ended: "Chimera's page had stopped, so it was opened again.", stopped: "That page was stopped." }[inApp.held];
  if (!why) return;
  setTimeout(() => {
    toast(`${why} Pages in chats wait for a click now.`, true); // shown as long as an error, but it isn't one
    $("#toast").classList.remove("bad");
  }, 700);
});
