package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// ggufMaker writes a GGUF file: its settings, then its tensors.
type ggufMaker struct {
	kv      bytes.Buffer
	kvs     uint64
	infos   bytes.Buffer
	tensors [][]byte
	at      uint64 // where the next one starts
}

const (
	ggufU32   = 4
	ggufF32   = 6
	ggufBool  = 7
	ggufStr   = 8
	ggufList  = 9
	ggufQ4K   = 12   // a tensor's type: four bits a weight, in blocks of 256
	ggufAlign = 4096 // where each tensor starts
)

func le(b *bytes.Buffer, vs ...any) {
	for _, v := range vs {
		if s, ok := v.(string); ok {
			_ = binary.Write(b, binary.LittleEndian, uint64(len(s)))
			b.WriteString(s)
			continue
		}
		_ = binary.Write(b, binary.LittleEndian, v)
	}
}

func (g *ggufMaker) set(key string, v any) {
	g.kvs++
	le(&g.kv, key)
	switch v := v.(type) {
	case string:
		le(&g.kv, uint32(ggufStr), v)
	case int:
		le(&g.kv, uint32(ggufU32), uint32(v))
	case float64:
		le(&g.kv, uint32(ggufF32), float32(v))
	case bool:
		le(&g.kv, uint32(ggufBool), v)
	case []string:
		le(&g.kv, uint32(ggufList), uint32(ggufStr), uint64(len(v)))
		for _, s := range v {
			le(&g.kv, s)
		}
	case []uint32:
		le(&g.kv, uint32(ggufList), uint32(ggufU32), uint64(len(v)), v)
	case []int32:
		le(&g.kv, uint32(ggufList), uint32(5), uint64(len(v)), v)
	case []float32:
		le(&g.kv, uint32(ggufList), uint32(ggufF32), uint64(len(v)), v)
	}
}

// tensor adds one, with its shape from the innermost side out.
func (g *ggufMaker) tensor(name string, kind uint32, data []byte, shape ...uint64) {
	le(&g.infos, name, uint32(len(shape)), shape, kind, g.at)
	g.tensors = append(g.tensors, data)
	g.at += (uint64(len(data)) + ggufAlign - 1) / ggufAlign * ggufAlign
}

func (g *ggufMaker) write(t *testing.T, file string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var head bytes.Buffer
	head.WriteString("GGUF")
	le(&head, uint32(3), uint64(len(g.tensors)), g.kvs)
	head.Write(g.kv.Bytes())
	head.Write(g.infos.Bytes())
	for _, part := range append([][]byte{head.Bytes()}, g.tensors...) {
		if _, err := f.Write(part); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(make([]byte, (ggufAlign-len(part)%ggufAlign)%ggufAlign)); err != nil {
			t.Fatal(err)
		}
	}
}

// makeTinyModel makes a model with experts, 7 MB of made-up numbers, as InferSSD's own tests have one (its
// make-tiny.py): two layers, 16 experts, and every byte a word. What it writes means nothing, but InferSSD runs
// it as any other. template is what its chats are written with ("" for none).
func makeTinyModel(t *testing.T, file, template string, seed int64) {
	t.Helper()
	makeExpertModel(t, file, template, seed, 256, 16, 2)
}

