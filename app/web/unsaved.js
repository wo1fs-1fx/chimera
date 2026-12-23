// unsaved.js: what you'd lose if this window went now, in words that go on from "You'd lose ", or "" for nothing.
// Chimera's own window asks for them before it quits or loads the page again (MainWindow.swift, unsaved). A browser
// asks its own question, for code and 3D models alone (beforeunload in app.js). Loaded after app.js, whose
// editors it looks at.
const typedIn = new WeakMap(); // a text box → what it held when you last typed in it
document.addEventListener("input", (e) => { if (e.target.tagName === "TEXTAREA") typedIn.set(e.target, e.target.value); }, true);

function chimeraUnsaved() {
  const lost = [];
  if (edit3d && edit3d.dirty) lost.push(`your changes to the 3D model ${edit3d.name}`);
  if (codeDrafts.size) lost.push("code you changed by hand");
  if (skillDlg && Object.keys(skillDlg.edits).length) lost.push(`your changes to the skill ${skillDlg.name}`);
  if ($$("#messages > .msg.user").some((el) => liveUnsaved(el) && ((el._m || {}).content || "").length >= 120)) lost.push("a message that wasn't sent");
  for (const ta of $$("textarea")) {
    if (ta.matches(".ce-input, .sk-edit") || typedIn.get(ta) !== ta.value || ta.value.trim().length < 120) continue; // a few words are soon typed again
    const shut = ta.closest("[hidden]");
    if (shut && !shut.classList.contains("view")) continue; // a form that's closed; one in another section still waits for you
    if (ta.dataset.styleNote && ta !== document.activeElement) continue; // saved as you leave it
    const box = ta.closest('[role="dialog"], .panel'), title = box && $("h2", box);
    lost.push(ta.id === "prompt" ? "the message you're writing" : ta.dataset.styleNote ? "your note on a style" : title ? `what you wrote in “${title.textContent.trim()}”` : "what you're writing in the chat");
  }
  return lost.length ? listWords([...new Set(lost)]) : "";
}
