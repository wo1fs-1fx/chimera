// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const TL = window.timeline, SP = window.stepper;
T.assert(TL && SP && typeof TL.setTag === "function" && ["next", "back", "go", "reset", "passes", "answer"].every((f) => typeof SP[f] === "function"), "window.timeline and window.stepper have their functions");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5 && contrast("--danger", "--surface") >= 4.5, "text, muted text, the accent and the hint read");

// ===== The timeline =====
const items = () => [...document.querySelectorAll("#tl li")], events = () => items().filter((li) => !li.classList.contains("now"));
const now = new Date(), firstFuture = TL.EVENTS.findIndex((e) => TL.when(e.date) > now);
T.assert(events().length === 6 && items().filter((li) => li.classList.contains("now")).length === 1, "it shows all six events and where today is");
T.assert(events().every((li, i) => li.classList.contains("past") === (TL.when(TL.EVENTS[i].date) <= now)), "events before today are marked done");
const nowAt = items().findIndex((li) => li.classList.contains("now"));
T.assert(nowAt === (firstFuture < 0 ? 6 : firstFuture), "today sits just before the first event still to come");
T.assert(events()[0].querySelector("time").textContent === "Mar 2025" && events()[0].querySelector("time").getAttribute("datetime") === "2025-03" && events()[0].querySelector("h3").textContent === "Brewlog 1.0", "an event shows its date, title, text and tag");
T.assert(TL.when("2026") .getMonth() === 0 && TL.when("2026-07-04").getDate() === 4, "a date may be a year, a month or a day");
const tagBtn = (t) => [...document.querySelectorAll("#tags button")].find((b) => b.textContent === t);
T.assert([...document.querySelectorAll("#tags button")].map((b) => b.textContent).join() === "All,Launch,Feature,Hardware" && tagBtn("All").getAttribute("aria-pressed") === "true", "the tags to filter by, All on");
await T.click(tagBtn("Hardware"));
T.assert(events().length === 2 && events().every((li) => li.querySelector(".tag").textContent === "Hardware") && tagBtn("Hardware").getAttribute("aria-pressed") === "true" && TL.tag === "Hardware", "a tag shows only its events");
await T.click(tagBtn("All"));
T.assert(events().length === 6 && TL.tag === "", "All shows them all again");
// Wide, it runs across the page; narrow, down it.
const ol = document.getElementById("tl"), card = ol.closest(".card");
let r = events().map((li) => li.getBoundingClientRect());
T.assert(r.every((b) => Math.abs(b.top - r[0].top) < 2) && r.every((b, i) => !i || b.left > r[i - 1].left), "on a wide screen the timeline runs across");
T.assert(getComputedStyle(ol).overflowX === "auto", "and scrolls sideways when it's longer than the page");
card.style.width = "360px";
await T.frames(2);
r = events().map((li) => li.getBoundingClientRect());
T.assert(r.every((b, i) => !i || b.top > r[i - 1].bottom - 1) && r.every((b) => Math.abs(b.left - r[0].left) < 2) && card.scrollWidth <= card.clientWidth + 1, "on a narrow one it runs down, with nothing sticking out");
card.style.width = "";
await T.frames(2);

