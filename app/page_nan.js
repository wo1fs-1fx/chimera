// Where a number that isn't one came from (page_nan.go). This runs before the page's own scripts, after threeHookJS, on a
// second opening of the page. As soon as three.js tells of its first scene or renderer, every place, turn and size, and
// every shape's corners, note the first time they're given something that's no number, and which of the page's lines did it.
(() => { try {
  const k = window.__chimeraThree, tools = window.__THREE_DEVTOOLS__; if (!k || !tools || k.wrong) return;
  const REC = Symbol("wrong"), w = k.wrong = { REC, n: 0, on: false };
  const fine = (v) => { try { return Number.isFinite(Number(v)); } catch (e) { return false; } };
  const ours = (u) => { try { const a = new URL(u); return a.host === location.host && !/(^|\/)three(\.[^/]*)?\.js$/.test(a.pathname); } catch (e) { return false; } };
  const lines = () => { // the page's own lines that led here, the innermost first
    const most = Error.stackTraceLimit; Error.stackTraceLimit = 60; const s = String(new Error().stack || ""); Error.stackTraceLimit = most; const out = [];
    for (const l of s.split("\n").slice(1)) { const m = /(https?:\/\/[^\s()]+?):(\d+):(\d+)\)?$/.exec(l.trim()); if (m && ours(m[1]) && out.length < 3) out.push([m[1], +m[2], +m[3]]); }
    return out;
  };
  const drawn = () => { let n = 0; for (const all of k.seen.values()) for (const v of all.values()) n = Math.max(n, v.n); return n; };
  const note = (o, key, v, how, corner) => { const r = o[REC] || (o[REC] = {}); if (r[key]) return; r[key] = { v: String(v).slice(0, 24), n: ++w.n, drawn: drawn(), at: lines(), how, ...(corner >= 0 ? { corner, of: o.count } : {}) }; if (how && !w.corner && r[key].at.length) w.corner = r[key]; }; // the first corner of all, should its shape be put right or gone by the time anyone looks
  const put = (o, key, v) => Object.defineProperty(o, key, { value: v, writable: true, enumerable: true, configurable: true });
  const guard = (proto, keys) => { for (const key of keys) { // a class sets these on each thing it makes: with one on the class they pass here
    if (!proto || Object.getOwnPropertyDescriptor(proto, key)) continue;
    const at = Symbol(key);
    Object.defineProperty(proto, key, { configurable: true, enumerable: true, get() { return this[at]; }, set(v) { this[at] = v; if (!fine(v)) note(this, key, v); else if (this[REC]) delete this[REC][key]; } });
  } };
  const hole = (a) => { const l = a && a.array; if (!l || a.itemSize < 2 || l.length > 3e6 || !/^Float/.test(l.constructor.name)) return -1; for (let i = 0; i < l.length; i++) if (!Number.isFinite(l[i])) return Math.floor(i / a.itemSize); return -1; }; // the first corner that's no number
  const wrap = (proto, name, with_) => { const was = proto && proto[name]; if (typeof was !== "function" || was.__ours) return; const f = with_(was); f.__ours = true; proto[name] = f; };
  const owner = (o, name) => { for (let p = o; p; p = Object.getPrototypeOf(p)) if (Object.prototype.hasOwnProperty.call(p, name)) return p; return null; };
  const corners = (a) => { // the class of a shape's corners
    const p = owner(a, "setXYZ"); if (!p || p.setXYZ.__ours) return;
    for (const name of ["setX", "setY", "setZ", "setXY", "setXYZ"]) wrap(p, name, (was) => function (i, ...v) { if (v.some((x) => !fine(x))) note(this, "corners", v.find((x) => !fine(x)), "wrote", i); return was.call(this, i, ...v); });
    const d = Object.getOwnPropertyDescriptor(p, "needsUpdate");
    if (d && d.set) Object.defineProperty(p, "needsUpdate", { configurable: true, set(v) { const i = v && !(this[REC] && this[REC].corners) ? hole(this) : -1; if (i >= 0) note(this, "corners", "NaN", "changed", i); d.set.call(this, v); } });
  };
  const shape = (proto) => { const p = owner(proto, "setAttribute"); wrap(p, "setAttribute", (was) => function (name, a) {
    if (a && name === "position") { corners(a); const i = a[REC] && a[REC].corners ? -1 : hole(a); if (i >= 0) note(a, "corners", "NaN", "gave", i); }
    return was.apply(this, arguments);
  }); };
  const use = (o) => { // a scene, or a renderer's own camera
    if (w.on || !o || !o.position || !o.rotation || !o.quaternion) return; w.on = true;
    guard(Object.getPrototypeOf(o.position), ["x", "y", "z"]); guard(Object.getPrototypeOf(o.rotation), ["_x", "_y", "_z"]); guard(Object.getPrototypeOf(o.quaternion), ["_x", "_y", "_z", "_w"]);
    const base = owner(o, "dispatchEvent"); // shapes have it too: each one passes here as it's made
    if (base && !("attributes" in base)) Object.defineProperty(base, "attributes", { configurable: true, get() { return undefined; }, set(v) { put(this, "attributes", v); if (typeof this.setAttribute === "function") shape(Object.getPrototypeOf(this)); } });
  };
  tools.addEventListener("observe", (e) => { try { const o = e.detail; use(o && o.isScene ? o : o && o.xr && o.xr.getCamera ? o.xr.getCamera() : null); } catch (x) {} });
} catch (e) {} })();
