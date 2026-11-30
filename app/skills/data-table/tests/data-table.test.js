// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
T.assert(window.table && ["view", "sortBy", "passes", "parseCSV", "toCSV", "importCSV", "exportCSV", "drawHead"].every((f) => typeof table[f] === "function"), "window.table has its functions");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)" && getComputedStyle($(".wrap")).backgroundColor === "rgb(23, 26, 31)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--muted", "--raised") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5, "text, muted text, headers and the Export button read");

// It opens on page 1 of 2, values shown by their type.
const N = table.rows.length, S = table.state;
const rows = () => $$("tbody tr"), keys = () => $$("thead [data-sort]").map((b) => b.dataset.sort);
const col = (k) => rows().map((tr) => tr.children[keys().indexOf(k) + 1].textContent), th = (k) => $(`[data-sort="${k}"]`).parentElement;
const count = () => $("#count").textContent, filter = (k) => $(`[data-filter="${k}"]`);
const type = (el, v) => { el.value = v; el.dispatchEvent(new Event("input", { bubbles: true })); };
T.assert(N === 11 && rows().length === 10 && count() === "1–10 of 11 rows" && $("#prev").disabled && !$("#next").disabled, "10 of 11 rows on the first page: " + count());
const ada = rows().find((tr) => tr.textContent.includes("Ada Byrne")), cell = (tr, k) => tr.children[keys().indexOf(k) + 1];
T.assert(cell(ada, "spent").textContent === "$1,290.50" && cell(ada, "joined").textContent === "Mar 14, 2024" && cell(ada, "orders").textContent === "12", "currency, dates and numbers are formatted");
T.assert(getComputedStyle(cell(ada, "spent")).textAlign === "right" && getComputedStyle(th("spent")).textAlign === "right" && cell(ada, "status").querySelector(".tag").textContent === "Active", "numbers line up on the right, a tag is a pill");

// Sorting: a click, again, Shift-click for a second column, and a plain click to start over.
const view = () => table.view(), ordered = (a, dir = 1) => a.every((v, i) => !i || dir * (typeof v === "number" ? v - a[i - 1] : String(v).localeCompare(String(a[i - 1]))) >= 0);
await T.click('[data-sort="spent"]');
T.assert(th("spent").getAttribute("aria-sort") === "ascending" && ordered(view().map((r) => r.spent)) && col("spent")[0] === "$0.00" && /▲/.test(th("spent").textContent), "a click sorts Spent up: " + col("spent").slice(0, 3));
await T.click('[data-sort="spent"]');
T.assert(th("spent").getAttribute("aria-sort") === "descending" && ordered(view().map((r) => r.spent), -1) && col("spent")[0] === "$5,120.00", "again turns it round");
await T.click('[data-sort="status"]');
$('[data-sort="spent"]').dispatchEvent(new MouseEvent("click", { bubbles: true, shiftKey: true }));
const v2 = view();
T.assert(th("status").getAttribute("aria-sort") === "ascending" && th("spent").getAttribute("aria-sort") === "ascending" && ordered(v2.map((r) => r.status)) &&
  v2.every((r, i) => !i || r.status !== v2[i - 1].status || r.spent >= v2[i - 1].spent), "Shift-click sorts by Status, then by Spent within it");
$('[data-sort="spent"]').dispatchEvent(new MouseEvent("click", { bubbles: true, shiftKey: true }));
T.assert(view().every((r, i, a) => !i || r.status !== a[i - 1].status || r.spent <= a[i - 1].spent) && th("spent").getAttribute("aria-sort") === "descending", "Shift-click again turns the second one round");
await T.click('[data-sort="name"]');
T.assert(S.sort.length === 1 && !th("status").getAttribute("aria-sort") && ordered(col("name")), "a plain click sorts by one column again");

