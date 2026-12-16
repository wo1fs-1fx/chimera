# The visual memory's renderer (docs/vmc-plan.md, section 1): Chimera runs this inside Blender, in its
# sandbox, to measure a scene and render the fixed views of a visual memory the same way every round
# (vmc_blender.go says how it's run and why). One job a run, a JSON file named after "--":
#
#   Blender -b --factory-startup --disable-autoexec <file.blend> --python vmc_render.py -- job.json
#       "setup":  what the views are framed on: the box of what renders, the file's cameras, its frame
#       "refs":   the files the .blend uses (pictures, linked .blend files), for keeping them with it
#       "render": every part's facts, then each view's passes (ids, clay, parts, look) as PNGs
#   Blender -b --factory-startup --python vmc_render.py -- job.json
#       "import": a 3D model (glTF, OBJ, FBX, STL, PLY) into an empty scene, saved as a .blend
#   Blender -b --factory-startup --python-exit-code 1 --python vmc_render.py --python <script>
#           --python-expr "import sys; sys._chimera_vmc_save()" -- job.json
#       "build":  a person's (or a model's) script run in the scene Blender starts with, seeded, then its
#                 scene saved as a .blend (also when it starts a render: it's stopped there)
#
# What it found goes to job["result"] as JSON. When it can't do its job it prints "chimera-vmc: error
# <why>" and exits 3, so Chimera can say why in words. "chimera-vmc: time <what> <seconds>" lines say
# how long each part took.
#
# The passes are Cycles renders on the processor: Workbench and EEVEE need a GPU window that Blender can't
# open inside Chimera's sandbox, and Cycles on the processor is the same pixels every time (checked: the
# same file rendered twice is byte-identical). The ids pass is an emission of each part's own colour (a
# property of Chimera's own on its object, which no file animates), one sample at the pixel's centre, with no
# view transform, so it comes out exact. The file's render and colour settings never reach the passes
# (own_settings): every Cycles setting back to its default, then Chimera's own; only the look pass takes the
# file's colour management back. Lights are suns placed around each view's camera, so a view is lit the
# same way however big the subject grows, and the views are framed on the subject, not on a floor or a sky
# dome round it (frame_box).
import hashlib, json, math, os, sys, time

import bpy
from mathutils import Matrix, Vector

T0 = time.time()
RENDERS = ("MESH", "CURVE", "SURFACE", "META", "FONT", "CURVES", "POINTCLOUD", "VOLUME", "GREASEPENCIL", "GPENCIL")


def say(*a):
    print("chimera-vmc:", *a, flush=True)


def fail(why):
    say("error", why)
    sys.stdout.flush()
    sys.stderr.flush()
    os._exit(3)


try:
    JOB = json.load(open(sys.argv[sys.argv.index("--") + 1]))
except Exception as e:  # noqa: BLE001
    fail("bad job: %s" % e)


def write_result(data):
    tmp = JOB["result"] + ".tmp"
    with open(tmp, "w") as f:
        json.dump(data, f)
    os.replace(tmp, JOB["result"])


def timed(what, since):
    say("time", what, "%.3f" % (time.time() - since))


def check_file():
    """A .blend Blender couldn't open leaves it in its empty start-up scene: never measure that."""
    want = JOB.get("blend")
    if want and not (bpy.data.filepath and os.path.exists(bpy.data.filepath) and os.path.samefile(bpy.data.filepath, want)):
        fail("Blender couldn't open %s (it may be damaged, or from a newer Blender)" % os.path.basename(want))


def key(o):
    """A part's name: its object's, with its .blend's when it's linked from another (two can share a name)."""
    return o.name_full if o.library else o.name


# ---------- what renders, evaluated as it renders ----------

def rendered_collections(vl):
    """The collections whose objects render: not excluded, hidden from renders, indirect-only or held out."""
    out = set()

    def walk(lc):
        if lc.exclude or lc.collection.hide_render or getattr(lc, "indirect_only", False) or getattr(lc, "holdout", False):
            return
        out.add(lc.collection.name_full)
        for ch in lc.children:
            walk(ch)

    walk(vl.layer_collection)
    return out


def collections_of():
    """Each object's collections (by its pointer), in the order Object.users_collection gives them: the
    collections, then the scenes' own. Worked out once: users_collection looks through every collection's
    objects each time it's asked, which with 8,000 objects took most of a render's time."""
    out = {}
    for c in list(bpy.data.collections) + [s.collection for s in bpy.data.scenes]:
        for o in c.objects:
            out.setdefault(o.as_pointer(), []).append(c)
    return out


def renders_fn(vl, cols_of):
    cols = rendered_collections(vl)
    in_layer = set(o.as_pointer() for o in vl.objects)

    def renders(o):
        return (not o.hide_render and getattr(o, "visible_camera", True) and o.as_pointer() in in_layer
                and any(c.name_full in cols for c in cols_of.get(o.as_pointer(), ())))
    return renders


def as_rendered(scene, vl):
    """Viewport switches set as the render ones, on this copy only (it's never saved): Python's depsgraph is
    the viewport's, and the facts must measure what the pictures show."""
    def walk(lc):
        for what in (lc, lc.collection):
            try:
                what.hide_viewport = False
            except Exception:  # noqa: BLE001
                pass
        for ch in lc.children:
            walk(ch)

    walk(vl.layer_collection)
    for o in scene.objects:
        try:
            if o.hide_viewport:
                o.hide_viewport = False
            if o.hide_get():  # each one shown is a change Blender takes in: only those hidden
                o.hide_set(False)
        except Exception:  # noqa: BLE001  (linked, or not in this view layer)
            pass
        for m in o.modifiers:
            try:
                m.show_viewport = m.show_render
                if m.type in ("SUBSURF", "MULTIRES") and hasattr(m, "render_levels"):
                    m.levels = m.render_levels
            except Exception:  # noqa: BLE001
                pass
        for ps in getattr(o, "particle_systems", []):
            try:
                ps.settings.display_percentage = 100
                ps.settings.child_percent = ps.settings.rendered_child_count
            except Exception:  # noqa: BLE001
                pass
        d = o.data
        try:
            if o.type in ("CURVE", "FONT", "SURFACE") and d.render_resolution_u > 0:
                d.resolution_u = d.render_resolution_u
            if o.type == "SURFACE" and d.render_resolution_v > 0:
                d.resolution_v = d.render_resolution_v
            if o.type == "META" and d.render_resolution > 0:
                d.resolution = d.render_resolution
        except Exception:  # noqa: BLE001
            pass
    r = scene.render
    if r.use_simplify:
        for a, b in (("simplify_subdivision", "simplify_subdivision_render"), ("simplify_child_particles", "simplify_child_particles_render")):
            try:
                setattr(r, a, getattr(r, b))
            except Exception:  # noqa: BLE001
                pass
    bpy.context.view_layer.update()


def unit_of(scene):
    u = scene.unit_settings.scale_length
    return u if u and u > 0 else 1.0


# ---------- geometry ----------

def np():
    import numpy
    return numpy


def local_points(e):
    """An evaluated object's points in its own space (Blender units) and its face count: a mesh's vertices,
    a curve's or text's mesh, hair and point clouds' points, else the corners of its box."""
    N = np()
    t = e.type
    me = None
    try:
        if t == "MESH":
            me = e.data
        elif t in ("CURVE", "SURFACE", "META", "FONT"):
            me = e.to_mesh()
        if me is not None:
            n = len(me.vertices)
            co = N.empty(n * 3, dtype=N.float64)
            if n:
                me.vertices.foreach_get("co", co)
            nf = len(me.polygons)
            return co.reshape(n, 3), nf
        if t in ("CURVES", "POINTCLOUD"):
            attr = e.data.attributes.get("position")
            if attr is not None:
                n = len(attr.data)
                co = N.empty(n * 3, dtype=N.float64)
                if n:
                    attr.data.foreach_get("vector", co)
                return co.reshape(n, 3), 0
    except Exception:  # noqa: BLE001
        pass
    finally:
        if me is not None and t != "MESH":
            e.to_mesh_clear()
    try:
        corners = [list(c) for c in e.bound_box]
    except Exception:  # noqa: BLE001
        corners = []
    return N.array(corners, dtype=N.float64).reshape(-1, 3), 0


def to_world(pts, m):
    N = np()
    a = N.array(m, dtype=N.float64)
    return pts @ a[:3, :3].T + a[:3, 3]


def instances_by_instancer(dg, wanted):
    """Each instancer's instances, as the world corners of the instanced objects' boxes: a collection
    instance, a particle system's or geometry nodes' instances count as their instancer."""
    N = np()
    out = {}
    n = 0
    for inst in dg.object_instances:
        if not inst.is_instance or inst.parent is None:
            continue
        k = key(inst.parent.original)
        if k not in wanted:
            continue
        ob = inst.object
        if ob.type not in RENDERS:
            continue
        n += 1
        if n > 200000:  # a field of scattered grass: enough to say where it is
            break
        try:
            corners = N.array([list(c) for c in ob.bound_box], dtype=N.float64)
        except Exception:  # noqa: BLE001
            continue
        out.setdefault(k, []).append(to_world(corners, inst.matrix_world))
    return out


# ---------- hashes of what a part is made of ----------

SKIP = {"rna_type", "name", "name_full", "label", "location", "location_absolute", "width", "height", "dimensions",
        "select", "show_options", "show_preview", "hide", "show_texture", "use_custom_color", "color", "parent",
        "bl_idname", "bl_label", "bl_description", "bl_icon", "bl_static_type", "bl_width_default", "bl_width_min",
        "bl_width_max", "bl_height_default", "bl_height_min", "bl_height_max", "type", "inputs", "outputs",
        "internal_links", "show_expanded", "show_in_editmode", "show_on_cage", "show_viewport", "is_active",
        "persistent_uid", "use_pin_to_last", "is_override_data", "execution_time", "id_data", "users",
        "use_fake_user", "is_embedded_data", "is_evaluated", "original", "session_uid", "tag", "is_library_indirect",
        "library", "library_weak_reference", "asset_data", "override_library", "preview", "is_missing",
        "is_runtime_data", "is_editmode", "use_extra_user", "is_linked_packed", "warning_propagation", "debug_only",
        "interface", "nodes", "links", "annotation", "texture_mapping", "color_mapping", "bl_use_group_interface"}


def rounded(v):
    if isinstance(v, float):
        r = round(v, 6)
        return 0.0 if r == 0 else r
    if isinstance(v, (list, tuple)):
        return [rounded(x) for x in v]
    return v


