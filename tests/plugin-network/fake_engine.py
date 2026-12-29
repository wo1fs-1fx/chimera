#!/usr/bin/env python3
"""A stand-in for an engine's server (like InferSSD serving DeepSeek), for tests:
GET /health, and POST /v1/chat/completions streaming OpenAI-style chunks with
reasoning_content (the thinking) before content, then usage and llama.cpp-style
timings. It records every request it gets in --log (one JSON per line).

GET /props and GET /slots say what llama.cpp's server says of itself there: the window
a chat gets (--context), how many replies it writes at once (--places, 4 as it takes by
itself), and what it holds for each of them now.

It sees pictures as InferSSD's server does with a vision projector: when Chimera
starts it with LLAMA_ARG_MMPROJ in its environment (unless that file's name says
"noload"), GET /props answers {"modalities": {"vision": true}}, and a message's
content may be parts, pictures (JPEG data URLs) and text, in any role. Pictures
sent to it without a projector get llama.cpp's own refusal (500, "image input is
not supported"). A reply to a message that came with pictures says how many it
saw, and its tools' answers say which came with a picture.

The reply depends on the last user message (its own words, not the list of
attached files Chimera adds after them):
  "page"    an answer with a whole HTML page in a code block (and an image it links
            to: the first attached picture, when the message has pictures attached)
  files     with files attached and none of these words, a list of the paths it got
  "slow"    a long stream (one chunk every 0.2 s for a minute): for cancelling
  "ponder"  with thinking on, thinks for 30 s before answering
  "long"    finishes with finish_reason "length"
  "crash"   the server exits mid-reply
  "use make_game <JSON>"  asks make_assets for that list, writes game.html while they're
            made, waits with asset_status, then answers (tool set 5)
  "use jobs <JSON>"  gives start_jobs that list, writes body.py meanwhile, waits with
            job_results, then answers (tool set 9)
  "use onlyjobs <JSON>"  gives start_jobs that list and answers at once; "use results"
            waits with job_results for the chat's jobs, an earlier reply's too (tool set 10)
  "use <tool> <argument>"  with tools offered, asks for that tool (list_files,
            read_file, search_files, look_at, check_page, run_script, web_search,
            read_url, ask_computer;
            "use look_at <file.pdf> page <n>" looks at a PDF's page;
            "use write_file <path> <text>" writes the text there; "use edit_file
            <path> <old> => <new>" changes it; "use twice <file>"
            reads it, then lists the folder), and once the calls are answered, says
            what they gave
  anything  a short answer with a table and a Python block
Usage: fake_engine.py --port N [--log FILE] [--start-delay S] [--context N] [--places N]"""
import argparse, base64, html, json, os, re, signal, sys, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ap = argparse.ArgumentParser()
ap.add_argument("--port", type=int, required=True)
ap.add_argument("--log", default="")
ap.add_argument("--start-delay", type=float, default=0.5)
ap.add_argument("--context", default="")
ap.add_argument("--places", type=int, default=4)
a = ap.parse_args()
holds, holding = {}, threading.Lock()  # the tokens of each reply that's being written
time.sleep(a.start_delay)  # a real engine takes a while to load its model

# Its vision projector, as Chimera passes it (engines.json's "vision"): it sees with one.
PROJECTOR = os.environ.get("LLAMA_ARG_MMPROJ", "")
SEES = PROJECTOR != "" and "noload" not in os.path.basename(PROJECTOR)
# The line Chimera puts in place of pictures that can't reach the model (engine_pictures.go).
GONE = "[Chimera: the pictures shown with this message can't reach you now.]"


def words_of(content):
    """A message's text, how many pictures came with it, and what's wrong with them
    ("" when nothing is): its content is a string, or parts."""
    if isinstance(content, str):
        return content, 0, ""
    text, pics, bad = [], 0, ""
    for p in content if isinstance(content, list) else []:
        kind = p.get("type") if isinstance(p, dict) else None
        if kind == "text":
            text.append(p.get("text") or "")
        elif kind == "image_url":
            pics += 1
            url = ((p.get("image_url") or {}).get("url")) or ""
            head = "data:image/jpeg;base64,"
            try:
                data = base64.b64decode(url[len(head):], validate=True) if url.startswith(head) else b""
            except ValueError:
                data = b""
            if not data.startswith(b"\xff\xd8\xff"):
                bad = "not a JPEG data URL"
        else:
            bad = "unsupported content[].type %r" % kind
    return "".join(text), pics, bad

