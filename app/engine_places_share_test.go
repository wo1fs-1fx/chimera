package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Several replies side by side (engine_places.go): windows that are shared and split, the versions of a model, chats with tools,
// and steps for other computers.

// A server whose command gives it several places is asked to have them share its window, unless its command says how that's to
// be. What the chats on it have between them goes by what it says then.
func TestAServerWithPlacesIsAskedToShareItsWindow(t *testing.T) {
	for command, want := range map[string]bool{
		"llama-server -m x.gguf -c 32768 -np 3":                            true,
		"llama-server --parallel 2 -c 32768":                               true,
		"/bin/sh -c llama-server -c 32768 --parallel=4 -m 'my model.gguf'": true,
		"llama-server -c 32768 -np 1":                                      false,
		"llama-server -c 32768":                                            false, // it takes four by itself, and they share
		"llama-server -c 32768 -np":                                        false,
		"llama-server -c 32768 -np 3 -kvu":                                 false,
		"llama-server -c 32768 --no-kv-unified -np 3":                      false,
		"llama-server -c 32768 --np-3 --my-parallel 3":                     false,
	} {
		if got := shareEnv(strings.Split(command, " ")); (len(got) == 1 && got[0] == "LLAMA_ARG_KV_UNIFIED=1") != want || !want && got != nil {
			t.Errorf("%s: %q", command, got)
		}
	}
	for _, c := range []struct {
		what                                   string
		window, places, asked, trained, shared int
	}{
		{"shared", 131072, 3, 131072, 262144, 131072},
		{"split in three, rounded up", 43776, 3, 131072, 262144, 131328},
		{"split in two", 16384, 2, 32768, 0, 32768},
		{"held to what its model was trained on", 262144, 3, 524288, 262144, 524288},
		{"one place", 32768, 1, 32768, 0, 32768},
		{"less than was asked for, and nobody knows why", 20000, 3, 131072, 262144, 20000},
		{"nobody knows what it was started with", 20000, 3, 0, 0, 20000},
	} {
		if got := sharedWindow(c.window, c.places, c.asked, c.trained); got != c.shared {
			t.Errorf("%s: they have %d between them, want %d", c.what, got, c.shared)
		}
	}
	if got := (keepsTo{parts: 3}).gives(131072); got != 43776 {
		t.Errorf("a third of 131,072: %d", got)
	}

	// The stand-in hears it when it has several places; one with a single one, or InferSSD's by its name, starts as before.
	inferssd := filepath.Join(t.TempDir(), "inferssd-metal")
	if err := os.Symlink(os.Args[0], inferssd); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		places int
		env    string
		at     int
		edit   func(*EngineSpec)
	}{
		"three places": {3, "1", 3, nil},
		"one place":    {1, "", 1, nil},
		"InferSSD":     {3, "", 1, func(s *EngineSpec) { s.Command[0] = inferssd }},
	} {
		a, log := placesApp(t, c.places, 3, c.edit)
		begins(a, "many", "write 1", nil).ends(t)
		end := filepath.Join(t.TempDir(), "end")
		var all []*going
		for range 3 {
			all = append(all, begins(a, "many", "until "+end, nil))
		}
		waitUntil(t, "as many as may to write", func() bool { return countEvents(placesLog(t, log), "begin") == 1+c.at })
		time.Sleep(100 * time.Millisecond)
		os.WriteFile(end, nil, 0o644)
		for _, g := range all {
			if f := g.ends(t); f.Type != "done" {
				t.Errorf("%s: %+v", name, f)
			}
		}
		if l := placesLog(t, log); l[0].Env != c.env || mostAtOnce(l) != c.at {
			t.Errorf("%s: told %q, and %d at once, want %q and %d", name, l[0].Env, mostAtOnce(l), c.env, c.at)
		}
	}
	if !(EngineSpec{Pair: &PairLink{}}).onePlace() || !(EngineSpec{SSD: &ssdEngine{}}).onePlace() || (EngineSpec{Command: []string{"/opt/llama-server"}}).onePlace() {
		t.Error("a cable pair and Chimera's own InferSSD write one at a time, llama.cpp's server doesn't have to")
	}
}

// A server that splits its window all the same gives a chat a part of it. Chimera counts with that part: what the page shows, what
// the network hears, and a chat too long for it, which is told so before it's sent.
func TestAServerThatSplitsItsWindow(t *testing.T) {
	const part = 20224 // a third of 60,000, as llama.cpp rounds it
	a, log := placesApp(t, 3, 3, func(s *EngineSpec) { s.Command = append(s.Command, "old") })
	if f := begins(a, "many", "write 3", nil).ends(t); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if v := engineView(t, a, "many"); v.Context != part || v.RunningContext != part {
		t.Errorf("the page has %d, running %d", v.Context, v.RunningContext)
	}
	if l := a.engines.Lent(); len(l) != 1 || l[0].Context != part || l[0].CtxMax != part {
		t.Errorf("the network hears %+v", l)
	}
	if got := a.engines.TextBudget("many"); got != part*3/4 {
		t.Errorf("files' text may take %d characters", got)
	}
	long := strings.Repeat("All work and no play makes a long chat. ", 2000)
	n := countEvents(placesLog(t, log), "begin")
	if f := begins(a, "many", long+"write 3", nil).ends(t); f.Type != "error" || f.Error != "This chat is too long for Many's 19K-token window." {
		t.Errorf("a chat longer than its part: %+v", f)
	}
	if got := countEvents(placesLog(t, log), "begin"); got != n {
		t.Error("it was sent all the same")
	}
	// Each part is its own: three chats that take most of theirs go side by side.
	end := filepath.Join(t.TempDir(), "end")
	var all []*going
	for range 3 {
		all = append(all, begins(a, "many", long[:len(long)/2]+"until "+end, &engineRun{Lent: true, MaxTokens: 4000}))
	}
	for _, g := range all {
		g.writes(t)
	}
	os.WriteFile(end, nil, 0o644)
	for _, g := range all {
		if f := g.ends(t); f.Type != "done" || g.beside != 3 {
			t.Errorf("beside the others: %+v, one of %d", f, g.beside)
		}
	}
	if l := placesLog(t, log); countEvents(l, "start") != 1 {
		t.Errorf("%d starts", countEvents(l, "start"))
	}

	// Another command: what the last one gave is forgotten.
	spec, _ := a.engines.Spec("many")
	spec.Command[8] = "1"
	a.engines.forgetKept(spec, "")
	if len(a.engines.keeps) != 0 {
		t.Errorf("with another command it's still %+v", a.engines.keeps)
	}
}

