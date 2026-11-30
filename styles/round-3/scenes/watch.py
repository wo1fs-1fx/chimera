"""A watch movement in close-up: plate, bridges, toothed wheels, jewels, screws and a balance
with its hairspring. With a second argument it frames one of the detail views."""
import math, os, random, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *

random.seed(4)
out = args()[0]
view = int(args()[1]) if len(args()) > 1 else -1
setup(1600 if view < 0 else 640, 1100 if view < 0 else 480, samples=192 if view < 0 else 96, exposure=-0.1)

steel = bumpy(mat("steel", (0.42, 0.41, 0.40), metallic=1, rough=0.34, aniso=0.6), scale=60, strength=0.04)
plate = bumpy(mat("plate", (0.30, 0.29, 0.28), metallic=1, rough=0.42), scale=90, strength=0.10)
brass = bumpy(mat("brass", (0.78, 0.56, 0.24), metallic=1, rough=0.30), scale=120, strength=0.03)
gold = mat("gold", (0.92, 0.68, 0.30), metallic=1, rough=0.18)
ruby = mat("ruby", (0.55, 0.01, 0.04), rough=0.05, transmission=0.6, ior=1.76)
blued = mat("blued", (0.035, 0.06, 0.20), metallic=1, rough=0.22)
dark = mat("dark", (0.02, 0.02, 0.02), rough=0.4)


def stripes(m, scale=6.0, strength=0.18, angle=0.6):
    """Geneva stripes on a plate."""
    nt = m.node_tree
    p = nt.nodes["Principled BSDF"]
    coord = nt.nodes.new("ShaderNodeTexCoord")
    mapping = nt.nodes.new("ShaderNodeMapping")
    mapping.inputs["Rotation"].default_value[2] = angle
    wave = nt.nodes.new("ShaderNodeTexWave")
    wave.inputs["Scale"].default_value = scale
    wave.bands_direction = "X"
    bump = nt.nodes.new("ShaderNodeBump")
    bump.inputs["Strength"].default_value = strength
    nt.links.new(coord.outputs["Object"], mapping.inputs["Vector"])
    nt.links.new(mapping.outputs["Vector"], wave.inputs["Vector"])
    nt.links.new(wave.outputs["Color"], bump.inputs["Height"])
    nt.links.new(bump.outputs["Normal"], p.inputs["Normal"])
    return m


bridge_mat = stripes(mat("bridge", (0.48, 0.47, 0.45), metallic=1, rough=0.30))


def gear(r, teeth, thick, loc, m, spokes=5, hub=0.18, rot=0.0):
    pts = []
    for i in range(teeth):
        a0 = rot + 2 * math.pi * i / teeth
        step = 2 * math.pi / teeth
        for f, rr in ((0.0, r * 0.93), (0.18, r), (0.45, r), (0.62, r * 0.93)):
            a = a0 + f * step
            pts.append((rr * math.cos(a), rr * math.sin(a)))
    inner = r * 0.76
    rim = prism(pts, thick, loc, m, holes=[circle(inner, 96)], bevel=thick * 0.12)
    for k in range(spokes):
        a = rot + 2 * math.pi * k / spokes
        mid = (loc[0] + math.cos(a) * inner / 2, loc[1] + math.sin(a) * inner / 2, loc[2])
        box((inner * 1.02, r * 0.09, thick * 0.7), mid, m, rot=(0, 0, a), bevel=thick * 0.1)
    cyl(r * hub, thick * 1.5, loc, m, bevel=thick * 0.15)
    cyl(r * hub * 0.35, thick * 2.4, loc, steel, bevel=0.008)
    return rim


def jewel(loc, r=0.13):
    torus(r * 1.35, r * 0.32, loc, gold)
    sphere(r, loc, ruby, scale=(1, 1, 0.5))


def screw(loc, r=0.13, a=0.0):
    cyl(r, 0.07, loc, blued, bevel=0.02)
    box((r * 1.7, r * 0.22, 0.03), (loc[0], loc[1], loc[2] + 0.036), dark, rot=(0, 0, a))


# The main plate, with a fine perlage of shallow discs.
cyl(4.2, 0.5, (0, 0, -0.45), plate, sides=200, bevel=0.06)
for i in range(-14, 15):
    for j in range(-14, 15):
        x, y = i * 0.29 + (j % 2) * 0.145, j * 0.25
        if x * x + y * y < 3.9 ** 2:
            torus(0.13, 0.004, (x, y, -0.195), plate, nu=40, nv=6)

