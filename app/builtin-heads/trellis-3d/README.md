# trellis-3d: a picture of an object becomes a textured 3D model

A Chimera Head. Attach a picture of one object and ask for it in 3D ("turn this into a 3D model", "a textured 3D model
of this chair", "make this a game asset"). The reply holds:

- **<picture>_3d.glb**: the model with its colours, metal, roughness and bumps (a PBR material, JPEG textures inside),
  about 3 MB: 20,000 triangles and 2048 px textures unless you ask for more or less. It stands on the ground at the
  middle of its base, facing +Z, its longest side 1: scale it to its real size.
- **<picture>_preview.png**: four sides of it.

When Hunyuan3D is installed too, either may make it, by its thumbs up; say "with TRELLIS" to get this one.

## How it works

ComfyUI does the work, in two jobs. BiRefNet cuts the object out of its background (`workflows/cutout_api.json`). Then
TRELLIS.2 finds its rough form, builds its shape and paints it, and ComfyUI's own mesh tools make a closed surface of
the shape, thin it, lay out its texture and bake its colours and its bumps, from the fine surface onto the thin one
(`workflows/model_api.json`). `job.py` centres the cut-out on black in between, as TRELLIS.2 was trained on, and at the
end stands the model on the ground, packs its textures as JPEGs (a fifth of ComfyUI's PNGs) and lights the preview.

TRELLIS.2's hues drift: a teal robot came back green. So `colours.py` looks for the side the picture was taken from,
sets the model's colours there beside the picture's and turns each of them to the hue it has in the picture, and its
lightness and strength half way. Where no side fits the picture, the colours stay TRELLIS.2's.

A model takes about 4 minutes on a Mac Studio (M3 Ultra) and up to 19 GB of memory there; ComfyUI fits itself into
less where there is less (told it had 18 GB, it stayed under 17).

It's the per-object part of the room-3d Head without Pixal3D and MoGe-2, which that one needs to put things back where
a picture shows them: this one needs TRELLIS.2 alone.

## Options (read from the words)

- **detail**: `low` (6,000 triangles, 1024 px), `mid` (20,000, 2048 px; the default) or `high` (80,000, 4096 px).
- **texture**: no, for a plain grey mesh or a 3D print; it's quicker and keeps more triangles.
- **seed**: to repeat a result.
- **remove_background**: no, when the picture is a clean cut-out already.

## Needs

Models → Browse → Picture and 3D tools → **3D models with textures** installs all of it: a ComfyUI of Chimera's own
(started for a model, stopped after) and five model files, 9 GB. Or a ComfyUI of your own (v0.47 or later) on
`127.0.0.1:8188` (or `COMFYUI_URL`) with those files: `trellis_2_int8_convrot`, `dino_v3_L_naf_fp32`,
`trellis_2_shape_vae_bf16`, `trellis_2_texture_vae_bf16` and `birefnet`, all from Comfy-Org on Hugging Face, and a Python
with Pillow and numpy (ComfyUI's venv, or `TRELLIS3D_PYTHON`). On a Mac it also needs the custom node room-3d carries
(`comfyui/chimera_mps_fixes`).

TRELLIS.2 and BiRefNet are under the MIT licence. TRELLIS.2 looks at the picture through Meta's DINOv3, which has a
licence of its own (free, for paid work too; not for weapons, military or nuclear use).

`comfy.py` is the same file in room-3d (a test checks it): change both.

## Known limits

- One object, as whole as you can see it: what the picture cuts off or hides is guessed.
- Glass and other see-through things come out solid.
- It doesn't know how big the thing is: the longest side is always 1.