// Where a server splits its window, the ladder has the parts: a chat that turns out not to fit the first one's goes to the next at
// once, and a server is started with the whole of what a part is of.
func TestALadderOfWindowsThatAreSplit(t *testing.T) {
	a, log := placesApp(t, 2, 2, func(s *EngineSpec) {
		s.Context, s.MaxContext = 32768, 65536
		s.Command = append(s.Command, "old")
	})
	windows := func() (out []int) {
		for _, e := range placesLog(t, log) {
			if e.Ev == "start" {
				out = append(out, e.Window)
			}
		}
		return out
	}
	mid := strings.Repeat("All work and no play makes a long chat. ", 1400) // 19,000 tokens or so
	g := begins(a, "many", mid+"write 3", nil)
	if f := g.ends(t); f.Type != "done" || g.wrote() != 3 {
		t.Fatalf("%+v; it said %s", f, g.says())
	}
	if got := windows(); !slices.Equal(got, []int{32768, 65536}) {
		t.Errorf("it was started with %d", got)
	}
	if v := engineView(t, a, "many"); v.RunningContext != 32768 || len(v.Ladder) != 2 || v.Ladder[0].Window != 16384 || v.Ladder[1].Window != 32768 || v.LadderMax != 32768 || !v.Grown {
		t.Errorf("the page has %+v, running %d, grown %v", v.Ladder, v.RunningContext, v.Grown)
	}
	// It runs on with that for a short chat, and once it has stopped starts with the first again.
	begins(a, "many", "write 3", nil).ends(t)
	if got := windows(); len(got) != 2 {
		t.Errorf("a short chat had it started again: %d", got)
	}
	a.engines.Stop("many")
	begins(a, "many", "write 3", nil).ends(t)
	begins(a, "many", mid+"write 3", nil).ends(t)
	if got := windows(); !slices.Equal(got, []int{32768, 65536, 32768, 65536}) {
		t.Errorf("after a stop: %d", got)
	}
}

// versionsApp has two versions of one model, each with three places: "fast" with a window of 32,768 tokens, "long" with 98,304.
func versionsApp(t *testing.T, steps int) (*App, map[string]string) {
	t.Helper()
	a, logs := ladderApp(t, func(fast, long *EngineSpec) {
		for s, window := range map[*EngineSpec]int{fast: 32768, long: 98304} {
			log := s.Command[len(s.Command)-2]
			s.Context, s.MaxContext, s.Lend = window, 0, true
			s.Command = []string{os.Args[0], "-test.run=^TestFakePlacesServer$", "--", "fake-places", "{port}", log, "-c", "{context}", "-np", "3"}
		}
	})
	a.updateConfig(func(c *Config) { c.MaxSlots = steps })
	return a, logs
}

// The versions of a model run one at a time. A short chat goes beside a long one on the version that one needs, rather than wait
// for its own to be started; with nobody on it it goes to the faster one, as before.
func TestAShortChatGoesBesideALongOneOnItsVersion(t *testing.T) {
	a, logs := versionsApp(t, 3)
	end := filepath.Join(t.TempDir(), "end")
	long := begins(a, "fast", strings.Repeat("All work and no play makes a long chat. ", 3000)+"until "+end, nil)
	long.writes(t)
	short := begins(a, "fast", "write 5", nil)
	if f := short.ends(t); f.Type != "done" || short.beside != 2 || strings.Contains(short.says(), "Stopping") || strings.Contains(short.says(), "Starting") {
		t.Fatalf("a short one meanwhile: %+v, one of %d; it said %s", f, short.beside, short.says())
	}
	long.writesOn(t)
	os.WriteFile(end, nil, 0o644)
	if f := long.ends(t); f.Type != "done" {
		t.Fatalf("the long one: %+v", f)
	}
	if n := len(placesLog(t, logs["fast"])); n != 0 {
		t.Fatalf("the fast one was started (%d lines)", n)
	}
	if f := begins(a, "fast", "write 5", nil).ends(t); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if fast, long := placesLog(t, logs["fast"]), placesLog(t, logs["long"]); countEvents(fast, "begin") != 1 || countEvents(long, "begin") != 2 || countEvents(long, "start") != 1 {
		t.Errorf("by itself it should have the fast one: %d there, %d on the long one", countEvents(fast, "begin"), countEvents(long, "begin"))
	}
}

// Beside the long one it had that one's window to write in. When it has written more than there's room for, it's written anew there,
// and not on the faster version, whose window it had long outgrown.
func TestAnAnswerIsWrittenAnewWhereItHadRoom(t *testing.T) {
	a, logs := versionsApp(t, 3)
	end := filepath.Join(t.TempDir(), "end")
	long := begins(a, "fast", strings.Repeat("All work and no play makes a long chat. ", 3000)+"until "+end, nil)
	long.writes(t)
	short := begins(a, "fast", "write 60000 every 0", &engineRun{Lent: true})
	waitUntil(t, "it to stop and wait", func() bool { return strings.Contains(short.says(), "this step is written anew after them…") })
	os.WriteFile(end, nil, 0o644)
	if f, g := long.ends(t), short.ends(t); f.Type != "done" || g.Type != "done" || g.DoneReason != "" || short.wrote() != 60000 {
		t.Errorf("the long one: %+v; the other: %+v with %d pieces; it said %s", f, g, short.wrote(), short.says())
	}
	if fast, l := placesLog(t, logs["fast"]), placesLog(t, logs["long"]); len(fast) != 0 || countEvents(l, "start") != 1 || countEvents(l, "begin") != 3 {
		t.Errorf("%d lines of the fast one; the long one: %d starts, %d began", len(fast), countEvents(l, "start"), countEvents(l, "begin"))
	}
}

