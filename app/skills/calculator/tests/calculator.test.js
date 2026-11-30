// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const K = window.calc;
T.assert(K && K.CALCS && ["parse", "use", "set", "fmt"].every((f) => typeof K[f] === "function"), "window.calc has its parts");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--raised") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5, "text, muted text and the accent read");
T.assert(["--accent", "--c2", "--c3"].every((c) => contrast(c, "--surface") >= 3), "the chart's line colours stand out");

// The parser: arithmetic only, in the usual order.
const ev = (src, values = {}) => K.parse(src)(values); // parse() gives a function of the values
T.assert(ev("2 + 3 * 4") === 14 && ev("(2 + 3) * 4") === 20 && ev("10 - 4 - 3") === 3 && ev("8 / 4 / 2") === 1, "+ - * / and brackets, left to right");
T.assert(ev("2 ^ 3 ^ 2") === 512 && ev("-2 ^ 2") === -4 && ev("2 ^ -1") === 0.5 && ev("-(3 - 5)") === 2, "^ before the sign, and from the right");
T.assert(ev("min(4, 2, 8) + max(1, 3)") === 5 && ev("round(3.14159, 2)") === 3.14 && ev("round(7.6)") === 8 && ev("pow(2, 5) + sqrt(16) + abs(-3)") === 39, "min, max, round, pow, sqrt, abs");
T.assert(ev("if(3 > 2, 10, 20)") === 10 && ev("if(1 == 2, 10, 20)") === 20 && ev("2 <= 2") === 1 && ev("2 != 2") === 0 && ev("3 >= 4") === 0 && ev("1.5e3 / .5") === 3000, "if, comparisons (1 or 0) and numbers");
T.assert(ev("price * (1 - down / 100)", { price: 400000, down: 20 }) === 320000 && Number.isNaN(ev("0 / 0")), "names are the values given");
const refused = ["alert(1)", "window.alert", "1; 2", "'a'", '"a"', "constructor", "__proto__", "toString()", "valueOf", "2 ** 3", "a = 1", "a == 1 == ", "[1]", "this",
  "x => 1", "`1`", "1 +", "(1", "max(1, 2", "Math.max(1, 2)", "0x10", "1..toString()", "{}", "new Date", "document.cookie", "price", "", "a b", "2 3", "if(1, 2, 3", "sqrt(4))"];
