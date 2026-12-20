# Mixxer (a Head built into Chimera)

[chimeraMX](https://github.com/wo1fs-1fx/chimeraMX), called Mixxer before its version 57, turns a song into an
audio-reactive 3D music visualizer (Blender inside, macOS on Apple silicon) and knows a lot about a song. This Head,
which keeps the old name, lets any chat reach it on a Mac that has it.

## What it needs

Chimera installs the Head by itself when it starts on a Mac with both of these:

- **The chimeraMX folder with its toolkit** (`agent/toolkit`), on the Desktop or in your home, Documents or Developer
  folder. It can be called `chimeraMX` (a clone), `chimeraMX-main` (GitHub's zip, unpacked) or `Mixxer`. If it is
  anywhere else, name it in `$MIXXER_HOME`.
- **The app built from it**: `ChimeraMX.app`, or `Mixxer.app` from before version 57, in that folder, `/Applications`
  or `~/Applications`. If it is anywhere else, name it in `$MIXXER_APP`.

**The public chimeraMX doesn't come with the toolkit yet** (version 57, December 2026). You can build and use the app
from it, but until a version has `agent/toolkit`, a fresh copy has nothing for this Head to run: Chimera doesn't
install the Head beside it, and says why in its log (`chimera.log` in the data folder).

## What to ask

Name the song in the words (a chat can attach only pictures to a Head). One job per message:

| Ask for | You get |
|---|---|
| "a music visualizer for Wraith with dark storm clouds and dither" | a 20-second draft MP4 around the first drop (about 3 to 9 minutes), and a silent moving preview |
| "... the whole song", "30 seconds", "from 0:40 to 1:05", "HD", "4K", "vertical", "square", "1080x1350" | that part, quality or size (2 hours at most) |
| "an album cover for Wraith with neon tunnels" (or poster, wallpaper, thumbnail, banner, a size, "at 1:05") | one frame as a picture |
| "what's the tempo and key of Wraith?", "analyse Wraith" | the answer, and a report (Markdown; JSON when asked) |
| "the beat grid of Wraith" (CSV), "a MIDI tempo map of Wraith", "... Audacity labels", "... as JSON" | the beat grid |
| "envelopes of Wraith at 60 fps", "kick and bass curves of Wraith" | per-frame curves as JSON, for pages and games |
| "the stems of Wraith", "an instrumental of Wraith", "the vocals of Wraith", "six stems of Wraith" | AAC (.m4a) files |

Songs are looked up by name in chimeraMX's Demo folder and the folders in `song-folders.txt` (beside this file; Chimera
keeps your edits). A transparent overlay is too big for a chat (ProRes 4444): make it with `mixxer` on the Mac.

## How it runs

`run.py` calls the `mixxer` toolkit (`agent/toolkit/mixxer`, guide in `MIXXER_TOOLS.md` there) once or twice per job,
with `--home` in this Head's cache (`plugin-cache/mixxer/home` in Chimera's data folder), so nothing is written in
chimeraMX's own folders (still called Mixxer, in your Library, Movies and Music); its runtime there (stem splitter,
beat tracker, weights) is linked in to be read. Jobs that open chimeraMX for a render or stems run one at a time on a
Mac; song facts don't wait for them.

Chimera runs it in its sandbox with `"network": "local-ports"`: no internet, your home folder hidden except the
folders its probe names (the chimeraMX folder, its app, its runtime, the song folders), and only two ports on this
Mac: the run's own (`CHIMERA_PORT`, where the chimeraMX it opens listens) and Ollama's 11434. Chimera's own ports,
other chimeraMX and Blender doors and Unix sockets are refused.

Lending: the Head is **not lent** to other people in the pool until you switch it on in Settings -> Heads (your own
computers use it either way). Lent, it gives each job up to 2 hours of this Mac's GPU, and the songs in its song
folders to whoever asks.

When Chimera stops a job (Stop, or 20 s before it gives up), the toolkit stops its render and closes its chimeraMX,
and the Head stops whatever is left on its port.
