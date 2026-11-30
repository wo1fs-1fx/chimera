"""A survey drone, made here: hovering over a misty ploughed field at dawn ("hero"), its camera
in close-up on black ("close"), or straight down over the furrows ("field")."""
import math, os, random, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *

random.seed(7)
out = args()[0]
shot = args()[1] if len(args()) > 1 else "hero"
size = {"hero": (1800, 900), "close": (1000, 800), "field": (900, 600)}[shot]
setup(*size, samples=128 if shot != "hero" else 160, exposure=0.0)

black = bumpy(mat("black", (0.016, 0.016, 0.017), rough=0.48), scale=220, strength=0.06)
gloss = mat("carbon", (0.018, 0.018, 0.02), rough=0.22, coat=0.6, coat_rough=0.1)
metal = mat("metal", (0.10, 0.10, 0.11), metallic=1, rough=0.34)
silver = mat("silver", (0.55, 0.55, 0.56), metallic=1, rough=0.28)
rubber = mat("rubber", (0.01, 0.01, 0.01), rough=0.75)
glass = mat("lens", (0.003, 0.004, 0.006), rough=0.02, ior=1.7, coat=1.0, coat_rough=0.0)
led = mat("led", (0.8, 0.02, 0.0), emit=(1.0, 0.05, 0.02), strength=12)
tank = mat("tank", (0.05, 0.05, 0.055), rough=0.35, coat=0.3)


def blade(centre, angle, length=1.45, pitch=0.16):
    """One propeller blade: a tapered planform, twisted a little."""
    prof = [(0.06, 0.05), (0.25, 0.10), (0.55, 0.11), (0.95, 0.085), (1.25, 0.055), (1.0, 0.02)]
    top = [(length * x, w) for x, w in prof[:-1]] + [(length, 0.012)]
    bottom = [(length, -0.012)] + [(length * x, -w * 0.72) for x, w in reversed(prof[:-1])]
    ob = prism(top + bottom, 0.012, centre, gloss, rot=(pitch, 0, angle), bevel=0.004)
    return ob


def drone(origin=(0, 0, 0), tilt=(0, 0, 0)):
    before = set(bpy.context.scene.collection.all_objects) | set(bpy.context.collection.objects)
    _build(origin)
    made = [ob for ob in bpy.context.collection.objects if ob not in before]
    pivot = empty(origin)
    bpy.context.view_layer.update()
    for ob in made:
        if ob is not pivot:
            ob.parent = pivot
            ob.matrix_parent_inverse = pivot.matrix_world.inverted()
    pivot.rotation_euler = tilt
    return pivot


