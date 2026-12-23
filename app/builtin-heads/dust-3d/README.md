# Dust 3D models (Sand3D programs)

A Chimera Head that turns words about an object, or one picture of it, into a 3D model (GLB). It runs
[Dust 9B](https://huggingface.co/Sandflow/dust-research-v1-9b) (Sandflow, post-trained from Qwen3.5-9B), which
writes the object as a [Sand3D](https://github.com/Sandflow-ai/sand3d) program: Python whose named parts, in real
millimetres, build it. The Head builds that program in Blender and gives back:

- `<name>.glb`, the model in metres (Sand3D's own export, with the program's materials),
- `<name>_preview.png`, a three-quarter view rendered with Cycles,
- `<name>.py`, the program, to change a number in and build again for a variant.

Dust makes hard-surface objects (furniture, tools, vehicles, machines, CAD parts), plants, rocks and terrain;
its card says not creatures, animals or people.

## How a request goes

1. A picture is fitted the way Dust's card does it (`picture.py`, in Blender): see-through parts on white, then
   at most 512 × 512 with both sides multiples of 32 (Lanczos), turned upright by the photo's EXIF.
   Words alone are cleaned of the asking ("make me a 3D model of …") and given as the description.
2. llama.cpp's `llama-server` loads Dust (and its vision projector, for a picture) on this Mac's GPU, on the
   run's own port (`"network": "local-ports"`: nothing else on the network, no internet).
3. Dust gets the card's prompt, byte for byte: the system line "You are a Sandflow 3D model.", the one-line
   header `{"task":"generate","lang":"sand3d","version":"1.x.x","form":"parts","joints":false}` (plus
   `"largest_dimension"` in millimetres when the words give a size such as "45 cm tall" or "120 x 60 x 45 cm"),
   a blank line, then the picture or the description. The first try is greedy (temperature 0, as the card's
   numbers are), up to 15,000 tokens.
4. `build.py` runs the program in Blender with Sand3D 1.7 as the card does (a program that only defines
   functions gets a call of its first one), exports the GLB and renders the preview. A program that fails or
   builds nothing is written again, sampled (temperature 0.6), up to three tries in all.
5. It also counts the model's pieces: parts within 1% of its longest side of another (or inside another's
   box) count as attached. A model that comes apart (a slip Dust makes, such as legs tilted away from what they
   hold) is written again while tries are left, and the one in fewest pieces is kept; the summary names any parts that still
   stand apart. Words asking for several things ("a set of three bowls") skip this.

Options (read from the words; one the words don't ask for is left out and said so): `form` ("flat" for one
CAD solid), `joints` (hinges and sliders), `size_mm`, `tries`, `seed`.

## What it needs

- Dust as GGUF files in `~/chimera-tools/dust-9b/gguf`: the model and its vision projector (`mmproj-…gguf`;
  without it only words work). Made from the Hugging Face files with llama.cpp's `convert_hf_to_gguf.py` (once
  with `--outtype bf16`, once with `--mmproj`). Files kept somewhere else, on another drive say: set `DUST_DIR` to
  their folder, or change the default near the top of `run.py`.
- llama.cpp's `llama-server` built with Metal (`DUST_LLAMA_SERVER`, default
  `~/chimera-tools/llama.cpp-nemochonk/build/bin/llama-server`).
- Sand3D 1.7's `sand3d/` folder (`SAND3D_DIR`, default `~/chimera-tools/sand3d/v1.7.0`).
- Blender 4.5 or 5.2 (Chimera's own; 5.2 is what Dust's programs were run on).
- About 20 GB of free memory for the BF16 model (10 GB for Q8_0).

## Licences

Dust's weights are CC BY-NC 4.0 (non-commercial); its base, Qwen3.5-9B, is Apache 2.0. Sand3D is Apache 2.0.
This Head carries neither: it runs them where they are installed.
