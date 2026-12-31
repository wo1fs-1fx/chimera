package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// stepCalls is a step's calls: name, arguments, name, arguments…
func stepCalls(c ...string) (out []engineCall) {
	for i := 0; i+1 < len(c); i += 2 {
		out = append(out, engineCall{id: fmt.Sprint("call_", i/2+1), name: c[i], args: json.RawMessage(c[i+1])})
	}
	return out
}

// runStep runs all of a step's calls as a reply does, and gives what they came to in their order.
func runStep(ts *toolSet, calls []engineCall) []ToolCall {
	ran, left := map[int]ToolCall{}, []int{}
	run := func(c engineCall) (ToolCall, bool) {
		t0 := time.Now()
		res, shown, bad := ts.run(context.Background(), c.name, c.args)
		ts.room = max(ts.room-estimateTokens(res), 1)
		return ToolCall{ID: c.id, Name: c.name, Args: c.args, Result: res, Shown: shown, Error: bad, Secs: time.Since(t0).Seconds()}, true
	}
	for i := range calls {
		left = append(left, i)
	}
	for len(left) > 0 {
		with := ts.goWith(calls, left)
		left = slices.DeleteFunc(left, func(i int) bool { return slices.Contains(with, i) })
		if len(with) == 1 {
			ran[with[0]], _ = run(calls[with[0]])
			continue
		}
		for i, c := range ts.atOnce(calls, with, run) {
			ran[i] = c
		}
	}
	return inTurn(ran)
}