def _build(origin):
    o = Vector(origin)

    def P(x, y, z):
        return o + Vector((x, y, z))

    box((1.75, 1.05, 0.46), P(0, 0, 0), black, bevel=0.17, segments=6)
    box((1.2, 0.74, 0.24), P(-0.08, 0, 0.30), gloss, bevel=0.11, segments=5)
    box((0.55, 0.62, 0.30), P(0.98, 0, -0.02), black, bevel=0.13, segments=5)  # nose
    for k in range(6):  # cooling slots
        box((0.035, 0.36, 0.02), P(-0.42 + k * 0.1, 0, 0.425), rubber)
    for s in (-1, 1):
        box((0.9, 0.02, 0.07), P(-0.05, s * 0.54, 0.03), silver)
        sphere(0.03, P(1.24, s * 0.21, 0.02), led, sub=2)
    # GPS mast
    rod(P(-0.62, 0, 0.42), P(-0.62, 0, 0.72), 0.025, metal)
    cyl(0.19, 0.07, P(-0.62, 0, 0.75), black, bevel=0.03)
    # arms, motors and propellers
    for k, (sx, sy) in enumerate(((1, 1), (1, -1), (-1, 1), (-1, -1))):
        a = P(sx * 0.70, sy * 0.40, 0.03)
        b = P(sx * 1.72, sy * 1.52, 0.10)
        rod(a, b, 0.085, gloss)
        mid = a.lerp(b, 0.22)
        box((0.26, 0.2, 0.19), mid, black, rot=(0, 0, math.atan2(sy * 1.12, sx * 1.02)), bevel=0.05)
        cyl(0.2, 0.26, b + Vector((0, 0, 0.08)), metal, bevel=0.03)
        cyl(0.21, 0.05, b + Vector((0, 0, -0.07)), black, bevel=0.015)
        cyl(0.13, 0.08, b + Vector((0, 0, 0.25)), black, bevel=0.025)
        for i in range(12):
            t = 2 * math.pi * i / 12
            box((0.012, 0.03, 0.16), b + Vector((0.2 * math.cos(t), 0.2 * math.sin(t), 0.08)), rubber, rot=(0, 0, t))
        hub = b + Vector((0, 0, 0.30))
        cyl(0.05, 0.1, hub, silver, bevel=0.012)
        ang = [0.35, 1.9, 2.6, 0.9][k]
        blade(hub, ang)
        blade(hub, ang + math.pi)
        cyl(0.035, 0.03, b + Vector((0, 0, -0.12)), led if sx > 0 else silver, sides=16)
    # tank, boom and nozzles
    box((1.05, 0.86, 0.50), P(-0.12, 0, -0.50), tank, bevel=0.2, segments=6)
    cyl(0.12, 0.08, P(-0.45, 0.25, -0.21), metal, bevel=0.02)
    rod(P(-0.35, -1.25, -0.80), P(-0.35, 1.25, -0.80), 0.03, metal)
    for y in (-1.25, -0.85, 0.85, 1.25):
        cyl(0.05, 0.12, P(-0.35, y, -0.87), black, bevel=0.012)
        cyl(0.025, 0.05, P(-0.35, y, -0.95), silver)
    # landing gear
    for s in (-1, 1):
        rod(P(0.45, s * 0.42, -0.2), P(0.55, s * 0.78, -1.08), 0.04, gloss)
        rod(P(-0.55, s * 0.42, -0.2), P(-0.62, s * 0.78, -1.08), 0.04, gloss)
        rod(P(0.95, s * 0.78, -1.10), P(-0.95, s * 0.78, -1.10), 0.055, rubber)
    # gimbal and camera
    rod(P(0.92, 0, -0.18), P(0.92, 0, -0.42), 0.05, metal)
    box((0.08, 0.62, 0.07), P(0.92, 0, -0.42), metal, bevel=0.02)
    for s in (-1, 1):
        box((0.07, 0.07, 0.30), P(0.92, s * 0.30, -0.58), metal, bevel=0.02)
        cyl(0.07, 0.05, P(0.92, s * 0.34, -0.62), black, rot=(math.pi / 2, 0, 0), bevel=0.01)
    box((0.40, 0.48, 0.36), P(0.95, 0, -0.62), black, bevel=0.09, segments=5)
    cyl(0.155, 0.14, P(1.22, 0, -0.62), black, rot=(0, math.pi / 2, 0), bevel=0.015)
    torus(0.13, 0.022, P(1.30, 0, -0.62), silver, rot=(0, math.pi / 2, 0))
    torus(0.095, 0.012, P(1.29, 0, -0.62), metal, rot=(0, math.pi / 2, 0))
    sphere(0.09, P(1.265, 0, -0.62), glass, scale=(0.45, 1, 1))
    cyl(0.05, 0.06, P(1.17, 0.17, -0.50), glass, rot=(0, math.pi / 2, 0))
    # cables
    tube([P(0.8, 0.2, -0.24), P(1.02, 0.36, -0.40), P(0.98, 0.33, -0.56)], 0.012, rubber)
    tube([P(-0.7, 0.45, 0.06), P(-1.0, 0.75, -0.06), P(-1.35, 1.1, 0.02)], 0.014, rubber)


