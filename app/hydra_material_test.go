package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// materialOllama stands in for Ollama for a long task about something the person gave: the planner splits it in two
// without a word of the material, as Hydra did on Dec 24 2026, a worker gives back the lines of the material its step
// names, and "I don't have them" when they aren't in what it was sent; the combine gives back what it was handed.
type materialOllama struct {
	mu      sync.Mutex
	workers []map[string]any // each worker's request, as it came
	combine string
	silent  map[string]int // how often a step still gives back nothing, by a word of its instructions
	helper  bool           // Hydra 1.0 is there too
	muddle  int            // how many plans still come out as something nobody can read
	plans   []map[string]any
}

func (o *materialOllama) reply(req map[string]any) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	ms, _ := req["messages"].([]any)
	word := func(i int) string {
		m, _ := ms[i].(map[string]any)
		s, _ := m["content"].(string)
		return s
	}
	system, user := word(0), word(len(ms)-1)
	switch {
	case strings.HasPrefix(system, "You are Hydra, the planner"):
		o.plans = append(o.plans, req)
		if o.muddle > 0 {
			o.muddle--
			return "Here are the mails once more:"
		}
		return `{"title":"Mails","kind":"writing","summary":"Answers to two mails.","steps":[` +
			`{"id":"s1","title":"First mail","kind":"writing","instructions":"Answer mail ALPHA by the rules.","depends_on":[]},` +
			`{"id":"s2","title":"Second mail","kind":"writing","instructions":"Answer mail BRAVO by the rules.","depends_on":[]}]}`
	case strings.HasPrefix(system, "You are Hydra's final editor"):
		o.combine = user
		return "The answers."
	}
	o.workers = append(o.workers, req)
	step := "ALPHA"
	if strings.HasSuffix(strings.TrimSpace(user), "Answer mail BRAVO by the rules.") {
		step = "BRAVO"
	}
	if o.silent[step] > 0 {
		o.silent[step]--
		return ""
	}
	for _, l := range strings.Split(user, "\n") {
		if strings.HasPrefix(l, "Mail "+step+":") {
			return "Answer to " + l
		}
	}
	return "I don't have the mails."
}

// materialTask runs a long task with that goal on the stand-in and gives its record and what the stand-in saw.
func materialTask(t *testing.T, o *materialOllama, goal string) TaskRecord {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			helper := ""
			if o.helper {
				helper = `,{"name":"hydra:1.0","model":"hydra:1.0","size":2900000000,"digest":"h","details":{"parameter_size":"4.0B"}}`
			}
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}` + helper + `]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion","thinking"],"model_info":{"qwen3.context_length":40960}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			body, _ := io.ReadAll(r.Body)
			var req map[string]any
			json.Unmarshal(body, &req)
			b, _ := json.Marshal(map[string]any{"model": "qwen3:14b", "message": map[string]string{"role": "assistant", "content": o.reply(req)},
				"done": true, "done_reason": "stop", "eval_count": 7, "prompt_eval_count": 500})
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	t.Cleanup(a.engines.StopAll)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	s := a.sessions.New()
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	run, err := a.tasks.Start(taskReq{SessionID: s.ID, Goal: goal})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		run.mu.Lock()
		rec, done := run.snapshot(), run.finished
		run.mu.Unlock()
		if done {
			if rec.Phase != "done" {
				t.Fatalf("the task ended as %q: %s", rec.Phase, rec.Error)
			}
			a.tasks.waitKept(10 * time.Second) // it's still being written into its chat, whose folder goes with the test
			return rec
		}
		if time.Now().After(end) {
			t.Fatal("the task never finished")
		}
	}
}

// userWords is what a worker was sent as the person's words.
func userWords(req map[string]any) string {
	ms := req["messages"].([]any)
	return ms[len(ms)-1].(map[string]any)["content"].(string)
}

const materialGoal = "Answer the two mails below by the rules."

