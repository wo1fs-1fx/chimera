// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
const box = (el) => el.getBoundingClientRect(), C = window.compare;
T.assert(C && ["render", "sortBy", "pick", "picked", "onlyDifferences", "rows", "choose"].every((f) => typeof C[f] === "function"), "window.compare has its functions");
const loaded = performance.getEntriesByType("resource").filter((e) => !/\/favicon\.ico$/.test(e.name)); // the browser asks for that by itself
T.assert(loaded.length === 0 && !$("img, picture, video, audio, iframe, canvas, link[rel=stylesheet], script[src]"), "nothing is loaded: it's all HTML and CSS " + loaded.map((e) => e.name).join(", "));
T.assert(C.OPTIONS.length >= 5 && C.OPTIONS.every((o) => o.id && o.name && o.price > 0 && o.rating >= 0 && o.rating <= 5 && o.bestFor && o.pros.length && o.cons.length && C.SPECS.every((s) => s.key in o.specs)), "OPTIONS: each with a name, price, rating 0 to 5, best for, pros, cons and every spec");
T.assert(C.OPTIONS.filter((o) => o.recommended).length === 1, "one of them is recommended");

// Dark and readable (WCAG contrast of the tokens).
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => { const v = hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)); return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]; };
const ratio = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
const rgb = (hex) => "rgb(" + hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16)).join(", ") + ")";
T.assert(getComputedStyle(document.body).backgroundColor === rgb(tok("--bg")) && lum(tok("--bg")) < 0.01, "the page is dark, from its tokens");
T.assert(ratio("--text", "--surface") >= 7 && ratio("--muted", "--surface") >= 4.5 && ratio("--muted", "--raised") >= 4.5, "text at 7:1, muted text at 4.5:1 on cards and tags");
T.assert(ratio("--accent-ink", "--accent") >= 4.5 && ratio("--accent", "--surface") >= 4.5 && ratio("--pro", "--surface") >= 4.5 && ratio("--con", "--surface") >= 4.5, "the accent, its buttons' words, and the pros and cons at 4.5:1");

// It opens with START picked: a chip for every option, a card for each pick, side by side.
const byId = Object.fromEntries(C.OPTIONS.map((o) => [o.id, o]));
const cards = () => $$("#cards .card"), shownIds = () => cards().map((c) => c.dataset.id), chips = () => $$("#chips .chip"), status = $("#status");
const oneRow = () => new Set(cards().map((c) => Math.round(box(c).top))).size === 1;
T.assert(C.picked().length === 3 && shownIds().join() === C.picked().join() && chips().length === C.OPTIONS.length, "three picked, a card each, and a chip for every option");
T.assert(chips().every((b) => b.getAttribute("aria-pressed") === String(C.picked().includes(b.dataset.pick))), "the picks' chips are pressed");
T.assert($("#chips").getAttribute("aria-label") === `Pick ${C.MIN_PICK} to ${C.MAX_PICK} to compare` && /3 picked/.test(status.textContent), "the chips say what they're for, and the status line counts the picks");
T.assert(oneRow() && cards().every((c) => c.checkVisibility()), "the cards stand side by side");

