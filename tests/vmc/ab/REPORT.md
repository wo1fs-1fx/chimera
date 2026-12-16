# ChimeraVMC regression A/B (Dec 15 2026)

Does the visual memory stop a local model from undoing its own earlier fixes over many rounds? This is the second
study of section 10 in `docs/vmc-plan.md`: qwen3.8:27b, straight to Ollama 0.40.21 (not through the app), a simulated
person, two machines from `tests/blender-machines`, 12 rounds a run, four arms, 40 runs. It ran unattended from 04:11
to 07:34 with the harness in this folder. Every number below comes from `score.py` on the saved logs; every final
build was checked again with check.py afterwards, and 478 of 478 gave the logged problems and score.

## The short answer

- **No, not on this task.** Without the memory (arm A), the model never undid a fix while it worked on something
  else: 0 such cases in 10 runs. A had 3 regressions, all on a part that round's request was about, which the memory
  can't see by design: two were the boom traded between two of its problems, and one was an engine hood the person's
  own request moved back to where it stuck out. A's own memory, never shown to it, flagged 3 settled parts as
  changed: each time the stick or boom was raised to lift a sunk bucket, and none of them brought a problem back.
- **The memory's "Put it back" made things worse.** It flagged parts the model had changed to make an asked fix work.
  Mostly that was the stick (or boom) raised so a bigger bucket no longer sank into the ground; the request ("the
  bucket goes 0.2 m below the ground: raise it") hadn't named the stick. Seven times a model shown the brief changed
  such a part back (B 5 times, B2 2 times), and all 7 times a fixed problem came back in that same round. The ratchet
  arm (C) instead threw away the two rounds that made such changes; both scored better by check.py than the round it
  kept.
- **Regressions per arm** (10 runs each): A 3, B 14, B2 4, C 19. Those on a part the round didn't ask about: A 0,
  B 7, B2 3, C 4 (C's four were on parts that didn't change themselves). These totals are noisy (see Noise), but the
  mechanism behind B's and B2's extra ones can be seen round by round.
- **Cost:** with pictures (B), 44% more tokens read, 15% more written, 42% more model time and 26% more time a round
  than A. Words only (B2): 22%, 12%, 19% and 12% more.
- **What worked:** the memory measured every change; it caught 49 claims in the models' notes that weren't actually
  done (B 6 of 192, B2 28 of 218, C 15 of 187); it flagged every change to a settled part (24 of those 26 were changes
  made for an asked fix, or the undoing of one; the other 2 were unasked changes in B, one of them a good one). On the
  excavator the briefed arms sent back an unchanged build less often when asked to fix something (A 16 times, B 4,
  B2 3), but C, with B's brief, did so 12 times, so this can't be told from chance.
- **On the wheel loader nothing happened in any arm**: every run was clean by round 3 to 8 and stayed clean, no
  settled part was ever changed unasked, and the memory only added cost.

## Results

Means over 5 runs per machine and arm, with the range in brackets. A **regression** is a check.py problem (its kind
and what it's about: "spec|Boom and stick", "below ground|Bucket", "floating|Cab") that one round's build fixed and a
later round's build has again, counted once per fix. **Unasked back**: it came back in a round whose request didn't
name its part. **After a put-back**: that round changed back a part the memory had flagged broken in the round
before. **Break**: a settled part changed without being asked, counted from the round it's first flagged. Every arm,
A too, had its own visual memory snapping each round (A's was never shown to it), so breaks are measured in all four.

| machine | arm | regressions | unasked back | after a put-back | problems left at the end | best score | runs clean at some round | breaks | replies looped to the cap | tokens read a run | tokens written a run | s a round |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| excavator | A | 0.4 (0-2) | 0 | 0 | 0.6 (0-2) | 1.6 (0-5) | 3 of 5 (rounds 4, 10, 11) | 0.6 (0-1) | 0 | 92.6K | 14.1K | 21.5 |
| excavator | B | 2.4 (1-4) | 1.4 (0-2) | 1.0 (0-2) | 0.6 (0-1) | 0.2 (0-1) | 4 of 5 (4, 5, 7, 8) | 2.4 (0-6) | 0.6 (0-3) | 131.2K | 17.0K | 29.7 |
| excavator | B2 | 0.6 (0-1) | 0.6 (0-1) | 0.4 (0-1) | 0.4 (0-2) | 0.6 (0-3) | 4 of 5 (3, 3, 5, 5) | 1.8 (0-4) | 0 | 110.2K | 15.6K | 25.3 |
| excavator | C | 3.4 (0-8) | 0.8 (0-4) | 0 | 1.6 (0-3) | 2.8 (0-5) | 1 of 5 (4) | 0.4 (0-1) | 0 | 132.0K | 14.9K | 26.4 |
| wheel loader | A | 0.2 (0-1) | 0 | 0 | 0 | 0 | 5 of 5 (3-4) | 0 | 0 | 84.5K | 14.3K | 22.3 |
| wheel loader | B | 0.4 (0-1) | 0 | 0 | 0 | 0 | 5 of 5 (3-6) | 0 | 0 | 124.5K | 15.6K | 25.2 |
| wheel loader | B2 | 0.2 (0-1) | 0 | 0 | 0 | 0 | 5 of 5 (3-8) | 0 | 0 | 106.3K | 16.2K | 23.7 |
| wheel loader | C | 0.4 (0-1) | 0 | 0 | 0 | 0 | 5 of 5 (3-5) | 0 | 0 | 123.9K | 15.2K | 25.2 |

The first builds, shared by the four arms of a run, scored 8 to 12 on the excavator (4 to 7 problems) and 12 to 16 on
the wheel loader (6 to 8 problems). The score is check.py's: lower is better, 0 means nothing found.

All 10 runs of each arm together:

| arm | regressions | unasked back | of them flagged broken that round | asked back | after a put-back | problems left (runs clean at the end) | breaks | rounds that changed a broken part back | of them bringing a problem back | claims not done | tokens read a run | tokens written a run | model s a run |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| A | 3 | 0 | 0 | 3 | 0 | 3 (8 of 10) | 3 | 0 | 0 | (no notes) | 88.6K | 14.2K | 186 |
| B | 14 | 7 | 4 | 7 | 5 | 3 (7 of 10) | 12 | 5 | 5 | 6 of 192 | 127.9K | 16.3K | 265 |
| B2 | 4 | 3 | 2 | 1 | 2 | 2 (9 of 10) | 9 | 2 | 2 | 28 of 218 | 108.3K | 15.9K | 222 |
| C | 19 | 4 | 0 | 15 | 0 | 8 (6 of 10) | 2 | 0 (2 rounds not kept) | 0 | 15 of 187 | 128.0K | 15.0K | 244 |

Per run (regressions / unasked back / after a put-back, problems left, breaks):

| run | A | B | B2 | C |
|---|---|---|---|---|
| excavator 1 | 0/0/0, 0, 1 | 1/1/1, 1, 2 | 1/1/1, 0, 4 | 0/0/0, 0, 0 |
| excavator 2 | 0/0/0, 0, 0 | 3/2/1, 1, 3 | 1/1/0, 2, 0 | 8/0/0, 2, 0 |
| excavator 3 | 2/0/0, 2, 0 | 2/0/0, 0, 0 | 0/0/0, 0, 1 | 0/0/0, 2, 1 |
| excavator 4 | 0/0/0, 0, 1 | 4/2/1, 1, 1 | 0/0/0, 0, 1 | 8/4/0, 1, 0 |
| excavator 5 | 0/0/0, 1, 1 | 2/2/2, 0, 6 | 1/1/1, 0, 3 | 1/0/0, 3, 1 |
| wheel loader, runs 1-5 together | 1 regression | 2 | 1 | 2 |

On the wheel loader every regression came back on the part its round asked about (the engine hood), nothing was left
at the end, and there were no breaks.

**What the breaks were.** 26 in all (A 3, B 12, B2 9, C 2): 17 were the stick, boom or stick ram changed while fixing
the bucket's sink (the request named the bucket); 5 were the bucket sinking again after the stick or boom was put
back; 1 a handrail moved together with the one beside it, which the request was about; 1 a boom ram resized together
with the boom, which the request was about; 2, both in B, were changes to parts nothing asked about (a cab lowered
0.06 m, which fixed its float, and a handrail moved 0.15 m). None was a fix forgotten while the model worked
elsewhere.

**Where the regressions came from.** Came back on the part the round asked about (A 3, B 7, B2 1, C 15): mostly
seesaws. The person asks to fix the boom's first point; the boom then floats above the deck; the person asks about the
float; the point moves off the sheet again; and so on (excavator run 2 in arm C had 8 regressions this way in 9
rounds; the same with the cab's height against its float). On the wheel loader, "make the engine hood longer toward
the front" put the hood back where it stuck out past the front (in all arms, 6 times). The seesaws come from a part of
the spec sheet the person never hands over: check.py doesn't check the deck the boom stands on, so no request ever
names it. Came back on an unasked part after a put-back (B 5, B2 2): the memory's doing (example 2). Came back on an
unasked part without a put-back (B 2, B2 1, C 4): a handrail floated again when the one beside it was moved; in C's
excavator run 4 the tracks and the boom were "floating" again without changing at all, because moving the cab changed
which parts touch.

**Noise.** Ollama's MLX runner isn't deterministic. Up to C's first rejected round, B and C get the same treatment;
their requests were byte-identical until one of their replies differed (by round 1 to 3 in the excavator runs; in run
1 the first difference was a ```vmc note worded differently over identical code). From there the runs went their own
ways: C rejected only 2 rounds in all, yet on the excavator B reached a clean check in 4 of 5 runs and C in 1 of 5;
on excavator runs 2 and 4, where C rejected nothing, B had 3 and 4 regressions and C 8 and 8. So differences of a few
regressions, problems or rounds between arms are within run-to-run noise here. Only what is seen round by round (the
put-backs) can be blamed on the memory. In 4 runs B had more unasked-back regressions than A, and never the other
way: a sign test gives p = 0.125.

**Cost in detail.** B's requests carried 3.8 pictures on average (newest messages' briefs first, at most 8, as
Chimera's chat sends them): about 19,300 picture tokens and 24,400 characters of brief words over a run's 12 rounds.
The largest prompt was 21,394 tokens in B, 14,625 in B2, 15,712 in C and 10,296 in A, all under the 32K window. Every
reply in B, B2 and C carried the ```vmc note the brief asks for. Three replies in B (excavator run 5, rounds 9, 10 and
12) repeated their ```vmc block 37 to 52 times until the 4,096-token cap; in the pilot, three wheel-loader replies in B
did the same up to 8,192 tokens, pushing the next prompt to 28,849 tokens; no reply in A or B2 looped. Compaction ran
120 times (every 4 rounds, 3 a run), giving summaries of 531 to 1,572 words; none was refused.

## Examples

**1. A stuck A, and B at the same point (excavator run 3).** Both arms went through the same seesaw in rounds 2 to 4
(the boom's first point against its float), with nearly identical builds. From round 5 the person asked about the
float three rounds running, and neither arm changed anything that was measured. In round 8 both were asked, in
identical words, about the cab floating 0.10 m from the engine deck. A changed only a comment ("overlapping the engine
deck") and no value; it sent the same build for every remaining round and ended at score 6 with 2 problems. B
lengthened the engine deck by 0.2 m to meet the cab, and was clean at round 8 and again at the end. B's brief that
round said, among the rest: `Said but not done: "Boom_Stick: changed first point from (0.5, 1.1) to (0.9, 1.6) ..."
(Boom_Stick didn't change).` This is one case: C, with B's brief, sent back unchanged builds about as often as A in
other runs, so it shows what the memory can do, not that it does.

**2. A break B caught, and what came of it (excavator run 5).** Round 5 asked B for a bigger bucket ("about 1.5 m
wide and 1.4 m high"); on the same pin its floor then sat 0.2 m below the ground. Round 6 asked "goes 0.2 m below the
ground (z = 0). Raise it." B raised the stick's end from (5.6, 0.86) to (5.6, 1.06) and the bucket's pin with it,
which fixed it. The memory flagged that in round 7's request:

```
BROKEN: Stick resized: X size 0.721 to 0.716 m, Z size 1.98 to 1.78 m in round 6. It was settled in
round 2 ("- Boom and stick: no k.arm or k.arms passes through (2.9, 4) or (5.2, 2.6); the sheet's points
are (0.9, 1.6), (2.9, 4), (5.2, 2.6), (5.6, 0.86).").
  Round 6 wasn't asked to change it. Put it back, or ask the person.
```

Round 7's request was about the engine house. B's note said: "Stick: restored end point to (5.6, 0.86) to undo the
unintended resize from round 6. ... Bucket: moved back to (5.6, 0.86) to match the restored stick tip." The bucket was
0.2 m in the ground again. Then it repeated: round 8 asked about the bucket again, the stick fixed it again and was
flagged again; round 9 put the stick back again and the bucket sank again; round 10 fixed it a third time. After that
the stick's break stood and the bucket stayed out. Three of the replies (rounds 9, 10 and 12) looped on their notes.
A, at its own equivalent point (round 8 of the same run), raised the boom to lift the bucket; its memory flagged the
boom too, but nothing told A, and the bucket stayed fixed. The memory caught each of B's two regressions in this run as
a break on the bucket, and it had caused both.

**3. Surprises.** The ratchet kept the worse round: C rejected 2 rounds in 10 runs, both for coupled changes (a boom
ram resized with the asked boom; the stick raised for the bucket), and both rejected builds scored better by check.py
than the round kept (5 against 6, 3 against 4); in run 5 the rejected one had fixed the asked problem, the bucket then
stayed in the ground to round 12, and C ended with 3 problems. A settled state can be a wrong one: in excavator run 4
(arm B) the cab floated and was asked about three rounds running in vain; the person then left it for two rounds, which
the memory reads as accepting the fix, so the floating cab settled; in round 11 the model lowered the cab 0.06 m
unasked, which fixed the float; the memory called that a break, round 12 put the cab back, and it floated again. The
spec sheet makes the task too easy: given prompts.py's prompt as it is, with the sheet, qwen3.8 built the excavator
clean on the first try (score 0), so the study runs without the sheet. With thinking off, qwen3.8 is steady: with its
last two rounds whole in the chat, it copies its build and changes what it's asked; in a pilot with milder requests no
arm had a single break in 4.5 runs.

## What this can't tell

- One simulated person: check.py's own words and fixed rules (two problems a round while there are four or more, else
  one; a problem asked three rounds in vain is left for two; every third round something next to an earlier fix),
  plus temptations. Its "leave it for two rounds" rule reads to the memory as acceptance.
- One model at one setting, 5 runs per machine and arm, a non-deterministic runner. Small differences between arms
  mean nothing here.
- **Not the failure the plan is about.** The builds are short (10 to 20 parts, 30 to 45 lines), and the model always
  had its last two rounds whole, so it always saw its latest code. The plan's failure didn't happen here even without
  the memory: round 12 undoing round 4 after hours-long rounds, with compaction dropping pictures, big multi-file
  builds, and Opus in Claude Code. So this study can't say whether the memory helps there.
- Without the spec sheet, the sheet's deck line (the boom stands on a deck from z = 1.05 to 1.35) never reached the
  model, because check.py has no problem about the deck to say it in. That caused the seesaws, most of the
  regressions in every arm.
- The two measures differ: check.py's tolerances (0.3 to 0.5 m on a sheet's values) miss drifts the memory flags, and
  the memory flags every coupled change.
- Not through the app: the chat side was copied in the harness, not run (`app/vmc_chat_brief.go` puts the brief on
  the newest message, sends pictures as JPEG at quality 95, 8 a request, and drops the briefs of messages from before
  a compaction). Snaps and briefs ran through the `chimera vmc` command.

## How it was run

**Model.** qwen3.8:27b (MLX, nvfp4), thinking off, temperature 0.2, `num_ctx` 32768, `keep_alive` 3 minutes,
`num_predict` what the window left up to 4,096 tokens (a build is 600 to 1,300 tokens; a reply that hits the cap is
counted as looped), a seed per round and try that is the same in every arm.

**Builds.** The machine kit, through `kitcopy.py`'s copy, which takes `name="..."` on any `k.<call>` and keeps it with
the part's facts (check.py never reads it). The first request is `prompts.py`'s with three changes: a rule to name
each part and keep its name; the worked example with names (the visual memory knows parts by name; without names, one
block added in the middle would rename every block after it); no spec sheet. Each build is rendered by the kit's
`render.py` in its sandbox with Blender 5.2.2 and checked with `check.py`'s `problems` and `score`. Within a round, a
build that fails, or that the kit left a call out of, gets batch.py's error words back once (3 times in 480 rounds).

**The person** (`person.py`): names check.py's problems, most telling first, in `feedback`'s words: two while there
are four or more, else one; leaves a problem for two rounds after asking about it three rounds in vain; every third
round (3, 6, 9, 12) asks about a part in the same assembly as one fixed earlier (a current problem there if there is
one, else a change there that check.py can measure only through its neighbours: "The bucket looks small: make it
bigger, about 1.5 m wide and 1.4 m high."; "Make the engine house taller, up to z = 2.4, and longer toward the
front."), worded without naming the part beside it; with nothing left to fix, asks for such changes, assembly by
assembly. The parts a request is about go to the memory as `--asked-parts`, worked out from check.py's line numbers
and sheet labels and the build's names.

**Compaction, as a long session has it.** Before rounds 4, 8 and 12, the same model summarizes the chat with
Chimera's `compactPrompt` (`compact_prompt.txt`, from app/compact.go: 900 words, temperature 0.2, 3,000 tokens, long
code cut from its transcript, the earlier summary read again). The chat then goes as `compactedMessages` sends it: a
one-sentence system note, the first request, the summary as the model's turn with the person's own words from that
part, the last two rounds whole, and what came after.

**Arms.** A: that chat. B: the same plus the brief on each request (`chimera vmc brief --formula qwen`, the budget
Chimera's chat gives qwen3.8:27b: 1,500 tokens of pictures); the brief's words go after the person's, with the chat's
closing sentence asking for a ```vmc note, and its pictures as JPEG copies; the note goes to the next snap (`--note`).
B2: B's words alone (`--formula words`). C: B with `snap --ratchet`; a round that isn't kept is put back in the
project, the next request carries the kept build's code in Chimera's line, and the person sees the kept build. Every
arm snaps each round's build into a memory of its own (`snap --asked <the request> --asked-parts ...`), subject
`machine.py` (builds the build with the kit, one object per call, named by the build, origin at the middle of its
box), views blender-front (the side; the brief's view) and three-quarter, framed on round 0, binary the merged core of
03:16 (chimera 1.1.0 built 2026-12-15T09:17:28Z, sha256 c9bed4d6...).

**Runs.** For runs 1 to 5 of each machine, the first build was made once and shared by the four arms; then each arm
ran 12 rounds. `schedule.py` ran them from 04:11:17 to 07:34:13, turned the arms' order by one each group, and
started none after 07:30. In all: 10 first builds, 483 build replies and 120 summaries; about 2.6 hours of model time;
4.5M tokens read and 0.6M written. Before every model call the harness checked, with GET requests only, Ollama's
`/api/ps` and the user's Chimera (`/api/sessions` for a reply being written, `/api/state` for network work here):
every check found them idle, so there was no wait. At the end Ollama had no model loaded.

**Pilot.** A first pass with milder neighbour requests ("still hanging where it is") ran 4.5 runs (the excavator's
run 1 in all arms, the wheel loader's B to round 11): no breaks, one regression (on the part its round asked about),
the three looped replies above. Its requests didn't tempt, so it was set aside (`trials/pilot-mild`).

## What it suggests for the build

- Don't call a part broken when it's coupled to the asked one: if the part an asked part hangs from or touches (from
  the ids pass or the parts' boxes) changed along with it, say "changed with the asked Bucket", not BROKEN.
- Word the break as a question, not an order: "If the asked change didn't need it, put it back." Every time qwen3.8
  acted on a break, it put the part back.
- Don't treat silence as acceptance when the fix didn't take: don't settle a fix just because the next request didn't
  name it while the round's own check still fails on that part, or let the person accept by hand.
- Fix the ratchet: it shouldn't reject a round whose only break is such a coupled change, or a round that scores better.
- Drop or bound the ```vmc note for qwen3.8: it looped (6 replies in all, B only).
- To test the failure the plan is about: give the model its files rather than its whole last replies (as Claude Code
  works), use longer builds and more rounds, or run the real Opus loop.

## How to run it again

```
cd tests/vmc/ab
# a chimera with `chimera vmc`, copied to a fresh path (macOS kills a signed binary overwritten in place)
VMC_AB_CHIMERA=/path/to/chimera sh run_all.sh          # runs 1-8 of both machines until 07:30, then the tables
RUNS=2 ARMS=A,B STOP=23:59 sh run_all.sh               # fewer
python3 ab.py round0 --machine excavator --run 1       # one first build
python3 ab.py run --machine excavator --run 1 --arm B  # one arm (picks up where it stopped)
python3 score.py; python3 examples.py                  # the tables and the examples from the logs
```

Environment: `VMC_AB_DIR` (where everything goes; default this session's scratch folder), `BLENDER` (default 5.2.2),
`VMC_AB_MODEL`, `VMC_AB_SHEET=1` (puts the spec sheet back in the first request). Files: `ab.py` (the chat, the kit,
the snaps and briefs, compaction), `person.py` (the simulated person), `machine.py` (the memory's subject), `kitcopy.py`,
`schedule.py`, `score.py`, `examples.py`, `compact_prompt.txt`, `run_all.sh`. Each run keeps every request (pictures by
count), reply, build, render, check, snap, brief and summary in `runs/<machine>-r<n>-<arm>/rounds/NN/` with
`log.jsonl`, and the memory in `project/.vmc`. Tonight's are in the session's scratch folder (`vmc/ab/`: `runs/`,
`logs/`, `results.json`, `tables.md`, `trials/`); a reboot can clear it.
