#!/usr/bin/env python3
"""Tests for scripts/vmc_markup.py: the strokes of one panel of a round sheet put back in its picture's pixels.

  python3 -I tests/test_vmc_markup.py [--compare-sheets <path to the machine skill's compare_sheets.py>]

With --compare-sheets it also makes a real sheet with the machine-modeling skill's own tool (written to a
temporary folder) and checks a stroke drawn on its MODEL panel comes back where it was drawn. Needs numpy and
Pillow. Prints one line a check and exits 1 when any fails.
"""
import argparse
import importlib.util
import json
import os
import subprocess
import sys
import tempfile

import numpy as np
from PIL import Image, ImageDraw

HERE = os.path.dirname(os.path.abspath(__file__))
TOOL = os.path.join(HERE, '..', 'scripts', 'vmc_markup.py')
FAILED = []


def check(ok, what):
    print(('ok    ' if ok else 'FAIL  ') + what)
    if not ok:
        FAILED.append(what)


def run(*args):
    r = subprocess.run([sys.executable, '-I', TOOL] + list(args), capture_output=True, text=True)
    return r.returncode, r.stdout, r.stderr


def centre_of(path, red=True):
    """The middle of a PNG's drawn pixels (strongly red ones, as Chimera reads a markup, when red)."""
    a = np.asarray(Image.open(path).convert('RGBA')).astype(int)
    m = a[..., 3] > 0
    if red:
        m &= (a[..., 0] > 170) & (a[..., 1] < 90) & (a[..., 2] < 90)
    ys, xs = np.nonzero(m)
    if len(xs) == 0:
        return None
    return float(xs.mean()), float(ys.mean()), int(m.sum())


def made_sheet(tmp, crop=None, scale_to=590):
    """A two-panel sheet as compare_sheets.py lays one out: a 1200 x 800 photo and render, row 1, a red label."""
    frame = (1200, 800)
    photo = Image.new('RGB', frame, (190, 180, 160))
    ImageDraw.Draw(photo).rectangle([300, 200, 900, 600], fill=(230, 110, 20))
    photo.save(os.path.join(tmp, 'photo.jpg'))
    render = Image.new('RGBA', frame, (0, 0, 0, 0))
    ImageDraw.Draw(render).rectangle([310, 210, 890, 590], fill=(150, 150, 150, 255))
    # a part painted red in the render: on the sheet as sent too, so it isn't a stroke
    ImageDraw.Draw(render).rectangle([700, 500, 820, 570], fill=(215, 25, 25, 255))
    render.save(os.path.join(tmp, 'render.png'))
    cw, ch = (crop[2] - crop[0], crop[3] - crop[1]) if crop else frame
    s = scale_to / cw
    pw, ph = scale_to, int(round(ch * s))
    W, H = 16 + pw + 14 + pw + 16, 102 + ph + 40
    sheet = Image.new('RGB', (W, H), (255, 255, 255))
    d = ImageDraw.Draw(sheet)
    d.text((16, 20), 'Test machine - photo vs model, round 5, sheet A', fill=(15, 15, 15))
    shown = [photo.crop(crop) if crop else photo, render.crop(crop) if crop else render]
    panels = []
    for i, (key, kind, img, src) in enumerate([('1A', 'photo', shown[0], 'photo.jpg'),
                                                ('1B', 'model', shown[1], 'render.png')]):
        x = 16 + i * (pw + 14)
        d.text((x, 86), key + ' ' + kind.upper(), fill=(20, 150, 40) if kind == 'photo' else (200, 20, 20))
        d.rectangle([x, 84, x + 60, 96], outline=(200, 20, 20) if kind == 'model' else (20, 150, 40))
        tile = Image.new('RGB', img.size, (236, 236, 236))
        tile.paste(img, (0, 0), img if img.mode == 'RGBA' else None)
        sheet.paste(tile.resize((pw, ph), Image.LANCZOS), (x, 102))
        panels.append({'panel': key, 'kind': kind, 'rect': [x, 102, x + pw, 102 + ph], 'src': src,
                       'src_crop': list(crop) if crop else None, 'scale': s})
    sp = os.path.join(tmp, 'sheet.png')
    sheet.save(sp)
    with open(sp + '.layout.json', 'w') as fh:
        json.dump({'sheet': sp, 'size': [W, H], 'panels': panels}, fh)
    return sp, panels, frame


