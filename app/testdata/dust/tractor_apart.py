import math

import sand3d as s3d

RED = "#c8261c"
DARK = "#22252a"
CREAM = "#f2e6c8"


def tractor(wheel_r=46, wheel_w=30, front_r=26, front_w=20):
    """A red toy tractor: two big wheels behind, two small ones in front, a hood, a seat and a chimney."""
    body = hull_body(wheel_r)
    hood = engine_hood(wheel_r)
    grille = front_grille(wheel_r)
    chimney = exhaust(wheel_r)
    cab = seat_and_wheel(wheel_r)
    rear = [wheel("rear_wheel", wheel_r, wheel_w, (-52, sy * 46, wheel_r), sy) for sy in (-1, 1)]
    front = [wheel("front_wheel", front_r, front_w, (62, sy * 40, front_r), sy) for sy in (-1, 1)]
    axles = [axle("rear_axle", -52, wheel_r, 100), axle("front_axle", 62, front_r, 88)]
    return s3d.assembly("tractor", body, hood, grille, chimney, cab, *rear, *front, *axles)


def hull_body(r):
    body = s3d.at(s3d.extrude("body", s3d.rect(150, 46, r=8), 26), x=2, z=r - 16)
    s3d.fillet(body, 4, edges="top")
    fenders = [s3d.at(s3d.extrude("fender", s3d.rect(74, 26, r=6), 6), x=-52, y=sy * 34, z=2 * r + 4) for sy in (-1, 1)]
    braces = [s3d.at(s3d.box("brace", 40, 10, 2 * r + 4 - (r + 8)), x=-40, y=sy * 24, z=r + 6) for sy in (-1, 1)]
    return s3d.material(s3d.join(body, *fenders, *braces), "painted_metal", color=RED)


def engine_hood(r):
    hood = s3d.at(s3d.extrude("hood", s3d.rect(86, 40, r=6), 36), x=40, z=r + 6)
    return s3d.material(s3d.fillet(hood, 4, edges="top"), "painted_metal", color=RED)


def front_grille(r):
    plate = s3d.at(s3d.box("grille", 4, 32, 28), x=84, z=r + 9)
    lamps = [s3d.at(s3d.cylinder("lamp", 9, 5), x=84, y=sy * 10, z=r + 30, ry=90) for sy in (-1, 1)]
    s3d.material(plate, "painted_metal", color=DARK)
    return s3d.group("front", plate, *[s3d.material(l, "plastic", color=CREAM) for l in lamps])


def exhaust(r):
    pipe = s3d.at(s3d.cylinder("chimney", 9, 40), x=52, y=0, z=r + 40)
    cap = s3d.at(s3d.cone("cap", 14, 8, d2=9), x=52, y=0, z=r + 78)
    return s3d.material(s3d.join(pipe, cap), "painted_metal", color=DARK)


def seat_and_wheel(r):
    seat = s3d.at(s3d.extrude("seat", s3d.rect(34, 34, r=8), 10), x=-46, z=r + 8)
    back = s3d.at(s3d.extrude("seat_back", s3d.rect(8, 34, r=3), 30), x=-60, z=r + 14)
    column = s3d.wire("steering_column", [(0, 0, r + 6), (-16, 0, r + 50)], 5)
    rim = s3d.at(s3d.torus("steering_wheel", 30, 4), x=-16, z=r + 48, ry=-20)
    spoke = s3d.at(s3d.box("spoke", 28, 4, 3), x=-16, z=r + 49, ry=-20)
    s3d.material(seat, "plastic", color=DARK)
    s3d.material(back, "plastic", color=DARK)
    for part in (column, rim, spoke):
        s3d.material(part, "painted_metal", color=DARK)
    return s3d.group("cockpit", seat, back, column, rim, spoke)


def wheel(name, r, w, centre, side):
    tyre = s3d.revolve("tyre", [(r * 0.55, 0), (r * 0.92, 0), (r, w * 0.2), (r, w * 0.8), (r * 0.92, w), (r * 0.55, w)])
    lugs = [s3d.at(s3d.box("lug", r * 0.14, w * 0.96, r * 0.16), x=r * 0.98 * math.cos(a), y=r * 0.98 * math.sin(a), z=w * 0.5 - r * 0.08,
                   rz=math.degrees(a)) for a in [2 * math.pi * k / 14 for k in range(14)]]
    lugs = [s3d.at(l, rx=0) for l in lugs]
    tyre = s3d.join(tyre, *lugs)
    hub = s3d.at(s3d.cylinder("hub", r * 1.12, w * 0.7), z=w * 0.15)
    s3d.material(tyre, "rubber")
    s3d.material(hub, "painted_metal", color=CREAM)
    whole = s3d.group(name, tyre, hub)
    x, y, z = centre
    return s3d.at(whole, x=x, y=y + side * w / 2, z=z, rx=90)


def axle(name, x, z, length):
    return s3d.material(s3d.at(s3d.cylinder(name, 10, length), x=x, y=length / 2, z=z, rx=90), "steel")
