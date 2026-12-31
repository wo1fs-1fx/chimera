#!/usr/bin/env python3
"""Tries Chimera's own window on a Mac, with a build made for it:

    SWIFT_FLAGS="-D CHIMERA_TESTS" ONLY=mac OUT=/tmp/chimera-window app/build.sh
    python3 tests/window/window_test.py /tmp/chimera-window/Chimera.app [an older chimera program] [--ports <the first of 50 free ones>]

The build does what lines on its standard input say (app/window/mac/Sources/TestLine.swift), so nobody has
to click: menus, the page's dialogs, picking files, downloads, second windows, putting the window away,
quitting, a program that crashes, a window that's killed, and taking an older Chimera's place; pages in
chats that never end, keep asking, play music, are games or save files (pages.py); files and chats dragged,
and what's pasted (drags.py); a program that hangs or can't start (hangs.py). It runs on a data folder,
home folder and ports of its own, under a bundle id of its own, and its windows stay behind what's on the
screen: none of it is seen or heard, or takes the keyboard. Four parts at a time, about two minutes. Given
an older chimera program (1.2.0, or the last release), it also takes that one's place. PARTS=<a part's name>,... runs only those."""
import collections, json, os, plistlib, shutil, signal, socket, subprocess, sys, tempfile, threading, time, traceback, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

if __name__ == '__main__': sys.modules['window_test'] = sys.modules[__name__]  # for the parts in the other files

checks = failed = 0
said = collections.defaultdict(list)  # each part's lines, printed when it's done


def print_(*words):
    said[threading.current_thread().name].append(' '.join(map(str, words)))


def check(what, ok, more=''):
    global checks, failed
    checks += 1
    failed += not ok
    print_(('  ok   ' if ok else '  FAIL ') + what + ('' if ok or more == '' else f'\n         {more}'))
    return ok


def free_ports(n):
    while True:  # the first of n free ones in a row
        base = 21000 + int.from_bytes(os.urandom(2), 'big') % 20000
        socks = []
        try:
            for p in range(base, base + n):
                s = socket.socket(); s.bind(('127.0.0.1', p)); socks.append(s)
            return base
        except OSError:
            continue
        finally:
            for s in socks: s.close()


def wait(what, ok, secs=12):
    end = time.time() + secs
    while time.time() < end:
        v = ok()
        if v: return v
        time.sleep(.05)
    print_(f'  ...waited {secs} s for {what}')
    return None


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False


def end_now(pid):
    """Ends one process of a test's. (0, for a page that has none, would be everything this test runs in.)"""
    if isinstance(pid, int) and pid > 1: os.kill(pid, signal.SIGKILL)


class SlowOllama(BaseHTTPRequestHandler):
    """An Ollama that writes a word every 0.1 s until it's told to end."""
    end = threading.Event()

    def log_message(self, *a): pass

    def send(self, b):
        self.send_response(200); self.send_header('Content-Type', 'application/json'); self.end_headers(); self.wfile.write(b)

    def do_GET(self):
        self.send({'/api/version': b'{"version":"0.40.21"}', '/api/ps': b'{"models":[]}',
                   '/api/tags': b'{"models":[{"name":"stub:1b","model":"stub:1b","size":900000000,"digest":"q","details":{"parameter_size":"1.0B"}}]}'}.get(self.path, b'{}'))

    def do_POST(self):
        n = int(self.headers.get('Content-Length') or 0); body = json.loads(self.rfile.read(n) or b'{}')
        if self.path == '/api/show':
            return self.send(b'{"capabilities":["completion"],"model_info":{"general.architecture":"x","x.context_length":40960}}')
        if self.path != '/api/chat' or body.get('stream') is False:
            return self.send(b'{"message":{"role":"assistant","content":"{}"},"done":true}')
        self.send_response(200); self.end_headers()
        i = 0
        try:
            while not self.end.is_set() and i < 600:
                self.wfile.write(json.dumps({'message': {'role': 'assistant', 'content': f'word{i} '}, 'done': False}).encode() + b'\n'); self.wfile.flush()
                i += 1; time.sleep(.1)
            self.wfile.write(b'{"message":{"role":"assistant","content":"the end"},"done":true,"done_reason":"stop","eval_count":5}\n')
        except OSError:
            pass


