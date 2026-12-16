# ChimeraVMC perception study (Dec 14-15 2026)

**Audited, and final (Dec 15 2026).** A second Claude worker checked this study from its saved answers, pictures, renders and harness, without calling any model. It recomputed every table independently, and they matched `score.py` exactly. All 681 answers are valid JSON with exact part names from the list, so there were no parse failures and no loose or strict name matching to worry about. The images are what the report says: C is B plus the red boxes and nothing else, and A's pictures are B's panels exactly. The part names sit on the right geometry. What the audit changed, most important first:

1. **The side-by-side pictures aren't on the Qwens' token grid.** The Qwens take one token per 32 × 32 pixels, rounding each side to whole tokens; the prompt counts fit this exactly. The 2,064 × 688 picture is resized to 2,048 × 704 (1,408 tokens), and the AFTER panel then starts at 32.25 tokens, a quarter of a token off the grid that BEFORE starts on. So two identical panels reach the model as different tokens over nearly all of the machine. Two separate identical 1,024 × 640 pictures reach it as identical tokens. The side-by-side layout's false alarms (15 of 15) may come from this and not from the layout itself: this study can't tell the two apart.
2. **The tested sizes aren't the sizes Chimera would send.** Each side-by-side panel here was 1,024 px wide. Suppose the brief's pictures reach a model the way Chimera sends any picture now (`engineCopy` and `shrink` in app/describe.go: at most 1,024 px on the longest side). Then the same picture arrives as 1,024 × 352 (352 tokens), each panel with a quarter of the pixels tested. The layout results hold for the size tested, not for a 1,024 px composite. Two separate 1,024 × 640 pictures would arrive as tested.
3. **Two of the six unchanged pairs are the same pictures.** An unchanged pair is the unchanged machine rendered again, so the excavator's three-quarter n01 and n03 are one pair asked twice (its side view wasn't asked at all). False alarms are now counted on the 5 distinct pairs, 15 for the three models, with the count as asked in brackets. No conclusion changes, but every false-alarm figure did. For example, gemma4 with boxes and words invented a change in 4 of 5, not 5 of 6, and the pooled D figure is 6 of 15, not 7 of 18.
4. **"Mirrored" can't be told from "turned" in a picture.** Every mirrored part here is symmetric left to right about its own centre, so mirroring it front to back gives exactly the shape a 180-degree turn about the vertical axis gives. The forwarder's mirrored cab shows only one window pillar sliding along its side. Both ways are now counted ("turn ok"): from pictures, mirrors were read right 9 of 48 times, not 5. Nothing else moved by more than 2.
5. **Corrected claims:**
   - gemma4 does not give a side-by-side panel half the detail. On these pictures it spends about one token per 2,400 pixels (about 274 tokens for 1,024 × 640 and about 600 for the side-by-side picture), so each panel gets as much detail as a picture of its own.
   - gemma4, not Qwen4, was the fastest with pictures (1.3 s against 2.0 s).
   - Red boxes tie two separate pictures on naming the part for qwen3.8 (18 of 27 each). They are the best picture layout for two of the three models, not all three, and their lead over the parts pass is within noise.
   - The parts pass doesn't read small changes better in general. Its lead at 1,000-3,000 pixels comes from that band's five removals; under 1,000 pixels the boxes named the part 9 of 9 and the parts pass 3 of 9.
   - qwen3.8's filmstrip "cab removed at 128 px" found the round, but it named the Exhaust.
   - "A turn was taken for a mirror 29 times" should read "a mirror was taken for a move 29 times".
   - Noise between two cells of one model is about 25 points, not 15.
6. **Added:** which differences are more than noise; what the camera hides; why some kinds are ill-posed; and recommendations rewritten for what was actually shown. What the camera hides: only 9 pixels of the Lift_Ram show in the loader's side view (it's behind the front wheel), so calling the removed Tilt_Ram "Lift_Ram" is a naming miss, not a seeing one; and the raised boom leaves the frame.

`score.py` now also prints the distinct false alarms, the "turn ok" columns and the pooled table. The tables as first scored are kept beside the new ones (`results/tables.before-audit.md`, `summary.before-audit.json`).

Can the Studio's local vision models read the kinds of pictures a visual memory would give them? This is the first study of section 10 in `docs/vmc-plan.md`. It ran straight to Ollama 0.40.21 (not through the app) from 23:39 to 00:09, with the harness in this folder. Every number below comes from `score.py` and `details.py` on the saved answers.

