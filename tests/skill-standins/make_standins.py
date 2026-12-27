"""Small rigged stand-ins for the third-person-duel skill's test: blocky figures on the open
rig's skeleton (CC0, Quaternius) with the animations its template uses, under the same names
as a rigged character from the rig Head. Run with Blender:

  Blender -b --factory-startup --python make_standins.py -- <rig template folder> <out folder> [shooter]

With "shooter" it makes the third-person-shooter skill's instead: a marine and a zombie with
the pistol moves (characters/), and a rifle, car, crate, oak, ground and sky as Chimera
makes them (assets/): muzzle and front along +Z, pivots at the grip or on the ground.
"""
import os
import sys

import bpy
from mathutils import Matrix, Vector

args = sys.argv[sys.argv.index("--") + 1:]
template, out = args[:2]
SHOOTER = args[2:3] == ["shooter"]
CLIPS = ["Idle", "Walk", "Run", "Sprint", "Roll", "Punch", "SwordAttack", "GetHit", "Death"]
if SHOOTER:
    CLIPS = ["Idle", "Walk", "Sprint", "Punch", "GetHit", "Death", "PistolAim", "PistolShoot", "PistolReload"]
FINGERS = ("thumb", "index", "middle", "ring", "pinky", "ball_leaf")
# half widths of the box along each bone
THICK = {"pelvis": .13, "spine_01": .12, "spine_02": .14, "spine_03": .16, "neck_01": .05, "Head": .1,
         "clavicle": .05, "upperarm": .06, "lowerarm": .05, "hand": .045, "thigh": .085, "calf": .065,
         "foot": .055, "ball": .045}
LOOKS = {"knight": (0.32, 0.36, 0.42, 1.0), "skeleton": (0.74, 0.68, 0.52, 1.0)}
if SHOOTER:
    LOOKS = {"marine": (0.18, 0.22, 0.12, 1.0), "zombie": (0.32, 0.42, 0.28, 1.0)}


def build(name, colour, out):
    bpy.ops.wm.read_factory_settings(use_empty=True)
    with bpy.data.libraries.load(os.path.join(template, "template.blend"), link=False) as (stored, added):
        added.objects = stored.objects
        added.actions = stored.actions
    rig = next(o for o in added.objects if o and o.type == "ARMATURE")
    scene = bpy.context.scene
    scene.collection.objects.link(rig)
    rig.animation_data_clear()
    bpy.context.view_layer.objects.active = rig
    rig.select_set(True)
    bpy.ops.object.mode_set(mode="EDIT")
    for b in list(rig.data.edit_bones):
        if b.name.startswith(FINGERS):
            rig.data.edit_bones.remove(b)
    bpy.ops.object.mode_set(mode="OBJECT")

    material = bpy.data.materials.new(name)
    material.use_nodes = True
    bsdf = material.node_tree.nodes["Principled BSDF"]
    bsdf.inputs["Base Color"].default_value = colour
    bsdf.inputs["Roughness"].default_value = 0.55

    verts, faces, groups = [], [], []
    for bone in rig.data.bones:
        key = next((k for k in THICK if bone.name == k or bone.name.startswith(k + "_")), None)
        if key is None:
            continue
        head, tail = bone.head_local.copy(), bone.tail_local.copy()
        if key == "Head":
            tail = head + (tail - head).normalized() * 0.22
        if key == "hand":
            tail = head + (tail - head).normalized() * 0.09
        axis = tail - head
        if axis.length < 0.02:
            continue
        z = axis.normalized()
        x = z.orthogonal().normalized()
        y = z.cross(x)
        t = THICK[key]
        base = len(verts)
        for end in (head, tail):
            for sx, sy in ((-1, -1), (1, -1), (1, 1), (-1, 1)):
                verts.append(end + x * sx * t + y * sy * t)
        quads = [(0, 1, 2, 3), (7, 6, 5, 4), (0, 4, 5, 1), (1, 5, 6, 2), (2, 6, 7, 3), (3, 7, 4, 0)]
        faces += [tuple(base + i for i in q) for q in quads]
        groups.append((bone.name, range(base, base + 8)))

    mesh = bpy.data.meshes.new("character")
    mesh.from_pydata(verts, [], faces)
    mesh.update()
    mesh.materials.append(material)
    body = bpy.data.objects.new("character", mesh)
    body.matrix_world = rig.matrix_world.copy()
    scene.collection.objects.link(body)
    for bone_name, idx in groups:
        body.vertex_groups.new(name=bone_name).add(list(idx), 1.0, "REPLACE")
    body.parent = rig
    body.matrix_parent_inverse = rig.matrix_world.inverted()
    body.modifiers.new("rig", "ARMATURE").object = rig
    bpy.context.view_layer.objects.active = body
    bpy.ops.object.select_all(action="DESELECT")
    body.select_set(True)
    bpy.ops.object.mode_set(mode="EDIT")
    bpy.ops.mesh.select_all(action="SELECT")
    bpy.ops.mesh.normals_make_consistent(inside=False)
    bpy.ops.object.mode_set(mode="OBJECT")

    rig.animation_data_create()
    for clip in CLIPS:
        action = bpy.data.actions[clip]
        track = rig.animation_data.nla_tracks.new()
        track.name = clip
        track.strips.new(clip, 0, action)
    bpy.ops.object.select_all(action="DESELECT")
    rig.select_set(True)
    body.select_set(True)
    path = os.path.join(out, name + ".glb")
    bpy.ops.export_scene.gltf(filepath=path, export_format="GLB", use_selection=True, export_animations=True,
                              export_animation_mode="NLA_TRACKS", export_skins=True,
                              export_optimize_animation_size=True, export_def_bones=False)
    print("MADE", path, os.path.getsize(path), "bytes;", len(rig.data.bones), "bones")


