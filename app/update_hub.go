package main

// Updates in the network (update.go). The computer that hosts it hands out the files of the update it
// has to the network's computers, tells each one whose person pressed Update to take it (an order goes
// out with the answer to its next heartbeat, so one that sleeps gets it when it's back), and keeps what
// they say of how it goes. Orders come from the host's own page and from nowhere else: nothing a
// computer sends over the network can make another one update.
//
// An update that was put on another computer than the host comes to the host by itself, and waits there
// for a press like any other.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// How an update goes, as a computer's page shows it.
const (
	updAsked       = "asked"       // the host asked for it; the computer hasn't said anything yet
	updDownloading = "downloading" // Done of Total bytes
	updChecking    = "checking"
	updWaiting     = "waiting" // for what's in Waiting to be over
	updRestarting  = "restarting"
	updUpdated     = "updated"  // it came back with the new build, a moment ago
	updGone        = "gone"     // it went to restart and didn't come back
	updFailed      = "failed"   // Error says why; the build it had runs on
	updDeclined    = "declined" // its person has switched updates from the network off
)

const (
	canUpdate   = "update" // chimeraCan's word for it
	pressedHere = "here-"  // how an order begins that a computer's own person gave
)

const (
	updateOrderLife = 7 * 24 * time.Hour
	updateSendsMax  = 3 // computers the host sends files to at once
	updateOfferIdle = 2 * time.Minute
)

var (
	updateGoneAfter = 4 * time.Minute // how long a computer may take to come back before its row says it didn't
	updateSaidFor   = 2 * time.Minute // how long "Updated" stays there
	updateStall     = 60 * time.Second
)

