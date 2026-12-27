"""A made-up Qwen 4 of a few hundred kilobytes, built like the real one, for test_train.py. It runs in a Python with torch and
transformers, on the processor only.

    python tiny.py make FOLDER              its model and data folders
    python tiny.py rows FOLDER              its examples to learn from, in two: what comes before, and what's learned
    python tiny.py addon FOLDER OUT         an add-on with something in it, as train.py writes one
    python tiny.py says FOLDER ADDON|- IDS  how sure it is of each word after those, with an add-on or without
"""
import hashlib
import json
import os
import sys

import torch

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "train"))
MARKS = ["<|endoftext|>", "<|im_start|>", "<|im_end|>", "<think>", "</think>"]
TEMPLATE = """{{- '<|im_start|>system\\nReasoning effort is set to ' + ('high' if enable_thinking | default(true) else 'off') + '.<|im_end|>\\n' -}}
{%- for m in messages -%}
{{- '<|im_start|>' + m.role + '\\n' + ('<think></think>' + (m.content | trim) if m.role == 'assistant' else m.content) + '<|im_end|>\\n' -}}
{%- endfor -%}
{%- if add_generation_prompt -%}{{- '<|im_start|>assistant\\n<think>' + ('' if enable_thinking | default(true) else '</think>') -}}{%- endif -%}"""


def make(folder):
    from tokenizers import Tokenizer, decoders, models, pre_tokenizers, trainers
    from transformers import Qwen4MoeConfig, Qwen4MoeForConditionalGeneration
    model, data = os.path.join(folder, "model"), os.path.join(folder, "data")
    text = {
        "model_type": "qwen4_moe_text", "hidden_size": 64, "num_hidden_layers": 4, "num_attention_heads": 4, "num_key_value_heads": 2, "head_dim": 32, "vocab_size": 400,
        "num_experts": 4, "num_experts_per_tok": 2, "moe_intermediate_size": 32, "shared_expert_intermediate_size": 32, "hc_count": 4, "hc_lowrank": 8, "initializer_range": 0.02,
        "linear_num_key_heads": 2, "linear_num_value_heads": 4, "linear_key_head_dim": 16, "linear_value_head_dim": 16, "linear_conv_kernel_dim": 4, "layer_types": ["linear_attention"] * 3 + ["full_attention"],
        "indexer_n_heads": 2, "indexer_kv_heads": 1, "indexer_head_dim": 16, "indexer_budget": 2048, "indexer_compress_ratio": 4, "output_gate_type": "sigmoid", "full_attention_interval": 4,
        "ngram_size": 3, "heads_per_ngram": 2, "ngram_vocab_size_base": 1000, "ple_embed_dim": 64, "ple_layer_ids": [2], "ple_conv_kernel_size": 4, "split_ngram_parts": 2, "make_ngram_vocab_size_divisible_by": 8,
        "rope_parameters": {"mrope_interleaved": True, "mrope_section": [2, 1, 1], "partial_rotary_factor": 0.25, "rope_theta": 10000000, "rope_type": "default"}, "partial_rotary_factor": 0.25,
        "max_position_embeddings": 4096, "rms_norm_eps": 1e-6, "bos_token_id": 0, "eos_token_id": 0, "pad_token_id": None, "mtp_num_hidden_layers": 0, "tie_word_embeddings": False,
    }
    torch.manual_seed(1)
    config = Qwen4MoeConfig(architectures=["Qwen4MoeForConditionalGeneration"], text_config=text, vision_config={"depth": 1, "hidden_size": 32, "intermediate_size": 32, "num_heads": 2, "out_hidden_size": 64},
                            image_token_id=390, video_token_id=391, vision_start_token_id=392, vision_end_token_id=393, tie_word_embeddings=False)
    Qwen4MoeForConditionalGeneration(config).to(torch.bfloat16).save_pretrained(model)

    talks = [[{"role": "system", "content": "You lead other computers."}, {"role": "user", "content": f"Make {n} pictures of a {what}."},
              {"role": "assistant", "content": json.dumps({"pieces": [{"id": "p", "make": what}] * (n % 3 + 1)})}] for n in range(1, 6) for what in ("boat", "lamp", "tree")]
    talks[4][2:] = [{"role": "assistant", "content": "{}"}, {"role": "user", "content": "That has no pieces."}, talks[4][2]]  # (a second try)
    plain = Tokenizer(models.BPE())
    plain.pre_tokenizer, plain.decoder = pre_tokenizers.ByteLevel(add_prefix_space=False), decoders.ByteLevel()
    plain.train_from_iterator([json.dumps(t) for t in talks], trainers.BpeTrainer(vocab_size=380, special_tokens=MARKS, initial_alphabet=pre_tokenizers.ByteLevel.alphabet(), show_progress=False))
    os.makedirs(os.path.join(model, "tokenizer-compat"))
    plain.save(os.path.join(model, "tokenizer-compat", "tokenizer.json"))
    with open(os.path.join(model, "tokenizer-compat", "tokenizer_config.json"), "w") as f:
        json.dump({"tokenizer_class": "PreTrainedTokenizerFast", "eos_token": "<|im_end|>", "pad_token": "<|endoftext|>", "clean_up_tokenization_spaces": False}, f)
    with open(os.path.join(model, "tokenizer-compat", "chat_template.jinja"), "w") as f:
        f.write(TEMPLATE)

    os.makedirs(data)
    sums = {}
    for side, some in (("train", talks[:12]), ("valid", talks[12:])):
        lines = "".join(json.dumps({"messages": t}) + "\n" for t in some).encode()
        sums[side + ".jsonl"] = hashlib.sha256(lines).hexdigest()
        with open(os.path.join(data, side + ".jsonl"), "wb") as f:
            f.write(lines)
    with open(os.path.join(data, "about.json"), "w") as f:
        json.dump({"words": [1], "models": ["teacher"], "sums": sums}, f)


def rows(folder):
    import train
    tok = train.tokenizer_of(os.path.join(folder, "model"))
    print(json.dumps([[tok.decode(part) for part in row] for row in train.rows_of(os.path.join(folder, "data"), "train", tok)]))


def with_parts(folder):
    import train
    from transformers import Qwen4MoeForConditionalGeneration
    model = Qwen4MoeForConditionalGeneration.from_pretrained(os.path.join(folder, "model"), dtype=torch.float32)
    torch.manual_seed(2)
    return train, model, train.teachable(model, 8, 16)


def addon(folder, out):
    train, _, parts = with_parts(folder)
    with torch.no_grad():
        for p in parts.values():
            p.up.normal_(std=0.05)
    os.makedirs(out)
    train.write_addon(out, parts, {"words": 1, "model": "Qwen/Qwen4-35B-A3B", "revision": "tiny", "how": {"rank": 8, "alpha": 16}}, os.path.join(folder, "model"))


@torch.no_grad()
def says(folder, add, ids):
    train, model, parts = with_parts(folder)
    if add != "-":
        train.read_addon(add, parts)
    model.eval()
    print(json.dumps(model(input_ids=torch.tensor([json.loads(ids)]), use_cache=False).logits[0, -1].log_softmax(-1).tolist()))


if __name__ == "__main__":
    {"make": make, "rows": rows, "addon": addon, "says": says}[sys.argv[1]](*sys.argv[2:])
