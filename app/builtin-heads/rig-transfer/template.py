"""Builds a rig template from a rigged character and its animation files, for the rig Head.
Run it once per template with the Blender Chimera uses:

    blender -b --factory-startup --disable-autoexec --python template.py -- <config.json> <templates folder>

config.json:
    {"name": "hero",
     "rig": "~/assets/hero-pack/hero.fbx",           a rigged, skinned character (FBX or GLB)
     "parts": ["Body", "Eyes"],                      its meshes to use (default: all)
     "skip_source": ["Eyes"],                        meshes that don't give skin weights (inner parts)
     "textures_dir": "~/assets/hero-pack/textures",  for the template's picture (optional)
     "materials": {"M_Body": ["body_albedo.tga", "body_normal.tga", null]},
     "anims": {"Idle": "~/assets/hero-pack/idle.fbx",
               "Walk": {"file": "~/assets/hero-pack/library.glb", "action": "Walk_Loop"}},
     "fps": 24,
     "picture": "grey"}                              the pose picture as a grey mannequin (default
                                                     "textured"): bare skin would tint new characters

It writes <templates>/<name>/: template.blend (the skeleton in metres, the skinned body and the
animations as actions), template.json, template.png (the pose picture to draw new characters
from) and template-alpha.png (its outline). Keep templates out of public places: they hold the
pack's own skeleton, body and animations."""
import json, math, os, sys

import bpy
from mathutils import Matrix, Vector

SIZE = 1024


def select_only(*objects):
    bpy.ops.object.select_all(action="DESELECT")
    for o in objects:
        o.select_set(True)
    bpy.context.view_layer.objects.active = objects[0]


def import_file(path):
    before = set(bpy.context.scene.objects)
    path = os.path.expanduser(path)
    if path.lower().endswith((".glb", ".gltf")):
        bpy.ops.import_scene.gltf(filepath=path)
    else:
        try:
            bpy.ops.import_scene.fbx(filepath=path)
        except Exception:
            bpy.ops.wm.fbx_import(filepath=path)
    return [o for o in bpy.context.scene.objects if o not in before]


def short(name):
    return name.split(".")[0]


def dress(textures_dir, materials):
    for mat in bpy.data.materials:
        spec = materials.get(short(mat.name))
        if not spec:
            continue
        albedo, normal, opacity = (list(spec) + [None, None, None])[:3]
        mat.use_nodes = True
        nt = mat.node_tree
        nt.nodes.clear()
        out = nt.nodes.new("ShaderNodeOutputMaterial")
        p = nt.nodes.new("ShaderNodeBsdfPrincipled")
        nt.links.new(p.outputs[0], out.inputs["Surface"])
        p.inputs["Roughness"].default_value = 0.65

        def tex(rel, colour=True):
            node = nt.nodes.new("ShaderNodeTexImage")
            node.image = bpy.data.images.load(os.path.join(os.path.expanduser(textures_dir), rel), check_existing=True)
            if not colour:
                node.image.colorspace_settings.name = "Non-Color"
            return node

        if albedo:
            nt.links.new(tex(albedo).outputs["Color"], p.inputs["Base Color"])
        if normal:
            nm = nt.nodes.new("ShaderNodeNormalMap")
            nt.links.new(tex(normal, False).outputs["Color"], nm.inputs["Color"])
            nt.links.new(nm.outputs["Normal"], p.inputs["Normal"])
        if opacity:
            nt.links.new(tex(opacity, False).outputs["Color"], p.inputs["Alpha"])


def bounds(meshes):
    deps = bpy.context.evaluated_depsgraph_get()
    pts = []
    for ob in meshes:
        ev = ob.evaluated_get(deps)
        me = ev.to_mesh()
        pts += [ev.matrix_world @ v.co for v in me.vertices]
        ev.to_mesh_clear()
    return (Vector((min(p.x for p in pts), min(p.y for p in pts), min(p.z for p in pts))),
            Vector((max(p.x for p in pts), max(p.y for p in pts), max(p.z for p in pts))))


def metres(rig, meshes):
    """A copy of the skeleton with no object scale or turn, the meshes moved onto it."""
    new = rig.copy()
    new.data = rig.data.copy()
    new.animation_data_clear()
    bpy.context.collection.objects.link(new)
    world = new.matrix_world.copy()
    new.parent = None
    new.matrix_world = world
    select_only(new)
    bpy.ops.object.transform_apply(location=True, rotation=True, scale=True)
    for ob in meshes:
        world = ob.matrix_world.copy()
        ob.parent = new
        ob.matrix_world = world
        for m in ob.modifiers:
            if m.type == "ARMATURE":
                m.object = new
    bpy.data.objects.remove(rig)
    new.name = "rig"
    return new


