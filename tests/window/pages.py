"""Pages in chats, in Chimera's own window: one that never ends or keeps asking, keys and music in a game, links, files,
windows beside Chimera's, and the right-click menu. Parts of window_test.py, which runs them."""
import base64, http.server, json, os, struct, threading, time
from window_test import alive, check, end_now, get, print_, wait

# A page tells the test things through Chimera's page: SAY in it, and hear() here.
SAY = "const say = (t) => parent.postMessage('SAID ' + t, '*'); setInterval(() => say('alive'), 300);"
LISTEN = "window.said = []; addEventListener('message', (e) => { if (String(e.data).startsWith('SAID ')) said.push(e.data.slice(5)) }); return 1"


def seed(data, title, *replies, view='chat', settings=None):
    """A data folder with one chat in it, as Chimera saves it; the window opens on that chat."""
    os.makedirs(data + '/sessions', exist_ok=True)
    now = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time() - 60))
    said = []
    for r in replies:
        said += [{'role': 'user', 'content': 'make a page', 'at': now}, {'role': 'assistant', 'content': r, 'model': 'stub:1b', 'local': True, 'at': now}]
    json.dump({'id': '000000000001', 'title': title, 'created': now, 'updated': now, 'messages': said}, open(data + '/sessions/000000000001.json', 'w'))
    json.dump({'setup_done': True, 'auto_help': False, 'auto_join': False, 'auto_help_init': True}, open(data + '/config.json', 'w'))
    json.dump({'settings': {'chimera.view': view, **(settings or {})}}, open(data + '/page-settings.json', 'w'))


def page(body, title='A page'):
    return f'Here it is.\n\n```html\n<!doctype html><html><head><title>{title}</title><style>body {{ margin: 0; background: #224; color: #fff }}</style></head><body>{body}</body></html>\n```\n'


def answers(a, secs=1.5): return a.js("return typeof S !== 'undefined' && S && S.version ? 1 : 0", secs) == 1


def frames(a): return a.js("return document.querySelectorAll('#messages iframe').length")


def press_show(a):
    """Presses Preview on the chat's page, once the chat is drawn: Chimera's page may just have been loaded again."""
    return wait('the chat', lambda: a.js("const b = document.querySelector('#messages [data-code-act=preview]'); if (b) b.click(); return !!b") is True)


def shows(a, secs=20):
    """The chat's page, once it runs and stands still: where it is in Chimera's page."""
    wait('the page in the chat', lambda: a.js("const f = document.querySelector('#messages iframe'); if (f) f.closest('.code').scrollIntoView({ block: 'center' }); return !!f"), secs)
    at = "const f = document.querySelector('#messages iframe'); if (!f) return null; const r = f.getBoundingClientRect(); return [r.left, r.top, r.width, r.height]"
    last, end = None, time.time() + 10
    while time.time() < end:
        r = a.js(at)
        if r == last and isinstance(r, list) and r[2] > 0: break
        last = r
        time.sleep(.3)
    a.js('said.splice(0); return 1')
    wait('its first word', lambda: 'alive' in (a.js('return said.splice(0)') or []), 15)
    return last


def said(a): return [x for x in a.js('return said.splice(0)') or [] if x != 'alive']


def hear(a, what, secs=6):
    """What the page says until a word of it begins so (or the time is up)."""
    got, end = [], time.time() + secs
    while time.time() < end:
        got += said(a)
        if any(x.startswith(what) for x in got): break
        time.sleep(.05)
    return got


def one_that_never_ends(start, port, url, work, bundle, old):
    print_('A page in a chat that never comes to an end')
    data = work + '/endless'
    seed(data, 'An endless page', page('<h1>Round and round</h1><script>setTimeout(() => { while (true) {} }, 1200)</script>'))
    words = lambda: a.js("const h = document.querySelector('.code-held'); return [chimeraApp.held, document.querySelectorAll('#messages iframe').length, h ? h.textContent : '', h ? h.title : '', document.querySelector('#toast').textContent]")
    back = lambda: wait('Chimera again', lambda: answers(a), 12)
    again = lambda: (press_show(a), wait('it busy', lambda: not answers(a, 1), 15))
    a = start('endless', port)
    a.ready(); a.ask('seen on'); a.ask('front')
    wait('it busy', lambda: not answers(a, 1), 20)
    a.ask('click 700 850')  # someone wants something of Chimera
    d = a.dialog(20)
    check('the window notices, and offers to stop it', "Chimera's window isn't answering" in d['words'] and any(w.startswith('A page in this chat may be keeping it busy.') for w in d['words']) and sorted(d['buttons']) == ['Stop It', 'Wait'], d)
    a.ask('press Stop It')
    ok = back(); time.sleep(1.2)
    w = words()
    check('Stop It: Chimera is back, and the page waits for a click', ok and w[:2] == ['stuck', 0] and w[2] == 'shown when you click Preview' and 'may be what kept' in w[3], w)
    check('and it says so', w[4] == "Chimera's window had stopped answering, so it was opened again. Pages in chats wait for a click now.", w[4])
    again()
    t = time.time()
    a.ask('menu View > Reload')
    ok = back()
    check('Reload gets out of it, though the page never answers', ok and time.time() - t < 10 and frames(a) == 0, round(time.time() - t, 1))
    again()
    a.ask('front')
    t = time.time()
    a.ask('command 15 r')
    ok = back()
    check('and so does ⌘R, though every key goes to the page first', ok and time.time() - t < 10 and frames(a) == 0, round(time.time() - t, 1))
    again()
    t = time.time()
    a.ask('command 12 q')
    check('so does ⌘Q', a.ended(15) == 0 and time.time() - t < 10, round(time.time() - t, 1))
    a = start('endless', port)
    a.ready(); a.ask('seen on')
    time.sleep(3)
    check("the next start isn't stuck again", answers(a) and words()[:2] == ['stuck', 0], words())
    check('nor the one after it', a.quit(15) == 0)
    a = start('endless', port)
    a.ready(); a.ask('seen on')
    time.sleep(3)
    w = words()
    check('the page that ran then waits on, and says why', answers(a) and w[:3] == ['', 0, 'shown when you click Preview'] and 'may be why' in w[3] and w[4] == '', w)
    again()
    a.ask('menu View > Reload')
    check('also after another try', back() and words()[:2] == ['stuck', 0], words())
    a.quit(15)
    seed(data, 'An endless page', page('<h1>Round once</h1>'))
    a = start('endless', port)
    a.ready(); a.ask('seen on')
    check('another page shows by itself, as always', wait('it', lambda: frames(a) == 1) is True and words()[0] == '', words())