def made_up(home, **more):
    """The surroundings of what's started here: a home folder and a temporary one of its own, no network, nothing on the screen."""
    os.makedirs(home + '/Downloads', exist_ok=True)
    os.makedirs(home + '/tmp', exist_ok=True)
    env = {k: v for k, v in os.environ.items() if not k.startswith('CHIMERA_')}
    env.update(HOME=home, CFFIXED_USER_HOME=home, TMPDIR=home + '/tmp/', CHIMERA_NO_AUTOPOOL='1', CHIMERA_TEST_QUIET='1', CHIMERA_NO_BUILTIN_OLLAMA='1', **more)
    return env


class App:
    def __init__(self, bundle, work, data, port, ollama='http://127.0.0.1:1', home=None, env=None):
        self.port, self.data, self.outside, self.n = port, data, [], 0
        self.answers, self.came = {}, threading.Condition()
        self.home = home or work + '/home'
        self.p = subprocess.Popen([bundle + '/Contents/MacOS/ChimeraApp', '--data-dir', data, '--ui-port', str(port), '--hub-port', str(port + 9), '--ollama', ollama],
                                  stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, env=made_up(self.home, **(env or {})), text=True, bufsize=1)
        threading.Thread(target=self.read, daemon=True).start()
        self.answer(0, 15)  # it's listening

    def read(self):
        for line in self.p.stdout:
            if line.startswith('TEST '):
                v = json.loads(line[5:])
                if 'outside' in v:
                    self.outside.append(v['outside'])
                    continue
                with self.came:
                    self.answers[v.pop('n')] = v
                    self.came.notify_all()

    def answer(self, n, secs):
        with self.came:
            self.came.wait_for(lambda: n in self.answers, secs)
            return self.answers.pop(n, {'silent': True})

    def ask(self, line, secs=8):
        self.n += 1
        try:
            self.p.stdin.write(f'{self.n} {line}\n'); self.p.stdin.flush()
        except OSError:
            return {'gone': True}
        return self.answer(self.n, secs)

    def js(self, code, secs=8):
        r = self.ask('eval ' + code.replace('\n', ' '), secs)
        return r.get('value', r)

    def run(self):
        try:
            return json.load(open(self.data + '/running.json'))
        except (OSError, ValueError):
            return {}

    def ready(self, secs=25):
        def up():
            v = self.js("return typeof S !== 'undefined' && S && S.version ? location.href : ''")
            return v if isinstance(v, str) else None
        return wait('the page', up, secs)

    def dialog(self, secs=5):
        return wait('a dialog', lambda: (lambda d: d if d.get('open') else None)(self.ask('dialog')), secs) or {'words': [], 'buttons': []}

    def ended(self, secs=20):
        try:
            return self.p.wait(secs)
        except subprocess.TimeoutExpired:
            return None

    def quit(self, secs=20):
        self.ask('menu Chimera > Quit Chimera')
        return self.ended(secs)

    def kill(self):
        """Ends it and its program, whatever they're doing. (Its program's number may be another's once it has ended.)"""
        run = self.run()
        for victim in (self.p.pid if self.p.poll() is None else 0, 0 if run.get('ended') else run.get('pid')):
            if victim:
                try: os.kill(victim, signal.SIGKILL)
                except OSError: pass
        self.p.wait()


def post(port, path, body=None):
    r = urllib.request.Request(f'http://127.0.0.1:{port}{path}', json.dumps(body or {}).encode(), {'X-Chimera': '1', 'Content-Type': 'application/json'})
    return json.load(urllib.request.urlopen(r, timeout=10))


def chat(port, message):
    """Sends a message on the stub model. The answer is a stream, which goes on without anyone reading it."""
    r = urllib.request.Request(f'http://127.0.0.1:{port}/api/chat', json.dumps({'message': message, 'model': 'stub:1b', 'here': True}).encode(), {'X-Chimera': '1', 'Content-Type': 'application/json'})
    return urllib.request.urlopen(r, timeout=10)


def get(port, path):
    return json.load(urllib.request.urlopen(f'http://127.0.0.1:{port}{path}', timeout=10))


def bundle_id(b): return plistlib.load(open(b + '/Contents/Info.plist', 'rb'))['CFBundleIdentifier']


