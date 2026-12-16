#!/usr/bin/env python3
"""The commands in SKILL.md, README.md and machine-modeling-snippet.md, read out of those files and run against a
real `chimera vmc`, so the documents can't drift from the command's flags.

  python3 -I tests/test_docs.py <a chimera binary with `chimera vmc`>

- README.md's "Try it on a test folder" block, as written but for the two pictures it copies (made here) and the
  installed hook's path (this folder's): init, brief, snap and the hook must work.
- README.md's install steps in a made-up home folder: the copy, the settings merge (twice: once only), and the
  hook's command from hooks/settings-snippet.json run the way Claude Code runs it.
- Every `"$C" vmc …` command in SKILL.md (its code blocks and inline), run on a made-up machine project as
  written: its flags must all be understood (a Blender subject may still fail for want of Blender or a renderer:
  that isn't a flag error). Then the ones a picture can answer, run for real on a picture's visual memory.
- machine-modeling-snippet.md's settled-list check, run with a stand-in mm_checks.

Needs numpy and Pillow. Exits 1 when any check fails.
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import textwrap

from PIL import Image, ImageDraw

HERE = os.path.dirname(os.path.abspath(__file__))
TOOL = os.path.normpath(os.path.join(HERE, '..'))
REPO = os.path.normpath(os.path.join(TOOL, '..', '..', '..'))
FAILED = []

# What the CLI says when a command line itself is wrong (Go's flag package, and vmc_cli.go's own checks).
PARSE_ERRORS = ('flag provided but not defined', 'invalid value', 'flag needs an argument', 'give the project folder',
                'goes with --markup', 'are needed', 'is needed', 'takes two rounds', 'the formula is',
                "isn't a view", '--target is', "there's no command", 'can\'t be below zero')


def check(ok, what):
    print(('ok    ' if ok else 'FAIL  ') + what)
    if not ok:
        FAILED.append(what)


def blocks(path, lang=None):
    """The fenced code blocks of a Markdown file (indented ones dedented), as (language, text)."""
    text = open(path).read()
    out = []
    for m in re.finditer(r'^( *)```(\w*)\n(.*?)\n\1```', text, re.S | re.M):
        indent, lng, body = m.group(1), m.group(2), m.group(3)
        body = '\n'.join(l[len(indent):] if l.startswith(indent) else l for l in body.split('\n'))
        if lang is None or lng == lang:
            out.append((lng, body))
    return out


def inline_vmc(path):
    """Inline `"$C" vmc …` commands of a Markdown file."""
    return [m.group(1) for m in re.finditer(r'`("\$C" vmc [^`]+)`', open(path).read())]


def sh(script, cwd, env):
    r = subprocess.run(['/bin/sh', '-c', script], cwd=cwd, env=env, capture_output=True, text=True)
    return r.returncode, r.stdout, r.stderr


def picture(path, shade=150, grow=0):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    im = Image.new('RGBA', (400, 260), (0, 0, 0, 0))
    ImageDraw.Draw(im).rectangle([80, 60 - grow, 320, 200], fill=(shade, shade, shade, 255))
    im.save(path)


def sheet_fixture(project):
    """renders/compare/round05/TL40_round05_compare_A.png with its layout and a marked-up copy, as
    compare_sheets.py round lays one out (one row: photo 1A, render 1B), and the photo and render it shows."""
    ref = os.path.join(project, 'ref')
    rnd = os.path.join(project, 'renders', 'compare', 'round05')
    os.makedirs(ref, exist_ok=True)
    os.makedirs(rnd, exist_ok=True)
    frame = (900, 600)
    Image.new('RGB', frame, (190, 180, 160)).save(os.path.join(ref, '014.jpg'))
    Image.new('RGB', frame, (170, 175, 180)).save(os.path.join(ref, '031.jpg'))
    rd = Image.new('RGBA', frame, (0, 0, 0, 0))
    ImageDraw.Draw(rd).rectangle([200, 150, 700, 450], fill=(140, 140, 140, 255))
    rd.save(os.path.join(rnd, 'r05_014.png'))
    s = 400 / 900
    pw, ph = 400, int(round(600 * s))
    sheet = Image.new('RGB', (16 + pw + 14 + pw + 16, 102 + ph + 30), (255, 255, 255))
    panels = []
    for i, (key, kind, src, img) in enumerate([('1A', 'photo', 'ref/014.jpg', Image.open(os.path.join(ref, '014.jpg'))),
                                                ('1B', 'model', 'renders/compare/round05/r05_014.png', rd)]):
        x = 16 + i * (pw + 14)
        tile = Image.new('RGB', frame, (236, 236, 236))
        tile.paste(img, (0, 0), img if img.mode == 'RGBA' else None)
        sheet.paste(tile.resize((pw, ph)), (x, 102))
        panels.append({'panel': key, 'kind': kind, 'rect': [x, 102, x + pw, 102 + ph], 'src': src,
                       'src_crop': None, 'scale': s})
    name = os.path.join(rnd, 'TL40_round05_compare_A.png')
    sheet.save(name)
    with open(name + '.layout.json', 'w') as fh:
        json.dump({'sheet': name, 'panels': panels}, fh)
    edits = sheet.copy()
    x0 = panels[1]['rect'][0]
    ImageDraw.Draw(edits).ellipse([x0 + 150, 150, x0 + 220, 200], outline=(235, 20, 20), width=4)
    edits.save(os.path.join(rnd, 'TL40_round05_compare_A_edits.png'))


def parse_error(err):
    """What's wrong with a command line, from what it said: a flag error, or a script of this folder that crashed."""
    if 'Traceback (most recent call last)' in err:
        return 'a Python traceback'
    return next((p for p in PARSE_ERRORS if p in err), None)


