"""The job site around the machine in the renders that become photos: gravel ground with loose
stones, gravel, sand and soil heaps, concrete pipes, a site container, an earth bank, a tree line
and an overcast sky. Everything stands behind the machine as the camera sees it, placed by where it
falls across the picture, so a small machine and a large one get the same view. The shape check
never sees any of it: it reads the parts before the studio is built."""
import math
import random

import bmesh
import bpy
from mathutils import Matrix, Vector, noise


def surface(name, dark, light, patch=0.6, grain=15.0, bump=0.6, depth=0.04, rough=0.95):
    """A matt surface of two colours in patches, rough with small stones."""
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    nt = m.node_tree
    p = nt.nodes["Principled BSDF"]
    p.inputs["Roughness"].default_value = rough
    coord = nt.nodes.new("ShaderNodeTexCoord")
    patches = nt.nodes.new("ShaderNodeTexNoise")
    patches.inputs["Scale"].default_value = patch
    patches.inputs["Detail"].default_value = 9.0
    patches.inputs["Roughness"].default_value = 0.65
    ramp = nt.nodes.new("ShaderNodeValToRGB")
    for element, at, colour in zip(ramp.color_ramp.elements, (0.4, 0.6), (dark, light)):
        element.position, element.color = at, (*colour, 1)
    grit = nt.nodes.new("ShaderNodeTexVoronoi")
    grit.inputs["Scale"].default_value = grain
    rise = nt.nodes.new("ShaderNodeBump")
    rise.inputs["Strength"].default_value = bump
    rise.inputs["Distance"].default_value = depth
    nt.links.new(coord.outputs["Object"], patches.inputs["Vector"])
    nt.links.new(coord.outputs["Object"], grit.inputs["Vector"])
    nt.links.new(patches.outputs[0], ramp.inputs[0])
    nt.links.new(ramp.outputs[0], p.inputs["Base Color"])
    nt.links.new(grit.outputs[0], rise.inputs["Height"])
    nt.links.new(rise.outputs["Normal"], p.inputs["Normal"])
    return m


def add(scene, bm, mat, name, at=(0, 0, 0), turn=0.0, smooth=False):
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    for poly in mesh.polygons:
        poly.use_smooth = smooth
    mesh.materials.append(mat)
    ob = bpy.data.objects.new(name, mesh)
    ob.location, ob.rotation_euler = at, (0.0, 0.0, turn)
    scene.collection.objects.link(ob)
    return ob


def ground(scene, mat):
    bm = bmesh.new()
    bm.faces.new([bm.verts.new((x, y, 0.0)) for x, y in ((-400, -400), (400, -400), (400, 400), (-400, 400))])
    add(scene, bm, mat, "ground")


def stones(scene, centre, mat, reach=24.0, count=1400, seed=3):
    rng = random.Random(seed)
    shapes = []
    for k in range(4):
        bm = bmesh.new()
        bmesh.ops.create_icosphere(bm, subdivisions=1, radius=1.0)
        for v in bm.verts:
            v.co *= rng.uniform(0.65, 1.35)
        mesh = bpy.data.meshes.new("stone")
        bm.to_mesh(mesh)
        bm.free()
        mesh.materials.append(mat)
        shapes.append(mesh)
    for i in range(count):
        r, a = reach * math.sqrt(rng.random()), rng.uniform(0, 2 * math.pi)
        s = rng.uniform(0.012, 0.05) if rng.random() < 0.96 else rng.uniform(0.07, 0.13)
        ob = bpy.data.objects.new("stone", shapes[i % len(shapes)])
        ob.location = (centre.x + r * math.cos(a), centre.y + r * math.sin(a), s * 0.25)
        ob.scale = (s, s * rng.uniform(0.7, 1.2), s * rng.uniform(0.45, 0.8))
        ob.rotation_euler = (rng.uniform(-0.3, 0.3), rng.uniform(-0.3, 0.3), rng.uniform(0, 2 * math.pi))
        scene.collection.objects.link(ob)


def heap(scene, at, radius, height, mat, seed):
    rings, around = 22, 72
    bm = bmesh.new()
    top = bm.verts.new((0.0, 0.0, height))
    rows = []
    for i in range(1, rings + 1):
        t = i / rings
        row = []
        for j in range(around):
            a = 2 * math.pi * j / around
            r = radius * t * (1 + 0.2 * noise.noise(Vector((math.cos(a) * 1.7 + seed, math.sin(a) * 1.7, t))))
            x, y = r * math.cos(a), r * math.sin(a)
            z = height * (1 - t) ** 1.1 + 0.14 * height * noise.noise(Vector((x * 1.1, y * 1.1, seed))) * (1 - 0.6 * t)
            row.append(bm.verts.new((x, y, -0.05 if i == rings else max(z, 0.0))))
        rows.append(row)
    for j in range(around):
        bm.faces.new((top, rows[0][j], rows[0][(j + 1) % around]))
    for inner, outer in zip(rows, rows[1:]):
        for j in range(around):
            k = (j + 1) % around
            bm.faces.new((inner[j], outer[j], outer[k], inner[k]))
    add(scene, bm, mat, "heap", at=at)


