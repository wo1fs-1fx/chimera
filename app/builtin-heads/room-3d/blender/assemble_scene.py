"""assemble_scene.py - the room-3d Head's combine step, in Blender 5.x (headless).

    blender -b --factory-startup [--gpu-backend vulkan] --python assemble_scene.py -- RUN_DIR [--preset mid] [--samples 64]

Reads RUN_DIR/look.json (the vision model's objects and setting), camera.json + depth.glb (MoGe-2's measurement of
the photo) and meshes/<id>.glb (Pixal3D + TRELLIS.2 models). Writes RUN_DIR/scene.blend (everything, textures
packed), scene.glb (for games and the chat's 3D preview, 1024 px WebP textures), render_photo_view.png,
render_orbit.png and assemble.json.

Two kinds of scene (assemble.json's "mode"):
- room: indoors with a floor found. The floor, the two walls the photo shows and a ceiling are built as plain
  surfaces in colours sampled from the photo; scene.glb holds the floor, those two walls and the objects.
- open: outdoors, or indoors with no floor to be found. The ground is a plane through the bottom of the picture
  (for up and the camera's height); the picture's own measured surface, less what each 3D object took over, is the
  ground and the far background, painted with the picture; a dome around everything shows the picture's sky. Each
  object stands where the picture shows its foot. scene.glb holds the objects and the near part of that surface.

How it puts things where the photo shows them
---------------------------------------------
1. depth.glb is the photo as a 3D surface in metres, seen from a camera at the origin looking along +Y
   (Z up). Its UVs say which pixel each point came from.
2. The floor is the biggest flat surface at the bottom of the photo (RANSAC). It sets "up", the camera's
   height and tilt. Walls are the big vertical surfaces at the top of the photo.
3. Each object from Pixal3D comes posed for its own picture: seen from -Y, looking +Y. Turning it from
   straight ahead to the ray through its box in the photo, then by the camera's tilt, poses it in the
   room; it's then levelled (upright).
4. Its size and spot on the floor (or on what it stands on) are solved so that, seen from the photo's
   camera, it covers the box the vision model drew (edges cut off by the photo's border don't count).
5. Each mesh is thinned to a game budget by reduce_polys.py before anything else.
"""
import json
import math
import os
import sys
import time

import bmesh
import bpy
import numpy as np
from mathutils import Matrix, Vector

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import reduce_polys as rp  # noqa: E402


def say(msg):
    print("room3d: " + msg, flush=True)


def args():
    a = sys.argv[sys.argv.index("--") + 1:]
    out = {"run": a[0], "preset": "mid", "samples": 64}
    for i, k in enumerate(a):
        if k == "--preset":
            out["preset"] = a[i + 1]
        if k == "--samples":
            out["samples"] = int(a[i + 1])
    return out


def import_glb(path):
    before = set(bpy.data.objects)
    bpy.ops.import_scene.gltf(filepath=path)
    new = [o for o in bpy.data.objects if o not in before]
    meshes = [o for o in new if o.type == "MESH" and len(o.data.polygons)]
    for o in meshes:
        mw = o.matrix_world.copy()
        o.parent = None
        o.data.transform(mw)
        o.matrix_world = Matrix.Identity(4)
    for o in new:
        if o not in meshes:
            bpy.data.objects.remove(o)
    if len(meshes) > 1:
        with bpy.context.temp_override(active_object=meshes[0], selected_editable_objects=meshes, selected_objects=meshes):
            bpy.ops.object.join()
    return meshes[0] if meshes else None


def verts_of(ob):
    co = np.empty(len(ob.data.vertices) * 3, np.float64)
    ob.data.vertices.foreach_get("co", co)
    return co.reshape(-1, 3)


def collection(name, parent=None):
    c = bpy.data.collections.new(name)
    (parent or bpy.context.scene.collection).children.link(c)
    return c


def move_to(ob, coll):
    for c in list(ob.users_collection):
        c.objects.unlink(ob)
    coll.objects.link(ob)


# ---------------------------------------------------------------- geometry helpers

def ransac_plane(P, iters=600, thresh=0.02, near=None, near_deg=None, perp=None, perp_deg=None, seed=0):
    """Biggest plane in P. near: its normal within near_deg of this axis. perp: its normal within perp_deg of
    being perpendicular to this axis (a vertical wall when perp is up)."""
    if len(P) < 30:
        return None
    rng = np.random.default_rng(seed)
    best = (None, None, -1)
    for _ in range(iters):
        i = rng.choice(len(P), 3, replace=False)
        n = np.cross(P[i[1]] - P[i[0]], P[i[2]] - P[i[0]])
        L = np.linalg.norm(n)
        if L < 1e-9:
            continue
        n = n / L
        if near is not None and abs(n @ near) < math.cos(math.radians(near_deg)):
            continue
        if perp is not None and abs(n @ perp) > math.sin(math.radians(perp_deg)):
            continue
        d = -n @ P[i[0]]
        cnt = int(np.count_nonzero(np.abs(P @ n + d) < thresh))
        if cnt > best[2]:
            best = (n, d, cnt)
    if best[0] is None:
        return None
    n, d, _ = best
    inl = np.abs(P @ n + d) < thresh
    Q = P[inl]
    c = Q.mean(0)
    _, _, vt = np.linalg.svd(Q - c, full_matrices=False)
    m = vt[2] if vt[2] @ n > 0 else -vt[2]
    if perp is not None:  # keep walls exactly vertical
        m = m - (m @ perp) * perp
        m /= np.linalg.norm(m)
    return m, float(-m @ c), np.abs(P @ m - m @ c) < thresh


def nelder_mead(f, x0, step, iters=300, tol=1e-9):
    n = len(x0)
    pts = [np.array(x0, float)]
    for i in range(n):
        p = np.array(x0, float)
        p[i] += step[i]
        pts.append(p)
    vals = [f(p) for p in pts]
    for _ in range(iters):
        o = np.argsort(vals)
        pts, vals = [pts[i] for i in o], [vals[i] for i in o]
        if abs(vals[-1] - vals[0]) < tol:
            break
        c = np.mean(pts[:-1], axis=0)
        xr = c + (c - pts[-1])
        fr = f(xr)
        if fr < vals[0]:
            xe = c + 2 * (c - pts[-1])
            fe = f(xe)
            pts[-1], vals[-1] = (xe, fe) if fe < fr else (xr, fr)
        elif fr < vals[-2]:
            pts[-1], vals[-1] = xr, fr
        else:
            xc = c + 0.5 * (pts[-1] - c)
            fc = f(xc)
            if fc < vals[-1]:
                pts[-1], vals[-1] = xc, fc
            else:
                for i in range(1, n + 1):
                    pts[i] = pts[0] + 0.5 * (pts[i] - pts[0])
                    vals[i] = f(pts[i])
    i = int(np.argmin(vals))
    return pts[i], vals[i]


def srgb_to_linear(c):
    c = np.asarray(c, float)
    return np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)


# ---------------------------------------------------------------- the camera and the room

class Camera:
    """The photo's camera: pixels <-> rays in the camera frame (x right, y forward, z up)."""

    def __init__(self, W, H, f):
        self.W, self.H, self.f = W, H, f

    def ray(self, px, py):
        r = np.array([(px - self.W / 2) / self.f, 1.0, -(py - self.H / 2) / self.f])
        return r / np.linalg.norm(r)

    def project(self, Pc):
        y = np.maximum(Pc[:, 1], 1e-4)
        return np.stack([self.W / 2 + self.f * Pc[:, 0] / y, self.H / 2 - self.f * Pc[:, 2] / y], 1), Pc[:, 1]


def load_depth(run, W, H, fov_x):
    ob = import_glb(os.path.join(run, "depth.glb"))
    ob.name = "photo_depth"
    me = ob.data
    P = verts_of(ob)
    uvl = me.uv_layers.active.data
    uv = np.empty(len(uvl) * 2, np.float64)
    uvl.foreach_get("uv", uv)
    vi = np.empty(len(me.loops), np.int64)
    me.loops.foreach_get("vertex_index", vi)
    puv = np.zeros((len(P), 2))
    puv[vi] = uv.reshape(-1, 2)
    px, py = puv[:, 0] * W, (1 - puv[:, 1]) * H
    ok = P[:, 1] > 0.05
    # focal length from the points themselves (checks the axes too), against MoGe's field of view
    sx = ok & (np.abs(P[:, 0] / np.maximum(P[:, 1], 1e-6)) > 0.05)
    sz = ok & (np.abs(P[:, 2] / np.maximum(P[:, 1], 1e-6)) > 0.05)
    fx = float(np.median((px[sx] - W / 2) * P[sx, 1] / P[sx, 0]))
    fz = float(np.median(-(py[sz] - H / 2) * P[sz, 1] / P[sz, 2]))
    f_fov = (W / 2) / math.tan(math.radians(fov_x) / 2) if fov_x else None
    say("depth: %d points; focal from points %.0f / %.0f px, from MoGe's field of view %s px"
        % (len(P), fx, fz, "%.0f" % f_fov if f_fov else "?"))
    f = f_fov if f_fov and abs(f_fov - fx) / f_fov < 0.15 else float(np.nanmedian([fx, fz]))
    return ob, P, px, py, f


def in_boxes(px, py, boxes, grow=0.0):
    m = np.zeros(len(px), bool)
    for b in boxes:
        gx, gy = (b[2] - b[0]) * grow, (b[3] - b[1]) * grow
        m |= (px >= b[0] - gx) & (px <= b[2] + gx) & (py >= b[1] - gy) & (py <= b[3] + gy)
    return m


def frame_from_floor(n, d):
    """The world frame from the floor's plane in camera coordinates (normal n toward the camera, the camera d above it):
    floor z=0, the camera at (0, 0, d) looking along +Y, tilted. Returns (R, t, degrees tilted down)."""
    z = n
    y = np.array([0, 1.0, 0]) - (n[1]) * n
    y /= np.linalg.norm(y)
    x = np.cross(y, z)
    R = np.stack([x, y, z])  # world_from_cam rotation (rows are the world axes in camera coords)
    t = np.array([0, 0, d])
    return R, t, math.degrees(math.asin(-(np.array([0, 1.0, 0]) @ z)))


