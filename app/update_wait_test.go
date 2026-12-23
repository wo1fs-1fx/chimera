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
	"strings"
	"testing"
	"time"
)

// waitRig is a computer that's in no network, with an update in its store: its new build is a script that
// can say which build it is and stand in for the finisher.
type waitRig struct {
	*updateRig
	a *App
	u *Updater
}

func newWaitRig(t *testing.T) *waitRig {
	r := &waitRig{updateRig: newUpdateRig(t)}
	r.a = r.app(t, stampA)
	r.u = r.a.updates
	prog := []byte(strings.Replace(scriptChimera("1.3.1", stampB), "\n", `
d=$(dirname "$0")
if [ "$1" = --finish-update ]; then
  echo x >> "$d/../finishers"
  touch "$d/up"
  while [ -f "$2" ] && [ ! -f "$d/go" ]; do sleep 0.02; done
  [ -f "$d/../dies" ] || rm -f "$d/up"
fi
`, 1))
	from := writeUpdate(t, r.key, testManifest(stampB, map[string]updatePlatform{updateHere: oneProgram("chimera", prog)}), prog)
	if _, err := r.u.store.add(from, "1.3.0", stampA); err != nil {
		t.Fatal(err)
	}
	return r
}

// left is what lies beside the program.
func (r *waitRig) left() []string {
	var out []string
	entries, _ := os.ReadDir(filepath.Dir(r.u.runs().Place))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".Chimera-update-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func (r *waitRig) press(t *testing.T) {
	t.Helper()
	if err := r.u.Install(); err != nil {
		t.Fatal(err)
	}
}

func (r *waitRig) waits(t *testing.T, for_ string) {
	t.Helper()
	eventually(t, "waiting for "+for_, func() bool {
		st := r.status(r.a)
		return st.State == updWaiting && strings.Contains(strings.Join(st.Waiting, "; "), for_)
	})
}

func (r *waitRig) quits(t *testing.T) *swapPlan {
	t.Helper()
	select {
	case <-r.a.quit:
	case <-time.After(30 * time.Second):
		t.Fatalf("Chimera didn't quit; the update is at %+v", r.status(r.a))
	}
	if r.a.quitWhy != "update" {
		t.Errorf("it quit because %q", r.a.quitWhy)
	}
	p, err := readSwapPlan(planPath(realDir(r.a.dataDir)))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// hears is what the window's program is told next. (The update is put together before it's asked, which takes
// a while on a busy computer.)
func hears(t *testing.T, line *lineRig) shellSays {
	t.Helper()
	select {
	case m := <-line.lines:
		return m
	case <-time.After(30 * time.Second):
		t.Fatal("the window heard nothing")
		return shellSays{}
	}
}

func (r *waitRig) stays(t *testing.T) {
	t.Helper()
	time.Sleep(150 * time.Millisecond)
	select {
	case <-r.a.quit:
		t.Fatal("Chimera quit in the middle of something")
	default:
	}
}

func TestAnUpdateWaitsForWhatsGoingOn(t *testing.T) {
	r := newWaitRig(t)
	first := r.a.underWay("a model is being downloaded")
	second := r.a.underWay("a chat is being compacted")
	r.press(t)
	r.waits(t, "a model is being downloaded; a chat is being compacted")
	r.stays(t)
	if row := r.u.view(nil).Mine; row == nil || row.Words != "Waiting: a model is being downloaded and 1 more" || !strings.Contains(row.Tip, "a chat is being compacted") || row.Press != "cancel" {
		t.Errorf("its row: %+v", row)
	}
	first()
	r.waits(t, "a chat is being compacted")
	r.stays(t)
	second()
	p := r.quits(t)
	place := r.u.runs().Place
	if p.Place != place || p.From != stampA || p.To != stampB || p.PID != os.Getpid() || p.Lending || p.Hidden || p.How != runsPlain || p.Step != stepReady {
		t.Errorf("the plan: %+v", p)
	}
	if p.at(place) != "old" || p.at(p.build("new")) != "new" || !fileExists(p.in("go")) {
		t.Errorf("what lies ready: %q in place, %q beside it", p.at(place), p.at(p.build("new")))
	}
	if fi, err := os.Stat(p.Stage); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("its folder: %v %v", fi, err)
	}
	if st := r.status(r.a); st.State != updRestarting {
		t.Errorf("at the end it's %q", st.State)
	}
	if err := r.u.Install(); err == nil { // too late for anything
		r.u.callOff()
	}
	if st := r.status(r.a); st.State != updRestarting {
		t.Errorf("called off after it had begun: %q", st.State)
	}
}