def on_the_whole_screen(start, port, url, work, bundle, old):
    print_('A game that fills the screen')
    seed(work + '/whole', 'A game', page(f'''<button id="full" style="position:absolute;left:10px;top:10px;width:100px;height:40px">full</button><script>{SAY}
      full.onclick = () => document.documentElement.requestFullscreen();
      addEventListener('keydown', (e) => {{ if (e.key === 'y') alert('You win'); if (e.key === 'x') while (true) {{}}
        if (e.key === 'z') {{ const end = Date.now() + 9000; while (Date.now() < end) {{}} }} }});</script>'''))
    a = start('whole', port)
    a.ready(); a.ask('seen on'); a.ask('front')

    def fills():
        if not frames(a): press_show(a)
        a.js(LISTEN)
        r = shows(a)
        a.ask(f'click {r[0] + 60} {r[1] + 30}'); time.sleep(2.5)
        return a.ask('parts') == {'parts': 1, 'asked': False, 'home': False}
    home = lambda: a.ask('parts') == {'parts': 0, 'asked': False, 'home': True}
    up = fills()
    a.ask('key 16 y')
    d = a.dialog(8)
    check("when it says something, that's on Chimera's window, with the page in it", up and 'You win' in d['words'] and wait('it back', home) is True, (up, d, a.ask('parts')))
    a.ask('press OK')
    up = fills()
    a.ask('key 6 z')
    asked = wait('the question', lambda: a.ask('parts').get('asked'), 12)
    check('one that hangs for a while is asked about, till it answers again', up and asked is True and wait('it gone', lambda: not a.ask('parts').get('asked') and not a.ask('dialog')['open'] and answers(a), 12) is True, (up, asked, a.ask('parts'), a.ask('dialog')))
    a.ask('key 53 ESC'); wait('it back', home)
    up = fills()
    a.ask('key 53 ESC'); time.sleep(.2)
    a.ask('close'); time.sleep(1.5)
    check('Esc, and the window closed right after it: it stays closed', up and a.ask('windows')['shown'] is False and get(port, '/api/work').get('hidden') is True, (up, a.ask('windows')))
    a.ask('reopen'); a.ask('front'); time.sleep(.5)
    up = fills()
    a.ask('key 7 x')
    d = a.dialog(20)
    check('when it hangs, the question comes over it', up and "Chimera's window isn't answering" in d['words'] and a.ask('parts').get('asked') is True, (up, d, a.ask('parts')))
    a.ask('press Stop It')
    check('Stop It: Chimera is back in its window', wait('Chimera again', lambda: answers(a) and home(), 12) is True and frames(a) == 0, (a.ask('parts'), frames(a)))
    up = fills()
    end_now(a.ask('processes').get('page'))
    check('and so when its process ends', up and wait('Chimera again', lambda: answers(a) and home(), 12) is True, (up, a.ask('parts')))
    up = fills()
    a.ask('command 13 w')
    check('⌘W takes one off the screen, as Esc does', up and wait('it out', home, 6) is True and a.ask('windows')['shown'] and answers(a), (up, a.ask('parts')))
    up = fills()
    a.ask('front'); a.ask('reopen')  # (the person was somewhere else, and clicks Chimera in the Dock)
    check('the Dock brings the game back, not the window it came from', up and a.ask('parts') == {'parts': 1, 'asked': False, 'home': False} and a.ask('windows')['key'] == 'WebCoreFullScreenWindow', (up, a.ask('parts'), a.ask('windows')))
    a.ask('menu Chimera > Settings…')
    check('⌘, leaves it, for the settings', wait('it out', home, 6) is True and a.js("return !document.querySelector('#view-settings').hidden"), a.ask('parts'))
    a.ask('menu View > Chat'); a.ask('front'); time.sleep(1)
    up = fills()
    a.ask('key 7 x'); time.sleep(1)
    a.ask('command 15 r')
    check('⌘R: Chimera is back', up and wait('Chimera again', lambda: answers(a) and home(), 12) is True and frames(a) == 0, (up, a.ask('parts')))
    up, pid = fills(), a.ask('processes').get('page')
    a.ask('key 7 x'); time.sleep(1)
    a.ask('close')
    ended = wait('another process', lambda: a.ask('processes').get('page') not in (0, None, pid), 16)
    a.ask('reopen')
    check('and when the window is closed on one that hangs', up and ended is True and wait('Chimera', lambda: answers(a) and home(), 12) is True and frames(a) == 0, (up, ended, a.p.poll(), a.ask('parts')))
    up = fills()
    a.ask('key 7 x'); time.sleep(4)
    t = time.time()
    a.ask('command 12 q')
    check('⌘Q gets out of one that hangs, and the next start knows', up and a.ended(15) == 0 and time.time() - t < 10 and os.path.exists(work + '/whole/window-waits'), (up, round(time.time() - t, 1), os.listdir(work + '/whole')))