def test_bundle(app, work, name=''):
    """A copy under a name and bundle id of its own, so its settings and page storage aren't the real app's, nor those
    of a test that runs beside this one."""
    b = f'{work}/ChimeraTests{name}.app'
    shutil.copytree(app, b, symlinks=True)
    p = b + '/Contents/Info.plist'
    info = plistlib.load(open(p, 'rb'))
    info.update(CFBundleIdentifier=f'local.chimera.tests.p{os.getpid()}{name}', CFBundleName='ChimeraTests', CFBundleDisplayName='ChimeraTests')
    plistlib.dump(info, open(p, 'wb'))
    subprocess.run(['codesign', '--force', '-s', '-', b], check=True, capture_output=True)
    return b


def forget(b):
    """Takes away what macOS keeps of a copy: its place among the apps, and its settings, which it holds by the bundle id
    in the Library of whoever is logged in, whatever HOME says. The id is this test's own, and so is the file."""
    id = bundle_id(b)
    assert id.startswith('local.chimera.tests.p')
    subprocess.run(['/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister', '-u', b], capture_output=True)
    subprocess.run(['/usr/bin/defaults', 'delete', id], capture_output=True)
    kept = os.path.expanduser(f'~/Library/Preferences/{id}.plist')
    if os.path.exists(kept): os.remove(kept)
    for of in ('CACHE', 'TEMP'):  # and folders of that name, for what its page is drawn with
        place = subprocess.run(['/usr/bin/getconf', f'DARWIN_USER_{of}_DIR'], capture_output=True, text=True).stdout.strip()
        if place: shutil.rmtree(os.path.join(place, id), ignore_errors=True)


