// updates.js: a newer Chimera for the computers of a network (update.go). The Network page says that one is
// ready and which computers run an older one, each with a small Update beside it, and their rows say how it
// goes. When they all run the same, none of this is there. What a row says and what its button does is worked
// out in update_api.go (S.updates): this draws it, and asks for what's pressed.

const UPD_WORDS = { update: "Update", again: "Try again", cancel: "Cancel" };
const updOnPhone = () => document.documentElement.classList.contains("remote"); // it can look, not press (phone.go)
const updRow = (id) => (S && S.updates && S.updates.rows && S.updates.rows[id]) || null;

// The place in a computer's row (unitHTML in app.js) that says so when its Chimera is another version than
// this one's (was). A row that has something to say of an update says that there instead. It's filled in by
// itself: how far a download is changes every moment, and the rest of the rack shouldn't be drawn again for it.
function updateSlot(d, was) {
  return updRow(d.id) ? `<span class="ver upd" data-upd-row="${esc(d.id)}"></span>` : was;
}

function updButton(row, id, name) {
  const word = !updOnPhone() && UPD_WORDS[row.press];
  if (!word) return "";
  const cls = row.press === "cancel" ? "link small" : "btn small";
  return `<button type="button" class="${cls}" data-upd="${esc(row.press)}" data-id="${esc(id)}" aria-label="${esc(`${word}: ${name}`)}">${word}</button>`;
}

function updRowHTML(row, id, name) {
  return `<span class="uw" title="${esc(row.tip || row.words)}">${esc(row.words)}</span>${updButton(row, id, name)}`;
}

// A newer Chimera by its number, or in words for computers that run another build of the same one.
function updReady(ids) {
  const v = S.updates.ready && S.updates.ready.version, devices = (S.network && S.network.devices) || [];
  const runs = (id) => (id === (S.device && S.device.id) ? S.version : (devices.find((d) => d.id === id) || {}).app_version);
  return v && ids.some((id) => runs(id) && runs(id) !== v) ? `Chimera ${v} is ready.` : "A newer Chimera is ready.";
}

// The line above the rack: a newer Chimera is ready, and the button for all that need it. On the page of the
// network's host that's every computer, elsewhere only the one the page is on.
function updLineHTML() {
  const u = S.updates || {}, rows = u.rows || {}, mine = u.mine || null;
  const devices = (S.network && S.network.devices) || [], here = S.device && S.device.id;
  const inRack = !!(S.network && S.network.joined && devices.some((d) => d.id === here) && rows[here]);
  if (mine && mine.state !== "old" && !inRack) { // not in a network: there's no row to say how it goes
    return updRowHTML(mine, here, "this computer");
  }
  const going = devices.filter((d) => rows[d.id] && rows[d.id].press === "cancel");
  const toGo = !u.all && going.length > 1 && S.hosting && S.hosting.enabled && !updOnPhone()
    ? `<span>${esc(plural(going.length, "computer"))} to go.</span><button type="button" class="link small" data-upd="cancel-all">Cancel</button>` : "";
  if (!u.ready || toGo) return toGo;
  const from = u.ready.from ? `. It came from ${u.ready.from}` : "";
  const btn = (what, id, word) => `<button type="button" class="btn small" data-upd="${esc(what)}" data-id="${esc(id)}">${esc(word)}</button>`;
  const asks = Object.keys(rows).filter((id) => rows[id].press === "update" || rows[id].press === "again");
  const say = `<span title="${esc(`Chimera ${u.ready.version}, built ${builtWhen(u.ready.built, true)}${from}`)}">${esc(updReady(asks.length ? asks : [here]))}</span>`;
  if (updOnPhone()) return asks.length || (mine && mine.press === "update") ? say : "";
  if (u.all > 1) return say + btn("all", "", "Update all");
  if (u.all === 1 && asks.length && asks[0] !== here) {
    const d = devices.find((x) => x.id === asks[0]);
    return say + btn(rows[asks[0]].press, asks[0], d ? `Update ${d.name}` : "Update");
  }
  return mine && mine.press === "update" ? say + btn("update", here, "Update") : "";
}

function renderUpdates() {
  if (!S) return;
  const line = $("#updates"), html = updLineHTML();
  if (line) {
    line.hidden = !html;
    setHTML(line, html);
  }
  for (const el of $$("[data-upd-row]")) {
    const id = el.dataset.updRow, row = updRow(id);
    const d = ((S.network && S.network.devices) || []).find((x) => x.id === id);
    el.dataset.state = row ? row.state : "";
    setHTML(el, row ? updRowHTML(row, id, d ? d.name : "") : "");
  }
  // Settings, under this build's own time.
  const own = $("#upd-app"), mine = S.updates && S.updates.mine;
  if (own) {
    const said = !mine ? null : mine.state === "old" && mine.press ? { ...mine, words: updReady([S.device.id]) } : mine;
    own.hidden = !said;
    setHTML(own, said ? updRowHTML(said, S.device.id, "this computer") : "");
  }
}

// Settings, in its Network part (renderNetworkSettings).
function updatesSetting() {
  if (updOnPhone()) return "";
  const u = S.updates || {};
  const no = !u.takes ? "This Chimera can't take updates: it was made without an update key."
    : u.no ? `This Chimera can't update itself: ${u.no}.` : "";
  return `<label class="row toggle" style="margin-top:16px"><span>Take updates from my network</span><input type="checkbox" id="upd-take" ${u.on && !no ? "checked" : ""} ${no ? "disabled" : ""}></label>
    <p class="fine">${no ? esc(no) : "When the computer that hosts your network has a newer Chimera, its Network page can put it on this one. This computer only takes builds signed with your update key, and it waits until nothing here would be cut off."}</p>`;
}

function updPress(what, id) {
  if (what === "all") return api("POST", "/api/updates/send", { all: true });
  if (what === "cancel-all") return api("POST", "/api/updates/cancel", { devices: [] });
  if (what === "cancel") return api("POST", "/api/updates/cancel", { devices: [id] });
  if (id === S.device.id) return api("POST", "/api/updates/install", {});
  return api("POST", "/api/updates/send", { devices: [id] });
}

// What would be cut off or lost if an update closed this window now, in a few words, "" for nothing: Chimera's own
// window asks before it goes (MainWindow.swift, for update_window.go). What's typed, the chat that's open and the
// place in it don't count: the window that opens next has them again (liveLeft in live.js).
const UPD_HELD = { files: "files that aren't sent yet", "a dialog": "an open dialog", "a menu": "an open menu", "a song": "a song that's playing" };
function updateHeld() {
  if (typeof liveInTheWay !== "function") return typeof chimeraUnsaved === "function" ? chimeraUnsaved() : "";
  const what = liveInTheWay();
  return UPD_HELD[what] || what;
}

document.addEventListener("click", async (e) => {
  const b = e.target.closest && e.target.closest("[data-upd]");
  if (!b || b.disabled) return;
  b.disabled = true; // what it did shows in a moment, and draws it anew
  try { await updPress(b.dataset.upd, b.dataset.id); } catch (err) { toast(err.message, true); }
  setTimeout(() => { b.disabled = false; }, 1500);
});
document.addEventListener("change", async (e) => {
  if (e.target.id !== "upd-take") return;
  try { await api("POST", "/api/updates/take", { on: e.target.checked }); } catch (err) { toast(err.message, true); e.target.checked = !e.target.checked; }
});
