// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
const h1 = () => $("#article h1").textContent, page = (id) => PAGES.find((p) => p.id === id);
const opened = (title, what) => T.until(() => h1() === title, 3000, what);
const END = "</" + "script>"; // a closing script tag, for the blocks this test makes
T.assert(window.docs && ["show", "go", "search", "menu"].every((f) => typeof docs[f] === "function") && typeof md === "function", "window.docs has its functions, and md() reads the Markdown");
T.assert(typeof readPage === "function" && typeof docsFrom === "function", "readPage() and docsFrom() read the page blocks");

// Dark, from its tokens, and readable (WCAG contrast).
const root = getComputedStyle(document.documentElement), tok = (n) => root.getPropertyValue(n).trim();
const rgb = (hex) => hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16)), css = (n) => `rgb(${rgb(tok(n)).join(", ")})`;
const lum = (hex) => { const v = rgb(hex).map((c) => c / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)); return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]; };
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(getComputedStyle(document.body).backgroundColor === css("--bg"), "the page is dark, from its tokens");
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent", "--bg") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5, "text, muted text, links and marked words read well");
T.assert(["--ok", "--accent", "--warn", "--danger"].every((c) => contrast(c, "--surface") >= 4.5), "so do the method badges and callouts' colours");
T.assert(document.documentElement.scrollWidth <= innerWidth && document.images.length === 0, "no sideways scrolling at 1280 px, and no pictures");

// The pages are the page's <script type="text/markdown"> blocks, in order; DOCS has their sections in the order they first come.
const blocks = $$('script[type="text/markdown"]');
T.assert(blocks.length >= 4 && blocks.length === PAGES.length && blocks.every((b, i) => PAGES[i].id === b.dataset.id && PAGES[i].title === b.dataset.title && PAGES[i].section === b.dataset.section), `the ${PAGES.length} pages are the page's ${blocks.length} blocks, each with its id, title and section`);
T.assert(DOCS.map((s) => s.section).join() === [...new Set(blocks.map((b) => b.dataset.section))].join() && DOCS.every((s) => s.pages.length && s.pages.every((p) => p.section === s.section)), "DOCS's sections come in the order the blocks first name them, each with its pages");
T.assert(![...document.body.childNodes].some((n) => n.nodeType === 3 && n.data.trim()), "every block is whole: none of its words were left on the page");

// The sidebar is made from DOCS; it opens on the first page.
const links = $$("#toc a");
T.assert($$("#toc h2").length === DOCS.length && links.length === PAGES.length && links.every((a, i) => a.textContent === PAGES[i].title && a.getAttribute("href") === "#/" + PAGES[i].id), `the sidebar has DOCS's ${DOCS.length} sections and ${PAGES.length} pages`);
T.assert(h1() === PAGES[0].title && links[0].getAttribute("aria-current") === "page", "it opens on the first page, marked current in the sidebar");
T.assert($(".side").checkVisibility() && $(".outline").checkVisibility() && getComputedStyle($(".side")).position === "sticky", "on a wide screen the sidebar and the outline stay beside the page");

// Routing by the address's #/page.
docs.go("install");
await opened("Installation", "go() puts #/install in the address and the page follows");
T.assert(location.hash === "#/install" && $$('#toc a[aria-current="page"]').map((a) => a.dataset.id).join() === "install", "and only its link is current");
await T.click('#toc a[data-id="quickstart"]');
await opened("Quick start", "a sidebar link opens its page");
history.back();
await opened("Installation", "the browser's Back goes to the page before");
location.hash = "#/no-such-page";
await opened(PAGES[0].title, "an unknown page shows the first one");

// The Markdown subset, safe: headings, bold, code, links, lists, code blocks, tables, callouts.
const box = document.createElement("div");
box.innerHTML = md("## A heading\nSome **bold**, `code`, a [page](#/install), a [site](https://example.com) and <b>raw</b>.\n\n- one\n- two\n\n1. first\n2. second\n\n~~~js\nconst a = '<x>';\n~~~\n| A | B |\n|---|---|\n| 1 | 2 |\n\n> [!WARNING]\n> Careful.\n\n> [!TIP]\n> Nice.\n\n> Just a note.");
T.assert(box.querySelector("h2#a-heading") && box.querySelector("p b").textContent === "bold" && box.querySelector("p code").textContent === "code", "md() reads headings, bold and code");
T.assert(box.querySelector('p a[href="#/install"]:not([target])') && box.querySelector('p a[href="https://example.com"][target="_blank"]'), "links: a page's in place, a site's in a new tab");
T.assert(box.querySelectorAll("p b").length === 1 && box.querySelector("p").textContent.includes("<b>raw</b>"), "HTML written in it shows as text");
T.assert(box.querySelectorAll("ul li").length === 2 && box.querySelectorAll("ol li").length === 2, "both kinds of list");
T.assert(box.querySelector(".code pre code").textContent === "const a = '<x>';" && box.querySelector(".code .bar").textContent.startsWith("js") && box.querySelector(".code .copy"), "a code block, escaped, with its language and a Copy button");
T.assert(box.querySelectorAll("th").length === 2 && box.querySelectorAll("td").length === 2, "a table");
T.assert(["warning", "tip", "note"].every((k) => box.querySelector(".callout." + k)), "the three callouts");
const kinds = new Set();
for (const p of PAGES) { docs.show(p.id); $$("#article .callout").forEach((c) => kinds.add(c.classList[1])); }
T.assert(["note", "tip", "warning"].every((k) => kinds.has(k)) && PAGES.some((p) => p.body.includes("~~~")) && PAGES.some((p) => p.body.includes("|---|")), "the docs use all three callouts, code blocks and tables");

