"""Four studio still lifes for the mosaic page: a vase of dry stems, a mug and pencils, a
desk lamp, and plaster shapes."""
import math, os, random, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *
from mathutils import noise

random.seed(9)
out = args()[0]
which = args()[1]
setup(640, 640, samples=128, exposure=0.0)

paper = bumpy(mat("paper", (0.78, 0.77, 0.74), rough=0.8, spec=0.2), scale=60, strength=0.05)
table = bumpy(mat("table", (0.40, 0.39, 0.37), rough=0.7), scale=4, strength=0.1)
ceramic = mat("ceramic", (0.80, 0.80, 0.78), rough=0.18, coat=0.4)
coffee = mat("coffee", (0.03, 0.012, 0.005), rough=0.05)
black = mat("black", (0.02, 0.02, 0.02), rough=0.4)
graphite = mat("graphite", (0.05, 0.05, 0.05), metallic=0.6, rough=0.3)
wood = mat("wood", (0.55, 0.36, 0.18), rough=0.6)
plaster = bumpy(mat("plaster", (0.72, 0.71, 0.69), rough=0.92, spec=0.15), scale=40, strength=0.12)
metal = mat("metal", (0.35, 0.35, 0.36), metallic=1, rough=0.28)
warm = mat("warm", (1, 0.85, 0.6), emit=(1.0, 0.78, 0.5), strength=18)

box((30, 30, 0.2), (0, 0, -0.1), table)
box((30, 0.2, 20), (0, 6, 9), mat("wall", (0.30, 0.30, 0.29), rough=0.85))


def vase(x, y):
    """A turned stoneware vase with a few dry stems."""
    prof = [(0.0, 0.0), (0.46, 0.0), (0.62, 0.16), (0.72, 0.55), (0.66, 0.98), (0.40, 1.32), (0.22, 1.50), (0.22, 1.80), (0.28, 1.90), (0.20, 1.92), (0.18, 1.84)]
    bm = bmesh.new()
    n = 96
    rings = [[bm.verts.new((r * math.cos(2 * math.pi * i / n), r * math.sin(2 * math.pi * i / n), z)) for i in range(n)] for r, z in prof[1:]]
    for k in range(len(rings) - 1):
        for i in range(n):
            bm.faces.new((rings[k][i], rings[k][(i + 1) % n], rings[k + 1][(i + 1) % n], rings[k + 1][i]))
    ob = from_bmesh("vase", bm)
    ob.location = (x, y, 0.0)
    link(ob, bumpy(mat("clay", (0.32, 0.31, 0.29), rough=0.55, coat=0.2), scale=18, strength=0.18), smooth=True, subsurf=2)
    stem = mat("stem", (0.06, 0.045, 0.03), rough=0.9)
    bud = mat("bud", (0.55, 0.52, 0.45), rough=0.95)
    for k, (dx, dz) in enumerate(((-0.75, 2.0), (0.15, 2.35), (0.85, 1.75), (-0.2, 1.55))):
        base = Vector((x + dx * 0.08, y, 1.75))
        tip = Vector((x + dx, y + random.uniform(-0.25, 0.25), 1.75 + dz))
        mid = base.lerp(tip, 0.55) + Vector((-dx * 0.18, 0, 0.18))
        tube([base, mid, tip], 0.016, stem)
        for j in range(16):
            p = mid.lerp(tip, random.uniform(0.15, 1.05)) + Vector((random.gauss(0, 0.07), random.gauss(0, 0.07), random.gauss(0, 0.06)))
            tube([mid.lerp(tip, random.uniform(0.0, 0.9)), p], 0.006, stem)
            sphere(random.uniform(0.022, 0.045), p, bud, sub=2)


def pencil(a, b):
    a, b = Vector(a), Vector(b)
    d = (b - a).normalized()
    rod(a, b, 0.055, black, sides=6)
    tip = cyl(0.055, 0.22, b + d * 0.11, wood, radius2=0.012, sides=6)
    tip.rotation_mode = "QUATERNION"
    tip.rotation_quaternion = d.to_track_quat("Z", "Y")
    rod(a, a - d * 0.12, 0.057, metal, sides=12)
    rod(b + d * 0.20, b + d * 0.24, 0.012, graphite, sides=8)