def one_that_hangs_unseen(start, port, url, work, bundle, old):
    print_('A page that hangs in a window that is put away')
    seed(work + '/unseen', 'An endless page', page(f"<h1>Later</h1><script>addEventListener('message', (e) => {{ if (e.data === 'go') while (true) {{}} }}); {SAY}</script>"))
    a = start('unseen', port)
    a.ready(); a.ask('seen on'); a.js(LISTEN); shows(a)
    pid = a.ask('processes')['page']
    a.ask('close'); time.sleep(11)
    check('one that answers is left alone', a.ask('processes')['page'] == pid)
    a.ask('reopen'); time.sleep(.5)
    a.js("const f = document.querySelector('#messages iframe').contentWindow; setTimeout(() => f.postMessage('go', '*'), 200); return 1"); time.sleep(.7)
    a.ask('close')
    check("one that doesn't is ended, so nothing keeps the processor busy", wait('another process', lambda: a.ask('processes')['page'] not in (0, pid), 16) is True, a.ask('processes'))
    a.ask('reopen')
    check('and Chimera is there when the window comes back', wait('Chimera', lambda: answers(a), 12) is True and frames(a) == 0 and a.js('return chimeraApp.held') == 'stuck', frames(a))


def one_that_hangs_out_of_sight(start, port, url, work, bundle, old):
    """WebKit stops looking at a page that nobody can see, and says that it answers."""
    print_('A page that hangs while the window is out of sight for a moment')
    seed(work + '/covered', 'An endless page', page(f"<h1>Later</h1><script>addEventListener('message', (e) => {{ const end = Date.now() + 1000 * e.data; while (Date.now() < end) {{}} }}); {SAY}</script>"))
    a = start('covered', port)
    a.ready(); a.ask('front')

    def busy(secs):
        if not frames(a): press_show(a)
        a.js(LISTEN); shows(a)
        a.js(f"const f = document.querySelector('#messages iframe').contentWindow; setTimeout(() => f.postMessage({secs}, '*'), 200); return 1"); time.sleep(.7)
        a.ask('click 700 850')
    asks = lambda d: "Chimera's window isn't answering" in d['words']
    marked = lambda: os.path.exists(work + '/covered/window-waits')
    for what, away, back in (('with another window over it', 'cover on', 'cover off'), ('hidden with ⌘H', 'hide on', 'hide off'), ('closed, and opened again', 'close', 'reopen')):
        busy(9999); time.sleep(1.5)
        a.ask(away); time.sleep(4)
        a.ask(back)
        d = a.dialog(12)
        ok = asks(d) and marked()
        if away != 'close':  # and with the question on it
            a.ask(away); time.sleep(1.5)
            a.ask(back); time.sleep(.5)
            ok = ok and asks(a.ask('dialog')) and marked()
        check(what, ok, (d, a.ask('dialog'), marked()))
        a.ask('press Stop It')
        wait('Chimera again', lambda: answers(a), 12); time.sleep(.5)
    busy(5.5); time.sleep(.5)
    a.ask('cover on'); time.sleep(.5)
    a.ask('cover off')
    asked = wait('a question', lambda: a.ask('dialog')['open'], 9)
    check("one that answers again after a while isn't asked about", asked is None and answers(a) and not marked(), (asked, a.ask('dialog'), marked()))


def one_that_ends_its_process(start, port, url, work, bundle, old):
    print_("A page that ends Chimera's page with it, again and again")
    seed(work + '/ending', 'A heavy page', page('<h1>Heavy</h1>'))
    a = start('ending', port)
    a.ready(); a.ask('seen on')
    check('it shows by itself', wait('it', lambda: frames(a) == 1) is True)
    for i in range(4):
        pid = a.ask('processes').get('page')
        end_now(pid)
        if i < 3: wait('it back', lambda: a.ask('processes')['page'] not in (0, pid) and answers(a), 10)
        if i == 0: check('after that it waits for a click', a.js('return chimeraApp.held') == 'ended' and frames(a) == 0, (a.js('return chimeraApp.held'), frames(a)))
    p = wait('the words', lambda: (lambda p: p if p.get('words') else None)(a.ask('plain'))) or {}
    check("the fourth time in a minute it isn't loaded again by itself", p.get('words', [''])[0] == "Chimera's page keeps stopping" and p.get('buttons') == ['Try Again'] and not a.ask('processes')['page'], p)
    a.ask('plainpress Try Again')
    check('Try Again', wait('it back', lambda: answers(a), 10) is True and a.ask('plain').get('words') == [] and frames(a) == 0, a.ask('plain'))


