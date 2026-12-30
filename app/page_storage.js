// A stand-in for localStorage and sessionStorage, for a page that Chimera shows (page_storage.go). It does what the browser's
// own do, down to the names under which something is kept, but it's in memory. What it holds goes along when the page loads
// itself again or leads to another of its pages. Opened anew by Chimera a page begins with nothing.
// Comments stand on lines of their own here, and each line ends where a statement may: the page gets it all on one line.
(() => {
  const mine = document.currentScript;
  if (mine) mine.remove();
  // Only in the pages Chimera shows, and only where the real one can't be had: such a page has no address of its own.
  const lacks = location.pathname.startsWith("/preview/") ? ["localStorage", "sessionStorage"].filter((name) => { try { void window[name]; return false; } catch { return true; } }) : [];
  if (!lacks.length) return;
  const MOST = 5 * 1024 * 1024, P = Storage.prototype, areas = new WeakMap(), later = window.setTimeout.bind(window), kept = {};
  // It goes along in the name of the frame, the one thing two loads there have in common. (Reload in the chat brings a new frame:
  // showAgain in web/app.js.) A page from elsewhere that a link leads to finds that name as well, so it's written for those alone
  // who know this preview's address, which nobody else is told. The page has a name of its own in its place, and a frame that
  // got its name from somebody keeps that one: there nothing goes along.
  const { atob, btoa, escape, unescape } = window, MARK = "chimera keeps ", ALONG = 1024 * 1024, key = location.pathname.split("/")[2];
  const mix = (s) => {
    const box = [...Array(256).keys()], swap = (i, j) => { const was = box[i]; box[i] = box[j]; box[j] = was; return box[(box[i] + was) & 255]; };
    let i = 0, j = 0, out = "";
    for (; i < 256; i++) { j = (j + box[i] + key.charCodeAt(i % key.length)) & 255; swap(i, j); }
    i = j = 0;
    for (let n = 0; n < s.length; n++) { i = (i + 1) & 255; j = (j + box[i]) & 255; out += String.fromCharCode(s.charCodeAt(n) ^ swap(i, j)); }
    return out;
  };
  const named = Object.getOwnPropertyDescriptor(window, "name"), had = named.get.call(window), ours = !had || had.startsWith(MARK);
  let along = {};
  if (ours && had) try { along = JSON.parse(decodeURIComponent(escape(mix(atob(had.slice(MARK.length)))))); } catch { along = {}; }
  const jar = new Map(along.cookies || []);
  let called = along.name || "", told = !!along.told, since = 0, spent = 0, due = 0;
  // It's done at once, since the page may leave right after. One that keeps thousands of things in a row waits for no more than
  // some of it: the rest goes along a moment later.
  const carry = () => {
    if (!ours || due) return;
    const at = performance.now();
    if (at - since > 1000) { since = at; spent = 0; }
    if (spent > 80) { due = later(() => { due = spent = 0; carry(); }, 50); return; }
    const all = { name: called, told, cookies: [...jar] }, held = lacks.reduce((n, name) => n + kept[name].held, 0);
    if (held <= ALONG) for (const name of lacks) all[name] = [...kept[name]];
    named.set.call(window, MARK + btoa(mix(unescape(encodeURIComponent(JSON.stringify(all))))));
    spent += performance.now() - at;
  };
  if (ours) Object.defineProperty(window, "name", { configurable: true, enumerable: true, get: () => called, set: (v) => { called = `${v}`; carry(); } });
  // Once something is kept, whoever uses the page is told how long that lasts: by the chat around it, or, in a window of its
  // own, by a line at the foot, until a click, half a minute or a printer takes it away. Another page that has this one in a
  // frame hears nothing.
  const line = () => {
    const p = document.createElement("div");
    p.textContent = "What this page saves is gone once this window is closed or loaded again. Opened as a file in a browser, it keeps it.";
    p.style.cssText = "all: initial; position: fixed; inset: auto 0 0 0; z-index: 2147483647; padding: 7px 12px; font: 13px/1.45 system-ui, sans-serif; color: #c9ced4; background: #191c1f; border-top: 1px solid #34393e; cursor: pointer";
    p.onclick = () => p.remove();
    window.addEventListener("beforeprint", p.onclick);
    later(p.onclick, 30000);
    document.documentElement.append(p);
  };
  const tell = (area) => {
    if (told || (top === window ? !mine : location.ancestorOrigins?.[0] === "null")) return;
    told = true;
    later(() => { told = area.size > 0; if (!told) return; carry(); try { if (top === window) line(); else top.postMessage({ type: "chimera-keeps" }, "*"); } catch { return; } }, 400);
  };
  const put = (area, k, v) => {
    if (area.get(k) === v) return;
    const held = area.held + k.length + v.length - (area.has(k) ? k.length + area.get(k).length : 0);
    if (held > MOST) throw new DOMException(`Failed to execute 'setItem' on 'Storage': Setting the value of '${k}' exceeded the quota.`, "QuotaExceededError");
    area.held = held;
    area.set(k, v);
    carry();
    tell(area);
  };
  const drop = (area, k) => {
    if (!area.has(k)) return;
    area.held -= k.length + area.get(k).length;
    area.delete(k);
    carry();
  };
  // Cookies can't be had there either, and a page that looks for one as it opens would end there: here they're names and what
  // each holds, until the page says that one is over.
  const bake = (c) => {
    const [pair, ...more] = `${c}`.split(";").map((x) => x.trim()), at = pair.indexOf("="), k = pair.slice(0, Math.max(at, 0)).trim();
    const says = (what) => more.find((x) => x.toLowerCase().startsWith(what))?.slice(what.length), age = says("max-age="), end = says("expires=");
    if (!pair) return;
    if (age ? +age <= 0 : end && Date.parse(end) <= Date.now()) jar.delete(k); else jar.set(k, pair.slice(at + 1).trim());
    carry();
    tell(jar);
  };
  try { void document.cookie; } catch { Object.defineProperty(document, "cookie", { configurable: true, enumerable: true, get: () => [...jar].map(([k, v]) => (k ? `${k}=${v}` : v)).join("; "), set: bake }); }
  const need = (what, n, given) => {
    if (given.length < n) throw new TypeError(`Failed to execute '${what}' on 'Storage': ${n} argument${n > 1 ? "s" : ""} required, but only ${given.length} present.`);
  };
  const text = (what, v) => {
    if (typeof v === "symbol") throw new TypeError(`Failed to execute '${what}' on 'Storage': Cannot convert a Symbol value to a string`);
    return `${v}`;
  };
  // What a storage can do stands on Storage.prototype, where a page may look for it, call it from or add to it.
  const does = {
    getItem(k) { need("getItem", 1, arguments); return areas.get(this).get(text("getItem", k)) ?? null; },
    setItem(k, v) { need("setItem", 2, arguments); put(areas.get(this), text("setItem", k), text("setItem", v)); },
    removeItem(k) { need("removeItem", 1, arguments); drop(areas.get(this), text("removeItem", k)); },
    clear() { areas.get(this).clear(); areas.get(this).held = 0; carry(); },
    key(n) { need("key", 1, arguments); return [...areas.get(this).keys()][n >>> 0] ?? null; },
  };
  for (const what in does) {
    const was = Object.getOwnPropertyDescriptor(P, what);
    const is = { [what](...given) { return (areas.has(this) ? does[what] : was.value).apply(this, given); } }[what];
    Object.defineProperty(is, "length", { value: was.value.length, configurable: true });
    Object.defineProperty(P, what, { ...was, value: is });
  }
  const length = Object.getOwnPropertyDescriptor(P, "length");
  Object.defineProperty(P, "length", { ...length, get() { return areas.has(this) ? areas.get(this).size : length.get.call(this); } });
  for (const name of lacks) {
    const area = kept[name] = new Map(along[name] || []), own = (k) => typeof k === "string" && area.has(k) && !(k in P);
    area.held = [...area].reduce((n, [k, v]) => n + k.length + v.length, 0);
    const box = new Proxy(Object.create(P), {
      get: (t, k, me) => (own(k) ? area.get(k) : Reflect.get(t, k, me)),
      set: (t, k, v, me) => { if (typeof k !== "string" || k in P || me !== box) return Reflect.set(t, k, v, me === box ? t : me); put(area, k, `${v}`); return true; },
      has: (t, k) => own(k) || Reflect.has(t, k),
      deleteProperty: (t, k) => { if (typeof k !== "string" || k in P) return Reflect.deleteProperty(t, k); drop(area, k); return true; },
      ownKeys: (t) => [...[...area.keys()].filter(own), ...Reflect.ownKeys(t)],
      getOwnPropertyDescriptor: (t, k) => (own(k) ? { value: area.get(k), writable: true, enumerable: true, configurable: true } : Reflect.getOwnPropertyDescriptor(t, k)),
      defineProperty: (t, k, d) => { if (typeof k !== "string") return Reflect.defineProperty(t, k, d); if (!("value" in d)) return false; put(area, k, `${d.value}`); return true; },
      preventExtensions: () => false,
    });
    areas.set(box, area);
    Object.defineProperty(window, name, { configurable: true, enumerable: true, get: () => box, set: undefined });
  }
})();
