"""Cuts the character out of its picture and checks how it stands against the template's outline.
Runs on the Hunyuan3D port's Python, which has rembg, Pillow and numpy.

    python cutout.py <picture> <out.png> <template-alpha.png>   prints {"coverage": 0..1, ...}"""
import json, sys

import numpy as np
from PIL import Image


def outline(alpha):
    """The silhouette scaled to a fixed height and centred, so framing doesn't matter."""
    mask = alpha > 128
    ys, xs = np.where(mask)
    crop = Image.fromarray((mask[ys.min():ys.max() + 1, xs.min():xs.max() + 1] * 255).astype(np.uint8))
    h = 512
    crop = crop.resize((max(1, round(crop.width * h / crop.height)), h))
    canvas = Image.new("L", (1400, h), 0)
    canvas.paste(crop, ((canvas.width - crop.width) // 2, 0))
    return np.array(canvas) > 128


def main():
    picture, out, template = sys.argv[1:4]
    img = Image.open(picture).convert("RGBA")
    if (np.array(img.getchannel("A")) < 128).mean() < 0.02:  # opaque: cut the character out
        from rembg import new_session, remove

        img = remove(img, session=new_session("u2net"))
    alpha = np.array(img.getchannel("A"))
    if (alpha > 128).mean() < 0.01:
        print(json.dumps({"error": "nothing is left after cutting out the background: use a picture of one standing character on a plain backdrop"}))
        return
    img.save(out)
    want = outline(np.array(Image.open(template).convert("RGBA").getchannel("A")))
    got = outline(alpha)
    print(json.dumps({"coverage": round(float((want & got).sum() / want.sum()), 3), "size": list(img.size)}))


if __name__ == "__main__":
    main()
