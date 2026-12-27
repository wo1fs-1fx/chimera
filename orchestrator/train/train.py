#!/usr/bin/env python3
"""Teaches Qwen 4 to lead, on a rented machine with an NVIDIA card (see README.md). What comes of it is a small add-on
(a LoRA, about 60 MB); the model itself isn't changed.

    python train.py try --price 2.50
    python train.py train

try trains nothing. It puts the longest example and a middling one through the model and says how much of the card they
took, for how long, and what the whole would take. train does it: it goes on where it was stopped, keeps the add-on that
did best on the examples it isn't trained on, and ends early once more of it only makes that worse."""
import argparse
import collections
import hashlib
import json
import math
import os
import random
import re
import shutil
import sys
import time

import torch
from safetensors.torch import load_file, save_file
from torch.nn import functional as F
from torch.utils.checkpoint import checkpoint

# What learns: how the model attends, in every layer. Its experts, its eyes and its table stay as they are, so InferSSD
# can go on reading them from the drive, and the add-on fits any smaller version of the same model.
PARTS = re.compile(r"model\.language_model\.layers\.\d+\.(?:self_attn\.[qkvo]_proj|linear_attn\.(?:in_proj_qkv|in_proj_z|out_proj))")
TABLE = "ple.ple_embedding.ngram_embedding.weight"  # 41 of the model's 112 GB, only ever looked things up in
END = "<|im_end|>"
SIDES = {"down": "lora_A", "up": "lora_B"}
Row = collections.namedtuple("Row", "before answer")


class Stop(Exception):
    """Something the person has to know, in a sentence."""


# ---------- what it learns from ----------

def tokenizer_of(folder):
    from transformers import AutoTokenizer
    plain = os.path.join(folder, "tokenizer-compat")  # (the one beside the weights runs code of its own)
    return AutoTokenizer.from_pretrained(plain if os.path.isdir(plain) else folder)


def row_of(tok, talk):
    """A talk as the model will see it: all that comes before its last answer, and that answer, which is what's learned.
    It's written as it will be asked for in Chimera: without thinking."""
    for x in talk:
        if mark := next((t for t in tok.get_added_vocab() if t in x["content"]), ""):
            raise Stop(f"it has one of the model's own marks in its text: {mark}")
    before = tok.apply_chat_template(talk[:-1], tokenize=False, add_generation_prompt=True, enable_thinking=False)
    whole = tok.apply_chat_template(talk, tokenize=False, enable_thinking=False)
    answer = talk[-1]["content"].strip() + END
    if whole.rstrip("\n") != before + answer:
        raise Stop("the model's template writes it in another way than it would be asked for")
    return Row(*(tok(t, add_special_tokens=False)["input_ids"] for t in (before, answer)))


def rows_of(folder, side, tok):
    path = os.path.join(folder, side + ".jsonl")
    with open(path, "rb") as f:
        whole = f.read()
    with open(os.path.join(folder, "about.json"), encoding="utf-8") as f:
        if hashlib.sha256(whole).hexdigest() != json.load(f)["sums"][side + ".jsonl"]:
            raise Stop(f"{path} isn't the file it was when it was made: bring it over again")
    out = []
    for n, line in enumerate(whole.decode("utf-8").splitlines(), 1):
        try:
            out.append(row_of(tok, json.loads(line)["messages"]))
        except Stop as e:
            raise Stop(f"{path}, line {n}: {e}") from None
    if not out:
        raise Stop(f"{path} is empty")
    return out


# ---------- the model and what is added ----------

class Lora(torch.nn.Module):
    """A part of the model with something small beside it that learns. The small part is worked out in full precision; the
    model stays in the half it's published in."""

    def __init__(self, part, rank, alpha):
        super().__init__()
        self.part, self.by = part, alpha / rank
        like = {"device": part.weight.device, "dtype": torch.float32}
        self.down = torch.nn.Parameter(torch.empty(rank, part.in_features, **like))
        self.up = torch.nn.Parameter(torch.zeros(part.out_features, rank, **like))  # (nothing is added before it learns)
        torch.nn.init.kaiming_uniform_(self.down, a=math.sqrt(5))

    def forward(self, x):
        said = self.part(x)
        return said + (F.linear(F.linear(x.float(), self.down), self.up) * self.by).to(said.dtype)


def teachable(model, rank, alpha):
    """Freezes the model and puts what learns beside its parts; gives those by name."""
    model.requires_grad_(False)
    parts = {}
    for name in [n for n, _ in model.named_modules() if PARTS.fullmatch(n)]:
        at, _, last = name.rpartition(".")
        parts[name] = Lora(model.get_submodule(name), rank, alpha)
        setattr(model.get_submodule(at), last, parts[name])
    if not parts:
        raise Stop("this isn't a Qwen 4 model: none of the parts that learn are in it")
    return parts