PAGE = """<!doctype html>
<html><head><meta charset="utf-8"><title>Fake page</title>
<style>body{font-family:sans-serif;background:#111;color:#eee} .hero{color:#ff6a00}</style></head>
<body><h1 class="hero">Hello from the fake engine</h1><img id="pic" src="assets/pixel.png" alt="pixel">
<p id="where"></p>
<p id="checks"></p>
<script>
document.getElementById('where').textContent = 'origin=' + self.origin + ' hash=' + location.hash;
var out = [];
try { out.push('parent: ' + (parent.document ? 'READABLE' : '?')); } catch (e) { out.push('parent: blocked'); }
try { localStorage.setItem('x', '1'); out.push('storage: READABLE'); } catch (e) { out.push('storage: blocked'); }
fetch('/api/state').then(function (r) { return r.json(); }).then(function () { out.push('api: READABLE'); }, function () { out.push('api: blocked'); })
  .then(function () { return fetch('/api/quit', {method: 'POST', headers: {'X-Chimera': '1'}}); })
  .then(function (r) { out.push('quit: SENT ' + r.status); }, function () { out.push('quit: blocked'); })
  .then(function () { document.getElementById('checks').textContent = out.join(' | '); document.title = 'checks:' + out.join(' | '); });
</script>
</body></html>"""


PAGE_FILES = """<!doctype html>
<html><head><meta charset="utf-8"><title>Your picture</title>
<style>body{font-family:sans-serif;background:#111;color:#eee} img{max-width:320px;background:#333}</style></head>
<body><h1>Built from your files</h1><img id="pic" src="{src}" alt="your picture">
<p id="state">loading</p>
<script>
var img = document.getElementById('pic');
img.onload = function () { document.getElementById('state').textContent = 'loaded ' + img.naturalWidth + 'x' + img.naturalHeight; document.title = 'pic:loaded'; };
img.onerror = function () { document.getElementById('state').textContent = 'failed'; document.title = 'pic:failed'; };
</script>
</body></html>"""


def split_note(text):
    """A message's own words, and the list of attached files Chimera put after them
    (without the line on the room left that Chimera adds to the newest message, the
    date and time before it, or the line in place of pictures that couldn't come)."""
    text = re.sub(r"\n*\[Chimera: [^\n]*\]$", "", text)
    text = re.sub(r"\n*\[Chimera: you run on [^\]]*\]$", "", text)  # which computers there are (network_line.go)
    text = re.sub(r"\n*\[Chimera: on the person's computer it's [^\n]*\]$", "", text)
    if text.startswith(GONE):
        text = text[len(GONE):].lstrip("\n")
    if text.startswith("Attached file"):
        return "", text
    i = text.find("\n\nAttached file")
    if i >= 0:
        return text[:i], text[i + 2:]
    return text, ""


def answer_for(text, seen=0):
    words, note = split_note(text)
    t = words.lower()
    pics = re.findall(r"^- `([^`]+)`: picture", note, re.M)
    saw = ("\n\nI see %d %s." % (seen, "picture" if seen == 1 else "pictures")) if seen else ""
    if "page" in t and pics:
        return "Here's the page with your picture:\n\n```html\n" + PAGE_FILES.replace("{src}", html.escape(pics[0])) + "\n```\n" + saw
    if "page" in t:
        return "Here's the page:\n\n```html\n" + PAGE + "\n```\n\nOpen it in the preview." + saw
    if note:
        return "I got these files: " + ", ".join(re.findall(r"^- `([^`]+)`", note, re.M)) + "." + saw
    return ("Short answer.\n\n| Part | Size |\n|---|---:|\n| Boom | 45 ft |\n| Deck | 19 ft |\n\n"
            "```python\nprint('hello')\n```\n\n- one\n  - nested\n- [x] done\n" + saw)


