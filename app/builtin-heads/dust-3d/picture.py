"""Fits a picture for Dust, in Blender: see-through parts flattened on white, then width x height at most
512 x 512 with both sides multiples of 32, as Dust's model card does it (its fit(), with Pillow's Lanczos).
Blender reads the PNG, JPEG or WebP; numpy does the rest; the PNG is written here, byte for byte.

  blender -b --factory-startup --python picture.py -- <in> <out.png> <EXIF orientation 1-8>
"""
import math
import struct
import sys
import zlib

import bpy
import numpy as np

src, dst, turn = sys.argv[sys.argv.index("--") + 1:][:3]

image = bpy.data.images.load(src, check_existing=False)
image.colorspace_settings.name = "Non-Color"  # the values as stored: no colour management on the way in
image.alpha_mode = "STRAIGHT"
w, h = image.size
if not w or not h:
    print("PICTURE_FAILED Blender couldn't read the picture")
    sys.exit(1)
real = (w, h)
if w * h > 2048 * 2048:  # a phone's 48 megapixels would take gigabytes below, and end at 512 pixels all the same
    k = math.sqrt(2048 * 2048 / (w * h))
    image.scale(max(1, int(w * k)), max(1, int(h * k)))
    w, h = image.size
px = np.empty(w * h * 4, np.float32)
image.pixels.foreach_get(px)
a = px.reshape(h, w, 4)[::-1].astype(np.float64)  # Blender keeps the bottom row first

# turned as the camera said (EXIF orientation), as a person sees it
a = {"2": lambda x: x[:, ::-1], "3": lambda x: x[::-1, ::-1], "4": lambda x: x[::-1],
     "5": lambda x: x.transpose(1, 0, 2), "6": lambda x: np.rot90(x, -1),
     "7": lambda x: x[::-1, ::-1].transpose(1, 0, 2), "8": lambda x: np.rot90(x, 1)}.get(turn, lambda x: x)(a)
h, w = a.shape[:2]
if turn in ("5", "6", "7", "8"):  # it was lying on its side
    real = real[::-1]

# white under what's see-through, as Image.paste(rgba, mask=alpha) on white does
alpha = np.clip(a[..., 3:4], 0, 1)
rgb = np.clip(a[..., :3], 0, 1) * alpha + (1 - alpha)

# the card's sizes: sides rounded to 32, and if that's more than 512 x 512, scaled down to fit, rounded down
W, H = max(32, round(w / 32) * 32), max(32, round(h / 32) * 32)
if W * H > 512 * 512:
    beta = math.sqrt(w * h / (512 * 512))
    W, H = max(32, int(w / beta / 32) * 32), max(32, int(h / beta / 32) * 32)


def lanczos(n_in, n_out):
    """Weights taking n_in samples to n_out, Lanczos 3 widened when shrinking (as Pillow does)."""
    scale = n_in / n_out
    wide = max(scale, 1.0)
    m = np.zeros((n_out, n_in))
    for i in range(n_out):
        centre = (i + 0.5) * scale
        lo, hi = max(0, int(math.floor(centre - 3 * wide))), min(n_in, int(math.ceil(centre + 3 * wide)))
        x = (np.arange(lo, hi) + 0.5 - centre) / wide
        k = np.where(np.abs(x) < 3, np.sinc(x) * np.sinc(x / 3), 0.0)
        if k.sum():
            m[i, lo:hi] = k / k.sum()
    return m


out = np.tensordot(lanczos(h, H), rgb, axes=(1, 0))              # rows
out = np.tensordot(out, lanczos(w, W), axes=(1, 1)).transpose(0, 2, 1)  # columns
out = np.clip(np.round(out * 255), 0, 255).astype(np.uint8)

rows = b"".join(b"\x00" + out[y].tobytes() for y in range(H))


def chunk(kind, data):
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)


with open(dst, "wb") as f:
    f.write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", W, H, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows, 6)) + chunk(b"IEND", b""))
print("PICTURE_OK %d %d %d %d" % (*real, W, H))
