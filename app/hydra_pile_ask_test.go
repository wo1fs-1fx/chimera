package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// pileCase is a request of testdata/pile_requests.json, all of them made up: 24 that are piles and 24 that only look
// like one. Held ones were kept aside while the question's wording was settled.
type pileCase struct {
	Name, Goal string
	Pile, Held bool
	Things     int
	Many, Form string
	Also, Made bool
}

func pileCases(t *testing.T) (out []pileCase) {
	t.Helper()
	b, err := os.ReadFile("testdata/pile_requests.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out) != 51 {
		t.Fatalf("%d requests, %v", len(out), err)
	}
	return out
}

// A program finds what the work is about in every request that is a pile: the list, whole, or the number asked for.
func TestEveryPileIsAskedAbout(t *testing.T) {
	asked := 0
	for _, c := range pileCases(t) {
		lists := listsIn(c.Goal)
		n, said := countAsked(c.Goal)
		if len(lists) > 0 || n > 0 {
			asked++
		}
		if !c.Pile {
			continue
		}
		var found []string
		for _, l := range lists {
			found = append(found, fmt.Sprintf("%d %s", len(l.Items), l.Kind))
		}
		if c.Made && n != c.Things || !c.Made && !slices.ContainsFunc(lists, func(l textList) bool { return len(l.Items) == c.Things }) {
			t.Errorf("%s: %d things, and found were %q and %d (%q)", c.Name, c.Things, found, n, said)
		}
	}
	if asked != 50 { // all but the mails that nothing parts
		t.Errorf("%d of the 51 are asked about", asked)
	}
}

// What a real model says of the requests: CHIMERA_TEST_PILE="http://127.0.0.1:11434 qwen4:35b-a3b", with "held" behind it
// for the ones kept aside, and CHIMERA_TEST_PILE_OUT for a file with every answer.
func TestThePileQuestionForReal(t *testing.T) {
	at := strings.Fields(os.Getenv("CHIMERA_TEST_PILE"))
	if len(at) < 2 {
		t.Skip("CHIMERA_TEST_PILE names no Ollama and model")
	}
	c := NewOllamaClient(at[0])
	held, right, wrong := len(at) > 2 && at[2] == "held", 0, []string{}
	var all []map[string]any
	began := time.Now()
	for _, k := range pileCases(t) {
		if k.Held != held {
			continue
		}
		lists := listsIn(k.Goal)
		n, asked := countAsked(k.Goal)
		if len(lists) == 0 && n == 0 {
			right++
			continue // it goes the old way, and nobody is asked
		}
		q := pileQuestion(taskReq{Goal: k.Goal}, lists, asked)
		q.Options["num_ctx"] = ctxBucket(q.NeedCtx, 0)
		var text strings.Builder
		start := time.Now()
		stats, err := c.ChatStreamTurn(context.Background(), at[1], q.Messages, chatTurn{Think: q.Think, KeepAlive: "5m", Options: q.Options}, func(s, _ string) { text.WriteString(s) })
		if err != nil {
			t.Fatal(err)
		}
		says, read := readPileSays(text.String())
		p, why := (*pile)(nil), "it couldn't be read"
		if read {
			p, why = newPile("", k.Goal, lists, n, says)
		}
		got := map[string]any{"name": k.Name, "says": text.String(), "secs": time.Since(start).Seconds(), "tokens": stats.EvalCount, "read": stats.PromptEvalCount, "why": why}
		ok := (p != nil) == k.Pile
		if ok && p != nil {
			got["pile"] = map[string]any{"things": len(p.things), "many": p.many, "form": p.form, "also": p.also, "rules": fmt.Sprintf("%+v", p.rules), "fields": fmt.Sprintf("%+v", p.fields), "words": p.words, "hard": p.hard, "title": p.title, "answer": p.answer, "first": says.First, "after": says.After}
			switch {
			case !k.Made && len(p.things) != k.Things:
				ok, why = false, fmt.Sprintf("%d things, not %d", len(p.things), k.Things)
			case k.Form != "" && p.form != k.Form:
				ok, why = false, fmt.Sprintf("form %s, not %s", p.form, k.Form)
			case (p.also != "") != k.Also:
				ok, why = false, fmt.Sprintf("about all of them: %q", p.also)
			}
		}
		if got["ok"] = ok; ok {
			right++
		} else {
			wrong = append(wrong, fmt.Sprintf("%s (a pile: %v): %s", k.Name, k.Pile, why))
		}
		all = append(all, got)
		t.Logf("%-28s %-5v %4.1f s %4d tokens  %s", k.Name, ok, got["secs"], stats.EvalCount, firstOf(why, fmt.Sprint(got["pile"])))
	}
	t.Logf("%d right, %d wrong, %.0f s\n%s", right, len(wrong), time.Since(began).Seconds(), strings.Join(wrong, "\n"))
	if out := os.Getenv("CHIMERA_TEST_PILE_OUT"); out != "" {
		b, _ := json.MarshalIndent(all, "", " ")
		if err := os.WriteFile(out, b, 0o644); err != nil {
			t.Error(err)
		}
	}
}
