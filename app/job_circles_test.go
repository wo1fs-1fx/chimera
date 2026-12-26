package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What a model says for the third time is cut off where it began the second.
func TestWhereATextGoesRoundInCircles(t *testing.T) {
	var block strings.Builder
	for i := range 12 {
		fmt.Fprintf(&block, "%d. The %s of the page doesn't do what the job says it should.\n\n", i+1, strings.Fields("title menu button form list table field score clock map door coin")[i])
	}
	head := "Here is what I found when I played it.\n\n"
	words := "I will now check the page again to be sure of it. "
	for name, c := range map[string]struct {
		text string
		code bool
		at   int
	}{
		"a list, over and over":    {head + strings.Repeat(block.String(), 4), false, len(head) + block.Len()},
		"twice is no circle":       {head + strings.Repeat(block.String()+strings.ReplaceAll(block.String(), "page", "game"), 2), false, -1},
		"words without a line end": {head + strings.Repeat(words, 60), false, len(head) + len(words)},
		"a few times":              {head + strings.Repeat(words, 8), false, -1},
		"a table's empty rows":     {"<table>\n" + strings.Repeat("<tr><td class=\"empty cell\"></td></tr>\n", 60), true, -1},
		"rows without end":         {"<table>\n" + strings.Repeat("<tr><td class=\"empty cell\"></td></tr>\n", 900), true, len("<table>\n") + len("<tr><td class=\"empty cell\"></td></tr>\n")},
		"a level's map":            {"map = [" + strings.Repeat("0,0,0,0,1,0,0,0,", 200) + "]", true, -1},
		"short lines":              {strings.Repeat("- yes\n- no\n", 200), false, 11},
		"a few short lines":        {strings.Repeat("- yes\n- no\n", 60), false, -1},
		"nothing yet":              {"", false, -1},
	} {
		if at := circlesFrom(c.text, c.code); at != c.at {
			t.Errorf("%s: from %d, want %d", name, at, c.at)
		}
	}
}

