package main

// chimera --orchestrator: what the programs in orchestrator/ ask of Chimera's own code (Dec 26 2026). A JSON object to a
// line comes in on stdin, and its answer goes out, a line each, until there are no more. So the words a model is measured
// with, how its plan is read and judged, the checks of what it made and the examples it's trained on are the app's own,
// and none of it is written a second time in Python.
//
//	ask       a request, and what there is  -> the talk that a plan answers
//	plan      a model's answer to that      -> its plan, what's wrong with it, whether it's good for the request, what to ask next
//	check     a folder, and checks          -> what they find
//	run       a run that Chimera kept       -> how it went
//	example   a run that Chimera kept       -> what a model can learn from it, or why nothing
//	requests  a file of requests            -> what's wrong with it, and the checks there are
//
// It joins no network and opens no window. "check" runs what a model made as a chat would: a script in the sandbox, a
// page in a hidden Chrome. Whether something looks right a model has to say: --ollama names the Ollama that's asked, and
// without it that stays unknown.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// orchCall is one line that comes in.
type orchCall struct {
	Do        string        `json:"do"`
	Catalogue string        `json:"catalogue"` // a file that holds one
	Request   string        `json:"request"`
	Files     []string      `json:"files"`  // the person's, by their paths in Folder
	Before    string        `json:"before"` // the chat before the request
	Folder    string        `json:"folder"`
	Talk      []ChatMessage `json:"talk"`
	Said      string        `json:"said"`
	Cut       bool          `json:"cut"`
	Expect    *orchExpect   `json:"expect"` // what a good plan for the request has
	Answer    string        `json:"answer"`
	Gives     []string      `json:"gives"`
	Result    []orchCheck   `json:"result"`
	Script    string        `json:"script"`  // a program that finds out whether the result is right
	File      string        `json:"file"`    // a run, or requests
	Variant   int           `json:"variant"` // of the run's examples (orchRecord.examples)
}

// orchPlanTold is what's made of a model's answer.
type orchPlanTold struct {
	Plan   string        `json:"plan,omitempty"` // as it's written in an example ("": there's none that can be read)
	Alone  bool          `json:"alone,omitempty"`
	Pieces int           `json:"pieces"`
	Wrong  []string      `json:"wrong"`           // why it can't work
	Judged []string      `json:"judged"`          // what it lacks for this request, when it can
	Again  []ChatMessage `json:"again,omitempty"` // the talk to go on with, when it can't
}

// orchRunTold is how a run went.
type orchRunTold struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Model    string    `json:"model"`
	Words    int       `json:"words"`
	Request  string    `json:"request"`
	Worked   bool      `json:"worked"`
	Why      string    `json:"why,omitempty"`
	Plans    int       `json:"plans"` // it wrote
	Plan     string    `json:"plan,omitempty"`
	Judged   []string  `json:"judged"`
	Pieces   int       `json:"pieces"`
	Done     int       `json:"done"`
	Rounds   int       `json:"rounds"` // its build was checked
	Secs     float64   `json:"secs"`
	LeadSecs float64   `json:"lead_secs"` // of them for the plan and the prompt
	Tokens   int       `json:"tokens"`    // it wrote for those
}

type orchCLI struct {
	ollama     string
	catalogues map[string]*orchCatalogue
	app        *App
	dir        string
}