def field(far=60.0, res=420, furrow=0.085):
    """Ploughed earth: furrows running away from the camera, with clods."""
    from mathutils import noise
    bm = bmesh.new()
    n = res
    verts = []
    for j in range(n + 1):
        row = []
        for i in range(n + 1):
            x = (i / n - 0.5) * far
            y = (j / n - 0.25) * far
            z = furrow * math.sin((x + 0.35 * y) * 7.5)
            z += 0.05 * noise.noise(Vector((x * 2.3, y * 2.3, 0.0))) + 0.025 * noise.noise(Vector((x * 9, y * 9, 1.0)))
            z += 0.35 * noise.noise(Vector((x * 0.08, y * 0.08, 2.0)))
            row.append(bm.verts.new((x, y, z)))
        verts.append(row)
    for j in range(n):
        for i in range(n):
            bm.faces.new((verts[j][i], verts[j][i + 1], verts[j + 1][i + 1], verts[j + 1][i]))
    ob = from_bmesh("field", bm)
    soil = bumpy(mat("soil", (0.055, 0.042, 0.03), rough=0.95, spec=0.2), scale=6, strength=0.5)
    nt = soil.node_tree
    coord = nt.nodes.new("ShaderNodeTexCoord")
    patches = nt.nodes.new("ShaderNodeTexNoise")
    patches.inputs["Scale"].default_value = 0.22
    patches.inputs["Detail"].default_value = 6.0
    ramp = nt.nodes.new("ShaderNodeValToRGB")
    ramp.color_ramp.elements[0].position, ramp.color_ramp.elements[0].color = 0.42, (0.03, 0.023, 0.017, 1)
    ramp.color_ramp.elements[1].position, ramp.color_ramp.elements[1].color = 0.62, (0.11, 0.085, 0.06, 1)
    nt.links.new(coord.outputs["Object"], patches.inputs["Vector"])
    nt.links.new(patches.outputs["Fac"], ramp.inputs["Fac"])
    nt.links.new(ramp.outputs["Color"], nt.nodes["Principled BSDF"].inputs["Base Color"])
    return link(ob, soil, smooth=True)


def sky(top=(0.16, 0.17, 0.19), horizon=(0.62, 0.63, 0.64), strength=1.0):
    w = bpy.data.worlds.new("sky")
    bpy.context.scene.world = w
    w.use_nodes = True
    nt = w.node_tree
    bg = nt.nodes["Background"]
    bg.inputs["Strength"].default_value = strength
    coord = nt.nodes.new("ShaderNodeTexCoord")
    sep = nt.nodes.new("ShaderNodeSeparateXYZ")
    ramp = nt.nodes.new("ShaderNodeValToRGB")
    ramp.color_ramp.elements[0].position = 0.0
    ramp.color_ramp.elements[0].color = (*horizon, 1)
    ramp.color_ramp.elements[1].position = 0.35
    ramp.color_ramp.elements[1].color = (*top, 1)
    clouds = nt.nodes.new("ShaderNodeTexNoise")
    clouds.inputs["Scale"].default_value = 3.0
    clouds.inputs["Detail"].default_value = 8.0
    stretch = nt.nodes.new("ShaderNodeMapping")
    stretch.inputs["Scale"].default_value = (1, 1, 4)
    mix = nt.nodes.new("ShaderNodeMix")
    mix.data_type = "RGBA"
    mix.blend_type = "MULTIPLY"
    mix.inputs["Factor"].default_value = 0.6
    scale = nt.nodes.new("ShaderNodeMapRange")
    scale.inputs["From Min"].default_value = 0.35
    scale.inputs["From Max"].default_value = 0.7
    scale.inputs["To Min"].default_value = 0.55
    scale.inputs["To Max"].default_value = 1.35
    nt.links.new(coord.outputs["Generated"], sep.inputs["Vector"])
    nt.links.new(sep.outputs["Z"], ramp.inputs["Fac"])
    nt.links.new(coord.outputs["Generated"], stretch.inputs["Vector"])
    nt.links.new(stretch.outputs["Vector"], clouds.inputs["Vector"])
    nt.links.new(clouds.outputs["Fac"], scale.inputs["Value"])
    nt.links.new(ramp.outputs["Color"], mix.inputs["A"])
    nt.links.new(scale.outputs["Result"], mix.inputs["B"])
    nt.links.new(mix.outputs["Result"], bg.inputs["Color"])


