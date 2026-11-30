"""A container yard seen from above at dusk: rows of stacked boxes with their ribs, painted
lanes, trucks and two gantry cranes."""
import math, os, random, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *

random.seed(23)
out = args()[0]
setup(1600, 1000, samples=96, exposure=0.55)

paints = [(0.05, 0.22, 0.33), (0.02, 0.08, 0.18), (0.62, 0.63, 0.62), (0.06, 0.33, 0.36), (0.38, 0.09, 0.05),
          (0.12, 0.14, 0.17), (0.04, 0.16, 0.26), (0.55, 0.36, 0.08)]
weights = [5, 5, 3, 4, 2, 3, 4, 1]
mats = [mat("c%d" % i, c, rough=0.48, metallic=0.25, coat=0.2) for i, c in enumerate(paints)]
asphalt = bumpy(mat("asphalt", (0.022, 0.026, 0.032), rough=0.85), scale=8, strength=0.1)
line = mat("line", (0.5, 0.5, 0.48), rough=0.8)
steel = mat("crane", (0.75, 0.42, 0.06), rough=0.4, metallic=0.3)
dark = mat("dark", (0.01, 0.01, 0.012), rough=0.6)
lamp = mat("lamp", (1, 0.8, 0.5), emit=(1.0, 0.75, 0.45), strength=9)


def container(x, y, z, m):
    box((2.4, 0.98, 1.0), (x, y, z), m, bevel=0.025, segments=1)
    for k in range(11):  # ribs on the roof
        box((0.08, 0.92, 0.035), (x - 1.0 + k * 0.2, y, z + 0.505), m)
    box((0.025, 0.9, 0.9), (x + 1.21, y, z), dark)


box((90, 70, 0.2), (0, 0, -0.1), asphalt)
for col in range(-8, 9):
    for row in range(-12, 13):
        x, y = col * 2.65, row * 1.12
        if row % 5 in (0,) or col % 6 == 0:
            continue
        height = random.choice([0, 1, 2, 2, 3, 3])
        m = random.choices(mats, weights)[0]
        for h in range(height):
            if random.random() < 0.35:
                m = random.choices(mats, weights)[0]
            container(x, y, 0.52 + h * 1.02, m)
for row in range(-12, 13, 5):
    y = row * 1.12
    box((60, 0.05, 0.01), (0, y - 0.42, 0.01), line)
    box((60, 0.05, 0.01), (0, y + 0.42, 0.01), line)
    for _ in range(2):  # trucks in the lanes
        x = random.uniform(-18, 18)
        container(x, y, 0.75, random.choices(mats, weights)[0])
        box((0.75, 0.9, 0.8), (x + 1.75, y, 0.55), mats[2], bevel=0.12)
for col in range(-8, 9, 6):
    x = col * 2.65
    for k in range(-26, 27, 2):
        box((0.06, 0.7, 0.01), (x, k * 0.55, 0.01), line)
    for y in (-9, 0, 9):
        sphere(0.12, (x + 1.1, y + 2.5, 2.6), lamp, sub=2)
        rod((x + 1.1, y + 2.5, 0), (x + 1.1, y + 2.5, 2.55), 0.05, dark)
for cy in (-5.6, 7.9):  # gantry cranes straddling the stacks
    for y in (cy - 1.7, cy + 1.7):
        for x in (-6.5, 9.5):
            box((0.3, 0.3, 5.2), (x, y, 2.6), steel, bevel=0.03)
        box((17.2, 0.28, 0.34), (1.5, y, 5.3), steel, bevel=0.03)
    box((0.8, 3.9, 0.35), (random.uniform(-4, 7), cy, 5.58), dark, bevel=0.08)
    box((0.9, 2.6, 0.25), (1.5, cy, 5.45), steel)

world(color=(0.012, 0.03, 0.075), strength=1.0)
sun((-0.65, 0.5, 0.22), strength=2.6, color=(1.0, 0.55, 0.32), angle=1.0)
sun((0.3, -0.4, 0.85), strength=0.9, color=(0.45, 0.6, 1.0), angle=8.0)
camera((0, -13.0, 30.0), (0.0, -0.6, 0), lens=52)
render(out)
