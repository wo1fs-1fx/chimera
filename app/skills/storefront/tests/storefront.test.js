// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
const press = async (el) => { el.scrollIntoView({ block: "center", behavior: "instant" }); await T.frames(1); await T.click(el); }; // a tap needs it on screen
const fire = (el, value, type = "input") => { el.value = value; el.dispatchEvent(new Event(type, { bubbles: true })); };
T.assert(window.shop && ["set", "open", "close", "add", "setQty", "totals", "cart", "step", "place"].every((f) => typeof shop[f] === "function"), "window.shop has its functions");

// Dark, from its tokens, and readable (WCAG contrast).
const root = getComputedStyle(document.documentElement), tok = (n) => root.getPropertyValue(n).trim();
const rgbOf = (hex) => `rgb(${hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16)).join(", ")})`;
const lum = (hex) => { const v = hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)); return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]; };
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(getComputedStyle(document.body).backgroundColor === rgbOf(tok("--bg")), "the page is dark, from its tokens");
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5 && contrast("--ok", "--surface") >= 4.5, "text, muted text, the accent buttons and the order's tick read well");
T.assert(document.images.length === 0 && document.documentElement.scrollWidth <= innerWidth, "no pictures loaded, and no sideways scrolling at 1280 px");

// The grid: a card a product, its art in SVG in its first colour, name, category, rating, and price or Sold out.
const cards = () => $$("#grid .product"), shown = () => cards().map((c) => c.dataset.id), M = (p) => money(cents(p.price));
T.assert(shown().join() === PRODUCTS.map((p) => p.id).join(), "a card a product, in order");
T.assert(cards().every((c, i) => c.querySelector(".art svg g").childElementCount && getComputedStyle(c.querySelector(".art svg")).color === rgbOf(PRODUCTS[i].colors[0][1])), "each drawn in SVG, in its first colour");
T.assert(cards().every((c, i) => { const p = PRODUCTS[i], t = c.textContent; return t.includes(p.name) && t.includes(p.category) && t.includes("★ " + p.rating) && t.includes(p.stock ? M(p) : "Sold out"); }), "with its name, category, rating, and its price or Sold out");
T.assert(new Set(cards().map((c) => Math.round(c.getBoundingClientRect().left))).size === 4, "four to a row on a wide screen");

// Filters: a category, a top price, sorting and search, together; nothing found says so.
const chip = (c) => $$("#cats .chip").find((l) => l.textContent === c), cats = [...new Set(PRODUCTS.map((p) => p.category))];
T.assert($$("#cats .chip").map((l) => l.textContent).join() === ["All", ...cats].join() && chip("All").querySelector("input").checked, "a chip a category, and All, chosen");
await press(chip("Decor"));
T.assert(shown().join() === PRODUCTS.filter((p) => p.category === "Decor").map((p) => p.id).join() && chip("Decor").querySelector("input").checked, "a category's chip shows only its products");
T.assert(getComputedStyle(chip("Decor")).backgroundColor === rgbOf(tok("--accent")), "and is lit");
const range = $("[name=max]"), cheap = Math.min(...PRODUCTS.filter((p) => p.category === "Decor").map((p) => p.price));
fire(range, cheap);
T.assert(shown().length >= 1 && shown().every((id) => byId(id).category === "Decor" && byId(id).price <= cheap) && $("#max-out").textContent === "$" + cheap, `with a top price of $${cheap} too`);
T.assert(shop.set({ cat: "All", max: MAX }).length === PRODUCTS.length && chip("All").querySelector("input").checked, "set() puts them back");
const prices = () => shown().map((id) => byId(id).price), ordered = (a, dir) => a.every((v, i) => !i || dir * (v - a[i - 1]) >= 0);
fire($("[name=sort]"), "low");
T.assert(ordered(prices(), 1), "sorted by price, lowest first: " + prices().join());
shop.set({ sort: "high" });
T.assert(ordered(prices(), -1), "highest first");
shop.set({ sort: "rating" });
T.assert(ordered(shown().map((id) => byId(id).rating), -1), "top rated first");
shop.set({ sort: "" });
T.assert(shown().join() === PRODUCTS.map((p) => p.id).join(), "Featured: the list's own order");
const box = $("[name=q]");
fire(box, "VASE");
T.assert(shown().join() === PRODUCTS.filter((p) => /vase/i.test(p.name)).map((p) => p.id).join(), "the search box finds by name, whatever the case");
fire(box, "kitchen");
T.assert(shown().length && shown().join() === PRODUCTS.filter((p) => p.category === "Kitchen").map((p) => p.id).join(), "by category");
fire(box, "dimmable");
T.assert(shown().join() === "lamp", "and by what a product says");
fire(box, "zebra");
T.assert(shown().length === 0 && /Nothing matches/.test(getComputedStyle($("#grid"), "::after").content), "nothing found says so");
fire(box, "");