// No text or code of Chimera's own is taken for one, however far it has been written.
func TestNoGoodTextGoesInCircles(t *testing.T) {
	var files []string
	for _, p := range []string{"../CHANGELOG.md", "../README.md", "../docs/guide.md", "README.md", "web/*.js", "web/*.css", "web/*.html", "skills/*/templates/*.html", "skills/*/SKILL.md", "*.go"} {
		m, _ := filepath.Glob(p)
		files = append(files, m...)
	}
	if len(files) < 100 {
		t.Fatalf("only %d files", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s, code := string(b), !jobFileIsText(f)
		step := max(circleLook, len(s)/60)
		for n := step; n <= len(s); n += step {
			if at := roundsFrom(s[:n]); at >= 0 {
				t.Errorf("%s goes round from %d of %d: %q", f, at, n, shortLine(s[at:n], 160))
				break
			}
			if at := circlesFrom(s[:n], code); at >= 0 {
				t.Errorf("%s goes in circles from %d of %d: %q", f, at, n, shortLine(s[at:n], 160))
				break
			}
		}
	}
}

// A job's model that goes on and on is stopped, and what it had said by then is its answer. One that says nothing else
// gives way to another model.
func TestAJobThatGoesInCirclesIsStopped(t *testing.T) {
	found := "The game has two faults that anybody meets in the first minute of it:\n\n1. Up and down are the wrong way round, so the square goes down when up is pressed.\n" +
		"2. The square leaves the field on its right side, and doesn't come back by itself.\n3. Restart begins a new game, and the score of the last one goes on.\n"
	two := pc("b", "FX0", ModelInfo{Name: "round:26b", ParamsB: 26, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "on"}}, ModelInfo{Name: "plain:9b", ParamsB: 9, CtxMax: 65536, Caps: []string{"completion"}})
	ts, b := handsBench(t, nil, two)
	b.stream = func(r submitReq) []string {
		if r.Model == "plain:9b" {
			return []string{"It works as it should."}
		}
		if strings.Contains(r.Messages[1].Content, "only nonsense") {
			return strings.SplitAfter(strings.Repeat("I will look at the page once more. ", 400), ". ")
		}
		return strings.SplitAfter(strings.Repeat(found, 60), "\n")
	}
	for name, task := range map[string]string{"play": "What's wrong with this game?", "nonsense": "Say only nonsense."} {
		task = strings.Replace(task, "Say only nonsense.", "This one says only nonsense.", 1)
		if res, _, bad := toolCall(t, ts, "start_jobs", fmt.Sprintf(`{"jobs":[{"name":%q,"task":%q}]}`, name, task)); bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"names":["play","nonsense"]}`)
	if strings.Count(res, "Up and down are the wrong way round") != 1 || !strings.Contains(res, ", stopped where it began to say the same things over again") {
		t.Errorf("one that has found something: %s", res)
	}
	if b.mu.Lock(); b.stopped != 2 {
		t.Errorf("%d were stopped as they wrote", b.stopped)
	}
	b.mu.Unlock()
	if !strings.Contains(res, "It works as it should.") || !strings.Contains(res, "round:26b on FX0 answered with nothing") || strings.Count(res, "over again") != 1 {
		t.Errorf("one that says nothing else: %s", res)
	}
}

// One whose own computer stopped it (roundsFrom) is told of as such, not as cut off at its length.
func TestAJobStoppedWhereItRanIsDone(t *testing.T) {
	page := "```html\n<!doctype html>\n<title>Rain</title>\n<meta name=\"viewport\" content=\"width=device-width\">\n<canvas id=\"c\"></canvas>\n<script>\nconst drops = [];\nfunction rain(t) { for (const d of drops) d.y += t; }\n" +
		strings.Repeat("drops.push({ x: Math.random() * 640, y: Math.random() * 360 });\n", 9) // in the middle of it
	for name, circles := range map[string]bool{"stopped": true, "cut off": false} {
		ts, b := handsBench(t, nil, pc("a", "FX1", j27))
		b.say = func(r submitReq, _ int) genEvent {
			return genEvent{Type: "done", Content: page, Tokens: 900, TokPerSec: 25, DoneReason: "length", Circles: circles}
		}
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"rain","task":"Write a page with rain.","save_as":"rain.html"}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		res, _, _ := toolCall(t, ts, "job_results", `{"names":["rain"]}`)
		if n := len(b.reqs()); n != 1 || strings.Contains(res, "stopped where it began to say the same things over again") != circles || strings.Contains(res, "cut off at its length limit") == circles {
			t.Errorf("%s: asked %d times: %s", name, n, res)
		}
	}
}

// roundAndRound is a page whose scene comes again and again, with a number that counts, as a small model wrote one for
// twelve minutes (Dec 26 2026): its beginning, then a piece for each line.
func roundAndRound(times int) []string {
	out := []string{"Here's your lighthouse.\n\n```html\n<canvas id=\"c\"></canvas>\n<script>\n"}
	for i := range times {
		for _, l := range []string{"// Lanterns at the bottom of the rock", "const floatL%d = Math.sin(t * %d) * .5;", "if (floatL > 0) {", "  p.glow(38 - floatL, 42 - floatL, 10, '#ffeb3b', .9);", "  p.dots([50, 45], 'white', .6);", "}",
			"// Waves under the boat", "const waveB = Math.sin(t * 326) > .5 ? 8 : 0;", "if (waveB > 0 && lit(waveB)) {", "  p.box(46 + waveB, -waveB, 15, waveB, 'white', .7);", "  p.box(52 + waveB, -waveB, 15, waveB, 'ice', .7);", "}"} {
			if strings.Contains(l, "%d") {
				l = fmt.Sprintf(l, i, i*3)
			}
			out = append(out, l+"\n")
		}
	}
	return out
}

