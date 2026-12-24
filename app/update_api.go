package main

// What the page shows of updates, and what it can ask for. The Network page says that a newer Chimera is
// ready, which computers run an older one, and how each one's update goes; when they all run the same
// there's nothing to see. The computer that hosts the network has the buttons for all of them, every
// computer has the one for itself.

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// UpdatesView is the state's part about updates.
type UpdatesView struct {
	On    bool   `json:"on"`           // it takes updates from its network (Settings)
	Takes bool   `json:"takes"`        // this build takes updates at all: it was made with a key
	No    string `json:"no,omitempty"` // why this computer can't take one just now
	// Ready is a newer Chimera than one of the computers here runs.
	Ready *updateReady         `json:"ready,omitempty"`
	Rows  map[string]updateRow `json:"rows,omitempty"` // by computer
	Mine  *updateRow           `json:"mine,omitempty"` // this one's
	All   int                  `json:"all,omitempty"`  // how many "Update all" is for; 0: it isn't for this page to say
}

type updateReady struct {
	Version string `json:"version"`
	Built   string `json:"built"`
	From    string `json:"from,omitempty"` // the computer it was put on, when that's another one
}

// updateRow is what a computer's row says.
type updateRow struct {
	State string `json:"state"`           // an Upd… word, or "old"
	Words string `json:"words"`           // short
	Tip   string `json:"tip,omitempty"`   // all of it
	Press string `json:"press,omitempty"` // what the button beside it does: "update", "again", "cancel" or nothing
}

const updOld = "old" // it runs an older build, and nothing has been asked of it

// updateRowOf is a computer's row: ok is false when there's nothing to say. mine is the page's own
// computer, host the network's host's page.
func updateRowOf(st *UpdateStatus, version, built, no string, can, online, mine, host bool, ready *updateManifest) (row updateRow, ok bool) {
	press := func(what string) string {
		if mine || host {
			return what
		}
		return ""
	}
	if st != nil && st.State == updFailed && ready != nil && stampTime(st.Built).Before(ready.builtTime()) {
		st = nil // that was an earlier update
	}
	if st != nil && st.State != "" {
		row = updateRow{State: st.State, Words: updateWords(st, online)}
		switch st.State {
		case updAsked, updDownloading, updChecking, updWaiting:
			row.Press = press("cancel")
			if st.State == updWaiting && len(st.Waiting) > 1 {
				row.Tip = "It waits for this: " + strings.Join(st.Waiting, "; ") + "."
			} else if st.State == updWaiting {
				row.Tip = "It updates by itself as soon as that's over."
			}
			if host && !mine && strings.HasPrefix(st.Order, pressedHere) { // it's not the host's to take back
				row.Press = ""
				row.Tip = strings.TrimSpace(row.Tip + " Update was pressed on that computer itself, and Cancel is there too.")
			}
			return row, true
		case updUpdated:
			if version != "" {
				row.Words += " to " + version
			}
			return row, true
		case updRestarting:
			return row, true
		}
		// It's over, and not well. That stays until it's tried again, or runs a newer build.
		if built != "" && !stampTime(built).Before(stampTime(st.Built)) {
			return row, false
		}
		if st.State == updFailed {
			row.Tip = "Its update failed: " + sentence(firstOf(st.Error, "it didn't say why")) + " It runs the build it had."
		}
		if ready != nil && stampTime(built).Before(ready.builtTime()) && (no == "" || mine) {
			row.Press = press("again")
		}
		return row, true
	}
	if ready == nil || built != "" && !stampTime(built).Before(ready.builtTime()) || built == "" && version == "" || versionLess(ready.Version, version) {
		return row, false
	}
	row = updateRow{State: updOld, Words: "An older build"}
	if built != "" {
		row.Tip = "It runs the Chimera built " + madeAtWords(built) + "."
	}
	if version != "" && version != ready.Version {
		row.Words = "Chimera " + version
	}
	switch {
	case !can && !mine:
		if !online {
			return row, false
		}
		row.Words = "Update this one by hand once"
		row.Tip = "Its Chimera" + map[bool]string{true: " " + version}[version != ""] + " doesn't take updates over the network yet. Put the new one on it by hand; from then on it can."
	case no == updatesOffThere && !mine:
		row.Words = updateWords(&UpdateStatus{State: updDeclined}, online)
		row.Tip = "Updates from the network are switched off there, in its Settings."
	case no != "" && no != updatesOffThere:
		row.Words = "Can't update itself: " + no
		row.Tip = "Chimera can't update itself " + map[bool]string{true: "here: ", false: "there: "}[mine] + sentence(no)
	default:
		row.Press = press("update")
	}
	return row, true
}

const updatesOffThere = "updates from the network are switched off there"

// madeAtWords is when a build was made, the way the page says it (builtWhen in app.js).
func madeAtWords(stamp string) string {
	if t := stampTime(stamp); !t.IsZero() {
		return t.Local().Format("Jan 2, 2006, 03:04 PM")
	}
	return stamp
}

// updateWords is how an update goes, in a few words.
func updateWords(st *UpdateStatus, online bool) string {
	if !online && slices.Contains([]string{updAsked, updDownloading, updChecking, updWaiting}, st.State) {
		return "Updates when it's back" // however far it was: it goes on from there
	}
	switch st.State {
	case updAsked:
		return "Starting"
	case updDownloading:
		if st.Total > 0 {
			return fmt.Sprintf("Downloading %d%%", st.Done*100/st.Total)
		}
		return "Downloading"
	case updChecking:
		return "Checking"
	case updWaiting:
		if len(st.Waiting) == 0 {
			return "Waiting"
		}
		w := "Waiting: " + st.Waiting[0]
		if n := len(st.Waiting) - 1; n > 0 {
			w += fmt.Sprintf(" and %d more", n)
		}
		return w
	case updRestarting:
		return "Restarting"
	case updUpdated:
		return "Updated"
	case updGone:
		return "Didn't come back"
	case updDeclined:
		return "Takes no updates from the network"
	}
	return "Failed: " + strings.TrimSuffix(firstOf(st.Error, "it didn't say why"), ".")
}

