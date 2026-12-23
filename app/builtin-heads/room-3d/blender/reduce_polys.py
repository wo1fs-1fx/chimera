"""reduce_polys.py - cut the triangle count of 3D models so games run smoother (Blender 4.2 - 5.x).

Three ways to use it
--------------------
1. Inside Blender: Scripting tab > Open this file > select the objects > Run Script.
   Each selected mesh drops to its "max_tris" custom property if it has one, else to a budget from
   its size (GAME_PRESET below), or to TARGET_TRIS if you set that.

2. From a terminal, on one file or a whole folder (GLB, glTF, FBX or OBJ in; GLB out):
     blender -b -P reduce_polys.py -- chair.glb chair_low.glb --tris 5000
     blender -b -P reduce_polys.py -- meshes/ meshes_low/ --preset mid --lods 3 --texture 1024
   Options:
     --tris N        triangles to keep per object (default: a budget from its size, see --preset)
     --preset P      low | mid | high budget table (default mid)
     --planar DEG    first merge flat areas within DEG degrees (default 1.5, 0 = off)
     --lods N        also write name_LOD1.. at 1/2, 1/4 ... of the triangles (Unity/Unreal read these names)
     --texture N     shrink textures larger than N pixels (e.g. 1024): less VRAM in the game
     --bake          re-bake colour + a normal map from the original onto the reduced mesh (best for
                     very big cuts, e.g. 150k -> 2k; uses Cycles on the GPU, slower)

3. From another script:
     import reduce_polys as rp
     before, after = rp.reduce_object(obj, 5000)
     rp.make_lods(obj, 3)

How it keeps textures working
-----------------------------
- weld: glTF files split vertices along UV seams; they are joined again (positions only, UVs stay per corner),
  so the mesh can't crack open when it is thinned,
- planar: nearly flat areas (table tops, drawer fronts, walls) are merged first - no change in shape,
  never across UV islands or materials,
- collapse: the rest goes down to the target with Blender's quadric edge collapse, triangulated,
- shading: smooth normals again, with edges sharper than 40 degrees kept sharp.
"""
import bmesh
import bpy
import math
import os
import sys
import time

TARGET_TRIS = 0          # Text Editor use: 0 = budget from size, or a fixed number like 5000
GAME_PRESET = "mid"      # low | mid | high
PLANAR_DEG = 1.5
SHARP_DEG = 40.0

# triangles per metre of the object's longest side, and the floor/ceiling of the budget
PRESETS = {
    "low": (2000, 300, 6000),
    "mid": (4000, 500, 12000),
    "high": (10000, 1500, 40000),
}


# ---------------------------------------------------------------- helpers

def tri_count(ob):
    me = ob.data
    me.calc_loop_triangles()
    return len(me.loop_triangles)


def budget_for(ob, preset="mid"):
    """A triangle budget from the object's real size (its longest side in metres)."""
    per_m, lo, hi = PRESETS.get(preset, PRESETS["mid"])
    longest = max(ob.dimensions) if ob.dimensions else 1.0
    return int(max(lo, min(hi, per_m * longest)))


def _apply_modifier(ob, mod):
    """Applies a modifier without operators (works in background mode, any context)."""
    deps = bpy.context.evaluated_depsgraph_get()
    deps.update()
    ev = ob.evaluated_get(deps)
    new = bpy.data.meshes.new_from_object(ev, preserve_all_data_layers=True, depsgraph=deps)
    old = ob.data
    ob.modifiers.remove(mod)
    new.name = old.name
    ob.data = new
    if old.users == 0:
        bpy.data.meshes.remove(old)


def _clear_custom_normals(me):
    """Custom normals from the file don't fit the thinned mesh; drop them (shade() makes new ones)."""
    a = me.attributes.get("custom_normal")  # Blender 4.4+ keeps them as this attribute
    if a is not None:
        me.attributes.remove(a)
        return
    if getattr(me, "has_custom_normals", False):  # older Blender: only the operator clears them
        users = [o for o in bpy.data.objects if o.data == me]
        if users:
            with bpy.context.temp_override(object=users[0], active_object=users[0]):
                bpy.ops.mesh.customdata_custom_splitnormals_clear()