// Which calls of a step go at the same time: those that only ask and wait, and nothing that another one may need first.
func TestWhichCallsGoTogether(t *testing.T) {
	ts := &toolSet{webLinks: map[string]bool{webKeyOf("https://example.org/a"): true}}
	const ask, other, look = `{"task":"the rules"}`, `{"task":"the story"}`, `{"names":["Mars"]}`
	known, unknown, article := `{"url":"https://example.org/a"}`, `{"url":"https://example.org/new"}`, `{"url":"https://en.wikipedia.org/wiki/Mars"}`
	for name, c := range map[string]struct {
		calls []engineCall
		want  []int
	}{
		"one alone":                             {stepCalls("ask_computer", ask), []int{0}},
		"questions":                             {stepCalls("ask_computer", ask, "ask_computer", other), []int{0, 1}},
		"questions round a file":                {stepCalls("ask_computer", ask, "write_file", `{}`, "ask_computer", other), []int{0, 2}},
		"the same question twice":               {stepCalls("ask_computer", ask, "ask_computer", ` {"task": "the rules"}`, "ask_computer", other), []int{0, 2}},
		"questions and the web":                 {stepCalls("ask_computer", ask, "web_search", `{"query":"mars"}`, "read_url", known, "look_up", look), []int{0, 1, 2, 3}},
		"the web behind a file":                 {stepCalls("web_search", `{"query":"mars"}`, "write_file", `{}`, "web_search", `{"query":"venus"}`, "ask_computer", ask), []int{0, 3}},
		"a page the search may bring":           {stepCalls("web_search", `{"query":"mars"}`, "read_url", unknown, "read_url", article), []int{0, 2}},
		"such a page first":                     {stepCalls("read_url", unknown, "read_url", known), []int{0}},
		"no link at all, which says so at once": {stepCalls("read_url", `{"url":"http://localhost/x"}`, "read_url", known), []int{0, 1}},
		"files, one after the other":            {stepCalls("read_file", `{"path":"a"}`, "read_file", `{"path":"b"}`), []int{0}},
		"a command first":                       {stepCalls("run_command", `{}`, "ask_computer", ask, "ask_computer", other), []int{0}},
	} {
		left := make([]int, len(c.calls))
		for i := range left {
			left[i] = i
		}
		if got := ts.goWith(c.calls, left); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// Pages of one step are read at the same time, four at once at most, and searches still begin one after another. A page that a
// search of the same step finds is read after it.
func TestPagesOfOneStepAreReadAtTheSameTime(t *testing.T) {
	w := newWebStandIns(t)
	var mu sync.Mutex
	now, most := 0, 0
	slow := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(400 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
		rw.Header().Set("Content-Type", "text/html")
		io.WriteString(rw, "<title>Page "+r.URL.Path+"</title><p>All of "+r.URL.Path+".</p>")
	}))
	defer slow.Close()
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	var said []string
	ts := &toolSet{app: a, set: toolSetVersion, short: true, webLinks: map[string]bool{}, status: func(s string) { said = append(said, s) }}
	var calls []string
	for i := range 6 {
		u := fmt.Sprintf("%s/%d", slow.URL, i)
		ts.webLinks[webKeyOf(u)] = true
		calls = append(calls, "read_url", mustJSON(map[string]string{"url": u}))
	}
	t0 := time.Now()
	got := runStep(ts, stepCalls(calls...))
	if took := time.Since(t0); took > 2100*time.Millisecond || most != 4 {
		t.Errorf("six pages in %s, %d at once", took, most)
	}
	for i, c := range got {
		if c.Error || !strings.Contains(c.Result, fmt.Sprintf("All of /%d.", i)) || c.ID != fmt.Sprint("call_", i+1) {
			t.Errorf("page %d: %s", i, c.Result)
		}
	}
	if !ts.webSeen || ts.webReads != 6 || len(said) == 0 || said[0] != "Reading 6 pages: 127.0.0.1…" || said[len(said)-1] == said[0] {
		t.Errorf("web seen %v, %d read, said %q", ts.webSeen, ts.webReads, said)
	}

	// Two searches and a page that only the first of them finds.
	webSearchGap = 300 * time.Millisecond // (put back by the stand-ins)
	t0 = time.Now()
	got = runStep(ts, stepCalls("web_search", `{"query":"mars"}`, "read_url", mustJSON(map[string]string{"url": w.site.URL + "/article/mars"}), "web_search", `{"query":"venus"}`))
	if took := time.Since(t0); took < 300*time.Millisecond {
		t.Errorf("both searches in %s", took)
	}
	searches, reads := w.asked()
	if got[0].Error || got[1].Error || got[2].Error || !strings.Contains(got[1].Result, "Mars has two small moons") || !strings.Contains(got[0].Result, "Facts about mars") || !strings.Contains(got[2].Result, "Facts about venus") ||
		!slices.Equal(searches, []string{"mars", "venus"}) || !slices.Contains(reads, "/article/mars") {
		t.Errorf("searched %q, read %q: %s", searches, reads, mustJSON(got))
	}
}

// Things looked up in several calls of one step each come back with their own, and all their links may be read.
func TestLookUpsOfOneStepKeepApart(t *testing.T) {
	ts, _ := handsTools(t)
	got := runStep(ts, stepCalls("look_up", `{"names": "red fox"}`, "look_up", `{"names": ["The Long Orbit (2026 film)"]}`, "look_up", `{}`))
	if got[0].Error || got[1].Error || !strings.Contains(got[0].Result, "## red fox") || strings.Contains(got[0].Result, "Orbit") || !strings.Contains(got[1].Result, "## The Long Orbit (2026 film)") || strings.Contains(got[1].Result, "fox") {
		t.Errorf("%s", mustJSON(got))
	}
	if !got[2].Error || !strings.Contains(got[2].Result, "say what to look up") || got[1].Shown != `Looked up "The Long Orbit (2026 film)" in Wikipedia` {
		t.Errorf("%s", mustJSON(got[1:]))
	}
	for _, title := range []string{"Red fox", "The Long Orbit (2026 film)"} {
		if !ts.webLinks[webKeyOf(wikiPageURL(title))] {
			t.Errorf("%s may not be read: %v", title, ts.webLinks)
		}
	}
}

