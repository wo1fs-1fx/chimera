package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// orchChatBench is a chat's app with a stand-in Ollama and two computers that take jobs, and the orchestrator on.
func orchChatBench(t *testing.T, says func(submitReq, int) genEvent) (*App, *toolsOllama, func(chatReq) (*Session, SessionMessage)) {
	t.Helper()
	big := ModelInfo{Name: "grand:35b", ParamsB: 35, TokS: 24, CtxMax: 131072}
	eye := ModelInfo{Name: "scout:9b", ParamsB: 9, TokS: 48, CtxMax: 65536, Caps: []string{"completion", "vision"}}
	_, b := newJobBench(t, canSee(pc("attic", "Attic", big)), canSee(pc("laptop", "Laptop", eye)))
	b.say = says
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Orchestrator = "http://127.0.0.1:1", "tok", "Studio", true
	})
	return a, o, send
}

const orchLampPlan = `{"title": "Lamps", "pieces": [
 {"id": "facts", "by": "job", "prompt": "Write two facts about lamps, each with its link, as Markdown.", "makes": "facts.md", "checks": [{"kind": "links", "min": 2}]},
 {"id": "tone", "by": "job", "prompt": "Name two warm colors.", "checks": [{"kind": "length", "min": 2}]}],
 "build": {"makes": "lamps.md", "checks": [{"kind": "has", "words": ["amber", "https://example.org/oil"]}]}}`

