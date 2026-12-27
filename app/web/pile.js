"use strict";

// pile.js: the card of a long task that is a pile of equal things (hydra_pile.go; the user's pick from two pictures,
// Dec 27 2026): a light for each of its parts, in the colour of the computer that has it, and a line for each computer,
// with what it's at and how much it has done. So the card stays as short with eighty parts as with twelve. A click on a
// light opens what came back for its part. Loaded before app.js, whose fillTask draws the card with it.

const pileHere = (name, local) => !!local || !!(S && S.device && S.device.name === name);
// The colour of a computer in this chat: this one's own, or its helper's (helperHue).
const pileHue = (name, model, local) => (pileHere(name, local) ? HERE_HUE : helperHue(name, model));
const pileName = (name, model, local) => `<span class="hl-who" style="${hueVars(pileHue(name, model, local))}">${esc(name)}${pileHere(name, local) ? " (here)" : ""}</span>`;
const pileLower = (s) => s.charAt(0).toLowerCase() + s.slice(1);

// pilePhase is what the card says beside its title, "" for what every long task says.
function pilePhase(t) {
  const p = t.pile, steps = t.steps || [], many = p.count === 1 ? p.one : p.many, all = p.done >= p.count;
  switch (t.phase) {
    case "working": return `${fmtNum(p.done || 0)} of ${fmtNum(p.count)} ${many} done`;
    case "combining": return `Writing about all ${fmtNum(p.count)} ${many} together${t.synth_model ? ` on ${deviceLabel(t.synth_device, t.synth_owner)} with ${t.synth_model}` : ""}…`;
    case "done": {
      const devs = new Set(steps.filter((s) => s.device && s.status === "done").map((s) => s.device));
      return `Done: ${all ? "" : `${fmtNum(p.done || 0)} of `}${fmtNum(p.count)} ${many}${steps.length > 1 ? ` in ${steps.length} parts` : ""}${devs.size > 1 ? ` on ${devs.size} computers` : ""}`;
    }
  }
  return "";
}

// pileSays is a light in words: which part, and how it stands.
function pileSays(s) {
  const on = s.device ? ` on ${s.device}` : "";
  if (s.status === "done") return `${s.title}: done${on}`;
  if (s.status === "running") return `${s.title}: being written${on}${s.also ? `, and on ${s.also} too` : ""}`;
  if (s.status === "failed") return `${s.title}: ${s.error === "cancelled" ? "stopped" : "not all of it came"}`;
  return `${s.title}: waiting`;
}

function pileLights(t, key) {
  const led = { running: "ice pulse", done: "ice", failed: "brick" };
  return `<div class="pile-lights">${(t.steps || []).map((s) => {
    const open = openSteps.has(key(s)) && s.output, says = pileSays(s), stopped = s.status === "failed" && s.error === "cancelled";
    const hue = s.device && (s.status === "done" || s.status === "running") ? ` style="${hueVars(pileHue(s.device, s.model, s.local))};--lc:rgb(var(--h))"` : "";
    return `<button type="button" class="pile-light${open ? " on" : ""}" data-step="${esc(key(s))}" title="${esc(says)}" aria-label="${esc(says)}" aria-expanded="${!!open}"${s.output ? "" : " disabled"}><span class="led ${stopped ? "off" : led[s.status] || "off"}"${hue}></span></button>`;
  }).join("")}</div>`;
}

// pileWho is the computers that have had a part, this one first, then in the order they came to it.
function pileWho(steps) {
  const who = new Map();
  const at = (name, model, local) => {
    if (!who.has(name)) who.set(name, { name, model, local, done: 0, tokens: 0, now: null, slow: "" });
    return who.get(name);
  };
  const began = (s) => Date.parse(s.started) || 0;
  for (const s of steps.filter((s) => s.device).sort((a, b) => began(a) - began(b))) {
    const w = at(s.device, s.model, s.local);
    if (s.status === "running") {
      w.now = s;
      if (s.also) Object.assign(at(s.also, s.also_model, false), { now: s, slow: s.device });
    } else if (s.status === "done") {
      w.done++;
      w.tokens += s.tokens || 0;
    }
  }
  return [...who.values()].sort((a, b) => pileHere(b.name, b.local) - pileHere(a.name, a.local));
}

function pileRows(t, live) {
  const back = new Set(((t.pile || {}).back || []).filter((b) => b.open).map((b) => b.step));
  return `<ul class="pile-who">${pileWho(t.steps || []).map((w) => {
    const now = w.now, title = now ? pileLower(now.title) : "";
    const does = !live ? `with ${w.model}` : !now ? "free" : w.slow ? `${title} too, which take${now.things > 1 ? "" : "s"} ${w.slow} long`
      : `${title}, ${back.has(now.id) ? "putting it right" : "writing"}…`;
    const did = live ? `${w.done || "none"} done` : `${plural(w.done, "part")}${w.tokens ? `<span class="tok">, ${fmtNum(w.tokens)} tokens</span>` : ""}`;
    return `<li title="${esc(`${w.name} with ${w.model}`)}">${pileName(w.name, w.model, w.local)}<span>${esc(does)}</span><span class="n">${did}</span></li>`;
  }).join("")}</ul>`;
}

// pileNotes is what the check sent back, and what no computer got done: the newest three.
function pileNotes(t) {
  const said = ((t.pile || {}).back || []).map((b) => `Sent back to ${b.device}: ${b.what}${b.open ? "" : b.mended ? " It's put right." : " It came back no better."}`);
  for (const s of t.steps || []) if (s.status === "failed" && s.error !== "cancelled") said.push(`${s.title}: ${s.error || "not all of it came."}`);
  const more = said.length - 3;
  return [...(more > 0 ? [`${more} more like these before.`] : []), ...said.slice(-3)].map((s) => `<p class="plan-foot">${esc(s)}</p>`).join("");
}

// pileCard is what stands in the card under its summary.
function pileCard(t, key, live) {
  const sub = (s) => `<span class="ssub">${s.device ? pileName(s.device, s.model, s.local) : ""}${esc([s.model ? ` with ${s.model}` : "", s.tokens ? `${fmtNum(s.tokens)} tokens` : "", s.back ? `sent back ${s.back > 1 ? `${s.back} times` : "once"}` : ""].filter(Boolean).join(", "))}</span>`;
  const open = (t.steps || []).filter((s) => openSteps.has(key(s)) && s.output)
    .map((s) => `<div class="pile-part"><b>${esc(s.title)}</b>${sub(s)}<button class="link small" data-step="${esc(key(s))}">Hide</button><div class="sout">${md(s.output)}</div></div>`).join("");
  return pileLights(t, key) + open + pileRows(t, live) + pileNotes(t);
}
