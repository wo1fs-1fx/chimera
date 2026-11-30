"""A racing helmet with a split livery, on a dark red podium."""
import math, os, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *

out = args()[0]
setup(1600, 950, samples=160, exposure=0.0)

white = mat("white", (0.8, 0.8, 0.8), rough=0.25, coat=0.6)


def livery():
    """Gloss black with a red sweep, a pin line and a white centre stripe, drawn in the
    material so its edges stay sharp."""
    m = mat("paint", (0.01, 0.01, 0.012), rough=0.17, coat=1.0, coat_rough=0.03)
    nt = m.node_tree
    xyz = nt.nodes.new("ShaderNodeSeparateXYZ")
    nt.links.new(nt.nodes.new("ShaderNodeTexCoord").outputs["Object"], xyz.inputs["Vector"])

    def op(kind, a, b=None):
        n = nt.nodes.new("ShaderNodeMath")
        n.operation = kind
        for i, v in enumerate((a, b)):
            if v is None:
                continue
            if isinstance(v, (int, float)):
                n.inputs[i].default_value = v
            else:
                nt.links.new(v, n.inputs[i])
        return n.outputs[0]

    x, y, z = xyz.outputs["X"], xyz.outputs["Y"], xyz.outputs["Z"]
    sweep = op("SUBTRACT", z, op("MULTIPLY", y, 0.55))

    def band(lo, hi):
        return op("MULTIPLY", op("GREATER_THAN", sweep, lo), op("LESS_THAN", sweep, hi))

    red_mask = op("MAXIMUM", op("MAXIMUM", band(-0.62, -0.22), band(-0.14, -0.10)), band(0.01, 0.06))
    stripe = op("MULTIPLY", op("LESS_THAN", op("ABSOLUTE", x), 0.07),
                op("MULTIPLY", op("GREATER_THAN", z, 0.3), op("LESS_THAN", y, 0.7)))

    def mix(fac, a, b):
        n = nt.nodes.new("ShaderNodeMix")
        n.data_type = "RGBA"
        nt.links.new(fac, n.inputs["Factor"])
        for name, v in (("A", a), ("B", b)):
            sock = [s for s in n.inputs if s.name == name and s.type == "RGBA"][0]
            if isinstance(v, tuple):
                sock.default_value = (*v, 1)
            else:
                nt.links.new(v, sock)
        return [s for s in n.outputs if s.type == "RGBA"][0]

    colour = mix(stripe, mix(red_mask, (0.008, 0.008, 0.01), (0.55, 0.01, 0.01)), (0.78, 0.78, 0.76))
    nt.links.new(colour, nt.nodes["Principled BSDF"].inputs["Base Color"])
    return m


paint = livery()
visor = mat("visor", (0.20, 0.08, 0.06), metallic=1.0, rough=0.04, coat=1.0)
trim = mat("trim", (0.012, 0.012, 0.012), rough=0.55)
vent = mat("vent", (0.04, 0.04, 0.045), metallic=0.7, rough=0.3)
metal = mat("metal", (0.45, 0.45, 0.47), metallic=1, rough=0.25)


def shape(d):
    """A point of a unit sphere pushed into a helmet: long, with a chin bar and a flat neck."""
    x, y, z = d
    x *= 0.93
    y *= 1.12
    front = max(0.0, -y)
    if z < -0.15:
        k = min(1.0, (-0.15 - z) / 0.6)
        y -= 0.16 * k * front
        x *= 1.0 - 0.10 * k * (1 if y > 0 else 0.4)
    if y > 0 and z > 0:
        z *= 1.0 - 0.05 * y
    if z < -0.74:
        z = -0.74 - (z + 0.74) * 0.06
    return Vector((x, y, z))


def visor_band(d):
    x, y, z = d
    top = 0.36 - 0.10 * (x * x)
    bottom = -0.12 + 0.16 * (x * x)
    return y < -0.36 and bottom < z < top


