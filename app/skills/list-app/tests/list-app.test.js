// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
T.assert(window.app && ["add", "edit", "toggle", "remove", "undo", "move", "startEdit", "visible", "counts", "exportJSON", "importJSON", "setFilter", "setQuery"].every((f) => typeof app[f] === "function"), "window.app has its functions");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5, "text and muted text read on a row");
T.assert(contrast("--accent-ink", "--accent") >= 4.5 && contrast("--accent", "--surface") >= 3, "the accent and the text on it read");

// Storage: in the chat's sandbox nothing lasts; the app says so and works all the same.
let canStore = false;
try { localStorage.setItem("list-app-test", "1"); localStorage.removeItem("list-app-test"); canStore = self.origin !== "null"; } catch (e) {}
T.assert(app.saved === canStore && document.getElementById("saved").textContent.startsWith(canStore ? "Saved" : "Not saved"), "it says whether it can save here (" + (canStore ? "it can" : "a sandbox: it can't") + ")");
const START = [{ text: "Water the plants", note: "The fern likes a little extra." }, { text: "Book the dentist" }, { text: "Read two chapters", note: "Before Friday's book club." },
  { text: "Pick up the parcel", done: true }, { text: "Plan the weekend walk", note: "Check the forecast first." }];
if (canStore) app.importJSON(JSON.stringify(START)); // a list saved before would differ

const rows = () => [...document.querySelectorAll("#list li")];
const texts = () => rows().map((li) => li.querySelector(".title").textContent);
const rowOf = (text) => rows().find((li) => li.querySelector(".title") && li.querySelector(".title").textContent === text);
const count = (k) => document.querySelector(`[data-filter="${k}"] b`).textContent;
const lastToast = () => [...document.querySelectorAll(".toast")].pop();
const key = (code, mods) => document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: code, code, bubbles: true, cancelable: true, ...mods }));
T.assert(texts().join() === START.map((x) => x.text).join(), "it starts with its five samples");
T.assert(count("all") === "5" && count("active") === "4" && count("done") === "1" && document.getElementById("sum").textContent === "4 to do · 1 done", "the counts: 5 in all, 4 to do, 1 done");

// Add: Enter in the box, or the button; an empty line isn't added.
const box = document.getElementById("new");
box.focus();
box.value = "Buy oat milk";
await T.key("Enter");
T.assert(texts()[0] === "Buy oat milk" && box.value === "" && count("all") === "6", "Enter in the box adds to the top");
box.value = "Call the bank";
await T.click("#add");
box.value = "   ";
await T.click("#add");
T.assert(texts()[0] === "Call the bank" && app.items.length === 7, "so does Add, and a blank line is left out");

// Done, and the filters.
await T.click(rowOf("Book the dentist").querySelector(".check"));
T.assert(rowOf("Book the dentist").classList.contains("done") && rowOf("Book the dentist").querySelector(".check").getAttribute("aria-checked") === "true" && count("done") === "2", "its box marks it done");
await T.click('[data-filter="active"]');
T.assert(rows().length === 5 && rows().every((li) => !li.classList.contains("done")), "To do shows only what isn't done");
await T.click('[data-filter="done"]');
T.assert(texts().join() === "Book the dentist,Pick up the parcel", "Done shows only what's done");
await T.click('[data-filter="all"]');
T.assert(rows().length === 7 && document.querySelector('[data-filter="all"]').getAttribute("aria-pressed") === "true", "All shows everything again");

// Search: the text and the notes, in any case.
const q = document.getElementById("q");
q.value = "BOOK";
q.dispatchEvent(new Event("input", { bubbles: true }));
T.assert(texts().join() === "Book the dentist,Read two chapters", "search finds words in the text and the notes: " + texts().join(", "));
q.value = "zebra";
q.dispatchEvent(new Event("input", { bubbles: true }));
T.assert(!rows().length && document.getElementById("empty").checkVisibility(), "nothing matching says so");
app.setQuery("");
T.assert(rows().length === 7 && !document.getElementById("empty").checkVisibility(), "an empty search shows them all");

// Edit: a double-click or Edit; Enter or Save keeps it, Esc doesn't.
rowOf("Water the plants").querySelector(".title").dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
const ed = document.getElementById("edit-text");
T.assert(ed && document.activeElement === ed, "a double-click opens the editor with its text focused");
ed.value = "Water the ferns";
await T.key("Enter");
T.assert(rowOf("Water the ferns") && !document.getElementById("edit-text") && rowOf("Water the ferns").querySelector(".note").textContent === "The fern likes a little extra.", "Enter saves it and keeps the note");
await T.click(rowOf("Book the dentist").querySelector('[data-act="edit"]'));
document.getElementById("edit-note").value = "Tuesday morning";
await T.click('[data-act="save"]');
T.assert(rowOf("Book the dentist").querySelector(".note").textContent === "Tuesday morning", "the Edit button, a new note, and Save");
await T.click(rowOf("Book the dentist").querySelector('[data-act="edit"]'));
document.getElementById("edit-text").value = "Something else";
await T.key("Escape");
T.assert(rowOf("Book the dentist") && !document.getElementById("edit-text") && document.activeElement === rowOf("Book the dentist"), "Esc leaves the editor with nothing changed");

