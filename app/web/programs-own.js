"use strict";

/* The two ways a chat's model works in Blender (programs_own.go): in one of the chat's own, which has no window and is held to the
   chat's folder, so there's nothing to approve, or in the one you have open, which asks you first. Under "Work in Blender" in
   Session → Connectors, once that's on. It goes on with one of its own wherever that can be had. Loaded after programs.js, whose
   functions it uses. */

// The chat's own way into a program, as /api/programs has it (null: there's none), and the program a way is for.
const ownWay = (id) => (programs.list || []).find((p) => p.of === id) || null;
const wayOf = (id) => ((programs.list || []).find((p) => p.id === id) || {}).of || id;
// What the switch turns on.
const wayIn = (id) => { const o = ownWay(id); return o && !o.why ? o.id : id; };
// The chat's own way into it, when the chat goes that one.
const inOwnWay = (id) => { const o = ownWay(id); return o && (o.on || !o.server) && chatWorkIn().includes(o.id) ? o : null; };

// What the scripts of a chat that has nothing but a program's tools reach, for the line under them in Session.
const programsReach = () => { const in_ = chatPrograms(); return in_.length && in_.every((p) => p.of) ? "Its scripts reach this chat's folder and nothing else of yours." : "Its scripts can still read, change and delete files here, as you could."; };

// What the switch's note says of it: with it off, what it would do; with it on, what it does.
function ownNote(p, who, on, small) {
  const own = ownWay(p.id), name = esc(p.name);
  if (on && own.why) return `<span class="warn">It can't have a ${name} of its own any more: ${esc(own.why)}.</span>`;
  return (on ? `${who} builds in a ${name} of this chat's own. You find what it made in the chat's folder and under its replies.`
    : `${who} can then build in a ${name} of its own, held to this chat's folder, or in the one you have open.`)
    + (small ? " Small models often get this wrong: look at what it made." : "");
}

// The two ways, to pick from.
function ownWays(p) {
  const own = ownWay(p.id), mine = !!inOwnWay(p.id), name = esc(p.name);
  if (!own) return "";
  const way = (id, on, label, note, off) => `<label class="check own-way${off ? " off" : ""}"><input type="radio" name="own-way-${esc(p.id)}" data-work-way="${esc(id)}"${on ? " checked" : ""}${off && !on ? " disabled" : ""}><span>${label}<small>${note}</small></span></label>`;
  return `<div class="own-ways" role="radiogroup" aria-label="Which ${name}">`
    + way(own.id, mine, "One of its own", own.why ? `Not here: ${esc(own.why)}.` : `Without a window, and held to this chat's folder, so there's nothing to approve. You get the scene (.blend), a 3D model of it to turn here, and pictures.`, !!own.why)
    + way(p.id, !mine, "The one I have open", `The scene you see there. It asks you before it changes anything.`) + "</div>";
}

document.addEventListener("change", (e) => {
  const way = e.target.closest && e.target.closest("[data-work-way]");
  if (way && way.checked) setWorkIn(way.dataset.workWay, true);
});
