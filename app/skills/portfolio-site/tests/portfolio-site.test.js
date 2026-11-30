// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
const press = async (el) => { el.scrollIntoView({ block: "center", behavior: "instant" }); await T.frames(1); await T.click(el); }; // a tap needs it on screen
T.assert(window.site && ["filter", "openProject", "closeProject", "print", "submitForm"].every((f) => typeof site[f] === "function"), "window.site has its functions");

// Dark, from its tokens, and readable (WCAG contrast).
const root = getComputedStyle(document.documentElement), tok = (n) => root.getPropertyValue(n).trim();
const rgb = (hex) => hex.replace("#", "").match(/../g).slice(0, 3).map((x) => parseInt(x, 16)), css = (n) => `rgb(${rgb(tok(n)).join(", ")})`;
const lum = (hex) => { const v = rgb(hex).map((c) => c / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)); return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]; };
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(getComputedStyle(document.body).backgroundColor === css("--bg"), "the page is dark, from its tokens");
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent", "--surface") >= 4.5, "text, muted text and the accent read well on a card");
T.assert(contrast("--accent-ink", "--accent") >= 4.5 && contrast("--accent-ink", "--accent-2") >= 4.5 && contrast("--danger", "--surface") >= 4.5, "so do the buttons, the avatar's initials and the form's faults");
T.assert(document.documentElement.scrollWidth <= innerWidth, "no sideways scrolling at 1280 px");

// The bio header: initials made from the name, the role and links; nothing loaded.
const words = $("#name").textContent.trim().split(/\s+/), initials = (words[0][0] + words.at(-1)[0]).toUpperCase();
T.assert($("#avatar").textContent === initials && $("#mark").textContent === initials && $("#avatar").checkVisibility(), "the avatar shows the name's initials: " + initials);
const disc = (el) => { const r = el.getBoundingClientRect(); return r.width > 20 && Math.abs(r.width - r.height) < 1 && getComputedStyle(el).borderTopLeftRadius === "50%"; };
T.assert(disc($("#avatar")) && disc($("#mark")), "both drawn as circles");
T.assert($(".role").checkVisibility() && $$(".intro a[href]").length >= 2, "a role and links");
T.assert(document.images.length === 0 && !$("img, picture, video, canvas"), "no pictures: everything is drawn in code");
T.assert(getComputedStyle($(".nav")).position === "sticky", "the nav is sticky");

// The gallery: a card a project, each with art drawn in SVG, in three columns; the tag filters.
const cards = $$(".project"), seen = () => cards.filter((c) => c.checkVisibility()).map((c) => +c.dataset.i);
const left = (els) => new Set(els.map((e) => Math.round(e.getBoundingClientRect().left))).size;
T.assert(cards.length === PROJECTS.length && cards.every((c) => c.querySelectorAll(".art svg circle").length > 3), "a card a project, each with its art in SVG");
T.assert(left(cards) === 3, "in three columns on a wide screen");
const arts = new Set(cards.map((c) => c.querySelector(".art").innerHTML));
T.assert(arts.size === cards.length, "and no two projects' art alike");
const tags = [...new Set(PROJECTS.flatMap((p) => p.tags))], chips = $$("#filters .pill"), chip = (t) => chips.find((b) => b.textContent === t);
T.assert(chips.length === tags.length + 1 && chips[0].textContent === "All" && chips[0].getAttribute("aria-pressed") === "true" && seen().length === cards.length, "a filter a tag, and All, chosen, showing everything");
const tag = tags.find((t) => PROJECTS.filter((p) => p.tags.includes(t)).length > 1), has = PROJECTS.flatMap((p, i) => (p.tags.includes(tag) ? [i] : []));
await press(chip(tag));
T.assert(seen().join() === has.join() && has.length < cards.length, `the ${tag} filter shows only its ${has.length} projects`);
T.assert(chip(tag).getAttribute("aria-pressed") === "true" && chips.filter((b) => b.getAttribute("aria-pressed") === "true").length === 1, "and it alone is pressed");
T.assert(site.filter("All") === cards.length && seen().length === cards.length, "All shows every project again");

// A project's details: a modal dialog that opens and closes.
const dlg = $("#detail");
await press(cards[1].querySelector(".open"));
T.assert(dlg.open && dlg.matches(":modal") && $("#d-title").textContent === PROJECTS[1].title, "a card opens its project in a modal dialog");
T.assert(dlg.contains(document.activeElement), "focus moves into it");
T.assert(dlg.querySelector(".art svg") && PROJECTS[1].points.every((x) => dlg.textContent.includes(x)), "with its art and its points");
const box = dlg.getBoundingClientRect();
T.assert(box.left >= 0 && box.right <= innerWidth && box.top >= 0 && box.bottom <= innerHeight, "it fits on the screen");
await T.key("Escape");
T.assert(!dlg.open, "Esc closes it");
site.openProject(0);
await T.click("#d-close");
T.assert(!dlg.open, "so does its close button");
site.openProject(2);
await T.tap(4, 4);
T.assert(!dlg.open, "and a click outside it");

// The timeline: every job, newest first, the one now with a filled dot.
const jobs = $$("#timeline li"), dot = (li) => getComputedStyle(li, "::before").backgroundColor;
T.assert(jobs.length === JOBS.length && jobs.every((li, k) => li.textContent.includes(JOBS[k].role) && li.textContent.includes(JOBS[k].when)), "the timeline has every job, newest first");
T.assert(dot(jobs[0]) === css("--accent") && jobs.slice(1).every((li) => dot(li) === css("--bg")) && getComputedStyle($("#timeline")).borderLeftStyle === "solid", "on a line, the job now with a filled dot");

