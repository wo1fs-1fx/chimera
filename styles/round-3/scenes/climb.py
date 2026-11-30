"""A climbing wall: grey plywood panels with their bolt grid, and holds in black, grey and a
few acid-lime ones, lit hard from one side."""
import math, os, random, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *
from mathutils import noise

random.seed(11)
out = args()[0]
setup(1000, 1150, samples=128, exposure=0.0)

wall = bumpy(mat("wall", (0.20, 0.20, 0.195), rough=0.75, spec=0.3), scale=30, strength=0.25)
seam = mat("seam", (0.02, 0.02, 0.02), rough=0.9)
bolt = mat("bolt", (0.03, 0.03, 0.032), metallic=0.6, rough=0.4)
tape = mat("tape", (0.85, 0.85, 0.82), rough=0.6)
LIME = bumpy(mat("lime", (0.55, 0.80, 0.015), rough=0.62), scale=26, strength=0.55)
INK = bumpy(mat("ink", (0.018, 0.018, 0.019), rough=0.6), scale=26, strength=0.55)
ASH = bumpy(mat("ash", (0.42, 0.42, 0.41), rough=0.7), scale=26, strength=0.55)
CHALK = mat("chalk", (0.82, 0.82, 0.80), rough=0.95)

# The wall, facing -Y.
box((14, 0.4, 16), (0, 0.2, 0), wall)
for x in (-3.65, 0.0, 3.65):
    box((0.035, 0.05, 16), (x, -0.005, 0), seam)
for z in (-2.9, 1.6, 6.1):
    box((14, 0.05, 0.035), (0, -0.005, z), seam)
for i in range(-14, 15):
    for j in range(-16, 17):
        x, z = i * 0.46 + 0.23, j * 0.46 + 0.1
        cyl(0.03, 0.004, (x, -0.001, z), bolt, rot=(math.pi / 2, 0, 0), sides=12)


def hold(centre, w, h, depth, m, squash=0.0, seed=0, rot=0.0):
    """A lumpy, faceted grip bolted to the wall."""
    bm = bmesh.new()
    bmesh.ops.create_icosphere(bm, subdivisions=6, radius=1.0)
    for v in bm.verts:
        d = v.co.normalized()
        n = noise.noise(d * 1.25 + Vector((seed, 0, 0))) * 0.30 + noise.noise(d * 3.0 + Vector((0, seed, 0))) * 0.035
        v.co = d * (1.0 + n)
        if v.co.y > 0:
            v.co.y *= 0.05  # flat against the wall
        if squash and v.co.z > 0.0:  # a rounded lip on top
            t = min(1.0, v.co.z / 0.6)
            t = t * t * (3 - 2 * t) * squash
            v.co.z *= 1.0 - t
            v.co.y -= t * 0.35 * max(0.0, -v.co.y)
    bmesh.ops.scale(bm, vec=(w, depth, h), verts=bm.verts)
    ob = from_bmesh("hold", bm)
    ob.location = (centre[0], -0.0, centre[1])
    ob.rotation_euler = (0, rot, 0)
    link(ob, m, smooth=True)
    cyl(min(w, h) * 0.16, 0.05, (centre[0], -depth * (0.98 - squash * 0.2), centre[1]), seam, rot=(math.pi / 2, 0, 0), sides=16)
    for k in range(int(40 * w * h)):  # chalk dust on the lip
        a, b = random.uniform(-0.7, 0.7), random.uniform(0.3, 0.85)
        sphere(random.uniform(0.006, 0.018), (centre[0] + a * w, -depth * (0.62 - 0.4 * abs(a)) - 0.02, centre[1] + b * h * 0.8), CHALK, sub=1)


placed = [
    ((-1.35, 1.75), 0.75, 0.48, 0.55, LIME, 0.35, -0.3),
    ((0.95, 0.35), 0.95, 0.55, 0.70, INK, 0.45, 0.25),
    ((-0.55, -0.85), 0.48, 0.62, 0.42, ASH, 0.2, 0.6),
    ((1.75, 2.55), 0.45, 0.34, 0.33, INK, 0.25, -0.5),
    ((-2.35, -0.05), 0.55, 0.40, 0.38, INK, 0.3, 0.15),
    ((0.15, 3.25), 0.62, 0.36, 0.40, ASH, 0.4, 0.05),
    ((1.55, -1.85), 0.66, 0.46, 0.48, LIME, 0.3, -0.8),
    ((-1.75, -2.45), 0.80, 0.52, 0.55, ASH, 0.35, 0.3),
    ((2.85, 0.95), 0.36, 0.52, 0.30, ASH, 0.1, 0.9),
    ((-2.85, 3.05), 0.42, 0.30, 0.28, INK, 0.2, -0.2),
    ((0.25, -3.35), 0.50, 0.34, 0.34, INK, 0.3, 0.4),
]
for k, (c, w, h, d, m, sq, r) in enumerate(placed):
    hold(c, w, h, d, m, squash=sq, seed=k * 3.7, rot=r)
for x, z, a in ((-0.95, 2.45, 0.2), (1.35, -0.45, -0.4), (-2.6, 0.75, 0.9)):
    box((0.42, 0.012, 0.07), (x, -0.012, z), tape, rot=(0, a, 0))

world(color=(0.015, 0.015, 0.018))
sun((-0.75, -0.55, 0.55), strength=4.2, color=(1.0, 0.95, 0.9), angle=3.0)
area((4.0, -3.5, -2.0), (0, 0, 0), power=80, size=4.0, color=(0.6, 0.7, 1.0))
camera((0.9, -11.5, -0.9), (0.0, 0.0, 0.25), lens=68, fstop=0.35, focus=(0.9, -0.7, 0.35))
render(out)