def find_ground(P, px, py, W, H, boxes):
    """Outdoors (or a room whose floor can't be found): the ground under the camera, for up and the camera's height.
    A plane through the free points at the bottom of the picture, its tolerance growing with their distance (ground
    outdoors isn't flat, and MoGe's points spread more far away); none found, the camera is taken as level and the
    lowest points it sees as the ground."""
    free = ~in_boxes(px, py, boxes, 0.03) & (P[:, 1] > 0.3)
    rng = np.random.default_rng(1)
    fl = None
    # tight first; then looser, for uneven ground (a forest path between roots, FX4, Dec 5) that still slopes as a whole
    for frac, rel, share in ((0.62, 0.02, 0.2), (0.5, 0.02, 0.2), (0.4, 0.02, 0.2), (0.62, 0.05, 0.15), (0.5, 0.05, 0.15)):
        idx = np.nonzero(free & (py > frac * H))[0]
        if len(idx) < 300:
            continue
        low = P[rng.choice(idx, min(25000, len(idx)), replace=False)]
        dist = float(np.median(np.linalg.norm(low, axis=1)))
        fl = ransac_plane(low, near=np.array([0, 0, 1.0]), near_deg=50, thresh=max(0.04, rel * dist))
        if fl is not None and fl[2].sum() >= share * len(low):
            say("ground: a plane through %d of %d points at the bottom of the picture (%.0f m away on average, within %.0f%%)"
                % (int(fl[2].sum()), len(low), dist, 100 * rel))
            break
        fl = None
    if fl is not None:
        n, d, _ = fl
        if d < 0:
            n, d = -n, -d
    else:
        # Level, at the height of the ground just in front: the points at the bottom of the frame, nearest the camera.
        # (The lowest ground anywhere in the bottom half put a forest picture's camera 4.1 m up: its path fell away.)
        n = np.array([0, 0, 1.0])
        near_band = P[free & (py > 0.88 * H), 2]
        lowest = P[free & (py > 0.5 * H), 2]
        if len(near_band) > 30:
            d = float(np.clip(-np.median(near_band), 0.3, 30))
        else:
            d = float(np.clip(-np.percentile(lowest, 10), 0.3, 30)) if len(lowest) > 50 else 1.6
        say("ground: no plane found; the camera is taken as level, %.2f m above the ground at the bottom of the picture" % d)
    R, t, pitch = frame_from_floor(n, d)
    Pw = P @ R.T + t
    say("ground: camera %.2f m above it, tilted %.1f degrees down" % (d, pitch))
    return {"R": R, "t": t, "Pw": Pw, "height": d, "pitch": pitch, "walls": [], "ceiling": None}


def find_room(P, px, py, W, H, boxes):
    """Floor plane -> world frame (floor z=0, camera at (0,0,h) looking along +Y, tilted), walls, ceiling.
    None when no floor can be found."""
    free = ~in_boxes(px, py, boxes, 0.03)
    rng = np.random.default_rng(1)

    def sample(mask, n=25000):
        idx = np.nonzero(mask)[0]
        return P[rng.choice(idx, min(n, len(idx)), replace=False)] if len(idx) else np.zeros((0, 3))

    low = sample(free & (py > 0.62 * H))
    fl = ransac_plane(low, near=np.array([0, 0, 1.0]), near_deg=60, thresh=0.025)
    if fl is None:
        return None  # main builds it as an open scene instead
    n, d, _ = fl
    if d < 0:
        n, d = -n, -d
    R, t, pitch = frame_from_floor(n, d)
    Pw = P @ R.T + t
    say("room: floor found; camera %.2f m above it, tilted %.1f degrees down" % (d, pitch))
    up = np.array([0, 0, 1.0])
    walls = []
    upper = free & (py < 0.5 * H) & (Pw[:, 2] > 0.25) & (Pw[:, 2] < 2.6)
    cand = Pw[rng.choice(np.nonzero(upper)[0], min(30000, int(upper.sum())), replace=False)] if upper.sum() else np.zeros((0, 3))
    need = max(300, 0.04 * len(cand))
    for k in range(5):
        if len(walls) == 2:
            break
        w = ransac_plane(cand, perp=up, perp_deg=6, thresh=0.03, seed=k + 3)
        if w is None or w[2].sum() < need:
            break
        wn, wd, inl = w
        if wd < 0:  # normal toward the camera (into the room)
            wn, wd = -wn, -wd
        if walls and abs(wn @ walls[0][0]) > math.cos(math.radians(50)):
            cand = cand[~inl]
            continue
        walls.append((wn, wd, int(inl.sum())))
        cand = cand[~inl]
    say("room: %d wall(s) found" % len(walls))
    ceil = None
    near_wall = np.zeros(len(Pw), bool)
    for wn, wd, _ in walls:  # a horizontal band of wall points is not a ceiling
        near_wall |= np.abs(Pw @ wn + wd) < 0.12
    hi = Pw[(Pw[:, 2] > 2.05) & free & ~near_wall]
    if len(hi) > 200:
        sub = hi[rng.choice(len(hi), min(8000, len(hi)), replace=False)]
        c = ransac_plane(sub, near=up, near_deg=6, thresh=0.03)
        if c is not None and c[2].sum() > 150:
            z = float(np.median(sub[c[2], 2]))
            ceil = z if 2.1 < z < 3.6 else None
    say("room: ceiling %s" % ("at %.2f m" % ceil if ceil else "not seen (2.45 m assumed)"))
    return {"R": R, "t": t, "Pw": Pw, "height": d, "pitch": pitch, "walls": walls, "ceiling": ceil}


def sample_colour(photo_px, px, py, mask):
    """Median colour of the photo where mask is true (linear RGB)."""
    H, W = photo_px.shape[:2]
    xi = np.clip(px[mask].astype(int), 0, W - 1)
    yi = np.clip(py[mask].astype(int), 0, H - 1)
    if len(xi) == 0:
        return np.array([0.7, 0.7, 0.7])
    return srgb_to_linear(np.median(photo_px[H - 1 - yi, xi, :3], axis=0))


def material(name, rgb, rough=0.85, bump=0.0, scale=400.0):
    m = bpy.data.materials.new(name)
    if not m.node_tree:  # Blender 6 drops use_nodes (always on)
        m.use_nodes = True
    nt = m.node_tree
    b = nt.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value = (*[float(v) for v in rgb], 1)
    b.inputs["Roughness"].default_value = rough
    if bump:
        nz = nt.nodes.new("ShaderNodeTexNoise")
        nz.inputs["Scale"].default_value = scale
        nz.inputs["Detail"].default_value = 6
        bp = nt.nodes.new("ShaderNodeBump")
        bp.inputs["Strength"].default_value = bump
        nt.links.new(nz.outputs["Fac"], bp.inputs["Height"])
        nt.links.new(bp.outputs["Normal"], b.inputs["Normal"])
        mix = nt.nodes.new("ShaderNodeMix")
        mix.data_type = "RGBA"
        mix.inputs["Factor"].default_value = 0.25
        mix.inputs[6].default_value = (*[float(v) * 0.75 for v in rgb], 1)
        mix.inputs[7].default_value = (*[float(v) * 1.15 for v in rgb], 1)
        nt.links.new(nz.outputs["Fac"], mix.inputs["Factor"])
        nt.links.new(mix.outputs[2], b.inputs["Base Color"])
    return m


def quad(name, corners, mat, coll, thick=0.0):
    me = bpy.data.meshes.new(name)
    me.from_pydata([tuple(map(float, c)) for c in corners], [], [(0, 1, 2, 3)])
    me.materials.append(mat)
    ob = bpy.data.objects.new(name, me)
    coll.objects.link(ob)
    if thick:
        s = ob.modifiers.new("thick", "SOLIDIFY")
        s.thickness = thick
        s.offset = -1
    return ob


def build_room(room, cam_pos, Pw, keep, photo_px, px, py, coll):
    """Floor, walls and ceiling as big quads, coloured from the photo."""
    floor_pts = Pw[keep & (np.abs(Pw[:, 2]) < 0.03)]
    walls = room["walls"]
    ceiling = room["ceiling"] or 2.45
    xy = np.vstack([floor_pts[:, :2], cam_pos[None, :2]]) if len(floor_pts) else cam_pos[None, :2]
    made = {}
    if len(walls) >= 2:
        (n1, d1, _), (n2, d2, _) = walls[:2]
        A = np.array([n1[:2], n2[:2]])
        C = np.linalg.solve(A, -np.array([d1, d2]))  # the corner on the floor
        u1 = np.array([-n1[1], n1[0]])  # along wall 1
        u2 = np.array([-n2[1], n2[0]])
        if (cam_pos[:2] - C) @ u1 < 0:
            u1 = -u1
        if (cam_pos[:2] - C) @ u2 < 0:
            u2 = -u2
        allxy = np.vstack([xy, room["Pw"][keep, :2]])
        L1 = max(1.0, float(np.percentile((allxy - C) @ u1, 99.5))) + 1.2
        L2 = max(1.0, float(np.percentile((allxy - C) @ u2, 99.5))) + 1.2
        c0, c1, c2, c3 = C, C + L1 * u1, C + L1 * u1 + L2 * u2, C + L2 * u2
        F = [np.r_[c, 0] for c in (c0, c1, c2, c3)]
        made["corner"] = C.tolist()
        made["size"] = [round(L1, 2), round(L2, 2), round(ceiling, 2)]
        walls_xy = [(c0, c1, "wall_a"), (c0, c3, "wall_b"), (c1, c2, "wall_c_closing"), (c3, c2, "wall_d_closing")]
    elif len(walls) == 1:
        n1, d1, _ = walls[0]
        u = np.array([-n1[1], n1[0]])
        base = -d1 * n1[:2]
        s = (xy - base) @ u
        a, b = s.min() - 1.5, s.max() + 1.5
        depth = float(np.percentile((xy - base) @ n1[:2], 99.5)) + 1.5
        c0, c1 = base + a * u, base + b * u
        c2, c3 = c1 + depth * n1[:2], c0 + depth * n1[:2]
        F = [np.r_[c, 0] for c in (c0, c1, c2, c3)]
        made["size"] = [round(b - a, 2), round(depth, 2), round(ceiling, 2)]
        walls_xy = [(c0, c1, "wall_a")]
    else:
        lo, hi = xy.min(0) - 2, xy.max(0) + 2
        F = [np.array([lo[0], lo[1], 0]), np.array([hi[0], lo[1], 0]), np.array([hi[0], hi[1], 0]), np.array([lo[0], hi[1], 0])]
        walls_xy = []
    # colours from the photo
    wall_mask = keep & (Pw[:, 2] > 0.8) & (Pw[:, 2] < 2.2)
    wall_rgb = sample_colour(photo_px, px, py, wall_mask) * 1.1
    floor_rgb = sample_colour(photo_px, px, py, keep & (np.abs(Pw[:, 2]) < 0.03)) * 1.05
    wall_mat = material("room_wall", np.clip(wall_rgb, 0, 0.85), 0.9)
    floor_mat = material("room_carpet", np.clip(floor_rgb, 0, 0.8), 1.0, bump=0.35, scale=500)
    ceil_mat = material("room_ceiling", (0.82, 0.82, 0.8), 0.95, bump=0.05, scale=200)
    if np.cross(F[1] - F[0], F[2] - F[0])[2] < 0:  # counter-clockwise seen from above: the floor faces up
        F = F[::-1]
    fl = quad("floor", F, floor_mat, coll, 0.05)
    made["objects"] = [fl]
    for a, b, name in walls_xy:
        q = quad(name, [np.r_[a, 0], np.r_[b, 0], np.r_[b, ceiling], np.r_[a, ceiling]], wall_mat, coll, 0.1)
        # face the inside of the room
        nrm = np.cross(np.r_[b - a, 0], np.array([0, 0, 1.0]))
        mid = (a + b) / 2
        inside = np.mean([f[:2] for f in F], axis=0)
        if nrm[:2] @ (inside - mid) < 0:
            q.data.flip_normals()
        if "closing" in name:
            q.visible_camera = False  # closes the room for the light, never blocks a camera
        made["objects"].append(q)
    cq = quad("ceiling", [f + np.array([0, 0, ceiling]) for f in F[::-1]], ceil_mat, coll, 0.05)
    made["objects"].append(cq)
    made["ceiling_obj"] = cq
    made["wall_rgb"], made["floor_rgb"] = wall_rgb.tolist(), floor_rgb.tolist()
    return made


