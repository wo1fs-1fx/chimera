"""A program behind Chimera's window that hangs, can't start, is slow to start or to stop, or says its last word late; a data
folder that can't be made; the window's place; macOS's messages, and a clipboard that takes its time; files that can't be saved; and the picks of an older
Chimera's page, which are in a browser. Parts of window_test.py, which runs them."""
import json, os, shutil, struct, subprocess, sys, threading, time, urllib.request, zlib
from window_test import alive, bundle_id, check, forget, made_up, print_, test_bundle, wait

# Stands in for Chimera's program: it does what the file named in PLAY says, a line for each start.
STAND_IN = '''#!%s
import base64, json, os, struct, sys, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
SOUND = b'data:audio/wav;base64,' + base64.b64encode(b'RIFF' + struct.pack('<I', 8036) + b'WAVEfmt ' + struct.pack('<IHHIIHH', 16, 1, 1, 8000, 8000, 1, 8) + b'data' + struct.pack('<I', 8000) + bytes([128]) * 8000)  # a second of nothing
plays = open(os.environ['PLAY']).read().splitlines()
seen = os.environ['PLAY'] + '.seen'
n = len(open(seen).read().splitlines()) if os.path.exists(seen) else 0
with open(seen, 'a') as f: f.write(str(os.getpid()) + '\\n')
word, _, rest = plays[min(n, len(plays) - 1)].partition(' ')
port = int(sys.argv[sys.argv.index('--ui-port') + 1])
def say(**m): sys.stdout.write('CHIMERA ' + json.dumps(m) + '\\n'); sys.stdout.flush()
class Page(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == '/slow.bin':  # it comes for as long as it's wanted
            self.send_response(200); self.send_header('Content-Disposition', 'attachment'); self.send_header('Content-Length', '90000000'); self.end_headers()
            try:
                while True: self.wfile.write(b'0' * 100000); time.sleep(.1)
            except OSError: return
        if self.path == '/api/work': time.sleep(float(os.environ.get('SLOW_WORK') or 0))
        b = b'{}' if self.path.startswith('/api') else b'<!doctype html><title>Chimera</title><p>A page<audio src="' + SOUND + b'"></audio><script>onclick = () => document.documentElement.requestFullscreen(); onkeydown = (e) => { while (e.key === "x"); if (e.key === "t") setTimeout(() => alert("Tea is ready"), 1500); }</script>'
        self.send_response(200); self.send_header('Content-Type', 'application/json' if b == b'{}' else 'text/html')
        if self.path == '/cut.bin': self.send_header('Content-Disposition', 'attachment'); self.send_header('Content-Length', '90000')  # and it's cut off
        self.end_headers(); self.wfile.write(b)
    do_POST = do_GET
    def log_message(self, *a): pass
if word == 'stuck':  # it can't start, and ends; the number of a copy that's in its way, or 0
    pid, _, text = rest.partition(' ')
    say(type='stuck', text=text, **({'pid': int(pid)} if int(pid) else {}))
    sys.exit(1)
if word == 'late':  # it ends at once, and its last word comes a moment after that
    if os.fork() == 0:
        time.sleep(float(rest)); say(type='other', port=port, name='Chimera')
    os._exit(0)
if word == 'waiting': say(type='waiting')
if word in ('runs', 'behind', 'deaf', 'asked'):  # and takes that long to stop
    s = ThreadingHTTPServer(('127.0.0.1', port), Page)
    threading.Thread(target=s.serve_forever, daemon=True).start()
    say(type='ready', port=port, pid=os.getpid(), **({'behind': True, 'full': True} if word == 'behind' else {}))
if word == 'asked':  # the page's Quit Chimera was pressed
    time.sleep(2); say(type='quitting', why='asked'); time.sleep(float(rest)); os._exit(0)
if word == 'deaf':  # it asks for things, and never reads what it's told
    for i in range(400): say(type='desk', id=i, why='apps')
    while os.getppid() > 1: time.sleep(.5)
for line in sys.stdin:
    if line.strip() == 'quit':
        say(type='quitting', why='asked'); time.sleep(float(rest or 0)); break
''' % sys.executable


