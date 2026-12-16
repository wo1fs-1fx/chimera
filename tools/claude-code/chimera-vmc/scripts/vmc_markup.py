#!/usr/bin/env python3
"""vmc_markup.py - the person's strokes on one panel of a marked-up round sheet, put back where they fall in
that panel's own picture, for `chimera vmc snap --markup`.

  python3 vmc_markup.py --sheet renders/compare/round05/TL40_round05_compare_A.png \
      --edits TL40_round05_compare_A_edits.png --panel 1B --out renders/markup/round05/vmc_1B.png

Why not give the _edits.png itself to `chimera vmc snap --markup`: Chimera reads a markup as strokes drawn over
one of its views, and counts strongly red pixels as "wrong here". A round sheet (compare_sheets.py round) holds
several panels, each scaled, and its own red "1B MODEL" labels, so the sheet's labels and the other panels'
strokes would land on the wrong parts, and those parts would count as asked about.

What this writes: a see-through PNG the size of the panel's source picture (the row's photo: the matched-camera
render is resized to it, so both share its pixels), holding only what the person drew on that one panel (the
edits against the sheet as it was sent, as markup_extract.py finds them), in the colours they drew. It lines up
with a Chimera view from the same camera with the photo's shape (e.g. --view camera=Cam_Match_014@1024x683 for
a 3000 x 2000 photo), rendered in the same pose as the panel.

Exit codes: 0 written; 1 an error (said on stderr); 4 no strokes on that panel (nothing written: snap without
--markup). Needs numpy + Pillow, as the round sheet tools do.
"""
import argparse
import json
import math
import os
import sys

import numpy as np
from PIL import Image


def find_panel(layout, name):
    for p in layout.get('panels', []):
        if p.get('panel') == name:
            return p
    return None


def resolve(path, roots):
    """A path from the layout: as written (absolute, or relative to where the sheet was made), else under a root."""
    if not path:
        return None
    if os.path.isabs(path):
        return path if os.path.isfile(path) else None
    for root in roots:
        q = os.path.join(root, path)
        if os.path.isfile(q):
            return q
    return None


def parse_size(s):
    try:
        w, h = s.lower().split('x')
        w, h = int(w), int(h)
    except ValueError:
        raise SystemExit('vmc_markup: --frame is WIDTHxHEIGHT, like 3000x2000')
    if w < 1 or h < 1:
        raise SystemExit('vmc_markup: --frame is WIDTHxHEIGHT, like 3000x2000')
    return w, h


def frame_of(layout, panel, roots, given):
    """The size of the picture the panel shows (cropped or not), and where it came from.

    compare_sheets.py resizes the render to the row's photo and crops both the same way, so the frame is the
    photo's size. Without the photo, the panel's own source picture is tried; without either, a panel with no
    crop shows its whole frame, so the frame is its size on the sheet over its scale."""
    if given:
        return given, '--frame'
    row = panel['panel'][:-1]
    photo = find_panel(layout, row + 'A')
    for cand in ([photo] if photo else []) + [panel]:
        src = resolve(cand.get('src'), roots)
        if src:
            with Image.open(src) as im:
                return im.size, src
    if panel.get('src_crop'):
        raise SystemExit("vmc_markup: can't find the row's photo (%s) to know the full picture's size: run this from "
                         "the project folder, or give --frame WIDTHxHEIGHT (the photo's size)"
                         % ((photo or panel).get('src') or 'no path in the layout'))
    x0, y0, x1, y1 = panel['rect']
    s = float(panel['scale'])
    return (int(round((x1 - x0) / s)), int(round((y1 - y0) / s))), 'the sheet'


def grow(mask, n):
    """mask grown by n pixels (8-neighbour), so thin strokes survive being made smaller."""
    m = mask.copy()
    for _ in range(n):
        p = np.pad(m, 1)
        m = (p[1:-1, 1:-1] | p[:-2, 1:-1] | p[2:, 1:-1] | p[1:-1, :-2] | p[1:-1, 2:] |
             p[:-2, :-2] | p[:-2, 2:] | p[2:, :-2] | p[2:, 2:])
    return m


