// What organize_files did, under a reply, with Undo (web/files.js): run by TestThePageOffersUndo.
"use strict";
const fs = require("fs"), vm = require("vm");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more ? "\n  " + more : "")); } };

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
// A page of three replies: a.undos box in each, found by $ and $$ as the page's own do.
const page = [];
const reply = (m) => { const box = { hidden: true, innerHTML: "", isConnected: true }, el = { box, _m: m }; box.closest = () => el; page.push(el); return el; };
let timers = [], sent = [], said = [], answers = {}, places = [];
const ctx = vm.createContext({
  esc, chi: (name) => `<svg data-chi="${name}"></svg>`, toolLineHTML: (s) => esc(s).replace(/`([^`]+)`/g, "<code>$1</code>"),
  $: (sel, el) => (el ? el.box : {}), $$: () => page.map((el) => el.box), setHTML: (el, html) => { el.innerHTML = html; },
  setTimeout: (f) => { timers.push(f); return timers.length; }, clearTimeout: (i) => { if (i) timers[i - 1] = null; },
  toast: (words, wrong) => said.push([words, !!wrong]), livePlace: () => { places.push("looked"); return () => places.push("kept"); },
  api: async (method, path, body) => { sent.push([method, path, body && body.id]); const a = answers[method]; if (a instanceof Error) throw a; return a; },
});
vm.runInContext(fs.readFileSync(process.argv[2], "utf8") + "\nthis.fillUndos = fillUndos; this.undosIn = undosIn; this.undoClick = undoClick;", ctx);
const run = async () => { const t = timers; timers = []; for (const f of t) if (f) await f(); };
const call = (undo, shown) => ({ name: "organize_files", args: {}, shown, undo });

(async () => {
  const live = reply({ status: "pending", rounds: [{ calls: [call("u1", "Moved 3")] }] });
  ctx.fillUndos(live, live._m);
  check("nothing while it's still at work", live.box.hidden && !timers.length && !sent.length);

  const first = reply({ status: "done", rounds: [{ calls: [call("u1", "Moved 30 and put `<b>.txt` in the Trash"), { name: "read_file", shown: "Read x" }] }, { calls: [call("u2", "Made a folder"), call("", "Undid the last change")] }] });
  const other = reply({ status: "done", rounds: [{ calls: [{ name: "read_file", shown: "Read x" }] }] });
  answers.GET = { open: ["u1"], undone: [] };
  ctx.fillUndos(first, first._m);
  ctx.fillUndos(other, other._m);
  check("nothing until Chimera says what can be undone", first.box.hidden && timers.filter(Boolean).length === 1);
  await run();
  const html = first.box.innerHTML;
  check("asked once", sent.length === 1 && sent[0].join() === "GET,/api/files-undo,", JSON.stringify(sent));
  check("a line with Undo for the one that can be", !first.box.hidden && (html.match(/data-undo="u1"/g) || []).length === 1 && html.includes(">Undo</button>"), html);
  check("none for one that can't any more", !html.includes("u2") && !html.includes("Made a folder"));
  check("a file's name can't be markup", html.includes("<code>&lt;b&gt;.txt</code>") && !html.includes("<b>"), html);
  check("the chat stays where it is as the line comes in", places.join() === "looked,kept", places.join());
  check("a reply that moved nothing shows nothing", other.box.hidden && other.box.innerHTML === "");
  ctx.fillUndos(first, first._m);
  check("drawn again, it doesn't ask again", !timers.filter(Boolean).length && sent.length === 1);

  // Undo: asked once, said in words, and the line says so from then on.
  const button = { dataset: { undo: "u1" }, disabled: false, textContent: "Undo", isConnected: false };
  const e = { target: { closest: () => button } };
  answers.POST = { words: "Put back 30 things. Not put back: ~/a.txt (it's been changed since).", back: 30, left: 1 };
  answers.GET = { open: [], undone: ["u1"] };
  const going = ctx.undoClick(e);
  check("its button sleeps while it's put back", button.disabled && button.textContent === "Putting back…");
  await ctx.undoClick(e);
  await going;
  check("sent once", sent.filter((s) => s[0] === "POST").length === 1 && sent[1].join() === "POST,/api/files-undo,u1", JSON.stringify(sent));
  check("what came back is said, as something to look at when a thing was left", said.length === 1 && said[0][0].startsWith("Put back 30 things.") && said[0][1], JSON.stringify(said));
  check("and stays on the line, with no button", first.box.innerHTML.includes(" · Put back 30 things. Not put back: ~/a.txt (it&#39;s been changed since).") && !first.box.innerHTML.includes("data-undo"), first.box.innerHTML);

  // One that can't be: why, and the button is there again.
  const again = { dataset: { undo: "u9" }, disabled: false, textContent: "Undo", isConnected: true };
  answers.POST = new Error("That can't be undone any more: Chimera keeps the last 20.");
  await ctx.undoClick({ target: { closest: () => again } });
  check("a no says why", said[1][0].startsWith("That can't be undone any more") && said[1][1] && !again.disabled && again.textContent === "Undo", JSON.stringify(said));
  await ctx.undoClick({ target: { closest: () => null } });
  check("a click beside it does nothing", sent.filter((s) => s[0] === "POST").length === 2);

  // Part of it put back, and the rest can still be: what was is said, and the button stays.
  const part = reply({ status: "done", rounds: [{ calls: [call("u3", "Moved 5")] }] });
  answers.GET = { open: ["u3"], undone: ["u1"] };
  ctx.fillUndos(part, part._m);
  await run();
  answers.POST = { words: "Put back 3 things. Not put back: ~/x (something has its old name now).", back: 3, left: 1 };
  await ctx.undoClick({ target: { closest: () => ({ dataset: { undo: "u3" }, isConnected: false }) } });
  check("part of it put back leaves the button, and says what was", part.box.innerHTML.includes(" · Put back 3 things. Not put back: ~/x (something has its old name now).") && part.box.innerHTML.includes('data-undo="u3"'), part.box.innerHTML);

  // Drawn again while something big goes back to its disk, the button goes on sleeping, in another window too.
  answers.GET = { open: ["u3"], undone: ["u1"], now: ["u3"] };
  part.box._m = null;
  ctx.fillUndos(part, part._m);
  await run();
  check("asleep while it's being put back", part.box.innerHTML.includes(" disabled>Putting back…</button>") && !part.box.innerHTML.includes(">Undo<"), part.box.innerHTML);
  answers.GET = { open: ["u3"], undone: ["u1"], now: [] };
  part.box._m = null;
  ctx.fillUndos(part, part._m);
  await run();
  check("and awake after it", part.box.innerHTML.includes(">Undo</button>") && !part.box.innerHTML.includes("disabled"), part.box.innerHTML);

  // A reply written in place of one that moved files has that one's Undo, from its first moment on.
  const instead = reply({ status: "pending", undos: [{ shown: "Moved 2", undo: "u5" }, { shown: "Wrote notes.md" }], rounds: [{ calls: [call("u6", "Moved 1")] }] });
  answers.GET = { open: ["u5", "u6"], undone: ["u1"] };
  ctx.fillUndos(instead, instead._m);
  await run();
  check("the Undo of the reply before it, while it's written", instead.box.innerHTML.includes('data-undo="u5"') && !instead.box.innerHTML.includes("u6") && !instead.box.innerHTML.includes("notes.md"), instead.box.innerHTML);
  instead._m.status = "";
  ctx.fillUndos(instead, instead._m);
  check("it's asked again as it ends", timers.filter(Boolean).length === 1);
  await run();
  check("and then its own beside it", /data-undo="u5".*data-undo="u6"/.test(instead.box.innerHTML), instead.box.innerHTML);

  console.log(`${n - bad}/${n} checks passed`);
  process.exit(bad ? 1 : 0);
})();