def plain(v):
    try:
        if isinstance(v, (bool, int, float, str)) or v is None:
            return rounded(v)
        if isinstance(v, set):
            return sorted(v)
        if isinstance(v, bpy.types.ID):
            return id_name(v)
        return rounded(list(v))
    except Exception:  # noqa: BLE001
        return repr(type(v))


def id_name(i):
    if i is None:
        return None
    s = key(i)
    if isinstance(i, bpy.types.Image):
        s += "|" + i.source + "|" + (i.filepath if not i.packed_file else "packed:%d" % i.packed_file.size)
    return s


def digest(struct, depth=2):
    """A struct's settings as plain data: every property a person can set, rounded; what it points to by
    name; its own nested settings (a colour ramp, a curve map) to a depth."""
    out = []
    try:
        props = struct.bl_rna.properties
    except Exception:  # noqa: BLE001
        return out
    for p in props:
        name = p.identifier
        if name in SKIP or name.startswith("bl_"):
            continue
        try:
            v = getattr(struct, name)
        except Exception:  # noqa: BLE001
            continue
        if p.type in ("BOOLEAN", "INT", "FLOAT", "STRING", "ENUM"):
            if p.is_readonly:
                continue
            out.append((name, plain(v)))
        elif p.type == "POINTER":
            if v is None or isinstance(v, bpy.types.ID):
                out.append((name, id_name(v)))
            elif depth > 0:
                out.append((name, digest(v, depth - 1)))
        elif p.type == "COLLECTION" and depth > 0:
            try:
                out.append((name, [digest(x, depth - 1) for x in list(v)[:256]]))
            except Exception:  # noqa: BLE001
                pass
    return out


def tree_digest(tree, seen):
    """A node tree's nodes, their settings and input values, and its links."""
    if tree is None or tree.name_full in seen:
        return None
    seen.add(tree.name_full)
    nodes = []
    for n in sorted(tree.nodes, key=lambda n: n.name):
        ins = []
        for s in n.inputs:
            if s.is_linked:
                ins.append((s.identifier, "linked"))
            elif hasattr(s, "default_value"):
                ins.append((s.identifier, plain(s.default_value)))
        d = [n.bl_idname, n.mute if hasattr(n, "mute") else False, ins, digest(n, 2)]
        if getattr(n, "node_tree", None) is not None:
            d.append(tree_digest(n.node_tree, seen))
        nodes.append((n.name, d))
    links = sorted((l.from_node.name, l.from_socket.identifier, l.to_node.name, l.to_socket.identifier, l.is_muted if hasattr(l, "is_muted") else False)
                   for l in tree.links)
    return [nodes, links]


def short_hash(data):
    return hashlib.sha256(json.dumps(data, sort_keys=False, default=repr).encode()).hexdigest()[:12]


MAT_CACHE = {}


def mat_digest(m):
    k = m.name_full
    if k not in MAT_CACHE:
        MAT_CACHE[k] = [plain(m.diffuse_color), plain(getattr(m, "metallic", 0.0)), plain(getattr(m, "roughness", 0.0)),
                        tree_digest(m.node_tree, set()) if m.use_nodes and m.node_tree else None,
                        plain(getattr(m, "blend_method", "")), plain(getattr(m, "surface_render_method", ""))]
    return MAT_CACHE[k]


def mod_digest(o):
    out = []
    for m in o.modifiers:
        d = [m.type, digest(m, 1)]
        if m.type == "NODES":
            d.append(tree_digest(getattr(m, "node_group", None), set()))
            try:
                d.append(sorted((k, plain(m[k])) for k in m.keys()))
            except Exception:  # noqa: BLE001
                pass
        out.append(d)
    return out


# ---------- the parts ----------

def gather(scene, vl, dg, unit):
    """Every object that renders as something (and every collection instance), with each one's parents,
    so a part that moved with its parent can be told; then their facts. Gives the facts by name, each
    part's box in the world in Blender units (to frame and project with; none for a part with nothing to
    show), and the objects by name."""
    N = np()
    cols_of = collections_of()
    renders = renders_fn(vl, cols_of)
    in_layer = set(o.as_pointer() for o in vl.objects)
    objs = {}
    for o in scene.objects:
        # Hidden from renders, a part is still one (shown again later, it's "shown"); left out of the view
        # layer (an instanced collection's own copy, say), it isn't.
        if o.as_pointer() in in_layer and (o.type in RENDERS or (o.type == "EMPTY" and o.instance_type == "COLLECTION" and o.instance_collection)):
            objs[key(o)] = o
    for o in list(objs.values()):
        p = o.parent
        while p is not None:
            objs.setdefault(key(p), p)
            p = p.parent
    insts = instances_by_instancer(dg, objs)
    facts, world = {}, {}
    for k in sorted(objs):
        o = objs[k]
        try:
            e = o.evaluated_get(dg)
        except Exception:  # noqa: BLE001  (not in this view layer: as it was saved)
            e = o
        mw = e.matrix_world
        loc, rot, sca = mw.decompose()
        own = o.type in RENDERS
        instancer = o.type == "EMPTY" and o.instance_type == "COLLECTION" and o.instance_collection is not None
        f = {"name": k, "type": o.type, "loc": rounded([x * unit for x in loc]), "rot": rounded([rot.w, rot.x, rot.y, rot.z]),
             "scale": rounded(list(sca)), "render": bool((own or instancer) and renders(o))}
        if o.parent is not None:
            f["parent"] = key(o.parent)
        if cols_of.get(o.as_pointer()):
            f["collection"] = cols_of[o.as_pointer()][0].name
        pts, nf = local_points(e) if own else (N.zeros((0, 3)), 0)
        # An instancer's instances, seen from its own axes (a matrix with no inverse, a scale of 0: none).
        iloc = N.zeros((0, 3))
        if insts.get(k):
            try:
                inv = N.array(mw.inverted(), dtype=N.float64)
                iloc = N.concatenate(insts[k]) @ inv[:3, :3].T + inv[:3, 3]
            except ValueError:
                pass
        wpts = ([to_world(pts, mw)] if len(pts) else []) + insts.get(k, [])
        allw = N.concatenate(wpts) if wpts else N.zeros((0, 3))
        allw = allw[N.isfinite(allw).all(axis=1)]
        if len(allw):
            lo, hi = allw.min(axis=0), allw.max(axis=0)
            f["box"] = [rounded([float(x) * unit for x in lo]), rounded([float(x) * unit for x in hi])]
            world[k] = (lo, hi)
        else:
            f["box"] = [f["loc"], f["loc"]]
        # Its own size: its geometry's extent along its own axes, times its scale (as Blender's Dimensions),
        # so a turn doesn't read as a resize.
        lp = N.concatenate([pts, iloc]) if len(pts) or len(iloc) else N.zeros((0, 3))
        lp = lp[N.isfinite(lp).all(axis=1)]
        if len(lp):
            ext = lp.max(axis=0) - lp.min(axis=0)
            f["dims"] = rounded([float(ext[i]) * abs(sca[i]) * unit for i in range(3)])
        else:
            f["dims"] = [0.0, 0.0, 0.0]
        if own or instancer:
            # Its shape in its own space to 0.1 mm, its points in order of place (not of how they were made),
            # and its faces: the same shape anywhere, turned or scaled, has the same hash.
            h = hashlib.sha256()
            for p in (pts, iloc):
                q = N.rint(p * unit * 10000.0).astype(N.int64) if len(p) else N.zeros((0, 3), N.int64)
                if len(q):
                    q = q[N.lexsort((q[:, 2], q[:, 1], q[:, 0]))]
                h.update(q.tobytes())
                h.update(b"|")
            h.update(b"faces %d" % nf)
            f["geo"] = h.hexdigest()[:12]
        if own:
            f["verts"] = int(len(pts)) if o.type in ("MESH", "CURVE", "SURFACE", "META", "FONT", "CURVES", "POINTCLOUD") else 0
            f["faces"] = int(nf)
            mats = []
            try:
                src = e.data.materials if o.type == "MESH" else [s.material for s in o.material_slots]
                mats = [m for m in src if m is not None]
            except Exception:  # noqa: BLE001
                pass
            if mats:
                f["mats"] = [key(m) for m in mats]
                f["mat_hash"] = short_hash([mat_digest(m) for m in mats])
            if o.modifiers:
                f["mod_hash"] = short_hash(mod_digest(o))
        facts[k] = f
    return facts, world, objs


FLAT = 0.02          # a part whose thinnest side (its own) is under this much of its widest is flat
FLAT_BIGGER = 6.0    # a flat part this many times the size of the rest is a floor or a backdrop
SOLID_BIGGER = 30.0  # any part this many times the size of several others is around them (a sky dome)


def frame_box(boxes, facts):
    """The box the views are framed on: what renders, less what would only make the subject small in
    them. A floor or a backdrop, flat and far bigger than the rest (on a 60 m floor a machine came out 30
    pixels across), and a part around several others, many times their size (a sky dome, a terrain round a
    house). Never a part that's most of the subject: a car is far bigger than the badge on it, so only a flat
    part goes for a single other, and a part goes only while what's left is several parts or a flat part's
    rest. Sizes are the boxes' diagonals; flat goes by the part's own sides, so a tilted backdrop is flat
    too. Gives the box (None when nothing renders) and the parts left out, biggest first."""
    N = np()
    shown = {k: b for k, b in boxes.items() if facts[k]["render"]}
    if not shown:
        return None, []
    lows = {k: N.array(b[0], dtype=N.float64) for k, b in shown.items()}
    highs = {k: N.array(b[1], dtype=N.float64) for k, b in shown.items()}

    def size(lo, hi):
        return float(N.linalg.norm(hi - lo))

    def union(keys):
        return N.min(N.array([lows[k] for k in keys]), axis=0), N.max(N.array([highs[k] for k in keys]), axis=0)

    keys, left = set(shown), []
    while len(keys) > 1 and len(left) < 4:
        big = max(keys, key=lambda k: (size(lows[k], highs[k]), k))
        rest = keys - {big}
        lo, hi = union(rest)
        ratio = size(lows[big], highs[big]) / max(size(lo, hi), 1e-9)
        dims = sorted(abs(float(x)) for x in facts[big].get("dims", [0, 0, 0]))
        flat = dims[2] > 0 and dims[0] <= FLAT * dims[2]
        if (flat and ratio > FLAT_BIGGER) or (ratio > SOLID_BIGGER and len(rest) >= 3):
            keys = rest
            left.append(big)
        else:
            break
    lo, hi = union(keys)
    return [[float(x) for x in lo], [float(x) for x in hi]], left


