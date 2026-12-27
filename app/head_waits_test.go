package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A Head that only waits for its computer's graphics card is known to a chat, where the chat may go.
func TestAHeadThatWaitsForItsCard(t *testing.T) {
	painter := func(note string) PluginInfo {
		return PluginInfo{ID: "paints", Name: "Paints", Version: "1", Summary: "draws pictures of anything", TaskKinds: []string{"image-generation"},
			Accepts: []string{"image/png"}, OptionalInput: true, Produces: []string{"image/png"}, Note: note}
	}
	busy := "paused while Qwen 4 has the GPU"
	fx4 := func(edit func(*DeviceView)) []DeviceView {
		d := DeviceView{ID: "fx4", Name: "FX4", Owner: "Bo", Online: true, Lending: true, LendPlugins: true, Profile: DeviceProfile{Plugins: []PluginInfo{painter(busy)}}}
		if edit != nil {
			edit(&d)
		}
		return []DeviceView{{ID: "me", Name: "Studio", Owner: "Sam", Online: true, Lending: true}, d}
	}
	for _, c := range []struct {
		what       string
		edit       func(*DeviceView)
		text, mime string
		scope      pluginScope
		want       bool
	}{
		{"asked for a picture", nil, "draws pictures of a fox", "", pluginScope{}, true},
		{"on that computer", nil, "draws pictures of a fox", "", pluginScope{Target: "fx4"}, true},
		{"with a picture of the person's", nil, "", "image/png", pluginScope{Target: "fx4"}, true},
		{"on another computer", nil, "draws pictures of a fox", "", pluginScope{Target: "me"}, false},
		{"something it doesn't do", nil, "what's the capital of Peru?", "", pluginScope{}, false},
		{"with a song", nil, "", "audio/mpeg", pluginScope{}, false},
		{"only on the person's own computers", nil, "draws pictures of a fox", "", pluginScope{Private: true}, false},
		{"only on the person's own, and it's theirs", func(d *DeviceView) { d.Owner = "Sam" }, "draws pictures of a fox", "", pluginScope{Private: true}, true},
		{"it's off", func(d *DeviceView) { d.Online = false }, "draws pictures of a fox", "", pluginScope{}, false},
		{"it isn't lending", func(d *DeviceView) { d.Lending = false }, "draws pictures of a fox", "", pluginScope{}, false},
		{"it lends no tools", func(d *DeviceView) { d.LendPlugins = false }, "draws pictures of a fox", "", pluginScope{}, false},
		{"the person's own lends no tools to others", func(d *DeviceView) { d.LendPlugins, d.Owner = false, "Sam" }, "draws pictures of a fox", "", pluginScope{}, true},
		{"this tool is kept to its owner", func(d *DeviceView) { d.Profile.Plugins[0].NotLent = true }, "draws pictures of a fox", "", pluginScope{}, false},
		{"it lacks a model", func(d *DeviceView) { d.Profile.Plugins[0].Note = "ComfyUI isn't answering" }, "draws pictures of a fox", "", pluginScope{}, false},
		{"a pair's layers are there", func(d *DeviceView) { d.Profile.Plugins[0].Note = "paused while it holds FX2's layers" }, "draws pictures of a fox", "", pluginScope{}, false},
	} {
		got := waitingHeads(fx4(c.edit), "Sam", c.text, c.mime, c.scope)
		if (len(got) == 1) != c.want {
			t.Errorf("%s: %+v", c.what, got)
		} else if c.want && (got[0].ID != "paints" || !got[0].waits) {
			t.Errorf("%s: %+v", c.what, got[0])
		}
	}
}

