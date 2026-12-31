#!/usr/bin/env python3
"""Two builds of Chimera side by side: the same chats, and what each sends to the models.

    python3 tests/compare/side_by_side.py <older build> <newer build> [--show <words>] [--keep]

The older build writes a few chats first, of every kind. Then each build gets a copy of that data folder and
goes on with them, and starts new ones, with a stand-in Ollama and stand-in engines that write down every
request. A chat that was begun before must send the newer build's models exactly what the older one sends:
byte for byte, but for ids, folders, ports and the time. What the page and the API give back may gain fields,
never lose one. About a minute; its own data folders, HOME, ports and stand-ins, nothing on the network or the
web, no Chrome. --show prints the differences of the steps whose name has those words whole."""
import base64, difflib, glob, http.client, json, os, re, shutil, signal, socket, struct, subprocess, sys, tempfile, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
ENGINE = os.path.join(HERE, '..', 'plugin-network', 'fake_engine.py')
PICTURE = os.path.join(HERE, '..', 'plugin-network', 'machine.png')
args = sys.argv[1:]
KEEP = '--keep' in args
SHOW = args[args.index('--show') + 1].lower() if '--show' in args else ''
OLD, NEW = (os.path.abspath(p) for p in args[:2])
SETS = range(1, 13)  # the tool sets chats have been started with

PLAN = {'title': 'Tea guide', 'kind': 'writing', 'summary': 'A short guide in two parts.',
        'steps': [{'id': 's1', 'title': 'Green tea', 'kind': 'writing', 'instructions': 'Write about green tea.', 'depends_on': []},
                  {'id': 's2', 'title': 'Black tea', 'kind': 'writing', 'instructions': 'Write about black tea.', 'depends_on': []}]}
PAGE = '<!doctype html>\n<html><head><title>Tea</title></head>\n<body><h1>Tea</h1><script>document.title = "Tea!"</script></body></html>'
SUMMARY = '\n\n'.join(f'## {h}\nThe person asked for a guide to tea and got one, in two parts, with a table.' for h in
                      ('Goal', 'Constraints and preferences', 'Completed actions', 'Active state', 'Key decisions', 'Relevant files', 'Critical context'))


def ports(n):
    socks = [socket.socket() for _ in range(n)]
    for s in socks: s.bind(('127.0.0.1', 0))
    out = [s.getsockname()[1] for s in socks]
    for s in socks: s.close()
    return out


def fill(schema):
    """The smallest answer a JSON schema takes."""
    if not isinstance(schema, dict): return {}
    if schema.get('enum'): return schema['enum'][0]
    t = schema.get('type')
    if isinstance(t, list): t = t[0]
    if t == 'object': return {k: fill(v) for k, v in (schema.get('properties') or {}).items() if k in (schema.get('required') or [])}
    return {'array': [], 'string': 'x', 'integer': 1, 'number': 1, 'boolean': False}.get(t, {})


class Ollama(ThreadingHTTPServer):
    """A stand-in Ollama that writes down what it's asked. Its answers depend on the question alone."""
    MODELS = {'echo:8b': (8.0, 4.9e9, ['completion']), 'ponder:9b': (9.0, 5.5e9, ['completion', 'vision', 'tools', 'thinking']),
              'qwen3:4b-instruct': (4.0, 2.5e9, ['completion', 'tools']), 'qwen3-embedding:0.6b': (0.6, 6.4e8, ['embedding'])}

    def __init__(self, port, models=None):
        self.asked, self.lock, self.models = [], threading.Lock(), models or list(self.MODELS)
        super().__init__(('127.0.0.1', port), OllamaAnswers)
        threading.Thread(target=self.serve_forever, daemon=True).start()

    def handle_error(self, *a): pass