func TestLendingStopsForAnUpdateAndGoesOn(t *testing.T) {
	r := newWaitRig(t)
	ollama := slowOllama(t)
	r.a.ollama.SetURL(ollama.URL)
	r.a.sys = SysInfo{OS: "linux", RAMGB: 64}
	r.join(t, r.a, "FX2")
	n := r.a.node
	r.a.ollama.check()
	if err := n.Connect(); err != nil {
		t.Fatal(err)
	}
	lends := func() bool { l, d := n.Lending(); return l && !d }

	// The person's own work comes first, and lending goes on beside it.
	mine := r.a.underWay("something of mine")
	r.press(t)
	r.waits(t, "something of mine")
	if !lends() || r.u.holding() {
		t.Fatal("it stopped lending though the update can't go yet")
	}
	// Then what it's working on for others: it finishes that and takes no more.
	_, cancel := context.WithCancel(context.Background())
	n.mu.Lock()
	n.running["s1"] = &runningStep{ID: "s1", RequesterDevice: "FX3", cancel: cancel, Started: time.Now()}
	n.mu.Unlock()
	mine()
	r.waits(t, "it's working for FX3")
	eventually(t, "it takes no more work", func() bool { _, draining := n.Lending(); return draining && r.u.holding() })
	if v := r.a.workNow(); !v.Lending {
		t.Error("a newer copy would be told that it wasn't lending")
	}
	n.autoHelp(r.a.config(), true) // a long task of its owner's would switch it on again
	time.Sleep(50 * time.Millisecond)
	if lends() {
		t.Error("it switched lending on again by itself")
	}
	r.stays(t)
	// Now its person starts something: lending goes on meanwhile.
	again := r.a.underWay("something new of mine")
	r.waits(t, "something new of mine")
	eventually(t, "it lends again", lends)
	again()
	eventually(t, "it finishes up again", func() bool { _, d := n.Lending(); return d && r.u.holding() })
	n.mu.Lock()
	delete(n.running, "s1")
	n.lending, n.draining = false, false // (what the end of the last step does)
	n.mu.Unlock()
	if p := r.quits(t); !p.Lending {
		t.Error("the new build wouldn't lend")
	}
}

func TestLendingSwitchedOnByHandHoldsAnUpdateUp(t *testing.T) {
	r := newWaitRig(t)
	ollama := slowOllama(t)
	r.a.ollama.SetURL(ollama.URL)
	r.a.sys = SysInfo{OS: "linux", RAMGB: 64}
	r.join(t, r.a, "FX2")
	n := r.a.node
	r.a.ollama.check()
	if err := n.Connect(); err != nil {
		t.Fatal(err)
	}
	_, cancel := context.WithCancel(context.Background())
	n.mu.Lock()
	n.running["s1"] = &runningStep{ID: "s1", RequesterDevice: "FX3", cancel: cancel, Started: time.Now()}
	n.mu.Unlock()
	r.press(t)
	r.waits(t, "it's working for FX3")
	eventually(t, "it finishes up", func() bool { _, d := n.Lending(); return d })
	n.byHand()
	if err := n.Connect(); err != nil {
		t.Fatal(err)
	}
	r.waits(t, "lending was switched on again")
	if l, d := n.Lending(); !l || d {
		t.Error("the person switched it on, and it's off again")
	}
	eventually(t, "it tries again later", func() bool { _, d := n.Lending(); return d })
	n.mu.Lock()
	delete(n.running, "s1")
	n.lending, n.draining = false, false
	n.mu.Unlock()
	if p := r.quits(t); !p.Lending {
		t.Error("the new build wouldn't lend")
	}
}

