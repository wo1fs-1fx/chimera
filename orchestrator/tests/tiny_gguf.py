"""Turns the made-up model of tiny.py into a GGUF with llama.cpp's own converter, for test_train.py. It runs in the Python
that converter has: python tiny_gguf.py LLAMA.CPP MODEL OUT.gguf [apart] [q8] [split]

apart: the parts that read the same input one by one, as files made before llama.cpp put them together have them.
q8: in eight bits. split: in three files, OUT-00001-of-00003.gguf and so on, the first with none of the weights."""
import sys
from pathlib import Path

llama, model, out = map(Path, sys.argv[1:4])
sys.path[:0] = [str(llama), str(llama / "gguf-py")]
import gguf  # noqa: E402
import torch  # noqa: E402
from conversion.qwen4exp import Qwen4ExpTextModel  # noqa: E402

Qwen4ExpTextModel.get_vocab_base_pre = lambda self, tokenizer: "qwen2"  # (it only knows the vocabularies of real models)
Qwen4ExpTextModel.no_mtp = True  # (the made-up one has no layer for guessing ahead)
if "apart" in sys.argv[4:]:
    Qwen4ExpTextModel._SHARED_INPUT_MERGES = ()
kind = gguf.LlamaFileType.MOSTLY_Q8_0 if "q8" in sys.argv[4:] else gguf.LlamaFileType.MOSTLY_BF16
parts = {"split_max_tensors": 70, "small_first_shard": True} if "split" in sys.argv[4:] else {}
with torch.inference_mode():
    Qwen4ExpTextModel(model, kind, out, **parts).write()
