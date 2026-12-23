// webkit.js: this page was drawn and measured in Chrome. In WebKit (Chimera's own window, Safari on this computer) a few
// things come out a little off; here and in webkit.css (html.webkit) they're set to come out as they do in Chrome.
// Neither does anything in Chrome, nor on a phone, whose page stays as it is. In the head after the stylesheets, so
// nothing is seen to move.
(() => {
  const ua = navigator.userAgent;
  if (!/AppleWebKit\//.test(ua) || /Chrom(e|ium)\//.test(ua) || !/^(127\.0\.0\.1|localhost|\[::1\])$/.test(location.hostname)) return;
  document.documentElement.classList.add("webkit");

  // WebKit cuts a line's height down to whole pixels (18.75 to 18), so a page of small print ends up a line short of
  // Chrome's: here a line gets the nearest whole one. Most heights are a number, which counts for each element's own
  // size, so every rule that sets a size or a height takes its height from --line: handed down as it's written,
  // and worked out for the size it's used at.
  // And on paper, which is about 740 px wide: Chrome lays the page out for that, WebKit goes by the window. So what the
  // page does in a narrower window (max-width) holds there too.
  const lines = (rules) => {
    for (const r of rules) {
      if (r.media && (/^\(max-width: (\d+)px\)$/.exec(r.media.mediaText) || [])[1] >= 740) r.media.appendMedium("print");
      if (r.cssRules) lines(r.cssRules);
      if (!(r instanceof CSSStyleRule)) continue;
      const s = r.style, font = s.getPropertyValue("font"), short = /\d/.test(font); // not "inherit"
      let h = s.getPropertyValue("line-height");
      if (!h && short) h = (/(?:px|r?em|%)\s*\/\s*([\d.]+\w*)/.exec(font) || [])[1] || "normal"; // one with a var() in it has no parts of its own
      if (h ? /[a-z]\(/.test(h) : !/\d/.test(s.getPropertyValue("font-size"))) continue; // worked out already, or it sets neither
      if (h) s.setProperty("--line", Number(h) > 0 ? `round(${h}em - .05px, 1px)` : h);
      s.setProperty("line-height", "var(--line)", s.getPropertyPriority("line-height") || (short && s.getPropertyPriority("font")) || "");
    }
  };
  try { for (const sheet of document.styleSheets) lines(sheet.cssRules); } catch { /* as WebKit has it */ }

  // In Chrome a button you click is the one the keyboard is on, with no ring round it, and what it moves the keyboard
  // to (a menu's first line) has none either: Space presses it again, and the message box stays lit for its own
  // buttons. On a Mac WebKit leaves nothing there, and draws the ring on what's moved to.
  let quietly = false; // whether it can be done without the ring
  document.createElement("button").focus({ get focusVisible() { quietly = true; return false; } });
  if (quietly) {
    const focus = HTMLElement.prototype.focus, typed = "textarea, input:not([type=checkbox], [type=radio], [type=range], [type=file])"; // a box you type in always has it
    addEventListener("click", (e) => {
      const t = e.isTrusted && e.detail > 0 && e.target.closest("button, a[href], summary, select, input, label"), b = (t && t.control) || t;
      if (b && !b.disabled && !b.contains(document.activeElement)) focus.call(b, { preventScroll: true, focusVisible: false });
    }, true);
    // (a slider as it's pressed: the words it changes can push it from under the mouse, and then it gets no click)
    addEventListener("mousedown", (e) => { const r = e.target; if (r.type === "range" && !r.disabled) setTimeout(() => focus.call(r, { preventScroll: true, focusVisible: false })); }, true);
    HTMLElement.prototype.focus = function (o) {
      const was = document.activeElement, quiet = was && was !== document.body && !was.matches(":focus-visible") && !this.matches(typed);
      return focus.call(this, quiet ? { focusVisible: false, ...o } : o);
    };
  }

  // A word that's being composed (Japanese, Chinese) ends with Return. WebKit ends the word first and then gives the page
  // that key as one of its own, but for its number, and the message was sent with it; in Chrome it still belongs to the word.
  addEventListener("keydown", (e) => { if (e.keyCode === 229) e.stopImmediatePropagation(); }, true);

  // A slider's line is coloured up to its knob (webkit.css): told as it's moved, and by what sets it from outside.
  window.rangeFill = (r) => {
    const a = Number(r.min) || 0, b = Number(r.max || 100), at = b > a ? String(+((Number(r.value) - a) / (b - a)).toFixed(4)) : "0";
    if (r.style.getPropertyValue("--at") !== at) r.style.setProperty("--at", at);
  };
  addEventListener("input", (e) => { if (e.target.type === "range") rangeFill(e.target); }, true);

  // Where you are in something that scrolls stays put in Chrome when what's above it grows: a chat opened at its end
  // is still there once its pictures have come in. WebKit has no such thing, so this does it: it keeps in mind the
  // first thing that begins in view (`el`, the last of `held`: what it's in, each with how many pixels down it was),
  // and puts it back there when a part's size changes, or what it's in when it's hidden by then, before that's drawn.
  // `box` scrolls the parts in `list`. One that's opened at its end (`opens`: a chat) stays there till you do
  // something: Chrome has pictures it showed before at once, WebKit only a moment after it's opened. Or till a page in
  // it opens by itself: that's seen from where it begins, with the end further down.
  const holdPlace = (box, list, opens) => {
    let el = null, held = [], y = 0, cut = -1, due = 0, end = false;
    const page = box === document.scrollingElement;
    const edge = () => (page ? 0 : box.getBoundingClientRect().top);
    const shown = (e) => e.isConnected && e.getClientRects().length > 0;
    const pages = list.getElementsByClassName("preview");
    const atEnd = () => box.scrollTop > 0 && box.scrollHeight - box.scrollTop - box.clientHeight < 120; // what app.js calls the end
    const look = () => {
      const now = box.scrollTop;
      if (el && el.isConnected && !shown(el) && now > 0 && (now === cut || now + box.clientHeight >= box.scrollHeight - 1)) { cut = now; return; } // another section, too short to go down as far: your place in this one is kept till you scroll there
      [el, held, y, cut] = [null, [], now, -1];
      const top = edge();
      for (let parts = now > 0 ? list.children : []; parts.length;) {
        let next = null, at = 0, left = 0;
        for (const c of parts) {
          const r = c.getBoundingClientRect();
          if (r.bottom <= top || !r.height || /sticky|fixed|absolute/.test(getComputedStyle(c).position)) continue;
          [next, at, left] = [c, r.top - top, r.left];
          break;
        }
        if (!next) break;
        held.push([el = next, at, left]);
        parts = at < 0 ? next.children : []; // it began further up: something in it may begin here
      }
    };
    const sizes = new ResizeObserver(() => {
      const now = box.scrollTop, was = cut < 0 ? y : cut, up = now < was && now + box.clientHeight < box.scrollHeight - 1;
      if (now > was || up) el = null; // the page itself went there just now, as a chat follows the reply being written: that's your place
      if (up || pages.length) end = false;
      if (end) box.scrollTop = box.scrollHeight;
      else if (el && held.some(([e]) => shown(e))) {
        const [e, at, left] = held.filter(([e]) => shown(e)).pop(), r = e.getBoundingClientRect(), by = r.top - edge() - at;
        if (Math.abs(by) >= 1 && Math.abs(r.left - left) < 1) box.scrollTop += by; // (not one that went to another column)
      } else if (cut > 0 && box.scrollTop === cut) box.scrollTop = cut = Math.min(y, box.scrollHeight - box.clientHeight); // it's longer now
      look();
    });
    const watch = (n) => { if (n.nodeType === 1) sizes.observe(n); };
    [...list.children].forEach(watch);
    new MutationObserver((ms) => {
      for (const m of ms) {
        m.addedNodes.forEach(watch);
        m.removedNodes.forEach((n) => { if (n.nodeType === 1 && n.parentNode !== list) sizes.unobserve(n); });
      }
      if (el && el.isConnected) return;
      look(); // another chat: it may grow before it's drawn once
      end = !!opens && atEnd();
    }).observe(list, { childList: true });
    const scrolled = () => {
      due = 0;
      if (el && el.isConnected && box.scrollTop === y) return; // looked at already: what has grown since is put right first
      look();
      end = end && atEnd();
    };
    (page ? document : box).addEventListener("scroll", () => { due ||= requestAnimationFrame(scrolled); }, { passive: true });
    if (opens) for (const k of ["wheel", "pointerdown", "keydown"]) addEventListener(k, () => { end = false; }, { capture: true, passive: true });
  };
  if (!CSS.supports("overflow-anchor", "auto")) document.addEventListener("DOMContentLoaded", () => {
    holdPlace(document.scrollingElement, document.querySelector("main"));
    for (const s of ["#messages", "#chat-tree", ".rail-body"]) holdPlace(document.querySelector(s), document.querySelector(s), s === "#messages");
  });
})();
