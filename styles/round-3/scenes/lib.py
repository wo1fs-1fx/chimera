"""Shared by the round 3 scenes: Cycles on the GPU, materials, lights, cameras and meshes.

A scene script is run as  blender -b --factory-startup --python scene.py -- <out.png> [args]
by ../build.py. Everything is made here in code; nothing is downloaded (the lighting maps are
Blender's own)."""
import math, os, sys

import bmesh
import bpy
from mathutils import Matrix, Vector


def args():
    return sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []


def setup(width, height, samples=128, transparent=False, look="AgX", exposure=0.0, contrast=None):
    bpy.ops.wm.read_factory_settings(use_empty=True)
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    prefs = bpy.context.preferences.addons["cycles"].preferences
    prefs.compute_device_type = "METAL"
    prefs.get_devices()
    for d in prefs.devices:
        d.use = d.type != "CPU"  # the GPU only, the CPU stays free
    scene.cycles.device = "GPU"
    scene.cycles.samples = samples
    scene.cycles.use_denoising = True
    scene.render.resolution_x, scene.render.resolution_y = width, height
    scene.render.film_transparent = transparent
    scene.view_settings.view_transform = look
    scene.view_settings.exposure = exposure
    if contrast:
        scene.view_settings.look = contrast
    scene.render.image_settings.file_format = "PNG"
    scene.render.image_settings.color_mode = "RGBA" if transparent else "RGB"
    return scene


def render(path):
    bpy.context.scene.render.filepath = os.path.abspath(path)
    bpy.ops.render.render(write_still=True)


# ---------- materials ----------

def mat(name, color=(0.5, 0.5, 0.5), metallic=0.0, rough=0.5, transmission=0.0, ior=1.45,
        coat=0.0, coat_rough=0.05, emit=None, strength=0.0, spec=0.5, aniso=0.0):
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    p = m.node_tree.nodes["Principled BSDF"]
    p.inputs["Base Color"].default_value = (*color, 1)
    p.inputs["Metallic"].default_value = metallic
    p.inputs["Roughness"].default_value = rough
    p.inputs["IOR"].default_value = ior
    p.inputs["Transmission Weight"].default_value = transmission
    p.inputs["Coat Weight"].default_value = coat
    p.inputs["Coat Roughness"].default_value = coat_rough
    p.inputs["Specular IOR Level"].default_value = spec
    if aniso:
        p.inputs["Anisotropic"].default_value = aniso
    if emit:
        p.inputs["Emission Color"].default_value = (*emit, 1)
        p.inputs["Emission Strength"].default_value = strength
    return m


def bumpy(m, scale=40.0, strength=0.25, detail=4.0):
    """A little noise in the normal, so flat things don't look perfectly smooth."""
    nt = m.node_tree
    p = nt.nodes["Principled BSDF"]
    tex = nt.nodes.new("ShaderNodeTexNoise")
    tex.inputs["Scale"].default_value = scale
    tex.inputs["Detail"].default_value = detail
    coord = nt.nodes.new("ShaderNodeTexCoord")
    nt.links.new(coord.outputs["Object"], tex.inputs["Vector"])
    bump = nt.nodes.new("ShaderNodeBump")
    bump.inputs["Strength"].default_value = strength
    nt.links.new(tex.outputs["Fac"], bump.inputs["Height"])
    nt.links.new(bump.outputs["Normal"], p.inputs["Normal"])
    return m


# ---------- objects ----------

def link(obj, material=None, smooth=False, bevel=0.0, segments=3, subsurf=0, parent=None):
    bpy.context.collection.objects.link(obj)
    if material:
        obj.data.materials.append(material)
    if bevel:
        mod = obj.modifiers.new("bevel", "BEVEL")
        mod.width, mod.segments, mod.limit_method = bevel, segments, "ANGLE"
    if subsurf:
        mod = obj.modifiers.new("subsurf", "SUBSURF")
        mod.levels = mod.render_levels = subsurf
    if smooth or bevel or subsurf:
        for poly in obj.data.polygons:
            poly.use_smooth = True
    if parent:
        obj.parent = parent
    return obj


def from_bmesh(name, bm):
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    return bpy.data.objects.new(name, mesh)


def box(size, loc=(0, 0, 0), material=None, rot=(0, 0, 0), bevel=0.0, **kw):
    bm = bmesh.new()
    bmesh.ops.create_cube(bm, size=1.0)
    bmesh.ops.scale(bm, vec=size, verts=bm.verts)
    ob = from_bmesh("box", bm)
    ob.location, ob.rotation_euler = loc, rot
    return link(ob, material, bevel=bevel, **kw)