// A product's view: a modal dialog with its colours and how many.
const dlg = $("#dlg"), mug = byId("mug");
await press(cards()[0].querySelector(".open"));
T.assert(dlg.open && dlg.matches(":modal") && $("#v-name").textContent === mug.name && dlg.contains(document.activeElement), "a card opens its product in a modal dialog, with focus inside");
const sw = $$("#view .swatch");
T.assert(sw.length === mug.colors.length && sw[0].checked && $("#v-color").textContent === mug.colors[0][0], "a swatch a colour, the first chosen");
sw[2].click();
T.assert($("#v-color").textContent === mug.colors[2][0] && getComputedStyle($("#view .art svg")).color === rgbOf(mug.colors[2][1]), "choosing a colour changes the picture and the name");
$("#v-qty").value = 2;
await T.click("#v-add");
T.assert(!dlg.open && document.body.classList.contains("open-cart") && $("#page").inert, "Add to cart closes the view and brings the cart, the page behind it out of reach");
T.assert(cart.length === 1 && cart[0].id === "mug" && cart[0].color === 2 && cart[0].qty === 2 && $("#cart-count").textContent === "2", "the line has its colour and how many, and Cart counts them");
const drawer = $("#drawer"), settled = () => T.until(() => getComputedStyle(drawer).transform === "none" && Math.abs(drawer.getBoundingClientRect().right - innerWidth) < 1, 2000, "the cart slides in from the right");
await settled();
T.assert(drawer.checkVisibility({ visibilityProperty: true }) && $$("#lines .line").length === 1 && $("#lines").textContent.includes(mug.colors[2][0]), "showing the line");
shop.open("floor");
T.assert($("#v-add").disabled && $("#v-add").textContent === "Sold out" && shop.add("floor") === false, "a sold-out product can't be added");
await T.key("Escape");
T.assert(!dlg.open && document.body.classList.contains("open-cart"), "Esc closes the view, and only the view");
shop.open("vase");
await T.tap(4, 4);
T.assert(!dlg.open, "so does a click outside it");
shop.open("vase");
await T.click("#v-close");
T.assert(!dlg.open, "and its ×");

// The cart: change how many, remove, and the sums (in cents): subtotal, shipping (free from FREE_FROM), tax, total.
const want = () => { const sub = cart.reduce((s, l) => s + Math.round(byId(l.id).price * 100) * l.qty, 0), ship = !sub || sub >= FREE_FROM * 100 ? 0 : SHIPPING * 100, tax = Math.round(sub * TAX); return { sub, ship, tax, total: sub + ship + tax }; };
const sums = () => $("#sums").textContent, same = () => { const w = want(), t = shop.totals(); return ["sub", "ship", "tax", "total"].every((k) => w[k] === t[k]) && sums().includes(money(w.total)) && sums().includes(money(w.tax)) && sums().includes(w.ship ? money(w.ship) : "Free"); };
T.assert(want().ship > 0 && same(), `under ${money(FREE_FROM * 100)}: shipping paid, ${sums()}`);
shop.add("lamp", 1, 99);
T.assert(cart[1].qty === byId("lamp").stock, "no more than the stock goes in");
await settled();
T.assert(want().ship === 0 && same(), "over it: shipping free, " + sums());
fire($("#lines .line input"), 3, "change");
T.assert(cart[0].qty === 3 && same() && $("#cart-count").textContent === String(3 + byId("lamp").stock), "changing how many changes the sums and the count");
await T.click($$("#lines .remove")[1]);
T.assert(cart.length === 1 && cart[0].id === "mug" && same(), "Remove takes a line out");
fire($("#lines .line input"), 0, "change");
T.assert(cart.length === 0 && !$("#empty").hidden && $("#sums").hidden && $("#to-checkout").hidden && $("#cart-count").textContent === "0", "none left: the cart says it's empty");
await T.key("Escape");
T.assert(!document.body.classList.contains("open-cart") && !$("#page").inert, "Esc closes the cart");
await T.until(() => !drawer.checkVisibility({ visibilityProperty: true }) && drawer.getBoundingClientRect().left >= innerWidth - 1, 2000, "it slides out of sight");
shop.cart(true);
await settled();
await T.tap(100, 400);
T.assert(!document.body.classList.contains("open-cart"), "a click beside it closes it too");

