package main

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A long run (long_run.go) is one chat in the list, whatever it takes in steps.

func aRun(t *testing.T, a *App, group string, phases ...RunPhase) string {
	t.Helper()
	s, err := a.newRun(runReq{Title: "A harbour at dawn", Goal: "Make a harbour at dawn.", Kind: "scene", Group: group, Phases: phases})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func runNowIs(t *testing.T, a *App, id string) *LongRun {
	t.Helper()
	s, err := a.sessions.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	r := longRunOf(s)
	if r == nil {
		t.Fatalf("no run in %+v", s)
	}
	return r
}

func titlesOf(l []SessionSummary) (out []string) {
	for _, s := range l {
		out = append(out, s.Title)
	}
	return out
}

func TestALongRunIsOneChatInTheList(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	g, err := a.sessions.AddGroup("Scenes")
	if err != nil {
		t.Fatal(err)
	}
	run := aRun(t, a, g.ID, RunPhase{Name: "Plan", Of: 2}, RunPhase{ID: "parts", Name: "Parts"})
	if l := a.sessions.List(); len(l) != 1 || !l[0].Run || l[0].Steps != 0 {
		t.Errorf("a run without a step isn't one in the list: %+v", l)
	}
	during := ""
	reply := thinksThenSays("The lamp first.", "A plan in three acts.")
	reply.then = func(map[string]any) {
		r := runNowIs(t, a, run)
		during = r.Steps[0].Status + " " + r.Steps[0].Doing
		for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if st := runNowIs(t, a, run).Steps[0]; st.Model == "eyes:12b" && st.Local {
				break
			} else if time.Now().After(end) {
				t.Errorf("the light has no computer while its step is written: %+v", st)
				break
			}
		}
		if l := a.beingWritten(a.sessions.List()); len(l) != 1 || !l[0].Pending {
			t.Errorf("the run's light in the list is off while a step is written: %+v", l)
		}
	}
	o.next(reply)
	step, _ := send(chatReq{Message: "Plan it.", Model: "eyes:12b", Here: true, Group: g.ID, Step: &runStepReq{Run: run, Phase: "Plan", Title: "A plan by the lighthouse", Doing: "thinking"}})
	if during != "running thinking" {
		t.Errorf("while it was written the step was %q", during)
	}
	if step.StepOf != run || step.Title != "A plan by the lighthouse" || step.Group != "" {
		t.Errorf("the step's chat: of %q, %q, group %q", step.StepOf, step.Title, step.Group)
	}
	l := a.sessions.List()
	if len(l) != 1 || l[0].ID != run || l[0].Steps != 1 || l[0].Group != g.ID {
		t.Fatalf("the list: %+v", l)
	}
	if all := a.sessions.ListAll(); len(all) != 2 {
		t.Errorf("all chats: %v", titlesOf(all))
	}
	r := runNowIs(t, a, run)
	st := r.Steps[0]
	if st.Status != "done" || st.Phase != "plan" || st.Model != "eyes:12b" || !st.Local || st.Tokens == 0 || st.Ended == nil || st.Turns != 1 {
		t.Errorf("the step after its reply: %+v", st)
	}
	if p := r.phase("plan"); p.Began == nil || p.Ended != nil {
		t.Errorf("one of two steps done, and the phase is %+v", p)
	}
	// The step's chat goes on: its light goes on again, it isn't a new one.
	o.next(toolsSay("Better so."))
	send(chatReq{SessionID: step.ID, Message: "Make it shorter.", Model: "eyes:12b", Here: true})
	r = runNowIs(t, a, run)
	if len(r.Steps) != 1 || r.Steps[0].Turns != 2 || r.Steps[0].Status != "done" || r.Steps[0].Tokens <= st.Tokens {
		t.Errorf("after a second message: %+v", r.Steps)
	}
	// The second step of two ends the phase; one that breaks counts as over too.
	o.next(toolsReply{status: 500, err: "out of memory"})
	send(chatReq{Message: "Plan it.", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: "plan"}})
	r = runNowIs(t, a, run)
	if s := r.Steps[1]; s.Status != "failed" || s.Error == "" || s.Title != "Plan it" && s.Title != "Plan it." {
		t.Errorf("a step that broke: %+v", s)
	}
	if r.phase("plan").Ended == nil {
		t.Error("both steps are over, and the phase isn't")
	}
	// One more than was said: the phase goes on while it's written, and ends with it.
	third := toolsSay("A third plan.")
	third.then = func(map[string]any) {
		if p := runNowIs(t, a, run).phase("plan"); p.Ended != nil {
			t.Errorf("a step is at work in a phase that's over: %+v", p)
		}
	}
	o.next(third)
	send(chatReq{Message: "Once more.", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: "plan"}})
	if p := runNowIs(t, a, run).phase("plan"); p.Ended == nil {
		t.Errorf("all three steps are over, and the phase isn't: %+v", p)
	}
	now := time.Now()
	two := &LongRun{Phases: []RunPhase{{ID: "parts", Of: 2, Began: &now}}, Steps: []RunStep{{Phase: "parts", Status: "done"}, {Phase: "parts", Status: "failed"}, {Phase: "parts", Status: "running"}}}
	if two.over("parts", now); two.Phases[0].Ended != nil {
		t.Error("a step more than was said is still at work, and the phase is over")
	}
	// A phase nobody named yet is put after the others.
	o.next(toolsSay("Five notes."))
	send(chatReq{Message: "Look.", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: "Critics", Title: "Critic 1"}})
	if r = runNowIs(t, a, run); len(r.Phases) != 3 || r.Phases[2].ID != "critics" {
		t.Errorf("the phases: %+v", r.Phases)
	}
}

