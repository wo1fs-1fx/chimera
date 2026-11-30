"""A two-storey glass pavilion at dusk beside a still pool."""
import math, os, random, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *
from pavilion_geo import boxes

random.seed(5)
out = args()[0]
setup(900, 1150, samples=192, exposure=0.15)

concrete = bumpy(mat("concrete", (0.42, 0.41, 0.39), rough=0.75), scale=12, strength=0.08)
stone = mat("stone", (0.23, 0.22, 0.20), rough=0.6)
steel = mat("steel", (0.05, 0.05, 0.055), metallic=0.8, rough=0.35)
wood = mat("wood", (0.24, 0.12, 0.055), rough=0.55)
cloth = mat("cloth", (0.12, 0.11, 0.10), rough=0.9)
glass = mat("glass", (0.75, 0.82, 0.86), rough=0.0, transmission=1.0, ior=1.05)
water = mat("water", (0.004, 0.008, 0.012), rough=0.03, ior=1.33, spec=0.8)
ground = bumpy(mat("ground", (0.05, 0.047, 0.042), rough=0.95), scale=3, strength=0.3)
warm = mat("warm", (1.0, 0.78, 0.5), emit=(1.0, 0.68, 0.38), strength=4.0)
looks = {"slab": concrete, "step": stone, "column": steel, "solid": wood, "mullion": steel,
         "glass": glass, "stair": stone, "furniture": cloth}
for kind, c, s in boxes():
    box(s, c, looks[kind], bevel=0.012 if kind in ("slab", "step") else 0.0)

for x in (-4.0, -1.6, 0.4, 3.6):  # lights in the ceilings
    box((0.9, 1.6, 0.02), (x, 0.4, 3.69), warm)
    area((x, 0.4, 3.5), (x, 0.4, 0), power=55, size=1.0, color=(1.0, 0.68, 0.4))
box((3.0, 1.2, 0.02), (-2.6, 0.4, 5.37), warm)
area((-2.6, 0.4, 5.2), (-2.6, 0.4, 4), power=30, size=1.0, color=(1.0, 0.7, 0.42))

box((19, 4.6, 0.04), (-0.5, -7.9, 0.03), water)
box((90, 90, 0.1), (0, 10, -0.05), ground)
leaf = mat("leaf", (0.012, 0.022, 0.014), rough=0.9, spec=0.1)
trunk = mat("trunk", (0.04, 0.03, 0.025), rough=0.9)


def tree(x, y, h):
    rod((x, y, 0), (x, y, h * 0.6), 0.1, trunk)
    for _ in range(9):
        c = Vector((x + random.gauss(0, h * 0.11), y + random.gauss(0, h * 0.08), h * 0.66 + random.gauss(0, h * 0.10)))
        rod((x, y, h * 0.45), c, 0.035, trunk, sides=8)
        for _ in range(260):
            p = c + Vector((random.gauss(0, h * 0.045), random.gauss(0, h * 0.045), random.gauss(0, h * 0.03)))
            sphere(random.uniform(0.012, 0.022) * h, p, leaf, scale=(1.4, 1.4, 0.5), sub=1)


for x, y, h in ((9.0, 2.5, 6.5), (11.0, -1.0, 5.0), (-9.5, 5.0, 7.0), (7.2, 6.5, 5.5), (-6.0, 8.5, 5.0), (13, 7, 7.5)):
    tree(x, y, h)


def dusk():
    w = bpy.data.worlds.new("dusk")
    bpy.context.scene.world = w
    w.use_nodes = True
    nt = w.node_tree
    bg = nt.nodes["Background"]
    coord = nt.nodes.new("ShaderNodeTexCoord")
    sep = nt.nodes.new("ShaderNodeSeparateXYZ")
    ramp = nt.nodes.new("ShaderNodeValToRGB")
    els = ramp.color_ramp.elements
    els[0].position, els[0].color = 0.0, (0.85, 0.36, 0.16, 1)
    els[1].position, els[1].color = 0.09, (0.52, 0.36, 0.34, 1)
    for pos, col in ((0.22, (0.17, 0.24, 0.38, 1)), (0.65, (0.018, 0.035, 0.09, 1))):
        e = els.new(pos)
        e.color = col
    nt.links.new(coord.outputs["Generated"], sep.inputs["Vector"])
    nt.links.new(sep.outputs["Z"], ramp.inputs["Fac"])
    nt.links.new(ramp.outputs["Color"], bg.inputs["Color"])
    bg.inputs["Strength"].default_value = 0.95


dusk()
sun((-0.2, -0.9, 0.12), strength=0.6, color=(1.0, 0.55, 0.32), angle=4.0)
camera((-12.6, -14.6, 2.05), (-1.3, -0.4, 3.05), lens=39, shift=(0.0, 0.02))
render(out)
