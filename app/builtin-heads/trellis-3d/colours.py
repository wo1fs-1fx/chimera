"""The model's colours, brought to the picture's.

TRELLIS.2 paints from what it understood of the picture, and its hues drift: a teal comes back green. So the side the
picture was taken from is looked for (the one whose outline and colours fit it best), the colours the model shows there
are set beside the picture's, square by square, and every colour of the texture moves as the ones like it should, round
the back too. Where no side fits, or it would hardly change a thing, the texture stays as it is.
"""
import math

import numpy as np
from PIL import Image, ImageFilter

POINTS = 60000   # spots on the surface it's looked at by
FITS = 0.8       # how much of the two outlines has to be the same before a side counts as the picture's
LIGHT = 0.5      # how far a colour's lightness goes to the picture's, which has its light in it
STRENGTH = 0.5   # and its strength, which light and haze take away; its hue goes all the way
FAR = 0.16       # the furthest any colour moves (black to white is 1)
ALIKE = 0.05     # how near each other two colours are that move together
TABLE = 33       # steps a side of the table of colours that comes out

LMS = np.array([[0.4122214708, 0.5363325363, 0.0514459929], [0.2119034982, 0.6806995451, 0.1073969566],
                [0.0883024619, 0.2817188376, 0.6299787005]], dtype=np.float32)
LAB = np.array([[0.2104542553, 0.7936177850, -0.0040720468], [1.9779984951, -2.4285922050, 0.4505937099],
                [0.0259040371, 0.7827717662, -0.8086757660]], dtype=np.float32)
FROM_LMS, FROM_LAB = np.linalg.inv(LMS).astype(np.float32), np.linalg.inv(LAB).astype(np.float32)


def oklab(rgb):
    """Colours (sRGB, 0 to 1) as OKLab: lightness, then two numbers for hue and strength. Colours that look alike are near each other there."""
    c = np.asarray(rgb, dtype=np.float32)
    c = np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)
    return np.cbrt(np.maximum(c @ LMS.T, 0)) @ LAB.T


def srgb(lab):
    """And back."""
    c = np.clip((np.asarray(lab, dtype=np.float32) @ FROM_LAB.T) ** 3 @ FROM_LMS.T, 0, 1)
    return np.where(c <= 0.0031308, 12.92 * c, 1.055 * c ** (1 / 2.4) - 0.055)


def spots(pos, uv, tri, tex):
    """Spots spread evenly over the surface: where each is, which way it faces, and its colour."""
    a, b, c = pos[tri[:, 0]], pos[tri[:, 1]], pos[tri[:, 2]]
    face = np.cross(b - a, c - a)
    area = np.linalg.norm(face, axis=1)
    rng = np.random.default_rng(7)  # the same ones every time
    k = np.minimum(np.searchsorted(np.cumsum(area), rng.random(POINTS) * area.sum()), len(tri) - 1)
    u, v = rng.random(POINTS), rng.random(POINTS)
    over = u + v > 1
    u[over], v[over] = 1 - u[over], 1 - v[over]

    def between(x):
        return x[tri[k, 0]] * (1 - u - v)[:, None] + x[tri[k, 1]] * u[:, None] + x[tri[k, 2]] * v[:, None]
    at, h, w = between(uv) % 1, tex.shape[0], tex.shape[1]
    colour = tex[np.minimum((at[:, 1] * h).astype(int), h - 1), np.minimum((at[:, 0] * w).astype(int), w - 1)]
    return between(pos).astype(np.float32), (face[k] / np.maximum(area[k], 1e-12)[:, None]).astype(np.float32), colour