def the_page(start, base, url, work, bundle, old):
    print_('The window and its page')
    a = start('one', base)
    check('the page is up', (a.ready() or '').startswith(f'http://127.0.0.1:{base}/'))
    run = a.run()
    check('its program runs behind it, with the line', run.get('shell') == 'mac' and run.get('port') == base and alive(run.get('pid', 0)), run)
    check('the page knows the app it is in', a.js('return chimeraApp.kind') == 'mac')
    check('it names itself as Safari does, and Chimera', a.js("return /Version\\/[\\d.]+ Safari\\/605.1.15 Chimera\\//.test(navigator.userAgent) && !/Chrome/.test(navigator.userAgent)") is True)
    moves = """const v = [...document.querySelectorAll('video')]; return [v.length, v.filter(x => !x.paused && x.currentTime > 0).length, ChimeraLogo3D.pickFormat(), document.hidden]"""
    fine = lambda v: v if isinstance(v, list) and v[2] == 'hevc' and (v[1] >= 1 or v[3]) else None
    v = wait('the logo', lambda: fine(a.js(moves)), 4) or a.js(moves)
    check('the logo moves, or waits while something covers the window', fine(v) is not None, v)
    w = a.ask('windows')
    check("one window, and nothing in this Mac's Dock (main.swift)", len(w.get('windows', [])) == 1 and w['windows'][0]['main'] and w['policy'] == 1, w)

    print_("The page's dialogs")
    a.js("setTimeout(() => { window.r = confirm(\"Delete this chat? It can't be undone.\"); }, 0)")
    d = a.dialog()
    check('a question is asked on the window', "Delete this chat?" in d['words'] and "It can't be undone." in d['words'] and sorted(d['buttons']) == ['Cancel', 'OK'], d)
    a.ask('press Cancel')
    check('Cancel is no', wait('the answer', lambda: a.js('return String(window.r)') == 'false') is True)
    a.js("setTimeout(() => { window.r = prompt('Name this chat', 'Old name'); }, 0)")
    d = a.dialog()
    check('a name is asked for', 'Name this chat' in d['words'] and 'Old name' in d['words'], d)
    a.ask('type New "name"'); a.ask('press OK')
    check('and given', wait('the answer', lambda: a.js('return window.r') == 'New "name"') is True, a.js('return window.r'))
    a.js("setTimeout(() => { alert('One'); window.r = 'after'; }, 0)")
    a.dialog(); a.ask('press OK')
    check('an alert goes on once read', wait('the page', lambda: a.js('return window.r') == 'after') is True)
    a.js("const f = document.createElement('iframe'); f.sandbox = 'allow-scripts allow-modals'; f.srcdoc = '<script>alert(\"Your password, please\")<\\/script>'; document.body.append(f); window.f = f")
    d = a.dialog()
    check("a page in a chat isn't taken for Chimera", d['words'][:1] == ['A page in this chat says:'] and 'Your password, please' in d['words'], d)
    a.ask('press OK'); a.js('window.f.remove()')

    print_('Files, links and downloads')
    a.js("document.querySelector('#file-attach').click()")
    c = wait('the dialog', lambda: (lambda c: c if c.get('cancelled') else None)(a.ask('cancel'))) or {}
    check('files are picked with the Mac\'s dialog', c.get('cancelled') and not c.get('folders'), c)
    time.sleep(.6)
    a.js("document.querySelector('#folder-attach').click()")
    c = wait('the dialog', lambda: (lambda c: c if c.get('cancelled') else None)(a.ask('cancel'))) or {}
    check('and a whole folder', c.get('folders'), c)
    time.sleep(.6)
    got, saved = {}, a.home + '/Downloads'
    t = threading.Thread(target=lambda: got.update(post(base, '/api/pick-folder', {'for': 'docs'})))
    t.start()
    c = wait('the dialog', lambda: (lambda c: c if c.get('cancelled') else None)(a.ask('cancel'))) or {}
    t.join(5)
    check("a folder for Chimera is picked on the window too", c.get('folders') and 'documents' in c.get('message', '') and got == {'path': ''}, (c, got))
    a.js("""const b = new Blob(['hello'], {type: 'text/plain'}); const l = document.createElement('a'); l.href = URL.createObjectURL(b); l.download = 'note.txt'; document.body.append(l); l.click(); l.remove(); setTimeout(() => URL.revokeObjectURL(l.href), 4000)""")
    note = wait('the download', lambda: os.path.exists(saved + '/note.txt') and open(saved + '/note.txt').read() == 'hello')
    check('what the page makes is saved to Downloads', note is True, os.listdir(saved))
    said = wait('the note', lambda: (lambda n: n if n.get('words') else None)(a.ask('note'))) or {}
    check('and the title bar says so', said.get('words') == ['Saved note.txt'], said)
    a.js("""const l = document.createElement('a'); l.href = '/api/library/export'; l.download = ''; document.body.append(l); l.click(); l.remove()""")
    a.js("const l = document.createElement('a'); l.href = 'https://example.com/a?b=1'; l.target = '_blank'; document.body.append(l); l.click(); l.remove()")
    check('a link to the web opens outside', wait('the link', lambda: a.outside == ['https://example.com/a?b=1']) is True, a.outside)
    a.js("const l = document.createElement('a'); l.href = '/icon-192.png'; l.target = '_blank'; document.body.append(l); l.click(); l.remove()")
    two = wait('a second window', lambda: (lambda w: w if len(w.get('windows', [])) == 2 else None)(a.ask('windows')))
    check("Chimera's own open in a window beside it", two is not None, a.ask('windows'))
    got = a.js("""const f = document.createElement('iframe'); f.sandbox = 'allow-scripts'; f.allow = PAGE_MAY;
        f.src = (await api('POST', '/api/preview', { html: '<!doctype html><title>A game</title><script>parent.postMessage(document.fullscreenEnabled, "*")<\\/script>' })).url;
        const said = new Promise(r => addEventListener('message', (e) => { if (e.source === f.contentWindow) r(e.data); }));
        document.body.append(f); const v = await Promise.race([said, new Promise(r => setTimeout(() => r('nothing'), 5000))]); f.remove(); return v""")
    check("a game's own full-screen button works", got is True, got)
    a.outside.clear()
    a.js("""const f = document.createElement('iframe'); f.sandbox = 'allow-scripts allow-modals'; f.srcdoc = '<p>A page</p><script>addEventListener("message", () => print())<\\/script>';
        document.body.append(f); window.f = f; await new Promise(r => f.onload = r); f.contentWindow.postMessage('go', '*')""")
    check("a page's Print button works (a test build prints nothing)", wait('it', lambda: a.outside == ['the printer']) is True, a.outside)
    a.js('window.f.remove()')
    a.outside[:] = ['https://example.com/a?b=1']
    a.js("location.href = 'https://example.com/away'")
    time.sleep(.4)
    check('the page never leaves', (a.js('return location.href') or '').startswith(f'http://127.0.0.1:{base}/') and len(a.outside) == 1, a.outside)

    print_('Menus')
    a.ask('menu View > Settings')
    check('View goes to a page', wait('settings', lambda: a.js("return document.querySelector('#view-settings') && !document.querySelector('#view-settings').hidden")) is True)
    z = a.js('return innerWidth')
    a.ask('menu View > Zoom In'); time.sleep(.2)
    zoomed = a.js('return innerWidth')
    a.ask('menu View > Actual Size'); time.sleep(.2)
    check('zoom, and back', isinstance(zoomed, (int, float)) and zoomed < z and a.js('return innerWidth') == z, (z, zoomed))
    a.ask('menu File > New Chat')
    check('New Chat', wait('the chat', lambda: a.js("return !document.querySelector('#view-chat').hidden")) is True)

    print_('Put away, and back')
    a.ask('close')
    w = a.ask('windows')
    check('closing puts it away', not w['shown'], w)
    check('the page knows', wait('it hidden', lambda: a.js('return document.hidden')) is True)
    check('Chimera goes on', get(base, '/api/ping').get('shell') == 'mac' and get(base, '/api/work').get('hidden') is True, get(base, '/api/work'))
    a.ask('reopen')
    check('the Dock brings it back', wait('it back', lambda: a.ask('windows')['shown']) is True and wait('the program told', lambda: not get(base, '/api/work').get('hidden')) is True)
    a.js('window.before = 1')
    end_now(a.ask('processes').get('page'))
    check('a page that crashes comes back', wait('it back', lambda: a.js("return typeof S !== 'undefined' && S && S.version ? String(window.before) : ''") == 'undefined', 15) is True)

    print_('A program that stops by itself')
    pid = a.run()['pid']
    end_now(pid)
    again = wait('it again', lambda: a.run().get('pid') not in (pid, None) and a.run(), 15)
    check('is started again', again and again['port'] == base, again)
    check('and the page finds it', wait('the page', lambda: a.js("return $('#gone') ? $('#gone').hidden : null") is True, 20) is True)
    a.ask('close')
    pid = a.run()['pid']
    end_now(pid)
    wait('it again', lambda: a.run().get('pid') not in (pid, None), 15); wait('its word', lambda: get(base, '/api/work').get('hidden'), 3)
    check('a window that was put away stays there', a.ask('windows')['shown'] is False and get(base, '/api/work').get('hidden') is True, (a.ask('windows')['shown'], get(base, '/api/work')))
    a.ask('reopen')
    pid = a.run()['pid']
    end_now(pid); time.sleep(.4)
    a.ask('close')
    wait('it again', lambda: a.run().get('pid') not in (pid, None), 15); wait('its word', lambda: _try(lambda: get(base, '/api/work').get('hidden')), 6); time.sleep(.3)
    check('and so does one that is closed while its program starts again', a.ask('windows')['shown'] is False and get(base, '/api/work').get('hidden') is True, (a.ask('windows')['shown'], get(base, '/api/work')))
    a.ask('reopen'); a.ask('hide on'); time.sleep(.3)
    pid = a.run()['pid']
    end_now(pid)
    wait('it again', lambda: a.run().get('pid') not in (pid, None), 20); wait('its word', lambda: _try(lambda: get(base, '/api/ping'))); time.sleep(1)
    a.ask('hide off'); wait('it in sight again', lambda: a.ask('windows')['shown'], 5)  # (a busy Mac took longer than 0.3 s once)
    check("one that was only hidden with ⌘H doesn't count as put away", get(base, '/api/work').get('hidden') is not True and a.ask('sound')['held'] is False and a.ask('windows')['shown'], (get(base, '/api/work'), a.ask('sound'), a.ask('windows')))

    print_('Quitting')
    b = subprocess.run([bundle + '/Contents/MacOS/ChimeraApp', '--data-dir', a.data, '--ui-port', str(base)], stdin=subprocess.DEVNULL, capture_output=True, timeout=30, env=made_up(a.home))
    check('a second copy only brings the first forward', b.returncode == 0 and alive(a.run()['pid']) and a.p.poll() is None, b.returncode)
    pid = a.run()['pid']
    a.ask('menu Chimera > Quit Chimera')
    check('⌘Q with nothing going on just quits', a.ended() == 0 and not alive(pid) and a.run().get('ended') == 'asked', (a.p.poll(), a.run()))