def windows_beside_it(start, port, url, work, bundle, old):
    print_("Windows beside Chimera's, whose pages end")
    signs = []  # of life, from a page that goes on

    class Hears(http.server.BaseHTTPRequestHandler):
        def log_message(self, *x): pass
        def do_GET(self): signs.append(self.path); self.send_response(204); self.end_headers()
    heard = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Hears)
    threading.Thread(target=heard.serve_forever, daemon=True).start()
    seed(work + '/beside', 'Pears', page("""<h1>Twelve pears</h1><script>addEventListener("keydown", (e) => { while (e.key === "x");
      if (e.key === "b") location.href = "https://example.com/button"; if (e.key === "l") setTimeout(() => { location.href = "https://example.com/later"; }, 2500);
      const go = (n) => { const a = document.createElement("a"); a.href = "https://example.com/" + n; document.body.append(a); a.click(); };
      if (e.key === "m") for (let i = 0; i < 9; i++) go("one-of-" + i); if (e.key === "p") setTimeout(() => go("pressed-later"), 2500); })
      addEventListener("keydown", (e) => { if (e.key === "a") setInterval(() => { new Image().src = "http://127.0.0.1:%d/" + performance.now(); }, 100); })</script>""" % heard.server_port, 'Pears'))
    a = start('beside', port)
    a.ready(); a.ask('seen on')
    wait('the page', lambda: frames(a) == 1)
    a.js("const l = document.createElement('a'); l.href = '/icon-192.png'; l.target = '_blank'; document.body.append(l); l.click(); l.remove(); return 1")
    wait('the picture', lambda: len(a.ask('seconds').get('windows', [])) == 1)
    a.js("document.querySelector('#messages .preview-bar a').click(); return 1")
    both = wait('both', lambda: (lambda w: w if len(w) == 2 and any(x['holds'] == 'Pears | Twelve pears' for x in w) and all(x['pid'] for x in w) else None)(a.ask('seconds').get('windows', []))) or []
    pears, picture = (next((x['number'] for x in both if ('/preview/' in x['url']) == is_page), 0) for is_page in (True, False))
    one = lambda number: next((x for x in a.ask('seconds').get('windows', []) if x['number'] == number), {})  # (one that has ended has no address)

    a.ask('front second'); a.outside.clear()  # (the page from the chat: the newest)
    wide = a.js('return innerWidth')
    a.ask('menu View > Zoom In'); a.ask('menu Edit > Find > Find…'); a.ask('menu File > Print…')
    w = wait('its line', lambda: (lambda x: x if x['finds'] else None)(one(pears))) or one(pears)
    check('zoom, find and print are for the window in front', w['zoom'] == 1.1 and w['finds'] and a.js('return innerWidth') == wide and one(picture)['zoom'] == 1 and not one(picture)['finds'] and a.outside == ['the printer: Pears'], (w, a.outside))

    a.outside.clear(); a.ask('front second'); a.ask('key 11 b')
    check('a button in one opens a website outside, as a link does', wait('it', lambda: a.outside == ['https://example.com/button']) is True, a.outside)
    a.outside.clear(); a.ask('key 37 l'); time.sleep(3.2)
    check("but not by itself, later", a.outside == [] and one(pears)['holds'] == 'Pears | Twelve pears', (a.outside, one(pears)))
    a.ask('key 35 p'); time.sleep(3.2)
    check('nor by pressing a link of its own', a.outside == [], a.outside)
    a.ask('key 46 m'); time.sleep(1)
    check('one key opens one of them', a.outside == ['https://example.com/one-of-0'], a.outside)

    def end(number):
        pid = one(number).get('pid')
        end_now(pid)
        return pid
    was = end(picture)
    check('a picture is shown again', wait('it', lambda: one(picture)['pid'] not in (0, was) and one(picture)['url'].endswith('/icon-192.png')) and one(picture)['words'] == [], one(picture))
    end(pears)
    w = wait('the words', lambda: (lambda x: x if x['words'] else None)(one(pears))) or one(pears)
    check('a page from a chat asks first', w['words'] == ['This page stopped', "It may have used too much memory, or kept Chimera's window from answering."] and w['buttons'] == ['Open It Again'], w)
    a.ask('secondpress Open It Again')
    check('and is there again then', wait('it', lambda: one(pears)['holds'] == 'Pears | Twelve pears') and one(pears)['words'] == [], one(pears))
    a.ask('front second'); a.ask('key 7 x'); time.sleep(.5)
    a.ask('menu View > Reload')
    check('one that hangs is there again after a Reload', wait('it', lambda: one(pears)['pid'] not in (0, w['pid']) and one(pears)['holds'] == 'Pears | Twelve pears' and one(pears)['words'] == [], 8), one(pears))
    a.ask('front')
    end(picture)
    check('a picture that ends twice in a minute asks too', wait('the words', lambda: one(picture)['words'][:1] == ['This page stopped']), one(picture))
    check("Chimera's own window goes on, or is back", wait('it', lambda: answers(a), 12))

    def close_one_that_hangs():
        """The newest; its process, and whether that was Chimera's own page's too."""
        a.ask('front second')
        pid, own = max(a.ask('seconds')['windows'], key=lambda x: x['number'])['pid'], a.ask('processes')['page']
        a.ask('key 7 x'); time.sleep(.5)
        a.ask('command 13 w')
        return pid, pid == own
    if not a.js("return !!document.querySelector('#messages .preview-bar a')"): press_show(a)
    wait('the page', lambda: frames(a) == 1); had = {x['number'] for x in a.ask('seconds')['windows']}
    a.js("document.querySelector('#messages .preview-bar a').click(); return 1")
    w = wait('one more', lambda: next((x for x in a.ask('seconds')['windows'] if x['pid'] and x['holds'] == 'Pears | Twelve pears' and x['number'] not in had), None)) or {}
    a.ask('front second'); a.ask('key 0 a')
    goes = wait('a sign of life', lambda: len(signs) > 3)
    a.ask('command 13 w'); time.sleep(1); signs.clear(); time.sleep(1.5)
    check('one that was at something is over with its window', w and goes and signs == [], (w, goes, len(signs)))
    heard.shutdown(); heard.server_close()
    n = len(a.ask('seconds')['windows'])
    a.js("document.querySelector('#messages .preview-bar a').click(); return 1")
    wait('another', lambda: (lambda w: len(w) == n + 1 and w[-1]['pid'] and any(x['holds'] == 'Pears | Twelve pears' and x['number'] != pears for x in w))(a.ask('seconds').get('windows', [])))
    ways = {}
    for _ in range(2):
        pid, own = close_one_that_hangs()
        ways[own] = (wait("Chimera's window asking", lambda: "Chimera's window isn't answering" in a.ask('dialog').get('words', []), 9) and a.ask('press Stop It') and wait('Chimera again', lambda: answers(a), 12)
                     if own else wait('its process gone', lambda: not alive(pid), 8) and answers(a))
        if own: time.sleep(.5)
    check("closed while it hangs, it's over, and keeps nothing busy", ways.get(False) is True and ways.get(True, True) is True, ways)
    if True not in ways: print_("  --   one in the process of Chimera's own page: not tried, WebKit gave each its own")


