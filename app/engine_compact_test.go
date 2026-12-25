package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What compaction keeps and what it shortens: a round's thinking and picture go, a long
// result becomes a line naming the call, long strings in the arguments a length, and short
// ones stay as they were; arguments stay JSON.
func TestARoundMadeSmaller(t *testing.T) {
	page := strings.Repeat("<p>a line of the page</p>\n", 200)
	r := ToolRound{Thinking: strings.Repeat("let me think. ", 500), Text: "Writing the page.", Calls: []ToolCall{
		{ID: "a", Name: "write_file", Args: json.RawMessage(`{"path":"game.html","content":` + jsonQuote(page) + `}`), Result: "Wrote game.html (5,200 bytes)."},
		{ID: "b", Name: "read_file", Args: json.RawMessage(`{"path":"src/big.js"}`), Result: strings.Repeat("const x = 1;\n", 400), Picture: &SentPicture{Tokens: 600}},
		{ID: "c", Name: "list_files", Args: json.RawMessage(`{}`), Result: "game.html\nsrc/"},
	}}
	s := compactRound(r, false)
	if s.Thinking != "" || s.Text != "Writing the page." || len(s.Calls) != 3 {
		t.Fatalf("%+v", s)
	}
	var args map[string]string
	if err := json.Unmarshal(s.Calls[0].Args, &args); err != nil || args["path"] != "game.html" || !strings.HasPrefix(args["content"], "<p>a line of the page</p>\n<p>") || len(args["content"]) > 260 || !strings.HasSuffix(args["content"], "… [5,200 characters, the rest taken out of the chat to make room]") {
		t.Fatalf("write_file's arguments: %s (%v)", s.Calls[0].Args, err)
	}
	if s.Calls[0].Result != "Wrote game.html (5,200 bytes)." || s.Calls[2].Result != "game.html\nsrc/" || string(s.Calls[2].Args) != "{}" {
		t.Fatalf("short ones changed: %+v", s.Calls)
	}
	if s.Calls[1].Picture != nil || !strings.HasPrefix(s.Calls[1].Result, "[Chimera: taken out of the chat to make room: read_file (src/big.js) gave back about") {
		t.Fatalf("a long result: %+v", s.Calls[1])
	}
	if r.Calls[1].Picture == nil || len(r.Calls[1].Result) < 4000 { // the round itself is left as it was
		t.Fatal("compacting changed the round it was given")
	}
	if again := compactRound(s, false); again.Calls[1].Result != s.Calls[1].Result || string(again.Calls[0].Args) != string(s.Calls[0].Args) {
		t.Fatal("compacting twice changed it again")
	}
	if roundTokens(s) >= roundTokens(r)/4 {
		t.Fatalf("saved too little: %d of %d", roundTokens(r)-roundTokens(s), roundTokens(r))
	}
	// Earlier replies in the chat: rounds made smaller, thinking dropped, the person's words kept.
	msgs := []ChatMessage{{Role: "user", Content: "make a game"},
		{Role: "assistant", Content: "Done.", Thinking: strings.Repeat("hmm ", 400), extra: &engineExtra{rounds: []ToolRound{r}}},
		{Role: "user", Content: "now add sound"}}
	small, saved := compactChat(msgs, true, true, nil)
	if saved <= 0 || small[1].Thinking != "" || small[1].toolRounds()[0].Calls[1].Result == r.Calls[1].Result || small[0].Content != "make a game" || small[2].Content != "now add sound" {
		t.Fatalf("the chat made smaller (saved %d): %+v", saved, small)
	}
	if msgs[1].Thinking == "" || msgs[1].toolRounds()[0].Calls[1].Result != r.Calls[1].Result {
		t.Fatal("compacting changed the chat it was given")
	}
	if _, saved := compactChat(msgs[:1], true, true, nil); saved != 0 {
		t.Fatalf("a chat with nothing to compact saved %d", saved)
	}
	// A pick-up's line goes whole; its cut thinking never goes (pickup.go).
	if p := compactRound(ToolRound{Thinking: "long thinking", PickUp: "the line it went on from"}, false); p.PickUp != "the line it went on from" || p.Thinking != "" {
		t.Fatalf("a pick-up made smaller: %+v", p)
	}
	// This reply's rounds: all but the newest made smaller, the newest whole (it's being answered).
	sent, savedRounds := compactRounds([]ToolRound{r, r}, nil)
	var results []string
	for _, m := range sent {
		if m["role"] == "tool" {
			results = append(results, m["content"].(string))
		}
	}
	if savedRounds <= 0 || len(results) != 6 || results[1] != s.Calls[1].Result || results[4] != toolContent(r.Calls[1], nil) || len(results[4]) < 4000 {
		t.Fatalf("this reply's rounds (saved %d): %d results", savedRounds, len(results))
	}
	if got := workRoom(32768); got != 8192 {
		t.Fatalf("working room in 32K: %d", got)
	}
	if workRoom(8192) != 4096 || workRoom(262144) != 16384 {
		t.Fatal("working room's bounds")
	}
}

// A call that holds such a line in place of the words it stands for isn't made: a job once went out whose whole task was
// "[1,050 characters, taken out of the chat to make room]", and came back as a report on that (Dec 24 2026).
func TestACopiedPlaceholderIsNoCall(t *testing.T) {
	ts, b := handsBench(t, func(int, submitReq) string { return "ok" }, pc("a", "FX1", j27))
	short := string(compactArgs(json.RawMessage(`{"jobs":[{"name":"x","task":` + jsonQuote(strings.Repeat("Look at every page of it. ", 60)) + `}]}`)))
	if !strings.Contains(short, "Look at every page of it.") {
		t.Fatalf("what the job was about: %s", short)
	}
	for name, args := range map[string]string{
		"start_jobs": short,
		"write_file": `{"path":"a.md","content":"[1,050 characters, taken out of the chat to make room]"}`,
		"edit_file":  `{"path":"a.md","old_string":"a","new_string":"b… [812 characters, the rest taken out of the chat to make room]"}`,
	} {
		if res, _, bad := toolCall(t, ts, name, args); !bad || !strings.HasPrefix(res, "Not done: “[") || !strings.Contains(res, "written out whole") {
			t.Errorf("%s: %s", name, res)
		}
	}
	if _, err := os.Stat(filepath.Join(ts.folder, "a.md")); err == nil || len(b.reqs()) > 0 {
		t.Errorf("something was done: %v, %d jobs", err, len(b.reqs()))
	}
	if res, _, bad := toolCall(t, ts, "write_file", `{"path":"a.md","content":"It was taken out of the chat to make room."}`); bad {
		t.Errorf("only like one: %s", res)
	}
}

func jsonQuote(s string) string { b, _ := json.Marshal(s); return string(b) }