// What a step may take in is shared out evenly: each answer has the same part of what they'd have had one after another, what a
// short one leaves is there for the others, and the words round an answer stay whole.
func TestTheRoomOfAStepIsSharedOut(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)), pc("t", "Tower", readyModel("m:30b", 30, 30)))
	long := func(d time.Duration, n int) func(context.Context, submitReq, func(genEvent)) genEvent {
		return func(_ context.Context, _ submitReq, say func(genEvent)) genEvent {
			time.Sleep(d)
			say(genEvent{Type: "delta", Content: strings.Repeat("A line of the answer, and one more.\n", n/36)})
			return genEvent{Type: "done", Tokens: n / 4}
		}
	}
	calls := stepCalls("ask_computer", askTask("the rules"), "ask_computer", askTask("the story"), "ask_computer", askTask("the names"))
	sizes := func(room, top int) (all int, each []int, got []ToolCall) {
		ts := &toolSet{app: a, engine: "x", set: toolSetVersion, short: true, room: room, top: top}
		got = runStep(ts, calls)
		for _, c := range got {
			each, all = append(each, len(c.Result)), all+len(c.Result)
			if !strings.HasPrefix(c.Result, "The answer from m:30b on ") || !strings.HasSuffix(c.Result, askedSays) {
				t.Errorf("the words round it: %q … %q", c.Result[:60], c.Result[len(c.Result)-60:])
			}
		}
		return all, each, got
	}
	b.does["a"], b.does["l"], b.does["t"] = long(0, 90_000), long(100*time.Millisecond, 90_000), long(200*time.Millisecond, 90_000)
	// 20,000 tokens left: one after another they'd have had a quarter of what's left each time, 15,000, 11,250 and 8,438 characters.
	all, each, got := sizes(20_000, 32_768)
	if slices.Min(each) < 11_000 || slices.Max(each) > 11_900 || all > 34_700 {
		t.Errorf("three long ones: %v, %d in all", each, all)
	}
	if !strings.Contains(got[0].Result, "characters: your window is filling up. Ask for less at a time.]"+askedSays) {
		t.Errorf("it isn't said that it's cut: %q", got[0].Result[len(got[0].Result)-300:])
	}
	// A short one leaves the others more.
	b.does["a"] = long(0, 400)
	if _, each, _ = sizes(20_000, 32_768); each[0] > 700 || each[1] < 12_500 || each[2] < 12_500 {
		t.Errorf("one short and two long: %v", each)
	}
	// In a big window with room for all of it nothing is cut before the most a call gives.
	b.does["a"] = long(0, 90_000)
	if _, each, got = sizes(200_000, 262_144); slices.Min(each) < toolResultMax-1000 || slices.Max(each) > toolResultMax || !strings.Contains(got[0].Result, "to keep it short.]"+askedSays) {
		t.Errorf("with room for all: %v", each)
	}
	// One by itself has what it always had.
	calls = calls[:1]
	if _, each, _ = sizes(20_000, 32_768); each[0] < 14_800 || each[0] > 15_000 {
		t.Errorf("one alone: %v", each)
	}
}

// That a reply has few calls left is said once, also when a step's calls go past the tenth from the end together.
func TestFewCallsLeftIsSaidOnce(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	b.does["a"], b.does["l"] = answersAfter(100*time.Millisecond), answersAfter(100*time.Millisecond)
	ts := &toolSet{app: a, engine: "x", set: toolSetVersion, short: true, calls: toolCallsMax - 12}
	told := 0
	for _, task := range []string{"the rules", "the names"} {
		for _, c := range runStep(ts, stepCalls("ask_computer", askTask(task), "ask_computer", askTask(task+", shorter"), "ask_computer", askTask(task+", longer"))) {
			if strings.Contains(c.Result, "[Chimera: this reply can make 9 more tool calls.") {
				told++
			}
		}
	}
	if told != 1 {
		t.Errorf("said %d times", told)
	}
}