func TestTheWindowIsAskedBeforeAnUpdateClosesIt(t *testing.T) {
	r := newWaitRig(t)
	line := newLineRig(t)
	r.a.shell = line.shellLine
	answer := func(words string) {
		t.Helper()
		if m := hears(t, line); m.Type != "updating" {
			t.Fatalf("the window hears %+v", m)
		}
		fmt.Fprintln(line.in, "updating "+words)
	}
	// The network's host asked for it: nobody here is disturbed.
	r.u.begin(updateJob{order: "o7", built: stampB})
	answer(`{"lost":"code you changed by hand","front":true,"idle":900}`)
	r.waits(t, "code you changed by hand")
	answer(`{"lost":"","front":true,"idle":12}`)
	r.waits(t, "someone is using it")
	answer(`not json`)
	r.waits(t, "its window doesn't answer")
	r.stays(t)
	if fileExists(planPath(realDir(r.a.dataDir))) {
		t.Error("there's a plan already")
	}
	fmt.Fprintln(line.in, "hidden")
	answer(`{"lost":"","front":true,"full":true,"idle":61}`)
	p := r.quits(t)
	if p.Window != os.Getppid() || !p.Hidden || p.Behind || !p.Full || p.Order != "o7" {
		t.Errorf("the plan: %+v", p)
	}
}

func TestPressedHereTheWindowIsClosedAtOnce(t *testing.T) {
	r := newWaitRig(t)
	line := newLineRig(t)
	r.a.shell = line.shellLine
	r.press(t)
	if m := hears(t, line); m.Type != "updating" {
		t.Fatalf("the window hears %+v", m)
	}
	fmt.Fprintln(line.in, `updating {"front":true,"idle":0.5}`)
	if p := r.quits(t); p.Behind || p.Hidden || p.Full {
		t.Errorf("the plan: %+v", p)
	}
}

// The finisher is there when it's started, and gone when it's needed: without it nobody would bring Chimera back.
func TestWithoutItsFinisherChimeraDoesntQuit(t *testing.T) {
	r := newWaitRig(t)
	dies := filepath.Join(filepath.Dir(r.u.runs().Place), "dies")
	if err := os.WriteFile(dies, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.press(t)
	eventually(t, "it hears that nobody takes over", func() bool { return r.status(r.a).State == updFailed })
	if st := r.status(r.a); !strings.Contains(st.Error, "couldn't take over") {
		t.Errorf("it says %q", st.Error)
	}
	r.stays(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	rec := httptest.NewRecorder()
	r.u.doorway(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })).ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "POST", "/api/chat", nil))
	if rec.Code != 204 {
		t.Errorf("the door is still shut: %d", rec.Code)
	}
	eventually(t, "nothing of it is left", func() bool {
		return len(r.left()) == 0 && !fileExists(planPath(realDir(r.a.dataDir))) && !r.u.holding()
	})
	// Tried again with one that lives, it goes.
	_ = os.Remove(dies)
	r.press(t)
	r.quits(t)
}

// What was pressed some time ago waits for a pause: whoever pressed it may be in the middle of a word by now, and
// what's typed while the window is away goes to whatever lies behind it.
func TestPressedAWhileAgoAnUpdateWaitsForAPause(t *testing.T) {
	r := newWaitRig(t)
	line := newLineRig(t)
	r.a.shell = line.shellLine
	r.u.begin(updateJob{order: pressedHere + "all", built: stampB, hand: true, pressed: time.Now().Add(-5 * time.Minute)})
	hears(t, line)
	fmt.Fprintln(line.in, `updating {"front":true,"idle":0.4}`)
	r.waits(t, "someone is using it")
	r.stays(t)
	hears(t, line)
	fmt.Fprintln(line.in, `updating {"front":true,"idle":3.2}`)
	if p := r.quits(t); p.Behind {
		t.Errorf("the plan: %+v", p)
	}
}

