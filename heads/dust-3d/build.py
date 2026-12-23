"""Builds a Sand3D program Dust wrote, in Blender: <out>/<name>.glb (Sand3D's own export, in metres), its trace
(<name>.trace.json: boxes, parts, names), a preview picture (<name>_preview.png) and facts.json, which run.py reads.
As Dust's model card runs a program: a program that only defines functions gets a call of its first one. The model is
told (MODEL_OK and its facts) as soon as it's saved, so that run.py can let Dust go before the preview is rendered.

  blender -b --factory-startup --python-exit-code 1 --python build.py -- <program.py> <out_dir> <sand3d_dir> <name>
"""
import ast
import json
import math
import os
import sys
import time
import traceback
import warnings

program_path, out_dir, sand3d_dir, name = sys.argv[sys.argv.index("--") + 1:][:4]
sys.path.insert(0, sand3d_dir)

import bpy  # noqa: E402
from mathutils import Vector  # noqa: E402

import sand3d as s3d  # noqa: E402

facts = {"sand3d": s3d.__version__, "blender": bpy.app.version_string}
t0 = time.time()


def say(fraction, message):
    print("PROGRESS %.3f %s" % (fraction, message), flush=True)


def keep_facts():
    facts["seconds"] = round(time.time() - t0, 1)
    with open(os.path.join(out_dir, "facts.json"), "w") as f:
        json.dump(facts, f, indent=1)


def done(code):
    keep_facts()
    sys.stdout.flush()
    os._exit(code)  # nothing of the program's left to run at exit


def failed(why, tb=""):
    facts.update(error=why, traceback=tb[-4000:])
    print("BUILD_FAILED", why, flush=True)
    done(1)


program = open(program_path, encoding="utf-8").read()
try:
    tree = ast.parse(program)
except SyntaxError as e:
    failed("SyntaxError: %s (line %s)" % (e.msg, e.lineno))
defs = [n.name for n in tree.body if isinstance(n, ast.FunctionDef)]
builds = any(isinstance(x, ast.Call) for n in tree.body
             if not isinstance(n, (ast.FunctionDef, ast.Import, ast.ImportFrom)) for x in ast.walk(n))
facts.update(lines=len(program.splitlines()), functions=defs)

say(0.1, "Building the program in Blender")
s3d.empty_scene()
result = None
caught = []
try:
    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        scope = {"__name__": "__dust__"}
        exec(compile(program, os.path.basename(program_path), "exec"), scope)
        if defs and not builds:
            result = scope[defs[0]]()
except (Exception, SystemExit) as e:
    tb = traceback.format_exc()
    line = ""
    for frame in reversed(traceback.extract_tb(e.__traceback__)):
        if frame.filename == os.path.basename(program_path):
            lines = program.splitlines()
            said = lines[frame.lineno - 1].strip() if 0 < (frame.lineno or 0) <= len(lines) else ""
            line = " (its line %d: %s)" % (frame.lineno, said[:160]) if said else " (its line %d)" % frame.lineno
            break
    failed("%s: %s%s" % (type(e).__name__, str(e)[:600], line), tb)
facts["warnings"] = sorted({str(w.message)[:200] for w in caught})[:12]

meshes = [o for o in bpy.context.scene.objects if o.type == "MESH" and len(o.data.vertices)]
if not meshes:
    failed("the program built nothing to see (no mesh with any vertices)")


def top(o):
    while o.parent is not None:
        o = o.parent
    return o


tops = {top(o) for o in bpy.context.scene.objects if o.type in ("MESH", "LIGHT")}
root = result.root if isinstance(result, s3d.Handle) else result
if not isinstance(root, bpy.types.Object) or {top(root)} != tops:
    # what it returned doesn't hold everything it built (or it returned nothing): all of it, in one group
    root = s3d.group(name, *sorted(tops, key=lambda o: o.name))
say(0.4, "Saving the GLB")
glb = os.path.join(out_dir, name + ".glb")
trace = os.path.join(out_dir, name + ".trace.json")
try:
    s3d.export(root, glb, trace=trace)
except Exception as e:
    failed("export: %s: %s" % (type(e).__name__, e), traceback.format_exc())

deps = bpy.context.evaluated_depsgraph_get()
tris = 0
corners = []
for o in meshes:
    ev = o.evaluated_get(deps)
    corners += [ev.matrix_world @ Vector(c) for c in ev.bound_box]
    mesh = ev.to_mesh()
    mesh.calc_loop_triangles()
    tris += len(mesh.loop_triangles)
    ev.to_mesh_clear()