// Each card: name, price, what it's best for, a rating bar as long as its rating, pros and cons as badges.
for (const card of cards()) {
  const o = byId[card.dataset.id], meter = card.querySelector(".meter");
  T.assert(card.querySelector("h2").textContent === o.name && card.querySelector(".price b").textContent === "$" + o.price && card.querySelector(".for").textContent === "Best for " + o.bestFor, o.name + ": its name, price and what it's best for");
  T.assert(Math.abs(box(meter.firstElementChild).width / box(meter).width - o.rating / 5) < 0.01, o.name + "'s rating bar is " + o.rating + " of 5 long");
  T.assert(meter.getAttribute("role") === "meter" && meter.getAttribute("aria-valuenow") === String(o.rating) && meter.getAttribute("aria-label") === `Rated ${o.rating} out of 5`, o.name + "'s rating says so to screen readers");
  T.assert([...card.querySelectorAll(".pros li")].map((li) => li.textContent).join("|") === o.pros.join("|") && [...card.querySelectorAll(".cons li")].map((li) => li.textContent).join("|") === o.cons.join("|"), o.name + ": its pros and cons as badges");
  T.assert(getComputedStyle(card.querySelector(".pros li")).color === rgb(tok("--pro")) && getComputedStyle(card.querySelector(".cons li")).color === rgb(tok("--con")), o.name + ": pros in green, cons in red");
}
const rec = $("#cards .recommended");
T.assert(rec && byId[rec.dataset.id].recommended && $$("#cards .recommended").length === 1, "the recommended one is marked");
T.assert(rec.querySelector(".ribbon").checkVisibility() && rec.querySelector(".ribbon").textContent === "Our pick" && getComputedStyle(rec).borderTopColor === rgb(tok("--accent")) && getComputedStyle(rec.querySelector(".choose")).backgroundColor === rgb(tok("--accent")), "and highlighted: a ribbon, an accent border and button");

// Sorting: by price either way and by rating, through compare.sortBy and the Sort menu; the cards, the chips and the table's columns follow.
const prices = () => shownIds().map((id) => byId[id].price), ratings = () => shownIds().map((id) => byId[id].rating);
const names = () => cards().map((c) => c.querySelector("h2").textContent), heads = () => $$("#specs thead th").slice(1).map((th) => th.textContent);
const up = (a) => a.every((v, i) => !i || v >= a[i - 1]), down = (a) => a.every((v, i) => !i || v <= a[i - 1]);
C.sortBy("price-asc");
T.assert(up(prices()) && heads().join() === names().join() && up(chips().map((b) => byId[b.dataset.pick].price)), "price, low to high: the cards, the table's columns and the chips");
const sel = $("#sort");
sel.value = "rating";
sel.dispatchEvent(new Event("change", { bubbles: true }));
T.assert(C.sort === "rating" && down(ratings()) && heads().join() === names().join(), "the Sort menu: by rating, best first");
C.sortBy("price-desc");
T.assert(down(prices()) && sel.value === "price-desc", "price, high to low, and the menu shows it");
C.sortBy("featured");
T.assert(shownIds().join() === C.OPTIONS.map((o) => o.id).filter((id) => shownIds().includes(id)).join(), "Featured: OPTIONS' own order");

// Picking 2 to 4: the chips and compare.pick, refused past either end with the reason on the page.
let r = C.pick("tamsin", true);
T.assert(r.ok && cards().length === 4 && $$("#specs thead th").length === 5 && oneRow(), "a fourth joins the cards, still side by side, and the table");
const brio = $('#chips [data-pick="brio"]');
T.assert(brio.getAttribute("aria-disabled") === "true" && +getComputedStyle(brio).opacity < 1, "with four picked, the others' chips are marked as not available");
await T.click(brio);
T.assert(C.picked().length === 4 && !C.picked().includes("brio") && /up to 4/.test(status.textContent), "a fifth is refused, and the status line says why: " + status.textContent);
T.assert(!C.pick("brio").ok && !C.pick("nothing").ok, "compare.pick refuses it too, and a name it doesn't know");
await T.click('#chips [data-pick="tamsin"]');
await T.click('#chips [data-pick="norda"]');
T.assert(C.picked().join() === "aurel,kestrel" && cards().length === 2, "pressed chips take their option out, down to two");
await T.click('#chips [data-pick="kestrel"]');
T.assert(C.picked().length === 2 && /at least 2/.test(status.textContent), "fewer than two is refused: " + status.textContent);
T.assert(cards().every((c) => box(c).width <= 320) && Math.abs(box(cards()[0]).left - (innerWidth - box(cards()[1]).right)) < 2, "two cards keep a card's width, in the middle");

