"""Run in Blender 5.2 (background): build one machine with the machine kit, name its parts, save it,
and render the perception study's passes for the base state and for each change.

    blender -b --factory-startup --python vmc_scene.py -- <job.json>

The job (written by make_study.py): {"kit": kit.py, "build": source of build(k), "names": [part names
in call order], "blend": the .blend to save, "out": a folder, "width", "height", "states": [{"id",
"part", "kind", ...the change's parameters}], "palette": [[r, g, b], ...] (sRGB 0-255, the parts
pass), "repaint": [[r, g, b], ...] (colours a repainted part may take)}.

Writes <out>/<state>/<view>.<pass>.png for the passes clay (RGBA, see-through background), ids (RGB,
exact colours) and parts (RGBA), and <out>/facts.json. The passes follow docs/vmc-build.md's
"The Blender passes, exactly", rendered here without Chimera's sandbox."""
import json, math, os, re, sys, time

import bpy
import numpy as np
from mathutils import Matrix, Vector

JOB = json.load(open(sys.argv[sys.argv.index("--") + 1]))
W, H = int(JOB.get("width", 1024)), int(JOB.get("height", 640))


def load_kit(path):
    """kit.py runs main() at its end; take everything before that line."""
    src = open(path).read()
    src = re.sub(r"\nmain\(\)\s*$", "\n", src)
    ns = {"__name__": "kit", "__file__": path}
    exec(compile(src, path, "exec"), ns)
    return ns


def build_machine():
    kitns = load_kit(JOB["kit"])
    bpy.ops.wm.read_factory_settings(use_empty=True)
    kit = kitns["Kit"]()
    ns = {"__name__": "machine", "math": math, "k": kit}
    exec(compile(JOB["build"], "build.py", "exec"), ns)  # "build.py" so the kit records each call's line
    ns["build"](kit)
    if kit.warnings:
        print("kit warnings:", kit.warnings)
    names = JOB["names"]
    if len(kit.parts) != len(names):
        raise SystemExit("the build made %d parts, the names list has %d" % (len(kit.parts), len(names)))
    parts = []
    for rec, name in zip(kit.parts, names):
        objs = [o for o in rec["objects"] if o.name in bpy.data.objects]
        bpy.ops.object.select_all(action="DESELECT")
        for o in objs:
            o.select_set(True)
        bpy.context.view_layer.objects.active = objs[0]
        bpy.ops.object.convert(target="MESH")  # applies the bevels
        if len(objs) > 1:
            bpy.ops.object.join()
        ob = bpy.context.view_layer.objects.active
        bpy.ops.object.transform_apply(location=False, rotation=True, scale=True)
        bpy.ops.object.origin_set(type="ORIGIN_GEOMETRY", center="BOUNDS")
        ob.name = name
        ob.data.name = name
        ob.rotation_mode = "XYZ"
        parts.append(ob)
    # Stand it on z = 0, as the kit's studio does.
    lo, hi = bounds(parts)
    for ob in parts:
        ob.location.z -= lo.z
    bpy.context.view_layer.update()
    return parts


def bounds(objs):
    deps = bpy.context.evaluated_depsgraph_get()
    lo, hi = Vector((1e9,) * 3), Vector((-1e9,) * 3)
    for ob in objs:
        ev = ob.evaluated_get(deps)
        for c in ev.bound_box:
            p = ev.matrix_world @ Vector(c)
            lo = Vector(map(min, lo, p))
            hi = Vector(map(max, hi, p))
    return lo, hi


def part_bounds(ob):
    deps = bpy.context.evaluated_depsgraph_get()
    ev = ob.evaluated_get(deps)
    me = ev.to_mesh()
    pts = [ev.matrix_world @ v.co for v in me.vertices]
    ev.to_mesh_clear()
    lo = Vector((min(p.x for p in pts), min(p.y for p in pts), min(p.z for p in pts)))
    hi = Vector((max(p.x for p in pts), max(p.y for p in pts), max(p.z for p in pts)))
    return lo, hi