// For real, through a hub: while a model has the graphics card of the only computer that can do it, a chat says what it
// waits for, and its Head runs as soon as the card is free. Stop ends the wait, and so does the Head's going.
func TestAChatWaitsForAnotherComputersGraphicsCard(t *testing.T) {
	defer func(was time.Duration) { headWaitLook = was }(headWaitLook)
	headWaitLook = 40 * time.Millisecond
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	pic := circlePNG(t, 320, 200)
	lend, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	seeingHead(t, lend.dataDir, "paints", []string{"image-edit"}, `,"gpu":true`, false, pic)
	seeingHead(t, lend.dataDir, "listens", nil, "", true, pic) // another one there, which needs no graphics card, and does something else
	other := filepath.Join(lend.dataDir, "plugins", "listens", "plugin.json")
	b, _ := os.ReadFile(other)
	if err := os.WriteFile(other, []byte(strings.NewReplacer("makes things from pictures", "writes down speech", `"image/png","image/jpeg"`, `"audio/wav"`, "mesh-generation", "speech").Replace(string(b))), 0o600); err != nil {
		t.Fatal(err)
	}
	lend.tools.scan()
	me, _ := pictureApp(t, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	lend.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Bo" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Bo", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	if err := lend.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	go lend.node.membershipLoop()
	t.Cleanup(func() { lend.quitOnce.Do(func() { close(lend.quit) }) })
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	over := make(chan struct{})
	t.Cleanup(func() { close(over) })
	go func() { // what the network says reaches the Studio, as with its heartbeats
		for {
			select {
			case <-over:
				return
			case <-time.After(60 * time.Millisecond):
				me.node.heartbeat()
			}
		}
	}()
	paused := func() { // until the Studio has heard it
		t.Helper()
		for end := time.Now().Add(15 * time.Second); ; time.Sleep(30 * time.Millisecond) {
			for _, d := range me.node.devices() {
				if pi, _ := headIn(d.Profile, "paints"); d.ID == "w" && d.Lending && pi.ID != "" && !pi.Have {
					return
				}
			}
			if time.Now().After(end) {
				t.Fatalf("FX4's Head never was paused: %+v", me.node.devices())
			}
		}
	}
	ask := func() (*generation, func() (SessionMessage, []string)) {
		t.Helper()
		gen, err := me.gens.Start(chatReq{Message: "makes things from pictures: a hat on it", Target: "w", Images: []chatImage{{Name: "fox.png", Data: base64.StdEncoding.EncodeToString(pic)}}})
		if err != nil {
			t.Fatal(err)
		}
		return gen, func() (SessionMessage, []string) {
			waitSaved(t, me, gen)
			s, _ := me.sessions.Get(gen.sessionID)
			var files []string
			for _, f := range s.Messages[1].Files {
				files = append(files, f.Name)
			}
			return s.Messages[1], files
		}
	}
	said := func(gen *generation, words string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			gen.mu.Lock()
			now := gen.statusMsg
			gen.mu.Unlock()
			if strings.Contains(now, words) {
				return
			} else if time.Now().After(end) {
				t.Fatalf("the reply says %q, not %q", now, words)
			}
		}
	}

	paused()
	gen, saved := ask()
	said(gen, "FX4's graphics card is with Fake Flash right now. Head paints comes after it.")
	stopped, stoppedOver := ask()
	said(stopped, "comes after it")
	me.gens.Cancel(stopped.id)
	if m, files := stoppedOver(); m.Status != "cancelled" || len(files) > 0 {
		t.Errorf("a stopped one: %q %v %q", m.Status, files, m.Error)
	}
	// What a game asks for counts on it too, and waits.
	var fx4 assetMaker
	for _, m := range me.assetMakers(pluginScope{}) {
		if m.Device == "w" {
			fx4 = m
		}
	}
	if !me.cardTaken(fx4) || me.cardTaken(assetMaker{Device: "a"}) || me.cardTaken(assetMaker{}) {
		t.Error("whose graphics card is taken isn't told apart")
	}
	if fx4.Image != "paints" || fx4.Draw != "paints" || !fx4.Edits {
		t.Fatalf("FX4 as one that makes things for a game: %+v", fx4)
	}
	type made struct {
		files []StepFile
		err   error
	}
	told, hat := make(chan string, 1), make(chan made, 1)
	go func() {
		files, _, err := me.runHeadStep(context.Background(), fx4, fx4.Image, assetInput("a hat", nil, "", nil), func(s string, _ float64) {
			select {
			case told <- s:
			default:
			}
		})
		hat <- made{files, err}
	}()
	if s := <-told; s != "FX4's graphics card is with Fake Flash right now. Head paints comes after it." {
		t.Errorf("the game's step says %q", s)
	}
	lend.engines.Stop("fake")
	if m := <-hat; m.err != nil || len(m.files) != 1 || m.files[0].Name != "drawn.png" {
		t.Errorf("the game's hat: %+v %v", m.files, m.err)
	}
	if m, files := saved(); m.Status != "" || len(files) != 1 || files[0] != "seen.png" || m.Device != "FX4" {
		t.Errorf("once the card was free: %q %q, files %v, on %s", m.Status, m.Error, files, m.Device)
	}

	// Gone while a chat waited for it: it says so.
	if err := lend.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	paused()
	gen, saved = ask()
	said(gen, "comes after it")
	lend.node.Disconnect("now")
	if m, _ := saved(); m.Status != "error" || !strings.Contains(m.Error, "has gone or can't run it any more. Try again, or pick another one.") {
		t.Errorf("after FX4 left: %q %q", m.Status, m.Error)
	}
}