def stand_in(start, port, work, bundle, name):
    """A copy of the app with STAND_IN for its program, and what starts it: run(<name>, <a play for each start>, ...)."""
    b = test_bundle(bundle, work, '-' + name)
    own = b + '/Contents/MacOS/chimera'
    os.remove(own)  # another name for the file, never written over
    with open(own, 'w') as f: f.write(STAND_IN)
    os.chmod(own, 0o755)

    def script(name, *plays):
        play = f'{work}/play-{name}'
        with open(play, 'w') as f: f.write('\n'.join(plays))
        return play
    # macOS looks at a new program before its first run, which a busy one takes its time for.
    subprocess.run([own, '--ui-port', '1'], env=made_up(f'{work}/{name}-first', PLAY=script(name + '-first', 'nothing')), stdin=subprocess.DEVNULL, capture_output=True, timeout=90)

    def run(name, *plays, **env):
        play = script(name, *plays)
        a = start('hangs-' + name, port, bundle=b, env={'PLAY': play, **env})
        a.started = lambda: [int(x) for x in open(play + '.seen').read().split()]
        return a
    return b, run


def shown(a): return wait('the window', lambda: a.ask('windows').get('shown'))


def a_program_that_hangs(start, port, url, work, bundle, old):
    b, run = stand_in(start, port, work, bundle, 'hangs')
    log = lambda a: open(a.data + '/window.log').read() if os.path.exists(a.data + '/window.log') else ''
    try:
        print_("A program that can't start")
        other = subprocess.Popen(['/bin/sleep', '120'])
        try:
            why = "Another copy of Chimera has this data folder open and isn't answering."
            a = run('stuck', f'stuck {other.pid} {why}', 'runs')
            d = a.dialog(10); time.sleep(2.5); d2 = a.ask('dialog')
            check('it says why, once', d['words'] == ["Chimera couldn't start", why] and d2['words'] == d['words'] and len(a.started()) == 1, (d, d2, a.started()))
            check('the copy in its way can be ended', d['buttons'] == ['Quit', 'End That Copy and Start'], d)
            a.ask('press End That Copy and Start')
            check('and Chimera starts then', shown(a) and wait('it gone', lambda: other.poll() is not None) and len(a.started()) == 2 and not a.ask('dialog')['open'], (other.poll(), a.started()))
        finally:
            if other.poll() is None: other.kill()
            other.wait()
        check('it quits as always', a.quit() == 0)
        a = run('cannot', "stuck 0 Its data folder couldn't be made.")
        d = a.dialog(10)
        check('with nothing in its way, it only says why', d['words'][1:] == ["Its data folder couldn't be made."] and d['buttons'] == ['Quit'], d)
        a.ask('reopen'); time.sleep(.5)
        check('a click in the Dock brings no empty window with it', a.ask('windows').get('shown') is False and a.ask('dialog')['words'] == d['words'], (a.ask('windows'), a.ask('dialog')))
        a.ask('press Quit')
        check('and goes', a.ended(10) == 0)

        print_('A click in the Dock while Chimera still starts')
        a = run('starting', 'nothing')
        time.sleep(.5); a.ask('reopen')
        check("the window comes, and its spinner turns until there's a page", shown(a) and wait('the spinner', lambda: a.ask('plain').get('turns'), 4) and a.ask('plain').get('words') == [], a.ask('plain'))
        check('it can be quit like that', a.quit(6) == 0)

        print_('A start that waits for another copy to end')
        a = run('waiting', 'waiting')
        ok = shown(a)
        check('the window says so', ok and a.ask('plain').get('words') == ['Another copy of Chimera is still closing. This one opens as soon as it has.'], a.ask('plain'))
        check('and closes when told to', a.quit(6) == 0)

        print_('A last word that comes late')
        import http.server, threading
        there = http.server.ThreadingHTTPServer(('127.0.0.1', port), type('H', (http.server.BaseHTTPRequestHandler,), {
            'do_GET': lambda s: (s.send_response(200), s.end_headers(), s.wfile.write(b'{}')), 'log_message': lambda s, *x: None}))
        threading.Thread(target=there.serve_forever, daemon=True).start()
        try:
            a = run('late', 'late 0.3')
            check("the Chimera that's running already is shown", shown(a) and a.p.poll() is None, (a.p.poll(), log(a)))
            a.kill()
        finally:
            there.shutdown(); there.server_close()

        print_('A program that never stops')
        a = run('never', 'runs 600')
        shown(a)
        a.ask('patience 2')
        pid = a.started()[0]
        t = time.time()
        check("it's ended, so the next start has its place", a.quit(15) == 0 and wait('it gone', lambda: not alive(pid), 3) is True, (round(time.time() - t, 1), alive(pid)))
        if alive(pid): os.kill(pid, 9)

        print_('Quit Chimera in Settings, with something that takes its time to stop')
        a = run('asked', 'asked 5')
        shown(a)
        gone = wait('the window away', lambda: a.ask('windows').get('shown') is False)
        check("the window goes at once, and the app once that's done", gone is True and a.p.poll() is None and a.ended(12) == 0, (gone, a.p.poll()))
        a = run('asked2', 'asked 600')
        a.ask('patience 2'); shown(a)
        pid = a.started()[0]
        check("and with something that never stops it's ended", a.ended(12) == 0 and wait('it gone', lambda: not alive(pid), 3) is True)
        if alive(pid): os.kill(pid, 9)

        print_('The Mac logs out just as someone quits')
        a = run('both', 'runs 1', SLOW_WORK='2.5')
        shown(a); time.sleep(.5)
        a.ask('menu Chimera > Quit Chimera'); time.sleep(.5)
        a.ask('logout')
        check('no question holds it up', a.ended(8) == 0, (a.p.poll(), a.ask('dialog', 1)))

        print_('Quitting from full screen')
        a = run('full', 'runs 2.5')
        shown(a); a.ask('full')
        full = wait('full screen', lambda: a.ask('windows').get('full'))
        a.ask('menu Chimera > Quit Chimera')
        saw, end = [], time.time() + 1.8
        while time.time() < end:
            w = a.ask('windows'); saw.append((w.get('shown'), w.get('full'))); time.sleep(.05)
        check('the window leaves it first, so no black screen stays while Chimera stops', full and (False, True) not in saw and saw[-1:] == [(False, False)], saw)
        check('and it ends', a.ended(10) == 0)
        a = run('full2', 'runs')
        shown(a); a.ask('full'); wait('full screen', lambda: a.ask('windows').get('full'))
        a.ask('close')
        check('closing the window does the same', wait('it away', lambda: (lambda w: w['shown'] is False and w['full'] is False)(a.ask('windows'))) is True)
        a.quit()
        a = run('full4', 'runs')
        shown(a); a.ask('full'); time.sleep(.2)
        a.ask('close')
        there = a.ask('windows')['shown']
        check('also while it still grows into it', wait('it away', lambda: (lambda w: w['shown'] is False and w['full'] is False)(a.ask('windows')), 4) is True, (there, a.ask('windows')))
        a.ask('reopen'); time.sleep(1.2)
        w = a.ask('windows')
        a.ask('full'); full = wait('full screen', lambda: a.ask('windows').get('full'))
        check('and it can be opened and fill the screen again', w['shown'] and w['full'] is False and full is True, (w, full))
        a.quit()
        a = run('full3', 'runs 4')
        shown(a); a.ask('seen on'); a.ask('front'); wait('its page', lambda: a.js('return document.title') == 'Chimera')
        a.ask('click 300 300'); time.sleep(2.5)
        up = a.ask('parts').get('parts')
        a.ask('key 7 x'); time.sleep(4.5)
        a.ask('command 12 q')
        gone = wait('the screen', lambda: a.ask('parts').get('parts') == 0, 2.5)
        check('a page that hangs on the whole screen gives it back at once', up == 1 and gone is True and a.p.poll() is None, (up, gone, a.p.poll()))
        check('and it ends then', a.ended(10) == 0)
    finally:
        forget(b)