def cameras(parts):
    """The rig: a three-quarter view (the kit's front-left framing) and an orthographic left side view,
    both framed on the base state's bounds and then frozen."""
    scene = bpy.context.scene
    lo, hi = bounds(parts)
    centre = (lo + hi) / 2
    cams = {}
    # three-quarter, perspective, as kit.py frames it (az 36 from the front toward the left, el 13 down)
    cam = bpy.data.cameras.new("threequarter")
    cam.lens, cam.sensor_width, cam.sensor_fit = 50.0, 36.0, "HORIZONTAL"
    az, el = math.radians(36), math.radians(13)
    forward = -Vector((math.cos(el) * math.cos(az), math.cos(el) * math.sin(az), math.sin(el)))
    right = forward.cross(Vector((0, 0, 1))).normalized()
    up = right.cross(forward).normalized()
    cam.clip_end = 1000
    co = bpy.data.objects.new("threequarter", cam)
    co.rotation_euler = forward.to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(co)
    scene.render.resolution_x, scene.render.resolution_y = W, H
    # Fit the machine's own vertices (its box's corners leave too much room in a three-quarter view),
    # then step back so it fills about 90% of the frame.
    deps = bpy.context.evaluated_depsgraph_get()
    flat = []
    for ob in parts:
        ev = ob.evaluated_get(deps)
        me = ev.to_mesh()
        mw = ev.matrix_world
        for i, v in enumerate(me.vertices):
            if i % 3 == 0:
                flat.extend(mw @ v.co)
        ev.to_mesh_clear()
    bpy.context.view_layer.update()
    loc, _ = co.camera_fit_coords(deps, flat)
    depth = (centre - loc).dot(forward)
    co.location = loc - forward * depth * (1 / 0.9 - 1)
    cams["threequarter"] = co
    # side, orthographic, from the machine's left (+Y) looking toward -Y: the front (+X) is on the picture's left
    cam = bpy.data.cameras.new("side")
    cam.type, cam.sensor_fit = "ORTHO", "HORIZONTAL"
    size = hi - lo
    cam.ortho_scale = max(size.x / 0.88, size.z * (W / H) / 0.86)
    cam.clip_end = 1000
    co = bpy.data.objects.new("side", cam)
    co.location = Vector((centre.x, hi.y + 30.0, centre.z))
    co.rotation_euler = Vector((0, -1, 0)).to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(co)
    cams["side"] = co
    return cams, lo, hi


def lin(c):
    """sRGB 0-255 to the linear value Workbench takes as an object colour."""
    v = c / 255.0
    return v / 12.92 if v <= 0.04045 else ((v + 0.055) / 1.055) ** 2.4


def set_pass(scene, kind):
    sh = scene.display.shading
    scene.render.engine = "BLENDER_WORKBENCH"
    scene.render.resolution_x, scene.render.resolution_y, scene.render.resolution_percentage = W, H, 100
    scene.render.image_settings.file_format = "PNG"
    scene.render.image_settings.color_depth = "8"
    scene.render.dither_intensity = 0.0
    scene.view_settings.look = "None"
    sh.show_xray = False
    sh.show_backface_culling = False
    if kind == "ids":
        sh.light = "FLAT"
        sh.color_type = "OBJECT"
        sh.show_cavity = False
        sh.show_object_outline = False
        sh.show_shadows = False
        sh.show_specular_highlight = False
        scene.display.render_aa = "OFF"
        scene.render.film_transparent = False
        scene.render.image_settings.color_mode = "RGB"
        scene.view_settings.view_transform = "Raw"
    else:
        sh.light = "STUDIO"
        sh.color_type = "SINGLE" if kind == "clay" else "OBJECT"
        sh.single_color = (0.6, 0.6, 0.6)
        sh.show_cavity = True
        sh.cavity_type = "BOTH"
        sh.show_object_outline = True
        sh.object_outline_color = (0.0, 0.0, 0.0)
        sh.show_shadows = False
        sh.show_specular_highlight = False
        scene.display.render_aa = "8"
        scene.render.film_transparent = True
        scene.render.image_settings.color_mode = "RGBA"
        scene.view_settings.view_transform = "Standard"


def render_to(path):
    scene = bpy.context.scene
    scene.render.filepath = path
    bpy.ops.render.render(write_still=True)


def read_png(path):
    img = bpy.data.images.load(path, check_existing=False)
    img.colorspace_settings.name = "Non-Color"
    w, h = img.size
    a = np.empty(w * h * 4, np.float32)
    img.pixels.foreach_get(a)
    bpy.data.images.remove(img)
    return np.rint(a.reshape(h, w, 4)[::-1, :, :3] * 255).astype(np.int32)


def count_ids(path, ids):
    px = read_png(path).reshape(-1, 3)
    cols = np.array([ids[n] for n in ids], np.int32)
    names = list(ids)
    # every pixel to its nearest id colour (within 12 per channel), black is the background
    out = {}
    d = np.abs(px[:, None, :] - cols[None, :, :]).max(axis=2)
    best = d.argmin(axis=1)
    ok = d[np.arange(len(px)), best] <= 12
    for i, n in enumerate(names):
        c = int(np.count_nonzero(ok & (best == i)))
        if c:
            out[n] = c
    return out


