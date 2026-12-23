import sand3d as s3d


def mug(d=84, h=96, wall=4.5):
    body = s3d.revolve("body", [(0, 0), (d / 2 - 5, 0), (d / 2, 5), (d / 2, h), (d / 2 - wall, h), (d / 2 - wall, 8), (0, 8)])
    handle = s3d.sweep("handle", s3d.ellipse(11, 17), s3d.spline([(d / 2 - 2, 0, h * 0.78), (d / 2 + 26, 0, h * 0.74),
                       (d / 2 + 30, 0, h * 0.42), (d / 2 - 2, 0, h * 0.2)]))
    cup = s3d.join(body, handle)
    s3d.soften(cup, 1.2, angle=50)
    return s3d.material(cup, "ceramic", color="#2f6f8f")