// A block holds its words as written: backticks, ${, quotes, apostrophes and code fenced with ``` need no escaping;
// the indent all its lines share comes off, and <\/script> (which can't be written there as it is) comes back as a closing tag.
const made = document.createElement("div"), block = (attrs, text) => `<script type="text/markdown" ${attrs}>\n${text}\n${END}`;
const raw = ["    It's \"quoted\": `units=metric`, ${API_KEY} and <\\/script>.", "", "    ```js", "    fetch(`/v1/forecast?units=${units}`).then((r) => r.json());", "    ```"].join("\n");
made.innerHTML = block('data-id="weather" data-title="Weather" data-section="API"', raw) + block('data-id="units" data-title="Units"', "~~~\nmetric\n~~~") + block('data-id="guide" data-title="A guide" data-section="Guides"', "Words.") + block('data-id="errors" data-title="Errors" data-section="API"', "More.");
const w = readPage(made.firstElementChild);
T.assert(w.id === "weather" && w.title === "Weather" && w.section === "API" && w.body === raw.replace(/^ {4}/gm, "").replace("<\\/", "</"), "a block's words come as written, less the indent its lines share, with <\\/script> back as a closing tag");
const shown = document.createElement("div");
shown.innerHTML = md(w.body);
T.assert(shown.querySelector("p").textContent === "It's \"quoted\": units=metric, ${API_KEY} and </script>." && shown.querySelector("p code").textContent === "units=metric", "and show so: an apostrophe, quotes, `code`, ${ and </script>");
T.assert(shown.querySelector("pre code").textContent === "fetch(`/v1/forecast?units=${units}`).then((r) => r.json());" && shown.querySelector(".bar").firstChild.textContent === "js", "code fenced with three backticks works too, with backticks and ${ in it as written");
const grouped = docsFrom([...made.children]);
T.assert(grouped.map((s) => s.section + ": " + s.pages.map((p) => p.id).join(" ")).join("; ") === "API: weather units errors; Guides: guide", "a block with no data-section goes in the section of the one before; sections in the order they first come, a page joining its section wherever it is");
// The blocks come after the script, so a last block left open takes only the end of the file with it.
const script = [...document.scripts].find((s) => !s.type && s.textContent.includes("function docsFrom"));
T.assert(script && blocks.every((b) => script.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING), "the page blocks come after the script that reads them");
const open = document.createElement("script");
Object.assign(open, { type: "text/markdown", textContent: "\n## Left open\nIts words.\n\n</body>\n</html>\n" });
Object.assign(open.dataset, { id: "open", title: "Left open" });
T.assert(readPage(open).body === "## Left open\nIts words.", "a block left open to the end of the file reads without the file's closing tags");

// Copy: to the clipboard, or, where the clipboard is refused (a sandboxed preview), the code is selected.
docs.go("install");
await opened("Installation", "back to Installation");
const copy = $("#article .copy"), copied = copy.closest(".code").querySelector("code").textContent;
await T.click(copy);
await T.until(() => copy.textContent !== "Copy", 2000, "Copy answers");
const copiedHow = copy.textContent;
T.assert(copiedHow === "Copied" || (copiedHow === "Selected" && getSelection().toString() === copied), "Copy copies the code or selects it: " + copiedHow);
await T.until(() => copy.textContent === "Copy", 3000, "then says Copy again");