def cyl(radius, depth, loc=(0, 0, 0), material=None, rot=(0, 0, 0), sides=48, radius2=None, **kw):
    bm = bmesh.new()
    bmesh.ops.create_cone(bm, cap_ends=True, cap_tris=False, segments=sides, radius1=radius,
                          radius2=radius if radius2 is None else radius2, depth=depth)
    ob = from_bmesh("cyl", bm)
    ob.location, ob.rotation_euler = loc, rot
    return link(ob, material, **kw)


def rod(a, b, radius, material=None, sides=24, **kw):
    """A cylinder from point a to point b."""
    a, b = Vector(a), Vector(b)
    ob = cyl(radius, (b - a).length, (a + b) / 2, material, sides=sides, **kw)
    ob.rotation_mode = "QUATERNION"
    ob.rotation_quaternion = (b - a).to_track_quat("Z", "Y")
    return ob


def sphere(radius, loc=(0, 0, 0), material=None, scale=(1, 1, 1), sub=5, **kw):
    bm = bmesh.new()
    bmesh.ops.create_icosphere(bm, subdivisions=sub, radius=radius)
    ob = from_bmesh("sphere", bm)
    ob.location, ob.scale = loc, scale
    kw.setdefault("smooth", True)
    return link(ob, material, **kw)


def uvsphere(radius, u=96, v=64):
    bm = bmesh.new()
    bmesh.ops.create_uvsphere(bm, u_segments=u, v_segments=v, radius=radius)
    return bm


def prism(points, depth, loc=(0, 0, 0), material=None, rot=(0, 0, 0), bevel=0.0, holes=(), **kw):
    """A flat shape (points in XY, counterclockwise) given a thickness."""
    bm = bmesh.new()
    def ring(pts):
        vs = [bm.verts.new((x, y, -depth / 2)) for x, y in pts]
        return [bm.edges.new((vs[i], vs[(i + 1) % len(vs)])) for i in range(len(vs))]
    edges = ring(points)
    for h in holes:
        edges += ring(h)
    faces = bmesh.ops.triangle_fill(bm, use_beauty=True, use_dissolve=False, edges=edges)["geom"]
    faces = [f for f in faces if isinstance(f, bmesh.types.BMFace)]
    ext = bmesh.ops.extrude_face_region(bm, geom=faces)["geom"]
    bmesh.ops.translate(bm, vec=(0, 0, depth), verts=[v for v in ext if isinstance(v, bmesh.types.BMVert)])
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    ob = from_bmesh("prism", bm)
    ob.location, ob.rotation_euler = loc, rot
    return link(ob, material, bevel=bevel, **kw)


def circle(r, n=64, cx=0.0, cy=0.0, a0=0.0):
    return [(cx + r * math.cos(a0 + 2 * math.pi * i / n), cy + r * math.sin(a0 + 2 * math.pi * i / n)) for i in range(n)]


def torus(major, minor, loc=(0, 0, 0), material=None, rot=(0, 0, 0), nu=96, nv=24, **kw):
    bm = bmesh.new()
    rings = []
    for i in range(nu):
        a = 2 * math.pi * i / nu
        ring = []
        for j in range(nv):
            b = 2 * math.pi * j / nv
            r = major + minor * math.cos(b)
            ring.append(bm.verts.new((r * math.cos(a), r * math.sin(a), minor * math.sin(b))))
        rings.append(ring)
    for i in range(nu):
        for j in range(nv):
            bm.faces.new((rings[i][j], rings[(i + 1) % nu][j], rings[(i + 1) % nu][(j + 1) % nv], rings[i][(j + 1) % nv]))
    ob = from_bmesh("torus", bm)
    ob.location, ob.rotation_euler = loc, rot
    kw.setdefault("smooth", True)
    return link(ob, material, **kw)


def tube(points, radius, material=None, closed=False, res=12):
    """A smooth cable or wire through the points."""
    curve = bpy.data.curves.new("tube", "CURVE")
    curve.dimensions = "3D"
    curve.bevel_depth, curve.bevel_resolution, curve.use_fill_caps = radius, 4, True
    sp = curve.splines.new("BEZIER")
    sp.bezier_points.add(len(points) - 1)
    for p, co in zip(sp.bezier_points, points):
        p.co = co
        p.handle_left_type = p.handle_right_type = "AUTO"
    sp.use_cyclic_u = closed
    sp.resolution_u = res
    ob = bpy.data.objects.new("tube", curve)
    bpy.context.collection.objects.link(ob)
    if material:
        curve.materials.append(material)
    return ob