func TestWhereAReplyBeginsToGoRound(t *testing.T) {
	page := strings.Join(roundAndRound(60), "")
	first := strings.Join(roundAndRound(1), "")
	row := "    \"................................\",\n"
	platform := func(i int) string {
		return fmt.Sprintf("  {\n    \"type\": \"platform\",\n    \"texture\": \"stone.png\",\n    \"solid\": true,\n    \"layer\": \"front\",\n    \"physics\": {\n      \"friction\": 0.5\n    },\n    \"at\": [\n      %d,\n      %d\n    ]\n  },\n", i*37%900, i*91%700)
	}
	many := func(n int, f func(int) string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(f(i))
		}
		return b.String()
	}
	verse := "The lamp turns over the water, slowly.\nNobody has seen the boat come home.\nThe rain writes its name on the window.\n\n"
	for name, c := range map[string]struct {
		text string
		at   int
	}{
		"a page's lines, with a number that counts": {page, len(first)},
		"in the middle of a line":                   {page + "// Lanterns at the bo", len(first)},
		"three lines, to the last digit":            {"A poem:\n\n" + strings.Repeat(verse, 60), len("A poem:\n\n") + len(verse)},
		"too short to be sure":                      {strings.Repeat(verse, 45), -1},
		"repeats that are short beside the rest":    {many(60, func(i int) string { return strings.Repeat(string(rune('a'+i%26)), 100+i) + "\n" }) + strings.Repeat(verse, 45), -1},
		"long, and only seven times":                {many(200, func(i int) string { return fmt.Sprintf("Line %s of the story.\n", strings.Repeat("i", i)) }) + strings.Repeat(strings.Repeat(verse, 1)+many(40, func(i int) string { return strings.Repeat(string(rune('a'+i%26)), 30) + "\n" }), 7), -1},
		"a line without an end":                     {"A potion:\nRows: " + strings.Repeat("dbd..................,", 400), len("A potion:\nRows: ") + len("dbd..................,")},
		"a long line that says something":           {"Rows: " + many(1200, func(i int) string { return fmt.Sprintf("%d, ", i*i%977) }), -1},
		"a board of a hundred and fifty rows alike": {strings.Repeat(row, 150), -1},
		"and one without an end":                    {strings.Repeat(row, 220), len(row)},
		"a hundred platforms by their places":       {many(100, platform), -1},
		"a table of numbers":                        {many(900, func(i int) string { return fmt.Sprintf("| %d | %d | %d |\n", i, i*i, i%7) }), -1},
		"nothing yet":                               {"", -1},
	} {
		if at := roundsFrom(c.text); at != c.at {
			t.Errorf("%s: from %d, want %d", name, at, c.at)
		}
	}
	if s := withoutRounds(page); s != strings.TrimSpace(first) || withoutRounds(verse) != verse {
		t.Errorf("without them: %q", s)
	}
	// what a step said before it was done again, or as it was sent anew, isn't what it says
	for what, evs := range map[string][]genEvent{
		"done again": {{Type: "delta", Content: "lost", Thinking: "lost"}, {Type: "requeued"}, {Type: "status", Content: "no"}, {Type: "delta", Content: page, Thinking: "hm!"}},
		"sent anew":  {{Type: "delta", Content: "half", Thinking: "h"}, {Type: "replay", Content: page[:900], Thinking: "hm", GenID: "x"}, {Type: "delta", Content: page[900:], Thinking: "!"}},
	} {
		said := ""
		withoutCircles(func(ev genEvent) {
			if ev.Type == "replay" && ev.GenID == "" {
				said = ev.Content + "|" + ev.Thinking
			}
		}, func(emit func(genEvent)) genEvent {
			for _, ev := range evs {
				emit(ev)
			}
			return genEvent{Type: "done", Circles: true}
		})
		if said != strings.TrimSpace(first)+"|hm!" {
			t.Errorf("%s: %q", what, said)
		}
	}
	var w circleWatch
	n := 0
	for _, piece := range roundAndRound(60) {
		if n += len(piece); w.add(piece) {
			break
		}
	}
	if n < roundsNumber || n > roundsNumber+3*circleLook+len(first) {
		t.Errorf("as it's written, it's seen after %d characters", n)
	}
}