## The short answer

- **A plain measured line is read right.** Given only Chimera's measured line ("Cab moved 0.30 m back."), all three models named the part and the kind every time (81 of 81) and never invented a change (0 of 15). The line gives the answer in the question's own words (the part's listed name, the kind's own verb). So this shows that a model passes a plain, correct line on faithfully, not that it understands a whole brief: a brief of many lines wasn't tested. From pictures alone the best any model did was 48% both right (qwen4-uncensored:q8 with red boxes). gemma4:12b never passed 22%.
- **Unchanged machines drew invented changes in every one-picture layout.** When BEFORE and AFTER were identical in one picture, a change was claimed for 15 of 15 distinct unchanged pairs side by side (B). With red boxes and "no red box means no pixel changed" (C) it was 13 of 15, and in the parts pass (BP) 15 of 15. As two separate pictures (A) it was 1 of 15. But the layout isn't the only difference (audit, item 1): inside one picture the two panels reach the model as different tokens. And Chimera knows when nothing changed from its own pixel difference, so a brief never needs to show a model a picture of nothing changed.
- **Pictures can override the words.** With the red-box picture and the measured line together (D), gemma4 invented a change in 4 of 5 unchanged pairs and Qwen4 in 2 of 5, although the line said "No part changed." (qwen3.8: 0 of 5). On changed pairs, 3 of 81 answers went against the words, each as "moved".
- **Of the picture layouts, red boxes name the part best:** right part 50 of 81 (62%), against 28 of 81 side by side without them and 31 of 81 as two pictures. Both differences are beyond noise. The parts pass (38 of 81) is not clearly behind. Per model the boxes helped Qwen4 and gemma4 most, while for qwen3.8 they tied two separate pictures (18 of 27 each). The parts pass with its legend reads paint (13 of 15 repaints) and removals (17 of 18 read as removals, 12 of 18 with the right part). Its legend also names parts that the clay pictures leave the model to guess.
- **Filmstrips barely read.** Right round: 96 px tiles 5 of 30, 128 px tiles 11 of 30 (all models together, all of them the Qwens'). gemma4 answered "R2" to 23 of 24 strips. Strips with no change drew an invented one 9 times in 12.

## Results

27 changed pairs (moved 6, turned 5, resized 6, removed 6, mirrored 4) and 6 unchanged pairs (5 distinct), the same pairs in every cell. "Both" means the right part and the right kind together. False alarms are on the 5 distinct unchanged pairs. Seconds are Ollama's own time for the call without loading; prompt tokens are its `prompt_eval_count`.

| model | presentation | right part | right kind | both | false alarms (of 5) | median s | median prompt tokens |
|---|---|---|---|---|---|---|---|
| qwen3.8:27b | A two pictures | 18 (67%) | 12 (44%) | 9 (33%) | 0 | 4.6 | 1,505 |
| qwen3.8:27b | B side by side | 12 (44%) | 11 (41%) | 8 (30%) | 5 | 5.4 | 1,632 |
| qwen3.8:27b | C + red boxes | 18 (67%) | 14 (52%) | 11 (41%) | 3 | 5.2 | 1,658 |
| qwen3.8:27b | D + boxes + words | 26 (96%) | 26 (96%) | 26 (96%) | 0 | 5.5 | 1,675 |
| qwen3.8:27b | E words alone | 27 (100%) | 27 (100%) | 27 (100%) | 0 | 0.8 | 216 |
| qwen3.8:27b | BP parts pass + legend | 15 (56%) | 16 (59%) | 11 (41%) | 5 | 6.1 | 1,893 |
| gemma4:12b | A | 2 (7%) | 1 (4%) | 0 | 0 | 1.3 | 775 |
| gemma4:12b | B | 5 (19%) | 7 (26%) | 2 (7%) | 5 | 1.3 | 830 |
| gemma4:12b | C | 12 (44%) | 11 (41%) | 4 (15%) | 5 | 1.3 | 856 |
| gemma4:12b | D | 26 (96%) | 25 (93%) | 25 (93%) | 4 | 1.3 | 872 |
| gemma4:12b | E | 27 (100%) | 27 (100%) | 27 (100%) | 0 | 0.5 | 219 |
| gemma4:12b | BP | 9 (33%) | 10 (37%) | 6 (22%) | 5 | 1.5 | 1,003 |
| qwen4-uncensored:q8 | A | 11 (41%) | 14 (52%) | 5 (19%) | 1 | 1.8 | 1,516 |
| qwen4-uncensored:q8 | B | 11 (41%) | 11 (41%) | 5 (19%) | 5 | 2.0 | 1,643 |
| qwen4-uncensored:q8 | C | 20 (74%) | 15 (56%) | 13 (48%) | 5 | 2.1 | 1,669 |
| qwen4-uncensored:q8 | D | 27 (100%) | 27 (100%) | 27 (100%) | 2 | 2.0 | 1,686 |
| qwen4-uncensored:q8 | E | 27 (100%) | 27 (100%) | 27 (100%) | 0 | 0.5 | 227 |
| qwen4-uncensored:q8 | BP | 14 (52%) | 13 (48%) | 8 (30%) | 5 | 2.4 | 1,904 |

As asked (6 unchanged pairs, the excavator's twice) the false alarms were: qwen3.8 0, 6, 4, 0, 0, 6; gemma4 0, 6, 6, 5, 0, 6; Qwen4 1, 6, 6, 2, 0, 6 (A, B, C, D, E, BP). Counting "turned" as right for a mirror moves qwen3.8's A to 13 kinds and 10 both, its B to 12 kinds, gemma4's BP to 11 kinds and Qwen4's A to 15 kinds. Nothing else changes.

All three models together (81 changed answers and 15 distinct unchanged a presentation):

| presentation | right part | right kind | right kind, turn ok | both | saw a change | false alarms (as asked) |
|---|---|---|---|---|---|---|
| A two pictures | 31 (38%) | 27 (33%) | 29 (36%) | 14 (17%) | 58 (72%) | 1 of 15 (1 of 18) |
| B side by side | 28 (35%) | 29 (36%) | 30 (37%) | 15 (19%) | 81 (100%) | 15 of 15 (18 of 18) |
| C + red boxes | 50 (62%) | 40 (49%) | 40 (49%) | 28 (35%) | 81 (100%) | 13 of 15 (16 of 18) |
| D + boxes + words | 79 (98%) | 78 (96%) | 78 (96%) | 78 (96%) | 81 (100%) | 6 of 15 (7 of 18) |
| E words alone | 81 (100%) | 81 (100%) | 81 (100%) | 81 (100%) | 81 (100%) | 0 of 15 (0 of 18) |
| BP parts pass | 38 (47%) | 39 (48%) | 40 (49%) | 25 (31%) | 81 (100%) | 15 of 15 (18 of 18) |

A's low false alarms come with misses: as two separate pictures, 23 of 81 real changes were called "nothing changed" (gemma4 19 of 27, Qwen4 3, qwen3.8 1). gemma4 called even the forwarder's cab grown 25% (22,133 pixels changed) unchanged.

**Which differences are more than noise.** Every cell holds the same pairs, so two presentations are compared by the answers only one of them got right (an exact sign test). Pooled over the three models (81 answers):

- Right part, C against B: 24 against 2 (p < 0.001). C against A: 25 against 6 (p = 0.001). Pair by pair, C was better on 14 pairs and worse on 2 against B, and better on 14 and worse on 4 against A (p = 0.004 and 0.03).
- Right part, C against BP: 25 against 13 (p = 0.07; pair by pair 13 against 7, p = 0.26): not established.
- Both right, C against B: 16 against 3 (p = 0.004). C against A: 19 against 5 (p = 0.007). C against BP: 16 against 13 (p = 0.7).
- A against B, two pictures against one: right part 11 against 8, both 8 against 9. No difference.

Per model the boxes' gain on the part is clear for Qwen4 (C against A: 11 against 2, p = 0.02; against B: 10 against 1, p = 0.01) and gemma4 (10 against 0 and 7 against 0). It is not clear for qwen3.8 (against A: 4 against 4; against B: 7 against 1, p = 0.07). With 27 pairs in a cell, a difference between two of one model's cells needs about 25 points to mean much. Pooled cells need about 15 points, and they aren't 81 independent answers, since each pair is answered by three models.

Chance on the part is about 7% (14 or 15 names), on the kind 17%.

**Repaints** (parts pass only, 5 pairs): qwen3.8 5 of 5, Qwen4 5 of 5, gemma4 3 of 5. gemma4 took the engine hood's new colour for the loader tower removed; in the shaded render the hood's magenta and the tower's purple are close. It also took the counterweight's new colour for the counterweight removed.

**Kinds, from pictures only** (A, B, C and BP, all models):

- moved: 35 of 72 right
- resized: 38 of 72
- removed: 43 of 72 (17 of 18 in BP)
- turned: 14 of 60
- mirrored: 5 of 48, or 9 of 48 if "turned" counts

A turn was answered "moved" 23 times in 60, and a mirror "moved" 29 times in 48. Three things make these kinds hard to read in this design, beyond the models:

- A mirror of these parts is the same shape as a 180-degree turn about the vertical axis.
- Every turn and mirror is about the part's own box centre, so the part also leaves its joints: the bucket turned 90 degrees comes off the stick's pin, which reads as a move.
- Two of the turned parts are plain slabs. The loader tower turned 90 degrees about the vertical axis is the same shape as the tower stretched one way and squeezed the other, and it sits behind the lift arm and tilt ram. The nearly square log bunk turned 45 degrees reads as resized; qwen3.8 said so three times.

**Size** didn't decide much, and the size bands mix kinds. Right part from plain pictures (A and B, all models), by how many clay pixels changed:

| clay pixels changed | right part (A and B) |
|---|---|
| over 10,000 | 12 of 36 |
| 3,000 to 10,000 | 29 of 54 |
| 1,000 to 3,000 | 11 of 54 |
| under 1,000 | 7 of 18 |

With red boxes the biggest changes were named best (12 of 18), and the smallest every time (9 of 9). A third of the biggest band is mirrors, so "both right" there says little about size.

When a big part moves without a box, its neighbour can get the blame. The excavator's boom raised 0.6 m was "Stick" in A for all three models and in B for two of them. Its top also leaves the frame in AFTER, the only change in the study that does. With the red box, two of the three named the boom.

The parts pass read the 1,000-3,000-pixel band best (13 of 27 both right, against 6 of 27 with boxes). But five of that band's nine pairs are removals, which the parts pass reads well. Under 1,000 pixels it named the part 3 of 9, against the boxes' 9 of 9. By the part's share of the machine's pixels (under 5%), the parts pass and the boxes are level: both right 17 of 45 against 14 of 45, right part 23 against 22.

**Naming, not seeing.** In the clay pictures the model gets only a list of names, with no key to which grey shape carries which name, so "right part" measures naming as well as seeing. The removed Tilt_Ram (the loader's upper ram) was called "Lift_Ram removed" in 7 of the 9 clay answers (A, B and C), and never "Tilt_Ram". In that side view only 9 pixels of the Lift_Ram show (it's behind the front wheel), so the models saw a ram go and named the one they expected. The parts pass's legend fixed it for qwen3.8 and gemma4, and the words fixed it for all three. Joint against Front_Frame went the same way, and when the boom moved or flipped the answers often named the stick or the rams beside it.

**Views.** The orthographic side view read better than the three-quarter view (pictures only, all models: 58 of 180 both right against 24 of 144). Each view had its own changes, though, so this is a hint only.

**Filmstrips.** Right round, of 5 strips with a change per configuration; then the configuration's unchanged strip:

| model | 8 x 96 px | 8 x 128 px | 12 x 96 px | 12 x 128 px | unchanged strips called changed | right part |
|---|---|---|---|---|---|---|
| qwen3.8:27b | 1 | 2 | 0 | 2 | 1 of 4 | 4 of 20 |
| gemma4:12b | 0 | 0 | 0 | 0 | 4 of 4 | 5 of 20 |
| qwen4-uncensored:q8 | 2 | 4 | 2 | 3 | 4 of 4 | 7 of 20 |

qwen3.8 said nothing changed on 14 of the 20 strips with a change. It found the wheel loader's bucket turned 90 degrees at three of the four sizes (one off by one). It also found the round of the wheel loader's cab removal at both 128 px sizes, but named the Exhaust.

Qwen4 found the round 11 times (4 more off by one), but mostly named a small part it guessed (Beacon, Exhaust). No model found the excavator's counterweight removed in the side view. Four of gemma4's 5 right parts are its frequent guess "Bucket" landing on the bucket strips.

A strip costs 270 to 420 prompt tokens. A Qwen takes 32 × 32 pixels a token, so a 96 × 60 tile is about 3 × 2 tokens and a 128 × 80 tile about 4 × 2.5. gemma4 gave the 96 px and 128 px strips the same number of tokens (a floor for small pictures), so bigger tiles gave it nothing. The 8- and 12-tile strips read about the same.

**Tokens.** The Qwens take a token per 32 × 32 pixels, each side rounded to whole tokens (the prompt counts fit round(w/32) × round(h/32) exactly). So:

- a 1,024 × 640 picture is 640 tokens;
- the 2,064 × 688 side-by-side picture is 64 × 22 = 1,408 tokens (resized to 2,048 × 704);
- the parts picture is 1,664 tokens (1,600 with the forwarder's shorter legend).

gemma4 takes about a token per 2,400 pixels on these pictures (about 274 tokens for 1,024 × 640, about 600 for the side-by-side picture). So it sees every picture at about two-thirds of the Qwens' resolution in each direction, and a side-by-side panel gets as much detail as a picture of its own.

**Speed.** gemma4:12b answered a picture pair in about 1.3 s, qwen4-uncensored:q8 in about 2.0 s and qwen3.8:27b in about 5.4 s (medians over the picture presentations). The Qwen4 q8 is Qwen4 35B-A3B; Ollama counts it as 56.8B with its n-gram table.

**Reproducibility.** The same five tasks were asked again (B, the first five pairs). gemma4 gave the same answers 5 of 5 times and Qwen4 5 of 5; qwen3.8:27b gave 3 of 5. Ollama's MLX runner isn't deterministic at temperature 0: one repeat changed its part, one its kind, and the second turned a part-only answer into a both-right one. So qwen3.8's cells can move by a few pairs between runs; the other two models' don't. The renders are deterministic: every pass of every machine rendered twice came out identical (0 levels of difference).

## What surprised me

1. An unchanged machine side by side drew an invented change nearly every time, from every model, even when Chimera's boxes said nothing changed. The same two renders as separate pictures almost never did. *Audit:* inside one picture the two panels are not the same to the model (a quarter-token off the Qwens' grid after the resize, see the top), while two separate identical pictures are identical to the last token. Which of the two explains the false alarms is open.
2. The pictures beat the words: with "No part changed." in the prompt, gemma4 still found a resized wheel or a moved bucket in 4 of 5 unchanged pairs.
3. Without boxes, bigger changes weren't easier: the boom raised 0.6 m (43,000 pixels changed) was blamed on the stick. With boxes, the biggest changes were named best.
4. Colour changes and disappearances are easy (repaints 13 of 15; in the parts pass 17 of 18 removals read as removals). Turns and mirrors are almost never read as such (14 of 60, and 5 of 48 or 9 of 48), and are read as moves instead. For mirrors that's partly the design: a mirror of these parts is a 180-degree turn.
5. gemma4:12b given two separate pictures saw a change in only 8 of 27 changed pairs. It can't read a filmstrip at all (always "R2").
6. qwen4-uncensored:q8 answered with pictures in about 2 s, against qwen3.8:27b's 5 s; gemma4 was faster still (1.3 s) and much worse.
7. The ids pass alone misjudges what the camera shows, both ways. The forwarder's front-left stake removed changed 1,873 ids pixels in the side view but only 7 clay pixels, because its twin stands exactly behind it. Its cab mirrored changed 0 ids pixels but 1,647 clay pixels, because the window pillar moved.

## Recommendations for the brief (rewritten by the audit)

1. **Words first, always.** Put every change in words, one change a line:
   - the part's exact name from the parts list;
   - the kind, as one plain verb (moved, turned, resized, removed, mirrored, repainted);
   - the amount, and the direction or axis ("0.30 m back", "90 degrees about the vertical axis (Z)", "25% bigger").

   Given a correct line, every model passed it on correctly (81 of 81, about 220 tokens and under a second). Say turns and mirrors in words especially: from pictures they were read as moves. The words also carry the names, which was the commonest miss from pictures (Tilt_Ram against Lift_Ram, Boom against Stick). How a model reads a full brief of many lines, settled lists and history wasn't tested: the A/B study is where that shows.
2. **When nothing changed, say so in words and send no change picture** ("No part changed since round 11."). Chimera knows this from its own pixel difference. Pictures of an unchanged machine drew invented changes in every one-picture layout, and even overrode "No part changed." in words (gemma4 4 of 5, Qwen4 2 of 5).
3. **gemma4-class models (12B): words alone, no pictures.** From pictures gemma4 named part and kind at most 22% of the time. As two separate pictures it missed 19 of 27 changes, and its pictures overrode the words. Leaving pictures out saves about 600 tokens a picture.
4. **qwen3.8:27b and the Qwen4 q8: the words, and pictures only for what words can't say.** For reading what changed, pictures added nothing to the words (D 96-100% against E 100%), and they cost about 1,400 tokens a side-by-side picture. When a picture is sent:
   - **Draw Chimera's red boxes on the changed panel**, from the clay pass's pixel difference. This is the one layout finding the data supports: boxes named the part better than plain pictures, one picture or two, beyond noise, and much more so for Qwen4 than for qwen3.8.
   - **One picture or two isn't decided by this study.** Without boxes, one picture and two named parts equally (A against B). The false-alarm gap between them is confounded by the token grid (audit, item 1), and the side-by-side picture was tested at twice the width Chimera would send (item 2).
   - **For the build, until the next run:** don't send a composite that Chimera's own picture path then shrinks or resamples. Either send the two panels as two separate 1,024 × 640 pictures with the boxes on the second (each arrives as tested; 1,280 Qwen tokens), or compose one picture on the 32-pixel grid at the size the model will receive. On the grid means each panel's width and the gap are multiples of 32, and so are the bar and the whole height: for example, 1,024 + 32 + 1,024 = 2,080 wide (65 tokens), a 64 px label bar and 704 high (22 tokens), sent without the 1,024 px cap. Two 480 px panels with a 64 px gap would fit in 1,024 px, but that size wasn't tested.
   - The plan's "target | now" puts a photo beside a render, so its two halves are never identical, and the boxes are what say what changed.
   - Use the parts pass with its legend when paint is the question (repaints 13 of 15) or when the parts need naming (its legend got the Tilt_Ram right where the clay pictures didn't). Not for small parts as such: under 1,000 changed pixels the boxes named the part 9 of 9, the parts pass 3 of 9.
   - Untested, but aimed at the commonest miss: put the part's name (from the ids pass) beside its box.
5. **The filmstrip is for the person.** Tiles of 96 px don't read (5 of 30 right rounds), and 128 px barely does, only for the Qwens (11 of 30; Qwen4 7 of 10, often with the wrong part). Unchanged strips drew invented changes 9 times in 12. For a model, give a line a round in the words ("R7: Counterweight removed, not asked"). The pictures task's fallback of 160 px tiles isn't shown to read either. Before giving a strip to a model, test 256 px tiles in a grid (12 tiles as 4 × 3 in 1,024 px is about 480 Qwen tokens). For gemma4, bigger tiles add no tokens at all.
6. **For the build:**
   - Decide what changed, and where to draw boxes, from the clay pass's pixel difference. Use the ids pass to name parts. The ids pass misjudged visibility both ways (the hidden stake, the mirrored cab).
   - On flat clay, a moved part's difference is its leading and trailing edges: the cab moved back got two boxes on its edges, and two of three models then said "resized". Boxes still helped moves overall (moved read as moved 11 of 18 with boxes, 7 of 18 without), so this is a note, not a rule.
   - The rig's camera stays fixed, so a part moved far enough leaves the frame (the boom). The brief should say so in words, as the plan intends.
   - Prefer orthographic views where there's a choice (a hint only).

## How it was made

**Subjects.** Three machines were built with `tests/blender-machines/kit.py` in background Blender 5.2.2 (`/Applications/Blender 3.app`):

- the kit's worked example, unchanged: a forestry forwarder, 14 parts;
- an excavator (14 parts) and a wheel loader (15 parts), built here to their spec sheets in `spec.py` (`machines.py` has the builds).

The kit keeps one record per `k.<call>`. `vmc_scene.py` joins each record's objects into one object with a plain name (Boom, Bucket, Cab, Crane_Ram, Stake_Rear_Left and so on), puts its origin at its box's centre, and saves the machine as a `.blend`. The audit checked every name against its part's place in `facts.json`.

**The rig.** Two views per machine, 1,024 × 640, framed on the unchanged machine and then frozen:

- `threequarter`: perspective, 50 mm, from the front left (36 degrees round from the front, 13 degrees down, as the kit's own renders), fitted to the machine's vertices so it fills about 90% of the frame;
- `side`: orthographic, from the machine's left, its front on the picture's left.

**Passes** (Workbench, as `docs/vmc-build.md` gives them):

- **clay**: one matte grey (0.6), studio light, cavity, black outline, anti-aliasing 8, Standard view transform and a see-through background, then laid on a mid grey (128) for the model.
- **ids**: flat object colours, no anti-aliasing, Raw view transform, black background. Read back exactly: 14 or 15 colours plus black, with no stray values. Used to rank parts and to measure what a change hides.
- **parts**: as clay, but with object colours. Every part that shows gets a distinct hue, biggest first, 20 at most, the rest grey, with a legend of names under the panels. Shaded, some neighbouring hues come out close, such as magenta and purple.

Each machine was also rendered a second time unchanged, and every pass came out identical, so a "no change" pair is two identical pictures. It also means all of a machine's unchanged pairs in one view are the same pair.

**Changes.** 44 changes and 9 unchanged pairs were designed (`machines.py`). The 9 unchanged pairs are only 6 different pictures (3 machines × 2 views). The kinds:

- **moved**: 10-30% of the part's size, along X or Z, so both views can show it.
- **turned**: 45-90 degrees about the side-to-side axis (which the side view shows in its plane) or the vertical one, about the part's own box centre. So a turned part also leaves its joints. Never 180 degrees about the vertical axis: for these parts that looks the same as a mirror.
- **resized**: 15-40%, about the part's centre.
- **removed**.
- **mirrored**: front to back about the part's own centre. The kit's parts are symmetric left to right, so a left-right flip would change nothing, and for the same reason a front-to-back mirror is the same shape as a 180-degree turn about the vertical axis.
- **repainted**: the part's colour changed in the parts pass, standing in for a paint change. The clay pass is one grey, so repaints are asked only with the parts pass.

The parts run from big ones (cab, bucket: up to 40% of the machine's pixels in the view) to small ones (beacon, exhaust: 0.2%).

**What the camera shows.** A change counts only if its pass shows it: at least 150 pixels of the clay pass differ (of the parts pass for a repaint). Five of the first 44 didn't, and were moved to the view that shows them:

- the forwarder's front-left stake removed in the side view (hidden by its twin);
- its crane ram and crane column in the three-quarter view (behind the cab);
- the wheel loader's exhaust in the three-quarter view.

The forwarder's cab mirrored was kept: its outline doesn't change, but its window pillar moves. Final set: 53 pairs (moved 9, turned 7, resized 9, removed 8, mirrored 5, repainted 6, unchanged 9).

What a pixel count doesn't catch:

- Only 9 pixels of the Lift_Ram show in the loader's side view.
- The excavator's boom raised 0.6 m partly leaves the frame (70 pixels on the frame's edge in AFTER; no other change reaches the edge).
- The mirrored cab shows only its pillar sliding.

**Presentations** (`make_study.py`; Arial labels, where Chimera would draw its own bitmap font):

| | what the model gets | picture size, and what the Qwens make of it |
|---|---|---|
| A | two separate pictures, BEFORE then AFTER, clay | 2 × 1,024 × 640, as they are (2 × 640 tokens) |
| B | one picture, BEFORE and AFTER side by side, labelled in a bar above, a 16 px gap | 2,064 × 688, resized to 2,048 × 704 (1,408 tokens); AFTER starts a quarter of a token off the grid |
| C | B with a red box on AFTER round each area whose clay pixels changed (over 16 levels, grown 9 px, joined, padded 6 px) | as B |
| D | C plus the measured line in the words ("Chimera also measured the parts: Boom moved 0.60 m up.") | as B |
| E | the measured line alone, no picture | none |
| BP | B in the parts pass, with the legend under the panels | 2,064 × 840, resized to 2,048 × 832 (1,664 tokens); the forwarder's 806 px high, 1,600 tokens |

The audit checked that C is B plus the red boxes and nothing else, that A's pictures are B's panels pixel for pixel, and that no unchanged pair has a box.

**The question** (`ask.py`) is the same for every presentation except its first sentence: "Picture 1 is BEFORE and picture 2 is AFTER, both clay renders where every part is the same grey. They show a crawler excavator from the same camera, BEFORE and AFTER one round of work. Either exactly one part changed, or nothing changed at all. A changed part was moved, turned, resized, removed, repainted, or mirrored front to back. The machine's parts are: Tracks, Swing_Ring, ..., Beacon. Which part changed, and how? If nothing changed, answer changed false, part "none" and how "none". Answer in JSON: ...".

- C adds: "Chimera compared their pixels and drew a red box on AFTER around each area that changed; no red box means no pixel changed."
- BP's first sentence says instead: "Each part has its own colour, named in the legend under the pictures; a part not in the legend is grey."

The question was sent to `/api/chat` with the pictures as PNG, `think: false`, temperature 0, `num_ctx` 8192, `keep_alive` 3 minutes, and the JSON schema {"changed": boolean, "part": string, "how": enum of the six kinds and "none"} as the format. The part list is the same, in the same order, for every pair of a machine, and no file name or other hint reaches the model.

**Filmstrips.** Five changes, each as a strip of 8 and of 12 tiles of one view's clay pass:

- the excavator's bucket removed, and its counterweight removed;
- the wheel loader's bucket turned 90 degrees, and its cab removed;
- the forwarder's crane arm turned 45 degrees.

The tiles are 96 × 60 or 128 × 80 px, labelled R1, R2 and so on under each tile, in one row (822 to 1,614 px wide). The unchanged machine runs until a round picked at random (rounds 4 to 11 here), and the changed one from then on, with the same round at both tile sizes. Each configuration also has one strip with no change. The question was "In which round did the machine first look different from the round before it?", with {"changed", "round", "part", "how"}.

**Models.** qwen3.8:27b (MLX, nvfp4), gemma4:12b-it-q4_K_M (GGUF) and qwen4-uncensored:q8 (GGUF with Qwen4's projector), all of which Ollama says can see. One was loaded at a time and let go (`keep_alive` 0) when it was done. None was loaded when the study began, and none at the end.

**Budget and the cut.** The limit was 700 calls and 2.5 hours of model time. Every pair in every presentation would have been 312 calls a model, 936 in all, so the pairs were cut evenly. Per kind, the run took the first pairs in an order that rotates machines and views (`QUOTA` in `ask.py`): 38 of the 53 pairs (moved 6, turned 5, resized 6, removed 6, mirrored 4, repainted 5, unchanged 6). Each was asked of all three models in all presentations, so every cell has the same pairs.

The cut kept two unchanged pairs of the excavator's three-quarter view, which are the same pictures, and none of its side view. A model got 227 calls: 27 changed and 6 unchanged pairs in six presentations, 5 repaints in BP, and 24 filmstrips. That's 681 calls and 1,600 s of model time (qwen3.8 946 s, Qwen4 388 s, gemma4 266 s). Then 15 more for the reproducibility check (41 s): 696 calls in all, about 27 minutes of model time. The 15 pairs cut are in `run.json` (`cut_pairs`), with their pictures made.

**Before every 20 calls** `ask.py` checked that nobody else was using Ollama:

- Ollama's `/api/ps` (a model kept more than 4 minutes from now was just used by someone else, since the study's own calls keep it 3);
- the real Chimera's chat list, for a reply being written;
- its lending, for network work running here (GET requests only).

It waited 2 minutes at a time while anything was in use. All 40 checks found Ollama idle, except one false alarm from the harness's own time parsing (fixed within a minute), so there was no wait for the user.

## How to run it again

```
cd tests/vmc/perception
sh run_all.sh                    # renders (about 35 s), composes, plans, asks the three models, repeats 15, scores
sh run_all.sh --skip-render      # keeps the renders
VMC_PERCEPTION_DIR=/a/folder sh run_all.sh   # somewhere other than this session's scratch folder
python3 score.py && python3 details.py       # the tables again from the saved answers
```

`ask.py` picks up where it stopped. Answers already in `results/` aren't asked again, so delete `results/` for a fresh run. It keeps to 700 calls and 9,000 s of model time. Blender 5.2.2 renders the same pixels each time; qwen3.8's answers can differ a little between runs (MLX).

The answers don't record the prompt or the pictures' hashes. `ask.py`, `make_study.py`, `score.py` and `run_all.sh` were last edited at 00:10, after the run. The prompt token counts of the first seven calls (a trial at 23:39) and of the main run agree, so the prompts didn't change during the run.

Before the next run:

- Give each machine one unchanged pair per view. `machines.py`'s n03 repeats n01's pictures.
- Compose the side-by-side pictures on the 32-pixel grid, at the size Chimera will send.

## What wasn't done

- Qwen3.8 Flash Next (an engine on InferSSD, not in Ollama): not in this run.
- 15 of the 53 pairs, cut to stay under 700 calls (listed in `run.json`, pictures made).
- Not tested:
  - the brief's real "target | now" (a photo beside a render);
  - the look pass;
  - rounds with several changes, where the false alarm that matters is an extra invented change beside a real one;
  - pictures at the size Chimera's picture path sends (at most 1,024 px across);
  - side-by-side pictures on the model's token grid;
  - two separate pictures with boxes;
  - filmstrip tiles over 128 px, or in a grid;
  - front and top views;
  - a full brief of many lines in words.
- Not through the app (VMC isn't in it yet), so not visible in Claude_Tests.
