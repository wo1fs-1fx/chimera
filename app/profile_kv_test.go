package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A model's memory per token of context, from its config.json: the layers that keep a cache,
// times the key-value heads, times the head size, for keys and values, two bytes each.
func TestAModelsMemoryPerTokenFromItsConfig(t *testing.T) {
	qwen4 := `{"model_type":"qwen4_moe","text_config":{"num_hidden_layers":40,"num_attention_heads":16,"num_key_value_heads":2,"head_dim":256,"hidden_size":2048,
		"layer_types":["linear_attention","linear_attention","linear_attention","full_attention","linear_attention","linear_attention","linear_attention","full_attention",
		"linear_attention","linear_attention","linear_attention","full_attention","linear_attention","linear_attention","linear_attention","full_attention",
		"linear_attention","linear_attention","linear_attention","full_attention","linear_attention","linear_attention","linear_attention","full_attention",
		"linear_attention","linear_attention","linear_attention","full_attention","linear_attention","linear_attention","linear_attention","full_attention",
		"linear_attention","linear_attention","linear_attention","full_attention","linear_attention","linear_attention","linear_attention","full_attention"]}}`
	for _, c := range []struct {
		config string
		want   int
	}{
		{qwen4, 10 * 2 * 256 * 4}, // the Studio's Qwen4 35B-A3B: 20,480
		{`{"num_hidden_layers":64,"num_attention_heads":24,"num_key_value_heads":4,"head_dim":256,"full_attention_interval":4}`, 16 * 4 * 256 * 4},
		{`{"num_hidden_layers":32,"num_attention_heads":32,"num_key_value_heads":8,"hidden_size":4096}`, 32 * 8 * 128 * 4}, // every layer, head size from the width
		{`{"num_hidden_layers":32,"num_attention_heads":32,"hidden_size":4096}`, 32 * 32 * 128 * 4},                        // no KV heads: all of them
		{`{"num_hidden_layers":0}`, 0}, {`{"hidden_size":4096}`, 0}, {`not json`, 0},
		{`{"num_hidden_layers":8,"layer_types":["linear_attention"],"num_key_value_heads":2,"head_dim":64}`, 0}, // no layer keeps a cache
	} {
		if got := configKV([]byte(c.config)); got != c.want {
			t.Errorf("%.80s: %d, want %d", c.config, got, c.want)
		}
	}
}

// The config.json a model's manifest lists in Ollama's store, in its older layout and in its
// newer one, where the name is a link to a list naming one manifest for each engine.
func TestAModelsConfigIsFoundInOllamasStore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OLLAMA_MODELS", dir)
	os.MkdirAll(filepath.Join(dir, "blobs"), 0o755)
	blob := func(b []byte) string {
		sum := sha256.Sum256(b)
		d := "sha256:" + hex.EncodeToString(sum[:])
		if err := os.WriteFile(filepath.Join(dir, "blobs", "sha256-"+hex.EncodeToString(sum[:])), b, 0o644); err != nil {
			t.Fatal(err)
		}
		return d
	}
	cfg := blob([]byte(`{"text_config":{"num_hidden_layers":40,"num_attention_heads":16,"num_key_value_heads":2,"head_dim":256,"full_attention_interval":4}}`))
	layered, _ := json.Marshal(map[string]any{"layers": []map[string]any{
		{"mediaType": "application/vnd.ollama.image.tensor", "digest": "sha256:" + hex.EncodeToString(make([]byte, 32)), "name": "model.embed.weight"},
		{"mediaType": "application/vnd.ollama.image.json", "digest": cfg, "name": "config.json"}}})
	// The older layout: the manifest itself.
	old := filepath.Join(dir, "manifests", "registry.ollama.ai", "library", "older", "35b")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, layered, 0o644)
	// The newer: a link to a list, naming a GGUF manifest that isn't here and the MLX one that is.
	mlx := blob(layered)
	list, _ := json.Marshal(map[string]any{"manifests": []map[string]any{
		{"digest": "sha256:" + hex.EncodeToString(make([]byte, 32)), "runner": "llamacpp"}, {"digest": mlx, "runner": "mlx"}}})
	listDigest := blob(list)
	newer := filepath.Join(dir, "manifests-v2", "ollama.com", "library", "newer", "35b")
	os.MkdirAll(filepath.Dir(newer), 0o755)
	if err := os.Symlink(filepath.Join("..", "..", "..", "..", "blobs", "sha256-"+listDigest[7:]), newer); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"older:35b", "newer:35b"} {
		if got := modelConfigKV(name); got != 20480 {
			t.Errorf("%s: %d", name, got)
		}
	}
	for _, name := range []string{"missing:1b", "../older:35b", "someone/older:35b", "older:../35b", ""} {
		if got := modelConfigKV(name); got != 0 {
			t.Errorf("%q: %d", name, got)
		}
	}
}

// The window a chat gets: the largest of 32K, 64K and 128K whose cache takes at most half the
// memory left beside the model, up to the most it holds.
func TestTheWindowAChatGets(t *testing.T) {
	usable := 77.3 // the Studio's share for models
	for _, c := range []struct {
		name   string
		m      ModelInfo
		ctxMax int
		want   int
	}{
		{"Qwen4 4-bit", ModelInfo{SizeBytes: 35_891_786_707, KV: 20480}, 1048576, 131072},
		{"Qwen4 8-bit, a tight fit", ModelInfo{SizeBytes: 61_313_405_843, KV: 20480}, 524288, 131072},
		{"a model at most 32K", ModelInfo{SizeBytes: 9_000_000_000, KV: 20480}, 32768, 32768},
		{"a big cache in little room", ModelInfo{SizeBytes: 60_000_000_000, KV: 400_000}, 32768, 0},
		{"a big cache with some room", ModelInfo{SizeBytes: 30_000_000_000, KV: 400_000}, 131072, 32768},
		{"no room", ModelInfo{SizeBytes: 80_000_000_000, KV: 20480}, 131072, 0},
		{"a model of 8K", ModelInfo{SizeBytes: 2_000_000_000, KV: 20480}, 8192, 0},
	} {
		if got := roomyCtx(c.m, usable, c.ctxMax); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// A chat is assigned its model's room to spare as its computer works it out; a step that
// isn't a chat, or a computer that says none (an older Chimera), gets the window its need fits.
func TestAChatIsGivenItsModelsRoomToSpare(t *testing.T) {
	h, asker := testHubWithPlugins(t)
	w := h.st.Devices["w"]
	w.models = []ModelInfo{{Name: "qwen4:35b", CtxMax: 1048576, CtxRoomy: 131072}, {Name: "older:14b", CtxMax: 32768}}
	step := func(model string, chat bool) *hubStep {
		return &hubStep{ID: "s", RunModel: model, RequesterID: asker.ID, RequesterOwner: asker.Owner, NoShift: chat,
			NeedCtx: 5000, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
	}
	if a := h.assignmentFor(step("qwen4:35b", true), w); a.NumCtx != 131072 || !a.NoShift || a.Options["num_predict"] == nil {
		t.Fatalf("a chat: %+v", a)
	}
	if a := h.assignmentFor(step("qwen4:35b", false), w); a.NumCtx != 8192 {
		t.Fatalf("a step that isn't a chat: %d", a.NumCtx)
	}
	if a := h.assignmentFor(step("older:14b", true), w); a.NumCtx != 8192 {
		t.Fatalf("a computer that says no room to spare: %d", a.NumCtx)
	}
}