// A long task about something the person gave (mails, a contract, a ledger) hands that to every worker: a plan names
// the mails, and copies none of them.
func TestWorkersOfALongTaskGetWhatItsAbout(t *testing.T) {
	rules := strings.Repeat("Rule: money goes back within 45 days of delivery, and never the shipping.\n", 20)
	goal := materialGoal + "\n\n" + rules + "\nMail ALPHA: the jacket is too big\nMail BRAVO: the stove leaks"
	o := &materialOllama{}
	rec := materialTask(t, o, goal)
	if len(o.workers) != 2 {
		t.Fatalf("%d workers were asked", len(o.workers))
	}
	for i, want := range []string{"Answer to Mail ALPHA: the jacket is too big", "Answer to Mail BRAVO: the stove leaks"} {
		if s := rec.Steps[i]; s.Status != "done" || s.Output != want {
			t.Errorf("step %s is %s and says %q", s.ID, s.Status, s.Output)
		}
	}
	for _, req := range o.workers {
		user := userWords(req)
		if strings.Count(user, goal) != 1 || !strings.Contains(user, "Do only your own step") {
			t.Errorf("a worker was sent %q", user)
		}
		if tail := user[strings.Index(user, "Your step:\n"):]; !strings.Contains(tail, "Answer mail ") || strings.Contains(tail, "Rule:") {
			t.Errorf("its step isn't the last thing it reads: %q", tail)
		}
		// a window with room to read it over in its thinking and to answer
		if ctx := req["options"].(map[string]any)["num_ctx"].(float64); ctx < 16384 {
			t.Errorf("a window of %v tokens", ctx)
		}
	}
	if !strings.Contains(o.combine, "Answer to Mail ALPHA") || !strings.Contains(o.combine, "Answer to Mail BRAVO") {
		t.Errorf("the combine got %q", o.combine)
	}
}

// A task in a few words has nothing to hand on: its workers get their step alone, as they always did.
func TestWorkersOfAShortTaskGetTheirStepAlone(t *testing.T) {
	o := &materialOllama{}
	materialTask(t, o, materialGoal)
	for _, req := range o.workers {
		if user := userWords(req); !strings.HasPrefix(user, "Answer mail ") || strings.Contains(user, materialGoal) {
			t.Errorf("a worker was sent %q", user)
		}
	}
}

// A text too long for a worker loses its middle, and the worker is told so.
func TestATaskTooLongForAWorkerIsCutInTheMiddle(t *testing.T) {
	goal := "FIRST " + strings.Repeat("ä", taskTextMost) + " LAST"
	got := taskForWorker(goal)
	if !strings.Contains(got, "FIRST ä") || !strings.Contains(got, "ä LAST") || !strings.Contains(got, "11 characters of the task are left out here") {
		t.Errorf("%.80q … %.80q", got, got[len(got)-80:])
	}
	if n := strings.Count(got, "ä"); n != taskTextMost-11 {
		t.Errorf("%d of %d letters are left", n, taskTextMost)
	}
	if taskForWorker(strings.Repeat("ä", taskTextLeast-1)) != "" || taskForWorker(strings.Repeat("ä", taskTextLeast)) == "" {
		t.Error("the shortest text that goes to the workers isn't taskTextLeast characters")
	}
}

// A worker that gives back nothing, as one that only thought does, isn't done: it's asked once more, without
// thinking. If nothing comes again the step has failed, and the model that puts the pieces together is told so.
func TestAWorkerThatGivesBackNothingIsAskedAgain(t *testing.T) {
	goal := materialGoal + strings.Repeat(" The rules are the rules.", 60) + "\nMail ALPHA: one\nMail BRAVO: two"
	o := &materialOllama{silent: map[string]int{"ALPHA": 1, "BRAVO": 9}}
	rec := materialTask(t, o, goal)
	if s := rec.Steps[0]; s.Status != "done" || s.Output != "Answer to Mail ALPHA: one" {
		t.Errorf("the first step is %s and says %q", s.Status, s.Output)
	}
	if s := rec.Steps[1]; s.Status != "failed" || s.Error != "it gave back nothing" {
		t.Errorf("the second step is %s: %q", s.Status, s.Error)
	}
	if !strings.Contains(o.combine, "(this step failed: it gave back nothing)") {
		t.Errorf("the combine got %q", o.combine)
	}
	asked := map[string][]string{}
	for _, req := range o.workers {
		k := "ALPHA"
		if strings.HasSuffix(userWords(req), "BRAVO by the rules.") {
			k = "BRAVO"
		}
		asked[k] = append(asked[k], fmt.Sprint(req["think"]))
	}
	if fmt.Sprint(asked) != "map[ALPHA:[low false] BRAVO:[low false]]" {
		t.Errorf("the workers were asked to think: %v", asked)
	}
	if rec.Tokens < 7*6 { // the plan, four workers and the combine
		t.Errorf("%d tokens counted", rec.Tokens)
	}
}

