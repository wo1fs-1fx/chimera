package main

// The model that leads an orchestrator's run (orchestra_run.go), and a place for one that was trained to (Dec 26 2026:
// the user means to train a Qwen 4 for it on rented cards, run it on InferSSD on the Studio, and smaller versions on the
// laptops). Any model with Chimera's tools can lead. One trained for it is known by its name:
//
//	orchestrator:w1-q4        in Ollama
//	orchestrator-w1-q8        an engine's id in engines.json
//
// w1 is the version of the words it was trained on (orchPromptVersion), and a model with no such mark in its name is no model
// of these, whoever called it an orchestrator: a model that has seen thousands of plans asked
// for in one way does worse when it's asked in another, so a reply says when the two aren't the same. Such a model is
// asked without thinking, as it was trained, and Chimera never picks it by itself for other work (ModelInfo.ByNameOnly).

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	orchTrainedRe = regexp.MustCompile(`(?i)^(?:.*/)?orchestrator(?:$|[-:._ ])`)
	orchWordsRe   = regexp.MustCompile(`(?i)[-:._ ]w(\d+)(?:$|[-:._ ])`)
)

// orchTrained says whether a model was trained to lead, by its name, and on which version of the words.
func orchTrained(name string) (words int, ok bool) {
	name = strings.TrimPrefix(name, ollamaEngine)
	if !orchTrainedRe.MatchString(name) {
		return 0, false
	}
	m := orchWordsRe.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	words, _ = strconv.Atoi(m[1])
	return words, true
}

const orchThinks = 12_000 // tokens a model that thinks may think before a plan, or before the prompt for its build

// orchMindOf is one of this computer's engines, or a model in its Ollama ("ollama:…"), as the one that leads. holds is
// what the chat takes besides, so its window is big enough from the start and it isn't loaded twice. say hears what its
// server does before it answers.
func (a *App) orchMindOf(engine, thinking string, holds int, say func(genEvent)) orchMind {
	return func(ctx context.Context, talk []ChatMessage, room int) (said orchSaid, err error) {
		if spec, ok := a.engines.Spec(engine); !ok || spec.thinkingOn(thinking) {
			room += orchThinks
		}
		var text strings.Builder
		none, began := "", time.Now()
		final := a.engines.RunWith(ctx, engine, talk, engineRun{Thinking: thinking, Note: &none, NoTools: true, MaxTokens: room,
			Window: max(holds, orchTalkTokens(talk)) + room + 1024}, func(ev genEvent) {
			switch ev.Type {
			case "delta":
				text.WriteString(ev.Content)
			case "replay":
				text.Reset()
				text.WriteString(ev.Content)
			case "round":
				text.Reset()
			case "status", "assigned":
				if say != nil {
					say(ev)
				}
			}
		})
		said = orchSaid{Text: strings.TrimSpace(text.String()), Tokens: final.Tokens, Secs: time.Since(began).Seconds(), Cut: final.DoneReason == "length"}
		switch {
		case final.Type == "cancelled" || ctx.Err() != nil:
			return said, context.Canceled
		case final.Type != "done":
			return said, errors.New(firstOf(final.Error, "it stopped"))
		}
		return said, nil
	}
}
