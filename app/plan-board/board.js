"use strict";

// board.js: a plan as a drawing whose boxes can be dragged, renamed, added and taken out. It runs in plan_board.go's sandboxed
// page: the chat's page hands it a plan (plan-read.js says what one is) and is told of each change.
//
// The plan is what counts, the drawing shows it. Whatever is done to a box is read back into the plan as soon as the hand lets
// go, and the plan is drawn anew: a box dropped between two others takes its place there, the rest make room, and the arrows
// from each step to the next follow by themselves. So the drawing never says two things at once. Undo goes from plan to plan.

(() => {
const { React, createRoot, flushSync, Excalidraw, convertToExcalidrawElements, restoreElements, CaptureUpdateAction } = window.ExcalidrawBoard;
const { readBoard, boxesOf, rowsOf, dropped, target } = planRead;
const NARROW = innerWidth < 620, WIDE = NARROW ? 226 : 340, IN = 14, BESIDE = NARROW ? 24 : 36, BELOW = 42; // a box, the room round its words, and beside and below it
const INK = "#1e1e1e", FILL = "#ccd9e3", LINE = "#4a6a80", MINE = "#a06a10", PAPER = "#ededed"; // the dark look turns them round: pale words on dark slate
const $ = (s) => document.querySelector(s), say = (m) => parent.postMessage(m, "*");

let api = null;
let now = null;            // the plan as it's drawn: { rows: [[{ id, name, lines }]], links, notes: [{ id, words, by, dx, dy }], rest }
let laid = new Map();      // where each box was put
let was = [], next = [];   // plans to go back and forward to
let state = null;          // Excalidraw's own state, as of its last change
let sent = "", telling = 0, opened = false;

// ---------- drawing a plan ----------
const wordsOf = (s) => [s.name || "New step", ...s.lines.map((l) => "• " + l)].join("\n");
const boxFor = (s) => ({ type: "rectangle", id: s.id, x: 0, y: 0, width: WIDE - 2 * IN + 10, height: 20, backgroundColor: FILL, fillStyle: "solid", strokeColor: INK, strokeWidth: 1, roughness: 0, roundness: { type: 3 }, customData: { step: true, ...(s.touched ? { touched: true } : {}) },
  label: { id: s.id + "-w", text: wordsOf(s), fontSize: 16, fontFamily: 2, textAlign: s.lines.length ? "left" : "center", verticalAlign: "middle", strokeColor: INK } });
function arrowFor(id, a, b, more) { // from the lower edge of one box to the upper edge of another, or round the right of what's between
  const near = more.chain, x = near ? a.x + a.w / 2 : a.x + a.w, y = near ? a.y + a.h + 3 : a.y + a.h / 2, dx = near ? b.x + b.w / 2 - x : b.x + b.w - x, dy = near ? b.y - 3 - y : b.y + b.h / 2 - y;
  const points = near ? [[0, 0], [dx, dy]] : [[0, 0], [Math.max(dx, 0) + 54, dy / 2], [dx, dy]];
  return { type: "arrow", id, x, y, width: Math.max(...points.map((p) => p[0])) - Math.min(...points.map((p) => p[0])), height: Math.abs(dy), points, strokeColor: near ? LINE : MINE, strokeWidth: 2, roughness: 0, roundness: near ? null : { type: 2 },
    endArrowhead: "arrow", start: { id: a.id }, end: { id: b.id }, ...(near ? { locked: true, customData: { chain: true } } : more.words ? { label: { text: more.words, fontSize: 14, fontFamily: 2, strokeColor: INK } } : {}) };
}
function pairs(r, s) { // which boxes of a row an arrow goes to from the row above
  if (r.length === 1 || s.length === 1) return r.flatMap((a) => s.map((b) => [a, b]));
  return Array.from({ length: Math.max(r.length, s.length) }, (_, i) => [r[Math.min(i, r.length - 1)], s[Math.min(i, s.length - 1)]]);
}
// The elements that show a plan, and where its boxes stand.
function elementsFor(plan) {
  const make = (l) => convertToExcalidrawElements(l, { regenerateIds: false });
  // Excalidraw wraps the words of a box that's as wide as they may be, five to each side. The box then gets its own size.
  const boxes = make(plan.rows.flat().map(boxFor)), words = new Map(boxes.filter((e) => e.type === "text").map((e) => [e.containerId, e]));
  const high = new Map([...words].map(([id, e]) => [id, Math.max(48, Math.ceil(e.height) + 2 * IN - 4)])), spots = new Map();
  let y = 0;
  for (const r of plan.rows) {
    let x = -(r.length * WIDE + (r.length - 1) * BESIDE) / 2;
    for (const s of r) { spots.set(s.id, { id: s.id, x, y, w: WIDE, h: high.get(s.id) }); x += WIDE + BESIDE; }
    y += Math.max(...r.map((s) => high.get(s.id))) + BELOW;
  }
  for (const e of boxes.filter((e) => e.type === "rectangle")) {
    const p = spots.get(e.id), t = words.get(e.id);
    Object.assign(e, { x: p.x, y: p.y, width: p.w, height: p.h, boundElements: [{ type: "text", id: t.id }] });
    Object.assign(t, { x: t.textAlign === "left" ? p.x + IN : p.x + (p.w - t.width) / 2, y: p.y + (p.h - t.height) / 2 });
  }
  // The arrows are made beside bare boxes of the same size: the words, given to it again, would be set anew.
  const list = [...spots.values()].map((p) => ({ type: "rectangle", id: p.id, x: p.x, y: p.y, width: p.w, height: p.h }));
  for (let i = 1; i < plan.rows.length; i++) for (const [a, b] of pairs(plan.rows[i - 1], plan.rows[i])) list.push(arrowFor(`${a.id}>${b.id}`, spots.get(a.id), spots.get(b.id), { chain: true }));
  for (const l of plan.links) if (spots.has(l.from) && spots.has(l.to)) list.push(arrowFor(l.id || `${l.from}=${l.to}`, spots.get(l.from), spots.get(l.to), { words: l.words }));
  for (const n of plan.notes) {
    const by = spots.get(n.by), at = by ? { x: by.x + n.dx, y: by.y + n.dy } : { x: n.x || 0, y: n.y || 0 };
    list.push({ type: "text", id: n.id, ...at, text: n.words, fontSize: 16, fontFamily: 2, strokeColor: MINE });
  }
  const made = make(list), joined = new Map(made.map((e) => [e.id, e])), more = made.filter((e) => !spots.has(e.id));
  for (const e of more) if (e.type === "arrow" && e.customData && e.customData.chain) { e.startBinding = { ...e.startBinding, focus: 0, gap: 3 }; e.endBinding = { ...e.endBinding, focus: 0, gap: 3 }; } // from middle to middle, wherever a box is dragged
  for (const e of boxes) if (e.type === "rectangle") e.boundElements = [...e.boundElements, ...(joined.get(e.id).boundElements || [])];
  return { elements: [...boxes, ...more, ...plan.rest], spots };
}
// Shows a plan, keeping what hasn't changed as it is, so that nothing blinks and what's picked stays picked.
function show(plan, pick) {
  const { elements, spots } = elementsFor(plan), old = new Map(api.getSceneElementsIncludingDeleted().map((e) => [e.id, e]));
  const key = (e) => JSON.stringify([e.type, e.x, e.y, e.width, e.height, e.points, e.text, e.isDeleted, e.locked, (e.boundElements || []).map((b) => b.id).sort()]);
  const out = elements.map((e) => { const o = old.get(e.id); return o && key(o) === key(e) ? o : { ...e, version: (o ? o.version : 0) + 1, versionNonce: Math.floor(Math.random() * 2 ** 31) }; });
  now = plan;
  laid = spots;
  api.updateScene({ elements: out, captureUpdate: CaptureUpdateAction.NEVER, ...(pick ? { appState: { selectedElementIds: Object.fromEntries(pick.map((id) => [id, true])), selectedGroupIds: {} } } : {}) });
  buttons();
  tell();
}

// ---------- reading what was done ----------
const resting = (s) => s.cursorButton !== "down" && !s.selectedElementsAreBeingDragged && !s.newElement && !s.editingTextElement && !s.resizingElement && !s.isResizing && !s.isRotating && !s.multiElement;
const same = (p, q) => JSON.stringify([p.rows, p.links.map((l) => [l.from, l.to, l.words]), p.notes.map((n) => [n.id, n.words, n.by, Math.round(n.dx || 0), Math.round(n.dy || 0)]), p.rest.map((e) => [e.id, e.version])])
  === JSON.stringify([q.rows, q.links.map((l) => [l.from, l.to, l.words]), q.notes.map((n) => [n.id, n.words, n.by, Math.round(n.dx || 0), Math.round(n.dy || 0)]), q.rest.map((e) => [e.id, e.version])]);

// The plan that's in the drawing now, and the boxes that were moved or are new.
function planIn(elements) {
  const live = elements.filter((e) => !e.isDeleted), boxes = boxesOf(live), named = readBoard(live), steps = new Map(named.rows.flat().map((x) => [x.id, x]));
  const moved = new Set(boxes.filter((b) => { const p = laid.get(b.id); return !p || Math.abs(p.x - b.x) > 14 || Math.abs(p.y - b.y) > 14; }).map((b) => b.id));
  const stood = now.rows.map((r) => r.map((x) => x.id)), stands = dropped(boxes, stood, moved), elsewhere = JSON.stringify(stands) !== JSON.stringify(stood.map((r) => r.filter((id) => steps.has(id))).filter((r) => r.length));
  const rows = stands.map((r) => r.map((id) => {
    const x = steps.get(id), touched = x.touched || (elsewhere && moved.has(id) && laid.has(id)); // by hand, to another place in the plan
    return { id, name: x.name === "an empty box" ? "New step" : x.name, lines: x.lines, ...(touched ? { touched } : {}) };
  }));
  const byId = new Map(boxes.map((b) => [b.id, b])), arrows = live.filter((e) => e.type === "arrow" && !(e.customData && e.customData.chain));
  const joined = (e) => e.startBinding && e.endBinding && byId.has(e.startBinding.elementId) && byId.has(e.endBinding.elementId) && e.startBinding.elementId !== e.endBinding.elementId;
  const links = named.links.map((l) => ({ ...l, id: arrows.find((e) => joined(e) && e.startBinding.elementId === l.from && e.endBinding.elementId === l.to).id }));
  const notes = named.notes.map((n) => {
    const e = live.find((x) => x.id === n.id), kept = now.notes.find((o) => o.id === n.id), stay = kept && byId.has(kept.by) && moved.has(kept.by) ? kept.by : n.by; // one by a box that was dragged goes along with it
    const from = laid.get(stay) || byId.get(stay);
    return { id: n.id, words: String(e.originalText || e.text), by: stay, dx: from ? e.x - from.x : 0, dy: from ? e.y - from.y : 0, x: e.x, y: e.y };
  });
  const known = new Set([...boxes.map((b) => b.id), ...links.map((l) => l.id), ...notes.map((n) => n.id)]);
  const rest = live.filter((e) => !known.has(e.id) && !(e.customData && e.customData.chain) && !(e.type === "text" && e.containerId && known.has(e.containerId)) && e.type !== "arrow" || (e.type === "arrow" && !(e.customData && e.customData.chain) && !joined(e)));
  return { plan: { rows, links, notes, rest }, moved, live, boxes };
}

function changed(elements, s) {
  state = s;
  buttons();
  drop(elements, s);
  if (!now || !resting(s)) return;
  const { plan, moved, live, boxes } = planIn(elements);
  if (same(plan, now)) {
    if (moved.size || boxes.some((b) => { const p = laid.get(b.id); return Math.abs(p.w - b.w) > 1 || Math.abs(p.h - b.h) > 1 || Math.abs(p.x - b.x) > .5 || Math.abs(p.y - b.y) > .5; }) || live.filter((e) => e.customData && e.customData.chain).length !== chained(now)) show(now); // put back in its place
    return;
  }
  was.push(now);
  if (was.length > 100) was.shift();
  next = [];
  show(plan);
  tell(0); // whoever lets go of a step may close the board right after
}
const chained = (p) => p.rows.slice(1).reduce((n, r, i) => n + pairs(p.rows[i], r).length, 0);

// The chat's page hears what the plan is now, a moment after the last change.
function tell(wait = 120) {
  clearTimeout(telling);
  telling = setTimeout(() => {
    const elements = api.getSceneElements(), plan = readBoard(elements), key = JSON.stringify([now.rows, plan.links, plan.notes, plan.loose, plan.other]);
    if (key === sent) return;
    sent = key;
    say({ type: "chimera-plan-drawn", plan: { ...plan, rows: now.rows }, elements: JSON.parse(JSON.stringify(elements)) });
  }, wait);
}

// ---------- where it would land ----------
function drop(elements, s) {
  const line = $("#drop");
  const ids = s.selectedElementsAreBeingDragged ? Object.keys(s.selectedElementIds).filter((id) => laid.has(id)) : [];
  if (ids.length !== 1 || !now) { line.style.display = "none"; return; }
  const b = boxesOf(elements).find((x) => x.id === ids[0]), rows = now.rows.map((r) => r.filter((x) => x.id !== b.id).map((x) => laid.get(x.id))).filter((r) => r.length);
  const t = target(b, rows), at = now.rows.findIndex((r) => r.some((x) => x.id === b.id)), alone = now.rows[at].length === 1;
  if (!rows.length || (alone && !t.join && t.row === at)) { line.style.display = "none"; return; } // back where it was
  let x, y, w, h;
  if (t.join) {
    const r = rows[t.row], right = b.x + b.w / 2 > r.reduce((n, o) => n + o.x + o.w / 2, 0) / r.length;
    x = right ? Math.max(...r.map((o) => o.x + o.w)) + BESIDE / 2 : Math.min(...r.map((o) => o.x)) - BESIDE / 2;
    y = Math.min(...r.map((o) => o.y)); w = 0; h = Math.max(...r.map((o) => o.y + o.h)) - y;
  } else {
    const up = rows[t.row - 1], down = rows[t.row];
    y = up && down ? (Math.max(...up.map((o) => o.y + o.h)) + Math.min(...down.map((o) => o.y))) / 2 : up ? Math.max(...up.map((o) => o.y + o.h)) + BELOW / 2 : Math.min(...down.map((o) => o.y)) - BELOW / 2;
    x = -WIDE / 2; w = WIDE; h = 0;
  }
  const z = s.zoom.value, box = $("#draw").getBoundingClientRect();
  Object.assign(line.style, { display: "block", left: `${box.left + (x + s.scrollX) * z - (w ? 0 : 2)}px`, top: `${box.top + (y + s.scrollY) * z - (h ? 0 : 2)}px`, width: `${w ? w * z : 4}px`, height: `${h ? h * z : 4}px` });
}

// ---------- the bar ----------
const picked = () => (state ? Object.keys(state.selectedElementIds).filter((id) => state.selectedElementIds[id]) : []);
function buttons() {
  const b = (what) => $(`#bar [data-do="${what}"]`), tool = state && state.activeTool.type;
  b("undo").disabled = !was.length;
  b("redo").disabled = !next.length;
  b("delete").disabled = !picked().length;
  b("arrow").setAttribute("aria-pressed", String(tool === "arrow"));
  b("note").setAttribute("aria-pressed", String(tool === "text"));
}
// Opens a new step's words, as a double-click does, picked so that what's typed takes their place. All at once: a phone
// brings its keyboard only for what happens in the tap itself.
function typeInto(id) {
  flushSync(() => api.updateScene({ appState: { selectedElementIds: { [id]: true } }, captureUpdate: CaptureUpdateAction.NEVER }));
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", code: "Enter", bubbles: true, cancelable: true }));
  const t = $("textarea.excalidraw-wysiwyg");
  if (t) t.select();
}
function fit(whole = true) {
  const box = $("#draw").getBoundingClientRect(), all = [...laid.values()];
  if (!all.length) return;
  const l = Math.min(...all.map((p) => p.x)), r = Math.max(...all.map((p) => p.x + p.w)), t = Math.min(...all.map((p) => p.y)), b = Math.max(...all.map((p) => p.y + p.h));
  const across = (box.width - 32) / (r - l), down = (box.height - 40) / (b - t);
  const z = Math.min(1, Math.max(.3, whole ? Math.min(across, down) : Math.min(across, Math.max(down, .72)))); // at first its words can be read, and it's scrolled to where it begins
  const high = (b - t) * z;
  api.updateScene({ appState: { zoom: { value: z }, scrollX: box.width / 2 / z - (l + r) / 2, scrollY: (high < box.height - 40 ? (box.height - high) / 2 : 20) / z - t }, captureUpdate: CaptureUpdateAction.NEVER });
}
function zoom(by) {
  const box = $("#draw").getBoundingClientRect(), z = state.zoom.value, to = Math.min(3, Math.max(.2, z * by));
  api.updateScene({ appState: { zoom: { value: to }, scrollX: state.scrollX + box.width / 2 / to - box.width / 2 / z, scrollY: state.scrollY + box.height / 2 / to - box.height / 2 / z }, captureUpdate: CaptureUpdateAction.NEVER });
}
function back(from, to) {
  if (!from.length) return;
  to.push(now);
  show(from.pop());
}
const DO = {
  step() {
    const at = now.rows.findIndex((r) => r.some((s) => picked().includes(s.id))), id = "n" + Date.now().toString(36) + Math.floor(Math.random() * 1296).toString(36);
    was.push(now);
    next = [];
    const rows = [...now.rows];
    rows.splice(at < 0 ? rows.length : at + 1, 0, [{ id, name: "New step", lines: [] }]);
    flushSync(() => show({ ...now, rows }, [id]));
    const p = laid.get(id), s = state, box = $("#draw").getBoundingClientRect(), y = (p.y + p.h + s.scrollY) * s.zoom.value;
    if (y > box.height - 20 || y < 60) api.updateScene({ appState: { scrollY: box.height / 2 / s.zoom.value - p.y }, captureUpdate: CaptureUpdateAction.NEVER });
    typeInto(id);
  },
  arrow() { api.setActiveTool({ type: state.activeTool.type === "arrow" ? "selection" : "arrow" }); },
  note() { api.setActiveTool({ type: state.activeTool.type === "text" ? "selection" : "text" }); },
  delete() {
    const ids = new Set(picked());
    api.updateScene({ elements: api.getSceneElementsIncludingDeleted().map((e) => (ids.has(e.id) || ids.has(e.containerId) ? { ...e, isDeleted: true, version: e.version + 1 } : e)), appState: { selectedElementIds: {} }, captureUpdate: CaptureUpdateAction.NEVER });
  },
  undo() { back(was, next); },
  redo() { back(next, was); },
  in() { zoom(1.25); },
  out() { zoom(.8); },
  fit() { fit(); },
};
$("#bar").addEventListener("click", (e) => { const b = e.target.closest("[data-do]"); if (b && api && now) DO[b.dataset.do](); });
// Undo is the plan's, not the drawing's. In a box's words it's the words' own.
window.addEventListener("keydown", (e) => {
  if (!(e.metaKey || e.ctrlKey) || e.altKey || !/^[zy]$/i.test(e.key) || /^(textarea|input)$/i.test(e.target.tagName || "")) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  if (/y/i.test(e.key) || e.shiftKey) DO.redo(); else DO.undo();
}, true);

// On a touch screen one finger on the bare paper moves it, as it does anywhere on a phone (Excalidraw would draw a frame round
// boxes to pick them), and two zoom. A finger on a box, or with a tool in hand, is Excalidraw's.
const fingers = new Map();
let view = null; // where the paper is while fingers move it: Excalidraw's own state comes a moment later
function onSomething(e) {
  const r = $("#draw").getBoundingClientRect(), z = state.zoom.value, x = (e.clientX - r.left) / z - state.scrollX, y = (e.clientY - r.top) / z - state.scrollY, near = 10 / z;
  return api.getSceneElements().some((o) => !o.locked && x > o.x - near && x < o.x + o.width + near && y > o.y - near && y < o.y + o.height + near);
}
$("#draw").addEventListener("pointerdown", (e) => {
  if (e.pointerType !== "touch" || !now || !state || state.editingTextElement) return;
  if (!fingers.size && (state.activeTool.type !== "selection" || onSomething(e))) return;
  e.stopPropagation();
  fingers.set(e.pointerId, { x: e.clientX, y: e.clientY });
  if (fingers.size === 1) view = { z: state.zoom.value, x: state.scrollX, y: state.scrollY };
  if (fingers.size === 1 && picked().length) api.updateScene({ appState: { selectedElementIds: {} }, captureUpdate: CaptureUpdateAction.NEVER });
}, true);
window.addEventListener("pointermove", (e) => {
  const f = fingers.get(e.pointerId);
  if (!f) return;
  e.stopPropagation();
  const mid = () => { const a = [...fingers.values()].slice(0, 2); return { x: a.reduce((s, p) => s + p.x, 0) / a.length, y: a.reduce((s, p) => s + p.y, 0) / a.length, d: a.length > 1 ? Math.hypot(a[0].x - a[1].x, a[0].y - a[1].y) : 0 }; };
  const was = mid();
  f.x = e.clientX;
  f.y = e.clientY;
  const is = mid(), r = $("#draw").getBoundingClientRect(), z = view.z, to = was.d > 20 ? Math.min(3, Math.max(.2, z * is.d / was.d)) : z;
  view = { z: to, x: (is.x - r.left) / to - ((was.x - r.left) / z - view.x), y: (is.y - r.top) / to - ((was.y - r.top) / z - view.y) }; // what was under the fingers stays under them
  api.updateScene({ appState: { zoom: { value: view.z }, scrollX: view.x, scrollY: view.y }, captureUpdate: CaptureUpdateAction.NEVER });
}, true);
for (const t of ["pointerup", "pointercancel"]) window.addEventListener(t, (e) => { if (fingers.delete(e.pointerId)) e.stopPropagation(); }, true);

// ---------- the chat's page ----------
function open(plan, elements) {
  was = [];
  next = [];
  sent = "";
  if (elements && elements.length) { // as it was left
    const all = restoreElements(elements, null).filter((e) => !e.isDeleted);
    now = { rows: rowsOf(boxesOf(all)).map((r) => r.map(({ id }) => ({ id }))), links: [], notes: [], rest: [] };
    laid = new Map(boxesOf(all).map((b) => [b.id, b]));
    now = planIn(all).plan;
    api.updateScene({ elements: all, captureUpdate: CaptureUpdateAction.NEVER });
    tell();
  } else show({ rows: plan.rows, links: [], notes: [], rest: [] }, []);
  fit(false);
  opened = true;
  say({ type: "chimera-plan-shown" });
}
window.addEventListener("message", (e) => {
  if (e.source !== parent || !e.data || typeof e.data.type !== "string" || !api) return;
  if (e.data.type === "chimera-plan-open") open(e.data.plan, e.data.elements);
});
window.addEventListener("resize", () => { if (opened) fit(false); });
document.addEventListener("keydown", (e) => { if (e.key === "Escape" && state && !state.editingTextElement && state.activeTool.type === "selection" && !picked().length) say({ type: "chimera-plan-escape" }); }, true);

$("#draw").textContent = "";
createRoot($("#draw")).render(React.createElement(Excalidraw, {
  theme: "dark", autoFocus: true, handleKeyboardGlobally: true, detectScroll: false, aiEnabled: false, validateEmbeddable: false,
  initialData: { elements: [], appState: { viewBackgroundColor: PAPER, currentItemFontFamily: 2, currentItemFontSize: 16, currentItemRoughness: 0, currentItemStrokeColor: MINE, currentItemStrokeWidth: 2, currentItemBackgroundColor: "transparent", currentItemRoundness: "round", objectsSnapModeEnabled: false } },
  UIOptions: { canvasActions: { changeViewBackgroundColor: false, clearCanvas: false, export: false, loadScene: false, saveToActiveFile: false, toggleTheme: false, saveAsImage: false }, tools: { image: false } },
  excalidrawAPI: (a) => { if (api) return; api = a; window.board = { api: a, plan: () => now, laid: () => laid }; setTimeout(() => say({ type: "chimera-plan-ready" })); },
  onChange: changed,
}));
})();
