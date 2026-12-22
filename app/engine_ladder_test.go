package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ladderSpecs is two fake engines that are versions of one model (they load the same file):
// "fast", whose window is 16K and may grow to 18K, and "long", with 64K. Each logs its requests
// to its own file, with the window its server was started with (_context).
func ladderSpecs(t *testing.T, dir string) (fast, long EngineSpec, logs map[string]string) {
	t.Helper()
	model := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(model, []byte("not really a model"), 0o644); err != nil {
		t.Fatal(err)
	}
	logs = map[string]string{"fast": filepath.Join(dir, "fast.jsonl"), "long": filepath.Join(dir, "long.jsonl")}
	mk := func(id, name string, window int) EngineSpec {
		return EngineSpec{ID: id, Name: name, Port: freePort(t), Context: window, ModelPaths: []string{model},
			Command:  []string{os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", "{port}", logs[id], "{context}"},
			Thinking: []string{"off", "low", "medium", "high", "max"}, DefaultThinking: "high", StartSeconds: 30}
	}
	fast, long = mk("fast", "Fake Fast", 16384), mk("long", "Fake Long", 65536)
	fast.MaxContext = 18432
	return fast, long, logs
}

// ladderApp is an app whose engines.json has the two, as toolApp sets one up (a home with
// Documents, an Ollama with a vision model), changed by edit first.
func ladderApp(t *testing.T, edit func(fast, long *EngineSpec)) (*App, map[string]string) {
	t.Helper()
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	dir := t.TempDir()
	fast, long, logs := ladderSpecs(t, dir)
	if edit != nil {
		edit(&fast, &long)
	}
	b, _ := json.Marshal([]EngineSpec{fast, long})
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.engines.StopAll)
	e := newLookEyes(t)
	a.ollama = NewOllamaMonitor(a, e.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	return a, logs
}

// requestsIn is requests for a log that may not be there yet (an engine never asked).
func requestsIn(t *testing.T, path string) []map[string]any {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return requests(t, path)
}

func managerWith(t *testing.T, specs ...EngineSpec) *EngineManager {
	t.Helper()
	dir := t.TempDir()
	b, _ := json.Marshal(specs)
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return NewEngineManager(&App{}, dir)
}

// The versions of one model make one ladder: by the model file they load, or engines.json's
// family; the one with the smaller largest window first, each engine's window as set, then its
// max_context, every rung bigger than the one before.
func TestTheVersionsOfOneModelMakeALadder(t *testing.T) {
	spec := func(id string, window, max int, file, family string, lend bool) EngineSpec {
		return EngineSpec{ID: id, Name: "N " + id, Command: []string{"x"}, Port: 1, Context: window, MaxContext: max, ModelPaths: []string{file}, Family: family, Lend: lend}
	}
	m := managerWith(t,
		spec("long", 131072, 0, "/m/qwen4.gguf", "", false),
		spec("fast", 32768, 98304, "/m/qwen4.gguf", "", true),
		spec("other", 65536, 0, "/m/other.gguf", "", true),
		spec("q8", 65536, 0, "/m/qwen4-q8.gguf", "Qwen4", true),
		spec("q3", 16384, 49152, "/m/qwen4-q3.gguf", "qwen4", true),
	)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	got := func(id string, lent bool) string {
		var parts []string
		for _, r := range m.ladderLocked(id, lent) {
			parts = append(parts, fmt.Sprintf("%s@%dK", r.ID, r.Window/1024))
		}
		return strings.Join(parts, " ")
	}
	for _, c := range []struct {
		id   string
		lent bool
		want string
	}{
		{"fast", false, "fast@32K fast@96K long@128K"},
		{"long", false, "fast@32K fast@96K long@128K"}, // whichever is asked for
		{"fast", true, "fast@32K fast@96K"},            // long isn't lent
		{"long", true, "fast@32K fast@96K long@128K"},  // the lent versions, and its own
		{"other", true, "other@64K"},
		{"other", false, "other@64K"},
		{"q8", false, "q3@16K q3@48K q8@64K"}, // a family by name, any case
	} {
		if g := got(c.id, c.lent); g != c.want {
			t.Errorf("%s (lent %v): %s, want %s", c.id, c.lent, g, c.want)
		}
	}
	// What fits: the first rung that holds the request, else the top.
	lad := m.ladderLocked("fast", false)
	for need, want := range map[int]string{1000: "fast@32K", 32768: "fast@32K", 40000: "fast@96K", 98305: "long@128K", 500000: "long@128K"} {
		if r := m.fitLocked(lad, need); fmt.Sprintf("%s@%dK", r.ID, r.Window/1024) != want {
			t.Errorf("need %d: %s@%d, want %s", need, r.ID, r.Window, want)
		}
	}
	// A version running with a window that holds the request is used as it is: grown...
	fast, _ := m.getLocked("fast")
	fast.status, fast.cmd, fast.ctx, fast.grown = "ready", fakeCmd(), 98304, true
	if r := m.fitLocked(lad, 1000); r.ID != "fast" || r.Window != 98304 {
		t.Errorf("a grown window that holds it: %+v", r)
	}
	// ...but one left from before the slider moved (not grown, not as set) starts again as set.
	fast.grown = false
	if r := m.fitLocked(lad, 1000); r.Window != 32768 {
		t.Errorf("a window left from before: %+v", r)
	}
	// A slower version that runs doesn't keep a chat the fast one holds.
	fast.status, fast.cmd, fast.ctx = "stopped", nil, 0
	long, _ := m.getLocked("long")
	long.status, long.cmd, long.ctx = "ready", fakeCmd(), 131072
	if r := m.fitLocked(lad, 1000); r.ID != "fast" {
		t.Errorf("a short chat with the long version running: %+v", r)
	}
	if r := m.fitLocked(lad, 100000); r.ID != "long" || r.Window != 131072 {
		t.Errorf("a long chat with the long version running: %+v", r)
	}
}

// A cable pair (cable_pair.go) is a ladder of its own, even when an engine here loads the same
// file: it runs on a second computer's memory, so a chat goes on it only when the person picks it.
func TestACablePairIsALadderOfItsOwn(t *testing.T) {
	dir := t.TempDir()
	model := filepath.Join(dir, "model.gguf")
	engines, _ := json.Marshal([]EngineSpec{{ID: "solo", Name: "Solo", Command: []string{"x"}, Port: freePort(t), Context: 32768, MaxContext: 65536, ModelPaths: []string{model}}})
	pairs, _ := json.Marshal(cableSaved{Pairs: []PairSpec{{ID: "both", Name: "Both", Model: model, Peer: "b", PeerName: "FX1", Share: 40, Port: freePort(t), Context: 131072}}})
	for name, b := range map[string][]byte{"engines.json": engines, "pairs.json": pairs} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.engines.StopAll)
	if s, ok := a.engines.Spec("both"); !ok || s.Pair == nil || s.ModelPaths[0] != model {
		t.Fatalf("the pair's engine: %+v", s)
	}
	for id, want := range map[string]string{"solo": "solo@32K solo@64K", "both": "both@128K"} {
		var got []string
		for _, r := range a.engines.ladder(id, false) {
			got = append(got, fmt.Sprintf("%s@%dK", r.ID, r.Window/1024))
		}
		if g := strings.Join(got, " "); g != want {
			t.Errorf("%s: %s, want %s", id, g, want)
		}
	}
	if a.engines.SameModel("solo", "both") {
		t.Error("a chat on one would keep its work on the other")
	}
	for _, v := range a.engines.Views() {
		if v.ID == "both" && (v.Grows || v.Family != "") {
			t.Errorf("the page would offer the pair as a version of the other: %+v", v)
		}
	}
}

