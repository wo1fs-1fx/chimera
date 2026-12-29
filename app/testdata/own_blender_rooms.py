# Rooms for the tests of what's measured in a chat's own Blender (programs_own_blender_test.go), each as a model would write it. The
# parts between the lines "# ---- <name>" are run one by one; the first goes before each of the others.
# ---- head
import bpy, math, random
q = math.pi / 2


def mat(name, c, rough=0.6):
    m = bpy.data.materials.get(name) or bpy.data.materials.new(name)
    m.use_nodes = True
    b = m.node_tree.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value, b.inputs["Roughness"].default_value = (*c, 1), rough
    return m


wood, white, boards = mat("Oak", (.42, .24, .11)), mat("Plaster", (.85, .83, .78), .9), mat("Boards", (.30, .18, .09))
linen, dark = mat("Linen", (.12, .22, .45), .95), mat("Black", (.03, .03, .03), .4)


def done(name, m):
    o = bpy.context.object
    o.name = name
    if m:
        o.data.materials.append(m)
    return o


def box(name, size, at, m=None, turn=0):
    bpy.ops.mesh.primitive_cube_add(size=1, location=at, rotation=(0, 0, math.radians(turn)))
    bpy.context.object.scale = size
    return done(name, m)


def plane(name, w, d, at, rot=(0, 0, 0), m=None):
    bpy.ops.mesh.primitive_plane_add(size=1, location=at, rotation=rot)
    bpy.context.object.scale = (w, d, 1)
    return done(name, m)


def cyl(name, r, h, at, m=None, r2=None):
    if r2 is None:
        bpy.ops.mesh.primitive_cylinder_add(radius=r, depth=h, location=at)
    else:
        bpy.ops.mesh.primitive_cone_add(radius1=r, radius2=r2, depth=h, location=at)
    return done(name, m)


def ball(name, r, at, m=None):
    bpy.ops.mesh.primitive_uv_sphere_add(radius=r, location=at, segments=24, ring_count=12)
    return done(name, m)


def lamp(name, at, kind="POINT", power=80):
    l = bpy.data.lights.new(name, kind)
    l.energy = power
    o = bpy.data.objects.new(name, l)
    bpy.context.collection.objects.link(o)
    o.location = at


def moved(begins, x=0, y=0, z=0):
    for o in bpy.data.objects:
        if o.name.startswith(begins):
            o.location.x += x
            o.location.y += y
            o.location.z += z


def table(name, x, y):
    box(name + " top", (1.4, .8, .04), (x, y, .74), wood)
    for i, (a, b) in enumerate(((-.65, -.35), (.65, -.35), (-.65, .35), (.65, .35))):
        box(f"{name} leg {i + 1}", (.05, .05, .72), (x + a, y + b, .36), wood)


def chair(name, x, y, back=1):
    box(name + " seat", (.42, .42, .04), (x, y, .45), wood)
    box(name + " back", (.42, .04, .45), (x, y + back * .19, .695), wood)
    for i, (a, b) in enumerate(((-.18, -.18), (.18, -.18), (-.18, .18), (.18, .18))):
        box(f"{name} leg {i + 1}", (.04, .04, .43), (x + a, y + b, .215), wood)


def walls():
    box("Floor", (5, 4, .1), (0, 0, -.05), boards)
    box("Wall back", (5, .1, 2.6), (0, 2.05, 1.3), white)
    box("Wall front", (5, .1, 2.6), (0, -2.05, 1.3), white)
    box("Wall left", (.1, 4.2, 2.6), (-2.55, 0, 1.3), white)
    box("Wall right", (.1, 4.2, 2.6), (2.55, 0, 1.3), white)
    box("Ceiling", (5.2, 4.2, .1), (0, 0, 2.65), white)


def dining():
    walls()
    table("Table", 0, 0)
    chair("Chair 1", 0, .75)
    chair("Chair 2", 0, -.75, -1)
    box("Sofa base", (1.8, .8, .4), (-1.4, 1.5, .2), linen)
    box("Sofa back", (1.8, .2, .45), (-1.4, 1.8, .625), linen)
    box("Rug", (2.4, 1.6, .012), (0, 0, .006), linen)
    box("Picture frame", (.7, .03, .5), (1.2, 1.98, 1.6), dark)
    cyl("Lamp cord", .005, .7, (0, 0, 2.25), dark)
    cyl("Lamp shade", .22, .2, (0, 0, 1.85), white, .08)
    lamp("Ceiling lamp", (0, 0, 1.7))