def weld(ob, rel=1e-5):
    """Joins vertices at the same place (glTF splits them along UV seams). UVs are per corner, so they stay."""
    me = ob.data
    bm = bmesh.new()
    bm.from_mesh(me)
    size = max((max(v.co[i] for v in bm.verts) - min(v.co[i] for v in bm.verts)) for i in range(3)) if bm.verts else 1.0
    bmesh.ops.remove_doubles(bm, verts=bm.verts[:], dist=max(1e-7, rel * size))
    bm.to_mesh(me)
    bm.free()
    _clear_custom_normals(me)


def planar(ob, deg):
    if deg <= 0:
        return
    mod = ob.modifiers.new("rp_planar", "DECIMATE")
    mod.decimate_type = "DISSOLVE"
    mod.angle_limit = math.radians(deg)
    mod.delimit = {"UV", "MATERIAL", "SEAM", "SHARP"}
    mod.use_dissolve_boundaries = False
    _apply_modifier(ob, mod)
    tri = ob.modifiers.new("rp_tri", "TRIANGULATE")
    tri.quad_method = "BEAUTY"
    tri.ngon_method = "BEAUTY"
    _apply_modifier(ob, tri)


def collapse(ob, target):
    for _ in range(3):  # the modifier lands a little off the ratio; two or three passes get close
        n = tri_count(ob)
        if n <= target * 1.03:
            return
        mod = ob.modifiers.new("rp_collapse", "DECIMATE")
        mod.decimate_type = "COLLAPSE"
        mod.ratio = max(0.0005, target / n)
        mod.use_collapse_triangulate = True
        _apply_modifier(ob, mod)


def shade(ob, sharp_deg=SHARP_DEG):
    """Smooth shading, with edges sharper than sharp_deg kept sharp (no operators needed)."""
    me = ob.data
    bm = bmesh.new()
    bm.from_mesh(me)
    lim = math.radians(sharp_deg)
    for f in bm.faces:
        f.smooth = True
    for e in bm.edges:
        if len(e.link_faces) == 2:
            try:
                e.smooth = e.calc_face_angle() < lim
            except ValueError:
                e.smooth = False
    bm.to_mesh(me)
    bm.free()


def shrink_textures(ob, most):
    """Scales down every texture of the object's materials that is larger than `most` pixels."""
    done = []
    for slot in ob.material_slots:
        m = slot.material
        if not m or not m.node_tree:
            continue
        for n in m.node_tree.nodes:
            img = getattr(n, "image", None)
            if img is None or img.name in done or not img.size[0]:
                continue
            w, h = img.size
            if max(w, h) > most:
                k = most / max(w, h)
                img.scale(max(1, int(w * k)), max(1, int(h * k)))
                img.pack()
            done.append(img.name)
    return done


# ---------------------------------------------------------------- the main entry points

def reduce_object(ob, target=None, preset="mid", planar_deg=PLANAR_DEG, sharp_deg=SHARP_DEG):
    """Reduces one mesh object in place. Returns (triangles before, triangles after)."""
    if ob.type != "MESH":
        return 0, 0
    before = tri_count(ob)
    if not target:
        target = int(ob.get("max_tris", 0)) or budget_for(ob, preset)
    if before <= target:
        return before, before
    weld(ob)
    if tri_count(ob) > target:
        planar(ob, planar_deg)
    collapse(ob, target)
    shade(ob, sharp_deg)
    after = tri_count(ob)
    ob["tris_before"] = before
    ob["tris_after"] = after
    return before, after