# ---------- the cube grid ----------
#
# A grid of equal cubes laid through the subject, its frame fixed at round 0 (vmc_grid.go: the origin, a cube's
# side, cubes along a block's edge, sample points along a cube's edge), so every round is measured in the same
# cubes. For each cube: how many of its sample points are inside a closed part (a ray's crossings of the part's
# surface, counted by which way each face points, else by parity: inside_along), and which part holds most of
# them; and which parts' surfaces pass through it (tri_cubes, the triangles tested against the cube itself), so
# a part is seen in every cube it reaches, wherever it lies against the sample points, and a part moving into a
# cube or out of one changes the cube (the regression study, tests/vmc/ab/REPORT-2.md: a 5 cm handrail moved
# 0.45 m and no sample point saw it). A piece of a part thinner than the gap between sample points (thin_pieces:
# a 5 cm handrail, a bucket's plates, a window) can fall between them, and whether it did is chance, so its
# samples aren't counted: like a part with open edges, which has no inside to test, it's counted by the cubes
# its surface passes through, a cube no thicker piece's sample is inside marked surface-only (GRID_SURF). The
# notes say which parts have open edges. A round measures every block its subject's own box touches, so a
# subject that grows gets more blocks and its old cubes keep their numbers. Backdrops are left out by
# vmc_part.go's own rule, worked on the same numbers (scene_parts), and the ones round 0 left out stay out
# (subject_parts).

GRID_MEASURE = 2            # how a round's grid is measured (vmc_grid.go's vmcCubesMeasure: the first rounds' none)
GRID_SURF = 255             # a cube no sample is inside, that a thin or open part's surface passes through
GRID_BLOCKS_MAX = 64        # blocks a round measures at most (32,768 cubes of 8 a side)
GRID_TIME_MAX = 60.0        # seconds the grid may take before it's left out of the round
GRID_TRIS_MAX = 6000000     # triangles measured at most
GRID_INSTANCES_MAX = 50000  # instances measured at most
GRID_RAY = (1.0, 0.000123, 0.000071)  # a little off the X axis, so a ray doesn't run along a box's edge
GRID_THICK_RAYS = 16        # a piece's biggest faces its thickness is measured from (piece_thickness)
GRID_NUDGE = 1e-4           # of a cube: how far a face is taken into its part, and in from its edges (tri_cubes)
GRID_PAIRS = 1 << 20        # triangle-and-cube pairs tested at once


def scene_parts(facts):
    """vmc_part.go's vmcSceneParts, on the same numbers (the facts as Go reads them, in the same order): the
    parts that render with a box, and of them the subject's own, less its backdrops (a sky round all the rest,
    a floor far bigger than the rest). Gives (every such part's name, the kept ones' names)."""
    def has_box(f):
        return any(x != 0 for c in f["box"] for x in c)

    def size(b):
        return [b[1][i] - b[0][i] for i in range(3)]

    def diag(b):
        d = size(b)
        return math.sqrt(d[0] * d[0] + d[1] * d[1] + d[2] * d[2])

    def longest(b):
        d = size(b)
        return max(d[0], max(d[1], d[2]))

    def flat(f):
        d = size(f["box"])
        thin, long = min(d[0], min(d[1], d[2])), longest(f["box"])
        return long > 0 and thin <= 0.01 * long

    def union(fs):
        return [[min(f["box"][0][i] for f in fs) for i in range(3)], [max(f["box"][1][i] for f in fs) for i in range(3)]]

    def holds(a, b):
        return all(b[0][i] >= a[0][i] and b[1][i] <= a[1][i] for i in range(3))

    every = [facts[k] for k in sorted(facts) if facts[k]["render"] and has_box(facts[k])]
    solid = [f for f in every if not flat(f)]
    if not every or not solid:
        names = [f["name"] for f in every]
        return names, names
    if len(solid) > 1:
        big = 0
        for i, f in enumerate(solid):
            if diag(f["box"]) > diag(solid[big]["box"]):
                big = i
        rest = solid[:big] + solid[big + 1:]
        inner = union(rest)
        if holds(solid[big]["box"], inner) and longest(solid[big]["box"]) > 4.0 * diag(inner):
            solid = rest
    core = union(solid)
    keep = list(solid)
    for f in every:
        if flat(f) and longest(f["box"]) <= 4.0 * max(diag(core), 0.001):
            keep.append(f)
    return [f["name"] for f in every], [f["name"] for f in keep]


def subject_parts(facts, held):
    """vmc_part.go's vmcSubjectParts, on the same numbers (the facts holding held): the subject's parts this round,
    which the cube grid measures. scene_parts' kept ones, less those held (the parts round 0's grid left out, a
    floor or a sky round all the rest, which its frame names) while they're still bigger than the rest, their
    longest side over the diagonal of what's left, whatever their shape: a ground made into a hill stays out. By
    the rule alone a 30 m ground under a machine that grew past a quarter of it came in, and the grid then reached
    across more blocks than a round measures (test 4, Dec 15 2026). A held part renamed is a new part to the
    grid, the rule's to judge; one no bigger than the rest (its name given to a part of the work) is measured.
    Gives (every part that renders with a box, the measured ones), names."""
    every, keep = scene_parts(facts)
    held = set(held)
    rest = [k for k in keep if k not in held]
    if len(rest) == len(keep):
        return every, keep
    size = 0.0
    if rest:
        lo = [min(facts[k]["box"][0][i] for k in rest) for i in range(3)]
        hi = [max(facts[k]["box"][1][i] for k in rest) for i in range(3)]
        d = [hi[i] - lo[i] for i in range(3)]
        size = math.sqrt(d[0] * d[0] + d[1] * d[1] + d[2] * d[2])

    def longest(b):
        d = [b[1][i] - b[0][i] for i in range(3)]
        return max(d[0], max(d[1], d[2]))

    return every, [k for k in keep if k not in held or longest(facts[k]["box"]) <= size]


def welded(v):
    """Each of vertices v's number by where it is: a mesh brought in from glTF, or with split normals or UV seams,
    has its corners apart at every seam, and is one surface all the same."""
    N = np()
    span = float(N.ptp(v, axis=0).max()) if len(v) else 0.0
    q = N.round(v / max(span * 1e-7, 1e-12)).astype(N.int64)
    _, same = N.unique(q, axis=0, return_inverse=True)
    return same.reshape(-1)


def closed_surface(t):
    """Whether triangles t (their corners welded) close round a space: no edge belongs to just one triangle."""
    N = np()
    t = t[(t[:, 0] != t[:, 1]) & (t[:, 1] != t[:, 2]) & (t[:, 2] != t[:, 0])]
    if not len(t):
        return False
    e = N.sort(N.concatenate([t[:, [0, 1]], t[:, [1, 2]], t[:, [2, 0]]]), axis=1)
    _, uses = N.unique(e, axis=0, return_counts=True)
    return not bool(N.any(uses == 1))


def joined(n, a, b):
    """n things joined in pairs (a[i], b[i]): each one's group, named by its lowest member."""
    N = np()
    parent = N.arange(n)
    while len(a):
        pa, pb = parent[a], parent[b]
        apart = pa != pb
        if not apart.any():
            break
        N.minimum.at(parent, N.maximum(pa[apart], pb[apart]), N.minimum(pa[apart], pb[apart]))
        while True:  # each one straight to its group's lowest
            up = parent[parent]
            if N.array_equal(up, parent):
                break
            parent = up
    return parent


def surface_pieces(tri, same):
    """Each of triangles tri's piece (same: each corner's number by where it is): triangles that share a corner are
    one piece, and so are pieces whose open edges meet (a surface brought in from glTF, apart at every seam). Two
    closed shells that only touch, or have corners in the same places, stay two: the machine kit joins a part's
    beams, pins and plates into one object, its cab's floor slab inside its door block. Numbered from 0."""
    N = np()
    m, nv = len(tri), len(same)
    a = N.concatenate([tri[:, 0], tri[:, 1], tri[:, 2]])
    b = N.concatenate([tri[:, 1], tri[:, 2], tri[:, 0]])
    island = N.unique(joined(nv, a, b)[tri[:, 0]], return_inverse=True)[1].reshape(-1)
    lo, hi = N.minimum(a, b), N.maximum(a, b)
    _, first, uses = N.unique(lo * nv + hi, return_index=True, return_counts=True)
    edge = first[uses == 1]  # the open edges, as one triangle's
    if not len(edge):
        return island
    wl, wh = same[lo[edge]], same[hi[edge]]
    where = N.minimum(wl, wh) * nv + N.maximum(wl, wh)
    order = N.argsort(where, kind="stable")
    where, isl = where[order], island[N.tile(N.arange(m), 3)[edge][order]]
    meet = where[1:] == where[:-1]
    return N.unique(joined(int(island.max()) + 1, isl[:-1][meet], isl[1:][meet])[island], return_inverse=True)[1].reshape(-1)


def surface_side(w, tri):
    """Which way a closed surface's faces point (triangles tri over corners w in the world), by the volume they
    hold: 1 out of its part, -1 into it (a surface made inside out, or mirrored by a scale below zero). A piece
    facing into a hollow of the part, which another piece bounds, holds a volume below zero of its own, and the
    part is on its far side all the same: so it's the whole surface's."""
    N = np()
    held = 0.0
    for at in range(0, len(tri), 1000000):
        t = tri[at:at + 1000000]
        held += float(N.einsum("ij,ij->i", w[t[:, 0]], N.cross(w[t[:, 1]], w[t[:, 2]])).sum())
    return 1.0 if held >= 0 else -1.0


def piece_thickness(V, T, piece, side, at, bvh, reach):
    """How thick a closed piece is: triangles T over corners V (in the world) a part's closed surfaces, piece and
    side each one's piece and which way its normal points (1: out of the part), at the piece's triangles, bvh all
    of T's. How far a ray goes from each of its GRID_THICK_RAYS biggest faces, in along the face's normal, before
    it's out of the piece itself, through any other piece of the part that overlaps it (a pin through a roller
    doesn't make the roller thin, nor a floor slab inside a door block the block; a face of another piece lying
    within a hair of its own counts as its own). Of those, the one a quarter of their area is thinner than (a box's
    thinnest side, a rod's width, a plate's or a ring's wall, however it's turned or bent). A face whose ray
    doesn't leave its piece within reach counts as reach (and so does a hollow's wall made as a shell of its own
    inside another: measured across the hollow, it's thick)."""
    N = np()
    t = T[at]
    n = N.cross(V[t[:, 1]] - V[t[:, 0]], V[t[:, 2]] - V[t[:, 0]])
    area = N.linalg.norm(n, axis=1)
    pick = N.lexsort((N.arange(len(t)), -area))[:GRID_THICK_RAYS]
    pick = pick[area[pick] > 0]
    if not len(pick):
        return 0.0
    own, off = piece[at[0]], reach * 1e-4  # in from a face, past where Blender's single-precision points put it
    went = []
    for i in pick.tolist():
        into = Vector((n[i] * (-side[at[i]] / area[i])).tolist())
        start, gone, thick = Vector(V[t[i]].mean(axis=0).tolist()) + into * off, off, reach
        for _ in range(64):
            loc, _, hit, dist = bvh.ray_cast(start, into, reach - gone)
            if hit is None:
                break
            if piece[hit] == own or any(piece[h] == own for _, _, h, _ in bvh.find_nearest_range(loc, off)):
                thick = gone + dist
                break
            start, gone = start + into * (dist + off), gone + dist + off
            if gone >= reach:
                break
        went.append(min(reach, thick))
    went = N.array(went)
    order = N.argsort(went, kind="stable")
    k = int(N.searchsorted(N.cumsum(area[pick][order]), area[pick].sum() / 4))
    return float(went[order][min(k, len(order) - 1)])