// UpdateStatus is how a computer's update goes, told to the hub with its heartbeats.
type UpdateStatus struct {
	Order   string   `json:"order,omitempty"` // the host's order; "" for one its own person pressed
	Built   string   `json:"built,omitempty"` // the build it's about
	State   string   `json:"state"`
	Done    int64    `json:"done,omitempty"`
	Total   int64    `json:"total,omitempty"`
	Waiting []string `json:"waiting,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// updateBeat is what a heartbeat says of updates.
type updateBeat struct {
	Update     *UpdateStatus `json:"update,omitempty"`
	UpdateNo   string        `json:"update_no,omitempty"`   // why this computer can't take one
	UpdateOver string        `json:"update_over,omitempty"` // the last order it's through with, however that went
}

// UpdateOrder is the host's word to one computer to take an update.
type UpdateOrder struct {
	ID    string    `json:"id"`
	Built string    `json:"built"`
	At    time.Time `json:"at"`
}

// clean is an order as the host sent it, with nothing in it longer than it should be: it's logged and kept.
func (o *UpdateOrder) clean() *UpdateOrder {
	if o == nil {
		return nil
	}
	return &UpdateOrder{ID: cutWords(o.ID, 40), Built: cutWords(o.Built, 40), At: o.At}
}

// NetUpdate is the update a network's host has for its computers.
type NetUpdate struct {
	Version string   `json:"version"`
	Built   string   `json:"built"`
	Systems []string `json:"systems"`
	From    string   `json:"from,omitempty"` // the computer it came from, when that isn't the host
}

func (u *NetUpdate) suits(system string) bool {
	return u != nil && slices.Contains(u.Systems, system)
}

// deviceUpdate is what the hub keeps of a computer for updates, over the hub's own restarts too: a
// computer that's off still shows which build it had, and gets its order once it's back.
type deviceUpdate struct {
	Built    string        `json:"built,omitempty"`
	Platform string        `json:"platform,omitempty"`
	Can      bool          `json:"can,omitempty"` // its build takes updates over the network
	No       string        `json:"no,omitempty"`  // why it can't just now
	Order    *UpdateOrder  `json:"order,omitempty"`
	Last     string        `json:"last,omitempty"` // the order before, which is over: what went wrong with it is still shown
	Status   *UpdateStatus `json:"status,omitempty"`
	Since    time.Time     `json:"since,omitzero"` // when it got into Status's state
	Done     time.Time     `json:"done,omitzero"`  // when it came back with a newer build
}

// hubUpdates is a hub's part in updates.
type hubUpdates struct {
	self    string // the host's own computer, by its id
	store   *updateStore
	may     func(updateManifest) error // whether the host takes an update another computer offers
	ready   func() *updatePackage      // the update the host has for the network's computers
	changed func()
	since   time.Time // when the host took them up: it hasn't heard from every computer yet

	sending map[string]*updateSend // the computers it's sending a file to now
	offer   *updateIn              // one coming in from another computer
	offerBy string
	offerAt time.Time
}

type updateSend struct{ stop func() }

// SetUpdates gives the hub the host's updates to hand out. A hub without them (chimera --hub-only)
// offers nothing.
func (h *Hub) SetUpdates(self string, store *updateStore, ready func() *updatePackage, may func(updateManifest) error, changed func()) {
	h.mu.Lock()
	h.upd = hubUpdates{self: self, store: store, ready: ready, may: may, changed: changed, since: time.Now(), sending: map[string]*updateSend{}}
	h.mu.Unlock()
}

func (h *Hub) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/update/manifest", h.auth(h.handleUpdateManifest))
	mux.HandleFunc("GET /v1/update/files/{sum}", h.auth(h.handleUpdateFile))
	mux.HandleFunc("POST /v1/update/offer", h.auth(h.handleUpdateOffer))
	mux.HandleFunc("PUT /v1/update/files/{sum}", h.auth(h.handleUpdatePut))
}

func (h *Hub) updatesHere() hubUpdates {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.upd
}

// netUpdate is what the network's computers are told about the host's update.
func (h *Hub) netUpdate() *NetUpdate {
	u := h.updatesHere()
	if u.ready == nil {
		return nil
	}
	p := u.ready()
	if p == nil {
		return nil
	}
	return p.offer()
}

func (p *updatePackage) offer() *NetUpdate {
	return &NetUpdate{Version: p.manifest.Version, Built: p.manifest.Built, Systems: p.manifest.platforms(), From: p.from}
}

// ---------- what computers say ----------

// clean is a status as another computer sent it, with nothing in it longer or bigger than it should be.
func (s *UpdateStatus) clean() *UpdateStatus {
	if s == nil || !slices.Contains([]string{updDownloading, updChecking, updWaiting, updRestarting, updFailed, updDeclined}, s.State) {
		return nil
	}
	out := UpdateStatus{Order: cutWords(s.Order, 40), Built: cutWords(s.Built, 40), State: s.State, Error: cutWords(s.Error, 300)}
	out.Total = min(max(s.Total, 0), updateBytesMax)
	out.Done = min(max(s.Done, 0), out.Total)
	for _, w := range s.Waiting[:min(len(s.Waiting), 6)] {
		out.Waiting = append(out.Waiting, cutWords(w, 120))
	}
	return &out
}

// heardUpdateLocked takes in what a computer's heartbeat says of updates.
func (h *Hub) heardUpdateLocked(d *hubDevice, hb *heartbeatReq) {
	if d.Upd == nil {
		d.Upd = &deviceUpdate{}
	}
	u, now := d.Upd, time.Now()
	was := *u
	u.Built, u.Platform = cutWords(hb.Built, 40), cutWords(hb.Platform, 40)
	u.Can, u.No = contains(hb.Can, canUpdate), cutWords(hb.UpdateNo, 200)
	st := hb.Update.clean()
	fresh := (st == nil) != (u.Status == nil) || st != nil && (st.State != u.Status.State || st.Order != u.Status.Order || st.Built != u.Status.Built)
	if fresh {
		u.Since = now
	}
	u.Status = st
	mine := stampTime(u.Built)
	if before := stampTime(was.Built); !before.IsZero() && mine.After(before) {
		u.Done = now
		log.Printf("hub: %s runs a newer Chimera now (built %s)", d.Name, u.Built)
	}
	if o := u.Order; o != nil && !mine.Before(stampTime(o.Built)) {
		u.Last, u.Order = o.ID, nil // it runs that build, or a later one (and may yet go back, and say why)
	} else if o != nil && (!u.Can || now.Sub(o.At) > updateOrderLife) {
		u.Order = nil // it runs one from before updates; or nobody waits for it any more
	}
	if o := u.Order; o != nil && (hb.UpdateOver == o.ID || st != nil && st.Order == o.ID && (st.State == updFailed || st.State == updDeclined)) {
		u.Last, u.Order = o.ID, nil // the computer is through with it, and won't take it up again
	}
	if fresh || u.Built != was.Built || u.Platform != was.Platform || u.Can != was.Can || u.No != was.No || u.Order != was.Order {
		h.dirty = true
	}
}

// updateViewLocked puts what the network's page shows of a computer's updates into its view.
func (d *hubDevice) updateViewLocked(v *DeviceView, now time.Time) {
	u := d.Upd
	if u == nil {
		return
	}
	v.Built, v.Platform = firstOf(v.Built, u.Built), firstOf(v.Platform, u.Platform)
	v.UpdateCan, v.UpdateNo = u.Can, u.No
	about := false
	if u.Status != nil {
		order := u.Last
		if u.Order != nil {
			order = u.Order.ID
		}
		about = strings.HasPrefix(u.Status.Order, pressedHere) || order != "" && u.Status.Order == order
	}
	switch {
	case u.Order != nil && !about:
		v.Update = &UpdateStatus{Order: u.Order.ID, Built: u.Order.Built, State: updAsked}
	case about: // (not what it says of an order that was taken back, or is long over)
		st := *u.Status
		if st.State == updRestarting && !v.Online && now.Sub(u.Since) > updateGoneAfter {
			st.State = updGone
		}
		v.Update = &st
	case now.Sub(u.Done) < updateSaidFor:
		v.Update = &UpdateStatus{Built: u.Built, State: updUpdated}
	}
}

// updateDeviceView is the part of a computer's view (DeviceView) that's about updates.
type updateDeviceView struct {
	Update    *UpdateStatus `json:"update,omitempty"`
	UpdateNo  string        `json:"update_no,omitempty"`  // why it can't take one
	UpdateCan bool          `json:"update_can,omitempty"` // its build takes them over the network
}

// orderLocked is what a computer is asked to update to, if anything.
func (d *hubDevice) orderLocked() *UpdateOrder {
	if d == nil || d.Upd == nil || d.Upd.Order == nil {
		return nil
	}
	o := *d.Upd.Order
	return &o
}

// ---------- the host's person ----------

// OrderUpdate asks computers to take an update: these, or with none named every one that runs an older
// build and can. It's called by the host's own page (update_api.go).
func (h *Hub) OrderUpdate(m updateManifest, ids []string) (asked int, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, d := range h.st.Devices {
		if id == h.upd.self || len(ids) > 0 && !slices.Contains(ids, id) {
			continue
		}
		if why := d.cantUpdateTo(m); why != "" {
			if len(ids) > 0 {
				err = errors.New(d.Name + ": " + why)
			}
			continue
		}
		if o := d.Upd.Order; o != nil && o.Built == m.Built && !d.updateLost() {
			asked++ // it's at it already
			continue
		}
		d.Upd.Order = &UpdateOrder{ID: randomID(8), Built: m.Built, At: time.Now()}
		asked++
		log.Printf("hub: asked %s to update to the Chimera built %s", d.Name, m.Built)
	}
	h.saveLocked()
	return asked, err
}

// updateLost says whether a computer went to restart for its order and didn't come back.
func (d *hubDevice) updateLost() bool {
	st := d.Upd.Status
	return st != nil && st.Order == d.Upd.Order.ID && st.State == updRestarting && time.Since(d.Upd.Since) > updateGoneAfter
}

// cantUpdateTo is why a computer can't be asked to take an update, "" when it can.
func (d *hubDevice) cantUpdateTo(m updateManifest) string {
	u := d.Upd
	switch {
	case u == nil || !u.Can:
		return "its Chimera is too old to take updates over the network: update it by hand once"
	case u.No != "":
		return u.No
	case !stampTime(u.Built).Before(m.builtTime()):
		return "it runs that build already"
	case versionLess(m.Version, d.appVer): // it wouldn't take it (newerThan)
		return "it runs a later version already, Chimera " + d.appVer
	}
	if _, ok := m.Platforms[u.Platform]; !ok {
		return "the update holds no Chimera for its system (" + firstOf(u.Platform, "unknown") + ")"
	}
	return ""
}

// CancelUpdate takes back what computers were asked for, as far as they haven't gone to restart.
func (h *Hub) CancelUpdate(ids []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, d := range h.st.Devices {
		if d.Upd != nil && d.Upd.Order != nil && (len(ids) == 0 || slices.Contains(ids, id)) {
			d.Upd.Order = nil
			if d.Upd.Status != nil && d.Upd.Status.State != updRestarting {
				d.Upd.Status = nil
			}
		}
	}
	h.saveLocked()
}

// updatesGoing is how many other computers are in the middle of fetching an update or restarting for
// it: the host itself goes last.
func (h *Hub) updatesGoing() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.upd.sending)
	for id, d := range h.st.Devices {
		u := d.Upd
		if id == h.upd.self || u == nil || h.upd.sending[id] != nil {
			continue
		}
		state := ""
		if u.Status != nil {
			state = u.Status.State
		}
		// (One that hasn't said a word since the host was started again may be in the middle of it all the same.)
		online := h.onlineLocked(d) || d.lastSeen.IsZero() && time.Since(h.upd.since) < offlineAfter
		switch {
		case online && u.Order != nil && (u.Status == nil || u.Status.Order != u.Order.ID):
			n++ // it gets its order with its next heartbeat
		case online && (state == updDownloading || state == updChecking), state == updRestarting && time.Since(u.Since) < updateGoneAfter:
			n++
		}
	}
	return n
}

// backSoonLocked says whether a computer that st could run on lends again in a moment (heartbeatReq.LendsSoon):
// st waits for it then, while it restarts for its update too. Not for one that's gone: once its row would say
// that it didn't come back, st is like any other that nobody can run. When it's the host that has just started,
// it hasn't heard from any of them yet.
func (h *Hub) backSoonLocked(st *hubStep) bool {
	fresh := time.Since(h.upd.since) < offlineAfter
	for _, d := range h.st.Devices {
		if (!d.lendsSoon || time.Since(d.lastSeen) > updateGoneAfter) && !(fresh && d.lastSeen.IsZero()) {
			continue
		}
		// (What it lends isn't known again yet when it has only just started, or the host has.)
		if _, _, ok := h.fits(d, st); ok || st.Target == d.ID && len(d.models) == 0 {
			return true
		}
	}
	return false
}

// awayLocked says whether the computer that a new step is for restarts just now, or this one did: st waits for it
// then, as one that came before does. It's refused as ever while that computer finishes another step first, which
// can take long, and once it's shown as offline. One that gives way to its person's own programs is waited for all the same.
func (h *Hub) awayLocked(st *hubStep) bool {
	d := h.st.Devices[st.Target]
	return d != nil && (h.onlineLocked(d) || d.lastSeen.IsZero()) && (h.activeLocked(d.ID) == 0 || d.givesWay) && h.backSoonLocked(st)
}

// ---------- the files ----------

func (h *Hub) handleUpdateManifest(w http.ResponseWriter, r *http.Request, _ *hubDevice) {
	u := h.updatesHere()
	var p *updatePackage
	if u.store != nil {
		if built := r.URL.Query().Get("built"); built != "" {
			p = u.store.madeAt(built)
		} else if u.ready != nil {
			p = u.ready()
		}
	}
	if p == nil {
		writeErr(w, 404, "The network's host doesn't have that update any more.")
		return
	}
	writeJSON(w, 200, map[string]string{
		"manifest": base64.StdEncoding.EncodeToString(p.raw),
		"sig":      base64.StdEncoding.EncodeToString(p.sig),
		"key_id":   p.key,
	})
}

// handleUpdateFile sends one of the update's files, or what's left of it after `Range: bytes=N-`.
func (h *Hub) handleUpdateFile(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	u := h.updatesHere()
	if u.store == nil {
		writeErr(w, 404, "The network's host has no update.")
		return
	}
	file, size, ok := u.store.file(r.PathValue("sum"))
	if !ok {
		writeErr(w, 404, "The network's host doesn't have that file any more.")
		return
	}
	from := int64(0)
	if want := r.Header.Get("Range"); want != "" {
		n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(want, "bytes="), "-"), 10, 64)
		if err != nil || n < 0 || n >= size || want != fmt.Sprintf("bytes=%d-", n) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			writeErr(w, 416, "That's no part of the file.")
			return
		}
		from = n
	}
	rc := http.NewResponseController(w)
	// One file at a time to a computer. One that asks again has lost its connection, though this end may
	// not know yet: the first gives way.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	mine := &updateSend{stop: func() { cancel(); _ = rc.SetWriteDeadline(time.Now()) }}
	h.mu.Lock()
	if before := h.upd.sending[d.ID]; before != nil {
		before.stop()
	} else if len(h.upd.sending) >= updateSendsMax {
		h.mu.Unlock()
		w.Header().Set("Retry-After", "5")
		writeErr(w, 429, "The network's host is sending the update to other computers first.")
		return
	}
	h.upd.sending[d.ID] = mine
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.upd.sending[d.ID] == mine {
			delete(h.upd.sending, d.ID)
		}
		h.mu.Unlock()
	}()
	f, err := os.Open(file)
	if err == nil {
		_, err = f.Seek(from, io.SeekStart)
	}
	if err != nil {
		writeErr(w, 500, "The network's host can't read that file.")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size-from, 10))
	if from > 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, size-1, size))
		w.WriteHeader(http.StatusPartialContent)
	}
	buf := make([]byte, 1<<20)
	// In pieces, each with a time of its own: a computer that stops reading gives its place back soon.
	for left := size - from; left > 0; {
		n, rerr := f.Read(buf[:min(int64(len(buf)), left)])
		if n > 0 {
			_ = rc.SetWriteDeadline(time.Now().Add(updateStall))
			if ctx.Err() != nil {
				return
			}
			if _, err := w.Write(buf[:n]); err != nil {
				return
			}
			left -= int64(n)
		}
		if rerr != nil && left > 0 {
			log.Printf("hub: reading an update's file for %s: %v", d.Name, rerr)
			return
		}
	}
	_ = rc.SetWriteDeadline(time.Time{})
}

// ---------- an update from another computer ----------

// updateNeeds answers an offer: the files the host still lacks, and how much of each it has.
type updateNeeds struct {
	Need []updateNeed `json:"need"`
}

type updateNeed struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Have   int64  `json:"have,omitempty"`
}

func (in *updateIn) needs() updateNeeds {
	out := updateNeeds{Need: []updateNeed{}}
	for _, f := range in.missing() {
		out.Need = append(out.Need, updateNeed{SHA256: f.SHA256, Size: f.Size, Have: in.part(f)})
	}
	return out
}

func (h *Hub) handleUpdateOffer(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	var req struct {
		Manifest string `json:"manifest"`
		Sig      string `json:"sig"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*updateManifestMax))
	if err := dec.Decode(&req); err != nil {
		writeErr(w, 400, "That isn't an update.")
		return
	}
	u := h.updatesHere()
	if u.store == nil {
		writeErr(w, 404, "The network's host takes no updates.")
		return
	}
	raw, err := base64.StdEncoding.DecodeString(req.Manifest)
	sig, serr := base64.StdEncoding.DecodeString(req.Sig)
	if err != nil || serr != nil {
		writeErr(w, 400, "That isn't an update.")
		return
	}
	m, _, err := openManifest(raw, sig, u.store.keys())
	if err == nil {
		err = u.may(m)
	}
	if err != nil {
		writeErr(w, 409, "The network's host doesn't take that update: "+sentence(err.Error()))
		return
	}
	h.mu.Lock()
	if h.upd.offer != nil && h.upd.offerBy != d.ID && time.Since(h.upd.offerAt) < updateOfferIdle {
		h.mu.Unlock()
		w.Header().Set("Retry-After", "60")
		writeErr(w, 429, "The network's host is getting an update from another computer.")
		return
	}
	in, err := u.store.begin(raw, sig, nil, d.Name, "offered")
	if err == nil {
		err = in.room()
	}
	if err != nil {
		h.mu.Unlock()
		writeErr(w, 507, "The network's host can't take the update: "+sentence(err.Error()))
		return
	}
	h.upd.offer, h.upd.offerBy, h.upd.offerAt = in, d.ID, time.Now()
	h.mu.Unlock()
	log.Printf("hub: %s has a newer Chimera (built %s); getting it from there", d.Name, m.Built)
	needs := in.needs()
	if len(needs.Need) == 0 && !h.keepOffer(w, in, d) { // all of it came before, and the host ended just then
		return
	}
	writeJSON(w, 200, needs)
}

