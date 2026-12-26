"use strict";

// plan-read.js: a plan a model wrote, read as steps (readPlan), a drawing of one read as steps again (readBoard), and what
// a person changed in that drawing, in sentences a model can act on (planChanges, planMessage). Only words and numbers go in
// and out: the chat's page (plans.js) and the drawing board (plan-board/board.js) both load it.
//
// A plan is { title, rows, links, notes }. rows go from the top down, and what stands in one row happens at the same time: each
// step { id, name, lines }. links are arrows the person drew: from has to be done before to. notes are words by a step.

const planRead = (() => {
  // ---------- a reply's plan ----------
  // What makes a numbered list a plan rather than instructions or a list of films: the words of whoever asked, or its own head.
  const ASKED = /\b(?:plans?|planning|outline|road ?map|itinerary|schedule|time ?line|milestones?|phases?|agenda|curriculum|syllabus|work ?flow|to-?do list|check ?list|strategy|break (?:it|this|that|them) (?:down|into|up))\b/i;
  const KIND = /^(step|phase|stage|part|milestone|sprint|week|day|month|quarter|session|lesson|module)\s*#?\s*(\d+|[ivx]+|one|two|three|four|five|six|seven|eight|nine|ten)\b[\s:.)–—-]*(.*)$/i;
  const DATED = /^(?:week|day|month|quarter)$/i;        // "Day 2: Rome" is known by its day, "Step 2: Build it" by what it says
  const PLANNED = /^(?:phase|stage|milestone|sprint|week|day|month|quarter)$/i;
  const SAME = /\b(?:at the same time as|same time as|in parallel (?:with|to)|parallel (?:with|to)|alongside|together with|while (?:doing )?)\s*(?:step|phase|stage|part)?s?\s*#?(\d+)\b/i;
  const LINES = 8, WIDE = 90, STEPS = 40;

  const plain = (s) => s.replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/\[([^\]]+)\]\([^)]*\)/g, "$1").replace(/(\*\*|__|`)/g, "").replace(/(^|\s)[*_](\S(?:.*?\S)?)[*_](?=\s|[.,;:!?)]|$)/g, "$1$2").replace(/\s+/g, " ").trim();
  const cut = (s, n = WIDE) => (s.length <= n ? s : s.slice(0, n - 1).replace(/\s+\S*$/, "") + "…");
  // "**Build it**: one room" and "Build it – one room" → what it's called, and what it says of it
  function parts(s) {
    let m = /^\s*(?:\*\*|__)(.+?)(?:\*\*|__)\s*(?:\([^)]*\)\s*)?[:.–—-]*\s*(.*)$/.exec(s);
    if (m) return [plain(m[1]).replace(/[:.]+$/, ""), plain(m[2])];
    const t = plain(s);
    m = /^(.{2,60}?)(?::\s+|\s+[–—-]\s+)(.+)$/.exec(t);
    if (m) return [m[1], m[2]];
    m = /^(.{2,}?[^\s.])\.\s+([A-Z0-9“"(].*)$/.exec(t);
    return m && m[1].length <= WIDE ? [m[1], m[2]] : [t.replace(/\.$/, ""), ""];
  }

  function readPlan(text, asked = "") {
    const lines = [];
    let fence = "";
    for (const l of String(text || "").split("\n")) { // code isn't looked into
      const f = /^\s*(`{3,}|~{3,})/.exec(l);
      if (f) { if (!fence) fence = f[1]; else if (f[1][0] === fence[0] && f[1].length >= fence.length) fence = ""; continue; }
      if (!fence) lines.push(l.replace(/\t/g, "    "));
    }
    const big = [], items = []; // headings and bold lines that count, and a list's items
    let head = "", least = 99;
    lines.forEach((l, i) => {
      const h = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*$/.exec(l), b = !h && /^\s{0,3}((?:\*\*|__)[^*_].*)$/.exec(l) && !/^\s{0,3}(?:\*\*|__).+?(?:\*\*|__)\s*[:–—-]?\s+\S.{60,}/.test(l);
      const said = h ? plain(h[2]) : b ? plain(l) : "", k = said && KIND.exec(said), n = said && /^(\d+)[.)]\s+(.+)$/.exec(said);
      if (k) big.push({ i, level: h ? h[1].length : 7, kind: k[1], name: DATED.test(k[1]) ? said : k[3] || said });
      else if (n && h) big.push({ i, level: h[1].length, kind: "", name: n[2] });
      const m = /^(\s*)(\d+)[.)]\s+(\S.*)$/.exec(l);
      if (m) { items.push({ i, in: m[1].length, n: Number(m[2]), text: m[3] }); least = Math.min(least, m[1].length); }
    });
    const under = (from, to, deeper) => { // the points below a step, as lines of its box
      const out = [];
      for (let i = from + 1; i < to && out.length < LINES; i++) {
        const m = /^(\s*)(?:[-*•+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?(\S.*)$/.exec(lines[i]);
        if (m && m[1].length >= deeper) { const p = plain(m[2]); if (p) out.push(cut(p)); }
      }
      return out;
    };
    let steps = null, kind = "", first = 0;
    // Phases with their points under them, else the numbered list.
    const level = [...new Set(big.map((b) => b.level))].map((l) => big.filter((b) => b.level === l)).sort((p, q) => q.length - p.length)[0] || [];
    const top = items.filter((x) => x.in === least);
    if (level.length >= 3) {
      kind = level[0].kind;
      first = level[0].i;
      steps = level.map((b, k) => {
        const end = level[k + 1] ? level[k + 1].i : lines.findIndex((l, i) => i > b.i && /^\s{0,3}(#{1,6}\s|---+\s*$)/.test(l)) + 1 || lines.length;
        const to = level[k + 1] ? end : Math.max(b.i + 1, end - 1);
        return { name: cut(plain(b.name).replace(/[:.]+$/, "")), lines: under(b.i, to, 0), all: lines.slice(b.i, to).join(" ") };
      });
    } else if (top.length >= 3) {
      // the longest run that counts up from where it starts
      let run = [], best = [];
      for (const x of top) { run = run.length && x.n === run.at(-1).n + 1 ? [...run, x] : [x]; if (run.length > best.length) best = run; }
      if (best.length >= 3) {
        first = best[0].i;
        steps = best.map((x, k) => {
          const next = best[k + 1] ? best[k + 1].i : lines.findIndex((l, i) => i > x.i && l.trim() && !/^\s{2,}/.test(l) && !/^\s*[-*•+]\s/.test(l));
          const to = next < 0 ? lines.length : next, k2 = KIND.exec(plain(x.text)), [name, about] = parts(k2 && k2[3] ? x.text.replace(/^(\W*)\w+\s*#?\s*\w+[\s:.)–—-]*/, "$1") : x.text);
          const more = under(x.i, to, x.in + 1);
          return { name: cut(name), lines: more.length ? more : about && !SAME.test(about.slice(0, 40)) ? [cut(about)] : [], all: lines.slice(x.i, to).join(" ") };
        });
      }
    }
    if (!steps || steps.length > STEPS || steps.some((s) => !/\p{L}{2}|[\u3040-\u9fff]/u.test(s.name))) return null;
    for (let i = first - 1; i >= 0 && !head; i--) { // what it's called
      const h = /^\s{0,3}#{1,6}\s+(.*?)\s*#*$/.exec(lines[i]) || /^\s{0,3}\*\*(.+?)\*\*:?\s*$/.exec(lines[i]);
      if (h) head = plain(h[1]).replace(/:$/, "");
    }
    // What was asked stands in the first words of a message: what's pasted after them may speak of schedules by itself.
    if (!PLANNED.test(kind) && !ASKED.test(asked.slice(0, 240)) && !ASKED.test(head) && !ASKED.test(lines.slice(0, first).join(" ").slice(-400))) return null;
    const rows = [], where = [];
    steps.forEach((s, i) => {
      const step = { id: "s" + (i + 1), name: s.name, lines: s.lines.map((l) => l.replace(new RegExp("\\s*\\(?(?:" + SAME.source + ")[^)]*\\)?\\.?$", "i"), "")).filter(Boolean) };
      const same = SAME.exec(s.all), w = same ? Number(same[1]) - 1 : -1;
      if (i && (w === i - 1 || (w >= 0 && w < i && where[w] === rows.length - 1))) rows.at(-1).push(step); // it says so itself
      else rows.push([step]);
      where.push(rows.length - 1);
      if (w === i + 1 && steps[w] && !SAME.test(steps[w].all)) steps[w].all += ` (same time as step ${i + 1})`;
    });
    return { title: head, rows, links: [], notes: [] };
  }

  // ---------- a drawing ----------
  const BOX = new Set(["rectangle", "ellipse", "diamond"]);
  const said = (e) => String((e && (e.originalText || e.text)) || "").trim();

  // The boxes of a drawing (Excalidraw's elements), with their words and where they stand.
  function boxesOf(elements) {
    const all = elements.filter((e) => !e.isDeleted), words = new Map();
    for (const e of all) if (e.type === "text" && e.containerId) words.set(e.containerId, said(e));
    return all.filter((e) => BOX.has(e.type)).map((e) => {
      const [name, ...lines] = (words.get(e.id) || "").split("\n").map((l) => l.trim());
      return { id: e.id, name: name || "", lines: lines.map((l) => l.replace(/^[•*-]\s*/, "")).filter(Boolean), x: e.x, y: e.y, w: e.width, h: e.height, ...(e.customData && e.customData.touched ? { touched: true } : {}) };
    });
  }
  const midX = (b) => b.x + b.w / 2, midY = (b) => b.y + b.h / 2;
  const apart = (a, b) => Math.abs(midX(a) - midX(b)) >= 0.6 * (a.w + b.w) / 2; // beside each other rather than on top

  // Boxes as rows, from the top down: one that stands beside another, at about its height, is in its row.
  function rowsOf(boxes) {
    const rows = [];
    for (const b of [...boxes].sort((p, q) => midY(p) - midY(q))) {
      const row = rows.at(-1);
      if (row && row.every((o) => apart(o, b)) && row.some((o) => Math.abs(midY(o) - midY(b)) <= Math.min(o.h, b.h) / 2)) row.push(b);
      else rows.push([b]);
    }
    return rows.map((r) => r.sort((p, q) => p.x - q.x));
  }
  // Rows once boxes were dragged elsewhere: where was each dropped? On a row's level beside its boxes it joins them, else it
  // goes between the rows. now: the boxes as they stand, rows: ids as they were, moved: the ids that were dragged or are new.
  function dropped(now, rows, moved) {
    const at = new Map(now.map((b) => [b.id, b]));
    const out = rows.map((r) => r.filter((id) => at.has(id) && !moved.has(id))).filter((r) => r.length);
    for (const b of now.filter((x) => moved.has(x.id)).sort((p, q) => midY(p) - midY(q))) {
      const t = target(b, out.map((r) => r.map((id) => at.get(id))));
      if (t.join) { const r = out[t.row]; r.push(b.id); r.sort((p, q) => at.get(p).x - at.get(q).x); }
      else out.splice(t.row, 0, [b.id]);
    }
    return out;
  }
  function target(b, rows) { // { row, join }: into that row, or a new one before it
    let best = -1, far = Infinity;
    rows.forEach((r, i) => { const d = Math.min(...r.map((o) => Math.abs(midY(o) - midY(b)))); if (d < far) { far = d; best = i; } });
    if (best < 0) return { row: 0, join: false };
    const r = rows[best], y = r.reduce((s, o) => s + midY(o), 0) / r.length, h = Math.max(...r.map((o) => o.h));
    if (r.every((o) => apart(o, b)) && Math.abs(midY(b) - y) <= Math.max(h, b.h) / 2) return { row: best, join: true };
    return { row: midY(b) < y ? best : best + 1, join: false };
  }

  // A drawing as a plan. loose: arrows of the person's that aren't joined to a box at both ends; other: shapes with no words.
  function readBoard(elements, title = "") {
    const all = elements.filter((e) => !e.isDeleted), boxes = boxesOf(all), ids = new Set(boxes.map((b) => b.id)), words = new Map();
    for (const e of all) if (e.type === "text" && e.containerId) words.set(e.containerId, said(e).replace(/\s+/g, " "));
    const links = [];
    let loose = 0, other = 0;
    for (const e of all) {
      const mine = e.customData && e.customData.chain;
      if (e.type === "arrow" && !mine) {
        const from = e.startBinding && e.startBinding.elementId, to = e.endBinding && e.endBinding.elementId;
        if (ids.has(from) && ids.has(to) && from !== to) { if (!links.some((l) => l.from === from && l.to === to)) links.push({ from, to, words: words.get(e.id) || "" }); } else loose++;
      } else if (e.type === "line" || e.type === "freedraw" || e.type === "image") other++;
    }
    const notes = all.filter((e) => e.type === "text" && !e.containerId && said(e)).map((e) => {
      const x = e.x + e.width / 2, y = e.y + e.height / 2, far = (b) => Math.hypot(Math.max(b.x - x, 0, x - b.x - b.w), Math.max(b.y - y, 0, y - b.y - b.h));
      const by = [...boxes].sort((p, q) => far(p) - far(q))[0];
      return { id: e.id, words: said(e).replace(/\s+/g, " "), by: by ? by.id : "" };
    });
    return { title, rows: rowsOf(boxes).map((r) => r.map(({ id, name, lines, touched }) => ({ id, name: name || "an empty box", lines, ...(touched ? { touched } : {}) }))), links, notes, loose, other };
  }

  // ---------- what was changed ----------
  const say = (s) => "“" + s + "”";
  const list = (a) => (a.length < 2 ? a.join("") : a.slice(0, -1).join(", ") + " and " + a[a.length - 1]);
  const flat = (p) => { const m = new Map(); p.rows.forEach((r, row) => r.forEach((s) => m.set(s.id, { ...s, row }))); return m; };

  // Where a step stands now: what comes right before it, right after it, and beside it.
  function place(id, plan) {
    const row = plan.rows.findIndex((r) => r.some((s) => s.id === id));
    const at = (n) => (plan.rows[n] || []).filter((s) => s.id !== id).map((s) => say(s.name)), beside = at(row), before = at(row - 1), after = at(row + 1);
    const where = before.length && after.length ? `after ${list(before)} and before ${list(after)}` : before.length ? "last, after " + list(before) : after.length ? "first, before " + list(after) : "alone";
    return "it comes " + where + (beside.length ? `, at the same time as ${list(beside)}` : "");
  }

  function planChanges(was, now) {
    const a = flat(was), b = flat(now), out = [], ask = [];
    const kept = [...a.keys()].filter((id) => b.has(id)), name = (id) => say((b.get(id) || a.get(id)).name);
    for (const id of kept) {
      const p = a.get(id), q = b.get(id);
      if (p.name !== q.name) out.push(`${say(p.name)} now says ${say(q.name)}.`);
      const gone = p.lines.filter((l) => !q.lines.includes(l)), added = q.lines.filter((l) => !p.lines.includes(l));
      if (gone.length === 1 && added.length === 1 && p.lines.length === q.lines.length) out.push(`In ${name(id)}, ${say(gone[0])} now says ${say(added[0])}.`);
      else {
        if (gone.length) out.push(`In ${name(id)}, ${list(gone.map(say))} ${gone.length === 1 ? "was" : "were"} taken out.`);
        if (added.length) out.push(`In ${name(id)}, ${list(added.map(say))} ${added.length === 1 ? "is" : "are"} new.`);
      }
    }
    for (const [id, s] of a) if (!b.has(id)) out.push(`${say(s.name)} was taken out.`);
    // Moved: the fewest steps that explain every two whose order isn't what it was, those that were dragged first.
    const order = (p, i, j) => Math.sign(p.get(i).row - p.get(j).row), other = (i, j) => i !== j && order(a, i, j) !== order(b, i, j);
    const rank = (p) => { const at = [...new Set(kept.map((id) => p.get(id).row))].sort((x, y) => x - y); return (id) => at.indexOf(p.get(id).row); }, ra = rank(a), rb = rank(b), far = (id) => Math.abs(rb(id) - ra(id));
    let left = [...kept];
    const moved = [];
    for (;;) {
      const off = new Map(left.map((i) => [i, left.filter((j) => other(i, j)).length])), some = left.filter((i) => off.get(i));
      if (!some.length) break;
      const by = some.some((i) => b.get(i).touched) ? some.filter((i) => b.get(i).touched) : some;
      const id = by.sort((p, q) => off.get(q) - off.get(p) || far(q) - far(p))[0]; // of two that swapped, the one that went further
      moved.push(id);
      left = left.filter((i) => i !== id);
    }
    for (const id of moved) out.push(`${name(id)} was moved: now ${place(id, now)}.`);
    for (const [id, s] of b) if (!a.has(id)) out.push(`${say(s.name)} is new: ${place(id, now)}.${s.lines.length ? ` It says: ${list(s.lines.map(say))}.` : ""}`);
    const key = (l) => l.from + ">" + l.to, had = new Map(was.links.map((l) => [key(l), l])), has = new Map(now.links.map((l) => [key(l), l]));
    for (const [k, l] of has) {
      if (!had.has(k)) out.push(`${name(l.from)} has to be done before ${name(l.to)}${l.words ? `: ${say(l.words)}` : ""}.`);
      else if (had.get(k).words !== l.words) out.push(`The arrow from ${name(l.from)} to ${name(l.to)} now says ${l.words ? say(l.words) : "nothing"}.`);
      if (b.get(l.from).row >= b.get(l.to).row) ask.push(`An arrow says ${name(l.from)} has to be done before ${name(l.to)}, but it stands ${b.get(l.from).row === b.get(l.to).row ? "beside" : "after"} it.`);
    }
    for (const [k, l] of had) if (!has.has(k) && b.has(l.from) && b.has(l.to)) out.push(`${name(l.from)} no longer has to be done before ${name(l.to)}.`);
    const old = new Map(was.notes.map((n) => [n.id, n]));
    for (const n of now.notes) if (!old.has(n.id) || old.get(n.id).words !== n.words) out.push(`A note${n.by && b.has(n.by) ? " by " + name(n.by) : ""}: ${say(n.words)}.`);
    for (const n of was.notes) if (!now.notes.some((m) => m.id === n.id)) out.push(`The note ${say(n.words)} was taken out.`);
    if (now.loose) ask.push(`${now.loose === 1 ? "An arrow isn't" : now.loose + " arrows aren't"} joined to a step at both ends, so nothing is said of ${now.loose === 1 ? "it" : "them"}.`);
    return { changes: out, unclear: ask };
  }

  // What the model is asked for with them.
  function planMessage(was, now) {
    const c = planChanges(was, now);
    if (!c.changes.length && !c.unclear.length) return "";
    return [`I changed your plan${was.title ? " " + say(was.title) : ""} in its drawing:`, ...c.changes.map((s) => "- " + s),
      ...(c.unclear.length ? ["", "Not clear, so ask me about it if it matters:", ...c.unclear.map((s) => "- " + s)] : []),
      "", "Its steps are now:", ...now.rows.map((r, i) => `${i + 1}. ${list(r.map((s) => s.name))}${r.length > 1 ? " (at the same time)" : ""}`),
      "", "Write the whole plan again with these changes worked in, and whatever else has to change because of them. End with one line on what's different."].join("\n");
  }

  return { readPlan, readBoard, boxesOf, rowsOf, dropped, target, planChanges, planMessage };
})();
if (typeof module === "object" && module.exports) module.exports = planRead;