// A version shared only when someone picks it by name (the Shared switch) is no rung for a step that
// named another version: the network is told the window without it, and nothing moves up onto it
// unasked. A step that names it has the whole ladder, as a chat here has.
func TestAVersionSharedByNameOnlyIsNoRungForOthers(t *testing.T) {
	spec := func(id string, window, max int, byName bool) EngineSpec {
		return EngineSpec{ID: id, Name: "N " + id, Command: []string{"x"}, Port: 1, Context: window, MaxContext: max, ModelPaths: []string{"/m/qwen4.gguf"}, Lend: true, ByNameOnly: byName}
	}
	m := managerWith(t, spec("fast", 32768, 98304, false), spec("long", 131072, 0, true))
	for _, c := range []struct {
		id   string
		lent bool
		want string
	}{{"fast", true, "fast@32K fast@96K"}, {"long", true, "fast@32K fast@96K long@128K"}, {"fast", false, "fast@32K fast@96K long@128K"}} {
		var got []string
		for _, r := range m.ladder(c.id, c.lent) {
			got = append(got, fmt.Sprintf("%s@%dK", r.ID, r.Window/1024))
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s (lent %v): %s, want %s", c.id, c.lent, g, c.want)
		}
	}
}

// A new chat on a small window has nothing to sum up and nowhere to grow: it goes as it is, with no
// word of compacting and no request but its own. The room kept for thinking is a quarter of the
// window at most, so Low (8,192 anywhere else) fits 16K beside Chimera's note and tools.
func TestANewChatOnASmallWindowGoesAsItIs(t *testing.T) {
	s := EngineSpec{Thinking: []string{"off", "low", "high", "max"}, DefaultThinking: "high"}
	for _, c := range []struct {
		level     string
		top, want int
	}{{"low", 16384, 4096}, {"max", 32768, 8192}, {"max", 131072, 32768}, {"high", 1048576, 16384}, {"off", 8192, 4096}} {
		if got := reserveRoom(s, c.level, 0, c.top); got != c.want {
			t.Errorf("%s on %d: %d, want %d", c.level, c.top, got, c.want)
		}
	}
	for _, c := range []struct {
		window int
		level  string
	}{{16384, "low"}, {10240, "low"}, {32768, "max"}} { // the second is short of room even so
		a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = c.window })
		gen, err := a.gens.Start(chatReq{Message: "hello there", Model: "engine:fake", Thinking: c.level})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sess, _ := a.sessions.Get(gen.sessionID)
		if r := sess.Messages[1]; r.Status != "" || r.Content != "Hello there." || r.Note != "" || r.Compacted || sess.Compact != nil {
			t.Errorf("%d on %s: %q %q, note %q", c.window, c.level, r.Status, r.Content, r.Note)
		}
		if n := len(requests(t, logPath)); n != 1 {
			t.Errorf("%d on %s: %d requests", c.window, c.level, n)
		}
	}
}