// The window closes with Chimera, and its page leaves what was typed in it as it hears so: that gets through
// the shut door, and Chimera is there until it has come, though never for long.
func TestAWindowsLastWordsGetThrough(t *testing.T) {
	r := newWaitRig(t)
	line := newLineRig(t)
	r.a.shell = line.shellLine
	got := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+windowLeaves, func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		got <- string(b)
	})
	srv := httptest.NewServer(r.u.doorway(mux))
	defer srv.Close()
	leaves := func() {
		if resp, err := http.Post(srv.URL+windowLeaves, "application/json", strings.NewReader("half a message")); err == nil {
			resp.Body.Close()
		}
	}
	waits := func() time.Duration { at := time.Now(); r.u.lastWords(); return time.Since(at) }

	r.press(t)
	hears(t, line)
	fmt.Fprintln(line.in, `updating {}`)
	r.quits(t)
	if !r.u.shut(0) {
		t.Fatal("the door")
	}
	go func() { time.Sleep(200 * time.Millisecond); leaves() }()
	if d := waits(); d < 150*time.Millisecond || d > windowWaitMost {
		t.Errorf("Chimera was there for %v", d)
	}
	select {
	case words := <-got:
		if words != "half a message" {
			t.Errorf("it left %q", words)
		}
	default:
		t.Error("the words didn't get through")
	}
	if d := waits(); d < windowWaitMost || d > 5*time.Second { // a page that says nothing
		t.Errorf("without a word it waited %v", d)
	}
	// A newer copy that was opened takes its place the same way. When its person quits it, nothing is waited for,
	// nor when there's no window, or it has gone.
	r.a.quitWhy = "newer"
	leaves()
	if d := waits(); d > windowWaitMost/2 {
		t.Errorf("the words had come already, and it waited %v", d)
	}
	r.a.quitWhy = "asked"
	if d := waits(); d > windowWaitMost/2 {
		t.Errorf("quit by its person, it waited %v", d)
	}
	r.a.quitWhy = "update"
	time.AfterFunc(100*time.Millisecond, func() { line.in.Close() })
	if d := waits(); d > windowWaitMost/2+100*time.Millisecond {
		t.Errorf("for a window that has gone it waited %v", d)
	}
	if d := waits(); d > windowWaitMost/2 {
		t.Errorf("without a window it waited %v", d)
	}
}

func TestSomethingStartedInTheLastMomentIsntCutOff(t *testing.T) {
	r := newWaitRig(t)
	started, finish := make(chan bool, 1), make(chan bool)
	n := 0
	h := r.u.doorway(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/api/chat" {
			started <- true
			<-finish
		}
		n++
		io.WriteString(w, "saved")
	}))
	ask := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	// A message is on its way in when the update would go.
	go ask("POST", "/api/chat")
	<-started
	r.press(t)
	r.waits(t, "something is being saved")
	r.stays(t)
	if w := ask("GET", "/api/state"); w.Code != 200 {
		t.Error("nothing can be looked at meanwhile")
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(r.u.runs().Place), "finishers")); len(b) == 0 {
		t.Error("the finisher wasn't there yet: this wasn't the last moment")
	}
	close(finish)
	p := r.quits(t)
	// From then on nothing that would change something gets in, and what comes is told so.
	if !r.u.shut(0) {
		t.Fatal("the door")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/chat", nil).WithContext(ctx))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "restarting for an update") {
		t.Errorf("a message after that: %d %s", w.Code, w.Body)
	}
	if p.at(p.Place) != "old" {
		t.Error("the program was touched")
	}
}

