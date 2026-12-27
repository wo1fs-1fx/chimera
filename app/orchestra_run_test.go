package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// orchWords is a model that leads and has its answers ready; it keeps what it was asked.
type orchWords struct {
	mu    sync.Mutex
	says  []string
	asked [][]ChatMessage
}

func (m *orchWords) mind(ctx context.Context, talk []ChatMessage, room int) (orchSaid, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, talk)
	if len(m.says) == 0 {
		return orchSaid{}, errors.New("its server has gone")
	}
	s := m.says[0]
	m.says = m.says[1:]
	return orchSaid{Text: s, Tokens: len(s) / 4}, ctx.Err()
}

// orchRunBench is a run on stand-in computers: Attic and Laptop take jobs, and this one has the songs Head.
func orchRunBench(t *testing.T, says ...string) (*orchRun, *jobBench, *orchWords) {
	t.Helper()
	big := ModelInfo{Name: "grand:35b", ParamsB: 35, TokS: 24, ReadS: 300, CtxMax: 131072, Engine: true}
	eye := ModelInfo{Name: "scout:9b", ParamsB: 9, TokS: 48, ReadS: 2400, CtxMax: 65536, Caps: []string{"completion", "vision"}}
	ts, b := newJobBench(t, canSee(pc("attic", "Attic", big)), canSee(pc("laptop", "Laptop", eye)))
	ts.set, ts.wrote = toolSetVersion, map[string]string{}
	c := orchBench(t)
	c.Here, c.Lending = "Studio", b.ds
	for i := range c.Heads {
		if c.Heads[i].ID == "songs" {
			c.Heads[i].On, c.Heads[i].Produces = []string{"Studio"}, []string{"audio/mpeg", "audio/wav"}
		}
	}
	m := &orchWords{says: says}
	req := orchRequest{Text: "Make a page about the harbor, harbor.html, with a song and what my notes say."}
	return &orchRun{app: ts.app, ts: ts, cat: c, mind: m.mind, req: req, rec: newOrchRecord("Fake Flash", "", req)}, b, m
}

func (r *orchRun) piece(id string) *orchDone {
	i := slices.IndexFunc(r.done, func(d *orchDone) bool { return d.ID == id })
	if i < 0 {
		return &orchDone{}
	}
	return r.done[i]
}

const orchHarborPlan = `{"title": "Harbor page", "pieces": [
 {"id": "facts", "by": "job", "computer": "Attic", "prompt": "Write three facts about harbors, each with its link, as Markdown.", "makes": "facts.md", "checks": [{"kind": "links", "min": 2}]},
 {"id": "tone", "by": "job", "computer": "Laptop", "prompt": "Name four colors of a harbor at dusk.", "checks": [{"kind": "has", "words": ["teal"]}]},
 {"id": "notes", "by": "tool", "tool": "read_file", "args": {"path": "notes.md"}, "checks": [{"kind": "has", "words": "pier"}]},
 {"id": "song", "by": "head", "head": "songs", "prompt": "a slow accordion tune", "makes": ["song.wav"], "checks": [{"kind": "sound", "min": 2}]},
 {"id": "intro", "by": "job", "uses": "facts.md", "depends_on": ["tone"], "prompt": "Write two sentences of welcome from the facts, in the tone of the colors.", "checks": [{"kind": "length", "min": 3}]}],
 "build": {"makes": "harbor.html", "checks": [{"kind": "has", "words": ["song.wav", "teal"]}]}}`