# ---- dining
dining()
# ---- a chair that floats
dining()
moved("Chair 1", z=.35)
# ---- a chair a little over the rug
dining()
moved("Chair 1", z=.015)
# ---- a sofa in the floor
dining()
moved("Sofa", z=-.2)
# ---- a floor that's too high
dining()
bpy.data.objects["Floor"].location.z += .06
bpy.data.objects["Rug"].location.z += .06
# ---- a sofa in the wall
dining()
moved("Sofa", y=.45)
# ---- a sofa in the table and a chair
dining()
moved("Sofa", x=.9, y=-1.35)
# ---- built twice
dining()
table("Table", 0, 0)
chair("Chair 1", 0, .75)
lamp("Ceiling lamp", (0, 0, 1.7))
# ---- in centimetres
dining()
box("Armchair", (90, 85, 95), (120, 80, 47.5), linen)
box("Mug", (.0004, .0004, .001), (.3, 0, .7605), white)
# ---- a cabinet in the air
dining()
box("Vitrine", (.8, .4, 1.2), (1.6, -.6, 1.4), wood)
# ---- what's let into a wall
dining()
box("Fireplace", (1.2, .5, 1.1), (1.2, 1.95, .55), dark)
box("Shelf niche", (.5, 1, 1.4), (-2.45, -1, 1.1), wood)
box("Door", (.3, .9, 2.05), (2.45, -1, 1.03), wood)
# ---- moving things
dining()
moved("Chair 1", z=.35)
for o in bpy.data.objects:
    if o.name.startswith("Chair 1"):
        o.keyframe_insert("location", frame=1)
# ---- a bedroom
# Much that may look like a fault, and nothing that is one.
random.seed(4)
plane("Floor", 5, 4.4, (0, 0, 0), m=boards)
plane("Ceiling", 5, 4.4, (0, 0, 2.7), m=white)
plane("Wall_N", 5, 2.7, (0, 2.2, 1.35), (q, 0, 0), white)
plane("Wall_S", 5, 2.7, (0, -2.2, 1.35), (q, 0, 0), white)
plane("Wall_W", 4.4, 2.7, (-2.5, 0, 1.35), (q, 0, q), white)
plane("Wall_E", 4.4, 2.7, (2.5, 0, 1.35), (q, 0, q), white)
# a bed whose mattress sits 8 cm deep in its frame, pillows sunk into it, a blanket round it
box("Bed frame", (1.6, 2.1, .3), (-1.4, 1.1, .25), wood)
for x in (-2.15, -.65):
    for y in (.1, 2.1):
        box("Bed foot", (.08, .08, .1), (x, y, .05), wood)
box("Headboard", (1.7, .06, 1.1), (-1.4, 2.16, .55), wood)
box("Mattress", (1.5, 2.0, .24), (-1.4, 1.1, .44), white)
box("Blanket", (1.56, 1.3, .22), (-1.4, .75, .47), linen)
for x in (-1.75, -1.05):
    ball("Pillow", .25, (x, 1.8, .6), white).scale = (1, .6, .35)
# a nightstand with a lamp, a book and a drawer let into it
box("Nightstand", (.45, .4, .5), (-.25, 1.95, .25), wood)
box("Nightstand drawer", (.4, .05, .15), (-.25, 1.74, .37), dark)
ball("Drawer knob", .015, (-.25, 1.705, .37), dark)
cyl("Lamp base", .07, .02, (-.3, 1.98, .51), dark)
cyl("Lamp stem", .01, .25, (-.3, 1.98, .645), dark)
cyl("Lamp shade", .12, .16, (-.3, 1.98, .83), white, .07)
box("Book", (.13, .19, .025), (-.14, 1.9, .5135), linen, 12)
# a wardrobe right at the wall, its doors 5 mm in front of it
box("Wardrobe", (1.2, .6, 2.1), (1.85, 1.88, 1.05), wood)
for x in (1.55, 2.15):
    box("Wardrobe door", (.57, .02, 2.0), (x, 1.565, 1.05), white)