// A reply that needs its server for something beside its rounds, to sum up its thinking or for Remus to read it over, waits for the
// others to be off it when they leave too little room. By then that server can be gone: a step for another computer had the other
// version of the model started, or it died under the other reply. It's up again before it's asked anything.
func TestWhatsAskedAsideFindsTheServerUp(t *testing.T) {
	waits := func(g *going, after string) func() bool {
		return func() bool {
			s := g.says()
			i := strings.LastIndex(s, after)
			select {
			case <-g.done:
				return true
			default:
				return i >= 0 && strings.Contains(s[i:], "Waiting for")
			}
		}
	}
	sums := func(t *testing.T, me *going) {
		t.Helper()
		if f := me.ends(t); f.Type != "done" || f.DoneReason == "length" || me.wrote() != 40 || strings.Contains(strings.Join(me.notes, " "), "couldn't") {
			t.Errorf("its reply: %+v with %d pieces of its answer; its notes %q; it said %s", f, me.wrote(), me.notes, me.says())
		}
	}
	const thinks = "think write 14000 every 0"
	t.Run("another version had it", func(t *testing.T) {
		a, _ := versionsApp(t, 3)
		end := filepath.Join(t.TempDir(), "end")
		other := begins(a, "fast", strings.Repeat("All work and no play makes a long chat. ", 4000)+"until "+end, &engineRun{})
		other.writes(t)
		step := begins(a, "fast", "write 3", nil) // it waits: this computer's own are on
		waitUntil(t, "the step to wait", func() bool { return strings.Contains(step.says(), "Waiting for") })
		me := begins(a, "fast", thinks, &engineRun{Thinking: "high", MaxTokens: 14000})
		waitUntil(t, "it to wait for its summary", waits(me, "having it sum up"))
		os.WriteFile(end, nil, 0o644)
		if f, g := other.ends(t), step.ends(t); f.Type != "done" || g.Type != "done" {
			t.Errorf("the others: %+v, %+v", f, g)
		}
		sums(t, me)
	})
	t.Run("it died", func(t *testing.T) {
		a, log := placesApp(t, 3, 3, func(s *EngineSpec) { s.Context = 65536 })
		die := filepath.Join(t.TempDir(), "die")
		other := begins(a, "many", strings.Repeat("All work and no play makes a long chat. ", 2250)+"die "+die, &engineRun{MaxTokens: 9000})
		other.writes(t)
		me := begins(a, "many", thinks, &engineRun{Thinking: "high", MaxTokens: 14000})
		waitUntil(t, "it to wait for its summary", waits(me, "having it sum up"))
		os.WriteFile(die, nil, 0o644)
		if f := other.ends(t); f.Type != "error" {
			t.Errorf("the other: %+v", f)
		}
		sums(t, me)
		if n := countEvents(placesLog(t, log), "start"); n != 2 {
			t.Errorf("%d starts", n)
		}
	})
	// And when it doesn't come up for that, the reply goes on without, on one that's tried once more.
	t.Run("nor does it come up at once", func(t *testing.T) {
		dir := t.TempDir()
		die, fails := filepath.Join(dir, "die"), filepath.Join(dir, "fails")
		a, log := placesApp(t, 3, 3, func(s *EngineSpec) { s.Context, s.Command = 65536, append(s.Command, "fails", fails) })
		other := begins(a, "many", strings.Repeat("All work and no play makes a long chat. ", 2250)+"die "+die, &engineRun{MaxTokens: 9000})
		other.writes(t)
		why := make(chan string, 9)
		me := begins(a, "many", "write 30", &engineRun{MaxTokens: 9000, Twin: func(ctx context.Context, _ string, rounds []ToolRound, _ string, _ int, self twinOnce) string {
			if len(rounds) > 0 {
				return ""
			}
			_, _, w := self(ctx, strings.Repeat("Read this over. ", 10000), twinAtOnce, 9000, func(genEvent) {})
			why <- w
			return "Say it once more: write 40"
		}})
		waitUntil(t, "Remus to wait", waits(me, "Reading your message"))
		os.WriteFile(fails, nil, 0o644)
		os.WriteFile(die, nil, 0o644)
		other.ends(t)
		if f, w := me.ends(t), <-why; f.Type != "done" || w == "" || w == "it was stopped" || !strings.HasSuffix(me.text, "w39 ") {
			t.Errorf("its reply: %+v, %q; Remus: %q; its notes %q; it said %s", f, me.text, w, me.notes, me.says())
		}
		if n := countEvents(placesLog(t, log), "start"); n != 2 {
			t.Errorf("%d starts", n)
		}
	})
}

// Whatever comes, in whatever order, with whatever is stopped: no server ever has more on it than it has places, none is started
// again or stopped under a reply, no window is ever so full that a server ends what it's writing, and everybody gets an answer.
func TestManyRepliesOfAllSizes(t *testing.T) {
	a, logs := versionsApp(t, 3)
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	var all sync.WaitGroup
	for i := range 40 {
		size, pieces, most := r.Intn(1200), 1+r.Intn(60), 100+r.Intn(3000)
		if i%6 == 0 {
			size = 2000 + r.Intn(2500) // for the long one
		}
		lent, stopped, wait := r.Intn(4) > 0, r.Intn(7) == 0, time.Duration(r.Intn(2500))*time.Millisecond
		all.Add(1)
		go func() {
			defer all.Done()
			time.Sleep(wait)
			g := begins(a, "fast", strings.Repeat("All work and no play makes a long chat. ", size)+fmt.Sprintf("write %d every 3", pieces), &engineRun{Lent: lent, MaxTokens: most})
			if stopped {
				time.Sleep(wait / 5)
				g.stop()
			}
			select {
			case <-g.done:
			case <-time.After(75 * time.Second):
				t.Errorf("reply %d never ended; it said %s", i, g.says())
				return
			}
			if g.final.Type != "done" && !(stopped && g.final.Type == "cancelled") || g.final.Type == "done" && g.wrote() != pieces {
				t.Errorf("reply %d ended as %s %q with %d of %d pieces; it said %s", i, g.final.Type, g.final.Error, g.wrote(), pieces, g.says())
			}
		}()
	}
	all.Wait()
	for id, log := range logs {
		at := 0
		for _, e := range placesLog(t, log) {
			switch e.Ev {
			case "begin":
				if at++; at > 3 {
					t.Errorf("%s: %d at once", id, at)
				}
			case "end":
				if at--; strings.Contains(e.Why, "exceeded") {
					t.Errorf("%s: its window was full, and it ended %.20q", id, e.Words)
				}
			case "start":
				if at != 0 {
					t.Errorf("%s: started again under %d", id, at)
				}
			}
		}
	}
}