// Questions go at the same time also with other calls between them, which run in their order. One that breaks off inside Chimera
// costs only itself.
func TestQuestionsAmongOtherCalls(t *testing.T) {
	o := newToolsOllama(t)
	a, send := reachApp(t, o, nil)
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	b.does["a"], b.does["l"] = answersAfter(1500*time.Millisecond), func(context.Context, submitReq, func(genEvent)) genEvent { panic("a slip") }
	folder := chatFolderWith(t, nil)
	o.next(callsTool("ask_computer", askTask("the rules"), "write_file", `{"path":"plan.txt","content":"Rules, then the story.\n"}`, "ask_computer", askTask("the story"), "read_file", `{"path":"plan.txt"}`), toolsSay("Done."))
	_, m := send(chatReq{Message: "Have a team do it, and write down the plan.", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	c := m.Rounds[0].Calls
	if len(c) != 4 || c[0].Name != "ask_computer" || c[1].Name != "write_file" || c[2].Name != "ask_computer" || c[3].Name != "read_file" {
		t.Fatalf("%s", mustJSON(c))
	}
	if c[0].Error || !strings.Contains(c[0].Result, "the rules: done.") || c[1].File != "plan.txt" || c[0].File != "" || c[2].File != "" || !strings.Contains(c[3].Result, "Rules, then the story.") {
		t.Errorf("%s", mustJSON(c))
	}
	if len(b.got) < 2 || b.got[1].at.Sub(b.got[0].at) > time.Second {
		t.Errorf("asked %v", b.asked())
	}
	if c[2].Error && !strings.Contains(c[2].Result, "broke off inside Chimera") {
		t.Errorf("the one that broke off: %s", c[2].Result)
	}
	if w, err := os.ReadFile(filepath.Join(folder, "plan.txt")); err != nil || len(w) == 0 {
		t.Errorf("the plan: %q, %v", w, err)
	}

	ts := &toolSet{app: a, set: toolSetVersion}
	got := ts.atOnce(stepCalls("look_up", `{}`, "web_search", `{}`), []int{0, 1}, func(c engineCall) (ToolCall, bool) {
		if c.name == "look_up" {
			panic("a slip")
		}
		return ToolCall{Name: c.name, Result: "found"}, true
	})
	if !got[0].Error || got[0].ID != "call_1" || !strings.Contains(got[0].Result, "broke off inside Chimera") || got[1].Result != "found" || ts.side != nil {
		t.Errorf("%s", mustJSON(got))
	}
}

// What a call keeps of its own goes with it while it waits, and nobody else's comes back to it.
func TestACallTakesItsOwnAlong(t *testing.T) {
	var full callOwn
	v := reflect.ValueOf(&full).Elem()
	for i := range v.NumField() { // something in each of them
		f := reflect.NewAt(v.Field(i).Type(), v.Field(i).Addr().UnsafePointer()).Elem()
		switch f.Kind() {
		case reflect.String:
			f.SetString(v.Type().Field(i).Name)
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		case reflect.Map:
			f.Set(reflect.MakeMap(f.Type()))
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		case reflect.Struct:
			f.Set(reflect.ValueOf(fileNow{full: "x"}))
		default:
			t.Fatalf("%s: a %s", v.Type().Field(i).Name, f.Kind())
		}
	}
	ts := &toolSet{side: &sideWork{begun: func() {}}}
	ts.side.mu.Lock()
	ts.putCall(full)
	ts.aside(func() {
		ts.side.mu.Lock()
		ts.putCall(callOwn{now: "somebody else"})
		ts.side.mu.Unlock()
	})
	back := reflect.ValueOf(ts.takeCall())
	for i := range v.NumField() {
		name := v.Type().Field(i).Name
		if back.Field(i).IsZero() || name == "now" && ts.now != "now" {
			t.Errorf("%s is lost", name)
		}
	}
	// And they're all that the toolSet has by those names.
	set := reflect.TypeOf(*ts)
	for i := range v.NumField() {
		if _, ok := set.FieldByName(v.Type().Field(i).Name); !ok {
			t.Errorf("a toolSet has no %s", v.Type().Field(i).Name)
		}
	}
}
