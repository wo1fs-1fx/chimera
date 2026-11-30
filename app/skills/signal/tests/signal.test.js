// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go): the
// style's colours as its tokens, its parts, its picture slots, and at phone width (390 px)
// nothing sticking out sideways.
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim().toLowerCase();
const COLOURS = {"--ink": "#0d0e0f", "--panel": "#161719", "--panel-2": "#1e2023", "--line": "#2d2f33"};
const wrong = Object.keys(COLOURS).filter((k) => tok(k) !== COLOURS[k]);
T.assert(!wrong.length, "the style's colours are its tokens: " + wrong.join(", "));
for (const sel of ["header nav", ".hero h1.cond", ".bento .tile", ".btn-red", "section.light .row", "footer .huge"]) T.assert(document.querySelector(sel), "the page has " + sel);
const slots = [...document.querySelectorAll(".ph")];
const small = slots.filter((s) => { const r = s.getBoundingClientRect(); return r.width < 30 || r.height < 30; });
T.assert(slots.length >= 3 && !small.length, slots.length + " picture slots, " + small.length + " of them without a size");
const html = await (await fetch(location.href)).text();
const probe = `<script>addEventListener("load", () => setTimeout(() => parent.postMessage({ phone: { w: innerWidth, over: document.documentElement.scrollWidth - innerWidth } }, "*"), 300));<\/script>`;
const frame = document.createElement("iframe");
frame.style.cssText = "position: fixed; left: 0; top: 0; width: 390px; height: 844px; border: 0; z-index: 99";
const phone = await new Promise((done) => {
  addEventListener("message", (e) => { if (e.data && e.data.phone) done(e.data.phone); });
  setTimeout(() => done(null), 10000);
  frame.srcdoc = html.replace("</body>", probe + "</body>");
  document.body.appendChild(frame);
});
frame.remove();
T.assert(phone && phone.w === 390 && phone.over <= 0, "at phone width nothing sticks out sideways: " + JSON.stringify(phone));
return "the Signal colours, its parts, " + slots.length + (slots.length === 1 ? " picture slot" : " picture slots") + ", phone width fits";