gear(1.45, 72, 0.16, (-1.35, 0.45, 0.02), brass, spokes=6)
gear(0.92, 54, 0.14, (0.55, 1.32, 0.16), brass, spokes=5, rot=0.2)
gear(0.62, 30, 0.13, (-0.05, -0.25, 0.30), steel, spokes=4)
gear(0.40, 16, 0.22, (-0.05, -0.25, 0.12), steel, spokes=3, rot=0.3)
gear(1.05, 60, 0.12, (1.75, -1.05, -0.02), brass, spokes=5, rot=0.1)
gear(0.55, 22, 0.20, (-2.55, -1.15, 0.0), steel, spokes=4)
gear(0.35, 14, 0.18, (2.65, 1.05, 0.05), brass, spokes=3)

# Bridges.
prism([(-3.3, 1.5), (-1.9, 2.75), (0.2, 3.15), (0.9, 2.55), (-0.2, 1.9), (-1.2, 1.55), (-2.1, 0.9), (-3.0, 0.65)],
      0.22, (0, 0, 0.42), bridge_mat, bevel=0.07)
prism([(1.0, 0.15), (2.0, 0.55), (3.3, 0.05), (3.45, -0.65), (2.85, -0.75), (2.1, -0.2), (1.25, -0.35)],
      0.2, (0, 0, 0.34), bridge_mat, bevel=0.07)
prism([(-2.6, -2.3), (-1.2, -2.0), (-0.35, -1.15), (0.25, -0.65), (0.35, -1.05), (-0.25, -1.75), (-0.9, -2.75), (-2.1, -3.05)],
      0.2, (0, 0, 0.3), bridge_mat, bevel=0.07)

for p in [(-2.65, 1.25, 0.56), (-0.35, 2.65, 0.56), (2.95, -0.35, 0.47), (1.45, 0.05, 0.47), (-1.95, -2.55, 0.43), (-0.55, -1.45, 0.43)]:
    screw(p, a=random.uniform(0, 3.1))
for p in [(-1.35, 0.45, 0.24), (0.55, 1.32, 0.36), (-0.05, -0.25, 0.47), (1.75, -1.05, 0.16), (-1.45, 2.1, 0.56), (2.25, 0.05, 0.47), (-1.2, -2.35, 0.43)]:
    jewel(p, 0.11 if p[2] < 0.45 else 0.13)

# The balance wheel and its hairspring.
centre = Vector((0.85, -2.25, 0.35))
torus(1.02, 0.075, centre, gold)
for k in range(3):
    a = 0.4 + 2 * math.pi * k / 3
    box((1.02, 0.07, 0.05), centre + Vector((math.cos(a) * 0.5, math.sin(a) * 0.5, 0)), gold, rot=(0, 0, a), bevel=0.015)
spiral = []
for i in range(0, 900, 6):
    t = math.radians(i * 2.6)
    r = 0.08 + 0.62 * i / 900
    spiral.append(centre + Vector((r * math.cos(t), r * math.sin(t), 0.09)))
tube(spiral, 0.008, steel)
cyl(0.11, 0.3, centre, steel, bevel=0.02)
jewel(centre + Vector((0, 0, 0.18)), 0.09)
for k in range(14):
    a = 2 * math.pi * k / 14
    cyl(0.05, 0.09, centre + Vector((math.cos(a) * 1.02, math.sin(a) * 1.02, 0.03)), gold, bevel=0.012)

world(hdri="interior", strength=0.25, rotation=1.2, visible=(0.004, 0.004, 0.004))
area((-5, 3, 4.5), (0, 0, 0), power=380, size=2.0, color=(1.0, 0.86, 0.66))
area((5.5, -2, 2.2), (0, 0, 0), power=150, size=1.0, color=(0.72, 0.82, 1.0))
area((1, 6, 1.2), (0, 1, 0), power=120, size=0.6, color=(1.0, 0.92, 0.8))

if view < 0:
    camera((2.6, -6.4, 5.6), (0.1, -0.45, 0.0), lens=72, fstop=0.12, focus=(0.4, -1.3, 0.35))
else:
    spots = [((-2.4, -0.9, 0.1), (-0.4, -1.8, 2.4)), ((0.85, -2.25, 0.4), (0.3, -0.4, 3.0)), ((0.2, 1.0, 0.25), (1.4, -1.6, 2.0)),
             ((1.0, -1.05, 0.1), (-1.1, -0.9, 1.7)), ((-2.6, 1.3, 0.55), (1.0, -1.7, 1.9)), ((2.75, -0.4, 0.45), (0.9, -1.5, 1.6))]
    tgt, off = spots[view % len(spots)]
    camera(Vector(tgt) + Vector(off), tgt, lens=85, fstop=0.09)
render(out)