for x in (1.79, 1.91):
    cyl("Door handle", .008, .15, (x, 1.545, 1.05), dark)
# a desk with a chair pushed under it, a laptop, and pencils in a mug
box("Desk top", (1.3, .6, .03), (1.8, -1.85, .735), wood)
for x in (1.2, 2.4):
    for y in (-2.1, -1.6):
        cyl("Desk leg", .02, .72, (x, y, .36), dark)
cyl("Chair seat", .2, .04, (1.8, -1.55, .46), linen)
cyl("Chair post", .025, .42, (1.8, -1.55, .24), dark)
box("Chair back", (.36, .03, .4), (1.8, -1.33, .72), linen)
box("Chair back bar", (.04, .03, .3), (1.8, -1.34, .55), dark)
for k in range(5):
    box("Chair foot", (.26, .04, .03), (1.8 + .13 * math.cos(k * 1.2566), -1.55 + .13 * math.sin(k * 1.2566), .025), dark, math.degrees(k * 1.2566))
box("Laptop base", (.32, .22, .015), (1.8, -1.85, .7575), dark)
box("Laptop screen", (.32, .01, .2), (1.8, -1.98, .86), dark).rotation_euler.x = .25
cyl("Mug", .04, .09, (2.2, -1.8, .795), linen)
for k in range(3):
    cyl("Pencil", .003, .16, (2.19 + .012 * k, -1.8, .87), wood).rotation_euler = (.12, .1 * k, 0)
# on the walls and the ceiling, some of it with a little air behind it
box("Window frame", (1.3, .08, 1.1), (1.6, -2.2, 1.6), white)
plane("Window glass", 1.2, 1.0, (1.6, -2.19, 1.6), (q, 0, 0))
for x in (.85, 2.35):
    box("Curtain", (.3, .06, 1.9), (x, -2.08, 1.35), linen)
cyl("Curtain rod", .012, 2.0, (1.6, -2.08, 2.32), dark).rotation_euler = (0, q, 0)
box("Painting", (.8, .03, .6), (-1.4, 2.14, 1.75), linen)
box("Mirror", (.02, .5, 1.2), (-2.44, -1.0, 1.3), dark)
box("Wall shelf", (.22, .9, .03), (2.37, .2, 1.5), wood)
for k in range(7):
    box("Book %d" % k, (.15, .03, .2 + .02 * random.random()), (2.4, -.15 + .045 * k, 1.625), linen if k % 2 else dark)
box("Door", (.05, .9, 2.05), (-2.48, -1.6, 1.025), wood)
ball("Door knob", .03, (-2.42, -1.25, 1.0), dark)
cyl("Pendant shade", .2, .22, (0, 0, 2.0), white, .1)
cyl("Ceiling fan", .5, .03, (0, -1.4, 2.45), wood)
# on the floor
cyl("Rug", .9, .01, (.3, -.2, .007), linen)
cyl("Plant pot", .16, .3, (-2.15, -.4, .15), white, .2)
cyl("Plant soil", .15, .02, (-2.15, -.4, .27), dark)
for k in range(9):
    ball("Leaf %d" % k, .12, (-2.15 + .18 * math.cos(k), -.4 + .18 * math.sin(k), .55 + .05 * k), linen).scale = (1, .3, .05)
box("Laundry basket", (.4, .3, .5), (1.05, .9, .25), wood)
lamp("Pendant", (0, 0, 1.95), power=60)
# ---- a kitchen
# Things let into others, a floor that's 10 cm thick, and all the walls in one piece.
import bmesh
b = bmesh.new()
w, d, h, t = 4, 3.4, 2.5, .15
for x, y, sx, sy in ((0, d / 2 + t / 2, w + 2 * t, t), (0, -d / 2 - t / 2, w + 2 * t, t), (w / 2 + t / 2, 0, t, d), (-w / 2 - t / 2, 0, t, d)):
    r = bmesh.ops.create_cube(b, size=1)
    bmesh.ops.scale(b, vec=(sx, sy, h), verts=r["verts"])
    bmesh.ops.translate(b, vec=(x, y, h / 2), verts=r["verts"])
