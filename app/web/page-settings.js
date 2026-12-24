// page-settings.js: what this page remembers, kept by Chimera too (page_settings.go), so it's the same in Chimera's own
// window, after an update and on another port. app.js goes on asking and writing the browser's store (localStorage,
// the names that begin with "chimera."). As the page opens, what Chimera keeps goes over what the browser had, and
// what only this browser had is handed over. After that a window goes by its own: what changes in it is told to
// Chimera, and what another window changes is seen when this one is opened again, not before. A phone keeps its own.
// Loaded before app.js, which reads its settings as it starts.
(() => {
  if (!/^(127\.0\.0\.1|localhost|\[::1\])$/.test(location.hostname)) return;
  let store = null, kept = null;
  try { store = window.localStorage; } catch { /* a browser that keeps nothing */ }
  if (!store) return;
  for (let n = 0, r; n < 2 && !(r && r.status); n++) { // once more when no answer came at all
    try { // waited for, since app.js reads these next: Chimera is on this computer and has them in memory
      r = new XMLHttpRequest();
      r.open("GET", "/api/page-settings", false);
      r.send();
      if (r.status === 200) kept = JSON.parse(r.responseText).settings;
    } catch { /* it's closing, or it's older than this */ }
  }
  if (!kept) return;

  const ours = (k) => k.startsWith("chimera.") && k !== "chimera.cable.seen"; // when a cable was last seen is about this moment
  // What means the same as nothing kept. It isn't handed over, nor told as a window starts: a new window's first
  // look would stand in the way of what you had picked in another one.
  const FIRST = { "chimera.view": "network", "chimera.models.tab": "mine", "chimera.mode": "hydra", "chimera.catalog.order": "kind", "chimera.rail": "1",
    "chimera.rail.closed": "[]", "chimera.list": "1", "chimera.panes": "{}", "chimera.detail": "low", "chimera.compactEvery": "0" };
  const plain = (k, v) => v === null || v === "" || FIRST[k] === v;

  let late = {}, timer = 0, telling = false; // what Chimera hasn't been told yet
  const soon = () => { if (!timer && !telling) timer = setTimeout(tell, 400); }; // a side that's dragged changes many times
  function tell() {
    clearTimeout(timer);
    timer = 0;
    const now = late;
    late = {};
    if (Object.keys(now).length) send(now, false);
  }
  function send(settings, onlyNew) { // one after another, so the newest stands
    const body = JSON.stringify({ settings, only_new: onlyNew });
    telling = true;
    fetch("/api/page-settings", { method: "PUT", headers: { "X-Chimera": "1", "Content-Type": "application/json" }, body, keepalive: body.length < 60000 }) // sent though the window closes
      .then(() => { telling = false; if (Object.keys(late).length) soon(); },
        () => { telling = false; for (const k in settings) if (!(k in late)) late[k] = settings[k]; }); // Chimera isn't there now: it hears with the next change
  }

  const own = new Map(), mine = {};
  for (let i = 0; i < store.length; i++) { const k = store.key(i); if (ours(k)) own.set(k, store.getItem(k)); }
  for (const [k, v] of own) if (!(k in kept) && !plain(k, v)) mine[k] = v;
  const proto = Object.getPrototypeOf(store), { getItem, setItem, removeItem } = proto;
  const put = (k, v) => { // the browser's store as well: it's what the page has when Chimera can't say
    if (v === null) own.delete(k); else own.set(k, v);
    try { if (v === null) removeItem.call(store, k); else if (getItem.call(store, k) !== v) setItem.call(store, k, v); } catch { /* it's full */ }
  };
  for (const [k, v] of Object.entries(kept)) if (ours(k) && (v === null || typeof v === "string")) put(k, v);
  if (Object.keys(mine).length) send(mine, true);

  const change = (k, v) => {
    const was = own.has(k) ? own.get(k) : null;
    put(k, v);
    if (was === v || (was === null && plain(k, v))) return;
    late[k] = v;
    soon();
  };
  const here = (s, k) => s === store && ours(k);
  proto.getItem = function (k) { return here(this, `${k}`) ? own.has(`${k}`) ? own.get(`${k}`) : null : getItem.call(this, k); };
  proto.setItem = function (k, v) { if (here(this, `${k}`)) change(`${k}`, `${v}`); else setItem.call(this, k, v); };
  proto.removeItem = function (k) { if (here(this, `${k}`)) change(`${k}`, null); else removeItem.call(this, k); };
  addEventListener("pagehide", tell);
  document.addEventListener("visibilitychange", () => { if (document.hidden) tell(); });
})();
