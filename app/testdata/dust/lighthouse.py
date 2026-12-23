import sand3d as s3d


def lighthouse(h=9000, base_d=3200, top_d=2100):
    """A striped lighthouse on a rock, its lantern room and gallery on top."""
    s3d.facets(32)
    rock = sea_rock(8200, 2600)
    stand = 1700
    tower = striped_tower(h, base_d, top_d, stand)
    door = front_door(base_d, stand)
    gallery = add_gallery(top_d, stand + h)
    lantern = add_lantern(top_d, stand + h)
    return s3d.assembly("lighthouse", rock, *tower, door, gallery, lantern)


def sea_rock(d, h):
    rock = s3d.loft("rock", s3d.station(0, d, d * 0.86, n=2.4), s3d.station(h * 0.45, d * 0.84, d * 0.7, x=150, n=2.2),
                    s3d.station(h * 0.8, d * 0.58, d * 0.52, x=60, n=2), rings=10)
    s3d.displace(rock, 320, 1500, noise="cells", octaves=2, seed=4)
    return s3d.material(rock, "rock")


def striped_tower(h, d, d2, z, bands=5):
    parts = []
    for i in range(bands):
        a, b = d + (d2 - d) * i / bands, d + (d2 - d) * (i + 1) / bands
        band = s3d.at(s3d.cone("band", a, h / bands + 5, d2=b), z=z + h * i / bands)
        parts.append(s3d.material(band, "plastic", color="#b3261e" if i % 2 else "#f4f1ea"))
    return parts


def front_door(d, z):
    slab = s3d.extrude("door", s3d.rect(900, 300, r=40), 1900)
    return s3d.material(s3d.at(slab, y=-d / 2 + 60, z=z + 60), "painted_metal", color="#23404f")


def add_gallery(d, z):
    deck = s3d.at(s3d.cylinder("deck", d + 1300, 180), z=z - 20)
    posts = s3d.at(s3d.cylinder("post", 60, 900), on=s3d.ring(16, d / 2 + 560), z=z + 140)
    rail = s3d.at(s3d.torus("rail", d + 1120 + 60, 70), z=z + 1000)
    return s3d.material(s3d.join(deck, *posts, rail), "painted_metal", color="#2b2f33")


def add_lantern(d, z):
    glass = s3d.material(s3d.at(s3d.cylinder("glass", d - 500, 1500), z=z + 140), "glass")
    lamp = s3d.material(s3d.at(s3d.sphere("lamp", 800), z=z + 480), "light", color="#ffd98a")
    stem = s3d.material(s3d.at(s3d.cylinder("lamp_stem", 240, 420), z=z + 120), "steel")
    roof = s3d.material(s3d.at(s3d.cone("roof", d - 100, 900, d2=160), z=z + 1600), "painted_metal", color="#b3261e")
    ball = s3d.material(s3d.at(s3d.sphere("ball", 320), z=z + 2420), "steel")
    return s3d.group("lantern", glass, stem, lamp, roof, ball)