def panel_strokes(sheet, edits, panel, thr):
    """What the person drew on the panel: an RGBA picture the panel's size, see-through where nothing changed."""
    a = np.asarray(sheet, dtype=np.int16)
    b = np.asarray(edits, dtype=np.int16)
    H, W = a.shape[:2]
    x0, y0, x1, y1 = (int(round(v)) for v in panel['rect'])
    x0, y0, x1, y1 = max(0, x0), max(0, y0), min(W, x1), min(H, y1)
    if x1 <= x0 or y1 <= y0:
        raise SystemExit('vmc_markup: panel %s lies outside the sheet' % panel['panel'])
    drawn = np.abs(a[y0:y1, x0:x1] - b[y0:y1, x0:x1]).max(axis=2) > thr
    rgba = np.zeros((y1 - y0, x1 - x0, 4), np.uint8)
    rgba[..., :3] = b[y0:y1, x0:x1]
    rgba[..., 3] = np.where(drawn, 255, 0)
    return rgba, drawn


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--sheet', required=True, help='the sheet exactly as it was sent')
    ap.add_argument('--edits', required=True, help="the person's marked-up copy (_edits.png, _tweaks.png)")
    ap.add_argument('--layout', help='defaults to <sheet>.layout.json, written by compare_sheets.py round')
    ap.add_argument('--panel', required=True, help="the panel the strokes are on, like 1B (the main view's MODEL panel)")
    ap.add_argument('--out', required=True, help='the PNG to write, for chimera vmc snap --markup')
    ap.add_argument('--frame', help="the full picture's size, WIDTHxHEIGHT, when the row's photo can't be found")
    ap.add_argument('--project', default='.', help='where the layout\'s relative paths start (default: here)')
    ap.add_argument('--thr', type=int, default=45, help='per-channel difference that counts as drawn (as markup_extract.py)')
    a = ap.parse_args(argv)

    layout_path = a.layout or a.sheet + '.layout.json'
    if not os.path.isfile(layout_path):
        raise SystemExit("vmc_markup: there's no layout at %s: compare_sheets.py round writes it beside the sheet"
                         % layout_path)
    with open(layout_path) as fh:
        layout = json.load(fh)
    panel = find_panel(layout, a.panel)
    if panel is None:
        names = ', '.join(p.get('panel', '?') for p in layout.get('panels', []))
        raise SystemExit("vmc_markup: the sheet has no panel %s (it has %s)" % (a.panel, names or 'none'))
    if panel.get('kind') != 'model':
        print('vmc_markup: panel %s is the %s, not the MODEL: red on the model means "wrong here"'
              % (a.panel, (panel.get('kind') or '?').upper()), file=sys.stderr)

    roots = [os.getcwd(), os.path.abspath(a.project), os.path.dirname(os.path.abspath(layout_path))]
    (fw, fh), frame_from = frame_of(layout, panel, roots, parse_size(a.frame) if a.frame else None)

    sheet = Image.open(a.sheet).convert('RGB')
    edits = Image.open(a.edits).convert('RGB')
    if edits.size != sheet.size:
        if abs(edits.width / edits.height - sheet.width / sheet.height) > 0.01:
            print('vmc_markup: the edits have another shape than the sheet: scaled to fit, so check the result',
                  file=sys.stderr)
        edits = edits.resize(sheet.size, Image.LANCZOS)
    rgba, drawn = panel_strokes(sheet, edits, panel, a.thr)
    if not drawn.any():
        if os.path.isfile(a.out):
            os.remove(a.out)  # an older round's strokes must not be taken for this one's
        print('vmc_markup: nothing drawn on panel %s: snap without --markup' % a.panel, file=sys.stderr)
        return 4

    # Where the panel's picture sits in the frame: its crop (in frame pixels), or all of it.
    crop = panel.get('src_crop') or [0, 0, fw, fh]
    cx0, cy0, cx1, cy1 = (int(round(float(v))) for v in crop)
    rw, rh = max(1, cx1 - cx0), max(1, cy1 - cy0)
    s = float(panel['scale'])
    if s > 1:  # the panel shows the picture bigger than it is: thicken strokes before making them smaller
        n = int(math.ceil(s)) - 1
        thick = grow(drawn, n)
        rgba[..., 3] = np.where(thick, 255, 0)
        if n:  # the grown edge takes the colour of the nearest stroke pixel only roughly: the stroke's own
            ys, xs = np.nonzero(drawn)
            rgba[thick & ~drawn, :3] = np.median(rgba[ys, xs, :3], axis=0).astype(np.uint8)
    layer = Image.fromarray(rgba, 'RGBA').resize((rw, rh), Image.NEAREST)
    out = Image.new('RGBA', (fw, fh), (0, 0, 0, 0))
    out.paste(layer, (cx0, cy0))
    os.makedirs(os.path.dirname(os.path.abspath(a.out)) or '.', exist_ok=True)
    out.save(a.out)
    print(json.dumps({'panel': a.panel, 'kind': panel.get('kind'), 'frame': [fw, fh], 'frame_from': frame_from,
                      'crop': [cx0, cy0, cx1, cy1], 'drawn_px': int(drawn.sum()), 'out': a.out}))
    return 0


if __name__ == '__main__':
    sys.exit(main())