def main():
    import argparse
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('chimera')
    ap.add_argument('--blender', help="a Blender (its program or its .app): also runs machine-modeling-snippet.md's "
                                      "Blender code in it, and SKILL.md's init on a real .blend")
    a = ap.parse_args()
    chimera = os.path.abspath(a.chimera)
    root = os.path.realpath(tempfile.mkdtemp(prefix='vmc-docs-'))
    try:
        run_all(chimera, root)
        if a.blender:
            run_blender(chimera, root, a.blender)
    finally:
        shutil.rmtree(root, ignore_errors=True)
    print('%d failed' % len(FAILED) if FAILED else 'all passed')
    return 1 if FAILED else 0


# A stand-in for the machine kit's mm_rig.zero_pose: every pivot (an object with 'mm_axis') at 0, then put back.
MM_RIG = '''\
import contextlib
import bpy

@contextlib.contextmanager
def zero_pose(pivots=None):
    piv = list(pivots) if pivots is not None else [o for o in bpy.data.objects if 'mm_axis' in o]
    saved = [(o, tuple(o.rotation_euler)) for o in piv]
    try:
        for o, _ in saved:
            o.rotation_euler = (0.0, 0.0, 0.0)
        bpy.context.view_layer.update()
        yield saved
    finally:
        for o, r in saved:
            o.rotation_euler = r
        bpy.context.view_layer.update()
'''

# A small machine: a pivot with a boom and a bucket under it (posed 30 degrees), a cab, and two matched cameras
# holding their photos' sizes in mm_res, as mm_scene.matched_camera leaves them.
SCENE = '''\
import bpy, math, sys
out = sys.argv[sys.argv.index('--') + 1]
for o in list(bpy.data.objects):
    bpy.data.objects.remove(o)
piv = bpy.data.objects.new('Boom_Pivot', None)
piv['mm_axis'] = 'Y'
bpy.context.scene.collection.objects.link(piv)
def box(name, loc, size, parent=None):
    me = bpy.data.meshes.new(name)
    s = [v * 0.5 for v in size]
    vs = [(x * s[0], y * s[1], z * s[2]) for x in (-1, 1) for y in (-1, 1) for z in (-1, 1)]
    fs = [(0, 1, 3, 2), (4, 6, 7, 5), (0, 4, 5, 1), (2, 3, 7, 6), (0, 2, 6, 4), (1, 5, 7, 3)]
    me.from_pydata(vs, [], fs)
    o = bpy.data.objects.new(name, me)
    o.location = loc
    o.parent = parent
    bpy.context.scene.collection.objects.link(o)
    return o
box('Cab', (0, 0, 1.2), (1.2, 1.0, 1.4))
box('Boom_Body', (1.4, 0, 0), (2.6, 0.3, 0.3), piv)
box('Bucket', (2.8, 0, -0.2), (0.5, 0.6, 0.5), piv)
piv.location = (0.6, 0, 1.6)
piv.rotation_euler = (0, math.radians(-30), 0)
for name, res, loc in (('Cam_Match_014', (3000, 2000), (6, -6, 3)), ('Cam_Match_031', (2048, 1536), (-6, -5, 2.5))):
    cd = bpy.data.cameras.new(name)
    cd.sensor_fit = 'HORIZONTAL'
    cd.sensor_width = 36.0
    cd.lens = 35
    c = bpy.data.objects.new(name, cd)
    c.location = loc
    c.rotation_euler = (math.radians(75), 0, math.atan2(loc[1], loc[0]) + math.pi / 2)
    c['mm_res'] = list(res)
    bpy.context.scene.collection.objects.link(c)
bpy.ops.wm.save_as_mainfile(filepath=out)
'''