def where_it_was(start, port, url, work, bundle, old):
    print_('The window comes back where it was')
    b, run = stand_in(start, port, work, bundle, 'place')
    try:
        a = run('place', 'runs', CHIMERA_TEST_PLACE='1')
        shown(a)
        w = a.ask('windows')
        a.quit()
        # On each display, whichever has the person's keyboard just now (macOS would put it there).
        for n, (x, y, wide, high) in enumerate(w['screens']):
            was = [x + 180, y + 140, 1200, 800]
            subprocess.run(['/usr/bin/defaults', 'write', bundle_id(b), 'NSWindow Frame Chimera', ' '.join(str(int(v)) for v in (*was, x, y, wide, high - 25)) + ' '], check=True)
            a = run(f'place{n}', 'runs', CHIMERA_TEST_PLACE='1')
            shown(a)
            w = a.ask('windows')
            check(f"on the {'display with the keyboard' if w['typing'] == [x, y, wide, high] else 'other display'}", w['windows'][0]['frame'] == was, (was, w))
            a.quit()
        if len(w['screens']) < 2: print_('  --   on another display than the one with the keyboard: not tried, this Mac has one')
        subprocess.run(['/usr/bin/defaults', 'write', bundle_id(b), 'NSWindow Frame Chimera', '90000 90000 1200 800 90000 90000 2560 1415 '], check=True)
        a = run('placegone', 'runs', CHIMERA_TEST_PLACE='1')
        shown(a)
        w = a.ask('windows')
        x, y, wide, high = w['windows'][0]['frame']
        check("on a display that's gone, it comes to one that's there", any(s[0] <= x and x + wide <= s[0] + s[2] and s[1] <= y and y + high <= s[1] + s[3] for s in w['screens']), w)
        a.quit()
    finally:
        forget(b)


