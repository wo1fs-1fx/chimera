// What a model did to your files with organize_files, under its reply once it's done: a line for each time, with
// Undo for as long as Chimera can put things back (files_undo.go keeps the last 20). The call's own line folds
// away with the rest of the run; this stays.

const undoState = { open: new Set(), undone: new Set(), now: new Set(), words: {} }; // by the ids the calls keep (c.undo)
const PUTTING_BACK = "Putting back…";
let undoTimer = 0;

// What a reply written in place of another (m.undos) took over from it comes first: that's there at once.
const undosIn = (m) => [...(m.undos || []), ...(m.status === "pending" ? [] : (m.rounds || []).flatMap((r) => r.calls || []))].filter((c) => c.undo);

function undosHTML(calls) {
  return calls.map((c) => {
    const undone = undoState.undone.has(c.undo), words = undoState.words[c.undo] || (undone ? "undone" : ""); // some of it may be left to put back
    if (!undone && !undoState.open.has(c.undo)) return ""; // it can't be undone any more
    const now = undoState.now.has(c.undo);
    return `<div class="file-card${undone ? " done" : ""}">${chi("folder")}<span class="file-name">${toolLineHTML(c.shown || "Changed files")}`
      + (words ? `<span class="file-size"> · ${esc(words)}</span>` : "")
      + (undone ? "</span></div>" : `</span><button type="button" class="btn small quiet" data-undo="${esc(c.undo)}" title="Puts back what hasn't been changed since"${now ? " disabled" : ""}>${now ? PUTTING_BACK : "Undo"}</button></div>`);
  }).join("");
}

function fillUndos(el, m) {
  const box = $(".undos", el);
  if (!box) return;
  const calls = undosIn(m), ended = m.status !== "pending";
  if ((box._m !== m || box._ended !== ended) && (calls.length || ended && (m.rounds || []).some((r) => (r.calls || []).some((c) => c.name === "organize_files")))) {
    box._m = m; // a reply seen for the first time, or one that has just ended: it may have undone what an earlier one did
    box._ended = ended;
    clearTimeout(undoTimer);
    undoTimer = setTimeout(loadUndos, 60);
  }
  const html = undosHTML(calls);
  box.hidden = !html;
  setHTML(box, html);
  box.onclick = undoClick;
}

// loadUndos asks which can still be undone, and draws them all again.
async function loadUndos() {
  try {
    const s = await api("GET", "/api/files-undo");
    undoState.open = new Set(s.open || []);
    undoState.undone = new Set(s.undone || []);
    undoState.now = new Set(s.now || []);
  } catch { return; } // the next reply asks again
  const place = livePlace($("#messages")); // the chat stays at its end, or where it's being read, as they come in
  for (const box of $$(".undos")) {
    const el = box.closest(".msg");
    if (el && el._m) fillUndos(el, el._m);
  }
  place();
}

async function undoClick(e) {
  const b = e.target.closest("[data-undo]");
  if (!b || b.disabled) return;
  const id = b.dataset.undo;
  b.disabled = true;
  b.textContent = PUTTING_BACK;
  try {
    const r = await api("POST", "/api/files-undo", { id });
    undoState.words[id] = r.words;
    toast(r.words, r.left > 0);
  } catch (err) {
    toast(err.message, true);
  }
  await loadUndos();
  if (b.isConnected) { b.disabled = false; b.textContent = "Undo"; } // it couldn't be, and nothing was drawn again
}
