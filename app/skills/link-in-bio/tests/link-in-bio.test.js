// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
const box = (el) => el.getBoundingClientRect();
T.assert(window.bio && ["render", "setTheme", "animate", "subscribe", "share", "initials"].every((f) => typeof bio[f] === "function"), "window.bio has its functions");
const loaded = performance.getEntriesByType("resource").filter((e) => !/\/favicon\.ico$/.test(e.name)); // the browser asks for that by itself
T.assert(loaded.length === 0 && !$("img, picture, video, audio, iframe, link[rel=stylesheet], script[src]"), "nothing is loaded: no pictures, media, fonts or scripts " + loaded.map((e) => e.name).join(", "));
T.assert($$("canvas").length === 1, "one canvas: the featured art");

// Three dark themes from one setting, each readable (WCAG contrast of its tokens).
const root = document.documentElement, tok = (n) => getComputedStyle(root).getPropertyValue(n).trim();
const lum = (hex) => { const v = hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)); return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]; };
const ratio = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
const rgb = (hex) => "rgb(" + hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16)).join(", ") + ")";
T.assert(root.dataset.theme === "dusk" && bio.THEMES.join() === "dusk,moss,ember", "it opens in THEME's preset, one of three");
const accents = new Set();
for (const name of bio.THEMES) {
  T.assert(bio.setTheme(name) === name && root.dataset.theme === name, name + " can be picked");
  T.assert(lum(tok("--bg")) < 0.01 && getComputedStyle(document.body).backgroundColor === rgb(tok("--bg")), name + " is dark, from its tokens");
  T.assert(ratio("--text", "--surface") >= 7 && ratio("--muted", "--surface") >= 4.5 && ratio("--accent", "--surface") >= 4.5 && ratio("--accent", "--bg") >= 4.5, name + ": text at 7:1, muted text and the accent at 4.5:1");
  T.assert(ratio("--accent-ink", "--accent") >= 4.5 && ratio("--danger", "--surface") >= 4.5 && ratio("--ok", "--surface") >= 4.5, name + ": the buttons' words and the messages at 4.5:1");
  T.assert(getComputedStyle($(".cta")).backgroundColor === rgb(tok("--accent")) && getComputedStyle($(".handle")).color === rgb(tok("--accent")), name + ": the buttons and the handle take its accent");
  accents.add(tok("--accent"));
}
T.assert(accents.size === 3, "three different accents");
T.assert(bio.setTheme("plaid") === "dusk", "an unknown theme falls back to the first");
T.assert([...document.styleSheets].flatMap((s) => [...s.cssRules]).some((r) => r.selectorText === ":focus-visible" && /outline/.test(r.cssText)), "keyboard focus shows a ring");

// The profile: initials, name, handle and bio from PROFILE; a 560 px column in the middle of a wide screen.
const words = bio.PROFILE.name.trim().split(/\s+/), av = $("#avatar");
T.assert(av.textContent === (words[0][0] + words.at(-1)[0]).toUpperCase() && av.checkVisibility() && getComputedStyle(av).borderRadius === "50%", "a round avatar with the name's initials: " + av.textContent);
T.assert(bio.initials("ada  lovelace byron") === "AB" && bio.initials("mo") === "M" && bio.initials("  ") === "?", "initials: the first and last names', one for one name, ? for none");
T.assert($("h1").textContent === bio.PROFILE.name && $(".handle").textContent === bio.PROFILE.handle && $(".bio").textContent === bio.PROFILE.bio, "the name, handle and bio come from PROFILE");
T.assert($("footer").textContent.includes(bio.PROFILE.name) && $("footer").textContent.includes(String(new Date().getFullYear())), "the footer has the name and this year");
const pg = box($(".page"));
T.assert(pg.width === 560 && Math.abs(pg.left - (innerWidth - pg.width) / 2) < 1, "on a wide screen, a 560 px column in the middle");

