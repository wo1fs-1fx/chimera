"""What the programs in this folder share: Chimera's own code (its --orchestrator command), the app that's running, the
server of a model, and files that a run which was stopped goes on from.

Nothing here is a second version of something in the app: the words a model is asked in, how its plan is read and
judged, the checks of a result and the examples all come from the command."""
import contextlib
import json
import os
import re
import shutil
import socket
import subprocess
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
WORK = os.environ.get("ORCHESTRATOR_WORK") or os.path.join(HERE, ".work")  # what's built, measured and collected; not in git
CATALOGUE = os.path.join(HERE, "catalogue.json")
THINKS = 12_000  # tokens a model may think before a plan, as in the app (orchThinks)


class Wrong(Exception):
    """Something the person has to know, in words."""


# ---------- Chimera's own code ----------

def go():
    return shutil.which("go") or "/opt/homebrew/bin/go"


def binary(path=None):
    """The app's program: the one named, or one built from the code beside this folder."""
    path = path or os.environ.get("CHIMERA_APP")
    if path:
        if not os.path.exists(path):
            raise Wrong(f"there's no {path}")
        return path
    os.makedirs(WORK, exist_ok=True)
    new, out = os.path.join(WORK, f"chimera-{os.getpid()}"), os.path.join(WORK, "chimera")
    try:
        # (the tag: a copy whose orchestrator can be switched on, which a release's can't yet)
        subprocess.run([go(), "build", "-tags", "orchestra", "-o", new, "."], cwd=os.path.join(HERE, "..", "app"), check=True)
    except (OSError, subprocess.CalledProcessError) as e:
        raise Wrong(f"the app couldn't be built ({e}): name a finished one with --app") from None
    os.replace(new, out)  # a file of its own, not written over: macOS stops a program whose file changes
    return out


class Chimera:
    """The command, started once and asked line by line."""

    def __init__(self, path=None, ollama=None):
        args = [binary(path), "--orchestrator"] + (["--ollama", ollama] if ollama else [])
        self.process = subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8")
        self.lock = threading.Lock()

    def __call__(self, do, **what):
        line = json.dumps({"do": do, **{k: v for k, v in what.items() if v is not None}}, ensure_ascii=False)
        with self.lock:
            try:
                self.process.stdin.write(line + "\n")
                self.process.stdin.flush()
                said = self.process.stdout.readline()
            except OSError:
                said = ""
        if not said:
            raise Wrong("Chimera's command ended: " + str(self.process.wait()))
        got = json.loads(said)
        if got.get("error"):
            raise Wrong(got["error"])
        return got

    def close(self):
        self.process.stdin.close()
        self.process.wait(30)
        self.process.stdout.close()

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.close()


# ---------- a model's server ----------

