# Heads: tools the whole pool can call

A **Head** is a tool installed on one computer that anyone in the Chimera pool can use. Chimera has
many heads — that's the point. Perspective's studio shadows on a laptop, an image generator in
ComfyUI on an Nvidia PC, Hunyuan3D meshes on a Mac Studio: each one lives where its models and programs
are, and the pool routes requests to it. The person asking needs nothing installed.

When someone asks for what a Head makes, Chimera prefers the Head over an AI model — a deterministic
tool that does one job well beats a general model guessing (a real shadow render beats an image model's
idea of a shadow). Star ratings decide between Heads that fit a job about as well, and **the Head's owner
earns credits for bridging the gap**: half the run's charge again, never less than 0.1 per run for
someone else, plus 1 credit each time someone else rates the result 4 or 5 stars.

(Technically a Head is a *plugin*: its folder holds a `plugin.json`, and the code and API say
`plugin`. Same thing.)

**Make one without code:** Settings → Heads → **Make a Head** turns a program or a server on your computer
into a Head from a form, and **Try** runs it there before the pool sees it. The step-by-step guide, with
examples and fixes for common problems, is [MAKE-A-HEAD.md](MAKE-A-HEAD.md).

## Install one

1. Settings → **Heads** → **Open heads folder** (`~/Library/Application Support/Chimera/plugins/` on a
   Mac, `%AppData%\Chimera\plugins\` on Windows).
2. Copy the Head's folder in (for example `comfyui-image/`).
3. Within a minute **Tools** lists it. If it says *Can't run here*, the note says what's missing — usually
   a server to start or a program to install. Check by hand with `python3 <folder>/run.py --probe`.
4. Leave **Let the pool use my Heads** on and press **Connect**. (Lending needs Ollama running with at
   least one shared model, for now. The fastest shared model also reads each job's options from the
   request, on this computer, so keep a small fast one shared.)

Heads run **sandboxed**: no internet, your home folder hidden except the Head's own folder and the
folders its probe asks for, writes only into a throwaway folder and the Head's cache. A Head that
declares `"network": "localhost"` may talk to servers on your own computer (ComfyUI, a model server) —
on a Mac still nothing beyond the computer, and never Chimera's own interface or hub; on Linux that means the
normal network, so the log says so. `"network": "local-ports"` is narrower: on a Mac the Head reaches only its
run's own port (`CHIMERA_PORT`, a free port Chimera picks for each run, where a server the Head starts itself
listens) and the ports it lists in `local_ports` (say Ollama's 11434), and no Unix sockets, so it can't drive a
Blender, chimeraMX or other app's door that happens to be open. A Head with network access gets `CHIMERA_PORT` either
way. **Lend** beside each Head under Settings → Heads keeps a single Head to your own computers while you lend
the rest; a Head whose `plugin.json` says `"lend": false` starts that way (Chimera's own Mixxer Head does: lent,
it gives each job up to 2 hours of your GPU and the songs in its song folders).

Chimera brings one Head of its own: **Mixxer** (`app/heads/mixxer`), which it installs by itself when it starts
on a Mac with [chimeraMX](https://github.com/wo1fs-1fx/chimeraMX) (called Mixxer before its version 57): the folder
with its toolkit (`agent/toolkit`), and the app built from it. The public chimeraMX doesn't come with that toolkit
yet, so a fresh copy isn't enough (see the Head's [README](../app/heads/mixxer/README.md)). Delete the Head's folder
to remove it for good.
Windows has no sandbox Chimera trusts, so Heads are off there by default; the owner can allow them
anyway under Settings → Heads → **Run Heads without a sandbox on this computer** (then a Head runs with
your normal permissions — install only Heads you trust). That's the switch for an Nvidia PC that hosts
ComfyUI for the pool.

## The Heads in this folder

| Folder | What it does | Needs on that computer | Input |
|---|---|---|---|
| `TEMPLATE/` | A skeleton to copy for a Head written by hand (it returns a text file until you change it) | — | either |
| `zimage-mac/` | Pictures from words, or a new version of an attached picture that keeps its layout, with **Z-Image Turbo** run by mflux on a Mac's GPU. No server: each job runs mflux and exits | `uv tool install mflux` and `hf download Tongyi-MAI/Z-Image-Turbo` (32.9 GB), or in Chimera on a Mac: Models → Browse → Picture and 3D tools → Install (it adds the Head too) | words or picture |
| `comfyui-image/` | Pictures from words via ComfyUI's API (SD 1.5 / SDXL / Flux, any checkpoint you have; or your own exported `workflow_api.json`) | ComfyUI running (default `http://127.0.0.1:8188`) with a checkpoint | words |
| `hunyuan3d-mac/` | A **textured** 3D model (GLB with a PBR material) from one picture with Hunyuan3D 2.1 on a Mac's GPU, plus a turntable preview picture. No server: each job runs the model and exits | The Hunyuan3D 2.1 Mac port, from `scripts/chimera-studio-install.sh` (`SKIP=image,music,tts,vision,planner` for just this). For untextured shapes only (what game assets use), Models → Browse → Picture and 3D tools → Install in Chimera on a Mac does it, Head included | picture |
| `rig-transfer/` | A rigged, animated, painted GLB for three.js (20 animations) from a front picture of a character standing like its template's mannequin, with a viewer page (see its README). It comes with its template, `open-male`, built from Quaternius's CC0 packs | In Chimera: Models → Browse → Picture and 3D tools → Rigged characters → Install, which installs Blender 5.2.5 and Hunyuan3D first when they aren't there (on a Mac, or a Windows or Linux PC with an NVIDIA card). By hand: Blender 5.0 or newer, and this computer's Hunyuan3D 3D shapes | picture |
| `hunyuan3d-mesh/` | A 3D mesh (GLB/OBJ) from one picture via Hunyuan3D 2's API server, optionally textured. For Nvidia PCs | `python api_server.py --port 8080` from the Hunyuan3D-2 repo (`--enable_tex` for textures) | picture |
| `zimage-win/` | Pictures from words, or a new version of an attached picture, with **Z-Image Turbo** run by diffusers on a Windows or Linux PC's NVIDIA card. No server: each job starts the tool's own Python and exits | In Chimera on that PC: Models → Browse → Picture and 3D tools → Install (a Python with PyTorch for CUDA, the 33 GB model, the Head), then on Windows Settings → Advanced → Heads → Run Heads without a sandbox (on Linux, `sudo apt install bubblewrap` sandboxes it instead, with the card passed in) | words or picture |
| `hunyuan3d-win/` | An untextured 3D model (GLB) from one picture with Hunyuan3D 2.1's shape model on a Windows or Linux PC's NVIDIA card. No server: each job starts the tool's own Python and exits | In Chimera on that PC: Models → Browse → Picture and 3D tools → Install (Tencent's code, a Python with PyTorch for CUDA, the 8 GB shape model, rembg's model, the Head), then Run Heads without a sandbox on Windows, or bubblewrap on Linux | picture |
| `trellis-3d/` | A **textured** 3D model (GLB: colours, metal, roughness and bumps, 20,000 triangles) of the object in one picture, with **TRELLIS.2** through ComfyUI, its colours brought to the picture's, plus four views of it | In Chimera: Models → Browse → Picture and 3D tools → 3D models with textures → Install: a ComfyUI of Chimera's own, started for a job and stopped after, and 9 GB of models (on a Mac with macOS 14 or newer, or a Windows or Linux PC with an NVIDIA card). Or your own ComfyUI on port 8188 with the same models (see its README) | picture |
| `room-3d/` | What a picture shows (a room, a street, a landscape) as a 3D scene (GLB): each thing in it a textured model of its own, put where the picture has it, with renders of it. A long job (see its README) | In Chimera: Models → Browse → Picture and 3D tools → 3D scenes from a picture → Install (29 GB more; it installs the row above and Blender first), and a model in Ollama that reads pictures. Or your own ComfyUI on port 8188 with its models | picture |
| `dust-3d/` | A 3D model (GLB) of an object from words or one picture: **Dust** (Sandflow) writes it as a Sand3D program of named parts in real sizes, and Blender builds it, with a preview. The program comes back too, to change a number and build again. Not for creatures, animals or people (see its README) | On a Mac with Apple silicon: Dust 9B or 4B as GGUF files (for non-commercial use only), llama.cpp's `llama-server`, Sand3D 1.7 and Blender 4.5 or 5.2, and 8 to 13 GB of free memory while it runs. Where Chimera's Models → Browse → Picture and 3D tools has **3D models from words**, its Install gets them all, the Head too | words or picture |
| *(not in this folder)* `perspective-shadow/` | Studio shadows for pictures of machines (Perspective in Blender) — its source isn't in this repository | Blender 5 + Perspective | picture |

`hunyuan3d-mac` ran for real on a Mac Studio through Chimera's sandboxed runner. The other two reference
Heads were tested through that runner against servers that speak the same API; they have **not** been
run against real ComfyUI / Hunyuan3D yet. If one trips on your
setup, run it alone (below) and [open an issue](https://github.com/wo1fs-1fx/chimera/issues) with the output.

### ComfyUI notes

- The default graph is plain text-to-image and suits SD 1.5 / SDXL checkpoints. For Flux or a tuned
  pipeline: in ComfyUI, enable dev mode, build your graph, **Save (API format)**, and put it next to
  `run.py` as `workflow_api.json`. Placeholders are filled wherever they appear as values:
  `{{prompt}} {{negative}} {{seed}} {{steps}} {{cfg}} {{width}} {{height}} {{count}} {{checkpoint}}`.
- `COMFYUI_URL` and `COMFYUI_CHECKPOINT` can be set in the environment Chimera is launched with
  (`launchctl setenv COMFYUI_URL http://127.0.0.1:8188` on a Mac before opening it).
- This is where an **Nvidia PC** shines: SDXL and Flux with CUDA are several times faster than on a Mac,
  and that computer's Head serves the whole pool.

### Pictures on a Mac (`zimage-mac`)

- Install [mflux](https://github.com/filipstrand/mflux) with `uv tool install mflux` and the model with
  `hf download Tongyi-MAI/Z-Image-Turbo`, then copy `heads/zimage-mac/` into the heads folder. Until every
  file is there it says the model is still downloading. Elsewhere: set `MFLUX_BIN` or `HF_HUB_CACHE`.
- Words make a picture (1024×1024 unless a shape or size is asked for). A picture attached is reworked
  instead, keeping about 40% of it unless asked otherwise ("keep it close", "only small touches").
- It needs about 13 GB of free memory at least: with less than 36 GB free it runs the model in 8-bit,
  with less than 22 GB in 4-bit, and below 13 GB it refuses rather than swap.

### Hunyuan3D on a Mac (`hunyuan3d-mac`)

- Install the model with `SKIP=image,music,tts,vision,planner bash scripts/chimera-studio-install.sh`
  (about 26 GB of weights; it also fetches rembg's u2net model, which the Head needs offline). Then
  copy `heads/hunyuan3d-mac/` into the heads folder. Another place: set `HUNYUAN3D_MAC_DIR`.
- A job: cut the object out of its background (rembg), build the shape, free that model, paint a PBR
  texture, render a 4-view preview. Back come `<name>_textured.glb` (about 40,000 faces; the paint
  step remeshes) and `<name>_preview.png`. `texture: false` returns the raw, denser grey mesh.
- Texturing runs the port's **Safe** preset (6 views at 256 px, 2048 px texture) on every Mac, however
  much memory it has: the finer presets need flash attention, which Apple's GPUs don't have. A CUDA
  PC with `hunyuan3d-mesh` can paint finer textures.
- On a Mac Studio (M3 Ultra, 96 GB), sandboxed, nothing else loaded: about 3 minutes with texture
  (shape 1m40s at octree 256 / 30 steps including ~15 s of model loading, texture about 1 minute)
  and about 1 minute without (octree 192 / 20 steps). It peaks at about 24 GB; with a big Ollama model
  loaded at the same time (gpt-oss:120b is ~65 GB) macOS pages and the job slows down a lot.
- No network at all (no `"network"` field): the Head talks to no server, so it isn't affected by the
  localhost sandbox bug. The last job's log is kept in Chimera's `plugin-cache/hunyuan3d-mac/last-job.log`.
- Hunyuan3D 2.1's community licence doesn't cover the EU, the UK or South Korea.

## Try a Head alone (exactly as a worker runs it, sandbox included)

```sh
# words only
echo '{"options":{"width":768},"request":"a red car at sunset","return":"files"}' \
  | /Applications/Chimera.app/Contents/MacOS/chimera --plugin-test ~/Library/Application\ Support/Chimera/plugins/comfyui-image --plugin-out /tmp/out

# with a picture
python3 -c 'import base64,json,sys; print(json.dumps({"image":{"name":"chair.png","data_base64":base64.b64encode(open(sys.argv[1],"rb").read()).decode()},"options":{},"request":"a 3d model of this","return":"files"}))' chair.png \
  | /Applications/Chimera.app/Contents/MacOS/chimera --plugin-test ~/Library/Application\ Support/Chimera/plugins/hunyuan3d-mesh --plugin-out /tmp/out
```

## Write one

Most Heads don't need code: see [MAKE-A-HEAD.md](MAKE-A-HEAD.md). Write one by hand when the tool needs
logic between calls. Copy `TEMPLATE/`, rename the folder to your id, edit `plugin.json` and fill in
`run()` in `run.py`. Settings → Heads → **Try** runs it there once.

`plugin.json`:

| Field | Meaning |
|---|---|
| `id` | `^[a-z0-9][a-z0-9-]{1,47}$`, unique in the pool |
| `name`, `summary` | Shown to people; also matched against requests (the name weighs most) |
| `when_to_use`, `tags`, `task_kinds` | Matched against requests. The fastest model also reads `when_to_use` to decide whether a words-only request is a job for this Head, so write the cases in the words people use |
| `when_not_to_use` | Shown in the Library ("Not for: …"). A word of a request found here, and nowhere in the fields above, counts against the Head, so name the near misses in the words people use ("whole scenes or rooms"). Words in brackets don't count: use them to say who does it instead ("(a 3D model Head does those)") |
| `accepts` | MIME types of a picture the Head takes (`image/*` works). **Empty = words only**, no file needed |
| `optional_input` | `true`: works both with a picture and from words alone |
| `produces` | MIME types it returns; the asker keeps only these (`image/png`, `image/*`, `model/gltf-binary`, `model/*`, `audio/*`, `text/plain`, …) |
| `entry`, `interpreter` | the script inside the folder; `python3` (default) or `sh` |
| `network` | leave out; `"localhost"` to reach servers on the same computer; or `"local-ports"`: only the run's own port (`CHIMERA_PORT`) and the ports in `local_ports` |
| `local_ports` | with `"local-ports"`: the ports of servers on this computer it talks to (at most 8), e.g. `[11434]` for Ollama |
| `gpu` | `true` when the Head needs most of the GPU while it runs (pictures, video, 3D). On a computer with a graphics card of its own it then takes turns with an engine: while an engine runs there the Head isn't offered or run there, and an engine that starts waits for it to finish. On a Mac, whose memory is shared, it runs beside an engine. A Head that calls a server should have the server free the GPU after each job |
| `lend` | `false`: not lent to other people's requests until its owner switches it on (Settings → Heads → Lend) |
| `options` | a JSON-schema object: the fastest shared model on the Head's computer fills it from the request's words, with thinking off, and Chimera checks the values; how a tool works inside (`steps`, `seed`, `cfg`, `guidance`, `sampler`, `scheduler`, `octree_…`) is taken only from a request that names it |
| `env` | environment variable names passed through (never `CHIMERA_*`) |
| `timeout_s` | 30–7200, default 1800 |

The entry script's contract:

| | |
|---|---|
| stdin | one JSON object: `{"image": {"name", "data_base64"}, "options": {…}, "request": "the words", "return": "files"}` — `image` is **absent** for a words-only request. Letters outside ASCII are written as `\uXXXX`, so any JSON reader gets them right, whatever the computer's code page is |
| `argv[1]` / `CHIMERA_OUT` | the output folder; write results there |
| `CHIMERA_PORT` | with `network`: a free port on this computer for this run alone, for a server the Head starts |
| `CHIMERA_COMFYUI` | the folder of Chimera's own ComfyUI, when it's installed (its models are in `models/`, its Python in `venv/`), for the probe to look into. A Head whose probe then answers `"comfyui": true` gets that ComfyUI started for each of its runs, at the address in `COMFYUI_URL`, and stopped once nothing needs it |
| stdout | the last JSON line: `{"ok": true, "summary": "…", "files": [{"path": "a.png"}]}` or `{"ok": false, "error": "…", "retryable": true}` |
| stderr | progress, one JSON line each: `{"event": "progress", "fraction": 0.4, "message": "…"}` (send one at least every 20 s during long work) |
| exit | 0 done, 1 failed, 2 bad input, 3 not installed on this computer |
| `--probe` | print `{"have": true, "caps": [...], "missing": [...], "sandbox": {"read": [absolute folders it needs]}}`. A Head that makes 3D models from pictures and paints them well says `textured-3d` in its `caps`: the objects and characters Chimera has made for a game then keep the textures they came with, and it's asked for no more `faces` than a game wants (its options `texture` and `faces`). It gives a model as its picture shows it, turned towards the camera, or squared up with its front to +Z |
| `CHIMERA_CACHE` | a folder kept between runs (models, analyses) |

How a request reaches a Head: with a picture attached, the hub lists Heads that accept that picture
type and match the words, the most relevant first (star ratings decide between Heads that match about
as well, and a word the Head says it's not for counts against it), and the top one runs. With words only, the same list is
made from Heads that need no picture; then the pool's fastest model is asked, with the Head's own
description in front of it, *should this tool handle the request?* — so "generate an image of a red
car" goes to the image Head and "how does image generation work?" stays a conversation. On a no, the
next Head on the list is asked, up to three, so a Head that turns a request down passes it on to one
that may do it ("make this car a game asset": not the first 3D Head, but the second). Picking a
specific model in the composer keeps a words-only message away from Heads.

The asker's computer only sends the request and shows what comes back. The computer that has the Head
reads the options from the words with its own model and runs the Head, and the *should this tool
handle it?* question goes to another computer's model. The asker's own computer does Head work only
when the Head is installed on it: then it's the person's own Head.

## Ideas for more Heads

- **Image → image** in ComfyUI (upscale, inpaint, style transfer): add `"accepts": ["image/*"]` and
  `"optional_input": true`, upload the picture with `POST /upload/image`, and use a LoadImage node.
- **Other image-to-3D** servers: same shape as `hunyuan3d-mesh`. Through ComfyUI: `trellis-3d` and its `comfy.py`.
- **Video**: Wan / CogVideo in ComfyUI, `produces: ["video/mp4"]` (videos play in the chat).
- **Audio**: music or speech generation (ACE-Step, a TTS server) — `produces: ["audio/*"]` (a WAV sniffs as `audio/wave`).
- **Blender**: anything a headless `blender -b --python` can do; `CHIMERA_BLENDER` has the path.
- **Deterministic utilities**: ffmpeg conversions, OCR, mesh repair, photogrammetry. These are exactly
  the deterministic techniques worth more than a model's guess.