func TestAFinisherThatDoesntComeStopsNothing(t *testing.T) {
	r := newUpdateRig(t)
	a := r.app(t, stampA)
	r.put(t, a, stampB) // its new build only says which one it is: as a finisher it ends at once
	if err := a.updates.Install(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it gives up", func() bool { return r.status(a).State == updFailed })
	if st := r.status(a); !strings.Contains(st.Error, "couldn't take over: it ended at once") {
		t.Errorf("why: %q", st.Error)
	}
	select {
	case <-a.quit:
		t.Error("Chimera quit")
	default:
	}
	if left, _ := os.ReadDir(filepath.Dir(a.updates.runs().Place)); len(left) != 1 {
		t.Errorf("%d things lie beside the program", len(left)-1)
	}
	if a.updates.holding() || fileExists(planPath(realDir(a.dataDir))) {
		t.Error("it isn't as before")
	}
}

func TestTheHostGoesLast(t *testing.T) {
	r := newUpdateRig(t)
	fx2, old := r.app(t, stampA), r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.join(t, old, "FX1")
	defer fx2.underWay("something")()
	stopped := r.host.underWay("something here") // so that the host goes no further than waiting
	defer stopped()
	// FX1 runs 1.2.0: it says nothing of updates.
	h12 := func() {
		c, _ := old.node.client()
		if _, err := c.beat(context.Background(), "/v1/heartbeat", heartbeatReq{Name: "FX1", AppVersion: "1.2.0", Platform: updateHere, Can: []string{"think", "no_shift", "images"}}, "", &NetSnapshot{}); err != nil {
			t.Fatal(err)
		}
	}
	h12()
	r.put(t, r.host, stampB)
	r.beat(r.host)
	hold := make(chan bool)
	slow := func(w http.ResponseWriter, q *http.Request, next http.Handler) {
		if strings.HasPrefix(q.URL.Path, "/v1/update/files/") {
			<-hold
		}
		next.ServeHTTP(w, q)
	}
	r.between.Store(&slow)
	view := func() UpdatesView {
		r.beat(r.host)
		r.host.node.mu.Lock()
		defer r.host.node.mu.Unlock()
		return r.host.updates.view(r.host.node.snap)
	}
	id := func(a *App) string { return a.config().DeviceID }
	v := view()
	if v.All != 2 || v.Ready == nil || v.Ready.Built != stampB || v.Mine == nil || v.Mine.Press != "update" {
		t.Fatalf("before: %+v", v)
	}
	if row := v.Rows[id(old)]; row.Words != "Update this one by hand once" || row.Press != "" || !strings.Contains(row.Tip, "Its Chimera 1.2.0 doesn't take updates over the network yet") {
		t.Errorf("a 1.2.0 computer's row: %+v", row)
	}
	pressed := time.Now()
	if n, err := r.host.updates.Send(nil, true); n != 2 || err != nil {
		t.Fatalf("asked %d: %v", n, err)
	}
	asked := time.Now()
	r.beat(r.host)
	r.beat(fx2)
	eventually(t, "FX2 fetches it", func() bool { return r.seen.count("GET /v1/update/files/") == 1 })
	r.beat(fx2)
	for range 3 {
		r.beat(r.host)
	}
	if st := r.status(r.host); st.State != "" {
		t.Fatalf("the host went first: %+v", st)
	}
	if row := view().Rows[id(r.host)]; row.Words != "Waiting: the other computers go first" || row.Press != "cancel" {
		t.Errorf("the host's row meanwhile: %+v", row)
	}
	close(hold)
	eventually(t, "FX2 has it", func() bool { return r.status(fx2).State == updWaiting })
	eventually(t, "the host's turn", func() bool { r.beat(fx2); r.beat(r.host); return r.status(r.host).State == updWaiting })
	if st := r.status(r.host); st.Waiting[0] != "something here" {
		t.Errorf("the host waits for %q", st.Waiting)
	}
	r.host.updates.mu.Lock()
	job := *r.host.updates.job
	r.host.updates.mu.Unlock()
	if !job.hand || job.pressed.Before(pressed) || job.pressed.After(asked) { // (its window goes by when that was)
		t.Errorf("the host's own, pressed at %v: %+v", pressed, job)
	}

	// All of it called off.
	r.host.updates.Cancel(nil)
	r.beat(fx2)
	r.beat(fx2)
	eventually(t, "all is as before", func() bool {
		v := view()
		return v.All == 2 && v.Rows[id(fx2)].State == updOld && v.Mine.State == updOld
	})
}

func TestTheHostWaitsForTheNetworksWork(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	updateQuiet = 1500 * time.Millisecond
	r.hub.mu.Lock()
	r.hub.steps["s1"] = &hubStep{ID: "s1", Status: "running"}
	r.hub.mu.Unlock()
	if err := r.host.updates.Install(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it waits for the step", func() bool {
		st := r.status(r.host)
		return st.State == updWaiting && st.Waiting[0] == "the network it hosts is working on 1 step"
	})
	// A long task's next step comes a moment after the one before.
	set := func(status string) {
		r.hub.mu.Lock()
		r.hub.steps["s1"].Status = status
		r.hub.mu.Unlock()
	}
	for range 2 {
		set("done")
		time.Sleep(400 * time.Millisecond)
		select {
		case <-r.host.quit:
			t.Fatal("it went between two steps")
		default:
		}
		set("queued")
		time.Sleep(1200 * time.Millisecond)
	}
	set("done")
	select { // (its new build is no finisher: it gets that far and gives up)
	case <-r.host.quit:
	case <-time.After(10 * time.Second):
	}
	eventually(t, "it goes once the network is quiet", func() bool { return r.status(r.host).State == updFailed })
}

