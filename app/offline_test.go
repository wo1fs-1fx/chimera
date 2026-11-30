package main

import (
	"context"
	"net/http/httptest"
	"strings"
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