def places(folder, cards):
    """Which card each part of the model goes on, the layers evenly. The table is left out, so it stays in ordinary memory
    and is looked up there."""
    from transformers import AutoConfig, Qwen4MoeForConditionalGeneration
    with torch.device("meta"):
        layers = Qwen4MoeForConditionalGeneration(AutoConfig.from_pretrained(folder)).model.language_model.layers
    text, last = "model.language_model.", cards - 1
    at = {"model.visual": 0, text + "embed_tokens": 0, text + "rotary_emb": 0, text + "hyper_connection_mixer": last, "lm_head": last}
    for i, layer in enumerate(layers):
        name, card = f"{text}layers.{i}", i * cards // len(layers)
        inside = [t for t, _ in (*layer.named_parameters(), *layer.named_buffers())]
        at.update({f"{name}.{t}": card for t in inside if t != TABLE} if TABLE in inside else {name: card})
    return at


def open_model(folder):
    from transformers import Qwen4MoeForConditionalGeneration
    cards = torch.cuda.device_count()
    model, told = Qwen4MoeForConditionalGeneration.from_pretrained(
        folder, dtype=torch.bfloat16, output_loading_info=True, **({"device_map": places(folder, cards)} if cards else {}))
    if told["missing_keys"] or told["mismatched_keys"]:
        raise Stop(f"the model in {folder} isn't whole: {len(told['missing_keys'])} of its parts are missing")
    model.activation_checkpointing_enable({"use_reentrant": False})  # (each layer is worked out twice, and kept in memory once)
    model.train()  # (it has nothing left to chance in it; this only switches the line above on)
    return model


def loss_of(model, row):
    """How far off the model is over a whole answer, a token at a time added up. What comes before the answer isn't learned:
    in a second try that's a plan with mistakes in it."""
    ids = torch.tensor([row.before + row.answer], device=model.get_input_embeddings().weight.device)
    states = model.model(input_ids=ids, use_cache=False).last_hidden_state[0, len(row.before) - 1:-1]
    right, off = ids[0, len(row.before):], 0.0

    def some(states, right):  # (all 248,320 words weighed for every token at once would take gigabytes)
        said = model.lm_head(states).float()
        return F.cross_entropy(said, right.to(said.device), reduction="sum")

    for a in range(0, len(right), 512):
        off = off + checkpoint(some, states[a:a + 512], right[a:a + 512], use_reentrant=False)
    return off


@torch.no_grad()
def look(model, rows):
    return sum(float(loss_of(model, r)) for r in rows) / sum(len(r.answer) for r in rows)


# ---------- keeping it ----------

def put(folder, write):
    """Writes a folder whole or not at all: a rented machine can go away at any moment."""
    new, old = folder + ".new", folder + ".old"
    for f in (new, old):
        shutil.rmtree(f, ignore_errors=True)
    os.makedirs(new)
    write(new)
    if os.path.isdir(folder):
        os.rename(folder, old)
    os.rename(new, folder)
    shutil.rmtree(old, ignore_errors=True)


def write_addon(folder, parts, run, model):
    """As peft writes one, with all that's known of how it was made, and what the model looks like: fit.py reads that."""
    save_file({f"base_model.model.{name}.{theirs}.weight": getattr(p, ours).detach().cpu().contiguous() for name, p in parts.items() for ours, theirs in SIDES.items()},
              os.path.join(folder, "adapter_model.safetensors"))
    with open(os.path.join(folder, "adapter_config.json"), "w", encoding="utf-8") as f:
        json.dump({"peft_type": "LORA", "task_type": "CAUSAL_LM", "base_model_name_or_path": run["model"], "revision": run["revision"], "r": run["how"]["rank"], "lora_alpha": run["how"]["alpha"],
                   "target_modules": PARTS.pattern, "lora_dropout": 0.0, "bias": "none", "fan_in_fan_out": False, "init_lora_weights": True, "inference_mode": True}, f, indent=1)
    with open(os.path.join(folder, "about.json"), "w", encoding="utf-8") as f:
        json.dump(run, f, indent=1)
    shutil.copy(os.path.join(model, "config.json"), os.path.join(folder, "model.json"))


def read_addon(folder, parts):
    got = load_file(os.path.join(folder, "adapter_model.safetensors"))
    with torch.no_grad():
        for name, p in parts.items():
            for ours, theirs in SIDES.items():
                getattr(p, ours).copy_(got.pop(f"base_model.model.{name}.{theirs}.weight"))
    if got:
        raise Stop(f"{folder} has more in it than this model has parts for")


# ---------- the two commands ----------