def mug(x, y):
    cyl(0.62, 1.3, (x, y, 0.65), ceramic, sides=64, bevel=0.06)
    torus(0.56, 0.06, (x, y, 1.30), ceramic)
    cyl(0.53, 0.02, (x, y, 1.295), coffee, sides=64)
    torus(0.33, 0.085, (x + 0.70, y, 0.68), ceramic, rot=(math.pi / 2, 0, 0))


if which == "vase":
    vase(-0.1, 0.1)
    sphere(0.30, (1.15, -0.5, 0.30), plaster, sub=5)
    camera((0.3, -8.2, 3.0), (0.1, 0, 1.85), lens=74, fstop=0.5, focus=(-0.1, -0.5, 1.4))
elif which == "mug":
    mug(-0.35, 0.25)
    for k, a in enumerate((0.25, 0.42, -0.1)):
        y = -0.95 - 0.22 * k
        pencil((0.0 + k * 0.1, y, 0.06), (1.65 + k * 0.1, y + a, 0.06))
    for a in (0.18, -0.12):
        box((2.2, 2.9, 0.012), (0.9, -0.1, 0.006 + a * 0.02), paper, rot=(0, 0, a))
    camera((0.5, -5.8, 4.6), (0.15, -0.2, 0.45), lens=70, fstop=0.35, focus=(-0.35, -0.4, 0.9))
elif which == "lamp":
    cyl(0.75, 0.12, (0.9, 0.5, 0.06), black, bevel=0.04)
    rod((0.9, 0.5, 0.1), (1.45, 0.5, 1.75), 0.055, metal)
    sphere(0.11, (1.45, 0.5, 1.75), black)
    rod((1.45, 0.5, 1.75), (0.15, 0.2, 2.55), 0.055, metal)
    sphere(0.11, (0.15, 0.2, 2.55), black)
    shade = cyl(0.72, 0.75, (-0.22, 0.05, 2.33), black, radius2=0.26, sides=64)
    shade.rotation_euler = (math.radians(-6), math.radians(34), 0)
    bm = bmesh.new()
    bm.from_mesh(shade.data)
    bm.faces.ensure_lookup_table()
    low = [f for f in bm.faces if f.normal.z < -0.9]
    bmesh.ops.delete(bm, geom=low, context="FACES_ONLY")
    bm.to_mesh(shade.data)
    bm.free()
    sphere(0.2, (-0.32, 0.01, 2.15), warm)
    area((-0.45, -0.02, 1.95), (-1.1, -0.4, 0), power=60, size=0.4, color=(1.0, 0.82, 0.6))
    for k, (h, a) in enumerate(((0.20, 0.1), (0.16, -0.18), (0.14, 0.05))):
        z = sum((0.20, 0.16, 0.14)[:k]) + h / 2
        box((1.7, 1.2, h), (-0.9, -0.4, z), (paper, black, table)[k], rot=(0, 0, a), bevel=0.02)
    camera((-0.4, -7.6, 3.2), (0.05, 0.0, 1.35), lens=70, fstop=0.4, focus=(-0.2, 0, 1.8))
else:
    box((3.4, 2.0, 0.42), (0, 0.2, 0.21), plaster, bevel=0.02)
    sphere(0.66, (-0.72, -0.05, 1.08), plaster, sub=6)
    cyl(0.52, 1.55, (0.65, 0.45, 1.19), plaster, radius2=0.0, sides=96)
    box((0.72, 0.72, 0.72), (0.98, -0.42, 0.78), plaster, rot=(0, 0, 0.62), bevel=0.012)
    cyl(0.30, 1.25, (-1.45, 0.75, 1.05), plaster, sides=64, bevel=0.01)
    camera((0.3, -7.4, 3.4), (0, 0, 0.9), lens=72, fstop=0.6, focus=(-0.2, -0.4, 1.0))

world(color=(0.10, 0.10, 0.11), strength=0.8 if which != "lamp" else 0.25)
if which != "lamp":
    sun((-0.7, -0.45, 0.5), strength=3.6, angle=2.0)
    area((5, -3, 2), (0, 0, 0.5), power=40, size=3.0)
render(out)