// A chat that goes on for something else is a step of its own there: what it did before stays where it was, with the time
// it took, and what comes now has its own.
func TestAChatThatGoesOnForSomethingElseIsAStepOfItsOwn(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	run := aRun(t, a, "")
	say := func(chat, message, phase, title string) *Session {
		o.next(toolsSay("Written."))
		s, _ := send(chatReq{SessionID: chat, Message: message, Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: phase, Title: title}})
		return s
	}
	boat := say("", "Build the boat.", "parts", "The boat, try 1")
	say(boat.ID, "It has no bow. Mend that.", "parts", "The boat, try 1") // sent back: the same step goes on
	was := runNowIs(t, a, run)
	if len(was.Steps) != 1 || was.Steps[0].Turns != 2 || was.Steps[0].From != 0 {
		t.Fatalf("sent back, it's the same step: %+v", was.Steps)
	}
	time.Sleep(20 * time.Millisecond)
	say(boat.ID, "Critics miss its lamp.", "critics", "The boat mended")
	r := runNowIs(t, a, run)
	if len(r.Steps) != 2 {
		t.Fatalf("the steps: %+v", r.Steps)
	}
	if b, _ := json.Marshal(r.Steps[0]); true {
		if w, _ := json.Marshal(was.Steps[0]); string(b) != string(w) {
			t.Errorf("what it did before has changed: %s, was %s", b, w)
		}
	}
	if s := r.Steps[1]; s.Chat != boat.ID || s.From != 4 || s.Phase != "critics" || s.Title != "The boat mended" || s.Turns != 1 || s.Status != "done" || !s.Began.After(*r.Steps[0].Ended) || s.Tokens == 0 || s.Tokens >= r.Steps[0].Tokens+s.Tokens {
		t.Errorf("and what came then: %+v", s)
	}
	// Another name in the same phase is another one too; a message that names neither, or no step at all, goes on with the last.
	say(boat.ID, "Once more.", "critics", "The boat mended again")
	say(boat.ID, "And the oars.", "", "")
	o.next(toolsSay("Written."))
	send(chatReq{SessionID: boat.ID, Message: "Thanks.", Model: "eyes:12b", Here: true})
	if r = runNowIs(t, a, run); len(r.Steps) != 3 || r.Steps[2].From != 6 || r.Steps[2].Turns != 3 || r.Steps[2].Phase != "critics" || r.Steps[1].Turns != 1 || len(r.Phases) != len(was.Phases)+1 {
		t.Errorf("after three more: %+v, phases %+v", r.Steps, r.Phases)
	}
	// It's one chat all the same: put back into the list, it's there once.
	if err := a.endRun(run, "done"); err != nil {
		t.Fatal(err)
	}
	if n, err := a.unfoldRun(run); n != 1 || err != nil {
		t.Errorf("taken apart: %d chats, %v", n, err)
	}
}

