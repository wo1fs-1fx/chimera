# ChimeraVMC regression A/B, third time: after the four fixes (Dec 15 2026, evening)

**The question.** The first rerun (`REPORT-2.md`) left one kind of harm. Two handrails moved together: one was asked about, the other moved "to match", and the second got "BROKEN … Put it back". Put-back lines didn't say where a part had been settled, so a rail went back to the wrong height. Since then, four fixes:
- the grid sees thin parts by their surface (measure 2);
- BROKEN lines say where a part was settled and where it is now;
- a twin moved the same way as the asked part counts as changed with it;
- the BACK AND FORTH warning counts coupled parts as asked and quotes the request's list item.

Three questions: does the harm go away, does the memory still help finishing, and what does the model do with the BACK AND FORTH line?

**How it ran.**
- The same harness, simulated person, model, settings and seeds as the first rerun. Excavator runs 1 to 5, 12 rounds each.
- Each run started from last night's shared first build, copied in with every file checked byte for byte.
- **W** (the brief's words, grid off) and **G** (the brief's words with the grid) were run fresh on the new binary.
- **A was not run again**, as asked. The first rerun's A runs are used as they are for scores, regressions, unchanged builds and costs. Their kept states were replayed through the new binary, without the model, for the grid figures and for breaks by today's rules.
- The first rerun's W and G, and last night's A, B and B2, were replayed the same way, so every column's grid and "breaks by today's rules" come from the new binary.
- The model ran straight to Ollama 0.40.21. The 10 arm-runs took 17:25 to 18:20: 55 minutes of wall time, 40 minutes of model time, 152 model calls.
- Before every call the harness checked Ollama and the user's Chimera (GET only). Nobody else was using them, so nothing waited (0 s).

## The short answer

**The harm from the first rerun did not come back.**
- No model put a part back after a BROKEN line. Nothing fixed came back after a put-back. G had no regressions at all.
- W had one unasked back. Its front rail was lowered "to match" the asked rear rail and then floated. That rail had never been settled, so no rule, old or new, could flag it.
- The twin case that did the harm happened again, in G run 2, rounds 7 and 8. The model lowered the settled front rail together with the asked rear rail. The memory said "Handrail_Front moved 0.05 m along -Z, the same as the asked Handrail_Rear: it stays settled (since round 5) as it is now." There was no "Put it back". The model left the rail, and it never floated again.
- Replayed through today's rules, the first rerun's two harmful lines become that same twin note: G run 2 round 7 (rear rail) and W run 2 round 7 (front rail).

**Partly, though, the harm stayed away because breaks barely came up.**
- G's 60 briefs had no BROKEN line and no BACK AND FORTH line.
- W's had three BROKEN lines, all about one Cab. The model left the Cab, which was right.
- So the new "settled at … now …" words never had to guide a put-back.

**Finishing: the first rerun's best result did not repeat.**
- G ended clean in 2 of 5 runs (5 of 5 in the first rerun). W ended clean in 3 of 5 (3 of 5 then).
- Pooled over both reruns, G ended clean 7 times in 10 against A's 4 in 10 over both nights (p = 0.19, one-sided Fisher).
- What holds in all three studies is that the memory cuts unchanged builds. Asked to fix something, A sent the build back unchanged in 19 of 45 rounds; W did so in 3 of 36 and G in 5 of 35 (A against W and G together, p = 0.0002).
- The briefed arms also had more clean rounds: W 25 and G 23 of 60, against A's 12 of 60 on both nights. That is suggestive only (p 0.06 to 0.16 per run).
- None of the five unclean finishes in W or G followed a memory line. Each was a problem the model kept failing to fix:
  - a rear rail beside the frame, which the model kept lowering when it needed moving sideways;
  - the boom's first point against its float, the person's spec-line seesaw;
  - a counterweight the person's round-10 request left floating;
  - a bucket sunk by the round-12 request.

**BACK AND FORTH: never shown, so its effect is still untested.**
- G got 0 BACK AND FORTH lines and 10 "Back and forth, as asked" lines.
- W's measuring memory found 17 rounds that went back, all of them asked.
- On the 30 run-arms recorded before today, the first rerun's binary found 23 unasked backs in 21 rounds; today's finds 5 in 3 rounds.
- All 5 that remain are real unasked swings in last night's B and B2. The new words quote the request's list item.