def pieces(objs, share=0.01, most=400):
    """How many separate pieces the parts make, and the names in all but the biggest piece. Two parts are joined when
    one goes through the other (an axle in a wheel), when they come within `share` of the object's longest side of each
    other, or when one is inside the other's box. None past `most` parts."""
    if not objs or len(objs) > most:
        return None, []
    import numpy as np
    from mathutils.bvhtree import BVHTree
    shapes = []
    for o in objs:
        ev = o.evaluated_get(deps)
        mesh = ev.to_mesh()
        co = np.empty(len(mesh.vertices) * 3)
        mesh.vertices.foreach_get("co", co)
        m = np.array(ev.matrix_world)
        w = co.reshape(-1, 3) @ m[:3, :3].T + m[:3, 3]
        verts = [Vector(v) for v in w]
        tree = BVHTree.FromPolygons(verts, [tuple(p.vertices) for p in mesh.polygons])
        ev.to_mesh_clear()
        shapes.append((o.name, w, tree, w.min(0), w.max(0)))
    tol = share * max(float(max(s[4][k] for s in shapes) - min(s[3][k] for s in shapes)) for k in range(3))
    up = list(range(len(shapes)))

    def root(i):
        while up[i] != i:
            up[i] = up[up[i]]
            i = up[i]
        return i
    for i, (_, wi, ti, loi, hii) in enumerate(shapes):
        for j in range(i + 1, len(shapes)):
            _, wj, tj, loj, hij = shapes[j]
            if root(i) == root(j) or (loi > hij + tol).any() or (loj > hii + tol).any():
                continue
            joined = (loi >= loj - tol).all() and (hii <= hij + tol).all() or (loj >= loi - tol).all() and (hij <= hii + tol).all()
            joined = joined or bool(ti.overlap(tj))
            for pts, tree in (((wi, tj), (wj, ti)) if not joined else ()):  # from each part to the other
                step = max(1, len(pts) // 300)
                if any(tree.find_nearest(Vector(v), tol)[0] is not None for v in pts[::step]):
                    joined = True
                    break
            if joined:
                up[root(i)] = root(j)
    groups = {}
    for i in range(len(shapes)):
        groups.setdefault(root(i), []).append(shapes[i][0])
    ranked = sorted(groups.values(), key=len, reverse=True)
    return len(ranked), sorted(n for g in ranked[1:] for n in g)[:8]


facts["pieces"], facts["apart"] = pieces(meshes)
try:
    with open(trace) as f:
        box = json.load(f)["bbox"]  # metres
    facts["size_m"] = [round(box[1][k] - box[0][k], 4) for k in range(3)]
except (OSError, ValueError, KeyError, TypeError):
    pass
facts.update(unit=s3d.units(), parts=sorted({o.name for o in meshes}), triangles=tris,
             glb=os.path.basename(glb), glb_bytes=os.path.getsize(glb))
keep_facts()
print("MODEL_OK", json.dumps(facts), flush=True)

# The preview: Cycles on the processor (Workbench and EEVEE want the window server), a three-quarter view from
# above framing the whole thing, its shadow on a see-through floor.
say(0.55, "Rendering a preview")
lo = Vector([min(c[k] for c in corners) for k in range(3)])
hi = Vector([max(c[k] for c in corners) for k in range(3)])
centre, radius = (lo + hi) / 2, max((hi - lo).length / 2, 1e-6)
scene = bpy.context.scene
scene.render.engine = "CYCLES"
scene.cycles.device = "CPU"
scene.cycles.samples = 64
scene.cycles.use_denoising = True
scene.render.resolution_x = scene.render.resolution_y = 768
scene.render.film_transparent = True
scene.view_settings.view_transform = "AgX"
world = bpy.data.worlds.new("preview")
world.use_nodes = True
bg = world.node_tree.nodes["Background"]
bg.inputs["Color"].default_value = (0.62, 0.64, 0.68, 1)
bg.inputs["Strength"].default_value = 0.8
scene.world = world
for nm, kind, energy, rot in (("key", "SUN", 3.2, (50, 8, -35)), ("rim", "SUN", 1.6, (65, 0, 150))):
    light = bpy.data.lights.new("preview_" + nm, kind)
    light.energy, light.angle = energy, math.radians(12)
    ob = bpy.data.objects.new("preview_" + nm, light)
    ob.rotation_euler = [math.radians(v) for v in rot]
    scene.collection.objects.link(ob)
floor = bpy.data.meshes.new("preview_floor")
r = radius * 8
floor.from_pydata([(centre.x - r, centre.y - r, lo.z), (centre.x + r, centre.y - r, lo.z),
                   (centre.x + r, centre.y + r, lo.z), (centre.x - r, centre.y + r, lo.z)], [], [(0, 1, 2, 3)])
fo = bpy.data.objects.new("preview_floor", floor)
fo.is_shadow_catcher = True
scene.collection.objects.link(fo)
cam = bpy.data.cameras.new("preview")
cam.lens = 50
cam.clip_start, cam.clip_end = radius / 100, radius * 100
co = bpy.data.objects.new("preview", cam)
scene.collection.objects.link(co)
az, el = math.radians(-35), math.radians(22)
fov = 2 * math.atan(cam.sensor_width / 2 / cam.lens)
dist = radius / math.sin(fov / 2) * 1.04
co.location = centre + dist * Vector((math.cos(el) * math.sin(az), -math.cos(el) * math.cos(az), math.sin(el)))
co.rotation_euler = (centre - co.location).to_track_quat("-Z", "Y").to_euler()
scene.camera = co
scene.render.filepath = os.path.join(out_dir, name + "_preview.png")
try:
    bpy.ops.render.render(write_still=True)
    facts["preview"] = os.path.basename(scene.render.filepath)
except Exception as e:  # the GLB is what counts
    facts["preview_error"] = "%s: %s" % (type(e).__name__, e)
say(1.0, "Built")
print("BUILD_OK", json.dumps({k: facts.get(k) for k in ("parts", "triangles", "size_m", "pieces", "apart")}), flush=True)
done(0)
