---
name: chimera-vmc
description: Keeps a visual memory of long visual work with Chimera's `chimera vmc` command, so fixes the person accepted in early rounds aren't undone in late ones, whatever a compaction kept. Use it for a Blender model or scene, or a web page, worked on over many rounds of renders or screenshots and the person's feedback (the machine-modeling markup rounds above all), whether you or another model makes the changes. Also use it whenever a project has a renders/vmc or .vmc folder, right after a compaction in such a project, and when the person mentions the visual memory, settled parts, a broken settlement or `chimera vmc`.
---

# Visual memory with Chimera (ChimeraVMC)

Around round 12, after a few compactions, the summary no longer says why the boom is 2.60 m, and a fix puts it
back to 2.90. Chimera keeps the history on disk instead, where no compaction reaches it:

- **The same pictures every round.** Chimera renders the subject from views frozen at the start, never with your cameras or settings.
- **What changed, measured.** Every part against the round before (moved, turned, resized, reshaped, repainted, added, removed), with amounts.
- **What's settled.** A part fixed because the person asked, which they then didn't mark again in the next round: they accepted it. A later round that changes it unasked is caught.

`brief.md` sums it up every round, the same size at round 3 or round 30. Chimera writes everything in the
memory's folder: never edit, move or delete anything in it. Its measurements are facts; the summary of this
conversation isn't.

## The command

`chimera` is the Chimera app's own program: `/Applications/Chimera.app/Contents/MacOS/chimera` on a Mac (or
`chimera` if it's on the PATH). Always run it as `chimera vmc …`: `chimera` alone starts the app. Before its
first use, check this Chimera has the visual memory without running it: `grep -aq 'chimera vmc' "$C" && echo
yes`. An older one doesn't know `vmc` and would start the app instead (opening its window, or quitting an older
one that's running), so if the check says nothing, stop and tell the person. Then `"$C" vmc help` lists the
commands and flags.

The examples use `C=/Applications/Chimera.app/Contents/MacOS/chimera` and `P` for the project's absolute path
(`~/Desktop/TL40`), with the memory in `renders/vmc`: every command takes the project and `--dir renders/vmc`.

## Start it once

**A machine in Blender.** The subject is a copy of the scene saved for the memory, `renders/vmc_state.blend`,
saved again after every fix, always in the same pose: a pose that changes between rounds reads as every arm
part turning. Save it at rest, as the signatures are taken (absolute path: Blender's working folder isn't the
project):

```python
import bpy, mm_rig
with mm_rig.zero_pose():   # or the project's own rest pose; the same every round
    bpy.ops.wm.save_as_mainfile(filepath='/abs/path/TL40/renders/vmc_state.blend', copy=True, compress=True)
```

When every matched photo shows the machine in one pose and the sheets render it so, save it in that pose
instead (then `--markup` works too, see below). Then:

```sh
"$C" vmc init "$P" --subject renders/vmc_state.blend --dir renders/vmc \
  --view three-quarter --view blender-front --view blender-right --view blender-top \
  --view camera=Cam_Match_014@1024x683 --view camera=Cam_Match_031@1024x768 \
  --target Cam_Match_014=ref/014.jpg --target Cam_Match_031=ref/031.jpg \
  --main Cam_Match_014 --blender "/Applications/Blender 3.app"
"$C" vmc brief "$P" --dir renders/vmc --formula claude --tokens 3000
```

- One `--view camera=<camera>@WxH` for each matched photo the person marks up (2 to 4), with the photo's shape and its longest side 1024: `Cam_Match_014`'s `mm_res` holds its photo's size (3000 × 2000 gives `@1024x683`). Chimera copies the camera when the memory starts, so moving it later changes nothing. The four Blender views (`blender-front` is Blender's Front view: the machine's right side in the ISO frame) show what the photos can't.
- `--target <view>=<photo>`: the photo that camera view should look like. Each round gets a score against it (0 to 1).
- `--main`: the view the person marks most. The brief leads with it.
- `--blender`: the Blender the project is built with. The memory records it and renders with it every round.
- The `brief` line sizes the brief's pictures for you (about 1,000 tokens each, three at most). Later snaps keep it.

**Already at round 9?** Start now: round 0 is the model as it is, and nothing is settled yet. Settle by hand
(below) only what the person confirms they accepted in earlier rounds; the revision comments and old reports
say what was fixed, not what was accepted.

**A page.** `"$C" vmc init "$P" --subject site/index.html --dir renders/vmc` (Chimera picks the views: desktop
1,440 × 900, phone 390 × 844, the whole page, its main sections). `--target desktop=ref/design.png` pins a
design. Then the same `brief` line.