// Jobs' answers go whole on later messages (staysWhole), so a chat can hold more of them than its
// window beside few words of its own: they count as something to sum up, and the next message goes.
func TestAChatFullOfJobsAnswersIsSummedUp(t *testing.T) {
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = 32768 })
	gen, err := a.gens.Start(chatReq{Message: "have the others research it", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	id := gen.sessionID
	a.sessions.Update(id, func(s *Session) {
		s.Messages[1].Rounds = []ToolRound{{Calls: []ToolCall{{ID: "j", Name: "job_results", Args: json.RawMessage(`{}`), Shown: "Waited 2 min for the jobs: 4 of 4 done",
			Result: "4 of 4 jobs are over.\n" + strings.Repeat("A goat's horns sweep back over its neck. ", 1900)}}}} // about 26,000 tokens
	})
	if gen, err = a.gens.Start(chatReq{SessionID: id, Message: "thanks", Model: "engine:fake", Thinking: "off"}); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(id)
	if r := sess.Messages[3]; r.Status != "" || r.Error != "" || !r.Compacted || sess.Compact == nil || sess.Compact.Upto != 2 {
		t.Fatalf("the next message: %q %q, note %q, compaction %+v", r.Status, r.Error, r.Note, sess.Compact)
	}
	reqs := requests(t, logPath)
	if last := fmt.Sprint(reqs[len(reqs)-1]["messages"]); strings.Count(last, "horns sweep back") > 200 || !strings.Contains(last, "have the others research it") {
		t.Fatalf("what it was sent: %.600s", last)
	}
	// The summary was written from them, though they're in no one's words.
	if sum := fmt.Sprint(reqs[len(reqs)-2]["messages"]); !strings.Contains(sum, "What its jobs on the person's other computers gave back: 4 of 4 jobs are over.") {
		t.Fatalf("what the summary was written from: %.900s", sum)
	}
}

// fakeCmd stands in for a running server's command in tests that never start one.
func fakeCmd() *exec.Cmd { return &exec.Cmd{} }

// The room a request should have grows with the thinking; a step from another computer needs
// no more than its asker's longest reply.
func TestGrowRoomFollowsTheThinking(t *testing.T) {
	s := EngineSpec{Thinking: []string{"off", "low", "high", "xhigh"}, DefaultThinking: "high"}
	for level, want := range map[string]int{"off": 4096, "low": 8192, "high": 16384, "": 16384, "xhigh": 32768, "max": 32768} {
		if got := growRoom(s, level, 0); got != want {
			t.Errorf("%q: %d, want %d", level, got, want)
		}
	}
	if got := growRoom(EngineSpec{}, "high", 0); got != 8192 {
		t.Errorf("no thinking levels: %d", got)
	}
	if got := growRoom(s, "xhigh", 2000); got != 2512 {
		t.Errorf("a step with a 2,000-token reply: %d", got)
	}
}

// max_context is the most an engine holds here. An engine that grows starts a chat with the window
// engines.json gives it (one the slider set before is let go), and the slider is how far a chat on
// its model may grow before it's compacted: as far as the model goes, kept for all its versions.
// An engine that doesn't grow keeps the slider's window, as before.
func TestTheSliderIsHowFarAChatGrows(t *testing.T) {
	dir := t.TempDir()
	fast, long, _ := ladderSpecs(t, dir)
	solo := long
	solo.ID, solo.Name, solo.Port, solo.Context, solo.MaxContext = "solo", "Solo", freePort(t), 16384, 16384
	solo.ModelPaths = []string{filepath.Join(dir, "other.gguf")}
	os.WriteFile(solo.ModelPaths[0], []byte("another model"), 0o644)
	b, _ := json.Marshal([]EngineSpec{fast, long, solo})
	os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644)
	os.WriteFile(filepath.Join(dir, "engine-settings.json"), []byte(`{"fast": {"context": 131072}}`), 0o644)
	m := NewEngineManager(&App{}, dir)
	if s, _ := m.Spec("fast"); !s.Grows || s.context() != 16384 || s.topWindow() != 18432 || s.FillAnswer {
		t.Fatalf("an engine that grows, with a window the slider set before: %d (top %d, grows %v)", s.context(), s.topWindow(), s.Grows)
	}
	ladderOf := func(id string) string {
		for _, v := range m.Views() {
			if v.ID == id {
				var parts []string
				for _, r := range v.Ladder {
					parts = append(parts, fmt.Sprintf("%s@%dK", r.ID, r.Window/1024))
				}
				return fmt.Sprintf("%s limit %dK of %dK", strings.Join(parts, " "), v.Limit/1024, v.LadderMax/1024)
			}
		}
		return ""
	}
	if got := ladderOf("long"); got != "fast@16K fast@18K long@64K limit 64K of 64K" {
		t.Fatalf("as far as the model goes: %s", got)
	}
	if _, err := m.SetContext("fast", 131072); err == nil || !strings.Contains(err.Error(), "Fake holds at most 64K tokens on this computer") {
		t.Fatalf("past the most the model holds: %v", err)
	}
	if _, err := m.SetContext("fast", 8192); err == nil || !strings.Contains(err.Error(), "chats on Fake start at 16K tokens, so they can't grow to less") {
		t.Fatalf("under where a chat starts: %v", err)
	}
	if _, err := m.SetContext("fast", 24576); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"fast", "long"} { // set on one version, it's the model's
		if got := ladderOf(id); got != "fast@16K fast@18K long@24K limit 24K of 64K" {
			t.Fatalf("%s with the slider at 24K: %s", id, got)
		}
	}
	if _, err := m.SetContext("long", 65536); err != nil {
		t.Fatal(err)
	}
	if got := ladderOf("fast"); got != "fast@16K fast@18K long@64K limit 64K of 64K" {
		t.Fatalf("the slider back at the top: %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "engine-settings.json")); strings.Contains(string(b), "limit") || strings.Contains(string(b), "131072") {
		t.Fatalf("the settings at the top: %s", b)
	}
	// One that doesn't grow: the slider sets its window, up to its max_context.
	if s, _ := m.Spec("solo"); s.Grows {
		t.Fatal("solo grows")
	}
	if _, err := m.SetContext("solo", 32768); err == nil || !strings.Contains(err.Error(), "holds at most 16K tokens on this computer (its max_context") {
		t.Fatalf("solo past its max_context: %v", err)
	}
	if _, err := m.SetContext("solo", 8192); err != nil {
		t.Fatal(err)
	}
	if s, _ := m.Spec("solo"); s.context() != 8192 || !s.FillAnswer {
		t.Fatalf("solo's window: %d", s.context())
	}
	if !m.SameModel("fast", "long") || m.SameModel("fast", "solo") || !m.SameModel("x", "x") {
		t.Fatal("SameModel")
	}
	if names := m.ModelNames("long"); len(names) != 2 || names[0] != "Fake Fast" || names[1] != "Fake Long" {
		t.Fatalf("ModelNames: %q", names)
	}
	// Set down, the ladder ends at the slider, on the fastest version that holds it.
	vers := []EngineSpec{{ID: "f", Context: 32768, MaxContext: 98304}, {ID: "l", Context: 131072}}
	for limit, want := range map[int]string{0: "f@32K f@96K l@128K", 131072: "f@32K f@96K l@128K", 65536: "f@32K f@64K",
		114688: "f@32K f@96K l@112K", 16384: "f@32K", 32768: "f@32K", 98304: "f@32K f@96K"} { // a chat starts at 32K: never less
		var parts []string
		for _, r := range limitLadder(fullLadder(vers), vers, limit) {
			parts = append(parts, fmt.Sprintf("%s@%dK", r.ID, r.Window/1024))
		}
		if got := strings.Join(parts, " "); got != want {
			t.Errorf("limit %d: %s, want %s", limit, got, want)
		}
	}
}

