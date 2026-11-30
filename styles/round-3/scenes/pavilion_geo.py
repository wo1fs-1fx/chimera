"""The pavilion as plain boxes (centre, size, kind), in metres: the render and the line drawing
are both made from this, so they show the same building."""


def boxes():
    out = []

    def add(kind, cx, cy, cz, sx, sy, sz):
        out.append((kind, (cx, cy, cz), (sx, sy, sz)))

    add("slab", 0, 0, 0.25, 14, 8, 0.5)  # plinth
    for k in range(3):
        add("step", -1.0, -4.25 - 0.36 * k, 0.40 - 0.16 * k, 4.2, 0.36, 0.16)
    for x in (-6.2, -2.1, 2.1, 6.2):
        for y in (-3.3, 3.2):
            add("column", x, y, 2.1, 0.12, 0.12, 3.2)
    add("slab", 0.5, -0.3, 3.86, 15.2, 8.8, 0.32)  # first roof
    add("solid", 0, 2.75, 2.1, 10.8, 0.25, 3.2)
    add("solid", 1.6, 0.6, 2.1, 0.2, 3.4, 3.2)
    for i in range(13):  # front glass mullions
        add("mullion", -5.4 + i * 0.9, -2.2, 2.1, 0.06, 0.1, 3.2)
    add("mullion", 0, -2.2, 0.56, 10.86, 0.1, 0.1)
    add("mullion", 0, -2.2, 3.64, 10.86, 0.1, 0.1)
    for x in (-5.4, 5.4):
        for i in range(1, 6):
            add("mullion", x, -2.2 + i * 0.95, 2.1, 0.1, 0.06, 3.2)
    add("glass", 0, -2.2, 2.1, 10.8, 0.02, 3.2)
    add("glass", -5.4, 0.25, 2.1, 0.02, 4.9, 3.2)
    add("glass", 5.4, 0.25, 2.1, 0.02, 4.9, 3.2)
    # the upper floor
    for i in range(8):
        add("mullion", -5.6 + i * 0.86, -1.3, 4.70, 0.06, 0.1, 1.36)
    for x in (-5.6, 0.42):
        for i in range(1, 5):
            add("mullion", x, -1.3 + i * 0.9, 4.70, 0.1, 0.06, 1.36)
    add("glass", -2.59, -1.3, 4.70, 6.02, 0.02, 1.36)
    add("glass", -5.6, 0.5, 4.70, 0.02, 3.6, 1.36)
    add("glass", 0.42, 0.5, 4.70, 0.02, 3.6, 1.36)
    add("solid", -2.59, 2.3, 4.70, 6.02, 0.2, 1.36)
    add("slab", -2.3, 0.35, 5.53, 7.6, 4.8, 0.3)  # upper roof
    for k in range(13):  # the stair seen through the glass
        add("stair", 2.4 + 0.22 * k, 1.4, 0.62 + 0.24 * k, 0.24, 1.1, 0.06)
    add("furniture", -3.2, 0.2, 0.80, 2.4, 0.9, 0.55)
    add("furniture", -1.1, -0.6, 0.66, 1.0, 0.7, 0.28)
    add("furniture", 3.8, -0.8, 0.95, 0.9, 0.9, 0.9)
    return out