func makeExpertModel(t *testing.T, file, template string, seed int64, wide, experts, layers int) {
	t.Helper()
	const words = 259
	side := func(n int) uint64 { return uint64(n) }
	sliding := make([]uint32, layers) // every second layer looks only a little way back
	for i := range sliding {
		sliding[i] = uint32(i % 2)
	}
	g := &ggufMaker{}
	g.set("general.architecture", "muse-spark")
	g.set("general.name", "Tiny made-up model")
	g.set("general.license.name", "Made up")
	for k, v := range map[string]any{"context_length": 32768, "embedding_length": wide, "block_count": layers, "feed_forward_length": wide,
		"attention.head_count": wide / 64, "attention.head_count_kv": 1, "attention.key_length": 64, "attention.value_length": 64,
		"rope.dimension_count": 32, "rope.freq_base": 10000.0, "attention.layer_norm_rms_epsilon": 1e-6,
		"expert_count": experts, "expert_used_count": 2, "expert_feed_forward_length": wide, "expert_weights_scale": 1.0, "expert_weights_norm": true,
		"attention.sliding_window": 32, "post_norm_epsilon": 1e-6, "rope.freq_base_swa": 10000.0, "final_logit_softcapping": 30.0,
		"logit_scale": 1.0, "moe_latent_size": wide, "expert_gating_func": 1, "attention.sliding_window_pattern": sliding} {
		g.set("muse-spark."+k, v)
	}
	g.set("general.alignment", ggufAlign)
	g.set("general.quantization_version", 2)
	g.set("tokenizer.ggml.model", "llama")
	tokens, kinds := []string{"<unk>", "<s>", "</s>"}, []int32{2, 3, 3}
	for i := range 256 {
		tokens, kinds = append(tokens, "<0x"+string("0123456789ABCDEF"[i>>4])+string("0123456789ABCDEF"[i&15])+">"), append(kinds, 6)
	}
	g.set("tokenizer.ggml.tokens", tokens)
	g.set("tokenizer.ggml.token_type", kinds)
	g.set("tokenizer.ggml.scores", make([]float32, words))
	g.set("tokenizer.ggml.bos_token_id", 1)
	g.set("tokenizer.ggml.eos_token_id", 2)
	g.set("tokenizer.ggml.unknown_token_id", 0)
	g.set("tokenizer.ggml.add_bos_token", false)
	g.set("tokenizer.ggml.add_space_prefix", false)
	if template != "" {
		g.set("tokenizer.chat_template", template)
	}

	rng := rand.New(rand.NewSource(seed))
	floats := func(name string, fill float64, shape ...uint64) { // fill 0: small numbers around 0
		n := uint64(1)
		for _, d := range shape {
			n *= d
		}
		b := make([]byte, 0, 4*n)
		for range n {
			v := fill
			if v == 0 {
				v = rng.NormFloat64() * 0.02
			}
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
		}
		g.tensor(name, 0, b, shape...)
	}
	var filled []byte // the same for all
	packed := func(name string) {
		if filled != nil {
			g.tensor(name, ggufQ4K, filled, side(wide), side(wide), side(experts))
			return
		}
		b := make([]byte, experts*wide*wide/256*144)
		rng.Read(b)
		for i := 0; i < len(b); i += 144 { // a block: how big a step is, where it starts, its scales, its numbers
			copy(b[i:], []byte{0x00, 0x18, 0x80, 0x23, 1, 1, 1, 1, 1, 1, 1, 1, 0x11, 0x11, 0x11, 0x11}) // 1/512 and 7.5/512 as half floats
		}
		filled = b
		g.tensor(name, ggufQ4K, b, side(wide), side(wide), side(experts))
	}
	wide64 := side(wide)
	floats("token_embd.weight", 0, wide64, words)
	floats("output.weight", 0, wide64, words)
	floats("output_norm.weight", 1, wide64)
	for i := range layers {
		l := fmt.Sprintf("blk.%d.", i)
		floats(l+"attn_norm.weight", 1, wide64)
		floats(l+"ffn_norm.weight", 1, wide64)
		floats(l+"ffn_gate_inp.weight", 0, wide64, side(experts))
		floats(l+"exp_probs_b.bias", 0, side(experts))
		for _, role := range []string{"up", "gate", "down"} {
			packed(l + "ffn_" + role + "_exps.weight")
		}
		floats(l+"attn_q.weight", 0, wide64, wide64)
		floats(l+"attn_k.weight", 0, wide64, 64)
		floats(l+"attn_v.weight", 0, wide64, 64)
		floats(l+"attn_output.weight", 0, wide64, wide64)
		floats(l+"attn_gate.weight", 0, wide64, wide64)
		floats(l+"attn_q_norm.weight", 1, 64)
		floats(l+"attn_k_norm.weight", 1, 64)
		for _, branch := range []string{"attn", "ffn"} {
			floats(l+branch+"_resid_alpha.weight", 1, wide64)
			floats(l+branch+"_resid_beta.weight", 0.1, wide64)
		}
		floats(l+"post_ffw_norm.weight", 1, wide64)
		floats(l+"ffn_latent_down.weight", 0, wide64, wide64)
		floats(l+"ffn_latent_up.weight", 0, wide64, wide64)
		floats(l+"ffn_pre_exp_norm.weight", 1, wide64)
		floats(l+"ffn_post_exp_norm.weight", 1, wide64)
	}
	g.write(t, file)
}