// A lent engine offers the network the top of its lent ladder, so another computer's longer
// chat is sent to it and moves up here; a version that isn't lent doesn't count.
func TestALentLadderOffersItsTopWindow(t *testing.T) {
	dir := t.TempDir()
	fast, long, _ := ladderSpecs(t, dir)
	fast.Lend, long.Lend = true, true
	other := long
	other.ID, other.Name, other.Port, other.Context, other.Lend = "longer", "Fake Longer", freePort(t), 262144, false
	b, _ := json.Marshal([]EngineSpec{fast, long, other})
	os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644)
	m := NewEngineManager(&App{}, dir)
	lent := m.Lent()
	if len(lent) != 2 || lent[0].Name != "fast" || lent[0].Context != 16384 || lent[0].CtxMax != 65536 || lent[1].CtxMax != 65536 {
		t.Fatalf("%+v", lent)
	}
}

// A reply whose tool rounds outgrow the fast version's window goes on with the long one: the
// chat moves with everything it holds (the reply's rounds whole, not made smaller), the fast one
// stops, and the reply says so. The user's ask, Dec 16 2026: FX1's two Qwen 4 engines.
func TestAReplyMovesUpItsLadderMidway(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logs := ladderApp(t, nil)
	gen, err := a.gens.Start(chatReq{Message: "use bigthen src/big.js", Model: "engine:fast", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	fastReqs, longReqs := requestsIn(t, logs["fast"]), requestsIn(t, logs["long"])
	if len(fastReqs) != 1 || fastReqs[0]["_context"] != "16384" {
		t.Fatalf("the fast one's requests: %d (%v)", len(fastReqs), fastReqs)
	}
	if len(longReqs) != 2 || longReqs[0]["_context"] != "65536" {
		t.Fatalf("the long one's requests: %d", len(longReqs))
	}
	// The long one is sent the whole chat: the note it started with, the file read whole.
	sent := fmt.Sprint(longReqs[0]["messages"])
	if strings.Contains(sent, "taken out of the chat to make room") || !strings.Contains(sent, "const x900 = 900;") {
		i := max(0, strings.Index(sent, "role:tool")-200)
		t.Fatalf("what the long one read: %.1200s", sent[i:])
	}
	if fmt.Sprint(fastReqs[0]["messages"].([]any)[0]) != fmt.Sprint(longReqs[0]["messages"].([]any)[0]) {
		t.Fatal("the chat's note changed as it moved")
	}
	if !strings.Contains(fmt.Sprint(fastReqs[0]["messages"]), "which grows as the chat needs, up to 65,536 tokens") {
		t.Fatal("the room line doesn't say the window grows")
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	r := sess.Messages[1]
	if r.Status != "" || r.Cut || len(r.Rounds) != 2 || r.Model != "Fake Long" || !strings.HasPrefix(r.Content, "Tool said:") {
		t.Fatalf("the reply: %q, cut %v, %d rounds, by %q: %q", r.Status, r.Cut, len(r.Rounds), r.Model, r.Content)
	}
	if !strings.Contains(r.Note, "moved the chat to Fake Long, with a 64K-token window, when it took about") || strings.Contains(r.Note, "To make room") {
		t.Fatalf("the reply's note: %q", r.Note)
	}
	if a.engines.Running("fast") || !a.engines.Running("long") {
		t.Fatal("the fast one should have stopped, the long one be running")
	}
	if sess.Start == nil || sess.Start.Engine != "fast" {
		t.Fatalf("the chat's start: %+v", sess.Start)
	}

	// Its next message is the long one's too (the chat is long now), with the same note, the
	// rounds the long one wrote going back to it as its own.
	gen2, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "thanks", Model: "engine:fast", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen2)
	longReqs = requestsIn(t, logs["long"])
	if len(longReqs) != 3 || len(requestsIn(t, logs["fast"])) != 1 {
		t.Fatalf("the next message went to the wrong one: %d long requests", len(longReqs))
	}
	if next := fmt.Sprint(longReqs[2]["messages"]); !strings.Contains(next, "const x900 = 900;") || !strings.Contains(next, "thanks") {
		t.Fatalf("the next message's request: %.300s", next)
	}
	sess, _ = a.sessions.Get(gen.sessionID)
	if r := sess.Messages[3]; r.Model != "Fake Long" || strings.Contains(r.Note, "moved") {
		t.Fatalf("the next reply: by %q, note %q", r.Model, r.Note)
	}
}

// Within one engine the ladder goes from its window to its max_context: the reply starts it
// again with that, and goes on.
func TestAReplyGrowsItsEnginesWindow(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logs := ladderApp(t, func(fast, long *EngineSpec) { fast.MaxContext = 49152 })
	gen, err := a.gens.Start(chatReq{Message: "use bigthen src/big.js", Model: "engine:fast", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	fastReqs := requestsIn(t, logs["fast"])
	if len(fastReqs) != 3 || fastReqs[0]["_context"] != "16384" || fastReqs[1]["_context"] != "49152" || fastReqs[2]["_context"] != "49152" {
		t.Fatalf("the fast one's windows: %d requests", len(fastReqs))
	}
	if n := len(requestsIn(t, logs["long"])); n != 0 {
		t.Fatalf("the long one had %d requests", n)
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	r := sess.Messages[1]
	if r.Status != "" || r.Model != "Fake Fast" || !strings.Contains(r.Note, "started Fake Fast again with a 48K-token window when the chat took about") {
		t.Fatalf("the reply: %q by %q, note %q", r.Status, r.Model, r.Note)
	}
	// The grown window stays while it runs: a short chat now uses it as it is.
	for _, v := range a.engines.Views() {
		if v.ID == "fast" && (v.RunningContext != 49152 || !v.Grown || v.Context != 16384 || len(v.Ladder) != 3) {
			t.Fatalf("the fast one's view: running %d, grown %v, set %d, ladder %+v", v.RunningContext, v.Grown, v.Context, v.Ladder)
		}
	}
	gen2, _ := a.gens.Start(chatReq{Message: "hello", Model: "engine:fast", Thinking: "off"})
	waitSaved(t, a, gen2)
	if fastReqs = requestsIn(t, logs["fast"]); len(fastReqs) != 4 || fastReqs[3]["_context"] != "49152" {
		t.Fatalf("a short chat after: %d requests, the last with %v", len(fastReqs), fastReqs[len(fastReqs)-1]["_context"])
	}
}

// A chat starts each reply on the fastest version that holds it: a long one goes straight to the
// long version (no start of the fast one first), and a short one picked for the long version goes
// to the fast one, which the long one makes way for.
func TestAReplyStartsOnTheFastestVersionThatHoldsIt(t *testing.T) {
	a, logs := ladderApp(t, nil)
	long := "Please read this. " + strings.Repeat("All work and no play makes a long chat. ", 3000) // about 40,000 tokens
	gen, err := a.gens.Start(chatReq{Message: long, Model: "engine:fast", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if n := len(requestsIn(t, logs["fast"])); n != 0 {
		t.Fatalf("the fast one was asked %d times", n)
	}
	if reqs := requestsIn(t, logs["long"]); len(reqs) != 1 || reqs[0]["_context"] != "65536" {
		t.Fatalf("the long one's requests: %d", len(reqs))
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	if r := sess.Messages[1]; r.Status != "" || r.Model != "Fake Long" || !strings.Contains(r.Note, "moved the chat to Fake Long") {
		t.Fatalf("a long chat: %q by %q, note %q", r.Status, r.Model, r.Note)
	}
	gen2, err := a.gens.Start(chatReq{Message: "hello", Model: "engine:long", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen2)
	if reqs := requestsIn(t, logs["fast"]); len(reqs) != 1 || reqs[0]["_context"] != "16384" {
		t.Fatalf("a short chat picked for the long one: %d fast requests", len(reqs))
	}
	sess, _ = a.sessions.Get(gen2.sessionID)
	if r := sess.Messages[1]; r.Model != "Fake Fast" || !strings.Contains(r.Note, "wrote this reply with Fake Fast, a faster version of the model that holds this chat") {
		t.Fatalf("a short chat: by %q, note %q", r.Model, r.Note)
	}
	if a.engines.Running("long") {
		t.Fatal("the long one didn't make way")
	}
	// Typing to a chat that long starts the version and window its message is to get.
	a.engines.Stop("fast")
	if ok, why := a.engines.TypingStartFor("fast", 40000, "off"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "long", "ready")
	if a.engines.Running("fast") {
		t.Fatal("typing started the fast one for a long chat")
	}
}

// The model picker shows a model's versions as one entry, named for what they share, or for
// engines.json's family as written.
func TestAModelsVersionsShareOneName(t *testing.T) {
	v := func(name, family string) EngineSpec { return EngineSpec{Name: name, Family: family} }
	for _, c := range []struct {
		vers []EngineSpec
		want string
	}{
		{[]EngineSpec{v("Qwen 4 35B-A3B (8K–96K, fast)", ""), v("Qwen 4 35B-A3B (128K)", "")}, "Qwen 4 35B-A3B"},
		{[]EngineSpec{v("Qwen 4 fast", "Qwen 4 35B-A3B"), v("Qwen 4 long", "Qwen 4 35B-A3B")}, "Qwen 4 35B-A3B"},
		{[]EngineSpec{v("Deep", ""), v("Other", "")}, "Deep"},
		{[]EngineSpec{v("Qwen 4 - fast", ""), v("Qwen 4 - long", "")}, "Qwen 4"},
	} {
		if got := ladderName(c.vers); got != c.want {
			t.Errorf("%v: %q, want %q", c.vers, got, c.want)
		}
	}
	a, _ := ladderApp(t, nil)
	for _, e := range a.engines.Views() {
		if e.LadderName != "Fake" { // "Fake Fast" and "Fake Long"
			t.Fatalf("%s's ladder name: %q", e.ID, e.LadderName)
		}
	}
}

// A chat that no longer fits the biggest window its model has here, even with earlier tool results
// and thinking taken out, is compacted by itself before the reply: the engine sums up its middle with
// its thinking off, the reply goes on with the shorter chat, and the chat keeps every message, with
// the summary as the Compact button would leave it (Undo sends it whole again). The user's ask, Dec 16
// 2026: chats compacted by themselves once they reach the most the model holds.
func TestAChatTooLongForItsModelIsCompactedByItself(t *testing.T) {
	// Chimera's note and sixteen tools take about 8,000 tokens of it.
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = 36864 })
	long := func(n int) string { // about 7,000 tokens, its mark at the end
		return fmt.Sprintf("Message %d. ", n) + strings.Repeat("All work and no play makes a long chat. ", 520) + fmt.Sprintf("END-OF-MESSAGE-%d", n)
	}
	id := ""
	for i := 1; i <= 4; i++ {
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: long(i), Model: "engine:fake", Thinking: "off"})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		id = gen.sessionID
		if s, _ := a.sessions.Get(id); i < 4 && s.Compact != nil {
			t.Fatalf("compacted after message %d", i)
		}
	}
	sess, _ := a.sessions.Get(id)
	c := sess.Compact
	if c == nil || c.Upto != 4 || c.Model != "Fake Flash" || !strings.Contains(c.Summary, "thinking off: true") {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	r := sess.Messages[7]
	if r.Status != "" || r.Content != "Hello there." || !r.Compacted || !strings.Contains(r.Note, "so Chimera had Fake Flash sum up messages 2 to 4 (about") {
		t.Fatalf("the reply: %q %q, note %q", r.Status, r.Content, r.Note)
	}
	reqs := requests(t, logPath)
	last := fmt.Sprint(reqs[len(reqs)-1]["messages"])
	if !strings.Contains(last, "messages 2 to 4 of this chat were shortened to the summary below") || strings.Contains(last, "END-OF-MESSAGE-2") {
		t.Fatalf("what the reply was sent: %.400s", last)
	}
	for _, keep := range []string{"END-OF-MESSAGE-1", "END-OF-MESSAGE-3", "END-OF-MESSAGE-4"} {
		if !strings.Contains(last, keep) {
			t.Fatalf("the reply wasn't sent %s whole", keep)
		}
	}
	if len(sess.Messages) != 8 || !strings.Contains(sess.Messages[2].Content, "END-OF-MESSAGE-2") {
		t.Fatal("the chat lost a message")
	}
}

// With the slider set down, a chat grows only that far and is compacted there, sooner than the
// model's biggest window would have it: the user's "unless the slider is set down; to which then
// chats would just compact faster" (Dec 17 2026).
func TestASliderSetDownCompactsChatsSooner(t *testing.T) {
	a, logs := ladderApp(t, nil) // fast 16K to 18K, long 64K
	if _, err := a.engines.SetContext("fast", 24576); err != nil {
		t.Fatal(err)
	}
	msg := func(n int) string { // about 5,000 tokens, its mark at the end
		return fmt.Sprintf("Message %d. ", n) + strings.Repeat("All work and no play makes a long chat. ", 375) + fmt.Sprintf("END-OF-MESSAGE-%d", n)
	}
	id := ""
	for i := 1; i <= 3; i++ {
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: msg(i), Model: "engine:fast", Thinking: "off"})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		id = gen.sessionID
	}
	sess, _ := a.sessions.Get(id)
	// The summary's writer goes by the model's name as the picker shows it, not the version's (Dec 17 2026).
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Model != "Fake" {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	if r := sess.Messages[5]; r.Status != "" || r.Model != "Fake Long" || !strings.Contains(r.Note, "sum up messages 2 to 4") {
		t.Fatalf("the third reply: %q by %q, note %q", r.Status, r.Model, r.Note)
	}
	reqs := requestsIn(t, logs["long"])
	if len(reqs) == 0 {
		t.Fatal("the long version was never asked")
	}
	for _, r := range reqs {
		if r["_context"] != "24576" {
			t.Fatalf("the long version ran with %v, past the slider", r["_context"])
		}
	}
	if last := fmt.Sprint(reqs[len(reqs)-1]["messages"]); strings.Contains(last, "END-OF-MESSAGE-2") || !strings.Contains(last, "END-OF-MESSAGE-3") {
		t.Fatalf("what the third reply was sent: %.300s", last)
	}
}

// Compacting shows as its own phase (the user's ask, Dec 17 2026: "a compact icon animation while
// waiting for the chat to compact so visually users know when its compacting vs thinking or
// reading"): its statuses say "compacting", the engine writes the summary with its thinking off, a
// "compacted" event carries the summary as soon as it's kept, and the reply says it was compacted.
func TestCompactingShowsAsItsOwnPhase(t *testing.T) {
	a, _ := engineApp(t, func(s *EngineSpec) { s.Context = 16384 })
	big := strings.Repeat("All work and no play makes a long chat. ", 1500) // about 20,000 tokens
	msgs := []ChatMessage{{Role: "user", Content: big}, {Role: "assistant", Content: "Noted."}, {Role: "user", Content: "hello"}}
	var summary string
	run := engineRun{Thinking: "off", Compact: func(ctx context.Context, by compactBy, last ChatMessage) ([]ChatMessage, *Compaction, string, error) {
		sum, err := by.write(ctx, []ChatMessage{{Role: "system", Content: "You summarize the middle of a chat between a person and an AI model."}, {Role: "user", Content: "The messages to summarize: ..."}}, 300)
		if err != nil {
			return nil, nil, "", err
		}
		summary = sum
		return []ChatMessage{{Role: "user", Content: "A short start."}, {Role: "assistant", Content: sum}, last}, &Compaction{Upto: 2, Summary: sum, Model: by.model, Before: 20000, After: 300}, "summed up", nil
	}}
	var evs []genEvent
	final := a.engines.RunWith(context.Background(), "fake", msgs, run, func(ev genEvent) { evs = append(evs, ev) })
	if final.Type != "done" || !final.Compacted {
		t.Fatalf("the reply: %s (compacted %v): %s", final.Type, final.Compacted, final.Error)
	}
	if !strings.Contains(summary, "thinking off: true") {
		t.Fatalf("the summary wasn't written with thinking off: %q", summary)
	}
	phases, compacted := 0, 0
	for _, ev := range evs {
		switch {
		case ev.Type == "status" && ev.Phase == "compacting":
			phases++
			if ev.Reason != "Auto compact: Fake Flash is summarizing the context" { // the user's words, Dec 17 2026
				t.Fatalf("a compacting status: %q", ev.Reason)
			}
		case ev.Type == "status" && ev.Phase != "":
			t.Fatalf("a status in another phase: %+v", ev)
		case ev.Type == "compacted":
			compacted++
			if ev.Compaction == nil || ev.Compaction.Upto != 2 || ev.Compaction.Model != "Fake Flash" {
				t.Fatalf("the compacted event: %+v", ev.Compaction)
			}
		}
	}
	if phases < 2 || compacted != 1 {
		t.Fatalf("%d compacting statuses, %d compacted events", phases, compacted)
	}
	// After it, the statuses are plain again (reading, writing).
	if last := evs[len(evs)-1]; last.Type == "status" && last.Phase != "" {
		t.Fatalf("the last status stayed in a phase: %+v", last)
	}
}

// A message can ask for its chat to be compacted (the switch under Session → Context, the user's ask,
// Dec 17 2026): the engine sums up the chat's middle first even though it fits, and the reply says it was
// as asked. A middle too short to come out shorter, or none yet, isn't: the reply says why and goes on.
func TestAMessageCanAskForItsChatToBeCompacted(t *testing.T) {
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = 65536 })
	pad := " " + strings.Repeat("The fox runs through the forest and jumps over a mossy log. ", 60)
	chatOf := func(pad string) string {
		id := ""
		for _, m := range []string{"Message one: plan a small game.", "Message two: the hero is a fox.", "Message three: the level is a forest."} {
			gen, err := a.gens.Start(chatReq{SessionID: id, Message: m + pad, Model: "engine:fake", Thinking: "off"})
			if err != nil {
				t.Fatal(err)
			}
			waitSaved(t, a, gen)
			id = gen.sessionID
		}
		return id
	}
	ask := func(id, m string) (*Session, SessionMessage) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "engine:fake", Thinking: "off", Compact: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sess, _ := a.sessions.Get(gen.sessionID)
		return sess, sess.Messages[len(sess.Messages)-1]
	}

	id := chatOf(pad)
	sess, r := ask(id, "Message four: add a score.")
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Model != "Fake Flash" || c.After >= c.Before {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	if r.Status != "" || !r.Compacted || !strings.HasPrefix(r.Note, "As you asked, Chimera had Fake Flash sum up messages 2 to 4") {
		t.Fatalf("the reply: %q, compacted %v, note %q", r.Status, r.Compacted, r.Note)
	}
	reqs := requests(t, logPath)
	last := fmt.Sprint(reqs[len(reqs)-1]["messages"])
	if !strings.Contains(last, "messages 2 to 4 of this chat were shortened") || !strings.Contains(last, "(message 3) Message two: the hero is a fox.") ||
		strings.Count(last, "Message three: the level is a forest.") != 1 || strings.Count(last, "Message four: add a score.") != 1 {
		t.Fatalf("what the reply was sent: %.600s", last)
	}

	// A chat whose middle is short: a summary of it would be about as long.
	id = chatOf("")
	sess, r = ask(id, "Message four: add a score.")
	if sess.Compact != nil || r.Status != "" || r.Compacted || !strings.Contains(r.Note, "Chimera couldn't compact this chat as you asked: messages 2 to 6 are only about") ||
		!strings.Contains(r.Note, "too little to sum up yet") {
		t.Fatalf("a short middle: %+v, %q, compacted %v, note %q", sess.Compact, r.Status, r.Compacted, r.Note)
	}

	// A chat with nothing between its first message and the one being answered.
	sess, r = ask("", "Only one message.")
	if sess.Compact != nil || r.Status != "" || r.Compacted || !strings.Contains(r.Note, "Chimera couldn't compact this chat as you asked: there's nothing between") {
		t.Fatalf("nothing to compact: %q, compacted %v, note %q", r.Status, r.Compacted, r.Note)
	}
}

// A compaction asked for in an engine's chat counts what the summed-up replies' tool rounds took, as
// they're sent until then: a middle of few words but a long file read is summed up, says how much it
// stood for, and the file's lines go no more.
func TestAnAskedCompactionCountsTheRepliesToolRounds(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = 65536 })
	id := ""
	for _, m := range []string{"Plan a tiny game.", "use read_file src/big.js", "Thanks, now plan the second level."} {
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "engine:fake", Thinking: "off", Folder: folder})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		id = gen.sessionID
	}
	sess, _ := a.sessions.Get(id)
	if len(sess.Messages[3].Rounds) == 0 || a.compactBefore(sess, 4) >= compactAskedLeast {
		t.Fatalf("the read: %d rounds; the words alone: %d tokens", len(sess.Messages[3].Rounds), a.compactBefore(sess, 4))
	}
	gen, err := a.gens.Start(chatReq{SessionID: id, Message: "Add a score.", Model: "engine:fake", Thinking: "off", Compact: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ = a.sessions.Get(id)
	c := sess.Compact
	if c == nil || c.Upto != 4 || c.Before < 3000 || c.After >= c.Before {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	if r := sess.Messages[len(sess.Messages)-1]; !strings.HasPrefix(r.Note, "As you asked, Chimera had Fake Flash sum up messages 2 to 4 (about "+fmtNum(c.Before)) {
		t.Fatalf("the reply's note: %q", r.Note)
	}
	reqs := requests(t, logPath)
	if last := fmt.Sprint(reqs[len(reqs)-1]["messages"]); strings.Contains(last, "const x300 = 300;") || !strings.Contains(last, "messages 2 to 4 of this chat were shortened") {
		t.Fatalf("what the reply was sent: %.600s", last)
	}
}

// A message that asks for the chat to be compacted with it says how many of the newest exchanges stay whole, the
// one being answered counted, exactly: kept to the new message, everything after the first is summed up; kept to three,
// what's left between is too short, and the reply says so rather than summing up more than asked.
func TestAMessageThatCompactsKeepsWholeWhatItSays(t *testing.T) {
	a, _, _ := toolApp(t, func(s *EngineSpec) { s.Context = 65536 })
	pad := " " + strings.Repeat("The fox runs through the forest and jumps over a mossy log. ", 60)
	chat := func(keep, every int) (*Session, SessionMessage) {
		t.Helper()
		id := ""
		for _, m := range []string{"Message one: plan a small game.", "Message two: the hero is a fox.", "Message three: the level is a forest."} {
			gen, err := a.gens.Start(chatReq{SessionID: id, Message: m + pad, Model: "engine:fake", Thinking: "off", CompactEvery: every})
			if err != nil {
				t.Fatal(err)
			}
			waitSaved(t, a, gen)
			id = gen.sessionID
		}
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: "Message four: add a score.", Model: "engine:fake", Thinking: "off", Compact: true, CompactKeep: keep})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sess, _ := a.sessions.Get(id)
		return sess, sess.Messages[len(sess.Messages)-1]
	}
	for _, every := range []int{0, 3} { // with Auto compact due as well, it still goes as the message asks
		sess, r := chat(1, every)
		if c := sess.Compact; c == nil || c.Upto != 6 || !strings.HasPrefix(r.Note, "As you asked, Chimera had Fake Flash sum up messages 2 to 6 ") {
			t.Fatalf("kept to the new message, Auto compact after %d: %+v, note %q", every, c, r.Note)
		}
	}
	sess, r := chat(3, 0)
	if sess.Compact != nil || r.Status != "" || !strings.Contains(r.Note, "Chimera couldn't compact this chat as you asked: message 2 is only about") {
		t.Fatalf("kept to three: %+v, %q, note %q", sess.Compact, r.Status, r.Note)
	}
}