// Whoever built something mends it later in the same chat: for the run it was built in, or for another one.
func TestAChatThatIsThereGoesOnForARun(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	g, _ := a.sessions.AddGroup("Scenes")
	o.next(toolsSay("A boat."))
	boat, _ := send(chatReq{Message: "Build a boat.", Model: "eyes:12b", Here: true, Group: g.ID})
	first, second := aRun(t, a, g.ID), aRun(t, a, g.ID)
	goOn := func(run, title string) *Session {
		o.next(toolsSay("Mended."))
		s, _ := send(chatReq{SessionID: boat.ID, Message: "Mend it.", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: "mending", Title: title}})
		return s
	}
	if s := goOn(first, "The boat mended"); s.StepOf != first || s.Group != "" || s.Title != boat.Title {
		t.Errorf("the chat went on for a run: of %q, group %q, %q", s.StepOf, s.Group, s.Title)
	}
	if s := goOn(second, "The boat once more"); s.StepOf != first {
		t.Errorf("a step of one run became another's: %q", s.StepOf)
	}
	for id, title := range map[string]string{first: "The boat mended", second: "The boat once more"} {
		if r := runNowIs(t, a, id); len(r.Steps) != 1 || r.Steps[0].Chat != boat.ID || r.Steps[0].Title != title || r.Steps[0].Status != "done" || r.Steps[0].Turns != 1 {
			t.Errorf("%s: %+v", title, r.Steps)
		}
	}
	if l := a.sessions.List(); len(l) != 2 {
		t.Errorf("the list: %v", titlesOf(l))
	}
	if _, err := a.gens.Start(chatReq{SessionID: first, Message: "Go on.", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: second}}); err == nil {
		t.Error("a run became a step of another one")
	}
	// It goes with the run it's a step of, and with no other.
	if err := a.deleteChat(second); err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.Get(boat.ID); err != nil {
		t.Error("deleting a run took another one's step")
	}
	if err := a.deleteChat(first); err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.Get(boat.ID); err == nil {
		t.Error("the run is deleted, and its step is still there")
	}
}

func TestARunThatEndedTakesNoMoreSteps(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	run := aRun(t, a, "")
	started, stop := make(chan struct{}), make(chan struct{})
	reply := toolsSay("Too late.")
	reply.then = func(map[string]any) { close(started); <-stop }
	o.next(reply)
	gen, err := a.gens.Start(chatReq{Message: "Build it.", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: "parts", Title: "The boat"}})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if now := a.runNow(run); now[gen.sessionID].Doing != "reading" {
		t.Errorf("before its first word it's at %+v", now)
	}
	if err := a.stopRun(run); err != nil {
		t.Fatal(err)
	}
	close(stop)
	waitSaved(t, a, gen)
	r := runNowIs(t, a, run)
	if r.State != "stopped" || r.Ended == nil || r.Steps[0].Status != "stopped" {
		t.Errorf("stopped: %+v", r)
	}
	before := len(a.sessions.ListAll())
	if _, err := a.gens.Start(chatReq{Message: "One more.", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: "parts"}}); !errors.Is(err, errRunOver) {
		t.Errorf("a step after the end: %v", err)
	}
	if n := len(a.sessions.ListAll()); n != before {
		t.Errorf("the refused step left a chat: %d, then %d", before, n)
	}
	if err := a.stopRun(run); !errors.Is(err, errRunOver) {
		t.Errorf("stopped twice: %v", err)
	}
	plain := saveChat(t, a.sessions, "plain", "hello")
	for what, id := range map[string]string{"a chat that's no run": plain.ID, "none at all": "abcdefabcdef"} {
		if _, err := a.gens.Start(chatReq{Message: "x", Model: "eyes:12b", Here: true, Step: &runStepReq{Run: id}}); err == nil {
			t.Errorf("%s took a step", what)
		}
	}
}

