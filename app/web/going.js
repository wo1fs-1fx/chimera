"use strict";

/* What a chat's model left going on this computer: servers (command_left.go) and reminders to come
   (reminders.go). A line each, under the chat's newest reply, with a Stop. Loaded after app.js, whose
   S, chat, api, esc, chi and toast it uses; app.js calls drawGoing() with each state and each drawn reply. */

const goingHTML = (commands, reminders, onPhone) => commands.map((c) => {
  // On a phone the address would be the phone's own.
  const at = !c.url ? "" : onPhone ? `<span>${esc(c.url.replace(/^http:\/\//, ""))} on the Mac</span>`
    : `<a href="${esc(c.url)}" target="_blank" rel="noopener noreferrer">${esc(c.url.replace(/^http:\/\//, ""))}</a>`;
  return `<div class="going-row" title="${esc(`${c.command}\nin ${c.folder}`)}">${chi("terminal")}<span class="going-what"><code>${esc(c.command)}</code> is running (number ${esc(c.n)})</span>${at}`
    + (c.wide ? `<span class="fine">other devices on your network can open it</span>` : "")
    + `<button type="button" class="btn small quiet" data-going-stop="${esc(c.id)}">Stop</button></div>`;
}).join("") + reminders.map((r) => `<div class="going-row">${chi("hourglass")}<span class="going-what">${r.missed ? "Reminder for " + esc(r.when.replace(/^on /, "")) : "Reminder " + esc(r.when)}: ${esc(r.text)}</span>`
  + (r.missed ? `<span class="fine">it couldn't be shown on the screen</span>` : "") // due, and the system wouldn't
  + `<button type="button" class="btn small quiet" data-remind-off="${esc(r.id)}">${r.missed ? "OK" : "Cancel"}</button></div>`).join("");

function drawGoing() {
  let box = $("#going");
  const mine = (list) => (S && chat.current ? (list || []).filter((x) => x.session === chat.current) : []);
  const commands = mine(S && S.commands), reminders = mine(S && S.reminders);
  const all = $$(".msg.assistant", $("#messages")), last = all[all.length - 1];
  if (!last || !(commands.length || reminders.length)) {
    if (box) { box.hidden = true; setHTML(box, ""); }
    return;
  }
  if (!box) { box = document.createElement("div"); box.id = "going"; }
  if (box.parentElement !== last) last.appendChild(box);
  box.hidden = false;
  setHTML(box, goingHTML(commands, reminders, document.documentElement.classList.contains("remote")));
}

document.addEventListener("click", async (e) => {
  const stop = e.target.closest("[data-going-stop]"), off = e.target.closest("[data-remind-off]"), b = stop || off;
  if (!b || b.disabled) return;
  b.disabled = true;
  try {
    await api("POST", stop ? `/api/commands/${encodeURIComponent(b.dataset.goingStop)}/stop` : `/api/reminders/${encodeURIComponent(b.dataset.remindOff)}/cancel`);
  } catch (err) { toast(err.message, true); b.disabled = false; }
});
