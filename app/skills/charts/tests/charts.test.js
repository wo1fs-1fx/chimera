// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.echarts && window.charts && charts.list.length === charts.CHARTS.length, 20000, "ECharts came from jsDelivr and every chart was made");
await T.wait(1200); // the charts' first animation
const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
const S = charts.specs, L = charts.list, P = charts.PALETTE, el = (i) => $$(".chart")[i], at = (t) => S.findIndex((s) => s.type === t);
T.assert(echarts.version === "5.5.1", "ECharts is 5.5.1, not " + echarts.version);
const src = [...document.scripts].filter((s) => s.src).map((s) => s.src), res = performance.getEntriesByType("resource").map((e) => e.name).filter((u) => !u.endsWith("/favicon.ico")); // Chrome asks for that itself
T.assert(src.join() === "https://cdn.jsdelivr.net/npm/echarts@5.5.1/dist/echarts.min.js" && res.every((u) => u === src[0]), "nothing but ECharts 5.5.1 is loaded: " + res.join(", "));
T.assert(L.every(Boolean) && $$(".card").length === S.length && $$(".chart canvas").length >= S.length, "a card and a drawn chart for each of the " + S.length + " specs");

// Dark, with readable words, and the series' colours from the tokens.
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); }, surface = tok("--surface");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(22, 25, 28)" && getComputedStyle($(".card")).backgroundColor === "rgb(29, 33, 37)", "the page is dark");
T.assert(ratio(tok("--text"), surface) >= 7 && ratio(tok("--muted"), surface) >= 4.5 && ratio(tok("--accent"), surface) >= 4.5, "text, muted text and the accent read on a card");
T.assert(P.length === 8 && P.every((c, i) => c === tok("--c" + (i + 1)) && ratio(c, surface) >= 3), "the 8 series colours come from the tokens and stand out from a card");

// Every type made the ECharts option it should.
const ix = Object.fromEntries(["line", "area", "bar", "stacked-bar", "scatter", "donut", "heatmap", "sankey", "radar"].map((t) => [t, at(t)]));
T.assert(Object.values(ix).every((i) => i >= 0), "the page shows line, area, bar, stacked-bar, scatter, donut, heatmap, sankey and radar charts");
const O = (t, spec = S[ix[t]]) => charts.option(spec);
T.assert(O("line").series.every((x, k) => x.type === "line" && !x.areaStyle && x.itemStyle.color === P[k]) && O("area").series[0].areaStyle, "line and area series, coloured in order");
T.assert(O("bar").series[0].type === "bar" && O("stacked-bar").series.every((x) => x.type === "bar" && x.stack === "all") && O("bar").series[0].barMaxWidth === 24, "bars, and stacked bars");
T.assert(O("donut").series[0].radius.join() === "44%,66%" && O("donut", { ...S[ix.donut], type: "pie" }).series[0].radius === "66%", "a donut has a hole, a pie doesn't");
const links = S[ix.sankey].datasets[0].links, nodes = new Set(links.flatMap((l) => [l[0], l[1]]));
T.assert(O("sankey").series[0].data.length === nodes.size && O("sankey").series[0].links.length === links.length, "the sankey's nodes come from its links (" + nodes.size + ")");
const hv = S[ix.heatmap].datasets.flatMap((d) => d.values), hm = O("heatmap");
T.assert(hm.visualMap.min === Math.min(...hv) && hm.visualMap.max === Math.max(...hv) && hm.series[0].data.length === hv.length && hm.yAxis.data.join() === S[ix.heatmap].datasets.map((d) => d.name).join(), "the heatmap's cells and scale");
T.assert(O("radar").radar.indicator.length === S[ix.radar].labels.length && O("radar").radar.indicator.every((x) => x.max === 100), "the radar's spokes");
T.assert(O("scatter").series.every((x) => x.type === "scatter") && O("scatter").xAxis.name === S[ix.scatter].labels[0], "scatter series and the axes' names");

// What's drawn: the area chart is filled under its line, the line chart isn't.
const pixel = async (i, value) => {
  const img = new Image();
  img.src = L[i].getDataURL({ type: "png", pixelRatio: 1, backgroundColor: surface });
  await img.decode();
  const cv = document.createElement("canvas"), x = cv.getContext("2d"), [px, py] = L[i].convertToPixel({ seriesIndex: 0 }, [5, value]);
  cv.width = img.width; cv.height = img.height;
  x.drawImage(img, 0, 0);
  return [...x.getImageData(Math.round(px), Math.round(py), 1, 1).data.slice(0, 3)];
};
const bg = [29, 33, 37], same = (a, b) => a.every((v, k) => Math.abs(v - b[k]) <= 2);
T.assert(!same(await pixel(ix.area, 1500), bg) && same(await pixel(ix.line, 2500), bg), "the area chart is filled under its line, the line chart isn't");