def empty(loc=(0, 0, 0), rot=(0, 0, 0)):
    e = bpy.data.objects.new("empty", None)
    e.location, e.rotation_euler = loc, rot
    bpy.context.collection.objects.link(e)
    return e


# ---------- light, camera, world ----------

def look_at(obj, target):
    d = Vector(target) - obj.location
    obj.rotation_euler = d.to_track_quat("-Z", "Y").to_euler()


def area(loc, target=(0, 0, 0), power=100.0, size=1.0, color=(1, 1, 1), shape="SQUARE", size_y=None):
    light = bpy.data.lights.new("area", "AREA")
    light.energy, light.size, light.color, light.shape = power, size, color, shape
    if size_y:
        light.shape, light.size_y = "RECTANGLE", size_y
    ob = bpy.data.objects.new("area", light)
    ob.location = loc
    bpy.context.collection.objects.link(ob)
    look_at(ob, target)
    return ob


def sun(direction, strength=3.0, color=(1, 1, 1), angle=0.5):
    light = bpy.data.lights.new("sun", "SUN")
    light.energy, light.color, light.angle = strength, color, math.radians(angle)
    ob = bpy.data.objects.new("sun", light)
    bpy.context.collection.objects.link(ob)
    ob.rotation_euler = (-Vector(direction)).to_track_quat("-Z", "Y").to_euler()
    return ob


def camera(loc, target, lens=50.0, fstop=None, focus=None, ortho=None, shift=(0, 0)):
    cam = bpy.data.cameras.new("camera")
    cam.lens = lens
    cam.shift_x, cam.shift_y = shift
    if ortho:
        cam.type, cam.ortho_scale = "ORTHO", ortho
    if fstop:
        cam.dof.use_dof = True
        cam.dof.aperture_fstop = fstop
        cam.dof.focus_distance = (Vector(focus or target) - Vector(loc)).length
    ob = bpy.data.objects.new("camera", cam)
    ob.location = loc
    bpy.context.collection.objects.link(ob)
    look_at(ob, target)
    bpy.context.scene.camera = ob
    return ob


def world(color=(0, 0, 0), strength=1.0, hdri=None, rotation=0.0, visible=None):
    """A plain colour, or one of Blender's own lighting maps; visible is what the camera sees
    behind everything when that should differ from what lights the scene."""
    w = bpy.data.worlds.new("world")
    bpy.context.scene.world = w
    w.use_nodes = True
    nt = w.node_tree
    nt.nodes.clear()
    out = nt.nodes.new("ShaderNodeOutputWorld")
    bg = nt.nodes.new("ShaderNodeBackground")
    bg.inputs["Strength"].default_value = strength
    if hdri:
        path = os.path.join(bpy.utils.resource_path("LOCAL"), "datafiles", "studiolights", "world", hdri + ".exr")
        tex = nt.nodes.new("ShaderNodeTexEnvironment")
        tex.image = bpy.data.images.load(path)
        coord = nt.nodes.new("ShaderNodeTexCoord")
        mapping = nt.nodes.new("ShaderNodeMapping")
        mapping.inputs["Rotation"].default_value[2] = rotation
        nt.links.new(coord.outputs["Generated"], mapping.inputs["Vector"])
        nt.links.new(mapping.outputs["Vector"], tex.inputs["Vector"])
        nt.links.new(tex.outputs["Color"], bg.inputs["Color"])
    else:
        bg.inputs["Color"].default_value = (*color, 1)
    if visible is None:
        nt.links.new(bg.outputs["Background"], out.inputs["Surface"])
        return w
    seen = nt.nodes.new("ShaderNodeBackground")
    seen.inputs["Color"].default_value = (*visible, 1)
    path_ = nt.nodes.new("ShaderNodeLightPath")
    mix = nt.nodes.new("ShaderNodeMixShader")
    nt.links.new(path_.outputs["Is Camera Ray"], mix.inputs["Fac"])
    nt.links.new(bg.outputs["Background"], mix.inputs[1])
    nt.links.new(seen.outputs["Background"], mix.inputs[2])
    nt.links.new(mix.outputs["Shader"], out.inputs["Surface"])
    return w


def fog(size, loc, density, color=(0.8, 0.8, 0.82)):
    """A box of thin mist."""
    m = bpy.data.materials.new("fog")
    m.use_nodes = True
    nt = m.node_tree
    nt.nodes.clear()
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    vol = nt.nodes.new("ShaderNodeVolumePrincipled")
    vol.inputs["Density"].default_value = density
    vol.inputs["Color"].default_value = (*color, 1)
    nt.links.new(vol.outputs["Volume"], out.inputs["Volume"])
    return box(size, loc, m)
