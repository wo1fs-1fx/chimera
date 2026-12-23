# picture-edit: change a picture by saying what should be different

A Chimera Head. Attach a picture, or write after one that was just made, and say the change: "make it night", "remove
the lamp", "add a goblin driving it", "make the car blue", "make it look like a watercolour painting". The reply holds
the changed picture as a PNG, in its own proportions; the rest of it is kept.

- One thing at a time works best: ask for the next change after it. Each change starts from the last picture, and your
  own file is never written over (`car.jpg` comes back as `car_changed.png`, then `car_changed2.png`).
- "with seed 1234" makes the same change again; the reply says which seed it used.

## How it works

FLUX.2 klein 4B follows an instruction on a picture. ComfyUI does it in two jobs, each with one big model in memory:
Qwen3 4B reads your words, and what it made of them is kept (`workflows/words_api.json`); then FLUX.2 klein changes the
picture by them in 4 steps (`workflows/edit_api.json`). They are 8 GB each, so a computer with 24 GB of memory has room.

`job.py` gives it the picture at about a megapixel (half to a quarter more than that is left as it is), its sides made
multiples of 16 by going on with its edge, which is cut off again after. A bigger picture comes back smaller, and the
reply says so; a smaller one comes back at its own size. A cut-out picture is changed on plain white, or on dark grey
when it's light, and its see-through parts are put back unless the change went past its outline.

About 20 to 55 seconds a picture on a Mac Studio (M3 Ultra), the first one longer.

## What it won't do

- It doesn't take people's clothes off or show them in very little, whoever it is. And Chimera has every child in a
  picture dressed (`app/pictures_children.go`).
- It can't make parts of a picture see-through: a background that's asked away becomes plain white.
- It can't make a picture bigger than about a megapixel, or answer questions about one.
- What you didn't ask to change moves a little too, by a few shades, since the whole picture is drawn again; small
  writing and faraway faces may come out different.

## Needs

Models → Browse → Picture and 3D tools → **Changing a picture** installs all of it: a ComfyUI of Chimera's own (started
for a picture, stopped after) and three model files, 16 GB, which 3D scenes from a picture uses too:
`flux-2-klein-4b`, `qwen_3_4b` and `flux2-vae`, from Comfy-Org on Hugging Face. On a Mac it wants macOS 14 or newer, and
about 16 GB of memory free while it works: with less than 12 it says so and starts nothing.

FLUX.2 klein 4B and Qwen3 4B are under the Apache 2.0 licence. (The bigger FLUX.2 models aren't: this uses klein 4B only.)

`comfy.py` is the same file as in trellis-3d, and `kit.py` as in songs (a test checks both): change them together.
