package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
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
	ts := &toolSet{}
	const ask, other = `{"task":"the rules"}`, `{"task":"the story"}`
	for name, c := range map[string]struct {
		calls []engineCall
		want  []int
	}{
		"one alone":                  {stepCalls("ask_computer", ask), []int{0}},
		"questions":                  {stepCalls("ask_computer", ask, "ask_computer", other), []int{0, 1}},
		"questions round a file":     {stepCalls("ask_computer", ask, "write_file", `{}`, "ask_computer", other), []int{0, 2}},
		"the same question twice":    {stepCalls("ask_computer", ask, "ask_computer", ` {"task": "the rules"}`, "ask_computer", other), []int{0, 2}},
		"files, one after the other": {stepCalls("read_file", `{"path":"a"}`, "read_file", `{"path":"b"}`), []int{0}},
		"a command first":            {stepCalls("run_command", `{}`, "ask_computer", ask, "ask_computer", other), []int{0}},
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