def thin_pieces(V, T, piece, side, step, bvh):
    """Which of a part's closed surfaces' triangles T (over corners V in the world) are of a piece thinner than
    step, the gap between the grid's sample points, so a row of them can pass it by: one whose box is thinner than
    step along an axis, or, turned or bent, whose thickness is (piece_thickness, with bvh(), all of T's: made
    when it's needed first)."""
    N = np()
    corner = N.full(len(V), -1, dtype=N.int64)  # each corner's piece
    for k in range(3):
        corner[T[:, k]] = piece
    used = N.flatnonzero(corner >= 0)
    by = used[N.argsort(corner[used], kind="stable")]
    starts = N.flatnonzero(N.r_[True, corner[by][1:] != corner[by][:-1]])
    names = corner[by][starts]  # the pieces, in order
    thin = (N.maximum.reduceat(V[by], starts, axis=0) - N.minimum.reduceat(V[by], starts, axis=0)).min(axis=1) < step
    order = N.argsort(piece, kind="stable")
    begin = N.searchsorted(piece[order], names)
    end = N.searchsorted(piece[order], names, side="right")
    for j in N.flatnonzero(~thin).tolist():
        thin[j] = piece_thickness(V, T, piece, side, order[begin[j]:end[j]], bvh(), 2 * step) < step
    return thin[N.searchsorted(names, piece)]


def tri_box(v):
    """Whether each triangle v (k, 3, 3: its corners about a cube's middle, in cubes) touches the cube: they're
    apart along none of the ways to tell (the cube's three axes, the triangle's normal, and each of the
    triangle's edges across each of the cube's axes)."""
    N = np()
    h = 0.5
    apart = ((v.min(axis=1) > h) | (v.max(axis=1) < -h)).any(axis=1)
    v0, v1, v2 = v[:, 0], v[:, 1], v[:, 2]
    edges = (v1 - v0, v2 - v1, v0 - v2)
    n = N.cross(edges[0], edges[1])
    apart |= N.abs((n * v0).sum(axis=1)) > h * N.abs(n).sum(axis=1)
    for e in edges:
        ex, ey, ez = e[:, 0], e[:, 1], e[:, 2]
        for ax, ay, az in ((0.0, -ez, ey), (ez, 0.0, -ex), (-ey, ex, 0.0)):
            r = h * (N.abs(ax) + N.abs(ay) + N.abs(az))
            p = [ax * w[:, 0] + ay * w[:, 1] + az * w[:, 2] for w in (v0, v1, v2)]
            apart |= (N.minimum(N.minimum(p[0], p[1]), p[2]) > r) | (N.maximum(N.maximum(p[0], p[1]), p[2]) < -r)
    return ~apart


