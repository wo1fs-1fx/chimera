package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Jobs an engine hands over go as soon as they're written, with the brief it wrote before them in the same
// turn, while it still writes a long file after them; the turn it's sent back has every call's result, in its
// order. A turn that breaks off or is stopped keeps what was done.
func TestJobsGoAsSoonAsTheyreWritten(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8), pc("b", "FX2", j14))
	a, logPath := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	var began time.Time
	b.say = func(r submitReq, _ int) genEvent {
		b.mu.Lock()
		if began.IsZero() {
			began = time.Now()
		}
		b.mu.Unlock()
		return genEvent{Type: "done", Content: "seen: " + r.Messages[1].Content, Tokens: 3}
	}
	folder := t.TempDir()
	start := func(msg string) (*generation, *SessionMessage) {
		t.Helper()
		began = time.Time{}
		gen, err := a.gens.Start(chatReq{Message: msg, Model: "engine:fake", Thinking: "off", Folder: folder})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return gen, &s.Messages[len(s.Messages)-1]
	}
	names := func(m *SessionMessage) (out []string) {
		for _, r := range m.Rounds {
			for _, c := range r.Calls {
				out = append(out, c.Name)
			}
		}
		return out
	}
	const jobs = `[{"name":"lore","task":"the lore","files":["brief.md"]},{"name":"map","task":"the map","files":["brief.md"]}]`
	_, m := start("use handover " + jobs)
	css, err := os.Stat(filepath.Join(folder, "site.css"))
	if err != nil {
		t.Fatal(err)
	}
	if early := css.ModTime().Sub(began); early < time.Second {
		t.Errorf("the jobs began %v before the file after them was written, not over a second", early)
	}
	if got := names(m); !reflect.DeepEqual(got, []string{"write_file", "start_jobs", "write_file", "job_results"}) || len(m.Rounds) != 2 {
		t.Fatalf("%v in %d rounds", got, len(m.Rounds))
	}
	if c := m.Rounds[0].Calls; c[0].File != "brief.md" || !strings.HasPrefix(c[1].Result, "2 jobs are started.") || c[2].File != "site.css" || !strings.Contains(m.Rounds[1].Calls[0].Result, "Two towers.") {
		t.Errorf("the turn's calls: %+v", c)
	}
	// What its server is sent back: each call once, with its own id and result.
	req := lastRequest(t, logPath)
	msgs := req["messages"].([]any)
	var ids, back []string
	for _, x := range msgs {
		x := x.(map[string]any)
		if cs, ok := x["tool_calls"].([]any); ok {
			for _, c := range cs {
				ids = append(ids, c.(map[string]any)["id"].(string))
			}
		}
		if x["role"] == "tool" {
			back = append(back, x["tool_call_id"].(string))
		}
	}
	if len(ids) != 4 || !reflect.DeepEqual(ids, back) {
		t.Errorf("calls %v, results %v", ids, back)
	}

	// Its server dies as it writes on: the brief and the jobs are kept with the reply.
	_, m = start(`use handover [{"name":"BREAK","task":"the lore"}]`)
	if got := names(m); m.Status != "error" || !reflect.DeepEqual(got, []string{"write_file", "start_jobs"}) || m.Rounds[0].Text == "" {
		t.Errorf("broken off: %s %v %+v", m.Status, got, m.Rounds)
	}

	// It asks for its brief's folder as it writes on, and its server dies: the question is over with it.
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, "Downloads"), 0o755); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	_, m = start(`use handover [{"name":"BREAK","task":"the lore","brief":"~/Downloads/brief.md"}]`)
	if _, err := os.Stat(filepath.Join(home, "Downloads", "brief.md")); err == nil || m.Status != "error" || time.Since(t0) > 30*time.Second || len(a.gens.asking()) != 0 {
		t.Errorf("broken off while it asked: %s after %s, the file: %v, questions: %v", m.Status, time.Since(t0), err, a.gens.asking())
	}

	// Stopped as it writes on: the same, and the jobs stop with it.
	b.mu.Lock()
	b.gate["a"], b.gate["b"] = make(chan struct{}), make(chan struct{})
	b.mu.Unlock()
	gen, err := a.gens.Start(chatReq{Message: "use handover " + jobs, Model: "engine:fake", Thinking: "off", Folder: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the jobs to begin", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.now["a"]+b.now["b"] == 2 })
	a.gens.Cancel(gen.id)
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	if m := s.Messages[len(s.Messages)-1]; m.Status != "cancelled" || !reflect.DeepEqual(names(&m), []string{"write_file", "start_jobs"}) {
		t.Errorf("stopped: %s %v", m.Status, names(&m))
	}
	b.mu.Lock()
	if b.stopped != 2 {
		t.Errorf("%d of its jobs stopped", b.stopped)
	}
	b.mu.Unlock()
}

// Only calls that hand work over go early, and only when nothing before them in the turn has to wait: a page
// to look at, a script to run.
// Jobs written behind a call that takes its time go before it, and the model is sent all of it back as it wrote it.
func TestJobsDontWaitBehindPictures(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8), pc("b", "FX2", j14))
	a, logPath := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	was := lookForPictures
	defer func() { lookForPictures = was }()
	var mu sync.Mutex
	var order []string
	note := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }
	lookForPictures = func(_ context.Context, _ *App, _, _ string, asks []pictureAsk, _ *int, _ func(int)) []ReplyPicture {
		note("looking")
		time.Sleep(time.Second)
		note("found")
		return []ReplyPicture{{Desc: asks[0].Of, State: "none", Why: "there's none"}}
	}
	b.say = func(r submitReq, _ int) genEvent {
		note("job")
		return genEvent{Type: "done", Content: "seen: " + r.Messages[1].Content, Tokens: 3}
	}
	gen, err := a.gens.Start(chatReq{Message: `use hunt [{"name":"lore","task":"the lore","files":["brief.md"]}]`, Model: "engine:fake", Thinking: "off", Folder: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	m := s.Messages[len(s.Messages)-1]
	mu.Lock()
	if len(order) != 3 || order[2] != "found" {
		t.Errorf("in this order: %q", order)
	}
	mu.Unlock()
	if len(m.Rounds) != 2 || len(m.Rounds[0].Calls) != 3 {
		t.Fatalf("%+v", m.Rounds)
	}
	for i, want := range []string{"find_pictures", "write_file", "start_jobs"} {
		if c := m.Rounds[0].Calls[i]; c.Name != want {
			t.Errorf("call %d is kept as %s", i, c.Name)
		}
	}
	if r := m.Rounds[1].Calls[0].Result; !strings.Contains(r, "Two towers.") {
		t.Errorf("the job went without its brief: %s", r)
	}
	var back []string
	for _, x := range lastRequest(t, logPath)["messages"].([]any) {
		if x := x.(map[string]any); x["role"] == "tool" {
			c, _ := x["content"].(string)
			back = append(back, x["tool_call_id"].(string)+" "+strings.Fields(c)[0])
		}
	}
	if len(back) != 4 || !strings.HasPrefix(back[0], "call_0_0 No") && !strings.HasPrefix(back[0], "call_0_0 Found") || !strings.HasPrefix(back[1], "call_0_1 Wrote") || !strings.HasPrefix(back[2], "call_0_2 1") {
		t.Errorf("sent back: %q", back)
	}

	// And while the model still writes on after them.
	mu.Lock()
	order = nil
	mu.Unlock()
	at := map[string]time.Time{}
	note = func(s string) { mu.Lock(); order, at[s] = append(order, s), time.Now(); mu.Unlock() }
	if gen, err = a.gens.Start(chatReq{Message: `use hunt [{"name":"LONG","task":"the lore","files":["brief.md"]}]`, Model: "engine:fake", Thinking: "off", Folder: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	mu.Lock()
	defer mu.Unlock()
	if early := at["looking"].Sub(at["job"]); early < time.Second || !reflect.DeepEqual(order, []string{"job", "looking", "found"}) {
		t.Errorf("with a file after them: %q, the job %v before the pictures", order, early)
	}
}

func TestWhichCallsGoEarly(t *testing.T) {
	for _, c := range []struct{ turn, early string }{
		{"write_file start_jobs write_file", "write_file start_jobs"},
		{"start_jobs start_jobs write_file", "start_jobs start_jobs"},
		{"read_file make_assets edit_file start_jobs write_file", "read_file make_assets edit_file start_jobs"},
		{"write_file write_file write_file", ""},
		{"run_script start_jobs write_file", ""},
		{"check_page start_jobs", ""},
		{"write_file start_jobs", ""},                                 // the last one is known to be whole when the turn is over
		{"find_pictures look_up start_jobs write_file", "start_jobs"}, // nor does it wait for the web
		{"find_pictures write_file start_jobs read_url make_assets write_file", "write_file start_jobs make_assets"},
		{"find_pictures run_script start_jobs write_file", ""},
	} {
		var ran []string
		x := &earlyCalls{run: func(c engineCall) (ToolCall, bool) { ran = append(ran, c.name); return ToolCall{Name: c.name}, true }, free: func(engineCall) bool { return true }}
		turn := strings.Fields(c.turn)
		for _, n := range turn[:len(turn)-1] {
			x.complete(engineCall{name: n})
		}
		recs := x.wait()
		if got := strings.Join(ran, " "); got != c.early || len(recs) != len(ran) {
			t.Errorf("%s: %q went early, want %q", c.turn, got, c.early)
		}
		for i, r := range recs {
			if r.Name != turn[i] {
				t.Errorf("%s: call %d is kept as %s", c.turn, i, r.Name)
			}
		}
	}
	// A job that takes a file a slow call before it brings waits for that call; what was written for it is there already.
	var gone []string
	w := &earlyCalls{run: func(c engineCall) (ToolCall, bool) { gone = append(gone, c.name); return ToolCall{Name: c.name}, true }, free: func(engineCall) bool { return false }}
	for _, name := range []string{"write_file", "find_pictures", "start_jobs"} {
		w.complete(engineCall{name: name})
	}
	if recs := w.wait(); len(recs) != 1 || recs[0].Name != "write_file" || len(gone) != 1 {
		t.Errorf("a job that has to wait: %v went early", gone)
	}
	n := 0
	x := &earlyCalls{run: func(engineCall) (ToolCall, bool) { n++; return ToolCall{}, n < 2 }}
	for _, name := range []string{"write_file", "write_file", "write_file", "start_jobs"} {
		x.complete(engineCall{name: name})
	}
	if recs := x.wait(); len(recs) != 1 || n != 2 {
		t.Errorf("stopped at its second call: %d kept, %d run", len(recs), n)
	}
}

// Once a turn is over its calls run as they're written, but for work handed over behind calls that take their time.
func TestInWhichOrderCallsRun(t *testing.T) {
	for _, c := range []struct {
		turn, want string
		free       bool
	}{
		{"write_file read_url start_jobs", "write_file start_jobs read_url", true},
		{"find_pictures find_pictures start_jobs", "start_jobs find_pictures find_pictures", true},
		{"find_pictures write_file start_jobs read_file", "write_file start_jobs find_pictures read_file", true},
		{"find_pictures start_jobs make_assets", "start_jobs make_assets find_pictures", true},
		{"find_pictures start_jobs make_assets", "find_pictures start_jobs make_assets", false},
		{"find_pictures run_script start_jobs", "find_pictures run_script start_jobs", true},
		{"find_pictures write_file check_page", "find_pictures write_file check_page", true},
		{"web_search read_url", "web_search read_url", true},
	} {
		var calls []engineCall
		var left []int
		for i, n := range strings.Fields(c.turn) {
			calls, left = append(calls, engineCall{name: n}), append(left, i)
		}
		var ran []string
		for len(left) > 0 {
			k := nextCall(calls, left, func(engineCall) bool { return c.free })
			ran, left = append(ran, calls[left[k]].name), append(left[:k:k], left[k+1:]...)
		}
		if got := strings.Join(ran, " "); got != c.want {
			t.Errorf("%s (%v): %s, want %s", c.turn, c.free, got, c.want)
		}
	}
}

// Whether all that jobs take with them is in the folder.
func TestWhatJobsTakeIsThere(t *testing.T) {
	ts := &toolSet{folder: t.TempDir(), set: toolSetHands}
	os.WriteFile(filepath.Join(ts.folder, "brief.md"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(ts.folder, "book.pdf"), []byte("x"), 0o644)
	for args, want := range map[string]bool{
		`{"jobs":[{"task":"a"}]}`: true, `{"jobs":[{"task":"a","files":["brief.md"]},{"task":"b","show":["book.pdf#2-4"]}]}`: true, `{"jobs":[{"task":"a","files":["brief.md"]},{"task":"b","show":["pictures/a.jpg"]}]}`: false,
		`{"jobs":[{"task":"a","files":["none.md"]}]}`: false, `{"jobs":"nonsense"}`: false, `{"jobs`: false, `{"jobs":[{"task":"a","files":["../x"]}]}`: false,
	} {
		if got := ts.takesOnlyWhatsThere(engineCall{name: "start_jobs", args: []byte(args)}); got != want {
			t.Errorf("%s: %v", args, got)
		}
	}
	if !ts.takesOnlyWhatsThere(engineCall{name: "make_assets", args: []byte(`{}`)}) {
		t.Error("assets take nothing with them")
	}
}