// The spec table: a row for price, rating and each spec, with the picks' values and the best one marked.
const trs = () => $$("#specs tbody tr"), tr = (k) => $(`#specs tbody tr[data-key="${k}"]`), vals = (k) => [...tr(k).cells].slice(1);
T.assert(trs().length === C.SPECS.length + 2 && tr("price") && tr("rating") && $("#specs caption"), "a row for price, rating and each spec, and a caption");
for (const s of C.SPECS) {
  const want = C.picked().map((id) => { const v = byId[id].specs[s.key]; return v === true ? "Yes" : v === false ? "No" : v + (s.unit || ""); });
  T.assert(vals(s.key).map((td) => td.textContent).join() === want.join(), s.label + ": " + want.join(", "));
}
T.assert(vals("price").map((td) => td.textContent).join() === C.picked().map((id) => "$" + byId[id].price).join() && vals("rating").map((td) => td.textContent).join() === C.picked().map((id) => byId[id].rating.toFixed(1) + " / 5").join(), "prices and ratings in the table");
for (const s of [{ key: "price", better: "low" }, { key: "rating", better: "high" }, ...C.SPECS.filter((x) => x.better)]) {
  const v = C.picked().map((id) => (s.key in byId[id].specs ? byId[id].specs[s.key] : byId[id][s.key]));
  const best = s.better === "low" ? Math.min(...v) : Math.max(...v), mixed = new Set(v).size > 1;
  T.assert(vals(s.key).every((td, i) => td.classList.contains("best") === (mixed && v[i] === best)), s.key + ": the best value is marked" + (mixed ? "" : " (none: they're the same)"));
}
T.assert(getComputedStyle($("#specs .best"), "::after").content === '"Best"', "with a Best badge");

// Only the rows that differ: the switch (and its words), and a new pick changes which rows those are.
const sameOf = () => C.SPECS.filter((s) => new Set(C.picked().map((id) => String(byId[id].specs[s.key]))).size === 1).map((s) => s.key);
const same = sameOf(), sw = $("#diff");
T.assert(same.length >= 2 && trs().every((x) => x.checkVisibility()), "every row shows at first, though the two share " + same.join(", "));
T.assert(sw.getAttribute("role") === "switch" && sw.labels[0].textContent.includes("Only differences"), "the switch is labelled");
await T.click(sw);
T.assert(sw.getAttribute("aria-checked") === "true" && same.every((k) => !tr(k).checkVisibility()), "switched on, the rows the picks share go");
T.assert(trs().filter((x) => x.checkVisibility()).length === trs().length - same.length && C.rows().length === trs().length - same.length, "and only the rows that differ show: " + C.rows().join(", "));
C.pick("norda", true);
const same3 = sameOf();
T.assert(C.rows().length === C.SPECS.length + 2 - same3.length && same3.every((k) => !tr(k).checkVisibility()) && same3.length < same.length, "a third pick brings back the rows it differs on; " + same3.join(", ") + " still hidden");
await T.click(".controls label:last-child");
T.assert(sw.getAttribute("aria-checked") === "false" && trs().every((x) => x.checkVisibility()), "its words switch it off too: every row again");

// Choose, and words from OPTIONS go on the page as text.
await T.click('#cards [data-choose="norda"]');
const norda = $('#cards [data-id="norda"]');
T.assert(norda.classList.contains("chosen") && norda.querySelector(".choose").textContent.startsWith("Chosen") && /You chose Norda Flow/.test(status.textContent), "Choose marks the card and says so");
C.OPTIONS.push({ id: "odd", name: "<b>Odd</b> & Co", price: 19.5, rating: 2, bestFor: "<i>tests</i>", pros: ["<u>cheap</u>"], cons: ["none"], specs: { battery: 1, weight: 2, anc: "<s>no</s>", bluetooth: "5.0", multipoint: false, folds: false, warranty: 0 } });
C.pick("odd", true);
const odd = $('#cards [data-id="odd"]');
T.assert(odd && odd.querySelector("h2").textContent === "<b>Odd</b> & Co" && !odd.querySelector("h2 b, .for i, li u") && !$("#specs s"), "a name with markup shows as text, on its card and in the table");
T.assert(odd.querySelector(".price b").textContent === "$19.50", "a price with cents shows them");
C.pick("odd", false);
C.OPTIONS.pop();
C.render();