def to_sheet(panel, fx, fy):
    """A point of the frame on the sheet, through the panel's crop and scale."""
    x0, y0 = panel['rect'][:2]
    ox, oy = (panel['src_crop'] or [0, 0])[:2]
    s = panel['scale']
    return x0 + (fx - ox) * s, y0 + (fy - oy) * s


def ring(img, cx, cy, r, colour=(235, 25, 25), width=4):
    ImageDraw.Draw(img).ellipse([cx - r, cy - r, cx + r, cy + r], outline=colour, width=width)


def test_whole_panel(tmp):
    sp, panels, frame = made_sheet(tmp)
    model, photo = panels[1], panels[0]
    edits = Image.open(sp).convert('RGB')
    sx, sy = to_sheet(model, 450, 300)
    ring(edits, sx, sy, 22)
    gx, gy = to_sheet(photo, 600, 400)  # green on the photo panel: another panel, so not in 1B's markup
    ImageDraw.Draw(edits).line([gx - 30, gy, gx + 30, gy], fill=(30, 200, 40), width=4)
    ring(edits, 8, 8, 6)  # a red mark outside every panel
    ep = os.path.join(tmp, 'sheet_edits.png')
    edits.save(ep)
    out = os.path.join(tmp, 'vmc_1B.png')
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1B', '--out', out, '--project', tmp)
    check(code == 0, 'a ring on the MODEL panel is written (exit %d %s)' % (code, se.strip()))
    if code != 0:
        return
    im = Image.open(out)
    check(im.size == frame and im.mode == 'RGBA', 'the markup is the photo\'s size, see-through: %s %s' % (im.size, im.mode))
    c = centre_of(out)
    check(c is not None and abs(c[0] - 450) <= 3 and abs(c[1] - 300) <= 3,
          'the ring lands where it was drawn over the render (450, 300): %s' % (c,))
    a = np.asarray(im)
    green = (a[..., 3] > 0) & (a[..., 1] > 150) & (a[..., 0] < 100)
    check(not green.any(), "the photo panel's green trace isn't in the model panel's markup")
    alpha = a[..., 3] > 0
    ys, xs = np.nonzero(alpha)
    check(xs.min() > 380 and xs.max() < 520 and ys.min() > 230 and ys.max() < 370,
          'nothing else is drawn: the sheet\'s red labels, the render\'s red paint and the mark outside the panels '
          'are left out (box %d-%d, %d-%d)' % (xs.min(), xs.max(), ys.min(), ys.max()))
    info = json.loads(so)
    check(info['frame'] == list(frame) and info['frame_from'].endswith('photo.jpg'),
          'the frame comes from the row\'s photo: %s from %s' % (info['frame'], info['frame_from']))


def test_cropped_panel(tmp):
    crop = [100, 50, 1100, 750]
    sp, panels, frame = made_sheet(tmp, crop=crop)
    model = panels[1]
    edits = Image.open(sp).convert('RGB')
    sx, sy = to_sheet(model, 820, 600)
    ring(edits, sx, sy, 18)
    ep = os.path.join(tmp, 'sheet_edits.png')
    edits.save(ep)
    out = os.path.join(tmp, 'vmc_1B.png')
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1B', '--out', out, '--project', tmp)
    check(code == 0, 'a cropped panel is written (exit %d %s)' % (code, se.strip()))
    if code != 0:
        return
    check(Image.open(out).size == frame, 'a cropped panel\'s markup is still the whole photo\'s size')
    c = centre_of(out)
    check(c is not None and abs(c[0] - 820) <= 3 and abs(c[1] - 600) <= 3,
          'a ring on a cropped panel lands where it was drawn (820, 600): %s' % (c,))
    # Without the photo there's no knowing how big the whole picture is: it says so, unless told with --frame.
    os.rename(os.path.join(tmp, 'photo.jpg'), os.path.join(tmp, 'photo-away.jpg'))
    os.rename(os.path.join(tmp, 'render.png'), os.path.join(tmp, 'render-away.png'))
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1B', '--out', out, '--project', tmp)
    check(code == 1 and '--frame' in se, 'a cropped panel without its photo asks for --frame: %s' % se.strip())
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1B', '--out', out, '--frame', '1200x800')
    c = centre_of(out)
    check(code == 0 and c is not None and abs(c[0] - 820) <= 3 and abs(c[1] - 600) <= 3,
          'with --frame it lands right without the photo: %s' % (c,))


