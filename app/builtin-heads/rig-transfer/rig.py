"""The Blender part of the rig Head: puts a generated mesh onto a template's skeleton.

    blender -b --factory-startup --disable-autoexec --python rig.py -- <job.json>

job.json: {"template": folder, "mesh": the 3D Head's GLB, "picture": the cut-out character (RGBA),
"glb": output, "poses": output preview}. Prints "PROGRESS <0..1> <message>" lines and writes
result.json beside job.json.

0. Thins the 3D Head's bare shape to 40,000 triangles and unwraps it (a textured one, from a 3D
   Head that paints, is thinned only if it has more and keeps its own UVs).
1. Turns, scales and moves the mesh to where the template stands. A picture drawn over the
   template's own (same frame) is placed pixel for pixel, so a helmet or a plume doesn't shrink
   the body.
2. Copies each vertex's bone weights from the nearest point of the template's body facing the
   same way, cuts faces that fuse a forearm or hand to the hips or legs, evens the weights out,
   gives most of each finger bone's weight to its hand (FINGER_KEEP) and keeps the four strongest
   (all three.js uses).
3. Paints the front from the picture; the sides and back take the colours spread from the front
   over the surface. Baked into one matte texture.
4. Exports a GLB with the template's animations, and a sheet of poses."""
import json, math, os, sys

import bmesh
import bpy
import numpy as np
from mathutils import Matrix, Vector
from mathutils.bvhtree import BVHTree
from mathutils.geometry import barycentric_transform

ARM = ("lowerarm", "hand", "thumb", "index", "middle", "ring", "pinky", "ForeArm", "Hand")
LOW = ("pelvis", "spine_01", "thigh", "calf", "Hips", "UpLeg", "Leg")
TEXTURE = 2048
MOST = 40000  # triangles kept of the 3D Head's shape
# FINGER_KEEP is the share of a finger bone's weight a vertex keeps; the rest goes to its hand.
# A generated hand's fingers are seldom where the template's are, and some hands are much longer:
# with all of it, a fist crumpled a mitten hand into a lump, and a zombie's long claw wrapped
# round on itself in a sword swing. With 35% the fingers curl a third as far: on six characters
# the hands' worst stretch in their clips fell or held (the ranger's from 80 to 33 mm, the
# knight's from 63 to 48), with no U-shaped claw left; half did worse on a skeleton, and moving
# all of it to the hand left shards at the wrist (Dec 8).
FINGER_KEEP = 0.35
FINGER_WORDS = ("thumb", "index", "middle", "ring", "pinky")


def progress(fraction, message):
    print("PROGRESS %.3f %s" % (fraction, message), flush=True)


def select_only(*objects):
    bpy.ops.object.select_all(action="DESELECT")
    for o in objects:
        o.select_set(True)
    bpy.context.view_layer.objects.active = objects[0]


def coords(me):
    co = np.empty(len(me.vertices) * 3, dtype=np.float32)
    me.vertices.foreach_get("co", co)
    return co.reshape(-1, 3)


def load_mesh(path):
    """The generated GLB as one mesh with its transforms applied."""
    before = set(bpy.context.scene.objects)
    bpy.ops.import_scene.gltf(filepath=path)
    new = [o for o in bpy.context.scene.objects if o not in before]
    meshes = [o for o in new if o.type == "MESH" and not o.name.startswith("Icosphere")]
    for o in meshes:
        world = o.matrix_world.copy()
        o.parent = None
        o.matrix_world = world
    for o in new:
        if o not in meshes:
            bpy.data.objects.remove(o)
    select_only(*meshes)
    if len(meshes) > 1:
        bpy.ops.object.join()
    ob = bpy.context.view_layer.objects.active
    bpy.ops.object.transform_apply(location=True, rotation=True, scale=True)
    ob.name = "character"
    return ob


def triangle_count(me):
    me.calc_loop_triangles()
    return len(me.loop_triangles)


