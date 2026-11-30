"""Glossy toy shapes scattered across a cobalt sweep: ring, ball, star, bolt, flower, cube,
spring and half-moons."""
import math, os, random, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *

random.seed(3)
out = args()[0]
setup(1800, 700, samples=128, look="Standard", exposure=0.0)


def gloss(name, c):
    return mat(name, c, rough=0.24, coat=0.5, coat_rough=0.08, spec=0.4)


PINK, ORANGE = gloss("pink", (0.86, 0.13, 0.33)), gloss("orange", (0.85, 0.12, 0.02))
LIME, LILAC = gloss("lime", (0.56, 0.84, 0.09)), gloss("lilac", (0.37, 0.24, 0.80))
COBALT, WHITE = gloss("cobalt", (0.02, 0.07, 0.62)), gloss("white", (0.82, 0.82, 0.80))
floor = mat("floor", (0.072, 0.17, 0.74), rough=0.85, spec=0.1)

box((60, 40, 0.2), (0, 8, -0.1), floor)


def star(r1, r2, n, depth, loc, m, rot=(math.pi / 2, 0, 0), bevel=0.08):
    pts = []
    for i in range(n * 2):
        r = r1 if i % 2 == 0 else r2
        a = math.pi / 2 + i * math.pi / n
        pts.append((r * math.cos(a), r * math.sin(a)))
    return prism(pts, depth, loc, m, rot=rot, bevel=bevel)


# a ring leaning, a big ball, a burst star, a bolt, a four-leaf flower, a soft cube
torus(0.85, 0.34, (-5.4, 0.2, 1.02), ORANGE, rot=(math.radians(68), 0, math.radians(24)))
sphere(0.95, (-3.15, 1.2, 0.95), PINK)
star(0.95, 0.55, 12, 0.34, (-1.35, -0.3, 0.95), LIME, rot=(math.radians(82), math.radians(9), math.radians(-14)), bevel=0.04)
bolt = [(-0.25, 1.25), (0.62, 1.25), (0.12, 0.28), (0.66, 0.28), (-0.48, -1.25), (-0.06, -0.15), (-0.6, -0.15)]
prism(bolt, 0.42, (0.55, 0.9, 1.3), LIME, rot=(math.radians(90), math.radians(-12), math.radians(10)), bevel=0.09)
for dx, dz in ((-0.42, 0.0), (0.42, 0.0), (0.0, 0.42), (0.0, -0.42)):
    sphere(0.44, (2.45 + dx, -0.2, 0.86 + dz), ORANGE)
sphere(0.24, (2.45, -0.62, 0.86), WHITE)
box((1.35, 1.35, 1.35), (4.4, 1.0, 0.72), LILAC, rot=(0, 0, math.radians(32)), bevel=0.36, segments=10)
coil = []
for i in range(0, 181):
    t = i / 180 * 7 * 2 * math.pi
    coil.append((5.95 + 0.42 * math.cos(t), -0.35 + 0.42 * math.sin(t), 0.14 + i / 180 * 1.55))
tube(coil[::3], 0.11, WHITE)


def half(r, depth, loc, m, rot):
    pts = [(r * math.cos(math.pi * i / 40), r * math.sin(math.pi * i / 40)) for i in range(41)]
    return prism(pts, depth, loc, m, rot=rot, bevel=0.07)


half(0.95, 0.45, (-7.1, 1.6, 0.0), LILAC, (math.pi / 2, 0, math.radians(18)))
half(0.70, 0.40, (7.4, 1.4, 0.0), PINK, (math.pi / 2, 0, math.radians(-24)))
cyl(0.33, 1.7, (3.3, 2.4, 0.85), COBALT, bevel=0.1)
sphere(0.36, (-4.25, -1.4, 0.36), WHITE)
sphere(0.27, (1.35, -1.55, 0.27), LILAC)
torus(0.34, 0.15, (-0.15, -1.7, 0.15), PINK)
star(0.48, 0.2, 5, 0.22, (4.75, -1.4, 0.36), LIME, rot=(math.radians(60), 0, math.radians(20)), bevel=0.05)

world(color=(0.55, 0.58, 0.75), strength=0.55, visible=(0.072, 0.17, 0.74))
sun((-0.5, -0.55, 0.65), strength=2.6, angle=4.0)
area((6.0, -4.0, 3.0), (0, 0, 0.5), power=200, size=5.0)
camera((0, -17.5, 6.6), (0, 0.1, 0.75), lens=61)
render(out)
