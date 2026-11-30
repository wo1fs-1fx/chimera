---
name: calculator
description: Live calculator in one HTML file: sliders, formulas, chart. Inputs (sliders with number boxes, selects, toggles) and outputs from a CALCS spec, worked out by a small safe parser written in the page (no eval) and shown as money, percent or numbers; an SVG chart for money; mortgage, compound interest and calorie examples; the inputs kept in the address.
metadata:
  keywords: calculator, mortgage calculator, loan calculator, payment calculator, amortization, roi calculator, compound interest, interest calculator, savings calculator, investment calculator, retirement calculator, budget calculator, calorie calculator, macro calculator, tdee calculator, tip calculator, bmi calculator
---

# Calculator

A tested one-file calculator: `templates/calculator.html`, three calculators (mortgage, compound interest, calories) from one `CALCS` spec, in dark-ui's kind of tokens and one accent colour.

## When to use
- Anything turning a few inputs into results: loan, mortgage, savings, ROI, budget, tip, BMI or calorie calculators, converters.
- Not for figures from data (dashboard), or questions with answers (quiz-app).

## Procedure
1. Copy `templates/calculator.html` whole. Its parts: Tokens, Layout, Parts (CSS); Settings, The parser, The calculator shown, Drawing, Input (script).
2. Change the Settings: `CURRENCY`, `LOCALE` and `CALCS`, one entry a calculator (the menu lists them; one is fine), each with `title`, `note`, `inputs`, `outputs` and, for money over years, `chart`.
3. Inputs: a slider with a number box `{ id, label, unit, min, max, step, value }` ($ £ € ¥ go before the number, other units after), a select `{ id, label, options: [[value, label]], value }` (numbers only) or a toggle `{ id, label, toggle: true, value: 0 }` (1 when on).
4. Outputs are worked out in order, each `id` a name for the ones after it: `{ id, label, expr, format: "money" | "percent" | "number", unit, digits }`; `big: true` is the large one, `hide: true` a step between. A formula has the inputs and earlier outputs by name, numbers, `+ - * / ^`, brackets, `< <= > >= == !=` (1 or 0), `min`, `max`, `round(x, digits)`, `pow`, `sqrt`, `abs` and `if(test, then, else)`. A new function goes in `FNS`.
5. A chart: `{ x: "years", lines: [{ label, expr }] }`, each line worked out for each whole `t` from 0 to input `x` (colours `--c1` to `--c3`).
6. Keep `window.calc` (`CALCS`, `parse`, `use(name)`, `set(id, value)`, `fmt`, `values`, `results`).

## Pitfalls
- Never `eval` or `Function`: `parse` reads sums only, throws a SyntaxError for anything else, and reads every formula as the page loads, so a wrong name shows at once.
- Percent outputs are fractions (0.25 shows 25%), while a rate typed in is in percent: divide by 100, or 1200 for a month.
- Dividing by zero shows "–": guard it with `if()`, as the 0% rate does.
- The address keeps the inputs (`history.replaceState`, in `try`); each value read back is checked and kept in range, so no link breaks the page.
- A number box keeps what's typed until it's left, then goes into range.
- No chart library: SVG lines and HTML labels fit any width.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/calculator.test.js`: no errors, dark, contrast checked; the parser keeps precedence and right-to-left powers, does every function and comparison, refuses 31 things that aren't sums (calls, properties, strings, assignments, `**`, unknown names), and the page never runs text as code; $320,000 at 6% for 30 years is $1,918.56 a month and $370,682 of interest; slider and box follow each other, a typed number is put in range; a select works it out again; the chart has a point a year, ending at 0; the address keeps the inputs and sets them, junk included; $10,000 at 5% for 10 years is $16,470; calories: 2,759 and 1,584 kcal with the right macros, the toggle adds protein, the target stops at 1,200; at phone width, one column, nothing sticking out.