# Puts words on a clipboard that come seconds after they're asked for, as those of an app that's busy do.
LATE = '''ObjC.import('AppKit');
function run(argv) {
  ObjC.registerSubclass({ name: 'Late', protocols: ['NSPasteboardItemDataProvider'], methods: { 'pasteboard:item:provideDataForType:': {
    types: ['void', ['id', 'id', 'id']], implementation: (board, item, type) => { $.NSThread.sleepForTimeInterval(+argv[1]); item.setStringForType('late words', type); } } } });
  const item = $.NSPasteboardItem.alloc.init, board = $.NSPasteboard.pasteboardWithName(argv[0]);
  item.setDataProviderForTypes($.Late.alloc.init, $(['public.utf8-plain-text']));
  board.clearContents; board.writeObjects($([item]));
  $.NSFileHandle.fileHandleWithStandardOutput.writeData($('ready\\n').dataUsingEncoding(4));
  $.NSRunLoop.currentRunLoop.runUntilDate($.NSDate.dateWithTimeIntervalSinceNow(60));
}'''


def messages_and_the_clipboard(start, port, url, work, bundle, old):
    b, run = stand_in(start, port, work, bundle, 'mac')
    try:
        print_("macOS's messages")
        a = run('messages', 'runs 3')
        shown(a); a.ask('close')
        away = a.ask('windows').get('shown')
        heard = a.ask('message').get('heard')
        check('a click on one from before Chimera was last quit brings the window', away is False and heard and shown(a) is True, (away, heard, a.ask('windows')))
        a.ask('patience 60 1'); a.ask('messages yes 2')
        got = json.loads(a.ask('desk ' + json.dumps({'type': 'desk', 'id': 7, 'why': 'notify', 'name': 'Reminder', 'text': 'Tea'}), 10).get('did', 'did {}')[4:])
        time.sleep(.3)
        check("a yes to macOS's question that comes too late doesn't show it a second time", got == {'id': 7, 'why': 'late'} and a.outside == [], (got, a.outside))
        a.ask('messages no')
        got = json.loads(a.ask('desk ' + json.dumps({'type': 'desk', 'id': 8, 'why': 'notify', 'name': 'Reminder', 'text': 'Tea'}), 10).get('did', 'did {}')[4:])
        check('one the person switched off is said to be off', got == {'id': 8, 'why': 'off'} and a.outside == [], (got, a.outside))
        a.ask('patience 60 18')

        print_('A clipboard that takes its time')
        c = run('other', 'nothing')
        a.ask('clip text one'); c.ask('clip text two')
        file = work + '/clip-mac'

        def clipboard():
            """What the computer tool gets, and the longest the window took to answer meanwhile."""
            got, t, most = {}, time.time(), 0
            asked = threading.Thread(target=lambda: got.update(a.ask('desk ' + json.dumps({'type': 'desk', 'id': 9, 'why': 'clipboard', 'text': file}), 30)))
            asked.start(); time.sleep(.1)
            while asked.is_alive():
                t2 = time.time()
                a.ask('windows', 30)
                most = max(most, time.time() - t2); time.sleep(.05)
            return json.loads(got.get('did', 'did {}')[4:]), round(time.time() - t, 1), round(most, 2)
        got = clipboard()[0]
        check('each test has a clipboard of its own', got.get('holds') == 'text' and open(file).read() == 'one', (got, open(file).read()))
        c.kill()
        o = subprocess.Popen(['/usr/bin/osascript', '-l', 'JavaScript', '-e', LATE, f'local.chimera.tests.{a.p.pid}', '3'], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
        try:
            o.stdout.readline()
            got, took, most = clipboard()
        finally:
            o.kill(); o.wait()
        check('from an app that takes three seconds to hand it over, the window goes on meanwhile', got.get('holds') == 'text' and open(file).read() == 'late words' and took > 2.5 and most < 1, (got, took, most))
        wide, high = 7000, 5000
        row = b'\0' + os.urandom(wide * 3)
        chunk = lambda kind, data: struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))
        with open(work + '/noise.png', 'wb') as f:
            f.write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', wide, high, 8, 2, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(b''.join(row[:1] + row[1 + y:] + row[1:1 + y] for y in range(high)), 0)) + chunk(b'IEND', b''))
        a.ask('clip picture ' + work + '/noise.png', 30)
        got, took, most = clipboard()
        check('nor does a big picture hold it up', got.get('holds') == 'picture' and open(file, 'rb').read(8) == b'\x89PNG\r\n\x1a\n' and most < 1, (got, took, most))

        print_('While Chimera quits')
        a.ask('menu Chimera > Quit Chimera')
        gone = wait('the window away', lambda: a.ask('windows').get('shown') is False)
        a.ask('message'); time.sleep(.5)
        check('a click on a message brings no window back', gone and a.ask('windows').get('shown') is False, a.ask('windows'))
        a.ask('menu File > New Chat'); a.ask('menu Chimera > Settings…'); a.ask('menu Edit > Find > Find…'); time.sleep(.3)
        check('nor does a menu', a.ask('windows').get('shown') is False, a.ask('windows'))
        check('and what plays stops', a.ask('sound').get('held') is True)
        check('and it ends', a.ended(10) == 0)

        a = run('tea', 'runs 4')
        shown(a); a.ask('front'); wait('its page', lambda: a.js('return document.title') == 'Chimera')
        a.ask('key 17 t')
        a.ask('menu Chimera > Quit Chimera'); time.sleep(2.5)
        check("nor does a page's own question", a.p.poll() is None and a.ask('windows').get('shown') is False and not a.ask('dialog')['open'] and a.ended(10) == 0, (a.p.poll(), a.ask('windows', 1)))

        print_("A program that doesn't read what it's told")
        a = run('deaf', 'deaf')
        up = shown(a); time.sleep(2)
        check('it never holds up the window', up and a.ask('windows', 5).get('shown') is True, a.ask('windows', 5))
        a.ask('patience 2')
        check('which can be quit all the same', a.quit(10) == 0 and wait('it gone', lambda: not alive(a.started()[0]), 3) is True)

        print_('An update that comes while the person works elsewhere')
        a = run('behind', 'behind')
        up = shown(a); time.sleep(1.2)
        before = a.ask('windows')
        a.ask('front')
        check("a window that filled the screen doesn't take it from them, and fills it again once they come to it", up and before['full'] is False and wait('full screen', lambda: a.ask('windows')['full'], 4) is True, before)
        a.quit()
        a = run('behind2', 'behind')
        shown(a); a.ask('close'); a.ask('reopen'); a.ask('front'); time.sleep(1.2)
        check('one that was closed meanwhile is a window as always', a.ask('windows')['shown'] and a.ask('windows')['full'] is False, a.ask('windows'))
        a.quit()
    finally:
        forget(b)


