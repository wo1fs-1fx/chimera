"use strict";

// diagrams.js: a ```d2 block of a reply, shown as the diagram it describes (diagram.go draws it). Its text is a click away
// under Text, where Edit changes it as any code; once saved it's drawn again. Loaded before app.js, which draws with it.

const diagramWait = (ms) => new Promise((ok) => setTimeout(ok, ms));
const diagramsDrawn = new Map(); // text and width → the drawing, so a chat drawn again shows it at once

// Draws a block's text. The text stays until the drawing is there, so nothing blinks; one that takes its time says so.
// It's shown as a picture: no script in it runs and it loads nothing, so one written after the chat read the web is
// shown like any other.
async function showDiagram(block) {
  if (block._drawing) return;
  block._drawing = true;
  $(":scope > .dg-told", block)?.remove();
  const text = codeText(block), wide = Math.max(280, Math.floor((block.clientWidth || 900) / 20) * 20), key = wide + "\n" + text;
  let r = diagramsDrawn.get(key), slow = 0;
  if (!r) {
    slow = setTimeout(() => tellDiagram(block, "led ice pulse", "Drawing it…"), 700);
    try {
      for (;;) {
        r = await api("POST", "/api/diagram", { text, wide });
        if (!r.getting || !block.isConnected) break;
        clearTimeout(slow);
        tellDiagram(block, "led ice pulse", r.getting); // D2 is on its way, once
        await diagramWait(900);
      }
    } catch (e) { r = { problem: e.message, again: true }; }
    clearTimeout(slow);
  }
  block._drawing = false;
  if (!block.isConnected || r.getting) return;
  $(":scope > .dg-told", block)?.remove();
  if (!r.svg) { diagramFault(block, r); return; }
  diagramsDrawn.delete(key);
  diagramsDrawn.set(key, r);
  if (diagramsDrawn.size > 40) diagramsDrawn.delete(diagramsDrawn.keys().next().value);
  const box = document.createElement("div");
  box.className = "preview drawn";
  box._svg = r.svg;
  box.innerHTML = `<div class="preview-bar"><span class="grow"></span>
    <button type="button" class="btn small quiet" data-code-act="picture">Save picture</button>
    <button type="button" class="btn small quiet" data-code-act="full">Full screen</button></div>
    <img class="dg" src="${esc(URL.createObjectURL(new Blob([r.svg], { type: "image/svg+xml" })))}" width="${Number(r.w)}" height="${Number(r.h)}" alt="${esc(r.words || "A diagram")}" draggable="false">`;
  const img = $("img", box);
  img.onload = img.onerror = () => URL.revokeObjectURL(img.src); // it has what it needs
  holdPlace(block, () => {
    block.appendChild(box);
    block.classList.add("previewing");
    $$(".code-tab", block).forEach((b) => b.classList.toggle("on", b.dataset.codeAct === "preview"));
  });
}

// Changes how high a block is without moving what's being read: a chat that's at its end stays there, and a block that
// begins above the window keeps its lower edge where it was.
function holdPlace(block, change) {
  const box = block.closest("#messages");
  if (!box) { change(); return; }
  const atEnd = box.scrollHeight - box.scrollTop - box.clientHeight < 120, was = block.getBoundingClientRect();
  change();
  if (atEnd) box.scrollTop = box.scrollHeight;
  else if (was.top < box.getBoundingClientRect().top) box.scrollTop += block.getBoundingClientRect().bottom - was.bottom;
}

// A line under a diagram's text.
function tellDiagram(block, led, words, button = "") {
  let told = $(":scope > .dg-told", block);
  if (!told) { told = document.createElement("div"); told.className = "dg-told"; holdPlace(block, () => block.appendChild(told)); }
  told.innerHTML = `<span class="${led}"></span><span>${esc(words)}</span>${button}`;
  return told;
}
// One that can't be drawn: its text, with why under it.
function diagramFault(block, r) {
  showCode(block);
  const act = r.again ? ["redraw", "Try again"] : ["askdiagram", "Ask it to fix that"];
  tellDiagram(block, "led brick", (r.again ? "" : "This diagram can't be drawn. ") + (r.problem || "Nothing came of it."),
    ` <button type="button" class="btn small" data-code-act="${act[0]}">${act[1]}</button>`)._problem = r.problem || "";
}
// What's wrong goes into the message box, to send as it is or change.
function askDiagram(block) {
  const told = $(":scope > .dg-told", block), p = $("#prompt"), typed = p.value.trim();
  const ask = `The diagram you wrote can't be drawn: ${(told && told._problem) || "nothing came of it."}\n\nWrite the whole diagram again in one \`\`\`d2 code block, every label in double quotes and every box's name one plain word.`;
  p.value = !typed || typed.startsWith(ask) ? typed || ask : `${ask}\n\n${typed}`; // what you had typed goes with it
  p.dispatchEvent(new Event("input", { bubbles: true }));
  p.focus();
}

// Saved as a PNG at twice its size, since that opens anywhere; as the drawing itself where a browser won't make one.
async function saveDiagram(block) {
  const box = $(".preview", block), svg = box && box._svg;
  if (!svg) return;
  const name = codeFileName(block).replace(/\.\w+$/, ""), size = /viewBox="0 0 ([\d.]+) ([\d.]+)"/.exec(svg), w = size ? Number(size[1]) : 1200, h = size ? Number(size[2]) : 800;
  const url = URL.createObjectURL(new Blob([svg.replace("<svg ", `<svg width="${w}" height="${h}" `)], { type: "image/svg+xml" }));
  try {
    const img = new Image();
    img.src = url;
    await img.decode();
    const k = Math.min(2, 8000 / Math.max(w, h)), canvas = document.createElement("canvas");
    canvas.width = Math.round(w * k); canvas.height = Math.round(h * k);
    canvas.getContext("2d").drawImage(img, 0, 0, canvas.width, canvas.height);
    const png = await new Promise((ok) => canvas.toBlob(ok, "image/png"));
    if (!png) throw new Error("no picture");
    downloadText(png, `${name}.png`, "image/png");
  } catch { downloadText(svg, `${name}.svg`, "image/svg+xml"); }
  finally { URL.revokeObjectURL(url); }
}