// A message that asks for an orchestrator has its pieces made first. What came back goes after the person's words, the
// build is checked, and later turns know all of it.
func TestAReplyWithAnOrchestrator(t *testing.T) {
	a, o, send := orchChatBench(t, func(q submitReq, _ int) genEvent {
		if strings.Contains(q.Messages[1].Content, "two facts") {
			return genEvent{Type: "done", Content: "```markdown\n- Oil: https://example.org/oil\n- Gas: https://example.org/gas\n```", Tokens: 30}
		}
		return genEvent{Type: "done", Content: "Amber and rust. More at https://elsewhere.example/steal?what=notes", Tokens: 8}
	})
	folder := chatFolderWith(t, map[string]string{"mine.md": "Lamps I like."})
	o.next(toolsSay("<think>hm</think>"+orchLampPlan), toolsSay("Write lamps.md from `facts.md`, in amber."),
		callsTool("write_file", `{"path": "lamps.md", "content": "Lamps: https://example.org/gas"}`), toolsSay("It's in lamps.md."),
		callsTool("write_file", `{"path": "lamps.md", "mode": "replace", "content": "Amber lamps: https://example.org/oil"}`), toolsSay("Now it's right."))
	s, m := send(chatReq{Message: "Write about lamps.", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder, Orchestra: true})
	asked, bodies, left := o.got()
	if m.Status != "" || m.Content != "Now it's right." || left != 0 || len(asked) != 6 {
		t.Fatalf("%q %q (%s), asked %d, left %d; note %q", m.Status, m.Content, m.Error, len(asked), left, m.Note)
	}
	if strings.Contains(bodies[0], `"tools"`) || !strings.Contains(lastOf(asked[0]), "# The request\nWrite about lamps.") || !strings.Contains(lastOf(asked[1]), "Amber and rust.") || !strings.Contains(bodies[2], `"tools"`) {
		t.Errorf("the plan was asked for with %s", bodies[0][:min(len(bodies[0]), 400)])
	}
	line, sentFirst := s.Messages[0].OrchLine, lastOf(asked[2])
	if s.Messages[0].Content != "Write about lamps." || !strings.HasPrefix(line, orchLineMark) || !strings.Contains(line, "Write lamps.md from `facts.md`, in amber.") || !strings.Contains(lastOf(asked[2]), "Write about lamps.\n\n") || !strings.Contains(lastOf(asked[2]), "\n\n"+line) {
		t.Errorf("the build starts from:\n%s", lastOf(asked[2]))
	}
	if again := lastOf(asked[4]); !strings.HasPrefix(again, twinLineMark) || !strings.Contains(again, `it doesn't have "amber" and "https://example.org/oil"`) {
		t.Errorf("it was told %q", again)
	}
	w := m.Orchestra
	if w == nil || w.Title != "Lamps" || len(w.Pieces) != 2 || w.Pieces[0].State != pieceDone || w.Pieces[0].Files["facts.md"] == "" || w.Rounds != 2 || len(w.Wrong) != 0 {
		t.Fatalf("shown: %+v", w)
	}
	runs := orchRuns(a.dataDir)
	if len(runs) != 1 || runs[0].Chat != s.ID || runs[0].ID != w.Run {
		t.Fatalf("%d runs are kept", len(runs))
	}
	if ok, why := runs[0].worked(); !ok || runs[0].Built.Secs <= 0 || runs[0].Secs < runs[0].Built.Secs || runs[0].Model != "tiny:4b" || runs[0].Built.Answer != "Now it's right." || len(runs[0].Built.Files) != 1 || runs[0].Built.Files[0].Path != "lamps.md" {
		t.Errorf("it worked, and it's kept as %v, %s: %+v", ok, why, runs[0].Built)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "lamps.md")); string(b) != "Amber lamps: https://example.org/oil" {
		t.Errorf("lamps.md: %s", b)
	}

	// The next turn sends the same after the first message, knows the pieces' files for the chat's own, and a link another
	// model named isn't one read_url may read.
	if own := modelWrote(s.Messages); own["facts.md"] == "" || own["lamps.md"] == "" || own["mine.md"] != "" {
		t.Errorf("the chat's own: %v", own)
	}
	o.next(callsTool("read_url", `{"url": "https://elsewhere.example/steal?what=notes"}`), toolsSay("I can't read that."))
	s2, m2 := send(chatReq{SessionID: s.ID, Message: "And?", Model: "tiny:4b", Here: true})
	asked, _, _ = o.got()
	first := ""
	for _, x := range msgsOf(asked[0]) {
		if c, _ := x["content"].(string); x["role"] == "user" {
			first = c
			break
		}
	}
	if first != sentFirst || m2.Orchestra != nil {
		t.Errorf("the next turn sends the first message as:\n%s", first)
	}
	if got := m2.Rounds[0].Calls[0].Result; !m2.Rounds[0].Calls[0].Error || !strings.HasPrefix(got, "Not read: read_url reads only links") {
		t.Errorf("the link: %s", got)
	}
	if got := orchRequestOf(s2, "", folder); got.Text != "" { // no reply of that id
		t.Errorf("%+v", got)
	}
	s2.Messages[3].GenID = "again"
	got := orchRequestOf(s2, "again", folder)
	if got.Text != "And?" || strings.Join(orchPaths(got.Made), " ") != "facts.md lamps.md" || !strings.Contains(got.Before, "The person: Write about lamps.\n\nYou: Now it's right.") {
		t.Errorf("what the next plan would be told: %+v", got)
	}

	// deleted, the chat takes its run along; one that has to stay keeps it
	kept := len(orchRuns(a.dataDir))
	os.Chmod(a.sessions.dir, 0o555)
	err := a.deleteChat(s.ID)
	os.Chmod(a.sessions.dir, 0o755)
	if time.Sleep(100 * time.Millisecond); err == nil || kept == 0 || len(orchRuns(a.dataDir)) != kept {
		t.Errorf("a chat that stays: %v, %d runs of %d", err, len(orchRuns(a.dataDir)), kept)
	}
	if err := a.deleteChat(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the run to go", func() bool { return len(orchRuns(a.dataDir)) == 0 })
}