// Checkout: a form (no payment), then the order placed.
shop.add("vase", 0, 2);
await settled();
await T.click("#to-checkout");
const form = $("#checkout"), placed = $("#placed");
T.assert(!form.hidden && $("#cart").hidden && document.activeElement === form.elements.name, "Check out shows the form, its first field focused");
form.requestSubmit();
T.assert(!form.hidden && placed.hidden && $$("#checkout :invalid").length === 3, "sent empty, nothing is placed: its three fields are wrong");
T.assert(shop.place({ name: "Ada", email: "ada@", address: "1 Elm Street" }) === null && placed.hidden, "a bad email isn't placed");
const total = shop.totals().total, number = shop.place({ email: "ada@example.com" });
T.assert(/^FK-\d{4}$/.test(number) && !placed.hidden && form.hidden, "a good one is: " + number);
const said = $("#placed-text").textContent;
T.assert(said.includes("Thanks, Ada!") && said.includes(number) && said.includes(money(total)) && said.includes("ada@example.com"), "the order says its number, total and email");
T.assert(cart.length === 0 && $("#cart-count").textContent === "0" && !form.elements.name.value, "the cart and the form are emptied");
shop.cart(false);
T.assert(!$("#cart").hidden && placed.hidden, "closing readies the cart for next time");

// The cart is kept in localStorage, inside try: where a browser refuses it the shop goes on; with storage it's kept and read back.
const real = Object.getOwnPropertyDescriptor(window, "localStorage"), kept = {};
Object.defineProperty(window, "localStorage", { configurable: true, get: () => { throw new DOMException("refused", "SecurityError"); } });
T.assert(save() === false && Array.isArray(load()) && load().length === 0, "where storage is refused, the shop works without it");
Object.defineProperty(window, "localStorage", { configurable: true, get: () => ({ getItem: (k) => kept[k] ?? null, setItem: (k, v) => { kept[k] = String(v); } }) });
try {
  shop.add("mug", 1, 1);
  shop.add("vase", 1, 2);
  T.assert(JSON.stringify(JSON.parse(kept[KEY])) === JSON.stringify(cart), "with storage, each change is saved: " + kept[KEY]);
  cart = load(); // as if the page were opened again
  drawCart();
  T.assert(cart.length === 2 && cart[1].id === "vase" && cart[1].qty === 2 && $("#cart-count").textContent === "3", "and read back on the next visit");
  kept[KEY] = '[{"id":"gone","color":0,"qty":1},{"id":"mug","color":0,"qty":1}]';
  T.assert(load().length === 1, "a product no longer sold drops out of a saved cart");
  kept[KEY] = "not json";
  T.assert(load().length === 0, "and a broken one is ignored");
} finally {
  Object.defineProperty(window, "localStorage", real);
}
cart = [];
drawCart();
shop.cart(false);

// At phone width (390 px): the same page in a frame of that size reports how it laid out (nothing is focused there: a frame may not take focus by itself).
const html = await (await fetch(location.href)).text();
const probe = `<script>addEventListener("load", () => setTimeout(() => {
  const left = (s) => new Set([...document.querySelectorAll(s)].map((e) => Math.round(e.getBoundingClientRect().left))).size, q = document.querySelector("[name=q]").getBoundingClientRect();
  const r = { w: innerWidth, wide: document.documentElement.scrollWidth > innerWidth, cols: left("#grid .product"), search: q.left >= 0 && q.right <= innerWidth && q.width > 300 };
  const dlg = document.getElementById("dlg");
  document.getElementById("view").innerHTML = "<div class=art></div><div class=info>x</div>";
  dlg.setAttribute("open", "");
  const d = dlg.getBoundingClientRect();
  r.view = d.left >= 0 && d.right <= innerWidth;
  dlg.removeAttribute("open");
  cart.push({ id: "mug", color: 0, qty: 1 });
  drawCart();
  document.body.classList.add("open-cart");
  setTimeout(() => {
    const c = document.getElementById("drawer").getBoundingClientRect();
    r.drawer = c.left >= -1 && c.right <= innerWidth + 1 && c.width > 380;
    r.wideAfter = document.documentElement.scrollWidth > innerWidth;
    parent.postMessage({ phone: r }, "*");
  }, 450);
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
T.assert(!phone.wide && !phone.wideAfter, "at phone width nothing sticks out sideways");
T.assert(phone.cols === 2 && phone.search, "two products to a row, and the search box gets a row of its own");
T.assert(phone.view && phone.drawer, "a product's view fits, and the cart takes the whole width");
return `tokens and contrast, ${PRODUCTS.length} products with SVG art, category/price/sort/search, modal view (colour, qty, sold out, Esc, outside, ×), drawer in and out (Esc, beside), qty, remove, stock cap, sums with paid and free shipping, checkout (empty, bad email, placed ${number}), storage refused here and kept with a stand-in, phone: 2 to a row, drawer full width`;