// toolChats is an app with an engine whose chats have tools (toolApp), with so many places, and starts a chat there.
func toolChats(t *testing.T, places int, edit func(*EngineSpec)) (a *App, log, folder string, chat func(message string, with func(*chatReq)) *generation) {
	t.Helper()
	folder, _ = toolFolder(t)
	a, log, _ = toolApp(t, func(s *EngineSpec) {
		s.Command = append(s.Command, "{context}") // so that it says its window
		edit(s)
	})
	if err := os.WriteFile(log+".places", []byte(strconv.Itoa(places)), 0o644); err != nil {
		t.Fatal(err)
	}
	a.updateConfig(func(c *Config) { c.MaxSlots = places })
	return a, log, folder, func(message string, with func(*chatReq)) *generation {
		t.Helper()
		req := chatReq{Message: message, Model: "engine:fake", Thinking: "off", Folder: folder}
		if with != nil {
			with(&req)
		}
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		return gen
	}
}

func savedReply(t *testing.T, a *App, gen *generation) SessionMessage {
	t.Helper()
	waitSaved(t, a, gen)
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return sess.Messages[len(sess.Messages)-1]
}

// Chats of this computer's own that use tools go side by side as well, each with its own rounds. One whose rounds outgrow the
// window has the server started again with a bigger one, once the others are off it, and those go on there.
func TestChatsWithToolsGoSideBySide(t *testing.T) {
	a, log, _, chat := toolChats(t, 3, func(s *EngineSpec) { s.Context, s.MaxContext = 131072, 196608 })
	first := chat("slow please", nil) // 12 seconds of it, 30,000 tokens kept
	waitUntil(t, "the first to write", func() bool { c, _, _ := first.Snapshot(); return c != "" })
	var all []*generation
	for range 2 {
		all = append(all, chat("use steps 7", nil)) // five rounds each
	}
	for i, gen := range all {
		if r := savedReply(t, a, gen); r.Status != "" || len(r.Rounds) != 5 || !strings.HasPrefix(r.Content, "Tool said:") {
			t.Errorf("chat %d: %q %q, %d rounds, %q", i, r.Status, r.Error, len(r.Rounds), r.Content)
		}
	}
	first.mu.Lock()
	over := first.final != nil
	first.mu.Unlock()
	if over {
		t.Fatal("the first is over: they weren't beside it")
	}
	at := 0.0
	for _, r := range requestsIn(t, log) {
		n, _ := r["_at"].(float64)
		at = max(at, n)
	}
	if at < 2 || at > 3 {
		t.Errorf("%v at once", at)
	}
	a.gens.Cancel(first.id)
	savedReply(t, a, first)
	// This one begins beside another and reads a file seven times: soon there's no room for it beside that. It waits, has the
	// server started again with a bigger window once that one is done, and goes on.
	first = chat("slow please", nil)
	waitUntil(t, "the first to write", func() bool { c, _, _ := first.Snapshot(); return c != "" })
	big := chat("Please read this. "+strings.Repeat("All work and no play makes a long chat. ", 4800), nil)
	savedReply(t, a, big)
	n := len(requestsIn(t, log))
	big = chat("use bigmany src/big.js", func(r *chatReq) { r.SessionID = big.sessionID })
	said := statusesOf(big)
	if r := savedReply(t, a, big); r.Status != "" || !strings.Contains(r.Note, "with a 192K-token window") || len(r.Rounds) != 7 || !strings.Contains(said(), "there isn't room for this one beside it yet…") {
		t.Errorf("the one that grows: %q %q, %d rounds, note %q; it said %s", r.Status, r.Error, len(r.Rounds), r.Note, said())
	}
	windows := ""
	for _, r := range requestsIn(t, log)[n:] {
		windows += fmt.Sprint(r["_context"], " of ", r["_at"], ", ")
	}
	if !strings.HasPrefix(windows, "131072 of 2, ") || !strings.HasSuffix(windows, "196608 of 1, ") {
		t.Errorf("its requests: %s", windows)
	}
	if r := savedReply(t, a, first); r.Status != "" || !strings.HasSuffix(r.Content, "Hello there.") {
		t.Errorf("the first: %q %q, %.40q", r.Status, r.Error, r.Content)
	}
	if v := engineView(t, a, "fake"); v.Busy || v.RunningContext != 196608 {
		t.Errorf("after them: busy %v, a window of %d", v.Busy, v.RunningContext)
	}
}

// A server that dies ends every reply that's on it, one that asks its person something too, or has a tool at work: the question
// is over with it. One that waited for its turn goes on, with the server started again.
func TestAServerThatDiesWhileAReplyAsksSomething(t *testing.T) {
	a, log, _, chat := toolChats(t, 2, func(s *EngineSpec) { s.Context = 131072 })
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "plan.md"), []byte("the plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	asks := chat("use read_file ~/plan.md", nil)
	waitUntil(t, "it to ask", func() bool { return len(a.gens.asking()) == 1 })
	slow := chat("slow please", nil)
	waitUntil(t, "another to write beside it", func() bool { c, _, _ := slow.Snapshot(); return c != "" })
	later := chat("which tea is it", nil)
	said := statusesOf(later)
	waitUntil(t, "a third to wait", func() bool { return strings.Contains(said(), "Waiting for Fake Flash to finish another reply…") })
	server, err := os.FindProcess(a.engines.program("fake"))
	if err != nil || server.Kill() != nil {
		t.Fatal("couldn't end the stand-in")
	}
	for _, g := range []*generation{asks, slow} {
		if r := savedReply(t, a, g); r.Status != "error" || !strings.Contains(r.Error, "Fake Flash stopped by itself") {
			t.Errorf("one that was on it: %q %q", r.Status, r.Error)
		}
	}
	if n := len(a.gens.asking()); n != 0 {
		t.Errorf("%d questions are still open", n)
	}
	if r := savedReply(t, a, later); r.Status != "" || r.Content != "Hello there." {
		t.Errorf("the one that waited: %q %q %q; it said %s", r.Status, r.Error, r.Content, said())
	}
	if reqs := requestsIn(t, log); len(reqs) != 3 {
		t.Errorf("%d requests", len(reqs))
	}
}