func runOrchestratorCLI(ctx context.Context, in io.Reader, out io.Writer, ollama string) int {
	c := &orchCLI{ollama: ollama, catalogues: map[string]*orchCatalogue{}}
	defer c.close()
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	type read struct {
		line []byte
		err  error
	}
	next := make(chan read)
	go func() { // reading can't be called off, so Ctrl-C doesn't wait for it
		for lines := bufio.NewReaderSize(in, 1<<20); ; {
			line, err := lines.ReadBytes('\n')
			select {
			case next <- read{line, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		var got read
		select {
		case got = <-next:
		case <-ctx.Done():
			return 0
		}
		line, end := got.line, got.err
		if line = bytes.TrimSpace(line); len(line) > 0 {
			got, err := c.answer(ctx, line)
			if err != nil {
				got = map[string]string{"error": err.Error()}
			}
			if err := enc.Encode(got); err != nil {
				return 1 // nobody reads it any more
			}
		}
		if end != nil {
			break
		}
	}
	return 0
}

func (c *orchCLI) close() {
	if c.app != nil {
		os.RemoveAll(c.dir)
	}
}

func (c *orchCLI) answer(ctx context.Context, line []byte) (any, error) {
	var q orchCall
	d := json.NewDecoder(bytes.NewReader(line))
	d.DisallowUnknownFields()
	if err := d.Decode(&q); err != nil {
		return nil, err
	}
	switch q.Do {
	case "ask":
		return c.ask(q)
	case "plan":
		return c.plan(q)
	case "check":
		return c.check(ctx, q)
	case "run", "example":
		r := &orchRecord{}
		if b, err := os.ReadFile(q.File); err != nil {
			return nil, err
		} else if err := json.Unmarshal(b, r); err != nil {
			return nil, fmt.Errorf("%s: %w", q.File, err)
		}
		if q.Do == "run" {
			return r.told(q.Expect), nil
		}
		x, err := r.examples(q.Variant)
		if err != nil {
			return map[string]any{"examples": []orchLesson{}, "why": err.Error()}, nil
		}
		return map[string]any{"examples": x, "words": orchPromptVersion}, nil
	case "requests":
		b, err := os.ReadFile(q.File)
		if err != nil {
			return nil, err
		}
		s, wrong := readOrchSet(b)
		return map[string]any{"requests": len(s.Requests), "canary": s.Canary, "wrong": append([]string{}, wrong...), "checks": orchChecksTold()}, nil
	}
	return nil, fmt.Errorf("there's no %q to do here", q.Do)
}

func (c *orchCLI) catalogue(file string) (*orchCatalogue, error) {
	if got := c.catalogues[file]; got != nil {
		return got, nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	got := &orchCatalogue{}
	if err := json.Unmarshal(b, got); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	c.catalogues[file] = got
	return got, nil
}

func (c *orchCLI) ask(q orchCall) (any, error) {
	cat, err := c.catalogue(q.Catalogue)
	if err != nil {
		return nil, err
	}
	r := orchRequest{Text: q.Request, Before: q.Before}
	has := func(rel string) bool { return fileExists(filepath.Join(q.Folder, filepath.FromSlash(rel))) }
	for _, f := range q.Files {
		st, err := os.Stat(filepath.Join(q.Folder, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		r.Files = append(r.Files, orchFileAt(q.Folder, f, st.Size(), has))
	}
	talk := orchAskPlan(cat, r)
	return map[string]any{"words": orchPromptVersion, "talk": talk, "tokens": orchTalkTokens(talk), "room": orchPlanRoom, "tries": orchPlanTries}, nil
}

func (c *orchCLI) plan(q orchCall) (any, error) {
	cat, err := c.catalogue(q.Catalogue)
	if err != nil {
		return nil, err
	}
	if cat.asked = ""; len(q.Talk) > 1 { // (orchAskPlan's)
		_, cat.asked, _ = strings.Cut(q.Talk[1].Content, "\n\n# The request\n")
	}
	told := orchPlanTold{Wrong: []string{}, Judged: []string{}}
	p, wrong := readOrchTry(q.Said, q.Cut, cat, q.Files, nil)
	if p != nil {
		told.Plan, told.Alone, told.Pieces = p.text(), bool(p.Alone), len(p.Pieces)
	}
	if len(wrong) > 0 {
		told.Wrong = wrong
		if q.Talk != nil {
			told.Again = orchAskAgain(q.Talk, p.shown(q.Said), wrong.words())
		}
	} else if q.Expect != nil {
		told.Judged = append(told.Judged, q.Expect.judge(p, cat)...)
	}
	return told, nil
}

// told is how a run went, and how good its plan was when it's known what one has to have.
func (r *orchRecord) told(expect *orchExpect) orchRunTold {
	t := orchRunTold{ID: r.ID, At: r.At, Model: r.Model, Words: r.Words, Request: r.Request.Text, Plans: len(r.Tries), Judged: []string{}, Pieces: len(r.Pieces), Rounds: r.Built.Rounds, Secs: r.Secs}
	t.Worked, t.Why = r.worked()
	for _, x := range append(r.Tries[:len(r.Tries):len(r.Tries)], r.Briefs...) {
		t.LeadSecs += x.Said.Secs
		t.Tokens += x.Said.Tokens
	}
	for _, d := range r.Pieces {
		if d.State == pieceDone {
			t.Done++
		}
	}
	if r.Plan != nil {
		t.Plan = r.Plan.text()
		if expect != nil && r.Catalogue != nil {
			t.Judged = append(t.Judged, expect.judge(r.Plan, r.Catalogue)...)
		}
	}
	return t
}

// ---------- checks ----------

// checker is an app with nothing of the person's in it, for the checks that need one.
func (c *orchCLI) checker() (*App, error) {
	if c.app != nil {
		return c.app, nil
	}
	dir, err := os.MkdirTemp("", "chimera-orchestrator-")
	if err != nil {
		return nil, err
	}
	c.dir, c.app = dir, NewApp(dir, 0, 0, firstOf(c.ollama, "http://127.0.0.1:1"))
	c.app.tools.scan() // Python and Blender
	if c.ollama != "" {
		c.app.sys = detectSysInfo() // what fits here decides who can look
		c.app.ollama.check()
	}
	return c.app, nil
}

func (c *orchCLI) check(ctx context.Context, q orchCall) (any, error) {
	if st, err := os.Stat(q.Folder); q.Folder != "" && (err != nil || !st.IsDir()) {
		return nil, fmt.Errorf("there's no folder %s", q.Folder)
	}
	var wrong orchWrong
	if orchChecksOK("result", q.Result, q.Gives, &wrong); len(wrong) > 0 {
		return nil, errors.New(strings.Join(wrong, "; "))
	}
	a, err := c.checker()
	if err != nil {
		return nil, err
	}
	ts := &toolSet{app: a, folder: q.Folder, set: toolSetVersion, status: func(string) {}}
	var look orchLook
	if c.ollama != "" {
		look = ts.lookHere("")
	}
	t := ts.tester(look)
	t.answer = q.Answer
	found := append(t.there(q.Gives), t.check(ctx, q.Result)...)
	if q.Script != "" {
		found = append(found, t.script(ctx, q.Script))
	}
	right, unknown := len(orchWrongOf(found)) == 0, 0
	for _, v := range found {
		if v.State == checkUnknown {
			unknown++
		}
	}
	return map[string]any{"right": right && unknown == 0, "wrong": !right, "unknown": unknown, "found": found}, nil
}

// script runs a program beside the result, in a copy of its folder: it ends well when that's right. It's in a folder of
// its own there, for a program that tries out words.py may well be called words.py too.
func (t *orchTester) script(ctx context.Context, file string) orchVerdict {
	v := orchVerdict{Check: orchCheck{Kind: "script", File: filepath.Base(file)}, State: checkUnknown}
	const beside = "chimera-check"
	src, err := os.ReadFile(file)
	if err != nil {
		v.Why = err.Error()
		return v
	}
	dir, err := os.MkdirTemp("", "chimera-check-")
	if err != nil {
		v.Why = err.Error()
		return v
	}
	defer os.RemoveAll(dir)
	if _, left, err := copyForRun(t.ts.folder, dir, "", nil, func(string) bool { return false }); err != nil || left.files > 0 {
		v.Why = "the folder couldn't be copied whole for it"
		return v
	}
	if err = os.MkdirAll(filepath.Join(dir, beside), 0o755); err == nil {
		err = os.WriteFile(filepath.Join(dir, beside, v.Check.File), src, 0o644)
	}
	if err != nil {
		v.Why = err.Error()
		return v
	}
	x := &orchTester{ts: &toolSet{app: t.ts.app, folder: dir, set: t.ts.set, blind: t.ts.blind, runs: map[int]bool{}, noWeb: true, status: t.ts.status}}
	v.State, v.Why = x.runs(ctx, beside+"/"+v.Check.File, orchCheck{})
	return v
}
