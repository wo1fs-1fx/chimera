// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), shown = (s) => $(s).checkVisibility(); // drawn, not just not hidden
T.assert(window.cards && ["flip", "grade", "check", "setTyping", "build", "next", "addLines", "boxes", "compare"].every((f) => typeof cards[f] === "function"), "window.cards has its functions");
T.assert(/radial-gradient/.test(getComputedStyle(document.body).backgroundImage) && getComputedStyle($(".panel")).backgroundColor === "rgb(23, 26, 31)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent", "--surface") >= 4.5, "text, muted text and the accent read on a card");
T.assert(contrast("--accent-ink", "--accent") >= 4.5 && contrast("--ok", "--surface") >= 4.5 && contrast("--danger", "--surface") >= 4.5 && contrast("--bg", "--ok") >= 4.5 && contrast("--bg", "--danger") >= 4.5, "the buttons' words read, filled or not");

// It opens on a due card's front, every card in box 1, nothing saved where it wouldn't last.
const N = cards.CARDS.length, turn = () => { const t = getComputedStyle($(".inner")).transform; return t === "none" ? 1 : new DOMMatrix(t).m11; };
let canStore = false;
try { localStorage.setItem("fc-test", "1"); localStorage.removeItem("fc-test"); canStore = self.origin !== "null"; } catch (e) {}
T.assert(cards.saved === canStore && $("#stats").textContent.includes(canStore ? "saved in this browser" : "can't save"), "it says whether progress can be saved here");
T.assert(cards.deck.length === N && cards.queue.length === N && cards.boxes().join() === [N, 0, 0, 0, 0].join(), "every card starts due, in box 1");
let graded = 0; // every grade that counts, to check the stats against
const grade0 = cards.grade;
cards.grade = function (know) { const r = grade0.call(this, know); if (r) graded++; return r; };
const first = cards.current;
T.assert(first && $("#front").textContent === first.front && $("#back").textContent === first.back && shown("#card") && shown("#show") && !shown("#know") && !shown("#miss"), "a card's front shows, with Show answer");
T.assert($("#back-face").getAttribute("aria-hidden") === "true" && turn() === 1, "its back is hidden");
T.assert($("#due").textContent === String(N) && $("#done-n").textContent === "0" && $(".boxes .now") && $(".boxes li").textContent.startsWith(String(N)), "the counts and the boxes say so");
await T.key("Digit1");
T.assert(cards.current === first && first.box === 1 && cards.queue.length === N, "grading before turning the card does nothing");

// Space turns it over (animated), and back; 1 then knows it: box 2, due in a day, out of the queue.
await T.key("Space");
T.assert(cards.flipped && cards.seen && $("#card").classList.contains("flipped") && turn() > -0.99 && turn() < 0.99, "Space turns the card, animated: " + turn().toFixed(2));
await T.wait(650);
T.assert(turn() < -0.99 && $("#back-face").getAttribute("aria-hidden") === "false" && $("#front-face").getAttribute("aria-hidden") === "true", "and it ends on its back");
T.assert(shown("#know") && shown("#miss") && !shown("#show"), "Knew it and Missed it show");
await T.key("Space");
await T.wait(650);
T.assert(!cards.flipped && turn() > 0.99 && shown("#know"), "Space turns it back; it can still be graded");
let t0 = Date.now();
await T.key("Digit1");
T.assert(first.box === 2 && Math.abs(first.due - (t0 + 864e5)) < 5000 && !cards.queue.includes(first) && cards.queue.length === N - 1, "1 (knew it) moves it to box 2, due in a day, out of today's cards");
T.assert(cards.current !== first && !cards.flipped && turn() === 1 && $("#front").textContent === cards.current.front, "the next card comes on its front, without turning (its back never shows)");
T.assert(cards.streak === 1 && cards.session.known === 1 && $("#done-n").textContent === "1" && $("#bar").style.width === Math.round(100 / N) + "%", "done 1, the bar " + $("#bar").style.width);

