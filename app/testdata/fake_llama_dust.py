"""A stand-in for llama.cpp's llama-server with a Dust in it, for the tests of the Head dust-3d (heads/dust-3d) and for the
rehearsal of its real run. It runs no model: it answers with programs it's given. What it takes is held to the real server of
the release Chimera names (b13642): a wrong name, a wrong type or a value the real one wouldn't take ends here as it would
end there, so a slip shows in a test and not in front of a person. Where each thing is said in llama.cpp's source stands
beside it.

It's put in a folder as `llama-server` with a `#!` line, beside a standin.json:

  {"log": "<a file that gets a line of JSON for each thing that happens>", "load": <seconds until it's ready>,
   "pace": <seconds between two parts of an answer>, "keep": "<a folder that gets the pictures it's shown>",
   "fails": "<what it says before it gives up at the start>",
   "answers": [{"when": "<words in the prompt>", "then": [<answer>, …]}]}

An answer is {"file": "<a program>"} or {"text": "…"}, and with it maybe "stop": "limit" (cut off), "error": "<words>" (an
error halfway), "dies": true (killed halfway) or "waits": <seconds before the first word>. The first request of a start gets
the first one, the next the next, and the last one stays.
"""
import base64
import json
import math
import os
import re
import signal
import struct
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
SOURCE = "github.com/ggml-org/llama.cpp, tag b13642 (b580dc116e822c85138c7dfcfc396ec60645cb23)"


def whole(v):
    return int(v)  # std::stoi


def layers(v):
    return v if v in ("auto", "all") else int(v)


def flash(v):
    if v.lower() not in ("on", "enabled", "true", "1", "off", "disabled", "false", "0", "auto", "-1"):
        raise ValueError("error: unknown value for --flash-attn: '%s'\n" % v)
    return v


def slots(v):
    if int(v) == 0:
        raise ValueError("error: invalid value for n_parallel\n")
    return int(v)


def host(v):
    if not v.strip():
        raise ValueError("--host requires at least one address")
    return v


# The options the Head may start it with: every name each goes by, how its value is read (None: it takes none), and where
# common/arg.cpp says so.
OPTIONS = {
    "model": (("-m", "--model"), str, "common/arg.cpp:3149"),
    "host": (("--host",), host, "common/arg.cpp:3459"),
    "port": (("--port",), whole, "common/arg.cpp:3475"),
    "ctx": (("-c", "--ctx-size"), whole, "common/arg.cpp:1680"),
    "layers": (("-ngl", "--gpu-layers", "--n-gpu-layers"), layers, "common/arg.cpp:2903"),
    "slots": (("-np", "--parallel"), slots, "common/arg.cpp:2628"),
    "flash": (("-fa", "--flash-attn"), flash, "common/arg.cpp:1843"),
    "cache_ram": (("-cram", "--cache-ram"), whole, "common/arg.cpp:1759"),
    "checkpoints": (("-ctxcp", "--ctx-checkpoints", "--swa-checkpoints"), whole, "common/arg.cpp:1741"),
    "no_page": (("--no-ui", "--no-webui"), None, "common/arg.cpp:3638"),
    "mmproj": (("-mm", "--mmproj"), str, "common/arg.cpp:2662"),
    "image_tokens": (("--image-max-tokens",), whole, "common/arg.cpp:2729"),
}

INT32 = 2**31 - 1
# The fields of a request to /completion the Head may send: its type, its limits, and where tools/server/server-schema.cpp
# says so. The seed is read into a uint32_t.
FIELDS = {
    "stream": (bool, None, None, "server-schema.cpp:25"),
    "cache_prompt": (bool, None, None, "server-schema.cpp:33"),
    "n_predict": (int, -1, INT32, "server-schema.cpp:46"),
    "top_k": (int, 0, INT32, "server-schema.cpp:91"),
    "top_p": (float, 0.0, 1.0, "server-schema.cpp:95"),
    "min_p": (float, 0.0, 1.0, "server-schema.cpp:99"),
    "temperature": (float, 0.0, math.inf, "server-schema.cpp:118"),
    "seed": (int, -1, INT32, "server-schema.cpp:179"),
}