for (const src of refused) {
  let err = null;
  try { ev(src, { a: 1 }); } catch (e) { err = e; }
  T.assert(err instanceof SyntaxError, `“${src}” is refused, not worked out (${err})`);
}
let msg = "";
try { K.parse("loan * rate", ["loan"]); } catch (e) { msg = e.message; }
T.assert(/no value called rate/.test(msg), "a name a calculator doesn't have is caught when it's read: " + msg);
const code = [...document.scripts].map((s) => s.textContent).join("\n");
T.assert(!/\beval\s*\(|\bFunction\s*\(|new\s+Function|setTimeout\s*\(\s*["'`]/.test(code), "the page never runs text as code");

// The mortgage: known results, the slider and box, the select, the chart.
const out = (id) => document.querySelector(`[data-out="${id}"]`).textContent, R = () => K.results;
T.assert(K.current === "mortgage" && document.getElementById("title").textContent === "Mortgage" && document.getElementById("picks").value === "mortgage", "it opens on the first calculator");
for (const [id, v] of [["price", 400000], ["down", 20], ["rate", 6], ["years", 30]]) T.assert(K.set(id, v), "set " + id);
T.assert(Math.abs(R().month - 1918.5617) < 0.001 && out("month") === "$1,918.56" && out("loan") === "$320,000", "a $320,000 loan at 6% for 30 years costs $1,918.56 a month: " + out("month"));
T.assert(Math.abs(R().interest - 370682.2) < 0.01 && out("interest") === "$370,682", "and $370,682 in interest: " + out("interest"));
K.set("rate", 0);
T.assert(out("month") === "$888.89", "at 0% it's the loan split evenly: " + out("month"));
K.set("rate", 6);
const box = document.getElementById("in-rate"), slider = document.querySelector('input[type=range][data-id="rate"]');
T.assert(box.value === "6" && slider.value === "6" && box.checkVisibility() && slider.checkVisibility(), "each slider has a number box showing its value");
slider.value = "7";
slider.dispatchEvent(new Event("input", { bubbles: true }));
T.assert(box.value === "7" && K.values.rate === 7 && out("month") !== "$1,918.56", "moving the slider changes the box and the results as it moves");
box.value = "6.5";
box.dispatchEvent(new Event("input", { bubbles: true }));
T.assert(slider.value === "6.5" && K.values.rate === 6.5, "typing in the box moves the slider");
box.value = "99";
box.dispatchEvent(new Event("input", { bubbles: true }));
T.assert(box.value === "99" && K.values.rate === 12, "while typing, a number past the end counts as the end");
box.dispatchEvent(new Event("change", { bubbles: true }));
T.assert(box.value === "12" && slider.value === "12", "leaving the box puts it back in range");
K.set("rate", 6);
T.assert(document.querySelector("#in-price").previousElementSibling.textContent === "$" && document.querySelector("#in-rate").nextElementSibling.textContent === "%", "units: $ before the number, % after it");
const term = document.getElementById("in-years");
term.value = "15";
term.dispatchEvent(new Event("change", { bubbles: true }));
T.assert(K.values.years === 15 && out("month") === "$2,700.34", "the term's select works it out again: " + out("month"));
const svg = document.querySelector("#chart svg"), path = svg && svg.querySelector("path");
T.assert(svg && svg.checkVisibility() && path.getAttribute("d").split("L").length === 16 && /L100\.00 100\.00$/.test(path.getAttribute("d")), "the chart has a point a year, the loan paid off at the end");
T.assert(/Year 15/.test(document.getElementById("chart").textContent) && document.querySelectorAll("#chart .gl").length === 5 && /^\$\d+K$/.test([...document.querySelectorAll("#chart .gl")].pop().textContent) && /Loan left/.test(document.querySelector(".legend").textContent), "with a money scale, years and a legend");

// The address keeps the inputs, and an address sets them.
const hash = new URLSearchParams(location.hash.slice(1));
T.assert(hash.get("calc") === "mortgage" && hash.get("price") === "400000" && hash.get("years") === "15", "the address keeps the calculator and its inputs: " + location.hash);
location.hash = "#calc=savings&start=10000&monthly=0&rate=5&years=10";
await T.until(() => K.current === "savings", 3000, "an address with another calculator opens it");
T.assert(out("end") === "$16,470" && Math.abs(R().end - 16470.095) < 0.01 && out("paid") === "$10,000" && out("growth") === "64.7%", "$10,000 at 5% for 10 years, monthly, comes to $16,470: " + out("end") + ", " + out("growth"));
T.assert(document.getElementById("in-years").value === "10" && document.querySelector("#chart path").getAttribute("d").split("L").length === 11 && document.querySelectorAll("#chart path").length === 2, "the inputs and the chart follow the address");
K.set("start", 0);
K.set("monthly", 100);
K.set("rate", 6);
T.assert(out("end") === "$16,388", "$100 a month at 6% for 10 years comes to $16,388: " + out("end"));
location.hash = "#calc=nope&price=abc&down=999&rate=";
await T.until(() => K.current === "mortgage", 3000, "an unknown calculator in the address opens the first");
T.assert(K.values.price === 450000 && K.values.down === 60 && K.values.rate === 6.5 && K.values.years === 30, "and junk in it falls back or is kept in range: " + JSON.stringify(K.values));

// The calorie calculator: selects, a toggle, numbers with units, no chart.
const picks = document.getElementById("picks");
picks.value = "calories";
picks.dispatchEvent(new Event("change", { bubbles: true }));
T.assert(K.current === "calories" && document.getElementById("title").textContent === "Calories and macros" && !document.querySelector("#chart svg"), "the menu switches calculator; this one has no chart");
for (const [id, v] of [["male", 1], ["age", 30], ["height", 180], ["weight", 80], ["activity", 1.55], ["goal", 0]]) K.set(id, v);
T.assert(out("kcal") === "2,759 kcal" && out("keep") === "2,759 kcal" && out("protein") === "128 g" && out("fat") === "77 g" && out("carbs") === "389 g", "a man of 30, 180 cm and 80 kg, moderately active: 2,759 kcal; 128 g protein, 77 g fat, 389 g carbs");
const high = document.getElementById("in-high");
T.assert(high.type === "checkbox" && !high.checked && high.checkVisibility(), "the toggle is there, off");
await T.click(high);
T.assert(high.checked && K.values.high === 1 && out("protein") === "160 g" && out("carbs") === "357 g", "turning it on gives 2 g of protein a kg");
for (const [id, v] of [["male", 0], ["height", 165], ["weight", 60], ["activity", 1.2]]) K.set(id, v);
T.assert(out("kcal") === "1,584 kcal" && document.getElementById("in-male").value === "0", "a woman of 30, 165 cm and 60 kg, sitting: 1,584 kcal: " + out("kcal"));
const goal = document.getElementById("in-goal");
goal.value = "-500";
goal.dispatchEvent(new Event("change", { bubbles: true }));
T.assert(out("kcal") === "1,200 kcal", "the target never goes under 1,200: " + out("kcal"));
K.set("male", 7);
T.assert(!K.set("nope", 1) && K.values.male === 0, "a select only takes one of its options, and an unknown input is refused");

// At phone width: one column, nothing sticking out.
K.use("mortgage");
const main = document.querySelector("main");
main.style.width = "360px";
await T.frames(2);
const [a, b] = document.querySelectorAll(".card");
T.assert(b.getBoundingClientRect().top >= a.getBoundingClientRect().bottom && main.scrollWidth <= main.clientWidth + 1 && document.querySelector(".plot").getBoundingClientRect().right <= main.getBoundingClientRect().right, "at phone width the results go under the inputs and nothing sticks out");
main.style.width = "";
await T.frames(2);
T.assert(Math.abs(b.getBoundingClientRect().top - a.getBoundingClientRect().top) < 2, "wide, they sit side by side");
return "parser: precedence, functions, comparisons, " + refused.length + " non-sums refused, no eval; mortgage $1,918.56 and $370,682, compound $16,470 and $16,388, calories 2,759 and 1,584 kcal; slider and box, select, toggle; chart; the address both ways; phone width";
