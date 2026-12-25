//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// madeUpFacts is what the program says of a model's headers, as it says it: 40 layers of which every fourth
// looks back at the chat, experts, and a table for each layer.
const madeUpFacts = `{"version":1,"architecture":"madeup","layers":40,"draft_layers":0,"files":["/x/m.gguf"],
"metadata":{"general.architecture":"madeup","general.name":" Made Up 35B ","general.license":"other","general.license.name":"made-up-1.0",
"madeup.block_count":41,"madeup.nextn_predict_layers":1,"madeup.context_length":262144,"madeup.embedding_length":2048,"madeup.attention.head_count":16,
"madeup.attention.head_count_kv":2,"madeup.attention.key_length":256,"madeup.attention.value_length":256%s},
"tensors":[{"name":"token_embd.weight","type":"q4_K","shape":[2048,1000],"file":0,"offset":0,"bytes":1000},
{"name":"per_layer_token_embd.weight","bytes":20000},{"name":"blk.0.engram_embd.weight","bytes":30000},%s
{"name":"blk.0.ffn_up_exps.weight","bytes":256000},{"name":"blk.0.ffn_up_exps.weight.scale","bytes":7},{"name":"blk.0.attn_q.weight","bytes":500}],
"experts":{"count":256,"used":8,"expert_read_bytes":1000}}`

func TestWhatAModelsHeadersSay(t *testing.T) {
	f, err := readSSDFacts(fmt.Appendf(nil, madeUpFacts, "", `{"name":"output.weight","bytes":3000},`))
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind != "madeup" || f.Name != "Made Up 35B" || f.Licence != "made-up-1.0" || f.Context != 262144 || !f.Draft || f.helper {
		t.Errorf("%+v", f)
	}
	if f.Experts != 256000 || f.PerToken != 8000 || f.Tables != 51000 || f.Always != 3507 {
		t.Errorf("%+v", f)
	}
	// With no table of its own to write with, it uses the one of its words for that, all of it.
	if f, _ = readSSDFacts(fmt.Appendf(nil, madeUpFacts, "", "")); f.Always != 1507 || f.Tables != 50000 {
		t.Errorf("%+v", f)
	}
	// What a chat's token takes: 2 heads of 512 numbers of two bytes in each layer that keeps any, and a third more.
	third := func(n int) int64 { return int64(float64(n*2*512*2) * 1.3) }
	each := "0,0,0,1," // for each four layers
	for more, layers := range map[string]int{
		"": 40, `,"madeup.full_attention_interval":4`: 10, `,"madeup.attention.kv_source_layers":[2,8,14]`: 3,
		`,"madeup.attention.recurrent_layers":[` + strings.Repeat("true,true,true,false,", 10) + `false]`: 10,
	} {
		if f, err = readSSDFacts(fmt.Appendf(nil, madeUpFacts, more, "")); err != nil || f.ChatToken != third(layers) {
			t.Errorf("%s: %d, not %d layers' %d (%v)", more, f.ChatToken, layers, third(layers), err)
		}
	}
	own := strings.Replace(madeUpFacts, `"madeup.attention.head_count_kv":2`, `"madeup.attention.head_count_kv":[`+strings.Repeat(each, 10)+`1]`, 1)
	if f, err = readSSDFacts(fmt.Appendf(nil, own, "", "")); err != nil || f.ChatToken != third(10)/2 {
		t.Errorf("each layer's own: %d (%v)", f.ChatToken, err)
	}
	// A draft head or a picture part alone has no table of words.
	if f, err = readSSDFacts([]byte(`{"architecture":"madeup","layers":1,"tensors":[{"name":"blk.40.nextn.eh_proj.weight","bytes":5}]}`)); err != nil || !f.helper {
		t.Errorf("%+v %v", f, err)
	}
	for _, bad := range []string{"", "{}", `{"architecture":"x","tensors":[]}`, "error"} {
		if _, err := readSSDFacts([]byte(bad)); err == nil {
			t.Errorf("%q was taken for a model's", bad)
		}
	}
}

