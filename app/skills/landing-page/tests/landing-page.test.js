// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
T.assert(window.site && ["openMenu", "closeMenu", "goTo", "setFaq", "submitForm"].every((f) => typeof site[f] === "function"), "window.site has its functions");

// Dark, from its tokens, and readable (WCAG contrast).
const root = getComputedStyle(document.documentElement), tok = (n) => root.getPropertyValue(n).trim();
const rgb = (hex) => hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16));
const lum = (hex) => { const v = rgb(hex).map((c) => c / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)); return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]; };
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(getComputedStyle(document.body).backgroundColor === `rgb(${rgb(tok("--bg")).join(", ")})`, "the page is dark, from its tokens");
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5, "text, muted text and the accent buttons read well");

// Its parts.
T.assert($(".hero h1") && $(".hero .lead") && $$(".hero .cta .btn").length === 2, "a hero with a headline, sub-text and two calls to action");
T.assert($$("#features .card").length === 6 && $$("#features .card > svg").length === 6, "six features, each with an inline SVG icon");
T.assert($("#showcase .window svg") && $$("#showcase .stats div").length === 3, "a showcase drawn with CSS and SVG");
T.assert(document.images.length === 0 && !$("img, picture, video, canvas"), "no pictures: everything is drawn in code");
T.assert($$("#testimonials figure").length === 3 && $$("#pricing .tier").length === 3 && $$("#pricing .featured").length === 1, "three testimonials; three price tiers, one featured");
T.assert($$(".q").length >= 3 && $("footer") && $("#year").textContent === String(new Date().getFullYear()), "an FAQ, and a footer with this year");

// The sticky nav, smooth scrolling to sections, and reveal on scroll.
const nav = $(".nav"), navH = nav.getBoundingClientRect().height, top = (id) => document.getElementById(id).getBoundingClientRect().top;
T.assert(getComputedStyle(nav).position === "sticky", "the nav is sticky");
const card = $("#pricing .tier");
T.assert(!card.classList.contains("in") && getComputedStyle(card).opacity === "0", "what's further down waits, hidden, to be revealed");
const y0 = scrollY;
site.goTo("pricing");
await T.frames(3);
const mid = scrollY;
await T.until(() => Math.abs(top("pricing") - navH) < 2, 4000, "goTo scrolls to the section, just under the nav");
T.assert(mid > y0 && mid < scrollY - 50, `smoothly, not in one jump (${Math.round(mid)} px on the way to ${Math.round(scrollY)})`);
await T.until(() => card.classList.contains("in") && getComputedStyle(card).opacity === "1", 3000, "its cards fade in as they come into view");
T.assert(nav.getBoundingClientRect().top === 0, "the nav stays at the top");
await T.click('.links a[href="#faq"]');
await T.until(() => Math.abs(top("faq") - navH) < 2, 4000, "a nav link scrolls to its section");
const calm = [...document.styleSheets].flatMap((s) => [...s.cssRules]).find((r) => r.media && /prefers-reduced-motion/.test(r.media.mediaText));
T.assert(calm && /scroll-behavior: auto/.test(calm.cssText) && /\.reveal/.test(calm.cssText) && /transition: none/.test(calm.cssText), "with reduced motion: no smooth scrolling, nothing fades");

// The menu (here on a wide screen; the narrow one is below).
const btn = $("#menu-btn");
T.assert(getComputedStyle(btn).display === "none" && getComputedStyle($(".links")).display === "flex", "on a wide screen the links show and the menu button doesn't");
site.openMenu();
T.assert(nav.classList.contains("open") && btn.getAttribute("aria-expanded") === "true", "openMenu opens the menu");
await T.key("Escape");
T.assert(!nav.classList.contains("open") && btn.getAttribute("aria-expanded") === "false", "Escape closes it");
site.openMenu();
await T.tap(innerWidth - 4, innerHeight - 4);
T.assert(!nav.classList.contains("open"), "a click outside closes it");

// The FAQ: one answer open at a time.
const qs = $$(".q"), open = (i) => qs[i].getAttribute("aria-expanded") === "true" && !qs[i].nextElementSibling.hidden;
await T.click(qs[0]);
T.assert(open(0) && !open(1), "a question opens its answer");
await T.click(qs[1]);
T.assert(open(1) && !open(0), "opening another closes the first");
await T.click(qs[1]);
T.assert(!qs.some((q, i) => open(i)), "clicking an open question closes it");

// The contact form checks its fields, then thanks the person (no server).
site.goTo("contact");
await T.until(() => Math.abs(top("contact") - navH) < 2 || innerHeight + scrollY >= document.documentElement.scrollHeight - 1, 4000, "goTo reaches the contact form");
const form = $("#contact-form"), thanks = $("#thanks"), why = (n) => form.elements[n].nextElementSibling.textContent;
form.requestSubmit(); // as the Send button does
T.assert(["name", "email", "message"].every((n) => form.elements[n].getAttribute("aria-invalid") === "true" && why(n)), "sent empty, all three fields are marked and say why");
T.assert(document.activeElement === form.elements.name && thanks.hidden && !form.hidden, "focus goes to the first, and nothing is sent");
let r = site.submitForm({ name: "Ada", email: "ada@nowhere", message: "Hello, a question about plans." });
T.assert(!r.ok && Object.keys(r.errors).join() === "email" && document.activeElement === form.elements.email, "a bad email is then the only fault");
r = site.submitForm({ email: "ada@example.com" });
T.assert(r.ok && form.hidden && !thanks.hidden && document.activeElement === thanks, "a good message shows the thank-you");
T.assert(/Thanks, Ada!/.test(thanks.textContent) && /ada@example\.com/.test(thanks.textContent), "with the name and email");

// At phone width (390 px): the same page in a frame of that size reports how it laid out.
const html = await (await fetch(location.href)).text();
const probe = `<script>addEventListener("load", () => setTimeout(() => {
  const vis = (el) => getComputedStyle(el).display !== "none" && el.getBoundingClientRect().height > 0;
  const cols = (s) => new Set([...document.querySelectorAll(s)].map((e) => Math.round(e.getBoundingClientRect().left))).size;
  const links = document.querySelector(".links"), btn = document.getElementById("menu-btn");
  const r = { w: innerWidth, wide: document.documentElement.scrollWidth > innerWidth, btn: vis(btn), links: vis(links), features: cols("#features .card"), tiers: cols("#pricing .tier"), contact: cols("#contact > *") };
  btn.click();
  r.opened = vis(links) && btn.getAttribute("aria-expanded") === "true";
  links.querySelector("a").click();
  r.closed = !document.querySelector(".nav").classList.contains("open");
  parent.postMessage({ phone: r }, "*");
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
T.assert(!phone.wide, "at phone width nothing sticks out sideways");
T.assert(phone.btn && !phone.links, "the menu button shows and the links fold behind it");
T.assert(phone.features === 1 && phone.tiers === 1 && phone.contact === 1, "features, prices and the contact form stack in one column");
T.assert(phone.opened && phone.closed, "the button opens the menu, and choosing a link closes it");
return "tokens and contrast, hero, 6 features, showcase, 3 quotes, 3 tiers, sticky nav, smooth goTo and links, reveal, menu (Esc, outside), FAQ one at a time, form checks and thanks, phone width: one column, menu button";
