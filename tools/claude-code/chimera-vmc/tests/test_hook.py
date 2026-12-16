#!/usr/bin/env python3
"""Tests for hooks/vmc-after-compact.sh, on visual memories made by a real `chimera vmc` (picture subjects, so
no Blender is needed).

  python3 -I tests/test_hook.py <a chimera binary with `chimera vmc`> [--keep]

Every folder is made in a temporary folder; nothing else is touched. Runs the hook with each shell found
(/bin/sh, /bin/dash), times it on a made-up big folder, and exits 1 when any check fails. --keep leaves the
temporary folder and says where it is.
"""
import argparse
import os
import shutil
import statistics
import subprocess
import sys
import tempfile
import time

from PIL import Image, ImageDraw

HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.normpath(os.path.join(HERE, '..', 'hooks', 'vmc-after-compact.sh'))
FAILED = []
SHELLS = [s for s in ('/bin/sh', '/bin/dash') if os.path.exists(s)]

# A brief as the pictures worker's Brief writes one (docs/vmc-tasks/pictures.md), with what broke first.
BROKEN_BRIEF = '''[Chimera VMC: round 12 of excavator.blend. Visual memory, kept by Chimera from fixed renders, not by you.]
Round 12 wasn't kept: it broke a settled part. Work from round 11's state.
BROKEN: Bucket turned 180° about Z in round 12. It was settled in round 6 ("the teeth face the wrong way").
  Round 12 wasn't asked to change it. Put it back, or ask the person.
BROKEN: Cab_Door_L moved 0.42 m along -Y in round 12. It was settled in round 7 ("door's on the wrong side").
  Round 12 wasn't asked to change it. Put it back, or ask the person.
Settled (fixed on request and accepted since; don't change unless asked):
  Boom_Body      round 4   "the boom is too long"           holds
  Bucket         round 6   "the teeth face the wrong way"   BROKEN
  Cab_Door_L     round 7   "door's on the wrong side"       BROKEN
Round 12 was asked: "make the cab windows shorter". What changed, measured:
  Cab_Window_L resized: Z size 0.62 to 0.50 m (asked)
  Bucket turned 180° about Z (not asked; settled in round 6)
Open: Counterweight: asked in round 11, not changed yet.
Scores: three-quarter 0.91 (best 0.93, round 9).
Pictures: 1 round 11 from three-quarter; 2 round 12 from three-quarter, what changed boxed and named; 3 the
Bucket, round 6 and now.
'''


def check(ok, what):
    print(('ok    ' if ok else 'FAIL  ') + what)
    if not ok:
        FAILED.append(what)


def hook(cwd, *args, env=None, shell='/bin/sh'):
    e = {'PATH': '/usr/bin:/bin', 'HOME': os.environ.get('HOME', '/nonexistent')}
    if env:
        e.update(env)
    r = subprocess.run([shell, HOOK] + list(args), cwd=cwd, env=e, capture_output=True, text=True)
    return r.returncode, r.stdout, r.stderr


def picture(path, grow=0):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    im = Image.new('RGBA', (320, 200), (0, 0, 0, 0))
    ImageDraw.Draw(im).rectangle([60, 50 - grow, 260, 150], fill=(150, 150, 150, 255))
    im.save(path)


def ledger(chimera, project, dir_='renders/vmc', snaps=1):
    """A visual memory of a picture in project, with snaps rounds after round 0."""
    picture(os.path.join(project, 'renders', 'state.png'))
    args = [chimera, 'vmc', 'init', project, '--subject', 'renders/state.png']
    if dir_:
        args += ['--dir', dir_]
    r = subprocess.run(args, capture_output=True, text=True)
    if r.returncode != 0:
        raise SystemExit('chimera vmc init failed: ' + r.stderr)
    for i in range(snaps):
        picture(os.path.join(project, 'renders', 'state.png'), grow=10 * (i + 1))
        args = [chimera, 'vmc', 'snap', project, '--asked', 'make the box taller']
        if dir_:
            args += ['--dir', dir_]
        r = subprocess.run(args, capture_output=True, text=True)
        if r.returncode != 0:
            raise SystemExit('chimera vmc snap failed: ' + r.stderr)
    return os.path.join(os.path.realpath(project), *(dir_ or '.vmc').split('/'))


def age(path, seconds_ago):
    t = time.time() - seconds_ago
    os.utime(path, (t, t))


def lines(out):
    return [l for l in out.split('\n') if l]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('chimera')
    ap.add_argument('--keep', action='store_true')
    a = ap.parse_args()
    chimera = os.path.abspath(a.chimera)
    root = os.path.realpath(tempfile.mkdtemp(prefix='vmc-hook-'))
    try:
        run_all(chimera, root)
    finally:
        if a.keep:
            print('kept ' + root)
        else:
            shutil.rmtree(root, ignore_errors=True)
    print('%d failed' % len(FAILED) if FAILED else 'all passed')
    return 1 if FAILED else 0