// A chat that waits for its person's yes needs its part of the window for nothing just then. Another that writes a long page beside
// it, and comes to the end of what's left, goes on in that, and its page is whole and saved. (It used to end in the middle, without
// a word.) The one that asked goes on once it's answered, and each has its turn.
func TestALongPageBesideAReplyThatAsksSomething(t *testing.T) {
	a, log, folder, chat := toolChats(t, 2, func(s *EngineSpec) { s.Context = 65536 })
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "plan.md"), []byte("the plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	asks := chat("use read_file ~/plan.md", nil)
	waitUntil(t, "it to ask", func() bool { return len(a.gens.asking()) == 1 })
	page := chat("use page 27000", nil)
	said := statusesOf(page)
	saved := func() string {
		b, _ := os.ReadFile(filepath.Join(folder, "page.html"))
		return strings.TrimSpace(string(b))
	}
	waitUntil(t, "the page to be saved", func() bool { return strings.HasSuffix(saved(), " p26999") })
	if n := len(a.gens.asking()); n != 1 || !strings.HasPrefix(saved(), "<!doctype html>p0 p1 ") {
		t.Errorf("%d ask, and the page begins with %.40q", n, saved())
	}
	asks.mu.Lock()
	id := asks.ask.ask.ID
	asks.mu.Unlock()
	if err := asks.answer(id, AskAnswer{Yes: true}); err != nil {
		t.Fatal(err)
	}
	if r := savedReply(t, a, asks); r.Status != "" || !strings.Contains(r.Content, "Tool said: [`~/plan.md`") {
		t.Errorf("the one that asked: %q %q %q", r.Status, r.Error, r.Content)
	}
	if r := savedReply(t, a, page); r.Status != "" || r.Cut || len(r.Rounds) != 1 || r.Note != "" || !strings.HasPrefix(r.Content, "Tool said: ") {
		t.Errorf("the page: %q %q, cut %v, %d rounds, %.80q, note %q; it said %s", r.Status, r.Error, r.Cut, len(r.Rounds), r.Content, r.Note, said())
	}
	if n := len(requestsIn(t, log)); n != 4 {
		t.Errorf("%d requests, want two for each", n)
	}
}

// A server that had no room to compute is started again by whoever comes next, but not under a reply that's still on it, its
// tools at work or a question open: that one goes on, and has it started again itself when it comes to that.
func TestAStuckServerIsntStartedAgainUnderAReply(t *testing.T) {
	was := freeBesideWait
	freeBesideWait = 10 * time.Millisecond
	defer func() { freeBesideWait = was }()
	a, _, _, chat := toolChats(t, 3, func(s *EngineSpec) { s.Context = 131072 })
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "plan.md"), []byte("the plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	asks := chat("use read_file ~/plan.md", nil)
	waitUntil(t, "it to ask", func() bool { return len(a.gens.asking()) == 1 })
	server := a.engines.program("fake")
	if r := savedReply(t, a, chat("noroom midway", nil)); r.Status != "error" || !strings.Contains(r.Error, "had no room to compute") {
		t.Fatalf("one beside it: %q %q", r.Status, r.Error)
	}
	later := chat("which tea is it", nil)
	said := statusesOf(later)
	waitUntil(t, "the next to wait", func() bool { return strings.Contains(said(), "Waiting for Fake Flash to finish another reply…") })
	time.Sleep(200 * time.Millisecond)
	if now := a.engines.program("fake"); now != server || server == 0 {
		t.Errorf("it was started again while a reply on it asked its person something (%d, then %d)", server, now)
	}
	asks.mu.Lock()
	id := asks.ask.ask.ID
	asks.mu.Unlock()
	if err := asks.answer(id, AskAnswer{Yes: true}); err != nil {
		t.Fatal(err)
	}
	if r := savedReply(t, a, asks); r.Status != "" || !strings.Contains(r.Content, "Tool said: [`~/plan.md`") {
		t.Errorf("the one that asked: %q %q %q", r.Status, r.Error, r.Content)
	}
	if r := savedReply(t, a, later); r.Status != "" || r.Content != "Hello there." {
		t.Errorf("the next: %q %q %q; it said %s", r.Status, r.Error, r.Content, said())
	}
	if now := a.engines.program("fake"); now == server {
		t.Error("it was never started again")
	}
}

// A chat whose middle is summed up has its engine to itself for that, and the others wait: before they came, and after.
func TestASummaryIsWrittenWithNothingBesideIt(t *testing.T) {
	a, log, _, chat := toolChats(t, 3, func(s *EngineSpec) { s.Context = 131072 }) // room enough for them all
	id := ""
	for _, m := range []string{"Message one: plan a small game.", "Message two: the hero is a fox.", "Message three: the level is a forest."} {
		gen := chat(m+" "+strings.Repeat("The fox runs through the forest and jumps over a mossy log. ", 60), func(r *chatReq) { r.SessionID = id })
		savedReply(t, a, gen)
		id = gen.sessionID
	}
	slow := chat("slow please", nil)
	waitUntil(t, "it to write", func() bool { c, _, _ := slow.Snapshot(); return c != "" })
	n := len(requestsIn(t, log))
	sums := chat("Message four: add a score.", func(r *chatReq) { r.SessionID, r.Compact = id, true })
	said := statusesOf(sums)
	waitUntil(t, "it to wait", func() bool { return strings.Contains(said(), "Waiting for Fake Flash to finish another reply…") })
	time.Sleep(100 * time.Millisecond)
	if got := len(requestsIn(t, log)); got != n {
		t.Fatalf("%d requests beside the first", got-n)
	}
	a.gens.Cancel(slow.id)
	if r := savedReply(t, a, sums); r.Status != "" || !r.Compacted {
		t.Errorf("the one summed up: %q %q, note %q", r.Status, r.Error, r.Note)
	}
	for _, r := range requestsIn(t, log)[n:] {
		if at, _ := r["_at"].(float64); at != 1 {
			t.Errorf("a request of it was one of %v", at)
		}
	}
}

