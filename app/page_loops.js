// How often does a page ask for the same thing in one frame (page_loops.go)? Once is right. Twice from inside itself, and
// it's asked for four times in the next frame, then eight: after a second the page stands still. It runs before the page's
// own scripts. Once such a loop is known, it's held to one a frame, so that the rest of the page can still be tried.
(() => {
  try {
    const raf = window.requestAnimationFrame, found = { loops: [], frames: 0, secs: 0 }, one = new Map(), texts = new WeakMap(); let now = -1, began = 0, asked = new Map(), before = new Map(), first = new Map();
    Object.defineProperty(window, "__chimeraLoops", { value: found });
    const same = (f) => { // () => this.loop() is another function each time it's written, and the same by its words
      let k = texts.get(f); if (k === undefined) { k = String(f); texts.set(f, k = k.length < 400 ? k : f); } return k;
    };
    const place = () => { // who asks: the innermost line of the page itself
      const row = String(new Error().stack || "").split("\n").slice(1).map((l) => l.match(/^\s*at (?:(.*?) \()?((?:https?|file|blob):[^\s()]*?):(\d+):(\d+)\)?$/)).filter((m) => m && !/:\/\/[^/]*\/__chimera/.test(m[2]))[0];
      return row ? { by: (row[1] || "").replace(/^Object\./, ""), url: row[2], line: +row[3], col: +row[4] } : null;
    };
    const turn = () => { // a new frame: what was asked for in the last one
      for (const [k, [n, name]] of asked) {
        const p = (before.get(k) || [0])[0], q = (first.get(k) || [0])[0];
        if (n >= 16 && p >= 6 && n >= p * 1.4 && p >= q * 1.4 && !one.has(k)) { const l = { name, times: [q, p, n], places: [] }; one.set(k, l); found.loops.push(l); }
      }
      first = before; before = asked; asked = new Map();
    };
    window.requestAnimationFrame = function (f) {
      if (typeof f !== "function") return raf.call(window, f);
      const k = same(f), n = (asked.get(k) || [0])[0] + 1, l = one.get(k); asked.set(k, [n, f.name || ""]);
      if (l) {
        if (l.places.length < 6 && (l.looked = (l.looked || 0) + 1) < 60) { const p = place(); if (p && !l.places.some((x) => x.url === p.url && x.line === p.line && x.col === p.col)) l.places.push(p); }
        if (n > 1) return 0;
      }
      return raf.call(window, (t) => { if (t !== now) { now = t; began = began || t; found.frames++; found.secs = (t - began) / 1000; turn(); } return f(t); });
    };
  } catch (e) {}
})();