def in_the_middle(start, base, url, work, bundle, old):
    print_('Quitting in the middle of something')
    c = start('two', base, ollama=url)
    c.ready()
    wait('the model', lambda: get(base, '/api/state')['ollama']['models'])
    reading = chat(base, 'write on and on')
    wait('words', lambda: get(base, '/api/work')['items'])
    c.ask('menu Chimera > Quit Chimera')
    d = c.dialog()
    check('in the middle of a reply it asks', any('a reply is being written in “write on and on”' in w for w in d['words']) and sorted(d['buttons']) == ['Cancel', 'Close the Window Only', 'Quit'], d)
    c.ask('menu Chimera > Quit Chimera')
    time.sleep(.6)
    check('asked for once more, the question stays', c.ask('dialog').get('words') == d['words'], c.ask('dialog'))
    c.ask('press Cancel'); c.ask('close'); c.ask('menu Chimera > Quit Chimera')
    d = c.dialog()
    check("with the window closed it doesn't offer to close it", sorted(d['buttons']) == ['Cancel', 'Quit'] and not c.ask('windows')['shown'], d)
    c.ask('press Cancel'); c.ask('reopen')
    c.js("setTimeout(() => { const end = Date.now() + 5000; while (Date.now() < end); }, 50); return 1"); time.sleep(.3)
    c.ask('menu Chimera > Quit Chimera'); c.dialog(10); c.ask('press Cancel')
    wait('the page', lambda: c.js('return 1', 1) == 1); time.sleep(.3)
    check("a page that's only busy for a moment is shown at the next start as always", not os.path.exists(c.data + '/window-waits'))
    check('and Cancel keeps it', c.p.poll() is None and get(base, '/api/work')['items'] and not c.ask('dialog').get('open'))
    # Its program is too busy to say what it's in the middle of (a Mac short of memory): it's asked all the same.
    pid = c.run()['pid']
    os.kill(pid, signal.SIGSTOP)
    try:
        c.ask('menu Chimera > Quit Chimera')
        d = c.dialog(12)
        check("one that doesn't answer is asked about too", any(w.startswith("Chimera isn't answering just now") for w in d['words']) and 'Quit' in d['buttons'] and c.p.poll() is None, d)
        c.ask('press Cancel')
    finally:
        os.kill(pid, signal.SIGCONT)
    check('and Cancel keeps that too', wait('its answer', lambda: _try(lambda: get(base, '/api/work')['items'])) and c.p.poll() is None)
    c.ask('menu Chimera > Quit Chimera'); c.dialog(); c.ask('press Quit')
    check('Quit stops it', c.ended() == 0, c.p.poll())
    saved = [json.load(open(f'{c.data}/sessions/{f}')) for f in os.listdir(c.data + '/sessions') if f.endswith('.json') and f != 'groups.json'][0]
    last = saved['messages'][-1]
    check('and the reply keeps what it had', last.get('status') == 'cancelled' and last['content'].startswith('word0 word1 '), last)