// Filters under the columns: words (any case, no accents needed), > < = for numbers and dates; the focus stays put.
filter("name").focus();
type(filter("name"), "AN");
T.assert(view().length > 0 && view().every((r) => /an/i.test(r.name)) && document.activeElement === filter("name"), "a name filter finds “an” anywhere, and the box keeps the focus");
type(filter("name"), "ines");
T.assert(view().map((r) => r.name).join() === "Inés Ortega", "without its accent: " + view().map((r) => r.name));
type(filter("name"), "");
type(filter("spent"), "> 1000");
const howMany = (f) => table.rows.filter(f).length; // worked out here, apart from the page
T.assert(view().length === howMany((r) => r.spent > 1000) && view().length > 2, "> 1000 on Spent: " + view().length + " rows");
type(filter("spent"), "<= $210");
T.assert(view().length === howMany((r) => r.spent <= 210) && view().length > 2, "<= $210 (with the dollar sign): " + view().length);
type(filter("spent"), "");
type(filter("joined"), "= 2024");
T.assert(view().length === howMany((r) => r.joined.startsWith("2024")) && view().length > 1, "= 2024 on a date is that year");
type(filter("joined"), "< 2023");
T.assert(view().length === howMany((r) => r.joined < "2023") && view().length > 1, "< 2023 is before it");
type(filter("joined"), "");
type(filter("status"), "lapsed");
type(filter("orders"), ">= 15");
T.assert(view().map((r) => r.name).join() === "Liam Walsh", "two filters at once");
type(filter("status"), ""); type(filter("orders"), "");
T.assert(view().length === N && count() === "1–10 of 11 rows", "and empty filters show everything");
T.assert(table.passes({ x: 5 }, { key: "x", type: "number" }, "= 5") && !table.passes({ x: 5 }, { key: "x", type: "number" }, "> 5") && table.passes({ d: "2024-05-03" }, { key: "d", type: "date" }, "<= 2024-05"), "passes() reads = > and <= ");

// Search over every column, as shown or as stored; nothing found says so.
const search = (q) => type($("#q"), q);
search("LAPSED");
T.assert(view().length === howMany((r) => r.status === "Lapsed") && view().length > 1, "search finds a tag in any case");
search("1,290.50");
T.assert(view().length === 1 && view()[0].name === "Ada Byrne", "search finds a value as it's shown");
search("lefevre");
T.assert(view().length === 1 && view()[0].name === "Hugo Lefèvre", "and without accents");
search("zzz");
T.assert(rows().length === 1 && $(".empty").checkVisibility() && /No rows match/.test($(".empty").textContent) && count() === "No rows", "nothing found says so");
search("");

// Pages and their size; filtering goes back to page 1.
await T.click("#next");
T.assert(count() === "11–11 of 11 rows" && rows().length === 1 && $("#next").disabled && !$("#prev").disabled, "Next goes to page 2: " + count());
type(filter("name"), "a");
T.assert(S.page === 0 && count().startsWith("1–"), "filtering goes back to page 1");
type(filter("name"), "");
$("#size").value = "25";
$("#size").dispatchEvent(new Event("change"));
T.assert(rows().length === N && $("#prev").disabled && $("#next").disabled && [...$("#size").options].map((o) => +o.value).join() === "10,25,50,100", "25 a page shows them all");

// Columns: the menu hides and shows one; Esc and a click elsewhere close it; one always stays.
await T.click("#cols-btn");
T.assert($("#cols").checkVisibility() && $("#cols-btn").getAttribute("aria-expanded") === "true", "Columns opens its menu");
await T.click('#cols [data-col="joined"]');
T.assert(!keys().includes("joined") && !$$("td").some((td) => td.dataset.label === "Joined") && $("#cols").checkVisibility(), "unticking Joined hides its column; the menu stays open");
await T.key("Escape");
T.assert(!$("#cols").checkVisibility(), "Esc closes the menu");
await T.click("#cols-btn");
await T.click('#cols [data-col="joined"]');
T.assert(keys().join() === table.COLUMNS.map((c) => c.key).join(), "ticking it brings it back in its place");
for (const k of keys().slice(1)) await T.click(`#cols [data-col="${k}"]`);
await T.click('#cols [data-col="name"]');
T.assert(keys().join() === "name" && $('#cols [data-col="name"]').checked, "the last column can't be hidden");
for (const k of table.COLUMNS.slice(1).map((c) => c.key)) await T.click(`#cols [data-col="${k}"]`);
await T.tap(4, 4);
T.assert(!$("#cols").checkVisibility() && keys().length === table.COLUMNS.length, "a click elsewhere closes it, all columns back");