// At phone width (390 px): the cards swipe, the table scrolls in its own box, and nothing else sticks out sideways.
const html = await (await fetch(location.href)).text();
const probe = async () => {
  const R = (el) => el.getBoundingClientRect(), all = (s) => [...document.querySelectorAll(s)];
  const row = document.getElementById("cards"), cards = [...row.children], wrap = document.querySelector(".table");
  const out = {
    w: innerWidth, wide: document.documentElement.scrollWidth > innerWidth,
    sticking: all("body *").filter((el) => el.checkVisibility() && !row.contains(el) && !wrap.contains(el) && (R(el).right > innerWidth + 0.5 || R(el).left < -0.5)).map((el) => el.tagName + "." + el.getAttribute("class")).slice(0, 4),
    swipe: getComputedStyle(row).scrollSnapType.startsWith("x") && row.scrollWidth > row.clientWidth + 100 && Math.round(R(row).width) === innerWidth,
    oneRow: new Set(cards.map((c) => Math.round(R(c).top))).size === 1, cardW: Math.round(R(cards[0]).width), peek: Math.round(innerWidth - R(cards[1]).left),
    table: wrap.scrollWidth > wrap.clientWidth && R(wrap).right <= innerWidth - 15, sticky: getComputedStyle(document.querySelector("#specs tbody th")).position,
    chips: all("#chips .chip").every((c) => R(c).right <= innerWidth - 15 && R(c).left >= 15),
  };
  row.scrollLeft = cards[1].offsetLeft - (row.clientWidth - cards[1].offsetWidth) / 2; // a swipe to the second card
  await new Promise((d) => setTimeout(d, 300));
  out.second = Math.round(Math.abs(R(cards[1]).left + R(cards[1]).width / 2 - innerWidth / 2));
  return out;
};
const frame = document.createElement("iframe");
frame.style.cssText = "position: fixed; left: 0; top: 0; width: 390px; height: 844px; border: 0; z-index: 99";
const phone = await new Promise((done) => {
  const on = (e) => { if (e.data && e.data.phone) { removeEventListener("message", on); done(e.data.phone); } };
  addEventListener("message", on);
  setTimeout(() => done(null), 10000);
  frame.srcdoc = html.replace("</body>", () => `<script>addEventListener("load", () => setTimeout(async () => parent.postMessage({ phone: await (${probe})() }, "*"), 400));<\/script></body>`);
  document.body.appendChild(frame);
});
frame.remove();
T.assert(phone && phone.w === 390, "the page loads at phone width");
T.assert(!phone.wide && phone.sticking.length === 0 && phone.chips, "at phone width nothing sticks out sideways, and the chips wrap " + (phone.sticking.join(", ") || ""));
T.assert(phone.swipe && phone.oneRow && phone.cardW >= 280 && phone.cardW <= 340 && phone.peek >= 40, `the cards are one row to swipe, ${phone.cardW} px each, with the next one showing at the edge (${phone.peek} px)`);
T.assert(phone.second <= 2, "a swipe stops with a card in the middle (" + phone.second + " px off)");
T.assert(phone.table && phone.sticky === "sticky", "the table scrolls in its own box, its row names staying put");
return "contrast, 3 picked of " + C.OPTIONS.length + ", cards (price, best for, rating bars, pros and cons), recommended highlighted, sorted 4 ways (menu too), picks 2 to 4 (refusals said), table values and Best marks, only differences (switch, label, a third pick), choose, escaped, cents; 390 px: cards swipe and snap, table scrolls, nothing sideways";
