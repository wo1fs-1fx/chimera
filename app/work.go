package main

// Is this computer in the middle of something? An update waits until it isn't, the window says
// what it is before quitting, and a newer build started by hand asks before it cuts anything off.
// One list, made from every part of Chimera that keeps something going, so nothing is forgotten:
// GET /api/work.

import (
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

// workItem is one thing under way, in words that go after "in the middle of something: ".
type workItem struct {
	What string `json:"what"`
	// Never: stopping it halfway would do harm (drives being made into a stripe), so nothing may.
	Never bool `json:"never,omitempty"`
	// Others: another computer asked for it, not the person here.
	Others bool `json:"others,omitempty"`
	// Elsewhere: another computer does it, so it takes nothing from this one (timing.go).
	Elsewhere bool `json:"-"`
}

// workView is GET /api/work.
type workView struct {
	Items []workItem `json:"items"`
	// Lending: whether this computer lends, for the copy that takes this one's place (resume.go). One
	// that's finishing up because its window's program has gone counts as it was before that.
	Lending bool `json:"lending"`
	// Serves is how many other computers have this one as their network's host now: they lose the
	// network when it quits.
	Serves  int    `json:"serves,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"` // its window is put away
	Version string `json:"version"`
	Built   string `json:"built,omitempty"`
}

func (v workView) words() []string {
	var out []string
	for _, it := range v.Items {
		out = append(out, it.What)
	}
	return out
}

func (a *App) workNow() workView {
	return workView{Items: append(a.inTheWay(), a.goesOnLater()...), Lending: a.lendingWish(), Serves: a.hubServes(), Hidden: a.shell.hidden(), Version: Version, Built: builtWords()}
}

// lendingWish is whether this computer lends as far as its person is concerned.
func (a *App) lendingWish() bool {
	if a.aloneLending.Load() || a.lendSoon.Load() {
		return true
	}
	a.node.mu.Lock()
	defer a.node.mu.Unlock()
	return a.node.connecting || a.node.lending && !a.node.draining
}

// inTheWay is everything that would be cut off if Chimera stopped now. Empty: nothing would. An
// engine that's up and idle isn't in the way (it starts again when it's needed), nor is a skill's
// test (it's made again).
func (a *App) inTheWay() []workItem {
	out := []workItem{}
	add := func(what string) { out = append(out, workItem{What: what}) }

	titles := map[string]string{}
	for _, id := range a.gens.writing() {
		add("a reply is being written" + a.inChat(titles, id))
	}
	for _, id := range a.tasks.going() {
		add("a long task is running" + a.inChat(titles, id))
	}
	for id, n := range a.gens.jobsGoing() {
		out = append(out, workItem{What: countOf(n, "job", "jobs") + " on other computers " + map[bool]string{true: "is", false: "are"}[n == 1] + " still going" + a.inChat(titles, id), Elsewhere: true})
	}
	for _, id := range vmcChatsBusy() {
		add("the visual memory is being updated" + a.inChat(titles, id))
	}
	for _, l := range a.commandsGoing() {
		add("a command is left running" + a.inChat(titles, l.chat) + ": " + shortLine(l.line, 60))
	}
	if len(a.charactersTurn) > 0 {
		add("models and pictures are being made for a chat")
	}

	a.node.mu.Lock()
	lent := map[string]int{}
	for _, rs := range a.node.running {
		lent[firstOf(rs.RequesterDevice, rs.Requester, "another computer")]++
	}
	a.node.mu.Unlock()
	names := make([]string, 0, len(lent))
	for n := range lent {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, workItem{What: "it's working for " + n, Others: n != a.config().DeviceName})
	}
	if h := a.cable.Holding(); h != "" {
		out = append(out, workItem{What: "it's holding " + h + "'s layers over the cable", Others: true})
	}
	if n := a.hubBusy(); n > 0 {
		out = append(out, workItem{What: "the network it hosts is working on " + countOf(n, "step", "steps"), Others: true, Elsewhere: true})
	}

	if j := a.drives.Job(); j != nil && j.State == "running" {
		out = append(out, workItem{What: "a drive job is running: " + j.Title, Never: !j.CanStop})
	}
	if j := a.cable.Job(); j != nil && j.State == "running" {
		add(j.underWay())
	}
	if a.comfy.working() > 0 {
		add("a " + a.comfyMaking() + " is being made")
	}
	for _, name := range a.assetTools.installing() {
		add(name + " is being installed")
	}
	if name := a.docs.indexing(); name != "" {
		add("documents are being indexed: " + name)
	}
	if n := a.edit3d.View().Open; n > 0 {
		add("a 3D model is open for editing")
	}
	out = append(out, a.underWayNow()...)
	if len(out) == 0 && chromesAtWork() > 0 { // what they're for is named above, all but a skill's test
		add("a page is being checked")
	}
	return out
}

// inChat is `in "<the chat's title>"`, or nothing for a chat that can't be read.
func (a *App) inChat(titles map[string]string, id string) string {
	if len(titles) == 0 {
		for _, s := range a.sessions.ListAll() {
			titles[s.ID] = s.Title
		}
	}
	if t := strings.TrimSpace(titles[id]); t != "" {
		return " in “" + t + "”"
	}
	return ""
}

// ---------- long requests ----------

