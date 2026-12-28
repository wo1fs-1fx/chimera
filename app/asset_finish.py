"""Finishes a 3D prop for a game, in Blender: turns the mesh so the view it was made from
faces front, thins it, paints it from that picture, sizes it, puts its pivot where a game
wants it and saves a GLB. Run by Chimera (assets_finish.go) in its sandbox:

    blender -b --factory-startup --python asset_finish.py -- job.json

job.json: {"mesh": "...glb", "photo": "...png" (the cut-out, cropped to the object, RGBA),
"kind": "weapon"|"vehicle"|"object", "size": metres (longest side), "facing": "right"|"left"|"up",
"grip": [u, v] or null (fractions of the cut-out from its top left), "triangles": max,
"texture": pixels, "own": the most triangles it keeps with the textures it came with, or 0 to paint it, "bare": true to leave
its surface to Chimera, which lays a material on it (assets_coat.go), "front": true when it came as its picture shows it,
"out": "...glb", "facts": "...json"}

The painting is the rig Head's (heads/rig-transfer/rig.py): the faces the picture saw take
its pixels, the rest the picture's colours spread from patch to patch."""
import json, math, sys

import bmesh
import bpy
import numpy as np
from mathutils import Matrix, Vector
from mathutils.bvhtree import BVHTree


def say(text):
    print("chimera-asset: " + text, flush=True)


def select_only(ob):
    bpy.ops.object.select_all(action="DESELECT")
    ob.select_set(True)
    bpy.context.view_layer.objects.active = ob


def load_mesh(path):
    before = set(bpy.data.objects)
    bpy.ops.import_scene.gltf(filepath=path)
    new = [o for o in bpy.data.objects if o not in before]
    meshes = [o for o in new if o.type == "MESH" and o.data.polygons]
    if not meshes:
        raise SystemExit("the 3D file holds no mesh")
    for o in meshes:
        world = o.matrix_world.copy()
        o.parent = None
        o.matrix_world = world
    for o in new:
        if o not in meshes:
            bpy.data.objects.remove(o)
    select_only(meshes[0])
    for o in meshes[1:]:
        o.select_set(True)
    if len(meshes) > 1:
        bpy.ops.object.join()
    ob = bpy.context.view_layer.objects.active
    bpy.ops.object.transform_apply(location=True, rotation=True, scale=True)
    ob.name = "asset"
    return ob


def coords(me):
    co = np.empty(len(me.vertices) * 3, dtype=np.float32)
    me.vertices.foreach_get("co", co)
    return co.reshape(-1, 3)


def triangles(me):
    me.calc_loop_triangles()
    tri = np.empty(len(me.loop_triangles) * 3, dtype=np.int32)
    me.loop_triangles.foreach_get("vertices", tri)
    return tri.reshape(-1, 3)


def volume(ob):
    co, tri = coords(ob.data).astype(np.float64), triangles(ob.data)
    a, b, c = co[tri[:, 0]], co[tri[:, 1]], co[tri[:, 2]]
    return abs(float(np.einsum("ij,ij->i", a, np.cross(b, c)).sum())) / 6


# ---------- which way the picture saw it ----------

def surface_points(co, tri, n=200_000):
    """Points spread over the surface, more on bigger triangles."""
    a, b, c = co[tri[:, 0]], co[tri[:, 1]], co[tri[:, 2]]
    area = np.linalg.norm(np.cross(b - a, c - a), axis=1)
    rng = np.random.default_rng(1)
    pick = rng.choice(len(tri), size=n, p=area / area.sum())
    u, v = rng.random(n), rng.random(n)
    flip = u + v > 1
    u[flip], v[flip] = 1 - u[flip], 1 - v[flip]
    return a[pick] + (b[pick] - a[pick]) * u[:, None] + (c[pick] - a[pick]) * v[:, None]


def view_basis(theta, phi):
    """For a camera at azimuth theta (0 in front, -Y) and elevation phi: the direction to
    it, and the picture's right and up."""
    t, f = math.radians(theta), math.radians(phi)
    toward = np.array([math.sin(t) * math.cos(f), -math.cos(t) * math.cos(f), math.sin(f)])
    right = np.cross(-toward, [0.0, 0.0, 1.0])
    right /= np.linalg.norm(right)
    return toward, right, np.cross(right, -toward)