// A tap and → know it too: two in a row; Show answer and Missed it: box 1, back after 3 others.
await T.click("#card");
T.assert(cards.flipped, "a tap on the card turns it");
await T.key("ArrowRight");
T.assert(cards.streak === 2 && /2 in a row/.test($("#streak").textContent) && cards.boxes()[1] === 2, "→ knows it: 2 in a row");
const c3 = cards.current;
await T.click("#show");
T.assert(cards.flipped && shown("#miss"), "Show answer turns it");
await T.click("#miss");
T.assert(c3.box === 1 && cards.queue.indexOf(c3) === 3 && cards.queue.length === N - 2 && cards.streak === 0 && $("#streak").textContent === "", "Missed it: box 1, back in the queue after 3 others, the streak ends");
const c4 = cards.current;
await T.key("Enter");
T.assert(cards.flipped, "Enter turns a card");
await T.key("Enter");
T.assert(cards.current === c4, "and does nothing more without typing");
await T.key("ArrowLeft");
T.assert(c4.box === 1 && cards.queue.indexOf(c4) === 3 && cards.session.missed === 2, "← misses it");

// Typing mode: the answer box; right, close, wrong and empty answers, then Enter takes the suggestion.
let b0 = 0; // a card put up first, and the box it was in
const put = (front) => { const c = cards.deck.find((x) => x.front === front); cards.queue = [c, ...cards.queue.filter((x) => x !== c)]; cards.next(); b0 = c.box; return c; };
await T.click("#typing");
T.assert(cards.typing && $("#typing").checked && shown("#answer") && !shown("#show") && document.activeElement === $("#answer"), "Type answers shows the answer box, focused");
let c = put("hola");
$("#answer").value = "  HELLO!  ";
await T.key("Enter");
T.assert(cards.flipped && cards.suggest === "know" && $("#status").textContent === "Right!" && $("#know").classList.contains("suggest") && !shown("#answer"), "a right answer, in capitals and with !, turns the card and suggests Knew it");
await T.key("Enter");
T.assert(c.box === b0 + 1 && cards.current !== c && document.activeElement === $("#answer") && $("#answer").value === "", "Enter takes it, and the box is ready for the next card");
c = put("buenos días");
$("#answer").value = "good mornin";
await T.click("#check");
T.assert(cards.suggest === "know" && /Close enough/.test($("#status").textContent) && $("#status").classList.contains("good"), "a typo is close enough");
await T.click("#know");
c = put("el agua");
$("#answer").value = "fire";
await T.key("Enter");
T.assert(cards.suggest === "miss" && $("#status").textContent === "Not quite: you typed “fire”" && $("#miss").classList.contains("suggest") && $("#status").classList.contains("bad"), "a wrong answer suggests Missed it");
await T.key("Digit1");
T.assert(c.box === b0 + 1, "1 still counts it as known (the person may know better)");
c = put("rojo");
$("#answer").value = "";
await T.key("Enter");
T.assert(cards.suggest === "miss" && $("#status").textContent === "Here's the answer" && $("#note").textContent.startsWith("roja"), "Enter with nothing typed shows the answer and its note");
await T.key("Enter");
T.assert(c.box === 1 && cards.queue.includes(c), "and Enter misses it");
await T.click("#typing");
T.assert(!cards.typing && !shown("#answer") && shown("#show"), "typing mode goes off");

// Forgiving comparison.
const cmp = [["Hello", "hello / hi", "right"], ["hi!", "hello / hi", "right"], ["helo", "hello / hi", "close"], ["the water", "(the) water", "right"], ["Water.", "(the) water", "right"],
  ["eat", "to eat", "right"], ["adios", "adiós", "right"], ["Adiós", "adios", "right"], ["thnak you", "thank you / thanks", "close"], ["home", "(the) house / home", "right"],
  ["rod", "red", "wrong"], ["dog", "(the) house / home", "wrong"], ["", "red", "wrong"], ["GOOD  MORNING", "good morning", "right"], ["morning", "good morning", "wrong"]];
for (const [a, b, want] of cmp) T.assert(cards.compare(a, b) === want, `“${a}” against “${b}” is ${cards.compare(a, b)}, not ${want}`);

// Shuffle: the same due cards in a new order, lowest box first; cards not due stay out.
const due = () => cards.deck.filter((x) => x.due <= Date.now()).map((x) => x.key).sort().join();
const orders = new Set();
for (let i = 0; i < 6; i++) {
  await T.click("#shuffle");
  orders.add(cards.queue.map((x) => x.key).join());
  T.assert([...cards.queue].map((x) => x.key).sort().join() === due() && cards.queue.every((x, j) => !j || x.box >= cards.queue[j - 1].box), "Shuffle keeps today's cards, lowest box first");
}
T.assert(orders.size > 1 && !cards.queue.some((x) => x.box > 1), "and changes their order (" + orders.size + " orders in 6)");

