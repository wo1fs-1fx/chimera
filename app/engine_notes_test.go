package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// Before room is made in its window, an engine's model writes down what it needs, with everything still there; the notes
// stay when the rest goes. Without that the maker of a book lost the fourteen corrections it had worked out, and made up
// others (Dec 24 2026).
func TestAModelNotesWhatItNeedsBeforeRoomIsMade(t *testing.T) {
	onOlderSet(t, toolSetSite) // one call of those may fill a small window
	folder, _ := toolFolder(t)
	for name, c := range map[string]struct {
		window         int
		say            string
		requests       int
		notes          string // of its round
		whole, shorter string // how the newest result begins in the request for them
		note           string
	}{
		"with room for them": {22528, "use bigthen src/big.js", 4, "- src/big.js holds x1 to x400\n- still to do: say what's in the folder", "This chat's folder", "", " It had written down what it needed first."},
		// What its newest calls gave stays with it, so when that fills the window it's left out as the notes are written.
		"the newest fills it":   {37376, "use thenbig src/big.js", 5, "- src/big.js holds x1 to x400\n- still to do: say what's in the folder", "", "[Chimera: taken out of the chat to make room: read_file (src/big.js)", " It had written down what it needed first."},
		"it has nothing to say": {22528, "use bigthen ./src/big.js", 4, "", "This chat's folder", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = c.window })
			gen, err := a.gens.Start(chatReq{Message: c.say, Model: "engine:fake", Thinking: "high", Folder: folder})
			if err != nil {
				t.Fatal(err)
			}
			waitSaved(t, a, gen)
			reqs := requests(t, logPath)
			sess, _ := a.sessions.Get(gen.sessionID)
			r := sess.Messages[1]
			if len(reqs) != c.requests || r.Status != "" || r.Cut {
				t.Fatalf("%d requests, status %q %q, cut %v", len(reqs), r.Status, r.Error, r.Cut)
			}
			asked := reqs[len(reqs)-2]
			ms := asked["messages"].([]any)
			said := func(i int) string { s, _ := ms[i].(map[string]any)["content"].(string); return s }
			ask := said(len(ms) - 1)
			if !strings.HasPrefix(ask, selfNotesAskMark) || strings.Contains(ask, "earlier notes") || !strings.Contains(ask, fmt.Sprintf("about %s words", fmtNum(selfNotesRoom(c.window)/2/100*100))) {
				t.Errorf("it's asked:\n%s", ask)
			}
			if kw, _ := asked["chat_template_kwargs"].(map[string]any); kw["enable_thinking"] != false || asked["max_tokens"] != float64(selfNotesRoom(c.window)) || asked["tools"] == nil {
				t.Errorf("it's asked with %v, %v tokens, tools %v", kw, asked["max_tokens"], asked["tools"] != nil)
			}
			if !strings.Contains(said(len(ms)-2), firstOf(c.whole, c.shorter)) {
				t.Errorf("the newest result as it's asked: %.200s", said(len(ms)-2))
			}
			if all := fmt.Sprint(ms); !strings.Contains(all, "const x400 = 400") || !strings.Contains(all, "think hard") {
				t.Error("what it's to take its notes from isn't there")
			}
			last := reqs[len(reqs)-1]["messages"].([]any)
			end, _ := last[len(last)-1].(map[string]any)["content"].(string)
			before, _ := last[len(last)-2].(map[string]any)["content"].(string)
			if c.notes == "" { // then it hears that what it had read is gone
				if len(r.Rounds) != 3 || end != selfNotesNone || strings.Contains(r.Note, "written down") || !strings.Contains(r.Note, "To make room") {
					t.Errorf("without notes: %d rounds, %q, note %q", len(r.Rounds), end, r.Note)
				}
				return
			}
			if !strings.HasPrefix(end, selfNotesMark) || !strings.Contains(end, c.notes) || strings.HasPrefix(before, "[Chimera: taken out") {
				t.Errorf("it goes on from:\n%s\nafter %.200s", end, before)
			}
			if all := fmt.Sprint(last[:len(last)-3]); strings.Contains(all, "const x400 = 400") || strings.Contains(all, "reasoning_content:think hard") {
				t.Error("nothing made way")
			}
			kept := r.Rounds[len(r.Rounds)-1]
			if !isNotes(kept) || !strings.Contains(kept.PickUp, c.notes) || !strings.Contains(r.Content, "(I have my notes)") || !strings.Contains(r.Note, c.note) {
				t.Errorf("the reply keeps %+v, %q, note %q", kept, r.Content, r.Note)
			}
		})
	}
}