// Its chip has no room to compute as the middle of a chat is summed up: the server is started again, the summary is written, and
// then the message is answered. It has the server to itself all the while, also one with places for several.
func TestNoRoomToComputeAsAChatIsSummedUp(t *testing.T) {
	was := freeBesideWait
	freeBesideWait = 10 * time.Millisecond
	defer func() { freeBesideWait = was }()
	for _, places := range []int{1, 3} {
		a, log, _, chat := toolChats(t, places, func(s *EngineSpec) { s.Context = 65536 })
		id := ""
		for _, m := range []string{"Message one: plan a small game.", "Message two: the hero is a fox.", "Message three: the level is a forest."} {
			gen := chat(m+" "+strings.Repeat("The fox runs through the forest and jumps over a mossy log. ", 60), func(r *chatReq) { r.SessionID = id })
			savedReply(t, a, gen)
			id = gen.sessionID
		}
		if err := os.WriteFile(log+".noroom", nil, 0o644); err != nil {
			t.Fatal(err)
		}
		server := a.engines.program("fake")
		sums := chat("Message four: add a score.", func(r *chatReq) { r.SessionID, r.Compact = id, true })
		if r := savedReply(t, a, sums); r.Status != "" || r.Content != "Hello there." || !r.Compacted {
			t.Errorf("%d places: %q %q %q, compacted %v, note %q", places, r.Status, r.Error, r.Content, r.Compacted, r.Note)
		}
		if a.engines.program("fake") == server || fileExists(log+".noroom") {
			t.Errorf("%d places: it wasn't started again", places)
		}
	}
}

// A server started outside Chimera is asked what it is as well: how much a chat gets there, and how many it has places for.
func TestAServerStartedOutsideWithPlaces(t *testing.T) {
	a, log := placesApp(t, 1, 4, func(s *EngineSpec) { s.Command = []string{"/nonexistent/should-not-run"} })
	spec, _ := a.engines.Spec("many")
	outside := exec.Command(os.Args[0], "-test.run=^TestFakePlacesServer$", "--", "fake-places", strconv.Itoa(spec.Port), log, "-c", "40960", "-np", "2")
	if err := outside.Start(); err != nil { // split: 20,480 each
		t.Fatal(err)
	}
	t.Cleanup(func() { outside.Process.Kill(); outside.Wait() })
	waitUntil(t, "it to be up", func() bool { return portBusy(spec.Port) })
	end := filepath.Join(t.TempDir(), "end")
	one, two := begins(a, "many", "until "+end, nil), begins(a, "many", "until "+end, nil)
	one.writes(t)
	two.writes(t)
	three := begins(a, "many", "write 3", nil)
	waitUntil(t, "the third to wait", func() bool { return strings.HasPrefix(three.says(), "Waiting for Many to finish another reply") })
	os.WriteFile(end, nil, 0o644)
	for _, g := range []*going{one, two, three} {
		if f := g.ends(t); f.Type != "done" {
			t.Errorf("%+v", f)
		}
	}
	if f := begins(a, "many", strings.Repeat("All work and no play makes a long chat. ", 2000)+"write 3", nil).ends(t); f.Type != "error" || f.Error != "This chat is too long for Many's 20K-token window." {
		t.Errorf("one that's too long for it: %+v", f)
	}
	if l := placesLog(t, log); mostAtOnce(l) != 2 || countEvents(l, "start") != 1 {
		t.Errorf("%d at once, %d starts", mostAtOnce(l), countEvents(l, "start"))
	}
	if v := engineView(t, a, "many"); !v.External || v.Status != "ready" || v.Context != 20480 || v.Places != 2 || !v.Shares { // for all that's known of it, they do
		t.Errorf("%+v", v)
	}
	if l := a.engines.Lent(); len(l) != 1 || l[0].CtxMax != 20480 { // no longer steps are sent to it
		t.Errorf("the network hears of %+v", l)
	}
	a.engines.Stop("many") // it's let go of, and nothing of its word is left
	a.engines.mu.Lock()
	defer a.engines.mu.Unlock()
	if e := a.engines.engines["many"]; e.ctx != 0 || e.slots != 0 || e.pool != 0 {
		t.Errorf("let go of, it still counts with %d, %d, %d", e.ctx, e.slots, e.pool)
	}
}

// Its Context slider goes on meaning something, as far as that server goes: the page and its chats have what it's set to.
func TestTheSliderOfAServerStartedOutside(t *testing.T) {
	a, log := placesApp(t, 1, 2, func(s *EngineSpec) { s.Context, s.Command = 65536, []string{"/nonexistent/should-not-run"} })
	spec, _ := a.engines.Spec("many")
	outside := exec.Command(os.Args[0], "-test.run=^TestFakePlacesServer$", "--", "fake-places", strconv.Itoa(spec.Port), log, "-c", "131072", "-np", "2")
	outside.Env = append(os.Environ(), "LLAMA_ARG_KV_UNIFIED=1")
	if err := outside.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { outside.Process.Kill(); outside.Wait() })
	waitUntil(t, "it to be up", func() bool { return portBusy(spec.Port) })
	long := strings.Repeat("All work and no play makes a long chat. ", 6000) + "write 3" // 80,000 tokens or so, as Chimera counts them
	for _, c := range []struct {
		set, has int
		ends     string
	}{
		{0, 65536, "This chat is too long for Many's 64K-token window."}, // as it's found
		{131072, 131072, ""},
		{32768, 32768, "This chat is too long for Many's 32K-token window."},
		{262144, 131072, ""}, // more than it has
	} {
		if c.set > 0 {
			if _, err := a.engines.SetContext("many", c.set); err != nil {
				t.Fatal(err)
			}
		}
		if f := begins(a, "many", long, nil).ends(t); f.Error != c.ends || c.ends == "" && f.Type != "done" {
			t.Errorf("set to %d: a chat of 80,000 tokens ended as %s %q", c.set, f.Type, f.Error)
		}
		if v := engineView(t, a, "many"); v.Context != c.has || !v.External || v.Places != 2 || !v.Shares {
			t.Errorf("set to %d: the page has %d, %d places, shared %v", c.set, v.Context, v.Places, v.Shares)
		}
		if l := a.engines.Lent(); len(l) != 1 || l[0].CtxMax != c.has {
			t.Errorf("set to %d: the network hears of %+v", c.set, l)
		}
	}
}