def test_nothing_drawn_and_errors(tmp):
    sp, panels, frame = made_sheet(tmp)
    edits = Image.open(sp).convert('RGB')
    ring(edits, *to_sheet(panels[0], 600, 400), 20)  # only on the PHOTO panel
    ep = os.path.join(tmp, 'sheet_edits.png')
    edits.save(ep)
    out = os.path.join(tmp, 'vmc_1B.png')
    Image.new('RGBA', frame, (255, 0, 0, 255)).save(out)  # an older round's markup at the same path
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1B', '--out', out, '--project', tmp)
    check(code == 4 and 'without --markup' in se, 'nothing drawn on the panel: exit 4 and why (%d)' % code)
    check(not os.path.exists(out), "an older markup at --out is taken away, so it can't pass for this round's")
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '3B', '--out', out, '--project', tmp)
    check(code == 1 and 'no panel 3B' in se and '1A, 1B' in se, 'an unknown panel names the ones there: %s' % se.strip())
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1A', '--out', out, '--project', tmp)
    check(code == 0 and 'not the MODEL' in se, 'a PHOTO panel works, with a word that red means wrong on the model')
    code, so, se = run('--sheet', os.path.join(tmp, 'nosuch.png'), '--edits', ep, '--panel', '1B', '--out', out)
    check(code == 1 and 'no layout' in se, 'a sheet without its layout says so: %s' % se.strip())


def test_resized_edits(tmp):
    sp, panels, frame = made_sheet(tmp)
    edits = Image.open(sp).convert('RGB')
    ring(edits, *to_sheet(panels[1], 700, 450), 20)
    big = edits.resize((edits.width * 2, edits.height * 2), Image.LANCZOS)  # saved at twice the size
    ep = os.path.join(tmp, 'sheet_edits_2x.png')
    big.save(ep)
    out = os.path.join(tmp, 'vmc_1B.png')
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1B', '--out', out, '--project', tmp)
    c = centre_of(out) if code == 0 else None
    check(c is not None and abs(c[0] - 700) <= 4 and abs(c[1] - 450) <= 4,
          'edits saved at another size still land right (700, 450): %s' % (c,))


def test_small_photo_shown_big(tmp):
    # A 300 x 200 photo shown 590 px wide (scale about 2): a 2 px stroke must survive being made smaller.
    frame = (300, 200)
    Image.new('RGB', frame, (120, 120, 120)).save(os.path.join(tmp, 'small.jpg'))
    Image.new('RGBA', frame, (90, 90, 90, 255)).save(os.path.join(tmp, 'small_r.png'))
    s = 590 / 300
    W, H = 16 + 590 + 14 + 590 + 16, 102 + int(round(200 * s)) + 30
    sheet = Image.new('RGB', (W, H), (255, 255, 255))
    panels = []
    for i, (key, kind, src) in enumerate([('1A', 'photo', 'small.jpg'), ('1B', 'model', 'small_r.png')]):
        x = 16 + i * 604
        sheet.paste(Image.new('RGB', (590, int(round(200 * s))), (120, 120, 120)), (x, 102))
        panels.append({'panel': key, 'kind': kind, 'rect': [x, 102, x + 590, 102 + int(round(200 * s))],
                       'src': src, 'src_crop': None, 'scale': s})
    sp = os.path.join(tmp, 'sheet_small.png')
    sheet.save(sp)
    with open(sp + '.layout.json', 'w') as fh:
        json.dump({'panels': panels}, fh)
    edits = sheet.copy()
    x0 = panels[1]['rect'][0]
    ImageDraw.Draw(edits).line([x0 + 100, 200, x0 + 400, 200], fill=(240, 10, 10), width=2)
    ep = os.path.join(tmp, 'sheet_small_edits.png')
    edits.save(ep)
    out = os.path.join(tmp, 'vmc_small.png')
    code, so, se = run('--sheet', sp, '--edits', ep, '--panel', '1B', '--out', out, '--project', tmp)
    c = centre_of(out) if code == 0 else None
    check(c is not None and c[2] >= 140, 'a thin stroke on a panel shown bigger than its photo survives (%s)' % (c,))