// The links: a button for each of LINKS, stacked, with an SVG icon; a new one shows after render().
const links = $$("#links a");
T.assert(links.length === bio.LINKS.length && links.length >= 4, "a button for each of LINKS");
bio.LINKS.forEach((l, i) => {
  const a = links[i], web = /^https?:/.test(l.url);
  T.assert(a.getAttribute("href") === l.url && a.querySelector("b").textContent === l.title && (!l.sub || a.querySelector("small").textContent === l.sub) && (!l.badge || a.querySelector(".badge").textContent === l.badge), l.title + ": its address, title, sub line and badge");
  T.assert(a.querySelector(".ico svg path").getAttribute("d") === bio.ICONS[l.icon], l.title + ": its SVG icon");
  T.assert(web ? a.target === "_blank" && a.rel === "noopener" : !a.target, l.title + (web ? " opens in a new tab" : " (mail) opens in place"));
  T.assert(a.checkVisibility() && box(a).height >= 48, l.title + " shows, tall enough to tap");
});
T.assert(new Set(links.map((a) => Math.round(box(a).left))).size === 1 && new Set(links.map((a) => Math.round(box(a).width))).size === 1 && links.every((a, i) => !i || box(a).top >= box(links[i - 1]).bottom), "stacked in one column, all as wide");
bio.LINKS.push({ title: "<b>Zines</b> & more", url: "https://example.com/z?a=1&b=2", icon: "nope" });
bio.render();
const added = $$("#links a").at(-1);
T.assert($$("#links a").length === bio.LINKS.length && added.querySelector(".t b").textContent === "<b>Zines</b> & more" && added.getAttribute("href") === "https://example.com/z?a=1&b=2", "a link added to LINKS shows after render(), its words as text and its address whole");
T.assert(added.querySelector(".ico path").getAttribute("d") === bio.ICONS.go, "an unknown icon name gets the arrow");
bio.LINKS.pop();
bio.render();

// The social icons: one row of labelled round icons.
const socials = $$("#socials a");
T.assert(socials.length === bio.SOCIALS.length && bio.SOCIALS.every((s, i) => socials[i].getAttribute("aria-label") === s.label && socials[i].getAttribute("href") === s.url && socials[i].querySelector("svg") && socials[i].checkVisibility()), "a labelled icon for each of SOCIALS");
T.assert(new Set(socials.map((a) => Math.round(box(a).top))).size === 1 && box(socials[0]).width >= 44 && getComputedStyle(socials[0]).borderRadius === "50%", "round, in one row, big enough to tap");

// The featured card: its words from FEATURED, and art drawn on a canvas that moves, pauses and plays.
const cv = $("#art"), A = bio.anim;
T.assert($("#f-title").textContent === bio.FEATURED.title && $("#f-cta").getAttribute("href") === bio.FEATURED.url && $("#f-cta").textContent === bio.FEATURED.cta && $("[data-f=tag]").textContent === bio.FEATURED.tag && $("[data-f=tag]").checkVisibility(), "the featured card's title, tag and link come from FEATURED");
T.assert(cv.getAttribute("role") === "img" && cv.getAttribute("aria-label") && cv.checkVisibility() && box(cv).bottom <= innerHeight, "the art is on the first screen, labelled for screen readers");
T.assert(cv.width === Math.round(cv.clientWidth * Math.min(devicePixelRatio, 2)) && Math.abs(cv.width / cv.height - 2.5) < 0.02, "its pixels fit its size (sharp), 5:2");
const pixels = () => { const d = cv.getContext("2d").getImageData(0, 0, cv.width, cv.height).data; let n = 0, h = 0; for (let i = 3; i < d.length; i += 28) { if (d[i]) n++; h = (h * 31 + d[i - 3] + d[i - 2] * 7 + d[i]) % 1e9; } return { n, h }; };
T.assert(A.playing, "the art plays");
const f0 = A.frames, p0 = pixels();
await T.wait(400);
T.assert(A.frames - f0 >= 5 && p0.n > 1000, "it draws frame after frame: " + (A.frames - f0) + " in 0.4 s");
T.assert(pixels().h !== p0.h, "and what it draws moves");
await T.click("#toggle");
T.assert(!A.playing && $("#toggle").getAttribute("aria-label") === "Play the animation", "its button pauses it, and becomes a play button");
const f1 = A.frames, p1 = pixels();
await T.wait(250);
T.assert(A.frames === f1 && pixels().h === p1.h, "paused, nothing moves");
bio.setTheme("ember");
T.assert(pixels().h !== p1.h, "the art takes a new theme's accent");
bio.setTheme("dusk");
await T.click("#toggle");
T.assert(A.playing && $("#toggle").getAttribute("aria-label") === "Pause the animation", "and the button plays it again");
const [x, y] = T.at(0.3, 0.6, "#art");
await T.tap(x, y);
T.assert(!A.playing, "a tap on the art pauses it too");
await T.tap(x, y);
T.assert(A.playing, "and another plays it");
for (const [type, dy] of [["pointerdown", 0], ["pointermove", -60], ["pointerup", -60]]) cv.dispatchEvent(new PointerEvent(type, { clientX: x, clientY: y + dy, bubbles: true, pointerId: 1, pointerType: "touch", isPrimary: true }));
await T.frames(2);
T.assert(A.playing, "a finger that scrolls the page over it (a press with no click) leaves it playing");