func TestAStepThatWasCutOffSaysSo(t *testing.T) {
	a, srv, _, _ := chatServer(t)
	run := aRun(t, a, "")
	cut := saveChat(t, a.sessions, "cut", "build")
	cut.StepOf = run
	cut.Messages = append(cut.Messages, SessionMessage{Role: "assistant", Status: "pending", GenID: "gone"})
	done := saveChat(t, a.sessions, "done", "build")
	done.StepOf = run
	done.Messages = append(done.Messages, SessionMessage{Role: "assistant", Content: "Here.", Tokens: 9, At: time.Now()})
	for _, s := range []*Session{cut, done} {
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-time.Minute)
	if err := a.changeRun(run, func(r *LongRun, _ *SessionMessage) error {
		for _, s := range []*Session{cut, done} {
			r.Steps = append(r.Steps, RunStep{Chat: s.ID, Phase: "parts", Title: s.Title, Status: "running", Began: long})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var got Session
	if code, _, b := call(t, srv, "GET", "/api/sessions/"+run, nil, true); code != 200 || json.Unmarshal(b, &got) != nil || longRunOf(&got) == nil {
		t.Fatalf("%d %s", code, b)
	}
	r := longRunOf(&got)
	if r.Steps[0].Status != "failed" || !strings.Contains(r.Steps[0].Error, "closed") {
		t.Errorf("cut off: %+v", r.Steps[0])
	}
	if _, _, b := call(t, srv, "GET", "/api/sessions/"+done.ID, nil, true); !strings.Contains(string(b), `"run_title":"A harbour at dawn"`) {
		t.Errorf("a step's chat doesn't say what it's a step of: %s", b)
	}
	if r.Steps[1].Status != "done" || r.Steps[1].Tokens != 9 {
		t.Errorf("finished just before Chimera ended: %+v", r.Steps[1])
	}
}

func TestChatsPutIntoOneAndTakenApartAgain(t *testing.T) {
	a := &App{sessions: NewSessionStore(t.TempDir())}
	a.gens = NewGenManager(a)
	a.dataDir = t.TempDir()
	g, _ := a.sessions.AddGroup("Tests")
	at := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	var ids []string
	for i, name := range []string{"Myths: the hall", "Myths: the boat", "Myths: a critic", "Something else"} {
		s := saveChat(t, a.sessions, name, "make it", "Made: "+name)
		s.Created, s.Group = at.Add(time.Duration(i)*time.Minute), g.ID
		s.Messages[1].At, s.Messages[1].Device, s.Messages[1].Model, s.Messages[1].Tokens = s.Created.Add(30*time.Second), "Attic", "gemma4:12b", 100
		if i == 1 {
			s.Messages[1].Status, s.Messages[1].Error = "error", "it broke"
		}
		if err := a.sessions.SaveAt(s, s.Created.Add(30*time.Second)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	whole, _ := os.ReadFile(a.sessions.path(ids[0]))
	req := foldReq{runReq: runReq{Title: "Three myths", Group: g.ID, Phases: []RunPhase{{ID: "parts", Name: "Parts"}, {ID: "never", Name: "Never"}, {ID: "critics", Name: "Critics"}}}}
	req.Steps = []foldStep{{Chat: ids[2], Phase: "critics", Title: "a critic"}, {Chat: ids[1], Phase: "parts", Title: "the boat"}, {Chat: ids[0], Phase: "parts", Title: "the hall"}, {Chat: ids[0], Phase: "critics", Title: "named twice"}}
	run, n, err := a.foldRun(req)
	if err != nil || n != 3 {
		t.Fatalf("%d, %v", n, err)
	}
	l := a.sessions.List()
	if len(l) != 2 || l[0].Title != "Something else" || l[1].Title != "Three myths" || l[1].Steps != 3 {
		t.Fatalf("the list, by when they were: %+v", l)
	}
	r := runNowIs(t, a, run.ID)
	if r.State != "done" || !r.Folded || !r.Began.Equal(at) || len(r.Phases) != 2 || r.Phases[0].Of != 2 {
		t.Errorf("the run: %+v", r)
	}
	if got := []string{r.Steps[0].Title, r.Steps[1].Title, r.Steps[2].Title}; !slices.Equal(got, []string{"the hall", "the boat", "a critic"}) {
		t.Errorf("its steps, in the order they were: %v", got)
	}
	if s := r.Steps[1]; s.Status != "failed" || s.Device != "Attic" || s.Tokens != 100 {
		t.Errorf("one that had broken: %+v", s)
	}
	// Found by what a step says.
	if f := a.sessions.Search("made: myths: the boat"); len(f) != 1 || f[0].ID != run.ID || !strings.Contains(f[0].Snippet, "Myths: the boat") {
		t.Errorf("a search for a step's words: %+v", f)
	}
	// Neither a step nor a run goes into another one.
	again := req
	again.Steps = append(slices.Clone(req.Steps[:1]), req.Steps[0])
	again.Steps[1].Chat = run.ID
	if _, _, err := a.foldRun(again); err == nil {
		t.Error("a run, and a run's step, were put into another run")
	}
	if n, err := a.unfoldRun(run.ID); err != nil || n != 3 {
		t.Fatalf("apart again: %d, %v", n, err)
	}
	if l = a.sessions.List(); len(l) != 4 || l[3].Group != g.ID {
		t.Fatalf("the list after: %+v", l)
	}
	if now, _ := os.ReadFile(a.sessions.path(ids[0])); string(now) != string(whole) {
		t.Errorf("a chat isn't as it was:\n%s\n%s", whole, now)
	}
}

func TestDeletingARunTakesItsSteps(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	run := aRun(t, a, "")
	s := saveChat(t, a.sessions, "step", "x", "y")
	other := saveChat(t, a.sessions, "other", "x", "y")
	if _, err := a.sessions.Edit(s.ID, func(c *Session) { c.StepOf = run }); err != nil {
		t.Fatal(err)
	}
	if err := a.changeRun(run, func(r *LongRun, _ *SessionMessage) error {
		r.Steps = []RunStep{{Chat: s.ID, Status: "done"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.deleteChat(run); err != nil {
		t.Fatal(err)
	}
	if l := a.sessions.ListAll(); len(l) != 1 || l[0].ID != other.ID {
		t.Errorf("left: %v", titlesOf(l))
	}
}

// What the steps of runs are shown and make has one place in Documents/Chimera: each beside your chats' folders, one night
// of runs left 4,300 there (Dec 28 2026). And no step's model reads in its folder's path what the run is about.
func TestTheStepsOfRunsHaveOnePlaceForTheirFolders(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	chimera := filepath.Join(os.Getenv("HOME"), "Documents", "Chimera")
	if err := os.MkdirAll(filepath.Dir(chimera), 0o755); err != nil {
		t.Fatal(err)
	}
	run := aRun(t, a, "", RunPhase{Name: "Look"})
	look := func(step *runStepReq, side int) *Session {
		t.Helper()
		pic := pngOf(t, cutout(side, side))
		o.next(toolsSay("The left one."))
		s, _ := send(chatReq{Message: "Which light", Model: "eyes:12b", Here: true, Thinking: "off", Step: step, Attachments: []chatAttachment{{Upload: stage(t, a.uploadDir(), pic), Path: "A.png"}}})
		if got := words(t, s.Folder, "A.png"); got != string(pic) || s.Messages[0].AttachedIn != s.Folder {
			t.Errorf("the picture of %d isn't the one in %s, or its message says %s", side, s.Folder, s.Messages[0].AttachedIn)
		}
		return s
	}
	light := &runStepReq{Run: run, Phase: "Look", Title: "Which light"}
	steps := filepath.Join(chimera, runsFolder, run)
	for i, want := range []string{"Which light", "Which light 2"} {
		if s := look(light, 8+i); s.Folder != filepath.Join(steps, want) {
			t.Errorf("step %d has %s, want %s in %s", i+1, s.Folder, want, steps)
		}
	}
	_, bodies, _ := o.got()
	for _, b := range bodies {
		if strings.Contains(strings.ToLower(b), "harbour") {
			t.Errorf("the model was told the run's title: %s", shortened1500(b))
		}
	}
	// One whose model writes a file has its folder there too.
	o.next(callsTool("write_file", `{"path":"notes.txt","content":"Five notes."}`), toolsSay("I wrote them down."))
	if s, _ := send(chatReq{Message: "Write five notes into notes.txt", Model: "eyes:12b", Here: true, ToolsOn: true, Step: &runStepReq{Run: run, Phase: "Look", Title: "Notes"}}); s.Folder != filepath.Join(steps, "Notes") || words(t, s.Folder, "notes.txt") != "Five notes." {
		t.Errorf("the notes are in %s: %s", s.Folder, words(t, s.Folder, "notes.txt"))
	}
	// A chat of your own, and what the run made, have theirs where they always were.
	if s := look(nil, 12); s.Folder != filepath.Join(chimera, "Which light") {
		t.Errorf("a chat that's no step has %s", s.Folder)
	}
	if err := a.runBrings(t.Context(), run, runBrought{Folder: madeFolder(t, "a harbour")}); err != nil || words(t, chimera, "A harbour at dawn", "index.html") != "a harbour" {
		t.Errorf("what the run made: %v", err)
	}
	var got []string
	in, _ := os.ReadDir(chimera)
	for _, e := range in {
		got = append(got, e.Name())
	}
	if want := []string{"A harbour at dawn", runsFolder, "Which light"}; !slices.Equal(got, want) {
		t.Errorf("Documents/Chimera holds %q, want %q", got, want)
	}
}

func TestAPhaseTakesAboutAsLongAsLastTime(t *testing.T) {
	a := &App{sessions: NewSessionStore(t.TempDir()), dataDir: t.TempDir()}
	a.gens = NewGenManager(a)
	for _, mins := range []int{20, 30, 5, 6, 7, 8} { // the first of six is forgotten, and one odd one changes little
		id := aRun(t, a, "", RunPhase{ID: "plan", Name: "Plan"})
		if err := a.changeRun(id, func(r *LongRun, _ *SessionMessage) error {
			began := time.Now().Add(-time.Duration(mins) * time.Minute)
			r.Phases[0].Began = &began
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := a.endRun(id, "done"); err != nil {
			t.Fatal(err)
		}
	}
	r := runNowIs(t, a, aRun(t, a, "", RunPhase{ID: "plan", Name: "Plan"}, RunPhase{ID: "new", Name: "New"}))
	if got := r.Phases[0].Usual; got < 6.9*60 || got > 7.1*60 {
		t.Errorf("usually %.0f s", got)
	}
	if r.Phases[1].Usual != 0 {
		t.Errorf("a phase that's new takes usually %.0f s", r.Phases[1].Usual)
	}
	stopped := aRun(t, a, "", RunPhase{ID: "plan", Name: "Plan"})
	_ = a.changeRun(stopped, func(r *LongRun, _ *SessionMessage) error {
		r.begin("plan", "", time.Now())
		return nil
	})
	if err := a.stopRun(stopped); err != nil {
		t.Fatal(err)
	}
	if got := runNowIs(t, a, aRun(t, a, "", RunPhase{ID: "plan", Name: "Plan"})).Phases[0].Usual; got < 6.9*60 {
		t.Errorf("a run that was stopped says how long one takes: %.0f s", got)
	}
}

func TestWhatARunsStepsAreAtNow(t *testing.T) {
	a := &App{}
	a.gens = NewGenManager(a)
	at := func(chat, run string, fn func(gen *generation)) {
		gen := &generation{id: chat, sessionID: chat, run: run, status: "running"}
		fn(gen)
		a.gens.gens[chat] = gen
	}
	at("reads", "r", func(*generation) {})
	at("thinks", "r", func(gen *generation) { gen.thinking.WriteString("The lamp\n first.") })
	at("writes", "r", func(gen *generation) {
		gen.thinking.WriteString("Done with that.")
		gen.content.WriteString(strings.Repeat("a", 200) + " and the boat")
	})
	at("draws", "r", func(gen *generation) { gen.plugin, gen.statusMsg = "paints", "Loading the model" })
	at("over", "r", func(gen *generation) { gen.final = &genEvent{} })
	at("another's", "s", func(*generation) {})
	got := a.runNow("r")
	want := map[string]stepNow{"reads": {Doing: "reading"}, "thinks": {Doing: "thinking", Tokens: 4, Says: "The lamp first."}, "draws": {What: "Loading the model"},
		"writes": {Doing: "writing", Tokens: 57, Says: strings.Repeat("a", 147) + " and the boat"}}
	if !maps.Equal(got, want) {
		t.Errorf("%+v\nwant %+v", got, want)
	}
}

func TestTheRunsDoors(t *testing.T) {
	a, srv, plain, _ := chatServer(t)
	code, _, b := call(t, srv, "POST", "/api/runs", map[string]any{"title": "Two scenes", "phases": []map[string]any{{"name": "Plan", "of": 3}}}, true)
	var made struct{ ID string }
	if json.Unmarshal(b, &made); code != 200 || made.ID == "" {
		t.Fatalf("%d %s", code, b)
	}
	if code, _, b = call(t, srv, "PATCH", "/api/runs/"+made.ID, map[string]any{"phase": "parts", "name": "Parts", "of": 12, "says": "Round 2 of 5", "text": "Both are done."}, true); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	r := runNowIs(t, a, made.ID)
	if len(r.Phases) != 2 || r.Phases[1].Name != "Parts" || r.Phases[1].Of != 12 || r.Phases[1].Began == nil || r.Says != "Round 2 of 5" {
		t.Errorf("%+v", r)
	}
	if s, _ := a.sessions.Get(made.ID); s.Messages[1].Content != "Both are done." || s.Messages[0].Content != "Two scenes" {
		t.Errorf("%+v", s.Messages)
	}
	if code, _, b = call(t, srv, "PATCH", "/api/runs/"+made.ID, map[string]any{"step": map[string]string{"chat": "nope", "says": "x"}}, true); code != 409 {
		t.Errorf("a step it doesn't have: %d %s", code, b)
	}
	if code, _, b = call(t, srv, "PATCH", "/api/runs/"+plain.ID, map[string]any{"says": "x"}, true); code != 404 {
		t.Errorf("a chat that's no run: %d %s", code, b)
	}
	if code, _, b = call(t, srv, "GET", "/api/runs/"+made.ID+"/now", nil, true); code != 200 || !strings.Contains(string(b), `"steps":{}`) {
		t.Errorf("now: %d %s", code, b)
	}
	if code, _, b = call(t, srv, "POST", "/api/runs/"+made.ID+"/unfold", nil, true); code != 409 || !strings.Contains(string(b), "still going") {
		t.Errorf("taken apart while it goes on: %d %s", code, b)
	}
	if code, _, b = call(t, srv, "PATCH", "/api/runs/"+made.ID, map[string]any{"state": "done"}, true); code != 200 || runNowIs(t, a, made.ID).State != "done" {
		t.Errorf("done: %d %s", code, b)
	}
	for _, body := range []map[string]any{{"session_id": made.ID, "regenerate": true}, {"session_id": made.ID, "edit_at": 0, "message": "Three scenes"}} { // either would take the run out of its chat
		if code, _, b = call(t, srv, "POST", "/api/chat", body, true); code == 200 || !strings.Contains(string(b), "holds a run") || runNowIs(t, a, made.ID) == nil {
			t.Errorf("%v: %d %s", body, code, b)
		}
	}
	for path, body := range map[string]any{"/api/runs": map[string]any{"title": " "}, "/api/runs/fold": map[string]any{"title": "x"}} {
		if code, _, b = call(t, srv, "POST", path, body, true); code != 409 {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
	if code, _, _ = call(t, srv, "POST", "/api/runs", map[string]any{"title": "x"}, false); code != 403 {
		t.Errorf("without the header: %d", code)
	}
}

// The log of a prompt, and of what was written again only what changed (testdata/web_run_log_test.js, web/run-log.js).
func TestTheLogOfAPrompt(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	if out, err := exec.Command(node, "testdata/web_run_log_test.js").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The block draws a run's record as Chimera writes it (testdata/web_long_run_test.js, web/long-run.js).
func TestTheCardOfALongRun(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	at := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	min := func(m float64) *time.Time { x := at.Add(time.Duration(m * float64(time.Minute))); return &x }
	step := func(chat, phase, title, device, status string, from, to float64) RunStep {
		s := RunStep{Chat: chat, Phase: phase, Title: title, Device: device, Model: "gemma4:12b", Status: status, Began: *min(from), Tokens: 100}
		if to > 0 {
			s.Ended = min(to)
		}
		return s
	}
	r := LongRun{Kind: "scene", State: "working", Began: at, Says: "Round 2 of 5",
		Phases: []RunPhase{{ID: "plan", Name: "Plan", Of: 2, Began: min(0), Ended: min(4)}, {ID: "parts", Name: "Parts & <more>", Of: 6, Began: min(4), Usual: 900}, {ID: "light", Name: "Light", Usual: 540}, {ID: "new", Name: "New"}},
		Steps: []RunStep{step("a1", "plan", "A plan", "Studio", "done", 0, 2), step("a2", "plan", "Another", "Attic", "failed", 0, 4), step("b1", "parts", "The boat", "Attic", "done", 4, 6),
			step("b2", "parts", "The pier", "Studio", "done", 4, 8), step("b3", "parts", "The <b>lamp</b>", "Attic", "running", 8, 0), step("b4", "parts", "The gull", "Studio", "stopped", 8, 9)}}
	r.Steps[0].Local, r.Steps[3].Local = true, true
	f := filepath.Join(t.TempDir(), "run.json")
	b, _ := json.Marshal(map[string]any{"run": r, "now": min(10).UnixMilli()})
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "testdata/web_long_run_test.js", f).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}