## Every round

0. **Read `renders/vmc/brief.md` first**, and the pictures it names (`brief-1.png` and on, in the same folder), before you touch the model: at the start of every round and right after every compaction. BROKEN lines come first: deal with them before anything else.
1. **Read the markup** as usual: `markup_extract.py`, every item numbered, the person's words quoted. For each red stroke on a MODEL panel ("wrong here"), find the part under it with the id render and `idlookup` (a circle's centroid, not its ring); for a green trace on a PHOTO panel (the true outline), the part it outlines; for a note, the part it names. Those are the round's **asked parts**: only the parts the marks are about, not their neighbours, since an asked part loses its settled protection for the round.
2. **Fix in code**, with revision comments. A part on the brief's settled list is off limits unless this round's markup asks for it. If a fix forces a change to one, say so in the report and ask the person.
3. **Check** as usual (`run_all`, `diff_signature`), and that no settled part is among the changed objects unless it was asked for (machine-modeling-snippet.md has the code).
4. **Save the state** (above) and **snap**, before the next sheets are rendered:

```sh
python3 ~/.claude/skills/chimera-vmc/scripts/vmc_markup.py \
  --sheet renders/compare/round05/TL40_round05_compare_A.png \
  --edits renders/compare/round05/TL40_round05_compare_A_edits.png \
  --panel 1B --out renders/markup/round05/vmc_1B.png
"$C" vmc snap "$P" --dir renders/vmc \
  --asked "1B: the boom is too long; 2B: the hoses lie on top of the arm" \
  --asked-parts Boom_Body,Hose_Aux_L,Hose_Aux_R \
  --markup renders/markup/round05/vmc_1B.png --markup-view Cam_Match_014 \
  --note - <<'EOF'
resized Boom_Body: 2.90 to 2.60 m long (1B)
moved Hose_Aux_L and Hose_Aux_R inside the arm (2B)
EOF
```

   - `--asked`: the round's items as the person wrote them, short, with their panels. It's the request each fix's settlement keeps.
   - `--asked-parts`: the asked parts from step 1, exact object names, separated by commas.
   - `--markup`: what the person drew on the main view's MODEL panel, put back in that render's pixels by `vmc_markup.py` (run it from the project folder). Never the `_edits.png` itself: the sheet's red labels and its other panels would land on other parts. Give it only when the state is saved in the pose that panel was rendered in; with a state at rest, leave it out (`--asked-parts` carries what the strokes named). Leave it out too when `vmc_markup.py` says nothing was drawn on that panel.
   - `--note -`: what you changed, one line each, with the object's exact name and a plain verb (moved, turned, resized, reshaped, repainted, added, removed). Chimera checks each line against what it measured.
   - A snap runs Blender: about half a minute for a machine with six views. Run one at a time and wait for it.

5. **The exit code.**
   - **0**: go on. Read what it prints: every measured change, "(asked)" or not. A change you didn't mean is a mistake: fix it before the sheets go out.
   - **3**: a settled part changed without being asked (or something now fills a space kept empty). The BROKEN lines (on stderr, and first in the brief) say what changed, where it was settled and where it is now, the round it settled in and the person's words then. The round doesn't go out. Put it back: undo that change, rebuild, save the state, and snap again with no `--asked`, `--asked-parts` or `--markup` (putting it back isn't a new request); exit 0 means it holds again. Or, when the fix truly needs that change, ask the person, showing the part's card (`brief-3.png`). If they agree: `"$C" vmc unsettle "$P" <Part> --dir renders/vmc`, then `"$C" vmc settle "$P" <Part> --dir renders/vmc --why "<their words>"`, then `"$C" vmc snap "$P" --dir renders/vmc --force`.
   - **1**: something went wrong (Blender, a missing file). Read stderr and fix that; don't guess.
6. **Render the next sheets and send the round** as usual, with one more line in the report from what the snap printed, like "Visual memory: round 6, 2 fixes measured, nothing settled broke."

**A page** goes the same way: read the brief, change the page, snap with the person's words as `--asked` and your
`--note -`, and stop on exit 3. If the person draws on one of Chimera's own pictures (a round's
`renders/vmc/rounds/0006/views/desktop.clay.png`), give it as `--markup <their picture> --markup-view desktop`.

## Reading the brief