def thin(ob, most):
    """Hunyuan3D's bare shape comes straight from marching cubes, often several hundred thousand
    triangles: thinned to what its own paint step used to leave (and three.js plays well)."""
    tris = triangle_count(ob.data)
    if tris <= most * 1.1:
        return tris
    mod = ob.modifiers.new("thin", "DECIMATE")
    mod.ratio = most / tris
    select_only(ob)
    bpy.ops.object.modifier_apply(modifier=mod.name)
    return triangle_count(ob.data)


def unwrap(ob):
    """A bare shape has no UVs to bake its paint into: Smart UV Project, as Chimera's prop finisher
    does (app/asset_finish.py)."""
    me = ob.data
    me.uv_layers.new(name="UVMap")
    select_only(ob)
    bpy.ops.object.mode_set(mode="EDIT")
    bpy.ops.mesh.select_all(action="SELECT")
    bpy.ops.uv.smart_project(angle_limit=math.radians(66), island_margin=0.004)
    bpy.ops.object.mode_set(mode="OBJECT")


def smooth(ob):
    """A bare shape's GLB has no normals, so Blender reads its faces as flat: smooth shading, as the
    textured shape had, or the character looks faceted in three.js and every triangle gets its own
    three vertices in the GLB."""
    me = ob.data
    me.polygons.foreach_set("use_smooth", [True] * len(me.polygons))
    me.update()


def hands_of(rig):
    """Each finger bone's hand: the nearest bone above it named for a hand and not a finger
    (index_02_l's is hand_l; Mixamo's LeftHandIndex2's is LeftHand)."""
    def finger(name):
        return any(w in name.lower() for w in FINGER_WORDS)
    out = {}
    for b in rig.data.bones:
        if not finger(b.name):
            continue
        p = b.parent
        while p is not None and (finger(p.name) or "hand" not in p.name.lower()):
            p = p.parent
        if p is not None:
            out[b.name] = p.name
    return out


class Source:
    """The template body's surface with its bone weights, for nearest-point lookups."""

    def __init__(self, rig):
        bones = {b.name for b in rig.data.bones}
        self.points, self.weights, tris = [], [], []
        for ob in rig.children:
            if ob.type != "MESH" or not ob.get("source", True):
                continue
            names = [g.name for g in ob.vertex_groups]
            base = len(self.points)
            mw = ob.matrix_world
            for v in ob.data.vertices:
                self.points.append(mw @ v.co)
                self.weights.append({names[g.group]: g.weight for g in v.groups if g.weight > 0 and names[g.group] in bones})
            ob.data.calc_loop_triangles()
            tris += [tuple(base + i for i in t.vertices) for t in ob.data.loop_triangles]
        self.tris = [t for t in tris if all(self.weights[i] for i in t)]
        self.bvh = BVHTree.FromPolygons(self.points, self.tris)
        self.hand_of = hands_of(rig)


    def nearest(self, p, normal=None):
        loc, nrm, idx, dist = self.bvh.find_nearest(p)
        if normal is not None and nrm.dot(normal) < 0.1:  # the other side of a limb, or what's behind it
            facing = [h for h in self.bvh.find_nearest_range(p, dist + 0.06) if h[1].dot(normal) > 0.3]
            if facing:
                loc, nrm, idx, dist = min(facing, key=lambda h: h[3])
        return loc, idx, dist

    def weight_at(self, loc, idx):
        a, b, c = self.tris[idx]
        bary = barycentric_transform(loc, self.points[a], self.points[b], self.points[c],
                                     Vector((1, 0, 0)), Vector((0, 1, 0)), Vector((0, 0, 1)))
        out = {}
        for i, share in zip((a, b, c), bary):
            for name, w in self.weights[i].items():
                out[name] = out.get(name, 0.0) + w * max(0.0, share)
        return out


def cutout_box(path):
    img = bpy.data.images.load(path)
    w, h = img.size
    px = np.empty(w * h * 4, dtype=np.float32)
    img.pixels.foreach_get(px)
    px = px.reshape(h, w, 4)  # row 0 is the bottom
    rows, cols = np.where(px[:, :, 3] > 0.5)
    return img, px, (cols.min() / w, (cols.max() + 1) / w, rows.min() / h, (rows.max() + 1) / h)