// API endpoint cards: a "## GET /path" heading in a page's Markdown starts one, holding what follows up to the next ## heading:
// method badge, path, a row a parameter (the required ones marked), request and response.
docs.go("reminders");
await opened("Reminders", "the API page opens");
const eps = $$("#article .ep"), E = page("reminders").body.split(/^(?=## (?:GET|POST|PUT|PATCH|DELETE) \/)/m).filter((s) => s.startsWith("## ")).map((s) => ({
  method: s.split(" ")[1], path: s.split("\n")[0].split(" ")[2], rows: s.split("\n").filter((l) => l.startsWith("|")).length - 2,
  req: (s.match(/\(required\)/g) || []).length, code: [...s.matchAll(/^~~~.*\n([\s\S]*?)\n~~~$/gm)].map((m) => m[1]) }));
T.assert(E.length >= 2 && eps.length === E.length && eps.every((ep, i) => ep.querySelector(".method").textContent === E[i].method && ep.querySelector(".method").classList.contains(E[i].method.toLowerCase()) && ep.querySelector("h2 code").textContent === E[i].path), "an endpoint card each, with its method and path");
T.assert(eps.every((ep, i) => ep.querySelectorAll("tbody tr").length === E[i].rows && ep.querySelectorAll(".req").length === E[i].req) && E.some((e) => e.req > 0) && $$("#article .req").every((r) => r.closest("td") && r.textContent === "required"), "a row a parameter, the required ones marked");
T.assert(eps.every((ep, i) => { const c = ep.querySelectorAll(".code code"); return c.length === 2 && c[0].textContent === E[i].code[0] && c[1].textContent === E[i].code[1] && [...ep.querySelectorAll(".bar")].map((b) => b.firstChild.textContent).join() === "Request,Response"; }), "an example request and response each");
T.assert(getComputedStyle($(".method.get")).color === css("--ok") && getComputedStyle($(".method.post")).color === css("--accent"), "GET and POST in their colours");
const asWritten = ['await fetch(`https://api.example.com/v1/reminders?status=${s}`, { headers: { Authorization: `Bearer ${key}` } });', '{ "data": [{ "id": "rem_8f2k", "status": "sent" }] }'];
T.assert([...eps[0].querySelectorAll(".code code")].map((c) => c.textContent).join("\n") === asWritten.join("\n") && eps[0].querySelector("p").textContent.includes("they're") && asWritten.every((x) => $('script[data-id="reminders"]').textContent.includes(x)), "the page's own block shows its backticks, ${, quotes and apostrophe as written");
const cards = document.createElement("div");
cards.innerHTML = md("## GET requests\nNot a card.\n## DELETE /v1/reminders/{id}\nCancels one.\n### Errors\n~~~sh\n## not a heading\n~~~\n## After\nOutside.");
const card = cards.querySelector(".ep");
T.assert(cards.querySelector(":scope > h2#get-requests") && cards.querySelectorAll(".ep").length === 1 && card.querySelector(".method.delete").textContent === "DELETE" && card.querySelector("h2 code").textContent === "/v1/reminders/{id}", "a card starts at a method and a /path; other headings stay headings");
T.assert(card.querySelector("h3#errors") && card.querySelector("pre code").textContent === "## not a heading" && !card.querySelector("#after") && cards.querySelector(":scope > h2#after") && cards.querySelector(":scope > p:last-child").textContent === "Outside.", "it holds ### headings and code with ## in it, and ends at the next ## heading");

// The outline: the page's headings; a click scrolls one to just under the top bar.
const heads = $$("#article h2, #article h3"), outline = $$("#outline a");
T.assert(heads.length >= 2 && outline.length === heads.length && outline.every((a, i) => a.textContent === heads[i].textContent), "the outline lists the page's headings: " + outline.map((a) => a.textContent).join(", "));
await T.click(outline[0]);
await T.until(() => Math.abs(heads[0].getBoundingClientRect().top - 70) < 3, 3000, "an outline link scrolls its heading to just under the top bar");
T.assert(location.hash === `#/reminders/${heads[0].id}` && h1() === "Reminders", "the address names the heading, and the page stays");

// Previous and next.
docs.go("quickstart");
await opened("Quick start", "Quick start opens");
const pager = $$("#pager a");
T.assert(pager.length === 2 && pager[0].textContent.includes("Installation") && pager[1].textContent.includes("Reminders"), "the previous and next pages in order");
pager[1].scrollIntoView({ block: "center", behavior: "instant" });
await T.frames(1);
await T.click(pager[1]);
await opened("Reminders", "Next opens the next page");
docs.go(PAGES[0].id);
await opened(PAGES[0].title, "the first page");
T.assert($$("#pager a").length === 1 && $("#pager a.next"), "the first page has only a Next");

