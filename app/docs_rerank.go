package main

// A search's best candidates sorted by a small chat model (Docs, docs.go). On the Blender
// manual's Modeling section (720 pages, 2,668 passages) with 20 everyday questions whose
// answering pages were known (Nov 28), words and meaning merged put the right page first
// for 8 of them and in the top 5 for 11; qwen3:4b-instruct reading the best 20 and picking
// those that answer put it first for 14 and in the top 5 for 15, in about a second a
// question on the Studio. So a search asks a small model on this computer to sort its best
// 20 when one is there and free; with none, or no answer in time, the merged order stands.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	docsRerankPool = 20
	docsRerankText = 600 // characters of each passage the model reads
	docsRerankTime = 20 * time.Second
)

// docsRerankPrefer are the models asked first: small, quick, and good at a JSON answer.
var docsRerankPrefer = []string{"qwen3:4b-instruct", "qwen3:4b", "qwen3.5:4b", "qwen3:8b", "gemma4:4b", "llama3.2:3b"}

const docsRerankPrompt = `You sort search results. You're given a question and numbered passages from the person's documents. Pick the passages that answer the question, best first, at most 5; leave out any that don't answer it. Answer only with JSON: {"best": [numbers]}.`

// rerankModel is the small chat model here that sorts a search's candidates, and the window
// to ask it with (the one it's loaded with, so asking doesn't load it again).
func (d *DocStore) rerankModel(ctx context.Context) (string, int) {
	a := d.app
	if a.ollama == nil || !a.ollama.Running() {
		return "", 0
	}
	models := a.annotate(a.ollama.State().Models)
	pick, size := "", 0.0
	for _, pref := range docsRerankPrefer {
		for _, m := range models {
			if strings.HasPrefix(strings.ToLower(m.Name), pref) && m.ForChat() && autoPick(m) && m.Fits != "too_big" && !a.ollamaBusy(m.Name) {
				pick = m.Name
				break
			}
		}
		if pick != "" {
			break
		}
	}
	if pick == "" { // else the smallest chat model of 3B to 9B
		for _, m := range models {
			if m.ForChat() && autoPick(m) && m.ParamsB >= 3 && m.ParamsB <= 9 && m.Fits != "too_big" && !a.ollamaBusy(m.Name) && (pick == "" || m.ParamsB < size) {
				pick, size = m.Name, m.ParamsB
			}
		}
	}
	if pick == "" {
		return "", 0
	}
	numCtx := 8192
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if ps, err := a.ollama.Client().PS(pctx); err == nil {
		for _, p := range ps {
			if normModel(p.Name) == normModel(pick) && p.Context >= 8192 {
				numCtx = p.Context
			}
		}
	}
	return pick, numCtx
}

// rerankQuestion is what the model is asked: the message, and for a follow-up the earlier
// question it follows (docsQueries puts that before it in its second query).
func rerankQuestion(qs []docQuery) string {
	q := qs[0].Text
	if len(qs) > 1 {
		if prev := strings.TrimSpace(strings.TrimSuffix(qs[1].Text, q)); prev != "" {
			return q + "\n(It follows an earlier question: " + prev + ")"
		}
	}
	return q
}

// rerank asks model which of the passages answer question, best first: the order of the
// passages' places in the list, the ones it picked first (how many it picked), or false
// when it didn't answer usefully.
func (d *DocStore) rerank(ctx context.Context, model string, numCtx int, question string, pass []docPassage) ([]int, int, bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "Question: %s\n\nPassages:", question)
	for i, p := range pass {
		text := []rune(p.Text)
		if len(text) > docsRerankText {
			text = append(text[:docsRerankText], '…')
		}
		where := p.Name
		if p.Heading != "" {
			where += " · " + p.Heading
		}
		fmt.Fprintf(&b, "\n\n[%d] %s\n%s", i+1, where, string(text))
	}
	format := json.RawMessage(`{"type":"object","properties":{"best":{"type":"array","items":{"type":"integer"}}},"required":["best"]}`)
	rctx, cancel := context.WithTimeout(ctx, docsRerankTime)
	defer cancel()
	out, err := d.app.ollama.Client().ChatJSON(rctx, model, []ChatMessage{{Role: "system", Content: docsRerankPrompt}, {Role: "user", Content: b.String()}},
		map[string]any{"temperature": 0, "num_ctx": numCtx, "num_predict": 80}, format)
	if err != nil {
		return nil, 0, false
	}
	var got struct {
		Best []int `json:"best"`
	}
	if !extractJSON(out, &got) || len(got.Best) == 0 {
		return nil, 0, false
	}
	seen := map[int]bool{}
	var order []int
	for _, n := range got.Best {
		if n >= 1 && n <= len(pass) && !seen[n-1] {
			seen[n-1] = true
			order = append(order, n-1)
		}
	}
	if len(order) == 0 {
		return nil, 0, false
	}
	n := len(order)
	for i := range pass {
		if !seen[i] {
			order = append(order, i)
		}
	}
	return order, n, true
}