class Server:
    """A model behind Ollama's own API, or behind OpenAI's chat completions (InferSSD, llama-server, vLLM), here or at the
    end of a tunnel. It's asked as the app asks (thinkingFields in engines.go, ollamaSpec): what isn't named, such as the
    temperature, is left to the server, as there."""

    def __init__(self, url, model="", thinking="off", window=0, more=None, key_env=None, timeout=3600):
        self.url = url.rstrip("/").removesuffix("/v1")
        self.model, self.thinking, self.window, self.more, self.timeout = model, thinking, window, more or {}, timeout
        self.key = os.environ.get(key_env, "") if key_env else ""
        if key_env and not self.key:
            raise Wrong(f"{key_env} isn't set: the server's key is read from there, so that it's never in a command or a file")
        self.ollama = self._is_ollama()

    def _open(self, path, body=None, timeout=None):
        head = {"Content-Type": "application/json"}
        if self.key:
            head["Authorization"] = "Bearer " + self.key
        q = urllib.request.Request(self.url + path, None if body is None else json.dumps(body).encode(), head)
        try:
            return urllib.request.urlopen(q, timeout=timeout or self.timeout)
        except urllib.error.HTTPError as e:
            raise Wrong(f"{self.url}{path}: {e.code} {e.read(400).decode('utf-8', 'replace')}") from None
        except OSError as e:
            raise Wrong(f"{self.url} doesn't answer: {e}") from None

    def _is_ollama(self):
        try:
            with self._open("/api/version", timeout=20) as r:
                return "version" in json.load(r)
        except (Wrong, ValueError):
            return False

    def body(self, talk, room):
        """What the server is sent."""
        thinks = self.thinking not in ("", "off")
        if self.thinking != "off":  # it does, or nobody said that it doesn't
            room += THINKS
        if self.ollama:  # one window for them all: another has it load the model again
            window = self.window or 16384 * max(2, -(-(sum(len(m["content"]) for m in talk) // 3 + room + 1024) // 16384))
            b = {"model": self.model, "messages": talk, "stream": True, "options": {"num_ctx": window, "num_predict": room, **self.more}}
            if self.thinking:
                b["think"] = {"off": False, "on": True}.get(self.thinking, self.thinking)
            return b
        b = {"messages": talk, "stream": True, "max_tokens": room, "stream_options": {"include_usage": True}, **self.more}
        if self.model:
            b["model"] = self.model
        if self.thinking:
            b["chat_template_kwargs"] = {"enable_thinking": thinks}
            if thinks and self.thinking != "on":
                b["reasoning_effort"] = self.thinking
        return b

    def ask(self, talk, room):
        """One answer: its words, how long it took, the tokens it wrote (all of them, thinking too), and whether it was cut off."""
        began, words, thought, tokens, why, over = time.time(), [], 0, 0, "", False
        with self._open("/api/chat" if self.ollama else "/v1/chat/completions", self.body(talk, room)) as r:
            try:
                for line in r:
                    line = line.decode("utf-8", "replace").strip()
                    if not self.ollama:
                        if not line.startswith("data:"):
                            continue
                        line = line[5:].strip()
                        if line == "[DONE]":
                            over = True
                            continue
                    if not line:
                        continue
                    d = json.loads(line)
                    if d.get("error"):
                        raise Wrong(f"{self.url}: {d['error']}")
                    if self.ollama:
                        m = d.get("message") or {}
                        words.append(m.get("content") or "")
                        thought += len(m.get("thinking") or "")
                        if d.get("done"):
                            over, tokens, why = True, d.get("eval_count") or 0, d.get("done_reason") or ""
                        continue
                    if d.get("usage"):
                        tokens = d["usage"].get("completion_tokens") or tokens
                    for c in (d.get("choices") or [])[:1]:
                        m = c.get("delta") or {}
                        words.append(m.get("content") or "")
                        thought += len(m.get("reasoning_content") or m.get("reasoning") or "")
                        if c.get("finish_reason"):
                            over, why = True, c["finish_reason"]
            except (OSError, ValueError) as e:
                raise Wrong(f"{self.url} stopped in the middle of an answer: {e}") from None
        if not over:
            raise Wrong(f"{self.url} stopped in the middle of an answer")
        text = "".join(words)
        return {"text": text.strip(), "secs": round(time.time() - began, 2), "tokens": tokens or (len(text) + thought) // 4, "cut": why == "length"}


# ---------- the app that's running ----------

class Running:
    """The person's own Chimera, over the API its page uses. What's done through here shows up in it."""

    def __init__(self, port=None):
        self.url = f"http://127.0.0.1:{port or os.environ.get('CHIMERA_PORT') or 7470}"

    def open(self, method, path, body=None, raw=None, timeout=120):
        head, data = {"X-Chimera": "1"}, None
        if raw is not None:
            data, head["Content-Type"] = raw, "application/octet-stream"
        elif body is not None:
            data, head["Content-Type"] = json.dumps(body).encode(), "application/json"
        try:
            return urllib.request.urlopen(urllib.request.Request(self.url + path, data, head, method=method), timeout=timeout)
        except urllib.error.HTTPError as e:
            raise Wrong(f"{method} {path}: {e.code} {e.read(400).decode('utf-8', 'replace')}") from None
        except OSError as e:
            raise Wrong(f"Chimera doesn't answer at {self.url}: {e}") from None

    def __call__(self, method, path, body=None, raw=None):
        with self.open(method, path, body, raw) as r:
            b = r.read()
        return json.loads(b) if b.strip() else None

    def group(self, name):
        """A group of chats by its name, which has to be there."""
        got = self("GET", "/api/chat-groups")
        for g in got if isinstance(got, list) else got.get("groups") or []:
            if name in (g.get("name"), g.get("id")):
                return g["id"]
        raise Wrong(f"there's no group {name!r} in the sidebar: make it first, or leave --group out")

    def follow(self, path, body, minutes, began=lambda chat: None, nobody=False):
        """Sends a message and follows its reply to its end, or for so many minutes and then stops it. Gives the chat's id
        and how it ended: done, error, cancelled, or late. A question it asks waits for the person; with nobody there it
        gets a no, never a yes."""
        until, ids, late, kind, asked = time.time() + minutes * 60, {}, False, path.split("/")[2], set()
        r, tries = self.open("POST", path, body, timeout=60), 0
        while True:
            try:
                with r:
                    for line in r:
                        if line.startswith(b"data: "):
                            e = json.loads(line[6:])
                            for k in ("gen_id", "task_id", "session_id"):
                                if e.get(k) and k not in ids:
                                    ids[k] = e[k]
                                    if k == "session_id":
                                        began(e[k])
                            if nobody and e.get("type") == "ask" and (e.get("ask") or {}).get("id") and e["ask"]["id"] not in asked:
                                asked.add(e["ask"]["id"])
                                with contextlib.suppress(Wrong):  # it may have been taken back
                                    self("POST", f"/api/{kind}/{ids.get('gen_id')}/answer", {"ask": e["ask"]["id"], "yes": False})
                            if e.get("type") in ("done", "error", "cancelled"):
                                return ids.get("session_id"), "late" if late else e["type"]
                        if time.time() > until and not late and (ids.get("gen_id") or ids.get("task_id")):
                            late = True
                            self("POST", f"/api/{kind}/{ids.get('gen_id') or ids.get('task_id')}/cancel", {})
            except (OSError, ValueError):
                pass
            tries += 1  # the line broke: it's taken up again, or the reply is over
            if tries > 20 or not (ids.get("gen_id") or ids.get("task_id")):
                raise Wrong("Chimera stopped answering in the middle of a reply")
            time.sleep(min(tries, 5))
            try:
                r = self.open("GET", f"/api/{kind}/{ids.get('gen_id') or ids.get('task_id')}/stream", timeout=60)
            except Wrong:
                return ids.get("session_id"), "late" if late else "done"

    def last(self, chat, wait=120):
        """The chat, and its last reply once that's written down."""
        until = time.time() + wait
        while True:
            s = self("GET", f"/api/sessions/{chat}")
            m = (s.get("messages") or [{}])[-1]
            if m.get("role") == "assistant" and m.get("status") != "pending":
                return s, m
            if time.time() > until:
                raise Wrong(f"the reply in chat {chat} isn't written down")
            time.sleep(1)


# ---------- files ----------

class Rows:
    """A file of JSON lines that's only ever added to, so a run that was stopped goes on where it was. A last line that was
    cut off as it was written doesn't count."""

    def __init__(self, path):
        self.path, self.lock, self.rows = path, threading.Lock(), []
        os.makedirs(os.path.dirname(path), exist_ok=True)
        if os.path.exists(path):
            with open(path, encoding="utf-8") as f:
                text = f.read()
            for n, line in enumerate(text.splitlines()):
                try:
                    self.rows.append(json.loads(line))
                except ValueError:
                    if n < text.count("\n"):
                        raise Wrong(f"{path}, line {n + 1} isn't JSON") from None
            if text and not text.endswith("\n"):
                with open(path, "w", encoding="utf-8") as f:
                    f.writelines(json.dumps(r, ensure_ascii=False) + "\n" for r in self.rows)

    def add(self, row):
        with self.lock, open(self.path, "a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False) + "\n")
            f.flush()
            os.fsync(f.fileno())
            self.rows.append(row)


def label(s):
    """A name for a model that can be a folder's."""
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,60}", s or ""):
        raise Wrong(f"{s!r}: a short name is letters, digits, dots, dashes and underscores")
    return s


class Requests:
    """A set of requests by name (requests, held-out) or path."""

    def __init__(self, name):
        path = name if name.endswith(".json") else os.path.join(HERE, name + ".json")
        try:
            with open(path, encoding="utf-8") as f:
                got = json.load(f)
            self.list = got["requests"]
        except (OSError, ValueError, KeyError) as e:
            raise Wrong(f"{path}: {e}") from None
        self.name, self.by = os.path.basename(path).removesuffix(".json"), got.get("by", "")  # by: who wrote them
        self.folder = os.path.join(os.path.dirname(os.path.abspath(path)), "files")

    def files(self, q):
        """The folder with the files that come with a request: one of its own, or the one they all share."""
        own = os.path.join(self.folder, q["id"])
        return own if os.path.isdir(own) else self.folder


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]