def bank(scene, at, across, behind, mat, width=110.0, depth=9.0, height=3.0, seed=5):
    """A long ridge of dug earth across the back of the site."""
    nx, ny = 220, 18
    bm = bmesh.new()
    grid = []
    for i in range(nx + 1):
        u = (i / nx - 0.5) * width
        column = []
        for j in range(ny + 1):
            v = j / ny
            shape = math.sin(math.pi * v) ** 0.8
            h = height * shape * (1 + 0.45 * noise.noise(Vector((u * 0.09 + seed, v * 1.4, 0.0))))
            h += 0.35 * noise.noise(Vector((u * 0.8, v * 7.0, seed))) * shape
            p = at + across * u + behind * (v * depth)
            column.append(bm.verts.new((p.x, p.y, max(h, -0.05))))
        grid.append(column)
    for i in range(nx):
        for j in range(ny):
            bm.faces.new((grid[i][j], grid[i + 1][j], grid[i + 1][j + 1], grid[i][j + 1]))
    add(scene, bm, mat, "bank")


def trees(scene, at, across, behind, mat, width=150.0, count=120, seed=9):
    rng = random.Random(seed)
    bm = bmesh.new()
    bmesh.ops.create_icosphere(bm, subdivisions=4, radius=1.0)
    for v in bm.verts:
        v.co *= 1 + 0.35 * noise.noise(v.co * 2.6) + 0.18 * noise.noise(v.co * 7.0)
    mesh = bpy.data.meshes.new("crown")
    bm.to_mesh(mesh)
    bm.free()
    mesh.materials.append(mat)
    for i in range(count):
        u = (i / (count - 1) - 0.5) * width + rng.uniform(-1.5, 1.5)
        s = rng.uniform(1.3, 3.1)
        p = at + across * u + behind * rng.uniform(0.0, 8.0)
        ob = bpy.data.objects.new("tree", mesh)
        ob.location = (p.x, p.y, s * rng.uniform(0.8, 1.2))
        ob.scale = (s, s, s * rng.uniform(1.0, 1.6))
        ob.rotation_euler = (0.0, 0.0, rng.uniform(0, 2 * math.pi))
        scene.collection.objects.link(ob)


def container(scene, at, turn, paint, trim):
    """A 20 ft shipping container with its corrugated sides."""
    long, wide, tall = 6.06, 2.44, 2.59

    def box(size, centre, mat):
        bm = bmesh.new()
        bmesh.ops.create_cube(bm, size=1.0)
        bmesh.ops.scale(bm, vec=size, verts=bm.verts)
        bmesh.ops.translate(bm, vec=centre, verts=bm.verts)
        add(scene, bm, mat, "container", at=at, turn=turn)

    box((long, wide, tall), (0.0, 0.0, tall / 2), paint)
    x = -long / 2 + 0.2
    while x < long / 2 - 0.15:
        for y in (-wide / 2 - 0.02, wide / 2 + 0.02):
            box((0.12, 0.05, tall - 0.3), (x, y, tall / 2), paint)
        x += 0.28
    for z in (0.08, tall - 0.06):
        box((long + 0.04, wide + 0.1, 0.13), (0.0, 0.0, z), trim)
    for x in (-long / 2, long / 2):
        for y in (-wide / 2, wide / 2):
            box((0.16, 0.16, tall + 0.02), (x, y, tall / 2), trim)


def pipes(scene, at, turn, mat):
    """Three concrete drain pipes, stacked."""
    radius, length = 0.5, 2.2
    for across, up in ((-radius * 1.03, radius), (radius * 1.03, radius), (0.0, radius * 2.8)):
        bm = bmesh.new()
        bmesh.ops.create_cone(bm, cap_ends=False, segments=36, radius1=radius, radius2=radius, depth=length)
        bmesh.ops.rotate(bm, verts=bm.verts, cent=(0, 0, 0), matrix=Matrix.Rotation(math.pi / 2, 3, "Y"))
        bmesh.ops.translate(bm, vec=(0.0, across, up), verts=bm.verts)
        ob = add(scene, bm, mat, "pipe", at=at, turn=turn, smooth=True)
        wall = ob.modifiers.new("wall", "SOLIDIFY")
        wall.thickness, wall.offset = 0.08, -1.0