```
[Chimera VMC: round 12 of renders/vmc_state.blend. Visual memory, kept by Chimera from fixed renders, not by you.]
BROKEN: Bucket turned 180° about Z in round 12 (settled at Z angle 0°; now Z angle 180°). It was settled in round 6 ("the teeth face the wrong way").
  Round 12 wasn't asked to change it. Put it back, or ask the person.
Settled (fixed on request and accepted since; don't change unless asked):
  Boom_Body      round 4   "the boom is too long"           holds
  Bucket         round 6   "the teeth face the wrong way"   BROKEN
Round 12 was asked: "make the cab windows shorter". What changed, measured:
  Cab_Window_L resized: Z size 0.62 to 0.50 m (asked)
  Bucket turned 180° about Z (not asked; settled in round 6)
```

- **BROKEN**: a settled part changed without being asked. Stop and put it back, or ask. The brackets say where it was settled and where it is now, in what changed ("settled at z 1.575 to 1.625 m; now z 1.125 to 1.175 m"): put it back to the settled numbers. The person's words quoted next describe what was wrong before the fix, not where it settled. `BROKEN?` is a change to a settled part beside the one asked about: put it back unless the asked change needed it. A part changed with the asked one (touching it, or its pair changed by the same amounts to match, like the rear rail lowered as far as the asked front rail) isn't a break: the changes say "with the asked Handrail_Front".
- **BACK AND FORTH**: the cube grid (cubes a sixteenth of the model's longest side, fixed at round 0 and measured every round) saw a region of the model go back to how an earlier round had it, after another round changed it the other way. The line names both versions and the requests that made them (the item of the person's list that asked it). Don't flip it again: decide which version the person wants (ask when the two requests disagree), and say which in your note. A region that went back with a part the round asked about, or with a part changed with it, isn't warned about: it's "Back and forth, as asked" among the changes.
- **In the cube grid, N places changed**: where the model's volume changed, in metres, with the parts there. **Still since round N** and **Busiest**: the blocks that haven't changed for a while, and the one that changed most.
- **Settled**: a line a part: its name, the round it settled in, the person's words then, and whether it holds. Settled means the person asked for that fix and didn't mark it again in the next round. Don't change a settled part unless the person asks about that part. A line with a number is a value settled by hand (a spec dimension, within its tolerance).
- **What changed, measured**: Chimera's measurement, not anyone's memory. "(asked)" was asked for; anything else wasn't.
- **Said but not done**: lines of your note that didn't happen. **Open**: asked about and not changed yet. **Rounds so far**: a line a round.
- **Pictures**: `brief-1.png` the target photo (or the round compared with), `brief-2.png` now, each changed area boxed in red with its part's name and a broken part traced in magenta, `brief-3.png` a broken part as settled and now. The words are exact; the pictures show where. When the brief says nothing changed, nothing changed.
- `settled.json` in the same folder is the list as data: `settled` (part, since, request, state: holds or broken) and `candidates` (this round's fixes, which settle if the person's next markup doesn't mark them again).

## When the person says it's right, or wrong

- "The cab is right now": `"$C" vmc settle "$P" Cab --dir renders/vmc --why "the cab is right now"` (as it is now).
- A number: `"$C" vmc settle "$P" Track_L --dir renders/vmc --key dims.x --want 1.47 --tol 0.015 --why "A: track length on ground 1470"`. Keys: `dims.x|y|z`, `box.min.x` to `box.max.z`, `loc.x|y|z`, `angle.x|y|z` (degrees); lengths in metres (pixels for a page).
- "The boom can change again": `"$C" vmc unsettle "$P" Boom_Body --dir renders/vmc`. Marking a settled part in a markup frees it for that round anyway.
- "Keep the gap between the forks clear": `"$C" vmc keep-empty "$P" --name "between the forks" --between Fork_L,Fork_R --dir renders/vmc --why "the forks need their gap"` (or `--box x0,y0,z0,x1,y1,z1` in metres instead of `--between`). It's refused when something fills that space now. A later round that fills it is a break (exit 3); `"$C" vmc unsettle "$P" "empty:between the forks" --dir renders/vmc` frees it.
- Only what the person says. Never settle or unsettle something to make a snap pass.

## For the person

`"$C" vmc show "$P" --dir renders/vmc --compare 4 12 --out renders/compare/round12/vmc_r04_r12.png` puts two
rounds side by side (`--round 12` instead: one round's views). `"$C" vmc show "$P" --dir renders/vmc --heat` prints
the cube grid as maps, a height at a time, each cube with how many rounds changed it (`--grid`: how full each cube
is). `ledger.md` in the memory's folder is the whole history, a section a round.

## When another model does the work

The snap and the settled list don't care who changed the model. Give the other model the brief: for one that
doesn't see pictures, `"$C" vmc brief "$P" --dir renders/vmc --formula words` (the words carry everything); for
a Qwen-style model, `--formula qwen --tokens 1500`. That size is kept for later snaps, so set it back with
`--formula claude --tokens 3000` before you read the brief yourself again.