// ===== The stepper =====
const count = () => document.getElementById("count").textContent, bar = document.querySelector(".bar"), next = document.getElementById("next"), back = document.getElementById("back");
const tap = (el) => { (typeof el === "string" ? document.querySelector(el) : el).scrollIntoView({ block: "center" }); return T.click(el); }; // T.click taps what is on screen
const dots = () => [...document.querySelectorAll("#dots button")], title = () => document.querySelector("#step h3").textContent, hint = () => document.getElementById("hint");
T.assert(count() === "Step 1 of 5" && bar.getAttribute("aria-valuenow") === "0" && title() === "Heat the water" && back.disabled, "it starts on step 1 of 5, Back off");
T.assert(dots()[0].classList.contains("on") && dots()[0].getAttribute("aria-current") === "step" && dots().slice(1).every((d) => d.disabled), "the first dot is the step shown; the rest wait");
T.assert(next.getAttribute("aria-disabled") === "true" && !SP.next() && SP.at === 0 && hint().checkVisibility() && document.activeElement === document.querySelector("#step input"), "Next before the check is met stays, shows why and focuses the check");
await tap(document.querySelector("#step input[type=checkbox]"));
T.assert(next.getAttribute("aria-disabled") === "false" && !hint().checkVisibility() && !dots()[1].disabled, "ticking it lets Next go and the hint goes away");
await tap(next);
T.assert(SP.at === 1 && count() === "Step 2 of 5" && bar.getAttribute("aria-valuenow") === "20" && document.querySelector(".bar i").style.width === "20%" && title() === "Weigh and grind", "Next goes to step 2 and the bar moves to 20%");
T.assert(dots()[0].classList.contains("done") && dots()[0].textContent === "✓" && dots()[1].classList.contains("on"), "the step done gets a tick");
// A typed answer: wrong, then right, with Enter.
const box = document.querySelector("#step input.field");
box.focus();
box.value = "200";
box.dispatchEvent(new Event("input", { bubbles: true }));
await T.key("Enter");
T.assert(SP.at === 1 && hint().checkVisibility() && hint().textContent === "15 × 16: try again.", "a wrong answer and Enter: it stays and says the step's hint");
box.value = "240";
box.dispatchEvent(new Event("input", { bubbles: true }));
await T.key("Enter");
T.assert(SP.at === 2 && title() === "Rinse the filter", "the right one and Enter: on to step 3");
await tap(back);
T.assert(SP.at === 1 && document.querySelector("#step input.field").value === "240", "Back goes back with the answer kept");
document.activeElement.blur();
await T.key("ArrowRight");
T.assert(SP.at === 2, "→ goes on");
await T.key("ArrowLeft");
await T.key("ArrowRight");
T.assert(SP.at === 2, "← goes back and → on again");
SP.answer(true);
T.assert(SP.next() && SP.at === 3, "step 3's tick, then Next");
// A choice: wrong, then right.
const radios = () => [...document.querySelectorAll("#step input[type=radio]")];
T.assert(radios().length === 3 && document.querySelector("#step legend").textContent === "Why wait?", "a choice shows its question and options");
await tap(radios()[0].closest("label"));
T.assert(radios()[0].checked && !SP.next() && SP.at === 3 && hint().textContent === "Think of the bubbles.", "a wrong choice doesn't go on");
await tap(radios()[1].closest("label"));
T.assert(SP.passes() && SP.next() && SP.at === 4 && !document.querySelector("#step fieldset"), "the right one does; step 5 has no check");
T.assert(next.textContent === "Finish" && next.getAttribute("aria-disabled") === "false", "the last step's button says Finish");
const tagFocus = tagBtn("Launch");
tagFocus.focus();
await T.key("ArrowRight");
T.assert(SP.at === 4 && !SP.done, "keys elsewhere on the page leave the stepper alone");
tagFocus.blur();
await tap(next);
T.assert(SP.done && count() === "All 5 steps done" && bar.getAttribute("aria-valuenow") === "100" && document.querySelector(".done-msg").checkVisibility() && !next.checkVisibility() && !back.disabled, "Finish: all done, the bar full");
T.assert(dots().every((d) => d.classList.contains("done") && !d.disabled), "every dot ticked, each one to go back to");
await tap(dots()[1]);
T.assert(!SP.done && SP.at === 1 && document.querySelector("#step input.field").value === "240", "a dot goes back to its step");
SP.go(4);
SP.next();
await tap(back);
T.assert(!SP.done && SP.at === 4, "Back from the end shows the last step");
SP.next();
await tap("#again");
T.assert(!SP.done && SP.at === 0 && !document.querySelector("#step input[type=checkbox]").checked && dots()[2].disabled && !SP.go(3), "Start again clears it all; steps ahead are locked again");

// At phone width nothing sticks out.
const main = document.querySelector("main");
main.style.width = "360px";
await T.frames(2);
T.assert(main.scrollWidth <= main.clientWidth + 1 && next.getBoundingClientRect().right <= main.getBoundingClientRect().right, "at phone width nothing sticks out");
main.style.width = "";
return "timeline: 6 events, done before today, today's marker, tag filter, across when wide and down when narrow; stepper: checks (tick, number, choice) hold Next with a hint, Enter, ← →, Back keeps answers, dots, Finish, Start again; phone width";