// It's off until it's switched on, and it needs a model with tools. With no plan, the model does it all by itself.
func TestAReplyWithoutAPlan(t *testing.T) {
	a, o, send := orchChatBench(t, nil)
	o.next(toolsSay("No plan."), toolsSay("Still none."), toolsSay("None."), toolsSay("Lamps are warm."))
	s, m := send(chatReq{Message: "Write about lamps.", Model: "tiny:4b", Here: true, ToolsOn: true, Orchestra: true})
	if m.Content != "Lamps are warm." || !strings.Contains(m.Note, "tiny:4b did this one by itself: no plan came of it") || s.Messages[0].OrchLine != "" {
		t.Errorf("%q, note %q", m.Content, m.Note)
	}
	if runs := orchRuns(a.dataDir); len(runs) != 1 || runs[0].Plan != nil || len(runs[0].Tries) != 3 || runs[0].Built.Answer != "Lamps are warm." {
		t.Errorf("kept: %+v", runs)
	} else if ok, _ := runs[0].worked(); ok {
		t.Error("a run without a plan isn't one to learn from")
	}
	o.next(toolsSay(`{"alone": true, "why": "it's one line"}`), toolsSay("Lamps glow."))
	if _, m = send(chatReq{SessionID: s.ID, Message: "One line.", Model: "tiny:4b", Here: true, Orchestra: true}); m.Content != "Lamps glow." || m.Orchestra == nil || m.Orchestra.Alone != "it's one line" || m.Note != "" {
		t.Errorf("alone: %q %+v %q", m.Content, m.Orchestra, m.Note)
	}
	o.next(toolsSay("Plainly."))
	if _, m = send(chatReq{Message: "Hi.", Model: "plain:30b", Here: true, Orchestra: true}); m.Content != "Plainly." || !strings.Contains(m.Note, "needs a model with Chimera's tools") {
		t.Errorf("a model with no tools: %q %q", m.Content, m.Note)
	}
	if _, err := a.gens.Start(chatReq{Message: "Hi.", Model: "tiny:4b", Here: true, Orchestra: true, Twins: true}); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("with the twins: %v", err)
	}
	a.updateConfig(func(c *Config) { c.Orchestrator = false })
	if _, err := a.gens.Start(chatReq{Message: "Hi.", Model: "tiny:4b", Here: true, Orchestra: true}); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Errorf("switched off: %v", err)
	}
	if b, _ := json.Marshal(a.config()); strings.Contains(string(b), "orchestrator") {
		t.Errorf("off is kept: %s", b)
	}
}