def run_all(chimera, root):
    desk = os.path.join(root, 'Desktop')          # a folder of projects, like ~/Desktop
    proj_a = os.path.join(desk, 'TL40')
    proj_b = os.path.join(desk, 'Rail_Blend', 'RX06')
    l_a = ledger(chimera, proj_a, snaps=1)
    l_b = ledger(chimera, proj_b, snaps=2)
    age(os.path.join(l_a, 'brief.md'), 3600)
    age(os.path.join(l_b, 'brief.md'), 60)

    # 1. From the project folder: where the brief is, its round and subject, and nothing about breaks.
    code, out, err = hook(proj_a)
    ls = lines(out)
    check(code == 0 and len(ls) == 2, 'from the project folder: two lines, exit 0 (%d, %d lines)' % (code, len(ls)))
    check(os.path.join(l_a, 'brief.md') in out and 'round 1 of renders/state.png' in out,
          'it says where the brief is and its round and subject')
    check('written 60 minutes ago' in out, 'it says how old the brief is')
    check('fixed renders' in out and 'settled part' in out, 'it says Chimera wrote it from fixed renders, and to keep settled parts')
    check('BROKEN' not in out and 'broke' not in out, 'nothing about breaks when the brief has none')

    # 2. From deep inside the project: the folders above are looked in.
    deep = os.path.join(proj_a, 'build', 'cams', 'old')
    os.makedirs(deep)
    code, out, err = hook(deep)
    check(os.path.join(l_a, 'brief.md') in out, 'from a folder three levels inside the project, it finds the project\'s')

    # 3. From the folder of projects: two levels down, the newest of the two.
    code, out, err = hook(desk)
    check(os.path.join(l_b, 'brief.md') in out and 'round 2 of' in out,
          'from the folder of projects, the newest one two levels down wins (RX06, a minute old)')
    age(os.path.join(l_a, 'brief.md'), 5)
    code, out, err = hook(desk)
    check(os.path.join(l_a, 'brief.md') in out, 'and when the other brief is newer, that one (TL40)')

    # 4. A chat's hidden .vmc is found, and with both in one project the newer wins.
    chat = os.path.join(root, 'Documents', 'Chimera', 'a chat')
    l_chat = ledger(chimera, chat, dir_=None, snaps=1)
    code, out, err = hook(chat)
    check(os.path.join(l_chat, 'brief.md') in out, "a Chimera chat's .vmc is found")
    l_both = ledger(chimera, chat, dir_='renders/vmc', snaps=1)
    age(os.path.join(l_chat, 'brief.md'), 600)
    code, out, err = hook(chat)
    check(os.path.join(l_both, 'brief.md') in out, 'with .vmc and renders/vmc in one project, the newer brief wins')
    age(os.path.join(l_both, 'brief.md'), 1200)
    code, out, err = hook(chat)
    check(os.path.join(l_chat, 'brief.md') in out, 'and when .vmc\'s is the newer, .vmc\'s (whichever is found first)')

    # 5. No visual memory: nothing at all.
    empty = os.path.join(root, 'nothing', 'here')
    os.makedirs(empty)
    code, out, err = hook(empty)
    check(code == 0 and out == '' and err == '', 'no visual memory: prints nothing and exits 0')

    # 6. A brief that says something broke: its BROKEN lines and the lines under them, word for word.
    broke = os.path.join(root, 'broke')
    l_broke = ledger(chimera, broke, snaps=1)
    with open(os.path.join(l_broke, 'brief.md'), 'w') as fh:
        fh.write(BROKEN_BRIEF)
    code, out, err = hook(broke)
    want = [l for l in BROKEN_BRIEF.split('\n')[1:6]]
    check(all(w in out.split('\n') for w in want),
          'what broke is copied word for word: the ratchet line, both BROKEN lines and the lines under them')
    check('round 12 of excavator.blend' in out, 'the round and subject come from the brief\'s first line')
    check('Boom_Body' not in out and '  Bucket         round 6' not in out,
          "the settled list's rows aren't copied, though one says BROKEN")
    check(lines(out)[2].startswith('It says a settled part broke.'), 'a third line says what to do before anything goes out')

    # 7. Many BROKEN lines: a dozen at most, and well under Claude Code's 10,000 characters.
    with open(os.path.join(l_broke, 'brief.md'), 'w') as fh:
        fh.write(BROKEN_BRIEF.split('\n')[0] + '\n')
        for i in range(60):
            fh.write('BROKEN: Part_%02d moved %s in round 12. It was settled in round 3 ("%s").\n' % (i, 'x' * 40, 'y' * 300))
    code, out, err = hook(broke)
    check(out.count('BROKEN: Part_') == 12 and len(out) < 10000,
          'many breaks: 12 copied, %d characters in all' % len(out))
    check(not out.lstrip().startswith('{'), "the output never starts with '{' (Claude Code would read it as JSON)")

    # 7b. A brief whose cube grid saw part of the model go back and forth (no break): its line, word for word,
    # and what to do about it, with nothing about a settled part breaking.
    back = ('BACK AND FORTH: the cubes around Bucket (x 4.3 to 5.7 m, y -0.8 to 1.1 m, height -0.5 to 1.4 m) are as they '
            'were in round 5 again; this region has gone back and forth twice since round 5. Round 5 made it this way '
            '("The bucket looks small: make it bigger, about 1.5 m wide and 1.4 m high."); round 6 made it the other way '
            '("k.bucket goes 0.2 m below the ground. Raise it."). Decide which version the person wants before changing it '
            'again, and say which in your note.')
    head = '[Chimera VMC: round 7 of machine.py. Visual memory, kept by Chimera from fixed renders, not by you.]'
    settled = ('Settled (fixed on request and accepted since; don\'t change unless asked):\n'
               '  Bucket  round 6  "k.bucket goes 0.2 m below the ground..."  holds\n')
    with open(os.path.join(l_broke, 'brief.md'), 'w') as fh:
        fh.write(head + '\n' + back + '\n' + settled)
    code, out, err = hook(broke)
    check(back in out.split('\n'), 'a BACK AND FORTH line is copied word for word')
    check('part of the work has gone back and forth' in out and 'settled part broke' not in out,
          'with no break, it says what went back and forth, not that something broke')
    check('  Bucket  round 6' not in out, "the settled list isn't copied after it")

    # 7c. Both: the BROKEN line, the lines under it, the BACK AND FORTH line and its "too" line, in order.
    broke_line = ('BROKEN: Bucket moved 0.20 m along -Z in round 7. It was settled in round 6 '
                  '("k.bucket goes 0.2 m below the ground.").')
    under = '  Round 7 wasn\'t asked to change it. Put it back, or ask the person.'
    too = 'BACK AND FORTH too: the cubes around Boom (x 1.9 to 3.3 m, y -0.3 to 0.3 m, height 1.4 to 3.3 m).'
    with open(os.path.join(l_broke, 'brief.md'), 'w') as fh:
        fh.write('\n'.join([head, broke_line, under, back, too]) + '\n' + settled)
    code, out, err = hook(broke)
    got = out.split('\n')
    check(all(w in got for w in (broke_line, under, back, too))
          and got.index(broke_line) < got.index(under) < got.index(back) < got.index(too),
          'a break and a back and forth: all four lines copied, in the brief\'s order')
    check(any(l.startswith('It says a settled part broke, and') for l in got),
          'with both, it says both: what broke first')

    # 8. Pictures beside the brief are named.
    for i in (1, 2):
        Image.new('RGB', (64, 64)).save(os.path.join(l_a, 'brief-%d.png' % i))
    code, out, err = hook(proj_a)
    check('(brief-1.png, brief-2.png)' in out, 'its pictures are named, in order')

    # 9. A visual memory with no brief: how to make one.
    nobrief = os.path.join(root, 'nobrief')
    l_nb = ledger(chimera, nobrief, snaps=0)
    os.remove(os.path.join(l_nb, 'brief.md'))
    code, out, err = hook(nobrief)
    check('no brief yet' in out and 'chimera vmc brief "%s" --dir renders/vmc' % os.path.realpath(nobrief) in out,
          'no brief.md: it says how to make one')

    # 10. The folder the session started in ($CLAUDE_PROJECT_DIR), from a working folder elsewhere.
    code, out, err = hook(empty, env={'CLAUDE_PROJECT_DIR': proj_a})
    check(os.path.join(l_a, 'brief.md') in out, 'from elsewhere, the session\'s own folder ($CLAUDE_PROJECT_DIR) is looked in')

    # 11. A folder given as an argument comes first.
    code, out, err = hook(empty, l_b)
    check(os.path.join(l_b, 'brief.md') in out, 'a visual memory given as an argument is used')
    code, out, err = hook(empty, proj_b + '/')
    check(os.path.join(l_b, 'brief.md') in out, 'a project given as an argument (with a trailing /) is used')

    # 12. Links aren't followed below: not a linked project, not a project's linked renders folder.
    away = os.path.join(root, 'elsewhere', 'proj')
    l_away = ledger(chimera, away, snaps=1)
    links = os.path.join(root, 'links')
    os.makedirs(links)
    os.symlink(away, os.path.join(links, 'linked-project'))
    proj2 = os.path.join(links, 'proj2')
    os.makedirs(proj2)
    os.symlink(os.path.join(away, 'renders'), os.path.join(proj2, 'renders'))
    code, out, err = hook(links)
    check(out == '', 'below the working folder, a linked project and a linked renders folder are passed by')
    code, out, err = hook(proj2)
    check(os.path.join(proj2, 'renders', 'vmc', 'brief.md') in out,
          "the session's own project with a linked renders folder (kept on another drive) is still found")

    # 13. Never below the home folder.
    home = os.path.join(root, 'home')
    l_home = ledger(chimera, os.path.join(home, 'proj'), snaps=1)
    code, out, err = hook(home, env={'HOME': home})
    check(out == '', 'from the home folder itself, nothing below it is looked in')
    code, out, err = hook(os.path.join(home, 'proj'), env={'HOME': home})
    check(os.path.join(l_home, 'brief.md') in out, 'from a project in the home folder, it is found')

    # 14. The same words from every shell.
    outs = {sh: hook(broke, shell=sh)[1] for sh in SHELLS}
    check(len(set(outs.values())) == 1, 'the same output from %s' % ', '.join(SHELLS))

    # 15. Two levels down, only in folders of projects: a folder of more than 500 names holds data (frames,
    # renders, photos), and one of its folders with a project in it isn't looked into.
    groups = os.path.join(root, 'groups')
    l_deep = ledger(chimera, os.path.join(groups, 'Brand_Blend', 'MODEL01'), snaps=1)
    for f in range(30):
        os.makedirs(os.path.join(groups, 'other-%02d' % f, 'renders'))
    code, out, err = hook(groups)
    check(os.path.join(l_deep, 'brief.md') in out, 'a project in a folder of projects, two levels down, is found')
    data = os.path.join(root, 'data')
    ledger(chimera, os.path.join(data, 'shoot', 'project'), snaps=1)
    for f in range(600):
        open(os.path.join(data, 'photo-%04d.jpg' % f), 'w').close()
    code, out, err = hook(data)
    check(out == '', 'in a folder of 600 files, nothing two levels down is looked at')

    # 16. Speed. A big folder of 300 projects (each with 1,000 frames and 20 folders) and 2,000 loose files,
    # from its top, where nothing is near: with the visual memory in the last project listed, and with none at
    # all (the slowest case). And from inside a project with 20,000 frames, where the visual memory is near.
    big = os.path.join(root, 'big')
    made = 0
    for p in range(300):
        pd = os.path.join(big, 'project-%03d' % p)
        for s in range(20):
            os.makedirs(os.path.join(pd, 'part-%02d' % s))
        for f in range(1000):
            open(os.path.join(pd, 'frame-%04d.jpg' % f), 'w').close()
        made += 1020
    for f in range(2000):
        open(os.path.join(big, 'loose-%04d.txt' % f), 'w').close()
    made += 2000
    for shell in SHELLS:
        times = timed(big, 7, shell=shell)
        check(statistics.median(times) < 100, '%s, a big folder (%d names) with no visual memory: median %.0f ms (most %.0f)'
              % (shell, made, statistics.median(times), max(times)))
    l_big = ledger(chimera, os.path.join(big, 'project-299'), snaps=1)
    code, out, err = hook(big)
    check(os.path.join(l_big, 'brief.md') in out, 'in the big folder, the last project\'s visual memory is found')
    for shell in SHELLS:
        times = timed(big, 7, shell=shell)
        check(statistics.median(times) < 100, '%s, finding it there: median %.0f ms (most %.0f)'
              % (shell, statistics.median(times), max(times)))
    frames = os.path.join(big, 'project-299', 'ref', 'frames')
    os.makedirs(frames)
    for f in range(20000):
        open(os.path.join(frames, 'f_%05d.jpg' % f), 'w').close()
    for shell in SHELLS:
        times = timed(os.path.join(big, 'project-299', 'build'), 7, mk=True, shell=shell)
        check(statistics.median(times) < 30, '%s, from inside a project with 20,000 frames: median %.0f ms'
              % (shell, statistics.median(times)))


def timed(cwd, n, mk=False, shell='/bin/sh'):
    """Milliseconds a run takes, the shell's own start included."""
    if mk:
        os.makedirs(cwd, exist_ok=True)
    out = []
    for _ in range(n):
        t = time.perf_counter()
        hook(cwd, shell=shell)
        out.append((time.perf_counter() - t) * 1000)
    return out


if __name__ == '__main__':
    sys.exit(main())