// Words that a waiting Head would take go to it too, unless a Head on this computer can do it now.
func TestWordsWaitForAHeadUnlessOneIsHere(t *testing.T) {
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me, _ := pictureApp(t, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) {
		c.DeviceID, c.HubAddress, c.Token, c.DeviceName, c.Owner = "a", hubSrv.URL, "tok-a", "Studio", "Sam"
	})
	painter := PluginInfo{ID: "paints", Name: "Paints foxes", Version: "1", Summary: "paints foxes", WhenToUse: "paints foxes", Tags: []string{"paints", "foxes"}, Produces: []string{"image/png"}, Note: "paused while Qwen 4 has the GPU"}
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now().Add(time.Minute), lending: true, ollamaOK: true, profile: DeviceProfile{Plugins: []PluginInfo{painter, {ID: "holds", Name: "Holds", Note: "paused while it holds FX2's layers"}}}}
	hub.tokens["tok-a"] = "a"
	hub.mu.Unlock()
	me.node.heartbeat()
	for _, to := range []string{"", "w"} {
		c := me.headFor(context.Background(), "paints foxes", "", pluginScope{Target: to})
		if c == nil || c.ID != "paints" || !c.waits || c.local {
			t.Fatalf("Run on %q: %+v, of %+v", to, c, waitingHeads(me.node.devices(), "Sam", "paints foxes", "", pluginScope{Target: to}))
		}
		if p, _, err := me.choosePlugin(context.Background(), "paints foxes", "", pluginScope{Target: to}); err != nil || p.ID != "paints" || !p.waits {
			t.Fatalf("Run on %q: %+v %v", to, p, err)
		}
	}
	// Nothing waits for a Head that isn't there, or that can't run for another reason: who is asked for it says so.
	for _, id := range []string{"nobody-has-it", "holds"} {
		if err := me.waitForHead(context.Background(), id, pluginScope{}, func(s string) { t.Errorf("%s: %s", id, s) }); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	installHead(t, me, "sketches", "Sketches", false)
	me.tools.mu.Lock()
	m := &me.tools.plugins["sketches"].Manifest
	m.Summary, m.WhenToUse, m.Tags = "paints foxes", "paints foxes", []string{"paints", "foxes"}
	me.tools.mu.Unlock()
	for to, want := range map[string]string{"": "sketches", "w": "paints"} {
		if c := me.headFor(context.Background(), "paints foxes", "", pluginScope{Target: to}); c == nil || c.ID != want || c.waits != (want == "paints") || c.local != (want == "sketches") {
			t.Errorf("with one here, Run on %q: %+v", to, c)
		}
		if p, _, err := me.choosePlugin(context.Background(), "paints foxes", "", pluginScope{Target: to}); err != nil || p.ID != want || p.local != (want == "sketches") {
			t.Errorf("with one here, Run on %q: %+v %v", to, p, err)
		}
	}
}