// Tooltips: a point on the line chart, a bar, a scatter point; a donut part, a heatmap cell, a sankey flow and the radar.
const tip = (i) => el(i).querySelector(".tip"), seen = (t) => t && t.checkVisibility({ visibilityProperty: true, opacityProperty: true });
const point = async (i, series, x, y) => {
  el(i).scrollIntoView({ block: "center" });
  await T.frames(2);
  const r = el(i).getBoundingClientRect(), [px, py] = L[i].convertToPixel({ seriesIndex: series }, [x, y]);
  T.move(r.left + px, r.top + py);
  return T.until(() => seen(tip(i)) && tip(i).textContent, 2000, "a tooltip shows on chart " + (i + 1));
};
const lineSpec = S[ix.line].datasets;
let said = await point(ix.line, 0, 2, lineSpec[0].values[2]);
T.assert(said.includes("Mar") && said.includes(charts.fmt(lineSpec[0].values[2], "int")) && said.includes(charts.fmt(lineSpec[1].values[2], "int")), "the line chart's tooltip gives March for both series: " + said);
el(ix.line).querySelector("canvas").dispatchEvent(new MouseEvent("mouseout", { bubbles: true, relatedTarget: document.body }));
await T.until(() => !seen(tip(ix.line)), 2000, "the tooltip goes when the pointer leaves");
said = await point(ix.bar, 0, 3, S[ix.bar].datasets[0].values[3] / 2);
T.assert(said.includes("Thu") && said.includes(String(S[ix.bar].datasets[0].values[3])), "a bar's tooltip: " + said);
said = await point(ix.scatter, 1, 89, 4.5);
T.assert(/Lamps/.test(said) && /89/.test(said) && /4\.5/.test(said), "a scatter point's tooltip: " + said);
const show = async (i, dataIndex, extra = {}) => { L[i].dispatchAction({ type: "showTip", seriesIndex: 0, dataIndex, ...extra }); return T.until(() => seen(tip(i)) && tip(i).textContent, 2000, "a tooltip on chart " + (i + 1)); };
const dv = S[ix.donut].datasets[0].values, share = (k) => Math.round((100 * dv[k]) / dv.reduce((a, b) => a + b, 0));
said = await show(ix.donut, 1);
T.assert(said === `${S[ix.donut].labels[1]}: ${charts.fmt(dv[1], "int")} (${share(1)}%)`, "a donut part's tooltip gives its share: " + said);
said = await show(ix.heatmap, 4 * S[ix.heatmap].labels.length + 2);
T.assert(said === `Fri ${S[ix.heatmap].labels[2]}: ${S[ix.heatmap].datasets[4].values[2]}`, "a heatmap cell's tooltip: " + said);
said = await show(ix.sankey, 0);
const out0 = links.filter((l) => l[0] === links[0][0]).reduce((n, l) => n + l[2], 0);
T.assert(said.includes(links[0][0]) && said.includes(charts.fmt(out0, "int")), "a sankey node's tooltip gives all that flows through it: " + said);
said = await show(ix.radar, 1);
T.assert(said.includes("Pro") && S[ix.radar].labels.every((n) => said.includes(n)), "the radar's tooltip: " + said);

// Legend toggles: a stacked series goes and comes back, keeping every colour; a donut part leaves the whole.
const card = (i) => $$(".card")[i], keyCol = (i, k) => card(i).querySelectorAll(".legend i")[k].style.background;
T.assert(card(ix.line).querySelectorAll(".legend button").length === 2 && card(ix.bar).querySelectorAll(".legend button").length === 0 && card(ix.donut).querySelectorAll(".legend button").length === dv.length, "a legend for several series or parts, none for one series");
const hex = (rgb) => "#" + rgb.match(/\d+/g).map((v) => (+v).toString(16).padStart(2, "0")).join("");
T.assert([0, 1, 2].every((k) => hex(keyCol(ix["stacked-bar"], k)) === P[k]), "the legend's colours are the series' colours");
const sb = ix["stacked-bar"], before = L[sb].getDataURL();
const stores = card(sb).querySelectorAll(".legend button")[1];
stores.scrollIntoView({ block: "center" });
await T.click(stores);
await T.wait(700);
T.assert(stores.getAttribute("aria-pressed") === "false" && L[sb].getOption().legend[0].selected.Stores === false && L[sb].getDataURL() !== before, "a click on Stores hides it, and the chart is drawn without it");
T.assert(L[sb].getOption().series.every((x, k) => x.itemStyle.color === P[k]), "the other series keep their colours");
await T.click(stores);
await T.wait(700);
T.assert(stores.getAttribute("aria-pressed") === "true" && L[sb].getOption().legend[0].selected.Stores === true, "another click brings it back");
const desktop = card(ix.donut).querySelectorAll(".legend button")[1];
desktop.scrollIntoView({ block: "center" });
await T.click(desktop);
said = await show(ix.donut, 0);
T.assert(said.endsWith(`(${Math.round((100 * dv[0]) / (dv[0] + dv[2]))}%)`), "with Desktop hidden, Phone's share is of what's left: " + said);
await T.click(desktop);

