"""The visual memory's subject in the A/B study (a "script" subject): run in Blender by `chimera vmc`, it
builds the machine in build.py (beside it) with kit.py (beside it: the study's copy, which takes
name="..."), and leaves one object per k.<call>, named by the build's name= (or, with none, by its call
and count: block_3), its origin at the middle of its box, in the build's own coordinates (not lifted onto
the ground, so a part that sinks doesn't move every other part). Lights, cameras, ground and render
settings are the visual memory's own; this makes only the machine.

ab.py names parts the same way (part_names) for --asked-parts."""
import math, os, re

import bpy

HERE = os.path.dirname(os.path.abspath(__file__)) if "__file__" in globals() else os.getcwd()


def plain(label):
    """A part's name as ab.py makes it too: the build's words, kept to letters, digits, _ . and -."""
    s = re.sub(r"\s+", "_", str(label or "").strip())
    s = re.sub(r"[^A-Za-z0-9_.\-]", "", s)[:48]
    return s.strip("._-")


def names(records):
    """The objects' names, in the records' order: the build's (plain) or call_n; a name already taken
    gets .001, .002 as Blender gives it."""
    taken, count, out = set(), {}, []
    for rec in records:
        count[rec["name"]] = count.get(rec["name"], 0) + 1
        base = plain(rec.get("label")) or "%s_%d" % (rec["name"], count[rec["name"]])
        name, n = base, 0
        while name in taken:
            n += 1
            name = "%s.%03d" % (base, n)
        taken.add(name)
        out.append(name)
    return out


def load_kit():
    path = os.path.join(HERE, "kit.py")
    src = open(path).read()
    src = re.sub(r"\nmain\(\)\s*$", "\n", src)  # kit.py runs main() at its end
    ns = {"__name__": "kit", "__file__": path}
    exec(compile(src, path, "exec"), ns)
    return ns


def main():
    for ob in list(bpy.data.objects):  # the start-up cube, light and camera
        bpy.data.objects.remove(ob, do_unlink=True)
    kitns = load_kit()
    kit = kitns["Kit"]()
    ns = {"__name__": "machine", "math": math, "k": kit}
    with open(os.path.join(HERE, "build.py")) as f:
        exec(compile(f.read(), "build.py", "exec"), ns)  # "build.py": the kit reads its lines by that name
    ns["build"](kit)
    records = [r for r in kit.parts if r["objects"]]
    inparts = {id(o) for r in records for o in r["objects"]}
    loose = [o for o in kit.objects if id(o) not in inparts]
    records += [{"name": "other", "label": None, "objects": [o]} for o in loose]
    view = bpy.context.view_layer
    for rec, name in zip(records, names(records)):
        objs = []
        for o in rec["objects"]:
            try:
                if o.name in bpy.data.objects:
                    objs.append(o)
            except ReferenceError:
                pass
        if not objs:
            continue
        bpy.ops.object.select_all(action="DESELECT")
        for o in objs:
            o.select_set(True)
        view.objects.active = objs[0]
        bpy.ops.object.convert(target="MESH")  # the bevels applied
        if len(objs) > 1:
            bpy.ops.object.join()
        ob = view.objects.active
        bpy.ops.object.transform_apply(location=False, rotation=True, scale=True)
        bpy.ops.object.origin_set(type="ORIGIN_GEOMETRY", center="BOUNDS")
        ob.name = name
        ob.data.name = name
    bpy.ops.object.select_all(action="DESELECT")


main()