def place(ob, source, meta, box, size):
    """Turns the mesh to face front, scales it and moves it to the template's spot."""
    me = ob.data
    co = coords(me)
    cam, sil = meta["camera"], meta["silhouette"]
    lo_t, hi_t = Vector(meta["lo"]), Vector(meta["hi"])
    u0, u1, v0, v1 = box
    framed = (abs(size[0] / size[1] - 1) < 0.05 and abs(v0 - sil[2]) < 0.06
              and abs((u0 + u1) / 2 - (sil[0] + sil[1]) / 2) < 0.06 and 0.9 <= (v1 - v0) / (sil[3] - sil[2]) <= 1.35)
    cx, cy, cz = cam["centre"]

    def fitted(yaw):
        a = math.radians(yaw)
        rot = np.array([[math.cos(a), -math.sin(a), 0], [math.sin(a), math.cos(a), 0], [0, 0, 1]], dtype=np.float32)
        p = co @ rot.T
        lo, hi = p.min(0), p.max(0)
        if framed:
            s = (v1 - v0) * cam["ortho"] / (hi[2] - lo[2])
            x = cx + ((u0 + u1) / 2 - 0.5) * cam["ortho"]
            z = cz + (v0 - 0.5) * cam["ortho"]
        else:
            s = (hi_t.z - lo_t.z) / (hi[2] - lo[2])
            x, z = (lo_t.x + hi_t.x) / 2, lo_t.z
        move = np.array([x - s * (lo[0] + hi[0]) / 2, (lo_t.y + hi_t.y) / 2 - s * (lo[1] + hi[1]) / 2, z - s * lo[2]], dtype=np.float32)
        return p * s + move, s

    def score(p):
        d = sorted(source.bvh.find_nearest(Vector(q))[3] for q in p[::max(1, len(p) // 2500)])
        return sum(d[:int(len(d) * 0.8)]) / max(1, int(len(d) * 0.8))

    tried = {yaw: score(fitted(yaw)[0]) for yaw in (0, 90, 180, 270)}
    yaw = min(tried, key=tried.get)
    p, s = fitted(yaw)
    # Slide it in depth (and sideways if the frame doesn't say) until its torso sits on the body.
    height = hi_t.z - lo_t.z
    torso = p[(p[:, 2] > lo_t.z + 0.5 * height) & (p[:, 2] < lo_t.z + 0.75 * height) & (np.abs(p[:, 0]) < 0.2 * height)]
    torso = torso[::max(1, len(torso) // 800)]
    shift = np.zeros(3, dtype=np.float32)
    for _ in range(12):
        moves = []
        for q in torso + shift:
            hit = source.bvh.find_nearest(Vector(q))
            moves.append(hit[0] - Vector(q))
        step = np.median(np.array(moves, dtype=np.float32), axis=0)
        if framed:
            step[0] = 0
        step[2] = 0
        shift += step
        if np.abs(step).max() < 0.001:
            break
    p = p + shift
    me.vertices.foreach_set("co", p.astype(np.float32).ravel())
    if me.has_custom_normals:
        select_only(ob)
        bpy.ops.mesh.customdata_custom_splitnormals_clear()
    me.update()
    return {"yaw": yaw, "scale": round(float(s), 4), "framed": bool(framed)}


def merged_nodes(me):
    """Vertices split at texture seams share a node, so seams don't tear or change colour."""
    nodes, of = {}, np.empty(len(me.vertices), dtype=np.int64)
    for v in me.vertices:
        key = (round(v.co.x, 4), round(v.co.y, 4), round(v.co.z, 4))
        of[v.index] = nodes.setdefault(key, len(nodes))
    return of, len(nodes)


def links(me, of, count, skip_faces=()):
    adj = [set() for _ in range(count)]
    for poly in me.polygons:
        if poly.index in skip_faces:
            continue
        verts = poly.vertices
        for i in range(len(verts)):
            a, b = of[verts[i]], of[verts[(i + 1) % len(verts)]]
            if a != b:
                adj[a].add(b)
                adj[b].add(a)
    return adj


def skin(ob, source):
    me = ob.data
    normals = [n.vector.copy() for n in me.vertex_normals]
    of, count = merged_nodes(me)
    weights, seen, dists = [{} for _ in range(count)], [0] * count, []
    for v in me.vertices:
        loc, idx, dist = source.nearest(v.co, normals[v.index])
        dists.append(dist)
        n = of[v.index]
        seen[n] += 1
        for name, w in source.weight_at(loc, idx).items():
            weights[n][name] = weights[n].get(name, 0.0) + w
    for n, w in enumerate(weights):
        for name in w:
            w[name] /= max(1, seen[n])

    def strongest(n):
        return max(weights[n], key=weights[n].get) if weights[n] else ""

    lead = [strongest(n) for n in range(count)]
    arm = [s.startswith(ARM) for s in lead]
    low = [s.startswith(LOW) and not arm[i] for i, s in enumerate(lead)]
    fused = {poly.index for poly in me.polygons
             if any(arm[of[i]] for i in poly.vertices) and any(low[of[i]] for i in poly.vertices)}
    adj = links(me, of, count, fused)
    for _ in range(4):
        new = []
        for n, w in enumerate(weights):
            if not adj[n]:
                new.append(w)
                continue
            mix = {k: v * 0.5 for k, v in w.items()}
            share = 0.5 / len(adj[n])
            for m in adj[n]:
                for k, v in weights[m].items():
                    mix[k] = mix.get(k, 0.0) + v * share
            new.append(mix)
        weights = new
    for w in weights:
        for name in [k for k in w if k in source.hand_of]:
            moved = w[name] * (1 - FINGER_KEEP)
            w[name] -= moved
            hand = source.hand_of[name]
            w[hand] = w.get(hand, 0.0) + moved
    groups = {}
    for v in me.vertices:
        top = sorted(weights[of[v.index]].items(), key=lambda kv: -kv[1])[:4]
        total = sum(w for _, w in top) or 1.0
        for name, w in top:
            if name not in groups:
                groups[name] = ob.vertex_groups.new(name=name)
            groups[name].add([v.index], w / total, "REPLACE")
    if fused:
        bm = bmesh.new()
        bm.from_mesh(me)
        bm.faces.ensure_lookup_table()
        bmesh.ops.delete(bm, geom=[bm.faces[i] for i in fused], context="FACES")
        loose = [v for v in bm.verts if not v.link_faces]
        bmesh.ops.delete(bm, geom=loose, context="VERTS")
        bm.to_mesh(me)
        bm.free()
        me.update()
    dists.sort()
    return {"fit_mm": round(1000 * sum(dists) / len(dists), 1), "bones": len(groups), "cut_faces": len(fused), "finger_keep": FINGER_KEEP}


def front_weights(me):
    """How much each vertex takes from the front picture: facing it and not hidden behind."""
    bvh = BVHTree.FromPolygons([v.co for v in me.vertices], [p.vertices for p in me.polygons])
    toward = Vector((0, -1, 0))
    out = np.zeros(len(me.vertices), dtype=np.float32)
    normals = [n.vector for n in me.vertex_normals]
    for v in me.vertices:
        n = normals[v.index]
        facing = min(1.0, max(0.0, (-n.y - 0.1) / 0.45))
        if facing > 0 and bvh.ray_cast(v.co + n * 0.004 + toward * 0.004, toward, 3.0)[0] is None:
            out[v.index] = facing
    return out


def linear(c):
    return np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)


def base_tones(px, block=8, q=0.35):
    """The picture's colours without its highlights: each block's darker tone (NaN off the
    character). Averaged highlights would make the unseen sides much paler than the front."""
    h, w = px.shape[0] // block * block, px.shape[1] // block * block
    rgb = np.where(px[:h, :w, 3:] > 0.9, px[:h, :w, :3], np.nan)
    tiles = rgb.reshape(h // block, block, w // block, block, 3).transpose(0, 2, 1, 3, 4).reshape(h // block, w // block, block * block, 3)
    count = (~np.isnan(tiles)).sum(axis=2)
    pick = np.clip((q * (count - 1)).astype(int), 0, None)
    tones = np.take_along_axis(np.sort(tiles, axis=2), pick[:, :, None, :], axis=2)[:, :, 0, :]
    tones[count == 0] = np.nan
    return tones


def paint(ob, image, px, box):
    me = ob.data
    h, w = px.shape[:2]
    co = coords(me)
    lo, hi = co.min(0), co.max(0)
    u0, u1, v0, v1 = box
    uv = np.stack([u0 + (co[:, 0] - lo[0]) / (hi[0] - lo[0]) * (u1 - u0),
                   v0 + (co[:, 2] - lo[2]) / (hi[2] - lo[2]) * (v1 - v0)], axis=1)
    weight = front_weights(me)
    tones = base_tones(px)
    rows = np.clip((uv[:, 1] * h).astype(int) // 8, 0, tones.shape[0] - 1)
    cols = np.clip((uv[:, 0] * w).astype(int) // 8, 0, tones.shape[1] - 1)
    at = tones[rows, cols]

    # Spread the front's colours over the parts the picture never saw.
    of, count = merged_nodes(me)
    colour, n_seen = np.zeros((count, 3)), np.zeros(count)
    good = (weight > 0.6) & ~np.isnan(at).any(axis=1)
    np.add.at(colour, of[good], linear(at[good]))
    np.add.at(n_seen, of[good], 1)
    known = n_seen > 0
    colour[known] /= n_seen[known][:, None]
    adj = links(me, of, count)
    src = np.array([a for a in range(count) for _ in adj[a]], dtype=np.int64)
    dst = np.array([b for a in range(count) for b in adj[a]], dtype=np.int64)
    for _ in range(4000):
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
    unseen = np.ones(count, bool)
    unseen[of[good]] = False
    for _ in range(24):  # soften the spread colours, keeping the seen ones
        total, n = np.zeros((count, 3)), np.zeros(count)
        np.add.at(total, src, colour[dst])
        np.add.at(n, src, 1)
        change = unseen & (n > 0)
        colour[change] = 0.5 * colour[change] + 0.5 * total[change] / n[change][:, None]

    fill = me.attributes.new("fill", "FLOAT_COLOR", "POINT")
    fill.data.foreach_set("color", np.concatenate([colour[of], np.ones((len(co), 1))], axis=1).astype(np.float32).ravel())
    attr = me.attributes.new("front", "FLOAT", "POINT")
    attr.data.foreach_set("value", weight)
    base_uv = me.uv_layers.active.name
    proj = me.uv_layers.new(name="projection", do_init=False)
    loops = np.empty(len(me.loops), dtype=np.int32)
    me.loops.foreach_get("vertex_index", loops)
    proj.data.foreach_set("uv", uv[loops].astype(np.float32).ravel())
    me.uv_layers.active = me.uv_layers[base_uv]
    me.uv_layers[base_uv].active_render = True

    mat = bpy.data.materials.new("bake")
    mat.use_nodes = True
    nt = mat.node_tree
    nt.nodes.clear()
    coords_node = nt.nodes.new("ShaderNodeUVMap")
    coords_node.uv_map = "projection"
    photo = nt.nodes.new("ShaderNodeTexImage")
    photo.image, photo.extension = image, "CLIP"
    nt.links.new(coords_node.outputs["UV"], photo.inputs["Vector"])
    spread = nt.nodes.new("ShaderNodeAttribute")
    spread.attribute_name = "fill"
    front = nt.nodes.new("ShaderNodeAttribute")
    front.attribute_name = "front"
    factor = nt.nodes.new("ShaderNodeMath")
    factor.operation = "MULTIPLY"
    nt.links.new(front.outputs["Fac"], factor.inputs[0])
    nt.links.new(photo.outputs["Alpha"], factor.inputs[1])
    mix = nt.nodes.new("ShaderNodeMix")
    mix.data_type = "RGBA"
    nt.links.new(factor.outputs[0], mix.inputs[0])
    nt.links.new(spread.outputs["Color"], mix.inputs[6])
    nt.links.new(photo.outputs["Color"], mix.inputs[7])
    emit = nt.nodes.new("ShaderNodeEmission")
    nt.links.new(mix.outputs[2], emit.inputs["Color"])
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    nt.links.new(emit.outputs[0], out.inputs["Surface"])
    target = bpy.data.images.new("character_albedo", TEXTURE, TEXTURE, alpha=False)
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

    final = bpy.data.materials.new("character")
    final.use_nodes = True
    p = final.node_tree.nodes["Principled BSDF"]
    p.inputs["Metallic"].default_value = 0.0
    p.inputs["Roughness"].default_value = 0.8
    node = final.node_tree.nodes.new("ShaderNodeTexImage")
    node.image = target
    final.node_tree.links.new(node.outputs["Color"], p.inputs["Base Color"])
    me.materials[0] = final
    me.uv_layers.remove(me.uv_layers["projection"])
    me.attributes.remove(me.attributes["front"])
    me.attributes.remove(me.attributes["fill"])
    return {"front_share": round(float((weight > 0.5).mean()), 3)}


def export(rig, ob, meta, path):
    rig.animation_data_create()
    rig.animation_data.action = None
    for clip in meta["clips"]:
        track = rig.animation_data.nla_tracks.new()
        track.name = clip
        track.strips.new(clip, 0, bpy.data.actions[clip])
        track.mute = True
    for pb in rig.pose.bones:
        pb.matrix_basis = Matrix()
    select_only(rig, ob)
    options = dict(filepath=path, export_format="GLB", use_selection=True, export_animations=True,
                   export_animation_mode="NLA_TRACKS", export_skins=True)
    try:
        bpy.ops.export_scene.gltf(export_image_format="JPEG", export_image_quality=90, **options)
    except TypeError:
        bpy.ops.export_scene.gltf(**options)
    while rig.animation_data.nla_tracks:
        rig.animation_data.nla_tracks.remove(rig.animation_data.nla_tracks[0])


def poses(rig, meta, path):
    """Six views of the finished character, on one sheet."""
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    scene.cycles.device = "CPU"
    scene.cycles.samples = 16
    scene.cycles.use_denoising = True
    scene.view_settings.view_transform = "Standard"
    scene.render.film_transparent = False
    world = bpy.data.worlds.new("studio")
    scene.world = world
    world.use_nodes = True
    bg = world.node_tree.nodes["Background"]
    bg.inputs["Color"].default_value = (0.36, 0.38, 0.42, 1)
    bg.inputs["Strength"].default_value = 1.0
    for energy, rx, rz in ((2.6, 50, -35), (1.3, 65, 60), (1.6, 45, 165)):
        light = bpy.data.lights.new("sun", "SUN")
        light.energy = energy
        o = bpy.data.objects.new("sun", light)
        o.rotation_euler = (math.radians(rx), 0, math.radians(rz))
        scene.collection.objects.link(o)
    lo, hi = Vector(meta["lo"]), Vector(meta["hi"])
    cam = bpy.data.cameras.new("camera")
    cam.type = "ORTHO"
    cam.ortho_scale = (hi.z - lo.z) * 1.18
    co = bpy.data.objects.new("camera", cam)
    scene.collection.objects.link(co)
    scene.camera = co
    w, h = 420, 640
    scene.render.resolution_x, scene.render.resolution_y = w, h
    clips = meta["clips"]

    def pick(*names):
        return next((n for n in names if n in clips), None)

    shots = [(None, 0.0, 0), (pick("Walk"), 0.3, 35), (pick("Run"), 0.35, 35), (pick("SpellCast", "Attack"), 0.6, 20),
             (pick("GetHit", "Idle"), 0.4, 20), (pick("Walk", "Idle"), 0.75, 160)]
    sheet = np.zeros((h * 2, w * 3, 4), dtype=np.float32)
    tmp = path + ".tile.png"
    for i, (clip, t, angle) in enumerate(shots):
        rig.animation_data.action = bpy.data.actions[clip] if clip else None
        for pb in rig.pose.bones:
            pb.matrix_basis = Matrix()
        scene.frame_set(int(round((clips[clip] - 1) * t)) if clip else 0)
        a = math.radians(angle)
        direction = Vector((math.sin(a), -math.cos(a), 0.12)).normalized()
        hips = rig.pose.bones.get("pelvis") or rig.pose.bones[0]
        root = rig.matrix_world @ hips.head
        centre = Vector((root.x, root.y, (lo.z + hi.z) / 2))
        bpy.context.view_layer.update()
        across = Vector((math.cos(a), math.sin(a), 0))
        reach = max(abs((rig.matrix_world @ pb.head - centre).dot(across)) for pb in rig.pose.bones)
        cam.ortho_scale = max((hi.z - lo.z) * 1.18, (2 * reach + 0.2) * h / w)  # a T-pose's arms fit too
        co.location = centre + direction * 8
        co.rotation_euler = (-direction).to_track_quat("-Z", "Y").to_euler()
        scene.render.filepath = tmp
        bpy.ops.render.render(write_still=True)
        tile = bpy.data.images.load(tmp)
        px = np.empty(w * h * 4, dtype=np.float32)
        tile.pixels.foreach_get(px)
        row, col = i // 3, i % 3
        sheet[h * (1 - row):h * (2 - row), w * col:w * (col + 1)] = px.reshape(h, w, 4)
        bpy.data.images.remove(tile)
        progress(0.85 + 0.12 * (i + 1) / len(shots), "Rendering the poses")
    os.remove(tmp)
    out = bpy.data.images.new("poses", w * 3, h * 2, alpha=True)
    out.pixels.foreach_set(sheet.ravel())
    out.filepath_raw = path
    out.file_format = "PNG"
    out.save()


def main():
    job_path = sys.argv[sys.argv.index("--") + 1]
    with open(job_path) as f:
        job = json.load(f)
    with open(os.path.join(job["template"], "template.json")) as f:
        meta = json.load(f)
    progress(0.02, "Opening the template")
    bpy.ops.wm.read_factory_settings(use_empty=True)
    with bpy.data.libraries.load(os.path.join(job["template"], "template.blend"), link=False) as (stored, added):
        added.objects = stored.objects
        added.actions = stored.actions
    for o in added.objects:
        bpy.context.scene.collection.objects.link(o)
    bpy.context.scene.render.fps = meta["fps"]
    rig = next(o for o in bpy.context.scene.objects if o.type == "ARMATURE")
    rig.data.pose_position = "POSE"
    for pb in rig.pose.bones:
        pb.matrix_basis = Matrix()
    bpy.context.view_layer.update()
    source = Source(rig)
    progress(0.1, "Fitting the mesh to the template")
    ob = load_mesh(job["mesh"])
    made = triangle_count(ob.data)
    thin(ob, MOST)
    if not ob.data.uv_layers:  # the bare shape (a textured one keeps the UVs its paint step made)
        unwrap(ob)
    smooth(ob)
    image, px, box = cutout_box(job["picture"])
    result = {"verts": len(ob.data.vertices), "faces": len(ob.data.polygons), "made": made}
    result.update(place(ob, source, meta, box, image.size))
    progress(0.25, "Copying the skin weights")
    result.update(skin(ob, source))
    progress(0.45, "Painting it from the picture")
    result.update(paint(ob, image, px, box))
    for o in [c for c in rig.children if c.type == "MESH"]:
        bpy.data.objects.remove(o)
    ob.parent = rig
    ob.matrix_parent_inverse = rig.matrix_world.inverted()
    mod = ob.modifiers.new("armature", "ARMATURE")
    mod.object = rig
    progress(0.7, "Writing the GLB with its animations")
    export(rig, ob, meta, job["glb"])
    result["faces"] = len(ob.data.polygons)
    result["clips"] = list(meta["clips"])
    progress(0.85, "Rendering the poses")
    poses(rig, meta, job["poses"])
    with open(os.path.join(os.path.dirname(job_path), "result.json"), "w") as f:
        json.dump(result, f)
    progress(1.0, "Done")


if __name__ == "__main__":
    main()