// The newsletter sign-up checks the email, then thanks (no server).
const form = $("#signup"), field = form.elements.email, err = $("#email-err"), thanks = $("#thanks");
form.scrollIntoView({ block: "center" });
T.assert(field.getAttribute("aria-label") && field.getAttribute("aria-describedby") === "email-err" && parseFloat(getComputedStyle(field).fontSize) >= 16, "the email field has a label, its message, and 16 px words (phones don't zoom in)");
form.requestSubmit(); // as Subscribe does
T.assert(field.getAttribute("aria-invalid") === "true" && /write your email/.test(err.textContent) && err.checkVisibility() && document.activeElement === field && thanks.hidden, "sent empty, it asks for an email, marks the field and keeps the focus there");
let r = bio.subscribe("wren@nowhere");
T.assert(!r.ok && /doesn't look right/.test(err.textContent) && !form.hidden, "a bad email is caught: " + err.textContent);
r = bio.subscribe("  reader@example.com ");
T.assert(r.ok && r.email === "reader@example.com" && form.hidden && thanks.checkVisibility() && document.activeElement === thanks && thanks.textContent.includes("reader@example.com"), "a good one shows the thank-you, with the email");
T.assert(field.getAttribute("aria-invalid") === "false" && err.textContent === "", "and clears the error");

// Share: the share sheet, else copying, else the link shown to copy. Each refusal is caught, and nothing is logged.
const said = $("#said"), shareBox = $("#share-box"), shareURL = $("#share-url");
const own = (o, k, value) => Object.defineProperty(o, k, { value, configurable: true, writable: true });
const unstub = () => { for (const [o, k] of [[navigator, "share"], [navigator, "clipboard"], [document, "featurePolicy"], [document, "permissionsPolicy"]]) delete o[k]; };
let asked = [];
own(navigator, "share", async (d) => { asked.push(["share", d.url, d.title]); });
own(navigator, "clipboard", { writeText: async (t) => { asked.push(["copy", t]); } });
let way = await bio.share();
T.assert(way === "shared" && asked.length === 1 && asked[0][1] === bio.PROFILE.url && asked[0][2] === bio.PROFILE.name && /sharing/i.test(said.textContent), "with a share sheet it shares PROFILE's address and says thanks");
asked = [];
own(navigator, "share", async () => { throw new DOMException("closed", "AbortError"); });
way = await bio.share();
T.assert(way === "cancelled" && asked.length === 0 && shareBox.hidden, "closing the sheet copies nothing");
own(navigator, "share", async () => { throw new DOMException("refused", "NotAllowedError"); });
way = await bio.share();
T.assert(way === "copied" && asked.length === 1 && asked[0][1] === bio.PROFILE.url && /copied/i.test(said.textContent), "a refused share copies the link instead");
own(navigator, "clipboard", { writeText: async () => { throw new DOMException("refused", "NotAllowedError"); } });
way = await bio.share();
T.assert(way === "shown" && shareBox.checkVisibility() && shareURL.value === bio.PROFILE.url && document.activeElement === shareURL, "a refused copy shows the link in a box");
T.assert(shareURL.selectionStart === 0 && shareURL.selectionEnd === bio.PROFILE.url.length, "selected, to copy by hand");
await T.key("Escape");
T.assert(shareBox.hidden && document.activeElement === $("#share"), "Escape puts the box away, and focus goes back to Share");
own(navigator, "share", undefined);
own(navigator, "clipboard", undefined);
way = await bio.share();
T.assert(way === "shown" && shareBox.checkVisibility(), "with neither there at all, the box too");
await T.click("#share-done");
T.assert(shareBox.hidden, "Done puts it away");
const no = { features: () => ["web-share", "clipboard-write"], allowsFeature: () => false };
own(document, "featurePolicy", no);
own(document, "permissionsPolicy", no);
own(navigator, "share", async () => { asked.push("share"); });
own(navigator, "clipboard", { writeText: async () => { asked.push("copy"); } });
asked = [];
way = await bio.share();
T.assert(way === "shown" && asked.length === 0, "where the frame's policy forbids sharing and copying (the chat's preview), neither is tried");
await T.click("#share-done");
unstub();
own(navigator, "share", async () => { asked.push("button"); });
asked = [];
await T.click("#share");
await T.until(() => asked.length === 1 && /sharing/i.test(said.textContent), 2000, "the Share button shares");
delete navigator.share;
own(navigator, "clipboard", { writeText: async (t) => { asked.push(t); } }); // so this computer's clipboard is left alone
asked = [];
way = await bio.share();
delete navigator.clipboard;
T.assert(way === "copied" && asked[0] === bio.PROFILE.url, "the browser's own share (missing here, or refused without a real tap) falls back to copying: " + way);

// The same page in frames: at a phone's width (390 px), and with reduced motion asked for.
const html = await (await fetch(location.href)).text();
const inFrame = (key, head, probe) => new Promise((done) => {
  const f = document.createElement("iframe");
  f.style.cssText = "position: fixed; left: 0; top: 0; width: 390px; height: 844px; border: 0; z-index: 99";
  const finish = (v) => { removeEventListener("message", on); f.remove(); done(v); };
  const on = (e) => { if (e.data && e.data[key]) finish(e.data[key]); };
  addEventListener("message", on);
  setTimeout(() => finish(null), 10000);
  const tail = `<script>addEventListener("load", () => setTimeout(async () => parent.postMessage({ ${key}: await (${probe})() }, "*"), 400));<\/script>`;
  f.srcdoc = html.replace("<head>", () => "<head>" + head).replace("</body>", () => tail + "</body>");
  document.body.appendChild(f);
});
// In the phone's frame Share is tried with stand-ins that only note the call: a feature its policy doesn't know (web-share in some Chromes) isn't tried in a frame.
const noting = `<script>window.calls = []; Object.defineProperty(navigator, "share", { value: async () => { calls.push("share"); }, configurable: true }); Object.defineProperty(navigator, "clipboard", { value: { writeText: async () => { calls.push("copy"); } }, configurable: true });<\/script>`;
const phone = await inFrame("phone", noting, async () => {
  HTMLElement.prototype.focus = HTMLInputElement.prototype.select = () => {};
  const R = (el) => el.getBoundingClientRect(), all = (s) => [...document.querySelectorAll(s)];
  const page = R(document.querySelector(".page")), f = document.getElementById("signup"), input = f.querySelector("input"), btn = f.querySelector(".btn");
  return {
    w: innerWidth, wide: document.documentElement.scrollWidth > innerWidth,
    out: all("body *").filter((el) => el.checkVisibility() && (R(el).right > innerWidth + 0.5 || R(el).left < -0.5)).map((el) => el.tagName + "." + el.getAttribute("class")).slice(0, 4),
    col: Math.round(page.width), links: all("#links a").every((a) => Math.abs(R(a).width - (page.width - 36)) < 1.5 && R(a).height >= 48),
    canvas: Math.round(R(document.getElementById("art")).width), socials: new Set(all("#socials a").map((a) => Math.round(R(a).top))).size,
    field: R(input).width >= 150 && R(input).right <= R(btn).left && R(btn).right <= innerWidth - 18, frames: bio.anim.frames,
    shares: document.featurePolicy && document.featurePolicy.features().includes("web-share"), way: await bio.share(), calls: window.calls,
  }; // (focus and select are stood in for: a frame may only move the focus after a real click or key, else Chrome logs it)
});
T.assert(phone && phone.w === 390, "the page loads at phone width");
T.assert(!phone.wide && phone.out.length === 0, "at phone width nothing sticks out sideways " + (phone.out.join(", ") || ""));
T.assert(phone.col === 390 && phone.links && phone.canvas >= 350, "the column fills the phone, the links fill the column, the art too (" + phone.canvas + " px)");
T.assert(phone.socials === 1 && phone.field && phone.frames > 0, "the social icons stay in one row, the sign-up fits, and the art plays");
T.assert(phone.shares || (!phone.calls.includes("share") && (phone.way === "copied" ? phone.calls.join() === "copy" : phone.way === "shown")), "in a frame, a share its policy can't vouch for isn't tried: " + phone.way + " " + phone.calls.join());
const calm = await inFrame("calm", `<script>matchMedia = (q) => ({ matches: /reduce/.test(q), media: q, onchange: null, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent() { return false; } });<\/script>`, () => {
  const cv = document.getElementById("art"), d = cv.getContext("2d").getImageData(0, 0, cv.width, cv.height).data;
  let n = 0;
  for (let i = 3; i < d.length; i += 28) if (d[i]) n++;
  return { playing: bio.anim.playing, frames: bio.anim.frames, drawn: n, label: document.getElementById("toggle").getAttribute("aria-label") };
});
T.assert(calm && !calm.playing && calm.frames === 0 && calm.label === "Play the animation", "with reduced motion the art starts paused, with a play button");
T.assert(calm.drawn > 500, "on a drawn still frame");
return "3 themes (contrast), avatar initials, " + links.length + " links and " + socials.length + " socials from their arrays, escaped, art animates (pause, play, tap, theme), sign-up checks and thanks, share: sheet, cancel, copy, box (Esc, Done), policy, button, real; 390 px: one column, nothing sideways; reduced motion: still frame";
