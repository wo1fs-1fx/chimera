"""Run inside Blender: the parts a model builds a machine from, the facts the shape check reads,
and the fixed studio around it, or the job site (backdrop.py) for renders that become photos.

    blender -b --factory-startup --python kit.py -- <build.py> <out.png> <info.json> [<view>]

<build.py> defines build(k) using only the Kit below. The kit owns the paint, ground, light,
camera framing and render settings, so a test measures the machine the model built. <view> is
JSON: {"site": true} for the job site, and the camera's "az" (degrees around the machine from its
front; the default 36 is front left) and "el" (degrees down)."""
import json, math, os, sys, traceback

import bmesh
import bpy
from mathutils import Vector
from mathutils.bvhtree import BVHTree

ARGS = sys.argv[sys.argv.index("--") + 1:]
TOUCH = 0.06  # parts closer than this count as joined (m)


def material(name, color, metallic=0.0, rough=0.5, coat=0.0, transmission=0.0, ior=1.45):
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    p = m.node_tree.nodes["Principled BSDF"]
    p.inputs["Base Color"].default_value = (*color, 1)
    p.inputs["Metallic"].default_value = metallic
    p.inputs["Roughness"].default_value = rough
    p.inputs["Coat Weight"].default_value = coat
    p.inputs["Transmission Weight"].default_value = transmission
    p.inputs["IOR"].default_value = ior
    return m


def vec(v, n=3):
    t = tuple(float(x) for x in (v if isinstance(v, (list, tuple)) else (v,) * n))
    if len(t) != n:
        raise ValueError("expected %d numbers, got %r" % (n, v))
    return t


def side(v):
    """A point given in the side view, (x, z), or in full, (x, y, z)."""
    t = tuple(float(c) for c in v)
    if len(t) == 2:
        return t[0], 0.0, t[1]
    if len(t) == 3:
        return t
    raise ValueError("expected (x, z) or (x, y, z), got %r" % (v,))


def rect(x0, x1, z0, z1):
    return [(x0, z0), (x1, z0), (x1, z1), (x0, z1)]


def build_line():
    return next((f.lineno for f in reversed(traceback.extract_stack()) if f.filename == "build.py"), 0)


def part(fn):
    """Each call the build makes is one part for the shape check (what it calls inside belongs to
    it). A call the model got wrong is left out with a warning, not the whole machine."""
    def wrapper(self, *args, **kwargs):
        line = build_line()
        outer = self._part is None
        if outer:
            self._part = {"name": fn.__name__, "line": line, "objects": [], "facts": {}}
        self._depth += 1
        try:
            return fn(self, *args, **kwargs)
        except (ValueError, TypeError, ZeroDivisionError, IndexError, KeyError) as e:
            self.warnings.append("k.%s%s left out: %s" % (fn.__name__, " on line %d" % line if line else "", e))
            return None
        finally:
            self._depth -= 1
            if outer:
                if self._part["objects"]:
                    self.parts.append(self._part)
                self._part = None
    wrapper.__name__ = fn.__name__
    return wrapper


