package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// What each helper does now, for its small screen in the Helpers panel (helper_now.go).

func TestWhatComesBackSaysWhatAHelperDoes(t *testing.T) {
	var said []string
	n := nowDoing{is: nowReading, say: func(s string) { said = append(said, s) }}
	for _, p := range [][2]string{{"", ""}, {"", " \n"}, {"\n", ""}, {"", "Let me see."}, {" ", "Hm."}, {"1. The fog", ""}, {"", "No, wait."}, {" hides it.", ""}} {
		n.heard(p[0], p[1])
	}
	if !slices.Equal(said, []string{nowThinking, nowWriting}) {
		t.Fatalf("said %v", said)
	}
}

// nowOf is what a window that opened the reply's chat right now would be told its jobs do.
func nowOf(gen *generation) map[string]string {
	replay, ch := gen.Subscribe()
	if ch != nil {
		gen.Unsubscribe(ch)
	}
	for _, ev := range replay {
		if ev.Type == "jobs" {
			return ev.Doing
		}
	}
	return nil
}

// A job is read until its first word, thought about, then written; its computer losing it sends it back to
// the start, and nothing of that try is in the answer. The page is told each of these once.
func TestJobsSayWhatEachComputerDoesNow(t *testing.T) {
	ts, _ := newJobBench(t, pc("a", "FX1", j8))
	gen := &generation{id: "g1", sessionID: "s1", status: "running", subs: map[chan genEvent]struct{}{}}
	ts.jobs.gen = gen
	_, ch := gen.Subscribe()
	next, took := make(chan genEvent), make(chan struct{})
	askRunPrompt = func(_ *App, ctx context.Context, _ submitReq, emit func(genEvent)) genEvent {
		emit(genEvent{Type: "assigned", Model: "mid:8b"})
		for {
			select {
			case ev := <-next:
				if ev.Type == "done" {
					return ev
				}
				emit(ev)
				took <- struct{}{}
			case <-ctx.Done():
				return genEvent{Type: "cancelled"}
			}
		}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Review it."}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "FX1 at it", func() bool { return nowOf(gen)["critic"] != "" })
	if got := nowOf(gen)["critic"]; got != nowReading {
		t.Fatalf("before its first word: %q", got)
	}
	for _, c := range []struct {
		ev   genEvent
		want string
	}{
		{genEvent{Type: "delta", Thinking: "\n"}, nowReading},
		{genEvent{Type: "delta", Thinking: "The columns"}, nowThinking},
		{genEvent{Type: "delta", Content: "\n"}, nowThinking},
		{genEvent{Type: "replay", Content: "1. Half of an ans"}, nowWriting},
		{genEvent{Type: "delta", Thinking: "wait"}, nowWriting},
		{genEvent{Type: "requeued", Reason: "FX1 stopped answering"}, nowReading},
		{genEvent{Type: "delta", Thinking: "Again."}, nowThinking},
		{genEvent{Type: "delta", Content: "1. The fog is too thick."}, nowWriting},
	} {
		next <- c.ev
		<-took
		if got := nowOf(gen)["critic"]; got != c.want {
			t.Fatalf("after %+v it does %q, want %q", c.ev, got, c.want)
		}
	}
	next <- genEvent{Type: "done", Tokens: 9, TokPerSec: 30}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if !strings.Contains(res, "1. The fog is too thick.") || strings.Contains(res, "Half of an ans") {
		t.Fatalf("its answer: %s", res)
	}
	if got := nowOf(gen); got != nil {
		t.Fatalf("over, and still said to do %v", got)
	}
	gen.Unsubscribe(ch)
	close(ch)
	var told []string
	for ev := range ch {
		if ev.Type == "jobs" {
			told = append(told, ev.Doing["critic"])
			if at := time.UnixMilli(ev.Began["critic"]); (ev.Doing["critic"] != "") != (time.Since(at) < time.Minute) { // its clock starts there
				t.Errorf("doing %q, it began at %v", ev.Doing["critic"], at)
			}
		}
	}
	if want := []string{"", nowReading, nowThinking, nowWriting, nowReading, nowThinking, nowWriting, ""}; !slices.Equal(told, want) && !slices.Equal(told, want[1:]) { // waiting is told when FX1 isn't at it at once
		t.Fatalf("the page was told %q", told)
	}
}

// ask_computer shows whom it asked while it answers, and that it's over; a try its computer lost isn't in it.
func TestAskComputerSaysWhomItAsksAndWhatItDoes(t *testing.T) {
	ts, _ := newJobBench(t, pc("a", "FX1", j8))
	var got []genEvent
	ts.emit = func(ev genEvent) { got = append(got, ev) }
	askRunPrompt = func(_ *App, _ context.Context, _ submitReq, emit func(genEvent)) genEvent {
		for _, ev := range []genEvent{{Type: "assigned", DeviceName: "FX2", Model: "mid:8b"}, {Type: "requeued"}, // it left before its first word
			{Type: "assigned", DeviceName: "FX1", Model: "mid:8b"}, {Type: "delta", Thinking: "France…"}, {Type: "delta", Content: "Lyo"}, {Type: "requeued"},
			{Type: "assigned", DeviceName: "FX4", Model: "mid:8b"}, {Type: "delta", Content: "Paris."}} {
			emit(ev)
		}
		return genEvent{Type: "done", Tokens: 2, TokPerSec: 9}
	}
	res, _, bad := toolCall(t, ts, "ask_computer", `{"task":"What is the capital of France?"}`)
	if bad || !strings.Contains(res, "Paris.") || strings.Contains(res, "Lyo") {
		t.Fatalf("answered %q", res)
	}
	var said []string
	for _, ev := range got {
		if ev.Type != "asking" {
			t.Fatalf("told the page %+v", ev)
		}
		if ev.Asking.ID != 1 {
			t.Fatalf("its number: %+v", ev.Asking)
		}
		if ev.Asking.Over {
			said = append(said, "over")
			continue
		}
		if ev.Asking.Model != "mid:8b" || ev.Asking.Task != "What is the capital of France?" {
			t.Fatalf("asking %+v", ev.Asking)
		}
		said = append(said, ev.Asking.On+" "+ev.Asking.Doing)
	}
	if want := []string{"FX2 reading", "FX1 reading", "FX1 thinking", "FX1 writing", "FX4 reading", "FX4 writing", "over"}; !slices.Equal(said, want) {
		t.Fatalf("said %v", said)
	}
	gen := &generation{id: "g1", sessionID: "s1", status: "running", subs: map[chan genEvent]struct{}{}}
	// Three at once, one of them over and one that nobody ever had: a window that opens the chat then sees the three, till their
	// step has come back.
	three := func(ask askNow) string {
		gen.emit(genEvent{Type: "asking", Asking: &ask})
		replay, _ := gen.Subscribe()
		var out []string
		for _, ev := range replay {
			if ev.Type == "asking" {
				out = append(out, fmt.Sprintf("%d %s %s %v", ev.Asking.ID, ev.Asking.On, ev.Asking.Doing, ev.Asking.Over))
			}
		}
		return strings.Join(out, ", ")
	}
	three(askNow{ID: 7, On: "Attic", Doing: nowReading})
	three(askNow{ID: 8, On: "Loft", Doing: nowReading})
	three(askNow{ID: 9, On: "Tower", Doing: nowThinking})
	three(askNow{ID: 5, Over: true})
	if got := three(askNow{ID: 8, Over: true}); got != "7 Attic reading false, 8 Loft  true, 9 Tower thinking false" {
		t.Errorf("three at once: %s", got)
	}
	gen.emit(genEvent{Type: "round", Round: &ToolRound{}})
	if replay, _ := gen.Subscribe(); slices.ContainsFunc(replay, func(e genEvent) bool { return e.Type == "asking" }) {
		t.Error("they're still there after their step")
	}
	for i, ev := range got { // a window that opens the chat meanwhile sees the question while it's open
		gen.emit(ev)
		replay, _ := gen.Subscribe()
		if has := slices.ContainsFunc(replay, func(e genEvent) bool { return e.Type == "asking" && !e.Asking.Over }); has != (i < len(got)-1) {
			t.Fatalf("after event %d the question is there: %v", i, has)
		}
	}
}

// The other computers making a game's pictures and 3D shapes: what each does now and has made. This one's own
// steps aren't a helper's, and a step that failed made nothing.
func TestTheOtherComputersMakingAGame(t *testing.T) {
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	pic := propPicture(t)
	var mu sync.Mutex
	var seen []string
	var last []makerNow
	run := &assetRun{
		makers: []assetMaker{{Name: "Studio", Image: "pic", Draw: "pic", Rig: "rig"}, {Device: "fx4", Name: "FX4", Image: "pic"}, {Device: "fx2", Name: "FX2", Mesh: "mesh"}},
		spare:  func() bool { return true }, // the Studio leaves the pictures to FX4
		run: func(_ context.Context, m assetMaker, head string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
			time.Sleep(20 * time.Millisecond)
			if head == "mesh" {
				return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
			}
			return []StepFile{{Name: "p.png", Data: pic}}, "", nil
		},
		finish: func(_ context.Context, mesh, _ []byte, _ finishJob, _ func(string)) ([]byte, finishFacts, error) {
			return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 10, Outline: 1}, nil
		},
		tell: func(now []makerNow) {
			mu.Lock()
			defer mu.Unlock()
			last = now
			for _, k := range now {
				if k.Doing != "" && !slices.Contains(seen, k.On+" "+k.Doing+" "+k.What) {
					seen = append(seen, k.On+" "+k.Doing+" "+k.What)
				}
			}
		},
	}
	for _, j := range run.Make(context.Background(), []assetAsk{{Name: "crate", Kind: kindObject, Look: "a crate", Size: 1}, {Name: "lantern", Kind: kindObject, Look: "a lantern", Size: 0.5}}) {
		if j.err != nil {
			t.Fatalf("%s: %v", j.made.Name, j.err)
		}
	}
	slices.Sort(seen)
	if want := []string{"FX2 modeling 3D shape of crate", "FX2 modeling 3D shape of lantern", "FX4 drawing Picture of crate", "FX4 drawing Picture of lantern"}; !slices.Equal(seen, want) {
		t.Fatalf("they did %q", seen)
	}
	if slices.ContainsFunc(last, func(k makerNow) bool { return k.Over }) {
		t.Fatalf("over before Make was: %+v", last)
	}
	made := run.makersOver()
	if !reflect.DeepEqual(made, last) || len(made) != 2 {
		t.Fatalf("over: %+v, told %+v", made, last)
	}
	for _, k := range made {
		slices.Sort(k.Made)
		want := map[string][]string{"FX4": {"Picture of crate", "Picture of lantern"}, "FX2": {"3D shape of crate", "3D shape of lantern"}}[k.On]
		if !slices.Equal(k.Made, want) || !k.Over || k.Doing != "" || k.What != "" || k.Secs < 0.03 {
			t.Fatalf("%s made %+v", k.On, k)
		}
	}

	// What this computer does itself isn't a helper's.
	var told [][]makerNow
	own := &assetRun{makers: []assetMaker{{Name: "Studio", Image: "pic"}, {Device: "fx2", Name: "FX2", Mesh: "mesh"}}, run: run.run, finish: run.finish, tell: func(now []makerNow) { told = append(told, now) }}
	own.Make(context.Background(), []assetAsk{{Name: "crate", Kind: kindObject, Look: "a crate", Size: 1}})
	if m := own.makersOver(); len(m) != 1 || m[0].On != "FX2" || !slices.Equal(m[0].Made, []string{"3D shape of crate"}) || slices.ContainsFunc(told, func(now []makerNow) bool { return len(now) != 1 }) {
		t.Fatalf("with this computer drawing: %+v, told %+v", m, told)
	}

	// A step that fails made nothing.
	bad := &assetRun{makers: []assetMaker{{Device: "fx4", Name: "FX4", Image: "pic", Mesh: "mesh"}},
		run: func(context.Context, assetMaker, string, []byte, func(string, float64)) ([]StepFile, string, error) {
			return nil, "", errors.New("out of memory")
		}}
	bad.Make(context.Background(), []assetAsk{{Name: "crate", Kind: kindObject, Look: "a crate", Size: 1}})
	failed := bad.makersOver()
	if len(failed) != 1 || len(failed[0].Made) != 0 || !slices.Equal(failed[0].Not, []string{"Picture of crate"}) || failed[0].Why != "out of memory" {
		t.Fatalf("a failed step: %+v", failed)
	}
	// One that was stopped didn't fail.
	ctx, stop := context.WithCancel(context.Background())
	halted := &assetRun{makers: bad.makers, run: func(context.Context, assetMaker, string, []byte, func(string, float64)) ([]StepFile, string, error) {
		stop()
		return nil, "", context.Canceled
	}}
	halted.Make(ctx, []assetAsk{{Name: "crate", Kind: kindObject, Look: "a crate", Size: 1}})
	if m := halted.makersOver(); len(m) != 1 || len(m[0].Made)+len(m[0].Not) != 0 || m[0].Why != "" {
		t.Fatalf("a stopped step: %+v", m)
	}
	// What failed for an earlier call is kept beside a later one's, with the last reason there was.
	if m := joinMakers(failed, []makerNow{{On: "FX4", Made: []string{"Picture of boat"}}}); len(m) != 1 || len(m[0].Not) != 1 || m[0].Why != "out of memory" || len(m[0].Made) != 1 {
		t.Fatalf("a failed call, then one that wasn't: %+v", m)
	}
	if m := joinMakers(failed, []makerNow{{On: "FX4", Not: []string{"Picture of boat"}, Why: "FX4 went offline."}}); len(m[0].Not) != 2 || m[0].Why != "FX4 went offline." {
		t.Fatalf("two failed calls: %+v", m)
	}

	// What it made for the reply's earlier call is kept beside what it does now.
	both := joinMakers(made, []makerNow{{On: "FX4", Doing: nowModeling, What: "3D shape of boat", Secs: 1}, {On: "FX1", Doing: nowDrawing, What: "Drawing of ferryman"}})
	i := slices.IndexFunc(both, func(k makerNow) bool { return k.On == "FX4" })
	if len(both) != 3 || both[i].Doing != nowModeling || both[i].Over || len(both[i].Made) != 2 || both[i].Secs <= 1 || !both[slices.IndexFunc(both, func(k makerNow) bool { return k.On == "FX2" })].Over {
		t.Fatalf("both calls: %+v", both)
	}
}