// PNG: the button saves the chart, titled, at twice its size, on the card's colour (no file is written here).
const click0 = HTMLAnchorElement.prototype.click;
let got = null;
HTMLAnchorElement.prototype.click = function () { got = { href: this.href, name: this.download }; };
const btn = card(ix.line).querySelector(".png");
btn.scrollIntoView({ block: "center" });
await T.click(btn);
await T.until(() => got, 5000, "PNG made a picture to save");
HTMLAnchorElement.prototype.click = click0;
const img = new Image();
img.src = got.href;
await img.decode();
T.assert(got.name === "visitors-a-month.png" && got.href.startsWith("data:image/png;base64,"), "it's named after the chart: " + got.name);
T.assert(img.width === el(ix.line).clientWidth * 2 && img.height === (el(ix.line).clientHeight + 40) * 2, `twice the chart's size with a title above: ${img.width} × ${img.height}`);
const cv = document.createElement("canvas"), cx = cv.getContext("2d");
cv.width = img.width; cv.height = img.height;
cx.drawImage(img, 0, 0);
const band = cx.getImageData(0, 0, 400, 80).data;
let bright = 0;
for (let k = 0; k < band.length; k += 4) if (band[k] > 180) bright++;
T.assert(same([...cx.getImageData(2, 2, 1, 1).data.slice(0, 3)], bg) && bright > 100, "on the card's colour, with its title written in");
T.assert($$(".png").every((b, i) => b.getAttribute("aria-label") === `Download ${S[i].title} as a PNG`), "each PNG button names its chart");

// The grid: three columns, then two, then one, and every chart redrawn to its card's width.
const cols = () => getComputedStyle($("#grid")).gridTemplateColumns.split(" ").length, fits = () => L.every((c, i) => Math.abs(c.getWidth() - el(i).clientWidth) <= 1);
T.assert(cols() === 3 && fits(), "three columns at 1280 px");
$("main").style.width = "900px";
await T.until(() => cols() === 2 && fits(), 3000, "two columns on a tablet, the charts resized");
$("main").style.width = "400px";
await T.until(() => cols() === 1 && fits(), 3000, "one column on a phone, the charts resized");
const out = $$(".card").map((c, i) => [i, c.scrollWidth - c.clientWidth, [...c.querySelectorAll("*")].filter((e) => e.getBoundingClientRect().right > c.getBoundingClientRect().right + 1).map((e) => e.tagName + "." + e.className).slice(0, 2)]).filter((x) => x[1] > 1);
T.assert(!out.length && $("#grid").scrollWidth <= $("#grid").clientWidth + 1, "nothing sticks out on a phone: " + JSON.stringify(out) + " grid " + $("#grid").scrollWidth + "/" + $("#grid").clientWidth);
$("main").style.width = "";
await T.until(() => cols() === 3 && fits(), 3000, "and back");

// render(): new specs replace the old charts; a type it doesn't know says so on its card and in the console.
const old = L.slice();
charts.render([{ type: "pie", title: "A pie", labels: ["Yes", "No"], datasets: [{ name: "Votes", values: [3, 1] }] }, { type: "bar", title: "One bar", labels: ["Total"], datasets: [{ name: "n", values: [5] }] }]);
T.assert(charts.list.length === 2 && $$(".card").length === 2 && old.every((c) => c.isDisposed()) && charts.list[0].getOption().series[0].type === "pie", "render() swaps the charts and lets the old ones go");
const err0 = console.error;
let logged = 0;
console.error = () => logged++;
charts.render([{ type: "pyramid", title: "Bad", labels: [], datasets: [] }]);
console.error = err0;
T.assert(charts.list[0] === null && /couldn't be drawn: there's no chart type "pyramid"/.test($(".chart").textContent) && logged === 1, "an unknown type is said plainly: " + $(".chart").textContent);
charts.render();
T.assert(charts.list.length === charts.CHARTS.length && charts.list.every(Boolean), "and the page's own charts come back");
T.assert($$(".chart").every((c) => c.getAttribute("role") === "img" && (c.getAttribute("aria-label") || "").length > 20) && $$(".legend").every((g) => g.getAttribute("role") === "group"), "the charts are described for screen readers, the legends grouped");
return `ECharts ${echarts.version}; ${S.length} charts (${Object.keys(ix).join(", ")}, and a pie); area filled, line not; tooltips on 7 kinds; legend hides and shows (stacked, donut); PNG ${img.width}×${img.height}; 3/2/1 columns with resizing; render() and a bad type`;
