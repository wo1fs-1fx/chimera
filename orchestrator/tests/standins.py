"""Stand-ins for what these programs talk with: a model's server that says what a test wants, in Ollama's way or in
OpenAI's, and a Chimera of its own (its data, its home, no network) in front of one."""
import atexit
import http.server
import json
import os
import subprocess
import sys
import tempfile
import threading
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import chimera  # noqa: E402

ALONE = '{"title": "", "alone": true, "why": "one small thing"}'


class Model:
    """say(messages, body) gives an answer's words, or an Ollama message with tool_calls."""

    def __init__(self, say, ollama=True, breaks=0):
        self.asked, self.breaks, me = [], breaks, self

        class Answers(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def out(self, body, code=200):
                b = body if isinstance(body, bytes) else json.dumps(body).encode()
                self.send_response(code)
                self.send_header("Content-Length", str(len(b)))
                self.end_headers()
                self.wfile.write(b)

            def do_GET(self):
                got = {"/api/version": {"version": "0.40.21"}, "/api/ps": {"models": []},
                       "/api/tags": {"models": [{"name": "lead:9b", "model": "lead:9b", "size": 6_000_000_000, "digest": "a", "details": {"parameter_size": "9B"}}]}}
                self.out(got[self.path] if ollama and self.path in got else {}, 200 if ollama and self.path in got else 404)

            def do_POST(self):
                b = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                if self.path == "/api/show":
                    return self.out({"capabilities": ["completion", "tools"], "model_info": {"general.architecture": "x", "x.context_length": 131072}})
                if self.path not in ("/api/chat", "/v1/chat/completions"):
                    return self.out({}, 404)
                if not b.get("stream"):  # the small questions Chimera asks beside a reply
                    return self.out({"message": {"role": "assistant", "content": '{"searches": []}'}, "done": True})
                me.asked.append(b)
                said = say(b["messages"], b)
                said = said if isinstance(said, dict) else {"content": said}
                n = len(said.get("content") or "") // 4
                if ollama:
                    lines = [json.dumps({"message": {"role": "assistant", "content": "", **said}, "done": False}), json.dumps({"message": {"role": "assistant", "content": ""}, "done": True, "done_reason": said.pop("why", "stop"), "eval_count": n, "eval_duration": 1000})]
                else:
                    half = len(said["content"]) // 2
                    lines = ["data: " + json.dumps(x) + "\n" for x in (
                        {"choices": [{"delta": {"content": said["content"][:half]}}]}, {"choices": [{"delta": {"content": said["content"][half:]}, "finish_reason": said.get("why", "stop")}]}, {"choices": [], "usage": {"completion_tokens": n}})] + ["data: [DONE]\n"]
                if me.breaks > 0:
                    me.breaks -= 1
                    lines = lines[:1]
                self.out("".join(x + "\n" for x in lines).encode())

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Answers)
        self.url = f"http://127.0.0.1:{self.server.server_address[1]}"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.server.shutdown()
        self.server.server_close()


class App:
    """A Chimera of the test's own, in front of a stand-in model."""

    def __init__(self, program, model, name="Studio"):
        self.dir, self.port, self.name = tempfile.TemporaryDirectory(prefix="orch-app-"), chimera.free_port(), name
        home, data, hardware = (os.path.join(self.dir.name, x) for x in ("home", "data", "hardware.json"))
        os.makedirs(home)
        os.makedirs(data)
        with open(hardware, "w") as f:
            json.dump({"os": "macOS", "os_version": "26.2", "chip": "Apple M4 Max", "ram_gb": 64, "cores": 16}, f)
        with open(os.path.join(data, "config.json"), "w") as f:
            json.dump({"device_id": "dev-" + name.lower(), "device_name": name, "owner": "Robin", "setup_done": True, "auto_join": False, "yours_last": True, "orchestrator": True}, f)
        self.home, self.log = home, open(os.path.join(self.dir.name, "out.log"), "w")
        self.process = subprocess.Popen([program, "--data-dir", data, "--ui-port", str(self.port), "--hub-port", str(chimera.free_port()), "--no-open", "--ollama", model.url], stdout=self.log, stderr=self.log,
                                        env={**os.environ, "HOME": home, "CHIMERA_NO_AUTOPOOL": "1", "CHIMERA_NO_DAEMON": "1", "CHIMERA_SYSINFO": hardware})

    def __enter__(self):
        run = chimera.Running(self.port)
        for _ in range(120):
            try:
                if (run("GET", "/api/state")["ollama"] or {}).get("models"):
                    return run
            except chimera.Wrong:
                pass
            time.sleep(0.25)
        with open(self.log.name) as f:
            raise AssertionError("Chimera didn't come up: " + f.read()[-2000:])

    def __exit__(self, *_):
        self.process.terminate()
        try:
            self.process.wait(20)
        except subprocess.TimeoutExpired:
            self.process.kill()
        self.log.close()
        self.dir.cleanup()


_program, _release = None, None


def program():
    """Chimera's program, built once for all the tests."""
    global _program
    _program = _program or chimera.binary()
    return _program


def release():
    """The same as a release has it, with the orchestrator locked."""
    global _release
    if not _release:
        d = tempfile.TemporaryDirectory(prefix="orch-release-")
        atexit.register(d.cleanup)
        _release = os.path.join(d.name, "chimera")
        subprocess.run([chimera.go(), "build", "-o", _release, "."], cwd=os.path.join(chimera.HERE, "..", "app"), check=True)
    return _release
