# room-3d: a photo of a room, or any other scene, becomes a 3D scene

A Chimera Head. Attach a photo, render or painting in a chat and ask for it in 3D ("turn this room into a 3D
scene", "rebuild this street in 3D", "turn each object into its own 3D mesh and put it back together as a 3D scene",
"make this a game level"). About 20-25 minutes later the reply holds:

- **room.glb** (indoors) or **scene.glb** (outdoors): the whole scene as one GLB. The chat shows it in 3D (drag to
  turn it, Full screen). Every object as its own textured object, thinned for games (1024 px WebP textures): in a
  room with the floor and the two walls the photo shows; outdoors on the near ground, cut from the picture's own
  measured surface and painted with it. It opens in Blender, Godot, Unity or Unreal.
- **photo-and-render.jpg**: the photo next to the EEVEE render from the photo's own camera (outdoors everything
  there but the 3D objects is the photo itself, so they're what to compare).
- **orbit-view.jpg**: the same scene from a second camera.
- **objects.jpg**: each object as cut from the photo and as cleaned up for the 3D step.

The full Blender file (lights, both cameras, full-size textures, and the photo as a hidden 3D surface
in the `photo_reference` collection; outdoors also the far background and a sky dome painted with the picture's sky)
stays in Chimera's cache for this Head; the reply says where.

## How it works

It runs Hydra's plan, split, work and combine steps inside one Head, all on this computer:

1. **Plan.** A vision model in Ollama (`qwen3.5:9b`, else `qwen3.8:27b`) lists the objects of any kind (furniture,
   trees, rocks, buildings, stairs, vehicles, statues, people): name, kind, box, rough size, what each stands on.
   It also says whether the picture is indoors, and what the ground, sky and light are like.
2. **Measure.** MoGe-2 in ComfyUI turns the photo into a 3D surface in metres. Indoors Blender finds the floor
   (camera height and tilt), the walls and the ceiling in it; outdoors, or in a room whose floor can't be found,
   the ground at the bottom of the picture (its tolerance growing with distance, then looser for uneven ground like
   a path between roots; none found, the camera is taken as level, as high as the ground just in front).
3. **Split.** Each object is cut from the photo. FLUX.2 klein keeps only that object and fills in what was
   hidden. Big furniture cut off by the photo's edge only has what's in front of it removed; asked to stand
   alone, klein redraws it from another side. Objects under 70 pixels are drawn from their description
   with Z-Image Turbo instead.
4. **Work.** Pixal3D + TRELLIS.2 in ComfyUI make each picture a textured 3D object (60-170 s each).
5. **Combine.** Blender thins every object to a game budget (`blender/reduce_polys.py`, 150,000 triangles
   down to 500-12,000 by size), stands each one up (Pixal3D poses an object leaning toward the camera
   exactly as the photo saw it, so turning it by the camera's tilt and the ray through its box puts it
   upright), sizes and places it so it covers its box in the photo, and renders it in EEVEE. Indoors it
   builds the room in colours sampled from the photo. Outdoors each object stands at the height of the ground
   under its box, and the setting is the picture itself: MoGe's surface of it, less what each 3D object took
   over (cut by the object's outline as the photo's camera sees it and by its depth, so the ground in front and
   the background behind stay), the near part lit as the ground, the far part unlit as a painted background,
   and a dome showing the picture's sky (whatever isn't sky painted over with the sky above it). A sun or moon
   comes from where the vision model says the light comes from. Each object's texture is graded toward the colours
   the photo shows of it (klein's clean-up drifts: a snowy rock came back moss green), and the light is white and
   scaled to give the picture's colours back, since its night or sunset is in the textures already. An object whose
   fit comes out far past the depth MoGe measured inside its box (a box whose only edges inside the picture lie on
   the horizon can be matched from any distance) is fitted again held to that depth, or else stood on the measured
   ground under its box; and the ground's reach, the sky dome and the second camera are held to the picture's
   measured depth. The second camera leaves out the painted background, which only looks right from where the
   picture was taken, and with it whatever of the picture's surface hangs over the camera and faces down at it (a
   forest's canopy, branches), and any piece of that surface left loose wholly above the camera that doesn't face up
   (a branch, a patch of leaves; a hill the cuts left apart from the near ground faces up, and stays): seen from
   anywhere else they floated in pieces. The disc under everything takes the ground's median colour, so a night
   forest's floor stays dark.

It talks to ComfyUI and Ollama directly (a Head can't run other Heads). It's `"gpu": true`, so it takes
its turn with engines like any GPU Head. When the sandbox shows Blender the NVIDIA GPU (Chimera builds
that give GPU Heads its device nodes, from 1.1.0 on), EEVEE renders on it
through Vulkan: 6 s for the photo's view. Without them it renders in software (llvmpipe), about 50 s a
picture.

Measured on a laptop with an RTX 3080 Ti Laptop GPU (capped at 1500 MHz), the office photo, 11 objects: 12 minutes
through a chat with 4 objects already made (about 90 s per new object), 1 m 49 s with everything cached;
1,649,700 triangles thinned to 29,594; `room.glb` 3.3 MB.

Measured on a Mac Studio (M3 Ultra, 96 GB; ComfyUI 0.47.2, torch 2.15.0 on MPS) with 0.2.0, a moonlit winter landscape
with a castle, 8 objects: MoGe-2 4 s; FLUX.2 klein 17-25 s an object; Pixal3D + TRELLIS.2 3.5 minutes (a bare tree) to
13 (the castle) an object alone, most of it TRELLIS.2's shape decoding, up to 25 minutes while other programs shared the
GPU; Blender about 30 s (EEVEE on Metal, 1-3 s a view). 81 minutes through a chat with one object already made, 23 s with
everything cached; 1,199,674 triangles thinned to 91,669; `scene.glb` 18.4 MB. Most of that decoding was PyTorch counting
slowly on Apple's GPU, which chimera_mps_fixes takes away since 0.3.0 (a 5-minute step now takes seconds); a whole scene
hasn't been timed since.

## Options (read from the words)

- **detail**: `low`, `mid` (default) or `high` triangles per object ("low poly" works).
- **max_objects**: the most objects to make, biggest first (default 12, up to 24): "only the 4 biggest things".
- **seed**: to repeat a result.

## Asking again is quick

Everything is kept in Chimera's cache for this Head (`plugin-cache/room-3d`, the last 4 photos): the plan,
the depth, the cleaned-up pictures and the 3D objects, by their content. The same photo again (another
detail level, more objects) only makes what's new; with nothing new it takes about 2 minutes.

## Needs

A model in Ollama that reads pictures (`qwen3.5:9b` or `qwen3.8:27b`, else any other), and what Chimera installs
itself: Models → Browse → Picture and 3D tools → **3D scenes from a picture** gets a ComfyUI of Chimera's own with all
the models (Pixal3D, TRELLIS.2, MoGe-2, BiRefNet, FLUX.2 klein 4B and Z-Image Turbo) and Blender. Chimera starts that
ComfyUI for a scene and stops it after; there's nothing to open or keep running. The probe says what's missing.

MoGe-2's weights are for non-commercial use (CC BY-NC-SA 4.0).

### With a ComfyUI of your own

It works as before on a ComfyUI (v0.47 or later) you run yourself on `127.0.0.1:8188` (or `COMFYUI_URL`) with those
models, when Chimera's own isn't installed. It then wants Blender 5.x (found in `~/Downloads/blender-*-linux-*`,
`/opt`, `/Applications`, or set `ROOM3D_BLENDER`) and a Python with Pillow and numpy (ComfyUI's venv,
`~/.local/share/comfyui/venv`, or set `ROOM3D_PYTHON`). `./install.sh` copies this folder to Chimera's plugins folder
(`~/.config/Chimera/plugins/room-3d` on Linux, `~/Library/Application Support/Chimera/plugins/room-3d` on macOS, or
`$CHIMERA_PLUGINS`) and asks Chimera to look again.

On a Mac with Apple silicon ComfyUI runs on the GPU through PyTorch's MPS: ComfyUI's own TRELLIS.2, Pixal3D, MoGe
and mesh nodes are plain PyTorch, their CUDA kernels optional. Two operations need `comfyui/chimera_mps_fixes`, a custom
node install.sh puts in: PyTorch's 3D convolution comes out wrong there, and its counting (`bincount`) takes minutes
where the processor takes a moment. Start it with `PYTORCH_ENABLE_MPS_FALLBACK=1`, so the few operations MPS lacks run
on the processor:

```bash
cd ~/.local/share/comfyui && PYTORCH_ENABLE_MPS_FALLBACK=1 venv/bin/python main.py --listen 127.0.0.1 --port 8188
```

## Try it without Chimera

```bash
python3 run.py --probe
```

```bash
python3 -c "import base64,json;print(json.dumps({'request':'','image':{'name':'room.jpg','data_base64':base64.b64encode(open('room.jpg','rb').read()).decode()},'options':{'max_objects':4}}))" | python3 run.py out/
```

## Known limits

- "a 3D **model** of this room" goes to the 3D model Head: both match it fully and Chimera's ranking
  gives the tie to the Head with more uses. "Turn this room into 3D", "a 3D scene of this room",
  "rebuild this office in 3D" and "make this a game level" come here.
- Placement trusts the vision model's boxes: an object cut off by two edges of the photo (a bin in a
  corner) can come out too big.
- Cables, things on shelves and small clutter aren't made.
- Outdoors: thin bare branches and fine foliage come out as rough shapes; far mountains, forests and crowds stay part
  of the painted background; holes are left in the picture's surface where each object stood, seen from other sides;
  and paintings give rougher depth than photos.
- Outdoors the objects' colours are the picture's, its light and mist included: a castle in moonlit mist stays a
  misty grey-blue, and a scene looks lit as the picture was from any side.
- Ground too uneven for a plane (a forest path between roots) leaves the camera level at the ground just in front,
  which can put it higher than the photographer stood (3.5 m in a forest picture on the RTX 3080 Ti laptop); everything moves with it,
  so it shows only in where the GLB's floor height is and in the second view.
- A photo with words that don't ask for 3D ("add a lamp to this room") can still be routed here, since "room"
  is the only match. The Head then stops at once with a note instead of starting; from the Heads window's Try,
  any words run it.
- The plan expects boxes the way Qwen's vision models give them (0-1000), so it picks a Qwen model with vision
  first (`qwen3.5:9b`, then any other); set `ROOM3D_VISION` to choose.
