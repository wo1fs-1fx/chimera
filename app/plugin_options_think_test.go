package main

import (
	"context"
	"encoding/json"
	"testing"
)

// Reading a Head's options turns thinking off. Left as it was, qwen3.5:9b on FX4 thought
// for 800 to 5,300 tokens before a ten-token answer: 5 to 90 s, and a third of the reads
// ran out of time, so the Head used its defaults (4 Dec). A model whose Ollama gives its
// thinking levels is told by them; gpt-oss can't stop thinking, so it thinks "low"; a model
// that only thinks isn't told; and one that can't think refuses and is asked again without it.
func TestReadingAHeadsOptionsDoesntThink(t *testing.T) {
	o := newThinkOllama(t)
	o.levels = true // qwen4:35b can stop thinking, always:4b can't, and the rest say nothing
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "Linux", RAMGB: 128, GPUs: []GPUInfo{{Name: "NVIDIA RTX 6000 Ada Generation", VRAMGB: 48}}} // every stand-in model fits, qwen4:35b too
	a.sysMu.Unlock()
	a.ollama.check()
	m := PluginManifest{ID: "music", Name: "Music", Summary: "Makes songs.",
		Options: json.RawMessage(`{"type":"object","properties":{"duration":{"type":"integer","minimum":10,"maximum":240}}}`)}
	o.next(`{"duration": 30}`, "", "", 5)
	all := []string{"qwen3:14b", "gpt-oss:20b", "llama3.1:8b", "small:4b", "qwen4:35b", "always:4b"}
	for _, c := range []struct {
		model       string
		think, told any // what the read that answers sends, and what the one before it sent
	}{
		{"qwen3:14b", false, nil},
		{"gpt-oss:20b", "low", nil},
		{"llama3.1:8b", nil, false}, // told "off", refused, asked again without it
		{"qwen4:35b", false, nil},   // its levels have off
		{"always:4b", nil, nil},     // its only level is on, so it isn't told
	} {
		var others []string
		for _, n := range all {
			if n != c.model {
				others = append(others, n)
			}
		}
		a.updateConfig(func(cfg *Config) { cfg.Unshared = others }) // a pool step: only c.model is lent
		opts, note := a.readPluginOptions(context.Background(), m, "a 30 second song", false, func(string) {})
		last, before := o.sent()
		if last["model"] != c.model || last["think"] != c.think {
			t.Fatalf("%s: think %v, want %v (%v)", c.model, last["think"], c.think, last)
		}
		if c.told != nil && (before["model"] != c.model || before["think"] != c.told) {
			t.Fatalf("%s: first asked with think %v, want %v (%v)", c.model, before["think"], c.told, before)
		}
		if c.told == nil && before["model"] == c.model {
			t.Fatalf("%s: asked twice, first with think %v", c.model, before["think"])
		}
		if opts["duration"] != 30.0 || note != "Options from your request: duration 30." {
			t.Fatalf("%s: options %v, note %q", c.model, opts, note)
		}
	}
}
