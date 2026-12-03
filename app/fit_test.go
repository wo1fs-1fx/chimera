package main

import "testing"

// Qwen3.5-3.8 keep a KV cache in one layer of four (the rest are linear
// attention), so their context costs a quarter of what counting every layer
// says. The numbers are Qwen3.8 27B's own, from its GGUF.
func TestKVCountsOnlyTheLayersThatKeepOne(t *testing.T) {
	qwen38 := ollamaShow{ModelInfo: map[string]any{
		"general.architecture":           "qwen35",
		"qwen35.block_count":             65.0,
		"qwen35.attention.head_count":    24.0,
		"qwen35.attention.head_count_kv": 4.0,
		"qwen35.attention.key_length":    256.0,
		"qwen35.attention.value_length":  256.0,
		"qwen35.full_attention_interval": 4.0,
		"qwen35.context_length":          262144.0,
	}}
	if kv := parseShow(qwen38).kv; kv != 16*4*512*2 {
		t.Fatalf("Qwen3.8 27B: %d bytes a token, want %d (16 full-attention layers)", kv, 16*4*512*2)
	}

	// Layer by layer, with 0 for the layers that have no attention.
	perLayer := ollamaShow{ModelInfo: map[string]any{
		"general.architecture":         "lfm2",
		"lfm2.block_count":             6.0,
		"lfm2.attention.head_count":    8.0,
		"lfm2.attention.head_count_kv": []any{0.0, 0.0, 8.0, 0.0, 0.0, 8.0},
		"lfm2.embedding_length":        1024.0,
	}}
	if kv := parseShow(perLayer).kv; kv != 2*8*(128+128)*2 {
		t.Fatalf("per-layer heads: %d bytes a token, want %d (2 attention layers)", kv, 2*8*256*2)
	}

	// An ordinary model is counted as before.
	dense := ollamaShow{ModelInfo: map[string]any{
		"general.architecture":          "qwen3",
		"qwen3.block_count":             40.0,
		"qwen3.attention.head_count":    40.0,
		"qwen3.attention.head_count_kv": 8.0,
		"qwen3.attention.key_length":    128.0,
		"qwen3.attention.value_length":  128.0,
	}}
	if kv := parseShow(dense).kv; kv != 40*8*256*2 {
		t.Fatalf("dense model: %d bytes a token, want %d", kv, 40*8*256*2)
	}
}

// A computer's memory is reported in GiB (nvidia-smi's 16384 MiB is "16"),
// model sizes in decimal GB. A 16 GB card holds 17.2 GB.
func TestUsableMemoryIsInTheSameUnitsAsModels(t *testing.T) {
	card := SysInfo{OS: "Linux", RAMGB: 30.5, GPUs: []GPUInfo{{Name: "NVIDIA GeForce RTX 3080 Ti Laptop GPU", VRAMGB: 16}}}
	if got, accel := usableMemory(card); got != 16.7 || accel != "NVIDIA GPU" {
		t.Fatalf("16 GB card: usable %v GB (%s), want 16.7", got, accel)
	}
	mac := SysInfo{OS: "macOS", RAMGB: 36}
	if got, _ := usableMemory(mac); got != 25.9 {
		t.Fatalf("36 GB Mac: usable %v GB, want 25.9", got)
	}
}

// What this fixes in practice: Qwen3.8 27B at IQ4_XS (14.35 GB) runs entirely
// on a 16 GB card with room for a 16K context, so it can be lent; the 17.7 GB
// Q4_K_M with its vision projector still can't, as it spills onto the CPU.
func TestQwen38FitsA16GBCardAtIQ4XS(t *testing.T) {
	usable, _ := usableMemory(SysInfo{OS: "Linux", GPUs: []GPUInfo{{Name: "NVIDIA GeForce RTX 3080 Ti", VRAMGB: 16}}})
	kv := parseShow(ollamaShow{ModelInfo: map[string]any{
		"general.architecture": "qwen35", "qwen35.block_count": 65.0, "qwen35.attention.head_count": 24.0,
		"qwen35.attention.head_count_kv": 4.0, "qwen35.attention.key_length": 256.0,
		"qwen35.attention.value_length": 256.0, "qwen35.full_attention_interval": 4.0,
	}}).kv

	iq4 := ModelInfo{Name: "qwen3.8-27b-iq4_xs", SizeBytes: 14_350_000_000, KV: kv, Context: 262144}
	if ctx, fits := fitModel(iq4, usable); fits == "too_big" || ctx < 16384 {
		t.Fatalf("IQ4_XS on a 16 GB card: %s, context %d; want it lendable with 16K", fits, ctx)
	}
	q4km := ModelInfo{Name: "qwen3.8:27b", SizeBytes: 17_740_000_000, KV: kv, Context: 262144}
	if _, fits := fitModel(q4km, usable); fits != "too_big" {
		t.Fatalf("the 17.7 GB Q4_K_M should still be too big for a 16 GB card, got %s", fits)
	}
}
