#!/usr/bin/env python3
"""What to do on a rented machine, in the folder that pack.py's file was unpacked to (see README.md). In this order:

    python3 machine.py ready --price 2.50   looks whether the machine will do, gets the packages and the model (114 GB),
                                            and tries the longest example. It says what training would take; nothing is trained
    python3 machine.py train                trains, also with the window closed. Said again, it goes on where it stopped
    python3 machine.py look                 how far it is
    python3 machine.py pack                 packs the add-on, to bring it home. Then switch the machine off: it costs until then
"""
import argparse
import fcntl
import os
import shutil
import subprocess
import sys
import tarfile

DRIVER = 580  # what the PyTorch in requirements.txt needs, which comes with CUDA 13
MODEL, REVISION = "Qwen/Qwen4-35B-A3B", "c93e56b88723044caa5fb44d752795e41f7a0cc8"  # Apache 2.0, as published on December 8, 2026
HERE = os.path.dirname(os.path.abspath(__file__))
PYTHON = os.path.join(".venv", "bin", "python")
ENV = {**os.environ, "HF_HUB_DISABLE_TELEMETRY": "1", "PYTORCH_ALLOC_CONF": "expandable_segments:True"}  # (examples of many lengths leave holes in a card's memory otherwise)


def run(*args):
    if subprocess.run(args, env=ENV).returncode:
        sys.exit(f"That didn't work: {' '.join(args)}")


def memory():
    """The ordinary memory we may use, in GB. In a container that can be less than the machine has."""
    most = os.sysconf("SC_PAGE_SIZE") * os.sysconf("SC_PHYS_PAGES")
    for path in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        try:
            with open(path) as f:
                most = min(most, int(f.read()))
        except (OSError, ValueError):
            pass
    return most >> 30


def cards():
    """The memory of all NVIDIA cards together, in GB, and the version of their driver."""
    try:
        said = subprocess.run(["nvidia-smi", "--query-gpu=memory.total,driver_version", "--format=csv,noheader,nounits"], capture_output=True, text=True).stdout
        each = [line.split(",") for line in said.splitlines() if line.strip()]
        return sum(int(size) >> 10 for size, _ in each), min(int(version.split(".")[0]) for _, version in each)
    except (OSError, ValueError):
        return 0, 0


def hold():
    """A hold on this folder, which the training keeps for as long as it runs. None while it does."""
    f = open("trained.lock", "w")
    try:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        return f
    except OSError:
        f.close()
        return None


def training():
    f = hold()
    if f:
        f.close()
    return not f


def ready(a):
    here = os.path.isfile(os.path.join("model", "FROM"))
    room, driver = cards()
    needs = [("{} GB in the cards", room, 90), ("driver {} for them", driver, DRIVER), ("{} GB of ordinary memory", memory(), 60), ("{} GB free on the drive", shutil.disk_usage(".").free // 10**9, 20 if here else 140)]
    for what, has, need in needs:
        print(what.format(has) + ("" if has >= need else f": it needs {need}"))
    if any(has < need for _, has, need in needs):
        sys.exit("This machine won't do. Nothing was downloaded.")
    if not os.path.isfile(PYTHON):
        run(sys.executable, "-m", "venv", ".venv")
    run(PYTHON, "-m", "pip", "install", "-q", "-r", "requirements.txt")
    if subprocess.run([PYTHON, "-c", "import torch; n = torch.cuda.device_count(); assert n and all(torch.ones(9, device=i).sum() == 9 for i in range(n))"], env=ENV).returncode:
        sys.exit("PyTorch can't use the cards here; what it says stands above." + ("" if here else " The model wasn't downloaded."))
    if not here:
        run(os.path.join(".venv", "bin", "hf"), "download", MODEL, "--revision", REVISION, "--local-dir", "model")
        with open(os.path.join("model", "FROM"), "w") as f:  # (written last: with it there, all of the model is)
            f.write(f"{MODEL} {REVISION}\n")
    run(PYTHON, "train.py", "try", "--price", str(a.price), *a.more)
    print("\nTo train: python3 machine.py train")


def train(a):
    if not os.path.isfile(os.path.join("model", "FROM")):
        sys.exit("The model isn't here yet: python3 machine.py ready")
    held = hold()
    if not held:
        sys.exit("It's training already: python3 machine.py look")
    with held, open("trained.txt", "a") as f:
        subprocess.Popen([PYTHON, "-u", "train.py", "train", *a.more], env=ENV, stdin=subprocess.DEVNULL, stdout=f, stderr=subprocess.STDOUT, start_new_session=True, pass_fds=(held.fileno(),))
    print("It's training now, and goes on with this window closed. How far it is: python3 machine.py look")


def look(a):
    try:
        with open("trained.txt") as f:
            print("".join(line for line in f.readlines()[-12:]))
    except FileNotFoundError:
        sys.exit("Nothing was trained yet.")
    print("It's training." if training() else "It isn't training now. If it isn't done, python3 machine.py train goes on; if it is: python3 machine.py pack")


def pack(a):
    best = os.path.join("trained", "best")
    if training():
        sys.exit("It's still training: python3 machine.py look")
    if not os.path.isdir(best):
        sys.exit("There's no add-on yet.")
    with tarfile.open("add-on.tar.gz", "w:gz") as tar:
        tar.add(best, "add-on")
        tar.add(os.path.join("trained", "log.jsonl"), "add-on/log.jsonl")
    print(f"Bring {os.path.join(HERE, 'add-on.tar.gz')} home ({os.path.getsize('add-on.tar.gz') / 1e6:.0f} MB). Then switch this machine off, and delete it with its drive if you won't need it again: it costs until then.")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("do", choices=("ready", "train", "look", "pack"))
    p.add_argument("--price", type=float, default=0, help="what the machine costs an hour")
    a, a.more = p.parse_known_args()  # (the rest goes to train.py: --rate, --rounds and so on)
    os.chdir(HERE)
    {"ready": ready, "train": train, "look": look, "pack": pack}[a.do](a)


if __name__ == "__main__":
    main()
