# Teaching a model to lead

From finished examples ([the folder above](../README.md) says where those come from) to a model Chimera can use. What
learns is a small add-on for Qwen 4 35B-A3B (a LoRA, about 60 MB): how it attends to what it reads. Everything else in the
model stays as it was published.

**None of this has run on a rented card yet.** It was tried on a made-up model of a few hundred kilobytes, on a processor,
and the last step on a real 36 GB file. The second step below is the first real try. It trains nothing, and says how many
hours training would take and what they'd cost.

## What you agree to by doing it

- **The machine costs money for as long as it exists**, also while it does nothing. Delete it once the add-on is home.
- **The examples go there.** Read some of them before (`python3 data.py show`). `pack.py` packs nothing if there's anything
  private in them, a test request, or something that Claude wrote.
- **The model is downloaded there**, 114 GB from [Hugging Face](https://huggingface.co/Qwen/Qwen4-35B-A3B): Apache 2.0, no
  account needed.

## The machine

| | |
|---|---|
| Cards | one from NVIDIA with 96 GB, or two with 72 GB each; more is only more room |
| Ordinary memory | 64 GB |
| Drive | 150 GB free |
| System | Linux with Python 3.11 or newer and the cards' driver, version 580 or newer (rental pages call that CUDA 13). The driver is the machine's own: another image doesn't change it |

71 GB of the model go on the card, and a long example takes about 15 GB beside it. The other 41 GB of the model are a table
that's only looked things up in: it stays in ordinary memory.

## Step by step

**1. Pack, at home.** From `orchestrator/`:

    python3 train/pack.py .work/data/first

This makes `orchestrator-w1.tar.gz`: the examples and the three files the machine needs. Nothing is sent. Copy it to the
machine.

**2. Look what it would take, on the machine.** `--price` is what the machine costs an hour.

    tar xzf orchestrator-w1.tar.gz
    cd orchestrator-w1
    python3 machine.py ready --price 4

**3. Train.**

    python3 machine.py train
    python3 machine.py look

It goes on with the window closed, and `look` says how far it is. It looks at itself on examples it isn't trained on, keeps
the add-on that did best there, and ends once more training only makes that worse. All is saved every ten minutes: after a
stop, `train` goes on from there and ends up with the same add-on as if nothing had happened.

**4. Bring it home.**

    python3 machine.py pack

Copy `add-on.tar.gz` home, unpack it there (`tar xzf add-on.tar.gz`), and delete the machine.

**5. Work it into a Qwen 4 you have.** InferSSD and Ollama take no add-on beside a model, so each size gets a file of its own,
made in about a minute from the GGUF that's there. A big one for a computer with room, a small one for a laptop:

    python3 train/fit.py add-on --to Qwen4-35B-A3B-Q8_0.gguf --out orchestrator-w1-q8.gguf
    python3 train/fit.py add-on --to Qwen4-35B-A3B-IQ3.gguf  --out orchestrator-w1-iq3.gguf

It needs `pip install gguf numpy safetensors`. The parts that learned have eight bits in every size, so that rounding
doesn't take away again what they learned (that makes a 36 GB file half a GB bigger); the rest is copied as it was. For a
model that's in Ollama already, `ollama show --modelfile NAME` says after `FROM` which file it is. The add-on fits other makes
of the same model too, such as an uncensored one, but how well it does there only measuring tells.

**6. Tell Chimera.** It knows a model that was taught to lead by its name, and `w1` in it says in which words it was asked.

- **InferSSD:** an entry in `engines.json` ([the guide](../../docs/guide.md) says how) with an `id` such as `orchestrator-w1-q8`.
  It has to be InferSSD 261208 (December 8, 2026) or newer: older ones can't open today's GGUFs of Qwen 4.
- **Ollama:** `ollama create orchestrator:w1-iq3 -f orchestrator-w1-iq3.Modelfile`, in the folder with both files.

**7. Measure it before you rely on it**, every size by itself, beside the model it was made from:

    python3 measure.py plans --set held-out --as plain-iq3 --model qwen4:iq3
    python3 measure.py plans --set held-out --as taught-iq3 --model orchestrator:w1-iq3
    python3 measure.py report plain-iq3 taught-iq3

If it isn't clearly better, don't use it: more or better examples come first, then another training.

## The files

| File | Runs | What it does |
|---|---|---|
| `pack.py` | at home | looks the examples over once more and packs them |
| `machine.py` | on the machine | `ready`, `train`, `look`, `pack` |
| `train.py` | on the machine | the training itself; `machine.py` starts it, and hands on settings such as `--rate` and `--rounds` |
| `requirements.txt` | on the machine | the packages it was tried with |
| `fit.py` | at home | works an add-on into a GGUF |

The tests are in `../tests/test_train.py`, which says at its top what they need.
