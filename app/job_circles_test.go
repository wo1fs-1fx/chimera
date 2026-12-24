package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