def treeline(y=34.0, n=520):
    """A far line of trees and a ridge behind it, to give the dawn some depth."""
    dark = mat("trees", (0.02, 0.022, 0.02), rough=1.0, spec=0.0)
    for i in range(n):
        x = random.uniform(-55, 55)
        h = random.uniform(0.35, 1.25) * (1.4 if math.sin(x * 0.21) > 0.4 else 1.0)
        sphere(h * 0.55, (x, y + random.uniform(-2, 3), h * 0.45), dark, scale=(random.uniform(0.6, 1.1), 1, 1.25), sub=2)
    from mathutils import noise
    ridge = [(-70, -1.0)]
    for i in range(281):
        x = -70 + i * 0.5
        ridge.append((x, 2.2 + 2.6 * noise.noise(Vector((x * 0.045, 0.3, 0.0))) + 0.35 * noise.noise(Vector((x * 0.6, 1.0, 0.0)))))
    ridge.append((70, -1.0))
    prism(ridge, 0.4, (0, y + 16, 0.4), mat("ridge", (0.06, 0.065, 0.07), rough=1.0, spec=0.0), rot=(math.pi / 2, 0, 0))


if shot == "hero":
    drone((1.35, 0.2, 2.65), tilt=(math.radians(4), math.radians(5), math.radians(-6)))
    field(furrow=0.13)
    treeline()
    sky(top=(0.10, 0.11, 0.13), horizon=(0.72, 0.72, 0.73))
    fog((120, 30, 1.8), (0, 30, 0.4), 0.10)
    sun((-0.85, 0.35, 0.16), strength=4.5, color=(1.0, 0.90, 0.80), angle=1.0)
    area((-3.0, -4.0, 5.0), (1.7, 0.2, 2.6), power=110, size=2.5)
    area((7.0, 2.5, 3.4), (1.7, 0.2, 2.6), power=420, size=1.2, color=(0.85, 0.9, 1.0))
    camera((7.4, -9.0, 2.0), (-0.55, 0.6, 2.25), lens=52, fstop=1.0, focus=(2.2, -0.3, 2.3))
elif shot == "close":
    drone((0, 0, 0))
    world(color=(0.004, 0.004, 0.004))
    area((2.6, 1.9, 0.5), (0.9, 0, -0.6), power=160, size=0.4)
    area((1.2, -1.9, 0.9), (1.0, 0, -0.55), power=70, size=0.8)
    area((3.0, -0.4, 1.4), (1.2, 0, -0.6), power=26, size=0.25)
    area((-1.6, -0.6, 2.2), (0.4, 0, -0.2), power=200, size=0.9, color=(0.9, 0.92, 1.0))
    area((1.6, 0.3, -1.9), (1.0, 0, -0.6), power=18, size=1.5)
    camera((3.35, -1.7, -0.2), (0.95, 0.0, -0.48), lens=72, fstop=0.42, focus=(1.30, -0.12, -0.62))
else:
    field(far=40, res=600, furrow=0.11)
    drone((1.2, -0.4, 6.0), tilt=(0, 0, math.radians(32)))
    sky()
    sun((-0.42, -0.24, 0.6), strength=4.0, angle=0.6)
    camera((0, 0, 22), (0.0, 0.001, 0), lens=60)
render(out)
