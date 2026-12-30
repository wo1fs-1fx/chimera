// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const B = window.board;
T.assert(B && ["addCard", "editCard", "moveCard", "deleteCard", "addColumn", "editColumn", "deleteColumn", "undo", "importJSON", "exportJSON", "edit", "state", "day"].every((f) => typeof B[f] === "function"), "window.board has its functions");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--raised") >= 7 && contrast("--muted", "--raised") >= 4.5, "text and muted text read on a card");
T.assert(contrast("--accent-ink", "--accent") >= 4.5 && ["--low", "--med", "--high", "--urgent"].every((p) => contrast(p, "--raised") >= 4.5), "the accent and the priorities' colours read");

// Storage: in the chat's sandbox nothing lasts; the board says so and works all the same.
let canStore = false;
try { localStorage.setItem("kanban-test", "1"); localStorage.removeItem("kanban-test"); canStore = self.origin !== "null"; } catch (e) {}
T.assert(B.state().saved === canStore && document.getElementById("saved").textContent.startsWith(canStore ? "Saved" : "Not saved"), "it says whether it can save here");
const d = B.day;
if (canStore) B.importJSON(JSON.stringify({ columns: [ // what a first visit shows; a board saved before would differ
  { name: "To do", cards: [{ title: "Write the launch post", priority: "high", due: d(4), labels: "content" }, { title: "Fix the sign-up email typo", priority: "urgent", due: d(-2), labels: "bug" }] },
  { name: "Doing", limit: 3, cards: [{ title: "Landing page layout", notes: "Hero, features, pricing.", due: d(1), labels: "design, web" }] },
  { name: "Done", cards: [{ title: "Domain and DNS", priority: "low", due: d(-5), labels: "web" }] }] }));

const cols = () => [...document.querySelectorAll(".col")];
const colEl = (name) => cols().find((c) => c.querySelector(".name").value === name);
const colId = (name) => B.state().cols.find((c) => c.name === name).id;
const titles = (name) => [...colEl(name).querySelectorAll("article > b")].map((b) => b.textContent);
const cardEl = (title) => [...document.querySelectorAll("article")].find((a) => a.querySelector(":scope > b").textContent === title);
const idOf = (title) => B.state().cards.find((k) => k.title === title).id;
const chips = (el) => [...el.querySelectorAll(".chips b")].map((b) => b.textContent);
const shown = () => document.querySelectorAll("article").length;
const toast = document.getElementById("toast");
const key = (code, mods) => document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: code, code, bubbles: true, cancelable: true, ...mods }));
const set = (el, v, type = "change") => { el.value = v; el.dispatchEvent(new Event(type, { bubbles: true })); };
T.assert(cols().map((c) => c.querySelector(".name").value).join() === "To do,Doing,Done" && titles("To do").length === 2 && titles("Doing").length === 1 && titles("Done").length === 1, "it starts with To do, Doing and Done and four cards");
T.assert(colEl("Doing").querySelector(".count").firstChild.textContent.trim() === "1 /" && colEl("Doing").querySelector(".limit").value === "3", "a column shows its cards and its work-in-progress limit");
// (Safari gives the boxes in a column's head more room than Chrome does)
const limits = [...document.querySelectorAll(".limit")];
limits.forEach((l) => { l.style.width = "240px"; });
T.assert([...document.querySelectorAll("article")].every((a) => a.getBoundingClientRect().right <= a.closest(".col").getBoundingClientRect().right), "a wide head doesn't push the cards out of their column");
limits.forEach((l) => { l.style.width = ""; });

// What a card shows: its priority, its due date (overdue in red, except in the last column) and its labels.
const typo = cardEl("Fix the sign-up email typo");
T.assert(chips(typo)[0] === "Urgent" && /^Overdue /.test(chips(typo)[1]) && getComputedStyle(typo.querySelector(".late")).color === "rgb(255, 107, 107)", "an overdue card says so, in red: " + chips(typo).join(" | "));
T.assert(chips(typo)[2] === "#bug" && getComputedStyle(typo).borderLeftColor === "rgb(255, 107, 107)", "its label shows, and its edge has its priority's colour");
T.assert(!cardEl("Domain and DNS").querySelector(".late") && /^Due /.test(chips(cardEl("Domain and DNS"))[1]), "a finished card past its date isn't overdue");

