// A stand-in for localStorage and sessionStorage, for a page that Chimera shows (page_storage.go). It does what the browser's
// own do, down to the names under which something is kept, but it's in memory: a page loaded again begins with nothing.
// Comments stand on lines of their own here, and each line ends where a statement may: the page gets it all on one line.
(() => {
  const mine = document.currentScript;
  if (mine) mine.remove();
  // Only in the pages Chimera shows, and only where the real one can't be had: such a page has no address of its own.
  const lacks = location.pathname.startsWith("/preview/") ? ["localStorage", "sessionStorage"].filter((name) => { try { void window[name]; return false; } catch { return true; } }) : [];
  if (!lacks.length) return;
  const MOST = 5 * 1024 * 1024, P = Storage.prototype, areas = new WeakMap(), later = window.setTimeout.bind(window);
  // The chat around the page hears that something is kept, once, so that it can say how long.
  let told = false;
  const tell = (area) => {
    if (told || top === window) return;
    told = true;
    later(() => { told = area.size > 0; if (told) try { top.postMessage({ type: "chimera-keeps" }, "*"); } catch { return; } }, 400);
  };
  const put = (area, k, v) => {
    const held = area.held + k.length + v.length - (area.has(k) ? k.length + area.get(k).length : 0);
    if (held > MOST) throw new DOMException(`Failed to execute 'setItem' on 'Storage': Setting the value of '${k}' exceeded the quota.`, "QuotaExceededError");
    area.held = held;
    area.set(k, v);
    tell(area);
  };
  const drop = (area, k) => {
    if (area.has(k)) area.held -= k.length + area.get(k).length;
    area.delete(k);
  };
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
    clear() { areas.get(this).clear(); areas.get(this).held = 0; },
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
    const area = new Map(), own = (k) => typeof k === "string" && area.has(k) && !(k in P);
    area.held = 0;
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
