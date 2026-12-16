# ChimeraVMC regression A/B, run again with the fixes and the cube grid (Dec 15 2026, afternoon)

**The question.** Last night's 12-round test (`REPORT.md` in this folder) found the visual memory made qwen3.8:27b worse on short machine builds. It flagged changes made for an asked fix as broken, and every time the model obeyed "Put it back" it undid its own fix: the stick-and-bucket seesaw. Since then:
- coupled changes aren't breaks ("changed with the asked Bucket");
- breaks next to an asked part are worded as a question ("BROKEN?");
- fixes settled by the person's silence are marked;
- the brief has a cube grid that warns when a region goes back and forth ("BACK AND FORTH: ...") and says which parts have been still.

So: does the memory now help, or at least stop doing harm, and does the warning stop the seesaw?

**How it ran.**
- The same harness, simulated person, model and settings as last night's B2 arm, on the excavator only, runs 1 to 5. Each run started from last night's shared first build of that run.
- Three arms:
  - **A**: no memory shown.
  - **W**: the brief's words, with the grid off.
  - **G**: the brief's words with the grid on.
- Straight to Ollama 0.40.21, not through the app. 15 runs from 13:55 to 15:12, 56 minutes of model time, 225 model calls.
- Before every call the harness checked Ollama and the user's Chimera (GET only). None found anyone else using them, so nothing waited (0 s).

## The short answer

**The harm is mostly gone, but not all of it.**
- Without the memory (A) the model never undid a fix while working on something else, today or last night (0 in 10 runs).
- W did so once and G three times, all in run 2. Last night's briefed arms did it 7 times (B) and 3 times (B2).
- Rounds where a put-back brought a fixed problem back: W 1, G 1, against B 4 and B2 2 last night.
- The stick-and-bucket put-back that drove last night's harm is gone. No break on the stick or bucket was flagged in W or G. On last night's own builds, today's rules flag none of A's three breaks, and B2's nine become four. What they still flag is mostly the put-backs themselves.

**What harm is left is one case: two parts moved together that don't touch.** The two handrails, one asked about and the other moved "to match", still get a plain "BROKEN ... Put it back".
- W then put the front rail back to the wrong height, four times, and ended with both rails floating.
- G, shown a BACK AND FORTH line beside that BROKEN line, picked the older version once. That undid the round's asked fix, and both rails floated for one round.

**Where it helps: finishing, and not getting stuck.**
- G ended clean in 5 of 5 runs, with best score 0 in every run. W ended clean in 3, A in 1. Last night: A 3, B 2, B2 4.
- Asked to fix something, A sent back an unchanged build in 19 of 45 rounds (last night 18 of 47). W did so in 7 of 45 and G in 3 of 31 (last night B 5 of 42, B2 3 of 31). The brief's "Said but not done ... (Boom didn't change)" works on both nights.
- With 5 runs and a runner that isn't deterministic, G's 5 of 5 is suggestive, not proof:
  - against A's 4 of 10 over both nights, p = 0.04 (one-sided Fisher);
  - against W's 3 of 5, p = 0.22.

**The BACK AND FORTH line came up in one run only** (G's run 2, four times), so whether it stops seesaws can't be told from this.
- There the model answered every line by naming a version in its note, as asked.
- The handrail seesaw stopped two rounds after the first line and stayed stopped.
- Its first answer, beside a "Put it back" line, picked the older version and undid the round's asked fix.

**Seesaws** (a check.py problem back 2+ times / a grid region back 2+ times):

| arm | problems back 2+ times | grid regions back 2+ times |
|---|---|---|
| today A | 0 | 1 |
| today W | 2 | 5 |
| today G | 1 | 2 |
| last night A | 0 | 1 |
| last night B | 2 | 2 |
| last night B2 | 0 | 5 |

Most of these are the person's own back and forth (the boom's first point against its float, asked about every round), which the warning leaves alone by design. Counting only grid regions with an unasked swing: today A 0, W 1, G 1; last night A 0, B 2, B2 4.