# Dust's own prompt, as its model card gives it (huggingface.co/Sandflow/dust-research-v1-9b, "How to prompt it").
PROMPT = re.compile(r"<\|im_start\|>system\nYou are a Sandflow 3D model\.<\|im_end\|>\n<\|im_start\|>user\n(\{[^\n]*\})\n\n(.*)<\|im_end\|>\n<\|im_start\|>assistant\n", re.S)
HEADER = {"task": {"generate"}, "lang": {"sand3d"}, "version": {"1.x.x"}, "form": {"parts", "flat"}, "joints": {True, False}}


def said(line):
    if CONF.get("log"):
        with open(CONF["log"], "a", encoding="utf-8") as f:
            f.write(json.dumps(dict(line, at=time.time())) + "\n")


def fail(words):
    sys.stderr.write(words.rstrip() + "\n")
    said({"failed": words})
    sys.exit(1)


def read_args(argv):
    got, seen = {}, set()
    i = 0
    while i < len(argv):
        arg = argv[i].replace("_", "-") if argv[i].startswith("--") else argv[i]  # arg.cpp:889
        key = next((k for k, (names, _, _) in OPTIONS.items() if arg in names), None)
        if key is None:
            fail("error: invalid argument: %s" % arg)  # arg.cpp:893
        if arg in seen:
            fail("the option %s is there twice" % arg)
        seen.add(arg)
        read = OPTIONS[key][1]
        if read is None:
            got[key] = True
        else:
            i += 1
            if i >= len(argv):
                fail("error while handling argument \"%s\": expected value for argument" % arg)
            try:
                got[key] = read(argv[i])
            except ValueError as e:
                fail("error while handling argument \"%s\": %s" % (arg, e))  # arg.cpp:939
        i += 1
    return got


def gguf(path):
    """What a made-up model file says it is: GGUF, then {"dust": "9b"} or {"mmproj": "9b"}."""
    try:
        with open(path, "rb") as f:
            head = f.read(200)
    except OSError as e:
        fail("llama_model_load: error loading model: llama_model_loader: failed to load model from %s: %s" % (path, e.strerror))
    if head[:4] != b"GGUF":
        fail("gguf_init_from_file_impl: invalid magic characters: '%s', expected 'GGUF'\n"
             "llama_model_load: error loading model: llama_model_loader: failed to load model from %s\n"
             "srv  llama_server: exiting due to model loading error" % (head[:4].decode("latin1"), path))
    return json.loads(head[4:head.index(b"}") + 1])


class Refused(Exception):
    pass


def number(v):
    return isinstance(v, (int, float)) and not isinstance(v, bool)


def check_fields(body):
    for k, v in body.items():
        if k == "prompt":
            continue
        if k not in FIELDS:
            raise Refused("the real server passes over a field %r nobody reads" % k)
        kind, low, high, where = FIELDS[k]
        if kind is bool and not isinstance(v, bool) or kind is int and (not number(v) or v != int(v)) or kind is float and not number(v):
            raise Refused("%s wants %s (%s), not %r" % (k, kind.__name__, where, v))
        if low is not None and not low <= v <= high:
            raise Refused("%s is out of its limits (%s): %r" % (k, where, v))


def check_picture(data):
    """A picture as the card fits it: at most 512 x 512, both sides multiples of 32, nothing see-through."""
    raw = base64.b64decode(data, validate=True)
    if raw[:8] != b"\x89PNG\r\n\x1a\n":
        raise Refused("a picture that isn't a PNG")
    w, h, depth, colour = struct.unpack(">IIBB", raw[16:26])
    if w % 32 or h % 32 or w * h > 512 * 512 or (depth, colour) != (8, 2):
        raise Refused("a picture of %d x %d (depth %d, type %d) isn't one the card feeds it" % (w, h, depth, colour))
    if CONF.get("keep"):
        with open(os.path.join(CONF["keep"], "shown.png"), "wb") as f:
            f.write(raw)
    return [w, h]


