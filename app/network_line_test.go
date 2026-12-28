package main

import (
	"strings"
	"testing"
)

// What a model is told of the person's computers says which it runs on, who can take jobs with what, and what a job can do.
func TestAModelKnowsTheComputers(t *testing.T) {
	big := ModelInfo{Name: "big:35b", ParamsB: 35, TokS: 23, ReadS: 159, Engine: true}
	eye := ModelInfo{Name: "eye:9b", ParamsB: 9, TokS: 46, ReadS: 2400, Caps: []string{"completion", "vision"}}
	giant := ModelInfo{Name: "giant", ParamsB: 125, TokS: 9, Engine: true, ByNameOnly: true}
	small := ModelInfo{Name: "small:2b", ParamsB: 2, TokS: 80}
	sees := ModelInfo{Name: "sees:27b", ParamsB: 27, EstTokS: 40, Missed: true, CtxMax: 32768, Caps: []string{"completion", "vision"}}
	helper := ModelInfo{Name: "hydra:1.0", ParamsB: 4}
	pc := func(id, name string, online, lending bool, ms ...ModelInfo) DeviceView {
		return canSee(DeviceView{ID: id, Name: name, Online: online, Lending: lending, OllamaOK: true, Models: ms})
	}
	fx1, fx2, me := pc("1", "FX1", true, true, big, eye, giant, small, small), pc("2", "FX2", true, true, sees), pc("me", "FX3", true, true, big)
	idle, off, gone, only := pc("4", "FX4", true, false, big), pc("5", "FX5", false, false), pc("6", "Old", false, false), pc("7", "FX7", true, true, helper)
	off.LastSeenSec, gone.LastSeenSec = 3600, 30*86400
	words := func(web, assets bool, lend []DeviceView, all ...DeviceView) string {
		return networkWords("FX3", "me", lend, append(all, append(lend, me)...), web, assets, nil)
	}
	const does = "A job's model can search the web and read pages by itself (web: true), see the pictures, pages and PDFs you put in show and try out a page or a script you put in files, and Chimera saves its answer as a file where you say so (save_as). It knows nothing of this chat or its folder but what you send with the job, and it can't save or change files itself, run Blender or ask the person anything."
	if got, want := words(true, true, []DeviceView{fx1, fx2}, idle, off, gone), "[Chimera: you run on FX3, the person's own computer, and your tools work there. 2 of their other computers can take jobs from you now (start_jobs), one at a time each:"+
		"\n- FX1: big:35b does them unless you name another (35B, writes 1,000 words in about 60 s, reads 10,000 in about 90 s, doesn't see pictures); eye:9b for what has to be seen (9B, writes 1,000 words in about 30 s); giant only when you name it (125B, writes 1,000 words in about 3 min); and 2 more."+
		"\n- FX2: sees:27b does them unless you name another (27B, writes 1,000 words in about 35 s, holds about 20,000 words at a time, sees pictures, poor at finding things in a long text)."+
		"\nNot now: FX4 (on, but not lending), FX5 (off).\n"+does+" What you send with a job and all it reads for it have to fit in what its model holds, so give one that holds little smaller jobs. Pictures and 3D models aren't for jobs: make_assets shares those out by itself.]"; got != want {
		t.Errorf("it's told\n%s\nwant\n%s", got, want)
	}
	if got := words(false, false, []DeviceView{fx2, only}); !strings.Contains(got, "One of their other computers can take jobs from you now (start_jobs), one at a time:\n- FX2") || strings.Contains(got, "web") || strings.Contains(got, "make_assets") ||
		!strings.Contains(got, "Not now: FX7 (on, but not lending).\n") {
		t.Errorf("off the web, with one: %s", got)
	}
	if got := words(true, false, []DeviceView{fx1}); strings.Contains(got, "holds") {
		t.Errorf("with one that holds a lot: %s", got)
	}
	if got := words(true, true, nil, idle, off); got != "[Chimera: you run on FX3, the person's own computer, and your tools work there. None of their other computers takes jobs right now: FX4 (on, but not lending) and FX5 (off). So do all of it here.]" {
		t.Errorf("with nobody lending: %s", got)
	}
	if got := words(true, true, nil, gone); got != "" {
		t.Errorf("with no other computer: %s", got)
	}

	// It goes along again only once something else is true than what the chat still says.
	line := words(true, true, []DeviceView{fx1})
	slower := fx1
	slower.Models = append([]ModelInfo{}, fx1.Models...)
	slower.Models[0].TokS = 11
	sent := []SessionMessage{{Role: "user", NetLine: line}, {Role: "assistant"}, {Role: "user"}, {Role: "assistant"}}
	if got := netLineNow(words(true, true, []DeviceView{slower}), sent); got != "" {
		t.Errorf("only slower: %s", got)
	}
	for name, now := range map[string]string{"another one lends": words(true, true, []DeviceView{fx1, fx2}), "it stopped": words(true, true, nil, fx1), "the web is off": words(false, true, []DeviceView{fx1})} {
		if got := netLineNow(now, sent); got != now {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := netLineNow(line, sent[1:]); got != line {
		t.Error("the message that said it isn't sent any more, and it isn't said again")
	}
	m := SessionMessage{TimeLine: "time", NetLine: "net", VMCLine: "vmc", JobsLine: "jobs"}
	if got := sentNotes(m); got != "time\n\nnet\n\nvmc\n\njobs" {
		t.Errorf("sent as %q", got)
	}
	if (&App{}).networkLine(toolKit{set: toolSetHands}, true, false) != "" {
		t.Error("told with no network")
	}
}

// It goes with the message in a chat whose engine can hand out jobs, after the date and time, and stays with it.
func TestAMessageSaysWhichComputersThereAre(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8))
	a, logPath := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	id := ""
	say := func(req chatReq) SessionMessage {
		t.Helper()
		req.SessionID, req.Model, req.Thinking = id, "engine:fake", "off"
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		id = gen.sessionID
		s, _ := a.sessions.Get(id)
		return s.Messages[len(s.Messages)-2]
	}
	first := say(chatReq{Message: "echo one"})
	if !strings.HasPrefix(first.NetLine, "[Chimera: you run on Studio, the person's own computer") || !strings.Contains(first.NetLine, "\n- FX1: "+j8.Name) {
		t.Fatalf("told: %q", first.NetLine)
	}
	got := func() (all string) { // every message of yours as the engine got it last
		for _, m := range lastRequest(t, logPath)["messages"].([]any) {
			if m := m.(map[string]any); m["role"] == "user" {
				all += m["content"].(string) + "\n"
			}
		}
		return all
	}
	if s := got(); !strings.Contains(s, "echo one\n\n"+first.TimeLine+"\n\n"+first.NetLine) {
		t.Errorf("the engine got\n%.1500s", s)
	}
	if second := say(chatReq{Message: "echo two"}); second.NetLine != "" || second.TimeLine == "" {
		t.Errorf("told again: %q", second.NetLine)
	}
	if s := got(); strings.Count(s, "you run on Studio") != 1 || !strings.Contains(s, first.TimeLine+"\n\n"+first.NetLine) {
		t.Errorf("then the engine got\n%.1500s", s)
	}
	b.mu.Lock()
	b.ds = append(b.ds, pc("b", "FX2", j27))
	b.mu.Unlock()
	if third := say(chatReq{Message: "echo three"}); !strings.Contains(third.NetLine, "\n- FX2: "+j27.Name) {
		t.Errorf("with one more: %q", third.NetLine)
	} else if again := say(chatReq{Regenerate: true}); again.NetLine != third.NetLine {
		t.Errorf("written again it's told %q", again.NetLine)
	}
	if off := say(chatReq{Message: "echo four", Offline: true}); off.NetLine != "" {
		t.Errorf("offline: %q", off.NetLine)
	}
	if !strings.Contains(first.NetLine, "can search the web") {
		t.Errorf("on the web: %q", first.NetLine)
	}
	id = ""
	if kept := say(chatReq{Message: "echo five", NoWeb: true}); !strings.Contains(kept.NetLine, "A job's model can see") || strings.Contains(kept.NetLine, "web") {
		t.Errorf("kept off the web: %q", kept.NetLine)
	}
}
