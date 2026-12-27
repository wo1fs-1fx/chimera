#!/usr/bin/env python3
"""Works a trained add-on into a GGUF of the same model (see README.md). It runs nothing, and leaves that GGUF as it is.

    python fit.py add-on --to Qwen4-IQ3.gguf --out orchestrator-w1-iq3.gguf

What comes of it is a model like any other, for InferSSD, llama.cpp and Ollama. The parts that learned have eight bits in it,
so that what they learned isn't rounded away again; all the rest is copied byte for byte.

It needs a Python with gguf, numpy and safetensors."""
import argparse
import json
import math
import os
import re
import shutil
import struct
import sys

import gguf
import numpy as np
from safetensors.numpy import load_file

PART = re.compile(r"base_model\.model\.model\.language_model\.layers\.(\d+)\.(?:self_attn|linear_attn)\.(\w+)\.lora_([AB])\.weight")
NAMES = {"q_proj": "attn_q", "k_proj": "attn_k", "v_proj": "attn_v", "o_proj": "attn_output", "in_proj_qkv": "attn_qkv", "in_proj_z": "attn_gate", "out_proj": "ssm_out"}
MARK = "chimera.orchestrator"  # says in a GGUF that an add-on is already in it
T = gguf.GGMLQuantizationType


class Stop(Exception):
    """Something the person has to know, in a sentence."""


# ---------- what was learned ----------