// underWay notes something long that nothing else keeps a record of (a model being downloaded, a
// chat being compacted) until the function it returns is called.
func (a *App) underWay(what string) func() {
	a.wayMu.Lock()
	defer a.wayMu.Unlock()
	if a.way == nil {
		a.way = map[int]string{}
	}
	a.wayNext++
	id := a.wayNext
	a.way[id] = what
	return func() {
		a.wayMu.Lock()
		delete(a.way, id)
		a.wayMu.Unlock()
	}
}

func (a *App) underWayNow() []workItem {
	a.wayMu.Lock()
	defer a.wayMu.Unlock()
	ids := make([]int, 0, len(a.way))
	for id := range a.way {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var out []workItem
	for _, id := range ids {
		out = append(out, workItem{What: a.way[id]})
	}
	return out
}

// ---------- what each part keeps going ----------

// writing is the chats a reply is being written in now.
func (g *GenManager) writing() []string {
	g.mu.Lock()
	gens := make([]*generation, 0, len(g.gens))
	for _, gen := range g.gens {
		gens = append(gens, gen)
	}
	g.mu.Unlock()
	var out []string
	for _, gen := range gens {
		gen.mu.Lock()
		if gen.status == "running" || !gen.kept {
			out = append(out, gen.sessionID)
		}
		gen.mu.Unlock()
	}
	sort.Strings(out)
	return out
}

// beingWritten leaves the chat list's light to the chats whose reply is being written now. One that was cut off, as
// Chimera was killed or the computer lost its power, says so in its file until the chat is opened.
func (a *App) beingWritten(list []SessionSummary) []SessionSummary {
	now := append(a.gens.writing(), a.tasks.going()...)
	runs := a.gens.runsGoing()
	for i := range list {
		list[i].Pending = list[i].Pending && slices.Contains(now, list[i].ID) || list[i].Steps > 0 && runs[list[i].ID] || list[i].Hydra && a.hydraLeads(list[i].ID) // also between two steps
	}
	return list
}

// jobsGoing is how many jobs each chat still has on other computers.
func (g *GenManager) jobsGoing() map[string]int {
	g.jobsMu.Lock()
	all := make([]*engineJobs, 0, len(g.chatJobs))
	for _, ej := range g.chatJobs {
		all = append(all, ej)
	}
	g.jobsMu.Unlock()
	out := map[string]int{}
	for _, ej := range all {
		ej.mu.Lock()
		for _, j := range ej.jobs {
			if !j.over() {
				out[ej.chat]++
			}
		}
		ej.mu.Unlock()
	}
	return out
}

// going is the chats a long task runs in now.
func (t *TaskManager) going() []string {
	t.mu.Lock()
	runs := make([]*taskRun, 0, len(t.runs))
	for _, r := range t.runs {
		runs = append(runs, r)
	}
	t.mu.Unlock()
	var out []string
	for _, r := range runs {
		r.mu.Lock()
		if !r.finished || !r.kept {
			out = append(out, r.sessionID)
		}
		r.mu.Unlock()
	}
	sort.Strings(out)
	return out
}

// installing is the picture and 3D tools being installed, or waiting their turn.
func (t *AssetTools) installing() []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	for _, id := range append([]string{t.run}, t.queue...) {
		if spec, ok := assetToolSpecOf(id); ok && id != "" {
			out = append(out, spec.Name)
		}
	}
	return out
}

// indexing is the collection being indexed now, by name.
func (d *DocStore) indexing() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job == nil || !d.job.Ended.IsZero() {
		return ""
	}
	return firstOf(d.job.Name, "a collection")
}

// hubBusy is how many steps the network this computer hosts has waiting or at work (not the library's
// own, which are made again), and the helper model's copies it's handing out.
func (a *App) hubBusy() int {
	a.hubMu.Lock()
	h := a.hub
	a.hubMu.Unlock()
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	n := h.helperSending
	for _, st := range h.steps {
		if !st.Internal && (st.Status == "queued" || st.Status == "assigned" || st.Status == "running") {
			n++
		}
	}
	return n
}

// hubServes is how many other computers are online in the network this one hosts.
func (a *App) hubServes() int {
	a.hubMu.Lock()
	h := a.hub
	a.hubMu.Unlock()
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, d := range h.st.Devices {
		if !d.Local && d.online && time.Since(d.lastSeen) < offlineAfter {
			n++
		}
	}
	return n
}

// vmcChatsBusy is the chats whose visual memory has something to do.
func vmcChatsBusy() []string {
	vmcChatQueues.Lock()
	all := make(map[string]*vmcChatQueue, len(vmcChatQueues.m))
	for id, q := range vmcChatQueues.m {
		all[id] = q
	}
	vmcChatQueues.Unlock()
	var out []string
	for id, q := range all {
		if busy, _, _ := q.status(); busy {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// handleWork is GET /api/work.
func (a *App) handleWork(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, a.workNow()) }

// waitFree waits until nothing is in the way, looking every so often: false when stop closes first.
func (a *App) waitFree(stop <-chan struct{}, every time.Duration) bool {
	for {
		if len(a.inTheWay()) == 0 {
			return true
		}
		select {
		case <-stop:
			return false
		case <-a.quit:
			return false
		case <-time.After(every):
		}
	}
}