def from_side(p, n, yaw, pitch, w, h):
    """The object from there, in w x h squares that just hold it: which squares it covers, which spot shows in each (the
    nearest that faces the camera), and how wide it is by how tall."""
    t, f = math.radians(yaw), math.radians(pitch)
    to = np.array([math.sin(t) * math.cos(f), math.sin(f), math.cos(t) * math.cos(f)], dtype=np.float32)
    right = np.array([math.cos(t), 0, -math.sin(t)], dtype=np.float32)
    z = p @ to
    near = 3.2 / (3.2 - z)  # from about three times its size away, as most pictures are
    x, y = p @ right * near, p @ np.cross(to, right) * near
    wide, tall = max(1e-6, float(np.ptp(x))), max(1e-6, float(np.ptp(y)))
    at = np.minimum(((y.max() - y) / tall * h).astype(int), h - 1) * w + np.minimum(((x - x.min()) / wide * w).astype(int), w - 1)
    covered = np.zeros(w * h, dtype=bool)
    covered[at] = True
    facing = np.nonzero(n @ to > 0.1)[0]
    facing = facing[np.argsort(-z[facing], kind="stable")]
    squares, first = np.unique(at[facing], return_index=True)
    return covered, squares, facing[first], wide / tall


def toward(have, want):
    """Colours on their way to others: their hue, and lightness and strength part of the way."""
    a, b = (np.linalg.norm(c[:, 1:], axis=1, keepdims=True) for c in (have, want))
    hue = want[:, 1:] / np.maximum(b, 1e-6) * (a + STRENGTH * (b - a))
    sure = np.minimum(1, b / 0.04)  # a grey has no hue to speak of: there it's simply that grey
    return np.concatenate([have[:, :1] + LIGHT * (want[:, :1] - have[:, :1]), sure * hue + (1 - sure) * want[:, 1:]], axis=1)


