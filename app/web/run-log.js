"use strict";

// run-log.js: the log of a prompt in a long run (long-run.js opens it under the prompt's row): what it was asked, thought
// and wrote, what it was sent back for, and what came then, in the order it happened, each with a small icon (marks.js) on a
// thread in its computer's colour (the user's ask, Dec 27 2026: "to see the full log of each prompt from each computer").
// What was written again shows only the lines that changed. A long one is cut short, and More shows all of it. There's no
// Less: a click on the prompt's row closes the whole log, and nothing else does ("maybe no minimize tab needed on the final
// level?").
// Loaded before app.js.

const RL_HEADS = { asked: ["asked", "Asked"], thought: ["thinking", "Thought"], wrote: ["writing", "Wrote"], again: ["writing", "Wrote it again"], same: ["writing", "Wrote the same again"], said: ["writing", "Answered"],
  used: ["trying", "Used its tools"], made: ["modeling", "Made"], back: ["back", "Sent back"], bad: ["failed", "Failed"], off: ["rest", "Called off"] };
const RL_CODE = 12, RL_DIFF = 16; // how many lines of a program, and of what changed in one, stand there at first

// rlCode is the program a reply is, when it's hardly anything else: { lang, text }. An answer in JSON isn't one.
function rlCode(text) {
  let best = null;
  for (const m of String(text).matchAll(/^```([\w+#.-]*)[^\n]*\n([\s\S]*?)(?:^```[ \t]*$|(?![\s\S]))/gm)) if (!best || m[2].length > best.text.length) best = { lang: m[1] || "", text: m[2].replace(/\s+$/, "") };
  return best && !/^json$/i.test(best.lang) && best.text.split("\n").length > 3 && best.text.length > .6 * String(text).trim().length ? best : null;
}

// rlDiff is the lines that changed from one text to the next, each with + or - before it, or null when they're too long to
// tell. of is how many lines the new one has.
function rlDiff(was, is) {
  const a = was.split("\n"), b = is.split("\n");
  let s = 0, e = 0;
  while (s < a.length && s < b.length && a[s] === b[s]) s++;
  while (e < a.length - s && e < b.length - s && a[a.length - 1 - e] === b[b.length - 1 - e]) e++;
  const A = a.slice(s, a.length - e), B = b.slice(s, b.length - e), n = A.length, m = B.length;
  if (n * m > 4e6) return null;
  const w = m + 1, L = new Uint16Array((n + 1) * w); // how many lines the rests from here have in common
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) L[i * w + j] = A[i] === B[j] ? L[(i + 1) * w + j + 1] + 1 : Math.max(L[(i + 1) * w + j], L[i * w + j + 1]);
  const lines = [];
  let i = 0, j = 0, more = 0, less = 0;
  while (i < n || j < m) {
    if (i < n && j < m && A[i] === B[j]) { i++; j++; } else if (j >= m || (i < n && L[(i + 1) * w + j] >= L[i * w + j + 1])) { lines.push("-" + A[i++]); less++; } else { lines.push("+" + B[j++]); more++; }
  }
  return { lines, changed: more || less, of: b.length };
}

// rlEntries is what happened in a prompt's chat, one after the other. did: what its step began with, for a Head's. from, to:
// the stretch of the chat that's this prompt's, where the same one went on for another. What was written before it counts for
// what changed.
function rlEntries(sess, did, from = 0, to = Infinity) {
  const out = [], told = [], all = sess.messages || [];
  let code = "";
  for (const m of all.slice(0, from)) { const c = m.role !== "user" && rlCode((m.content || "").trim()); if (c) code = c.text; }
  all.slice(from, to).forEach((m) => {
    const text = (m.content || "").trim(), live = m.status === "pending";
    if (m.role === "user") {
      const files = attachedHTML(m);
      if (!out.length) out.push({ kind: "asked", text, files });
      else { out.push({ kind: "back", text, files, known: told.includes(text) }); told.push(text); }
      return;
    }
    for (const r of m.rounds || []) out.push({ kind: "used", html: roundHTML(r, m._session || "") });
    if (m.thinking) out.push({ kind: "thought", text: m.thinking.trim(), secs: m.think_s || 0, live: live && !text });
    const c = text && rlCode(text);
    if (c) {
      const d = code && code !== c.text && !live ? rlDiff(code, c.text) : null;
      if (code === c.text) out.push({ kind: "same" });
      else if (d) out.push({ kind: "again", ...d });
      else out.push({ kind: "wrote", text: c.text, lang: c.lang, live, again: !!code });
      if (!live) code = c.text;
    } else if (text) out.push({ kind: "said", text, live });
    const files = filesHTML(m);
    if (files) out.push({ kind: "made", html: files, did });
    if (m.status === "error") out.push({ kind: "bad", text: m.error || "Something went wrong." });
    if (m.status === "cancelled") out.push({ kind: "off", text: "Somebody else was quicker, or it was stopped." });
    if (live && !m.thinking && !text) out.push({ kind: "said", text: "", live, wait: true });
  });
  return out;
}