// keepOffer makes the update that a computer offered one of the host's own, now that every file of it is here. False
// when it can't, and the computer has been told.
func (h *Hub) keepOffer(w http.ResponseWriter, in *updateIn, d *hubDevice) bool {
	if err := in.keep(); err != nil {
		writeErr(w, 500, "The network's host couldn't keep the update: "+sentence(err.Error()))
		return false
	}
	h.mu.Lock()
	if h.upd.offer == in {
		h.upd.offer = nil
	}
	changed := h.upd.changed
	h.mu.Unlock()
	log.Printf("hub: a newer Chimera came from %s (built %s)", d.Name, in.manifest.Built)
	if changed != nil {
		changed()
	}
	return true
}

// handleUpdatePut takes one file of the update that's being offered, from byte ?from= on.
func (h *Hub) handleUpdatePut(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	h.mu.Lock()
	in := h.upd.offer
	if h.upd.offerBy != d.ID {
		in = nil
	}
	h.upd.offerAt = time.Now()
	h.mu.Unlock()
	var file updateFile
	if in != nil {
		for _, f := range in.missing() {
			if f.SHA256 == r.PathValue("sum") {
				file = f
			}
		}
	}
	if file.SHA256 == "" {
		writeErr(w, 404, "The network's host doesn't need that file.")
		return
	}
	from, err := strconv.ParseInt(firstOf(r.URL.Query().Get("from"), "0"), 10, 64)
	if err != nil || from < 0 || from > file.Size || r.ContentLength != file.Size-from {
		writeErr(w, 400, "That's no part of the file.")
		return
	}
	rc := http.NewResponseController(w)
	body := http.MaxBytesReader(w, r.Body, file.Size-from)
	err = in.more(file, from, body, func(int64) {
		_ = rc.SetReadDeadline(time.Now().Add(updateStall))
	})
	_ = rc.SetReadDeadline(time.Time{})
	if err != nil {
		writeErr(w, 409, "That file didn't arrive whole: "+sentence(err.Error()))
		return
	}
	if len(in.missing()) == 0 && !h.keepOffer(w, in, d) {
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
