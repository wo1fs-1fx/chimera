package main

import (
	"net/http"
	"regexp"
	"strings"
)

// A page Chimera shows a phone gets a small script of Chimera's first (phonePageScript), so a
// game a model wrote for a keyboard can be played with thumbs. It tells the chat's page,
// its parent, whether the page listens for keys, draws on a big canvas or brings its own
// thumb pads (the Duo skills' duo.js), and turns the keys the chat's thumb controls send
// into the page's own key events (phone.js shows the controls in full screen). Only pages
// asked for through the phone listener get it: the Mac's own previews, the skill tests and
// the page plays are served as they were written.

type phonePreviewKey struct{}

// onPhonePreview: this preview request came through the phone listener (phone.go's guard).
func onPhonePreview(r *http.Request) bool {
	v, _ := r.Context().Value(phonePreviewKey{}).(bool)
	return v
}

// phonePageScript runs before the page's own scripts. It counts the kinds of events the
// page listens for (through addEventListener and on… properties), answers the parent's
// "chimera-ask" (and tells it again a moment after its window changes size, once the page
// has fitted itself to the new size: a game's canvas, measured before that, can read as
// small going full screen), and dispatches the keys it's sent ("chimera-key") where a keyboard's
// would go. Only messages from its parent count, and nothing in it reads or sends the
// page's contents. It also starts the page's sound at the end of a real touch, a click or
// a key: Safari lets a page start sound only then, not at a touch's start, where many
// games ask for it; each of the page's sound contexts is started until it first plays,
// and never after (pausing it is the game's own), and a Duo page's duo.js does its own.
const phonePageScript = `<script>(() => {
if (window.__chimeraPhone) return;
window.__chimeraPhone = 1;
const seen = {}, add = EventTarget.prototype.addEventListener;
EventTarget.prototype.addEventListener = function (t, f, o) { seen[t] = 1; return add.call(this, t, f, o); };
const fresh = [], AC = window.AudioContext || window.webkitAudioContext;
if (AC) try {
  const K = class extends AC { constructor(...a) { super(...a); const c = this; fresh.push(c); add.call(c, "statechange", () => { const i = fresh.indexOf(c); if (c.state === "running" && i >= 0) fresh.splice(i, 1); }); } };
  window.AudioContext = K;
  if (window.webkitAudioContext) window.webkitAudioContext = K;
} catch (e) {}
const unlock = () => { if (typeof duoLayout !== "function") for (const c of fresh) if (c.state !== "closed") c.resume().catch(() => {}); };
for (const t of ["pointerup", "touchend", "click", "keydown"]) add.call(window, t, unlock, true);
const on = (o, t) => !!(o && typeof o["on" + t] === "function");
const keys = () => !!(seen.keydown || seen.keyup || seen.keypress || ["keydown", "keyup"].some((t) => on(window, t) || on(document, t) || on(document.body, t)));
const canvas = () => [...document.querySelectorAll("canvas")].some((c) => { const r = c.getBoundingClientRect(); return r.width * r.height > innerWidth * innerHeight * 0.3; });
const tell = () => { try { parent.postMessage({ type: "chimera-page", keys: keys(), canvas: canvas(), duo: typeof duoLayout === "function", touch: !!(seen.touchstart || seen.pointerdown) }, "*"); } catch (e) {} };
add.call(window, "load", () => { setTimeout(tell, 300); setTimeout(tell, 2500); });
let told = 0;
add.call(window, "resize", () => { clearTimeout(told); told = setTimeout(tell, 250); });
add.call(window, "message", (e) => {
  const m = e.data;
  if (e.source !== parent || !m || typeof m !== "object") return;
  if (m.type === "chimera-ask") { tell(); return; }
  if (m.type !== "chimera-key" || typeof m.key !== "string" || typeof m.code !== "string") return;
  const ev = new KeyboardEvent(m.down ? "keydown" : "keyup", { key: m.key, code: m.code, bubbles: true, cancelable: true });
  for (const k of ["keyCode", "which"]) try { Object.defineProperty(ev, k, { get: () => +m.keyCode || 0 }); } catch (e) {}
  const a = document.activeElement, t = a && a !== document.body && !/^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName) ? a : document.body || document;
  t.dispatchEvent(ev);
});
})();</script>`

var (
	headOpenRe = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	htmlOpenRe = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)
	doctypeRe  = regexp.MustCompile(`(?i)^\s*<!doctype[^>]*>`)
)

// withPhoneScript puts phonePageScript first in a page: right after <head>, else after
// <html>, else after the doctype, else at the very start. The page is otherwise as written.
func withPhoneScript(page string) string {
	for _, re := range []*regexp.Regexp{headOpenRe, htmlOpenRe, doctypeRe} {
		if loc := re.FindStringIndex(page); loc != nil {
			return page[:loc[1]] + phonePageScript + page[loc[1]:]
		}
	}
	return phonePageScript + page
}

// isPageFile: a file of a chat's folder that a phone's preview gets the script in.
func isPageFile(name string) bool {
	n := strings.ToLower(name)
	return strings.HasSuffix(n, ".html") || strings.HasSuffix(n, ".htm")
}