// Search: keeps the pages that have the words, with the words around them marked, and marks them on the page.
const q = $("#q"), find = (s) => { q.value = s; q.dispatchEvent(new Event("input", { bubbles: true })); };
const listed = () => $$("#toc li").filter((li) => li.checkVisibility()).map((li) => li.firstElementChild.dataset.id);
docs.go("reminders");
await opened("Reminders", "Reminders again");
find("Key");
const want = PAGES.filter((p) => p.text.toLowerCase().includes("key")).map((p) => p.id);
T.assert(want.length > 1 && want.length < PAGES.length && listed().join() === want.join(), "a search keeps only the pages with the words: " + listed().join());
T.assert(want.every((id) => $(`#toc [data-id="${id}"] + small mark`)), "each with the words around them, marked");
T.assert($$("#article mark").length > 0 && $$("#article mark").every((m) => m.textContent.toLowerCase() === "key"), "and they're marked on the page shown, whatever their case");
find("npm");
T.assert(listed().join() === "install" && $$("#toc section").filter((s) => s.checkVisibility()).length === 1, "a section with nothing found is hidden");
await T.click('#toc a[data-id="install"]');
await opened("Installation", "a found page opens");
T.assert($("#article pre mark") && $("#article pre mark").textContent === "npm", "with the words marked in it, in code too");
find("zebra");
T.assert(listed().length === 0 && $("#none").checkVisibility(), "no match says so");
find("");
T.assert(listed().length === PAGES.length && !$("#none").checkVisibility() && !$("#article mark") && !$("#toc mark"), "clearing it brings every page back, unmarked");

// At phone width (390 px): the same page in a frame of that size reports how it laid out and how the menu works.
const html = await (await fetch(location.href)).text();
const probe = `<script>document.addEventListener("click", (e) => { const a = e.target.closest('a[href^="#"]'); if (a) { e.preventDefault(); location.hash = a.getAttribute("href"); } }, true); // a srcdoc frame would take #links to the parent's address
addEventListener("load", () => setTimeout(() => {
  const side = document.getElementById("side"), btn = document.getElementById("menu-btn"), shown = () => side.checkVisibility({ visibilityProperty: true }) && side.getBoundingClientRect().right > 0;
  const r = { w: innerWidth, wide: document.documentElement.scrollWidth > innerWidth, btn: btn.checkVisibility(), side: shown(), outline: document.querySelector(".outline").checkVisibility() };
  btn.click();
  setTimeout(() => {
    const s = side.getBoundingClientRect();
    r.opened = shown() && s.left >= 0 && s.right <= innerWidth && btn.getAttribute("aria-expanded") === "true";
    document.dispatchEvent(new KeyboardEvent("keydown", { code: "Escape", key: "Escape", bubbles: true }));
    r.esc = !document.body.classList.contains("menu");
    btn.click();
    document.querySelector('#toc a[data-id="reminders"]').click();
    setTimeout(() => {
      r.went = document.querySelector("#article h1").textContent === "Reminders" && !shown();
      r.wideAfter = document.documentElement.scrollWidth > innerWidth;
      r.cards = [...document.querySelectorAll(".ep")].every((e) => e.getBoundingClientRect().right <= innerWidth);
      parent.postMessage({ phone: r }, "*");
    }, 500);
  }, 400);
}, 300));<\/script>`;
const frame = document.createElement("iframe");
frame.style.cssText = "position: fixed; left: 0; top: 0; width: 390px; height: 844px; border: 0; z-index: 99";
const phone = await new Promise((done) => {
  const on = (e) => { if (e.data && e.data.phone) { removeEventListener("message", on); done(e.data.phone); } };
  addEventListener("message", on);
  setTimeout(() => done(null), 10000);
  frame.srcdoc = html.replace("</body>", probe + "</body>");
  document.body.appendChild(frame);
});
frame.remove();
T.assert(phone && phone.w === 390, "the page loads at phone width");
T.assert(!phone.wide && !phone.wideAfter && phone.cards, "at phone width nothing sticks out sideways, the API cards included (code scrolls in its box)");
T.assert(phone.btn && !phone.side && !phone.outline, "the sidebar folds behind the menu button, and the outline goes");
T.assert(phone.opened && phone.esc, "the button slides the sidebar in, and Esc closes it");
T.assert(phone.went, "choosing a page there opens it and closes the sidebar");
return `tokens and contrast, ${PAGES.length} pages from ${blocks.length} blocks in ${DOCS.length} sections, #/page routing (go, links, Back, unknown), md() subset and escaping, 3 callouts, blocks as written (backticks, \${, quotes, apostrophe, <\\/script>, indent, both fences, sections), copy (${copiedHow}), ${eps.length} endpoint cards from ## headings, outline scroll, prev/next, search: filter, snippets, marks, none, clear; phone: drawer, Esc, nothing wide`;