def bake(target, source, clip):
    """Plays the animation file's skeleton and records the same world turn of every bone on the
    target (the files' rest poses can differ, so their raw keys can't be reused). The root and
    hips also move, scaled to the target's hip height. source is a file, or {"file": ..., "action":
    ...} for a file holding many animations."""
    path, wanted_action = (source["file"], source.get("action")) if isinstance(source, dict) else (source, None)
    before, actions_before = set(bpy.data.objects), set(bpy.data.actions)
    import_file(path)
    new = [o for o in bpy.data.objects if o not in before]
    src = next(o for o in new if o.type == "ARMATURE")
    scene = bpy.context.scene
    if wanted_action:
        animation = src.animation_data or src.animation_data_create()
        for track in list(animation.nla_tracks):
            animation.nla_tracks.remove(track)
        action = bpy.data.actions.get(wanted_action)
        if action is None:
            raise SystemExit("no animation %r in %s; it has: %s" % (wanted_action, path, ", ".join(sorted(a.name for a in set(bpy.data.actions) - actions_before))))
        animation.action = action
        if getattr(action, "slots", None) and animation.action_slot is None:
            animation.action_slot = action.slots[0]
    first, last = (int(round(v)) for v in src.animation_data.action.frame_range)
    ratio = 1.0
    if "pelvis" in src.data.bones and "pelvis" in target.data.bones:
        theirs = (src.matrix_world @ src.data.bones["pelvis"].head_local).z
        ours = (target.matrix_world @ target.data.bones["pelvis"].head_local).z
        ratio = ours / theirs if theirs > 0.1 else 1.0
    order = []

    def walk(b):
        order.append(b)
        for c in b.children:
            walk(c)

    for b in target.data.bones:
        if not b.parent:
            walk(b)
    target.animation_data_create()
    out = bpy.data.actions.new(clip)
    out.use_fake_user = True
    target.animation_data.action = out
    for pb in target.pose.bones:
        pb.rotation_mode = "QUATERNION"
    to_target = target.matrix_world.inverted()
    moving = {order[0].name, "pelvis", "Hips", "hips"}
    previous = {}
    for frame in range(first, last + 1):
        scene.frame_set(frame)
        pose = {}
        for b in order:
            pb = target.pose.bones[b.name]
            base = pose[b.parent.name] @ b.parent.matrix_local.inverted() @ b.matrix_local if b.parent else b.matrix_local.copy()
            spb = src.pose.bones.get(b.name)
            if spb is None:
                pose[b.name] = base
                continue
            world = to_target @ src.matrix_world @ spb.matrix
            where = world.to_translation() * ratio if b.name in moving else base.to_translation()
            wanted = Matrix.LocRotScale(where, world.to_quaternion(), Vector((1, 1, 1)))
            pose[b.name] = wanted
            basis = base.inverted() @ wanted
            q = basis.to_quaternion()
            if b.name in previous:
                q.make_compatible(previous[b.name])
            previous[b.name] = q
            pb.rotation_quaternion = q
            pb.keyframe_insert("rotation_quaternion", frame=frame - first)
            if b.name in moving:
                pb.location = basis.to_translation()
                pb.keyframe_insert("location", frame=frame - first)
    for o in new:
        bpy.data.objects.remove(o)
    for a in set(bpy.data.actions) - actions_before - {out}:
        bpy.data.actions.remove(a)
    out.name = clip  # an imported animation of the same name would have made it clip.001
    target.animation_data.action = None
    for pb in target.pose.bones:
        pb.matrix_basis = Matrix()
    return last - first + 1