// Selecting rows: one, all that the filters show, and the header box in between.
const box = (name) => rows().find((tr) => tr.textContent.includes(name)).querySelector("input");
await T.click(box("Grace Kim"));
T.assert(table.selected.size === 1 && box("Grace Kim").closest("tr").classList.contains("sel") && $("#export").textContent === "Export 1 selected", "a row's box selects it");
await T.click('[data-sort="orders"]');
T.assert(box("Grace Kim").checked && box("Grace Kim").closest("tr").classList.contains("sel"), "the selection stays through a sort");
type(filter("status"), "trial");
await T.click("#all");
T.assert(table.selected.size === 1 + view().length && $("#all").checked && view().every((r) => table.selected.has(r)), "the header box selects every row the filters show");
type(filter("status"), "");
T.assert($("#all").indeterminate && !$("#all").checked, "with only some selected it shows a dash");
await T.click("#all");
T.assert(table.selected.size === N && $("#all").checked && $("#export").textContent === `Export ${N} selected`, "and selects them all");
await T.click("#all");
T.assert(table.selected.size === 0 && $("#export").textContent === "Export CSV", "and none again");

// Export: a CSV file of what's shown, or of the selected rows; quotes where needed (no file is written here).
const blob0 = URL.createObjectURL, click0 = HTMLAnchorElement.prototype.click;
let blob = null, saved = null;
URL.createObjectURL = (b) => { blob = b; return blob0.call(URL, b); };
HTMLAnchorElement.prototype.click = function () { saved = this.download; };
table.importCSV('Name,Spent\n"O\'Brien, ""Bo""",12.5', false);
type(filter("name"), "brien");
await T.click("#export");
const bom = [...new Uint8Array(await blob.arrayBuffer()).slice(0, 3)].join();
let text = await blob.text(); // (reading it as text drops the byte-order mark)
T.assert(saved === "customers.csv" && blob.type === "text/csv" && bom === "239,187,191", "Export CSV saves customers.csv, marked UTF-8 for spreadsheets: " + bom);
T.assert(text === 'Name,Joined,Orders,Spent,Status\r\n"O\'Brien, ""Bo""",,,12.5,', "a comma and quotes are quoted, empty cells stay empty: " + JSON.stringify(text));
type(filter("name"), "");
await T.click(box("Ada Byrne")); await T.click(box("Bao Tran"));
await T.click('#cols-btn'); await T.click('#cols [data-col="joined"]'); await T.tap(4, 4);
await T.click("#export");
text = await blob.text();
T.assert(text.split("\r\n").length === 3 && text.startsWith("Name,Orders,Spent,Status\r\n") && text.includes("Ada Byrne,12,1290.5,Active"), "with rows selected only they go, without the hidden column: " + JSON.stringify(text));
URL.createObjectURL = blob0; HTMLAnchorElement.prototype.click = click0;
await T.click('#cols-btn'); await T.click('#cols [data-col="joined"]'); await T.tap(4, 4);
await T.click("#all"); await T.click("#all");