func TestAFileSomeonePicksThatIsNoModel(t *testing.T) {
	_, p := ssdApp(t)
	dir := t.TempDir()
	file := func(name string, m fakeModel) string { return writeFakeModel(t, filepath.Join(dir, name), m) }
	facts := func(first string) string {
		_, err := p.Facts(context.Background(), first)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	good := fakeModel{Facts: strings.ReplaceAll(fmt.Sprintf(madeUpFacts, "", ""), "\n", "")}
	file("Big-00001-of-00003.gguf", good)
	second := file("Big-00002-of-00003.gguf", fakeModel{})
	eye := filepath.Join(dir, "eye.gguf")
	g := &ggufMaker{}
	g.set("general.architecture", "clip")
	g.set("general.type", "mmproj")
	g.write(t, eye)
	head := file("head.gguf", fakeModel{Facts: `{"architecture":"madeup","layers":1,"tensors":[{"name":"blk.40.nextn.eh_proj.weight","bytes":5}]}`})
	for first, want := range map[string]string{
		filepath.Join(dir, "none.gguf"): "This file isn't there any more. Is its drive plugged in?",
		file("notes.txt", good):         "This isn't a model file Chimera can run. It needs a file that ends in .gguf.",
		dir:                             "This isn't a model file Chimera can run. It needs a file that ends in .gguf.",
		second:                          "This is part 2 of 3. Pick part 1, with the others beside it.",
		filepath.Join(dir, "Big-00001-of-00003.gguf"): "Part 3 of 3 is missing: Big-00003-of-00003.gguf.",
		eye:                           "This is only a helper file of a model. Pick the model's own file.",
		head:                          "This is only a helper file of a model. Pick the model's own file.",
		file("odd.gguf", fakeModel{}): "InferSSD can't read this file. It may be made for another program, or cut short.",
		file("strange.gguf", fakeModel{Facts: "{}"}): "InferSSD can't read this file. It may be made for another program, or cut short.",
	} {
		if got := facts(first); got != want {
			t.Errorf("%s: %q, not %q", filepath.Base(first), got, want)
		}
	}
	for said, want := range map[string]string{
		"error: x: unknown model architecture: 'nosuch-one'":                                            "InferSSD doesn't know this kind of model yet (nosuch-one).",
		"error: x: tensor 'blk.0' data is not within the file bounds, model is corrupted or incomplete": "This file isn't complete: the download, or the copy of it, was cut short.",
		"error: x: failed to load GGUF split from /x/y-00002-of-00002.gguf":                             "One of the model's parts couldn't be read. Is it complete?",
	} {
		if err := factsTrouble(said, second); err.Error() != want {
			t.Errorf("%q: %v", said, err)
		}
	}
	// All its parts there, it's read, and read again only once it changes.
	third := file("Big-00003-of-00003.gguf", fakeModel{})
	first := filepath.Join(dir, "Big-00001-of-00003.gguf")
	if got := facts(first); got != "" {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(p.dir(), "bin", ssdServerName)); err != nil { // nothing could read it now
		t.Fatal(err)
	}
	if f, err := p.Facts(context.Background(), first); err != nil || f.Kind != "madeup" {
		t.Errorf("a second look: %+v %v", f, err)
	}
	if err := os.Remove(third); err != nil {
		t.Fatal(err)
	}
	if got := facts(first); got != "Part 3 of 3 is missing: Big-00003-of-00003.gguf." {
		t.Errorf("a part gone since: %q", got)
	}
	file("Big-00003-of-00003.gguf", fakeModel{})
	file("Big-00001-of-00003.gguf", fakeModel{Facts: strings.Replace(good.Facts, "Made Up 35B", "Made Up 36B", 1)})
	if err := os.Chtimes(first, time.Now(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if f, err := p.Facts(context.Background(), first); err != nil || f.Name != "Made Up 36B" {
		t.Errorf("a file that changed: %+v %v", f, err)
	}
}

// The levels stand in a model's own chat template. A level it doesn't know is refused by it, so none is
// guessed: each of these is a way such templates go about it.
// How Hy4 Flash's and Hy4.1 Flash's templates take their thinking.
const hyTemplate = "{%- if not reasoning_effort is defined %}{%- set reasoning_effort = 'high' %}{%- elif reasoning_effort not in ['no_think', 'high'] %}{{- raise_exception('reasoning_effort error : ' + reasoning_effort + ', should be no_think/high') }}{%- endif %}{{- 'reasoning_effort:' ~ reasoning_effort -}}"

func TestThinkingLevelsStandInTheTemplate(t *testing.T) {
	for _, c := range []struct{ template, levels, start string }{
		{"", "", ""},
		{"{{ messages[0].content }}", "", ""},
		{"{# reasoning_effort: 'low' or 'high'; enable_thinking #}{{ x }}Thinking: 'high' enable_thinking", "", ""},
		{"{%- if enable_thinking is defined and not enable_thinking %}<think></think>{% endif %}", "off on", "on"},
		{"{%- set ns = namespace(enable_thinking=true) %}{% if ns.enable_thinking %}x{% endif %}", "", ""},
		{"{% if enable_thinking is undefined or enable_thinking is true %}{%- set r = reasoning_effort|default('xhigh') %}{%- if r not in ('xhigh', 'medium', 'low') %}{{ raise_exception('no') }}{% endif %}{% endif %}", "off low medium xhigh", "medium"},
		{"{% if enable_thinking %}{%- set r = reasoning_effort|default('xhigh') %}{%- if r == 'high' %}{%- set r = 'xhigh' %}{% endif %}{%- if r not in ('xhigh', 'medium', 'low') %}x{% endif %}{% endif %}", "off low medium high", "medium"},
		{"{%- set enable_thinking = enable_thinking | default(none) -%}{%- if reasoning_effort not in (\"xhigh\", \"high\", \"low\", \"off\") %}x{% endif %}", "off low high xhigh", "low"},
		{"{%- set map = {\"low\": 10, \"high\": 60, \"max\": 100} %}{% if enable_thinking %}{{ map[reasoning_effort] }}{% endif %}", "off low high max", "low"},
		{"{% if reasoning_effort|default('high') not in ['low', 'high', 'max'] %}{{ raise_exception('reasoning_effort must be low, high or max') }}{% endif %}", "low high max", "low"},
		{"{% if enable_thinking and reasoning_effort == 'max' %}{{ 'Think as much as you can' }}{% endif %}", "off on max", "on"},
		{"{% if reasoning_effort is not defined %}{% set reasoning_effort = \"medium\" %}{% endif %}{{- \"Reasoning: \" + reasoning_effort + \"\\n\" }}", "low medium high", "medium"},
		{"{%- set efforts = {'none': 0.0, 'low': 0.2, 'medium': 0.7} %}{{ efforts[reasoning_effort] }}", "off low medium", "medium"},
		{"{% if reasoning_effort == 'high' %}x{% endif %}", "", ""},
		{hyTemplate, "off high", "high"},
	} {
		levels, start := thinkingLevels(c.template)
		if word := thinkingOffWord(c.template); word != map[bool]string{true: "no_think"}[c.template == hyTemplate] {
			t.Errorf("%s\n switches its thinking off with %q", c.template, word)
		}
		if strings.Join(levels, " ") != c.levels || start != c.start {
			t.Errorf("%s\n gave %q, start %q; not %q, start %q", c.template, levels, start, c.levels, c.start)
		}
		if start != "" && !slices.Contains(levels, start) {
			t.Errorf("starts with %q, which isn't one of %q", start, levels)
		}
	}
	file := filepath.Join(t.TempDir(), "m.gguf")
	makeTinyModel(t, file, tinyTemplate, 1)
	if got := chatTemplate(file); got != tinyTemplate {
		t.Errorf("read from a model's file: %q", got)
	}
}