class OllamaAnswers(BaseHTTPRequestHandler):
    def log_message(self, *a): pass

    def send(self, v, code=200):
        b = json.dumps(v).encode()
        self.send_response(code); self.send_header('Content-Type', 'application/json'); self.send_header('Content-Length', str(len(b)))
        self.end_headers(); self.wfile.write(b)

    def entry(self, name):
        b, size, _ = Ollama.MODELS[name]
        return {'name': name, 'model': name, 'size': int(size), 'digest': f'd{len(name):02d}' * 8, 'details': {'family': 'llama', 'parameter_size': f'{b}B', 'quantization_level': 'Q4_K_M'}}

    def do_GET(self):
        self.send({'/api/version': {'version': '0.40.21'}, '/api/tags': {'models': [self.entry(n) for n in self.server.models]},
                   '/api/ps': {'models': [dict(self.entry('qwen3:4b-instruct'), size_vram=2500000000, context_length=8192)]}}.get(self.path, {}), 200)

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get('Content-Length') or 0)) or b'{}')
        if self.path == '/api/show':
            name = body.get('model') or body.get('name')
            v = {'capabilities': Ollama.MODELS.get(name, (0, 0, ['completion']))[2], 'model_info': {'general.architecture': 'llama', 'llama.context_length': 131072, 'llama.block_count': 32,
                 'llama.attention.head_count': 32, 'llama.attention.head_count_kv': 8, 'llama.embedding_length': 4096}}
            if name == 'ponder:9b': v['thinking'] = {'values': [False, 'low', 'medium', 'high'], 'default': 'medium'}
            return self.send(v)
        with self.server.lock: self.server.asked.append((self.path, body))
        if self.path == '/api/embed':
            given = body.get('input') if isinstance(body.get('input'), list) else [body.get('input') or '']
            return self.send({'embeddings': [[(sum(map(ord, t)) * (i + 3) % 97) / 97 for i in range(16)] for t in given], 'prompt_eval_count': 9})
        if self.path != '/api/chat': return self.send({'status': 'success'})
        words, system = body['messages'][-1].get('content') or '', body['messages'][0].get('content') or ''
        if 'format' in body:
            text = json.dumps(PLAN if body['format'] == 'json' and 'depends_on' in system else {'done': True, 'score': 90, 'critique': ''} if body['format'] == 'json' else fill(body['format']))
        elif 'Critical context' in system or 'Critical context' in words: text = SUMMARY
        elif 'a page' in words[:200]: text = f'Here it is:\n\n```html\n{PAGE}\n```\n'
        else: text = 'You said: ' + words[:60].replace('\n', ' ') + '\n\n| Tea | Minutes |\n|---|---:|\n| Green | 3 |\n'
        end = {'message': {'role': 'assistant', 'content': ''}, 'done': True, 'done_reason': 'stop', 'eval_count': 20, 'prompt_eval_count': 50, 'eval_duration': 10 ** 8, 'prompt_eval_duration': 5 * 10 ** 7, 'total_duration': 2 * 10 ** 8, 'load_duration': 10 ** 6}
        if body.get('stream') is False: return self.send(dict(end, message={'role': 'assistant', 'content': text}))
        self.send_response(200); self.send_header('Content-Type', 'application/x-ndjson'); self.end_headers()
        said = []
        if body['model'] == 'ponder:9b' and body.get('think') is not False: said.append({'role': 'assistant', 'content': '', 'thinking': 'Let me think. '})
        said += [{'role': 'assistant', 'content': text[i:i + 40]} for i in range(0, len(text), 40)]
        try:
            for m in said:
                self.wfile.write(json.dumps({'message': m, 'done': False}).encode() + b'\n')
                if 'slowly' in words: self.wfile.flush(); time.sleep(.25)
            self.wfile.write(json.dumps(end).encode() + b'\n')
        except OSError: pass


# Chimera's own skills that the older program doesn't have. A chat that began before one of them hears of it once, which is
# meant; the newer side has them taken out by its person, so that what's left has to be the same.
NEW_SKILLS = ('atmosphere', 'pixel-art', 'fx', 'parallax')  # 1.3.7, 1.3.8, 1.3.9, after 1.5.4


