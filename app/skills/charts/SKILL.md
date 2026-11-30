---
name: charts
description: Charts page in one HTML file with ECharts: ten chart types. Specs in a CHARTS array (type, title, labels, datasets) made into ECharts options by one function: line, area, bar, stacked bar, scatter, pie, donut, heatmap, sankey and radar, in resizing cards, dark like Chimera, with tooltips, legend toggles and PNGs.
metadata:
  keywords: charts, chart, graph, graphs, line chart, bar chart, pie chart, donut chart, scatter plot, heatmap, heat map, sankey diagram, radar chart, data visualization, data visualisation, visualize data, plot data, echarts
---

# Charts

A tested one-file charts page: `templates/charts.html`, a shop's figures in nine charts by ECharts 5.5.1 from jsDelivr, in dark-ui's kind of tokens with Chimera's ice-blue accent.

## When to use
- One chart or a page of them: line, area, bar, stacked bar, scatter, pie, donut, heatmap, sankey (flows) or radar.
- A dashboard with KPI tiles and a range switch is the dashboard skill; rows to sort and filter, data-table.

## Procedure
1. Copy `templates/charts.html` whole. Its parts: Tokens, Layout, Parts (CSS); Settings, Helpers, One spec to one ECharts option, The page, Input (script).
2. Settings: `TITLE`, `LOCALE`, `CURRENCY`. Then `CHARTS`, a spec a chart: `type`, `title`, `labels`, `datasets`, and if needed `sub`, `format` (`"int"`, `"money"`, `"pct"`, `"dec"`), `wide` (two columns) and `max` (radar).
3. Shapes: line, area, bar, stacked-bar: `labels` the x axis, `datasets: [{ name, values }]`, a series each. pie, donut: `labels` the parts, one dataset. heatmap: `labels` the columns, a dataset a row. radar: `labels` the spokes. scatter: `labels: [x name, y name]`, `datasets: [{ name, points: [[x, y], …] }]`. sankey: `datasets: [{ name, links: [[from, to, value], …] }]`.
4. Values are numbers, one per label, with no gaps. Use real numbers; never make up a person's data.
5. A new kind of chart is a branch in `option(s)`, which returns the ECharts option; `render(specs)` draws them all.
6. Colours only in the tokens: `--c1` to `--c8` in order (checked for colour-blind readers: keep the order), `--heat` for heatmaps, `--accent` for focus. Past 8 series, fold the rest into "Other".
7. Keep `window.charts` (`CHARTS`, `specs`, `list` (the ECharts instances), `option`, `render`, `png`, `fmt`, `PALETTE`).

## Pitfalls
- Load exactly `https://cdn.jsdelivr.net/npm/echarts@5.5.1/dist/echarts.min.js` before the page's script, and nothing else; the page says so when it didn't load.
- A chart's box needs a height (`.chart`) or nothing is drawn, and `overflow: hidden`, or a hidden tooltip can stick out on a phone. Keep the `ResizeObserver`: it redraws a chart when its card changes size.
- The legend is HTML buttons calling `legendSelect` and `legendUnSelect` (ECharts' own legend is hidden): names must match the series or a pie's labels.
- `option()` throws on a spec it can't draw; `render()` shows that on the card and logs it.
- Text goes through `esc()` into HTML, values through `fmt()`.
- The PNG is a download link (the sandbox allows it); no `alert` or `localStorage`.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/charts.test.js`: ECharts is 5.5.1 and the only thing loaded; a card and a canvas per spec; dark, the words and the 8 colours pass contrast checks and come from the tokens; each type makes the right ECharts series (a pie too); the area chart is filled under its line and the line chart isn't, read from the pixels; tooltips show on a line point, a bar and a scatter point under the pointer and go when it leaves, and on a donut part, a heatmap cell, a sankey node and the radar; a legend click hides a stacked series and brings it back, colours kept, and a hidden donut part leaves the whole; PNG saves the chart titled at twice its size; the grid goes from three columns to two and one, each chart redrawn to its card; `render()` replaces the charts, and an unknown type says so on its card.