# ---------- the shooter's things ----------

def fresh():
    bpy.ops.wm.read_factory_settings(use_empty=True)


def paint(name, colour):
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    m.node_tree.nodes["Principled BSDF"].inputs["Base Color"].default_value = colour
    m.node_tree.nodes["Principled BSDF"].inputs["Roughness"].default_value = 0.7
    return m


def box(size, at, material):
    """A box size (x, y, z) centred at (x, y, z), in Blender's axes (front is -Y)."""
    bpy.ops.mesh.primitive_cube_add(size=1, location=at)
    o = bpy.context.object
    o.scale = size
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    o.data.materials.append(material)
    return o


def save(objects, path, **more):
    bpy.ops.object.select_all(action="DESELECT")
    for o in objects:
        o.select_set(True)
    bpy.context.view_layer.objects.active = objects[0]
    if len(objects) > 1:
        bpy.ops.object.join()
    bpy.ops.export_scene.gltf(filepath=path, export_format="GLB", use_selection=True, export_yup=True, **more)
    print("MADE", path, os.path.getsize(path), "bytes")


def picture(path, w, h, colour_at):
    img = bpy.data.images.new("p", w, h, alpha=True)
    px = []
    for j in range(h):  # rows from the bottom
        for i in range(w):
            px.extend(colour_at(i / w, j / h, (i * 7919 + j * 104729) % 100 / 100))
    img.pixels.foreach_set(px)
    img.filepath_raw = path
    img.file_format = "PNG"
    img.save()
    print("MADE", path, os.path.getsize(path), "bytes")
    return img