class Side:
    """One build with a data folder and stand-ins of its own."""

    def __init__(self, name, binary, work, data=None):
        self.name, self.binary, self.work = name, binary, os.path.join(work, name)
        self.home, self.data = self.work + '/home', self.work + '/data'
        os.makedirs(self.home + '/Documents')
        self.ports = ports(5)
        self.ui, self.hub, op, self.e1, self.e2 = self.ports
        if data:
            shutil.copytree(data.data, self.data, ignore=shutil.ignore_patterns('*.log', 'instance*', '*.sock', '*.lock'))
            shutil.copytree(data.home + '/Documents', self.home + '/Documents', dirs_exist_ok=True)
            for p in glob.glob(self.data + '/**/*.json*', recursive=True):  # the folders its chats and collections name
                b = open(p, 'rb').read()
                c = b.replace(data.work.encode(), self.work.encode())
                if c != b: open(p, 'wb').write(c)
        else: os.makedirs(self.data)
        self.files()
        self.ollama = Ollama(op)
        self.seen = {}
        self.p = None

    def without(self, skills):
        p = self.data + '/skills.json'
        d = json.load(open(p))
        d['removed'] = sorted({*(d.get('removed') or []), *skills})
        json.dump(d, open(p, 'w'))
        return self

    def files(self):
        with open(self.work + '/mmproj.gguf', 'wb') as f:  # a vision projector by its header
            f.write(b'GGUF' + struct.pack('<IQQ', 3, 0, 1))
            for s in ('general.type',): f.write(struct.pack('<Q', len(s)) + s.encode())
            f.write(struct.pack('<I', 8) + struct.pack('<Q', 6) + b'mmproj')
        run = lambda port, log: [sys.executable, ENGINE, '--port', '{port}', '--log', log, '--start-delay', '0.1', '--context', '{context}']
        self.logs = [self.work + '/engine1.jsonl', self.work + '/engine2.jsonl']
        both = {'context': 65536, 'max_tokens': 16384, 'thinking': ['off', 'low', 'high'], 'default_thinking': 'off'}
        json.dump([dict(both, id='plain-1', name='Plain One', command=run(self.e1, self.logs[0]), port=self.e1),
                   dict(both, id='seeing-1', name='Seeing One', command=run(self.e2, self.logs[1]), port=self.e2, vision=self.work + '/mmproj.gguf')], open(self.data + '/engines.json', 'w'))
        json.dump({'os': 'macOS', 'os_version': '26.2', 'arch': 'arm64', 'chip': 'Apple M3 Ultra', 'ram_gb': 96, 'cores': 28, 'gpus': [{'name': 'Apple M3 Ultra', 'vram_gb': 96, 'shared': True}]},
                  open(self.work + '/sysinfo.json', 'w'))

    def start(self):
        env = {k: v for k, v in os.environ.items() if not k.startswith('CHIMERA')}
        env.update(HOME=self.home, CHIMERA_NO_AUTOPOOL='1', CHIMERA_NO_DAEMON='1', CHIMERA_NO_BUILTIN_OLLAMA='1', CHIMERA_SYSINFO=self.work + '/sysinfo.json', CHIMERA_CHROME='/nonexistent',
                   CHIMERA_WEB_SEARCH_URL='http://127.0.0.1:9/', CHIMERA_WIKI_URL='http://127.0.0.1:9', CHIMERA_COMMONS_URL='http://127.0.0.1:9', CHIMERA_LLAMA_CPP='/nonexistent', CHIMERA3D_HOME='/nonexistent')
        self.log = open(self.work + '/out.log', 'a')
        self.p = subprocess.Popen([self.binary, '--data-dir', self.data, '--ui-port', str(self.ui), '--hub-port', str(self.hub), '--no-open', '--ollama', f'http://127.0.0.1:{self.ollama.server_port}'],
                                  stdout=self.log, stderr=subprocess.STDOUT, env=env, start_new_session=True)
        end = time.time() + 30
        while time.time() < end:
            try:
                s = self.get('/api/state')
                if len(s['ollama'].get('models') or []) == 4 and all(m.get('fits') and m.get('caps') for m in s['ollama']['models']): return self  # it knows this computer and each model
            except (OSError, ValueError, KeyError, TypeError): pass
            time.sleep(.1)
        raise SystemExit(f'{self.name} did not start: ' + open(self.work + '/out.log').read()[-600:])

    def warm(self):
        """Goes on once it asks its small model about a message, which it doesn't in its first seconds."""
        for i in range(20):
            self.chat('hello', model='echo:8b', here=True)
            if len(self.requests()) > 1: return
            time.sleep(.5)
        raise SystemExit(f'{self.name} never asked its small model')

    def stop(self):
        if not self.p or self.p.poll() is not None: return
        try: self.call('POST', '/api/quit')
        except OSError: pass
        try: self.p.wait(15)
        except subprocess.TimeoutExpired: os.killpg(self.p.pid, signal.SIGKILL)

    def call(self, method, path, body=None, raw=None):
        c = http.client.HTTPConnection('127.0.0.1', self.ui, timeout=60)
        c.request(method, path, raw if raw is not None else None if body is None else json.dumps(body).encode(), {'X-Chimera': '1', 'Content-Type': 'application/json'})
        r = c.getresponse(); b = r.read()
        try: v = json.loads(b or b'null')
        except ValueError: v = b.decode(errors='replace')
        return r.status, v

    def get(self, path): return self.call('GET', path)[1]

    def post(self, path, body=None):
        code, v = self.call('POST', path, body if body is not None else {})
        if code != 200: raise RuntimeError(f'{path}: {code} {v}')
        return v

    def say(self, path, body, stop=None):
        """Sends a message and follows its reply. The kinds of events that came, and the chat's id."""
        c = http.client.HTTPConnection('127.0.0.1', self.ui, timeout=90)
        c.request('POST', path, json.dumps(body).encode(), {'X-Chimera': '1', 'Content-Type': 'application/json'})
        r = c.getresponse()
        if r.status != 200: raise RuntimeError(f'{path}: {r.status} {r.read().decode()[:300]}')
        kinds, chat, n = [], body.get('session_id') or '', 0
        while True:
            line = r.readline().decode()
            if not line: break
            if not line.startswith('data: '): continue
            ev = json.loads(line[6:])
            chat = chat or ev.get('session_id') or ev.get('session') or ''
            # Not counted: a reply's room, which may come before anybody listens, and the line on a model that thinks, new in 1.6.2 (Answer now).
            if ev['type'] != 'room' and not (ev['type'] == 'status' and ev.get('can_answer')) and (not kinds or kinds[-1] != ev['type']): kinds.append(ev['type'])
            if stop and ev['type'] in ('delta', 'token', 'text', 'content') or stop and ev.get('content'):
                n += 1
                if n == 3: self.post(f"/api/chat/{ev.get('gen_id') or gen}/cancel")
            gen = ev.get('gen_id') or (gen if n or 'gen' in locals() else '')
            if ev['type'] in ('done', 'error', 'cancelled'): break
        c.close()
        for i in range(len(kinds) - 1):  # a note and who got it come from two places, in either order
            if kinds[i:i + 2] == ['note', 'assigned']: kinds[i:i + 2] = ['assigned', 'note']
        time.sleep(.25)  # the reply is saved just after its last event
        return kinds, chat

    def chat(self, message, **more): return self.say('/api/chat', {'message': message, **more})

    def upload(self, path):
        return {'upload': self.call('POST', '/api/uploads?name=' + os.path.basename(path), raw=open(path, 'rb').read())[1]['id'], 'path': os.path.basename(path)}

    def newest(self): return max(self.get('/api/sessions'), key=lambda s: s['updated'])['id']

    def requests(self):
        """What the models were sent since this was last asked."""
        with self.ollama.lock: got, self.ollama.asked = self.ollama.asked, []
        for p in self.logs:
            try: lines = open(p).read().splitlines()
            except OSError: continue
            got += [('engine', json.loads(l)) for l in lines[self.seen.get(p, 0):]]
            self.seen[p] = len(lines)
        return got

    def plain(self, v):
        """The same for both: no ids, folders, ports or times."""
        s = json.dumps(v, sort_keys=True, ensure_ascii=False) if not isinstance(v, str) else v
        s = s.replace(self.work, '<work>').replace('/private<work>', '<work>')
        for p in self.ports: s = s.replace(str(p), '<port>')
        note = re.search(r"This chat shows your reply as Markdown.*?the note with their message gives\.", s)
        if note:  # reworded on Dec 23, 2026: out of both, with the room it takes from the reply
            s = s.replace(note[0], '<the note on pages>')
            s = re.sub(r'("num_predict": )(\d+)', lambda m: m[1] + str(int(m[2]) + len(note[0]) // 4), s)
        more = re.search(r"(\\n\\n)?Your reply can hold a small diagram, too: .*? A group is a box with other boxes in its braces\.", s)
        if more:  # new in 1.3.9: a chat begun since hears that it can draw diagrams
            s = s.replace(more[0], '')
            room = len(more[0].replace('\\n', '\n').replace('\\"', '"')) // 4
            s = re.sub(r'("num_predict": )(\d+)', lambda m: m[1] + str(int(m[2]) + room), s)
        s = re.sub(r"it's [A-Z][a-z]+, [A-Z][a-z]+ \d+, \d+, \d+:\d+ [AP]M \w+", "it's <time>", s)
        s = re.sub(r'\d{4}-\d\d-\d\dT[\d:.]+(Z|[+-]\d\d:\d\d)', '<time>', s)
        return re.sub(r'\b[0-9a-f]{10,}\b', '<id>', s)


# ---------------------------------------------------------------- the chats the older build leaves behind

def history(s):
    docs = s.home + '/Documents/papers'
    os.makedirs(docs)
    for n, t in (('tea.md', '# Tea\n\nGreen tea steeps three minutes at 75 degrees.\n\n# Coffee\n\nCoffee takes four.\n'), ('boats.txt', 'A canoe holds two people.\n\nA ferry holds four hundred.\n')):
        open(f'{docs}/{n}', 'w').write(t)
    folder = s.home + '/Documents/work'
    os.makedirs(folder + '/src')
    open(folder + '/notes.txt', 'w').write('milk\nbread\ncall the bank at 3\n')
    open(folder + '/CLAUDE.md', 'w').write('Keep answers short in this folder.\n')
    open(folder + '/src/main.py', 'w').write('print("hello")\n')
    open(folder + '/page.html', 'w').write(PAGE)
    ids = {}
    s.post('/api/settings', {'auto_join': False, 'max_slots': 4})  # an engine with places for several may write as many; one alone is as ever
    s.post('/api/memory/entries', {'text': 'I like metric units.'})
    g = s.post('/api/chat-groups', {'name': 'Tea'}); ids['group'] = g['id']
    s.call('PATCH', f"/api/chat-groups/{g['id']}", {'notes': 'Everything here is about tea.'})
    c = s.post('/api/docs', {'name': 'Papers', 'sources': [docs]}); ids['docs'] = c['id']
    s.call('POST', f"/api/docs/{c['id']}/index", {})
    end = time.time() + 20
    while time.time() < end and not any(x.get('id') == c['id'] and (x.get('passages') or x.get('files')) and not x.get('job') for x in collections(s)): time.sleep(.2)

    def new(name, first, *rest, **more):
        _, chat = s.chat(first, **more)
        ids[name] = chat = chat or s.newest()
        for m in rest: s.chat(m, session_id=chat, **{k: v for k, v in more.items() if k not in ('folder', 'group', 'docs', 'no_web', 'no_notes', 'attachments')})
        return chat

    new('ollama', 'hello there', 'and again', model='echo:8b', here=True)
    new('grouped', 'what is tea', model='echo:8b', here=True, group=g['id'])
    new('thinks', 'think about tea', 'and more', model='ponder:9b', here=True)
    new('no thinking', 'say tea', model='ponder:9b', here=True, thinking='off')
    new('offline', 'just here', model='echo:8b', here=True, offline=True)
    new('without notes', 'plain please', model='echo:8b', here=True, no_notes=True, no_web=True)
    new('docs', 'how long does green tea steep', model='echo:8b', here=True, docs=[c['id']])
    new('picture', 'what is in this picture', model='ponder:9b', here=True, attachments=[s.upload(PICTURE)])
    new('picture as words', 'what is in this picture', model='echo:8b', here=True, attachments=[s.upload(PICTURE)])
    new('skill', '/platformer a fox in a forest', model='echo:8b', here=True)
    new('style', '/signal make a page for a bakery', model='echo:8b', here=True)
    new('page', 'write me a page about tea', model='echo:8b', here=True)
    for name in ('compacted', 'long'): new(name, 'one ' * 900, *(f'number {i} ' + 'word ' * 900 for i in range(2, 6)), model='echo:8b', here=True)
    s.post(f"/api/sessions/{ids['compacted']}/compact", {})
    new('engine', 'use read_file notes.txt', 'use list_files', model='engine:plain-1', folder=folder)
    new('engine that sees', 'use look_at pic.png', model='engine:seeing-1', folder=folder, attachments=[s.upload(PICTURE)])
    new('engine that thinks', 'use write_file made.txt some words', model='engine:plain-1', folder=folder, thinking='low')
    s.say('/api/task', {'goal': 'A guide to tea'}); ids['long task'] = s.newest()
    return ids


def collections(s):
    v = s.get('/api/docs')
    return v if isinstance(v, list) else v.get('collections') or []


def older_starts(data, ids):
    """The same engine chat as begun with each tool set there has been, and chats from before any start was kept."""
    out = {}
    src = json.load(open(f"{data}/sessions/{ids['engine']}.json"))
    seeing = json.load(open(f"{data}/sessions/{ids['engine that sees']}.json"))
    for name, chat, sets in (('engine', src, SETS), ('seeing engine', seeing, [n for n in SETS if n >= 5])):
        for n in sets:
            c = json.loads(json.dumps(chat)); c['id'] = f'5e7{n:02d}' + ('a' if chat is src else 'b') * 7; c['start']['tools'] = n
            json.dump(c, open(f"{data}/sessions/{c['id']}.json", 'w')); out[f'{name}, tool set {n}'] = c['id']
    for name in ('ollama', 'engine'):
        c = json.load(open(f'{data}/sessions/{ids[name]}.json')); c['id'] = '01d' + name[0] * 9; c['id'] = re.sub('[^0-9a-f]', 'c', c['id']); c.pop('start', None)
        json.dump(c, open(f"{data}/sessions/{c['id']}.json", 'w')); out[f'{name}, from before notes'] = c['id']
    return out


# ---------------------------------------------------------------- what both builds then do

def steps(ids, old):
    here = dict(model='echo:8b', here=True)
    go = lambda name, more: lambda s: s.chat('go on with it', session_id=ids[name], **more)
    for name in ('ollama', 'grouped', 'docs', 'skill', 'style', 'page', 'compacted', 'without notes', 'picture as words', 'long task'): yield f'go on: {name}', go(name, here)
    yield 'go on: offline', go('offline', dict(here, offline=True))
    for name in ('thinks', 'picture'): yield f'go on: {name}', go(name, dict(model='ponder:9b', here=True))
    yield 'go on: no thinking', go('no thinking', dict(model='ponder:9b', here=True, thinking='off'))
    yield 'go on: the picture for a model that is blind', go('picture', here)
    yield 'go on: engine', go('engine', dict(model='engine:plain-1'))
    yield 'go on: engine that sees', go('engine that sees', dict(model='engine:seeing-1'))
    yield 'go on: engine that thinks', go('engine that thinks', dict(model='engine:plain-1', thinking='high'))
    for name, chat in old.items():
        model = 'engine:seeing-1' if 'seeing' in name else here['model'] if 'ollama' in name else 'engine:plain-1'
        yield f'go on: {name}', lambda s, chat=chat, model=model: s.chat('use search_files bank', session_id=chat, model=model, here=not model.startswith('engine'))
    yield 'write again', lambda s: s.say('/api/chat', dict(here, session_id=ids['ollama'], regenerate=True))
    yield 'edit the first message', lambda s: s.chat('hello, but better', session_id=ids['grouped'], edit_at=0, **here)
    yield 'change the page', lambda s: s.chat('make the title bigger', session_id=ids['page'], edits=True, **here)
    yield 'another model, mid-chat', lambda s: s.chat('now you', session_id=ids['ollama'], model='ponder:9b', here=True, thinking='low')
    yield 'NEW TOOLS: an engine, mid-chat', lambda s: s.chat('now you', session_id=ids['ollama'], model='engine:plain-1')
    yield 'compact', lambda s: s.post(f"/api/sessions/{ids['long']}/compact", {}) and 'done'
    yield 'go on: just compacted', go('long', here)
    yield 'not compacted after all', lambda s: s.call('DELETE', f"/api/sessions/{ids['long']}/compact")[0] == 200 and s.chat('go on with it', session_id=ids['long'], **here)
    yield 'new: ollama', lambda s: s.chat('hello from a new chat', **here)
    yield 'new: in a group, with docs', lambda s: s.chat('how long does green tea steep', group=ids['group'], docs=[ids['docs']], **here)
    yield 'new: best available', lambda s: s.chat('hello, whoever is there')
    yield 'new: best available, offline', lambda s: s.chat('hello, whoever is here', offline=True)
    yield 'new: search asked for, none to be had', lambda s: s.chat('search the web for the price of tea', **here)
    yield 'new: a skill by name', lambda s: s.chat('/quiz-app about gardens', model='ponder:9b', here=True)
    yield 'new: a style and a skill', lambda s: s.chat('/acid /landing-page for a bakery', **here)
    yield 'new: a picture', lambda s: s.chat('what is this', model='ponder:9b', here=True, attachments=[s.upload(PICTURE)])
    yield 'new: compacts by itself', lambda s: s.chat('hello', compact_every=1, **here)
    yield 'new: a long task', lambda s: s.say('/api/task', {'goal': 'A guide to black tea'})
    yield 'new: a long task that loops', lambda s: s.say('/api/task', {'goal': 'A guide to white tea', 'loop': True})
    yield 'NEW TOOLS: engine', lambda s: s.chat('use read_file notes.txt', model='engine:plain-1', folder=s.home + '/Documents/work')
    yield 'NEW TOOLS: engine that sees', lambda s: s.chat('use list_files', model='engine:seeing-1', folder=s.home + '/Documents/work')


GETS = ['/api/state', '/api/sessions', '/api/chat-groups', '/api/memory', '/api/skills', '/api/styles', '/api/docs', '/api/shelf', '/api/library', '/api/phone', '/api/cable', '/api/edit3d', '/api/asset-tools', '/api/ping']


def shape(v, path='', out=None):
    """Where a JSON answer has what: its paths with the kind of value there."""
    out = {} if out is None else out
    if isinstance(v, dict):
        for k, x in v.items(): shape(x, f'{path}.{"<key>" if re.search(r"[0-9a-f]{10}|[:/@]", k) else k}', out)
    elif isinstance(v, list):
        for x in v[:40]: shape(x, path + '[]', out)
    elif v is not None: out.setdefault(path, set()).add(type(v).__name__.replace('int', 'number').replace('float', 'number'))
    return out


def main():
    work = tempfile.mkdtemp(prefix='chimera-sides-')
    t0, bad, sides = time.time(), [], []
    try:
        first = Side('first', OLD, work); sides.append(first)
        first.start(); ids = history(first); first.stop()
        missing = [k for k, v in ids.items() if not v]
        if missing: raise SystemExit(f'the older build left no chat for {missing}')
        old = older_starts(first.data, ids)
        print(f'the older build left {len(ids) - 2 + len(old)} chats ({time.time() - t0:.0f} s)', flush=True)
        a, b = Side('older', OLD, work, first), Side('newer', NEW, work, first).without(NEW_SKILLS)
        sides += [a, b]
        both = lambda f: run_both(f, a, b)
        both(lambda s: s.start().warm())
        n = 0
        for name, do in steps(ids, old):
            n += 1
            got = both(lambda s: attempt(do, s))
            asked = both(lambda s: s.requests())
            rooms = [[room(r) for r in q] for q in asked]
            lines = [sorted(s.plain(r) for r in q) if 'task' in name else [s.plain(r) for r in q] for s, q in zip((a, b), asked)]
            same = alike(*lines) and all(n >= o for o, n in zip(*rooms))
            if name.startswith('NEW TOOLS'):
                size = [[(len(json.dumps(r[1].get('tools') or [])), len(str(r[1]['messages'][0]['content'])), len(r[1].get('tools') or [])) for r in q if r[0] == 'engine'][:1] for q in asked]
                print(f'  --  {name}: tools, note and number of tools {size[0]} -> {size[1]} bytes')
                continue
            if all("no room beside the running engine" in str(g) for g in got):
                print(f'  --  {name}: not compared, since this computer has too little memory free for it just now', flush=True)
                continue
            ok = same and got[0] == got[1] and (lines[0] or 'none' in name)
            print(('  ok  ' if ok else '  DIFFERS ') + f'{name} ({len(lines[0])} asked)' + ('' if got[0] == got[1] else f': {got[0]} -> {got[1]}'), flush=True)
            if not ok:
                bad.append(name)
                show(lines, bool(SHOW) and SHOW in name.lower())
        shapes(a, b, bad)
        print(f"{'ALL THE SAME' if not bad else str(len(bad)) + ' DIFFER: ' + '; '.join(bad)} ({n} steps, {time.time() - t0:.0f} s)")
    finally:
        for s in sides: s.stop()
        if KEEP: print('kept:', work)
        else: shutil.rmtree(work, ignore_errors=True)
    sys.exit(1 if bad else 0)


def room(r):
    """How long a later step of an engine's reply may be, taken out of its request: no part of what the model reads. Since
    1.3.4 each step has a whole answer's room, where all the steps of a reply had shared one, so it may only be more."""
    if r[0] == 'engine' and (r[1].get('messages') or [{}])[-1].get('role') == 'tool': return r[1].pop('max_tokens', 0)
    return 0


def run_both(f, a, b):
    out = [None, None]

    def one(i, s): out[i] = f(s)
    ts = [threading.Thread(target=one, args=(i, s)) for i, s in enumerate((a, b))]
    for t in ts: t.start()
    for t in ts: t.join()
    return out


def attempt(do, s):
    try:
        v = do(s)
        return v[0] if isinstance(v, tuple) else 'done'
    except Exception as e: return s.plain(f'{type(e).__name__}: {e}')


def alike(a, b):
    """The same, but for one token of a reply's room: what a note takes of it is rounded on each side."""
    def split(line): return re.sub(r'("num_predict": )\d+', r'\1<room>', line), [int(n) for n in re.findall(r'"num_predict": (\d+)', line)]
    return len(a) == len(b) and all(p == q and len(x) == len(y) and all(abs(m - n) < 2 for m, n in zip(x, y)) for (p, x), (q, y) in zip(map(split, a), map(split, b)))


def show(lines, whole):
    """The first difference in each request that isn't the same, or all of them."""
    if len(lines[0]) != len(lines[1]): print(f'        {len(lines[0])} requests -> {len(lines[1])}')
    for i, (x, y) in enumerate(zip(*lines)):
        if x == y: continue
        if whole:
            pretty = [json.dumps(json.loads(z), indent=1, ensure_ascii=False).splitlines() for z in (x, y)]
            print('\n'.join('        ' + l[:400] for l in difflib.unified_diff(*pretty, lineterm='', n=1)))
            continue
        k = next((k for k, (p, q) in enumerate(zip(x, y)) if p != q), min(len(x), len(y)))
        print(f'        request {i + 1}, at {k} of {len(x)} and {len(y)}:\n          older …{x[max(0, k - 80):k + 160]}…\n          newer …{y[max(0, k - 80):k + 160]}…')


def shapes(a, b, bad):
    """What the API gives the page: nothing gone, nothing of another kind."""
    gets = GETS + [f"/api/sessions/{s['id']}" for s in a.get('/api/sessions')[:60]]
    lost, gained = {}, set()
    both_ids = {s['id'] for s in b.get('/api/sessions')}
    for path in gets:
        if path.startswith('/api/sessions/') and path.rsplit('/', 1)[1] not in both_ids: continue
        x, y = shape(a.get(path)), shape(b.get(path))
        for k, t in x.items():
            if k not in y or not (y[k] & t): lost.setdefault(re.sub(r'/[0-9a-f]{12}$', '/<chat>', path), set()).add(k)
        gained |= {re.sub(r'/[0-9a-f]{12}$', '/<chat>', path) + k for k in y if k not in x}
    for path in list(lost):  # the builds to set up by hand gave way to the big models' own cards (big_models)
        lost[path] = {k for k in lost[path] if not (path == '/api/state' and k.startswith('.catalog.builds'))}
        if not lost[path]: del lost[path]
    for path in list(lost):  # left out of a reply that waited less than half a second, whichever build wrote it
        lost[path] -= {'.messages[].wait_s'}
        if not lost[path]: del lost[path]
    for path, keys in lost.items():
        print(f'  DIFFERS {path} no longer has {sorted(keys)[:12]}'); bad.append(path)
    if not lost: print(f'  ok  {len(gets)} answers of the API have all they had')
    if gained: print('  new there:', ', '.join(sorted(gained))[:900])


main()