// More steps at once, set while replies wait, let more of them on at once.
func TestStepsAtOnceChangeWhileRepliesWait(t *testing.T) {
	a, log := placesApp(t, 3, 2, nil)
	dir := t.TempDir()
	first, end := filepath.Join(dir, "first"), filepath.Join(dir, "end")
	one, two := begins(a, "many", "until "+first, nil), begins(a, "many", "until "+end, nil)
	one.writes(t)
	two.writes(t)
	three := begins(a, "many", "until "+end, nil)
	waitUntil(t, "the third to wait", func() bool { return three.says() == waitsForMany })
	four := begins(a, "many", "until "+end, nil)
	waitUntil(t, "the fourth to wait", func() bool { return four.says() == waitsForMany })
	w := httptest.NewRecorder()
	if a.handleSettings(w, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"max_slots":3}`))); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	three.writes(t) // at once, beside the two
	if four.wrote() != 0 {
		t.Error("four at once")
	}
	os.WriteFile(first, nil, 0o644)
	one.ends(t)
	four.writes(t)
	os.WriteFile(end, nil, 0o644)
	for _, g := range []*going{two, three, four} {
		if f := g.ends(t); f.Type != "done" {
			t.Errorf("%+v", f)
		}
	}
	if l := placesLog(t, log); mostAtOnce(l) != 3 {
		t.Errorf("%d at once", mostAtOnce(l))
	}
}

// Steps for other computers, as they come from the network, go side by side, and whoever asked hears how many are written at once.
func TestStepsFromTheNetworkGoSideBySide(t *testing.T) {
	a, log := placesApp(t, 3, 3, nil)
	hub := newHandedBack(t)
	end := filepath.Join(t.TempDir(), "end")
	var all sync.WaitGroup
	for i := range 3 {
		all.Add(1)
		go func() {
			defer all.Done()
			step := &Assignment{StepID: fmt.Sprint("s", i), Kind: "chat", Model: "many", NumCtx: 32768, Messages: []ChatMessage{{Role: "user", Content: "until " + end}}, Options: map[string]any{"num_predict": 2000}}
			if f := hub.run(t, a, step); f.Error != "" {
				t.Errorf("step %d came back: %+v", i, f)
			}
		}()
	}
	waitUntil(t, "the hub to hear of three at once", func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		return hub.beside == 3
	})
	if n := mostAtOnce(placesLog(t, log)); n != 3 {
		t.Errorf("%d at once", n)
	}
	os.WriteFile(end, nil, 0o644)
	all.Wait()
}

// Beside a step's words the hub passes on how many replies its engine writes at once.
func TestWhoeverAsksHearsHowManyAreWrittenAtOnce(t *testing.T) {
	h := &Hub{steps: map[string]*hubStep{}}
	st := &hubStep{ID: "s", Assigned: "b", Status: "running", subs: map[chan hubEvent]struct{}{}}
	h.steps["s"] = st
	ch := make(chan hubEvent, 4)
	st.subs[ch] = struct{}{}
	b, _ := json.Marshal(progressReq{Content: "hello", Beside: 3})
	r := httptest.NewRequest("POST", "/v1/steps/s/progress", bytes.NewReader(b))
	r.SetPathValue("id", "s")
	h.handleProgress(httptest.NewRecorder(), r, &hubDevice{ID: "b"})
	if ev := <-ch; ev.Type != "delta" || ev.Beside != 3 || genFromHub(ev).Beside != 3 {
		t.Errorf("it passed on %+v", ev)
	}
}

// A job's pace is its computer's only when it had that to itself. Beside others it's a part of it, and next to nothing while the
// engine reads a long text for one of them: it isn't kept, and the computer isn't taken for too slow. What the job wrote by itself
// meanwhile counts, once there's enough of that.
func TestAJobBesideOthersSaysNothingOfItsComputersPace(t *testing.T) {
	d := DeviceView{ID: "b", Name: "a gaming laptop"}
	m := ModelInfo{Name: "many", TokS: 80, CtxMax: 65536}
	for _, c := range []struct {
		among      int
		tokS, solo float64
		slow       bool
		kept       float64
	}{{0, 15, 0, true, 15}, {0, 30, 0, false, 30}, {4, 15, 0, false, 0}, {2, 0.3, 0, false, 0}, {2, 40, 15, true, 15}, {2, 15, 70, false, 70}} {
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		ej := &engineJobs{app: a}
		j := &remoteJob{Name: "x", state: "running", soloTokS: c.solo}
		ej.amid(j, c.among)
		ej.amid(j, 1) // later by itself: its speed is over all of it
		ej.watchPace(j, d, m, c.tokS)
		if _, slow := a.jobPaceOf().slowNow(d, m); slow != c.slow {
			t.Errorf("%v tokens a second, one of %d, %v by itself, against %v listed: too slow %v", c.tokS, c.among, c.solo, m.TokS, slow)
		}
		if j.liveTokS != c.tokS {
			t.Errorf("it's shown as writing %v a second", j.liveTokS)
		}
		if got := j.alone(c.tokS); got != c.kept {
			t.Errorf("one of %d: kept as %v a second, want %v", c.among, got, c.kept)
		}
	}
	// By itself for a minute and a half, beside another for five, by itself for a minute: that's two and a half at 20 tokens a second.
	var p soloPace
	at := time.Now()
	for _, c := range []struct {
		secs, size, replies int
	}{{90, 60, 0}, {300, 1, 2}, {60, 60, 1}} {
		p.came(at, 6, c.replies)
		for range c.secs {
			at = at.Add(time.Second)
			p.came(at, c.size, c.replies)
		}
		if got, want := p.tokS(), map[int]float64{60: 20}[c.secs]; round1(got) != want { // before that it's too little to tell
			t.Errorf("after %d seconds more: %v tokens a second, want %v", c.secs, got, want)
		}
		at = at.Add(time.Second)
	}
}

// The same as a job is followed: at a crawl beside others it stays where it is, and its computer goes on getting jobs. Crawling by
// itself it goes to another computer, however it was before.
func TestACrawlBesideOthersMovesNoJob(t *testing.T) {
	qwen := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion"}, TokS: 400}
	wasLook := jobSlowLook // first, so it's put back only once the bench's jobs are over
	jobSlowLook = 150 * time.Millisecond
	t.Cleanup(func() { jobSlowLook = wasLook })
	for name, alone := range map[string]bool{"beside others": false, "and then by itself": true} {
		laptop, other := pc("a", "a gaming laptop", qwen), pc("b", "a small laptop", qwen)
		ts, b := newJobBench(t, laptop, other)
		ts.app.jobPace.learn(other, qwen, 900, 380, false) // the other has been slower to finish: the first goes first
		b.say = func(submitReq, int) genEvent {
			return genEvent{Type: "done", Content: "Reviewed.", Tokens: 50, TokPerSec: 380}
		}
		inner := askRunPrompt
		askRunPrompt = func(a *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
			if r.Target != "a" {
				return inner(a, ctx, r, emit)
			}
			emit(genEvent{Type: "assigned", Model: "m-a"})
			for i := 0; i < 40 || alone; i++ { // about 50 tokens a second, an eighth of what it lists
				select {
				case <-ctx.Done():
					return genEvent{Type: "cancelled"}
				case <-time.After(20 * time.Millisecond):
				}
				ev := genEvent{Type: "delta", Content: fmt.Sprintf("w%d ", i%10)}
				if i < 40 {
					ev.Beside = 2
				}
				emit(ev)
			}
			return genEvent{Type: "done", Tokens: 40, TokPerSec: 50}
		}
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Review it."}]}`); bad {
			t.Fatal(res)
		}
		res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":20}`)
		askRunPrompt = inner
		want := map[bool]string{false: "critic: done by m-a on a gaming laptop", true: "critic: done by m-b on a small laptop"}[alone]
		if !strings.Contains(res, want) {
			t.Errorf("%s: %s", name, res)
		}
		if r, slow := ts.app.jobPace.slowNow(laptop, qwen); slow != alone || alone && (r.SlowTokS <= 0 || r.SlowTokS > 100) {
			t.Errorf("%s: held out %v, %+v", name, slow, r)
		}
	}
}

