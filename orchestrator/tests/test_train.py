"""The training part, on a made-up model of a few hundred kilobytes and on the processor: no card, nothing downloaded.

What needs more than Python itself is left out unless it's told where that is:
TRAIN_PYTHON    a Python with what train/requirements.txt says (accelerate isn't needed here)
LLAMA_CPP       a folder with llama.cpp's source, of a version that knows Qwen 4
LLAMA_PYTHON    a Python with what its converter needs
LLAMA_SERVER    its llama-server, or InferSSD's inferssd-server
"""
import concurrent.futures
import contextlib
import importlib.util
import io
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import unittest
import urllib.request
from unittest import mock

import chimera
import data

TRAIN = os.path.join(chimera.HERE, "train")
TINY = os.path.join(chimera.HERE, "tests", "tiny.py")
NEEDS = {k: os.environ.get(k, "") for k in ("TRAIN_PYTHON", "LLAMA_CPP", "LLAMA_PYTHON", "LLAMA_SERVER")}
ENV = {**os.environ, "PYTHONDONTWRITEBYTECODE": "1", "OMP_NUM_THREADS": "2", "HF_HUB_OFFLINE": "1", "CUDA_VISIBLE_DEVICES": ""}


def run(python, *args, at=None, fails=False):
    got = subprocess.run([python, *args], cwd=at, env=ENV, capture_output=True, text=True, timeout=120)
    if bool(got.returncode) != fails:
        raise AssertionError(f"{args}\n{got.stdout}\n{got.stderr[-3000:]}")
    return got.stderr.strip().splitlines()[-1] if fails else got.stdout


def at_once(*jobs):
    with concurrent.futures.ThreadPoolExecutor() as pool:
        return [f.result() for f in [pool.submit(j) for j in jobs]]


def read(*path):
    with open(os.path.join(*path), "rb") as f:
        return f.read()


