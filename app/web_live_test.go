package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The page keeps itself up to date with what Chimera says (web/live.js, checked by testdata/web_live_test.js). It's
// given what a window really hears while a made-up network changes, and what the state came to each time, so the two
// sides can't drift apart.
func TestThePageKeepsItselfUpToDate(t *testing.T) {
	type heard struct {
		What  string          `json:"what"`
		Event string          `json:"event"`
		Data  json.RawMessage `json:"data"`
		State json.RawMessage `json:"state"`
	}
	free := freeSpace
	freeSpace = func(string) int64 { return 500_000_000_000 } // (what's free here changes while others write)
	t.Cleanup(func() { freeSpace = free })
	a, set := appInANetwork(t)
	srv := serveFor(t, a.routes())
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
	var all []heard
	take := func(what string, ev liveEvent) {
		b, err := json.Marshal(w.state)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, heard{what, ev.name, json.RawMessage(ev.data), b})
	}
	take("the state", w.next("the state"))
	w.next("the counts")
	job := func(j *DriveJob) func() {
		return func() {
			a.drives.mu.Lock()
			a.drives.job = j
			a.drives.mu.Unlock()
			a.notify()
		}
	}
	for _, c := range []struct {
		what   string
		change func()
	}{
		{"a setting", func() { a.updateConfig(func(c *Config) { c.ReplyMax = 8192 }) }},
		{"a drive at work", job(&DriveJob{Kind: "copy", Title: "Copying a model"})},
		{"done with it", job(nil)},
		{"two waiting", func() { set(func(s *NetSnapshot) { s.Queue = 2 }) }},
		{"more load", func() { set(func(s *NetSnapshot) { s.Devices[0].Load = &Load{GPU: 4, CPU: 7, Mem: 40} }) }},
		{"busy with other work", func() {
			set(func(s *NetSnapshot) { s.Devices[0].Elsewhere = 80; s.Devices[1].Load = &Load{GPU: 1, CPU: 1, Mem: 1} })
		}},
		{"no load any more", func() { set(func(s *NetSnapshot) { s.Devices[0].Elsewhere = 0; s.Devices[1].Load = nil }) }},
		{"the hub over Tailscale", func() { a.updateConfig(func(c *Config) { c.HubAddress = "100.101.102.103:7480" }) }},
		{"and by its name", func() { a.updateConfig(func(c *Config) { c.HubAddress = "hub.example.com:7480" }) }},
		{"a computer at work", func() {
			set(func(s *NetSnapshot) { s.Devices[1].Busy = 1; s.Devices[0].Load = &Load{GPU: 90, CPU: 20, Mem: 60} })
		}},
		{"a computer gone", func() { set(func(s *NetSnapshot) { s.Devices = s.Devices[:2] }) }},
		{"out of the network", func() { a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "", "" }) }},
	} {
		c.change()
		take(c.what, w.nextPart(c.what))
	}
	pageAgrees(t, "web_live_test.js", all)
}