def tool_calls_for(words, since):
    """The tool calls "use <tool> <argument>" asks for, given how many calls have
    been answered since the message."""
    f = words.split()
    if len(f) < 2 or f[0] != "use":
        return []
    name, arg = f[1], " ".join(f[2:])
    if name == "twice":
        if since == 0:
            return [("read_file", {"path": arg or "notes.txt", "max_lines": 20})]
        if since == 1:
            return [("list_files", {})]
        return []
    # "use make_game <assets JSON>": ask Chimera for the assets, write a page that loads
    # them while they're made, wait for them, then answer (tool set 5)
    # "use jobs <jobs JSON>": hand jobs to the other computers, write its own part, wait, answer (tool set 9)
    if name == "jobs":
        return [[("start_jobs", {"jobs": arg})], [("write_file", {"path": "body.py", "content": "import bpy\n"})],
                [("job_results", {"wait_seconds": 120})], []][min(since, 3)]
    # "use onlyjobs <jobs JSON>": hand them out and answer at once (they go on after the reply: tool set 10);
    # "use results": wait for the chat's jobs, an earlier reply's too, and answer
    if name == "onlyjobs":
        return [("start_jobs", {"jobs": arg})] if since == 0 else []
    if name == "results":
        return [("job_results", {"wait_seconds": 120})] if since == 0 else []
    if name == "make_game":
        if since == 0:
            try:
                assets = json.loads(arg)
            except ValueError:
                assets = arg
            return [("make_assets", {"assets": assets})]
        if since == 1:
            return [("write_file", {"path": "game.html", "content": "<!doctype html><title>game</title>\n<p>A game.</p>\n"})]
        if since == 2:
            return [("asset_status", {"wait_seconds": 120})]
        return []
    if since > 0:
        return []
    return {
        "list_files": [("list_files", {"path": arg} if arg else {})],
        "read_file": [("read_file", {"path": arg})],
        "search_files": [("search_files", {"text": arg})],
        "look_at": [("look_at", {"path": m.group(1), "page": int(m.group(2)), "question": "What does it show, and what colours are in it?"})]
        if (m := re.match(r"^(.+) page (\d+)$", arg)) else [("look_at", {"path": arg, "question": "What does it show, and what colours are in it?"})],
        "check_page": [("check_page", {"path": arg, "wait_seconds": 1})],
        "run_script": [("run_script", {"path": arg})],
        "web_search": [("web_search", {"query": arg})],
        "read_url": [("read_url", {"url": arg})],
        "write_file": [("write_file", {"path": f[2], "content": " ".join(f[3:]) + "\n"})] if len(f) >= 3 else [],
        # "use edit_file <path> <old> => <new>"
        "edit_file": [("edit_file", {"path": f[2], "old_string": " ".join(f[3:]).split(" => ", 1)[0],
                                     "new_string": (" ".join(f[3:]).split(" => ", 1) + [""])[1]})] if len(f) >= 4 else [],
        # "use ask_computer FX4: the task" names the computer; without "NAME:" any will do
        "ask_computer": [("ask_computer", {"task": arg.split(": ", 1)[1], "computer": arg.split(": ", 1)[0]})]
        if re.match(r"^[\w .'-]{1,40}: ", arg) else [("ask_computer", {"task": arg})],
    }.get(name, [])