def ready(a):
    """The examples, and what's known of them and the model."""
    tok = tokenizer_of(a.model)
    rows = {side: rows_of(a.data, side, tok) for side in ("train", "valid")}
    with open(os.path.join(a.data, "about.json"), encoding="utf-8") as f:
        about = json.load(f)
    if len(about["words"]) != 1:
        raise Stop("the examples are of more than one version of Chimera's words")
    try:
        with open(os.path.join(a.model, "FROM"), encoding="utf-8") as f:  # (machine.py writes it once all of the model is there)
            name, revision = f.read().split()
    except (OSError, ValueError):
        name, revision = os.path.abspath(a.model), ""
    how = {k: getattr(a, k) for k in ("rank", "alpha", "rate", "rounds", "together", "looks", "patience", "seed")}
    return rows, {"words": about["words"][0], "model": name, "revision": revision, "teachers": about["models"], "sums": about["sums"], "how": how}


def steps_of(rows, how):
    """How many steps a round takes, how many there are, and after how many it's looked at how it does."""
    each = math.ceil(len(rows["train"]) / how["together"])
    return each, each * how["rounds"], max(1, each // how["looks"])


def try_it(a):
    rows, run = ready(a)
    model = open_model(a.model)
    parts = teachable(model, a.rank, a.alpha)
    size = lambda r: len(r.before) + len(r.answer)
    ordered = sorted(rows["train"] + rows["valid"], key=size)
    short, middling, longest = ordered[0], ordered[len(ordered) // 2], ordered[-1]
    cards, took, off = range(torch.cuda.device_count()), {}, 0.0
    for row in (short, longest, middling):  # (the first is only to warm up)
        for c in cards:
            torch.cuda.synchronize(c)
        began = time.monotonic()
        loss = loss_of(model, row)
        loss.backward()
        for c in cards:
            torch.cuda.synchronize(c)
        took[size(row)], off = time.monotonic() - began, float(loss.detach()) / len(row.answer)
        if deaf := [n for n, p in parts.items() if p.up.grad is None or not p.up.grad.isfinite().all() or not p.up.grad.any()]:
            raise Stop(f"{len(deaf)} of the {len(parts)} parts that learn got nothing to learn from, {deaf[0]} for one: don't train like this")
        for p in parts.values():
            p.zero_grad()
    print(f"\nThe longest example has {size(longest):,} tokens, {len(longest.answer):,} of them the answer; a middling one {size(middling):,}. "
          f"The model is {off:.2f} off a token before it learns anything; one that only guesses would be {math.log(model.lm_head.weight.shape[0]):.1f} off.")
    for c in cards:
        whole = torch.cuda.get_device_properties(c).total_memory
        most = torch.cuda.max_memory_reserved(c)
        print(f"Card {c}: at most {most / 2**30:.0f} of its {whole / 2**30:.0f} GB in use." + (" That's close: a longer example would not fit." if most > 0.95 * whole else ""))
    a_token = max(took[size(r)] / size(r) for r in (longest, middling))
    each, steps, every = steps_of(rows, run["how"])
    learned, looked = (sum(map(size, rows[side])) for side in ("train", "valid"))
    hours = a_token * (learned * a.rounds + looked * (steps // every + 1) / 3) / 3600  # (looking takes about a third of learning)
    print(f"They took {took[size(longest)]:.1f} and {took[size(middling)]:.1f} seconds.\n"
          f"{len(rows['train']):,} examples, {a.rounds} times over, {a.together} to a step: {steps:,} steps, about {hours:.1f} hours" + (f", about {hours * a.price:,.0f} at {a.price:g} an hour" if a.price else "") + ". It may end earlier.\n"
          "Nothing was trained.")


def train(a):
    rows, run = ready(a)
    each, steps, every = steps_of(rows, run["how"])
    last, best, log = (os.path.join(a.out, n) for n in ("last", "best", "log.jsonl"))
    if not os.path.isdir(last) and os.path.isdir(last + ".old"):  # (it went away between two names)
        os.rename(last + ".old", last)
    going_on = os.path.isdir(last)
    if going_on:
        with open(os.path.join(last, "about.json"), encoding="utf-8") as f:
            if json.load(f) != run:
                raise Stop(f"{a.out} holds a run with other examples, another model or other settings: give another --out, or the same ones again")
    os.makedirs(a.out, exist_ok=True)
    torch.manual_seed(a.seed)
    model = open_model(a.model)
    parts = teachable(model, a.rank, a.alpha)
    learns = [p for n in sorted(parts) for p in (parts[n].down, parts[n].up)]
    by = torch.optim.AdamW(learns, lr=a.rate, weight_decay=0.0)
    at = {"step": 0, "best": None, "worse": 0, "first": None}
    if going_on:
        read_addon(last, parts)
        kept = torch.load(os.path.join(last, "state.pt"), map_location="cpu", weights_only=True)
        by.load_state_dict(kept["by"])
        at = kept["at"]
        print(f"Going on after step {at['step']}.")

    def note(**what):
        with open(log, "a", encoding="utf-8") as f:
            f.write(json.dumps({"step": at["step"], **what}) + "\n")

    def keep():
        put(last, lambda f: (write_addon(f, parts, run, a.model), torch.save({"by": by.state_dict(), "at": at}, os.path.join(f, "state.pt"))))

    def judge():
        """Looks at how it does on what it isn't trained on; whether to go on."""
        off = look(model, rows["valid"])
        better = at["best"] is None or off < at["best"]
        at.update(best=off if better else at["best"], worse=0 if better else at["worse"] + 1, first=off if at["first"] is None else at["first"])
        note(valid=off)
        print(f"step {at['step']} of {steps}: {off:.4f} off on what it isn't trained on" + (", the best so far" if better and at["step"] else ""), flush=True)
        if better:
            put(best, lambda f: write_addon(f, parts, run, a.model))
        keep()
        return at["worse"] < a.patience

    go = at["worse"] < a.patience and (at["first"] is not None or judge())
    warm, until, saved = max(1, round(steps * 0.05)), min(steps, at["step"] + a.steps) if a.steps else steps, time.monotonic()
    while go and at["step"] < until:
        step, began = at["step"], time.monotonic()
        order = list(range(len(rows["train"])))
        random.Random(f"{a.seed} {step // each}").shuffle(order)
        some = [rows["train"][i] for i in order[step % each * a.together:][:a.together]]
        rate = a.rate * min(1, (step + 1) / warm) * (0.55 + 0.45 * math.cos(math.pi * step / steps))
        for group in by.param_groups:
            group["lr"] = rate
        tokens, off = sum(len(r.answer) for r in some), 0.0
        for r in some:
            loss = loss_of(model, r) / tokens
            loss.backward()
            off += float(loss.detach())
        steep = float(torch.nn.utils.clip_grad_norm_(learns, 1.0))
        if not math.isfinite(off + steep):
            raise Stop(f"step {step + 1} came to no number: nothing of it was kept; start again with a lower --rate and another --out")
        by.step()
        by.zero_grad()
        at["step"] += 1
        note(off=off, steep=steep, rate=rate, secs=round(time.monotonic() - began, 2))
        if at["step"] % every == 0 or at["step"] == steps:
            go, saved = judge(), time.monotonic()
        elif time.monotonic() - saved > 600:
            keep()
            saved = time.monotonic()
    keep()
    if go and at["step"] < steps:
        print(f"Stopped after step {at['step']} of {steps}. The same command goes on from here.")
        return
    print(f"\nDone after {at['step']} steps. On what it wasn't trained on it was {at['first']:.4f} off before and {at['best']:.4f} at its best.")
    print(f"Bring {best} home: that's the add-on. " + ("" if at["best"] < at["first"] else "It learned nothing that helps, though: it's no better than the model by itself."))


def main(args=None):
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="do", required=True)
    for name in ("try", "train"):
        s = sub.add_parser(name, formatter_class=argparse.ArgumentDefaultsHelpFormatter)
        s.add_argument("--model", default="model", help="the folder with the whole model")
        s.add_argument("--data", default="data", help="the folder from data.py")
        s.add_argument("--rank", type=int, default=16, help="how much the add-on can hold")
        s.add_argument("--alpha", type=int, default=32, help="how much what it holds weighs")
        s.add_argument("--rate", type=float, default=1e-4, help="how fast it learns")
        s.add_argument("--rounds", type=int, default=3, help="how often it sees every example, at most")
        s.add_argument("--together", type=int, default=4, help="examples to a step")
        s.add_argument("--looks", type=int, default=4, help="how often a round it's looked at how it does")
        s.add_argument("--patience", type=int, default=3, help="looks in a row that were no better before it ends")
        s.add_argument("--seed", type=int, default=1, help="another one gives another order")
        if name == "try":
            s.add_argument("--price", type=float, default=0, help="what the machine costs an hour")
        else:
            s.add_argument("--out", default="trained", help="where it goes")
            s.add_argument("--steps", type=int, default=0, help="no more than this many now (0: to the end)")
    a = p.parse_args(args)
    try:
        {"try": try_it, "train": train}[a.do](a)
    except Stop as e:
        sys.exit(f"{e}")
    except torch.OutOfMemoryError as e:
        sys.exit(f"It doesn't fit on this machine's cards: rent one with more memory, or two.\n{e}")


if __name__ == "__main__":
    main()
