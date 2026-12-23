"use strict";

/* Settings: what models may do without asking, in every chat. It's what you answered with
   "Always allow" when a model's tools asked (permit.go, ask.js), each with Take back. Nothing
   shows while there's nothing. Loaded after app.js, whose S, view, api and esc it uses. */

const allowed = { list: null, at: 0, busy: false };

async function loadAllowed() {
  allowed.busy = true;
  try { allowed.list = (await api("GET", "/api/grants")).grants || []; } catch { /* asked again with the next state */ }
  allowed.busy = false;
  allowed.at = Date.now();
  drawAllowed();
}

const allowedHTML = (list) => `<h2 class="section-title">Allowed without asking</h2>
    <p class="fine">What you said “Always allow” to when a model's tools asked. It holds in every chat, but not in one that has read pages from the web: there you're asked again.</p>
    <ul class="mem-list">${list.map((g, i) => `<li class="mem-row"><span class="grow">${esc(g.words || `${g.kind}: ${g.what}`)}<span class="detail">${esc(g.what)}</span></span>`
      + `<span class="mem-btns"><button type="button" class="btn quiet" data-allowed="${i}">Take back</button></span></li>`).join("")}</ul>`;

function drawAllowed() {
  const box = $("#settings-allowed");
  if (!box) return;
  const list = allowed.list || [];
  box.hidden = !list.length;
  setHTML(box, list.length ? allowedHTML(list) : "");
}

// With each state while Settings shows (app.js): the list is asked for every few seconds at most.
function renderAllowedSettings() {
  if (view === "settings" && !allowed.busy && Date.now() - allowed.at > 3000) loadAllowed();
  drawAllowed();
}

document.addEventListener("click", async (e) => {
  const b = e.target.closest("[data-allowed]"), g = b && (allowed.list || [])[+b.dataset.allowed];
  if (!g) return;
  try { await api("POST", "/api/grants/remove", { kind: g.kind, what: g.what }); } catch (err) { toast(err.message, true); }
  loadAllowed();
});
