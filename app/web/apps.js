"use strict";

/* The person's other apps that a model may use as tools (apps.go): Settings has a switch for each
   that's on this computer, and Session → Connectors says what a chat's model can do with one.
   Loaded after app.js, whose S, view, api, esc and setHTML it uses. */

const myApps = { list: null, at: 0, busy: false };

async function loadApps() {
  if (myApps.busy) return;
  myApps.busy = true;
  const was = JSON.stringify(myApps.list);
  try { myApps.list = (await api("GET", "/api/apps")).apps || []; } catch { /* asked again later */ }
  myApps.busy = false;
  myApps.at = Date.now();
  drawApps();
  if (JSON.stringify(myApps.list) !== was) railSoon();
}

// What a model does with an app, by what it's asked for: "looks and apply on its own; send, asking every time".
function appDoes(a) {
  const some = (l, how) => ((l || []).length ? [`${listWords(l)}${how}`] : []);
  return [...some(a.free, ""), ...some(a.asks, ", asking you first"), ...some(a.each, ", asking you every time")].join("; ");
}

function appRow(a, onPhone) {
  const what = `${a.what.charAt(0).toUpperCase()}${a.what.slice(1)}.`;
  const does = appDoes(a);
  const lines = [`${what}${does ? ` It can: ${does}.` : ""}`];
  if (a.why) lines.push(a.why);
  if (!a.known) lines.push(`Chimera doesn't know this app: a card of its own says what a model may do with it (${a.where}).${a.fenced ? "" : " It isn't held in a fence: it can reach whatever you can."}`);
  else if (a.odd) lines.push(`It's at ${a.where}, where apps aren't usually kept: switch it on if it's the one you use.`);
  return `<li class="mem-row"><span class="grow">${esc(a.name)}${a.version || a.open ? ` <small>${esc([a.version, a.open ? "open now" : ""].filter(Boolean).join(", "))}</small>` : ""}${lines.map((l) => `<span class="detail">${esc(l)}</span>`).join("")}</span>`
    + `<input type="checkbox" data-app="${esc(a.id)}" aria-label="Let models use ${esc(a.name)}"${a.on ? " checked" : ""}${onPhone ? " disabled" : ""}></li>`;
}

// On a phone the switches only say how they stand: Chimera turns them on the computer itself alone (phoneRefused).
const appsHTML = (list, onPhone) => `<h2 class="section-title">Apps your models may use</h2>
    <p class="fine">Your apps that Chimera found on this computer. A new chat can use the ones switched on, and asks you before it looks at or changes your work in one, or sends anything.${onPhone ? " They're switched on and off on the Mac." : ""}</p>
    <ul class="mem-list">${list.map((a) => appRow(a, onPhone)).join("")}</ul>`;

function drawApps() {
  const box = $("#settings-apps");
  if (!box) return;
  const list = myApps.list || [];
  box.hidden = !list.length;
  setHTML(box, list.length ? appsHTML(list, document.documentElement.classList.contains("remote")) : "");
}

// With each state while Settings shows (app.js): the list is asked for every few seconds at most.
function renderAppsSettings() {
  if (view === "settings" && Date.now() - myApps.at > 5000) loadApps();
  drawApps();
}

// Session → Connectors: what a chat's model can do with one of them now, and whether it can. null while it isn't known.
function appWords(id) {
  if (Date.now() - myApps.at > 30000) loadApps();
  if (!myApps.list) return null;
  const a = myApps.list.find((x) => x.id === id);
  if (!a) return ["isn't on this computer now", false];
  if (!a.on) return ["switched off in Settings", false];
  const does = appDoes(a);
  return does ? [does, true] : [a.why || "can't work here now", false];
}

document.addEventListener("change", async (e) => {
  const box = e.target.closest && e.target.closest("[data-app]");
  if (!box) return;
  try { myApps.list = (await api("POST", `/api/apps/${encodeURIComponent(box.dataset.app)}`, { on: box.checked })).apps || []; }
  catch (err) { toast(err.message, true); box.checked = !box.checked; }
  drawApps();
  railSoon();
});