**Nothing new went wrong that these runs show.**
- Briefs are no longer than before.
- No false warning comes from the four fixes.
- No missed break. Every break the old rules flagged that today's don't is a coupled or twin change, by design, and in each case the later put-back is flagged instead.
- Two questionable "BROKEN?" lines came from an older rule: a settled part counts as "going back" when it ends nearer its rejected place than its settled one. Both were harmless here.
- One risk to watch: the twin rule would also excuse a settled twin moved the same wrong way. That wasn't seen.

## Results

Five excavator runs per column.
- New W and G ran live on `chimera-fix2` ("chimera 1.1.0 built 2026-12-15T23:12:54Z", sha256 ca4aeb69…).
- Every other column's model figures are its own. Its grid and today's-rule breaks are the new binary's replay.
- \* Last night's arms ran on the old rules and binary (built 2026-12-15T09:17:28Z).

A regression is a check.py problem fixed and later back, counted once per fix. It is "unasked back" when the round it came back in didn't name its part. A break is a settled part changed without being asked.

| | today A (replayed) | new W | new G | 1st rerun W | 1st rerun G | last night A* | last night B* | last night B2* |
|---|---|---|---|---|---|---|---|---|
| runs | 5 | 5 | 5 | 5 | 5 | 5 | 5 | 5 |
| regressions | 2 | 8 | 0 | 8 | 4 | 2 | 12 | 3 |
| of them unasked back | 0 | 1 | 0 | 1 | 3 | 0 | 7 | 3 |
| asked back | 2 | 7 | 0 | 7 | 1 | 2 | 5 | 0 |
| after a put-back | 0 | 0 | 0 | 1 | 2 | 0 | 5 | 2 |
| problems left at the end (5 runs) | 5 | 4 | 3 | 4 | 0 | 3 | 3 | 2 |
| runs clean at the end | 1 | 3 | 2 | 3 | 5 | 3 | 2 | 4 |
| runs clean at some round | 2 | 3 | 3 | 3 | 5 | 3 | 4 | 4 |
| first clean in rounds | 4, 5 | 3, 3, 4 | 3, 3, 4 | 4, 6, 12 | 3, 4, 5, 7, 9 | 4, 10, 11 | 4, 5, 7, 8 | 3, 3, 5, 5 |
| best score, mean | 2.4 | 1.2 | 1.2 | 1.2 | 0.0 | 1.6 | 0.2 | 0.6 |
| end score, mean | 3.0 | 2.0 | 1.8 | 2.2 | 0.0 | 1.8 | 1.4 | 1.2 |
| rounds clean, of 60 | 12 | 25 | 23 | 14 | 32 | 12 | 18 | 30 |
| unchanged build sent back when asked to fix | 19 of 45 | 3 of 36 | 5 of 35 | 7 of 45 | 3 of 31 | 18 of 47 | 5 of 42 | 3 of 31 |
| breaks (as the arm's own memory said them) | 0 | 2 (2 as BROKEN?) | 0 | 3 | 3 (1) | 3 | 12 | 9 |
| rounds that changed a broken part again, unasked / of them bringing a problem back | 0 / 0 | 0 / 0 | 0 / 0 | 1 / 1 | 2 / 1 | 0 / 0 | 4 / 4 | 2 / 2 |
| breaks by today's rules (BROKEN?) | 0 | 2 (2) | 0 | 3 (2) | 3 (1) | 0 | 9 (2) | 4 (2) |
| twin changes by today's rules | 0 | 2 | 3 | 4 | 2 | 3 | 2 | 3 |
| BROKEN / BROKEN? lines shown (rounds 1-12) | – | 2 / 1 | 0 / 0 | 8 / 0 | 3 / 1 | – | 14 / 0 | 26 / 0 |
| put-backs after a BROKEN(?) line | – | 0 | 0 | 1 | 2 | – | 5 | 2 |
| of them to the settled place / undoing the breaking round's asked fix | – | – | – | 0 / 0 | 2 / 1 | – | 4 / 3 | 2 / 2 |
| BACK AND FORTH lines shown / "as asked" lines | – | 0 / 0 | 0 / 10 | 0 / 0 | 4 / 5 | – | 0 / 0 | 0 / 0 |
| seesaw keys (a problem back 2+ times) | 0 | 2 | 0 | 2 | 1 | 0 | 2 | 0 |
| grid: rounds that went back (of them unasked) | 6 (0) | 17 (0) | 9 (0) | 16 (0) | 4 (0) | 6 (0) | 13 (2) | 13 (1) |
| grid: back regions / seesaw regions | 6 / 2 | 7 / 4 | 8 / 2 | 8 / 5 | 3 / 1 | 6 / 1 | 7 / 3 | 8 / 6 |
| grid: regions with an unasked swing (of them seesaws) | 0 (0) | 0 (0) | 0 (0) | 0 (0) | 0 (0) | 0 (0) | 3 (2) | 2 (2) |
| grid: most times one region went back | 2 | 4 | 1 | 6 | 1 | 1 | 4 | 3 |
| replies looped to the 4,096 cap | 0 | 2 | 1 | 0 | 0 | 0 | 3 | 0 |
| claims said but not done | (no notes) | 4 of 87 | 5 of 88 | 16 of 111 | 1 of 95 | (no notes) | 4 of 102 | 21 of 117 |
| tokens read a run | 90.0K | 123.4K | 117.0K | 116.3K | 118.3K | 92.6K | 131.2K | 110.2K |
| tokens written a run | 13.9K | 18.3K | 16.2K | 16.7K | 16.5K | 14.1K | 17.0K | 15.6K |
| largest prompt (tokens) | 10,530 | 14,589 | 14,741 | 14,499 | 15,833 | 10,296 | 21,394 | 14,625 |
| brief characters a request | – | 2,012 | 2,565 | 2,113 | 2,555 | – | 1,994 | 2,100 |
| model s a run | 188 | 253 | 230 | 245 | 234 | 195 | 291 | 224 |
| s a round | 20.9 | 29.6 | 25.1 | 28.6 | 25.8 | 21.5 | 29.7 | 25.3 |
| time waited for others | 0 s | 0 s | 0 s | 0 s | 0 s | 0 s | 0 s | 0 s |

**Runs clean at the end (one-sided Fisher):**
- new G vs today's A: p = 0.50;
- new W vs today's A: p = 0.26;
- new G vs A over both nights: p = 0.71;
- G over both reruns vs A over both nights: p = 0.19.

**Clean rounds per run (one-sided permutation test):**
- new W vs A (both nights): p = 0.12;
- new G vs A: p = 0.16;
- all four briefed rerun arms vs A: p = 0.06.

**Unchanged builds (one-sided Fisher):** today's A 19/45 against new W and G together 8/71, p = 0.0002.

Per run (regressions/unasked back/after a put-back, problems left, breaks):

| run | today A (replayed) | new W | new G | 1st rerun W | 1st rerun G | last night A* | last night B* | last night B2* |
|---|---|---|---|---|---|---|---|---|
| 1 | 0/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 1 | 1/1/1, 1, 2 | 1/1/1, 0, 4 |
| 2 | 0/0/0, 2, 0 | 7/1/0, 3, 1 | 0/0/0, 1, 0 | 2/1/1, 2, 2 | 4/3/2, 0, 3 | 0/0/0, 0, 0 | 3/2/1, 1, 3 | 1/1/0, 2, 0 |
| 3 | 2/0/0, 1, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 0 | 1/0/0, 0, 1 | 0/0/0, 0, 0 | 2/0/0, 2, 0 | 2/0/0, 0, 0 | 0/0/0, 0, 1 |
| 4 | 0/0/0, 1, 0 | 0/0/0, 0, 0 | 0/0/0, 1, 0 | 4/0/0, 2, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 1 | 4/2/1, 1, 1 | 0/0/0, 0, 1 |
| 5 | 0/0/0, 1, 0 | 1/0/0, 1, 1 | 0/0/0, 1, 0 | 1/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 1, 1 | 2/2/2, 0, 6 | 1/1/1, 0, 3 |

Scores, rounds 0 to 12 (check.py's: lower is better, 0 is clean):

| run | today A (replayed) | new W | new G | 1st rerun W | 1st rerun G |
|---|---|---|---|---|---|
| 1 | 9 7 5 3 0 1 0 0 0 0 3 0 0 | 9 4 2 0 1 0 0 0 0 0 0 0 0 | 9 4 2 0 1 0 0 0 0 0 0 0 0 | 9 7 5 3 0 1 0 0 0 0 3 0 0 | 9 4 2 0 1 0 0 0 0 0 0 0 0 |
| 2 | 12 17 12 6 6 6 6 6 6 9 6 6 6 | 12 17 12 12 5 6 5 6 5 3 3 6 7 | 12 17 12 12 6 3 3 3 3 6 6 3 3 | 12 17 12 12 6 3 3 3 6 9 6 3 6 | 12 17 12 9 3 6 6 0 9 0 0 1 0 |
| 3 | 11 12 6 5 6 6 6 6 3 3 3 3 3 | 11 9 3 3 0 1 0 0 0 0 3 0 0 | 11 9 3 0 1 0 0 0 0 0 0 0 0 | 11 11 6 6 8 5 0 1 0 0 0 0 0 | 11 12 6 6 3 0 0 0 0 0 3 0 0 |
| 4 | 9 10 6 3 3 0 1 0 0 0 0 3 3 | 9 4 2 0 1 0 0 0 0 0 0 0 0 | 9 4 8 6 6 6 3 3 3 3 4 3 3 | 9 7 5 3 3 5 3 5 5 3 5 3 5 | 9 10 6 3 0 1 0 0 0 0 0 0 0 |
| 5 | 8 4 5 3 3 3 3 4 3 3 3 3 3 | 8 4 5 3 3 3 3 4 3 5 5 5 3 | 8 4 5 3 0 1 0 0 0 0 3 3 3 | 8 4 5 3 3 5 3 3 3 3 4 3 0 | 8 4 5 3 3 3 3 4 3 0 0 0 0 |

**Noise.**
- In all ten new arm-runs, round 1's request was byte-identical to the first rerun's, and every reply differed.
- Each arm went its own way from round 1. W and G of the same run sometimes matched score for score (run 1) and sometimes didn't.
- So, as before, only what can be seen round by round can be put down to the memory: the lines, the put-backs, the notes.

**Unclean finishes (new W and G), none after a memory line:**
- **G run 2:** the rear rail sits at y = −1.2, 7 cm beside a narrower frame. Asked about it five times, the model only lowered it in z.
- **W run 2:** the same rails. The front rail was lowered "to match" until it floated too, and the round-12 bigger bucket sank.
- **G run 4 and W run 5:** the boom's first point against its float, the person's spec-line seesaw, asked every round.
- **G run 5:** the person's round-10 "bigger counterweight" left it floating; the model got the gap from 0.26 to 0.06 m by round 12.

## Put-backs and settled heights

**New runs: no put-backs.** Only W got BROKEN lines, three showings about one break, in run 2.
- **The break.** Round 9 asked for the boom's first point at (0.9, 1.6). The model raised the Frame's top from 1.15 to 1.6 m and lifted the Cab, Engine_Deck, Counterweight and rails onto it, 0.45 m each.
- **Why it was a question.** The Cab had been settled in round 4, and it now ended nearer the place the person had rejected. So instead of "changed with the asked Boom" it got:
  "BROKEN? Cab moved 0.45 m along +Z in round 9 (settled at z 1.15 to 2.80 m; now z 1.60 to 3.25 m). … Round 9 asked about Boom, not about Cab: if the asked change didn't need it, put it back. It's going back toward how it was before round 4 (z 1.35 to 3.00 m), which the person asked to change."
- **Rounds 11 and 12.** It stood as "BROKEN: Cab moved 0.45 m along +Z, and it isn't back yet (settled at …; now …). Put it back, or ask the person."
- **What the model did.** It left the Cab all three times, and its notes didn't mention it (they were about the handrails, then the bucket). That was right: the Cab sits on the raised frame, and putting it back would sink it 0.45 m into it. But the model neither put it back nor "asked the person", so the line stood to the end.

**A second break was never shown.** It came after W run 5's last round: the bucket's floor dropped 1 cm when it was made shorter with the asked stick.

**For comparison** (lines then had no places):
- **First rerun W:** 1 put-back, to the rejected height (0.50 m from where the rail was settled).
- **First rerun G:** 2 put-backs, both to the settled place. One undid the breaking round's asked fix, and both rails floated.
- **Last night B:** 5 put-backs, 4 to the settled place, 3 undoing the breaking round's asked fix.
- **Last night B2:** 2 put-backs, both to the settled place, both undoing the breaking round's asked fix.

## Twins

**Live, all in run 2:**
- **G, rounds 7 and 8.** The front rail, settled in round 5, was lowered 0.05 m each time together with the asked rear rail. Each time the snap's note read "…the same as the asked Handrail_Rear: it stays settled (since round 5) as it is now." No BROKEN line. The model didn't touch the front rail again, and it never floated again (to round 12). This is the first rerun's harmful case, handled as designed.
- **G, round 5.** The rear rail, unsettled, was raised 0.50 m with the asked front rail. It floated before and after.
- **W, rounds 10 and 11.** The front rail, unsettled, was lowered 0.05 m twice with the asked rear rail, whose own fix (lowering) was the wrong direction. After round 11 the front rail floated: its round-4 fix was undone. This was the only unasked back in the new runs, and no rule could flag it, as the rail was never settled.

**Replayed through today's rules:**
- the first rerun's W has 4 twin changes and its G 2;
- last night's A has 3, B 2 and B2 3;
- the settled ones, with "stays settled" notes, are the first rerun's W and G and last night's B, each at run 2, round 7;
- the others are unsettled rails. In last night's A and B2 the model's "match the pair" habit left the twin floating, as in W today.

So far no settled twin's same move brought a problem back on it in that round.

## BACK AND FORTH lines

**None shown live.** G had 10 "Back and forth, as asked" lines (5 in the first rerun), and W's measuring memory found 17 rounds that went back, all asked.
- Only one back was asked only through the coupling: G run 2, round 8, the front rail with the asked rear one. Under the first rerun's rule it would have been a warning.
- The rest name an asked part directly, often because the surface measure now puts the asked part in the same cubes. An example is the bucket with the stick shortened to lift it.

**On the 30 recorded run-arms** (first rerun A, W, G; last night A, B, B2):
- The first rerun's binary found 23 unasked backs in 21 rounds. Today's finds 5 in 3 rounds:
  - last night's B, run 1, round 12;
  - last night's B, run 5, round 7;
  - last night's B2, run 5, round 8.
- Each is a stick, bucket or boom region put back by a model the old rules had told to put it back.
- The first rerun's own four warnings (G run 2) are gone: the rear rail's 5 cm swings stay inside its cubes.
- The words now say what each version was for. From the replay of last night's B run 1, round 12: "Round 10 made it this way ("The bucket looks small: make it bigger, about 1.5 m wide and 1.4 m high."); round 11 made it the other way ("- k.bucket on line 28 (x 4.3 to 5.7, height -0.2 to 1.2) goes 0.2 m below the ground (z = 0). Raise it.")."

## The grid on thin parts

**Every column is measured the new way** (measure 2: a part counts in every cube its surface passes through). The table's grid rows give the figures. Against the first rerun's measurement of the same builds:
- rounds that went back:
  - today's A 6 → 6;
  - first rerun W 14 → 16 and G 9 → 4;
  - last night A 7 → 6, B 14 → 13 and B2 10 → 13;
- seesaw regions: today's A 1 → 2; W 5 → 5; G 2 → 1; last night A 1 → 1, B 2 → 3, B2 5 → 6;
- regions with an unasked swing: 0 everywhere except last night's B (3) and B2 (2).

**What changed:**
- The first rerun's W run 2 front-rail moves of 0.45 m, which its grid never saw, now register (rounds 8, 11 and 12, all asked).
- The 5 cm rail swings within their cubes no longer do.

**A replay check:** today's new runs, replayed the same way, match their live memories in all 360 checks (breaks, back and forth and cube regions, every round). So the replayed columns are measured as the live ones.

## Did the fixes break anything?

- **Longer briefs: no.**
  - W averages 2,012 characters a request (2,113 in the first rerun); G 2,565 (2,555).
  - G's longest is 3,737 (4,665 before).
  - A BROKEN line is about a quarter longer (305 against 245 characters on average) now that it carries the places, but fewer were shown.
- **False warnings: none from the four fixes.**
  - Both BROKEN? lines came from the older "nearer the rejected place" rule, which is purely geometric.
  - The Cab, lifted with the raised frame, ended 0.25 m from its rejected height and 0.45 m from its settled one, though the reason it was rejected (floating) no longer held.
  - The bucket's 1 cm drop counted the same way.
  - Both were harmless here: the Cab was left alone, and the bucket's line was never shown. A model that obeyed such a line would undo a needed change.
- **Missed breaks: none seen.**
  - Live, the one unasked regression was of an unsettled part.
  - Across the 30 replayed run-arms, 17 breaks are flagged only by the old rules: 14 coupled changes ("with the asked Bucket") and 3 twin rails, each by design.
  - 6 are flagged only by today's rules: 4 later put-backs the old rules called mending, and 2 later moves of a part already broken. Today's rules rightly call those the break.
  - Risk to note: a settled twin moved the same wrong way would also go unflagged. Not seen here.
- **Other.**
  - Three replies hit the 4,096-token cap, all in round 1, whose requests are byte-identical to the first rerun's (none capped then). That is noise, not the fixes.
  - Two tries failed with "Blender stopped before finishing" in the harness's own render. Each retry built an identical script that rendered, so Blender crashed, not the model. Each cost one extra call.
  - Unfulfilled claims fell in W (4 of 87, from 16 of 111). None is a repeated "restored X" claim.

## Cost

**Against today's A** (the first rerun's):
- W read 37% more tokens, wrote 32% more and took 35% more model time.
- G read 30% more, wrote 17% more and took 22% more.

**Per round:** A 20.9 s, W 29.6 s (about 2.6 s of it W's measuring snap) and G 25.1 s. That's about the first rerun's (W +29/+20/+30%, G +31/+19/+24%). W's extra written tokens are mostly its two capped round-1 replies.

**Other:**
- The largest prompt was 14,741 tokens (G), under the 32K window.
- 30 compactions gave summaries of 498 to 1,260 words; none was refused.

## What this can't tell

- **Whether "settled at … now …" leads a model to the right place.** No put-back happened.
- **What the model does with a BACK AND FORTH line.** It was never shown. Under today's rules it fires in 3 rounds of the 30 recorded run-arms, so this harness may rarely test it.
- **Whether finishing differs from no memory.** Five runs, a non-deterministic runner. G went from 5 of 5 to 2 of 5 between two identical studies.
- **Whether the quiet briefs are the fixes or luck.** The coupled and twin rules turn many breaks into notes, and these runs also happened to make few break situations.
- **The failure the plan is about.** As before: short builds, the last two rounds always whole, no long sessions, no Opus.
- **The app's own chat side.** It ran straight to Ollama.

## What wasn't done

- **Arm A was not run again**, as asked. Its figures are the first rerun's own; its grid and today's-rule breaks are replayed.
- **Only the excavator**, runs 1 to 5; no more runs to cut the noise.
- **Replays used each round's asked words and parts, without notes.** Notes only feed claims, and the replay check matched the live memories exactly.
- **The time limits were never reached.** Runs took 55 minutes of wall time and 40 of model time, and replays 21 minutes, so no run was cut.
- **No git, no build, nothing in app/.** Only GET requests went to the user's app.

## How it was run

**Model.** qwen3.8:27b (digest 47951e4a6661) on Ollama 0.40.21, thinking off, temperature 0.2, num_ctx 32768, keep_alive 3m. num_predict was what the window left, up to 4,096. Seeds per round and try were as before, and compaction came before rounds 4, 8 and 12.

**Unchanged from the first rerun.** ab.py, person.py, machine.py, kitcopy.py and compact_prompt.txt (sha256s in `logs/harness.sha256`). The kit copy is byte-identical to both earlier studies'.

**Waiting and unloading.** Before every call: `/api/ps`, the user's chat list and `/api/state`. Nothing was busy. At the end the model was let go: Ollama is empty, and the user's app had no pending chats.

**Harness changes** (tests/vmc/ab):
- `rerun.py`: `--score` (the tables script), and every file of a reused first build checked byte for byte;
- `score3.py`: the eight-column table, put-backs with settled and rejected distances, twins, BACK AND FORTH lines, break differences between rules, regression flags, Fisher tests and noise;
- `lines3.py`: each record in words;
- `replay_check.py`: replay against live.

**How to run it again:**
```
cd tests/vmc/ab
export VMC_AB_DIR=<ab3> VMC_AB_CHIMERA=<chimera-fix2>
python3 rerun.py --arms W,G --model-hours 2 --stop 19:10 --score score3.py
python3 replay_grid.py --from <ab2> --out $VMC_AB_DIR/replay/rerun1 --arms A,W,G --runs 1-5
python3 replay_grid.py --from <ab>  --out $VMC_AB_DIR/replay/last   --arms A,B,B2 --runs 1-5
python3 replay_grid.py --from $VMC_AB_DIR --out $VMC_AB_DIR/replay/third --arms W,G --runs 1-5
python3 replay_check.py --third $VMC_AB_DIR
python3 score3.py --json $VMC_AB_DIR/results.json --md $VMC_AB_DIR/tables.md
python3 lines3.py $VMC_AB_DIR/results.json --cols "new W,new G"
```

**Files** (session scratch folder `vmc/ab3/`; a reboot can clear it):
- `runs/excavator-rN-{W,G}/`: every request, reply, build, render, check, snap, brief and note;
- `replay/{rerun1,last,third}/`;
- `logs/`: `rerun.log`, `replay.out`, `waits.jsonl` (empty), and one `.out` per arm;
- `results.json`, `tables.md` and `lines.txt`: every line and record;
- `replay_all.sh`.