def check_prompt(body):
    """The prompt as text, its header, and its pictures' sizes (tools/server/server-common.cpp:1245-1277)."""
    prompt, data = body.get("prompt"), []
    if isinstance(prompt, dict):
        if set(prompt) - {"prompt_string", "multimodal_data"} or not isinstance(prompt.get("prompt_string"), str):
            raise Refused('"prompt" elements must be a string, a list of tokens, a JSON object containing a prompt string, or a list of mixed strings & tokens.')
        prompt, data = prompt["prompt_string"], prompt.get("multimodal_data") or []
        if data and not PROJECTOR:
            raise Refused("Multimodal data provided, but model does not support multimodal requests.")
        if prompt.count(MARKER) != len(data):
            raise Refused("number of media markers in the prompt (%d) does not match number of media files (%d)" % (prompt.count(MARKER), len(data)))
    if not isinstance(prompt, str):
        raise Refused('"prompt" elements must be a string, a list of tokens, a JSON object containing a prompt string, or a list of mixed strings & tokens.')
    m = PROMPT.fullmatch(prompt)
    if not m:
        raise Refused("this isn't the prompt Dust's card gives: %r" % prompt[:400])
    header = json.loads(m.group(1))
    names = list(header)
    if names[:5] != list(HEADER) or names[5:] not in ([], ["largest_dimension"]) or json.dumps(header, separators=(",", ":")) != m.group(1):
        raise Refused("the header isn't as the card writes it: %s" % m.group(1))
    if any(header[k] not in v for k, v in HEADER.items()) or not isinstance(header.get("largest_dimension", 1), int) or header.get("largest_dimension", 1) < 1:
        raise Refused("the header says something Dust doesn't know: %s" % m.group(1))
    user = m.group(2)
    if data and user != MARKER or not data and (not user.strip() or re.search(r"[<>]", user)):
        raise Refused("what follows the header isn't a description alone, or a picture alone: %r" % user[:200])
    return prompt, header, [check_picture(d) for d in data]


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def reply(self, status, obj):
        b = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def ready(self):
        if time.time() >= READY:
            return True
        self.reply(503, {"error": {"message": "Loading model", "type": "unavailable_error", "code": 503}})  # server-http.cpp:402-411
        return False

    def do_GET(self):
        if not self.ready():
            return
        if self.path == "/health":  # server-context.cpp:6188-6199
            return self.reply(200, {"status": "ok"})
        if self.path == "/props":  # server-context.cpp:6107-6150
            return self.reply(200, {"total_slots": ARGS["slots"], "model_path": ARGS["model"], "media_marker": MARKER, "build_info": "b13642-b580dc116",
                                    "modalities": {"vision": bool(PROJECTOR), "video": False, "audio": False}, "is_sleeping": False})
        self.reply(404, {"error": {"code": 404, "message": "File Not Found", "type": "not_found_error"}})

    def part(self, obj):
        b = b"data: " + json.dumps(obj).encode() + b"\n\n"
        self.wfile.write(b"%x\r\n%s\r\n" % (len(b), b))
        self.wfile.flush()

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if not self.ready():
            return
        if self.path != "/completion":
            return self.reply(404, {"error": {"code": 404, "message": "File Not Found", "type": "not_found_error"}})
        try:
            body = json.loads(body)
            check_fields(body)
            prompt, header, pictures = check_prompt(body)
            if not body.get("stream"):
                raise Refused("the Head follows the program as it's written: it asks for a stream")
        except (ValueError, Refused) as e:
            said({"refused": str(e)})
            return self.reply(400, {"error": {"code": 400, "message": str(e), "type": "invalid_request_error"}})
        with LOCK:
            n = STATE["asked"]
            STATE["asked"] += 1
        a = answer(prompt, n)
        said({"completion": {k: v for k, v in body.items() if k != "prompt"}, "prompt": prompt.replace(MARKER, "<picture>"), "header": header, "pictures": pictures})
        self.write_program(a, body)

    def write_program(self, a, body):
        text = a.get("text")
        if text is None:
            with open(a["file"], encoding="utf-8") as f:
                text = f.read()
        words = re.findall(r"\s*\S+|\s+$", text) or [""]
        limit, t0 = body.get("n_predict", -1), time.time()
        time.sleep(a.get("waits", 0))
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()
        try:
            for i, w in enumerate(words):
                if (a.get("error") or a.get("dies")) and i >= len(words) // 2:
                    if a.get("dies"):
                        said({"ended": "killed"})
                        os.kill(os.getpid(), signal.SIGKILL)
                    self.part({"error": {"code": 500, "message": a["error"], "type": "server_error"}})  # server-context.cpp, format_error
                    self.wfile.write(b"0\r\n\r\n")
                    return
                self.part({"index": 0, "content": w, "tokens": [i], "stop": False, "id_slot": 0, "tokens_predicted": i + 1, "tokens_evaluated": 60})  # server-task.cpp:1138
                if CONF.get("pace"):
                    time.sleep(CONF["pace"])
            cut = a.get("stop") == "limit" or 0 <= limit < len(words)
            took = max(time.time() - t0, 0.001)
            self.part({"index": 0, "content": "", "tokens": [], "id_slot": 0, "stop": True, "model": ARGS["model"], "tokens_predicted": len(words), "tokens_evaluated": 60,
                       "truncated": False, "stop_type": "limit" if cut else "eos", "stopping_word": "", "tokens_cached": 60 + len(words),
                       "timings": {"prompt_n": 60, "predicted_n": len(words), "predicted_ms": took * 1000, "predicted_per_second": len(words) / took}})  # server-task.cpp:342
            self.wfile.write(b"0\r\n\r\n")
        except (BrokenPipeError, ConnectionResetError):
            said({"left": "the Head hung up"})