// Who made what stays on the reply, at rest, however it ended; a window that opens the chat meanwhile is told
// what they do right now.
func TestWhoMadeAGameStaysOnItsReply(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	sess := a.sessions.New()
	sess.Messages = []SessionMessage{{Role: "user", Content: "a game"}, {Role: "assistant", Status: "pending", GenID: "g1"}}
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	gen.emit(genEvent{Type: "makers", Makers: []makerNow{{On: "FX2", Doing: nowModeling, What: "3D shape of crate", Made: []string{"Picture of crate"}, Secs: 60}}})
	replay, ch := gen.Subscribe()
	gen.Unsubscribe(ch)
	i := slices.IndexFunc(replay, func(ev genEvent) bool { return ev.Type == "makers" })
	if i < 0 || replay[i].Makers[0].Doing != nowModeling || replay[i].Makers[0].Over {
		t.Fatalf("told a window that opened it: %+v", replay)
	}
	gen.emit(genEvent{Type: "cancelled"})
	a.gens.saveResult(gen)
	got, err := a.sessions.Get(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []makerNow{{On: "FX2", Made: []string{"Picture of crate"}, Secs: 60, Over: true}}; !reflect.DeepEqual(got.Messages[1].Makers, want) {
		t.Fatalf("kept %+v", got.Messages[1].Makers)
	}
}

// Both ways a model asks for a game's pictures and models, its block and an engine's make_assets, show the
// other computers at them and keep who made what.
func TestBothWaysOfAskingShowWhoMakesAGame(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	pic := propPicture(t)
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceID, c.DeviceName = "http://127.0.0.1:1", "tok", "me", "Studio"
	})
	a.node.mu.Lock()
	a.node.snap = &NetSnapshot{Devices: []DeviceView{{ID: "fx2", Name: "FX2", Online: true, Lending: true, OllamaOK: true, Profile: DeviceProfile{Plugins: []PluginInfo{
		{ID: "pics", Have: true, TaskKinds: []string{"image-generation"}, Produces: []string{"image/png"}},
		{ID: "shapes", Have: true, TaskKinds: []string{"mesh-generation"}, Accepts: []string{"image/png"}, Produces: []string{"model/gltf-binary"}}}}}}}
	a.node.mu.Unlock()
	a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: "/usr/bin/true", Version: "stand-in"}
	a.assetSteps = func(_ context.Context, m assetMaker, head string, _ []byte, _ func(string, float64)) ([]StepFile, string, error) {
		if m.Device != "fx2" {
			return nil, "", errors.New("this computer has no such Head")
		}
		if head == "shapes" {
			return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
		}
		return []StepFile{{Name: "p.png", Data: pic}}, "", nil
	}
	a.assetFinisher = func(_ context.Context, _ string, mesh, _ []byte, job finishJob, _ func(string)) ([]byte, finishFacts, error) {
		return mesh, finishFacts{Size: [3]float64{1, 1, job.Size}, Triangles: 90, Outline: 1}, nil
	}
	check := func(what string, evs []genEvent, kept []makerNow) {
		t.Helper()
		var did []string
		for _, ev := range evs {
			if ev.Type == "makers" && ev.Makers[0].Doing != "" {
				did = append(did, ev.Makers[0].On+" "+ev.Makers[0].Doing)
			}
		}
		if !slices.Equal(did, []string{"FX2 drawing", "FX2 modeling"}) {
			t.Errorf("%s: the page was told %v", what, did)
		}
		if len(kept) != 1 || !kept[0].Over || !slices.Equal(kept[0].Made, []string{"Picture of crate", "3D shape of crate"}) {
			t.Errorf("%s: kept %+v", what, kept)
		}
	}
	ask := `[{"name":"crate","kind":"object","look":"a wooden crate","size":1}]`

	gen, err := a.gens.Start(chatReq{Message: "use make_game " + ask, Model: "engine:fake", Thinking: "off", Folder: t.TempDir(), Detail: "medium"})
	if err != nil {
		t.Fatal(err)
	}
	evs, ch := gen.Subscribe()
	if ch != nil {
		for ev := range ch {
			evs = append(evs, ev)
		}
	}
	waitSaved(t, a, gen)
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	check("make_assets", evs, sess.Messages[len(sess.Messages)-1].Makers)

	// A reply that asks twice keeps what both had made.
	twice := &generation{id: "g8", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	ea := a.gens.newEngineAssets(twice, sess.ID, chatReq{Detail: "medium"})
	ea.ctx = context.Background()
	ts := &toolSet{app: a, engine: "Fake Flash", folder: t.TempDir(), set: toolSetVersion, assets: ea}
	for _, name := range []string{"lamp", "bench"} {
		if res, _, bad := toolCall(t, ts, "make_assets", strings.Replace(`{"assets":[{"name":"NAME","kind":"object","look":"a wooden NAME","size":1}]}`, "NAME", name, 2)); bad {
			t.Fatal(res)
		}
		ea.mu.Lock()
		job := ea.jobs[len(ea.jobs)-1]
		ea.mu.Unlock()
		<-job.over
	}
	if m := twice.helpers.makers; len(m) != 1 || !slices.Equal(m[0].Made, []string{"Picture of lamp", "3D shape of lamp", "Picture of bench", "3D shape of bench"}) {
		t.Errorf("both calls: %+v", m)
	}

	dir := writeTestSkill(t, a.skills.dir, "shooter", "Shooter starter.", "shooter, shoot", testSkillPage, "")
	md, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  assets: \"true\"\n", 1)), 0o644)
	trustSkill(t, a.skills, "shooter")
	s := a.sessions.New()
	s.Folder = t.TempDir()
	s.Messages = []SessionMessage{{Role: "user", Content: "a shooter", At: time.Now()}, {Role: "assistant", Status: "pending", GenID: "g9", At: time.Now()}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	g := &generation{id: "g9", sessionID: s.ID, status: "running", subs: map[chan genEvent]struct{}{}, skillNames: []string{"shooter"}}
	g.content.WriteString("```chimera-assets\n" + strings.Replace(ask, "wooden", "painted", 1) + "\n```")
	_, block := g.Subscribe()
	if next, asked := a.gens.assetsFor(context.Background(), g, chatReq{SessionID: s.ID, Detail: "medium"}); !asked || next == nil {
		t.Fatalf("nothing was made for the block: %q", g.note)
	}
	g.Unsubscribe(block)
	close(block)
	evs = nil
	for ev := range block {
		evs = append(evs, ev)
	}
	check("a block", evs, g.helpers.makers)
}
