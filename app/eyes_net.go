package main

// eyes_net.go: vision files for the network's other computers. A computer's heartbeat says how many of its models lack
// theirs; the host's Network page offers them, and a press goes out as an order with the answer to that computer's next
// heartbeat, as an update's does (update_hub.go), so one that sleeps gets it when it's back. The order names no file: each
// computer adds what its own build knows for its own models. It's the host's page alone that can give one, and a
// computer whose person switched updates from the network off declines it.

import (
	"errors"
	"log"
	"slices"
	"time"
)

const canEyes = "eyes" // chimeraCan's word for it

const (
	eyesAsked    = "asked"
	eyesGetting  = "getting" // Done of Total
	eyesAdding   = "adding"
	eyesDone     = "done"
	eyesFailed   = "failed" // Error says why; what could be added was
	eyesDeclined = "declined"
)

// EyesStatus is what a computer says of its models' vision files, and how the host's order goes there.
type EyesStatus struct {
	Models []string `json:"models,omitempty"` // those that lack theirs, the first few
	Lack   int      `json:"lack,omitempty"`   // how many do
	Bytes  int64    `json:"bytes,omitempty"`  // what the files for them come to, each counted once
	Order  string   `json:"order,omitempty"`  // the host's, that the rest is about
	State  string   `json:"state,omitempty"`
	Done   int64    `json:"done,omitempty"`
	Total  int64    `json:"total,omitempty"`
	Error  string   `json:"error,omitempty"`
}

func (s *EyesStatus) clean() *EyesStatus {
	if s == nil {
		return nil
	}
	c := *s
	c.Models = nil
	for _, m := range s.Models[:min(len(s.Models), eyesNamed)] {
		c.Models = append(c.Models, cutWords(m, 80))
	}
	c.Order, c.State, c.Error = cutWords(s.Order, 40), cutWords(s.State, 20), cutWords(s.Error, 300)
	c.Lack = clampInt(s.Lack, 0, 999)
	return &c
}

const eyesNamed = 6

type eyesBeat struct {
	Eyes *EyesStatus `json:"eyes,omitempty"`
}

type eyesDeviceView struct {
	Eyes *EyesStatus `json:"eyes,omitempty"`
}

// EyesOrder is the host's word to a computer to add its models' vision files.
type EyesOrder struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

// ---------- on the computer ----------

// eyesTurn is what a computer keeps of the host's order.
type eyesTurn struct {
	id     string
	state  string // eyesDone, eyesFailed or eyesDeclined once it's over; "" while it goes on
	err    string
	at     time.Time // when that was
	failed bool      // one of its models didn't get one
}