def files_that_cannot_be_saved(start, port, url, work, bundle, old):
    print_("Files that can't be saved, or not at once")
    b, run = stand_in(start, port, work, bundle, 'saves')
    try:
        a = run('saves', 'runs 0')
        shown(a); wait('the page', lambda: a.js('return document.title') == 'Chimera')
        saved, note = a.home + '/Downloads', lambda: a.ask('note').get('words')
        save = lambda href, name: a.js(f"const l = document.createElement('a'); l.href = {href}; l.download = '{name}'; document.body.append(l); l.click(); l.remove(); return 1")
        shutil.rmtree(saved)
        save("URL.createObjectURL(new Blob(['hello']))", 'note.txt')
        check('without a Downloads folder one is made', wait('it', lambda: note() == ['Saved note.txt'] and open(saved + '/note.txt').read() == 'hello') is True, note())
        save("'/cut.bin'", 'cut.bin')
        said = wait('the words', lambda: (lambda n: n if n != ['Saved note.txt'] else None)(note()))
        check("a file that's cut off doesn't stay as if it were whole", (said or [''])[0].startswith("cut.bin couldn't be saved: ") and os.listdir(saved) == ['note.txt'], (said, os.listdir(saved)))
        a.js("const l = document.createElement('a'); l.href = '/slow.bin'; l.download = 'film.zip'; document.body.append(l); l.click(); l.remove(); return 1")
        there = wait('it coming', lambda: os.path.exists(saved + '/film.zip') and os.path.getsize(saved + '/film.zip') > 0)
        a.ask('menu Chimera > Quit Chimera')
        d = a.dialog()
        check('quitting while one still comes asks first', there and d['words'] == ['Quit Chimera?', 'A file is still coming down, and would be given up.'] and sorted(d['buttons']) == ['Cancel', 'Close the Window Only', 'Quit'], (there, d))
        a.ask('press Cancel'); time.sleep(.5)
        on = a.p.poll() is None and os.path.exists(saved + '/film.zip')
        a.ask('menu Chimera > Quit Chimera'); a.dialog(); a.ask('press Quit')
        check('and no part of it stays, which would look like the whole', on and a.ended(10) == 0 and os.listdir(saved) == ['note.txt'], (on, a.p.poll(), os.listdir(saved)))
        a = run('saves', 'runs 0')
        shown(a); wait('the page', lambda: a.js('return document.title') == 'Chimera')
        shutil.rmtree(saved); os.symlink('/Volumes/a drive that is away', saved)
        save("URL.createObjectURL(new Blob(['hello']))", 'note.txt')
        check("a folder on a drive that's away is said to be", wait('the words', lambda: note() == ["note.txt couldn't be saved: the Downloads folder isn't there"]) is True, note())
        a.quit()
    finally:
        forget(b)


