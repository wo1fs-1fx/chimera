package main

import (
	"context"
	"strings"
	"testing"
)

// A trial of the orchestrator is let into the network of whoever tries it, and sees and asks only the computers they said it
// may. A release sees and asks them all.
func TestATrialAsksOnlyTheComputersItWasGiven(t *testing.T) {
	t.Cleanup(func() { trialOnly = nil; trialIDs.Store(nil) })
	r := newBeatRig(t)
	apps := map[string]*App{}
	for _, name := range []string{"Attic", "Laptop", "Trial"} {
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		if err := a.joinNetwork(addrOf(r.srv), r.hub.Invite(), "Sam", name); err != nil {
			t.Fatal(err)
		}
		apps[name] = a
	}
	a := apps["Trial"]
	id := func(name string) string { return apps[name].config().DeviceID }
	sees := func() string {
		a.node.heartbeat()
		var names []string
		for _, d := range a.node.devices() {
			names = append(names, d.Name)
		}
		return strings.Join(names, ", ")
	}
	came := func() (n int) { // to the network, to be given to a computer
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, q := range r.reqs {
			if q.path == "/v1/steps" {
				n++
			}
		}
		return n
	}
	ask := func(target string) string { // a job and a Head: "asked" when both got to the network, which says no by itself (nobody lends)
		c, err := a.node.client()
		if err != nil {
			t.Fatal(err)
		}
		was, said := came(), ""
		for _, q := range []submitReq{{Target: target, Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, {Target: target, Kind: "run_plugin", Plugin: "songs", Input: []byte(`{}`)}} {
			if _, err := c.Submit(context.Background(), q); err != nil {
				said = err.Error()
			}
		}
		switch came() - was {
		case 0:
			return said
		case 2:
			return "asked"
		}
		return "half asked"
	}

	if got := sees(); trialOnly != nil || got != "Attic, Laptop, Trial" || ask("") != "asked" || ask(id("Laptop")) != "asked" {
		t.Errorf("a release: it sees %s, asks any: %s, asks the laptop: %s", got, ask(""), ask(id("Laptop")))
	}
	const no = "this trial of the orchestrator may only ask "
	for _, c := range []struct {
		may, sees, any, attic, laptop string
	}{
		{"", "Trial", no + "this computer", no + "this computer", no + "this computer"},
		{"attic", "Attic, Trial", no + "attic", "asked", no + "attic"},
		{"Attic,Laptop,Cellar", "Attic, Laptop, Trial", no + "Attic, Laptop and Cellar", "asked", "asked"},
	} {
		trialOnly = trialNames(c.may)
		if got := sees(); got != c.sees {
			t.Errorf("%q: it sees %s, not %s", c.may, got, c.sees)
		}
		if any, attic, laptop := ask(""), ask(id("Attic")), ask(id("Laptop")); any != c.any || attic != c.attic || laptop != c.laptop {
			t.Errorf("%q: any %q, the attic %q, the laptop %q", c.may, any, attic, laptop)
		}
	}
}