def make_lods(ob, count, step=0.5):
    """Makes count-1 lower copies: name_LOD1 at step, name_LOD2 at step^2 ... and renames ob to name_LOD0."""
    base = ob.name
    n0 = tri_count(ob)
    made = []
    for i in range(1, count):
        cp = ob.copy()
        cp.data = ob.data.copy()
        for c in ob.users_collection:
            c.objects.link(cp)
        cp.name = "%s_LOD%d" % (base, i)
        collapse(cp, max(100, int(n0 * step ** i)))
        shade(cp)
        made.append(cp)
    ob.name = base + "_LOD0"
    return made


def bake_reduce(ob, target, size=1024, preset="mid"):
    """Thins a copy of ob, gives it fresh UVs and bakes ob's colour and surface detail (normal map)
    onto it with Cycles. The original stays (hidden); returns the new low object."""
    low = ob.copy()
    low.data = ob.data.copy()
    for c in ob.users_collection:
        c.objects.link(low)
    low.name = ob.name + "_low"
    weld(low)
    planar(low, PLANAR_DEG)
    collapse(low, target or budget_for(ob, preset))
    shade(low)
    # fresh UVs
    for uv in list(low.data.uv_layers):
        low.data.uv_layers.remove(uv)
    low.data.uv_layers.new(name="UVMap")
    view = bpy.context.view_layer
    for o in view.objects:
        o.select_set(False)
    low.select_set(True)
    view.objects.active = low
    bpy.ops.object.mode_set(mode="EDIT")
    bpy.ops.mesh.select_all(action="SELECT")
    bpy.ops.uv.smart_project(angle_limit=math.radians(66), island_margin=0.003)
    bpy.ops.object.mode_set(mode="OBJECT")
    # new material with two images to bake into
    col = bpy.data.images.new(low.name + "_color", size, size, alpha=False)
    nrm = bpy.data.images.new(low.name + "_normal", size, size, alpha=False)
    nrm.colorspace_settings.name = "Non-Color"
    mat = bpy.data.materials.new(low.name + "_mat")
    if not mat.node_tree:  # Blender 6 drops use_nodes (always on)
        mat.use_nodes = True
    nt = mat.node_tree
    bsdf = nt.nodes.get("Principled BSDF")
    tc = nt.nodes.new("ShaderNodeTexImage"); tc.image = col
    tn = nt.nodes.new("ShaderNodeTexImage"); tn.image = nrm
    nm = nt.nodes.new("ShaderNodeNormalMap")
    nt.links.new(tc.outputs["Color"], bsdf.inputs["Base Color"])
    nt.links.new(tn.outputs["Color"], nm.inputs["Color"])
    nt.links.new(nm.outputs["Normal"], bsdf.inputs["Normal"])
    low.data.materials.clear()
    low.data.materials.append(mat)
    sc = bpy.context.scene
    old_engine = sc.render.engine
    sc.render.engine = "CYCLES"
    _cycles_gpu(sc)
    sc.cycles.samples = 8
    reach = 0.02 * max(ob.dimensions)
    ob.hide_render = False
    ob.select_set(True)
    low.select_set(True)
    view.objects.active = low
    for img, kind in ((col, "DIFFUSE"), (nrm, "NORMAL")):
        nt.nodes.active = tc if img is col else tn
        kw = dict(type=kind, use_selected_to_active=True, cage_extrusion=reach, max_ray_distance=reach * 4, margin=4)
        if kind == "DIFFUSE":
            kw["pass_filter"] = {"COLOR"}
        bpy.ops.object.bake(**kw)
        img.pack()
    sc.render.engine = old_engine
    ob.hide_set(True)
    ob.hide_render = True
    return low


def _cycles_gpu(sc):
    try:
        prefs = bpy.context.preferences.addons["cycles"].preferences
        for kind in ("OPTIX", "CUDA", "HIP", "METAL", "ONEAPI"):
            try:
                prefs.compute_device_type = kind
                prefs.get_devices()
                if any(d.type == kind for d in prefs.devices):
                    for d in prefs.devices:
                        d.use = d.type == kind
                    sc.cycles.device = "GPU"
                    return kind
            except TypeError:
                continue
    except Exception:
        pass
    sc.cycles.device = "CPU"
    return "CPU"


