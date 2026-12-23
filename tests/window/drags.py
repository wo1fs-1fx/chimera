"""Files let go on Chimera's own window, what's pasted into its message box, and chats dragged onto a group, as the Mac hands
them over but without the person's mouse or clipboard (TestDrop.swift). Parts of window_test.py, which runs them."""
import json, os, struct, time, zlib
from pages import seed
from window_test import check, get, print_, wait


def picture(path, wide, tall):
    part = lambda kind, d: struct.pack('>I', len(d)) + kind + d + struct.pack('>I', zlib.crc32(kind + d))
    open(path, 'wb').write(b'\x89PNG\r\n\x1a\n' + part(b'IHDR', struct.pack('>IIBBBBB', wide, tall, 8, 2, 0, 0, 0))
                           + part(b'IDAT', zlib.compress((b'\0' + b'\x40\x80\xc0' * wide) * tall)) + part(b'IEND', b''))


def at(a, what):
    """Where something is on the page: a place in it that isn't its edge."""
    return a.js(f"const r = ({what}).getBoundingClientRect(); return [Math.round(r.x + Math.min(60, r.width / 2)), Math.round(r.y + r.height / 2)]")


def files_and_clippings(start, port, url, work, bundle, old):
    print_('Files let go on the window, and what is pasted')
    home = work + '/drops-home'
    os.makedirs(home + '/Fruit/leaves')
    for i, name in enumerate(('one.png', 'two words.png', 'Fruit/pear.png', 'Fruit/leaves/fig.png', 'Fruit/.hidden.png')): picture(f'{home}/{name}', 120 + 10 * i, 90)
    seed(work + '/drops', 'Pears', 'Twelve pears.')
    a = start('drops', port, ollama=url)
    a.ready(); a.ask('size 1300 900'); a.ask('seen on'); a.ask('front')
    wait('the model', lambda: get(port, '/api/state')['ollama']['models'])
    here = a.js('return location.href')

    def then():
        """What the message box holds after it, and the box empty again."""
        time.sleep(.7)
        return a.js("const got = [chat.files.map((f) => f.path).sort(), $('#prompt').value]; clearFiles(); $('#prompt').value = ''; $('#prompt').focus(); return got")

    def drop(what, *files):
        a.ask('drop %d %d %s' % (*at(a, what), '\t'.join(f'{home}/{f}' for f in files)))
        return then()

    def paste(kind, what):
        a.ask(f'copied {kind} {what}'); a.ask('menu Edit > Paste')
        return then()
    then()
    box = "$('#prompt')"
    got = drop(box, 'one.png')
    check('a picture let go on the message box is attached', got == [['one.png'], ''], got)
    got = drop(box, 'one.png', 'two words.png')
    check('so are two at once', got == [['one.png', 'two words.png'], ''], got)
    got = drop(box, 'Fruit')
    check('and a folder, but not what it hides', got == [['Fruit/leaves/fig.png', 'Fruit/pear.png'], ''], got)
    a.js("const x = new Image(150, 80); x.id = 'made'; x.src = '/icons/px-cable-out.png'; $('#messages').append(x); return x.decode().then(() => 1)")
    a.ask('drag %d %d %d %d' % (*at(a, "$('#made')"), *at(a, box)), 12)
    got = then()
    check("one of the chat's own, dragged there, is too", len(got[0]) == 1 and got[1] == '', got)
    drop("$('.bar')", 'one.png'); drop("$('#messages')", 'one.png')
    check('let go anywhere else, the page stays', a.js('return location.href') == here and a.js('return S && S.version ? 1 : 0') == 1, a.js('return location.href'))
    got = paste('picture', home + '/one.png')
    check('a picture pasted is attached', len(got[0]) == 1 and got[1] == '', got)
    got = paste('files', f'{home}/one.png\t{home}/two words.png')
    check('two files copied in the Finder are both', len(got[0]) == 2 and got[1] == '', got)
    got = paste('text', 'some words')
    check('words are words', got == [[], 'some words'], got)
    got = paste('cells', home + '/one.png')
    check("a spreadsheet's cells too, though a picture of them comes along", got[0] == [] and got[1].split() == ['Boom', 'Deck', '45', '19'], got)


def chats_onto_a_group(start, port, url, work, bundle, old):
    print_('Chats dragged onto a group')
    data = work + '/groups'
    seed(data, 'Pears', 'Twelve pears.')
    one = json.load(open(data + '/sessions/000000000001.json'))
    for i, title in enumerate(('Plums', 'Nails'), 2):
        json.dump({**one, 'id': f'{i:012}', 'title': title}, open(f'{data}/sessions/{i:012}.json', 'w'))
    json.dump([{'id': 'g1', 'name': 'Fruit', 'created': one['created']}], open(data + '/sessions/groups.json', 'w'))
    a = start('groups', port)
    a.ready(); a.ask('size 1300 900'); a.ask('seen on'); a.ask('front')
    row = lambda title: f"[...document.querySelectorAll('.chat-row')].find((r) => r.textContent.includes('{title}'))"
    wait('the list', lambda: a.js(f"return !!{row('Nails')}"))
    held = lambda: sorted(s['title'] for s in get(port, '/api/sessions') if s.get('group') == 'g1')

    def drag(title, to):
        a.ask('drag %d %d %d %d' % (*at(a, row(title)), *at(a, to)), 12); time.sleep(.6)
        return held(), a.js("return document.querySelectorAll('.drop-on, .dragging').length")
    fruit = "$('[data-drop=g1]')"
    check('a chat goes into it', drag('Plums', fruit) == (['Plums'], 0), held())
    check('and another', drag('Pears', fruit) == (['Pears', 'Plums'], 0), held())
    check('one comes out among the others', drag('Plums', row('Nails')) == (['Pears'], 0), held())
    check('let go on the message box, it stays where it was', drag('Nails', "$('#prompt')") == (['Pears'], 0) and a.js("return $('#prompt').value") == '', (held(), a.js("return $('#prompt').value")))


PARTS = [files_and_clippings, chats_onto_a_group]