// rlHTML is one of them. key: its name, for More. whole: all of it is wanted. who: the computer, where several answered.
function rlHTML(e, key, hue, whole, who = "") {
  const [pic, word] = RL_HEADS[e.kind], ink = e.kind === "bad" ? "failed" : "", caret = e.live ? '<span class="caret"></span>' : "";
  const facts = e.kind === "asked" ? `${fmtNum(e.text.length)} letters` : e.kind === "again" ? `${fmtNum(e.changed)} of ${plural(e.of, "line")} changed` : e.kind === "wrote" ? plural(e.text.split("\n").length, "line")
    : e.kind === "thought" && !e.live ? [e.secs >= 1 ? fmtDur(e.secs) : "", `about ${fmtNum(Math.round(e.text.length / 4))} tokens`].filter(Boolean).join(", ") : e.known ? "for the same again" : "";
  let long = false, body = "";
  const words = (most, cls = "") => { // text as it is, cut after a few lines: its beginning, or its end while it's being written
    long = !e.live && e.text.length > most;
    const s = e.live && e.text.length > 900 ? "…" + e.text.slice(-880) : e.text;
    return e.text || e.live ? `<p${long && !whole ? ` class="cut${cls}"` : ""}>${esc(s)}${caret}</p>` : "";
  };
  switch (e.kind) {
    case "asked": body = words(220) + (e.files || ""); break;
    case "thought": body = words(420); break;
    case "back": body = e.known ? "" : words(500, " more") + (e.files || ""); break;
    case "bad": case "off": body = `<p>${esc(e.text)}</p>`; break;
    case "used": case "made": body = `<div class="rl-made">${e.html}</div>`; break;
    case "said":
      long = !e.live && e.text.length > 1500;
      body = e.wait ? '<p class="lr-dim">Reading what it was asked…</p>' : `<div class="rl-said${long && !whole ? " cut" : ""}">${md(e.text, e.live ? { live: true } : {})}</div>`;
      break;
    case "wrote": case "again": {
      const all = e.kind === "wrote" ? e.text.split("\n") : e.lines, most = e.kind === "wrote" ? RL_CODE : RL_DIFF;
      long = !e.live && all.length > most + 2;
      const shown = e.live ? all.slice(-RL_CODE) : long && !whole ? all.slice(0, most) : all;
      body = `<pre>${e.kind === "wrote" ? highlightCode(shown.join("\n"), e.lang || "js", false) : shown.map((l) => `<span class="${l[0] === "+" ? "add" : "del"}">${esc(l)}</span>`).join("")}${caret}${long && !whole ? `${e.kind === "wrote" ? "\n" : ""}…` : ""}</pre>`;
    }
  }
  return `${markHTML("", ink || "ended", hue, "", false, { still: e.kind === "made" && e.did === "drawing" ? "drawing" : pic })}<div><div class="hd"><b>${who || (e.kind === "wrote" && e.again ? RL_HEADS.again[1] : word)}</b><span>${esc(facts)}</span>${long && !whole ? `<button type="button" class="link small" data-lr-whole="${esc(key)}">More</button>` : ""}</div>${body}</div>`;
}