class Kit:
    """Metres; the machine stands on z = 0 and faces +X; width is along Y; Z is up."""
    ORANGE, DARK, BLACK, STEEL, GLASS = "orange", "dark", "black", "steel", "glass"

    def __init__(self):
        self.objects, self.warnings, self.parts, self._part, self._depth = [], [], [], None, 0
        self.mats = {
            "orange": material("orange", (0.86, 0.22, 0.01), rough=0.34, coat=0.6),
            "dark": material("dark", (0.035, 0.035, 0.038), metallic=0.4, rough=0.45),
            "black": material("black", (0.012, 0.012, 0.012), rough=0.75),
            "steel": material("steel", (0.55, 0.55, 0.56), metallic=1.0, rough=0.25),
            "glass": material("glass", (0.06, 0.09, 0.11), metallic=0.6, rough=0.03, coat=1.0),
        }

    def _mat(self, color):
        if isinstance(color, str) and color.lower() in self.mats:
            return self.mats[color.lower()]
        if isinstance(color, (list, tuple)) and len(color) >= 3:
            key = "rgb%r" % (tuple(color[:3]),)
            if key not in self.mats:
                self.mats[key] = material(key, tuple(float(c) for c in color[:3]), rough=0.4)
            return self.mats[key]
        self.warnings.append("unknown colour %r" % (color,))
        return self.mats["orange"]

    def _extra(self, name, extra):
        if extra:
            self.warnings.append("k.%s: ignored %s" % (name, ", ".join(sorted(extra))))

    def _facts(self, **facts):
        if self._part is not None and self._depth == 1:  # not from the shapes drawn inside
            for k, v in facts.items():
                if isinstance(v, (list, tuple)):
                    v = [[round(c, 2) for c in p] if isinstance(p, (list, tuple)) else round(p, 2) for p in v]
                self._part["facts"].setdefault(k, v)

    def _add(self, bm, color, name, bevel=0.0):
        bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
        mesh = bpy.data.meshes.new(name)
        bm.to_mesh(mesh)
        bm.free()
        ob = bpy.data.objects.new(name, mesh)
        mesh.materials.append(self._mat(color))
        bpy.context.collection.objects.link(ob)
        if bevel > 0:
            mod = ob.modifiers.new("bevel", "BEVEL")
            mod.width, mod.segments, mod.limit_method = bevel, 2, "ANGLE"
        self.objects.append(ob)
        if self._part is not None:
            self._part["objects"].append(ob)
        if len(self.objects) > 3000:
            raise RuntimeError("more than 3000 parts")
        return ob

    def _prism(self, points, y, width, color, bevel=0.0, name="prism"):
        """A side outline in X-Z pushed across Y, centred on y."""
        w, n = abs(float(width)), len(points)
        bm = bmesh.new()
        verts = [bm.verts.new((x, y - w / 2, z)) for x, z in points] + [bm.verts.new((x, y + w / 2, z)) for x, z in points]
        bm.faces.new(verts[:n])
        bm.faces.new(verts[n:][::-1])
        for i in range(n):
            j = (i + 1) % n
            bm.faces.new((verts[i], verts[n + i], verts[n + j], verts[j]))
        return self._add(bm, color, name, bevel=bevel)

    # Building blocks: whole machine parts that fit together.

    @part
    def wheels(self, x, radius=0.6, width=0.45, spread=1.8, **extra):
        self._extra("wheels", extra)
        x, r, w, s = float(x), abs(float(radius)), abs(float(width)), abs(float(spread))
        if r < 0.05:
            raise ValueError("wheel radius is too small")
        for y in (s / 2, -s / 2):
            self._wheel((x, y, r), r, w)
        self.cylinder((x, -s / 2, r), (x, s / 2, r), r * 0.18, "dark")
        self._facts(x=x, radius=r, width=w, spread=s)
        return r

    @part
    def tracks(self, length=4.0, height=0.9, width=0.45, spread=2.0, x=0.0, **extra):
        self._extra("tracks", extra)
        L, H, w, s, x = abs(float(length)), abs(float(height)), abs(float(width)), abs(float(spread)), float(x)
        for y in (s / 2, -s / 2):
            self._track((x, y, H / 2), L, H, w)
        self._prism(rect(x - L * 0.32, x + L * 0.32, H * 0.3, H * 0.85), 0.0, max(s - w, 0.1) + 0.2, "dark", name="track frame")
        self._facts(x=x, length=L, height=H, width=w, spread=s)
        return H

    @part
    def block(self, x0, x1, z0, z1, width=1.5, color="orange", y=0.0, **extra):
        self._extra("block", extra)
        x0, x1 = sorted((float(x0), float(x1)))
        z0, z1 = sorted((float(z0), float(z1)))
        w = abs(float(width))
        if x1 - x0 < 0.02 or z1 - z0 < 0.02 or w < 0.02:
            raise ValueError("block has no size")
        self._prism(rect(x0, x1, z0, z1), float(y), w, color, bevel=min(0.08, min(x1 - x0, z1 - z0, w) * 0.2), name="block")
        self._facts(x=(x0 + x1) / 2, x0=x0, x1=x1, z0=z0, z1=z1)
        return z1

    @part
    def cab(self, x0, x1, z0, height=1.6, width=1.4, y=0.0, open=False, color="orange", **extra):
        self._extra("cab", extra)
        x0, x1 = sorted((float(x0), float(x1)))
        z0, h, w, y = float(z0), abs(float(height)), abs(float(width)), float(y)
        L = x1 - x0
        if L < 0.3 or h < 0.5 or w < 0.3:
            raise ValueError("cab too small")
        top, roof, p = z0 + h, 0.12, 0.09
        self._prism(rect(x0, x1, z0, z0 + 0.1), y, w, "dark", name="cab floor")
        self._prism(rect(x0 - 0.06, x1 + 0.06, top - roof, top), y, w + 0.12, color, bevel=0.05, name="cab roof")
        for px in (x0 + p / 2, x1 - p / 2):
            for py in (y - w / 2 + p / 2, y + w / 2 - p / 2):
                self._prism(rect(px - p / 2, px + p / 2, z0, top - roof / 2), py, p, color, name="cab post")
        if open:
            sx = x0 + L * 0.35
            self._prism(rect(sx - 0.22, sx + 0.22, z0 + 0.1, z0 + 0.5), y, 0.48, "black", name="seat")
            self._prism(rect(sx - 0.22, sx - 0.1, z0 + 0.45, z0 + 0.95), y, 0.48, "black", name="seat back")
            for py in (y - w / 2 + p / 2, y + w / 2 - p / 2):
                self._prism(rect(x0, x1, top - roof - 0.26, top - roof - 0.2), py, 0.05, "dark", name="guard rail")
        else:
            sill = z0 + min(0.45, h * 0.3)
            self._prism(rect(x0, x1, z0, sill), y, w, color, bevel=0.03, name="cab door")
            for px in (x0 + 0.03, x1 - 0.03):
                self._prism(rect(px - 0.012, px + 0.012, sill, top - roof), y, w - 2 * p, "glass", name="window")
            for py in (y - w / 2 + 0.03, y + w / 2 - 0.03):
                self._prism(rect(x0 + p, x1 - p, sill, top - roof), py, 0.024, "glass", name="window")
                mid = x0 + L * 0.58
                self._prism(rect(mid - 0.035, mid + 0.035, sill, top - roof), py, 0.07, color, name="pillar")
        self._facts(x=(x0 + x1) / 2, x0=x0, x1=x1, z0=z0, top=top, width=w, y=y)
        return top

    def _boom(self, points, y, width, height, color):
        for a, b in zip(points, points[1:]):
            self.beam((a[0], y, a[1]), (b[0], y, b[1]), width, height, color)
        for px, pz in points:
            self.cylinder((px, y - width * 0.8, pz), (px, y + width * 0.8, pz), height * 0.34, "dark")
            self.cylinder((px, y - width * 0.95, pz), (px, y + width * 0.95, pz), height * 0.14, "steel")

    def _side_points(self, points, least=2):
        pts = [side(p) for p in points]
        if len(pts) < least:
            raise ValueError("needs at least %d (x, z) points" % least)
        return [(p[0], p[2]) for p in pts], pts[0][1]

    @part
    def arm(self, points, y=0.0, width=0.22, height=0.3, color="orange", **extra):
        self._extra("arm", extra)
        pts, given_y = self._side_points(points)
        self._boom(pts, float(y) or given_y, abs(float(width)), abs(float(height)), color)
        self._facts(segments=len(pts) - 1, x=(pts[0][0] + pts[-1][0]) / 2, points=pts)
        return pts[-1]

    @part
    def arms(self, points, spread=1.2, width=0.18, height=0.25, color="orange", **extra):
        self._extra("arms", extra)
        pts, _ = self._side_points(points)
        s, w, h = abs(float(spread)), abs(float(width)), abs(float(height))
        for y in (s / 2, -s / 2):
            self._boom(pts, y, w, h, color)
        for px, pz in (pts[0], pts[-1]):
            self.cylinder((px, -s / 2, pz), (px, s / 2, pz), h * 0.28, "dark")
        self._facts(segments=len(pts) - 1, x=(pts[0][0] + pts[-1][0]) / 2, points=pts, spread=s)
        return pts[-1]

    @part
    def hydraulic(self, start, end, radius=0.07, **extra):
        self._extra("hydraulic", extra)
        a, b = Vector(side(start)), Vector(side(end))
        d, r = b - a, abs(float(radius))
        if d.length < 0.05:
            raise ValueError("hydraulic has no length")
        mid = a + d * 0.58
        self.cylinder(tuple(a), tuple(mid), r * 1.4, "dark")
        self.cylinder(tuple(mid), tuple(b), r * 0.75, "steel")
        for p in (a, b):
            self.cylinder((p.x, p.y - r * 2, p.z), (p.x, p.y + r * 2, p.z), r, "dark")
        self._facts(x=(a.x + b.x) / 2)

    @part
    def bucket(self, at, width=1.6, depth=1.0, height=0.8, facing=1, y=0.0, color="orange", teeth=True, **extra):
        self._extra("bucket", extra)
        px, py, pz = side(at)
        y = float(y) or py
        w, d, h = abs(float(width)), abs(float(depth)), abs(float(height))
        if w < 0.1 or d < 0.1 or h < 0.1:
            raise ValueError("bucket too small")
        s = -1.0 if float(facing) < 0 else 1.0
        t = max(0.04, h * 0.07)

        def P(u, v):  # u metres the way it opens, v a share of its height above the pin
            return (px + s * u, pz + v * h)

        outer = [P(-t, 0.25), P(-t, -0.55), P(0.25 * d, -0.75), P(d, -0.72)]
        inner = [P(t, 0.25), P(t, -0.52), P(0.27 * d, -0.75 + t / h), P(d, -0.72 + t / h)]
        for i in range(3):
            self._prism([outer[i], outer[i + 1], inner[i + 1], inner[i]], y, w, color, name="bucket shell")
        cheek = [P(-t, 0.25), P(-t, -0.55), P(0.25 * d, -0.75), P(d, -0.72), P(0.55 * d, 0.0), P(0.18 * d, 0.25)]
        for cy in (y - w / 2 + t / 2, y + w / 2 - t / 2):
            self._prism(cheek, cy, t, color, name="bucket side")
        if teeth:
            n = max(3, int(w / 0.28))
            for i in range(n):
                ty = y - w / 2 + (i + 0.5) * w / n
                self._prism([P(d - 0.03, -0.68), P(d + 0.17, -0.74), P(d - 0.03, -0.76)], ty, 0.07, "steel", name="tooth")
        self.cylinder((px, y - w * 0.46, pz), (px, y + w * 0.46, pz), max(0.05, h * 0.09), "dark")
        self._facts(x=px + s * d / 2, facing=s, pin=(px, pz), width=w, depth=d, height=h)
        return (px, pz)

    @part
    def blade(self, x, width=3.0, height=1.2, z0=0.0, color="orange", **extra):
        self._extra("blade", extra)
        x, w, h, z0 = float(x), abs(float(width)), abs(float(height)), float(z0)
        n = 8
        front = [(x + 0.12 + 0.2 * (1 - math.sin(math.pi * i / n)), z0 + h * i / n) for i in range(n + 1)]
        back = [(fx - 0.11, fz) for fx, fz in front]
        for i in range(n):
            self._prism([back[i], front[i], front[i + 1], back[i + 1]], 0.0, w, color, name="blade")
        cheek = [(x, z0)] + [(fx + 0.05, fz) for fx, fz in front] + [(x, z0 + h)]
        for cy in (-w / 2 + 0.05, w / 2 - 0.05):
            self._prism(cheek, cy, 0.1, color, name="blade end")
        fx = front[0][0]
        self._prism([(fx - 0.08, z0), (fx + 0.08, z0), (fx - 0.02, z0 + 0.12)], 0.0, w, "steel", name="cutting edge")
        self._facts(x=x + 0.2, back=x, width=w, height=h)
        return x

    @part
    def forks(self, at, width=1.2, length=1.2, y=0.0, **extra):
        self._extra("forks", extra)
        px, py, pz = side(at)
        y, w, L = float(y) or py, abs(float(width)), abs(float(length))
        self._prism(rect(px - 0.09, px + 0.02, pz, pz + 0.95), y, w, "dark", name="carriage")
        for fy in (y - w * 0.3, y + w * 0.3):
            self._prism(rect(px, px + 0.08, pz, pz + 0.75), fy, 0.12, "steel", name="fork shank")
            self._prism([(px, pz), (px + L, pz), (px + L, pz + 0.03), (px + 0.08, pz + 0.08), (px, pz + 0.08)], fy, 0.12, "steel", name="tine")
        self._facts(x=px + L / 2, pin=(px, pz), width=w, length=L)
        return (px, pz)

    @part
    def dump_body(self, x0, x1, z0, width=2.8, height=1.6, color="orange", **extra):
        self._extra("dump_body", extra)
        x0, x1 = sorted((float(x0), float(x1)))
        z0, w, h = float(z0), abs(float(width)), abs(float(height))
        L = x1 - x0
        if L < 0.6 or h < 0.2:
            raise ValueError("dump body too small")
        t, tail = 0.09, min(0.8, L * 0.18)
        floor = [(x0, z0 + h * 0.35), (x0 + tail, z0), (x1, z0)]
        for a, b in zip(floor, floor[1:]):
            self._prism([a, b, (b[0], b[1] + t), (a[0], a[1] + t)], 0.0, w, color, name="body floor")
        wall = [(x0, z0 + h * 0.35), (x0 + tail, z0), (x1, z0), (x1, z0 + h), (x0 + 0.15, z0 + h * 0.86)]
        for wy in (-w / 2 + t / 2, w / 2 - t / 2):
            self._prism(wall, wy, t, color, bevel=0.02, name="body side")
            self._prism([(x0 + 0.15, z0 + h * 0.86), (x1, z0 + h), (x1, z0 + h + 0.1), (x0 + 0.15, z0 + h * 0.86 + 0.1)], wy, t * 1.8, "dark", name="rim")
        self._prism(rect(x1 - t, x1, z0, z0 + h), 0.0, w, color, name="headboard")
        self._prism([(x1 - t, z0 + h), (x1, z0 + h), (x1 + 0.45, z0 + h + 0.28), (x1 + 0.38, z0 + h + 0.35)], 0.0, w, color, name="visor")
        for i in range(1, 5):
            rx = x0 + tail + i * (L - tail) / 5
            for ry in (-w / 2 - 0.02, w / 2 + 0.02):
                self._prism(rect(rx - 0.05, rx + 0.05, z0 + 0.05, z0 + h * 0.85), ry, 0.06, color, name="rib")
        self._facts(x=(x0 + x1) / 2, x0=x0, x1=x1, z0=z0, width=w, height=h)
        return z0 + h

    @part
    def stabilisers(self, x, width=2.3, z0=1.0, **extra):
        self._extra("stabilisers", extra)
        x, w, z0 = float(x), abs(float(width)), float(z0)
        self.beam((x, -w * 0.35, z0), (x, w * 0.35, z0), 0.2, 0.2, "dark")
        for s in (1, -1):
            out = s * (w / 2 + 0.3)
            self.beam((x, s * w * 0.35, z0), (x, out, 0.16), 0.16, 0.16, "dark")
            self._prism(rect(x - 0.22, x + 0.22, 0.0, 0.1), out, 0.42, "black", name="pad")
            self.cylinder((x, out, 0.05), (x, out, 0.2), 0.07, "steel")
        self._facts(x=x)

    @part
    def ripper(self, x, z0=0.9, width=2.0, **extra):
        self._extra("ripper", extra)
        x, z0, w = float(x), float(z0), abs(float(width))
        self.beam((x + 0.05, 0, z0), (x - 0.55, 0, z0), 0.5, 0.18, "dark")
        self.beam((x - 0.55, -w / 2, z0), (x - 0.55, w / 2, z0), 0.22, 0.22, "dark")
        for sy in (-w * 0.3, 0.0, w * 0.3):
            self._prism([(x - 0.67, z0 + 0.05), (x - 0.45, z0 + 0.05), (x - 0.55, z0 * 0.45), (x - 0.8, 0.02), (x - 0.72, z0 * 0.45)], sy, 0.09, "steel", name="shank")
        self._facts(x=x - 0.55, mount=x)

    # Plain shapes for details.

    @part
    def box(self, size, at, color="orange", tilt=0.0, **extra):
        self._extra("box", extra)
        sx, sy, sz = (abs(v) for v in vec(size))
        bm = bmesh.new()
        bmesh.ops.create_cube(bm, size=1.0)
        bmesh.ops.scale(bm, vec=(max(sx, 0.01), max(sy, 0.01), max(sz, 0.01)), verts=bm.verts)
        ob = self._add(bm, color, "box", bevel=min(0.05, min(sx, sy, sz) * 0.2))
        ob.location = vec(at)
        ob.rotation_euler = (0.0, -math.radians(float(tilt)), 0.0)  # positive lifts the front (+X)
        self._facts(x=vec(at)[0])
        return ob

    @part
    def beam(self, start, end, width=0.3, height=0.3, color="orange", **extra):
        self._extra("beam", extra)
        a, b = Vector(side(start)), Vector(side(end))
        d = b - a
        if d.length < 0.01:
            self.warnings.append("k.beam with no length")
            return None
        bm = bmesh.new()
        bmesh.ops.create_cube(bm, size=1.0)
        bmesh.ops.scale(bm, vec=(d.length, abs(float(width)), abs(float(height))), verts=bm.verts)
        ob = self._add(bm, color, "beam", bevel=min(0.06, min(width, height) * 0.18))
        ob.location = (a + b) / 2
        ob.rotation_mode = "QUATERNION"
        ob.rotation_quaternion = d.to_track_quat("X", "Z")
        self._facts(x=(a.x + b.x) / 2)
        return ob

    @part
    def cylinder(self, start, end, radius, color="steel", **extra):
        self._extra("cylinder", extra)
        a, b = Vector(side(start)), Vector(side(end))
        d = b - a
        if d.length < 0.005:
            self.warnings.append("k.cylinder with no length")
            return None
        bm = bmesh.new()
        bmesh.ops.create_cone(bm, cap_ends=True, segments=32, radius1=abs(float(radius)), radius2=abs(float(radius)), depth=d.length)
        ob = self._add(bm, color, "cylinder")
        ob.location = (a + b) / 2
        ob.rotation_mode = "QUATERNION"
        ob.rotation_quaternion = d.to_track_quat("Z", "Y")
        for p in ob.data.polygons:
            p.use_smooth = len(p.vertices) == 4
        self._facts(x=(a.x + b.x) / 2)
        return ob

    @part
    def shape(self, points, y=0.0, width=1.0, color="orange", **extra):
        self._extra("shape", extra)
        pts = [vec(p, 2) for p in points]
        if len(pts) < 3:
            raise ValueError("shape needs at least 3 (x, z) points")
        w = abs(float(width))
        self._facts(x=sum(p[0] for p in pts) / len(pts))
        return self._prism(pts, float(y), w, color, bevel=min(0.04, w * 0.1), name="shape")

    def _wheel(self, at, r, w):
        x, y, z = at
        tyre = self.cylinder((x, y - w / 2, z), (x, y + w / 2, z), r, "black")
        mod = tyre.modifiers.new("bevel", "BEVEL")
        mod.width, mod.segments, mod.limit_method = min(w, r) * 0.22, 4, "ANGLE"
        for i in range(22):  # tread lugs
            t = 2 * math.pi * i / 22
            lug = self.box((r * 0.11, w * 0.86, r * 0.07), (x + math.cos(t) * r * 0.985, y, z + math.sin(t) * r * 0.985), "black")
            lug.rotation_euler = (0, -t + math.pi / 2, 0)
        self.cylinder((x, y - w * 0.52, z), (x, y + w * 0.52, z), r * 0.56, "orange")
        self.cylinder((x, y - w * 0.56, z), (x, y + w * 0.56, z), r * 0.30, "dark")
        self.cylinder((x, y - w * 0.60, z), (x, y + w * 0.60, z), r * 0.10, "steel")
        return tyre

    @part
    def wheel(self, at, radius=0.5, width=0.4, **extra):
        self._extra("wheel", extra)
        x, y, z = vec(at)
        r, w = abs(float(radius)), abs(float(width))
        self._facts(x=x, radius=r)
        return self._wheel((x, y, z), r, w)

    def _track(self, at, L, H, w):
        x, y, z = at
        r = H / 2
        half = max(L / 2 - r, 0.01)

        def stadium(rad, n=20):
            pts = [(x + half + rad * math.cos(-math.pi / 2 + math.pi * i / n), z + rad * math.sin(-math.pi / 2 + math.pi * i / n)) for i in range(n + 1)]
            pts += [(x - half + rad * math.cos(math.pi / 2 + math.pi * i / n), z + rad * math.sin(math.pi / 2 + math.pi * i / n)) for i in range(n + 1)]
            return pts

        outer, inner = stadium(r), stadium(r * 0.78)
        bm = bmesh.new()
        rings = []
        for pts in (outer, inner):
            rings.append([bm.verts.new((px, y - w / 2, pz)) for px, pz in pts])
        faces = []
        n = len(outer)
        for i in range(n):
            j = (i + 1) % n
            faces.append(bm.faces.new((rings[0][i], rings[0][j], rings[1][j], rings[1][i])))
        out = bmesh.ops.extrude_face_region(bm, geom=faces)["geom"]
        bmesh.ops.translate(bm, vec=(0, w, 0), verts=[v for v in out if isinstance(v, bmesh.types.BMVert)])
        self._add(bm, "black", "track")
        # shoes around the belt
        per = 4 * half + 2 * math.pi * r
        for i in range(int(per / 0.19)):
            s = i * 0.19
            if s < 2 * half:
                px, pz, a = x - half + s, z - r, 0.0
            elif s < 2 * half + math.pi * r:
                t = (s - 2 * half) / r
                px, pz, a = x + half + r * math.sin(t), z - r * math.cos(t), t
            elif s < 4 * half + math.pi * r:
                px, pz, a = x + half - (s - 2 * half - math.pi * r), z + r, math.pi
            else:
                t = (s - 4 * half - math.pi * r) / r
                px, pz, a = x - half - r * math.sin(t), z + r * math.cos(t), math.pi + t
            shoe = self.box((0.11, w * 1.04, 0.035), (px, y, pz), "dark")
            shoe.rotation_euler = (0, -a, 0)
        for px, rad in ((x - half, r * 0.72), (x + half, r * 0.72)):
            self.cylinder((px, y - w * 0.4, z), (px, y + w * 0.4, z), rad, "dark")
            self.cylinder((px, y - w * 0.44, z), (px, y + w * 0.44, z), rad * 0.45, "steel")
        count = max(2, int(2 * half / (r * 0.9)))
        for i in range(count):
            px = x - half + (i + 0.5) * 2 * half / count
            self.cylinder((px, y - w * 0.36, z - r * 0.48), (px, y + w * 0.36, z - r * 0.48), r * 0.27, "dark")
        self.box((2 * half, w * 0.55, r * 0.5), (x, y, z + r * 0.05), "dark")

    @part
    def track(self, at, length=4.0, height=0.9, width=0.45, **extra):
        self._extra("track", extra)
        x, y, z = vec(at)
        self._facts(x=x)
        self._track((x, y, z), abs(float(length)), abs(float(height)), abs(float(width)))