// Skills: a meter each, filled to its level out of 5, with the level in words.
const meters = $$("#skill-list [role=meter]"), full = meters[0].getBoundingClientRect().width;
T.assert(meters.length === SKILLS.length && meters.every((m, k) => +m.getAttribute("aria-valuenow") === SKILLS[k][1] && m.getAttribute("aria-label") === SKILLS[k][0]), "a labelled meter a skill");
T.assert(meters.every((m, k) => Math.abs(m.firstElementChild.getBoundingClientRect().width - (full * SKILLS[k][1]) / 5) < 1.5), "each filled to its level");
T.assert(meters.every((m, k) => m.parentElement.textContent.includes(LEVELS[SKILLS[k][1]])), "with the level in words");

// The résumé prints: the print rules applied as print would apply them.
const printRule = [...document.styleSheets].flatMap((s) => [...s.cssRules]).find((r) => r.media && /print/.test(r.media.mediaText));
T.assert(printRule, "there's a print stylesheet");
const asPrint = document.createElement("style"), shows = (s) => $(s).checkVisibility();
asPrint.textContent = [...printRule.cssRules].map((r) => r.cssText).join("\n");
document.head.appendChild(asPrint);
T.assert(!shows(".nav") && !shows("#work") && !shows("#contact") && !shows("footer") && !shows("#print") && !shows("#avatar"), "printed, the nav, the work, the form, the footer, the avatar and the print button are left out");
T.assert(shows("h1") && shows(".print-only") && shows("#experience") && shows("#skills") && shows("#resume"), "the name, a contact line, experience, skills and the résumé print");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(255, 255, 255)" && getComputedStyle(document.body).color === "rgb(0, 0, 0)", "in black on white");
asPrint.remove();
T.assert(shows(".nav") && !shows(".print-only") && getComputedStyle(document.body).backgroundColor === css("--bg"), "and the screen is as it was");
let printed = 0;
const realPrint = window.print;
window.print = () => printed++;
await press($("#print"));
window.print = realPrint;
T.assert(printed === 1, "the Print button opens the browser's print (here, a stand-in)");

// The contact form checks its fields, then thanks the person (no server).
const form = $("#contact-form"), thanks = $("#thanks"), why = (n) => form.elements[n].nextElementSibling.textContent;
form.scrollIntoView({ block: "center", behavior: "instant" });
form.requestSubmit(); // as the Send button does
T.assert(["name", "email", "message"].every((n) => form.elements[n].getAttribute("aria-invalid") === "true" && why(n)), "sent empty, all three fields are marked and say why");
T.assert(document.activeElement === form.elements.name && thanks.hidden && !form.hidden, "focus goes to the first, and nothing is sent");
let res = site.submitForm({ name: "Ada", email: "ada@", message: "Hello, about a project." });
T.assert(!res.ok && res.errors.join() === "email" && document.activeElement === form.elements.email && why("name") === "", "a bad email is then the only fault: " + why("email"));
T.assert(!site.submitForm({ email: "ada@example.com", name: "   " }).ok, "a name of only spaces isn't one");
res = site.submitForm({ name: "Ada" });
T.assert(res.ok && form.hidden && thanks.checkVisibility() && document.activeElement === thanks, "a good message shows the thank-you");
T.assert(/Thanks, Ada!/.test(thanks.textContent) && thanks.textContent.includes("ada@example.com"), "with the name and email");

// At phone width (390 px): the same page in a frame of that size reports how it laid out.
const html = await (await fetch(location.href)).text();
const probe = `<script>addEventListener("load", () => setTimeout(() => {
  const vis = (s) => document.querySelector(s).checkVisibility(), cols = (s) => new Set([...document.querySelectorAll(s)].map((e) => Math.round(e.getBoundingClientRect().left))).size;
  const links = document.querySelector(".links"), nav = links.getBoundingClientRect();
  const r = { w: innerWidth, wide: document.documentElement.scrollWidth > innerWidth, name: vis(".brand b"), mark: vis("#mark"), links: nav.left >= 0 && nav.right <= innerWidth && links.scrollWidth <= links.clientWidth,
    cards: cols(".project"), skills: cols(".skill"), cv: cols(".cv > *"), contact: cols("#contact > *") };
  const dlg = document.getElementById("detail"); // shown without showModal, which may not take focus in a frame
  dlg.setAttribute("open", "");
  const d = dlg.getBoundingClientRect();
  r.dialog = d.width > 300 && d.left >= 0 && d.right <= innerWidth;
  dlg.removeAttribute("open");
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
T.assert(!phone.name && phone.mark && phone.links, "the nav folds the name to its initials, and all its links fit");
T.assert(phone.cards === 1 && phone.skills === 1 && phone.cv === 1 && phone.contact === 1, "the cards, skills, résumé and form stack in one column");
T.assert(phone.dialog, "a project's dialog fits the screen");
return `tokens and contrast, initials ${initials}, ${cards.length} projects with SVG art in 3 columns, ${tag} filter and All, modal details (Esc, ×, outside), ${jobs.length} jobs on a timeline, ${meters.length} skill meters, print rules and button, form checks and thanks, phone width: one column, nav fits`;
