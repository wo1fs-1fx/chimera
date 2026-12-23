package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
func TestWhichCallsGoEarly(t *testing.T) {
	for _, c := range []struct{ turn, early string }{
		{"write_file start_jobs write_file", "write_file start_jobs"},
		{"start_jobs start_jobs write_file", "start_jobs start_jobs"},
		{"read_file make_assets edit_file start_jobs write_file", "read_file make_assets edit_file start_jobs"},
		{"write_file write_file write_file", ""},
		{"run_script start_jobs write_file", ""},
		{"check_page start_jobs", ""},
		{"write_file start_jobs", ""}, // the last one is known to be whole when the turn is over
	} {
		var ran []string
		x := &earlyCalls{run: func(c engineCall) (ToolCall, bool) { ran = append(ran, c.name); return ToolCall{Name: c.name}, true }}
		turn := strings.Fields(c.turn)
		for _, n := range turn[:len(turn)-1] {
			x.complete(engineCall{name: n})
		}
		recs := x.wait()
		if got := strings.Join(ran, " "); got != c.early || len(recs) != len(ran) {
			t.Errorf("%s: %q went early, want %q", c.turn, got, c.early)
		}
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