// Delete, with Undo in a toast or Ctrl+Z.
const before = texts().join();
await T.click(rowOf("Read two chapters").querySelector('[data-act="del"]'));
T.assert(!rowOf("Read two chapters") && app.items.length === 6 && /Deleted “Read two chapters”/.test(lastToast().textContent), "the × deletes it and a toast says so");
await T.click(lastToast().querySelector("button"));
T.assert(texts().join() === before && !document.querySelector(".toast"), "Undo puts it back where it was");
await T.click(rowOf("Pick up the parcel").querySelector('[data-act="del"]'));
key("KeyZ", { ctrlKey: true });
T.assert(texts().join() === before, "Ctrl+Z undoes a delete too");

// Drag a row by its grip past the third row: the pointer is held, moved, let go.
const order = texts(), g = rows()[0].querySelector(".grip").getBoundingClientRect(), third = rows()[2].getBoundingClientRect();
const hold = T.tap(g.left + g.width / 2, g.top + g.height / 2, 400);
await T.wait(60);
T.assert(rows()[0].classList.contains("dragging"), "pressing the grip picks the row up");
T.move(g.left + g.width / 2, third.top + third.height * 0.75);
await T.wait(60);
await hold;
const moved = [order[1], order[2], order[0], ...order.slice(3)];
T.assert(texts().join() === moved.join() && app.items.map((it) => it.text).join() === moved.join() && !document.querySelector(".dragging"), "dragging it past the third row puts it there: " + texts().join(", "));

// Keys: ↑ ↓, Space, Alt+↑, E and Esc, Delete, / and N.
rows()[1].focus();
await T.key("ArrowDown");
const id = document.activeElement.dataset.id;
T.assert(document.activeElement === rows()[2], "↓ goes to the next row");
await T.key("Space");
T.assert(app.items.find((it) => it.id === id).done && document.activeElement.dataset.id === id, "Space marks it done, the focus stays");
await T.key("Space");
key("ArrowUp", { altKey: true });
T.assert(rows()[1].dataset.id === id && document.activeElement.dataset.id === id, "Alt+↑ moves the row up");
await T.key("KeyE");
T.assert(document.activeElement.id === "edit-text", "E opens the editor");
await T.key("Escape");
T.assert(document.activeElement.dataset.id === id, "Esc goes back to the row");
await T.key("Delete");
T.assert(!app.items.some((it) => it.id === id) && document.activeElement.matches("li"), "Delete deletes it and moves to the next row");
key("KeyZ", { ctrlKey: true });
await T.key("Slash");
T.assert(document.activeElement.id === "q", "/ goes to the search box");
document.activeElement.blur();
await T.key("KeyN");
T.assert(document.activeElement.id === "new", "N goes to the new box");
document.activeElement.blur();

// Export and import as JSON.
const json = app.exportJSON(), data = JSON.parse(json);
T.assert(data.items.length === 7 && data.items.every((x, i) => x.text === app.items[i].text && x.note === app.items[i].note && x.done === app.items[i].done), "Export gives every item as JSON");
T.assert(app.importJSON(JSON.stringify([{ text: "One" }, { text: "Two", done: true }, { nope: 1 }])) && texts().join() === "One,Two" && count("done") === "1", "Import reads a list, leaving out what isn't an item");
T.assert(app.undo() && app.items.length === 7, "and Undo brings the old list back");
T.assert(!app.importJSON("not json at all") && app.items.length === 7 && /can read/.test(lastToast().textContent), "a file with no list changes nothing and says so");
const dt = new DataTransfer(), file = document.getElementById("file");
dt.items.add(new File([json.replace("Call the bank", "Call the bank today")], "my-list.json", { type: "application/json" }));
file.files = dt.files;
file.dispatchEvent(new Event("change"));
await T.until(() => texts().includes("Call the bank today"), 3000, "a file picked in the Import box is read");
app.undo();

// At phone width nothing sticks out, a long word included.
const main = document.querySelector("main");
main.style.width = "340px";
app.add("A long one: supercalifragilisticexpialidocious-and-on-and-on-and-on-without-a-break");
await T.frames(2);
T.assert(rows().every((li) => li.scrollWidth <= li.clientWidth + 1) && main.scrollWidth <= main.clientWidth + 1, "at phone width nothing sticks out of its row");
main.style.width = "";
T.assert(document.querySelector("#list").getAttribute("aria-label") && rows()[0].querySelector(".check").getAttribute("aria-label").startsWith("Done: "), "the list and its boxes have labels");
return "storage " + (canStore ? "works" : "blocked, app fine") + "; add (Enter, button), done, filters, search (notes too), edit (double-click, button, Esc), delete + undo (toast, Ctrl+Z), drag, keys, export/import (file too), phone width";