// Room is made again and again in a long reply. Each time its model takes its notes from what's still in its window, its
// earlier notes among it, and no request goes past the window. What the person hears was taken out is counted once.
func TestNotesAreTakenAgainWhenRoomIsMadeAgain(t *testing.T) {
	onOlderSet(t, toolSetSite)
	folder, _ := toolFolder(t)
	const window = 24576
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = window })
	gen, err := a.gens.Start(chatReq{Message: "use bigmany src/big.js", Model: "engine:fake", Thinking: "high", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	r := sess.Messages[1]
	if r.Status != "" || r.Cut || len(r.Rounds) < 10 {
		t.Fatalf("%d rounds, status %q %q, cut %v", len(r.Rounds), r.Status, r.Error, r.Cut)
	}
	asks, whole := 0, 0
	for i, q := range requests(t, logPath) {
		ms, _ := json.Marshal(q["messages"])
		defs, _ := json.Marshal(q["tools"])
		if n := (len(ms) + len(defs)) / 3; n > window*5/4 { // JSON's own marks take a tenth of it
			t.Errorf("request %d holds about %d tokens", i+1, n)
		}
		last := q["messages"].([]any)
		if ask, _ := last[len(last)-1].(map[string]any)["content"].(string); strings.HasPrefix(ask, selfNotesAskMark) {
			if asks++; strings.Contains(ask, "earlier notes") != (asks > 1) || strings.Contains(string(ms), selfNotesMark) != (asks > 1) {
				t.Errorf("the %d. time it's asked: %s", asks, ask)
			}
			if whole = strings.Count(string(ms), "const x400 = 400"); whole == 0 {
				t.Errorf("the %d. time nothing is there to take notes from", asks)
			}
		}
	}
	notes := 0
	for _, k := range r.Rounds {
		if isNotes(k) && strings.Contains(k.PickUp, "- src/big.js holds x1 to x400") {
			notes++
		}
	}
	if asks < 2 || notes != asks || !strings.Contains(r.Note, fmt.Sprintf("(%d times, about ", asks)) {
		t.Fatalf("asked for notes %d times, %d written; note %q", asks, notes, r.Note)
	}
	one := 0 // all it read, once
	for _, k := range r.Rounds {
		for _, c := range k.Calls {
			one += estimateTokens(c.Result)
		}
	}
	if m := regexp.MustCompile(`about ([\d,]+) tokens`).FindStringSubmatch(r.Note); m == nil || atoiOr(strings.ReplaceAll(m[1], ",", "")) > one+one/4 {
		t.Errorf("it had read %d tokens in all: %q", one, r.Note)
	}
}

// What a document made in a reply still holds from memory at its end, the person hears of.
func TestADocumentMadeInAReplySaysWhatNobodyRead(t *testing.T) {
	w := newWebStandIns(t)
	a, _, _ := toolApp(t, nil)
	for words, want := range map[string]string{"with names": "in book.docx stand in nothing that was read for it, so they come from the model's memory: “Erik Kravchenko”, “Port Lisbon”, “Greta Holm” and 1987.", "": ""} {
		gen, err := a.gens.Start(chatReq{Message: "use book " + w.site.URL + "/article " + words, Model: "engine:fake", Thinking: "off", Folder: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sess, _ := a.sessions.Get(gen.sessionID)
		r := sess.Messages[1]
		if r.Status != "" || len(r.Rounds) != 2 || strings.Contains(r.Note, "stand in nothing") != (want != "") || !strings.Contains(r.Note, want) {
			t.Errorf("%q: %q %q, %d rounds, note %q\n%+v", words, r.Status, r.Error, len(r.Rounds), r.Note, r.Rounds)
		}
		if want == "" {
			continue
		}
		if gen, err = a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "use book " + w.site.URL + "/article " + words, Model: "engine:fake", Thinking: "off"}); err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sess, _ = a.sessions.Get(gen.sessionID)
		if r = sess.Messages[3]; r.Status != "" || len(r.Rounds) != 2 || strings.Contains(r.Note, "stand in nothing") {
			t.Errorf("made again, with names the chat has had: %q, %d rounds, note %q", r.Status, len(r.Rounds), r.Note)
		}
	}
}

// Notes stand after the newest round, which stays whole before them; older notes go once there are newer ones.
func TestNotesTakeTheOldOnesPlace(t *testing.T) {
	note := func(s string) ToolRound { return ToolRound{PickUp: fmt.Sprintf(selfNotesLine, "```", s, "```")} }
	step := func(name string) ToolRound {
		return ToolRound{Thinking: "thinking of " + name, Calls: []ToolCall{{ID: name, Name: "read_file", Args: []byte(`{"path":"` + name + `"}`), Result: strings.Repeat(name+" says. ", 200)}}}
	}
	sent := func(rounds ...ToolRound) (string, int) {
		out, saved := compactRounds(rounds, nil)
		var b strings.Builder
		for _, m := range out {
			if c, _ := m["reasoning_content"].(string); c != "" {
				b.WriteString("(" + c + ") ")
			}
			c, _ := m["content"].(string)
			if m["role"] == "tool" {
				c = map[bool]string{true: "a.md", false: "short"}[strings.Contains(c, "says. ")]
				c = strings.Replace(c, "a.md", fmt.Sprint(m["tool_call_id"]), 1)
			}
			if isNotes(ToolRound{PickUp: c}) {
				_, c, _ = strings.Cut(c, "```\n")
				c = "notes " + strings.TrimSuffix(c, "\n```")
			}
			b.WriteString(strings.TrimSpace(c+" ") + " ")
		}
		return strings.Join(strings.Fields(b.String()), " "), saved
	}
	for want, rounds := range map[string][]ToolRound{
		"short (thinking of b) b":                     {step("a"), step("b")},
		"short (thinking of b) b notes 1":             {step("a"), step("b"), note("1")},
		"short short short (thinking of d) d notes 2": {step("a"), step("b"), note("1"), step("c"), step("d"), note("2")},
		"short short notes 1 short (thinking of d) d": {step("a"), step("b"), note("1"), step("c"), step("d")}, // no newer ones came
		"notes 1": {note("1")},
	} {
		got, saved := sent(rounds...)
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
		all, now := 0, 0
		for _, r := range rounds {
			all += roundTokens(r)
		}
		out, _ := compactRounds(rounds, nil)
		for _, m := range out {
			c, _ := m["content"].(string)
			th, _ := m["reasoning_content"].(string)
			now += len(c+th) / 3
		}
		if len(rounds) > 1 && (saved <= 0 || saved > all) || len(rounds) == 1 && saved != 0 {
			t.Errorf("%q saved %d of %d tokens (%d stay)", want, saved, all, now)
		}
	}
	if selfNotesRoom(8192) != 1024 || selfNotesRoom(32768) != 2048 || selfNotesRoom(1<<20) != 4096 {
		t.Error("the room for notes")
	}
}