def things(folder):
    os.makedirs(folder, exist_ok=True)
    fresh()
    steel, dark = paint("steel", (0.08, 0.08, 0.09, 1)), paint("grip", (0.03, 0.025, 0.02, 1))
    rifle = [box((0.05, 0.42, 0.08), (0, -0.08, 0.07), steel), box((0.025, 0.3, 0.025), (0, -0.44, 0.09), steel),
             box((0.045, 0.06, 0.12), (0, 0.0, -0.02), dark), box((0.04, 0.24, 0.07), (0, 0.24, 0.05), dark),
             box((0.04, 0.06, 0.14), (0, -0.17, -0.03), dark)]
    save(rifle, os.path.join(folder, "rifle.glb"))
    fresh()
    body, glass, tyre = paint("body", (0.12, 0.2, 0.32, 1)), paint("glass", (0.05, 0.07, 0.09, 1)), paint("tyre", (0.02, 0.02, 0.02, 1))
    car = [box((1.75, 4.2, 0.6), (0, 0, 0.68), body), box((1.65, 2.1, 0.55), (0, 0.25, 1.25), glass)]
    for x in (-0.85, 0.85):
        for y in (-1.35, 1.35):
            bpy.ops.mesh.primitive_cylinder_add(radius=0.36, depth=0.24, location=(x, y, 0.36), rotation=(0, 1.5708, 0))
            bpy.context.object.data.materials.append(tyre)
            car.append(bpy.context.object)
    save(car, os.path.join(folder, "car.glb"), export_apply=True)
    fresh()
    wood, edge = paint("wood", (0.28, 0.17, 0.08, 1)), paint("edge", (0.12, 0.08, 0.05, 1))
    save([box((1.1, 0.8, 0.8), (0, 0, 0.4), wood), box((1.14, 0.84, 0.1), (0, 0, 0.75), edge)], os.path.join(folder, "crate.glb"))
    fresh()

    def leaves(u, v, n):
        if 0.46 < u < 0.54 and v < 0.45:
            return (0.22, 0.14, 0.08, 1)
        if (u - 0.5) ** 2 + (v - 0.66) ** 2 * 1.3 < 0.11 and n > 0.12:
            return (0.1 + n * 0.12, 0.25 + n * 0.15, 0.06, 1)
        return (0, 0, 0, 0)

    img = picture(os.path.join(folder, "oak-leaves.png"), 128, 128, leaves)
    m = bpy.data.materials.new("card")
    m.use_nodes = True
    nt = m.node_tree
    tex = nt.nodes.new("ShaderNodeTexImage")
    tex.image = img
    bsdf = nt.nodes["Principled BSDF"]
    bsdf.inputs["Roughness"].default_value = 1
    nt.links.new(tex.outputs["Color"], bsdf.inputs["Base Color"])
    clip = nt.nodes.new("ShaderNodeMath")  # an alpha test, as glTF's MASK
    clip.operation = "GREATER_THAN"
    clip.inputs[1].default_value = 0.5
    nt.links.new(tex.outputs["Alpha"], clip.inputs[0])
    nt.links.new(clip.outputs[0], bsdf.inputs["Alpha"])
    m.use_backface_culling = False
    cards = []
    for turn in (0, 1.5708):
        me = bpy.data.meshes.new("card")
        me.from_pydata([(-2, 0, 0), (2, 0, 0), (2, 0, 4.5), (-2, 0, 4.5)], [], [(0, 1, 2, 3)])
        uv = me.uv_layers.new(name="UVMap")
        for i, c in enumerate([(0, 0), (1, 0), (1, 1), (0, 1)]):
            uv.data[i].uv = c
        me.materials.append(m)
        o = bpy.data.objects.new("card", me)
        o.rotation_euler.z = turn
        bpy.context.scene.collection.objects.link(o)
        cards.append(o)
    bpy.context.view_layer.update()
    save(cards, os.path.join(folder, "oak.glb"))
    os.remove(os.path.join(folder, "oak-leaves.png"))
    # in the skills it's ground.jpg with its relief and roughness, made of this picture by surfaceDrawn (app/assets_surface.go)
    picture(os.path.join(folder, "ground.png"), 96, 96, lambda u, v, n: (0.2 + n * 0.08, 0.17 + n * 0.07, 0.13 + n * 0.05, 1))
    picture(os.path.join(folder, "sky.png"), 192, 64, lambda u, v, n: (0.62 - v * 0.28, 0.6 - v * 0.24, 0.58 - v * 0.12, 1))


os.makedirs(out, exist_ok=True)
if SHOOTER:
    os.makedirs(os.path.join(out, "characters"), exist_ok=True)
for name, colour in LOOKS.items():
    build(name, colour, os.path.join(out, "characters") if SHOOTER else out)
if SHOOTER:
    things(os.path.join(out, "assets"))