# Reads a saved file back: the pivot's rotation and the parts there.
READ = '''\
import bpy, json
o = bpy.data.objects.get('Boom_Pivot')
print('VMCREAD ' + json.dumps({'pivot': list(o.rotation_euler) if o else None,
                               'parts': sorted(x.name for x in bpy.data.objects if x.type == 'MESH')}))
'''


def blender_program(p):
    if p.endswith('.app') and os.path.isdir(p):
        return os.path.join(p, 'Contents', 'MacOS', 'Blender')
    return p


def run_blender(chimera, root, blender):
    """machine-modeling-snippet.md's first block in real Blender, then SKILL.md's init on the .blend it saved."""
    prog = blender_program(blender)
    project = os.path.join(root, 'Desktop', 'EX30')
    build = os.path.join(project, 'build')
    os.makedirs(build)
    os.makedirs(os.path.join(project, 'renders'))
    with open(os.path.join(build, 'mm_rig.py'), 'w') as fh:
        fh.write(MM_RIG)
    for name, text in (('scene.py', SCENE), ('read.py', READ)):
        with open(os.path.join(root, name), 'w') as fh:
            fh.write(text)
    work = os.path.join(project, 'EX30.blend')
    r = subprocess.run([prog, '-b', '--factory-startup', '--python', os.path.join(root, 'scene.py'), '--', work],
                       capture_output=True, text=True, timeout=300)
    check(r.returncode == 0 and os.path.isfile(work), 'Blender made the test machine (%s)' % r.stderr.strip()[-200:])
    first = [b for _, b in blocks(os.path.join(TOOL, 'machine-modeling-snippet.md'), 'python') if 'mm_res' in b]
    check(len(first) == 1, "the snippet has the block that lists the cameras' views and saves the state")
    state = os.path.join(project, 'renders', 'vmc_state.blend')
    code = ('import sys; sys.path.insert(0, %r)\n' % build) + first[0].replace(
        '/abs/path/<Machine>/renders/vmc_state.blend', state)
    with open(os.path.join(root, 'snippet.py'), 'w') as fh:
        fh.write(code + '\nimport json\nprint("VMCPOSE " + json.dumps(list(bpy.data.objects["Boom_Pivot"].rotation_euler)))\n')
    r = subprocess.run([prog, '-b', '--factory-startup', work, '--python', os.path.join(root, 'snippet.py')],
                       capture_output=True, text=True, timeout=300)
    views = [l for l in r.stdout.split('\n') if l.startswith('--view')]
    check(views == ['--view camera=Cam_Match_014@1024x683', '--view camera=Cam_Match_031@1024x768'],
          "the snippet lists each matched camera's view with its photo's shape: %s %s" % (views, r.stderr.strip()[-200:]))
    pose = [l for l in r.stdout.split('\n') if l.startswith('VMCPOSE ')]
    check(pose and abs(json.loads(pose[0][8:])[1] + 0.5236) < 1e-3, 'the open scene keeps its pose after the save')
    check(os.path.isfile(state), 'the snippet saved the state: renders/vmc_state.blend')
    r = subprocess.run([prog, '-b', '--factory-startup', state, '--python', os.path.join(root, 'read.py')],
                       capture_output=True, text=True, timeout=300)
    got = [json.loads(l[8:]) for l in r.stdout.split('\n') if l.startswith('VMCREAD ')]
    check(got and got[0]['pivot'] == [0.0, 0.0, 0.0] and got[0]['parts'] == ['Boom_Body', 'Bucket', 'Cab'],
          'the state was saved at rest, with every part: %s' % got)

    # SKILL.md's init block on that state, with this Blender.
    init = [b for _, b in blocks(os.path.join(TOOL, 'SKILL.md'), 'sh') if 'vmc init' in b][0]
    init = re.sub(r'--blender "[^"]*"', '--blender "%s"' % blender, init)
    for n in ('014', '031'):
        os.makedirs(os.path.join(project, 'ref'), exist_ok=True)
        Image.new('RGB', (900, 600), (190, 180, 160)).save(os.path.join(project, 'ref', n + '.jpg'))
    env = {'PATH': os.path.dirname(sys.executable) + ':/usr/bin:/bin:/usr/sbin:/sbin', 'HOME': os.path.join(root, 'home'),
           'C': chimera, 'P': project}
    code, out, err = sh(init, project, env)
    if 'Blender subjects aren\'t built yet' in err:
        print('note  SKILL.md\'s init on a real .blend not tried: this chimera has no Blender renderer yet')
        return
    check(code == 0, "SKILL.md's init block on a real .blend (exit %d %s)" % (code, err.strip()[-300:]))
    if code != 0:
        return
    rig = json.load(open(os.path.join(project, 'renders', 'vmc', 'vmc.json')))
    names = [(v['name'], v['kind'], v.get('width'), v.get('height')) for v in rig['views']]
    check([n[0] for n in names] == ['three-quarter', 'blender-front', 'blender-right', 'blender-top', 'Cam_Match_014', 'Cam_Match_031'],
          'its views are the six asked for, in order: %s' % names)
    check(('Cam_Match_014', 'camera', 1024, 683) in names and ('Cam_Match_031', 'camera', 1024, 768) in names,
          'the camera views have their photos\' shapes')
    check(rig['main'] == 'Cam_Match_014' and [t['view'] for t in rig.get('targets', [])] == ['Cam_Match_014', 'Cam_Match_031'],
          'Cam_Match_014 leads, and both photos are pinned as targets')
    check(rig.get('budget', {}).get('formula') == 'claude', "and the brief is sized for Claude")


