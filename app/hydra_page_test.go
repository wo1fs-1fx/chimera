package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Hydra on the page (web/hydra.js, web/long-run.js), as somebody uses it: who takes part, a message sent with the switch
// on, the run that comes in its reply's place, in more than one window, and what a run brings while somebody is in it.

// Session's "Who works on it" (hydraWho) is hydraLanes once more, on the page. The two say the same, whatever the network is
// like (testdata/web_hydra_who_test.js).
func TestThePageKnowsWhoTakesPart(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	a, _ := toolsApp(t, newToolsOllama(t)) // with tiny:4b, eyes:12b, small:8k and plain:30b
	if err := os.WriteFile(filepath.Join(a.dataDir, "engines.json"), []byte(`[{"id":"big","name":"Big One","command":["/nowhere/run"],"port":59992,"lend":true}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	model := func(name string, size float64, change ...func(*ModelInfo)) ModelInfo {
		m := ModelInfo{Name: name, ParamsB: size, Caps: []string{"completion"}}
		for _, f := range change {
			f(&m)
		}
		return m
	}
	places := func(n int) func(*ModelInfo) { return func(m *ModelInfo) { m.Places = n } }
	quick := func(m *ModelInfo) { m.TokS = 90 }
	guessed := func(m *ModelInfo) { m.EstTokS = 40 }
	named := func(m *ModelInfo) { m.ByNameOnly = true }
	cloud := func(m *ModelInfo) { m.Remote = "ollama.com" }
	sick := func(m *ModelInfo) { m.Fault = "it didn't work" }
	tooBig := func(m *ModelInfo) { m.Fits = "too_big" }
	engine := func(up bool) func(*ModelInfo) { return func(m *ModelInfo) { m.Engine, m.Loaded = true, up } }
	device := func(id, name string, change func(*DeviceView), models ...ModelInfo) DeviceView {
		d := DeviceView{ID: id, Name: name, Owner: "Alex", Online: true, Lending: true, OllamaOK: true, Slots: 1, Models: models}
		if change != nil {
			change(&d)
		}
		return d
	}
	slots := func(n int) func(*DeviceView) { return func(d *DeviceView) { d.Slots = n } }
	me := func(change func(*DeviceView), up bool) DeviceView {
		return device("me", "Studio", change, model("eyes:12b", 12, places(3)), model("plain:30b", 30, places(3)), model("big", 200, engine(up)))
	}
	attic := device("attic", "Attic", slots(2), model("mid:14b", 14), model("mid:14b-quick", 14, quick), model("mid:14b-guess", 14, guessed), model(helperModel, 400), model("huge:200b", 200, tooBig), model("faulty:70b", 70, sick), model("far:90b", 90, cloud), model("asked:120b", 120, engine(true), named))
	laptop := device("laptop", "Laptop", slots(9), model("small:9b", 9), model("own:35b", 35, engine(false)))
	sams := device("sam", "Tower", func(d *DeviceView) { d.Owner, d.OllamaOK = "Sam", false }, model("gone:70b", 70), model("theirs:20b", 20, engine(true), places(2)))
	away := func(id string, change func(*DeviceView)) DeviceView {
		return device(id, id, change, model("eyes:12b", 12))
	}
	gone := []DeviceView{away("Off", func(d *DeviceView) { d.Online = false }), away("Keeps to itself", func(d *DeviceView) { d.Lending = false }), away("Leaves", func(d *DeviceView) { d.Draining = true }), away("Plays", func(d *DeviceView) { d.GivesWay = true }), away("Empty", func(d *DeviceView) { d.Models = nil })}

	type page struct {
		What    string  `json:"what"`
		Want    string  `json:"want"` // the picker's value
		Private bool    `json:"private"`
		State   UIState `json:"state"`
		Who     string  `json:"who"`
	}
	var cases []page
	add := func(what, want string, up, private bool, devices ...DeviceView) {
		a.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "me", "Studio", "Alex"
			if devices == nil {
				c.HubAddress = ""
			}
		})
		a.node.mu.Lock()
		a.node.snap = &NetSnapshot{Devices: devices}
		a.node.mu.Unlock()
		a.engines.mu.Lock()
		if e, ok := a.engines.getLocked("big"); !ok {
			t.Fatal("the engine isn't there")
		} else if e.status = "stopped"; up {
			e.status = "ready"
		}
		a.engines.mu.Unlock()
		name := want[strings.LastIndex(want, "/")+1:]
		if p := strings.SplitN(name, ":", 2); len(p) == 2 && p[0] == "here" {
			name = p[1]
		} else if p := strings.SplitN(name, ":", 3); len(p) == 3 && p[0] == "dev" {
			name = p[2]
		}
		var who []string
		n := map[string]int{}
		q := hydraAsker{want: name, private: private, engine: strings.HasPrefix(want, "engine:")}
		if p := strings.SplitN(want, ":", 3); p[0] == "dev" && len(p) == 3 {
			q.target = p[1]
		}
		lanes := a.hydraLanes(q)
		for _, l := range lanes {
			k := l.name + ": " + l.model
			if n[k]++; n[k] == 1 {
				who = append(who, k)
			}
		}
		for i, k := range who {
			who[i] = fmt.Sprintf("%s x%d", k, n[k])
		}
		cases = append(cases, page{What: what, Want: want, Private: private, State: a.buildState(), Who: strings.Join(who, ", ")})
	}
	add("in no network", "", false, false)
	add("in no network, one picked", "here:tiny:4b", false, false)
	all := append([]DeviceView{me(slots(4), false), attic, laptop, sams}, gone...)
	add("everybody", "", false, false, all...)
	add("a model that some have", "dev:laptop:small:9b", false, false, all...)
	add("one picked here", "here:eyes:12b", false, false, all...)
	add("one that's only used by its name", "dev:attic:asked:120b", false, false, all...)
	add("only my devices", "", false, true, all...)
	add("this one doesn't lend", "", false, false, me(func(d *DeviceView) { d.Lending = false }, false), attic)
	add("the chat's engine is up here", "engine:big", true, false, me(slots(4), true), attic, laptop)
	add("an engine is up here and isn't lent", "engine:big", true, false, device("me", "Studio", nil, model("eyes:12b", 12)), attic)
	add("an engine is up here and nobody else is", "engine:big", true, false, device("me", "Studio", nil, model("eyes:12b", 12)))
	add("an engine is picked and not up", "engine:big", false, false, me(slots(4), false), attic)
	add("its person needs this one", "", false, false, me(func(d *DeviceView) { d.GivesWay = true }, false), attic)
	add("its person needs this one and nobody else is there", "", false, false, me(func(d *DeviceView) { d.GivesWay = true }, false))
	add("Ollama is off here", "", false, false, me(func(d *DeviceView) { d.OllamaOK = false }, false), attic)
	add("another engine is up here", "here:eyes:12b", true, false, me(slots(4), true), attic, laptop)
	add("one picked here that isn't shared", "here:tiny:4b", false, false, me(slots(4), false), device("old", "Old", nil, model("mid:9b", 9)))
	add("a cable pair's layers fill two of them", "", false, false, me(func(d *DeviceView) { d.Pairs = []PairView{{Role: "helper", State: "holding"}} }, false), attic,
		device("cable", "Cable", func(d *DeviceView) { d.Pairs = []PairView{{Role: "host", State: "ready"}} }, model("mid:14b", 14)))
	add("small ones beside a big one", "", false, false, me(slots(4), false), device("old", "Old", nil, model("little:7b", 7)), device("other", "Other", nil, model("some:12b", 12)))
	add("one lent by name only, picked on its computer", "dev:attic:asked:120b", false, false, me(slots(4), false), attic)
	a.cable.mu.Lock()
	a.cable.layers = &layerServer{hostName: "Attic", exited: make(chan struct{})}
	a.cable.mu.Unlock()
	add("a cable pair's layers fill this one, and the network hasn't heard of that yet", "", false, false, me(slots(4), false), attic)
	a.cable.mu.Lock()
	a.cable.layers = nil
	a.cable.mu.Unlock()
	small, two := len(cases), []DeviceView{device("tower", "Tower", nil, model("little:7b", 7), model("some:40b", 40)), device("den", "Den", slots(2), model("little:7b", 7), model("mid:14b", 14))}
	add("a small one picked, and who has it has a bigger one, too", "dev:tower:little:7b", false, false, append([]DeviceView{me(slots(4), false)}, two...)...)
	add("a small one that somebody has nothing beside", "dev:tower:little:7b", false, false, me(slots(4), false), two[0], device("old", "Old", nil, model("little:7b", 7)))
	add("a small one that all of them have", "dev:tower:little:7b", true, false, device("me", "Studio", nil, model("eyes:12b", 12)), two[0], two[1]) // an engine that isn't lent has this one
	add("a small one picked here, beside bigger ones elsewhere", "here:tiny:4b", false, false, me(slots(4), false), attic)
	nobody, nine := device("me", "Studio", nil, model("eyes:12b", 12)), func(id string) DeviceView { return device(id, id, nil, model("nine:9b", 9.7)) }
	add("without the small one only one would be left", "dev:tower:small:4b", true, false, nobody, device("tower", "Tower", nil, model("small:4b", 4), model("big:56b", 56)), nine("Laptop"), nine("Attic"))
	add("one name, a big one and a small one", "dev:tower:writer:latest", true, false, nobody, device("tower", "Tower", nil, model("writer", 35), model("coder:40b", 40)), device("attic", "Attic", nil, model("writer", 3), model("mid:14b", 14)))
	there := func(m *ModelInfo) { m.Loaded = true }
	alike := device("den", "Den", nil, model("twice:q8", 56.4, func(m *ModelInfo) { m.TokS = 68 }), model("twice:q4", 56.2, there, func(m *ModelInfo) { m.TokS = 58 }), model("other:40b", 40, there, quick))
	add("two versions of one model, and the slower one is loaded", "", true, false, nobody, alike)
	b, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "cases.json")
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
	for i, want := range map[int]string{0: "Studio: plain:30b x1", 2: "Studio: plain:30b x3, Attic: mid:14b-quick x2, Laptop: own:35b x4, Tower: theirs:20b x1", 8: "Attic: mid:14b-quick x2, Laptop: own:35b x4", 15: "Studio: big x4, Attic: mid:14b-quick x2, Laptop: own:35b x4", 17: "Attic: mid:14b-quick x2", 9: "Attic: mid:14b-quick x2", 20: "Attic: mid:14b-quick x2"} {
		if cases[i].Who != want {
			t.Errorf("%s: %s, want %s", cases[i].What, cases[i].Who, want)
		}
	}
	for i, want := range []string{"Studio: plain:30b x3, Tower: some:40b x1, Den: mid:14b x2", "Studio: plain:30b x3, Tower: some:40b x1", "Tower: little:7b x1, Den: little:7b x2", "Studio: plain:30b x3, Attic: mid:14b-quick x2", "Laptop: nine:9b x1, Attic: nine:9b x1", "Tower: writer x1", "Den: twice:q4 x1"} {
		if c := cases[small+i]; c.Who != want {
			t.Errorf("%s: %s, want %s", c.What, c.Who, want)
		}
	}
	if out, err := exec.Command(node, "testdata/web_hydra_who_test.js", f).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// What a window that follows the reply of one computer hears: why it's one, at once with its end, and no more of Hydra's look
// at it once it's being written, also when the window opens in the middle.
func TestWhatAWindowHearsOfOneComputer(t *testing.T) {
	a, o := switchApp(t)
	waits, opens := heldUp(t)
	slow, asked := toolsSay("Hello."), make(chan bool)
	slow.then = func(map[string]any) { close(asked); waits() }
	o.next(slow)
	gen, err := a.gens.Start(chatReq{Message: "Say hello.", Model: "eyes:12b", Here: true, Hydra: true})
	if err != nil {
		t.Fatal(err)
	}
	<-asked
	var said []string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && !slices.Contains(said, "assigned"); time.Sleep(5 * time.Millisecond) {
		replay, ch := gen.Subscribe()
		gen.Unsubscribe(ch)
		said = said[:0]
		for _, ev := range replay {
			said = append(said, strings.TrimSpace(ev.Type+" "+ev.Reason))
		}
	}
	if s := strings.Join(said, ", "); s != "started, assigned" {
		t.Errorf("in the middle: %s", s)
	}
	opens()
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	if why := s.Messages[1].Hydra; why == "" || gen.final.HydraWhy != why || gen.final.Hydra {
		t.Errorf("its end says %q, the chat %q", gen.final.HydraWhy, why)
	}
}

// A chat's light in the list is on as long as its run is led, also between two steps, when nobody writes.
func TestHydrasRunKeepsItsLight(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	s := saveChat(t, a.sessions, "led", "Ten texts")
	if _, err := a.sessions.Update(s.ID, func(s *Session) {
		s.Messages = append(s.Messages, SessionMessage{Role: "assistant", At: time.Now(), LongRun: &LongRun{Hydra: true, State: "working", Began: time.Now(), Steps: []RunStep{{Chat: "x", Phase: "cut", Status: "done"}}}})
	}); err != nil {
		t.Fatal(err)
	}
	light := func() bool {
		for _, c := range a.beingWritten(a.sessions.List()) {
			if c.ID == s.ID {
				return c.Pending
			}
		}
		t.Fatal("it isn't in the list")
		return false
	}
	if light() {
		t.Error("nobody leads it")
	}
	a.hydraGoing.Store(s.ID, true)
	if !light() {
		t.Error("led, and between two steps")
	}
}

// ---------- in a hidden Chrome ----------

// hydraWindow is a window on the page, in its chats. Pages in it are in one process with it: else what the test's own mouse and
// keys do never gets into them.
func hydraWindow(t *testing.T, url string) *aPage {
	t.Helper()
	p := openPage(t, url, "--disable-features=Translate,MediaRouter,OptimizationHints,AutofillServerCommunication,MacAppCodeSignClone,WebUsbDeviceDetection,IsolateSandboxedIframes")
	p.inItsChats()
	return p
}

func (p *aPage) inItsChats() {
	p.t.Helper()
	p.untilTrue(`typeof S !== "undefined" && !!S && document.readyState === "complete" && live.ok`, "loaded")
	p.eval(`document.querySelector("#setup").hidden = true; setView("chat"); 1`)
	p.untilTrue(`view === "chat" && live.asked.list && !live.opening`, "in its chats")
	p.eval(`window.last = () => $$("#messages > .msg.assistant").pop(); window.run = () => (last() && last()._m.long_run) || {}; window.face = () => $("#btn-send").title; window.edits = () => $$("#messages > .msg.user [data-msg-act=edit]").map((b) => !b.hidden).join(); 1`)
}

func (p *aPage) says(words string) {
	p.t.Helper()
	p.press("#prompt")
	p.write(words)
	p.key("Enter")
}

func (p *aPage) opens(chat string) {
	p.t.Helper()
	p.eval(`openSession("` + chat + `").then(() => 1)`)
}

// reloads has the window's page loaded again, the way given. While the new one comes in, an answer can get lost.
func (p *aPage) reloads(how string) {
	p.t.Helper()
	p.eval(`window.old = 1; setTimeout(() => ` + how + `); 1`)
	for end := time.Now().Add(bigTestMost); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		res, err := p.cc.call(p.ctx, "Runtime.evaluate", map[string]any{"expression": `typeof old === "undefined" && document.readyState === "complete"`, "returnByValue": true})
		if err == nil && strings.Contains(string(res), `"value":true`) {
			p.inItsChats()
			return
		}
	}
	p.t.Fatal("the page wasn't loaded again")
}

// hides has another tab come in front of it in its window; Page.bringToFront shows it again.
func (p *aPage) hides() {
	p.t.Helper()
	p.call("Runtime.evaluate", map[string]any{"expression": "void window.open('about:blank')", "userGesture": true})
	p.untilTrue("document.hidden", "hidden")
}

// rolls turns the mouse's wheel over what's at sel.
func (p *aPage) rolls(sel string) {
	p.t.Helper()
	at := struct{ X, Y float64 }{}
	if err := json.Unmarshal([]byte(p.eval(`(() => { const e = document.querySelector("`+sel+`"); e.scrollIntoView({ block: "center" }); const r = e.getBoundingClientRect(); return JSON.stringify({ x: r.x + r.width / 2, y: r.y + r.height / 2 }); })()`)), &at); err != nil {
		p.t.Fatal(err)
	}
	p.call("Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": at.X, "y": at.Y, "deltaX": 0, "deltaY": 240})
}

// heldUp holds something up until it's opened, at the test's end at the latest.
func heldUp(t *testing.T) (waits, opens func()) {
	ch, once := make(chan bool), sync.Once{}
	opens = func() { once.Do(func() { close(ch) }) }
	t.Cleanup(opens)
	return func() { <-ch }, opens
}

func TestAMessageWithHydraOn(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, o := switchApp(t)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	p := hydraWindow(t, srv.URL)
	p.eval(`(() => { const s = $("#sel-model"); s.value = "here:eyes:12b"; s.dispatchEvent(new Event("change", { bubbles: true })); })(); 1`)
	p.press("#hydra-badge")
	p.untilTrue(`$("#hydra-badge").getAttribute("aria-pressed") === "true" && !$("#think-wrap").hidden && face() === "Send"`, "with Hydra on and all else as without")

	// One computer's: written as ever, with a quiet word on it.
	o.next(toolsSay("Hello."))
	p.says("Say hello.")
	p.until("#messages .msg.assistant .meta", regexp.MustCompile(`Hydra: one computer\.$`))
	if why := p.eval(`last().querySelector(".hy-one").title`); why != "It's one thing, so one computer does it." {
		t.Errorf("why: %q", why)
	}

	// The next is looked at, in another window too, and that one is loaded again meanwhile.
	look, looked := heldUp(t)
	spring, springs := heldUp(t)
	summer, summers := heldUp(t)
	autumn, _ := heldUp(t)
	way := toolsSay(inPieces)
	way.then = func(map[string]any) { look() }
	o.answers = func(said string) string {
		for words, waits := range map[string]func(){"Write about spring": spring, "Write about summer": summer, "Write about autumn": autumn} {
			if strings.Contains(said, words) {
				waits()
				return "**" + words[12:] + "** comes, and it stays for a while. " + strings.Repeat("Much could be said of it here, in many words. ", 40)
			}
		}
		return ""
	}
	o.next(way, toolsSay(threePieces))
	p.says(seasons)
	id := p.eval(`chat.current`)
	q := hydraWindow(t, srv.URL)
	q.opens(id)
	q.until("#messages .msg:last-child .meta", regexp.MustCompile(`^Hydra looks at how your computers do this best…$`))
	q.reloads("location.reload()")
	q.opens(id)
	q.until("#messages .msg:last-child .meta", regexp.MustCompile(`^Hydra looks at`))
	looked()

	// It has become a run: there in both, drawn as one, with Stop, and nothing offered that Chimera refuses.
	for _, w := range []*aPage{p, q} {
		w.untilTrue(`run().hydra && run().state === "working" && !!last().querySelector(".steps") && face() === "Stop" && chat.busy.kind === "run" && chat.busy.id === chat.current`, "showing the run, with Stop")
		if got := w.eval(`[edits(), last().querySelector("[data-msg-act=regen]").hidden, last().querySelector(".writer").hidden, last().querySelector(".meta").textContent].join(" | ")`); got != "false,false | true | true | " {
			t.Errorf("beside the run: %s", got)
		}
		w.eval(`window.stop0 = $("#btn-send").firstElementChild; 1`)
	}
	if code, _, b := call(t, srv, "POST", "/api/chat", map[string]any{"session_id": id, "message": "And winter?", "edit_at": 0, "model": "eyes:12b", "here": true}, true); code != 409 {
		t.Errorf("the edit that isn't offered isn't refused: %d %s", code, b)
	}
	p.says("And winter?")
	p.until("#toast", regexp.MustCompile(`still at work in this chat`))
	if got := p.eval(`$("#prompt").value + "|" + $$("#messages > .msg").length`); got != "And winter?|4" {
		t.Errorf("Enter meanwhile: %s", got)
	}
	p.eval(`$("#prompt").value = ""; 1`)

	// Its first piece can be read while the others are written. What's marked, opened and in sight stays when the next one comes.
	p.untilTrue(`(run().steps || []).length === 4`, "at all three pieces")
	p.press(`#messages .steps > li:nth-child(2) [data-lr-step]`)
	springs()
	p.untilTrue(`/^spring comes/.test(last().querySelector(".lr-made").innerText) && !!last().querySelector(".lr-made .caret")`, "showing the first piece")
	p.eval(`window.read = last().querySelector(".lr-made p"); getSelection().selectAllChildren(read); $("#messages").scrollTop = $("#messages").scrollHeight; window.block = last(); 1`)
	p.untilTrue(`(() => { const b = $("#messages"); return b.scrollHeight - b.scrollTop - b.clientHeight < 2; })()`, "at the chat's end")
	p.eval(`window.top0 = read.getBoundingClientRect().top; 1`)
	summers()
	p.untilTrue(`/summer comes/.test(last().querySelector(".lr-made").innerText)`, "showing the second")
	if got := p.eval(`[last() === block, read.isConnected, getSelection().toString().startsWith("spring comes"), Math.abs(read.getBoundingClientRect().top - top0) < 2, !$("#to-bottom").hidden, last().querySelector(".steps > li:nth-child(2) [data-lr-step]").getAttribute("aria-expanded"), last().querySelectorAll(".lr-row").length, last().querySelectorAll(".caret").length].join()`); got != "true,true,true,true,true,true,3,1" {
		t.Errorf("as the second piece came: %s", got)
	}
	for _, w := range []*aPage{p, q} {
		w.untilTrue(`/summer comes/.test(last().querySelector(".lr-made").innerText)`, "showing the second")
		if w.eval(`stop0.isConnected`) != "true" {
			t.Error("Stop was drawn anew while they were at work: a press at that moment is lost")
		}
	}

	// Gone to another chat and back, and hidden: the same run.
	q.eval(`newChat(); 1`)
	q.untilTrue(`face() === "Send" && !chat.busy`, "ready for another message elsewhere")
	q.opens(id)
	q.untilTrue(`run().state === "working" && face() === "Stop"`, "back at the run")
	q.hides()

	// Stop by the message box asks, and stops it. What's done stays.
	p.press("#btn-send")
	if asked := p.asked(); !strings.HasPrefix(asked, "Stop this run?") {
		t.Errorf("Stop asked %q", asked)
	}
	p.untilTrue(`run().state === "stopped" && face() === "Send" && !chat.busy && !last().querySelector(".caret")`, "stopped")
	if got := p.eval(`[/spring comes[^]*summer comes/.test(last().querySelector(".lr-made").innerText), edits(), last().querySelector(".msg-tools").hidden].join()`); got != "true,false,false,false" {
		t.Errorf("stopped: %s", got)
	}
	q.call("Page.bringToFront", nil)
	q.untilTrue(`run().state === "stopped" && face() === "Send" && /summer comes/.test(last().querySelector(".lr-made").innerText)`, "showing that it was stopped")
	hydraDone(t, a, id)

	// A message after it is one computer's again, and that one can be changed.
	o.answers = nil
	o.next(toolsSay(fromOneHand), toolsSay("Snow.")) // after a run a short one is asked about as well
	p.says("Thanks.")
	p.untilTrue(`last()._m.content === "Snow." && last()._m.status === "" && edits() === "false,false,true" && !last().querySelector("[data-msg-act=regen]").hidden`, "answering the next")

	// Stopped before anything had come of it, a run leaves its message as any reply does: it can be sent again, or changed.
	cutting, _ := heldUp(t)
	cut := toolsSay(threePieces)
	cut.then = func(map[string]any) { cutting() }
	o.next(toolsSay(inPieces), cut, toolsSay(fromOneHand), toolsSay("Ice."))
	p.says("Write three texts about ice, frost and hail.")
	p.untilTrue(`run().state === "working" && (run().steps || []).length === 1 && face() === "Stop"`, "having it cut")
	p.press("#btn-send")
	p.asked()
	p.untilTrue(`run().state === "stopped" && face() === "Send" && edits() === "false,false,true,true" && !last().querySelector("[data-msg-act=regen]").hidden && last().querySelector("[data-msg-act=copy]").hidden`, "stopped, with nothing in it")
	hydraDone(t, a, id)
	p.press(`#messages > .msg:last-child [data-msg-act="regen"]`)
	p.untilTrue(`last()._m.content === "Ice." && last()._m.status === "" && !run().hydra && $$("#messages > .msg").length === 8`, "answered after all")
	for _, w := range []*aPage{p, q} {
		if e := w.errors(); e != "" {
			t.Errorf("errors on the page: %s", e)
		}
	}
}

// Right after Stop on a pixel game one can write on, and what's sent then waits for what was finished to go into the game: its reply
// says so, and then it's answered, below the game's last words. (Until Dec 31 2026 it came back with the advice to stop the run.)
func TestAMessageRightAfterStop(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, o := switchApp(t)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	s, now := a.sessions.New(), time.Now()
	s.Messages = []SessionMessage{{Role: "user", Content: "A game", At: now}, {Role: "assistant", At: now, LongRun: &LongRun{Hydra: true, Kind: "hydra-game", State: "stopped", Says: gameEnds, Began: now, Ended: &now}}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	l := a.newHydraLead(s.ID, chatReq{}, "A game")
	l.began = now
	l.stop()
	a.hydraGoing.Store(s.ID, l)
	p := hydraWindow(t, srv.URL)
	p.eval(`(() => { const s = $("#sel-model"); s.value = "here:eyes:12b"; s.dispatchEvent(new Event("change", { bubbles: true })); })(); 1`)
	p.opens(s.ID)
	p.untilTrue(`run().state === "stopped" && face() === "Send" && !chat.busy && !live.opening`, "at the stopped game")
	o.next(toolsSay("It's red."))
	p.says("Make the hero red.")
	p.until("#messages .msg:last-child .meta", regexp.MustCompile(`^What was finished goes into the game first, then this is next…$`))
	time.Sleep(700 * time.Millisecond)
	if got := p.eval(`last()._m.status + "|" + $$("#messages > .msg").length`); got != "pending|4" {
		t.Errorf("while it waits: %s", got)
	}
	l.over(hydraEnd{Text: "The game, as far as it came.", Says: "2 worlds"})
	a.hydraGoing.Delete(s.ID)
	p.untilTrue(`last()._m.content === "It's red." && last()._m.status === "" && face() === "Send"`, "answered")
	p.untilTrue(`/as far as it came/.test($$("#messages > .msg.assistant")[0].innerText) && $$("#messages > .msg").length === 4`, "showing what became of the game above it")
	if e := p.errors(); e != "" {
		t.Errorf("errors on the page: %s", e)
	}
}

// Stop while such a message still waits: it isn't sent, its words are back in the box, and they go as ever when they're sent again.
// (Until then Stop did nothing there: the message was answered all the same, and with Hydra on that may change the game.)
func TestStopWhileAMessageWaitsForTheGame(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, o := switchApp(t)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	s, now := a.sessions.New(), time.Now()
	s.Messages = []SessionMessage{{Role: "user", Content: "A game", At: now}, {Role: "assistant", At: now, LongRun: &LongRun{Hydra: true, Kind: "hydra-game", State: "stopped", Says: gameEnds, Began: now, Ended: &now}}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	l := a.newHydraLead(s.ID, chatReq{}, "A game")
	l.began = now
	l.stop()
	a.hydraGoing.Store(s.ID, l)
	p := hydraWindow(t, srv.URL)
	p.eval(`(() => { const s = $("#sel-model"); s.value = "here:eyes:12b"; s.dispatchEvent(new Event("change", { bubbles: true })); })(); 1`)
	p.opens(s.ID)
	p.untilTrue(`run().state === "stopped" && face() === "Send" && !chat.busy && !live.opening`, "at the stopped game")
	stops := func(what string) {
		t.Helper()
		p.untilTrue(`last()._m.status === "pending" && last()._m._runner === HYDRA_ENDING && face() === "Stop"`, "waiting with "+what+", and a Stop")
		waitFor(t, "Chimera to have "+what, func() bool { return l.next.Load() == nextWaits })
		p.press("#btn-send")
	}
	// The message before it, written again or changed, waits as well: stopped, all is as it was.
	for _, x := range [][2]string{
		{"it written again", `regenerate(last()); 1`},
		{"it changed", `editMessage($("#messages > .msg.user")); $(".edit-form textarea").value = "Another game"; $(".edit-form").requestSubmit(); 1`},
	} {
		p.eval(x[1])
		stops(x[0])
		p.untilTrue(`run().state === "stopped" && $$("#messages > .msg").length === 2 && face() === "Send" && !chat.busy`, "as before "+x[0])
		p.until("#toast", regexp.MustCompile(`^stopped before it was sent: `))
	}
	p.untilTrue(`$(".edit-form textarea").value === "Another game"`, "with what was typed there still")
	p.press("[data-edit-cancel]")
	p.says("Make the hero red.")
	pressed := time.Now()
	stops("a new one")
	p.untilTrue(`$("#prompt").value === "Make the hero red." && $$("#messages > .msg").length === 2 && face() === "Send" && !chat.busy`, "as before it was sent")
	p.until("#toast", regexp.MustCompile(`^Stopped: that message wasn't sent\.$`))
	if waited := time.Since(pressed); waited > hydraEnds/2 {
		t.Errorf("it was only given up for waiting too long, after %s", waited)
	}
	if s, _ = a.sessions.Get(s.ID); len(s.Messages) != 2 {
		t.Errorf("it was sent all the same: %d messages, the last %q", len(s.Messages), s.Messages[len(s.Messages)-1].Content)
	}
	o.next(toolsSay("It's red."))
	p.press("#btn-send")
	p.untilTrue(`last()._m._runner === HYDRA_ENDING && face() === "Stop"`, "waiting again")
	waitFor(t, "it to be there again", func() bool { return l.next.Load() == nextWaits })
	l.over(hydraEnd{Text: "The game, as far as it came.", Says: "2 worlds"})
	a.hydraGoing.Delete(s.ID)
	p.untilTrue(`last()._m.content === "It's red." && last()._m.status === "" && $$("#messages > .msg").length === 4 && face() === "Send"`, "answered")
	if e := p.errors(); e != "" {
		t.Errorf("errors on the page: %s", e)
	}
}

// "Not in this chat" on a chip, said in a new chat, goes along with it once its first message is there, and the next new chat is
// offered the same again (chipsGoTo in web/app.js).
func TestNotInThisChat(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, o := switchApp(t)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	p := hydraWindow(t, srv.URL)
	p.eval(`(() => { const s = $("#sel-model"); s.value = "here:eyes:12b"; s.dispatchEvent(new Event("change", { bubbles: true })); })(); 1`)
	const offered = `!!$("#cmd-chips [data-tools-hint]")`
	types := func(words string) {
		p.eval(`$("#prompt").value = ""; 1`)
		p.press("#prompt")
		p.write(words)
	}
	types("What's in my downloads folder?")
	p.untilTrue(offered, "offered the tools")
	p.press("#cmd-chips [data-tools-nohint]")
	p.untilTrue(`!(`+offered+`)`, "without it once it's waved away")
	o.next(toolsSay("Hello."))
	p.eval(`$("#prompt").value = ""; 1`)
	p.says("Hello there")
	p.untilTrue(`!!chat.current && last()._m.content === "Hello." && last()._m.status === ""`, "answered")
	types("What's in my documents folder?")
	time.Sleep(1200 * time.Millisecond)
	if p.eval(offered) != "false" {
		t.Error("offered again in the chat that wants none of it, once that has its first message")
	}
	p.eval(`newChat(); 1`)
	types("What's in my pictures folder?")
	p.untilTrue(offered, "offered it in another new chat")
	if e := p.errors(); e != "" {
		t.Errorf("errors on the page: %s", e)
	}
}

// What a run brings while somebody plays the version before: theirs goes on, with the newer one a click away. Where nobody
// is in it, the newest takes its place by itself. (Until Dec 29 2026 it did so everywhere, in the middle of a jump.)
func TestANewerVersionWhileSomebodyPlays(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	homeOfItsOwn(t) // the run's folder is made in it
	a, srv, _, _ := chatServer(t)
	s, err := a.newRun(runReq{Title: "Ember Keep", Goal: "A platformer", Phases: []RunPhase{{Name: "Worlds", Of: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	from := t.TempDir()
	brings := func(v int) {
		t.Helper()
		page := fmt.Sprintf(`<!doctype html><html><head><title>Ember Keep</title></head><body style="margin:0;height:3000px"><script>let keys = 0; const born = Math.random();
addEventListener("keydown", () => { keys++; }); setInterval(() => parent.postMessage({ game: born, keys, v: %d }, "*"), 30);
setTimeout(() => { dispatchEvent(new Event("pointerdown")); dispatchEvent(new Event("input")); scrollTo(0, 40); }, 20); // it plays by itself too: that's nobody
</script></body></html>`, v)
		if err := os.WriteFile(filepath.Join(from, "index.html"), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := a.runBrings(context.Background(), s.ID, runBrought{Folder: from}); err != nil {
			t.Fatal(err)
		}
	}
	brings(1)
	p, q := hydraWindow(t, srv.URL), hydraWindow(t, srv.URL)
	for _, w := range []*aPage{p, q} {
		w.eval(`window.game = {}; addEventListener("message", (e) => { if (e.data && e.data.game) game = e.data; }); 1`)
		w.opens(s.ID)
		w.until(".pagefile-head", regexp.MustCompile(`^index\.html\s*What it has so far`))
		w.press(`.pagefile-head [data-code-act="preview"]`)
		w.untilTrue(`game.v === 1`, "playing the first version")
	}
	p.press(".pagefile iframe")
	p.key("a")
	p.key("b")
	p.untilTrue(`game.keys === 2 && $(".pagefile iframe")._used === true`, "being played")
	p.eval(`window.born = game.game; window.frame = $(".pagefile iframe"); 1`)
	brings(2)
	q.untilTrue(`game.v === 2 && !$(".lr-newer")`, "at the second version by itself")
	p.until(".preview-bar .lr-newer", regexp.MustCompile(`^A newer version is here\.\s*Show it$`))
	p.key("c")
	p.untilTrue(`game.keys === 3 && game.game === born && $(".pagefile iframe") === frame`, "going on with its game")
	p.eval(`document.head.insertAdjacentHTML("beforeend", "<style>* { overflow-anchor: none !important }</style>"); $("#messages").scrollTop += frame.getBoundingClientRect().top - $("#messages").getBoundingClientRect().top - 60; window.top0 = Math.round(frame.getBoundingClientRect().top); 1`)

	// Who only reads on in it, with the wheel, is in it as well. After a click they aren't any more.
	q.rolls(".pagefile iframe")
	q.untilTrue(`$(".pagefile iframe")._used === true`, "being read")
	brings(3)
	q.untilTrue(`game.v === 2 && $$(".lr-newer").length === 1`, "still at the second, with the third a click away")
	q.press("[data-lr-newer]")
	q.untilTrue(`game.v === 3 && !$(".lr-newer") && !$(".pagefile iframe")._used`, "at the third after a click")
	brings(4)
	if err := a.endRun(s.ID, "done", func(_ *LongRun, m *SessionMessage) { m.Content = "A game with one world." }); err != nil {
		t.Fatal(err)
	}
	q.untilTrue(`run().state === "done" && game.v === 4 && !$(".lr-newer")`, "at the last one as the run ends")
	// What it made is what you were waiting for: it stands above the words about it.
	q.untilTrue(`[...$(".lr-made").children].findIndex((x) => x.querySelector("iframe")) < [...$(".lr-made").children].findIndex((x) => /A game with one world/.test(x.textContent))`, "the game before its words")
	p.untilTrue(`run().state === "done" && game.keys === 3 && game.game === born && $$(".lr-newer").length === 1`, "still going on with its game")
	if got := p.eval(`Math.round(frame.getBoundingClientRect().top) - top0`); got != "0" {
		t.Errorf("the game moved by %s px under the player's hands as the run ended", got)
	}
	p.press("[data-lr-newer]")
	p.untilTrue(`game.v === 4 && !$(".lr-newer") && !$(".pagefile iframe")._used`, "at the last one after a click")
	for _, w := range []*aPage{p, q} {
		if e := w.errors(); e != "" {
			t.Errorf("errors on the page: %s", e)
		}
	}
}

// Whoever reads the first texts while the others are written stays at their line as the run ends: its block, which is one line
// from then on, stays open above them. Whoever watches the block has that line in sight, with what came of it below. (Until Dec
// 29 2026 the line somebody read was gone from the window then.) Without the browser's own holding of the place, as on an iPhone.
func TestReadingAsARunEnds(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, o := switchApp(t)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	rest, rests := heldUp(t)
	o.answers = func(said string) string {
		for _, x := range []string{"spring", "summer", "autumn"} {
			if strings.Contains(said, "Write about "+x) {
				if x != "spring" {
					rest()
				}
				var b strings.Builder
				for i := range 14 {
					fmt.Fprintf(&b, "%s %c: much could be said of it here, in many words that take up a line or two of the window.\n\n", x, 'a'+i)
				}
				return b.String()
			}
		}
		return ""
	}
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	p, q := hydraWindow(t, srv.URL), hydraWindow(t, srv.URL)
	for _, w := range []*aPage{p, q} {
		w.eval(`document.head.insertAdjacentHTML("beforeend", "<style>* { overflow-anchor: none !important }</style>"); window.at = (x) => Math.round(x.getBoundingClientRect().top); window.box = $("#messages"); 1`)
	}
	p.eval(`(() => { const s = $("#sel-model"); s.value = "here:eyes:12b"; s.dispatchEvent(new Event("change", { bubbles: true })); setHydra(true); })(); 1`)
	p.says(seasons)
	first := `run().state === "working" && /spring n:/.test(last().querySelector(".lr-made").innerText) && run().steps.length === 4`
	p.untilTrue(first, "showing the first text")
	id := p.eval(`chat.current`)
	q.opens(id)
	q.untilTrue(first, "showing the first text")
	p.eval(`window.read = [...last().querySelectorAll(".lr-made p")].find((x) => x.textContent.startsWith("spring f:")); read.scrollIntoView({ block: "center" }); window.was = at(read); 1`)
	q.eval(`last().querySelector(".lr-who").scrollIntoView({ block: "center" }); box.scrollTop += 60; 1`) // its head is out of sight above, or nearly

	// What the block does by itself while the others are written: it says more, and is some lines taller.
	p.untilTrue(`(() => { run().says = "Whoever is free takes the next piece. ".repeat(40); window.moved = at(read) - was; return last().querySelector(".plan-summary").textContent.length > 1000; })()`, "saying more in its block")
	if got := p.eval(`moved`); got != "0" {
		t.Errorf("the block grew, and the line being read moved by %s px", got)
	}
	rests()
	hydraDone(t, a, id)
	over := `run().state === "done" && /autumn n:/.test(last().querySelector(".lr-made").innerText) && !last().querySelector(".caret")`
	p.untilTrue(over, "showing all of it")
	if got := p.eval(`[at(read) - was, last().querySelector(".lr-in").hidden, /^Done: /.test(last().querySelector(".plan-phase").textContent)].join()`); got != "0,false,true" {
		t.Errorf("as the run ended, the line being read moved, the block is folded, and it says that it's done: %s", got)
	}
	q.untilTrue(over, "showing all of it")
	if got := q.eval(`(() => { const top = at(last().querySelector(".plan")) - at(box), text = at(last().querySelector(".lr-made p")) - at(box); return [last().querySelector(".lr-in").hidden, top >= 0 && top <= 8, text > 40 && text < 160, $("#to-bottom").hidden].join(); })()`); got != "true,true,true,true" {
		t.Errorf("for whoever watched the block: one line, in sight at the top, the first text below, and no arrow over it: %s %s", got, q.eval(`at(last().querySelector(".plan")) - at(box)`))
	}

	// Opened anew, it begins at its line as well, not at the end of the last text. A page that Chimera loads again, when it has been
	// brought up to date, finds the place it had, also at the end.
	q.eval(`newChat(); 1`)
	q.opens(id)
	q.untilTrue(`run().state === "done" && !live.opening`, "back in the chat")
	where := `Math.round(last().querySelector(".plan").getBoundingClientRect().top - $("#messages").getBoundingClientRect().top)`
	if got := q.eval(where); got != "8" {
		t.Errorf("opened again, its line is at %s px", got)
	}
	q.eval(`$("#messages").scrollTop = 1e6; 1`)
	end := q.eval(where)
	q.reloads("liveReload()")
	q.untilTrue(`!!last() && run().state === "done" && !live.opening && !live.back`, "back in its chat")
	if got := q.eval(where); got != end {
		t.Errorf("loaded again, its line is at %s px, and was at %s px", got, end)
	}
	for _, w := range []*aPage{p, q} {
		if e := w.errors(); e != "" {
			t.Errorf("errors on the page: %s", e)
		}
	}
}

// A message's edit was left open, and then all computers took the next one. Its box stays, with what's typed in it, and can't be
// sent any more, since the run would go with it. And whatever else Chimera refuses an edit for: nothing is gone from the page.
// (Until Dec 29 2026 the page took everything after the message away first, a run's work too, and asked then.)
func TestAnEditLeftOpen(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, o := switchApp(t)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	p := hydraWindow(t, srv.URL)
	p.eval(`(() => { const s = $("#sel-model"); s.value = "here:eyes:12b"; s.dispatchEvent(new Event("change", { bubbles: true })); window.form = () => $(".edit-form"); window.all = () => $$("#messages > .msg").map((x) => x._m.content || "a run").join(" | "); })(); 1`)
	o.next(toolsSay("Hello."))
	p.says("Say hello.")
	p.untilTrue(`last()._m.content === "Hello." && last()._m.status === "" && !chat.busy`, "answered")
	p.press(`#messages .msg.user [data-msg-act=edit]`)
	p.eval(`$("textarea", form()).value = "Say hello to the whole shop."; 1`)

	// Refused for a reason only Chimera knows: all is as it was, and says why.
	p.eval(`window.sends = window.fetch; window.fetch = (u, x) => (u === "/api/chat" ? Promise.resolve(new Response(JSON.stringify({ error: "the disk is full" }), { status: 409 })) : sends(u, x)); 1`)
	p.press(`.edit-form [type=submit]`)
	p.until("#toast", regexp.MustCompile(`^the disk is full$`))
	if got := p.eval(`[all(), $("textarea", form()).value, $("#messages .msg.user").classList.contains("editing"), chat.count, !!chat.busy].join(" / ")`); got != "Say hello. | Hello. / Say hello to the whole shop. / true / 2 / false" {
		t.Errorf("after a refusal: %s", got)
	}
	p.eval(`window.fetch = sends; 1`)

	o.answers = func(said string) string {
		if strings.Contains(said, "Write about ") {
			return "It comes, and it stays for a while."
		}
		return ""
	}
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	p.eval(`setHydra(true); 1`)
	p.says(seasons)
	p.untilTrue(`run().state === "done" && !chat.busy`, "done with the run")
	if got := p.eval(`[$("[type=submit]", form()).disabled, $("textarea", form()).value, $(".fine", form()).textContent].join(" / ")`); got != "true / Say hello to the whole shop. / What your computers made after it would go with it. Copy this into a new message instead." {
		t.Errorf("the box above a run: %s", got)
	}
	was := p.eval(`all()`)
	p.eval(`window.asked = 0; window.fetch = (u, x) => { if (u === "/api/chat") asked++; return sends(u, x); }; $("textarea", form()).focus(); form().requestSubmit(); 1`) // as Ctrl and Enter do
	p.eval(`new Promise((r) => setTimeout(r, 300)).then(() => 1)`)
	if got := p.eval(`all() + " / " + !!$("#messages .long-run .lr-made p") + " / " + asked`); got != was+" / true / 0" || !strings.HasPrefix(was, "Say hello. | Hello. | ") {
		t.Errorf("on the page: %s", got)
	}
	if e := p.errors(); e != "" {
		t.Errorf("errors on the page: %s", e)
	}
}

// A chat that ends with a finished run opens at its one line, with what came of it right below: a game whole, with the button that
// has it fill a phone, and a table's page, under which the rows that the reply has once more are put away. (On Dec 29 2026 a phone
// showed the words about a game's files, and the end of 40 rows of text 3,500 px below the table.)
func TestAFinishedRunOpensWithWhatItMade(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	homeOfItsOwn(t) // each run's folder is made in it
	a, srv, _, _ := chatServer(t)
	made := func(kind, name, words string) string {
		t.Helper()
		s, err := a.newRun(runReq{Title: "It", Goal: strings.Repeat("Make it, please. ", 30), Kind: kind, Phases: []RunPhase{{Name: "All of it"}}})
		if err != nil {
			t.Fatal(err)
		}
		from := t.TempDir()
		if err := os.WriteFile(filepath.Join(from, name), []byte(`<!doctype html><html><head><title>It</title></head><body style="height:3000px">Here it is.</body></html>`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := a.runBrings(context.Background(), s.ID, runBrought{Folder: from, Show: []string{name}}); err != nil {
			t.Fatal(err)
		}
		if err := a.endRun(s.ID, "done", func(_ *LongRun, m *SessionMessage) { m.Content = words }); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	game := made("hydra-game", "index.html", strings.Repeat("Space jumps, and X shoots for as long as you hold it.\n\n", 40))
	table := made("hydra-table", "Parks.html", "What stands out.\n\n| Park | State |\n| --- | --- |\n"+strings.Repeat("| Arches | Utah |\n", 40)+"\nAnd 24 more in the table's own page.")
	small := made("hydra-table", "Parks.html", "| Park | State |\n| --- | --- |\n"+strings.Repeat("| Arches | Utah |\n", 8))
	p := hydraWindow(t, srv.URL)
	p.eval(`setRail(false); 1`) // with room over a page for more than its buttons
	opened := func(what, id, want string) {
		t.Helper()
		p.eval(`newChat(); 1`)
		p.opens(id)
		p.untilTrue(`live.shown === "`+id+`" && !live.opening && !!$(".pagefile iframe")`, "showing "+what)
		if got := p.eval(`(() => { const r = (q) => $(q).getBoundingClientRect(), box = r("#messages"), page = r(".pagefile"), text = $(".lr-text");
  return [Math.round(r(".long-run .plan").top - box.top), page.bottom <= box.bottom ? "whole" : "longer", text ? text.querySelector("summary").textContent + (text.open ? ", open" : "") : $$(".lr-made .table-wrap").length + " table"].join(" | "); })()`); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	opened("a game", game, "8 | whole | 0 table")
	opened("a table", table, "8 | longer | As text: 40 rows")
	p.eval(`$(".lr-text").open = true; 1`)
	if _, err := a.sessions.Update(table, func(s *Session) { // as it does while more is looked up
		m := &s.Messages[len(s.Messages)-1]
		m.Content = strings.Replace(m.Content, "| Arches | Utah |\n", "| Arches | Utah |\n| Zion | Utah |\n", 1)
	}); err != nil {
		t.Fatal(err)
	}
	p.untilTrue(`$$(".lr-text tbody tr").length === 41 && $(".lr-text").open`, "still showing the rows as text, with one more")
	opened("a small table", small, "8 | longer | 1 table")
	if got := p.eval(`(() => { const bar = $(".preview-bar"); return Math.round(bar.getBoundingClientRect().right - $$(".btn", bar).pop().getBoundingClientRect().right); })()`); got != "8" {
		t.Errorf("the last button over a page is %s px from its edge", got)
	}

	// A chat that went on after its run opens at its end, as every chat does.
	if _, err := a.sessions.Update(table, func(s *Session) {
		s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: "Thanks.", At: time.Now()}, SessionMessage{Role: "assistant", Content: strings.Repeat("You're welcome.\n\n", 60), At: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	p.eval(`newChat(); 1`)
	p.opens(table)
	p.untilTrue(`/^You're welcome/.test(last()._m.content) && (() => { const b = $("#messages"); return b.scrollHeight - b.scrollTop - b.clientHeight < 2; })()`, "at the end of a chat that went on")

	// On a phone.
	p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	p.call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5})
	p.reloads("location.reload()")
	opened("a game on a phone", game, "8 | whole | 0 table")
	if got := p.eval(`[document.documentElement.classList.contains("touch"), ...$$(".preview-bar .btn").filter((x) => x.offsetWidth && x.getBoundingClientRect().right <= innerWidth).map((x) => x.textContent)].join()`); got != "true,Reload,Full screen,Open in a tab" {
		t.Errorf("over it on a phone: %s", got)
	}
	if got := p.eval(`$(".pagefile .preview-bar > .fine").offsetWidth`); got != "0" {
		t.Errorf("beside them, cut off: %s px of what's said of the file", got)
	}
	if e := p.errors(); e != "" {
		t.Errorf("errors on the page: %s", e)
	}
}