def main():
    t0 = time.time()
    parts = build_machine()
    by = {ob.name: ob for ob in parts}
    cams, lo, hi = cameras(parts)
    scene = bpy.context.scene
    world = bpy.data.worlds.new("black")
    world.color = (0.0, 0.0, 0.0)
    scene.world = world
    os.makedirs(os.path.dirname(JOB["blend"]), exist_ok=True)
    bpy.ops.wm.save_as_mainfile(filepath=JOB["blend"], compress=True)

    # ids colours: each channel a multiple of 8 and 64 apart from the next, never black (the background)
    steps = [40, 104, 168, 232]
    grid = [(r, g, b) for r in steps for g in steps for b in steps]
    order = sorted(range(64), key=lambda i: (i * 37) % 64)  # 37 is prime to 64: a fixed shuffle
    ids = {ob.name: list(grid[order[i]]) for i, ob in enumerate(parts)}

    out = JOB["out"]
    facts = {"parts": {}, "views": {}, "ids": ids, "parts_colors": {}, "pixels": {}, "repainted": {},
             "machine_box": [list(lo), list(hi)], "blender": bpy.app.version_string}
    for ob in parts:
        plo, phi = part_bounds(ob)
        facts["parts"][ob.name] = {"lo": [round(v, 4) for v in plo], "hi": [round(v, 4) for v in phi],
                                   "dims": [round(v, 4) for v in (phi - plo)], "centre": [round(v, 4) for v in ob.location]}
    for v, co in cams.items():
        facts["views"][v] = {"matrix": [list(r) for r in co.matrix_world], "type": co.data.type,
                             "lens": co.data.lens, "ortho_scale": co.data.ortho_scale, "width": W, "height": H}

    def set_colors(kind, view, state):
        for ob in parts:
            if kind == "ids":
                c = ids[ob.name]
                ob.color = (c[0] / 255.0, c[1] / 255.0, c[2] / 255.0, 1.0)
            elif kind == "parts":
                c = facts["parts_colors"][view].get(ob.name)
                if state.get("kind") == "repainted" and state.get("part") == ob.name:
                    c = facts["repainted"][state["id"] + ":" + view]
                if c is None:
                    ob.color = (0.6, 0.6, 0.6, 1.0)
                else:
                    ob.color = (lin(c[0]), lin(c[1]), lin(c[2]), 1.0)

    def apply(state):
        kept = {}
        part = state.get("part")
        if not part:
            return kept
        ob = by[part]
        kept = {"loc": ob.location.copy(), "rot": ob.rotation_euler.copy(), "scale": ob.scale.copy(), "hide": ob.hide_render}
        k = state["kind"]
        if k == "moved":
            ob.location = ob.location + Vector(state["vec"])
        elif k == "turned":
            i = "XYZ".index(state["axis"])
            r = ob.rotation_euler.copy()
            r[i] += math.radians(state["deg"])
            ob.rotation_euler = r
        elif k == "resized":
            f = state["factor"]
            ob.scale = (ob.scale.x * f, ob.scale.y * f, ob.scale.z * f)
        elif k == "removed":
            ob.hide_render = True
        elif k == "mirrored":
            ob.scale = (-ob.scale.x, ob.scale.y, ob.scale.z)
        bpy.context.view_layer.update()
        return kept

    def restore(state, kept):
        if not kept:
            return
        ob = by[state["part"]]
        ob.location, ob.rotation_euler, ob.scale, ob.hide_render = kept["loc"], kept["rot"], kept["scale"], kept["hide"]
        bpy.context.view_layer.update()

    states = JOB["states"]
    base = next(s for s in states if s["id"] == "base")
    # the base ids pass first: it ranks the parts for the parts pass's colours, per view
    for v, co in cams.items():
        scene.camera = co
        set_pass(scene, "ids")
        set_colors("ids", v, base)
        path = os.path.join(out, "base", v + ".ids.png")
        render_to(path)
        px = count_ids(path, ids)
        ranked = sorted(px, key=lambda n: -px[n])[:20]
        facts["parts_colors"][v] = {n: JOB["palette"][i] for i, n in enumerate(ranked)}
    for s in states:
        if s.get("kind") == "repainted":
            for v in cams:
                old = facts["parts_colors"][v].get(s["part"])
                used = list(facts["parts_colors"][v].values())
                pick = next((c for c in JOB["repaint"] if c not in used and (old is None or sum(abs(a - b) for a, b in zip(c, old)) > 200)), JOB["repaint"][0])
                facts["repainted"][s["id"] + ":" + v] = pick

    for s in states:
        kept = apply(s)
        facts["pixels"][s["id"]] = {}
        for v, co in cams.items():
            scene.camera = co
            for kind in ("ids", "clay", "parts"):
                if s["id"] == "base" and kind == "ids":
                    path = os.path.join(out, "base", v + ".ids.png")
                else:
                    set_pass(scene, kind)
                    set_colors(kind, v, s)
                    path = os.path.join(out, s["id"], "%s.%s.png" % (v, kind))
                    render_to(path)
                if kind == "ids":
                    facts["pixels"][s["id"]][v] = count_ids(path, ids)
        restore(s, kept)
        print("rendered", s["id"], "%.1f s" % (time.time() - t0), flush=True)
    with open(os.path.join(out, "facts.json"), "w") as f:
        json.dump(facts, f, indent=1)
    print("done in %.1f s" % (time.time() - t0))


main()