def run_all(chimera, root):
    readme = os.path.join(TOOL, 'README.md')
    skill = os.path.join(TOOL, 'SKILL.md')
    snippet = os.path.join(TOOL, 'machine-modeling-snippet.md')
    home = os.path.join(root, 'home')
    os.makedirs(home)
    # python3 is the one running this test (it has numpy and Pillow; with HOME made up, another Python's
    # packages in the person's own folder wouldn't be found).
    env = {'PATH': os.path.dirname(sys.executable) + ':/usr/bin:/bin:/usr/sbin:/sbin', 'HOME': home}

    # 1. README's "Try it on a test folder", as written.
    tries = [b for _, b in blocks(readme, 'sh') if 'vmc-try' in b]
    check(len(tries) == 1, "README.md has one 'Try it' block")
    try_dir = os.path.join(root, 'vmc-try')
    picture(os.path.join(root, 'one.png'), 150)
    picture(os.path.join(root, 'two.png'), 200, grow=30)
    script = (tries[0].replace('C=/Applications/Chimera.app/Contents/MacOS/chimera', 'C=' + chimera)
              .replace('/tmp/vmc-try', try_dir)
              .replace('~/Desktop/some-picture.png', os.path.join(root, 'one.png'))
              .replace('~/Desktop/another-picture.png', os.path.join(root, 'two.png'))
              .replace('~/.claude/skills/chimera-vmc/hooks/vmc-after-compact.sh', os.path.join(TOOL, 'hooks', 'vmc-after-compact.sh')))
    code, out, err = sh(script, root, env)
    check(code == 0 and 'Visual memory of renders/state.png (a picture), round 0' in out,
          "the Try-it block's init makes round 0 (%d %s)" % (code, err.strip()[:200]))
    check('Round 1 of renders/state.png, compared with round 0' in out and 'exit 0' in out,
          "its snap makes round 1 and exits 0")
    check('[Chimera VMC: round 1 of renders/state.png.' in out, 'its cat shows the brief')
    check(out.rstrip().split('\n')[-2].startswith('Visual memory: %s/renders/vmc/brief.md (round 1 of renders/state.png'
                                                   % try_dir), 'and its hook line points at that brief')
    rig = json.load(open(os.path.join(try_dir, 'renders', 'vmc', 'vmc.json')))
    check(rig.get('budget') == {'sees': True, 'formula': 'claude', 'max_tokens': 3000},
          'the brief line saved the budget for Claude: %s' % rig.get('budget'))
    entry = json.load(open(os.path.join(try_dir, 'renders', 'vmc', 'rounds', '0001', 'entry.json')))
    check(entry['asked'].get('words') == 'make it brighter' and entry.get('note') == 'made the sky brighter',
          'the snap kept the words asked and the note from standard input')

    # 2. README's install steps in a made-up home: the copy, the merge (twice), then the hook as Claude Code runs it.
    install = [b for _, b in blocks(readme, 'sh') if 'cp -R tools/claude-code/chimera-vmc' in b]
    merge = [b for _, b in blocks(readme, 'sh') if 'settings-snippet.json' in b and 'json.dump' in b]
    check(len(install) == 1 and len(merge) == 1, 'README.md has the copy step and the settings step')
    code, out, err = sh(install[0], REPO, env)
    check(code == 0 and os.path.isfile(os.path.join(home, '.claude', 'skills', 'chimera-vmc', 'SKILL.md')),
          'the copy step puts the skill in ~/.claude/skills/chimera-vmc (%s)' % err.strip())
    mine = {'model': 'opus', 'hooks': {'PreToolUse': [{'matcher': 'Bash', 'hooks': [{'type': 'command', 'command': 'true'}]}],
                                       'SessionStart': [{'matcher': 'startup', 'hooks': [{'type': 'command', 'command': 'echo hi'}]}]}}
    with open(os.path.join(home, '.claude', 'settings.json'), 'w') as fh:
        json.dump(mine, fh)
    for _ in range(2):
        code, out, err = sh(merge[0], root, env)
    got = json.load(open(os.path.join(home, '.claude', 'settings.json')))
    starts = got['hooks']['SessionStart']
    snip = json.load(open(os.path.join(TOOL, 'hooks', 'settings-snippet.json')))['hooks']['SessionStart'][0]
    check(code == 0 and got['model'] == 'opus' and got['hooks']['PreToolUse'] == mine['hooks']['PreToolUse']
          and starts[0] == mine['hooks']['SessionStart'][0] and starts.count(snip) == 1 and len(starts) == 2,
          'the settings step keeps what was there and adds the hook once, run twice (%s)' % err.strip())
    check(json.load(open(os.path.join(home, '.claude', 'settings.json.before-vmc'))) == mine,
          'and keeps a copy of the file as it was')
    command = snip['hooks'][0]['command']
    code, out, err = sh(command, try_dir, env)
    check(code == 0 and out.startswith('Visual memory: %s/renders/vmc/brief.md' % try_dir),
          "the snippet's command, run as Claude Code runs it, prints the brief's line (%s)" % err.strip())

    # 3. Every "$C" vmc command in SKILL.md, as written, on a made-up machine project: every flag understood.
    machine = os.path.join(root, 'Desktop', 'TL40')
    os.makedirs(os.path.join(machine, 'renders'))
    with open(os.path.join(machine, 'renders', 'vmc_state.blend'), 'wb') as fh:
        fh.write(b'BLENDER-v502REND' + bytes(64))   # a .blend's header: a stand-in, not a scene
    os.makedirs(os.path.join(machine, 'site'))
    with open(os.path.join(machine, 'site', 'index.html'), 'w') as fh:
        fh.write('<!doctype html><title>t</title><h1>Hello</h1>')
    sheet_fixture(machine)
    # The skill's placeholders, filled as Claude would.
    cmds = [b.replace('<Part>', 'Bucket').replace('<their words>', 'the teeth face backward after all')
            for b in [b for _, b in blocks(skill, 'sh')] + inline_vmc(skill)]
    menv = dict(env, C=chimera, P=machine)
    seen = set()
    for c in cmds:
        c = c.replace('~/.claude/skills/chimera-vmc/scripts/', os.path.join(TOOL, 'scripts') + '/')
        code, out, err = sh(c, machine, menv)
        sub = re.findall(r'vmc (\w+)', c)
        seen.update(sub)
        bad = parse_error(err)
        check(bad is None and code in (0, 1, 3), 'SKILL.md: %s: every flag understood (exit %d%s)'
              % (' + '.join(sub), code, ', said: ' + err.strip().split('\n')[-1][:160] if code else ''))
    check({'init', 'brief', 'snap', 'settle', 'unsettle', 'show'} <= seen,
          'SKILL.md uses init, brief, snap, settle, unsettle and show: %s' % sorted(seen))

    # 4. The same commands for real on a picture's visual memory (the try folder), where a picture can answer them:
    # the project and the main view swapped for the picture's.
    penv = dict(env, C=chimera, P=try_dir)
    sheet_fixture(try_dir)
    for c in cmds:
        if 'vmc init' in c:
            continue
        c = (c.replace('~/.claude/skills/chimera-vmc/scripts/', os.path.join(TOOL, 'scripts') + '/')
              .replace('--markup-view Cam_Match_014', '--markup-view picture'))
        code, out, err = sh(c, try_dir, penv)
        sub = ' + '.join(re.findall(r'vmc (\w+)', c))
        if 'vmc brief' in c or 'vmc snap' in c:
            check(code == 0 and parse_error(err) is None, 'SKILL.md: %s runs on a picture\'s memory (exit %d %s)' % (sub, code, err.strip()[:160]))
        else:
            # settle, unsettle and show belong to parts of Chimera built alongside this: they may not be there
            # yet ("isn't built yet"), and a picture has no parts to settle. Either way, not a flag error.
            check(parse_error(err) is None and code in (0, 1), 'SKILL.md: %s on a picture\'s memory: %s'
                  % (sub, (out + err).strip().split('\n')[-1][:160]))
    last = json.load(open(os.path.join(try_dir, 'renders', 'vmc', 'rounds', '0002', 'entry.json')))
    check(last['asked'].get('parts') == ['Boom_Body', 'Hose_Aux_L', 'Hose_Aux_R'] and last['asked'].get('markup') == ['markup/picture.png']
          and 'Hose_Aux_L' in last.get('note', ''),
          "the skill's snap kept its asked parts, the markup vmc_markup.py made and the note: %s" % last['asked'])

    # 5. machine-modeling-snippet.md's settled-list check, with a stand-in mm_checks.
    code_blocks = [b for _, b in blocks(snippet, 'python') if 'diff_signature' in b]
    check(len(code_blocks) == 1, 'the snippet has the settled-list check')
    kit = os.path.join(root, 'kit')
    os.makedirs(kit)
    with open(os.path.join(kit, 'mm_checks.py'), 'w') as fh:
        fh.write(textwrap.dedent('''\
            def load_signature(path):
                return {'path': path}
            def signature():
                return {}
            def diff_signature(a, b):
                return {'added': ['New_Bolt'], 'removed': ['Cab_Door_L'], 'changed': ['Boom_Body', 'Bucket', 'Track_R'],
                        'materials_changed': []}
            '''))
    settled = os.path.join(root, 'settled.json')
    with open(settled, 'w') as fh:
        json.dump({'settled': [
            {'part': 'Boom_Body', 'since': 4, 'request': 'the boom is too long', 'state': 'holds'},
            {'part': 'Bucket', 'since': 6, 'request': 'the teeth face the wrong way', 'state': 'holds'},
            {'part': 'Cab_Door_L', 'since': 7, 'request': "door's on the wrong side", 'state': 'holds'}],
            'candidates': [], 'round': 12}, fh)
    script = code_blocks[0].replace('/abs/path/renders/vmc/settled.json', settled)
    r = subprocess.run([sys.executable, '-I', '-c', 'import sys; sys.path.insert(0, %r)\n' % kit + script],
                       capture_output=True, text=True)
    lines = [l for l in r.stdout.split('\n') if l]
    check(r.returncode == 0 and lines == [
        'Bucket is settled (round 6, "the teeth face the wrong way") and changed unasked: put it back, or ask.',
        'Cab_Door_L is settled (round 7, "door\'s on the wrong side") and changed unasked: put it back, or ask.'],
          "the snippet's check names the settled parts changed or removed unasked, not the asked one or the others: %s %s"
          % (lines, r.stderr.strip()[-200:]))


if __name__ == '__main__':
    sys.exit(main())