// The clock: a day on, the box-2 cards are due again, after box 1; knowing one moves it to box 3, due in 3 days.
const real = cards.now;
cards.now = () => Date.now() + 864e5 + 6e4;
cards.build(false);
T.assert(cards.queue.some((x) => x.box === 2) && cards.queue.every((x, j) => !j || x.box >= cards.queue[j - 1].box), "a day later the box-2 cards are due, after the box-1 ones");
c = put(cards.queue.find((x) => x.box === 2).front);
await T.key("Space");
t0 = cards.now();
await T.key("Digit1");
T.assert(c.box === 3 && Math.abs(c.due - (t0 + 3 * 864e5)) < 5000, "box 2 known: box 3, due in 3 days");
cards.now = real;
cards.build(false);

// All of today's cards known: the done screen, with when the next one is due.
for (let k = 0; k < 40 && cards.current; k++) { await T.key("Space"); await T.key("Digit1"); }
T.assert(!cards.current && shown("#done") && !shown("#study") && /knew it, \d+ missed\. The next card is due /.test($("#done-text").textContent), "all done: " + $("#done-text").textContent);
T.assert(cards.boxes().reduce((s, n) => s + n, 0) === N && cards.boxes()[0] === 0 && $("#due").textContent === "0" && $("#bar").style.width === "100%", "every card has moved up a box");
await T.key("Space");
await T.key("Digit1");
T.assert(!cards.current, "keys do nothing on the done screen");

// Adding cards from pasted lines: front | back | note, or tab-separated; lines without a | and repeats are left out.
await T.click("#add-open");
T.assert(shown("#add") && $("#add-open").getAttribute("aria-expanded") === "true" && document.activeElement === $("#lines"), "Add cards opens its box, focused");
await T.key("Escape");
T.assert(!shown("#add"), "Esc closes it");
await T.click("#add-open");
$("#lines").value = "uno | one\ndos|two\nnot a card\nhola | hello / hi\n\ntres\tthree\ta note";
$("#add-go").scrollIntoView({ block: "center" });
await T.click("#add-go");
const added = cards.deck.slice(N);
T.assert(added.map((x) => x.front + "=" + x.back + "/" + x.note).join() === "uno=one/,dos=two/,tres=three/a note", "the new cards: " + added.map((x) => x.front).join());
T.assert(!shown("#add") && shown("#study") && cards.queue.length === 3 && added.every((x) => x.box === 1 && cards.queue.includes(x)), "they're due now, in box 1, and studying starts again");
T.assert($("#status").textContent === "Added 3 cards · 1 with no | · 1 already there", "it says what it took: " + $("#status").textContent);
T.assert(cards.addLines("uno | one").added === 0 && cards.deck.length === N + 3, "a card already there isn't added twice");

// The stats, the labels, and a phone.
const st = cards.stats;
T.assert(st.reviews === graded && graded > N && st.right < graded && st.best >= 2 && $("#stats").textContent.startsWith(graded + " reviews · " + Math.round((100 * st.right) / graded) + "% right · best run " + st.best), "the stats: " + $("#stats").textContent);
T.assert($("#card").getAttribute("role") === "button" && $("#card").tabIndex === 0 && $("#answer").getAttribute("aria-label") && $("#status").getAttribute("aria-live") === "polite" && $(".bar").getAttribute("role") === "progressbar", "the card, the answer box, the status and the bar are labelled");
$("main").style.width = "340px";
await T.frames(2);
T.assert($("main").scrollWidth <= $("main").clientWidth + 1 && $("#card").getBoundingClientRect().width <= 341 && $(".boxes").scrollWidth <= $(".boxes").clientWidth + 1, "at phone width nothing sticks out");
$("main").style.width = "";
return `${N} cards; Space, Enter, tap, Show answer turn it (animated, the next one never shows its back); 1, →, Knew it up a box; 2, ←, Missed it to box 1 after 3 others; typing (right, close, wrong, empty); ${cmp.length} comparisons; shuffle ${orders.size} orders; a day on, box 2 due; done screen; 3 cards added, 2 left out; stats ${graded} reviews; phone width`;
