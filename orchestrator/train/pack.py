#!/usr/bin/env python3
"""Packs what a rented machine needs to train, and nothing else (see README.md).

    python3 train/pack.py .work/data/first

It looks the examples over once more first and packs nothing if anything is wrong with them. What it makes has the
examples in it, the training program, and machine.py, which says what to do there. It sends nothing anywhere."""
import argparse
import io
import json
import os
import sys
import tarfile

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import data  # noqa: E402


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("folder", help="the examples, from data.py")
    p.add_argument("--out", help="the file to make")
    a = p.parse_args()
    try:
        if wrong := data.look_over(a.folder):
            sys.exit("Nothing was packed:\n" + "\n".join(wrong[:40]))
    except (data.Wrong, OSError, ValueError, KeyError) as e:
        sys.exit(f"Nothing was packed: {a.folder} isn't a finished folder of examples: {e}")
    with open(os.path.join(a.folder, "about.json"), encoding="utf-8") as f:
        about = json.load(f)
    name = f"orchestrator-w{about['words'][0]}"
    out = a.out or os.path.join(a.folder, name + ".tar.gz")
    # (Which requests and runs they're from stays at home, and so does who packed it: a tar has the login name in it otherwise.)
    told = json.dumps({k: about[k] for k in ("words", "models", "train", "valid", "sums")}, indent=1).encode()
    with tarfile.open(out, "w:gz") as tar:
        def put(at, body):
            info = tarfile.TarInfo(f"{name}/{at}")
            info.size, info.mode = len(body), 0o644
            tar.addfile(info, io.BytesIO(body))
        for at in ("machine.py", "train.py", "requirements.txt"):
            with open(os.path.join(HERE, at), "rb") as f:
                put(at, f.read())
        for side in ("train.jsonl", "valid.jsonl"):
            with open(os.path.join(a.folder, side), "rb") as f:
                put("data/" + side, f.read())
        put("data/about.json", told)
    print(f"{out}: {os.path.getsize(out) / 1e6:.1f} MB, {about['train']} examples to learn from and {about['valid']} to check with.\n\n"
          f"Copy it to the machine, and there:\n\n    tar xzf {os.path.basename(out)}\n    cd {name}\n    python3 machine.py ready --price 2.50\n\n(with what the machine costs an hour). That trains nothing yet.")


if __name__ == "__main__":
    main()