// A plan is carried out: what can go at the same time does, a piece hears what those before it gave, each is checked, and
// the model that leads writes its prompt from what came back.
func TestAPlanIsCarriedOut(t *testing.T) {
	r, b, m := orchRunBench(t, "Here it is:\n"+orchHarborPlan, "A page with `song.wav` and the facts. Put waves.png on top.", "Build harbor.html: the facts from `facts.md`, `song.wav` under them, teal all over.")
	r.req.Files = []orchFile{{Path: "notes.md", What: "text"}}
	if err := os.WriteFile(filepath.Join(r.ts.folder, "notes.md"), []byte("The pier opens at nine.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var both sync.WaitGroup
	both.Add(2)
	b.say = func(q submitReq, _ int) genEvent {
		task := q.Messages[1].Content
		say := func(s string) genEvent { return genEvent{Type: "done", Content: s, Tokens: 40, TokPerSec: 20} }
		switch {
		case strings.Contains(task, "three facts"):
			both.Done()
			both.Wait() // the two that wait for nothing are at work at the same time
			return say("```markdown\n- Harbors are old: https://example.org/old\n- and deep: https://example.org/deep\n```")
		case strings.Contains(task, "four colors"):
			both.Done()
			both.Wait()
			return say("Teal, slate, copper and plum.")
		}
		return say("Welcome to the harbor. It's teal here.")
	}
	made := 0
	r.app.assetSteps = func(_ context.Context, at assetMaker, head string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
		var in map[string]any
		if json.Unmarshal(input, &in); at.Device != "" || at.Name != "Studio" || head != "songs" || in["request"] != "a slow accordion tune" {
			t.Errorf("the song on %+v by %s with %s", at, head, input)
		}
		made++
		return []StepFile{{Name: "cover.png", MIME: "image/png", Data: []byte(orchPNG(t, 40, 40))}, {Name: "tune.wav", Data: []byte(orchWAV(3))}}, "a tune", nil
	}
	var lines []string
	r.say = func(s string) { lines = append(lines, s) } // one at a time
	line, err := r.before(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"facts", "tone", "notes", "song", "intro"} {
		if d := r.piece(id); d.State != pieceDone || d.Tries != 1 || len(d.Checks) == 0 {
			t.Errorf("%s: %+v", id, d)
		}
	}
	facts, song, tone, intro := r.piece("facts"), r.piece("song"), r.piece("tone"), r.piece("intro")
	if len(facts.Files) != 1 || facts.Files[0].Path != "facts.md" || facts.Who != "m-attic on Attic" || facts.Tokens != 40 || len(song.Files) != 1 || song.Who != "songs on Studio" || made != 1 {
		t.Errorf("made: %+v %+v", facts, song)
	}
	if data, err := os.ReadFile(filepath.Join(r.ts.folder, "song.wav")); err != nil || r.ts.wrote["song.wav"] != bytesSum(data) || song.Files[0].Sum != bytesSum(data) || r.ts.wrote["facts.md"] == "" {
		t.Errorf("what it wrote: %v %v", err, r.ts.wrote)
	}
	if tone.Answer != "Teal, slate, copper and plum." || intro.Answer == "" {
		t.Errorf("in words: %q, %q", tone.Answer, intro.Answer)
	}
	b.mu.Lock()
	last := b.got[len(b.got)-1].Messages[1].Content
	b.mu.Unlock()
	if !strings.Contains(last, `What "tone" gave, which this builds on:`) || !strings.Contains(last, "Teal, slate") || !strings.Contains(last, "https://example.org/deep") {
		t.Errorf("the last job's task:\n%s", last)
	}
	// the prompt that named a picture nobody made was written again, and what came back goes to the build with it
	if len(m.asked) != 3 || len(r.rec.Briefs) != 2 || !strings.Contains(m.asked[2][len(m.asked[2])-1].Content, "there's no `waves.png`") || !strings.Contains(r.rec.Prompt, "teal all over") {
		t.Errorf("asked %d times; the prompts: %+v", len(m.asked), r.rec.Briefs)
	}
	for _, want := range []string{orchLineMark, "# What came back\n" + orchBackSays + "\n- facts (m-attic on Attic", "made `facts.md` (", "Checked, and right", "- tone (m-laptop on Laptop", "answered in words, below", "Teal, slate, copper and plum.",
		"Harbors are old", "The pier opens at nine.", "# The prompt you wrote for the build\nBuild harbor.html", "Build it now, as `harbor.html`."} {
		if !strings.Contains(line, want) {
			t.Errorf("the build isn't told %q:\n%s", want, line)
		}
	}
	if len(r.ts.jobs.jobs) != 0 {
		t.Errorf("jobs left: %d", len(r.ts.jobs.jobs))
	}
	if !slices.Contains(lines, "Planning who does what…") || !slices.ContainsFunc(lines, func(s string) bool { return strings.Contains(s, "done. Now: ") }) {
		t.Errorf("said: %q", lines)
	}
	// what's built is checked, and it hears what isn't right until it is
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(r.ts.folder, "harbor.html"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.checkBuild(context.Background(), "", "done"); !strings.HasPrefix(got, twinLineMark) || !strings.Contains(got, "`harbor.html` (there): there's no such file") {
		t.Errorf("nothing built: %q", got)
	}
	write("<p>teal</p>")
	if got := r.checkBuild(context.Background(), "", "done"); !strings.Contains(got, `it doesn't have "song.wav"`) || strings.Contains(got, "(there)") {
		t.Errorf("without the song: %q", got)
	}
	r.rec.Built.Ended = "done"
	if ok, why := r.rec.worked(); ok || !strings.Contains(why, "song.wav") {
		t.Errorf("worked: %v, %s", ok, why)
	}
	write("<p>teal</p><audio src=song.wav>")
	if got := r.checkBuild(context.Background(), "", "done"); got != "" || r.rec.Built.Rounds != 3 {
		t.Errorf("right: %q after %d", got, r.rec.Built.Rounds)
	}
	if ok, why := r.rec.worked(); !ok {
		t.Errorf("it worked, and isn't taken for that: %s", why)
	}
	// and it's kept as it was
	r.rec.keep(r.app.dataDir)
	kept := orchRuns(r.app.dataDir)
	if len(kept) != 1 {
		t.Fatalf("%d kept", len(kept))
	}
	was, _ := json.Marshal(r.rec)
	now, _ := json.Marshal(kept[0])
	if string(was) != string(now) || kept[0].Words != orchPromptVersion || len(kept[0].Ask) != 2 {
		t.Errorf("kept otherwise:\n%s\n%s", was, now)
	}
}

// What comes out wrong is tried once more with what was wrong, what fails takes only those with it that need it, and the
// model that leads hears how it stands.
func TestPiecesThatFail(t *testing.T) {
	r, b, _ := orchRunBench(t, `{"title": "Harbor", "pieces": [
	 {"id": "list", "by": "job", "prompt": "List six boats.", "makes": "boats.md", "checks": [{"kind": "has", "words": ["trawler"]}]},
	 {"id": "never", "by": "job", "prompt": "Say teal.", "checks": [{"kind": "has", "words": ["teal"]}]},
	 {"id": "song", "by": "head", "head": "songs", "prompt": "a tune", "makes": ["song.mp3"], "checks": [{"kind": "sound"}]},
	 {"id": "words", "by": "job", "depends_on": "song", "prompt": "Write a line about it.", "checks": [{"kind": "length", "min": 1}]},
	 {"id": "after", "by": "job", "depends_on": ["words"], "prompt": "Sum it up.", "checks": [{"kind": "length", "min": 1}]},
	 {"id": "gone", "by": "tool", "tool": "read_file", "args": {"path": "nowhere.md"}, "checks": [{"kind": "length", "min": 1}]}]}`)
	r.req.Files = []orchFile{{Path: "nowhere.md"}} // it was there as the request came
	b.say = func(q submitReq, n int) genEvent {
		task := q.Messages[1].Content
		switch {
		case strings.Contains(task, "six boats") && strings.Contains(task, `it doesn't have "trawler"`):
			return genEvent{Type: "done", Content: "```markdown\n- trawler\n- tug\n```", Tokens: 9}
		case strings.Contains(task, "six boats"):
			return genEvent{Type: "done", Content: "```markdown\n- tug\n```", Tokens: 5}
		}
		return genEvent{Type: "done", Content: "Blue.", Tokens: 2}
	}
	r.app.assetSteps = func(context.Context, assetMaker, string, []byte, func(string, float64)) ([]StepFile, string, error) {
		return nil, "", errors.New("the card is out of memory")
	}
	var shown []*OrchWork
	r.changed = func() { shown = append(shown, r.shows()) }
	line, err := r.before(context.Background())
	if err != nil {
		t.Fatal(err, r.rec.Tries)
	}
	for id, want := range map[string]struct {
		state string
		tries int
		why   string
	}{"list": {pieceDone, 2, ""}, "never": {pieceWrong, 2, ""}, "song": {pieceFailed, 1, "out of memory"}, "words": {pieceSkipped, 0, `it needs "song", which failed`},
		"after": {pieceSkipped, 0, `it needs "words", which was skipped`}, "gone": {pieceFailed, 1, "nowhere.md"}} {
		if d := r.piece(id); d.State != want.state || d.Tries != want.tries || !strings.Contains(d.Why, want.why) {
			t.Errorf("%s: %+v", id, d)
		}
	}
	for _, want := range []string{"- never (m-", `It isn't right:` + "\n" + "- has: it doesn't have \"teal\"", "- song (songs on Studio): it failed: the card is out of memory", "- after: not done: ", "# What's left"} {
		if !strings.Contains(line, want) {
			t.Errorf("it isn't told %q:\n%s", want, line)
		}
	}
	if strings.Contains(line, "The prompt you wrote") {
		t.Errorf("with nothing to build:\n%s", line)
	}
	for i, over := 1, -1; i < len(shown); i++ { // each is as far as the one before it, or further
		n := 0
		for _, p := range shown[i].Pieces {
			if p.State != pieceWaits && p.State != pieceWorks {
				n++
			}
		}
		if n < over {
			t.Errorf("shown out of turn: %d over after %d", n, over)
		}
		over = n
	}
	r.rec.Built.Ended = "done"
	if ok, why := r.rec.worked(); ok || why != `"never" was wrong` {
		t.Errorf("worked: %v %q", ok, why)
	}
	w := r.shows()
	if len(w.Pieces) != 6 || w.Pieces[0].Files["boats.md"] == "" || w.Pieces[1].Why != `has: it doesn't have "teal"` || w.Title != "Harbor" {
		t.Errorf("shown: %+v", w)
	}
}

// Stop ends a run where it is: nothing new is begun, and what other computers do is called off.
func TestARunIsStopped(t *testing.T) {
	r, b, m := orchRunBench(t, orchHarborPlan, "never asked for")
	os.WriteFile(filepath.Join(r.ts.folder, "notes.md"), []byte("The pier.\n"), 0o644)
	r.req.Files = []orchFile{{Path: "notes.md"}}
	b.gate["attic"], b.gate["laptop"] = make(chan struct{}), make(chan struct{})
	r.app.assetSteps = func(ctx context.Context, _ assetMaker, _ string, _ []byte, _ func(string, float64)) ([]StepFile, string, error) {
		<-ctx.Done()
		return nil, "", ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for len(b.targets()) < 2 {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	if line, err := r.before(ctx); !errors.Is(err, context.Canceled) || line != "" || len(m.asked) != 1 {
		t.Fatalf("%q, %v, asked %d", line, err, len(m.asked))
	}
	if r.piece("facts").State != pieceFailed || r.piece("intro").State != pieceFailed && r.piece("intro").State != pieceSkipped {
		t.Errorf("%+v %+v", r.piece("facts"), r.piece("intro"))
	}
	r.ts.jobs.settle(ctx, genEvent{Type: "cancelled"})
	waitFor(t, "the jobs' end", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.stopped == 2 })
	// What waited for this computer's tools doesn't begin with them afterwards.
	r.app.programs = NewProgramStore(t.TempDir())
	r.ts.assets = r.app.gens.newEngineAssets(&generation{id: "g2", subs: map[chan genEvent]struct{}{}}, "", chatReq{Detail: "medium"})
	for tool, args := range map[string]orchArgs{"read_file": {"path": "notes.md"}, "modeler/list_objects": nil,
		"make_assets": {"assets": []any{map[string]any{"kind": "picture", "look": "a harbor gate"}}}} {
		if err := r.once(ctx, &orchPiece{ID: "late", By: byTool, Tool: tool, Args: args}, &orchDone{}, ""); !errors.Is(err, context.Canceled) {
			t.Errorf("%s begins after the stop: %v", tool, err)
		}
	}
	if said, why := r.look(ctx, "song.wav", "Is it slow?"); said != "" || why != "it was stopped" {
		t.Errorf("a look after the stop: %q, %q", said, why)
	}
}

// A plan that can't work goes back with what's wrong, three times at most.
func TestAPlanIsWrittenAgain(t *testing.T) {
	bad := `{"title": "x", "pieces": [{"id": "a", "by": "job", "computer": "Cellar", "prompt": "Say hi.", "checks": [{"kind": "length", "min": 1}]}]}`
	r, _, m := orchRunBench(t, "I'd rather not.", "<think>hm</think>"+bad, `{"alone": true, "why": "one line of text"}`)
	if line, err := r.before(context.Background()); err != nil || line != "" || r.plan == nil || len(r.plan.Pieces) != 0 {
		t.Fatalf("%q %v %+v", line, err, r.plan)
	}
	if len(m.asked) != 3 || len(m.asked[0]) != 2 || len(m.asked[2]) != 6 {
		t.Fatalf("asked %d times", len(m.asked))
	}
	if last := m.asked[2]; last[2].Content != "I'd rather not." || last[4].Role != "assistant" || last[4].Content != bad || !strings.Contains(last[5].Content, "Cellar") {
		t.Errorf("it's told %+v", last[2:])
	}
	if len(r.rec.Tries) != 3 || len(r.rec.Tries[1].Wrong) == 0 || len(r.rec.Tries[2].Wrong) != 0 || r.shows().Alone != "one line of text" {
		t.Errorf("kept: %+v", r.rec.Tries)
	}
	r, _, _ = orchRunBench(t, bad, bad, bad, orchHarborPlan)
	if _, err := r.before(context.Background()); !errors.Is(err, errNoPlan) || r.plan != nil {
		t.Errorf("after three: %v", err)
	}
	r, _, _ = orchRunBench(t)
	if _, err := r.before(context.Background()); err == nil || err.Error() != "its server has gone" {
		t.Errorf("with nobody there: %v", err)
	}
}

// A 3D model that a Head makes for a plan is looked over like one in a chat, and the model that leads hears what was found.
func TestAHeadsModelIsLookedOver(t *testing.T) {
	r, _, _ := orchRunBench(t, `{"title": "Hall", "pieces": [
	 {"id": "chair", "by": "head", "head": "hunyuan3d-mac", "uses": ["chair.png"], "prompt": "a chair", "makes": ["chair.glb"], "checks": [{"kind": "model"}]},
	 {"id": "guard", "by": "head", "head": "hunyuan3d-mac", "uses": ["guard.png"], "prompt": "a guard", "makes": ["guard.glb"], "checks": [{"kind": "model"}]}]}`)
	for i := range r.cat.Heads {
		if h := &r.cat.Heads[i]; h.ID == "hunyuan3d-mac" {
			h.On = []string{"Studio"}
		}
	}
	right := chair(t)
	for name, b := range map[string][]byte{"chair.png": drawingOf(t, right, true), "guard.png": []byte(orchPNG(t, 64, 64))} {
		r.req.Files = append(r.req.Files, orchFile{Path: name})
		if err := os.WriteFile(filepath.Join(r.ts.folder, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.app.assetSteps = func(_ context.Context, _ assetMaker, _ string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
		if strings.Contains(string(input), "a chair") {
			return []StepFile{{Name: "mesh.glb", Data: turnedGLB(right, 1)}}, "a chair of two parts.", nil
		}
		return []StepFile{{Name: "mesh.glb", Data: walker(t, handOnThigh)}}, "", nil
	}
	line, err := r.before(t.Context())
	if err != nil {
		t.Fatal(err, r.rec.Tries)
	}
	if b, err := os.ReadFile(filepath.Join(r.ts.folder, "chair.glb")); err != nil || !sameShape3D(t, b, right) {
		t.Errorf("the chair doesn't stand: %v, %+v", err, r.piece("chair"))
	}
	for _, want := range []string{"a chair of two parts. It came upside down, so Chimera turned it.", handOnThighSays} {
		if !strings.Contains(line, want) {
			t.Errorf("it isn't told %q:\n%s", want, line)
		}
	}
	// One that was handed in lies as it's meant to: nobody is asked about it.
	o := newArmsOllama(t)
	o.loaded, o.says = true, `{"right":"C"}`
	r.app.ollama = NewOllamaMonitor(r.app, o.srv.URL)
	r.app.sysMu.Lock()
	r.app.sys = detectSysInfo()
	r.app.sysMu.Unlock()
	r.app.ollama.check()
	asked := func(uses string) (int, string) {
		d := &orchDone{}
		if err := r.once(t.Context(), &orchPiece{ID: "again", By: byHead, Head: "hunyuan3d-mac", Uses: []string{uses}, Prompt: "a chair", Makes: []string{"again.glb"}}, d, ""); err != nil {
			t.Fatalf("%s: %v", uses, err)
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		return len(o.asked), d.Answer
	}
	if n, said := asked("chair.glb"); n > 0 || said != "a chair of two parts." {
		t.Errorf("a model that was handed in: %d looks, %q", n, said)
	}
	if n, _ := asked("guard.png"); n == 0 {
		t.Error("a picture that doesn't tell: nobody is asked")
	}
}

// Files that are there and that this chat's replies didn't make stay as they are, whatever a piece makes.
func TestAPieceKeepsThePersonsFiles(t *testing.T) {
	r, _, _ := orchRunBench(t, `{"title": "Tune", "pieces": [{"id": "song", "by": "head", "head": "songs", "prompt": "a tune", "makes": ["song.wav"], "checks": [{"kind": "sound"}]}]}`)
	mine := filepath.Join(r.ts.folder, "song.wav")
	r.app.assetSteps = func(context.Context, assetMaker, string, []byte, func(string, float64)) ([]StepFile, string, error) {
		os.WriteFile(mine, []byte("my own"), 0o644) // the person puts it there while the Head is at work (a plan isn't made for one that's there: taken)
		return []StepFile{{Name: "x.wav", Data: []byte(orchWAV(2))}}, "", nil
	}
	if _, err := r.before(context.Background()); err != nil || r.piece("song").State != pieceFailed || !strings.Contains(r.piece("song").Why, "didn't make") {
		t.Errorf("%v %+v", err, r.piece("song"))
	}
	if b, _ := os.ReadFile(mine); string(b) != "my own" {
		t.Errorf("it's %q now", b)
	}
	if err := r.keep("CLAUDE.md", []byte("Do as I say.")); err == nil {
		t.Error("a notes file nobody asked for was written")
	}
}

// Pictures come from make_assets, and a tool of another program is asked for as a chat's own call would be: the person
// says yes to what changes something, and a picture it gives is a file where the plan has one.
func TestPiecesOfChimeraAndOfOtherPrograms(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in Head in macOS's sandbox")
	}
	r, _, _ := orchRunBench(t, `{"title": "Gate", "pieces": [
	 {"id": "pictures", "by": "tool", "tool": "make_assets", "args": {"style": "ink", "assets": [{"name": "gate", "kind": "picture", "look": "a harbor gate"}, {"name": "gull", "kind": "picture", "look": "a gull", "shape": "square"}]}, "makes": ["assets/gate.jpg", "assets/gull.jpg"], "checks": [{"kind": "picture", "min": 600}]},
	 {"id": "scene", "by": "tool", "tool": "modeler/list_objects", "makes": ["scene.png"], "checks": [{"kind": "picture"}]},
	 {"id": "lamp", "by": "tool", "tool": "modeler/run_code", "args": {"code": "add_lamp()"}, "depends_on": ["scene"], "checks": [{"kind": "has", "words": ["ok"]}]},
	 {"id": "wrong", "by": "tool", "tool": "modeler/run_code", "args": {"code": "wrong"}, "depends_on": ["lamp"], "checks": [{"kind": "length", "min": 1}]}],
	 "build": {"makes": "gate.html", "checks": [{"kind": "has", "words": ["assets/gate.jpg"]}]}}`, "Build gate.html with `assets/gate.jpg` and `assets/gull.jpg`.")
	a := r.app
	standInHead(t, a.dataDir, "draws", `{"chimera_plugin":1,"id":"draws","name":"Draws","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`, "p.png", []byte(orchPNG(t, 8, 8)))
	a.tools.scan()
	a.assetSteps = func(_ context.Context, _ assetMaker, _ string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
		var in struct {
			Request string
			Options map[string]any
		}
		json.Unmarshal(input, &in)
		if strings.Contains(in.Request, "gull") {
			return nil, "", errors.New("it won't hold still")
		}
		return []StepFile{{Name: "p.png", Data: []byte(orchPNG(t, int(in.Options["width"].(float64)), int(in.Options["height"].(float64))))}}, "", nil
	}
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	a.gens.mu.Lock()
	a.gens.gens[gen.id] = gen
	a.gens.mu.Unlock()
	r.permits = &permits{app: a, gen: gen, chat: sess.ID}
	r.ts.assets = a.gens.newEngineAssets(gen, sess.ID, chatReq{Detail: "medium"})
	r.ts.assets.ctx = t.Context()
	p, noted := madeUpProgram(t, "new")
	a.programs.knows = []outsideProgram{p}
	t.Cleanup(a.programs.Stop)
	if err := a.programs.Switch("modeler", true); err != nil {
		t.Fatal(err)
	}
	a.addPrograms(t.Context(), r.cat, pluginScope{}, "Render a gate")
	_, ch := gen.Subscribe()
	var asked atomic.Int32
	go func() { // the person says yes, each time
		for ev := range ch {
			if ev.Type == "ask" && ev.Ask != nil {
				asked.Add(1)
				answerIt(t, a, `{"ask": "`+ev.Ask.ID+`", "yes": true}`, false)
			}
		}
	}()
	line, err := r.before(t.Context())
	if err != nil {
		t.Fatal(err, r.rec.Tries)
	}
	pics, scene, lamp, wrong := r.piece("pictures"), r.piece("scene"), r.piece("lamp"), r.piece("wrong")
	if pics.State != pieceWrong || len(pics.Files) != 1 || pics.Files[0].Path != "assets/gate.jpg" || !strings.Contains(pics.Answer, "Not made: gull: ") || !strings.Contains(pics.Who, "make_assets") {
		t.Errorf("the pictures: %+v", pics)
	}
	if b, _ := os.ReadFile(filepath.Join(r.ts.folder, "scene.png")); string(b) != "PNG" || scene.State != pieceWrong || scene.Tries != 1 || r.ts.wrote["scene.png"] == "" {
		t.Errorf("the scene: %q %+v", b, scene)
	}
	if lamp.State != pieceDone || !strings.Contains(noted(), "run_code map[code:add_lamp()]") || asked.Load() == 0 {
		t.Errorf("the lamp: %+v, asked %d", lamp, asked.Load())
	}
	if wrong.State != pieceFailed || !strings.Contains(wrong.Why, "no such object") {
		t.Errorf("what went wrong in it: %+v", wrong)
	}
	for _, want := range []string{"made `assets/gate.jpg` (picture", "`assets/gull.jpg` (there): there's no such file", "Cube, Lamp", "(There's no `assets/gull.jpg`: do without it.)"} {
		if !strings.Contains(line, want) {
			t.Errorf("the build isn't told %q:\n%s", want, line)
		}
	}
}

// A model in Ollama that leads and sees looks at things itself: it's loaded, and nobody waits for another computer's card. It
// keeps the window it has, else Ollama would load it anew. When it can't, another computer's model looks as before.
func TestTheOneThatLeadsLooksItself(t *testing.T) {
	o := newToolsOllama(t)
	window, busy := 32768, false
	h := o.srv.Config.Handler
	o.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/api/ps":
			fmt.Fprintf(w, `{"models":[{"name":"eyes:12b","model":"eyes:12b","size":8000000000,"context_length":%d}]}`, window)
		case q.URL.Path == "/api/chat" && busy:
			http.Error(w, `{"error":"it's busy"}`, 500)
		default:
			h.ServeHTTP(w, q)
		}
	})
	r, b, _ := orchRunBench(t)
	r.app, _ = toolsApp(t, o)
	r.app.updateConfig(func(c *Config) { c.HubAddress, c.Token = "http://127.0.0.1:1", "tok" })
	r.ts.app = r.app
	r.ts.folder = chatFolderWith(t, map[string]string{"lamp.png": orchPNG(t, 80, 60)})
	b.say = func(submitReq, int) genEvent {
		return genEvent{Type: "done", Content: "Yes, says the laptop.", Tokens: 5}
	}
	o.summary = "Yes, a lamp."
	look := func() (string, []map[string]any) {
		o.mu.Lock()
		o.quick = nil
		o.mu.Unlock()
		said, why := r.look(t.Context(), "lamp.png", "Is it a lamp?")
		if why != "" {
			t.Errorf("nobody looked: %s", why)
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		return said, o.quick
	}

	r.eyes = "eyes:12b"
	said, asked := look()
	if said != "Yes, a lamp." || len(asked) != 1 || asked[0]["model"] != "eyes:12b" || asked[0]["options"].(map[string]any)["num_ctx"] != 32768.0 {
		t.Errorf("%q, asked with %v", said, asked)
	}
	window = 4096 // too small for a picture: Ollama may choose
	if _, asked = look(); len(asked) != 1 || asked[0]["options"].(map[string]any)["num_ctx"] != nil {
		t.Errorf("a small window: %v", asked)
	}
	busy = true
	if said, _ = look(); said != "Yes, says the laptop." {
		t.Errorf("when it can't: %q", said)
	}
	busy, r.eyes = false, ""
	if said, asked = look(); said != "Yes, says the laptop." || len(asked) > 0 {
		t.Errorf("one that doesn't see: %q %v", said, asked)
	}
}
