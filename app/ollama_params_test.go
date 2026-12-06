package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// An MLX model's entry in Ollama's list has no parameter size, so Chimera guessed it from
// the file's size (0.6 GB a billion, for 4-bit), and an 8-bit model looked nearly twice
// as big as it is: Qwen4 35B-A3B's 61 GB int8 read as 102B, which gave it a 16K window
// on the Studio, where it ran a 64K one in 63 GB (Dec 4 2026). What /api/show counts
// (general.parameter_count) is used then; a size the list gives still wins.
func TestAModelsSizeIsWhatOllamaCounts(t *testing.T) {
	counts := map[string]int64{
		"qwen4:35b-a3b-int8": 56822918947,
		"qwen4:35b-a3b":      56822918947,
		"listed:14b":         99000000000, // the list's own size wins
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[
				{"name":"qwen4:35b-a3b-int8","model":"qwen4:35b-a3b-int8","size":61313405843,"digest":"i8","details":{"parameter_size":"","quantization_level":"int8"}},
				{"name":"qwen4:35b-a3b","model":"qwen4:35b-a3b","size":35891786707,"digest":"q4","details":{"quantization_level":"nvfp4"}},
				{"name":"listed:14b","model":"listed:14b","size":9000000000,"digest":"l","details":{"parameter_size":"14.8B"}},
				{"name":"unsaid:8b","model":"unsaid:8b","size":4800000000,"digest":"u","details":{}}]}`))
		case "/api/show":
			var req struct {
				Model string `json:"model"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			info := `"general.architecture":"x","x.context_length":262144`
			if n := counts[req.Model]; n > 0 {
				info += fmt.Sprintf(`,"general.parameter_count":%d`, n)
			}
			fmt.Fprintf(w, `{"capabilities":["completion"],"model_info":{%s}}`, info)
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	// The 8-bit's config.json in a stand-in Ollama store: its real memory per token (profile_kv.go).
	store := t.TempDir()
	t.Setenv("OLLAMA_MODELS", store)
	cfg := []byte(`{"text_config":{"num_hidden_layers":40,"num_attention_heads":16,"num_key_value_heads":2,"head_dim":256,"full_attention_interval":4}}`)
	sum := sha256.Sum256(cfg)
	os.MkdirAll(filepath.Join(store, "blobs"), 0o755)
	os.WriteFile(filepath.Join(store, "blobs", "sha256-"+hex.EncodeToString(sum[:])), cfg, 0o644)
	man, _ := json.Marshal(map[string]any{"layers": []map[string]any{{"digest": "sha256:" + hex.EncodeToString(sum[:]), "name": "config.json"}}})
	os.MkdirAll(filepath.Join(store, "manifests", "registry.ollama.ai", "library", "qwen4"), 0o755)
	os.WriteFile(filepath.Join(store, "manifests", "registry.ollama.ai", "library", "qwen4", "35b-a3b-int8"), man, 0o644)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", RAMGB: 96, Chip: "Apple M3 Ultra"} // the Studio: 77.3 GB for models
	a.sysMu.Unlock()
	a.ollama.check()
	got := map[string]ModelInfo{}
	for _, m := range a.annotate(a.ollama.State().Models) {
		got[m.Name] = m
	}
	if m := got["qwen4:35b-a3b-int8"]; m.ParamsB != 56.8 || m.ParamSize != "56.8B" || m.KV != 20480 || m.CtxMax < 262144 || m.CtxRoomy != 131072 {
		t.Fatalf("the 8-bit: %vB (%q), %d bytes a token, a window of %d, a chat's %d", m.ParamsB, m.ParamSize, m.KV, m.CtxMax, m.CtxRoomy)
	}
	if m := got["qwen4:35b-a3b"]; m.ParamsB != 56.8 {
		t.Fatalf("the 4-bit: %vB", m.ParamsB)
	}
	if m := got["listed:14b"]; m.ParamsB != 14.8 || m.ParamSize != "14.8B" {
		t.Fatalf("a size the list gives: %vB (%q)", m.ParamsB, m.ParamSize)
	}
	if m := got["unsaid:8b"]; m.ParamsB != 8 { // nothing said anywhere: the file's size, as before (4.8 GB / 0.6)
		t.Fatalf("a size nobody gives: %vB", m.ParamsB)
	}
}
