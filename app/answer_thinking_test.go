package main

import (
	"strings"
	"testing"
)

func TestAModelThatThinksOnInItsAnswer(t *testing.T) {
	const page = "```html\n<!DOCTYPE html>\n<html><body>A lighthouse</body></html>\n```"
	for name, c := range map[string]struct {
		text, thought, answer string
		is                    bool
	}{
		"right before the page": {"I'll put them below the viaduct. Let me code this now.</think>" + page, "I'll put them below the viaduct. Let me code this now.", page, true},
		"on a line of its own":  {"The combat goes with it.\n</think>\n\nI need two characters first.", "The combat goes with it.", "I need two characters first.", true},
		"in the middle of an edit": {"<<<<<<< FIND\nlet a = 1;\n=======\nlet a = set</think><<<<<<< FIND\nlet a = 1;\n=======\nlet a = 2;\n>>>>>>> END",
			"<<<<<<< FIND\nlet a = 1;\n=======\nlet a = set", "<<<<<<< FIND\nlet a = 1;\n=======\nlet a = 2;\n>>>>>>> END", true},
		"three times":          {"A.</think>\nB.</think>\nC.</think>\nSo it's blue.", "A.\nB.\nC.", "So it's blue.", true},
		"all of its thinking":  {"<think>\nBlue or green?\n</think>\n\nBlue.", "Blue or green?", "Blue.", true},
		"and nothing after":    {"Look at the files and the test setup.\n</think>", "", "Look at the files and the test setup.", true},
		"none":                 {"Blue.", "", "Blue.", false},
		"spoken of":            {"A model ends its thinking with the </think> tag, then answers.", "", "", false},
		"both spoken of":       {"It begins with <think> and ends with </think>\nAfter that comes the answer.", "", "", false},
		"in code":              {"The template ends like this:\n\n```\nassistant\n</think>\n\n```\n\nSo it's off.", "", "", false},
		"in a line of code":    {"It closes with `</think>`\nand goes on. Or with `</think>```.", "", "", false},
		"windows' line breaks": {"Hm.</think>\r\nBlue.", "Hm.", "Blue.", true},
	} {
		thought, answer, is := answerAfterThinking(c.text)
		if !c.is {
			c.answer = c.text
		}
		if thought != c.thought || answer != c.answer || is != c.is {
			t.Errorf("%s: %q, %q, %v", name, thought, answer, is)
		}
	}
}

// In a chat: what's before the mark is kept as its thinking, and the page behind it is a page again.
func TestAReplysPageBehindItsThinking(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	const page = "```html\n<!DOCTYPE html>\n<html><body><h1>The keeper</h1></body></html>\n```"
	say := func(pieces ...string) toolsReply {
		lines := []map[string]any{{"message": map[string]any{"role": "assistant", "content": "", "thinking": "A lighthouse, then."}, "done": false}}
		for _, p := range pieces {
			lines = append(lines, map[string]any{"message": map[string]any{"role": "assistant", "content": p}, "done": false})
		}
		return toolsReply{lines: append(lines, endLineOf("stop", 100, 40))}
	}
	o.next(say("I'll keep it small. Let me", " code this now.</th", "ink>", page))
	gen, err := a.gens.Start(chatReq{Message: "draw me a lighthouse", Model: "eyes:12b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[len(s.Messages)-1]
	if got, _ := pageInReply(m.Content); m.Content != page || !strings.Contains(got, "The keeper") || m.Thinking != "A lighthouse, then.\n\nI'll keep it small. Let me code this now." {
		t.Errorf("%q\nthinking %q", m.Content, m.Thinking)
	}
}