// Add a card: the box at the foot of a column, Enter.
let box = colEl("To do").querySelector(".add");
box.focus();
box.value = "Book the venue";
await T.key("Enter");
box = colEl("To do").querySelector(".add");
T.assert(titles("To do").at(-1) === "Book the venue" && document.activeElement === box && box.value === "", "Enter in “Add a card” adds it at the foot, ready for the next");
box.value = "   ";
await T.key("Enter");
T.assert(B.state().cards.length === 5, "a blank one isn't added");
box.blur();

// Edit: a click opens the card's editor; Save keeps the change, Esc drops it.
await T.click(cardEl("Book the venue"));
let form = document.querySelector("#lanes form");
T.assert(form && form.checkVisibility() && document.activeElement === form.querySelector("[name=title]"), "a click opens the editor with its title focused");
form.querySelector("[name=title]").value = "Book the venue for the party";
form.querySelector("[name=notes]").value = "Forty people, Friday";
form.querySelector("[name=priority]").value = "high";
form.querySelector("[name=due]").value = d(3);
form.querySelector("[name=labels]").value = "Events, design, events";
await T.click(form.querySelector(".primary"));
let k = B.state().cards.find((c) => c.title === "Book the venue for the party");
T.assert(k && k.notes === "Forty people, Friday" && k.priority === "high" && k.due === d(3) && k.labels.join() === "events,design" && !document.querySelector("#lanes form"), "Save keeps title, notes, priority, date and labels (lowercased, once each)");
T.assert(chips(cardEl("Book the venue for the party")).join("|").startsWith("High|Due ") && document.activeElement === cardEl("Book the venue for the party"), "the card shows them, and keeps the focus");
B.edit(k.id);
T.assert(document.querySelector("#lanes form [name=priority]").value === "high", "the editor opens on the card's own priority");
document.querySelector("#lanes form [name=title]").value = "Something else";
await T.key("Escape");
T.assert(cardEl("Book the venue for the party") && !document.querySelector("#lanes form") && document.activeElement === cardEl("Book the venue for the party"), "Esc closes the editor and changes nothing");
B.edit(k.id);
form = document.querySelector("#lanes form");
form.querySelector("[name=title]").value = " ";
await T.click(form.querySelector(".primary"));
T.assert(document.querySelector("#lanes form") && cardEl("Book the venue for the party") === undefined && B.state().cards.some((c) => c.title === "Book the venue for the party"), "a card can't be saved without a title");
B.edit(null);
const show = document.getElementById("show"), opts = [...show.options].map((o) => o.value);
T.assert(opts.includes("l:events") && opts.includes("p:urgent") && opts.length === 1 + 4 + 5, "the Show menu lists every priority and label: " + opts.join(" "));

// Delete, with Undo in the toast or Ctrl+Z.
const before = titles("To do").join();
await T.click(cardEl("Write the launch post"));
await T.click(document.querySelector('#lanes form [data-act="del-card"]'));
T.assert(!cardEl("Write the launch post") && /Deleted “Write the launch post”/.test(toast.textContent) && toast.checkVisibility(), "the editor's Delete deletes it and the toast says so");
await T.click(toast.querySelector("button"));
T.assert(titles("To do").join() === before && !toast.checkVisibility(), "its Undo puts it back where it was");
cardEl("Write the launch post").focus();
await T.key("Delete");
T.assert(!cardEl("Write the launch post"), "Delete on a focused card deletes it");
key("KeyZ", { ctrlKey: true });
T.assert(titles("To do").join() === before, "and Ctrl+Z brings it back");

// The arrow keys move a focused card: down and up its column, then across.
cardEl("Write the launch post").focus();
await T.key("ArrowDown");
T.assert(titles("To do")[1] === "Write the launch post" && document.activeElement === cardEl("Write the launch post"), "↓ moves it down one, the focus stays on it");
await T.key("ArrowUp");
T.assert(titles("To do")[0] === "Write the launch post", "↑ moves it back up");
await T.key("ArrowRight");
T.assert(titles("Doing")[0] === "Write the launch post" && !titles("To do").includes("Write the launch post"), "→ moves it into Doing, as high as it was");
await T.key("ArrowLeft");
T.assert(titles("To do")[0] === "Write the launch post" && document.activeElement === cardEl("Write the launch post"), "← moves it back");
document.activeElement.blur();

