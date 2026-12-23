# dust-3d: words, or a picture, become a 3D model written as a program

A Chimera Head that turns words about an object, or one picture of it, into a 3D model.
[Dust](https://huggingface.co/Sandflow/dust-research-v1-9b) (Sandflow, trained on from Qwen3.5) writes the object as a
[Sand3D](https://github.com/Sandflow-ai/sand3d) program: Python whose named parts, in real millimetres, build it. The
Head builds that program in Blender and gives back:

- **<name>.glb**: the model in metres, its parts named, with the program's materials,
- **<name>_preview.png**: a three-quarter view, rendered with Cycles on the processor,
- **<name>.py**: the program. Change a number in it and build it again for a variant.

Dust makes hard-surface objects (furniture, tools, vehicles, machines, CAD parts), plants, rocks and terrain;
its card says not creatures, animals or people.

Say "dust" to get this Head by name ("use dust to make a low-poly wooden chair"). Without the name, a 3D Head that
works from pictures gets a picture first, where there is one.

## Needs

Where Chimera's **Models → Browse → Picture and 3D tools** has **3D models from words** (Macs with Apple silicon and 16 GB
of memory or more), its **Install** puts all of this in place, Blender and this Head included, in
`~/chimera-tools/dust-3d`. By hand, or kept somewhere else, it's these four things. Each is looked for where its setting
says, then where the install puts it, then where this Head looked before there was one:

| What | Setting | Where the install puts it | Before |
|---|---|---|---|
| Dust's GGUF files: a model and its vision projector (`mmproj` in its name; without it only words work) | `DUST_DIR`, the folder, or `DUST_MODEL` and `DUST_MMPROJ`, the files | `dust-3d/gguf` | `dust-9b/gguf` |
| llama.cpp's `llama-server` for Metal | `DUST_LLAMA_SERVER` | `dust-3d/llama.cpp/llama-server` | `llama.cpp-nemochonk/build/bin/llama-server` |
| [Sand3D 1.7](https://github.com/Sandflow-ai/sand3d/releases/tag/v1.7.0), the folder that holds `sand3d/` | `SAND3D_DIR` | `dust-3d/sand3d/src` | `sand3d/v1.7.0` |
| Blender 4.5 or 5.2 | | Chimera's own | |

The install takes the GGUFs of
[mradermacher's Dust 9B](https://huggingface.co/mradermacher/dust-research-v1-9b-GGUF) (`Q8_0` and `mmproj-f16`,
10.5 GB), and on a Mac with less than 24 GB of memory those of
[Dust 4B](https://huggingface.co/mradermacher/dust-research-v1-4b-GGUF) (5.8 GB). With several Dusts in the folder the
biggest one there's memory for right now writes; a projector goes with the Dust of its own size, by their names.

**Memory** while it writes, on top of what the Mac uses already: about 11.5 GB for Dust 9B from words and 12.5 GB with a
picture, 7.2 and 7.8 GB for Dust 4B. That's the files, 0.6 GB for what Dust remembers of its program (16,384 tokens, all
its card allows) and room for Blender to build next to it. When there isn't that much, the Head says so and starts nothing.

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
4. `build.py` runs the program in Blender with Sand3D as the card does (a program that only defines functions gets a
   call of its first one) and exports the GLB. A program that fails or builds nothing is written again, sampled
   (temperature 0.6), up to three tries in all.
5. It also counts the model's pieces: a part counts as attached when it comes within 1% of the model's longest side of
   another, is inside another's box or goes through it. A model that comes apart (a slip Dust makes, such as legs tilted
   away from what they hold) is written again while tries are left, and the one in fewest pieces is kept; the summary
   names any parts that still stand apart. Words asking for several things ("a set of three bowls") skip this.
6. As soon as a program has built well the server ends, so its memory is free while the preview renders. It ends with the
   job in any case: with Stop, and when Chimera quits or is killed. No try begins after 35 minutes.

Options (read from the words; one the words don't ask for is left out and said so): `form` ("flat" for one
CAD solid), `joints` (hinges and sliders), `size_mm`, `tries`, `seed`.

What Dust wrote runs in the Head's own sandbox: no internet, nothing of yours to read, and only its own folder to write in.
When no try builds, the last program is kept in the Head's cache folder and the reply says where.

## Known limits

- How well a model comes out changes from one object to the next, and a program that builds can still have a part in the
  wrong place: look at the preview first. Dust 9B comes out a little ahead of Dust 4B in Sandflow's own tests.
- One object at a time, and it's Dust's own idea of it: a picture is a guide, not something it copies.
- Sand3D gives colours and materials (paint, metal, glass) and no picture textures, so there's no wood grain or lettering
  but what's built as shapes.

## Licences

Dust's weights are CC BY-NC 4.0: for non-commercial use only. Its base, Qwen3.5, is Apache 2.0, as Sand3D is; llama.cpp is
MIT. This Head carries none of them: it runs them where they are installed.