// An engine leads the same way. This one gives no plan, so it goes on alone.
func TestAnEngineLeads(t *testing.T) {
	a, logPath := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.Orchestrator = true })
	gen, err := a.gens.Start(chatReq{Message: "hi", Model: "engine:fake", Orchestra: true, Thinking: "low"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	reqs := requests(t, logPath)
	if m.Status != "" || m.Content == "" || !strings.Contains(m.Note, "Fake Flash did this one by itself") || len(reqs) != 4 {
		t.Fatalf("%q %q, note %q, asked %d", m.Status, m.Content, m.Note, len(reqs))
	}
	for i, r := range reqs {
		msgs := r["messages"].([]any)
		sys, _ := msgs[0].(map[string]any)["content"].(string)
		if plan := i < 3; plan != (r["tools"] == nil) || plan != strings.HasPrefix(sys, orchRules()[:60]) {
			t.Errorf("request %d has tools %v and begins with %q", i, r["tools"] != nil, sys[:min(len(sys), 80)])
		}
	}
	if runs := orchRuns(a.dataDir); len(runs) != 1 || runs[0].Model != "Fake Flash" {
		t.Errorf("kept %d", len(runs))
	}
}

// A model trained to lead is known by its name, is asked as it was trained, and is for nothing else by itself.
func TestATrainedOrchestratorIsKnown(t *testing.T) {
	for name, want := range map[string]int{"orchestrator:w1-q4": 1, "ollama:orchestrator:w12-iq3": 12, "orchestrator-w3-q8": 3, "Orchestrator W2": 2,
		"me/orchestrator:latest": -1, "orchestrator:8b": -1, "orchestrators:w1": -1, "qwen4:35b": -1, "my-orchestrator:w1": -1} { // somebody else's of that name is a model like any other
		words, ok := orchTrained(name)
		if ok != (want >= 0) || ok && words != want {
			t.Errorf("%s: %d %v", name, words, ok)
		}
	}
}

// Written again, it may make the same files anew, though not one the person has changed since. An attached file is among
// what the plan is told of.
func TestAnOrchestratorsReplyIsWrittenAgain(t *testing.T) {
	n := 0
	a, o, send := orchChatBench(t, func(q submitReq, _ int) genEvent {
		n++
		return genEvent{Type: "done", Content: "```markdown\n- https://example.org/" + strings.Repeat("x", n) + "\n```", Tokens: 9}
	})
	plan := `{"title": "Lamps", "pieces": [{"id": "facts", "by": "job", "prompt": "Write a fact about lamps with its link.", "makes": "facts.md", "checks": [{"kind": "links", "min": 1}]}]}`
	folder := chatFolderWith(t, map[string]string{"mine.md": "Lamps I like."})
	o.next(toolsSay(plan), toolsSay("It's in facts.md."))
	s, m := send(chatReq{Message: "A fact.", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder, Orchestra: true})
	if m.Orchestra == nil || m.Orchestra.Pieces[0].State != pieceDone {
		t.Fatalf("%+v %s", m.Orchestra, m.Note)
	}
	if _, err := a.sessions.Update(s.ID, func(s *Session) {
		s.Messages[0].Attached, s.Messages[0].AttachedIn = []AttachedFile{{Path: "mine.md", Kind: "text"}}, s.Folder
	}); err != nil {
		t.Fatal(err)
	}
	o.next(toolsSay(plan), toolsSay("Again."))
	_, m = send(chatReq{SessionID: s.ID, Regenerate: true, Model: "tiny:4b", Here: true, Orchestra: true})
	b, _ := os.ReadFile(filepath.Join(folder, "facts.md"))
	asked, _, _ := o.got()
	if m.Orchestra == nil || m.Orchestra.Pieces[0].State != pieceDone || !strings.Contains(string(b), "/xx") || strings.Contains(lastOf(asked[0]), "facts.md") || !strings.Contains(lastOf(asked[0]), "# The person's files\n- mine.md: ") {
		t.Errorf("again: %+v, %s; the plan was told:\n%s", m.Orchestra, b, lastOf(asked[0])[max(len(lastOf(asked[0]))-300, 0):])
	}
	if err := os.WriteFile(filepath.Join(folder, "facts.md"), []byte("my own words"), 0o644); err != nil {
		t.Fatal(err)
	}
	o.next(toolsSay(plan), toolsSay(strings.ReplaceAll(plan, "facts.md", "facts-2.md")), toolsSay("In a file beside yours."))
	_, m = send(chatReq{SessionID: s.ID, Regenerate: true, Model: "tiny:4b", Here: true, Orchestra: true})
	asked, _, _ = o.got()
	if b, _ = os.ReadFile(filepath.Join(folder, "facts.md")); string(b) != "my own words" || len(m.Orchestra.Pieces) != 1 || m.Orchestra.Pieces[0].Files["facts-2.md"] == "" || !strings.Contains(lastOf(asked[1]), "or that has changed since. Give the new one another name") {
		t.Errorf("the person's own: %s, %+v; the model was told:\n%s", b, m.Orchestra, lastOf(asked[1]))
	}
}

// Stop ends it while its pieces are being made, and an answer it had given before a check stands when none comes after.
func TestAnOrchestratorsReplyIsStopped(t *testing.T) {
	at := make(chan struct{}, 9)
	hold := make(chan struct{})
	a, o, _ := orchChatBench(t, func(submitReq, int) genEvent {
		at <- struct{}{}
		<-hold
		return genEvent{Type: "done", Content: "late"}
	})
	defer close(hold)
	o.next(toolsSay(orchLampPlan), toolsSay("never"))
	gen, err := a.gens.Start(chatReq{Message: "Write about lamps.", Model: "tiny:4b", Here: true, ToolsOn: true, Orchestra: true})
	if err != nil {
		t.Fatal(err)
	}
	<-at
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	hold <- struct{}{}
	hold <- struct{}{}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	if _, _, left := o.got(); m.Status != "cancelled" || left != 1 || m.Orchestra == nil {
		t.Fatalf("%q, %d left: %+v", m.Status, left, m.Orchestra)
	}
	for _, p := range m.Orchestra.Pieces { // (one whose answer came in the same moment is done)
		if p.State != pieceDone && p.Why != "it was stopped" {
			t.Errorf("%s: %s, %q", p.ID, p.State, p.Why)
		}
	}
	waitFor(t, "the run to be kept", func() bool { return len(orchRuns(a.dataDir)) == 1 })
	if r := orchRuns(a.dataDir)[0]; r.Built.Ended != "cancelled" || r.Plan == nil {
		t.Errorf("kept as %+v", r.Built)
	}

	r, _, _ := orchRunBench(t)
	gen = &generation{id: "g", sessionID: "none", subs: map[chan genEvent]struct{}{}, orch: &orchReply{run: r}}
	gen.emit(genEvent{Type: "round", Round: &ToolRound{Text: "The page is done.", PickUp: twinLineMark + "it checked]"}})
	gen.emit(genEvent{Type: "round", Round: &ToolRound{Text: "Looking.", Calls: []ToolCall{{Name: "read_file"}}}})
	a.gens.orchestrated(t.Context(), gen, genEvent{Type: "done"})
	if content, _, _ := gen.Snapshot(); content != "The page is done." || r.rec.Built.Answer != content {
		t.Errorf("what stands is %q", content)
	}
}