def killed(start, base, url, work, bundle, old):
    print_('A window that is killed')
    k = start('three', base)
    k.ready()
    pid = k.run()['pid']
    k.p.kill(); k.p.wait()
    left = wait('noticing', lambda: get(base, '/api/ping').get('alone'), 5)
    check('its program notices', left is True)
    n = start('three', base)
    n.ready()
    check('opened again, a new one takes its place', n.run()['pid'] != pid and wait('the old one gone', lambda: not alive(pid)) is True, n.run())
    pid = n.run()['pid']
    n.p.kill(); n.p.wait()
    check('left alone it quits by itself', wait('it gone', lambda: not alive(pid), 30) is True and n.run().get('ended') == 'alone', n.run())



def for_the_models(start, base, url, work, bundle, old):
    print_("What the models' computer tool has it do")
    # A reminder that was due while Chimera was closed shows as it opens, as a message from the window's own app.
    os.makedirs(work + '/five')
    json.dump([{'id': 'r1', 'session': 's', 'text': 'Take out the bins', 'at': '2026-01-05T17:30:00Z'}], open(work + '/five/reminders.json', 'w'))
    a = start('five', base)
    check('its page is up', a.ready() is not None)
    check('a missed reminder shows', wait('the message', lambda: any(o.startswith('message: Reminder, for Monday, January 5') and o.endswith(': Take out the bins') for o in a.outside)) is True, a.outside)
    check('and is done with', wait('it gone', lambda: json.load(open(work + '/five/reminders.json')) == []) is True)

    def desk(what, **more):
        r = a.ask('desk ' + json.dumps({'type': 'desk', 'id': 7, 'why': what, **more}), 20)
        word, _, rest = r.get('did', '').partition(' ')
        return json.loads(rest) if word == 'did' else r
    file, shot = work + '/clipped', work + '/page.png'
    a.ask('clip text Dear Alex, the rent is 900 \u2014 due on the 1st.')
    check('text that was copied, through a file', desk('clipboard', text=file) == {'id': 7, 'ok': True, 'holds': 'text'} and open(file).read() == 'Dear Alex, the rent is 900 \u2014 due on the 1st.' and os.stat(file).st_mode & 0o77 == 0)
    os.remove(file)
    a.ask('clip secret hunter2')
    check("a password isn't read", desk('clipboard', text=file) == {'id': 7, 'ok': True, 'holds': 'secret'} and not os.path.exists(file))
    a.ask('clip file ' + a.home + '/Downloads')
    v = desk('clipboard', text=file)
    check('files are named', v.get('holds') == 'files' and [os.path.realpath(n) for n in v.get('names', [])] == [os.path.realpath(a.home + '/Downloads')], v)
    a.ask('size 1240 820'); time.sleep(.6)
    a.ask('shot ' + shot, 20)
    a.ask('clip picture ' + shot)
    check('a picture comes as a PNG', desk('clipboard', text=file).get('holds') == 'picture' and open(file, 'rb').read(8) == b'\x89PNG\r\n\x1a\n')
    a.ask('clip none')
    check('an empty clipboard is empty', desk('clipboard', text=file) == {'id': 7, 'ok': True, 'holds': ''})
    a.outside.clear()
    open(a.home + '/plan.txt', 'w').write('The plan.\n'); open(a.home + '/go.command', 'w').write('echo hi\n')
    v, r, f = (desk('open', text=a.home + '/' + n) for n in ('plan.txt', 'go.command', 'Downloads'))
    check('a file opens in the app for it', v.get('ok') and v['text'] and a.outside[:1] == [f"file: {a.home}/plan.txt in {v['text']}"], (v, a.outside))
    check("one a terminal would run doesn't", r.get('why') == 'runs' and not r.get('ok') and len(a.outside) == 2, r)
    check('a folder opens in the Finder', f.get('text') == 'Finder', f)
    v = desk('words', text=shot)
    check('the words in a picture', v.get('ok') and all(w in v['text'] for w in ('Network', 'Models', 'Settings')), v)
    check('one that is no picture says so', desk('words', text=work + '/nothing.png').get('why') == "it couldn't be read")
    v = desk('apps')
    check('the apps that are open', v.get('ok') and 'Finder' in v.get('names', []), {'ok': v.get('ok'), 'n': len(v.get('names', []))})
    v = desk('windows', name='ChimeraTests')
    check("an app's windows", v.get('ok') and a.ask('windows')['windows'][0]['number'] in v.get('windows', []), v)
    check('one that has none', desk('windows', name='No Such App') == {'id': 7, 'ok': True, 'windows': []})
    check('whether the screen may be seen, without asking anyone', isinstance(desk('screen', name='ask').get('ok'), bool))
    check("what it doesn't know it says", desk('dance') == {'id': 7, 'why': 'unknown'})