def sky(scene):
    world = bpy.data.worlds.new("overcast")
    scene.world = world
    world.use_nodes = True
    nt = world.node_tree
    coord = nt.nodes.new("ShaderNodeTexCoord")
    up = nt.nodes.new("ShaderNodeSeparateXYZ")
    height = nt.nodes.new("ShaderNodeValToRGB")
    ramp = height.color_ramp
    ramp.elements[0].position, ramp.elements[0].color = 0.0, (0.72, 0.74, 0.76, 1)
    ramp.elements[1].position, ramp.elements[1].color = 0.6, (0.36, 0.42, 0.52, 1)
    middle = ramp.elements.new(0.08)
    middle.color = (0.62, 0.66, 0.72, 1)
    flatten = nt.nodes.new("ShaderNodeVectorMath")
    flatten.operation = "MULTIPLY"
    flatten.inputs[1].default_value = (1.0, 1.0, 4.0)
    clouds = nt.nodes.new("ShaderNodeTexNoise")
    clouds.inputs["Scale"].default_value = 2.4
    clouds.inputs["Detail"].default_value = 9.0
    shade = nt.nodes.new("ShaderNodeMapRange")
    shade.inputs["From Min"].default_value, shade.inputs["From Max"].default_value = 0.35, 0.65
    shade.inputs["To Min"].default_value, shade.inputs["To Max"].default_value = 0.78, 1.28
    lit = nt.nodes.new("ShaderNodeVectorMath")
    lit.operation = "SCALE"
    bg = nt.nodes["Background"]
    bg.inputs["Strength"].default_value = 0.95
    nt.links.new(coord.outputs["Generated"], up.inputs[0])
    nt.links.new(up.outputs["Z"], height.inputs[0])
    nt.links.new(coord.outputs["Generated"], flatten.inputs[0])
    nt.links.new(flatten.outputs[0], clouds.inputs["Vector"])
    nt.links.new(clouds.outputs[0], shade.inputs["Value"])
    nt.links.new(height.outputs[0], lit.inputs[0])
    nt.links.new(shade.outputs[0], lit.inputs["Scale"])
    nt.links.new(lit.outputs[0], bg.inputs["Color"])


def sun(scene, az):
    light = bpy.data.lights.new("sun", "SUN")
    light.energy, light.angle, light.color = 2.6, math.radians(12), (1.0, 0.95, 0.88)
    e, a = math.radians(46), az + math.radians(42)  # from the camera's side, a little to its right
    toward = Vector((math.cos(e) * math.cos(a), math.cos(e) * math.sin(a), math.sin(e)))
    ob = bpy.data.objects.new("sun", light)
    ob.rotation_euler = (-toward).to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(ob)


def build(scene, lo, hi, centre, az, distance, half_width):
    """az: where the camera stands around the machine; distance: how far it is from the machine's
    centre; half_width: half the picture's width one metre from the camera."""
    middle = Vector((centre.x, centre.y, 0.0))
    behind = -Vector((math.cos(az), math.sin(az), 0.0))  # away from the camera
    across = Vector((-math.sin(az), math.cos(az), 0.0))  # toward the picture's right
    far_side = max((Vector((x, y, 0.0)) - middle).dot(behind) for x in (lo.x, hi.x) for y in (lo.y, hi.y))

    def spot(screen_x, beyond):
        """A ground point 'beyond' metres past the machine's far side, screen_x across the
        picture (-1 its left edge, 1 its right)."""
        depth = far_side + beyond
        return middle + behind * depth + across * (screen_x * half_width * (distance + depth))

    gravel = surface("gravel", (0.2, 0.18, 0.15), (0.33, 0.3, 0.25), patch=0.35, grain=14.0, bump=0.7)
    ground(scene, gravel)
    stones(scene, middle, surface("stone", (0.17, 0.16, 0.14), (0.4, 0.37, 0.32), patch=3.0, grain=30.0))
    pipes(scene, spot(-0.82, 5.0), az + 0.55, surface("concrete", (0.3, 0.29, 0.27), (0.44, 0.43, 0.4), patch=1.5, grain=60.0, bump=0.2, depth=0.01))
    heap(scene, spot(0.95, 6.0), 2.0, 1.05, surface("sand", (0.36, 0.25, 0.12), (0.52, 0.39, 0.2), patch=0.9, grain=40.0, depth=0.02), seed=2)
    heap(scene, spot(-0.82, 9.0), 4.4, 2.5, surface("crushed rock", (0.13, 0.13, 0.125), (0.34, 0.33, 0.31), patch=1.8, grain=9.0, bump=1.0, depth=0.12), seed=4)
    heap(scene, spot(0.85, 17.0), 6.0, 3.4, surface("soil", (0.085, 0.052, 0.03), (0.2, 0.13, 0.07), patch=0.8, grain=7.0, bump=1.0, depth=0.15), seed=7)
    turn = math.atan2(across.y, across.x) + 0.22
    container(scene, spot(0.28, 24.0), turn, surface("container paint", (0.035, 0.09, 0.17), (0.05, 0.12, 0.21), patch=0.7, grain=50.0, bump=0.1, depth=0.01, rough=0.55),
              surface("container trim", (0.02, 0.05, 0.1), (0.03, 0.07, 0.13), patch=0.7, grain=50.0, bump=0.1, depth=0.01, rough=0.5))
    bank(scene, spot(0.0, 34.0), across, behind, surface("bank", (0.13, 0.09, 0.055), (0.29, 0.22, 0.14), patch=0.25, grain=4.0, bump=1.0, depth=0.25))
    trees(scene, spot(0.0, 62.0), across, behind, surface("leaves", (0.018, 0.035, 0.012), (0.055, 0.085, 0.03), patch=1.2, grain=3.0, bump=1.0, depth=0.3))
    sky(scene)
    sun(scene, az)