class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def send_json(self, code, obj):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path == "/health":
            self.send_json(200, {"status": "ok"})
            return
        if self.path == "/props":  # llama.cpp's: whether its vision projector loaded (and its chat template)
            says = {"modalities": {"vision": SEES, "audio": False}, "chat_template": "{{ x }}" * 1000, "total_slots": a.places}
            if a.context.isdigit():
                says["default_generation_settings"] = {"n_ctx": int(a.context)}
            self.send_json(200, says)
            return
        if self.path == "/slots":
            with holding:
                now = list(holds.values())
            self.send_json(200, [{"id": i, "is_processing": i < len(now), "n_prompt_tokens": now[i] if i < len(now) else 0} for i in range(max(a.places, len(now)))])
            return
        self.send_response(404)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def chunk(self, obj):
        data = ("data: " + json.dumps(obj) + "\n\n").encode()
        self.wfile.write(b"%x\r\n%s\r\n" % (len(data), data))
        self.wfile.flush()

    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        req = json.loads(self.rfile.read(n) or b"{}")
        with holding:
            holds[id(self)] = sum(len(words_of(m.get("content") or "")[0]) for m in req.get("messages", [])) // 4
        try:
            self.answer(req)
        finally:
            with holding:
                del holds[id(self)]

    def answer(self, req):
        if a.log:
            with open(a.log, "a") as f:
                f.write(json.dumps(req) + "\n")
        last, last_pics, since, since_pics = "", 0, [], []
        for m in req.get("messages", []):
            text, pics, bad = words_of(m.get("content", ""))
            if bad:
                self.send_json(400, {"error": {"code": 400, "message": bad}})
                return
            if pics and not SEES:  # as llama.cpp's server says without a projector
                self.send_json(500, {"error": {"code": 500, "message": "image input is not supported - hint: if this is unexpected, you may need to provide the mmproj", "type": "server_error"}})
                return
            if m.get("role") == "user":
                last, last_pics, since, since_pics = text, pics, [], []
            elif m.get("role") == "tool":
                since.append(text)
                since_pics.append(pics)
        words = split_note(last)[0]
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()
        think = (req.get("chat_template_kwargs") or {}).get("enable_thinking", False)
        n_out = 0
        try:
            if think and "ponder" in words.lower():  # a long think, for the thinking clock
                for i in range(150):
                    self.chunk({"choices": [{"delta": {"reasoning_content": "step %d. " % i}}]})
                    n_out += 1
                    time.sleep(0.2)
            if think:
                for w in ["Let me ", "think about ", "this ", "carefully. "]:
                    self.chunk({"choices": [{"delta": {"reasoning_content": w}}]})
                    n_out += 1
                    time.sleep(0.05)
            calls = tool_calls_for(words, len(since)) if req.get("tools") else []
            if calls:
                text = "Let me check the folder."
                self.chunk({"choices": [{"delta": {"content": text}}]})
                for i, (name, args) in enumerate(calls):
                    raw = json.dumps(args)
                    half = len(raw) // 2
                    self.chunk({"choices": [{"delta": {"tool_calls": [{"index": i, "id": "call_%d_%d" % (len(since), i), "type": "function",
                                                                       "function": {"name": name, "arguments": raw[:half]}}]}}]})
                    time.sleep(0.05)
                    self.chunk({"choices": [{"delta": {"tool_calls": [{"index": i, "function": {"arguments": raw[half:]}}]}}]})
                self.chunk({"choices": [{"delta": {}, "finish_reason": "tool_calls"}]})
                self.chunk({"choices": [], "usage": {"prompt_tokens": 420, "completion_tokens": n_out + 12},
                            "timings": {"prompt_n": 420, "prompt_per_second": 30.5, "predicted_n": n_out + 12, "predicted_per_second": 4.25}})
                done = b"data: [DONE]\n\n"
                self.wfile.write(b"%x\r\n%s\r\n0\r\n\r\n" % (len(done), done))
                self.wfile.flush()
                return
            if req.get("tools") and since:
                lines = ["Here's what my tools gave back:", ""]
                for t, pics in zip(since, since_pics):
                    lines.append("- " + t.split("\n", 1)[0] + (" [+%d picture]" % pics if pics else ""))
                text = "\n".join(lines) + "\n"
                for i in range(0, len(text), 40):
                    self.chunk({"choices": [{"delta": {"content": text[i:i + 40]}}]})
                    n_out += 1
                    time.sleep(0.01)
                self.chunk({"choices": [{"delta": {}, "finish_reason": "stop"}]})
                self.chunk({"choices": [], "usage": {"prompt_tokens": 900, "completion_tokens": n_out},
                            "timings": {"prompt_n": 900, "prompt_per_second": 30.5, "predicted_n": n_out, "predicted_per_second": 4.25}})
                done = b"data: [DONE]\n\n"
                self.wfile.write(b"%x\r\n%s\r\n0\r\n\r\n" % (len(done), done))
                self.wfile.flush()
                return
            if "slow" in words.lower():
                for i in range(300):
                    self.chunk({"choices": [{"delta": {"content": "word%d " % i}}]})
                    n_out += 1
                    time.sleep(0.2)
            if "crash" in words.lower():
                self.chunk({"choices": [{"delta": {"content": "about to "}}]})
                os._exit(3)
            text = answer_for(last, last_pics)
            for i in range(0, len(text), 40):
                self.chunk({"choices": [{"delta": {"content": text[i:i + 40]}}]})
                n_out += 1
                time.sleep(0.01)
            finish = "length" if "long" in words.lower() else "stop"
            self.chunk({"choices": [{"delta": {}, "finish_reason": finish}]})
            self.chunk({"choices": [], "usage": {"prompt_tokens": 42, "completion_tokens": n_out},
                        "timings": {"prompt_n": 42, "prompt_per_second": 30.5, "predicted_n": n_out, "predicted_per_second": 4.25}})
            done = b"data: [DONE]\n\n"
            self.wfile.write(b"%x\r\n%s\r\n0\r\n\r\n" % (len(done), done))
            self.wfile.flush()
        except (BrokenPipeError, ConnectionResetError):
            if a.log:
                with open(a.log, "a") as f:
                    f.write(json.dumps({"cancelled_after": n_out}) + "\n")


# Chimera stops an engine with Ctrl-C. Python would clean up first, and with a reply still being written that can
# end in an abort, which macOS shows as "Python quit unexpectedly".
signal.signal(signal.SIGINT, lambda *_: os._exit(0))
ThreadingHTTPServer(("127.0.0.1", a.port), H).serve_forever()