func TestHowTheLastUpdateWent(t *testing.T) {
	r := newUpdateRig(t)
	was := os.Getenv("CHIMERA_TEST_UPDATE_SECONDS")
	os.Setenv("CHIMERA_TEST_UPDATE_SECONDS", "0.1")
	defer os.Setenv("CHIMERA_TEST_UPDATE_SECONDS", was)
	// a makes a computer whose Chimera was built at stamp and starts after an update from A to B.
	type after struct {
		a    *App
		u    *Updater
		plan *swapPlan
	}
	start := func(stamp, order string, res *swapResult) after {
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		u := a.updates
		t.Cleanup(func() { a.QuitFor("test"); u.callOff(); u.work.Wait() })
		u.version, u.stamp, u.store.keys = "1.3.0", stamp, onlyKey(r.key)
		place := filepath.Join(realDir(t.TempDir()), "chimera")
		writeScript(t, place, scriptChimera("1.3.0", stamp))
		u.runs = func() ownPlace { return ownPlace{Place: place, How: runsPlain} }
		data := realDir(a.dataDir)
		p := &swapPlan{Format: planFormat, ID: randomID(6), Order: order, From: stampA, To: stampB, Data: data, Place: place, Old: planBuild{Sum: "a"}, New: planBuild{Sum: "b"}, file: planPath(data), Step: stepProve}
		p.Stage = filepath.Join(filepath.Dir(place), ".Chimera-update-"+p.ID)
		_ = os.MkdirAll(p.Stage, 0o700)
		_ = os.WriteFile(p.in("id"), []byte(p.ID+" "+dataMark(data)), 0o600)
		_ = os.MkdirAll(filepath.Dir(p.file), 0o755)
		if err := p.save(); err != nil {
			t.Fatal(err)
		}
		u.note.Tries = map[string]int{order: 1}
		u.keepNoteLocked()
		u.note = updateNote{}
		if res != nil {
			res.ID, res.Order, res.From, res.To = p.ID, order, stampA, stampB
			b, _ := json.Marshal(res)
			_ = os.WriteFile(resultPath(data), b, 0o600)
		}
		return after{a, u, p}
	}
	clean := func(name string, s after) {
		t.Helper()
		eventually(t, name+": all is cleared away", func() bool {
			return !fileExists(s.plan.Stage) && !fileExists(s.plan.file) && !fileExists(resultPath(s.plan.Data))
		})
		if !fileExists(s.plan.Place) {
			t.Fatal("the program went with it")
		}
	}

	// It went well: this is the new build. The one before stays beside it for a while.
	s := start(stampB, "o1", &swapResult{OK: true})
	s.u.Start()
	if !fileExists(s.plan.Stage) {
		t.Error("the build before is gone at once")
	}
	if st := r.status(s.a); st.State != "" || s.u.note.Over != "o1" || s.u.note.Tries["o1"] != 0 {
		t.Errorf("after it went well: %+v %+v", st, s.u.note)
	}
	clean("well", s)

	// It didn't, and the old one is back.
	s = start(stampA, "o2", &swapResult{Why: "the new build didn't answer within 1 min 30 s"})
	s.u.Start()
	if st := r.status(s.a); st.State != updFailed || st.Built != stampB || st.Order != "o2" || st.Error != "the new build didn't answer within 1 min 30 s." {
		t.Errorf("after it went back: %+v", st)
	}
	clean("back", s)
	// That's remembered over the next start too, and the host's order isn't taken up again by itself.
	u := NewUpdater(s.a)
	u.stamp, u.runs, u.store.keys = stampA, s.u.runs, s.u.store.keys
	u.Start()
	u.heard(&NetSnapshot{Update: &UpdateOrder{ID: "o2", Built: stampB}})
	if u.st.State != updFailed || u.job != nil {
		t.Errorf("after another start: %+v", u.st)
	}
	// Whoever is the host can ask for it again, but not over and over: each try restarts this Chimera twice.
	if u.note.Backs[stampB] != 1 {
		t.Errorf("it went back once, and remembers %v", u.note.Backs)
	}
	u.note.Backs[stampB] = updateTries
	u.heard(&NetSnapshot{Update: &UpdateOrder{ID: "o2b", Built: stampB}})
	if st := r.status(s.a); st.State == updDownloading || u.job != nil || u.st.Order != "o2b" || !strings.Contains(u.st.Error, "went back 3 times. To try it once more, press Try again on the computer itself.") {
		t.Errorf("asked for once more: %+v", u.st)
	}
	long := strings.Repeat("x", 5000) // (what an order says is kept, so it's kept short)
	u.heard(&NetSnapshot{Update: &UpdateOrder{ID: long, Built: long}})
	eventually(t, "it's through with one that makes no sense", func() bool {
		u.mu.Lock()
		defer u.mu.Unlock()
		return u.job == nil && u.st.State == updFailed && len([]rune(u.note.Over)) == 40 && len([]rune(u.st.Built)) == 40
	})
	u.heard(&NetSnapshot{Update: &UpdateOrder{ID: "o2c", Built: stampC}}) // a later build is another matter
	eventually(t, "it takes up a later build's order", func() bool {
		u.mu.Lock()
		defer u.mu.Unlock()
		return u.st.Order == "o2c" && !strings.Contains(u.st.Error, "went back")
	})
	u.callOff()
	u.work.Wait()

	// The power went: a whole Chimera is in place, and it's the old one. The host's order still stands.
	s = start(stampA, "o3", nil)
	s.u.Start()
	if st := r.status(s.a); st.State != "" || s.u.note.Over != "" || s.u.note.Tries["o3"] != 1 {
		t.Errorf("cut off: %+v %+v", st, s.u.note)
	}
	clean("cut off", s)
	// One that was pressed here says so.
	s = start(stampA, pressedHere+"1", nil)
	s.u.Start()
	if st := r.status(s.a); st.State != updFailed || !strings.Contains(st.Error, "cut off before it was done") {
		t.Errorf("cut off, and pressed here: %+v", st)
	}
	clean("cut off here", s)

	// The finisher is still at it.
	s = start(stampA, "o4", nil)
	unlock, ok := lockFolder(finishLock(s.plan.Data))
	if !ok {
		t.Fatal("the lock")
	}
	s.u.Start()
	time.Sleep(200 * time.Millisecond)
	if !fileExists(s.plan.Stage) || !fileExists(s.plan.file) {
		t.Error("what it works with was cleared away")
	}
	unlock()
	clean("at last", s)

	// What an earlier one left behind goes; somebody else's doesn't.
	s = start(stampB, "o5", nil)
	dir := filepath.Dir(s.plan.Place)
	left, theirs, other := filepath.Join(dir, ".Chimera-update-aaaaaaaaaaaa"), filepath.Join(dir, ".Chimera-update-bbbbbbbbbbbb"), filepath.Join(dir, ".Chimera-update-cccccccccccc")
	for p, mark := range map[string]string{left: "aaaaaaaaaaaa " + dataMark(s.a.dataDir), theirs: "bbbbbbbbbbbb " + dataMark(t.TempDir()), other: ""} {
		_ = os.Mkdir(p, 0o700)
		if mark != "" {
			_ = os.WriteFile(filepath.Join(p, "id"), []byte(mark), 0o600)
		}
	}
	s.u.Start()
	if fileExists(left) || !fileExists(theirs) || !fileExists(other) {
		t.Errorf("left behind: ours %v, another copy's %v, somebody's %v", fileExists(left), fileExists(theirs), fileExists(other))
	}
	clean("the last", s)
}