def render_picture(meshes, folder):
    """The front view in the rest pose, straight on: what a new character is drawn from."""
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    scene.cycles.samples = 48
    scene.cycles.use_denoising = True
    scene.view_settings.view_transform = "Standard"
    world = bpy.data.worlds.new("studio")
    scene.world = world
    world.use_nodes = True
    bg = world.node_tree.nodes["Background"]
    bg.inputs["Color"].default_value = (0.75, 0.77, 0.8, 1)
    bg.inputs["Strength"].default_value = 0.65
    lights = []
    for energy, rx, rz in ((2.4, 50, -35), (1.0, 65, 55), (1.2, 45, 160)):
        light = bpy.data.lights.new("sun", "SUN")
        light.energy, light.angle = energy, math.radians(12)
        ob = bpy.data.objects.new("sun", light)
        ob.rotation_euler = (math.radians(rx), 0, math.radians(rz))
        scene.collection.objects.link(ob)
        lights.append(ob)
    lo, hi = bounds(meshes)
    centre = (lo + hi) / 2
    cam = bpy.data.cameras.new("camera")
    cam.type = "ORTHO"
    cam.ortho_scale = 1.08 * max(hi.x - lo.x, hi.z - lo.z)
    co = bpy.data.objects.new("camera", cam)
    co.location = centre + Vector((0, -10, 0))
    co.rotation_euler = Vector((0, 1, 0)).to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(co)
    scene.camera = co
    scene.render.resolution_x = scene.render.resolution_y = SIZE
    scene.render.film_transparent = True
    alpha = os.path.join(folder, "template-alpha.png")
    scene.render.filepath = alpha
    bpy.ops.render.render(write_still=True)
    img = bpy.data.images.load(alpha)
    w, h = img.size
    px = list(img.pixels)
    flat = bpy.data.images.new("on white", w, h, alpha=False)
    out = []
    cols, rows = [], []
    for i in range(w * h):
        r, g, b, a = px[4 * i:4 * i + 4]
        out += [r * a + 0.86 * (1 - a), g * a + 0.86 * (1 - a), b * a + 0.86 * (1 - a), 1.0]
        if a > 0.5:
            cols.append(i % w)
            rows.append(i // w)
    flat.pixels.foreach_set(out)
    flat.filepath_raw = os.path.join(folder, "template.png")
    flat.file_format = "PNG"
    flat.save()
    for o in lights + [co]:
        bpy.data.objects.remove(o)
    silhouette = [min(cols) / w, (max(cols) + 1) / w, min(rows) / h, (max(rows) + 1) / h]  # v upward
    return {"centre": list(centre), "ortho": cam.ortho_scale, "size": [SIZE, SIZE]}, silhouette, (lo, hi)


def main():
    config_path, templates = sys.argv[sys.argv.index("--") + 1:][:2]
    with open(config_path) as f:
        cfg = json.load(f)
    folder = os.path.join(os.path.expanduser(templates), cfg["name"])
    os.makedirs(folder, exist_ok=True)
    bpy.ops.wm.read_factory_settings(use_empty=True)
    bpy.context.scene.render.fps = int(cfg.get("fps", 24))
    objects = import_file(cfg["rig"])
    rig = next(o for o in objects if o.type == "ARMATURE")
    parts = cfg.get("parts")
    meshes = []
    for o in objects:
        if o.type != "MESH":
            continue
        if parts and short(o.name) not in parts or o.name.startswith(("PROXY", "Icosphere")):
            bpy.data.objects.remove(o)
            continue
        meshes.append(o)
    if not meshes:
        raise SystemExit("no meshes left: check 'parts' against the rig file")
    dress(cfg.get("textures_dir", ""), cfg.get("materials", {}))
    if cfg.get("picture") == "grey":
        clay = bpy.data.materials.new("clay")
        clay.use_nodes = True
        p = clay.node_tree.nodes["Principled BSDF"]
        p.inputs["Base Color"].default_value = (0.085, 0.085, 0.09, 1)
        p.inputs["Roughness"].default_value = 0.7
        for o in meshes:
            o.data.materials.clear()
            o.data.materials.append(clay)
            for poly in o.data.polygons:
                poly.material_index = 0
    rig = metres(rig, meshes)
    bpy.context.view_layer.update()
    camera, silhouette, (lo, hi) = render_picture(meshes, folder)
    lengths = {}
    for clip, path in cfg["anims"].items():
        lengths[clip] = bake(rig, path, clip)
        print("baked", clip, lengths[clip], "frames", flush=True)
    skip = cfg.get("skip_source", [])
    for o in meshes:
        o.data.materials.clear()
        o["source"] = short(o.name) not in skip
    # Only the skeleton, body and animations are written: a whole saved file would keep this
    # computer's folder names (the window's file history, image paths), which a shared template
    # mustn't carry.
    bpy.data.libraries.write(os.path.join(folder, "template.blend"), {rig, *meshes, *bpy.data.actions},
                             path_remap="NONE", fake_user=True, compress=True)
    meta = {"name": cfg["name"], "camera": camera, "silhouette": silhouette, "lo": list(lo), "hi": list(hi),
            "clips": lengths, "fps": bpy.context.scene.render.fps, "bones": len(rig.data.bones)}
    with open(os.path.join(folder, "template.json"), "w") as f:
        json.dump(meta, f, indent=1)
    print("TEMPLATE", folder, json.dumps(meta["clips"]))


if __name__ == "__main__":
    main()
