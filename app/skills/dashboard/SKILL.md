---
name: dashboard
description: Analytics dashboard in one HTML file, charts drawn in code. KPI tiles with change arrows, line, bar and donut charts in HTML and SVG with tooltips, a 7, 30 or 90 day switch, a sortable table and a grid that folds to a phone, all from one DATA object.
metadata:
  keywords: dashboard, analytics dashboard, admin dashboard, admin panel, sales dashboard, kpi, kpi dashboard, metrics dashboard, stats page, report page
---

# Dashboard

A tested one-file dashboard: `templates/dashboard.html`, a shop's overview with made-up numbers, in dark-ui's kind of tokens with one accent colour.

## When to use
- An analytics, sales, admin or stats dashboard; a report page of figures and charts.
- One line, bar, pie or donut chart on a page: take its function and CSS.
- A page that is mostly charts, or kinds this one lacks (scatter, heatmap, sankey, radar, stacked bars): start from charts; a big table of records, from data-table.
- Not for games, or a page with no data (dark-ui).

## Procedure
1. Copy `templates/dashboard.html` whole. Its parts: Tokens, Layout, Parts (CSS); Settings, The data, Helpers, The tooltip, Charts, The page, Input (script).
2. Settings first: `SHOP`, `CURRENCY`, `RANGES` (days), `START`, `METRICS` (the tiles): `key` (a series in `DATA.series`, summed over the range), `label`, `format` (`"money"`, `"int"`, `"pct"`), `rate: [a, b]` for a ratio, `good: "down"` for a figure better when it falls. `LINE` and `BARS` pick each chart's tile; card titles are in the HTML.
3. Real numbers: replace `makeData(180, 27)` with a DATA literal of its shape: `dates` (`"YYYY-MM-DD"` a day, oldest first, twice the longest range), `series` (a number a day per key), `sources` (`[{ name, days }]`, up to 5: the donut), `products` (`[{ name, price, units }]`: the table).
4. Charts take items and a format: `lineChart(el, [{ label, value }], f)`, `barChart(el, items, f, words)`, `donutChart(el, [{ name, value }], f, words)`; `render()` makes them for the range (the bars: an average day of each weekday). A new chart: an `<article class="card">` with a `.chart` div in `.grid` (`.wide` spans two columns), and a call in `render()`.
5. The table: `COLS` (`[key, header]`) and `rows()`; `sortBy(key)` sorts it.
6. Colours only in the tokens: `--accent` (line, bars, range switch), `--c1` to `--c5` (donut parts, kept apart for colour-blind readers), `--ok` and `--danger` (changes only).
7. Keep `window.dash` (`DATA`, `METRICS`, `setRange`, `render`, `sortBy`, `rows`, `value`, `fmt`, `range`).

## Pitfalls
- Every series needs a number for every date: a gap or `null` breaks the line.
- A rate isn't a sum: use `rate: [a, b]`, never add up daily percentages.
- At most 5 donut parts: fold the rest into "Other". Put names through `esc()` before they go into HTML.
- Charts fit by CSS (% positions, a stretched SVG with `vector-effect: non-scaling-stroke`, container queries on `main`), so nothing redraws on resize: no pixel width on `.plot`. A container query rule needs `main .x` to beat a plain `.x` rule after it.
- Tooltips use pointer events; one `#tip` serves every chart through `hook(el, pick, show)`.
- No chart library, picture or web font. Anything saved in `localStorage` goes inside `try`: a sandboxed page throws.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/dashboard.test.js`: it loads with no errors, is dark, its colours pass contrast checks, and the seeded data is the same every time; each tile sums its range (conversion is a ratio), with an arrow and colour that follow its change and turn round with `good: "down"`; 7, 30 and 90 days change the tiles, the line and the donut; the bars are the weekday averages in proportion; the donut's shares add up to 100%; tooltips show the line's nearest day with a crosshair, a bar and a donut part, and go when the pointer leaves; the table sorts by revenue, units and name and back; the grid goes from 4 tiles a row to 2, and to one column at phone width with nothing sticking out.