def matched(pos, uv, tri, tex, picture, outline):
    """What brings the texture (tex, RGB) to the colours of the picture (the object, and its outline as a mask of the same
    size), as a Pillow filter for it. None when it had better stay as it is."""
    pos = np.asarray(pos, dtype=np.float32)
    pos = pos - (pos.max(axis=0) + pos.min(axis=0)) / 2
    pos = pos / max(1e-6, float(np.ptp(pos, axis=0).max()))
    p, n, colour = spots(pos, uv, tri, tex)
    lab = oklab(colour.astype(np.float32) / 255)
    ys, xs = np.nonzero(np.asarray(outline) > 127)
    if len(xs) < 100:
        return None
    box = (int(xs.min()), int(ys.min()), int(xs.max()) + 1, int(ys.max()) + 1)
    shape = (box[2] - box[0]) / (box[3] - box[1])
    picture, outline = picture.convert("RGB").crop(box), outline.crop(box)

    def squares_of(side):
        w, h = (side, max(8, round(side / shape))) if shape >= 1 else (max(8, round(side * shape)), side)
        cover = np.asarray(outline.resize((w, h), Image.BOX), dtype=np.float32).reshape(-1) / 255
        return w, h, cover, oklab(np.asarray(picture.resize((w, h), Image.BOX), dtype=np.float32).reshape(-1, 3) / 255)

    # The side it was taken from: all round and from a little above, the best few of those looked at more closely.
    w, h, cover, want = squares_of(56)
    solid = cover > 0.5

    def fit(yaw, pitch):
        covered, squares, spot, by = from_side(p, n, yaw, pitch, w, h)
        same = (covered & solid).sum() / max(1, (covered | solid).sum())
        both = solid[squares]
        off = np.minimum(np.linalg.norm(lab[spot][both] - want[squares][both], axis=1), 0.35).mean() if both.any() else 0.35
        return float(same - 0.6 * abs(math.log(by / shape)) - off), float(same), yaw, pitch

    some = []
    for f in sorted((fit(y, q) for y in range(-180, 180, 15) for q in (0, 12, 24, 36)), reverse=True):
        if len(some) < 6 and all(abs((f[2] - o[2] + 180) % 360 - 180) > 15 or abs(f[3] - o[3]) > 12 for o in some):
            some.append(f)
    for step in (7, 4, 2):
        some = sorted((max([f] + [fit(f[2] + a * step, f[3] + b * step) for a in (-1, 0, 1) for b in (-1, 0, 1) if a or b]) for f in some), reverse=True)[:3]
    _, same, yaw, pitch = some[0]
    if same < FITS:
        return None

    # The two side by side there, away from edges, where they never quite line up.
    w, h, cover, want = squares_of(112)
    _, squares, spot, _ = from_side(p, n, yaw, pitch, w, h)
    have = np.full((w * h, 3), np.nan, dtype=np.float32)
    have[squares] = lab[spot]
    want = np.where((cover > 0.95)[:, None], want, np.nan)
    calm = np.ones((h, w), dtype=bool)
    for grid in (have.reshape(h, w, 3), want.reshape(h, w, 3)):
        for by in ((0, 1), (1, 0), (0, -1), (-1, 0)):
            step = np.linalg.norm(grid - np.roll(grid, by, axis=(0, 1)), axis=2)
            calm &= np.where(np.isfinite(step), step, 1) < 0.08
    calm = calm.reshape(-1)
    if calm.sum() < 60:
        return None
    have, want = have[calm], want[calm]

    # The model's colours there in groups of ones alike, and the picture's colour for each.
    _, group = np.unique(np.floor(have / 0.04).astype(int), axis=0, return_inverse=True)
    group = group.reshape(-1)
    count = np.bincount(group)
    at, to, sure = [], [], []
    for g in np.nonzero(count >= max(4, len(have) * 0.002))[0]:
        there = want[group == g]
        middle = np.median(there, axis=0)
        if np.median(np.linalg.norm(there[:, 1:] - middle[1:], axis=1)) < 0.05:  # else it's all sorts there: not the same place
            at.append(have[group == g].mean(axis=0))
            to.append(middle)
            sure.append(min(1, count[g] / 25))
    if not at:
        return None
    at, sure = np.array(at, dtype=np.float32), np.array(sure, dtype=np.float32)
    go = toward(at, np.array(to, dtype=np.float32)) - at
    go *= np.minimum(1, FAR / np.maximum(np.linalg.norm(go, axis=1), 1e-6))[:, None]
    # A colour's hue is turned rather than pushed, so that a grey beside a teal that turns doesn't get a tint from it.
    hue, new = at[:, 1] + 1j * at[:, 2], at[:, 1] + go[:, 1] + 1j * (at[:, 2] + go[:, 2])
    strong = np.abs(hue) > 0.04
    turn = np.where(strong, new / np.where(strong, hue, 1), 1) - 1
    push = np.where(strong, 0, new - hue)

    def moved(c):
        near = sure * np.exp(-((c[:, None, :] - at) ** 2).sum(axis=2) / (2 * ALIKE ** 2))
        all_ = near.sum(axis=1)
        near = near / (all_ + 0.05)[:, None]  # a colour like none of them stays
        ab = c[:, 1] + 1j * c[:, 2]
        ab = ab + ab * (near @ turn) + near @ push
        return np.stack([c[:, 0] + near @ go[:, 0], ab.real, ab.imag], axis=1).astype(np.float32)

    goal = toward(have, want)
    before, after = (float(np.median(np.linalg.norm((c - goal)[:, 1:], axis=1))) for c in (have, moved(have)))
    if before < 0.01 or after > 0.75 * before:
        return None
    s = np.linspace(0, 1, TABLE, dtype=np.float32)
    b, g, r = np.meshgrid(s, s, s, indexing="ij")  # Pillow's order: red runs fastest
    every = np.stack([r, g, b], axis=-1).reshape(-1, 3)
    out = np.concatenate([srgb(moved(oklab(part))) for part in np.array_split(every, 16)])
    return ImageFilter.Color3DLUT(TABLE, out.astype(np.float32).reshape(-1), channels=3, target_mode="RGB")
