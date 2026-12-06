package main

// A model's real memory per token of context, from its own config.json in Ollama's store, for a
// model whose /api/show says too little to work it out (an MLX model: Ollama gives its block count
// and context length, not its attention heads). Chimera guessed those from the parameter count
// (kvGuessBytes), about 317 KB a token for Qwen4 35B-A3B, which put its window at 64K (32K for
// its 8-bit). Qwen3.5 and later keep a cache in one layer of four (the others are linear
// attention, with a fixed state), so Qwen4's is about 20 KB a token (Dec 4 2026).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// modelConfigKV is the KV-cache bytes per token a model in this computer's Ollama keeps, from the
// config.json its manifest lists (f16 keys and values), or 0 when that can't be read.
func modelConfigKV(model string) int {
	name, tag, _ := strings.Cut(normModel(model), ":")
	if name == "" || strings.Contains(name, "/") || strings.ContainsAny(tag, `/\`) || strings.Contains(name, "..") || strings.Contains(tag, "..") {
		return 0
	}
	for _, dir := range ollamaModelDirs() {
		for _, m := range []string{
			filepath.Join(dir, "manifests-v2", "ollama.com", "library", name, tag),
			filepath.Join(dir, "manifests", "registry.ollama.ai", "library", name, tag),
		} {
			if kv := manifestKV(dir, m, 0); kv > 0 {
				return kv
			}
		}
	}
	return 0
}

// manifestKV reads a manifest's config.json layer for configKV. A manifest list (newer Ollamas
// keep one per name, pointing to a manifest for each engine, MLX and GGUF) is followed to the
// manifests whose blobs this computer has: the one that was pulled.
func manifestKV(dir, path string, depth int) int {
	b, err := readSmall(path, 4<<20)
	if err != nil {
		return 0
	}
	var man struct {
		Layers []struct {
			Digest string `json:"digest"`
			Name   string `json:"name"`
		} `json:"layers"`
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	if json.Unmarshal(b, &man) != nil {
		return 0
	}
	blob := func(digest string) string {
		return filepath.Join(dir, "blobs", strings.Replace(digest, ":", "-", 1))
	}
	for _, l := range man.Layers {
		if l.Name != "config.json" || !digestRe.MatchString(l.Digest) {
			continue
		}
		if cfg, err := readSmall(blob(l.Digest), 4<<20); err == nil {
			if kv := configKV(cfg); kv > 0 {
				return kv
			}
		}
	}
	if depth == 0 {
		for _, m := range man.Manifests {
			if digestRe.MatchString(m.Digest) {
				if kv := manifestKV(dir, blob(m.Digest), 1); kv > 0 {
					return kv
				}
			}
		}
	}
	return 0
}

// configKV works out the KV bytes per token from a Hugging Face config.json (its text_config,
// when it has one): the layers that keep a cache (full attention, by layer_types or
// full_attention_interval) times the key-value heads, times the head size, for keys and values,
// two bytes each.
func configKV(b []byte) int {
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return 0
	}
	raw := b
	if tc, ok := top["text_config"]; ok && len(tc) > 2 {
		raw = tc
	}
	var c struct {
		Layers     int      `json:"num_hidden_layers"`
		Heads      int      `json:"num_attention_heads"`
		KVHeads    int      `json:"num_key_value_heads"`
		HeadDim    int      `json:"head_dim"`
		Hidden     int      `json:"hidden_size"`
		LayerTypes []string `json:"layer_types"`
		Interval   int      `json:"full_attention_interval"`
	}
	if json.Unmarshal(raw, &c) != nil || c.Layers <= 0 {
		return 0
	}
	full := c.Layers
	if len(c.LayerTypes) > 0 {
		full = 0
		for _, t := range c.LayerTypes {
			if t == "full_attention" || t == "attention" {
				full++
			}
		}
	} else if c.Interval > 1 {
		full = c.Layers / c.Interval
	}
	kvHeads := c.KVHeads
	if kvHeads <= 0 {
		kvHeads = c.Heads
	}
	headDim := c.HeadDim
	if headDim <= 0 && c.Heads > 0 {
		headDim = c.Hidden / c.Heads
	}
	if full <= 0 || kvHeads <= 0 || headDim <= 0 {
		return 0
	}
	return full * kvHeads * headDim * 2 * 2
}

// readSmall reads a regular file, or the file a link names, up to limit bytes.
func readSmall(path string, limit int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > limit {
		return nil, os.ErrInvalid
	}
	return os.ReadFile(path)
}

// roomyBuckets are the windows a chat may get with room to spare (roomyCtx).
var roomyBuckets = []int{131072, 65536, 32768}

// roomyCtx is the window a chat gets on a model, given the room: the largest of 32K, 64K and
// 128K whose cache takes at most half the memory left beside the model (within maxShare, as
// ctxMax is reckoned), up to the most the model can hold (ctxMax); 0 when none does. The user's
// "id rather wait a bit longer than have a fully failed run do to a limited context window"
// (Dec 4 2026): a chat used to get the smallest window its own estimate fit, and a reply that
// thought or wrote longer than that was cut off.
func roomyCtx(m ModelInfo, usableGB float64, ctxMax int) int {
	size := m.SizeGB()
	room := usableGB*maxShare - size - overheadGB(size)
	if room <= 0 || ctxMax <= 0 {
		return 0
	}
	fits := int(room / 2 * 1e9 / kvBytes(m))
	for _, b := range roomyBuckets {
		if b <= fits && b <= ctxMax {
			return b
		}
	}
	return 0
}