def a_folder_that_cannot_be(start, port, url, work, bundle, old):
    print_("A data folder that can't be made")
    file = work + '/nofolder'
    with open(file, 'w') as f: f.write('a file, not a folder')
    a = start('nofolder', port)
    t = time.time()
    d = a.dialog(12)
    check('it says so at once, and once', d['words'][:1] == ["Chimera couldn't start"] and d['words'][1:2] and d['words'][1].startswith("Its data folder couldn't be made (") and d['buttons'] == ['Quit'] and time.time() - t < 10, (d, round(time.time() - t, 1)))
    a.ask('press Quit')
    check('and ends', a.ended(10) == 0)


def picks_from_a_browser(start, port, url, work, bundle, old):
    print_("What was picked in an older Chimera's page")
    data, home = work + '/picks', work + '/picks-home'
    os.makedirs(data); os.makedirs(home + '/bin')
    json.dump({'setup_done': True, 'auto_help': False, 'auto_join': False, 'auto_help_init': True}, open(data + '/config.json', 'w'))  # as 1.2.0 leaves it: nothing of its page
    with open(home + '/bin/open', 'w') as f: f.write(f'#!/bin/sh\necho "$@" >> {home}/opened\n')
    os.chmod(home + '/bin/open', 0o755)
    subprocess.run([home + '/bin/open', 'first'], stdin=subprocess.DEVNULL, timeout=90)  # the same first look
    os.remove(home + '/opened')
    path = {'PATH': home + '/bin:' + os.environ['PATH']}
    line = lambda a: a.js("const b = document.querySelector('#bring'); return b ? [b.children[0].textContent, [...b.querySelectorAll('button')].map((x) => x.textContent.trim() || x.title)] : []")
    a = start('picks', port, env=path)
    a.ready()
    got = wait('the offer', lambda: line(a)) or ['', []]
    check('the window offers to bring it', got[0].startswith('Your picks from Chimera in ') and got[0].endswith(' (model, sizes, the open section) can come along.') and got[1] == ['Bring them', 'Leave them'], got)
    a.quit()
    a = start('picks', port, env=path)
    a.ready()
    check('also the next time', wait('the offer', lambda: line(a)) == got, line(a))
    a.js("document.querySelector('#bring .btn').click(); return 1")
    opened = wait('the browser', lambda: os.path.exists(home + '/opened') and open(home + '/opened').read().strip()) or ''
    check('Bring them opens the page in the browser, once', opened.count('http://127.0.0.1:%d/' % port) == 1, opened)
    # The browser's page hands over what only it has (page-settings.js).
    r = urllib.request.Request(f'http://127.0.0.1:{port}/api/page-settings', json.dumps({'settings': {'chimera.view': 'library', 'chimera.list': '0'}, 'only_new': True}).encode(),
                               {'X-Chimera': '1', 'Content-Type': 'application/json', 'User-Agent': 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36'}, method='PUT')
    urllib.request.urlopen(r, timeout=10).read()
    came = wait('the window with them', lambda: a.js("return view === 'library' && localStorage.getItem('chimera.list') === '0' && !document.querySelector('#bring')") is True, 12)
    time.sleep(.8)
    check('the window has them then, and says so', came is True and a.js("return document.querySelector('#toast').textContent").endswith(' are here.'), (line(a), a.js("return document.querySelector('#toast').textContent")))
    a.ask('menu View > Reload'); time.sleep(.5); a.ready(); time.sleep(.4)
    check('and offers nothing any more', line(a) == [] and a.js('return view') == 'library', line(a))


PARTS = [a_program_that_hangs, messages_and_the_clipboard, files_that_cannot_be_saved, a_folder_that_cannot_be, picks_from_a_browser, where_it_was]