def test_real_sheet(tmp, compare_sheets):
    """A sheet made by the machine skill's own compare_sheets.py round, marked on its MODEL panel."""
    spec_ = importlib.util.spec_from_file_location('compare_sheets', compare_sheets)
    cs = importlib.util.module_from_spec(spec_)
    spec_.loader.exec_module(cs)
    frame = (1500, 1000)
    os.makedirs(os.path.join(tmp, 'ref'), exist_ok=True)
    os.makedirs(os.path.join(tmp, 'renders', 'compare', 'round05'), exist_ok=True)
    ph = Image.new('RGB', frame, (180, 175, 160))
    ImageDraw.Draw(ph).rectangle([400, 300, 1100, 750], fill=(235, 120, 20))
    ph.save(os.path.join(tmp, 'ref', '014.jpg'))
    rd = Image.new('RGBA', frame, (0, 0, 0, 0))
    ImageDraw.Draw(rd).rectangle([420, 320, 1080, 740], fill=(140, 140, 140, 255))
    rd.save(os.path.join(tmp, 'renders', 'compare', 'round05', 'r05_014.png'))
    rd.save(os.path.join(tmp, 'renders', 'compare', 'round05', 'r05_side.png'))
    sheet_rel = 'renders/compare/round05/Test_round05_compare_A.png'
    here = os.getcwd()
    os.chdir(tmp)  # compare_sheets.py reads the spec's paths from the project folder, as the skill runs it
    try:
        cs.round_sheet({'title': 'Test - photo vs model, round 5, sheet A (whole machine)', 'out': sheet_rel,
                        'width': 1700, 'grid': 0,
                        'panels': [{'title': 'Front right 3/4 (studio 014)', 'photo': 'ref/014.jpg',
                                    'render': 'renders/compare/round05/r05_014.png'},
                                   {'title': 'Side (cropped)', 'photo': 'ref/014.jpg',
                                    'render': 'renders/compare/round05/r05_side.png', 'crop': [200, 100, 1300, 900]}]})
        with open(sheet_rel + '.layout.json') as fh:
            layout = json.load(fh)
        p1b = next(p for p in layout['panels'] if p['panel'] == '1B')
        p2b = next(p for p in layout['panels'] if p['panel'] == '2B')
        edits = Image.open(sheet_rel).convert('RGB')
        ring(edits, *to_sheet(p1b, 1000, 400), 24)
        ring(edits, *to_sheet(p2b, 700, 650), 20)
        edits.save('renders/compare/round05/Test_round05_compare_A_edits.png')
        results = []
        for panel, want in (('1B', (1000, 400)), ('2B', (700, 650))):
            out = 'renders/markup/round05/vmc_%s.png' % panel
            code, so, se = run('--sheet', sheet_rel, '--edits', 'renders/compare/round05/Test_round05_compare_A_edits.png',
                               '--panel', panel, '--out', out)
            c = centre_of(out) if code == 0 else None
            size = Image.open(out).size if code == 0 else None
            results.append((panel, want, code, c, size, se.strip()))
    finally:
        os.chdir(here)
    for panel, want, code, c, size, se in results:
        check(code == 0 and size == frame and c is not None and abs(c[0] - want[0]) <= 3 and abs(c[1] - want[1]) <= 3,
              "compare_sheets.py's own sheet, panel %s: the ring lands at %s: %s, %s %s" % (panel, want, c, size, se))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--compare-sheets', help="the machine skill's scripts/tools/compare_sheets.py, to test on a real sheet")
    a = ap.parse_args()
    for t in (test_whole_panel, test_cropped_panel, test_nothing_drawn_and_errors, test_resized_edits,
              test_small_photo_shown_big):
        with tempfile.TemporaryDirectory() as tmp:
            t(tmp)
    if a.compare_sheets:
        with tempfile.TemporaryDirectory() as tmp:
            test_real_sheet(tmp, os.path.abspath(a.compare_sheets))
    print('%d failed' % len(FAILED) if FAILED else 'all passed')
    return 1 if FAILED else 0


if __name__ == '__main__':
    sys.exit(main())