// Whoever asks for it: a chat with its tools and without, an engine's, and one on another computer of the network. The
// server sees that nobody listens any more, and the reply keeps what it said before it began to repeat itself.
func TestAReplyThatGoesRoundInCirclesIsStopped(t *testing.T) {
	want := strings.TrimSpace(strings.Join(roundAndRound(1), ""))
	lines := []map[string]any{{"message": map[string]any{"role": "assistant", "content": "", "thinking": "A lighthouse, then."}, "done": false}}
	for _, piece := range roundAndRound(4000) {
		lines = append(lines, map[string]any{"message": map[string]any{"role": "assistant", "content": piece}, "done": false})
	}
	endless := toolsReply{lines: append(lines, endLineOf("stop", 100, 48000))}
	check := func(what string, m SessionMessage, tokens int) {
		t.Helper()
		if m.Content != want || m.Note != circlesNote || m.Cut || m.Status != "" || m.Tokens < tokens || m.Tokens > 2000 {
			t.Errorf("%s: %d characters, %d tokens, cut %v, status %q, note %q\n%.300s", what, len(m.Content), m.Tokens, m.Cut, m.Status, m.Note, m.Content)
		}
	}
	stopped := func(what string, o *toolsOllama) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			o.mu.Lock()
			left := o.left
			o.left = 0
			o.mu.Unlock()
			if left > 0 {
				return
			}
			if time.Now().After(end) {
				t.Errorf("%s: its Ollama writes on", what)
				return
			}
		}
	}

	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	for _, tools := range []bool{false, true} {
		o.next(endless)
		gen, err := a.gens.Start(chatReq{Message: "draw me a lighthouse", Model: "eyes:12b", Here: true, ToolsOn: tools})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		m := s.Messages[len(s.Messages)-1]
		what := fmt.Sprintf("a chat here, tools %v", tools)
		if check(what, m, 100); gen.final.DoneReason != "length" || !gen.final.Circles {
			t.Errorf("%s ends as %+v", what, gen.final)
		}
		stopped(what, o)
		if m.Thinking != "A lighthouse, then." {
			t.Errorf("%s: its thinking went: %q", what, m.Thinking)
		}
	}
	if p := a.perf.Get("eyes:12b"); p.Runs != 0 {
		t.Errorf("a stopped reply counts for its speed: %+v", p)
	}

	// Another computer's: its Chimera stops it there and says so, and the asker leaves the repeats out.
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go a.node.membershipLoop()
	t.Cleanup(func() { a.quitOnce.Do(func() { close(a.quit) }) })
	if err := a.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer a.node.Disconnect("now")
	go me.node.membershipLoop()
	t.Cleanup(func() { me.quitOnce.Do(func() { close(me.quit) }) })
	lent := func() bool {
		for _, d := range me.node.devices() {
			for _, m := range d.Models {
				if d.ID == "w" && m.Name == "eyes:12b" {
					return true
				}
			}
		}
		return false
	}
	for end := time.Now().Add(15 * time.Second); !lent(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the asker never saw the other computer's model")
		}
	}
	o.next(endless)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	said := ""
	final := me.runPrompt(ctx, submitReq{Model: "eyes:12b", Messages: []ChatMessage{{Role: "user", Content: "draw me a lighthouse"}}, NeedCtx: 2000, NoShift: true}, func(ev genEvent) {
		switch ev.Type {
		case "delta":
			said += ev.Content
		case "replay", "requeued":
			said = ev.Content
		}
	}, nil)
	if said != want || final.Type != "done" || !final.Circles || final.DoneReason != "length" {
		t.Errorf("another computer's: %+v, %d characters", final, len(said))
	}
	stopped("another computer's", o)

	e, _ := engineApp(t, nil)
	gen, err := e.gens.Start(chatReq{Message: "round and round", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e, gen)
	s, _ := e.sessions.Get(gen.sessionID)
	check("an engine's", s.Messages[len(s.Messages)-1], 100)
}