// Import: pasted CSV (columns matched by name in any order and case, quotes, a number with a comma, a column it hasn't got), tabs, and junk.
await T.click("#import-btn");
T.assert($("#csv").checkVisibility() && document.activeElement === $("#csv") && $("#import-btn").getAttribute("aria-expanded") === "true", "Import CSV opens a box for it");
const before = table.rows.length;
$("#csv").value = 'name,SPENT,Joined,Extra\n"Zoë Quinn, Jr.",1200,2026-01-05,x\nYuri Gagarin,"3,000",2026-02-01,y\n';
await T.click("#csv-add");
const zoe = table.rows.find((r) => r.name === "Zoë Quinn, Jr."), yuri = table.rows.find((r) => r.name === "Yuri Gagarin");
T.assert(table.rows.length === before + 2 && zoe.spent === 1200 && yuri.spent === 3000 && yuri.joined === "2026-02-01" && !("Extra" in yuri) && $("#csv").value === "" && /Added 2 rows/.test($("#say").textContent), "pasted rows are added, numbers read as numbers");
T.assert(table.importCSV("Name\tOrders\nTab Person\t7", false) === 1 && table.rows.find((r) => r.name === "Tab Person").orders === 7, "tab-separated lines from a spreadsheet work too");
T.assert(table.importCSV("foo,bar\n1,2", false) === 0 && /Nothing to import/.test($("#say").textContent) && table.rows.length === before + 3, "a CSV with none of the columns changes nothing and says so");
T.assert(table.parseCSV('a,"b\nc",d\n\n"e""f",g').map((r) => r.join("|")).join("/") === 'a|b\nc|d/e"f|g', "quoted fields may hold line breaks and quotes; blank lines are skipped");
table.sortBy("status");
T.assert(view().slice(-4).every((r) => !r.status) && view().slice(0, -4).every((r) => r.status), "rows with no value sort last");

// A round trip, then a file that replaces every row.
const all = table.toCSV(table.rows, table.COLUMNS), copy = table.rows.slice();
T.assert(table.importCSV(all, true) === copy.length && table.rows.every((r, i) => table.COLUMNS.every((c) => String(r[c.key] ?? "") === String(copy[i][c.key] ?? ""))), "Export's CSV reads back the same rows");
const dt = new DataTransfer();
dt.items.add(new File(["Name,Orders,Status\nAva,3,Active\nBen,9,Trial\nCy,1,Active"], "people.csv", { type: "text/csv" }));
await T.click(box(table.view()[0].name));
$("#csv-file").files = dt.files;
$("#csv-file").dispatchEvent(new Event("change"));
await T.until(() => $("#csv").value.startsWith("Name,Orders"), 3000, "a chosen file is read into the box");
await T.click("#csv-replace");
T.assert(table.rows.length === 3 && table.selected.size === 0 && count() === "1–3 of 3 rows" && /Now 3 rows/.test($("#say").textContent), "Replace all rows puts the file's rows in place of the others");

// The header stays put while the rows scroll; on a phone every row is a card.
table.importCSV("Name,Orders\n" + Array.from({ length: 40 }, (_, i) => `Person ${i + 1},${i}`).join("\n"), false);
$(".wrap").scrollTop = 300;
await T.frames(2);
T.assert($(".wrap").scrollTop > 0 && Math.abs($("thead").getBoundingClientRect().top - $(".wrap").getBoundingClientRect().top) <= 2, "the header stays at the top as the rows scroll");
$("main").style.width = "380px";
await T.frames(2);
const tr = rows()[0], td = tr.querySelector('[data-label="Orders"]');
T.assert(getComputedStyle(tr).display === "grid" && getComputedStyle(td, "::before").content === '"Orders"' && getComputedStyle($("thead tr")).display === "flex", "on a phone each row is a card, its values named");
T.assert($(".wrap").scrollWidth <= $(".wrap").clientWidth + 1 && $("main").scrollWidth <= $("main").clientWidth + 1, "and nothing sticks out");
$("main").style.width = "";
T.assert($("#q").getAttribute("aria-label") && filter("name").getAttribute("aria-label") === "Filter Name" && $("#all").getAttribute("aria-label") && rows()[0].querySelector("input").getAttribute("aria-label").startsWith("Select ") && $("table").getAttribute("aria-labelledby") === "title", "search, filters, boxes and the table are labelled");
return `${N} rows; formats; sort (click, again, Shift-click, again); filters (words, accents, > <= = <, two at once); search; pages and 25 a page; columns (hide, Esc, last stays, outside click); selection; export (quotes, selected, hidden column); import (paste, tabs, junk, quotes), empties last, round trip, file + replace; sticky header; phone cards`;