// Its own page says which chat an update waits for; the network only hears that there is one.
func TestTheNetworkIsntToldWhichChatItIs(t *testing.T) {
	r := newWaitRig(t)
	defer r.a.underWay("a reply is being written in “A surprise for Alex”")()
	defer r.a.underWay("documents are being indexed: Taxes 2026")()
	r.press(t)
	r.waits(t, "Taxes 2026")
	if row := r.u.view(nil).Mine; row == nil || !strings.Contains(row.Tip, "in “A surprise for Alex”") {
		t.Errorf("its own page: %+v", row)
	}
	b, _ := json.Marshal(r.u.beat())
	if got := string(b); strings.Contains(got, "Alex") || strings.Contains(got, "Taxes") || !strings.Contains(got, `"waiting":["a reply is being written","documents are being indexed"]`) {
		t.Errorf("the network hears %s", got)
	}
}

// While an update holds lending back, a long task of its owner's doesn't switch it on again by itself.
func TestALongTaskDoesntSwitchLendingOnUnderAnUpdate(t *testing.T) {
	r := newWaitRig(t)
	r.a.ollama.SetURL(slowOllama(t).URL)
	r.a.sys = SysInfo{OS: "linux", RAMGB: 64}
	r.join(t, r.a, "FX2")
	r.a.ollama.check()
	n, cfg := r.a.node, r.a.config()
	cfg.AutoHelp = true
	hold := func(on bool) { r.u.mu.Lock(); r.u.lending.on = on; r.u.mu.Unlock() }
	hold(true)
	n.autoHelp(cfg, true)
	time.Sleep(100 * time.Millisecond)
	n.mu.Lock()
	lending, helped := n.lending || n.connecting, n.autoHelped
	n.mu.Unlock()
	if lending || helped {
		t.Error("it lends again though it's about to restart")
	}
	hold(false)
	n.autoHelp(cfg, true)
	eventually(t, "it helps again after that", func() bool { on, _ := n.Lending(); return on })
}