def one_that_keeps_asking(start, port, url, work, bundle, old):
    print_('A page in a chat that asks and asks')
    seed(work + '/asking', 'A guessing game', page("<script>setTimeout(() => { let g = ''; while (g !== '7') g = prompt('Guess a number from 1 to 10'); }, 800)</script>"))
    a = start('asking', port)
    a.ready(); a.ask('seen on')
    d = a.dialog(20)
    check('it asks', 'Guess a number from 1 to 10' in d['words'] and sorted(d['buttons']) == ['Cancel', 'OK'], d)
    a.ask('press Cancel'); time.sleep(.6)
    d = a.dialog()
    check('from its second question in a row on, it can be stopped', sorted(d['buttons']) == ['Cancel', 'OK', 'Stop This Page'], d)
    a.ask('press Stop This Page')
    ok = wait('Chimera again', lambda: answers(a), 12); time.sleep(1)
    check('Stop This Page', ok and frames(a) == 0 and not a.ask('dialog')['open'] and a.js("return document.querySelector('#toast').textContent") == 'That page was stopped. Pages in chats wait for a click now.', a.js("return document.querySelector('#toast').textContent"))
    press_show(a); a.dialog(10); a.ask('menu View > Reload')
    check('Reload with its question open', wait('Chimera again', lambda: answers(a), 12) is True and not a.ask('dialog')['open'] and frames(a) == 0)
    press_show(a); a.dialog(10)
    t = time.time()
    check('⌘Q with its question open', a.quit(20) == 0 and time.time() - t < 12, round(time.time() - t, 1))
    a = start('asking', port)
    a.ready(); a.ask('seen on'); time.sleep(1.5)
    check("the next start doesn't ask by itself", not a.ask('dialog')['open'] and frames(a) == 0, a.ask('dialog'))
    press_show(a); a.dialog(10)
    a.ask('logout')
    check('logging out with its question open', a.ended(20) == 0 and a.run().get('ended') == 'asked', (a.p.poll(), a.run()))

    print_('One that asks every second')
    if os.path.exists(work + '/asking/window-waits'): os.remove(work + '/asking/window-waits')
    seed(work + '/asking', 'Tea', page("<h1>Tea</h1><script>setInterval(() => alert('Tea is ready'), 1000)</script>"))
    a = start('asking', port)
    a.ready(); a.ask('seen on'); a.js('window.mine = 1; return 1')
    a.dialog(20); a.ask('press OK'); time.sleep(1.5); d = a.dialog()
    a.ask('press Stop This Page')
    stopped = wait('it gone', lambda: frames(a) == 0)
    time.sleep(1.5)
    check('stopped, it goes alone', 'Stop This Page' in d['buttons'] and stopped and a.js('return window.mine') == 1 and not a.ask('dialog')['open'], (d, a.js('return window.mine')))
    a.js("setTimeout(() => { window.r = confirm('Delete this chat?') }, 0); return 1"); a.dialog()
    a.ask('menu View > Reload'); time.sleep(2.4)
    still = a.ask('dialog')
    a.ask('press Cancel')
    check("a question of Chimera's own wants its answer before a Reload", still['open'] and wait('the answer', lambda: a.js('return window.r') is False) is True and a.js('return window.mine') == 1, still)
    a.js("setTimeout(() => { window.r = confirm('Delete this chat?') }, 0); return 1"); a.dialog()
    check('and quitting goes on without it', a.quit(15) == 0 and not os.path.exists(work + '/asking/window-waits'))


def one_with_a_page_in_it(start, port, url, work, bundle, old):
    """An editor with a preview, say: every such frame has the one address about:srcdoc."""
    print_('A page in a chat with a page of its own in it')
    seed(work + '/inner', 'An editor', page(f"""<h1>Editor</h1><div id="out"></div><script>{SAY}
      addEventListener('message', (e) => {{ if (String(e.data).startsWith('got')) return say(e.data); if (e.data !== 'run') return;
        out.innerHTML = ''; const f = document.createElement('iframe'); f.srcdoc = '<script>parent.postMessage("got " + confirm("Shall I?"), "*")<' + '/script>'; out.append(f); }});</script>"""))
    a = start('inner', port)
    a.ready(); a.ask('seen on'); a.js(LISTEN); shows(a)
    go = lambda: a.js("document.querySelector('#messages iframe').contentWindow.postMessage('run', '*'); return 1")
    go(); d = a.dialog(); a.ask('press OK')
    check('it asks', 'Shall I?' in d['words'] and 'got true' in hear(a, 'got'), d)
    go(); d = a.dialog(); a.ask('press Stop This Page')
    ok = wait('Chimera again', lambda: answers(a) and frames(a) == 0, 15); time.sleep(1)
    press_show(a); a.js(LISTEN); shows(a)
    go(); d2 = a.dialog(); a.ask('press OK')
    check('stopped, and shown again by a click, it asks again', 'Stop This Page' in d['buttons'] and ok and 'Shall I?' in d2['words'] and 'got true' in hear(a, 'got'), (d, ok, d2))