@unittest.skipUnless(NEEDS["TRAIN_PYTHON"], "TRAIN_PYTHON isn't set")
class Training(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.at = tempfile.mkdtemp()
        cls.addClassCleanup(shutil.rmtree, cls.at)
        run(NEEDS["TRAIN_PYTHON"], TINY, "make", cls.at)

    def train(self, *args, **more):
        return run(NEEDS["TRAIN_PYTHON"], os.path.join(TRAIN, "train.py"), *args, at=self.at, **more)

    def test_trying_trains_nothing(self):
        said = self.train("try", "--price", "3")
        self.assertIn("Nothing was trained.", said)
        self.assertIn("12 examples, 3 times over, 4 to a step: 9 steps", said)
        self.assertFalse(os.path.exists(os.path.join(self.at, "trained")))

    def test_stopped_and_gone_on_is_the_same_as_in_one_go(self):
        how = ("--rate", "0.01", "--together", "3", "--rounds", "2", "--looks", "2")
        whole, first = at_once(lambda: self.train("train", "--out", "one", *how), lambda: self.train("train", "--out", "two", "--steps", "3", *how))
        self.assertIn("Done after 8 steps", whole)
        self.assertIn("Stopped after step 3 of 8", first)
        self.assertIn("Going on after step 3", self.train("train", "--out", "two", *how))
        for name in ("best", "last"):
            self.assertEqual(read(self.at, "one", name, "adapter_model.safetensors"), read(self.at, "two", name, "adapter_model.safetensors"))
        looks = [x["valid"] for x in map(json.loads, read(self.at, "one", "log.jsonl").splitlines()) if "valid" in x]
        self.assertLess(looks[-1], looks[0] - 0.2)  # (it learned)
        about = json.loads(read(self.at, "one", "best", "about.json"))
        self.assertEqual((about["words"], about["teachers"]), (1, ["teacher"]))
        self.assertIn("other settings", self.train("train", "--out", "two", "--rate", "0.02", fails=True))

    def test_only_the_last_answer_is_learned(self):
        told = json.loads(run(NEEDS["TRAIN_PYTHON"], TINY, "rows", self.at))
        talk = json.loads(read(self.at, "data", "train.jsonl").splitlines()[4])["messages"]
        self.assertEqual(len(talk), 5)  # (a second try: the first is in what comes before)
        before, answer = told[4]
        self.assertEqual(answer, talk[-1]["content"] + "<|im_end|>")
        self.assertTrue(before.startswith("<|im_start|>system\nReasoning effort is set to off.<|im_end|>\n<|im_start|>system\nYou lead"))
        self.assertTrue(before.endswith("That has no pieces.<|im_end|>\n<|im_start|>assistant\n<think></think>"))

    def test_what_it_wont_learn_from(self):
        for what, at, says in ((b'"Make 1', "changed", "isn't the file it was"), (b"<|im_end|>", "marks", "one of the model's own marks")):
            folder = os.path.join(self.at, at)
            shutil.copytree(os.path.join(self.at, "data"), folder)
            path = os.path.join(folder, "train.jsonl")
            body = read(path).replace(b"You lead", b"You lead " + what, 1)
            with open(path, "wb") as f:
                f.write(body)
            if at == "marks":
                about = json.loads(read(folder, "about.json"))
                about["sums"]["train.jsonl"] = data.sum_of(path)
                with open(os.path.join(folder, "about.json"), "w") as f:
                    json.dump(about, f)
            self.assertIn(says, self.train("try", "--data", at, fails=True))


@unittest.skipUnless(all(NEEDS.values()), "not all of " + ", ".join(NEEDS) + " are set")
class Fitting(unittest.TestCase):
    IDS = [1, 40, 41, 42, 7, 99, 120, 45, 300, 12, 66, 8, 2, 5, 1, 77, 78, 79, 200, 201, 33, 34, 35, 36, 37, 90, 91, 92, 93, 94]

    def ask(self, *args):
        """How sure llama.cpp is of each word after IDS, on the processor."""
        port = chimera.free_port()
        with subprocess.Popen([NEEDS["LLAMA_SERVER"], "--host", "127.0.0.1", "--port", str(port), "-ngl", "0", "--device", "none", "-c", "512", "-t", "2", "-np", "1", "--no-warmup", *args], cwd=self.at, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as it:
            try:
                until = time.monotonic() + 90  # (InferSSD takes a while to start)
                while it.poll() is None and time.monotonic() < until:
                    with contextlib.suppress(OSError):
                        urllib.request.urlopen(f"http://127.0.0.1:{port}/health", timeout=1).close()
                        break
                    time.sleep(0.05)
                body = json.dumps({"prompt": self.IDS, "n_predict": 1, "n_probs": 400, "temperature": 0}).encode()
                with urllib.request.urlopen(urllib.request.Request(f"http://127.0.0.1:{port}/completion", body, {"Content-Type": "application/json"}), timeout=20) as r:
                    return {x["id"]: x["logprob"] for x in json.load(r)["completion_probabilities"][0]["top_logprobs"]}
            finally:
                it.terminate()

    def off(self, got, want):
        self.assertEqual(len(got), len(want))
        return max(abs(p - want[i]) for i, p in got.items())

    def test_the_engine_says_what_the_training_did(self):
        with tempfile.TemporaryDirectory() as self.at:
            tiny, llama = (NEEDS["TRAIN_PYTHON"], TINY), NEEDS["LLAMA_PYTHON"]
            run(*tiny, "make", self.at)
            run(*tiny, "addon", self.at, "add", at=self.at)
            ids = json.dumps(self.IDS)
            plain, taught = at_once(*(lambda add=add: json.loads(run(*tiny, "says", self.at, add, ids, at=self.at)) for add in ("-", "add")))
            self.assertGreater(max(abs(a - b) for a, b in zip(plain, taught)), 0.15)  # (else the rest says nothing)
            model = os.path.join(self.at, "model")
            shutil.copytree(os.path.join(model, "tokenizer-compat"), model, dirs_exist_ok=True)

            def fit(to, out, **more):
                return run(llama, os.path.join(TRAIN, "fit.py"), "add", "--to", to, "--out", out, at=self.at, **more)

            def right(name, first, *how):
                """A GGUF says what the model does, and once the add-on is in it, what the taught one does."""
                run(llama, os.path.join(chimera.HERE, "tests", "tiny_gguf.py"), NEEDS["LLAMA_CPP"], model, os.path.join(self.at, name + ".gguf"), *how)
                fit(first, name + "-taught.gguf")
                for got, want in zip(at_once(lambda: self.ask("-m", first), lambda: self.ask("-m", first.replace(name, name + "-taught"))), (plain, taught)):
                    self.assertLess(self.off(got, want), 0.02)

            at_once(lambda: right("one", "one.gguf", "q8"), lambda: right("three", "three-00001-of-00003.gguf", "apart", "split"))
            self.assertEqual(read(self.at, "one-taught.Modelfile"), b"FROM ./one-taught.gguf\nTEMPLATE {{ .Prompt }}\nRENDERER qwen4\nPARSER qwen4\n")
            self.assertEqual(read(self.at, "three-taught.Modelfile").count(b"FROM ./three-taught-0000"), 3)
            self.assertEqual(read(self.at, "three-taught-00001-of-00003.gguf"), read(self.at, "three-00001-of-00003.gguf"))  # (nothing in it learns)
            already = "has one in it already: orchestrator-w1, trained on Qwen/Qwen4-35B-A3B"
            for to, out, says in (("one-taught.gguf", "x.gguf", already), ("three-taught-00001-of-00003.gguf", "x.gguf", already), ("one.gguf", "one-taught.gguf", "is there already")):
                self.assertIn(says, fit(to, out, fails=True))
            self.assertFalse([n for n in os.listdir(self.at) if n.endswith(".part") or n.startswith("x")])


class Packing(unittest.TestCase):
    def folder(self, at, **more):
        os.makedirs(at)
        about = {"words": [1], "from": ["nightly-runs"], "models": ["teacher"], "requests": 2, "train": 1, "valid": 1, "sums": {}}
        for n, side in enumerate(("train", "valid")):
            talk = [{"role": "system", "content": "You lead."}, {"role": "user", "content": f"# The request\nDraw {n + 3} boats for the harbour page."}, {"role": "assistant", "content": '{"alone": true}'}]
            with open(os.path.join(at, side + ".jsonl"), "w") as f:
                f.write(json.dumps({"messages": talk}) + "\n")
            with open(os.path.join(at, side + ".meta.jsonl"), "w") as f:
                f.write(json.dumps({"id": side, "kind": "plan", "of": ["asks", str(n)], "group": "pictures", "model": "teacher", "tokens": 40}) + "\n")
            about["sums"][side + ".jsonl"] = data.sum_of(os.path.join(at, side + ".jsonl"))
        with open(os.path.join(at, "about.json"), "w") as f:
            json.dump({**about, **more}, f)
        return at

    def test_only_whats_needed_goes_out(self):
        with tempfile.TemporaryDirectory() as t:
            at = self.folder(os.path.join(t, "data"))
            run(sys.executable, os.path.join(TRAIN, "pack.py"), at)
            with tarfile.open(os.path.join(at, "orchestrator-w1.tar.gz")) as tar:
                self.assertEqual(sorted(tar.getnames()), ["orchestrator-w1/" + n for n in ("data/about.json", "data/train.jsonl", "data/valid.jsonl", "machine.py", "requirements.txt", "train.py")])
                self.assertEqual({(i.uname, i.gname, i.uid) for i in tar.getmembers()}, {("", "", 0)})
                self.assertNotIn(b"nightly", tar.extractfile("orchestrator-w1/data/about.json").read())
            changed = read(at, "train.jsonl").replace(b"3 boats", b"5 boats")
            with open(os.path.join(at, "train.jsonl"), "wb") as f:
                f.write(changed)
            self.assertIn("train.jsonl was changed after it was made", run(sys.executable, os.path.join(TRAIN, "pack.py"), at, fails=True))

    def test_the_rented_machine(self):
        with tempfile.TemporaryDirectory() as t:
            t = os.path.realpath(t)
            shutil.copy(os.path.join(TRAIN, "machine.py"), t)
            spec = importlib.util.spec_from_file_location("machine", os.path.join(t, "machine.py"))
            m = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(m)
            os.makedirs(os.path.join(t, ".venv", "bin"))
            for name, does in (("python", 'case "$*" in "-c "*) [ ! -f no-cuda ] && exit 0; echo "No CUDA GPUs are available"; exit 1;; *"train.py train"*) while [ ! -f stop ]; do sleep 0.05; done; mkdir -p trained/best; echo x > trained/best/a; echo y > trained/log.jsonl; echo Done;; esac'), ("hf", "mkdir -p model")):
                path = os.path.join(t, ".venv", "bin", name)
                with open(path, "w") as f:
                    f.write(f'#!/bin/sh\necho "{name} $*" | cut -c1-120 >> did.txt\n{does}\n')
                os.chmod(path, 0o755)

            def ready(card, driver, *args):
                """machine.py ready on a machine with such a card and driver."""
                out, was = io.StringIO(), os.getcwd()
                try:
                    with contextlib.redirect_stdout(out), mock.patch.object(sys, "argv", ["machine.py", "ready", *args]), mock.patch.object(m.shutil, "disk_usage", return_value=mock.Mock(free=500 * 10**9)), \
                            mock.patch.object(m, "memory", return_value=128), mock.patch.object(m, "cards", return_value=(card, driver)):
                        m.main()
                except SystemExit as e:
                    out.write(str(e))
                finally:
                    os.chdir(was)
                return out.getvalue()

            def say(what):
                got = subprocess.run([sys.executable, os.path.join(t, "machine.py"), what], capture_output=True, text=True, timeout=30)
                return got.stdout + got.stderr

            for card, driver, needs in ((47, 595, "47 GB in the cards: it needs 90"), (95, 570, "driver 570 for them: it needs 580"), (0, 0, "0 GB in the cards")):
                said = ready(card, driver)
                self.assertIn(needs, said)
                self.assertIn("won't do. Nothing was downloaded.", said)
            self.assertFalse(os.path.exists(os.path.join(t, "did.txt")))
            open(os.path.join(t, "no-cuda"), "w").close()
            self.assertIn("The model wasn't downloaded.", ready(95, 580))
            self.assertNotIn(b"hf ", read(t, "did.txt"))
            for name in ("no-cuda", "did.txt"):
                os.remove(os.path.join(t, name))
            self.assertIn("The model isn't here yet", say("train"))
            self.assertIn("To train:", ready(95, 580, "--price", "2.5", "--rounds", "2"))
            did = read(t, "did.txt").decode().splitlines()
            self.assertIn("python -c import torch", did.pop(1))
            self.assertEqual(did, ["python -m pip install -q -r requirements.txt", f"hf download {m.MODEL} --revision {m.REVISION} --local-dir model", "python train.py try --price 2.5 --rounds 2"])
            self.assertEqual(read(t, "model", "FROM").decode(), f"{m.MODEL} {m.REVISION}\n")
            for said, cards in (("97887, 580.95.05\n97887, 595.12\n", (190, 580)), ("", (0, 0)), ("No devices were found\n", (0, 0))):
                with mock.patch.object(m.subprocess, "run", return_value=mock.Mock(stdout=said)):
                    self.assertEqual(m.cards(), cards)
            self.assertIn("It's training now", say("train"))
            for what, says in (("train", "It's training already"), ("look", "It's training."), ("pack", "It's still training")):
                self.assertIn(says, say(what))
            open(os.path.join(t, "stop"), "w").close()
            for _ in range(200):
                if "It isn't training now" in (said := say("look")):
                    break
                time.sleep(0.05)
            self.assertIn("Done", said)
            self.assertIn("Then switch this machine off", say("pack"))
            with tarfile.open(os.path.join(t, "add-on.tar.gz")) as tar:
                self.assertEqual(sorted(tar.getnames()), ["add-on", "add-on/a", "add-on/log.jsonl"])


if __name__ == "__main__":
    unittest.main()