// What other computers show of this one doesn't name its person: the home folder is ~ there.
func TestOtherComputersDontSeeWhoseHomeItIs(t *testing.T) {
	home := realDir(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r := newUpdateRig(t)
	a := r.app(t, stampA)
	u, own := a.updates, a.updates.runs()
	own.Why = filepath.Join(home, "Applications") + " can't be written to"
	u.runs = func() ownPlace { return own }
	u.Start()
	short := "~" + string(filepath.Separator) + "Applications can't be written to"
	if b := u.beat(); b.UpdateNo != short {
		t.Errorf("why it can't: %q", b.UpdateNo)
	}
	u.over(updateJob{order: "o1", built: stampB}, UpdateStatus{State: updFailed, Error: "Nothing can be put there: mkdir " + filepath.Join(home, "x") + ": no."})
	if b := u.beat(); b.Update == nil || strings.Contains(b.Update.Error, home) || !strings.Contains(b.Update.Error, "~"+string(filepath.Separator)+"x: no.") {
		t.Errorf("why it failed: %+v", b.Update)
	}
}

// In no network nothing tells this computer to look: its own page does.
func TestAComputerByItselfNoticesAnUpdate(t *testing.T) {
	r := newUpdateRig(t)
	a := r.app(t, stampA)
	if v := a.updates.view(nil); v.Ready != nil {
		t.Fatalf("there's one already: %+v", v)
	}
	prog := []byte(scriptChimera("1.3.1", stampB))
	from := writeUpdate(t, r.key, testManifest(stampB, map[string]updatePlatform{updateHere: oneProgram("chimera", prog)}), prog)
	other := newUpdateStore(a.dataDir) // chimera --add-update, which couldn't reach the one that runs
	other.keys = a.updates.store.keys
	if _, err := other.add(from, "1.3.0", stampA); err != nil {
		t.Fatal(err)
	}
	if v := a.updates.view(nil); v.Ready == nil || v.Ready.Built != stampB || v.Mine == nil || v.Mine.Press != "update" {
		t.Errorf("its page says %+v", v)
	}
}

func TestAnUpdateThatIsCutOffAgainAndAgainStops(t *testing.T) {
	r := newWaitRig(t)
	r.u.note.Tries = map[string]int{"o9": updateTries}
	r.u.begin(updateJob{order: "o9", built: stampB})
	eventually(t, "it stops", func() bool { return r.status(r.a).State == updFailed })
	if st := r.status(r.a); !strings.Contains(st.Error, "cut off 3 times") {
		t.Errorf("why: %q", st.Error)
	}
	r.stays(t)
}