me = bpy.data.meshes.new("Walls")
b.to_mesh(me)
bpy.context.collection.objects.link(bpy.data.objects.new("Walls", me))
me.materials.append(white)
box("Tiled floor", (4.3, 3.7, .1), (0, 0, -.05), boards)
box("Base cabinets", (3.0, .6, .86), (-.5, 1.4, .43), white)
box("Countertop", (3.04, .64, .04), (-.5, 1.38, .88), wood)
box("Sink", (.6, .42, .2), (-1.2, 1.38, .82), dark)
box("Faucet", (.03, .03, .3), (-1.2, 1.62, 1.05), dark)
box("Oven", (.6, .6, .84), (.3, 1.39, .43), dark)
box("Cooktop", (.58, .5, .02), (.3, 1.38, .905), dark)
box("Range hood", (.6, .45, .5), (.3, 1.47, 1.95), dark)
box("Upper cabinet", (1.6, .35, .7), (-1.2, 1.52, 1.9), white)
box("Fridge", (.7, .68, 1.85), (1.45, 1.35, .925), dark)
box("Fridge handle", (.02, .03, .5), (1.15, 1.0, 1.1), white)
box("Island", (1.6, .8, .9), (0, -.2, .45), wood)
for x in (-.5, .1, .7):
    cyl("Bar stool seat", .17, .05, (x, -.95, .7))
    for a in range(4):
        cyl("Bar stool leg", .015, .68, (x + .1 * math.cos(a * q + .78), -.95 + .1 * math.sin(a * q + .78), .34))
for k in range(3):
    ball("Orange", .05, (-.2 + .09 * k, -.2, .985))
bpy.ops.mesh.primitive_torus_add(major_radius=.16, minor_radius=.03, location=(-.1, -.2, .93))
done("Fruit bowl", white)
box("Wall clock", (.3, .04, .3), (1.5, -1.66, 1.9), dark)
for x in (-.5, .5):
    lamp("Spot", (x, -.2, 2.4), "AREA", 40)
# ---- a garden
# A hill with trees and stones sunk into it, a house, and clouds.
random.seed(2)
bpy.ops.mesh.primitive_grid_add(x_subdivisions=60, y_subdivisions=60, size=30)
g = done("Meadow", None)
hill = lambda x, y: .35 * math.sin(x * .4) * math.cos(y * .35)
for v in g.data.vertices:
    v.co.z = hill(v.co.x, v.co.y)
for k in range(12):
    x, y = random.uniform(-12, 12), random.uniform(-12, 12)
    cyl("Tree trunk", .15, 2, (x, y, hill(x, y) + .85))
    ball("Tree crown", 1.1, (x, y, hill(x, y) + 2.6))
z = hill(3, 4)
box("House", (4, 5, 2.8), (3, 4, z + 1.2), white)
bpy.ops.mesh.primitive_cone_add(vertices=4, radius1=4, radius2=0, depth=1.8, location=(3, 4, z + 3.5), rotation=(0, 0, .785))
done("Roof", None)
box("Door", (.9, .1, 2), (3, 1.5, z + 1), wood)
box("Chimney", (.5, .5, 1.6), (4, 5, z + 3.8), dark)
z = hill(-3, -2)
box("Bench seat", (1.6, .4, .05), (-3, -2, z + .45), wood)
for x in (-3.7, -2.3):
    box("Bench leg", (.08, .38, .5), (x, -2, z + .2), wood)
for k in range(5):
    ball("Cloud", 1.5, (random.uniform(-10, 10), random.uniform(-10, 10), 9))
ball("Sun", .9, (-8, 8, 12))
for k in range(8):
    x, y = random.uniform(-6, 0), random.uniform(-6, 0)
    ball("Stone", .25, (x, y, hill(x, y)))
# ---- a robot
# One thing by itself, without a floor.
box("Body", (.8, .5, 1), (0, 0, 1.2), linen)
box("Head", (.5, .4, .4), (0, 0, 2), white)
for x in (-.25, .25):
    box("Leg", (.2, .3, .7), (x, 0, .35), dark)
for x in (-.55, .55):
    box("Arm", (.2, .25, .8), (x, 0, 1.25), dark)
# ---- a room in one piece
dining()
for n in ("Wall back", "Wall front", "Wall left", "Wall right", "Ceiling", "Floor"):
    bpy.data.objects.remove(bpy.data.objects[n])
bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 1.3))
bpy.context.object.scale = (5, 4, 2.6)
done("Room", white)
