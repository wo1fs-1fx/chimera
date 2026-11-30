// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), shown = (id) => document.getElementById(id).checkVisibility(); // drawn, not just not hidden
T.assert(window.quiz && quiz.state === "start" && shown("start") && !shown("play") && !shown("results"), "it opens on its start screen");
T.assert(getComputedStyle($("main")).backgroundColor === "rgb(23, 26, 31)" && /gradient/.test(getComputedStyle(document.body).backgroundImage), "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent", "--surface") >= 4.5, "text, muted text and the accent read on the card");
T.assert(contrast("--accent-ink", "--accent") >= 4.5 && contrast("--ok", "--surface") >= 4.5 && contrast("--danger", "--surface") >= 4.5, "the buttons and the right and wrong colours read");

// The questions: 2 to 4 choices each, one of them right, and a why; some true or false.
const Qs = quiz.QUESTIONS;
T.assert(Qs.length >= 5 && Qs.every((x) => x.q && x.choices.length >= 2 && x.choices.length <= 4 && x.answer >= 0 && x.answer < x.choices.length && x.why), "every question has 2 to 4 choices, a right one and a why");
T.assert(Qs.some((x) => x.choices.join() === "True,False") && Qs.some((x) => x.choices.length === 4), "true-or-false and four-choice questions both");
T.assert($("#intro").textContent.startsWith(Qs.length + " questions"), "the start screen says how many");
const bestBefore = quiz.best;

// Space starts; the question, its choices and a shrinking timer show.
await T.key("Space");
T.assert(quiz.state === "question" && quiz.index === 0 && shown("play") && !shown("start"), "Space starts it");
T.assert(new Set(quiz.order).size === Qs.length && quiz.order.length === Qs.length, "it asks every question once");
T.assert($("#question").textContent === quiz.question.q && document.querySelectorAll(".choice").length === quiz.question.choices.length && $("#count").textContent === "Question 1 of " + Qs.length, "a question, its choices and where you are");
const scale = () => new DOMMatrix(getComputedStyle($("#bar")).transform).a, s0 = scale();
await T.wait(300);
T.assert(scale() < s0 && scale() > 0.9 && /^\d+ s$/.test($("#secs").textContent), "the timer bar shrinks: " + scale().toFixed(3));

// 1: the right number key; a second answer doesn't count.
await T.key("Digit" + (quiz.question.answer + 1));
let a = quiz.answers[0];
T.assert(quiz.state === "feedback" && a.right && a.points >= 100 && a.points <= 150 && a.bonus === 0 && quiz.score === a.points && quiz.streak === 1, "the right number key: 100 and up to 50 for speed, got " + a.points);
T.assert($(".choice.right") && /Right! \+/.test($("#feedback").textContent) && $("#feedback").textContent.includes(quiz.question.why), "it says so, marks the answer and says why");
T.assert(document.querySelectorAll(".choice:disabled").length === quiz.question.choices.length && shown("next"), "the choices lock and Next shows");
quiz.answer(0);
T.assert(quiz.answers.length === 1 && quiz.score === a.points, "a second answer doesn't count");
await T.key("Enter");
T.assert(quiz.state === "question" && quiz.index === 1 && !shown("next"), "Enter goes on");

// 2: a tap on the right one: two in a row add 20.
await T.click(document.querySelectorAll(".choice")[quiz.question.answer]);
a = quiz.answers[1];
T.assert(a.right && a.bonus === 20 && a.points === 100 + a.speed + 20 && quiz.streak === 2 && /2 in a row/.test($("#streak").textContent), "a tap on the right one; two in a row add 20");
await T.click("#next");

// 3: the arrow keys and Enter: three in a row add 40.
const target = quiz.question.answer;
for (let i = 0; i <= target; i++) await T.key("ArrowDown");
T.assert(document.activeElement === document.querySelectorAll(".choice")[target], "the arrow keys move between the choices");
await T.key("Enter");
a = quiz.answers[2];
T.assert(a.right && a.bonus === 40 && quiz.streak === 3, "Enter picks the one with the focus; three in a row add 40");
await T.key("ArrowRight");
T.assert(quiz.state === "question" && quiz.index === 3, "→ goes on too");