# ---------------------------------------------------------------- an open scene: the picture's own surface and sky

def image_material(name, img, lit=True, emit=0.0, extend=False):
    """A material painted with a picture through the mesh's UVs: lit (Principled, with a little of the picture's own
    light kept as emission so its shadows don't go black), or unlit (emission only, like a painted backdrop)."""
    m = bpy.data.materials.new(name)
    if not m.node_tree:  # Blender 6 drops use_nodes (always on)
        m.use_nodes = True
    nt = m.node_tree
    tex = nt.nodes.new("ShaderNodeTexImage")
    tex.image = img
    if extend:
        tex.extension = "EXTEND"
    b = nt.nodes["Principled BSDF"]
    if lit:
        nt.links.new(tex.outputs["Color"], b.inputs["Base Color"])
        b.inputs["Roughness"].default_value = 0.95
        if emit:
            nt.links.new(tex.outputs["Color"], b.inputs["Emission Color"])
            b.inputs["Emission Strength"].default_value = emit
        # the picture as it is, unlit, for the render from the photo's own camera (open_view links it in there)
        em = nt.nodes.new("ShaderNodeEmission")
        em.name = "photo_emission"
        nt.links.new(tex.outputs["Color"], em.inputs["Color"])
    else:
        em = nt.nodes.new("ShaderNodeEmission")
        nt.links.new(tex.outputs["Color"], em.inputs["Color"])
        nt.links.new(em.outputs["Emission"], nt.nodes["Material Output"].inputs["Surface"])
    return m


def dilate(m, r):
    """A boolean grid grown by r cells (a disc), without wrapping round its edges."""
    H_, W_ = m.shape
    out = m.copy()
    for dy in range(-r, r + 1):
        for dx in range(-r, r + 1):
            if dx * dx + dy * dy > r * r or (dx == 0 and dy == 0):
                continue
            src = m[max(0, -dy):H_ - max(0, dy), max(0, -dx):W_ - max(0, dx)]
            out[max(0, dy):H_ - max(0, -dy), max(0, dx):W_ - max(0, -dx)] |= src
    return out