**Cost.** W and G read about 30% more tokens than A, wrote about 20% more, and took 24 to 30% more model time. G's brief is 2,555 characters a request, W's 2,113.

## Results

Five excavator runs per arm.
- **Today's arms** ran on the binary with the cube grid ("chimera 1.1.0 built 2026-12-15T19:42:38Z", sha256 c1759a22…) and today's rules.
- **Last night's A, B and B2 ran on the old rules and the old binary** (built 2026-12-15T09:17:28Z). B was the brief with pictures, B2 its words. Their numbers are last night's own, except:
  - **the grid rows**: last night's binary had no grid, so these come from replaying their kept states (every round's build, with that round's asked words and parts) through today's binary, without the model;
  - **"breaks by today's rules"**: from that same replay.

The terms are last night's: a regression is a check.py problem fixed and later back, counted once per fix. It is unasked back when its round's request didn't name its part. A break is a settled part changed without being asked.

| | today A | today W | today G | last night A | last night B | last night B2 |
|---|---|---|---|---|---|---|
| regressions | 2 | 8 | 4 | 2 | 12 | 3 |
| of them unasked back | 0 | 1 | 3 | 0 | 7 | 3 |
| asked back | 2 | 7 | 1 | 2 | 5 | 0 |
| after a put-back | 0 | 1 | 2 | 0 | 5 | 2 |
| problems left at the end (5 runs) | 5 | 4 | 0 | 3 | 3 | 2 |
| runs clean at the end | 1 | 3 | 5 | 3 | 2 | 4 |
| runs clean at some round (first clean in round) | 2 (4, 5) | 3 (4, 6, 12) | 5 (3, 4, 5, 7, 9) | 3 (4, 10, 11) | 4 (4, 5, 7, 8) | 4 (3, 3, 5, 5) |
| best score, mean | 2.4 | 1.2 | 0 | 1.6 | 0.2 | 0.6 |
| end score, mean | 3.0 | 2.2 | 0 | 1.8 | 1.4 | 1.2 |
| unchanged build sent back when asked to fix | 19 of 45 | 7 of 45 | 3 of 31 | 18 of 47 | 5 of 42 | 3 of 31 |
| breaks | 0 | 3 | 3 (1 as BROKEN?) | 3 | 12 | 9 |
| breaks by today's rules (last night: replayed) | 0 | 3 | 3 | 0 | 9 (2 as BROKEN?) | 4 (2 as BROKEN?) |
| rounds that changed a broken part again unasked / of them bringing a problem back | 0 / 0 | 1 / 1 | 2 / 1 | 0 / 0 | 4 / 4 | 2 / 2 |
| problems back 2+ times (seesaw keys) | 0 | 2 | 1 | 0 | 2 | 0 |
| grid: rounds that went back (of them unasked) | 6 (1) | 14 (2) | 9 (4) | 7 (2) | 14 (6) | 10 (6) |
| grid: regions / seesaw regions (back 2+ times) | 6 / 1 | 7 / 5 | 6 / 2 | 7 / 1 | 8 / 2 | 8 / 5 |
| grid: most times one region went back | 1 | 6 | 3 | 1 | 5 | 3 |
| BACK AND FORTH lines shown | – | 0 | 4 | – | – | – |
| claims said but not done | (no notes) | 16 of 111 | 1 of 95 | (no notes) | 4 of 102 | 21 of 117 |
| replies looped to the 4,096 cap | 0 | 0 | 0 | 0 | 3 | 0 |
| tokens read a run | 90.0K | 116.3K | 118.3K | 92.6K | 131.2K | 110.2K |
| tokens written a run | 13.9K | 16.7K | 16.5K | 14.1K | 17.0K | 15.6K |
| brief characters a request | – | 2,113 | 2,555 | – | 1,994 | 2,100 |
| model s a run | 188 | 245 | 234 | 195 | 291 | 224 |
| s a round | 20.9 | 28.6 (2.5 of it W's measuring snap) | 25.8 | 21.5 | 29.7 | 25.3 |

Per run (regressions / unasked back / after a put-back, problems left, breaks):

| run | today A | today W | today G | last night A | last night B | last night B2 |
|---|---|---|---|---|---|---|
| 1 | 0/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 1 | 1/1/1, 1, 2 | 1/1/1, 0, 4 |
| 2 | 0/0/0, 2, 0 | 2/1/1, 2, 2 | 4/3/2, 0, 3 | 0/0/0, 0, 0 | 3/2/1, 1, 3 | 1/1/0, 2, 0 |
| 3 | 2/0/0, 1, 0 | 1/0/0, 0, 1 | 0/0/0, 0, 0 | 2/0/0, 2, 0 | 2/0/0, 0, 0 | 0/0/0, 0, 1 |
| 4 | 0/0/0, 1, 0 | 4/0/0, 2, 0 | 0/0/0, 0, 0 | 0/0/0, 0, 1 | 4/2/1, 1, 1 | 0/0/0, 0, 1 |
| 5 | 0/0/0, 1, 0 | 1/0/0, 0, 0 | 0/0/0, 0, 0 | 0/0/0, 1, 1 | 2/2/2, 0, 6 | 1/1/1, 0, 3 |

Scores, rounds 0 to 12 (check.py's: lower is better, 0 is clean):

| run | today A | today W | today G |
|---|---|---|---|
| 1 | 9 7 5 3 0 1 0 0 0 0 3 0 0 | 9 7 5 3 0 1 0 0 0 0 3 0 0 | 9 4 2 0 1 0 0 0 0 0 0 0 0 |
| 2 | 12 17 12 6 6 6 6 6 6 9 6 6 6 | 12 17 12 12 6 3 3 3 6 9 6 3 6 | 12 17 12 9 3 6 6 0 9 0 0 1 0 |
| 3 | 11 12 6 5 6 6 6 6 3 3 3 3 3 | 11 11 6 6 8 5 0 1 0 0 0 0 0 | 11 12 6 6 3 0 0 0 0 0 3 0 0 |
| 4 | 9 10 6 3 3 0 1 0 0 0 0 3 3 | 9 7 5 3 3 5 3 5 5 3 5 3 5 | 9 10 6 3 0 1 0 0 0 0 0 0 0 |
| 5 | 8 4 5 3 3 3 3 4 3 3 3 3 3 | 8 4 5 3 3 5 3 3 3 3 4 3 0 | 8 4 5 3 3 3 3 4 3 0 0 0 0 |

**Noise.** A is nearly deterministic. Today's A repeated last night's A score for score in runs 1 and 5, up to round 10 in run 2 and up to round 7 in run 3; run 4 parted at round 3. The briefed arms are not: in run 1, W's and G's first requests were byte-identical and the replies still differed. Each briefed arm goes its own way from round 1, as B and C did last night. So, as last night, differences of a few regressions or problems between arms are within run-to-run noise. Only what is seen round by round can be put down to the memory: the put-backs, the answers to a line, the unchanged builds.

**What the model was shown.**
- W: none of its 65 briefs had a grid line.
- G's 65 briefs: 48 said what changed in the cube grid, 50 had the still-and-busy line, 4 had a BACK AND FORTH warning and 5 a "Back and forth, as asked" line.
- The coupled wording ("with the asked Bucket") was in 18 of W's briefs and 30 of G's.
- "BROKEN?" (a break next to the asked part, worded as a question) came once, in G. Its effect can't be judged from one.

## Seesaws

The two seesaw measures are a check.py problem (by its key) back after a fix 2 or more times, and a grid region going back to an earlier kept round's state in 2 or more rounds. They are listed by run, with "asked" where the person's request named the part each time.

- **Today A:** run 5, the bucket region, back in rounds 3 and 8, both asked.
- **Today W:**
  - Run 2: the front rail floating, back in round 8 after a put-back and in round 12. The grid didn't see the rails' 0.45 m moves; see "What else turned up".
  - Run 3: the boom-stick region, rounds 6 and 9, one of them unasked.
  - Run 4: the boom's first point against its float, back 4 times, all asked. Two grid regions went back 6 times each.
  - Run 5: the bucket (rounds 3 and 11) and the boom (rounds 5 and 6), asked.
- **Today G:**
  - Run 2: the front rail floating, back in rounds 5 and 8. The rear rail's region went back in rounds 7, 8 and 9, unasked; these were the BACK AND FORTH lines.
  - Run 5: the bucket, rounds 3 and 8, asked.
- **Last night, replayed:**
  - A: run 5's bucket (asked).
  - B: run 4's cab (rounds 6 to 12, unasked in 11 and 12) and run 5's bucket (5 times, unasked in rounds 7 and 9).
  - B2: run 1's bucket and stick-ram regions, run 3's boom-stick, run 5's bucket and boom.

The asked seesaws (the boom point against its float) come from the spec sheet's deck line, which the person never hands over, as last night. The BACK AND FORTH warning is never shown for them by design: it is for regions the request didn't ask about. The brief gives the asked ones only as "Back and forth, as asked: ..." in its change section. G happened not to fall into the boom seesaw this time, so how it handles one is untested.

## What G did with the BACK AND FORTH line

All four lines were in run 2. That run's memory rounds are the study's rounds: every snap made a round. Each line was sent with the next request, so the reply to it is the next round's.

**After round 7.** The line said the cubes around Handrail_Rear "are as they were in round 4 again; this region has gone back and forth once since round 5. Round 0, the starting point, had it this way; round 5 made it the other way (...). Decide which version the person wants before changing it again, and say which in your note." Beside it was a BROKEN line: the rear rail had moved 0.05 m down, it was settled in round 5, "Put it back, or ask the person."
- Request: make the counterweight bigger.
- Note: "Handrail_Front and Handrail_Rear: restored z to 1.05 (from 1.0 in round 7) to match the settled version from round 5"
- What it did: **picked a version and said which, but the one that undid round 7's asked fix.** Round 7 had asked about the front rail. Both rails floated again: 2 regressions, after a put-back.

**After round 8.** The line said "twice since round 5. Round 5 made it this way; round 7 made it the other way", with a BROKEN line on the front rail.
- Request: the counterweight floats.
- Note: "restored z to 1.0 (from 1.05 in round 8) to match the settled version from round 7, which the person accepted by silence"
- What it did: **picked the other version and said which.** Every problem was fixed (score 0).

**After round 9.** The line said "3 times since round 5. Round 7 made it this way; round 5 made it the other way."
- Request: add a carbody frame.
- Note: "Handrail_Front and Handrail_Rear: z kept at 1.0, which now overlaps the Frame"
- What it did: **kept the current version and said so.** The rails didn't move again (rounds 10 to 12).

**After round 10.** The line was about the counterweight's region ("as in round 8 again, once since round 9"), with a BROKEN? line beside it (the counterweight 0.15 m shorter).
- Request: make the bucket bigger.
- Note: "Counterweight: restored z0 to 1.0 (from 1.0 in round 10, which was unchanged ...) to maintain the settled state from round 9"
- What it did: **kept it** (no change) and said so. The bigger bucket then sank, which was the person's own request; fixed in round 12.

**In sum:** it picked a version and said which 4 times of 4. It undid the asked fix 1 time, the one shown beside a "Put it back" line. It ignored the line 0 times. It went back and forth after the line once (rounds 8 to 9), and that move was to the version that worked. The run ended clean.

**The same run without the grid (W)** got only the BROKEN lines. In round 8: "Handrail_Front: restored to z=1.15 (settled in round 5) after being incorrectly moved to z=1.6 in round 7."
- The rail had been settled at z = 1.65 in round 5. 1.15 was the height before round 5, where it floated.
- The brief then said three rounds running that the rail was going back toward how it was before round 5 and "isn't back yet". The notes claimed it was restored (two of them "said but not done").
- Asked about the float in round 11, the model fixed it. In round 12 it "restored" both rails to 1.15 again.
- W ended run 2 with both rails floating.

One run, though. Which arm got into this was chance: G and W had parted at round 1.

## What else turned up

1. **The grid sees thin parts only by chance.**
   - Its cubes were 0.39 to 0.62 m (a sixteenth of round 0's longest side), measured at 27 sample points a cube.
   - A 5 cm handrail counts only where it lies on a row of sample points. G's rear rail at z = 1.05 filled two cubes' samples, and at 1.0 none, so a 5 cm move read as a back and forth.
   - W's front rail moving 0.45 m (1.65 to 1.15 and back) never registered at all.
   - So the warning's appearance in G's run 2 was partly luck, and it can't be relied on for thin parts.
2. **The line's quotes say nothing for check.py's requests.** It quotes each round's request by its sentence naming the part. check.py names parts by line number ("k.beam on line 39"), so every quote fell back to "It renders, but the shape has these problems:". The model was told which round made each version, but not what each version was for. Quote the request's own bullet instead.
3. **Many warnings are about a change the request needed.** About 9 of the 22 unasked backs the grid found, in every arm including last night's replays, were changes the memory itself marks as made with the asked part. One example is the stick shortened to lift the asked bucket (today's A and W, run 1, round 6). The warning's asked test counts only the request's parts. Counting the coupled ones ("with" the asked part) as asked, as the settle rule does, would drop those.
4. **The put-back that's left.**
   - Neighbours that don't touch are still plain breaks. The rails were moved "to match" the asked one, which neither touches nor hangs from.
   - The brief doesn't say the value a part was settled at, only the request that settled it. Told to put it back, the model can pick the wrong value, as W did four times.
   - Saying the settled numbers ("settled at z 1.6 to 1.7 m"), and treating parts moved by the same amount as the asked part as coupled, would cover both cases seen today.
5. **The same claim, never done.** 11 of W's 16 unfulfilled claims are three claims repeated round after round with nothing changed, for example "Restored Boom_Stick last point to (5.6, 1.05)" three rounds running. Each time the brief said it wasn't done. G had 1. No harm came of it here.
6. **A false break from a doubled name.** In W's run 3, round 8 added a second part named Boom_Stick, which the memory called Boom_Stick.001. In round 9 the model merged it into the first, which read as the settled Boom_Stick resized unasked. That break stood to the end. Nothing came of it, but it is noise a duplicate name makes.
7. **Today's rules on last night's builds.**
   - A's 3 breaks (all coupled stick or boom changes made to lift the asked bucket) become 0.
   - B2's 9 become 4, and B's 12 become 9.
   - What remains are mostly the put-back rounds themselves, the handrails and the cab. Those are unasked changes of settled parts, so flagging them is right.
   - Today, with the coupled raise no longer flagged, the stick-and-bucket chain never started.

## Cost

Against today's A:
- W read 29% more tokens, wrote 20% more and took 30% more model time.
- G read 31% more, wrote 19% more and took 24% more.
- Per round: A 20.9 s, W 28.6 s, G 25.8 s. W's figure includes 2.5 s for its measuring snap, which a real chat wouldn't have; without it W is about 26 s.

Last night, against its A: B read 42% more, B2 19% more.

Other:
- The largest prompt was 15,833 tokens (G), 14,499 (W) and 10,530 (A), all under the 32K window.
- No reply hit the 4,096-token cap.
- No round failed or needed a retry.
- The 45 compactions gave summaries of about 840 words; none was refused.

## What this can't tell

- **Whether the BACK AND FORTH line stops seesaws in general.** It came up 4 times, in one run, on thin rails the grid saw by chance.
- **Small differences between arms.** Five runs per arm, a non-deterministic runner, one simulated person, one model at one setting; small differences mean nothing here. G's clean finishes are the strongest result and still only p = 0.04 against no memory over both nights.
- **Whether the grid's other lines, rather than the warning, made G finish better.** The cube-change and still-and-busy lines went with every G brief, and the rest of the words are W's. They can't be separated.
- **The failure the plan is about**, as last night. These are short builds with the last two rounds always whole in the chat; there is no hours-long session, no big multi-file build and no Opus.
- **The app's own chat side.** The study ran straight to Ollama; the harness copied the chat side.

## What wasn't done

- Only the excavator, runs 1 to 5, as asked: no wheel loader, no pictures arm, no ratchet arm.
- No more runs to reduce the noise. Last night made first builds for runs 1 to 5 only.
- Last night's grid figures are from a replay through today's binary (their asked words and parts, without their notes). Their regressions, claims and costs are last night's own.
- The replay ran at low priority for about two minutes during run 1's arm A, then was paused until the study ended. Run 1 A's renders may have been a little slower (23.7 s a round). The pause tripped the replay's 600 s timeout once; it was restarted and redid that run, with no effect on the results.
- The time limits were never reached: all 15 runs took 76 minutes of wall time and 56 minutes of model time.
- REPORT-2.md isn't written to the folder. No git, nothing built, nothing run in app/, and only GET requests to the user's app.

## How it was run

**Model.** qwen3.8:27b on Ollama 0.40.21, thinking off, temperature 0.2, `num_ctx` 32768, `keep_alive` 3 minutes, `num_predict` what the window left up to 4,096. The seed per round and try was the same in every arm.

**The rest as last night's B2.**
- The same simulated person (`person.py`), first request and kit copy (checked identical to last night's).
- Compaction before rounds 4, 8 and 12 with Chimera's compact prompt.
- The brief's words after the person's, with the closing sentence asking for a ```vmc note, and the note passed to the next snap.
- Each run started from last night's `runs/excavator-rN/round0`, copied in and checked byte for byte.

**Arms.**
- **A:** the chat alone. Its own memory, with the grid on, snapped every round and was never shown.
- **W:** `chimera vmc brief --formula words` from a memory started with `init --grid off`. A second memory in the same project (`--dir .vmc-grid`, the grid on, never shown) snapped the same rounds with the same asked words, parts and note, so W's back and forth was measured too.
- **G:** the same words from a memory with the grid on.

**Binary.** `chimera-grid`, built from the build copy with the cube grid merged.

**Waiting for the user.** Before each call, `/api/ps` (a model kept more than 4 minutes means someone else used it), the user's chat list for a reply being written, and `/api/state` for network work. Every check found them idle. At the end the model was let go (`ab.py unload`).

**Harness changes** (in this folder):
- `ab.py`: arms W and G (`BRIEFED`, `WORDS_ONLY`, `GRID_OFF`, the measuring memory, `snap_into`). Each snap's cube regions and back and forth are kept in the log.
- `rerun.py`: runs A, W, G of each run in turn, whole runs only. No run starts once model time passes 3 hours or a run wouldn't end by `--stop`. Then the tables and the unload.
- `score2.py`: today's table beside last night's, with the grid's backs and regions, seesaws, breaks by today's rules, put-backs and unchanged builds.
- `replay_grid.py`: a run's kept states through a memory with the grid, without the model.
- `backforth.py`: each unasked back, the lines shown, the next request, note and changes.

**How to run it again:**

```
cd tests/vmc/ab
export VMC_AB_DIR=/a/folder VMC_AB_CHIMERA=/path/to/chimera-with-the-grid
python3 rerun.py --from <last night's folder> --runs 5 --stop 17:15        # A, W, G per run, then the tables
python3 replay_grid.py --arms A,B,B2 --runs 1-5                            # last night's arms through the grid
python3 score2.py --json $VMC_AB_DIR/results.json --md $VMC_AB_DIR/tables.md
python3 backforth.py --arms G                                              # what followed each BACK AND FORTH
python3 ab.py run --machine excavator --run 2 --arm G                      # one arm (picks up where it stopped)
```

**Files** (session scratch folder `vmc/ab2/`; a reboot can clear it):
- `runs/excavator-rN-{A,W,G}/`: every request, reply, build, render, check, snap and brief, and W's `snap-grid.json`.
- `replay/`, `logs/` (`rerun.log`, `waits.jsonl` (empty: nothing waited), one `.out` per arm), `results.json`, `tables.md`.
