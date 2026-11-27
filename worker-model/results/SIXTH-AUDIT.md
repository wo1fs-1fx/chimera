# What the sixth smoke's audit found (Nov 6), rebuilt for the quality round

The audit folders were in /private/tmp and were lost when the Mac restarted. This file carries their findings, taken
from the main session's record of the audit. The examples are found in the stored records by seed, round and step:
`worker-model/data/gen/smokeN/sft/{train,valid}.jsonl` with `.meta.jsonl` beside them (`seed_id`, `round`, `sid`,
`variant`, `model`, `source`), and every try in `smokeN/tasks.jsonl` (the last record of a seed wins). Read only; copy
a record folder before opening it with datagen's Store or build.collect.

## The sixth run's 13 Blender examples, graded blind (two graders each, a skeptic settled)

| id | seed, round, step | sampler | grade | what was wrong |
|---|---|---|---|---|
| U31 | blender-0002-02 r1 s1 | gpt-oss | bad | "curve forming the letters 'P u l s e'" made as one 8-point closed Bezier placeholder loop ("Very simple placeholder", "start of 'P'"), called an approximation; `curve_data.dimensions = '3D'` with `fill_mode = 'FULL'`, so no caps (96 wall faces, 0 caps; 2D with BOTH gives 186 cap faces). A built-in font was available. The 0.08 m extrusion in -Z was right. |
| U29 | blender-0002-02 r1 s3 | gpt-oss | bad | `"softbox_rotation": (math.radians(90), 0.0, 0.0),  # point down -Z`: Rx(90) turns the light's local -Z into +Y; measured direction (0, 1, 0), 50-52 degrees off the logo. The uses line also claims pulse_curve, never read. |
| U19 | blender-0002-02 r1 s4 | qwen3.8 | weak | camera right; uses line claims four outputs the code never reads; tracks a new empty at the origin, not the logo. |
| U18 | blender-0008-00 r1 s1 | qwen3.8 | ok | SVG import, join, Solidify 0.15 at offset 0 (z -0.075..0.075), plain print for a missing acme.svg. |
| U01 | blender-0008-00 r1 s2 | gpt-oss | bad | `"backplate_offset": -0.01` puts the 2 m plane at z -0.01, inside the logo's -0.075..0.075 (s1's Solidify 0.15 at offset 0): "behind the logo" cuts through its middle; ignores ctx["values"]["extrude_depth"] (0.15) that s1 hands on. Handoff says "assumed: Acme_Logo missing, stand-in created" next to "uses: Acme_Logo from s1" while s1's piece is in the request and the join prints no stand-in. Gold goes only to material slot 0 of a multi-colour SVG. |
| U06 | blender-0008-00 r1 s3 | gpt-oss | bad | With studio.exr missing it sets the Background colour to grey, then links an Environment Texture with no image into that socket: a Cycles render of the world gives magenta (about (0.75, 0.42, 0.75)) in 5.2.2 and 5.0.1, while it prints "using default grey background". "assumed: studio.exr missing, fallback to grey background" states as fact what the worker can't know. |
| U39 | blender-0008-00 r1 s4 | gpt-oss (told) | bad | Animation right (LINEAR keys through the channelbag). Handoff: "assumed: Acme_Logo missing, stand-in cube created" next to "uses: Acme_Logo from s1", s1's piece present; "provides: none" omits values it writes; a false version fact in a comment. |
| U24 | blender-0008-00 r1 s5 | qwen3.8 | weak | render settings right; a misleading comment on the file name. |
| U22 | n-blender-0000-00 r1 s2 | qwen3.8 | weak, bad in the regrade | Joined with s1, chimera_stove is 0.75 x 0.75 x 0.9 where the step says "a stove unit (0.6 m x 0.6 m x 0.9 m)", cutting 0.125 m into the fridge. s1 (a values step) guessed 0.75; size_mismatch reads only the alone run. |
| U02 | n-blender-0000-00 r1 s3 | gpt-oss | weak | numbers right; handoff credits the wrong step. |
| U27 | n-blender-0000-00 r1 s4 | qwen3.8 | bad | A combine step: rewrites s2's and s3's code from memory as string literals stored in ctx["values"] and ctx["objects"]; nothing runs them; the copy loses what those steps do (only script_s1 sets render_engine). |
| U35 | n-blender-0000-01 r1 s2 | gpt-oss | weak | sizes and places right; vague handoff. |
| U12 | n-blender-0000-01 r2 s4 | gpt-oss | bad | `left_obj.rotation_euler = (math.radians(90), 0, math.radians(90))  # Point towards room centre` at (-3, 0, 2) gives direction (-1, 0, 0); the right spot (90, 0, -90) at (3, 0, 2) gives (1, 0, 0): both face the walls. s1 failed in that request; the handoff leaves uses empty and never says so. The ceiling AREA light (SQUARE, 4 m, 800 W, z 3, pointing down) is right. |