# The facts the shape check reads: which parts touch, and where each one is.

def world_mesh(ob, deps):
    ev = ob.evaluated_get(deps)
    me = ev.to_mesh()
    me.calc_loop_triangles()
    mw = ev.matrix_world
    verts = [mw @ v.co for v in me.vertices]
    tris = [tuple(t.vertices) for t in me.loop_triangles]
    ev.to_mesh_clear()
    return verts, tris


def corners(points):
    return (Vector((min(p.x for p in points), min(p.y for p in points), min(p.z for p in points))),
            Vector((max(p.x for p in points), max(p.y for p in points), max(p.z for p in points))))


class Solid:
    def __init__(self, record, deps):
        self.name, self.line, self.facts = record["name"], record["line"], record["facts"]
        self.meshes = [m for m in (world_mesh(ob, deps) for ob in record["objects"]) if m[1]]
        verts, tris = [], []
        for v, t in self.meshes:
            base = len(verts)
            verts += v
            tris += [tuple(i + base for i in tri) for tri in t]
        self.bvh = BVHTree.FromPolygons(verts, tris)
        self.lo, self.hi = corners(verts)
        pts = []
        for a, b, c in tris:  # points spread over the surface, for near misses
            va, vb, vc = verts[a], verts[b], verts[c]
            n = min(30, max(1, math.ceil(max((vb - va).length, (vc - va).length, (vc - vb).length) / 0.12)))
            for i in range(n + 1):
                for j in range(n + 1 - i):
                    pts.append(va * (1 - (i + j) / n) + vb * (i / n) + vc * (j / n))
        self.points = pts[::len(pts) // 6000 + 1]
        self._each = None

    def each(self):
        if self._each is None:
            self._each = [(BVHTree.FromPolygons(v, t),) + corners(v) for v, t in self.meshes]
        return self._each


def box_gap(a, b):
    return max(0.0, max(max(a.lo[i] - b.hi[i], b.lo[i] - a.hi[i]) for i in range(3)))


def holds(bvh, p):
    direction, origin, hits = Vector((0.5773, 0.5791, 0.5757)), p.copy(), 0
    for _ in range(64):
        loc = bvh.ray_cast(origin, direction)[0]
        if loc is None:
            break
        hits += 1
        origin = loc + direction * 1e-4
    return hits % 2 == 1


def inside(a, b):
    for p in a.points[::len(a.points) // 40 + 1]:
        for bvh, lo, hi in b.each():
            if all(lo[i] <= p[i] <= hi[i] for i in range(3)) and holds(bvh, p):
                return True
    return False


def distance(a, b, limit):
    """The gap between two parts, if it's under limit; 0 when they cross or one is inside the other."""
    if box_gap(a, b) > limit:
        return None
    if a.bvh.overlap(b.bvh):
        return 0.0
    best, found = limit, None
    for src, dst in ((a, b), (b, a)):
        lo, hi = dst.lo, dst.hi
        for p in src.points:
            if any(p[i] < lo[i] - best or p[i] > hi[i] + best for i in range(3)):
                continue
            hit = dst.bvh.find_nearest(p, best)
            if hit[0] is not None:
                best = found = hit[3]
                if best <= TOUCH:
                    return best
    if inside(a, b) or inside(b, a):
        return 0.0
    return found


def shape_facts(kit):
    bpy.context.view_layer.update()
    deps = bpy.context.evaluated_depsgraph_get()
    loose = [ob for ob in kit.objects if not any(ob in p["objects"] for p in kit.parts)]
    records = list(kit.parts) + [{"name": "other code", "line": 0, "objects": [ob], "facts": {}} for ob in loose]
    solids = [s for s in (Solid(r, deps) for r in records) if s.meshes]
    group = list(range(len(solids)))

    def find(i):
        while group[i] != i:
            group[i] = group[group[i]]
            i = group[i]
        return i

    for i in range(len(solids)):
        for j in range(i + 1, len(solids)):
            if find(i) != find(j):
                d = distance(solids[i], solids[j], TOUCH)
                if d is not None and d <= TOUCH:
                    group[find(i)] = find(j)
    groups = {}
    for i in range(len(solids)):
        groups.setdefault(find(i), []).append(i)

    def volume(ids):
        return sum(math.prod(solids[i].hi - solids[i].lo) for i in ids)

    ordered = sorted(groups.values(), key=lambda ids: (len(ids), volume(ids)), reverse=True)
    floating = []
    for ids in ordered[1:]:
        others = [i for i in range(len(solids)) if i not in ids]
        pairs = sorted(((box_gap(solids[a], solids[b]), a, b) for a in ids for b in others))
        best, near = 4.0, None
        for gap, a, b in pairs:
            if gap >= best:
                break
            d = distance(solids[a], solids[b], best)
            if d is not None and d < best:
                best, near = d, (a, b)
        floating.append({"parts": ids, "near": near[1] if near else None, "by": near[0] if near else None,
                         "gap": round(best, 2) if near else None})

    def fact(s):
        out = {"name": s.name, "line": s.line, "lo": [round(v, 2) for v in s.lo], "hi": [round(v, 2) for v in s.hi]}
        out.update({k: round(v, 2) if isinstance(v, float) else v for k, v in s.facts.items()})
        return out

    lo, hi = corners([p for s in solids for p in (s.lo, s.hi)])
    return {"parts": [fact(s) for s in solids], "floating": floating,
            "lo": [round(v, 2) for v in lo], "hi": [round(v, 2) for v in hi]}


def bounds(objects):
    deps = bpy.context.evaluated_depsgraph_get()
    lo, hi = Vector((1e9,) * 3), Vector((-1e9,) * 3)
    for ob in objects:
        ev = ob.evaluated_get(deps)
        for corner in ev.bound_box:
            p = ev.matrix_world @ Vector(corner)
            lo = Vector(map(min, lo, p))
            hi = Vector(map(max, hi, p))
    return lo, hi


def plain_studio(scene):
    """The plain ground and sky every test renders in."""
    ground = material("ground", (0.27, 0.245, 0.21), rough=0.92)
    nt = ground.node_tree
    noise = nt.nodes.new("ShaderNodeTexNoise")
    noise.inputs["Scale"].default_value = 18.0
    noise.inputs["Detail"].default_value = 8.0
    coord = nt.nodes.new("ShaderNodeTexCoord")
    bump = nt.nodes.new("ShaderNodeBump")
    bump.inputs["Strength"].default_value = 0.6
    bump.inputs["Distance"].default_value = 0.05
    nt.links.new(coord.outputs["Object"], noise.inputs["Vector"])
    nt.links.new(noise.outputs["Fac"], bump.inputs["Height"])
    nt.links.new(bump.outputs["Normal"], nt.nodes["Principled BSDF"].inputs["Normal"])
    mesh = bpy.data.meshes.new("ground")
    mesh.from_pydata([(-300, -300, 0), (300, -300, 0), (300, 300, 0), (-300, 300, 0)], [], [(0, 1, 2, 3)])
    mesh.materials.append(ground)
    scene.collection.objects.link(bpy.data.objects.new("ground", mesh))

    world = bpy.data.worlds.new("sky")
    scene.world = world
    world.use_nodes = True
    bg = world.node_tree.nodes["Background"]
    bg.inputs["Color"].default_value = (0.62, 0.68, 0.76, 1)
    bg.inputs["Strength"].default_value = 0.85
    sun = bpy.data.lights.new("sun", "SUN")
    sun.energy, sun.angle, sun.color = 3.2, math.radians(3), (1.0, 0.95, 0.88)
    so = bpy.data.objects.new("sun", sun)
    so.rotation_euler = (math.radians(48), 0, math.radians(125))
    scene.collection.objects.link(so)


def studio(kit, view):
    scene = bpy.context.scene
    lo, hi = bounds(kit.objects)
    lift = -lo.z
    for ob in kit.objects:
        ob.location.z += lift
    bpy.context.view_layer.update()
    lo, hi = bounds(kit.objects)
    site = bool(view.get("site"))
    if not site:
        plain_studio(scene)

    # Frame the whole machine, by default from the front left. The job site is seen from lower
    # down, with more room around the machine, so its horizon shows.
    cam = bpy.data.cameras.new("camera")
    cam.lens, cam.sensor_width = 65.0, 36.0
    az, el = math.radians(float(view.get("az", 36))), math.radians(float(view.get("el", 7 if site else 13)))
    wide, tall = (0.8, 0.66) if site else (0.88, 0.86)  # the share of the picture the machine may fill
    forward = -Vector((math.cos(el) * math.cos(az), math.cos(el) * math.sin(az), math.sin(el)))
    right = forward.cross(Vector((0, 0, 1))).normalized()
    up = right.cross(forward).normalized()
    centre = (lo + hi) / 2
    w, h = 1280, 832
    th = 36.0 / 2 / cam.lens
    tv = th * h / w
    dist = 0.0
    for cx in (lo.x, hi.x):
        for cy in (lo.y, hi.y):
            for cz in (lo.z, hi.z):
                rel = Vector((cx, cy, cz)) - centre
                dist = max(dist, abs(rel.dot(right)) / (th * wide) - rel.dot(forward), abs(rel.dot(up)) / (tv * tall) - rel.dot(forward))
    if site:
        cam.shift_y = 0.06  # the machine a little low in the picture, the site above it
        sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
        import backdrop
        backdrop.build(scene, lo, hi, centre, az, dist, th)
    co = bpy.data.objects.new("camera", cam)
    co.location = centre - forward * dist
    co.rotation_euler = forward.to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(co)
    scene.camera = co

    scene.render.engine = "CYCLES"
    prefs = bpy.context.preferences.addons["cycles"].preferences
    prefs.compute_device_type = "METAL"
    prefs.kernel_optimization_level = "OFF"  # scene-specialised kernels have crashed under the sandbox
    prefs.get_devices()
    for d in prefs.devices:
        d.use = d.type != "CPU"
    scene.cycles.device = "GPU"
    scene.cycles.samples = 96
    scene.cycles.use_denoising = True
    scene.render.resolution_x, scene.render.resolution_y = w, h
    scene.view_settings.view_transform = "AgX"
    return {"parts": len(kit.objects), "size": [round(v, 2) for v in (hi - lo)], "lifted": round(lift, 2)}


def main():
    build_path, out, info_path = ARGS[:3]
    view = json.loads(ARGS[3]) if len(ARGS) > 3 else {}
    bpy.ops.wm.read_factory_settings(use_empty=True)
    kit = Kit()
    info = {"ok": False, "warnings": []}
    try:
        ns = {"__name__": "machine", "math": math, "k": kit}
        with open(build_path) as f:
            exec(compile(f.read(), "build.py", "exec"), ns)
        if not callable(ns.get("build")):
            raise RuntimeError("there is no def build(k): in the code")
        ns["build"](kit)
        if not kit.objects:
            raise RuntimeError("build(k) made nothing")
        try:
            info["shape"] = shape_facts(kit)  # before the studio lifts the machine onto the ground
        except Exception as e:
            info["shape_error"] = "%s: %s" % (type(e).__name__, e)
            traceback.print_exc()
        info.update(studio(kit, view))
        bpy.context.scene.render.filepath = out
        bpy.ops.render.render(write_still=True)
        info["ok"] = True
    except Exception:
        tb = traceback.extract_tb(sys.exc_info()[2])
        mine = [f for f in tb if f.filename == "build.py"]
        where = " (line %d: %s)" % (mine[-1].lineno, (mine[-1].line or "").strip()) if mine else ""
        info["error"] = "%s: %s%s" % (sys.exc_info()[0].__name__, sys.exc_info()[1], where)
        traceback.print_exc()
    info["warnings"] = sorted(set(kit.warnings))[:12]
    with open(info_path, "w") as f:
        json.dump(info, f)


main()