// beat is what this computer's heartbeat says of vision files.
func (w *eyesWork) beat() eyesBeat {
	if w == nil {
		return eyesBeat{}
	}
	var st EyesStatus
	files := map[string]bool{}
	for _, m := range w.models() {
		if m.Has {
			continue
		}
		if st.Lack++; len(st.Models) < eyesNamed {
			st.Models = append(st.Models, m.Name)
		}
		if !files[m.File.SHA256] {
			files[m.File.SHA256] = true
			st.Bytes += m.File.Size
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch o := w.order; {
	case o.id == "" || o.state == eyesDone && time.Since(o.at) > eyesSaid:
	case o.state != "":
		st.Order, st.State, st.Error = o.id, o.state, o.err
	default:
		st.Order, st.State = o.id, eyesGetting
		for _, j := range w.list {
			if done, total, _ := j.prog.get(); j.order == o.id && st.Total == 0 {
				st.Done, st.Total = done, max(total, j.File.Size)
				if j.adding {
					st.State = eyesAdding
				}
			}
		}
	}
	if st.Lack == 0 && st.Order == "" {
		return eyesBeat{}
	}
	return eyesBeat{Eyes: &st}
}

// heard takes in the host's order, or that there's none any more.
func (w *eyesWork) heard(o *EyesOrder) {
	if w == nil {
		return
	}
	id := ""
	if o != nil {
		id = cutWords(o.ID, 40)
	}
	w.mu.Lock()
	was := w.order
	if id == was.id || id == "" && was.state != "" { // (how it went stays to be told a while)
		w.mu.Unlock()
		return
	}
	w.order = eyesTurn{id: id}
	w.mu.Unlock()
	if was.id != "" && was.state == "" {
		w.Stop("", was.id) // it's called off
	}
	if id == "" {
		return
	}
	off := w.app.config().UpdatesOff
	n := 0
	if !off {
		log.Printf("vision files: the network's host asked for them")
		n, _ = w.Add("", id)
	}
	w.mu.Lock()
	if w.order.id == id && w.order.state == "" {
		switch {
		case off:
			w.order.state, w.order.at = eyesDeclined, time.Now()
		case n == 0: // nothing lacks one
			w.order.state, w.order.at = eyesDone, time.Now()
		}
	}
	w.mu.Unlock()
	signal1(w.app.node.beatNow)
}

// endedLocked notes how one of the order's went, and that it's through once none is left.
func (w *eyesWork) endedLocked(j *eyesJob, stopped bool) {
	o := &w.order
	if o.id == "" || o.state != "" {
		return
	}
	if e := w.ended[j.Key]; !stopped && e.err != "" {
		o.failed, o.err = true, j.Name+": "+e.err
	}
	if slices.ContainsFunc(w.list, func(j *eyesJob) bool { return j.order == o.id }) {
		return
	}
	switch {
	case o.failed:
		o.state = eyesFailed
	case stopped:
		o.state, o.err = eyesFailed, "It was stopped there."
	default:
		o.state = eyesDone
	}
	o.at = time.Now()
}

// atRest says that nothing is being added or taken out now.
func (w *eyesWork) atRest() bool {
	if w == nil {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.running && len(w.taking) == 0
}

// leftNetwork is for a computer that isn't in the network any more whose host asked for them.
func (w *eyesWork) leftNetwork() {
	if w == nil {
		return
	}
	w.mu.Lock()
	was := w.order
	w.order = eyesTurn{}
	w.mu.Unlock()
	if was.id != "" && was.state == "" {
		w.Stop("", was.id)
	}
}

// ---------- on the host ----------

// hubHere is the network this computer hosts (nil: none).
func (a *App) hubHere() *Hub {
	a.hubMu.Lock()
	defer a.hubMu.Unlock()
	return a.hub
}

var errNotHost = errors.New("only the computer that hosts the network can ask the others for that")

// OrderEyes asks these computers, or with none named every one that can, to add their models' vision files.
func (h *Hub) OrderEyes(ids []string) (asked int, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, d := range h.st.Devices {
		if id == h.upd.self || len(ids) > 0 && !slices.Contains(ids, id) {
			continue
		}
		if why := d.cantEyes(); why != "" {
			if len(ids) > 0 {
				err = errors.New(d.Name + ": " + why)
			}
			continue
		}
		if asked++; d.EyesOrder == nil {
			d.EyesOrder = &EyesOrder{ID: randomID(8), At: time.Now()}
			log.Printf("hub: asked %s to add its models' vision files", d.Name)
		}
	}
	h.saveLocked()
	return asked, err
}

func (d *hubDevice) cantEyes() string {
	switch {
	case !contains(d.can, canEyes):
		return "its Chimera is too old for that: update it first"
	case d.eyes == nil || d.eyes.Lack == 0:
		return "none of its models lacks a vision file"
	}
	return ""
}

// CancelEyes takes an order back.
func (h *Hub) CancelEyes(ids []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, d := range h.st.Devices {
		if d.EyesOrder != nil && (len(ids) == 0 || slices.Contains(ids, id)) {
			d.EyesOrder, d.eyes = nil, nil // (its next heartbeat says how it stands)
		}
	}
	h.saveLocked()
}

// heardEyesLocked takes in what a computer's heartbeat says of them.
func (h *Hub) heardEyesLocked(d *hubDevice, hb *heartbeatReq) {
	d.eyes = hb.Eyes.clean()
	o := d.EyesOrder
	if o == nil {
		return
	}
	over := d.eyes != nil && d.eyes.Order == o.ID && (d.eyes.State == eyesDone || d.eyes.State == eyesFailed || d.eyes.State == eyesDeclined)
	if over || time.Since(o.At) > updateOrderLife || !contains(hb.Can, canEyes) {
		d.EyesOrder = nil
		h.dirty = true
	}
}

// eyesViewLocked is what the network's page shows of it.
func (d *hubDevice) eyesViewLocked() *EyesStatus {
	st := d.eyes
	if o := d.EyesOrder; o != nil && (st == nil || st.Order != o.ID) {
		c := EyesStatus{Order: o.ID, State: eyesAsked}
		if st != nil {
			c.Models, c.Lack, c.Bytes = st.Models, st.Lack, st.Bytes
		}
		return &c
	}
	return st
}

func (d *hubDevice) eyesOrderLocked() *EyesOrder {
	if d == nil || d.EyesOrder == nil {
		return nil
	}
	o := *d.EyesOrder
	return &o
}
