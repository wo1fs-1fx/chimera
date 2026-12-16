# chimera-vmc: Chimera's visual memory in Claude Code

Long visual work in Claude Code (a machine modelled in Blender over a dozen markup rounds, a web page over many
rounds of feedback) goes wrong late: after a few compactions the summary no longer says why the boom is 2.60 m,
and a later fix puts it back to 2.90. ChimeraVMC keeps the history on disk, where no compaction reaches it: the
same renders every round from cameras frozen at the start, what each round changed, measured part by part, and
the fixes you accepted (**settled**: asked for in one round, not marked again in the next). A later round that
changes a settled part without being asked is caught. The `chimera vmc` command keeps it; Claude only reads it.

This folder holds:

| File | What it is |
|---|---|
| `SKILL.md` | The skill: when Claude starts the memory, the round loop around `chimera vmc snap`, how to read the brief, what to do when a settled part broke. |
| `hooks/vmc-after-compact.sh` | A hook that runs after every compaction and tells Claude where the brief is, what broke, and what has gone back and forth between rounds. |
| `hooks/settings-snippet.json` | The hook's entry for `~/.claude/settings.json`. |
| `scripts/vmc_markup.py` | Takes what you drew on one panel of a marked-up round sheet and puts it back in that render's pixels, for `chimera vmc snap --markup`. |
| `machine-modeling-snippet.md` | A section to paste into the blender-machine-modeling skill: where each `chimera vmc` call goes in its round loop. |
| `tests/` | Tests for the hook, for `vmc_markup.py`, and for the commands in these files, run against a real `chimera vmc`. |

## What it needs