def find_view(points, alpha, thetas, phis, side=0.0, home=None):
    """The view whose outline best matches the picture's (its bbox filling the grid). side
    is how much it costs per degree to leave a side-on view, where two outlines tie; home is
    the azimuth the picture was most likely taken from: many a thing has nearly the same
    outline from there and from behind."""
    ph, pw = alpha.shape
    gw = 128
    gh = max(24, min(256, round(gw * ph / pw)))
    want = alpha[(np.arange(gh) * ph // gh)[:, None], (np.arange(gw) * pw // gw)[None, :]] > 0.5

    def score(theta, phi):
        _, right, up = view_basis(theta, phi)
        a, b = points @ right, points @ up
        wa, wb = max(np.ptp(a), 1e-6), max(np.ptp(b), 1e-6)
        got = np.zeros((gh, gw), dtype=bool)
        got[np.clip(((b - b.min()) / wb * (gh - 1)).astype(int), 0, gh - 1),
            np.clip(((a - a.min()) / wa * (gw - 1)).astype(int), 0, gw - 1)] = True
        iou = (got & want).sum() / max(1, (got | want).sum())
        off = abs((theta + 90) % 180 - 90)  # degrees from seeing it side on
        away = 0.0004 * abs((theta - home + 180) % 360 - 180) if home is not None else 0.0
        return iou - 0.6 * abs(math.log((wa / wb) / (pw / ph))) - 0.0004 * phi - side * off - away, iou

    best = max((score(t, f) + (t, f) for t in thetas for f in phis))
    t0, f0 = best[2], best[3]
    best = max([best] + [score(t, f) + (t, f) for t in range(t0 - 8, t0 + 9, 2) for f in range(max(0, f0 - 4), f0 + 5, 2)])
    return best[2], best[3], float(best[1])


def square_up(ob, box=False):
    """Turns a model that stands askew in its file, as one drawn at an angle may, until its sides are along X and Y;
    with box, only one that fills most of its box then (a chest, not a statue). Returns by how many degrees."""
    p = surface_points(coords(ob.data), triangles(ob.data), 20_000)
    high = float(np.ptp(p[:, 2]))
    p = p[:, :2]

    def ground(degrees):
        t = math.radians(degrees)
        return float(np.ptp(p @ [math.cos(t), -math.sin(t)]) * np.ptp(p @ [math.sin(t), math.cos(t)]))

    best = min(range(-44, 46), key=lambda d: (ground(d), abs(d)))
    if ground(best) >= 0.97 * ground(0) or box and volume(ob) < 0.55 * ground(best) * high:
        return 0
    ob.data.transform(Matrix.Rotation(math.radians(best), 4, "Z"))
    ob.data.update()
    return best


def align(ob, kind, alpha, facing, own=False):
    """Puts a weapon's or vehicle's length on X, then finds the view the picture was taken
    from. Returns (theta, phi, how well the outlines match). A 3D tool that brings its own
    textures (own) gives a model as its picture shows it, facing the camera, or squared up with
    its front there: so an object of its is seen from that side, whatever the outline says (a
    helmet's fits as well from behind)."""
    turned = 0
    if kind == "object" and own:
        turned = square_up(ob, box=True)
    elif kind in ("weapon", "vehicle") and facing != "up":
        turned = square_up(ob)
        d = np.ptp(coords(ob.data), axis=0)
        if d[1] > d[0]:
            ob.data.transform(Matrix.Rotation(math.pi / 2, 4, "Z"))
            ob.data.update()
            turned += 90
    points = surface_points(coords(ob.data), triangles(ob.data))
    home = turned if own else None
    if kind == "weapon":  # drawn side on, and image models keep to that
        return find_view(points, alpha, list(range(-20, 21, 5)) + list(range(160, 201, 5)), [0, 6, 12], side=0.003, home=home)
    if kind == "vehicle":  # often drawn at an angle, whatever the words say, and from its corner for a tool that brings its own textures
        return find_view(points, alpha, list(range(-180, 180, 10)), [0, 6, 12, 18, 24, 30, 36], side=0.0 if own else 0.001, home=home)
    around = [t for t in range(-180, 180, 15) if home is None or abs((t - home + 180) % 360 - 180) <= 80]
    return find_view(points, alpha, around, [0, 8, 16, 24], home=home)


def bared(ob):
    """Takes off whatever it came with: its paint, its texture's places and the seams these were cut along."""
    me = ob.data
    me.materials.clear()
    while me.uv_layers:
        me.uv_layers.remove(me.uv_layers[0])
    for c in list(me.color_attributes):
        me.color_attributes.remove(c)
    select_only(ob)
    if me.has_custom_normals:
        bpy.ops.mesh.customdata_custom_splitnormals_clear()
    m = bmesh.new()
    m.from_mesh(me)
    bmesh.ops.remove_doubles(m, verts=m.verts, dist=1e-5 * max(float(np.ptp(coords(me), axis=0).max()), 1e-6))
    m.to_mesh(me)
    m.free()
    me.update()


def thin(ob, most):
    tris = len(triangles(ob.data))
    if tris <= most:
        return tris
    mod = ob.modifiers.new("thin", "DECIMATE")
    mod.ratio = most / tris
    select_only(ob)
    bpy.ops.object.modifier_apply(modifier=mod.name)
    return len(triangles(ob.data))


def unwrap(ob):
    me = ob.data
    while me.uv_layers:
        me.uv_layers.remove(me.uv_layers[0])
    me.uv_layers.new(name="UVMap")
    select_only(ob)
    bpy.ops.object.mode_set(mode="EDIT")
    bpy.ops.mesh.select_all(action="SELECT")
    bpy.ops.uv.smart_project(angle_limit=math.radians(66), island_margin=0.004)
    bpy.ops.object.mode_set(mode="OBJECT")


# ---------- painting it from its picture (heads/rig-transfer/rig.py) ----------

def merged_nodes(me):
    nodes, of = {}, np.empty(len(me.vertices), dtype=np.int64)
    for v in me.vertices:
        key = (round(v.co.x, 4), round(v.co.y, 4), round(v.co.z, 4))
        of[v.index] = nodes.setdefault(key, len(nodes))
    return of, len(nodes)


def links(me, of, count):
    adj = [set() for _ in range(count)]
    for poly in me.polygons:
        verts = poly.vertices
        for i in range(len(verts)):
            a, b = of[verts[i]], of[verts[(i + 1) % len(verts)]]
            if a != b:
                adj[a].add(b)
                adj[b].add(a)
    return adj


def facing_weights(co, normals, bvh, toward, step, reach):
    """How much each vertex takes from a camera toward: facing it and not hidden behind
    another part."""
    out = np.zeros(len(co), dtype=np.float32)
    t = Vector(toward.tolist())
    facing = np.clip((normals @ toward - 0.12) / 0.45, 0, 1)
    for i in np.nonzero(facing > 0)[0]:
        v, n = Vector(co[i].tolist()), Vector(normals[i].tolist())
        if bvh.ray_cast(v + n * step + t * step, t, reach)[0] is None:
            out[i] = facing[i]
    return out


def boxy(ob):
    """Whether it fills most of its box (a crate, a barrel), so its far side looks like its
    near one."""
    return volume(ob) > 0.55 * float(np.prod(np.maximum(np.ptp(coords(ob.data).astype(np.float64), axis=0), 1e-6)))


def projections(ob, view, mirror):
    """For the view's camera, each vertex's place in the picture and how much it takes from
    it. mirror "side" paints the other side of a vehicle or weapon (mirrored across its
    length), "round" the far side of a boxy thing (turned half round)."""
    me = ob.data
    co = coords(me).astype(np.float64)
    normals = np.array([n.vector[:] for n in me.vertex_normals])
    bvh = BVHTree.FromPolygons([v.co for v in me.vertices], [p.vertices for p in me.polygons])
    size = np.ptp(co, axis=0)
    step, reach = size.max() * 0.002, size.max() * 4
    toward, right, up = view_basis(view[0], view[1])
    a0, a1 = (co @ right).min(), (co @ right).max()
    b0, b1 = (co @ up).min(), (co @ up).max()

    def place_in_picture(p):
        return np.stack([(p @ right - a0) / max(a1 - a0, 1e-6), (p @ up - b0) / max(b1 - b0, 1e-6)], axis=1).astype(np.float32)

    out = [(place_in_picture(co), facing_weights(co, normals, bvh, toward, step, reach))]
    if mirror:
        middle = (co.min(0) + co.max(0)) / 2
        flipped, other = co.copy(), toward.copy()
        for axis in ((1,) if mirror == "side" else (0, 1)):  # the length is on X
            flipped[:, axis] = 2 * middle[axis] - flipped[:, axis]
            other[axis] = -other[axis]
        weight = facing_weights(co, normals, bvh, other, step, reach) * (out[0][1] < 0.5)
        out.append((place_in_picture(flipped), weight))
    return out


def linear(c):
    return np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)


def base_tones(px, block=8, q=0.4):
    h, w = px.shape[0] // block * block, px.shape[1] // block * block
    rgb = np.where(px[:h, :w, 3:] > 0.9, px[:h, :w, :3], np.nan)
    tiles = rgb.reshape(h // block, block, w // block, block, 3).transpose(0, 2, 1, 3, 4).reshape(h // block, w // block, block * block, 3)
    count = (~np.isnan(tiles)).sum(axis=2)
    pick = np.clip((q * (count - 1)).astype(int), 0, None)
    tones = np.take_along_axis(np.sort(tiles, axis=2), pick[:, :, None, :], axis=2)[:, :, 0, :]
    tones[count == 0] = np.nan
    return tones


def paint(ob, image, views, size):
    me = ob.data
    w, h = image.size
    px = np.empty(w * h * 4, dtype=np.float32)
    image.pixels.foreach_get(px)
    px = px.reshape(h, w, 4)
    co = coords(me)
    tones = base_tones(px)

    of, count = merged_nodes(me)
    colour, n_seen = np.zeros((count, 3)), np.zeros(count)
    for uv, weight in views:
        rows = np.clip((np.clip(uv[:, 1], 0, 1) * (h - 1)).astype(int) // 8, 0, tones.shape[0] - 1)
        cols = np.clip((np.clip(uv[:, 0], 0, 1) * (w - 1)).astype(int) // 8, 0, tones.shape[1] - 1)
        at = tones[rows, cols]
        good = (weight > 0.6) & ~np.isnan(at).any(axis=1)
        np.add.at(colour, of[good], linear(at[good]))
        np.add.at(n_seen, of[good], 1)
    known = n_seen > 0
    colour[known] /= n_seen[known][:, None]
    seen_nodes = known.copy()
    adj = links(me, of, count)
    src = np.array([a for a in range(count) for _ in adj[a]], dtype=np.int64)
    dst = np.array([b for a in range(count) for b in adj[a]], dtype=np.int64)
    for _ in range(4000):  # spread the picture's colours over what it never saw
        if known.all():
            break
        total, n = np.zeros((count, 3)), np.zeros(count)
        use = known[dst] & ~known[src]
        if not use.any():
            break
        np.add.at(total, src[use], colour[dst[use]])
        np.add.at(n, src[use], 1)
        new = n > 0
        colour[new] = total[new] / n[new][:, None]
        known |= new
    if not known.all():
        colour[~known] = colour[known].mean(0) if known.any() else 0.2
    for _ in range(16):
        total, n = np.zeros((count, 3)), np.zeros(count)
        np.add.at(total, src, colour[dst])
        np.add.at(n, src, 1)
        change = ~seen_nodes & (n > 0)
        colour[change] = 0.5 * colour[change] + 0.5 * total[change] / n[change][:, None]

    fill = me.attributes.new("fill", "FLOAT_COLOR", "POINT")
    fill.data.foreach_set("color", np.concatenate([colour[of], np.ones((len(co), 1))], axis=1).astype(np.float32).ravel())
    base_uv = me.uv_layers.active.name
    loops = np.empty(len(me.loops), dtype=np.int32)
    me.loops.foreach_get("vertex_index", loops)
    for k, (uv, weight) in enumerate(views):
        attr = me.attributes.new("seen%d" % k, "FLOAT", "POINT")
        attr.data.foreach_set("value", weight)
        proj = me.uv_layers.new(name="projection%d" % k, do_init=False)
        proj.data.foreach_set("uv", uv[loops].ravel())
    me.uv_layers.active = me.uv_layers[base_uv]
    me.uv_layers[base_uv].active_render = True

    mat = bpy.data.materials.new("bake")
    mat.use_nodes = True
    nt = mat.node_tree
    nt.nodes.clear()
    spread = nt.nodes.new("ShaderNodeAttribute")
    spread.attribute_name = "fill"
    colour_now = spread.outputs["Color"]
    for k in range(len(views)):
        where = nt.nodes.new("ShaderNodeUVMap")
        where.uv_map = "projection%d" % k
        photo = nt.nodes.new("ShaderNodeTexImage")
        photo.image, photo.extension = image, "EXTEND"
        nt.links.new(where.outputs["UV"], photo.inputs["Vector"])
        seen = nt.nodes.new("ShaderNodeAttribute")
        seen.attribute_name = "seen%d" % k
        factor = nt.nodes.new("ShaderNodeMath")
        factor.operation = "MULTIPLY"
        nt.links.new(seen.outputs["Fac"], factor.inputs[0])
        nt.links.new(photo.outputs["Alpha"], factor.inputs[1])
        mix = nt.nodes.new("ShaderNodeMix")
        mix.data_type = "RGBA"
        nt.links.new(factor.outputs[0], mix.inputs[0])
        nt.links.new(colour_now, mix.inputs[6])
        nt.links.new(photo.outputs["Color"], mix.inputs[7])
        colour_now = mix.outputs[2]
    emit = nt.nodes.new("ShaderNodeEmission")
    nt.links.new(colour_now, emit.inputs["Color"])
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    nt.links.new(emit.outputs[0], out.inputs["Surface"])
    target = bpy.data.images.new("asset_colour", size, size, alpha=False)
    goal = nt.nodes.new("ShaderNodeTexImage")
    goal.image = target
    nt.nodes.active = goal
    me.materials.clear()
    me.materials.append(mat)
    for poly in me.polygons:
        poly.material_index = 0
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    scene.cycles.device = "CPU"
    scene.cycles.samples = 4
    select_only(ob)
    bpy.ops.object.bake(type="EMIT", margin=8, uv_layer=base_uv)
    target.pack()

    final = bpy.data.materials.new("asset")
    final.use_nodes = True
    p = final.node_tree.nodes["Principled BSDF"]
    p.inputs["Metallic"].default_value = 0.0
    p.inputs["Roughness"].default_value = 0.7
    node = final.node_tree.nodes.new("ShaderNodeTexImage")
    node.image = target
    final.node_tree.links.new(node.outputs["Color"], p.inputs["Base Color"])
    me.materials[0] = final
    for k in range(len(views)):
        me.uv_layers.remove(me.uv_layers["projection%d" % k])
        me.attributes.remove(me.attributes["seen%d" % k])
    me.attributes.remove(me.attributes["fill"])
    return round(float(seen_nodes.mean()), 3)


# ---------- keeping the textures it came with ----------

SHINE = 0.5  # how much of a model's metal is kept: where a page gives metal nothing to mirror, it stays black


def own_textures(ob, size):
    """Whether the mesh came painted, with a map of its colours on every part. Then its pictures are made at most size
    pixels across, and its metal is toned down."""
    me = ob.data
    used = {p.material_index for p in me.polygons}
    if not me.uv_layers or not me.materials or any(i >= len(me.materials) or me.materials[i] is None for i in used):
        return False
    images = set()
    for i in used:
        m = me.materials[i]
        p = next((n for n in m.node_tree.nodes if n.type == "BSDF_PRINCIPLED"), None) if m.node_tree else None
        if p is None or not p.inputs["Base Color"].is_linked:
            return False
        images |= {n.image for n in m.node_tree.nodes if n.type == "TEX_IMAGE" and n.image}
        metal = p.inputs["Metallic"]
        if metal.is_linked:
            come = metal.links[0].from_socket
            tone = m.node_tree.nodes.new("ShaderNodeMath")
            tone.operation = "MULTIPLY"
            tone.inputs[1].default_value = SHINE
            m.node_tree.links.new(come, tone.inputs[0])
            m.node_tree.links.new(tone.outputs[0], metal)
        else:
            metal.default_value *= SHINE
    if not images:
        return False
    for im in images:
        w, h = im.size
        if max(w, h) > size:
            im.scale(max(1, round(w * size / max(w, h))), max(1, round(h * size / max(w, h))))
    return True


# ---------- a 3D tool's own colours, held to the drawing's ----------

# OKLab (Björn Ottosson's): colours by how light they look, how red or green, and how yellow or blue
CONES = np.array([[0.4122214708, 0.5363325363, 0.0514459929], [0.2119034982, 0.6806995451, 0.1073969566], [0.0883024619, 0.2817188376, 0.6299787005]])
LOOKS = np.array([[0.2104542553, 0.7936177850, -0.0040720468], [1.9779984951, -2.4285922050, 0.4505937099], [0.0259040371, 0.7827717662, -0.8086757660]])


def looks(rgb):
    return np.cbrt(linear(rgb) @ CONES.T) @ LOOKS.T


def from_looks(lab):
    rgb = np.clip((lab @ np.linalg.inv(LOOKS).T) ** 3 @ np.linalg.inv(CONES).T, 0, 1)
    return np.where(rgb <= 0.0031308, rgb * 12.92, 1.055 * rgb ** (1 / 2.4) - 0.055)


def hue(lab):
    return np.degrees(np.arctan2(lab[:, 2], lab[:, 1]))


def strength(lab):
    return np.hypot(lab[:, 1], lab[:, 2])


def apart(a, b):
    """From hue b to hue a, the short way round."""
    return (a - b + 180) % 360 - 180


def colour_picture(material):
    """The picture that holds a material's colours."""
    ask = [next(n for n in material.node_tree.nodes if n.type == "BSDF_PRINCIPLED").inputs["Base Color"]]
    while ask:
        for link in ask.pop(0).links:
            if link.from_node.type == "TEX_IMAGE":
                return link.from_node.image
            ask += [i for i in link.from_node.inputs if i.is_linked]
    return None


def as_drawn(ob, px, view):
    """Turns the hues of a model's own textures to those of the drawing it was made from. The tool guesses what colour a
    thing has under the light it was drawn in, and is often off: an orange loader came yellow, an orange excavator red.
    At every place the drawing shows, both are known: each hue is turned by what its places say, if they agree. How light
    a place is stays as it came, since a drawing has its light in it. Returns by how many degrees a hue was turned, at
    most."""
    me = ob.data
    h, w = px.shape[:2]
    at, weight = view
    me.calc_loop_triangles()
    tris = np.array([t.vertices for t in me.loop_triangles])
    loops = np.array([t.loops for t in me.loop_triangles])
    slot = np.array([t.material_index for t in me.loop_triangles])
    uv = np.empty(len(me.loops) * 2, dtype=np.float32)
    me.uv_layers.active.data.foreach_get("uv", uv)
    uv = uv.reshape(-1, 2)
    co = coords(me)[tris]
    size = np.linalg.norm(np.cross(co[:, 1] - co[:, 0], co[:, 2] - co[:, 0]), axis=1) * (weight[tris].min(1) > 0.35)
    if not size.sum() > 0:
        return 0.0
    rng = np.random.default_rng(1)
    t = rng.choice(len(tris), 40_000, p=size / size.sum())
    share = np.sort(rng.random((len(t), 2)), axis=1)
    share = np.stack([share[:, 0], share[:, 1] - share[:, 0], 1 - share[:, 1]], axis=1)[:, :, None]
    place, uv, slot = (at[tris[t]] * share).sum(1), (uv[loops[t]] * share).sum(1) % 1.0, slot[t]
    row, col = np.clip((place[:, 1] * h).astype(int), 2, h - 3), np.clip((place[:, 0] * w).astype(int), 2, w - 3)
    around = np.stack([px[row + i, col + j] for i in (-2, 0, 2) for j in (-2, 0, 2)])
    inside = around[:, :, 3].min(0) > 0.95  # at its outline the two are easily a little apart
    drawn = looks(around[:, :, :3].mean(0))
    turned = 0.0
    pictures = [colour_picture(m) if m else None for m in me.materials]
    for image in dict.fromkeys(p for p in pictures if p):
        here = inside & np.isin(slot, [k for k, p in enumerate(pictures) if p == image])
        tw, th = image.size
        pixels = np.empty(tw * th * 4, dtype=np.float32)
        image.pixels.foreach_get(pixels)
        pixels = pixels.reshape(th, tw, 4)
        came = looks(pixels[(uv[here, 1] * th).astype(int) % th, (uv[here, 0] * tw).astype(int) % tw, :3])
        theirs, off = drawn[here], apart(hue(drawn[here]), hue(came))
        coloured = strength(came) > 0.05
        found = []  # a hue, what to turn it by, how much stronger to make it, and from how many places that is known
        for middle in range(0, 360, 10):
            near = coloured & (np.abs(apart(hue(came), middle)) < 12)
            both = near & (strength(theirs) > 0.04)
            if both.sum() < max(100, 0.02 * coloured.sum(), 0.2 * near.sum()):
                continue
            by = float(np.median(off[both]))
            agree = both & (np.abs(off - by) < 15)
            if abs(by) > 45 or agree.sum() < 0.6 * both.sum():
                continue
            # its light washes a drawing out, never the other way round: it's as strong as where it's drawn well, at least
            more = np.clip(np.percentile(strength(theirs[agree]), 75) / np.median(strength(came[agree])), 1, 1.3)
            found.append((middle, by, more, agree.sum()))
        # The drawing's outline fits the model's only roughly, so a thin gold line on a green boiler is held to the green
        # beside it: what would get the hue of something bigger on it stays as it came.
        found = [f for f in found if not any(g[3] > 2 * f[3] and abs(apart(g[0] + g[1], f[0] + f[1])) < 20 for g in found)]
        if not found:
            continue
        turned = max([turned] + [f[1] for f in found], key=abs)
        lab = looks(pixels[:, :, :3].reshape(-1, 3))
        angle = hue(lab)
        by, more, sure, known = np.zeros(len(lab)), np.zeros(len(lab)), np.full(len(lab), 1e-6), np.zeros(len(lab))
        for middle, b, m, n in found:
            near = np.exp(-((apart(angle, middle) / 14.0) ** 2))
            by, more, sure, known = by + near * n * b, more + near * n * (m - 1), sure + near * n, np.maximum(known, near)
        part = np.clip(known / 0.13, 0, 1) / sure  # up to 20 degrees from one that's known; what's 30 and more away stays as it is
        by, more = np.radians(by * part), 1 + more * part
        a, b = lab[:, 1] * more, lab[:, 2] * more
        lab[:, 1], lab[:, 2] = a * np.cos(by) - b * np.sin(by), a * np.sin(by) + b * np.cos(by)
        pixels[:, :, :3] = from_looks(lab).reshape(th, tw, 3)
        image.pixels.foreach_set(pixels.ravel())
        image.update()
    return turned


# ---------- size, pivot and facing ----------

def place(ob, kind, size, facing, grip, view, grip_at, own=False):
    """Scales so the longest side is size metres; the pivot is a weapon's grip, else the
    middle of the base. A weapon's or vehicle's front then points to -Y (glTF +Z), and an
    object keeps the side the picture saw to -Y: one that brings its own textures (own) came so."""
    co = coords(ob.data)
    lo, hi = co.min(0), co.max(0)
    centre = (lo + hi) / 2
    pivot = np.array([centre[0], centre[1], lo[2]])
    gripped = False
    if kind == "weapon":
        pivot = centre.copy()
        if grip_at is not None:
            pivot, gripped = grip_at, True
    scale = size / max(max(hi - lo), 1e-6)
    toward, right, _ = view_basis(view[0], view[1])
    turn = Matrix.Identity(4)
    if kind == "weapon" and facing == "up":
        turn = Matrix.Rotation(math.pi / 2, 4, "X")
    elif kind in ("weapon", "vehicle"):
        front = right[0] * (-1 if facing == "left" else 1)  # along X, as the picture shows it
        turn = Matrix.Rotation(-math.pi / 2 if front > 0 else math.pi / 2, 4, "Z")
    elif not own:
        quarter = round(math.atan2(toward[0], -toward[1]) / (math.pi / 2))
        turn = Matrix.Rotation(-quarter * math.pi / 2, 4, "Z")
    m = turn @ Matrix.Scale(scale, 4) @ Matrix.Translation(-Vector(pivot.tolist()))
    ob.data.transform(m)
    ob.data.update()
    return gripped


def grip_point(ob, views, grip):
    """Where on the mesh the picture's grip point is: the vertices seen there."""
    if not grip:
        return None
    uv, weight = views[0]
    u, v = grip[0], 1 - grip[1]
    d = (uv[:, 0] - u) ** 2 + (uv[:, 1] - v) ** 2
    for r in (0.03, 0.06, 0.12):
        near = np.nonzero((d < r * r) & (weight > 0.2))[0]
        if len(near) >= 3:
            co = coords(ob.data)
            p = np.median(co[near], axis=0)
            p[1] = (co[near, 1].min() + co[near, 1].max()) / 2  # the middle of the grip, across
            return p
    return None


def export(ob, path):
    select_only(ob)
    options = dict(filepath=path, export_format="GLB", use_selection=True, export_yup=True, export_animations=False)
    for pictures in (dict(export_image_format="WEBP", export_image_quality=88), dict(export_image_format="JPEG", export_image_quality=90),
                     dict(export_image_format="JPEG", export_jpeg_quality=90), {}):  # what they're called changed with Blender's versions
        try:
            bpy.ops.export_scene.gltf(**pictures, **options)
            return
        except TypeError:
            continue
    raise SystemExit("this Blender can't save a GLB")


def main():
    with open(sys.argv[sys.argv.index("--") + 1]) as f:
        job = json.load(f)
    bpy.ops.wm.read_factory_settings(use_empty=True)
    say("Loading the mesh")
    ob = load_mesh(job["mesh"])
    image = bpy.data.images.load(job["photo"])
    w, h = image.size
    px = np.empty(w * h * 4, dtype=np.float32)
    image.pixels.foreach_get(px)
    alpha = px.reshape(h, w, 4)[:, :, 3]
    say("Finding the view it was drawn from")
    facing = job.get("facing") or "right"
    bare = bool(job.get("bare"))
    own = not bare and bool(job.get("own")) and own_textures(ob, int(job.get("texture", 1024)))
    front = own or bool(job.get("front"))
    if bare:
        bared(ob)
    theta, phi, iou = align(ob, job["kind"], alpha, facing, front)
    say("Thinning it")
    tris = thin(ob, int(job["own"] if own else job["triangles"]))
    if not own and not bare:
        unwrap(ob)
        say("Painting it from its picture")
    mirror = None
    if job["kind"] in ("weapon", "vehicle"):
        mirror = None if facing == "up" else "side"
    elif boxy(ob):
        mirror = "round"
    views = projections(ob, (theta, phi), mirror)
    hues = 0.0
    if bare:
        share = 0.0
    elif own:
        say("Holding its colours to the drawing's")
        share, hues = 1.0, as_drawn(ob, px.reshape(h, w, 4), views[0])
    else:
        share = paint(ob, image, views, int(job.get("texture", 1024)))
    say("Sizing it")
    grip_at = grip_point(ob, views, job.get("grip")) if job["kind"] == "weapon" else None
    gripped = place(ob, job["kind"], float(job["size"]), facing, job.get("grip"), (theta, phi), grip_at, front)
    say("Saving it")
    export(ob, job["out"])
    co = coords(ob.data)
    d = co.max(0) - co.min(0)
    with open(job["facts"], "w") as f:  # sizes as three.js sees them: x, y up, z
        json.dump({"size": [round(float(d[0]), 3), round(float(d[2]), 3), round(float(d[1]), 3)], "triangles": int(tris),
                   "grip": gripped, "turned": theta, "outline": round(iou, 3), "painted": share, "own": own, "hues": round(hues, 1)}, f)
    say("Done")


main()