// view is the state's part about updates. snap is the network as this computer last heard of it.
func (u *Updater) view(snap *NetSnapshot) UpdatesView {
	if u == nil {
		return UpdatesView{}
	}
	u.Look() // (a computer in no network hears of one no other way, if chimera --add-update couldn't tell it)
	cfg := u.app.config()
	h := u.hub()
	v := UpdatesView{On: !cfg.UpdatesOff, Takes: len(u.store.keys()) > 0}
	u.mu.Lock()
	v.No = u.why
	st, turn := u.st, u.note.HostTurn != ""
	net := u.net
	u.mu.Unlock()
	if !cfg.Joined() {
		snap, net = nil, nil
	}

	// The update there is to show: the host's for a computer in a network, else the one that's here.
	var ready *updateManifest
	var from string
	if p := u.ready(); p != nil {
		ready, from = &p.manifest, p.from
	}
	if h == nil && net != nil && (ready == nil || !stampTime(net.Built).Before(ready.builtTime())) {
		m := updateManifest{Version: net.Version, Built: net.Built, Platforms: map[string]updatePlatform{}}
		for _, s := range net.Systems {
			m.Platforms[s] = updatePlatform{}
		}
		ready, from = &m, net.From
	}
	mine := func(online bool) *updateRow {
		now := &st
		if st.State == "" {
			if now = nil; turn {
				now = &UpdateStatus{State: updWaiting, Waiting: []string{"the other computers go first"}}
			}
		}
		no := v.No
		if no == "" && ready != nil {
			if _, ok := ready.Platforms[updateHere]; !ok {
				no = "the update holds no Chimera for its system"
			}
		}
		if row, ok := updateRowOf(now, u.version, u.stamp, no, true, online, true, h != nil, ready); ok {
			return &row
		}
		return nil
	}
	v.Mine = mine(true)

	older := v.Mine != nil && v.Mine.State != updUpdated
	if v.Mine != nil && (v.Mine.Press == "update" || v.Mine.Press == "again") {
		v.All++
	}
	if snap != nil {
		v.Rows = map[string]updateRow{}
		for _, d := range snap.Devices {
			if d.ID == cfg.DeviceID {
				if v.Mine != nil {
					v.Rows[d.ID] = *v.Mine
				} else if d.Update != nil && d.Update.State == updUpdated {
					v.Rows[d.ID] = updateRow{State: updUpdated, Words: updateWords(d.Update, true)}
				}
				continue
			}
			no := d.UpdateNo
			if no == "" && ready != nil && d.UpdateCan {
				if _, ok := ready.Platforms[d.Platform]; !ok {
					no = "the update holds no Chimera for its system"
				}
			}
			row, ok := updateRowOf(d.Update, d.AppVersion, d.Built, no, d.UpdateCan, d.Online, false, h != nil, ready)
			if !ok {
				continue
			}
			v.Rows[d.ID] = row
			if row.State != updUpdated && (d.Online || d.Update != nil) {
				older = true
			}
			if row.Press == "update" || row.Press == "again" {
				v.All++
			}
		}
	}
	if h == nil {
		v.All = 0
	}
	if ready != nil && older {
		v.Ready = &updateReady{Version: ready.Version, Built: ready.Built, From: from}
	}
	return v
}

func (a *App) updateAppRoutes(mux *http.ServeMux) {
	u := a.updates
	mux.HandleFunc("GET /api/updates", func(w http.ResponseWriter, r *http.Request) {
		_, _, _, snap := a.node.view(false)
		writeJSON(w, 200, u.view(snap))
	})
	// chimera --add-update has put one into the store.
	mux.HandleFunc("POST /api/updates/look", func(w http.ResponseWriter, r *http.Request) {
		u.Look()
		if u.hub() == nil && a.config().Joined() {
			signal1(a.node.beatNow) // the network's host hears of it
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/updates/install", func(w http.ResponseWriter, r *http.Request) {
		if err := u.Install(); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	type which struct {
		Devices []string `json:"devices"`
		All     bool     `json:"all"`
	}
	mux.HandleFunc("POST /api/updates/send", func(w http.ResponseWriter, r *http.Request) {
		var req which
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		n, err := u.Send(req.Devices, req.All)
		if err != nil && n == 0 {
			writeErr(w, 409, sentence(err.Error()))
			return
		}
		writeJSON(w, 200, map[string]int{"asked": n})
	})
	mux.HandleFunc("POST /api/updates/cancel", func(w http.ResponseWriter, r *http.Request) {
		var req which
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		u.Cancel(req.Devices)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/updates/take", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On bool `json:"on"`
		}
		if err := readJSON(r, &req, 4096); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		a.updateConfig(func(c *Config) { c.UpdatesOff = !req.On })
		if !req.On {
			u.switchedOff()
		}
		signal1(a.node.beatNow)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}

// switchedOff calls off what the network's host asked for.
func (u *Updater) switchedOff() {
	u.mu.Lock()
	job := u.job
	theirs := job != nil && !job.hand && !u.leaving
	var now updateJob
	if theirs {
		now = *job
	}
	u.mu.Unlock()
	if theirs {
		u.callOff()
		u.over(now, UpdateStatus{State: updDeclined})
	}
}