// Auto compact in an engine's chat (the user's ask, Dec 22 2026: "allows chats to get compacted after a set
// amount of chats"): once as many of the person's messages as they set have been answered, the engine sums the
// chat up before the next one's reply, and counts anew; with too little to sum up, the reply goes on without a word.
func TestAutoCompactWaitsForItsNumberOfMessages(t *testing.T) {
	a, _, _ := toolApp(t, func(s *EngineSpec) { s.Context = 65536 })
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	pad := " " + strings.Repeat("The fox runs through the forest and jumps over a mossy log. ", 60)
	send := func(id, m string) (*Session, SessionMessage) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "engine:fake", Thinking: "off"})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sess, _ := a.sessions.Get(gen.sessionID)
		return sess, sess.Messages[len(sess.Messages)-1]
	}
	sess, _ := send("", "Message one: plan a small game."+pad)
	id := sess.ID
	send(id, "Message two: the hero is a fox."+pad)
	send(id, "Message three: the level is a forest."+pad)
	if code, b := notesCall(t, srv, "PATCH", "/api/sessions/"+id, map[string]int{"compact_every": 2}); code != 200 {
		t.Fatalf("switching Auto compact on: %d %s", code, b)
	}
	sess, r := send(id, "Message four: add a score.") // more than two are answered already
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Len != 6 || !strings.HasPrefix(r.Note, "Auto compact had Fake Flash sum up messages 2 to 4 ") {
		t.Fatalf("the first reply with it on: %+v, note %q", c, r.Note)
	}
	if sess, r = send(id, "Message five: add a timer."); sess.Compact.Upto != 4 || r.Note != "" || r.Compacted {
		t.Fatalf("one answered since: %+v, note %q", sess.Compact, r.Note)
	}
	if sess, r = send(id, "Message six: add a pause screen."); sess.Compact.Upto != 8 || sess.Compact.Len != 10 || !strings.HasPrefix(r.Note, "Auto compact had Fake Flash sum up messages 2 to 8 ") {
		t.Fatalf("two answered since: %+v, note %q", sess.Compact, r.Note)
	}
	// Set to every message, the next is due, with next to nothing to sum up.
	if code, b := notesCall(t, srv, "PATCH", "/api/sessions/"+id, map[string]int{"compact_every": 1}); code != 200 {
		t.Fatalf("setting it to every message: %d %s", code, b)
	}
	if sess, r = send(id, "Message seven: thanks."); sess.Compact.Upto != 8 || r.Note != "" || r.Compacted || r.Status != "" || sess.CompactEvery != 1 {
		t.Fatalf("with too little to sum up: %+v, note %q, compacted %v, every %d", sess.Compact, r.Note, r.Compacted, sess.CompactEvery)
	}
}

