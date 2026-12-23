// awake.js: what the page does while nobody can see it, which is nothing (the user's ask, Dec 22 2026: nothing "pulling
// un-needed power because of the app or app UI"), and writes that change nothing left out. Loaded before app.js.

// awake says whether the page can be seen. A browser tells a page when its tab is behind another or its window is
// put away; Chimera's own window tells it when another covers it too. Out of sight, clips and animations stop where
// they are and nothing is drawn (render in app.js); seen again, they go on from there and what's new is drawn once.
const awake = () => !document.hidden;

const awakeSubs = [];
// onAwake has f told each time the page is seen again (true) or can't be any more (false).
const onAwake = (f) => { awakeSubs.push(f); };
document.addEventListener("visibilitychange", () => {
  const on = awake();
  document.documentElement.classList.toggle("asleep", !on); // app.css: every animation stands still
  for (const f of awakeSubs) f(on);
  tendMarks();
});
document.documentElement.classList.toggle("asleep", !awake()); // a window can open behind the others

// The logo's clips (chimera-3d/chimera-logo-3d.js). Each plays only while it can be seen: the page awake, and the
// view it's in the one that shows ("" for one that isn't in a view). One whose place in the page has gone is let go of.
const marks3d = new Set();
function mark3d(el, opt, inView = "") {
  tendMarks();
  const m = { el, inView, p: null };
  m.p = ChimeraLogo3D.mount(el, { ...opt, asleep: !markSeen(m) });
  marks3d.add(m);
  setTimeout(tendMarks); // it's on the page by then, and seen to have been there once it goes
  return m.p;
}
const markSeen = (m) => awake() && (!m.inView || m.inView === view);
function tendMarks() {
  for (const m of marks3d) {
    if (m.el.isConnected) m.placed = true;
    else if (m.placed && !m.p.gone) m.p.destroy(); // not one whose message is still being put together
    if (m.p.gone) marks3d.delete(m);
    else m.p.sleep(!markSeen(m));
  }
}

// Words, a property or an attribute written only when it's another: a browser lays the page out again for the same
// words too, and the state comes every few seconds.
function setText(el, words) { words = String(words); if (el.textContent !== words) el.textContent = words; }
function setProp(el, name, value) { if (el[name] !== value) el[name] = value; }
function setAttr(el, name, value) { value = String(value); if (el.getAttribute(name) !== value) el.setAttribute(name, value); }