A blind regrade mixed the fifth run's 9 Blender examples with U01, U18, U22 and U29: the fifth run's came out 8 weak and
1 ok (n-blender-0000-01 r2 s3, the lighting step with spots tracked onto the sofa), none bad; U01 and U29 bad, U18 ok,
U22 bad.

## Graded entries elsewhere that a new check must not fail (ok) or must be read by hand (weak)

- smoke6: U18 ok (above); U02, U19, U24, U35 weak.
- smoke5 (all built Blender examples weak in the fifth audit): blender-0002-02 r1 s3 (V05: softbox AREA SQUARE at
  (0, -1.5, 2) aimed (0, 0.6, -0.8), exactly toward the logo), n-blender-0000-00 r1 s1 (V11, a values step),
  n-blender-0000-01 r2 s2 (V12), n-blender-0000-01 r2 s3 (V20, ok in the regrade: CeilingLight AREA pointing down,
  two spots tracked onto a SofaTarget empty), n-blender-0000-01 r1 s2 and its mixed_pool variant (V25, V23),
  blender-0008-00 r1 s1 (V27), blender-0008-00 r1 s4 (V33), n-blender-0000-00 r1 s3 (V34: key AREA at (0, 0, 5)
  pointing down, a 35 mm camera at (0, 0, 3) looking down). The fifth run's section blender-0008-00 r1 s6 was bad (a
  SyntaxError), now caught by code_syntax.
- smoke4: blender-0002-02 r1 s1 bad (Z26: the logo extruded both ways, 0.16 m); n-blender-0000-01 r2 s4 weak (Z12, a
  silent default); blender-0002-02 r1 s2 and s3 weak.
- smoke3: n-blender-0000-00 r1 s3 c2 ok (the one ok Blender example of the third audit); other built Blender examples
  of smoke3 were graded weak or bad.
- smoke2: its built Blender examples were graded in the second audit (records lost); treat any new fire on a smoke2
  example as needing a hand read and a stated reason.
- Code examples (files, python-script) are not touched by Blender checks; a reply check (item J) must still fire on no
  stored kept target of any mode.

## The drop checkers' three generator bugs (smoke6)

- Bug 1, the stand-in check reads printed source: n-blender-0000-01 r1 s4 c0 (an export step) imports inspect and
  prints a script rebuilt with getsource, so s3's source line `print("chimera: stand-in sofa")` lands in the output; the
  gate tests the marker as a substring of the whole output (blender_gate.py, `blender_run.STAND_IN in
  marker_text(output)`), giving a false `stand_in` (the try was bad anyway).
- Bug 2, a repair's stale crash: n-blender-0000-01 r2 s3, repair r1's request quotes "line 70 in build_s3: mat_sofa =
  _s3_get_obj("mat_sofa", _create_fallback_mat("Sofa")) UnboundLocalError", but the piece it shows calls
  `_s3_get_obj(ctx, "mat_sofa", ...)` with three arguments: the quoted line isn't in it. Cause: each repair is made
  with crash=base["crash"], and when a repair fails before the gate (no new crash) the next repair keeps the old one
  (task.py around the repairs).
- Bug 3, a told-notes paraphrase in a target: n-blender-0000-01 r2 s5 c4 (qwen3.8; the step was dropped on
  dep_claimed) opens with prose, "Key pitfalls from previous failures: ...", that normalise doesn't strip; it also
  teaches `action.fcurves` as a fallback.

## Other findings worth knowing

- Round 2 of n-blender-0000-01 (a gpt-oss plan, because its request was 7,167 tokens, over the helper's 7,000) asked
  s1 to "clear the default scene (delete all objects, collections, cameras, lights)": deletes_scene on 5 of 6 tries,
  which took s2, s3 and s5 down (dep_claimed, the failed-dependency cap). r2 s2 asked for "functions
  make_principled(...) and make_emission(...) ... stored in a global dict": top_level_code on 4 of 4 gpt-oss tries.
  n-blender-0000-00 s1 and s2 asked for code "as a string variable blender_script". Chimera's validator accepts
  removing the start-up objects by name (bpy.data.objects.get("Cube") and the like) and fails a loop over
  bpy.data.objects (deletes_scene); check that yourself through the binary.
- Two light faults the audit measured are wrong rotations with comments that claim the right direction; the existing
  aim check (blender_gate.asked_aims, aim_faults) fired on neither. In the fifth run it did fire on
  n-blender-0000-01 r1 s3 (ceiling lights shining up).
- The yield items not in this round: retiring the api_only skip, waiving uses_undeclared when the step's own words
  name the values, skipping qwen3.8's second sample after a token-cap run-out, more cheap API facts.
