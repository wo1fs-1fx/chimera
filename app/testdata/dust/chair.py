"""A low-poly wooden chair: four splayed legs, a dished seat, a slatted back."""
import sand3d as s3d


def chair(width=440, depth=430, seat_h=450, t=32):
    legs = add_legs(width, depth, seat_h, t)
    seat = s3d.at(seat_board(width, depth, t), z=seat_h - t)
    rails = add_rails(width, depth)
    back = add_back(width, depth, seat_h)
    for part in (seat, back):
        s3d.material(part, "oak")
    for part in legs + rails:
        s3d.material(part, "walnut")
    return s3d.assembly("chair", seat, *legs, *rails, back)


def seat_board(width, depth, t):
    board = s3d.extrude("seat", s3d.rect(width, depth, r=40), t)
    return s3d.chamfer(board, 6, edges="top")


def add_legs(width, depth, seat_h, t, inset=46):
    legs = []
    for sx in (-1, 1):
        for sy in (-1, 1):
            leg = s3d.wire("leg", [(sx * (width / 2 - 18), sy * (depth / 2 - 18), 0),
                                   (sx * (width / 2 - inset), sy * (depth / 2 - inset), seat_h - t + 4)], 34)
            legs.append(leg)
    return legs


def add_rails(width, depth, z=170, d=18):
    side = width / 2 - 32
    front = depth / 2 - 32
    return [s3d.wire("rail_side", [(sx * side, -front, z), (sx * side, front, z)], d) for sx in (-1, 1)] + \
        [s3d.wire("rail_cross", [(-side, 0, z), (side, 0, z)], d)]


def add_back(width, depth, seat_h, h=400, slats=5):
    y = depth / 2 - 26
    parts = [s3d.wire("post", [(sx * (width / 2 - 30), y, seat_h - 6), (sx * (width / 2 - 30), y + 50, seat_h + h)], 30)
             for sx in (-1, 1)]
    top = s3d.at(s3d.box("top_rail", width - 24, 26, 70), y=y + 48, z=seat_h + h - 60, rx=-7)
    parts.append(s3d.fillet(top, 6, edges="all"))
    pitch = (width - 120) / (slats - 1)
    for i in range(slats):
        x = -(width - 120) / 2 + i * pitch
        parts.append(s3d.wire("slat", [(x, y, seat_h - 6), (x, y + 44, seat_h + h - 50)], 16))
    return s3d.join(*parts)
