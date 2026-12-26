# Rigging and animations

A front picture of a character standing like a **rig template** in, and out come:

- `<name>_rigged.glb`: the character with the template's skeleton, skin weights and animations, for three.js;
- `<name>_viewer.html`: double-click to watch the animations (three.js from jsDelivr, so it needs the internet);
- `<name>_poses.png`: six views in different poses.

Ask with the picture attached: "rig this character". About 2 minutes on an M3 Ultra. The reply gives
the seed; "rig this character, seed 4242" makes the same mesh again.

For new characters, draw them from the template's own picture (`templates/<name>/template.png`) with the
picture Head, so they stand the same way: "make a realistic version of this as a knight in steel plate
armor, empty hands, same pose with arms straight out, keep it 22%". Empty hands and no cape work best.
Loose cloth that touches the body can fuse to it.

## Characters a chat model asks for

Chimera's third-person-duel and third-person-shooter skills let a chat model ask for characters by name
and look. Chimera draws each with a picture Head over the template picture named by `pose_picture` in
`plugin.json`, rigs it here, and saves it in the chat's folder as `characters/<name>.glb`. The rig Head
has to be on the computer the chat is on; the drawing can come from any computer in the network with a
picture Head.

## A model that's there already

By itself this Head builds a bare shape and paints it from the picture, which shows only the front. Some
3D tools give a character whole, with good textures all round. Where a computer in the network has one
(`textured-3d` among its `caps`), Chimera has it make the model from the same drawing and hands it over
beside the picture: `"mesh": {"name": "knight.glb", "data_base64": "…"}`. Then this Head only fits the
skeleton, the weights and the animations, keeps the model's textures (their hues held to the picture's,
the metal toned down to half, so that it isn't black in a page without surroundings to mirror) and is
done in about ten seconds, on the processor alone. The model has to stand as in the picture, upright.

## The open template (CC0)

`templates/open-male/` comes with this Head (and with Chimera): a template built from Quaternius's
public-domain (CC0 1.0) packs, `LICENSE.txt` beside it. It has 20 animations (idle, walk, run, sprint,
jump start, loop and land, roll, punch, sword attack, spell cast, get hit, death, interact, and with a
pistol: idle, aim, aim up and down, shoot and reload), a T-pose, and a dark grey mannequin as its pose
picture. The third-person shooter skill needs the pistol ones.

To build it again: download the free "Standard" zips of
[Universal Base Characters](https://quaternius.itch.io/universal-base-characters) and
[Universal Animation Library](https://quaternius.itch.io/universal-animation-library), unpack both
into `~/assets/quaternius/`, then build `open-male.json` as below.

## Install

In Chimera: Models → Browse → Picture and 3D tools → Rigged characters → Install. On a Mac with Apple
silicon, or a Windows or Linux PC with an NVIDIA card. It installs what's missing first (Blender, and
Hunyuan3D's shape model with the 3D Head), then this Head with its template.

By hand: copy this folder into the heads folder (`~/Library/Application Support/Chimera/plugins/`
on a Mac), then copy the 3D Head's `run.py` and `job.py` into its `shape3d/` (`heads/hunyuan3d-mac`
on a Mac, `heads/hunyuan3d-win` on a PC): a Head can't read another Head's folder.

## Templates

A template comes from a rigged, skinned character and its animation files (FBX or GLB), all on the
same skeleton naming. Write a config (see the top of `template.py`) and build it with the Blender
Chimera uses:

```sh
blender -b --factory-startup --disable-autoexec --python template.py -- hero.json \
  "$HOME/Library/Application Support/Chimera/plugins/rig-transfer/templates"
```

A template holds the pack's skeleton, body and animations (and nothing else from your computer), so
share it only if the pack's license lets you, and check that license before shipping its animations
in a web game, where players can download the files. Epic's Unreal mannequin content is licensed for
Unreal products only, so don't use it here. The rig Head uses the `open-male` template when there is
one; "use the hero template" picks another.

The characters themselves come from Hunyuan3D, whose license doesn't apply in the EU, the UK or South
Korea, including to the models it makes.

## How it works

Hunyuan3D builds the bare shape from the cut-out picture, untextured: the paint comes from the picture
here. Blender thins it to 40,000 triangles, unwraps it, turns it to face front and places it where
the template stands (pixel for pixel when the picture was drawn over the template's).

A drawing seldom keeps the template's T-pose: the picture Head often draws the arms hanging down
(an A-pose), or the forearms reaching forward. So each arm is measured first. When the template's
forearm and hand don't lie over the character's arm, seen from the front, the template's upper arm
is turned down until its body sits nearest the character's arm; when the forearm's end and the hand
then stand outside the character's hand, the forearm is turned forward or down until they lie inside
it. An arm that already fits is left as it is.

Then each vertex's bone weights are copied from the nearest point of the template's body, with its
arms turned so, faces that fuse a forearm to the hips or legs are cut, most of each finger bone's
weight goes to its hand, and four weights per vertex are kept. A generated hand's fingers are seldom
where the template's are, so its fingers curl a third as far as the template's: a fist no longer
crumples a mitten hand into a lump, or wraps a long claw round on itself. The front is painted from
the picture, the sides and back from colours spread over the surface, into one matte texture. Last,
an arm that was turned is turned back with the character's own new weights, so the character stands
in the template's pose (arms straight out), which the animations start from: its hands swing with
the hand bones instead of following the thighs. The template's animations come along in the GLB.

A character drawn with four arms (Chimera's arm check redraws those before rigging) is fitted by
the pair that lies along the template's arms; the other pair can't follow a two-armed skeleton.
