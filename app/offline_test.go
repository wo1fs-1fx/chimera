package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// An Offline chat (Session → Model) never leaves this computer, even with another one
// lending in the network that Best available would otherwise use.
func TestAnOfflineChatStaysOnThisComputer(t *testing.T) {
	mine, theirs := newThinkOllama(t), newThinkOllama(t)
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me := NewApp(t.TempDir(), 0, 0, mine.srv.URL)
	lend := NewApp(t.TempDir(), 0, 0, theirs.srv.URL)
	for _, a := range []*App{me, lend} {
		a.sysMu.Lock()
		a.sys = detectSysInfo()
		a.sysMu.Unlock()
		a.ollama.check()
	}
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	lend.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lend.node.membershipLoop()
	t.Cleanup(func() { lend.quitOnce.Do(func() { close(lend.quit) }) })
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		hub.mu.Lock()
		d := hub.st.Devices["w"]
		ok := d.lending && len(d.models) > 0
		hub.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the other computer never lent")
		}
	}
	ask := func(req chatReq) SessionMessage {
		t.Helper()
		gen, err := me.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, me, gen)
		s, _ := me.sessions.Get(gen.sessionID)
		return s.Messages[len(s.Messages)-1]
	}
	count := func(o *thinkOllama) int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.got) }

	// Best available, Offline, even with a target asked: the model here answers.
	m := ask(chatReq{Message: "hello there, how are you", Offline: true, Target: "w"})
	if m.Status != "" || !m.Local || count(mine) != 1 || count(theirs) != 0 {
		t.Fatalf("offline: %+v (mine %d, theirs %d)", m, count(mine), count(theirs))
	}
	// Without Offline the network picks the computer that's lending.
	m = ask(chatReq{Message: "hello there, how are you"})
	if m.Status != "" || m.Local || count(theirs) != 1 {
		t.Fatalf("through the network: %+v (mine %d, theirs %d)", m, count(mine), count(theirs))
	}

	// A DeepSeek chat that's Offline can't ask another computer either.
	ts := &toolSet{app: me, offline: true}
	out, shown, failed := ts.askComputer(context.Background(), toolArgs{Task: "say hello"})
	if !failed || !strings.Contains(out, "Offline") || !strings.Contains(shown, "Offline") || count(theirs) != 1 {
		t.Fatalf("ask_computer while offline: %q %q %v", out, shown, failed)
	}
}

// standInHub is a network's hub as far as a chat and its ratings need one: it takes every
// request and keeps what it was told.
type standInHub struct {
	srv *httptest.Server
	mu  sync.Mutex
	got []string // each request's method, path and body
}