// Dragging by the pointer, held, moved and let go: inside a column, then into another.
const at = (el, fy) => { const r = el.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height * fy]; };
let [x, y] = at(cardEl("Write the launch post").querySelector(":scope > b"), 0.5);
let [, y2] = at(cardEl("Fix the sign-up email typo"), 0.8);
let hold = T.tap(x, y, 300);
await T.wait(50);
T.move(x, y2);
await T.wait(50);
T.assert(cardEl("Write the launch post").classList.contains("dragging"), "a card picks up when the pointer moves");
await hold;
T.assert(titles("To do").slice(0, 2).join() === "Fix the sign-up email typo,Write the launch post" && !document.querySelector(".dragging, #lanes form"), "dropped below the next card it stays there, and no editor opens");
[x, y] = at(cardEl("Landing page layout"), 0.5);
const [x3, y3] = at(colEl("Done").querySelector(".cards"), 0.95);
hold = T.tap(x, y, 300);
await T.wait(50);
T.move(x3, y3);
await T.wait(50);
await hold;
T.assert(titles("Done").join() === "Domain and DNS,Landing page layout" && B.state().cards.find((c) => c.title === "Landing page layout").col === colId("Done"), "dragged into Done, it's at its foot");
const touch = (type, el, cx, cy) => (el || window).dispatchEvent(new PointerEvent(type, { clientX: cx, clientY: cy, bubbles: true, pointerId: 2, pointerType: "touch", isPrimary: true, buttons: type === "pointerup" ? 0 : 1 }));
const grab = (el) => touch("pointerdown", el, ...at(el, 0.5));
grab(cardEl("Landing page layout").querySelector(":scope > b"));
touch("pointermove", null, x3, y3 - 200);
T.assert(!document.querySelector(".dragging"), "a finger on a card scrolls rather than picks it up");
touch("pointerup", null, x3, y3 - 200);
grab(cardEl("Landing page layout").querySelector(".grip"));
touch("pointermove", null, x, y);
T.assert(document.querySelector(".dragging") && titles("Doing").includes("Landing page layout"), "a finger on its grip picks it up and carries it");
touch("pointerup", null, x, y);
T.assert(B.state().cards.find((c) => c.title === "Landing page layout").col === colId("Doing") && !document.querySelector(".dragging"), "and lets it go there");

// The work-in-progress limit: over it, the count turns red; a higher limit clears it.
for (const t of ["Write the launch post", "Book the venue for the party", "Fix the sign-up email typo"]) B.moveCard(idOf(t), colId("Doing"));
T.assert(colEl("Doing").querySelector(".count").firstChild.textContent.trim() === "4 /" && colEl("Doing").classList.contains("over") && getComputedStyle(colEl("Doing").querySelector(".count")).backgroundColor === "rgb(255, 107, 107)", "a column over its limit shows its count in red");
set(colEl("Doing").querySelector(".limit"), "5");
T.assert(B.state().cols[1].limit === 5 && !colEl("Doing").classList.contains("over") && colEl("Doing").querySelector(".limit").value === "5", "a new limit typed in is kept, and the red goes");
set(colEl("Doing").querySelector(".limit"), "");
T.assert(B.state().cols[1].limit === 0 && !colEl("Doing").classList.contains("over"), "an empty limit means none");

// Columns: rename, add, delete (with Undo).
set(colEl("Done").querySelector(".name"), "Shipped");
T.assert(colEl("Shipped") && B.state().cols[2].name === "Shipped", "a column is renamed in its header");
set(colEl("Shipped").querySelector(".name"), "  ");
T.assert(colEl("Shipped") && B.state().cols[2].name === "Shipped", "an empty name isn't taken");
await T.click(".new");
T.assert(cols().length === 4 && document.activeElement === colEl("New column").querySelector(".name") && !colEl("New column").querySelector("article"), "+ Add a column adds an empty one with its name focused");
document.activeElement.blur();
const shipped = titles("Shipped").join();
await T.click(colEl("Shipped").querySelector('[data-act="del"]'));
T.assert(!colEl("Shipped") && !B.state().cards.some((c) => c.title === "Domain and DNS") && /Deleted “Shipped”/.test(toast.textContent), "× deletes a column and its cards");
B.undo();
T.assert(titles("Shipped").join() === shipped && cols().length === 4, "Undo brings the column and its cards back");
T.assert(B.deleteColumn(colId("New column")) && !B.deleteColumn("nope"), "a column goes by its id");