// Of a game's things, a computer whose graphics card is taken gets only what no other can make, and what waits says so.
func TestAComputerWhoseCardIsTakenLeavesTheWorkToOthers(t *testing.T) {
	fx4, fx2 := assetMaker{Device: "fx4", Name: "FX4", Image: "pic", Mesh: "mesh", Paints: true}, assetMaker{Device: "fx2", Name: "FX2", Image: "pic"}
	crate := &assetJob{made: assetMade{assetAsk: assetAsk{Name: "crate", Kind: kindObject}}}
	step := func(kind string) *assetStep { return &assetStep{job: crate, kind: kind, avoid: map[string]bool{}} }
	taken := true
	r := &assetRun{makers: []assetMaker{fx4, fx2}, taken: func(m assetMaker) bool { return taken && m.Device == "fx4" }}
	r.setup()
	next := func(m assetMaker, ready ...*assetStep) string {
		r.ready, r.wakeAt = ready, time.Time{}
		if s := r.nextLocked(m); s != nil {
			return s.kind
		}
		return "nothing"
	}
	r.mu.Lock()
	if got := next(fx4, step("picture")); got != "nothing" || time.Until(r.wakeAt) <= 0 || time.Until(r.wakeAt) > headWaitLook {
		t.Errorf("a picture FX2 can make: %s, and it looks again in %s", got, time.Until(r.wakeAt))
	}
	if got := next(fx4, step("picture"), step("mesh")); got != "mesh" {
		t.Errorf("a shape only it can make: %s", got)
	}
	if got := next(fx2, step("picture")); got != "picture" {
		t.Errorf("FX2: %s", got)
	}
	slow := step("picture")
	slow.lane, slow.began = "fx2", time.Now().Add(-time.Hour)
	r.going = []*assetStep{slow}
	if s := r.secondLocked(fx4); s != nil {
		t.Errorf("what takes too long on FX2 begins on FX4 too: %+v", s)
	}
	taken = false
	if got := next(fx4, step("picture")); got != "picture" {
		t.Errorf("once its card is free: %s", got)
	}
	if s := r.secondLocked(fx4); s == nil {
		t.Error("once its card is free it doesn't help with what takes too long on FX2")
	}
	r.mu.Unlock()

	var mu sync.Mutex
	var said []string
	run := &assetRun{makers: []assetMaker{fx4}, taken: func(assetMaker) bool { return true },
		run: func(_ context.Context, _ assetMaker, _ string, _ []byte, progress func(string, float64)) ([]StepFile, string, error) {
			progress("FX4's graphics card is with Qwen 4 right now", -1)
			time.Sleep(1100 * time.Millisecond) // the words are told once a second
			progress("FX4's graphics card is with Qwen 4 right now", -1)
			time.Sleep(1100 * time.Millisecond)
			progress("Drawing", 0.5)
			return []StepFile{{Name: "p.png", Data: propPicture(t)}}, "", nil
		},
		progress: func(s string, f float64) {
			mu.Lock()
			said = append(said, fmt.Sprintf("%s %.2f", s, f))
			mu.Unlock()
		}}
	if j := run.Make(context.Background(), []assetAsk{{Name: "mud", Kind: kindGround, Look: "wet mud"}})[0]; j.err != nil || len(j.made.Data) == 0 {
		t.Fatalf("the mud: %v", j.err)
	}
	mu.Lock()
	defer mu.Unlock()
	if all := strings.Join(said, "\n"); !strings.Contains(all, "Making the mud: texture of mud once FX4's graphics card is free… 0.00\n") || !strings.Contains(all, "Making the mud: texture of mud on FX4… 0.47") {
		t.Errorf("it said:\n%s", all)
	}
	if took := run.took["fx4 surface"]; took < time.Second || took > 2*time.Second {
		t.Errorf("the wait counts as its time: %s", took)
	}
}