// Auto compact in an engine's chat whose newest run took most of the window sums that run up too: only the
// message being answered goes as it is, and what the run read goes no more.
func TestAutoCompactSumsUpALongNewestRun(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = 65536 })
	id := ""
	for _, m := range []string{"Plan a tiny game.", "use read_file src/big.js", "Add a score."} {
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "engine:fake", Thinking: "off", Folder: folder, CompactEvery: 2})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		id = gen.sessionID
	}
	sess, _ := a.sessions.Get(id)
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Before < 3000 {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	reqs := requests(t, logPath)
	if last := fmt.Sprint(reqs[len(reqs)-1]["messages"]); strings.Contains(last, "const x300 = 300;") || !strings.Contains(last, "messages 2 to 4 of this chat were shortened") {
		t.Fatalf("what the reply was sent: %.600s", last)
	}
	// The button, with nothing but such a run in the chat: it goes as its summary too, and nothing stays whole.
	gen, err := a.gens.Start(chatReq{Message: "use read_file src/big.js", Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if c, err := a.gens.compactNow(context.Background(), gen.sessionID, -1); err != nil || c.Upto != 2 || c.Len != 2 || c.After >= c.Before {
		t.Fatalf("pressing Compact on one long run: %+v, %v", c, err)
	}
}

// The Compact button: in an engine's chat the engine writes the summary itself, its thinking off, and no reply is
// written.
func TestCompactThisChatIsWrittenByTheChatsEngine(t *testing.T) {
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = 65536 })
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	pad := " " + strings.Repeat("The fox runs through the forest and jumps over a mossy log. ", 60)
	id := ""
	for _, m := range []string{"Message one: plan a small game.", "Message two: the hero is a fox.", "Message three: the level is a forest.", "Message four: add a score."} {
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: m + pad, Model: "engine:fake", Thinking: "high"})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		id = gen.sessionID
	}
	if code, b := notesCall(t, srv, "POST", "/api/sessions/"+id+"/compact", map[string]int{"keep": 2}); code != 200 {
		t.Fatalf("compacting: %d %s", code, b)
	}
	sess, _ := a.sessions.Get(id)
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Model != "Fake Flash" || !strings.Contains(c.Summary, "thinking off: true") || len(sess.Messages) != 8 {
		t.Fatalf("the chat after: %d messages, %+v", len(sess.Messages), sess.Compact)
	}
	reqs := requests(t, logPath)
	if last := fmt.Sprint(reqs[len(reqs)-1]["messages"]); !strings.Contains(last, "You summarize the middle of a chat") {
		t.Fatalf("the last request: %.300s", last)
	}

	// As the page presses it, with nothing said on what stays whole: Chimera picks. At once again there's nothing new.
	if code, b := notesCall(t, srv, "DELETE", "/api/sessions/"+id+"/compact", nil); code != 200 {
		t.Fatalf("sending it whole again: %d %s", code, b)
	}
	if code, b := notesCall(t, srv, "POST", "/api/sessions/"+id+"/compact", map[string]int{}); code != 200 {
		t.Fatalf("pressing Compact: %d %s", code, b)
	}
	sess, _ = a.sessions.Get(id)
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Len != 8 || c.After >= c.Before {
		t.Fatalf("the chat after a press: %+v", c)
	}
	if code, b := notesCall(t, srv, "POST", "/api/sessions/"+id+"/compact", map[string]int{}); code == 200 || !strings.Contains(string(b), "nothing new to sum up") {
		t.Fatalf("pressing it again: %d %s", code, b)
	}
}