def tri_cubes(P, base, cb, nc, into):
    """Which cubes triangles P (m, 3, 3, in Blender units) pass through, each triangle tested against each cube
    its box reaches (tri_box): its triangles' numbers and the cubes' (in the cubes measured, x fastest, then y,
    then z), a pair a cube a triangle touches. A face is taken a hair into its part (into: a unit vector each,
    against its normal on an open surface, which has no inside) and in from its edges, so a face lying on a cube's
    face, or an edge along one, marks the cube its part is in and not the one past it."""
    N = np()
    nca = N.array(nc)
    Q = (P - N.array(base)) / cb  # in cubes: the grid's planes at whole numbers
    Q = Q + into[:, None, :] * GRID_NUDGE
    d = Q.mean(axis=1, keepdims=True) - Q
    far = N.linalg.norm(d, axis=2, keepdims=True)
    Q = Q + d * (N.minimum(GRID_NUDGE, far / 2) / N.maximum(far, 1e-300))
    lo = N.floor(Q.min(axis=1)).astype(N.int64)
    hi = N.floor(Q.max(axis=1)).astype(N.int64)
    reaches = ((hi >= 0) & (lo < nca)).all(axis=1)
    alone = (lo == hi).all(axis=1)  # its box in one cube: it's in that cube
    lo, hi = N.clip(lo, 0, nca - 1), N.clip(hi, 0, nca - 1)
    span = hi - lo + 1
    many = span.prod(axis=1)
    one = N.flatnonzero(reaches & alone)
    tris, cubes = [one], [lo[one]]
    rest = N.flatnonzero(reaches & ~alone)
    at = 0
    while at < len(rest):
        take = max(1, int(N.searchsorted(N.cumsum(many[rest[at:]]), GRID_PAIRS, side="right")))
        t = rest[at:at + take]
        at += take
        k = many[t]
        tt = N.repeat(t, k)
        i = N.arange(int(k.sum())) - N.repeat(N.cumsum(k) - k, k)
        sx, sy = span[tt, 0], span[tt, 1]
        c = lo[tt] + N.stack([i % sx, (i // sx) % sy, i // (sx * sy)], axis=1)
        hit = tri_box(Q[tt] - (c + 0.5)[:, None, :])
        tris.append(tt[hit])
        cubes.append(c[hit])
    t, c = N.concatenate(tris), N.concatenate(cubes)
    return t, (c[:, 2] * nc[1] + c[:, 1]) * nc[0] + c[:, 0]


def mesh_triangles(ob, cache):
    """An evaluated object's surface in its own space: its vertices, its triangles, whether it's closed
    (closed_surface) and, when it is, each triangle's piece (surface_pieces). None when it has no faces."""
    N = np()
    me, cached = None, None
    try:
        if ob.type == "MESH":
            me = ob.data
            cached = me.as_pointer()
            if cached in cache:
                return cache[cached]
        else:
            me = ob.to_mesh()
        out = None
        if me is not None:
            if hasattr(me, "calc_loop_triangles"):
                me.calc_loop_triangles()
            nt = len(me.loop_triangles)
            if nt:
                v = N.empty(len(me.vertices) * 3, N.float64)
                me.vertices.foreach_get("co", v)
                tri = N.empty(nt * 3, N.int64)
                me.loop_triangles.foreach_get("vertices", tri)
                v, tri = v.reshape(-1, 3), tri.reshape(-1, 3)
                same = welded(v)
                closed = closed_surface(same[tri])
                out = (v, tri, closed, surface_pieces(tri, same) if closed else None)
    except Exception:  # noqa: BLE001
        out = None
    finally:
        if me is not None and ob.type != "MESH":
            ob.to_mesh_clear()
    if cached is not None:
        cache[cached] = out
    return out


def ray_hits(bvh, origin, d, length, eps):
    """How far along a ray each of its crossings of a surface is, in order, and which way each crosses: +1
    into a face's front (its normal against the ray), -1 out through one's back."""
    hits, signs, t = [], [], 0.0
    for _ in range(512):
        if length - t <= eps:
            break
        loc, nrm, _, dist = bvh.ray_cast(origin + d * t, d, length - t)
        if loc is None:
            break
        t += dist
        hits.append(t)
        signs.append(1 if nrm.dot(d) < 0 else -1)
        t += eps
    return hits, signs


def inside_along(hits, signs, ts):
    """Which of the points at ts along a ray are inside the surface it crossed at hits: where the crossings
    so far add up (+1 in through a front, -1 out through a back) to anything but 0, so shells of one part that
    overlap fill their overlap and a cavity whose faces look into it stays empty; by plain parity (an odd
    number of crossings so far) when the ray's crossings don't add up to 0, as faces that don't agree which
    way they point give."""
    N = np()
    k = N.searchsorted(N.array(hits), ts)
    if sum(signs) == 0:
        return N.concatenate(([0], N.cumsum(signs)))[k] != 0
    return (k % 2) == 1


def measure_grid(dg, facts, unit, notes):
    """The cube grid's measure of this round (above), for the frame the job gives (metres): its blocks, each
    a byte a cube for how many sample points are inside (GRID_SURF for surface only), the part holding most of
    them (an index into parts, from 1; two bytes a cube past 255 parts) and the parts whose surfaces pass
    through it (an index into touches, from 1, each a list of indices into parts; two bytes a cube past 255
    such lists), base64. None when there's no frame; with "skipped" when it couldn't be measured this round.
    The parts round 0's grid left out, which the frame names, stay out (subject_parts)."""
    frame = JOB.get("grid")
    if not frame:
        return None
    import base64
    from mathutils.bvhtree import BVHTree
    N = np()
    t0 = time.time()
    O = [float(x) for x in frame["origin"]]
    c, B, S = float(frame["cube"]), int(frame["block"]), int(frame["samples"])
    out = {"origin": frame["origin"], "cube": frame["cube"], "block": B, "samples": S, "blocks": []}
    every, keep = subject_parts(facts, [n for n in frame.get("backdrops") or [] if isinstance(n, str)])
    left = sorted(set(every) - set(keep))
    if left:
        out["backdrops"] = left

    def skip(why):
        out["blocks"], out["skipped"] = [], why
        out.pop("parts", None)
        out.pop("touches", None)
        out.pop("measure", None)
        notes.append("The cube grid wasn't measured this round: %s." % why)
        return out

    if not keep:
        return out
    lo = [min(facts[k]["box"][0][i] for k in keep) for i in range(3)]
    hi = [max(facts[k]["box"][1][i] for k in keep) for i in range(3)]
    eps = 1e-6
    ilo = [math.floor((lo[i] - O[i]) / c + eps) for i in range(3)]
    ihi = [max(ilo[i], math.ceil((hi[i] - O[i]) / c - eps) - 1) for i in range(3)]
    blo, bhi = [ilo[i] // B for i in range(3)], [ihi[i] // B for i in range(3)]
    nb = [bhi[i] - blo[i] + 1 for i in range(3)]
    if nb[0] * nb[1] * nb[2] > GRID_BLOCKS_MAX:
        return skip("the subject now reaches across %d blocks of it (%d x %d x %d), past the %d it measures" % (
            nb[0] * nb[1] * nb[2], nb[0], nb[1], nb[2], GRID_BLOCKS_MAX))
    nc = [nb[i] * B for i in range(3)]  # cubes measured along x, y and z
    ns = [nc[i] * S for i in range(3)]  # sample points along each
    cubes = nc[0] * nc[1] * nc[2]
    cb = c / unit                       # a cube's side, in Blender units
    step = cb / S
    base = [O[i] / unit + blo[i] * B * cb for i in range(3)]  # the low corner of what's measured
    tiny = cb * 1e-6

    # Each kept part's surfaces in the world (an instancer's instances its own), closed apart from open; a
    # closed one's triangles with their pieces and which way they point (surface_side).
    keepset, cache = set(keep), {}
    geo, ninst, ntris = {}, 0, 0
    for inst in dg.object_instances:
        if inst.is_instance:
            if inst.parent is None:
                continue
            k = key(inst.parent.original)
        else:
            k = key(inst.object.original)
        ob = inst.object
        if k not in keepset or ob.type not in ("MESH", "CURVE", "SURFACE", "META", "FONT"):
            continue
        ninst += 1
        if ninst > GRID_INSTANCES_MAX:
            return skip("its parts have over %d instances" % GRID_INSTANCES_MAX)
        if time.time() - t0 > GRID_TIME_MAX:
            return skip("it took over %d seconds" % GRID_TIME_MAX)
        got = mesh_triangles(ob, cache)
        if got is None:
            continue
        v, tri, closed, piece = got
        m = N.array(inst.matrix_world, dtype=N.float64)
        ntris += len(tri)
        if ntris > GRID_TRIS_MAX:
            return skip("its parts have over %d triangles" % GRID_TRIS_MAX)
        w = v @ m[:3, :3].T + m[:3, 3]
        g = geo.setdefault(k, {"closed": [], "open": []})
        if closed:
            g["closed"].append((w, tri, piece, N.full(len(tri), surface_side(w, tri))))
        else:
            g["open"].append((w, tri, N.ones(len(tri))))

    filled = N.zeros((ns[2], ns[1], ns[0]), dtype=bool)
    shape = (nc[2], nc[1], nc[0])
    best_n, best_p = N.zeros(shape, dtype=N.int32), N.zeros(shape, dtype=N.int32)  # sample points inside
    surf_n, surf_p = N.zeros(shape, dtype=N.int32), N.zeros(shape, dtype=N.int32)  # thin and open surfaces
    touch = N.zeros(cubes, dtype=N.int64)  # each cube's set of parts whose surfaces pass through it (sets)
    sets, grown = [()], {}                 # a set's parts (numbers in names, in order); (set, part) -> set
    names = sorted(geo)
    d = Vector(GRID_RAY).normalized()
    dn = N.array(list(d))
    opened = []

    def keep_best(counts, at, i, bn, bp):
        # The part with the most points (or triangles) in a cube is its part; parts go in name order, so a tie
        # keeps the first.
        sub = tuple(slice(at[a], at[a] + counts.shape[a]) for a in range(3))
        better = counts > bn[sub]
        bn[sub][better] = counts[better]
        bp[sub][better] = i

    def surfaces(lists):
        # How many of these surfaces' triangles pass through each cube (each list item its corners, its
        # triangles, and each one's side: 1 when its normal points out of its part, as an open one's is taken).
        counts = N.zeros(cubes, dtype=N.int64)
        for w, tri, side in lists:
            for start in range(0, len(tri), 200000):
                sub = tri[start:start + 200000]
                P = w[sub]
                n = N.cross(P[:, 1] - P[:, 0], P[:, 2] - P[:, 0])
                size = N.linalg.norm(n, axis=1, keepdims=True)
                into = n * (-side[start:start + 200000, None] / N.maximum(size, 1e-300))
                _, which = tri_cubes(P, base, cb, nc, into)
                counts += N.bincount(which, minlength=cubes)
        return counts

    for i, name in enumerate(names, 1):
        if time.time() - t0 > GRID_TIME_MAX:
            return skip("it took over %d seconds" % GRID_TIME_MAX)
        g = geo[name]
        thick, thin = [], []  # its closed surfaces' thick pieces and thin ones: (corners, triangles, sides)
        if g["closed"]:
            V = N.concatenate([w for w, _, _, _ in g["closed"]])
            T, Q, side, offset, first = [], [], [], 0, 0
            for w, tri, piece, sd in g["closed"]:
                T.append(tri + offset)
                Q.append(piece + first)  # each instance's pieces its own
                side.append(sd)
                offset, first = offset + len(w), first + int(piece.max()) + 1
            T, Q, side = N.concatenate(T), N.concatenate(Q), N.concatenate(side)
            made = []

            def whole():
                # One BVH of all its closed surfaces, made when it's first needed: for the thickness rays, and
                # for its sample points when no piece is thin.
                if not made:
                    made.append(BVHTree.FromPolygons(V.tolist(), T.tolist(), all_triangles=True))
                return made[0]

            slim = thin_pieces(V, T, Q, side, step, whole)
            if slim.any():
                thin.append((V, T[slim], side[slim]))
            if not slim.all():
                thick.append((V, T[~slim], side[~slim]))
        if thick:
            tv, tt, _ = thick[0]
            corners = N.unique(tt)  # its thin pieces' corners left out
            plo, phi = tv[corners].min(axis=0), tv[corners].max(axis=0)
            jlo = [max(0, math.ceil((plo[a] - base[a]) / step - 0.5)) for a in range(3)]
            jhi = [min(ns[a] - 1, math.floor((phi[a] - base[a]) / step - 0.5)) for a in range(3)]
            if all(jlo[a] <= jhi[a] for a in range(3)):
                bvh = whole() if not thin else BVHTree.FromPolygons(tv.tolist(), tt.tolist(), all_triangles=True)
                at = [jlo[0] // S, jlo[1] // S, jlo[2] // S]
                counts = N.zeros((jhi[2] // S - at[2] + 1, jhi[1] // S - at[1] + 1, jhi[0] // S - at[0] + 1), dtype=N.int32)
                js = N.arange(jlo[0], jhi[0] + 1)
                xs = base[0] + (js + 0.5) * step
                ox = float(plo[0]) - step  # every ray starts outside the part
                ts = (xs - ox) / dn[0]
                length = (float(phi[0]) + step - ox) / dn[0]
                cx = js // S - at[0]
                for jz in range(jlo[2], jhi[2] + 1):
                    z = base[2] + (jz + 0.5) * step
                    for jy in range(jlo[1], jhi[1] + 1):
                        hits, signs = ray_hits(bvh, Vector((ox, base[1] + (jy + 0.5) * step, z)), d, length, tiny)
                        if len(hits) < 2:
                            continue
                        inside = inside_along(hits, signs, ts)
                        if not inside.any():
                            continue
                        filled[jz, jy, jlo[0]:jhi[0] + 1] |= inside
                        N.add.at(counts, (jz // S - at[2], jy // S - at[1], cx[inside]), 1)
                keep_best(counts, (at[2], at[1], at[0]), i, best_n, best_p)
        if g["open"]:
            opened.append(name)
        here = N.zeros(cubes, dtype=bool)
        if thin or g["open"]:
            counts = surfaces(thin + g["open"])
            here |= counts > 0
            keep_best(counts.reshape(shape).astype(N.int32), (0, 0, 0), i, surf_n, surf_p)
        if thick:
            here |= surfaces(thick) > 0
        # This part joins the set of every cube its surface passes through.
        reached = N.flatnonzero(here)
        if len(reached):
            was, back = N.unique(touch[reached], return_inverse=True)
            now = N.empty(len(was), dtype=N.int64)
            for j, s in enumerate(was.tolist()):
                if (s, i) not in grown:
                    grown[(s, i)] = len(sets)
                    sets.append(sets[s] + (i,))
                now[j] = grown[(s, i)]
            touch[reached] = now[back.reshape(-1)]

    fill = filled.reshape(nc[2], S, nc[1], S, nc[0], S).sum(axis=(1, 3, 5))
    surf = (surf_n > 0) & (fill == 0)
    cell = fill.astype(N.uint8)
    cell[surf] = GRID_SURF
    # A cube no sample is inside, that only a thick piece's surface passes through, is empty: its set of parts
    # says what's there.
    part = N.where(fill > 0, best_p, N.where(surf, surf_p, 0))
    touch = touch.reshape(shape)
    held = N.unique(touch).tolist()
    used = sorted({names[x - 1] for x in N.unique(part).tolist() if x > 0} | {names[x - 1] for s in held for x in sets[s]})
    renumber = N.zeros(len(names) + 1, dtype=N.int64)
    for j, name in enumerate(used, 1):
        renumber[names.index(name) + 1] = j
    part = renumber[part]
    # The sets of parts, in order of their parts' numbers in used; each cube's as an index into them, from 1.
    table = sorted({tuple(int(renumber[x]) for x in sets[s]) for s in held if s})
    index = {t: j for j, t in enumerate(table, 1)}
    renum_set = N.zeros(len(sets), dtype=N.int64)
    for s in held:
        if s:
            renum_set[s] = index[tuple(int(renumber[x]) for x in sets[s])]
    touch = renum_set[touch]
    wide, wide_sets = len(used) > 255, len(table) > 255
    out["measure"] = GRID_MEASURE
    out["parts"] = used
    if table:
        out["touches"] = [list(t) for t in table]
    for bz in range(nb[2]):
        for by in range(nb[1]):
            for bx in range(nb[0]):
                sl = (slice(bz * B, bz * B + B), slice(by * B, by * B + B), slice(bx * B, bx * B + B))
                blk = {"at": [blo[0] + bx, blo[1] + by, blo[2] + bz]}
                if cell[sl].any() or touch[sl].any():
                    blk["fill"] = base64.b64encode(N.ascontiguousarray(cell[sl]).tobytes()).decode()
                    p = N.ascontiguousarray(part[sl]).astype("<u2" if wide else N.uint8)
                    blk["part"] = base64.b64encode(p.tobytes()).decode()
                    t = N.ascontiguousarray(touch[sl]).astype("<u2" if wide_sets else N.uint8)
                    blk["touch"] = base64.b64encode(t.tobytes()).decode()
                out["blocks"].append(blk)
    if opened:
        one = len(opened) == 1
        named = ", ".join(opened[:8]) + (" and %d more" % (len(opened) - 8) if len(opened) > 8 else "")
        notes.append("%s %s open edges, so the cube grid marks only the cubes %s, not how full they are."
                     % (named, "has" if one else "have", "its surface passes through" if one else "their surfaces pass through"))
    timed("grid", t0)
    return out


# ---------- setup ----------

FACTORY_CAMERA = ((7.3589, -6.9258, 4.9583), (1.1093, 0.0, 0.8149))


def factory_camera(o):
    """The camera of Blender's start-up scene, untouched: not the work's camera."""
    if o.name != "Camera" or o.type != "CAMERA" or o.parent or o.constraints or o.animation_data:
        return False
    d = o.data
    return (d.type == "PERSP" and abs(d.lens - 50) < 1e-3 and abs(d.sensor_width - 36) < 1e-3
            and all(abs(a - b) < 1e-3 for a, b in zip(o.location, FACTORY_CAMERA[0]))
            and all(abs(a - b) < 1e-3 for a, b in zip(o.rotation_euler, FACTORY_CAMERA[1])))


def setup():
    check_file()
    scene = bpy.context.scene
    vl = bpy.context.view_layer
    as_rendered(scene, vl)
    dg = bpy.context.evaluated_depsgraph_get()
    unit = unit_of(scene)
    facts, world, _ = gather(scene, vl, dg, unit)  # world stays in Blender units; facts in metres
    box, left = frame_box(world, facts)
    cams = []
    for o in scene.objects:
        if o.type != "CAMERA":
            continue
        e = o.evaluated_get(dg)
        loc, rot, _ = e.matrix_world.decompose()
        m = Matrix.Translation(loc) @ rot.to_matrix().to_4x4()
        d = o.data
        cams.append({"name": key(o), "matrix": [m[i][j] for i in range(4) for j in range(4)], "type": d.type,
                     "lens": d.lens, "sensor_width": d.sensor_width, "sensor_height": d.sensor_height,
                     "sensor_fit": d.sensor_fit, "ortho_scale": d.ortho_scale, "clip_start": d.clip_start,
                     "clip_end": d.clip_end, "shift_x": d.shift_x, "shift_y": d.shift_y, "factory": factory_camera(o)})
    r = scene.render
    write_result({"box": box, "left_out": left, "cameras": cams, "active": key(scene.camera) if scene.camera else "",
                  "resolution": [r.resolution_x * r.pixel_aspect_x, r.resolution_y * r.pixel_aspect_y],
                  "units": unit, "parts": sum(1 for f in facts.values() if f["render"]),
                  # What the cube grid's frame is made from (vmc_grid.go): each part's box in metres, as a round's facts have it.
                  "grid_parts": [{"name": facts[k]["name"], "render": facts[k]["render"], "box": facts[k]["box"]} for k in sorted(facts)]})


# ---------- the files a .blend uses ----------

def refs():
    """The files the .blend uses (pictures, fonts, sounds, linked .blend files, its libraries' own too), and
    which of them are linked .blend files (a library a library links: by its path from that library)."""
    check_file()
    paths, libs = set(), set()
    try:
        paths.update(bpy.utils.blend_paths(absolute=True, packed=False, local=False))
    except Exception:  # noqa: BLE001
        pass
    for lib in bpy.data.libraries:
        try:
            libs.add(bpy.path.abspath(lib.filepath, library=lib.parent) if getattr(lib, "parent", None) else bpy.path.abspath(lib.filepath))
        except Exception:  # noqa: BLE001
            pass
    paths |= libs
    write_result({"paths": sorted(p for p in paths if p), "libraries": sorted(p for p in libs if p)})


# ---------- a model imported, a script run: their scene saved ----------

def has_op(mod, name):
    try:
        getattr(getattr(bpy.ops, mod), name).get_rna_type()
        return True
    except Exception:  # noqa: BLE001
        return False


def need_addon(mod, name, module, ext):
    if not has_op(mod, name):
        try:
            bpy.ops.preferences.addon_enable(module=module)
        except Exception:  # noqa: BLE001
            pass
    if not has_op(mod, name):
        fail("this Blender can't import %s files" % ext)


def keep_files_inside():
    """Pictures and fonts the scene loads from files go inside it, so the saved scene is whole on its own;
    pictures painted in code too."""
    for im in bpy.data.images:
        try:
            if im.packed_file is None and im.type == "IMAGE" and (im.source in ("FILE", "SEQUENCE", "TILED") and im.filepath or im.source == "GENERATED" and im.is_dirty):
                im.pack()
        except Exception:  # noqa: BLE001
            pass
    for f in bpy.data.fonts:
        try:
            if f.packed_file is None and f.filepath and f.filepath != "<builtin>":
                f.pack()
        except Exception:  # noqa: BLE001
            pass


def save_scene(path):
    keep_files_inside()
    bpy.ops.wm.save_as_mainfile(filepath=path, copy=True, check_existing=False, compress=True)


def import_model():
    # The importers turntable.py uses, with its fallbacks for older Blenders.
    model = JOB["model"]
    ext = os.path.splitext(model)[1].lower()
    bpy.ops.wm.read_factory_settings(use_empty=True)
    t = time.time()
    try:
        if ext == ".obj":
            if has_op("wm", "obj_import"):
                bpy.ops.wm.obj_import(filepath=model, forward_axis="NEGATIVE_Z", up_axis="Y")
            else:
                need_addon("import_scene", "obj", "io_scene_obj", ext)
                bpy.ops.import_scene.obj(filepath=model)
        elif ext in (".glb", ".gltf"):
            need_addon("import_scene", "gltf", "io_scene_gltf2", ext)
            bpy.ops.import_scene.gltf(filepath=model)
        elif ext == ".fbx":
            need_addon("import_scene", "fbx", "io_scene_fbx", ext)
            bpy.ops.import_scene.fbx(filepath=model)
        elif ext == ".stl":
            if has_op("wm", "stl_import"):
                bpy.ops.wm.stl_import(filepath=model)
            else:
                need_addon("import_mesh", "stl", "io_mesh_stl", ext)
                bpy.ops.import_mesh.stl(filepath=model)
        elif ext == ".ply":
            if has_op("wm", "ply_import"):
                bpy.ops.wm.ply_import(filepath=model)
            else:
                need_addon("import_mesh", "ply", "io_mesh_ply", ext)
                bpy.ops.import_mesh.ply(filepath=model)
        else:
            fail("can't import %s files" % ext)
    except Exception as e:  # noqa: BLE001
        why = str(e).strip().splitlines()[-1] if str(e).strip() else type(e).__name__
        if why.startswith("Error: "):
            why = why[len("Error: "):]
        why = why.replace("'%s'" % model, "").replace(model, os.path.basename(model)).strip()
        fail("Blender couldn't read %s: %s" % (os.path.basename(model), why[:300]))
    timed("import", t)
    if not any(o.type in RENDERS for o in bpy.context.scene.objects):
        fail("%s has nothing in it that renders" % os.path.basename(model))
    save_scene(JOB["save"])
    write_result({"saved": True})


def build():
    """Before the script: seeds, and a stop at its first render (a check of a scene needs the scene, and a
    render can take hours). After it: its scene saved (sys._chimera_vmc_save)."""
    import random
    seed = int(JOB.get("seed", 0))
    random.seed(seed)
    try:
        import numpy
        numpy.random.seed(seed % (2 ** 32))
    except Exception:  # noqa: BLE001
        pass
    try:
        import mathutils.noise
        mathutils.noise.seed_set(seed)
    except Exception:  # noqa: BLE001
        pass
    state = {"saved": False}
    result = JOB["result"]
    out = JOB["save"]

    def save(at_render=False):
        if state["saved"]:
            return
        state["saved"] = True
        save_scene(out)
        with open(result, "w") as f:
            json.dump({"saved": True, "stopped_at_render": at_render}, f)

    @bpy.app.handlers.persistent
    def _chimera_vmc_at_render(*args):
        try:
            save(True)
        finally:
            sys.stdout.flush()
            os._exit(0)

    bpy.app.handlers.render_init.append(_chimera_vmc_at_render)
    sys._chimera_vmc_save = save
    leave = sys.exit

    def exit_keeping(code=None):
        # A script that ends itself with sys.exit(): its scene is kept first, unless it's ending on an error.
        if code is None or code == 0:
            save()
        leave(code)

    sys.exit = exit_keeping
    del sys.argv[sys.argv.index("--") + 1:]  # the script finds nothing of Chimera's after "--"


# ---------- render ----------

def node_material(name, build_nodes):
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    nt = m.node_tree
    nt.nodes.clear()
    build_nodes(nt)
    return m


# A part's colour in the ids and parts passes: a property of Chimera's own on its object, which no file
# animates (a file can key an object's own colour, which would win over Chimera's every frame).
COLOUR = "chimera_vmc_colour"


def painter():
    """paint(o, rgb) gives an object its colour in the ids and parts passes (linear), telling the render
    only of what changed (it keeps what it built between renders)."""
    now = {}

    def paint(o, rgb):
        k = o.as_pointer()
        if now.get(k) == rgb:
            return
        try:
            o[COLOUR] = rgb
            o.update_tag()
        except Exception:  # noqa: BLE001  (linked from another file: it can't take a property)
            return
        now[k] = rgb
    return paint


def colour_of_instancer(nt):
    a = nt.nodes.new("ShaderNodeAttribute")
    a.attribute_type = "INSTANCER"  # an instance takes its instancer's colour; an object, its own
    a.attribute_name = COLOUR
    return a


def emission_of_instancer(nt):
    a = colour_of_instancer(nt)
    em = nt.nodes.new("ShaderNodeEmission")
    em.inputs["Strength"].default_value = 1.0
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    nt.links.new(a.outputs["Color"], em.inputs["Color"])
    nt.links.new(em.outputs["Emission"], out.inputs["Surface"])


def diffuse_of_instancer(nt):
    a = colour_of_instancer(nt)
    df = nt.nodes.new("ShaderNodeBsdfDiffuse")
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    nt.links.new(a.outputs["Color"], df.inputs["Color"])
    nt.links.new(df.outputs["BSDF"], out.inputs["Surface"])


def diffuse_grey(nt):
    df = nt.nodes.new("ShaderNodeBsdfDiffuse")
    df.inputs["Color"].default_value = (0.6, 0.6, 0.6, 1.0)
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    nt.links.new(df.outputs["BSDF"], out.inputs["Surface"])


def world_of(name, colour, strength):
    w = bpy.data.worlds.new(name)
    w.use_nodes = True
    bg = w.node_tree.nodes.get("Background")
    if bg is None:
        bg = w.node_tree.nodes.new("ShaderNodeBackground")
        out = w.node_tree.nodes.get("World Output") or w.node_tree.nodes.new("ShaderNodeOutputWorld")
        w.node_tree.links.new(bg.outputs["Background"], out.inputs["Surface"])
    bg.inputs["Color"].default_value = (*colour, 1.0)
    bg.inputs["Strength"].default_value = strength
    return w


def linear(c):
    v = c / 255.0
    return v / 12.92 if v <= 0.04045 else ((v + 0.055) / 1.055) ** 2.4


IDS_COLOURS = int(JOB.get("ids_colours") or 31 ** 3)


def colour_ids(names):
    """Each part's colour in the ids pass, from a hash of its name: every channel a multiple of 8 from 8 to
    248 (never black, the background), so a colour read back a level or two off is still its own. Two
    parts that hash alike: the later name hashes again. Past the 29,791 colours there are, a part has none
    (it reads as background)."""
    used, out = set(), {}
    for n in sorted(names):
        if len(used) == IDS_COLOURS:
            break
        h = hashlib.sha256(n.encode("utf-8")).digest()
        while True:
            c = tuple(8 + 8 * (h[i] % 31) for i in range(3))
            if c not in used:
                break
            h = hashlib.sha256(h).digest()
        used.add(c)
        out[n] = c
    return out


def read_png(path):
    N = np()
    img = bpy.data.images.load(path, check_existing=False)
    try:
        img.colorspace_settings.name = "Non-Color"
    except TypeError:
        pass
    w, h = img.size
    a = N.empty(w * h * 4, N.float32)
    img.pixels.foreach_get(a)
    bpy.data.images.remove(img)
    return N.rint(a.reshape(h, w, 4)[::-1, :, :3] * 255).astype(N.int32)


def count_ids(path, colours):
    """Each part's pixels in an ids picture: each pixel's colour to the part's, the nearest within 3 a
    channel (the background, black, is no part)."""
    N = np()
    px = read_png(path)
    keys = (px[..., 0] << 16) | (px[..., 1] << 8) | px[..., 2]
    vals, counts = N.unique(keys.ravel(), return_counts=True)
    by_key = {(c[0] << 16) | (c[1] << 8) | c[2]: n for n, c in colours.items()}
    out = {}
    for v, cnt in zip(vals.tolist(), counts.tolist()):
        if v == 0:
            continue
        name = by_key.get(v)
        if name is None:
            r, g, b = v >> 16, (v >> 8) & 255, v & 255
            best, d = None, 4
            for n, c in colours.items():
                dd = max(abs(c[0] - r), abs(c[1] - g), abs(c[2] - b))
                if dd < d:
                    best, d = n, dd
            name = best
        if name is not None:
            out[name] = out.get(name, 0) + cnt
    return out


def view_matrix(v):
    m = v["matrix"]
    return Matrix([m[0:4], m[4:8], m[8:12], m[12:16]])


def out_of_frame(scene, cam, lo, hi):
    """Provably outside the view: every corner of its box past one side of the frame, or behind it."""
    from bpy_extras.object_utils import world_to_camera_view
    d = cam.data
    cs = [world_to_camera_view(scene, cam, Vector((x, y, z))) for x in (lo[0], hi[0]) for y in (lo[1], hi[1]) for z in (lo[2], hi[2])]
    return (all(c.z < d.clip_start for c in cs) or all(c.z > d.clip_end for c in cs) or all(c.x < 0 for c in cs)
            or all(c.x > 1 for c in cs) or all(c.y < 0 for c in cs) or all(c.y > 1 for c in cs))


def put(struct, name, value):
    """Sets a setting this Blender has (an older one may not have it: then there's nothing to pin)."""
    if hasattr(struct, name):
        try:
            setattr(struct, name, value)
        except (AttributeError, TypeError, ValueError):
            pass


WORKING_SPACE = "Linear Rec.709"  # the colours' working space of every Blender before 5, and 5's default


def own_settings(scene, vl, notes):
    """Chimera's own render and colour settings, whatever the file has: its settings mustn't reach the
    passes (a time limit makes a render differ from run to run, a colour override or white balance makes
    the ids pass unreadable, view-layer samples blend its edges). Every Cycles setting goes back to its
    default (a setting a later Blender adds too), then the ones the passes depend on are set; the render's,
    the view layer's and the output's settings likewise. Gives what the look pass takes back from the file:
    its world, colour management and film exposure."""
    r, view, disp = scene.render, scene.view_settings, scene.display_settings
    file = {"world": scene.world, "display": disp.display_device, "exposure": getattr(scene.cycles, "film_exposure", 1.0),
            "view": {n: getattr(view, n) for n in ("view_transform", "look", "exposure", "gamma", "use_curve_mapping", "use_white_balance")
                     if hasattr(view, n)}}
    # A file of Blender 5 can keep its colours in another working space (Rec.2020, ACEScg): back to the usual
    # one, its own colours converted (for the look pass), so Chimera's colours mean the same in every file.
    cs = getattr(bpy.data, "colorspace", None)
    if cs is not None and getattr(cs, "working_space", WORKING_SPACE) != WORKING_SPACE:
        try:
            bpy.ops.wm.set_working_color_space(working_space=WORKING_SPACE, convert_colors=True)
        except Exception as e:  # noqa: BLE001
            notes.append("The file keeps its colours in %s, which Chimera couldn't change for its passes (%s): their colours may be off." % (cs.working_space, e))
    for owner in (scene, vl):
        try:
            owner.property_unset("cycles")
        except Exception:  # noqa: BLE001
            pass
    c = scene.cycles
    for name, value in (("engine", "CYCLES"), ("use_persistent_data", True), ("use_single_layer", True), ("use_compositing", False),
                        ("use_sequencer", False), ("use_freestyle", False), ("use_motion_blur", False), ("use_border", False),
                        ("use_crop_to_border", False), ("use_multiview", False), ("resolution_percentage", 100), ("pixel_aspect_x", 1.0),
                        ("pixel_aspect_y", 1.0), ("dither_intensity", 0.0), ("threads_mode", "AUTO"), ("use_stamp", False)):
        put(r, name, value)
    # The view layer renders its surfaces, hair and background, its combined picture, with the scene's samples.
    for name, value in (("use", True), ("samples", 0), ("use_solid", True), ("use_sky", True), ("use_ao", True), ("use_strand", True),
                        ("use_volumes", True), ("use_motion_blur", False), ("use_freestyle", False), ("use_pass_combined", True)):
        put(vl, name, value)
    for name, value in (("device", "CPU"), ("use_adaptive_sampling", False), ("use_animated_seed", False),
                        ("seed", int(JOB.get("seed", 0)) % 2147483647), ("time_limit", 0.0), ("use_layer_samples", "IGNORE"),
                        ("sample_clamp_direct", 0.0), ("sample_clamp_indirect", 0.0), ("film_exposure", 1.0), ("use_guiding", False),
                        ("use_camera_cull", False), ("use_distance_cull", False)):  # what the camera doesn't see is in the facts: render it too
        put(c, name, value)
    ims = r.image_settings
    for name, value in (("media_type", "IMAGE"), ("file_format", "PNG"), ("color_depth", "8"), ("compression", 15),
                        ("color_management", "FOLLOW_SCENE"), ("views_format", "INDIVIDUAL"), ("use_preview", False)):
        put(ims, name, value)
    put(disp, "display_device", "sRGB")
    put(disp, "emulation", "AUTO")
    chimeras_colours(scene, "Standard")
    return file


def chimeras_colours(scene, transform):
    """The colour management of the clay, ids and parts passes: a plain view transform (Raw, the ids pass's
    numbers as they are; Standard, sRGB), nothing more."""
    view = scene.view_settings
    put(scene.display_settings, "display_device", "sRGB")
    view.view_transform, view.look, view.exposure, view.gamma, view.use_curve_mapping = transform, "None", 0.0, 1.0, False
    put(view, "use_white_balance", False)


def file_colours(scene, file):
    """The look pass's colour management: the file's own, as the person sees it rendered."""
    put(scene.display_settings, "display_device", file["display"])
    for name, value in file["view"].items():
        put(scene.view_settings, name, value)


def python_driven(objs):
    """The parts that drivers written in Python move (a driver's expression that isn't a simple one needs
    Python, and none of the file's own code runs here), each with what they drive: on the object, its data or
    its shape keys."""
    out = {}
    for k in sorted(objs):
        o = objs[k]
        data = getattr(o, "data", None)
        for owner in (o, data, getattr(data, "shape_keys", None)):
            ad = getattr(owner, "animation_data", None)
            if ad is None:
                continue
            for fc in ad.drivers:
                try:
                    d = fc.driver
                    if d.type == "SCRIPTED" and not d.is_simple_expression:
                        what = fc.data_path.split(".")[-1].split("[")[0].replace('"', "")
                        if what not in out.setdefault(k, []):
                            out[k].append(what)
                except Exception:  # noqa: BLE001
                    pass
    return out


def asks_viewport(tree, seen):
    """Whether a node tree (or a group in it) uses its Is Viewport node's answer."""
    if tree is None or tree.name_full in seen:
        return False
    seen.add(tree.name_full)
    for n in tree.nodes:
        if n.bl_idname == "GeometryNodeIsViewport" and any(out.is_linked for out in n.outputs):
            return True
        if getattr(n, "node_tree", None) is not None and asks_viewport(n.node_tree, seen):
            return True
    return False


def render():
    check_file()
    scene = bpy.context.scene
    vl = bpy.context.view_layer
    unit = unit_of(scene)
    notes = []
    t = time.time()
    missing = [lib for lib in bpy.data.libraries if not os.path.exists(bpy.path.abspath(lib.filepath))]
    if missing:
        one = len(missing) == 1
        notes.append("%d linked .blend file%s (%s) %s kept with the subject (%s outside its folder, or too big), so what comes from %s isn't in the pictures or the facts."
                     % (len(missing), "" if one else "s", ", ".join(sorted(os.path.basename(l.filepath) for l in missing))[:300],
                        "wasn't" if one else "weren't", "it's" if one else "they're", "it" if one else "them"))
    # A part linked from another .blend can't take its ids colour: this copy (never saved) makes it its own.
    for o in list(scene.objects):
        if o.library is not None and (o.type in RENDERS or o.type == "EMPTY"):
            try:
                o.make_local()
            except Exception:  # noqa: BLE001
                pass
    as_rendered(scene, vl)
    dg = bpy.context.evaluated_depsgraph_get()
    facts, world, objs = gather(scene, vl, dg, unit)
    timed("facts", t)
    cubes = measure_grid(dg, facts, unit, notes)
    shown = [k for k, f in facts.items() if f["render"]]
    drawings = [k for k in shown if objs[k].type in ("GREASEPENCIL", "GPENCIL")]
    if drawings:
        # Grease pencil is drawn on the GPU, which Blender can't open in the sandbox.
        for k in drawings:
            objs[k].hide_render = True
        shown = [k for k in shown if k not in drawings]
        notes.append("Grease pencil drawings (%s) aren't rendered here; they're in the facts only." % ", ".join(drawings[:6]))
    # What Blender with the file's own code (or in its viewport) would show otherwise: said, since the facts
    # and the pictures agree with each other, not with it.
    driven = python_driven({k: objs[k] for k in shown})
    if driven:
        what = ", ".join("%s (%s)" % (k, ", ".join(v)) for k, v in list(driven.items())[:6])
        notes.append("Drivers written in Python move %s, and none of the file's own code runs here: %s pictured and measured as the file was saved, "
                     "where Blender running them may show %s otherwise." % (what, "it's" if len(driven) == 1 else "they're", "it" if len(driven) == 1 else "them"))
    asking = [k for k in shown if any(m.type == "NODES" and asks_viewport(getattr(m, "node_group", None), set()) for m in objs[k].modifiers)]
    if asking:
        notes.append("Geometry nodes on %s ask whether they're in the viewport: %s facts are measured as the viewport has %s, %s pictures are a render's, so the two may differ."
                     % (", ".join(asking[:6]), "its" if len(asking) == 1 else "their", "it" if len(asking) == 1 else "them", "its" if len(asking) == 1 else "their"))
    if any(objs[k].type == "VOLUME" for k in shown):
        notes.append("Volumes have no surface to show in the clay, ids and parts passes; they're in the facts only.")
    if "look" in JOB["passes"]:
        gone = sorted({os.path.basename(im.filepath) for im in bpy.data.images if im.source == "FILE" and im.packed_file is None
                       and im.filepath and not os.path.exists(bpy.path.abspath(im.filepath, library=im.library))})
        if gone:
            notes.append("%d picture%s the look pass uses weren't kept with the subject (%s): they're missing from it."
                         % (len(gone), "" if len(gone) == 1 else "s", ", ".join(gone[:6])))
    colours = colour_ids(shown)
    if len(colours) < len(shown):
        notes.append("%d parts are past the %d colours the ids pass has: they show as background there." % (len(shown) - len(colours), IDS_COLOURS))
        shown = [k for k in shown if k in colours]
    passes = JOB["passes"]
    views = JOB["views"]
    out = JOB["out"]
    os.makedirs(out, exist_ok=True)

    file = own_settings(scene, vl, notes)
    r, c, ims, view = scene.render, scene.cycles, scene.render.image_settings, scene.view_settings
    # A marker bound to a camera would switch the scene back to the file's camera as the render starts.
    for m in scene.timeline_markers:
        m.camera = None
    lights = [o for o in scene.objects if o.type in ("LIGHT", "LIGHT_PROBE", "LIGHTPROBE")]
    file_light = {o.as_pointer(): o.hide_render for o in lights}
    catchers = {o.as_pointer(): (getattr(o, "is_shadow_catcher", False), getattr(o, "is_holdout", False)) for o in scene.objects}
    catching = [o for o in scene.objects if any(catchers[o.as_pointer()])]

    cd = bpy.data.cameras.new("chimera_vmc_camera")
    cam = bpy.data.objects.new("chimera_vmc_camera", cd)
    scene.collection.objects.link(cam)
    scene.camera = cam
    suns = []
    for name, strength, angle in (("chimera_vmc_key", 2.1, 8.0), ("chimera_vmc_fill", 0.8, 30.0), ("chimera_vmc_rim", 1.0, 15.0)):
        ld = bpy.data.lights.new(name, "SUN")
        ld.energy = strength
        ld.angle = math.radians(angle)
        ld.use_shadow = False  # shading only, as a studio light: the world's light gives the contact shade
        if hasattr(ld, "cycles") and hasattr(ld.cycles, "cast_shadow"):
            ld.cycles.cast_shadow = False
        o = bpy.data.objects.new(name, ld)
        scene.collection.objects.link(o)
        suns.append(o)
    ids_mat = node_material("chimera_vmc_ids", emission_of_instancer)
    clay_mat = node_material("chimera_vmc_clay", diffuse_grey)
    parts_mat = node_material("chimera_vmc_parts", diffuse_of_instancer)
    black = world_of("chimera_vmc_black", (0.0, 0.0, 0.0), 0.0)
    studio = world_of("chimera_vmc_studio", (1.0, 1.0, 1.0), 0.35)

    def set_view(v):
        cd.type = "ORTHO" if v["ortho"] else "PERSP"
        if v["ortho"]:
            cd.ortho_scale = v["ortho_scale"]
        else:
            cd.lens = v["lens"]
            cd.sensor_width = v["sensor"]
        cd.sensor_fit = "AUTO"
        cd.shift_x, cd.shift_y = v.get("shift", [0.0, 0.0])
        cd.clip_start, cd.clip_end = v["clip"]
        cam.matrix_world = view_matrix(v)
        r.resolution_x, r.resolution_y = v["width"], v["height"]
        # Lights follow the camera: a key from its upper left, a fill from its right, a rim from behind.
        m = cam.matrix_world.to_3x3().normalized()
        right, up, back = m.col[0], m.col[1], m.col[2]
        for o, way in zip(suns, ((-0.55, 0.65, 0.55), (0.8, 0.1, 0.6), (0.25, 0.8, -0.55))):
            towards = (right * way[0] + up * way[1] + back * way[2]).normalized()  # from the scene to the light
            o.rotation_euler = (-towards).to_track_quat("-Z", "Y").to_euler()
        # No view_layer.update(): the render evaluates the scene itself, and the frame's test (out_of_frame)
        # reads the camera as set. With thousands of parts an update took longer than the render.

    def set_pass(kind):
        look = kind == "look"
        vl.material_override = {"ids": ids_mat, "clay": clay_mat, "parts": parts_mat}.get(kind)
        for o in lights:
            o.hide_render = file_light[o.as_pointer()] if look else True
        for o in suns:
            o.hide_render = kind not in ("clay", "parts")
        for o in catching:  # only those the file made shadow catchers or holdouts: each one set is a change Blender takes in
            sc, ho = catchers[o.as_pointer()]
            try:
                o.is_shadow_catcher, o.is_holdout = (sc, ho) if look else (False, False)
            except Exception:  # noqa: BLE001
                pass
        if kind == "ids":
            scene.world = black
            c.samples = 1
            c.pixel_filter_type = "BOX"
            c.filter_width = 0.01  # one part a pixel (Cycles puts a first sample at the pixel's centre anyway)
            c.max_bounces = 0
            c.use_denoising = False
            r.film_transparent = False
            ims.color_mode = "RGB"
            chimeras_colours(scene, "Raw")
        elif kind in ("clay", "parts"):
            scene.world = studio
            c.samples = 16
            c.pixel_filter_type = "BLACKMAN_HARRIS"
            c.filter_width = 1.5
            c.max_bounces = 0  # direct light only: no noise from bounces
            c.use_denoising = False
            r.film_transparent = True
            ims.color_mode = "RGBA"
            chimeras_colours(scene, "Standard")
        else:  # the file's own materials, lights and world, as the person sees it rendered
            scene.world = file["world"]
            c.film_exposure = file["exposure"]
            c.samples = 16
            c.pixel_filter_type = "BLACKMAN_HARRIS"
            c.filter_width = 1.5
            c.max_bounces = 4
            c.use_denoising = True
            put(c, "denoising_use_gpu", False)  # the processor's denoiser, the same every time
            r.film_transparent = False
            ims.color_mode = "RGB"
            file_colours(scene, file)
            if not any(not file_light[o.as_pointer()] for o in lights) and file["world"] is None:
                for o in suns:
                    o.hide_render = False
                scene.world = studio

    if "look" in passes and not any(not file_light[o.as_pointer()] for o in lights) and file["world"] is None:
        notes.append("The file has no lights and no world, so its look pass is lit by Chimera's studio lights.")

    def shoot(v, kind):
        t = time.time()
        r.filepath = os.path.join(out, "%s.%s.png" % (v["name"], kind))
        bpy.ops.render.render(write_still=True)
        timed("%s %s" % (kind, v["name"]), t)
        return r.filepath

    # ids first, for every view: it says what's where, and the parts pass colours the parts it shows most.
    # A part with no colour of its own is black there, as the background is (and so is any object the
    # file gave a colour of that name).
    paint = painter()
    for o in bpy.data.objects:
        paint(o, (0.0, 0.0, 0.0))
    for k in shown:
        col = colours[k]
        paint(objs[k], (col[0] / 255.0, col[1] / 255.0, col[2] / 255.0))
    hexes = {k: "#%02x%02x%02x" % colours[k] for k in shown}
    vfacts = {}
    set_pass("ids")
    for v in views:
        set_view(v)
        px = count_ids(shoot(v, "ids"), {k: colours[k] for k in shown})
        outs = []
        for k in shown:
            if px.get(k):
                continue
            b = world.get(k)
            if b is not None and out_of_frame(scene, cam, b[0], b[1]):
                outs.append(k)
        vf = {"ids": hexes}
        if px:
            vf["pixels"] = px
        if outs:
            vf["out"] = sorted(outs)
        vfacts[v["name"]] = vf
    if "clay" in passes:
        set_pass("clay")
        for v in views:
            set_view(v)
            shoot(v, "clay")
    if "parts" in passes:
        palette = [tuple(linear(x) for x in c3) for c3 in JOB["palette"]]
        set_pass("parts")
        for v in views:
            px = vfacts[v["name"]].get("pixels", {})
            top = sorted(px, key=lambda k: (-px[k], k))[:len(palette)]
            want = {k: (0.55, 0.55, 0.55) for k in shown}
            want.update((k, palette[i]) for i, k in enumerate(top))
            for k in shown:
                paint(objs[k], want[k])
            set_view(v)
            shoot(v, "parts")
    if "look" in passes:
        set_pass("look")
        for v in views:
            set_view(v)
            shoot(v, "look")
    result = {"version": 1, "kind": JOB.get("kind", ""), "units": "m",
              "parts": [facts[k] for k in sorted(facts)], "views": vfacts, "notes": notes}
    if cubes is not None:
        result["grid"] = cubes
    write_result(result)
    timed("all", T0)


MODES = {"setup": setup, "refs": refs, "import": import_model, "build": build, "render": render}
if JOB.get("mode") not in MODES:
    fail("no mode %r" % JOB.get("mode"))
MODES[JOB["mode"]]()
if JOB["mode"] != "build":
    sys.stdout.flush()
    sys.stderr.flush()