def silhouettes(obs, R, t, cam, W, H, step):
    """For each placed object, seen from the photo's camera: the picture's cells (step px square) its surface covers,
    grown by a cell, how far along the view it reaches (nearest and farthest depth, in metres), and the cells it covers
    as they are."""
    gw, gh = (W + step - 1) // step, (H + step - 1) // step
    rng = np.random.default_rng(3)
    out = []
    for ob in obs:
        me = ob.data
        me.calc_loop_triangles()
        mw = np.array(ob.matrix_world)
        V = verts_of(ob) @ mw[:3, :3].T + mw[:3, 3]
        tri = np.empty(len(me.loop_triangles) * 3, np.int64)
        me.loop_triangles.foreach_get("vertices", tri)
        tri = tri.reshape(-1, 3)
        if not len(tri):
            continue
        A, B, C = V[tri[:, 0]], V[tri[:, 1]], V[tri[:, 2]]
        area = np.linalg.norm(np.cross(B - A, C - A), axis=1)
        if area.sum() <= 0:
            continue
        k = 60000
        pick = rng.choice(len(tri), k, p=area / area.sum())
        u, v = rng.random(k), rng.random(k)
        flip = u + v > 1
        u[flip], v[flip] = 1 - u[flip], 1 - v[flip]
        S = np.vstack([A[pick] + (B[pick] - A[pick]) * u[:, None] + (C[pick] - A[pick]) * v[:, None], V])
        Pc = (S - t) @ R
        Pc = Pc[Pc[:, 1] > 0.05]
        if not len(Pc):
            continue
        uv, dep = cam.project(Pc)
        grid = np.zeros((gh, gw), bool)
        xi, yi = (uv[:, 0] // step).astype(int), (uv[:, 1] // step).astype(int)
        ok = (xi >= 0) & (xi < gw) & (yi >= 0) & (yi < gh)
        grid[yi[ok], xi[ok]] = True
        out.append((ob.name, dilate(grid, 1), float(dep.min()), float(dep.max()), grid))
    return out


def subset(me, keep, name):
    """A copy of a mesh with only the faces keep marks (in the mesh's own face order)."""
    bm = bmesh.new()
    bm.from_mesh(me)
    bm.faces.ensure_lookup_table()
    bmesh.ops.delete(bm, geom=[f for f, k in zip(bm.faces, keep) if not k], context="FACES")
    out = bpy.data.meshes.new(name)
    bm.to_mesh(out)
    bm.free()
    return out


def thin_to(ob, most):
    """Collapses a mesh to at most `most` faces (UVs kept), without operators."""
    n = len(ob.data.polygons)
    if n > most:
        mod = ob.modifiers.new("thin", "DECIMATE")
        mod.ratio = most / n
        rp._apply_modifier(ob, mod)
    return len(ob.data.polygons)


def loose_above(me, mask, R, t, over, nz):
    """Which of the faces in mask belong to a piece of the mesh (faces joined through shared corners, among those in
    mask) that lies wholly above height `over` in the world (the mesh is in the camera's frame, placed by R, t) and
    doesn't face up on the whole (its faces' world normals' z, nz, by area under 0.35): a loose branch or patch of
    leaves, not a hill the cuts and the picture's own edges left apart from the near ground."""
    V = np.empty(len(me.vertices) * 3, np.float64)
    me.vertices.foreach_get("co", V)
    z = (V.reshape(-1, 3) @ R.T + t)[:, 2]
    n = len(me.polygons)
    start = np.empty(n, np.int64)
    me.polygons.foreach_get("loop_start", start)
    total = np.empty(n, np.int64)
    me.polygons.foreach_get("loop_total", total)
    lv = np.empty(len(me.loops), np.int64)
    me.loops.foreach_get("vertex_index", lv)
    poly = np.repeat(np.arange(n), total)
    loops = np.nonzero(mask[poly])[0]
    if not len(loops):
        return np.zeros(n, bool)
    p = poly[loops]
    a, b = lv[loops], lv[start[p] + (loops - start[p] + 1) % total[p]]
    lab = np.arange(len(z))
    while True:  # joined pieces: each corner's label hooked to the least among its edges, then pointers followed
        m = np.minimum(lab[a], lab[b])
        new = lab.copy()
        np.minimum.at(new, lab[a], m)
        np.minimum.at(new, lab[b], m)
        while True:
            nxt = new[new]
            if np.array_equal(nxt, new):
                break
            new = nxt
        if np.array_equal(new, lab):
            break
        lab = new
    lowest = np.full(len(z), np.inf)
    np.minimum.at(lowest, lab[lv[loops]], z[lv[loops]])
    area = np.empty(n, np.float64)
    me.polygons.foreach_get("area", area)
    piece = lab[lv[start]]
    size, up = np.zeros(len(z)), np.zeros(len(z))
    np.add.at(size, piece[mask], area[mask])
    np.add.at(up, piece[mask], area[mask] * nz[mask])
    return mask & (lowest[piece] > over) & (up[piece] < 0.35 * size[piece])


def build_open(dob, R, t, cam, W, H, img, placed, coll, depth_max):
    """The picture's own measured surface (MoGe's mesh of it), less the parts each 3D object now stands in for, painted
    with the picture: the near part as the ground ("terrain", lit, in scene.glb), the far part as the painted background
    ("backdrop", unlit). The cut follows each object's outline from the photo's camera and its depth, so the ground in
    front of an object and the background behind it stay."""
    me = dob.data
    n = len(me.polygons)
    C = np.empty(n * 3, np.float64)
    me.polygons.foreach_get("center", C)
    C = C.reshape(-1, 3)  # the depth mesh is in the camera's frame (its object carries R, t)
    uv, dep = cam.project(C)
    step = 4
    gw, gh = (W + step - 1) // step, (H + step - 1) // step
    xi = np.clip((uv[:, 0] // step).astype(int), 0, gw - 1)
    yi = np.clip((uv[:, 1] // step).astype(int), 0, gh - 1)
    keep = np.ones(n, bool)
    sil = silhouettes(placed, R, t, cam, W, H, step)
    cut, seen = {}, {}
    for name, grid, d0, d1, exact in sil:
        margin = max(0.3, 0.3 * (d1 - d0))
        at_depth = (dep >= d0 - margin) & (dep <= d1 + margin)
        hit = keep & grid[yi, xi] & at_depth
        cut[name] = int(hit.sum())
        keep &= ~hit
        # where the picture shows the object itself, for its colours: its outline as it is (not the cell round it) at
        # its depth, else (few of the picture's points there agree on the depth, as on a bare tree's thin branches)
        # its outline alone
        on = exact[yi, xi] & at_depth
        if on.sum() >= 40:
            seen[name] = (uv[on], "its outline at its depth")
        else:
            gy, gx = np.nonzero(exact)
            seen[name] = (np.c_[gx * step + step / 2, gy * step + step / 2], "its outline")
    # never past what the picture measured: one misplaced object mustn't stretch the ground to the ends of the earth
    reach = min(max([s[3] for s in sil], default=0.0), 1.5 * depth_max + 20)
    far = max(30.0, 1.6 * reach, float(np.percentile(dep[keep], 60)) if keep.any() else 30.0)
    # What hangs over the camera (a forest's canopy, branches, an overhang) faces down at it: background too, shown
    # only from the photo's camera. In the ground it floated in pieces over the scene from the second camera (FX4's
    # night forest, Dec 5). Faces turn as the mesh's winding says, so the ground at the picture's bottom decides which
    # way is up.
    N = np.empty(n * 3, np.float64)
    me.polygons.foreach_get("normal", N)
    Nz = (N.reshape(-1, 3) @ R.T)[:, 2]
    bottom = uv[:, 1] > 0.85 * H
    if bottom.sum() > 20 and np.median(Nz[bottom]) < 0:
        Nz = -Nz
    overhead = ((C @ R.T + t)[:, 2] > t[2] + 0.5) & (Nz < -0.3)
    # and what that and the cuts leave loose up there (a branch, a patch of leaves: a piece of the ground's mesh lying
    # wholly above the camera) floats the same: background too (FX4's forest again, with 0.2.4)
    overhead |= loose_above(me, keep & (dep <= far) & ~overhead, R, t, t[2] + 0.3, Nz)
    made = {}
    for name, mask, most in (("terrain", keep & (dep <= far) & ~overhead, 60000),
                             ("backdrop", keep & ((dep > far) | overhead), 40000)):
        if mask.sum() < 50:
            continue
        ob = bpy.data.objects.new(name, subset(me, mask, name))
        coll.objects.link(ob)
        ob.matrix_world = dob.matrix_world.copy()
        thin_to(ob, most)
        if name == "terrain":
            ob.data.materials.append(image_material("ground_from_picture", img, lit=True))
        else:
            ob.data.materials.append(image_material("background_from_picture", img, lit=False))
            ob.visible_shadow = False
        made[name] = ob
    say("open: the picture's surface split into ground (to %.0f m) and background (%d faces overhead among it); cut "
        "out for the objects: %s" % (far, int((keep & overhead & (dep <= far)).sum()),
                                     ", ".join("%s %d faces" % kv for kv in cut.items()) or "none"))
    return made, far, cut, seen


def sky_picture(photo_px, P, px, py, W, H):
    """The picture's sky with everything that isn't sky painted over: what MoGe left without a point is sky (or too far
    to measure, like hazy mountains, which stay), and the rest takes its row's sky colour (each row's sky pixels
    averaged, carried to rows with none and smoothed down the picture), so nothing streaks. Rows top-down, sRGB values
    as the photo holds them. Returns the picture, the sky's median colour, its share of the picture and the row colours."""
    solid = np.zeros((H, W), bool)
    xi = np.clip(px.astype(int), 0, W - 1)
    yi = np.clip(py.astype(int), 0, H - 1)
    solid[yi, xi] = True
    sky = ~dilate(solid, 2)
    pic = photo_px[::-1, :, :3].copy()  # Blender's rows are bottom-up
    share = float(sky.mean())
    cnt = sky.sum(1)
    has = cnt >= max(3, int(0.02 * W))
    if has.any():
        mean = np.median(pic[sky], axis=0)
        rowmean = (pic * sky[:, :, None]).sum(1) / np.maximum(cnt, 1)[:, None]
        idx = np.maximum.accumulate(np.where(has, np.arange(H), -1))  # the last row with sky at or above
        idx = np.where(idx < 0, int(np.argmax(has)), idx)  # above the first one: the first one
        rowmean = rowmean[idx]
        k = max(1, H // 24)  # smoothed down the picture
        pad = np.concatenate([np.repeat(rowmean[:1], k, 0), rowmean, np.repeat(rowmean[-1:], k, 0)])
        rowmean = np.cumsum(pad, 0)
        rowmean = (rowmean[2 * k:] - rowmean[:-2 * k]) / (2 * k)
        rowmean = np.concatenate([rowmean, rowmean[-1:].repeat(H - len(rowmean), 0)])[:H]
    else:
        mean = np.median(pic[: max(1, H // 8)].reshape(-1, 3), axis=0)
        rowmean = np.repeat(mean[None, :], H, 0)
    out = np.where(sky[:, :, None], pic, rowmean[:, None, :])
    return out, mean, share, rowmean


def sky_dome(R, t, cam, W, H, pic, rowmean, radius, coll):
    """A dome round the camera showing the sky picture as the photo's camera saw it. Past the picture's frame it fades
    (over 6% of its width) into the sky's own colours by height: each direction takes the colour of the row where
    straight ahead at that height would be (no edge pixels stretched into stripes)."""
    img = bpy.data.images.new("sky_from_picture", W, H, alpha=False)
    rgba = np.ones((H, W, 4), np.float32)
    rgba[:, :, :3] = pic[::-1]
    img.pixels.foreach_set(rgba.ravel())
    try:
        img.pack()  # a made picture is kept in the .blend as a PNG
    except RuntimeError:
        pass  # pack_all at the end tries again
    bm = bmesh.new()
    bmesh.ops.create_uvsphere(bm, u_segments=96, v_segments=48, radius=radius)
    me = bpy.data.meshes.new("sky")
    bm.to_mesh(me)
    bm.free()
    V = verts_of_mesh(me)
    Pc = V @ R  # the dome sits on the camera: (world - t) is its own coordinates
    y = np.maximum(Pc[:, 1], 1e-3)
    pxv = W / 2 + cam.f * Pc[:, 0] / y
    pyv = H / 2 - cam.f * Pc[:, 2] / y
    u = np.clip(pxv / W, 0.0005, 0.9995)
    v = np.clip(1 - pyv / H, 0.0005, 0.9995)
    uvl = me.uv_layers.new(name="UVMap")
    vi = np.empty(len(me.loops), np.int64)
    me.loops.foreach_get("vertex_index", vi)
    uvl.data.foreach_set("uv", np.stack([u[vi], v[vi]], 1).ravel())
    # how far inside the picture's frame each point is (0 outside, 1 a fade's width in)
    edge = np.minimum.reduce([pxv, W - pxv, pyv, H - pyv]) / max(1.0, 0.06 * W)
    inside = np.where(Pc[:, 1] > 1e-3, np.clip(edge, 0, 1), 0.0)
    # the sky's colour at each point's height, from the row straight ahead at that height
    up = V[:, 2] / np.maximum(np.linalg.norm(V, axis=1), 1e-9)
    fwd = R[:, 1].copy()
    fwd[2] = 0
    fwd /= max(1e-9, np.linalg.norm(fwd))
    ahead = np.sqrt(np.clip(1 - up * up, 0, 1))[:, None] * fwd[None, :] + up[:, None] * np.array([0, 0, 1.0])[None, :]
    c = ahead @ R  # in the camera's frame
    row = np.clip(np.where(c[:, 1] > 0.02, H / 2 - cam.f * c[:, 2] / np.maximum(c[:, 1], 0.02),
                           np.where(c[:, 2] > 0, 0, H - 1)), 0, H - 1).astype(int)
    col = srgb_to_linear(rowmean[row])
    ca = me.color_attributes.new("sky_col", "FLOAT_COLOR", "POINT")
    ca.data.foreach_set("color", np.c_[col, np.ones(len(col))].astype(np.float32).ravel())
    ia = me.attributes.new("inside", "FLOAT", "POINT")
    ia.data.foreach_set("value", inside.astype(np.float32))
    m = bpy.data.materials.new("sky_from_picture")
    if not m.node_tree:  # Blender 6 drops use_nodes (always on)
        m.use_nodes = True
    nt = m.node_tree
    tex = nt.nodes.new("ShaderNodeTexImage")
    tex.name = "sky_tex"
    tex.image = img
    tex.extension = "EXTEND"
    a_col = nt.nodes.new("ShaderNodeAttribute")
    a_col.attribute_name = "sky_col"
    a_in = nt.nodes.new("ShaderNodeAttribute")
    a_in.attribute_name = "inside"
    mix = nt.nodes.new("ShaderNodeMix")
    mix.name = "sky_mix"
    mix.data_type = "RGBA"
    nt.links.new(a_in.outputs["Fac"], mix.inputs["Factor"])
    nt.links.new(a_col.outputs["Color"], mix.inputs[6])
    nt.links.new(tex.outputs["Color"], mix.inputs[7])
    em = nt.nodes.new("ShaderNodeEmission")
    em.name = "sky_emission"
    nt.links.new(mix.outputs[2], em.inputs["Color"])
    nt.links.new(em.outputs["Emission"], nt.nodes["Material Output"].inputs["Surface"])
    me.materials.append(m)
    ob = bpy.data.objects.new("sky", me)
    coll.objects.link(ob)
    ob.location = Vector(t)
    ob.visible_shadow = False
    return ob


def ground_colour(photo_px, px, py, mask):
    """The ground's own colour (linear RGB) for the base disc: the median of the picture's pixels of it. Up to 0.2.3 the
    mean of its brighter pixels (the 60th to 90th percentile of lightness), for a moonlit snow field whose median came
    out a dark navy under the old dim light; with the light giving the picture's colours back (open_lights) that made a
    night forest's floor the pale grey of its moonlit path (FX4, Dec 5), and the snow field's median is its snow."""
    H, W = photo_px.shape[:2]
    xi = np.clip(px[mask].astype(int), 0, W - 1)
    yi = np.clip(py[mask].astype(int), 0, H - 1)
    if len(xi) < 20:
        return np.array([0.5, 0.5, 0.5])
    return srgb_to_linear(np.median(photo_px[H - 1 - yi, xi, :3], axis=0))


def base_ground(centre, radius, z, rgb, coll):
    """A wide disc of ground in the ground's colour from the picture, just under the picture's own surface, so the
    scene stands on something past the stretch of ground the photo saw (seen from above or from the side)."""
    bm = bmesh.new()
    bmesh.ops.create_circle(bm, cap_ends=True, segments=64, radius=radius)
    me = bpy.data.meshes.new("ground_base")
    bm.to_mesh(me)
    bm.free()
    # lit like the picture's own ground (open_lights scales the light to give back the picture's colours)
    me.materials.append(material("ground_base", np.clip(rgb, 0, 0.85), 0.95))
    ob = bpy.data.objects.new("ground_base", me)
    coll.objects.link(ob)
    ob.location = Vector((float(centre[0]), float(centre[1]), float(z)))
    return ob


def verts_of_mesh(me):
    co = np.empty(len(me.vertices) * 3, np.float64)
    me.vertices.foreach_get("co", co)
    return co.reshape(-1, 3)


def open_view(made, photo, photo_view):
    """What a render of an open scene shows. From the photo's camera (True): the dome and the picture's own surface
    show the picture itself, unlit, so everything but the 3D objects is the photo, and every gap between the picture's
    surface and the objects is filled with its own pixels (lit, the ground beside the dome drew pale rims round the
    objects), and the base disc is away (it hid the dome's lower half and drew a hard horizon across a forest, FX4, Dec
    5). From the second camera (False): the ground lit, the dome shows only the sky and its gradient, the far painted
    background is away (it only looks right from where the picture was taken, and floated in patches) and the disc
    stands under everything. None: everything shown, lit, the dome with its sky (as the .blend and the GLB keep it)."""
    if made.get("terrain") is not None:
        nt = made["terrain"].data.materials[0].node_tree
        out = nt.nodes["Material Output"].inputs["Surface"]
        for link in list(out.links):
            nt.links.remove(link)
        shader = nt.nodes["photo_emission"] if photo_view else nt.nodes["Principled BSDF"]
        nt.links.new(shader.outputs[0], out)
    sky = made.get("sky")
    if sky is not None:
        nt = sky.data.materials[0].node_tree
        tex, mix, em = nt.nodes["sky_tex"], nt.nodes["sky_mix"], nt.nodes["sky_emission"]
        if photo_view and tex.get("sky_img") is None:
            tex["sky_img"] = tex.image.name
        for link in list(em.inputs["Color"].links):
            nt.links.remove(link)
        if photo_view:
            tex.image = photo
            nt.links.new(tex.outputs["Color"], em.inputs["Color"])
        else:
            if tex.get("sky_img"):
                tex.image = bpy.data.images[tex["sky_img"]]
            nt.links.new(mix.outputs[2], em.inputs["Color"])
    if made.get("ground_base") is not None:
        made["ground_base"].hide_render = bool(photo_view)
    if made.get("backdrop") is not None:
        made["backdrop"].hide_render = photo_view is False


def open_lights(setting, R, centre, sky_rgb, coll):
    """A sun (or moon) from where the vision model says the light comes from, and the sky's colour as the world's
    light; night, dusk and overcast change their colour and the share of each. The ground and the objects carry the
    picture's own colours (a night is in them already), so both are then scaled to give those colours back: a surface
    half turned to the sun gets about its own colour, one in shade about half or less. Before, a moonlit castle lit by
    the night's own dim light came out black where the photo shows it grey-blue in the mist."""
    words = " ".join(str(setting.get(k, "")) for k in ("light", "time_of_day", "sky")).lower()
    night = any(w in words for w in ("night", "moon", "midnight", "starlit"))
    dusk = not night and any(w in words for w in ("sunset", "sunrise", "dusk", "dawn", "golden", "evening"))
    dull = any(w in words for w in ("overcast", "cloud", "fog", "mist", "haze", "storm", "grey", "gray"))
    fwd, right = R[:, 1].copy(), R[:, 0].copy()
    fwd[2] = right[2] = 0
    fwd /= max(1e-6, np.linalg.norm(fwd))
    right /= max(1e-6, np.linalg.norm(right))
    side = -1.0 if "left" in words else 1.0 if "right" in words else -0.6
    toward = -0.9 if any(w in words for w in ("behind", "backlit", "back light", "backlight")) else 0.7
    flat = side * right + toward * -fwd  # from the camera's side unless the light is behind the scene
    flat /= max(1e-6, np.linalg.norm(flat))
    elev = math.radians(12 if dusk else 35 if night else 42)
    to_light = np.r_[flat[:2] * math.cos(elev), math.sin(elev)]
    if night:
        colour, energy, world = (0.62, 0.72, 1.0), 1.2, 0.8
    elif dusk:
        colour, energy, world = (1.0, 0.68, 0.42), 3.0, 0.8
    else:
        colour, energy, world = (1.0, 0.95, 0.88), 4.0, 1.0
    if dull:
        energy *= 0.45
        world *= 1.3
    # the light's share from the sky and from the sun (or moon), then both white and scaled to give the picture's
    # colours back (its tint is in the textures already: a blue moonlight on them made everything a saturated blue)
    lum = np.array([0.2126, 0.7152, 0.0722])
    from_sky = world * float(np.asarray(sky_rgb, float)[:3] @ lum)
    from_sun = energy * float(np.asarray(colour) @ lum)
    gain = float(np.clip(1.0 / max(from_sky + from_sun * 0.5 / math.pi, 1e-4), 0.25, 12.0))
    energy, world = from_sun * gain, from_sky * gain
    add_light("sun", "SUN", centre + 50 * to_light, centre, energy, 1.0, (1.0, 1.0, 1.0), coll)
    w = bpy.data.worlds.new("scene3d_world")
    if not w.node_tree:  # Blender 6 drops use_nodes (always on)
        w.use_nodes = True
    w.node_tree.nodes["Background"].inputs[0].default_value = (1.0, 1.0, 1.0, 1)
    w.node_tree.nodes["Background"].inputs[1].default_value = world
    bpy.context.scene.world = w
    return {"night": night, "dusk": dusk, "overcast": dull, "sun_energy": round(energy, 2), "world": round(world, 2),
            "scaled_by": round(gain, 2)}


# ---------------------------------------------------------------- objects

def top_surface(ob):
    """Height of the object's main upward-facing surface (a desk top, a cabinet top), in world z."""
    me = ob.data
    me.calc_loop_triangles()
    mw = np.array(ob.matrix_world)
    V = verts_of(ob) @ mw[:3, :3].T + mw[:3, 3]
    tri = np.empty(len(me.loop_triangles) * 3, np.int64)
    me.loop_triangles.foreach_get("vertices", tri)
    T = V[tri.reshape(-1, 3)]
    nrm = np.cross(T[:, 1] - T[:, 0], T[:, 2] - T[:, 0])
    area = np.linalg.norm(nrm, axis=1)
    up = np.where(area > 0, nrm[:, 2] / np.maximum(area, 1e-12), 0)
    zc = T[:, :, 2].mean(1)
    z0, z1 = V[:, 2].min(), V[:, 2].max()
    sel = (up > 0.9) & (zc > z0 + 0.25 * (z1 - z0))
    if not sel.any():
        return float(z1)
    bins = np.arange(z0, z1 + 0.02, 0.02)
    h, e = np.histogram(zc[sel], bins=bins, weights=area[sel])
    i = int(np.argmax(h))
    return float((e[i] + e[i + 1]) / 2)


def support_from_depth(box, px, py, Pw):
    """Height of what an object stands on, from the photo: the low points along the bottom of its box."""
    h = box[3] - box[1]
    m = (px >= box[0]) & (px <= box[2]) & (py >= box[3] - 0.12 * h) & (py <= box[3] + 0.02 * h)
    return float(np.percentile(Pw[m, 2], 20)) if m.sum() > 20 else 0.0


def up_from_geometry(ob, guess):
    """The object's own up, in its frame: the area-weighted normal of its upward-facing faces near guess
    (a desk top, a seat, a cabinet top). Returns (direction, share of the surface that agrees)."""
    me = ob.data
    me.calc_loop_triangles()
    V = verts_of(ob)
    tri = np.empty(len(me.loop_triangles) * 3, np.int64)
    me.loop_triangles.foreach_get("vertices", tri)
    T = V[tri.reshape(-1, 3)]
    n = np.cross(T[:, 1] - T[:, 0], T[:, 2] - T[:, 0])
    a = np.linalg.norm(n, axis=1)
    n = n / np.maximum(a, 1e-12)[:, None]
    d, share = guess / np.linalg.norm(guess), 0.0
    for lim in (30, 20, 12, 12):
        sel = n @ d > math.cos(math.radians(lim))
        if not sel.any():
            return guess, 0.0
        m = (n[sel] * a[sel][:, None]).sum(0)
        d = m / np.linalg.norm(m)
        share = float(a[sel].sum() / a.sum())
    return d, share


def raised_on(o, objs, px, py, Pw, H):
    """An object the vision model put on the floor whose foot is inside a bigger object's box and clearly above
    the floor in the depth stands on that object (a printer on a drawer unit)."""
    x1, y1, x2, y2 = o["box_px"]
    cx, area = (x1 + x2) / 2, (x2 - x1) * (y2 - y1)
    under = [q for q in objs if q is not o and q["box_px"][0] <= cx <= q["box_px"][2]
             and q["box_px"][1] <= y2 <= q["box_px"][3] - 0.03 * H
             and (q["box_px"][2] - q["box_px"][0]) * (q["box_px"][3] - q["box_px"][1]) > area]
    if not under or support_from_depth(o["box_px"], px, py, Pw) < 0.25:
        return None
    return max(under, key=lambda q: (q["box_px"][2] - q["box_px"][0]) * (q["box_px"][3] - q["box_px"][1]))["id"]


def pose_object(ob, box, cam, room):
    """Pixal3D poses each object for its own picture, seen from -Y looking +Y, tilt included (a photo taken
    from above gives a model leaning toward the camera). Turning it from straight ahead to the ray through its
    box, then by the camera's tilt, stands it up in the room. A last small turn levels it by its own flat tops."""
    cx, cy = (box[0] + box[2]) / 2, (box[1] + box[3]) / 2
    r = cam.ray(cx, cy)
    yaw = -math.atan2(r[0], r[1])
    pitch = math.atan2(r[2], math.hypot(r[0], r[1]))
    Rcam = np.array(Matrix.Rotation(yaw, 3, "Z") @ Matrix.Rotation(pitch, 3, "X"))
    Rw = room["R"] @ Rcam
    guess = Rw.T @ np.array([0, 0, 1.0])  # where world up should be in the object's own frame
    up, share = up_from_geometry(ob, guess)
    if share < 0.03 or math.degrees(math.acos(min(1.0, float(up @ guess)))) > 15:
        up = guess  # too few flat tops to trust: keep the camera's pose
    upw = Vector(Rw @ up)
    level = np.array(upw.rotation_difference(Vector((0, 0, 1))).to_matrix())
    return level @ Rw, math.degrees(upw.angle(Vector((0, 0, 1))))


def depth_in_box(box, px, py, P):
    """The depth (metres ahead of the camera) MoGe measured for the points the picture shows inside a box: their
    median and their 98th percentile. (None, None) with too few points to say."""
    m = (px >= box[0]) & (px <= box[2]) & (py >= box[1]) & (py <= box[3]) & (P[:, 1] > 0.05)
    if m.sum() < 20:
        return None, None
    d = P[m, 1]
    return float(np.median(d)), float(np.percentile(d, 98))


def nearest_ahead(V, Rf, s, loc, room):
    """How far ahead of the camera the nearest point of an object placed with scale s at loc is (its world points are
    s * (V @ Rf.T) + loc, as fit_object places them)."""
    Pw = s * (V @ Rf.T) + loc
    return float(((Pw - room["t"]) @ room["R"])[:, 1].min())


def stand_on_depth(V, Rf, o, prior_s, px, py, room):
    """Last resort for an object no fit puts near its depth: at the vision model's size, its middle stood on the
    picture's measured ground under the bottom middle of its box (the points of the box's lowest fifth)."""
    x1, y1, x2, y2 = o["box_px"]
    h = y2 - y1
    m = (px >= x1) & (px <= x2) & (py >= y2 - 0.2 * h) & (py <= y2)
    Pw = room["Pw"][m] if m.sum() >= 5 else room["Pw"][(px >= x1) & (px <= x2) & (py >= y1) & (py <= y2)]
    foot = np.median(Pw, axis=0) if len(Pw) else room["t"] + np.array([0, 3.0, -room["t"][2]])
    ground = float(np.percentile(Pw[:, 2], 20)) if len(Pw) else 0.0
    Vr = prior_s * (V @ Rf.T)
    mid = (Vr.max(0) + Vr.min(0)) / 2
    return prior_s, np.array([foot[0] - mid[0], foot[1] - mid[1], ground - Vr[:, 2].min()])


def linear_to_srgb(c):
    c = np.clip(np.asarray(c, float), 0, 1)
    return np.where(c <= 0.0031308, c * 12.92, 1.055 * c ** (1 / 2.4) - 0.055)


def base_colour_image(ob):
    """The image an object's material takes its base colour from (the first image upstream of Principled's Base
    Color), or None."""
    for slot in ob.material_slots:
        nt = slot.material.node_tree if slot.material else None
        bsdf = nt.nodes.get("Principled BSDF") if nt else None
        todo = [link.from_node for link in bsdf.inputs["Base Color"].links] if bsdf else []
        seen = set()
        while todo:
            n = todo.pop()
            if n.name in seen:
                continue
            seen.add(n.name)
            if n.type == "TEX_IMAGE" and n.image is not None and n.image.size[0]:
                return n.image
            for inp in n.inputs:
                todo += [link.from_node for link in inp.links]
    return None


_XYZ = np.array([[0.4124564, 0.3575761, 0.1804375], [0.2126729, 0.7151522, 0.0721750],
                 [0.0193339, 0.1191920, 0.9503041]])  # linear sRGB -> CIE XYZ (D65)
_WHITE = np.array([0.95047, 1.0, 1.08883])


def linear_to_lab(c):
    xyz = (np.asarray(c, float) @ _XYZ.T) / _WHITE
    d = 6 / 29
    f = np.where(xyz > d ** 3, np.cbrt(np.maximum(xyz, 0)), xyz / (3 * d * d) + 4 / 29)
    return np.stack([116 * f[..., 1] - 16, 500 * (f[..., 0] - f[..., 1]), 200 * (f[..., 1] - f[..., 2])], -1)


def lab_to_linear(lab):
    fy = (lab[..., 0] + 16) / 116
    f = np.stack([fy + lab[..., 1] / 500, fy, fy - lab[..., 2] / 200], -1)
    d = 6 / 29
    xyz = np.where(f > d, f ** 3, 3 * d * d * (f - 4 / 29)) * _WHITE
    return xyz @ np.linalg.inv(_XYZ).T


def middle_and_spread(lab):
    """Each Lab channel's median and half the distance between its 16th and 84th percentiles (one standard deviation
    for a bell curve, without the outliers' pull), with a floor so a flat channel doesn't divide by nothing."""
    lo, mid, hi = np.percentile(lab, [16, 50, 84], axis=0)
    return mid, np.maximum((hi - lo) / 2, [2.0, 1.5, 1.5])


def match_to_picture(ob, pts, how, photo_px):
    """Outdoors: an object's texture graded toward the colours the picture shows of it, since FLUX.2 klein's clean-up
    drifts (a night forest's rock came back bright moss green, FX4, Dec 5), and the picture's light and air are in the
    ground and the sky round it. The picture's colours: its pixels where it shows the object (pts, from build_open:
    its outline at its depth, so not the snow beside it or the sky behind). The texture's: points spread over the
    surface by area, read at their UVs. In CIE Lab each channel's middle is moved to the picture's and its spread scaled
    toward the picture's (lightness by 0.7 to 1.25 times, the two colour axes by 0.2 to 1 times), and a colour farther
    from the middle than the picture's own colours of it go is drawn in (moss on a snowy rock fades). A gain per
    channel from the means over each object's box, tried first, took in the snow round each thing and brightened them
    all to its limit. Returns what it did, or None when there's too little to go on."""
    img = base_colour_image(ob)
    me = ob.data
    if pts is None or len(pts) < 20 or img is None or not me.uv_layers.active:
        return None
    H, W = photo_px.shape[:2]
    xi = np.clip(pts[:, 0].astype(int), 0, W - 1)
    yi = np.clip(pts[:, 1].astype(int), 0, H - 1)
    target = linear_to_lab(srgb_to_linear(photo_px[H - 1 - yi, xi, :3]))
    mt, st = middle_and_spread(target)
    me.calc_loop_triangles()
    nt = len(me.loop_triangles)
    if not nt:
        return None
    tl = np.empty(nt * 3, np.int64)
    me.loop_triangles.foreach_get("loops", tl)
    tv = np.empty(nt * 3, np.int64)
    me.loop_triangles.foreach_get("vertices", tv)
    uvl = np.empty(len(me.loops) * 2, np.float64)
    me.uv_layers.active.data.foreach_get("uv", uvl)
    UV = uvl.reshape(-1, 2)[tl].reshape(-1, 3, 2)
    T = verts_of_mesh(me)[tv].reshape(-1, 3, 3)
    area = np.linalg.norm(np.cross(T[:, 1] - T[:, 0], T[:, 2] - T[:, 0]), axis=1)
    if area.sum() <= 0:
        return None
    rng = np.random.default_rng(5)
    k = 40000
    pick = rng.choice(nt, k, p=area / area.sum())
    u, v = rng.random(k), rng.random(k)
    flip = u + v > 1
    u[flip], v[flip] = 1 - u[flip], 1 - v[flip]
    at = UV[pick, 0] + (UV[pick, 1] - UV[pick, 0]) * u[:, None] + (UV[pick, 2] - UV[pick, 0]) * v[:, None]
    w, h = img.size
    pix = np.empty(w * h * 4, np.float32)
    img.pixels.foreach_get(pix)
    pix = pix.reshape(h, w, 4)
    tx = np.clip((at[:, 0] % 1.0) * w, 0, w - 1).astype(int)
    ty = np.clip((at[:, 1] % 1.0) * h, 0, h - 1).astype(int)
    lin = img.colorspace_settings.name.lower() in ("linear", "linear rec.709", "non-color", "linear srgb")
    texel = pix[ty, tx, :3] if lin else srgb_to_linear(pix[ty, tx, :3])
    ms, ss = middle_and_spread(linear_to_lab(texel))
    scale = np.clip(st / ss, [0.7, 0.2, 0.2], [1.25, 1.0, 1.0])
    # how far from its middle colour the picture's own colours of it go (95th percentile): a texel's colour past that
    # is drawn in, softly, so a colour the picture doesn't show there (moss on a snowy rock) fades rather than shifts
    reach = float(np.percentile(np.linalg.norm(target[:, 1:] - mt[1:], axis=1), 95)) + 2.0
    for r0 in range(0, h, 256):  # a band at a time: a 4K texture in Lab at once would take gigabytes
        band = pix[r0:r0 + 256, :, :3]
        rgb = band if lin else srgb_to_linear(band)
        lab = (linear_to_lab(rgb) - ms) * scale + mt
        off = lab[..., 1:] - mt[1:]
        d = np.linalg.norm(off, axis=-1, keepdims=True)
        lab[..., 1:] = mt[1:] + off * np.where(d > reach, (reach + (d - reach) * 0.25) / np.maximum(d, 1e-6), 1.0)
        lab[..., 0] = np.clip(lab[..., 0], 0, 100)
        rgb = np.clip(lab_to_linear(lab), 0, 1)
        pix[r0:r0 + 256, :, :3] = rgb if lin else linear_to_srgb(rgb)
    img.pixels.foreach_set(pix.ravel())
    img.update()
    try:
        img.pack()
    except RuntimeError:
        pass
    return {"from": how, "points": int(len(pts)), "lightness": [round(float(ms[0]), 1), round(float(mt[0]), 1)],
            "colour": [[round(float(ms[1]), 1), round(float(ms[2]), 1)], [round(float(mt[1]), 1), round(float(mt[2]), 1)]],
            "spread": [round(float(x), 2) for x in scale]}


def fit_object(V, Rf, box, cam, room, support_z, prior_s, W, H, walls, depth_hint=None):
    """Scale s and floor position (x, y) so the object, standing at support_z, covers its box in the photo.
    depth_hint (metres ahead of the camera, from MoGe's points in the box) holds the object's near side to that
    depth, for a box whose only edges inside the picture can be matched from any distance."""
    Vr = V @ Rf.T
    zmin = Vr[:, 2].min()
    R, t = room["R"], room["t"]
    edge = [box[0] > 3, box[1] > 3, box[2] < W - 3, box[3] < H - 3]  # edges cut by the photo border don't count
    tgt = np.array(box, float)
    prior_w = 0.0003 if sum(edge) >= 3 else 0.004  # cut off by the photo's border: lean on the vision model's size

    def place(p):
        s = math.exp(p[0])
        return s * Vr + np.array([p[1], p[2], support_z - s * zmin])

    def cost(p):
        Pw = place(p)
        Pc = (Pw - t) @ R
        if Pc[:, 1].min() < 0.1:
            return 1e6
        uv, _ = cam.project(Pc)
        pb = np.array([uv[:, 0].min(), uv[:, 1].min(), uv[:, 0].max(), uv[:, 1].max()])
        e = ((pb - tgt) / H)[edge]
        c = float(e @ e) + prior_w * (p[0] - math.log(prior_s)) ** 2
        if depth_hint:  # a doubling of the distance costs as much as about 60 px off the box
            c += 0.02 * math.log(max(1e-3, float(Pc[:, 1].min())) / depth_hint) ** 2
        for wn, wd, _ in walls:  # not through the walls
            pen = np.minimum(Pw[:, :2] @ wn[:2] + wd, 0).min()
            c += 4.0 * pen * pen
        return c

    # start: stood where the ray through the bottom middle of the box meets the support height (or, with a depth hint,
    # where it reaches that depth)
    r = cam.ray((box[0] + box[2]) / 2, box[3])
    rw = room["R"] @ r
    k = (support_z - room["t"][2]) / rw[2] if rw[2] < -1e-3 else 3.0
    if depth_hint:
        k = depth_hint / max(1e-3, r[1])
    foot = room["t"] + k * rw
    s0 = prior_s
    ext = (Vr.max(0) - Vr.min(0)) * s0
    hd = np.array([rw[0], rw[1]]) / max(1e-6, math.hypot(rw[0], rw[1]))
    start = foot[:2] + hd * 0.5 * ext[1] - s0 * (Vr[:, :2].max(0) + Vr[:, :2].min(0)) / 2
    best = None
    for ds in (0.0, -0.4, 0.4):
        p, c = nelder_mead(cost, [math.log(s0) + ds, start[0], start[1]], [0.15, 0.15, 0.15])
        if best is None or c < best[1]:
            best = (p, c)
    p, c = best
    s = math.exp(p[0])
    loc = np.array([p[1], p[2], support_z - s * zmin])
    Pc = (place(p) - t) @ R
    uv, _ = cam.project(Pc)
    pb = [uv[:, 0].min(), uv[:, 1].min(), uv[:, 0].max(), uv[:, 1].max()]
    err = float(np.mean(np.abs(np.array(pb) - tgt)[edge])) if any(edge) else 0.0
    return s, loc, err, pb


# ---------------------------------------------------------------- lights, cameras, render

def eevee(sc, samples):
    sc.render.engine = "BLENDER_EEVEE"
    ee = sc.eevee
    for k, v in (("taa_render_samples", samples), ("use_raytracing", True), ("use_shadows", True),
                 ("shadow_ray_count", 2), ("shadow_step_count", 8), ("use_fast_gi", True),
                 ("fast_gi_method", "GLOBAL_ILLUMINATION"), ("use_gtao", True), ("gtao_distance", 0.6)):
        try:
            setattr(ee, k, v)
        except (AttributeError, TypeError, ValueError):
            pass
    try:
        ee.ray_tracing_options.resolution_scale = "1"
    except Exception:
        pass
    # Khronos PBR Neutral keeps base colours as they are (AgX greys and cools them); AgX where it's missing
    for vt, look in (("Khronos PBR Neutral", "None"), ("AgX", "AgX - Medium High Contrast")):
        try:
            sc.view_settings.view_transform = vt
            sc.view_settings.look = look
            break
        except TypeError:
            continue


def add_light(name, kind, loc, aim, energy, size=1.0, colour=(1, 1, 1), coll=None):
    L = bpy.data.lights.new(name, kind)
    L.energy = energy
    L.color = colour
    if kind == "AREA":
        L.shape = "RECTANGLE"
        L.size, L.size_y = size, size * 0.7
    ob = bpy.data.objects.new(name, L)
    (coll or bpy.context.scene.collection).objects.link(ob)
    ob.location = Vector(loc)
    d = Vector(aim) - Vector(loc)
    ob.rotation_euler = d.to_track_quat("-Z", "Y").to_euler()
    return ob


def main():
    a = args()
    run = a["run"]
    t_start = time.time()
    with open(os.path.join(run, "look.json")) as f:
        look = json.load(f)
    with open(os.path.join(run, "camera.json")) as f:
        camj = json.load(f)
    W, H = camj["width"], camj["height"]
    bpy.ops.wm.read_factory_settings(use_empty=True)
    sc = bpy.context.scene
    ref = collection("photo_reference")
    roomc = collection("room")
    objc = collection("objects")
    lightc = collection("lights")

    # the photo, for colours
    photo = bpy.data.images.load(look["photo"])
    px_all = np.empty(photo.size[0] * photo.size[1] * 4, np.float32)
    photo.pixels.foreach_get(px_all)
    photo_px = px_all.reshape(photo.size[1], photo.size[0], 4)

    # 1-2: depth -> camera, floor or ground, walls
    dob, P, px, py, f = load_depth(run, W, H, camj.get("fov_x_deg"))
    cam = Camera(W, H, f)
    boxes = [o["box_px"] for o in look["objects"]]
    setting = look.get("setting") or {}
    indoors = bool(setting.get("indoors", True))  # a plan from before 0.2.0 was always a room
    room = find_room(P, px, py, W, H, boxes) if indoors else None
    mode = "room" if room else "open"
    note = ""
    if indoors and not room:
        say("room: no floor found; building it as an open scene")
        note = "No floor could be found in the picture, so it was built like an outdoor scene, on the picture's own surface."
    if not room:
        room = find_ground(P, px, py, W, H, boxes)
    R, t = room["R"], room["t"]
    dob.matrix_world = Matrix(np.r_[np.c_[R, t], [[0, 0, 0, 1]]].tolist())
    move_to(dob, ref)
    ref.hide_render = True
    bpy.context.view_layer.layer_collection.children["photo_reference"].hide_viewport = True
    keep = ~in_boxes(px, py, boxes, 0.03)
    made = build_room(room, t, room["Pw"], keep, photo_px, px, py, roomc) if mode == "room" else {}

    # 3-5: objects, the ones others stand on first
    objs = [o for o in look["objects"] if os.path.exists(os.path.join(run, "meshes", o["id"] + ".glb"))]
    ids = {o["id"] for o in objs}
    for o in objs:
        if mode == "room" and o.get("on_id") in ("floor", None):  # outdoors the ground itself rises and falls
            up = raised_on(o, objs, px, py, room["Pw"], H)
            if up:
                say("%s stands on %s (its foot is above the floor in the photo)" % (o["id"], up))
                o["on_id"] = up
    order, placed = [], set()
    while len(order) < len(objs):
        moved = False
        for o in objs:
            if o["id"] in placed:
                continue
            if o.get("on_id") in ("floor", "wall") or o.get("on_id") not in ids or o["on_id"] in placed:
                order.append(o)
                placed.add(o["id"])
                moved = True
        if not moved:
            order += [o for o in objs if o["id"] not in placed]
            break
    per_m, lo, hi = rp.PRESETS.get(a["preset"], rp.PRESETS["mid"])
    tops, report = {}, []
    tri_b = tri_a = 0
    for o in order:
        t0 = time.time()
        ob = import_glb(os.path.join(run, "meshes", o["id"] + ".glb"))
        if ob is None:
            continue
        ob.name = o["id"]
        move_to(ob, objc)
        budget = int(max(lo, min(hi, per_m * max(o["size_m"]))))
        b, after = rp.reduce_object(ob, budget, a["preset"])
        tri_b += b
        tri_a += after
        V = verts_of(ob)
        Rf, tilt = pose_object(ob, o["box_px"], cam, room)
        support = 0.0
        on = o.get("on_id")
        if on in tops:
            support = tops[on]
        elif on not in ("floor", "wall", None) or mode == "open":
            # what it stands on wasn't made, or it stands on ground that rises and falls: the height from the photo
            support = support_from_depth(o["box_px"], px, py, room["Pw"])
        prior = max(o["size_m"]) / max(1e-6, float(np.ptp(V @ Rf.T, axis=0).max()))
        s, loc, err, pb = fit_object(V, Rf, o["box_px"], cam, room, support, prior, W, H, room["walls"])
        # A box whose only edges inside the picture lie on the horizon can be covered from any distance: a bush in
        # the corner of a winter landscape seen from below came out 21,500 km away (FX4, Dec 4). Held against the
        # depth MoGe measured inside the box, such an object is fitted again at that depth, and failing that stood
        # on the measured ground under its box at the vision model's size.
        placed = "fit"
        dmed, dfar = depth_in_box(o["box_px"], px, py, P)
        near = nearest_ahead(V, Rf, s, loc, room)
        if dmed and near > max(2.5 * dfar, dfar + 25):
            say("%s was fitted %.0f m ahead, though the picture's depth in its box ends at %.0f m: fitted again at %.1f m"
                % (o["id"], near, dfar, dmed))
            s, loc, err, pb = fit_object(V, Rf, o["box_px"], cam, room, support, prior, W, H, room["walls"], depth_hint=dmed)
            near = nearest_ahead(V, Rf, s, loc, room)
            placed = "fit at the picture's depth"
            if near > max(2.5 * dfar, dfar + 25):
                s, loc = stand_on_depth(V, Rf, o, prior, px, py, room)
                near = nearest_ahead(V, Rf, s, loc, room)
                err, placed = -1.0, "stood on the picture's ground under its box"
                say("%s still came out %.0f m ahead: stood on the picture's ground under its box instead" % (o["id"], near))
        M = np.eye(4)
        M[:3, :3] = Rf * s
        M[:3, 3] = loc
        ob.matrix_world = Matrix(M.tolist())
        bpy.context.view_layer.update()
        tops[o["id"]] = top_surface(ob)
        dims = [round(v, 2) for v in ob.dimensions]
        report.append({"id": o["id"], "tris_before": b, "tris_after": after, "budget": budget, "scale": round(s, 3),
                       "location": [round(v, 3) for v in loc], "size_m": dims, "vision_size_m": o["size_m"],
                       "on": on, "support_z": round(support, 3), "top_z": round(tops[o["id"]], 3),
                       "levelled_deg": round(tilt, 1), "box_error_px": round(err, 1), "ahead_m": round(near, 2),
                       "box_depth_m": [round(dmed, 2), round(dfar, 2)] if dmed else None, "placed": placed,
                       "seconds": round(time.time() - t0, 1)})
        say("%-16s %6d -> %5d tris, %.2f x %.2f x %.2f m, %.1f m ahead, on %s at z %.2f, off its box by %.0f px, "
            "levelled by %.1f deg" % (o["id"], b, after, dims[0], dims[1], dims[2], near, on, support, err, tilt))

    camp = t
    xw, yw = np.array([1.0, 0, 0]), np.array([0, 1.0, 0])
    centre = np.mean([np.array(r["location"]) for r in report], axis=0) if report else camp + 2 * yw
    open_facts, reach = {}, 0.0
    if mode == "room":
        # lights: a window to the left of the camera (where the photo's light comes from), a soft ceiling fill
        centre[2] = 0.8
        ceiling = made.get("size", [0, 0, 2.45])[2] if made.get("size") else 2.45
        add_light("window_light", "AREA", camp - 1.4 * xw - 0.2 * yw + np.array([0, 0, 1.6 - camp[2]]), centre, 420, 1.8, (1.0, 0.88, 0.74), lightc)
        add_light("ceiling_fill", "AREA", np.r_[centre[:2], ceiling - 0.05], np.r_[centre[:2], 0], 120, 2.5, (1.0, 0.95, 0.88), lightc)
        world = bpy.data.worlds.new("room3d_world")
        if not world.node_tree:  # Blender 6 drops use_nodes (always on)
            world.use_nodes = True
        world.node_tree.nodes["Background"].inputs[0].default_value = (0.95, 0.92, 0.87, 1)
        world.node_tree.nodes["Background"].inputs[1].default_value = 0.3
        sc.world = world
    else:
        # the setting from the picture itself: its measured surface less what the objects took over, the sky round it
        placed = [o for o in objc.objects if o.type == "MESH"]
        roomc.name = "setting"
        dist = np.linalg.norm(P, axis=1)
        depth_max = float(np.percentile(dist, 99.5))  # how far the picture's measured surface reaches
        made, far, cut, seen = build_open(dob, R, t, cam, W, H, photo, placed, roomc, depth_max)
        for ob in placed:
            pts, how = seen.get(ob.name, (None, ""))
            got = match_to_picture(ob, pts, how, photo_px)
            for r in report:
                if r["id"] == ob.name:
                    r["colour_match"] = got
            if got:
                say("%s: colours graded to the picture's (%s, %d points): lightness %.0f -> %.0f, colour (%.0f, %.0f) -> "
                    "(%.0f, %.0f), spreads x %s" % (ob.name, got["from"], got["points"], *got["lightness"],
                                                   *got["colour"][0], *got["colour"][1], got["spread"]))
        if report:
            centre[2] = float(np.median([r["location"][2] for r in report])) + 0.3 * float(np.median([max(r["size_m"]) for r in report]))
        pic, sky_srgb, sky_share, rowmean = sky_picture(photo_px, P, px, py, W, H)
        radius = float(min(max(200.0, 3.0 * np.percentile(dist, 98), 2.0 * far), max(200.0, 6.0 * depth_max)))
        made["sky"] = sky_dome(R, t, cam, W, H, pic, rowmean, radius, roomc)
        reach = radius
        # how far the objects reach (their 90th percentile, so one far-off thing doesn't decide it), for the base
        # ground and the drone's view
        fwd, right = R[:, 1].copy(), R[:, 0].copy()
        fwd[2] = right[2] = 0
        fwd /= max(1e-6, np.linalg.norm(fwd))
        right /= max(1e-6, np.linalg.norm(right))
        reach_xy = [float(np.linalg.norm(np.array(r["location"][:2]) - camp[:2])) for r in report]
        D = min(max(4.0, float(np.percentile(reach_xy, 90)) if reach_xy else 10.0), 1.2 * depth_max + 10)
        Pw_all = room["Pw"]
        near_ground = keep & (np.abs(Pw_all[:, 2]) < 0.3 + 0.02 * dist)
        ground_rgb = ground_colour(photo_px, px, py, near_ground)
        if made.get("terrain"):
            mw = np.array(made["terrain"].matrix_world)
            tz = verts_of(made["terrain"]) @ mw[:3, :3].T + mw[:3, 3]
            z0 = min(0.0, float(np.percentile(tz[:, 2], 3))) - 0.05
        else:
            z0 = -0.05
        made["ground_base"] = base_ground(camp + fwd * 0.5 * D, 1.6 * D, z0, ground_rgb, roomc)
        lit = open_lights(setting, R, centre, srgb_to_linear(sky_srgb), lightc)
        open_facts = {"ground_to_m": round(far, 1), "sky_share": round(sky_share, 3), "sky_radius_m": round(radius, 1),
                      "faces_cut_for_objects": cut, "light": lit,
                      "parts": {k: len(v.data.polygons) for k, v in made.items()}}

    # cameras: the photo's own, and a second look from higher and to the side
    cd = bpy.data.cameras.new("photo_camera")
    cd.sensor_fit = "HORIZONTAL"
    cd.sensor_width = 36
    cd.lens = 18 * 2 * f / W
    pc = bpy.data.objects.new("photo_camera", cd)
    sc.collection.objects.link(pc)
    M = np.eye(4)
    M[:3, :3] = R @ np.array(Matrix.Rotation(math.radians(90), 3, "X"))
    M[:3, 3] = t
    pc.matrix_world = Matrix(M.tolist())
    od = bpy.data.cameras.new("orbit_camera")
    od.lens = 20 if mode == "room" else 24
    oc = bpy.data.objects.new("orbit_camera", od)
    sc.collection.objects.link(oc)
    if mode == "room":
        v = camp - centre
        ang = math.radians(38)
        v2 = np.array([v[0] * math.cos(ang) - v[1] * math.sin(ang), v[0] * math.sin(ang) + v[1] * math.cos(ang), 0])
        oc.location = Vector(centre + v2 * 0.85 + np.array([0, 0, 1.25]))
        aim = centre
    else:
        # Outdoors: a drone's view from behind, above and a little to the side of the photo's camera, looking down the
        # scene to show where everything stands, out to the far objects (their 90th percentile, so one far-off thing
        # doesn't make the rest tiny). The picture's own surface only looks right from near where it was taken, so
        # this view stays behind the camera rather than going round.
        aim = camp + fwd * 0.45 * D
        aim[2] = float(np.median([r["support_z"] for r in report])) if report else 0.0
        oc.location = Vector(camp - fwd * 0.3 * D + right * 0.2 * D + np.array([0, 0, 0.4 * D]))
    oc.rotation_euler = (Vector(aim) - oc.location).to_track_quat("-Z", "Y").to_euler()
    if reach:  # the sky dome must stay inside what the cameras draw
        for c in (cd, od):
            c.clip_end = reach * 2.2
            c.clip_start = 0.05

    # render
    eevee(sc, a["samples"])
    sc.render.film_transparent = False
    sc.render.image_settings.file_format = "PNG"
    sc.camera = pc
    sc.render.resolution_x, sc.render.resolution_y, sc.render.resolution_percentage = W, H, 100
    open_view(made, photo, True)
    tr = time.time()
    sc.render.filepath = os.path.join(run, "render_photo_view.png")
    bpy.ops.render.render(write_still=True)
    t_photo = time.time() - tr
    sc.camera = oc
    sc.render.resolution_x, sc.render.resolution_y = 1600, 1200
    open_view(made, photo, False)
    if made.get("ceiling_obj"):
        made["ceiling_obj"].visible_camera = False
    tr = time.time()
    sc.render.filepath = os.path.join(run, "render_orbit.png")
    bpy.ops.render.render(write_still=True)
    t_orbit = time.time() - tr
    if made.get("ceiling_obj"):
        made["ceiling_obj"].visible_camera = True
    open_view(made, photo, None)  # the .blend keeps everything shown, the dome with its sky
    sc.camera = pc
    sc.render.resolution_x, sc.render.resolution_y = W, H
    try:
        import gpu
        how = gpu.platform.renderer_get()
    except Exception:
        how = "?"
    say("rendered in EEVEE: photo view %.0f s, orbit view %.0f s (%s samples, on %s)" % (t_photo, t_orbit, a["samples"], how))

    # save: the .blend (textures packed) and one GLB of the game-ready scene
    try:
        bpy.ops.file.pack_all()
    except RuntimeError:
        pass
    bpy.context.preferences.filepaths.save_version = 0  # no scene.blend1 backup next to it
    bpy.ops.wm.save_as_mainfile(filepath=os.path.join(run, "scene.blend"), compress=True)
    # The GLB is the open room: no ceiling and no closing walls, so a viewer (or a game camera) looks in
    # from the photo's side; textures at 1024 px for game memory (the .blend above keeps them full size).
    # Outdoors it's the objects on the near ground; the far background and the sky dome stay in the .blend.
    if mode == "room":
        keep = [o for o in objc.objects if o.type == "MESH"] + [o for o in roomc.objects if o.name in ("floor", "wall_a", "wall_b")]
    else:
        keep = [o for o in objc.objects if o.type == "MESH"] + [made[k] for k in ("terrain", "ground_base") if made.get(k)]
        if made.get("terrain"):
            rp.shrink_textures(made["terrain"], 2048)
    for o in objc.objects:
        rp.shrink_textures(o, 1024)
    for o in keep:  # glTF can't carry the carpet's noise mix (it falls back to white): keep the colour from the photo
        for slot in o.material_slots if mode == "room" and o.users_collection[0] is roomc else []:
            nt = slot.material.node_tree if slot.material else None
            bsdf = nt.nodes.get("Principled BSDF") if nt else None
            if bsdf:
                for link in list(bsdf.inputs["Base Color"].links):
                    nt.links.remove(link)
    for o in bpy.context.view_layer.objects:
        o.select_set(o in keep)
    try:
        bpy.ops.export_scene.gltf(filepath=os.path.join(run, "scene.glb"), export_format="GLB", use_selection=True,
                                  export_apply=True, export_image_format="WEBP", export_image_quality=85)
    except TypeError:
        bpy.ops.export_scene.gltf(filepath=os.path.join(run, "scene.glb"), export_format="GLB", use_selection=True, export_apply=True)
    facts = {"mode": mode, "note": note,
             "camera": {"focal_px": round(f, 1), "fov_x_deg": round(math.degrees(2 * math.atan(W / 2 / f)), 2),
                        "height_m": round(float(t[2]), 3), "tilt_down_deg": round(room["pitch"], 1)},
             "room": {"walls": len(room["walls"]), "size_m": made.get("size"), "ceiling_m": room["ceiling"],
                      "wall_rgb": made.get("wall_rgb"), "floor_rgb": made.get("floor_rgb")} if mode == "room" else None,
             "open": open_facts or None,
             "objects": report, "triangles_before": tri_b, "triangles_after": tri_a,
             "render_s": {"photo_view": round(t_photo, 1), "orbit": round(t_orbit, 1)},
             "seconds": round(time.time() - t_start, 1)}
    with open(os.path.join(run, "assemble.json"), "w") as fh:
        json.dump(facts, fh, indent=1)
    say("triangles: %d -> %d (%.0f%% fewer); scene.blend and scene.glb saved; %.0f s in Blender"
        % (tri_b, tri_a, 100 * (1 - tri_a / max(1, tri_b)), time.time() - t_start))


main()
