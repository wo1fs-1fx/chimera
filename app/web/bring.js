"use strict";

/* What you had picked in the page of a Chimera from before 1.3.0 (the model, the sizes, the section you were in) is in
   the browser it opened in then. The first time Chimera's own window opens on a Mac that had one, a line at the top
   offers to bring it: that browser opens this page once, which hands over what it has (page-settings.js) and says so,
   and the window loads itself again with it. How it stands is a setting of the page's (picks.go): "offer" and the
   browser's name, "came", or "no" when you turned it down. Loaded after app.js, whose helpers it uses. */
(() => {
  const NAME = "chimera.picks", CAME = "chimera-picks-came"; // CAME, in sessionStorage: this window has just been loaded with them
  const LOOK = 1000, LONG = 180000; // after a click it's looked at this often, and for this long, in ms
  const mac = !!inApp && inApp.kind === "mac";
  const local = /^(127\.0\.0\.1|localhost|\[::1\])$/.test(location.hostname);
  const offered = (v) => (/^offer (.+)$/.exec(v || "") || ["", ""])[1]; // the browser they're in
  const now = async () => (await api("GET", "/api/page-settings")).settings[NAME] || "";

  // The line, above the page that's open.
  function line(words, ...buttons) {
    const el = $("#bring") || document.createElement("div");
    el.id = "bring";
    el.setAttribute("role", "status");
    el.replaceChildren(Object.assign(document.createElement("span"), { textContent: words }), ...buttons);
    if (!el.isConnected) $("main").prepend(el);
    return el;
  }
  function button(cls, html, title, act) {
    const b = Object.assign(document.createElement("button"), { type: "button", className: cls, innerHTML: html, title });
    b.addEventListener("click", act);
    return b;
  }
  const away = (title, act) => { const b = button("btn quiet icon-btn", chi("close"), title, act); b.setAttribute("aria-label", title); return b; };
  const gone = () => { const el = $("#bring"); if (el) el.remove(); };

  let from = "", until = 0, timer = 0, busy = false;
  // They're here: the page is loaded again with them, once that costs nothing. Words you've typed are put back.
  async function look() {
    clearTimeout(timer);
    if (busy || !$("#bring")) return;
    busy = true;
    let is = "";
    try { is = await now(); } catch { /* Chimera is busy: again in a moment */ }
    busy = false;
    if (is === "came") {
      if (liveInTheWay()) { timer = setTimeout(look, LOOK); return; }
      gone();
      try { sessionStorage.setItem(CAME, from); } catch { /* it isn't said, then */ }
      if ($("#prompt").value.trim() || chimeraUnsaved()) liveReload(); else location.reload();
      return;
    }
    if (Date.now() < until) timer = setTimeout(look, LOOK); else if (until) { until = 0; offer(); }
  }
  async function bring() {
    try { await api("POST", "/api/page-settings/bring", {}); } catch (e) { toast(e.message, true); return; }
    line(`${from === "your browser" ? "Your browser" : from} opens Chimera's page once. Your picks come along as soon as it's there.`, away("Not now", () => { until = 0; clearTimeout(timer); offer(); }));
    until = Date.now() + LONG;
    look();
  }
  function offer() {
    line(`Your picks from Chimera in ${from} (model, sizes, the open section) can come along.`,
      button("btn small", "Bring them", `Opens Chimera's page in ${from} once, which hands them over`, bring),
      away("Leave them", () => { gone(); localStorage.setItem(NAME, "no"); }));
  }

  if (mac) {
    try {
      const was = sessionStorage.getItem(CAME);
      sessionStorage.removeItem(CAME);
      if (was) setTimeout(() => toast(`Your picks from Chimera in ${was} are here.`), 600);
    } catch { /* private mode */ }
    from = offered(localStorage.getItem(NAME));
    if (!from) return;
    offer();
    // Opened there without the button, or later: it's seen as you come back to this window.
    addEventListener("focus", look);
    document.addEventListener("visibilitychange", () => { if (!document.hidden) look(); });
  } else if (local && !inApp && offered(localStorage.getItem(NAME))) {
    // The browser they're in: what only it had was handed over as this page opened.
    let tries = 0;
    const say = async () => {
      let is = "";
      try { is = await now(); } catch { return; }
      if (offered(is) && ++tries < 4) { setTimeout(say, 700); return; }
      line(is === "came" ? "Your picks from here are in Chimera's own window now. You can close this page." : "There's nothing here that Chimera's own window doesn't have already. You can close this page.", away("Close this line", gone));
    };
    setTimeout(say, 400);
  }
})();