// 4: a wrong one ends the streak and shows the right one.
const wrong = (quiz.question.answer + 1) % quiz.question.choices.length;
await T.key("Digit" + (wrong + 1));
a = quiz.answers[3];
T.assert(!a.right && a.points === 0 && quiz.streak === 0 && $(".choice.wrong") && $(".choice.right") && /Not quite: it's /.test($("#feedback").textContent), "a wrong answer scores nothing, ends the streak and shows the right one");
T.assert($("#dots").children[3].classList.contains("wrong") && $("#dots").children[0].classList.contains("right"), "the dots show what went right and wrong");
await T.key("Enter");

// 5: the clock runs out.
quiz.deadline = performance.now() + 250;
await T.until(() => quiz.state === "feedback", 3000, "the clock runs out");
a = quiz.answers[4];
T.assert(a.pick === -1 && !a.right && a.points === 0 && /Time's up/.test($("#feedback").textContent) && $("#bar").className === "low", "running out of time counts as missed, the bar red by then");
await T.key("Enter");

// A number past the choices does nothing; then the rest, right.
await T.key("Digit" + Math.min(9, quiz.question.choices.length + 1));
T.assert(quiz.state === "question" && quiz.answers.length === 5, "a number past the choices does nothing");
for (let k = 0; k < 40 && quiz.state !== "results"; k++) await T.key(quiz.state === "question" ? "Digit" + (quiz.question.answer + 1) : "Enter");

// The results: the score, a review of every answer, the best score.
const total = quiz.answers.reduce((s, x) => s + x.points, 0), right = quiz.answers.filter((x) => x.right).length;
let run = 0, longest = 0;
for (const x of quiz.answers) { run = x.right ? run + 1 : 0; longest = Math.max(longest, run); }
T.assert(quiz.state === "results" && shown("results") && !shown("play") && quiz.score === total && $("#final").textContent === total.toLocaleString("en-US"), "the results show the score: " + total);
T.assert($("#summary").textContent.startsWith(`${right} of ${Qs.length} right · best streak ${longest}`), "how many were right and the best streak: " + $("#summary").textContent);
const rows = [...document.querySelectorAll("#review li")];
T.assert(rows.length === Qs.length && rows.every((li, i) => li.classList.contains(quiz.answers[i].right ? "right" : "wrong") && li.textContent.includes(quiz.answers[i].q.why)), "the review lists every answer with why");
T.assert(/You said /.test(rows[3].textContent) && /Time ran out/.test(rows[4].textContent), "it says what you said, or that time ran out");
T.assert(quiz.best === Math.max(bestBefore, total) && quiz.newBest === total > bestBefore && shown("new-best") === total > bestBefore, "the best score is kept (" + quiz.best + ")");
let canStore = false;
try { localStorage.setItem("quiz-test", "1"); localStorage.removeItem("quiz-test"); canStore = true; } catch (e) {}
T.assert(!canStore || Number(localStorage.getItem("quick-quiz-best")) === quiz.best, "and saved where the page may save");

// Play again: Enter; a worse game keeps the best score.
await T.key("Enter");
T.assert(quiz.state === "question" && quiz.index === 0 && quiz.score === 0 && quiz.answers.length === 0 && shown("play"), "Enter plays again from 0");
const cols = () => getComputedStyle($("#choices")).gridTemplateColumns.split(" ").length;
T.assert(cols() === 2, "the choices sit two a row on a wide screen");
$("main").style.width = "340px";
await T.frames(2);
T.assert(cols() === 1 && $("main").scrollWidth <= $("main").clientWidth, "and one a row on a phone, with nothing sticking out");
$("main").style.width = "";
for (let k = 0; k < 40 && quiz.state !== "results"; k++) await T.key(quiz.state === "question" ? "Digit" + (((quiz.question.answer + 1) % quiz.question.choices.length) + 1) : "Enter");
T.assert(quiz.state === "results" && quiz.score === 0 && quiz.best === Math.max(bestBefore, total) && !shown("new-best") && $("#summary").textContent.includes("best score " + quiz.best.toLocaleString("en-US")), "a worse game keeps the best score");
T.assert($("#choices").getAttribute("aria-label") && $("#feedback").getAttribute("aria-live") === "polite", "the choices are labelled and the feedback is read out");
return `${Qs.length} questions; right by key, tap and arrows+Enter (streak +20, +40), wrong, time's up; ${right} right for ${total}; review; best ${quiz.best} kept; replay; 2 to 1 columns`;