bm = uvsphere(1.0, 256, 192)
for v in bm.verts:
    v.co = shape(v.co.normalized())
shell = from_bmesh("shell", bm)
for m in (paint, visor):
    shell.data.materials.append(m)
for p in shell.data.polygons:
    p.material_index = 1 if visor_band(p.center.normalized()) else 0
    p.use_smooth = True
bpy.context.collection.objects.link(shell)


def on_shell(a, z, lift=1.012):
    r = math.sqrt(max(0.0, 1 - z * z))
    return shape(Vector((math.sin(a) * r, -math.cos(a) * r, z))) * lift


def rim(fn, a0, a1, radius=0.022, m=trim, n=60):
    pts = [on_shell(a0 + (a1 - a0) * i / n, fn(a0 + (a1 - a0) * i / n)) for i in range(n + 1)]
    tube(pts, radius, m)


edge = 1.15
rim(lambda a: 0.37 - 0.10 * math.sin(a) ** 2, -edge, edge)
rim(lambda a: -0.13 + 0.16 * math.sin(a) ** 2, -edge, edge)
rim(lambda a: -0.735, -math.pi, math.pi, radius=0.05, n=120)
for s in (-1, 1):
    p = on_shell(s * 1.22, 0.13, 1.02)
    cyl(0.13, 0.07, p, vent, rot=(0, math.pi / 2, s * 0.35), bevel=0.025)
    cyl(0.045, 0.09, p, metal, rot=(0, math.pi / 2, s * 0.35), bevel=0.01)
for i, x in enumerate((-0.2, 0.2)):
    p = on_shell(x * 0.9, 0.84, 0.995)
    box((0.11, 0.30, 0.04), p, vent, rot=(math.radians(-28), 0, x * 0.5), bevel=0.018)
for k in range(3):
    p = on_shell(0.0, -0.40 - 0.07 * k, 1.01)
    box((0.36 - 0.05 * k, 0.03, 0.028), p, vent, bevel=0.01)

helmet = [ob for ob in bpy.context.collection.objects]
pivot = empty((0, 0, 0))
for ob in helmet:
    ob.parent = pivot
pivot.rotation_euler = (math.radians(-4), 0, math.radians(-34))
pivot.location = (0, 0, 0.98)

stage = mat("stage", (0.040, 0.002, 0.003), rough=0.36, coat=0.3)
lip = mat("lip", (0.16, 0.008, 0.008), rough=0.3, coat=0.5)
box((4.4, 2.4, 0.40), (0, 0.15, -0.03), stage, bevel=0.06)
box((4.42, 2.42, 0.035), (0, 0.15, 0.175), lip, bevel=0.015)
floor = mat("floor", (0.018, 0.001, 0.002), rough=0.4)
box((40, 30, 0.1), (0, 5, -0.6), floor)
for r, y, z, s in ((5.2, 6.5, -2.4, 0.9), (3.0, 5.5, -1.9, 0.6)):
    torus(r, s, (0, y, z), mat("arc%d" % int(r), (0.045, 0.002, 0.003), rough=0.7), rot=(math.pi / 2, 0, 0), nu=128)

world(color=(0.004, 0.0003, 0.0005))
area((3.6, -4.0, 3.6), (0, 0, 1), power=95, size=2.4)
area((-3.4, 1.6, 2.4), (0, 0, 1), power=260, size=0.7, color=(1.0, 0.16, 0.10))
area((2.6, 2.4, 2.0), (0, 0, 1), power=170, size=0.6, color=(1.0, 0.45, 0.35))
area((0, -0.5, 4.4), (0, 0, 0.6), power=70, size=1.6)
area((0, 3.5, -0.2), (0, 6, 0), power=60, size=3.0, color=(1.0, 0.1, 0.08))
camera((0, -10.4, 2.9), (0, 0.0, 1.42), lens=70, fstop=1.2, focus=(0.3, -0.9, 1.0))
render(out)