// What a server is asked for a reply beside its rounds, a summary of its thinking say, takes its room from what's there. When that
// isn't enough it says so.
func TestARoomForWhatsAskedAside(t *testing.T) {
	p := &places{mu: &sync.Mutex{}}
	ctx := context.Background()
	s, o := &seat{end: func() {}}, &seat{end: func() {}}
	p.join(ctx, s, nil, nil)
	p.keep(ctx, s, company{2, 10000, 4000}, nil, nil)
	p.join(ctx, o, func() company { return company{2, 10000, 4000} }, nil)
	if fits := s.aside(4000, 1000); !fits || s.room != 5000+placeSpare || s.reads != 4000 {
		t.Errorf("beside another: %v, %d kept, reads %d", fits, s.room, s.reads)
	}
	if fits := s.aside(5000, 3000); fits || s.room != 6000 || s.reads != 5000 { // 10,000 less the other's 4,000
		t.Errorf("more than there is beside another: %v, %d kept, reads %d", fits, s.room, s.reads)
	}
	p.leave(o)
	if fits := s.aside(5000, 3000); !fits || s.room != 8000+placeSpare {
		t.Errorf("by itself: %v, %d kept", fits, s.room)
	}
}

// Then it waits until it has the server to itself. Asked all the same it would come back empty, or in the middle of a sentence, and
// the reply would go on from that.
func TestWhatsAskedAsideWaitsForItsRoom(t *testing.T) {
	a, log := placesApp(t, 2, 2, nil) // 60,000
	begins(a, "many", "write 1", nil).ends(t)
	a.engines.mu.Lock()
	e, p := a.engines.engines["many"], a.engines.placesLocked("many")
	spec := e.spec
	a.engines.mu.Unlock()
	ctx := context.Background()
	for _, how := range []string{"a summary", "Remus"} {
		var mu sync.Mutex
		said := ""
		mine, other := &seat{end: func() {}}, &seat{end: func() {}}
		if err := p.join(ctx, mine, nil, func(short bool) { mu.Lock(); said += waitsFor("Many", short); mu.Unlock() }); err != nil {
			t.Fatal(err)
		}
		p.keep(ctx, mine, company{2, 60000, 30000}, nil, nil)
		p.join(ctx, other, func() company { return company{2, 60000, 28000} }, nil)
		n, came := countEvents(placesLog(t, log), "begin"), make(chan string, 1)
		go func() {
			if how == "Remus" {
				var words strings.Builder
				once := a.engines.askAside(e, mine, spec, 60000, false)
				_, _, why := once(ctx, strings.Repeat("All work and no play makes a long chat. ", 3000)+"write 40", twinAtOnce, 4000, func(ev genEvent) { words.WriteString(ev.Content) })
				came <- words.String() + why
				return
			}
			words, why := a.engines.askSelf(ctx, e, mine, 40000, spec, []map[string]any{{"role": "user", "content": "hello"}}, nil, nil, false, "write 40", 4000)
			came <- words + why
		}()
		waitUntil(t, "it to wait", func() bool { mu.Lock(); defer mu.Unlock(); return said != "" })
		time.Sleep(50 * time.Millisecond)
		if got := countEvents(placesLog(t, log), "begin"); got != n {
			t.Errorf("%s: it was asked without room for it", how)
		}
		p.leave(other)
		if words := strings.Fields(<-came); len(words) != 40 {
			t.Errorf("%s: it has %q", how, words)
		}
		p.leave(mine)
	}
}