# Ten seconds of nothing, as a WAV file: these tests are never heard.
SILENCE = base64.b64encode(b'RIFF' + struct.pack('<I', 80036) + b'WAVEfmt ' + struct.pack('<IHHIIHH', 16, 1, 1, 8000, 8000, 1, 8) + b'data' + struct.pack('<I', 80000) + b'\x80' * 80000).decode()


def a_game(start, port, url, work, bundle, old):
    print_('A game in a chat')
    seed(work + '/game', 'A game', page(f'''<h1 id="h">A game</h1><button id="full" style="position:absolute;left:10px;top:90px;width:100px;height:40px">full</button><script>{SAY}
      addEventListener('keydown', (e) => {{ say('key ' + e.key); if (parent === window) h.textContent += ' ' + e.key; }});
      full.onclick = () => document.documentElement.requestFullscreen().catch((e) => say('no ' + e.message));
      document.onfullscreenchange = () => say('full ' + !!document.fullscreenElement);
      const s = new Audio('data:audio/wav;base64,{SILENCE}'); s.loop = true; let c;
      const play = async (when, secs) => {{ c = c || new AudioContext(); const on = c.resume(), how = await s.play().then(() => 'plays', (e) => e.name); await Promise.race([on, new Promise((r) => setTimeout(r, secs * 1000))]); say(when + ': ' + c.state + ', ' + how); }};
      setTimeout(() => play('by itself', 0.5), 700); addEventListener('click', () => play('after a click', 5), {{ once: true }});
      addEventListener('message', (e) => {{ if (e.data === 'tea') alert('Tea is ready'); }});
      setInterval(() => say('music ' + (s.paused ? 'stands' : 'plays')), 300);</script>'''))
    a = start('game', port)
    a.ready(); a.ask('seen on'); a.ask('front'); a.js(LISTEN)
    r = shows(a)
    a.js("document.querySelector('#messages [data-code-act=reload]').click(); return 1")
    got = hear(a, 'by itself', 10)
    check('its sound waits for a click', 'by itself: suspended, NotAllowedError' in got and 'music plays' not in got, got)
    a.ask(f'click {r[0] + r[2] / 2} {r[1] + r[3] / 2}')
    time.sleep(2)  # (a page's sound doesn't start while the test keeps asking Chimera's page things)
    got = hear(a, 'after a click')
    check('and comes with one', 'after a click: running, plays' in got, got)
    a.ask('alerts')

    def keys():
        said(a); a.ask('alerts')
        for code, k in ((13, 'w'), (0, 'a'), (1, 's'), (2, 'd')): a.ask(f'key {code} {k}'); time.sleep(.08)
        got = [x for x in hear(a, 'key d', 2) if x.startswith('key')]
        time.sleep(.3)
        return got, a.ask('alerts').get('alerts')
    heard = (['key w', 'key a', 'key s', 'key d'], 0)
    got = keys()
    check("its keys reach it, without the Mac's alert sound", got == heard, got)
    a.ask(f'click {r[0] + 60} {r[1] + 110}'); time.sleep(2.5)  # (nor does a page fill the screen while it's asked things)
    up = said(a), a.ask('parts')
    got = keys()
    a.ask('key 53 ESC')
    check('and so when it fills the screen, till Esc', 'full true' in up[0] and up[1].get('parts') == 1 and got == heard and 'full false' in hear(a, 'full false'), (up, got))
    a.ask('front')
    a.js("document.querySelector('#messages .preview-bar a').click(); return 1")
    wait('its window', lambda: any(w['holds'].startswith('A page | A game') for w in a.ask('seconds').get('windows', [])))
    a.ask('front second')
    n = keys()[1]
    w = a.ask('seconds')['windows']
    check('and in a window of its own', n == 0 and w[0]['holds'].startswith('A page | A game w a s d'), (n, w))
    a.ask('front')
    a.js("document.querySelector('.chat-row .more').click(); return 1"); a.ask('front')
    up = wait('the menu', lambda: a.js("return !!document.querySelector('#menu')"))
    a.ask('key 53 ESC')
    gone = wait('it closed', lambda: a.js("return !document.querySelector('#menu')"))
    time.sleep(.3)
    n = a.ask('alerts')
    check("nor does Esc that closes a menu of Chimera's", up and gone and n.get('alerts') == 0, (up, gone, n))

    print_('The window put away')
    check('music plays', 'music plays' in hear(a, 'music plays'))
    a.ask('close'); time.sleep(.6); said(a); time.sleep(1.2)
    got = said(a)
    check('it stops with the window', 'music stands' in got and 'music plays' not in got, got)
    check("Chimera's program knows that the window is away", get(port, '/api/work').get('hidden') is True)
    a.ask('reopen'); time.sleep(.6); said(a)
    check('and goes on with it', 'music plays' in hear(a, 'music plays'))
    a.ask('close'); time.sleep(.5)
    a.js("document.querySelector('#messages iframe').contentWindow.postMessage('tea', '*'); return 1")
    d = a.dialog()
    a.ask('press OK')
    check('a question of a page brings the window back', 'Tea is ready' in d['words'] and a.ask('windows')['shown'], d)
    check('and the program knows', wait('it told', lambda: not get(port, '/api/work').get('hidden')) is True, get(port, '/api/work'))