def an_older_one(start, base, url, work, bundle, old):
    print_("An older Chimera's place")
    start.end.clear()
    o = subprocess.Popen([old, '--no-open', '--data-dir', work + '/four', '--ui-port', str(base), '--hub-port', str(base + 9), '--ollama', url], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                         env=made_up(work + '/four-home', CHIMERA_NO_DAEMON='1'))
    threading.Thread(target=o.wait, daemon=True).start()  # as whoever starts a program does: one that has ended and isn't looked after still counts as there, and since 1.3.0 a newer one goes by that
    try:
        wait('the old one', lambda: _try(lambda: get(base, '/api/state')['ollama']['models']), 20)
        reading = chat(base, 'the old one writes')
        time.sleep(1)
        f = start('four', base, ollama=url)
        d = f.dialog(15)
        check("one that's busy is waited for, and the window says so", any('is still working' in w for w in d['words']) and any('a reply is being written in “the old one writes”' in w for w in d['words'])
              and sorted(d['buttons']) == ['Keep the Old One', 'Switch Now'], d)
        check('nothing is cut off', o.poll() is None)
        start.end.set()
        check('done, it gives way by itself', f.ready(30) is not None and o.wait(10) == 0 and f.js('return S.version') != '1.2.0', f.js('return S.version'))
        check('and the question is gone', not f.ask('dialog').get('open'))
        f.p.send_signal(signal.SIGTERM)
        check('told to end, it ends', f.ended() == 0 and f.run().get('ended') == 'asked', f.run())
    finally:
        if o.poll() is None: o.kill(); o.wait()