def learned(folder):
    """What an add-on changes, by the name each part has in a GGUF: pairs of small tables, whose products are added to it,
    one below the other."""
    with open(os.path.join(folder, "adapter_config.json"), encoding="utf-8") as f:
        how = json.load(f)
    with open(os.path.join(folder, "model.json"), encoding="utf-8") as f:
        text = json.load(f)["text_config"]
    halves, out = {}, {}
    for name, t in load_file(os.path.join(folder, "adapter_model.safetensors")).items():
        m = PART.fullmatch(name)
        if not m or m[2] not in NAMES:
            raise Stop(f"{name} is trained too, and this can't put it into a GGUF")
        halves.setdefault((int(m[1]), m[2]), {})[m[3]] = t.astype(np.float32)
    # A GGUF has the heads for values in another order than the weights: first every group's first, then every group's second.
    keys, values, size = text["linear_num_key_heads"], text["linear_num_value_heads"], text["linear_value_head_dim"]
    order = np.arange(values * size).reshape(keys, values // keys, size).transpose(1, 0, 2).reshape(-1)
    before = 2 * keys * text["linear_key_head_dim"]  # (what asks and what's asked for come before the values, and keep theirs)
    for (layer, part), h in sorted(halves.items()):
        down, up = h["A"], h["B"] * (how["lora_alpha"] / how["r"])
        if part == "in_proj_qkv":
            up = np.concatenate([up[:before], up[before:][order]])
        elif part == "in_proj_z":
            up = up[order]
        elif part == "out_proj":
            down = down[:, order]
        out[f"blk.{layer}.{NAMES[part]}.weight"] = [(down, up)]
    return out


def fitted(changes, have):
    """The same for a GGUF with these tensors. Newer ones have two of the parts as one, since both read the same thing."""
    changes = dict(changes)
    for name in [n for n in have if n.endswith(".attn_qkv_gate.weight")]:
        both = [name.replace("attn_qkv_gate", n) for n in ("attn_qkv", "attn_gate")]
        if all(n in changes for n in both):
            changes[name] = changes.pop(both[0]) + changes.pop(both[1])
    for name, pairs in changes.items():
        if have.get(name) != (pairs[0][0].shape[1], sum(len(up) for _, up in pairs)):
            raise Stop(f"{name} is {'of another size in' if name in have else 'missing from'} the GGUF: it isn't of the model this was trained on, or not all of it")
    return changes


# ---------- the GGUF ----------

def files_of(given):
    """All parts of a GGUF, by its first one's name or as they're given."""
    m = re.fullmatch(r"(.*)-00001-of-(\d{5})\.gguf", given[0])
    return [f"{m[1]}-{i:05}-of-{m[2]}.gguf" for i in range(1, int(m[2]) + 1)] if m and len(given) == 1 else given


def says(reader, key):
    f = reader.fields.get(key)
    return f.contents() if f else None


def kept_as(kind):
    return kind if kind in (T.F32, T.F16, T.BF16, T.Q8_0) else T.Q8_0


def bytes_of(shape, kind):
    each, size = gguf.GGML_QUANT_SIZES[kind]
    return math.prod(shape) // each * size


def write(src, dst, reader, changes, mark):
    """Copies a GGUF, byte for byte but for the tensors in changes and the mark."""
    string = lambda s: struct.pack("<Q", len(s.encode())) + s.encode()
    round_up = lambda n: -(-n // reader.alignment) * reader.alignment
    kinds = {t.name: kept_as(t.tensor_type) if t.name in changes else t.tensor_type for t in reader.tensors}
    infos, at = b"", 0
    for t in reader.tensors:
        shape = [int(n) for n in t.shape]
        infos += string(t.name) + struct.pack(f"<I{len(shape)}QIQ", len(shape), *shape, kinds[t.name], at)
        at = round_up(at + (bytes_of(shape, kinds[t.name]) if t.name in changes else int(t.n_bytes)))
    if shutil.disk_usage(os.path.dirname(os.path.abspath(dst))).free < at + 2**30:
        raise Stop(f"there's no room for it: it needs {at / 1e9:.0f} GB")
    with open(src, "rb") as f, open(dst, "wb") as g:
        magic, version, tensors, told = struct.unpack("<4sIQQ", f.read(24))
        g.write(struct.pack("<4sIQQ", magic, version, tensors, told + 1) + f.read(reader.tensors[0].field.offset - 24))
        g.write(string(MARK) + struct.pack("<I", gguf.GGUFValueType.STRING) + string(mark) + infos)
        g.write(bytes(round_up(g.tell()) - g.tell()))
        for t in reader.tensors:
            if t.name in changes:
                more = np.concatenate([up @ down for down, up in changes[t.name]])
                g.write(gguf.quants.quantize(gguf.quants.dequantize(t.data, t.tensor_type).reshape(more.shape) + more, kinds[t.name]).tobytes())
            else:
                f.seek(t.data_offset)
                left = int(t.n_bytes)
                while left:
                    some = f.read(min(left, 1 << 26))
                    if not some:
                        raise Stop(f"{src} ends too early: it isn't whole")
                    g.write(some)
                    left -= len(some)
            g.write(bytes(round_up(g.tell()) - g.tell()))


def same(src, dst):
    """The same file under another name; where that can't be, a copy."""
    try:
        os.link(os.path.realpath(src), dst)
    except OSError:
        shutil.copyfile(src, dst)


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("folder", help="the add-on, as train.py wrote it")
    p.add_argument("--to", nargs="+", required=True, help="the GGUF; one in several files: its first, or all of them in order")
    p.add_argument("--out", required=True)
    a = p.parse_args()
    try:
        with open(os.path.join(a.folder, "about.json"), encoding="utf-8") as f:
            about = json.load(f)
        name = f"orchestrator-w{about['words']}"
        files = files_of(a.to)
        outs = [a.out] if len(files) == 1 else [f"{a.out.removesuffix('.gguf')}-{i:05}-of-{len(files):05}.gguf" for i in range(1, len(files) + 1)]
        if there := next((o for o in outs if os.path.exists(o)), ""):
            raise Stop(f"{there} is there already")
        readers = [gguf.GGUFReader(f) for f in files]
        first = readers[0]
        if says(first, "general.architecture") != "qwen4exp":
            raise Stop(f"{files[0]} is of {says(first, 'general.architecture')}, not of Qwen 4")
        if old := next((m for r in readers if (m := says(r, MARK))), ""):
            raise Stop(f"{files[0]} has one in it already: {old}")
        changes = fitted(learned(a.folder), {t.name: tuple(int(n) for n in t.shape) for r in readers for t in r.tensors})
        parts = [o + ".part" for o in outs]
        try:
            for src, part, r in zip(files, parts, readers):
                mine = {t.name: changes[t.name] for t in r.tensors if t.name in changes}
                if mine:
                    write(src, part, r, mine, f"{name}, trained on {about['model']} {about['revision']}".strip())
                else:  # (the table has a file of its own in some)
                    same(src, part)
            for part, o in zip(parts, outs):
                os.rename(part, o)
        finally:
            for part in parts:
                if os.path.exists(part):
                    os.remove(part)
        print(f"{len(changes)} parts of it changed. " + ", ".join(outs) + f": {sum(map(os.path.getsize, outs)) / 1e9:.2f} GB")
        print(f"It was trained on {about['model']}; this GGUF calls itself {says(first, 'general.name')}. If that's another make of it, measure it before you count on it.")
        made = a.out.removesuffix(".gguf") + ".Modelfile"
        with open(made, "w", encoding="utf-8") as f:
            f.write("".join(f"FROM ./{os.path.basename(o)}\n" for o in outs) + "TEMPLATE {{ .Prompt }}\nRENDERER qwen4\nPARSER qwen4\n")
        size = os.path.basename(a.out).removesuffix(".gguf").removeprefix(name).strip("-") or "own"
        print(f"An engine in Chimera that serves it is known as one that leads by its id: {name}-{size}\n"
              f"For Ollama, in the folder it's in: ollama create orchestrator:w{about['words']}-{size} -f {os.path.basename(made)}")
    except (Stop, OSError) as e:
        sys.exit(f"{e}")


if __name__ == "__main__":
    main()