def answer(prompt, n):
    for rule in CONF["answers"]:
        if rule.get("when", "").lower() in prompt.lower():
            return rule["then"][min(n, len(rule["then"]) - 1)]
    return {"text": "nothing here for this prompt\n"}


def stop(sig, _):  # server.cpp:407-411: both end it cleanly
    said({"ended": signal.Signals(sig).name})
    threading.Thread(target=SERVER.shutdown, daemon=True).start()


if __name__ == "__main__":
    try:
        with open(os.path.join(HERE, "standin.json"), encoding="utf-8") as f:
            CONF = json.load(f)
    except OSError:
        CONF = {"answers": []}
    if sys.argv[1:] == ["--version"]:  # common/arg.cpp:1490
        sys.stderr.write("version: 13642 (b580dc116)\nbuilt with AppleClang for Darwin arm64\n")
        sys.exit(0)
    ARGS = read_args(sys.argv[1:])
    said({"started": sys.argv[1:], "pid": os.getpid(), "env": sorted(os.environ)})
    if CONF.get("fails"):
        fail(CONF["fails"].rstrip("\n"))
    model = gguf(ARGS.get("model") or fail("no model"))
    if "dust" not in model:
        fail("llama_model_load: error loading model: unknown model architecture: 'clip'")
    PROJECTOR = None
    if "mmproj" in ARGS:
        PROJECTOR = gguf(ARGS["mmproj"])
        if PROJECTOR.get("mmproj") != model["dust"]:  # tools/mtmd/mtmd.cpp:1037-1043
            fail("mismatch between text model (%s) and mmproj (%s)\nhint: you may be using wrong mmproj" % (model["dust"], PROJECTOR.get("mmproj")))
    if ARGS.get("host") != "127.0.0.1":
        fail("the Head's server is for this computer alone")
    MARKER = "<__media_" + base64.b32encode(os.urandom(20)).decode() + "__>"  # server-common.cpp:199-213
    LOCK, STATE = threading.Lock(), {"asked": 0}
    READY = time.time() + CONF.get("load", 0.2)
    SERVER = ThreadingHTTPServer(("127.0.0.1", ARGS["port"]), Handler)
    SERVER.daemon_threads = True
    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    sys.stderr.write("srv  llama_server: server is listening on http://127.0.0.1:%d\n" % ARGS["port"])
    sys.stderr.flush()
    SERVER.serve_forever(poll_interval=0.05)
    said({"ended": "cleanly"})