def the_mouse(start, base, url, work, bundle, old):
    """WebKit asks its app for the mouse only for the window in front, which a quiet one counts as here."""
    print_('A game that looks around with the mouse')
    a = start('mouse', base)
    a.ready(); a.ask('seen on'); a.ask('front')
    time.sleep(.3)
    got = a.js("""const said = new Promise(r => document.addEventListener('pointerlockerror', () => r('no'), { once: true }));
        try { const p = document.body.requestPointerLock(); if (p) p.catch(() => {}); } catch (e) { return String(e); }
        return Promise.race([said, new Promise(r => setTimeout(() => r('nothing'), 1500))])""")
    check('it takes hold of the mouse (a test build says no)', got == 'no' and a.outside == ['the mouse'], (got, a.outside))
    a.kill()


def main():
    args = sys.argv[1:]
    ports = 0
    if '--ports' in args:
        i = args.index('--ports'); ports = int(args[i + 1]); del args[i:i + 2]
    app, old = os.path.abspath(args[0]), (os.path.abspath(args[1]) if len(args) > 1 else None)
    sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
    import pages, hangs, drags
    parts = pages.PARTS + [the_page] + hangs.PARTS + drags.PARTS + [in_the_middle, killed, for_the_models] + ([an_older_one] if old else []) + [the_mouse]
    if os.environ.get('PARTS'):
        parts = [p for p in parts if p.__name__ in os.environ['PARTS'].split(',')]
    work = tempfile.mkdtemp(prefix='chimera-window-')
    bundle = test_bundle(app, work)
    base = ports or free_ports(50)

    def one(part, port):
        """One part, with an Ollama and ports of its own. What it started has ended when it's done."""
        threading.current_thread().name = part.__name__
        ollama = ThreadingHTTPServer(('127.0.0.1', 0), type('Ollama', (SlowOllama,), {'end': threading.Event()}))
        threading.Thread(target=ollama.serve_forever, daemon=True).start()
        apps = []

        def start(name, port, bundle=bundle, **kw):
            a = App(bundle, work, f'{work}/{name}', port, home=f'{work}/{name}-home', **kw)
            apps.append(a)
            return a
        start.end = ollama.RequestHandlerClass.end
        try:
            part(start, port, f'http://127.0.0.1:{ollama.server_port}', work, bundle, old)
        except Exception:
            check(part.__name__ + ' ran to its end', False, traceback.format_exc())
        finally:
            crashed = [a.p.returncode - 100 for a in apps if (a.p.poll() or 0) > 100]  # TestLine.swift's way to say so
            if crashed: check('the app never crashes', False, 'signals ' + ', '.join(map(str, crashed)))
            for a in apps: a.kill()
            ollama.shutdown()

    waiting = list(parts)

    def lane(port):
        while waiting:
            one(waiting.pop(0), port)
    try:
        threads = [threading.Thread(target=lane, args=(base + 10 * i,)) for i in range(4)]
        for t in threads: t.start()
        for t in threads: t.join()
    finally:
        forget(bundle)
    for p in parts:
        print('\n'.join(said[p.__name__]))
    if failed: print('left for a look:', work)
    else: shutil.rmtree(work, ignore_errors=True)
    print(f'\n{checks - failed}/{checks} checks passed')
    sys.exit(1 if failed else 0)


def _try(f):
    try: return f()
    except Exception: return None


if __name__ == '__main__':
    main()
