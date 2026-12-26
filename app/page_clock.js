// Does a page stand still because its clock begins anew with every frame (page_clock.go)? The time is put ahead by a few
// seconds. Such a page draws one frame with them, and the next is back where it was. One that moves stays ahead, and one
// that's meant to stand still doesn't change at all. It gives the name of the function that draws, "?" for one without.
(async () => {
  const W = 192, H = 108, raf = window.requestAnimationFrame, time = performance.now, day = Date.now, began = time.call(performance); let add = 0, drawn = null;
  const big = [...document.querySelectorAll("canvas")].filter((c) => { const r = c.getBoundingClientRect(); return r.width * r.height > innerWidth * innerHeight * .2; }).sort((a, b) => b.width * b.height - a.width * a.height)[0];
  if (!big) return "";
  const small = document.createElement("canvas"); small.width = W; small.height = H; const g = small.getContext("2d", { willReadFrequently: true });
  const look = () => { g.fillStyle = "#000"; g.fillRect(0, 0, W, H); g.drawImage(big, 0, 0, W, H); return g.getImageData(0, 0, W, H).data; };
  const share = (a, b) => { let n = 0; for (let i = 0; i < a.length; i += 4) if (Math.abs(a[i] - b[i]) + Math.abs(a[i + 1] - b[i + 1]) + Math.abs(a[i + 2] - b[i + 2]) > 18) n++; return n / (W * H); };
  const frame = () => new Promise((ok, no) => raf.call(window, () => { try { ok(look()); } catch (e) { no(e); } })); // the page asked for the same frame before, so it has drawn it
  try {
    window.requestAnimationFrame = (f) => { drawn = f; return raf.call(window, (t) => f(t + add)); }; performance.now = () => time.call(performance) + add; Date.now = () => day.call(Date) + add;
    for (let go = 0; go < 2; go++) { // twice: a page may do something of its own the first time it's told that so much time has gone
      const a = await frame(), b = await frame(), c = await frame();
      const quiet = Math.max(share(a, b), share(b, c), share(a, c)); add += 3370;
      const ahead = share(c, await frame()); if (ahead < .01 || ahead < quiet * 3) return "";
      for (let i = 0; i < 4; i++) if (share(c, await frame()) > Math.max(.003, quiet * 2)) return "";
      if (time.call(performance) - began > 2500) return ""; // so slow that a second time would take too long
    }
    return (drawn && drawn.name) || "?";
  } catch { return ""; } finally { window.requestAnimationFrame = raf; performance.now = time; Date.now = day; }
})()