// Search and the Show menu: a priority, a label; nothing found.
const q = document.getElementById("q");
set(q, "venue", "input");
T.assert(shown() === 1 && cardEl("Book the venue for the party"), "search finds a card by its title");
set(q, "FORTY", "input");
T.assert(shown() === 1 && cardEl("Book the venue for the party"), "and by its notes, in any case");
set(q, "", "input");
set(show, "p:urgent");
T.assert(shown() === 1 && chips(cardEl("Fix the sign-up email typo"))[0] === "Urgent" && show.value === "p:urgent", "Show: a priority shows only its cards");
set(show, "l:design");
T.assert(shown() === 2 && [...document.querySelectorAll("article")].every((a) => chips(a).includes("#design")), "Show: a label shows only cards with it");
set(show, "");
set(q, "zebra", "input");
T.assert(!shown() && [...document.querySelectorAll(".cards")].every((c) => c.checkVisibility() && c.getBoundingClientRect().height >= 40), "nothing matching leaves empty columns that still take a drop");
set(q, "", "input");
T.assert(shown() === 5, "cleared, it shows all five again");

// Export and import as JSON.
const json = B.exportJSON(), data = JSON.parse(json);
T.assert(data.columns.length === 3 && data.columns.map((c) => c.cards.length).join() === "0,4,1" && data.columns[1].limit === 0 && data.columns[1].cards[0].title && !("id" in data.columns[1].cards[0]), "Export gives the columns and their cards in order: " + data.columns.map((c) => c.cards.length));
T.assert(B.importJSON(JSON.stringify({ columns: [{ name: "Ideas", cards: [{ title: "One", priority: "nope", due: "soon", labels: ["A", 3] }, { nope: 1 }] }, { name: "" }] })) && cols().length === 1 && titles("Ideas").join() === "One", "Import reads a board, leaving out what isn't a card or a column");
k = B.state().cards[0];
T.assert(k.priority === "med" && k.due === "" && k.labels.join() === "a,3", "and checks every field it keeps");
T.assert(B.undo() && cols().length === 3, "Undo brings the old board back");
T.assert(!B.importJSON("not json") && !B.importJSON('{"columns": []}') && cols().length === 3 && /no board/.test(toast.textContent) && !toast.querySelector("button").checkVisibility(), "a file with no board changes nothing and says so, with no Undo");
const dt = new DataTransfer(), file = document.getElementById("file");
dt.items.add(new File([json.replace("Domain and DNS", "Domain, take two")], "board.json", { type: "application/json" }));
file.files = dt.files;
file.dispatchEvent(new Event("change"));
await T.until(() => document.body.textContent.includes("Domain, take two"), 3000, "a file picked in Import is read");
B.undo();
const link = document.getElementById("export");
link.addEventListener("click", (e) => e.preventDefault(), { once: true }); // no download in the test
link.click();
T.assert(link.href.startsWith("data:application/json,") && JSON.parse(decodeURIComponent(link.href.slice(link.href.indexOf(",") + 1))).columns.length === 3, "the Export link carries the board as a file");

// At phone width: one column a screen, nothing sticking out of the page or a card.
document.body.style.width = "360px";
B.addCard(colId("To do"), { title: "A long one: supercalifragilisticexpialidocious-and-on-and-on-without-a-break", labels: "x" });
await T.frames(2);
const lanes = document.getElementById("lanes"), w = cols()[0].getBoundingClientRect().width;
T.assert(w > 260 && w < 300 && document.body.scrollWidth <= 361 && [...document.querySelectorAll("article")].every((a) => a.scrollWidth <= a.clientWidth + 1), "at phone width a column is most of the screen, and nothing sticks out (" + Math.round(w) + " px)");
document.body.style.width = "";
await T.frames(2);
T.assert(cols()[0].getBoundingClientRect().width < 400 && lanes.scrollWidth <= lanes.clientWidth + 1, "wide again, the columns sit side by side");
return "storage " + (canStore ? "works" : "blocked, board fine") + "; cards (priority, overdue, labels), quick add, editor (Save, Esc, no blank title), delete + undo (toast, Ctrl+Z), arrow keys, drag (in and across columns; touch by the grip), WIP limit, columns (rename, add, delete + undo), search and Show, export/import (file too), phone width";