# ---------------------------------------------------------------- files in, files out

def _import(path):
    before = set(bpy.data.objects)
    ext = os.path.splitext(path)[1].lower()
    if ext in (".glb", ".gltf"):
        bpy.ops.import_scene.gltf(filepath=path)
    elif ext == ".fbx":
        bpy.ops.import_scene.fbx(filepath=path)
    elif ext == ".obj":
        bpy.ops.wm.obj_import(filepath=path)
    else:
        raise SystemExit("can't read " + path)
    return [o for o in bpy.data.objects if o not in before]


def _export(objs, path):
    for o in bpy.context.view_layer.objects:
        o.select_set(False)
    for o in objs:
        o.select_set(True)
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    bpy.ops.export_scene.gltf(filepath=path, export_format="GLB", use_selection=True, export_apply=True)


def reduce_file(src, dst, tris=None, preset="mid", planar_deg=PLANAR_DEG, lods=1, texture=0, bake=False):
    bpy.ops.wm.read_factory_settings(use_empty=True)
    t0 = time.time()
    new = _import(src)
    meshes = [o for o in new if o.type == "MESH"]
    rows, out = [], []
    for ob in meshes:
        if bake:
            low = bake_reduce(ob, tris, preset=preset)
            rows.append((ob.name, tri_count(ob), tri_count(low)))
            ob = low
        else:
            b, a = reduce_object(ob, tris, preset, planar_deg)
            rows.append((ob.name, b, a))
        if texture:
            shrink_textures(ob, texture)
        out.append(ob)
        if lods > 1:
            out += make_lods(ob, lods)
    keep = out + [o for o in new if o.type != "MESH"]
    _export(keep, dst)
    for name, b, a in rows:
        print("reduce_polys: %s  %s: %d -> %d triangles (%.0f%% fewer)" % (os.path.basename(src), name, b, a, 100 * (1 - a / max(1, b))))
    print("reduce_polys: wrote %s in %.1f s (%.1f MB)" % (dst, time.time() - t0, os.path.getsize(dst) / 1e6))


def _cli(argv):
    import argparse
    p = argparse.ArgumentParser(prog="reduce_polys.py")
    p.add_argument("src")
    p.add_argument("dst")
    p.add_argument("--tris", type=int, default=0)
    p.add_argument("--preset", default="mid", choices=sorted(PRESETS))
    p.add_argument("--planar", type=float, default=PLANAR_DEG)
    p.add_argument("--lods", type=int, default=1)
    p.add_argument("--texture", type=int, default=0)
    p.add_argument("--bake", action="store_true")
    a = p.parse_args(argv)
    exts = (".glb", ".gltf", ".fbx", ".obj")
    if os.path.isdir(a.src):
        jobs = [(os.path.join(a.src, f), os.path.join(a.dst, os.path.splitext(f)[0] + ".glb"))
                for f in sorted(os.listdir(a.src)) if f.lower().endswith(exts)]
    else:
        jobs = [(a.src, a.dst)]
    for s, d in jobs:
        reduce_file(s, d, a.tris or None, a.preset, a.planar, a.lods, a.texture, a.bake)


def _selected():
    """Text Editor use: reduce the selected meshes in the open file."""
    total_b = total_a = 0
    for ob in bpy.context.selected_objects:
        if ob.type != "MESH":
            continue
        b, a = reduce_object(ob, TARGET_TRIS or None, GAME_PRESET)
        total_b += b
        total_a += a
        print("reduce_polys: %s %d -> %d" % (ob.name, b, a))
    print("reduce_polys: selected objects %d -> %d triangles" % (total_b, total_a))


if __name__ == "__main__":
    if "--" in sys.argv:
        _cli(sys.argv[sys.argv.index("--") + 1:])
    else:
        _selected()