func newStandInHub(t *testing.T) *standInHub {
	h := &standInHub{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.got = append(h.got, r.Method+" "+r.URL.Path+" "+string(body))
		h.mu.Unlock()
		io.WriteString(w, `{"ok":true,"queued":true}`)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

// told is what the hub has been told since the last time it was asked.
func (h *standInHub) told() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	got := h.got
	h.got = nil
	return got
}

// A reply written Offline stays on this computer when it's rated, too: the thumb and its note are
// kept in the chat, and the network's hub hears nothing, neither then nor once the wait for a note
// is over. Any other reply's rating still goes there, with the question and the reply.
func TestRatingAnOfflineReplyTellsTheHubNothing(t *testing.T) {
	ollama, hub := newThinkOllama(t), newStandInHub(t)
	a := NewApp(t.TempDir(), 0, 0, ollama.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner, c.WebOff = hub.srv.URL, "tok", "Studio", "Sam", true
	})
	// say sends a message and returns the chat, and where its reply is.
	say := func(req chatReq) (string, int) {
		t.Helper()
		req.Model = "llama3.1:8b"
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		return s.ID, len(s.Messages) - 1
	}
	reply := func(id string, i int) SessionMessage {
		s, err := a.sessions.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		return s.Messages[i]
	}
	// rate is the page's thumb (and its note): what Chimera answers.
	rate := func(id string, i, stars int, note string, send bool) map[string]any {
		t.Helper()
		rr := httptest.NewRecorder()
		a.handleFeedback(rr, httptest.NewRequest("POST", "/api/feedback", strings.NewReader(mustJSON(map[string]any{
			"session_id": id, "index": i, "rating": stars, "note": note, "send": send}))))
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != 200 {
			t.Fatalf("rating: %d %s", rr.Code, rr.Body)
		}
		return out
	}
	waits := func(id string, i int) bool { // for a note, then goes by itself
		feedbackTimers.mu.Lock()
		defer feedbackTimers.mu.Unlock()
		return feedbackTimers.timers[fmt.Sprintf("%s:%d", id, i)] != nil
	}

	chat, at := say(chatReq{Message: "what should I ask about my knee", Offline: true})
	if !reply(chat, at).Offline {
		t.Error("the reply isn't marked as written Offline")
	}
	for _, r := range []struct {
		what  string
		stars int
		note  string
		send  bool
	}{{"a thumbs up", 5, "", false}, {"a thumbs up with what worked", 5, "short and clear", true}, {"a thumbs down", 1, "", true}} {
		out := rate(chat, at, r.stars, r.note, r.send)
		if out["offline"] != true || out["sent"] == true || out["waiting"] == true || waits(chat, at) {
			t.Errorf("%s: the page was told %v (waiting to be sent: %v)", r.what, out, waits(chat, at))
		}
		if m := reply(chat, at); m.Rating != r.stars || m.RatingNote != r.note || m.RatingSent {
			t.Errorf("%s isn't kept in the chat as it was given: %+v", r.what, m)
		}
		if _, sent, err := a.sendFeedback(chat, at); sent || err != nil { // as when the wait for a note is over
			t.Errorf("%s was sent later: %v %v", r.what, sent, err)
		}
		if told := hub.told(); len(told) != 0 {
			t.Errorf("%s: the hub was told %q", r.what, told)
		}
		feedbackTimers.stop(fmt.Sprintf("%s:%d", chat, at))
	}

	// Another reply in the same chat, not Offline: a thumbs down goes, with its own words only.
	chat, at = say(chatReq{SessionID: chat, Message: "name three birds", Here: true})
	if reply(chat, at).Offline {
		t.Error("a reply that wasn't Offline is marked so")
	}
	out, told := rate(chat, at, 1, "", true), hub.told()
	if out["sent"] != true || out["offline"] != nil || len(told) != 1 || !strings.HasPrefix(told[0], "POST /v1/feedback ") ||
		!strings.Contains(told[0], `"rating":1`) || !strings.Contains(told[0], "name three birds") || !strings.Contains(told[0], `"response":"ok"`) || strings.Contains(told[0], "knee") {
		t.Fatalf("an ordinary thumbs down: the page was told %v, the hub %q", out, told)
	}
	// And a thumbs up waits for what worked, then goes with it.
	chat, at = say(chatReq{SessionID: chat, Message: "name three fish", Here: true})
	if out := rate(chat, at, 5, "", false); out["waiting"] != true || !waits(chat, at) || len(hub.told()) != 0 {
		t.Fatalf("an ordinary thumbs up should wait for a note first: %v", out)
	}
	out, told = rate(chat, at, 5, "just the names", true), hub.told()
	if out["sent"] != true || out["queued"] != true || len(told) != 1 || !strings.Contains(told[0], "name three fish") || !strings.Contains(told[0], "just the names") {
		t.Fatalf("an ordinary thumbs up: the page was told %v, the hub %q", out, told)
	}

	// The mark goes with the reply, not the chat: written again Offline it's Offline, and back.
	for _, off := range []bool{true, false} {
		if chat, at = say(chatReq{SessionID: chat, Regenerate: true, Offline: off, Here: !off}); reply(chat, at).Offline != off {
			t.Errorf("written again with Offline %v, the reply says %v", off, reply(chat, at).Offline)
		}
	}
}

// The reply that follows Chimera's own message (the models a game asked for, characters.go) is
// Offline when the one that asked was, so its rating stays here as well.
func TestTheReplyAfterChimerasMessageStaysOffline(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	sword, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "sword", Kind: kindWeapon, Look: "a sword"}, Data: []byte("glTF"), MIME: "model/gltf-binary"})
	if err != nil {
		t.Fatal(err)
	}
	dir := writeTestSkill(t, a.skills.dir, "duel", "Duel starter.", "duel, fight", testSkillPage, "")
	md, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  assets: \"true\"\n", 1)), 0o644)
	trustSkill(t, a.skills, "duel")
	for _, off := range []bool{true, false} {
		s := a.sessions.New()
		s.Folder = t.TempDir()
		s.Messages = []SessionMessage{{Role: "user", Content: "/duel with a sword"}, {Role: "assistant", Status: "pending", GenID: "asks"}}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		gen := &generation{id: "asks", sessionID: s.ID, status: "running", subs: map[chan genEvent]struct{}{}, skillNames: []string{"duel"}}
		gen.emit(genEvent{Type: "delta", Content: "```" + assetsFence + "\n" + mustJSON([]map[string]any{{"name": "sword", "kind": kindWeapon, "look": "a sword", "shelf": sword.ID}}) + "\n```"})
		next, asked := a.gens.assetsFor(context.Background(), gen, chatReq{Model: "qwen3:14b", Offline: off, Here: !off})
		if !asked || next == nil || next.user.By != byChimera || next.reply.Offline != off || next.req.Offline != off {
			t.Fatalf("Offline %v: asked %v, next %+v (%s)", off, asked, next, gen.note)
		}
	}
}

// Nor does the page ask what worked of a reply written Offline, or say its rating was shared
// (testdata/web_rate_test.js, with Node).
func TestThePageKeepsAnOfflineRatingHere(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_rate_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