// Hydra 1.0 plans with the very words it was trained on. A text too long for it is planned by another model, as is a
// task whose plan it muddled: one that would think the whole of it through first and copy it into its steps, until its
// window was full, as over 96 mails on Dec 24 2026. That one doesn't think, stops in time, and knows that the workers
// have the text, when they have it.
func TestAnotherModelPlansWithoutCopyingTheText(t *testing.T) {
	rules := func(n int) string {
		return materialGoal + "\n\n" + strings.Repeat("Rule: money goes back within 45 days of delivery, and never the shipping.\n", n) + "\nMail ALPHA: the jacket is too big\nMail BRAVO: the stove leaks"
	}
	system := func(req map[string]any) string {
		return req["messages"].([]any)[0].(map[string]any)["content"].(string)
	}
	trained := func(what string, req map[string]any, model string) {
		t.Helper()
		if _, told := req["think"]; req["model"] != model || system(req) != hydraPlannerPrompt || told || req["options"].(map[string]any)["num_predict"] != nil {
			t.Errorf("%s: asked in other words than Hydra knows: model %v, think %v, options %v\n%s", what, req["model"], req["think"], req["options"], system(req))
		}
	}
	another := func(what string, req map[string]any, note string) {
		t.Helper()
		opts := req["options"].(map[string]any)
		if req["model"] != "qwen3:14b" || req["think"] != false || opts["num_predict"] != float64(planMost) || system(req) != hydraPlannerPrompt+note {
			t.Errorf("%s: model %v, think %v, options %v\n%s", what, req["model"], req["think"], opts, system(req))
		}
		if most := opts["num_ctx"].(float64); most < float64(len(userWords(req))/4+planMost) {
			t.Errorf("%s: a window of %v tokens", what, most)
		}
	}
	for _, c := range []struct {
		what   string
		goal   string
		muddle int
		note   string // what the model after the first is told besides
		first  string // the model asked first in Hydra's words ("": none is)
	}{
		{"a long text", rules(400), 0, planLongText, ""},
		{"a long text whose plan came out muddled", rules(400), 1, planLongText, ""},
		{"a text Hydra can plan", rules(20), 0, "", "hydra:1.0"},
		{"a text whose plan came out muddled", rules(20), 1, planLongText, "hydra:1.0"},
		{"a few words whose plan came out muddled", materialGoal, 1, "", "hydra:1.0"},
		{"a text whose plan came out muddled where there's no Hydra", rules(20), 1, planLongText, "qwen3:14b"},
	} {
		o := &materialOllama{helper: c.first != "qwen3:14b", muddle: c.muddle}
		rec := materialTask(t, o, c.goal)
		if len(rec.Steps) != 2 {
			t.Fatalf("%s: %d steps", c.what, len(rec.Steps))
		}
		if len(o.plans) != 1+c.muddle {
			t.Fatalf("%s: a plan was asked for %d times", c.what, len(o.plans))
		}
		for i, req := range o.plans {
			if i == 0 && c.first != "" {
				trained(c.what, req, c.first)
			} else {
				another(c.what, req, c.note)
			}
		}
	}
	req := planRequest(taskReq{Goal: rules(20)}, 1, "", "", nil)
	if planByAnother(req, rules(20)); req.Messages[0].Content != hydraPlannerPrompt {
		t.Error("what Hydra was asked changed with what the other is")
	}
}