def links_and_files(start, port, url, work, bundle, old):
    print_('Links, windows and files of a page in a chat')
    save = "const a = document.createElement('a'); a.href = URL.createObjectURL(new Blob([n])); a.download = n + '.txt';"
    acts = {
        'mail': "const a = document.createElement('a'); a.href = 'mailto:someone@example.com'; document.body.append(a); a.click()",
        'call': "const a = document.createElement('a'); a.href = 'tel:+15550100'; document.body.append(a); a.click()",
        'script': "setTimeout(() => { location.href = 'mailto:nobody@example.com'; }, 2000)",
        'button': "location.href = 'mailto:button@example.com'",
        'form': "const f = document.createElement('form'); f.action = 'mailto:form@example.com'; document.body.append(f); f.submit()",
        'made': "window.open(URL.createObjectURL(new Blob(['<title>An invoice</title><h1>12 pears</h1>'], { type: 'text/html' })))",
        'many': "for (let i = 0; i < 12; i++) window.open('https://example.com/' + i)",
        'three': "for (const n of ['one', 'two', 'three']) { %s document.body.append(a); a.click(); a.remove(); URL.revokeObjectURL(a.href); }" % save,
        'more': "for (const n of ['four', 'five', 'six']) { %s a.click(); URL.revokeObjectURL(a.href); }" % save,
        'last': "const n = 'seven'; %s a.dispatchEvent(new MouseEvent('click'))" % save,
    }
    place = {k: (10 + (i % 4) * 110, 20 + (i // 4) * 60) for i, k in enumerate(acts)}
    buttons = ''.join(f'<button id="b_{k}" style="position:absolute;left:{x}px;top:{y}px;width:100px;height:40px">{k}</button>' for k, (x, y) in place.items())
    seed(work + '/links', 'Links', page(buttons + f"<script>{SAY} {' '.join(f'b_{k}.onclick = () => {{ {v}; say({json.dumps(k)}); }};' for k, v in acts.items())}</script>"))
    a = start('links', port)
    a.ready(); a.ask('seen on'); a.ask('front'); a.js(LISTEN)
    r, files = shows(a), a.home + '/Downloads'

    def press(k):
        a.outside.clear()
        a.ask(f'click {r[0] + place[k][0] + 50} {r[1] + place[k][1] + 20}')
        if not any(x == k for x in hear(a, k)): print_(f'  ...{k} was never pressed')
    press('mail')
    check('a contact link opens the mail program', wait('it', lambda: a.outside == ['mailto:someone@example.com']) is True, a.outside)
    press('call')
    check('and one to call someone the phone', wait('it', lambda: a.outside == ['tel:+15550100']) is True, a.outside)
    press('button')
    ok = wait('it', lambda: a.outside == ['mailto:button@example.com'])
    press('form')
    check('and so do a button and a form', ok is True and wait('it', lambda: len(a.outside) == 1 and a.outside[0].startswith('mailto:form@example.com')) is True, a.outside)
    press('script'); time.sleep(3)
    check("a page can't do that by itself", a.outside == [], a.outside)
    press('made')
    w = wait('the window', lambda: (lambda w: w if w and w[0]['holds'].startswith('An invoice') else None)(a.ask('seconds').get('windows')))
    check('a page it made itself opens in a window, with something in it', w and w[0]['holds'] == 'An invoice | 12 pears', a.ask('seconds'))
    time.sleep(1); press('many'); time.sleep(1)
    check('one click opens one window', a.outside == ['https://example.com/0'], a.outside)
    for k, names in (('three', ['one', 'three', 'two']), ('more', ['five', 'four', 'six']), ('last', ['seven'])):
        press(k)
        got = wait('its files', lambda: sorted(os.listdir(files)) == [n + '.txt' for n in names], 6)
        check(f"{len(names)} file{'s' if len(names) > 1 else ''} with one click all arrive", got and {open(f'{files}/{x}').read() for x in os.listdir(files)} == set(names), os.listdir(files))
        for x in os.listdir(files): os.remove(f'{files}/{x}')

    print_("A file that's gone, and the right-click menu")
    a.js("const l = document.createElement('a'); l.href = '/api/files/000000000001/nothere'; l.download = 'robot.glb'; document.body.append(l); l.click(); l.remove(); return 1")
    n = wait('the word', lambda: (lambda n: n if n.get('words') and 'robot' in n['words'][0] else None)(a.ask('note'))) or {}
    check("a file that's gone isn't saved", n.get('words') == ["robot.glb couldn't be saved: it isn't there any more"] and os.listdir(files) == [], (n, os.listdir(files)))
    a.js("""const x = document.createElement('div'); x.id = 'mine'; x.style.cssText = 'position:fixed;left:40px;top:120px;z-index:99999;background:#333;padding:20px';
        x.innerHTML = '<img id="pic" src="/icons/px-cable-out.png" width="100" height="60"><br><a id="file" href="/icons/px-defrag.png">a file</a><br><a id="web" href="https://example.com/x">another site</a><p id="none">&nbsp;</p>'; document.body.append(x); return 1""")
    a.outside.clear()

    def choose(where, what):
        a.ask('rclick ' + str(a.js(f"const q = document.querySelector('{where}').getBoundingClientRect(); return (q.left + q.width / 2) + ' ' + (q.top + q.height / 2)")))
        items = wait('the menu', lambda: a.ask('rmenu')['items'], 6)
        return a.ask('rpress ' + what).get('pressed') or print_(f'  ...no {what} in {items}')
    for where, what, name in (('#pic', 'Download Image', 'px-cable-out.png'), ('#file', 'Download Linked File', 'px-defrag.png')):
        choose(where, what)
        check(what, wait('the file', lambda: os.listdir(files) == [name] and open(f'{files}/{name}', 'rb').read(4) == b'\x89PNG') is True and wait('the word', lambda: a.ask('note').get('words') == ['Saved ' + name]) is True, (os.listdir(files), a.ask('note')))
        for x in os.listdir(files): os.remove(f'{files}/{x}')
    class No(http.server.BaseHTTPRequestHandler):  # a website that wants a sign-in first
        def log_message(self, *x): pass
        def do_GET(self): self.send_response(403); self.send_header('Content-Length', '0'); self.end_headers()
    site = http.server.ThreadingHTTPServer(('127.0.0.1', 0), No)
    threading.Thread(target=site.serve_forever, daemon=True).start()
    try:
        a.js(f"document.querySelector('#file').href = 'http://127.0.0.1:{site.server_port}/manual.pdf'; return 1")
        choose('#file', 'Download Linked File')
        check('a website that refuses a file is named', wait('the word', lambda: a.ask('note').get('words') == ["manual.pdf couldn't be saved: 127.0.0.1 answered with error 403"]) is True and os.listdir(files) == [], a.ask('note'))
        a.js("document.querySelector('#file').href = '/icons/px-defrag.png'; return 1")
    finally:
        site.shutdown(); site.server_close()
    choose('#web', 'Open Link')
    check('Open Link on another site opens it outside', wait('it', lambda: a.outside == ['https://example.com/x']) is True, a.outside)
    n = len(a.ask('seconds')['windows'])
    choose('#file', 'Open Link')
    w = wait('the window', lambda: (lambda w: w if len(w) == n + 1 else None)(a.ask('seconds')['windows'])) or []
    a.js("codeDrafts.set('a test', 'mine'); window.before = 1; return 1")
    a.ask('front')
    choose('#none', 'Reload')
    d = a.dialog()
    a.ask('press Cancel')
    check('its Reload asks first when code would be lost', d['words'][:1] == ['Reload the page?'] and a.js('return window.before') == 1, d)
    a.js("codeDrafts.clear(); return 1")
    check("on one of Chimera's own, it opens beside Chimera's page", len(w) == n + 1 and any(x['url'].endswith('/px-defrag.png') for x in w) and a.js("return !!document.querySelector('#mine')") is True, w)


def one_that_saves_by_itself(start, port, url, work, bundle, old):
    print_('A page in a chat that saves a file again and again')
    seed(work + '/saves-on', 'Autosave', page(f"""<h1>Autosave</h1><script>{SAY} let n = 0;
      setInterval(() => {{ const l = document.createElement('a'); l.href = URL.createObjectURL(new Blob(['save ' + n++])); l.download = 'save.txt'; l.click(); }}, 200);</script>"""))
    a = start('saves-on', port)
    a.ready(); a.ask('seen on'); a.ask('front'); a.js(LISTEN)
    r, files = shows(a), a.home + '/Downloads'
    time.sleep(2.5)
    n = len(os.listdir(files))
    a.ask(f'click {r[0] + 60} {r[1] + 30}'); time.sleep(2)
    check("it can't fill the Downloads folder by itself, and goes on once someone clicks in it", n == 3 and len(os.listdir(files)) > 6, (n, len(os.listdir(files))))


def windows_after_an_update(start, port, url, work, bundle, old):
    print_("Windows beside Chimera's, after an update")
    data, tok, now = work + '/again', 'a1' * 16, time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
    seed(data, 'Quinces', 'No page here.')
    json.dump({'at': now, 'why': 'update', 'behind': True}, open(data + '/resume.json', 'w'))
    were = [{'at': '/icon-192.png', 'x': 140, 'y': 160, 'w': 640, 'h': 480, 'zoom': 1.25}, {'at': f'/preview/{tok}/#top', 'x': 200, 'y': 220, 'w': 700, 'h': 500, 'zoom': 1}]
    json.dump({'windows': [*were, {'at': 'https://example.com/'}, {'at': '//example.com/'}],
               'previews': {tok: {'html': '<!doctype html><title>Quinces</title><h1>Nine quinces</h1>', 'at': now}}}, open(data + '/windows-beside.json', 'w'))
    a = start('again', port)
    a.ready()
    there = lambda: a.ask('seconds').get('windows', [])
    w = wait('both', lambda: (lambda w: w if len(w) == 2 and any(x['holds'] == 'Quinces | Nine quinces' for x in w) else None)(there())) or there()
    check('those that were open are open again', sorted(x['url'] for x in w) == [f'http://127.0.0.1:{port}/icon-192.png', f'http://127.0.0.1:{port}/preview/{tok}/#top'], w)
    said = wait('what it says', lambda: (lambda s: s if len(s.get('beside') or []) == 2 else None)(a.ask('updating'))) or a.ask('updating')
    kept = [{k: v for k, v in x.items() if k != 'dock'} for x in said.get('beside') or []]
    check('each in its place and at its zoom, for the next update too, which waits for neither', said.get('lost') == '' and kept == were, said)
    a.js("const l = document.createElement('a'); l.href = URL.createObjectURL(new Blob(['<title>Loose</title>One loose pear'], { type: 'text/html' })); l.target = '_blank'; document.body.append(l); l.click(); l.remove(); return 1")
    wait('a third', lambda: any('One loose pear' in x['holds'] for x in there()))
    said = a.ask('updating')
    check('one that only a page knows would be gone, so an update waits for it', said.get('lost') == "a second window that's open" and len(said.get('beside') or []) == 2, said)
    a.quit()
    a = start('again', port)
    a.ready(); time.sleep(1)
    check("that's done once", there() == [] and not os.path.exists(data + '/windows-beside.json'), there())
    a.quit()


PARTS = [one_that_never_ends, one_that_keeps_asking, one_that_hangs_out_of_sight, links_and_files, a_game, one_that_ends_its_process, windows_beside_it, windows_after_an_update, on_the_whole_screen, one_that_hangs_unseen,
         one_with_a_page_in_it, one_that_saves_by_itself]