- **Chimera with `chimera vmc`**, on this Mac. Check without running it: `grep -aq 'chimera vmc' /Applications/Chimera.app/Contents/MacOS/chimera && echo yes`. No "yes" means the app is older than the visual memory: rebuild it first. Don't try `chimera vmc help` on an older one: it doesn't know `vmc` and starts the app instead, opening its window (or quitting an older copy that's running). Always run it as `chimera vmc …`: the program on its own starts the app.
- **Blender** for `.blend` files, Blender scripts and 3D models (the one the project is built with), and **Google Chrome** for pages: Chimera renders the pictures with them.
- **Python 3 with numpy and Pillow** for `vmc_markup.py`, as the machine-modeling skill's tools need.
- **Claude Code.** The hook is a POSIX shell script; it was tried on macOS with `sh` (bash) and `dash`.

## Install

Nothing here installs itself. From the Chimera repository's folder:

1. **The skill.** Copy this folder into your skills:

   ```sh
   mkdir -p ~/.claude/skills
   cp -R tools/claude-code/chimera-vmc ~/.claude/skills/chimera-vmc
   ```

   Claude Code uses it on its own for long visual work (its description says when), and you can ask for it by name.

2. **The hook.** Add the entry in `hooks/settings-snippet.json` to the `hooks` of `~/.claude/settings.json`: a `SessionStart` entry with the matcher `compact`, running `sh "$HOME/.claude/skills/chimera-vmc/hooks/vmc-after-compact.sh"`. Edit the file by hand (keep everything already in it), or run this, which keeps a copy of the file as it was and adds the entry only once:

   ```sh
   cp -n ~/.claude/settings.json ~/.claude/settings.json.before-vmc 2>/dev/null
   python3 - <<'EOF'
   import json, os
   path = os.path.expanduser('~/.claude/settings.json')
   settings = json.load(open(path)) if os.path.exists(path) else {}
   snippet = os.path.expanduser('~/.claude/skills/chimera-vmc/hooks/settings-snippet.json')
   entry = json.load(open(snippet))['hooks']['SessionStart'][0]
   starts = settings.setdefault('hooks', {}).setdefault('SessionStart', [])
   if entry not in starts:
       starts.append(entry)
   with open(path, 'w') as f:
       json.dump(settings, f, indent=2)
       f.write('\n')
   EOF
   ```

   Then `/hooks` in Claude Code lists it under SessionStart. After a compaction (yours with `/compact`, or Claude Code's own), Claude gets two or three lines like these before anything else:

   ```text
   Visual memory: /Users/you/Desktop/TL40/renders/vmc/brief.md (round 12 of renders/vmc_state.blend, written 20 minutes ago). Chimera wrote it from fixed renders of the work, not from this conversation, so it still has what the summary may have lost: the fixes the person accepted (settled parts), what each round changed, and what's still open.
   Read it, and its pictures in the same folder (brief-1.png, brief-2.png), before you change anything, and don't change a settled part unless the person asks. The chimera-vmc skill has the round loop.
   ```

   followed, when the brief says a settled part broke or part of the model went back and forth between rounds (the cube grid's BACK AND FORTH lines), by those lines word for word. It prints nothing in a folder without a visual memory. It looks in the working folder and the folder the session started in (each one's `renders/vmc` and `.vmc`), the folders above them up to your home folder, and if none of those has one, one and two levels below (never below your home folder itself, never through a link, the second level only in small folders), so it stays quick: 7 to 14 ms from inside a project on this Mac, and 20 to 65 ms (under 100) from the top of a made-up folder of 300,000 files. When it finds more than one, the newest brief wins. To point it at a folder of your own, add the folder to the command: `sh "…/vmc-after-compact.sh" ~/Desktop/TL40`.

   To also have it on a new session in a project that has a memory, make the matcher `compact|startup|resume`.

3. **For machine work (optional).** Paste the section in `machine-modeling-snippet.md` into the blender-machine-modeling skill's `SKILL.md` (wherever that skill is installed), after its section 6, so its round loop names each call.

Claude runs Chimera by its full path. To type `chimera vmc` yourself, add to `~/.zshrc`:
`alias chimera=/Applications/Chimera.app/Contents/MacOS/chimera` (and always with `vmc` after it).

## Try it on a test folder

A picture is the quickest subject: it needs no Blender, and a round takes a fraction of a second.

```sh
C=/Applications/Chimera.app/Contents/MacOS/chimera
mkdir -p /tmp/vmc-try/renders && cd /tmp/vmc-try
cp ~/Desktop/some-picture.png renders/state.png       # any PNG or JPEG
"$C" vmc init /tmp/vmc-try --subject renders/state.png --dir renders/vmc
"$C" vmc brief /tmp/vmc-try --dir renders/vmc --formula claude --tokens 3000
cp ~/Desktop/another-picture.png renders/state.png    # "the work changed"
"$C" vmc snap /tmp/vmc-try --dir renders/vmc --asked "make it brighter" --note - <<'EOF'
made the sky brighter
EOF
echo "exit $?"                                          # 0; 3 would mean a settled part broke
cat renders/vmc/brief.md
sh ~/.claude/skills/chimera-vmc/hooks/vmc-after-compact.sh    # what Claude gets after a compaction
```

A snap with nothing changed and nothing new asked makes no round, and says so. Then start Claude Code in
`/tmp/vmc-try`, type `/compact`, and the hook's lines are the first thing Claude sees after it. When you're done:
`rm -rf /tmp/vmc-try`.

## Remove it

1. Take the `SessionStart` entry out of `~/.claude/settings.json` (or put back `~/.claude/settings.json.before-vmc`, if nothing else changed since).
2. `rm -rf ~/.claude/skills/chimera-vmc`, and the pasted section from blender-machine-modeling's SKILL.md if you added it.
3. The visual memories stay in your projects (`renders/vmc/`, `.vmc/`) until you delete them. Each keeps a copy of the subject from every round (a machine's `.blend`: tens of MB a round), so `du -sh renders/vmc` before keeping one for long.

## Good to know

- **The memory's state is a copy saved for it,** at rest for a rigged machine, so posing the model for a photo never reads as a change. The skill says when.
- **Matched cameras with a lens shift.** `camera_match.py solve --free-pp` gives a camera a lens shift. Check the first round's camera views (`chimera vmc show ~/Desktop/TL40 --dir renders/vmc --round 0 --out /tmp/vmc-round0.png`) against your compare renders; if they're offset, the renderer didn't keep the shift, and markups won't line up with Chimera's views: leave `--markup` out until it's fixed.
- **The whole `_edits.png` never goes to `--markup`.** Chimera reads a markup as strokes over one of its views, and a round sheet's red panel labels and other panels would land on the wrong parts. `vmc_markup.py` takes one panel's strokes out.
- **Tests**, from this folder, each in a temporary folder of its own:
  - `python3 -I tests/test_hook.py <a chimera binary with vmc>`: the hook, on real visual memories of pictures, and timed on a big made-up folder.
  - `python3 -I tests/test_vmc_markup.py [--compare-sheets <the machine skill's scripts/tools/compare_sheets.py>]`: strokes put back where they were drawn, on a real round sheet too.
  - `python3 -I tests/test_docs.py <a chimera binary with vmc> [--blender <a Blender>]`: every command in SKILL.md and this README, read out of them and run, the settings step in a made-up home folder, and machine-modeling-snippet.md's code (in Blender too).
