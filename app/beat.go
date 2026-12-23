package main

// Heartbeats that say only what changed.
//
// Every computer in a network sends the hub a heartbeat every few seconds and is answered with the
// network as it is. With five computers that was up to 26 KB there and 95 KB back, all day, and all
// that differed from the time before was how busy each of them was. From 1.3.0 a heartbeat carries
// the fields that changed since the last one, and so does its answer. Both ends keep the last whole
// one, put the changed fields in and go on with a heartbeatReq and a NetSnapshot as before, so
// nothing else had to change, and a field added to either travels by itself.
//
// The first exchange is as it always was: POST /v1/heartbeat, whole there and back. A computer that
// can do more says so with a header, and a hub that can answers with a name for the exchange in the
// same header; an older build on either side says nothing, and everything stays whole. After that it's
// POST /v1/beat, which names the exchange it goes on from. A hub that doesn't know that name (it was
// started again, or its last answer got lost on the way) or that has no such address (the host went
// back to an older build) refuses, and the computer sends everything again at once.
//
// A whole answer goes compressed to any computer that takes it so, older builds included: their
// programs have always asked for it.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// beatHeader is a whole heartbeat's word that its computer can go on with only what changes ("1", or
// "watch" when somebody there is looking), and the hub's: the exchange's name.
const beatHeader = "X-Chimera-Beat"

// beatWatched is the hub's word, with a whole answer, that somebody is looking at the network's computers.
const beatWatched = "X-Chimera-Watched"

// beatReq is a heartbeat with only what changed.
type beatReq struct {
	Since string                     `json:"since"`           // the exchange it goes on from
	Set   map[string]json.RawMessage `json:"set,omitempty"`   // heartbeatReq's fields that changed; null: empty now
	Watch bool                       `json:"watch,omitempty"` // somebody is looking at this computer's Chimera
}

// beatAnswer is what changed in the network since that exchange.
type beatAnswer struct {
	ID      string                                `json:"id"`                // this exchange
	Set     map[string]json.RawMessage            `json:"set,omitempty"`     // NetSnapshot's fields, but its computers
	Devices map[string]map[string]json.RawMessage `json:"devices,omitempty"` // DeviceView's fields, by the computer's id
	Order   []string                              `json:"order,omitempty"`   // the computers in their order, when it's another
	Watched bool                                  `json:"watched,omitempty"` // somebody is looking at the network's computers
}

// ---------- the fields that changed ----------

// jsonField is a struct's field by the name its JSON gives it, and where it is: more than one step for a
// field of a struct embedded in this one, whose JSON writes it as one of its own.
type jsonField struct {
	name string
	at   []int
}

var jsonFieldsOf sync.Map // reflect.Type: []jsonField

func jsonFields(t reflect.Type) []jsonField {
	if v, ok := jsonFieldsOf.Load(t); ok {
		return v.([]jsonField)
	}
	var out []jsonField
	var walk func(t reflect.Type, at []int)
	walk = func(t reflect.Type, at []int) {
		for i := range t.NumField() {
			f, here := t.Field(i), append(slices.Clone(at), i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
				walk(f.Type, here)
				continue
			}
			if !f.IsExported() || name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			out = append(out, jsonField{name, here})
		}
	}
	walk(t, nil)
	jsonFieldsOf.Store(t, out)
	return out
}

// changedFields is now's fields that aren't as they were, as JSON, but the one called skip.
func changedFields[T any](was, now *T, skip string) (map[string]json.RawMessage, error) {
	a, b := reflect.ValueOf(was).Elem(), reflect.ValueOf(now).Elem()
	var out map[string]json.RawMessage
	for _, f := range jsonFields(a.Type()) {
		x, y := a.FieldByIndex(f.at), b.FieldByIndex(f.at)
		if f.name == skip || reflect.DeepEqual(x.Interface(), y.Interface()) {
			continue
		}
		raw := json.RawMessage("null")
		if !y.IsZero() {
			var err error
			if raw, err = json.Marshal(y.Interface()); err != nil {
				return nil, err
			}
		}
		if out == nil {
			out = map[string]json.RawMessage{}
		}
		out[f.name] = raw
	}
	return out, nil
}

// setFields puts changed fields in; one this build doesn't know is left out, as it is from any JSON.
func setFields[T any](dst *T, set map[string]json.RawMessage) error {
	if len(set) == 0 {
		return nil
	}
	v := reflect.ValueOf(dst).Elem()
	for _, f := range jsonFields(v.Type()) {
		raw, ok := set[f.name]
		if !ok {
			continue
		}
		field := v.FieldByIndex(f.at)
		n := reflect.New(field.Type()) // never into what's there: other snapshots share it
		if err := json.Unmarshal(raw, n.Interface()); err != nil {
			return err
		}
		field.Set(n.Elem())
	}
	return nil
}

// ---------- the hub ----------

// hubBeat is the hub's last exchange with a computer.
type hubBeat struct {
	id    string
	got   heartbeatReq         // what the computer said, whole
	sent  NetSnapshot          // and what it was told
	off   map[string]time.Time // when each computer that's off was last seen, as it was told
	watch bool                 // somebody was looking there
}

// readBeat reads a computer's heartbeat, whole, or what changed since the exchange was. It has answered
// already when it says false.
func (h *Hub) readBeat(w http.ResponseWriter, r *http.Request, d *hubDevice) (hb heartbeatReq, was *hubBeat, ok bool) {
	if r.URL.Path != "/v1/beat" {
		if err := readJSON(r, &hb, 4<<20); err != nil {
			writeErr(w, 400, "bad heartbeat")
			return hb, nil, false
		}
		h.mu.Lock()
		// What's as it was stays the same lists, so comparing one computer's with the next is quick.
		if reflect.DeepEqual(hb.Models, d.models) {
			hb.Models = d.models
		}
		if reflect.DeepEqual(hb.Profile, d.profile) {
			hb.Profile = d.profile
		}
		h.mu.Unlock()
		return hb, nil, true
	}
	var req beatReq
	if err := readJSON(r, &req, 4<<20); err != nil {
		writeErr(w, 400, "bad heartbeat")
		return hb, nil, false
	}
	h.mu.Lock()
	was = d.beat
	h.mu.Unlock()
	if was == nil || req.Since == "" || was.id != req.Since {
		writeErr(w, http.StatusConflict, "Say everything again.")
		return hb, nil, false
	}
	hb = was.got
	if err := setFields(&hb, req.Set); err != nil {
		writeErr(w, 400, "bad heartbeat")
		return hb, nil, false
	}
	was = &hubBeat{id: was.id, got: was.got, sent: was.sent, off: was.off, watch: req.Watch}
	return hb, was, true
}

// answerBeat answers a heartbeat with the network as it is, or with what changed since was.
func (h *Hub) answerBeat(w http.ResponseWriter, r *http.Request, d *hubDevice, hb heartbeatReq, was *hubBeat, snap NetSnapshot) {
	says := r.Header.Get(beatHeader)
	if was == nil && says == "" { // an older build
		h.mu.Lock()
		d.beat = nil
		h.mu.Unlock()
		writeBig(w, r, snap)
		return
	}
	next := &hubBeat{id: randomID(8), got: hb, off: map[string]time.Time{}, watch: says == "watch"}
	now := time.Now().Round(0)
	for i := range snap.Devices {
		v := &snap.Devices[i]
		if v.Online {
			v.LastSeenSec = 0 // it was just now: nobody is told a second more every second
		} else if v.LastSeenSec >= 0 {
			next.off[v.ID] = now.Add(-time.Duration(v.LastSeenSec) * time.Second)
		}
	}
	if was == nil {
		next.sent = snap
		watched := h.keepBeat(d, next)
		w.Header().Set(beatHeader, next.id)
		if watched {
			w.Header().Set(beatWatched, "1")
		}
		writeBig(w, r, snap)
		return
	}
	next.watch = was.watch
	ans, err := beatDiff(was, next, &snap)
	if err != nil { // what can't be written this way can't be whole either
		log.Printf("hub: answering %s: %v", d.Name, err)
		writeErr(w, 500, "The hub couldn't say what changed.")
		return
	}
	next.sent = snap
	ans.ID, ans.Watched = next.id, h.keepBeat(d, next)
	writeBig(w, r, ans)
}

// keepBeat keeps the exchange, and says whether somebody is looking at the network's computers.
func (h *Hub) keepBeat(d *hubDevice, b *hubBeat) (watched bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d.beat = b
	for _, x := range h.st.Devices {
		// An older build doesn't say whether anybody looks, so it's as if somebody did.
		if h.onlineLocked(x) && (x.beat == nil || x.beat.watch) {
			return true
		}
	}
	return false
}

// beatDiff is what changed from the exchange was to now, for the computer it was with. now is put as
// that computer has it afterwards: how long a computer has been off isn't told again as it grows, and
// how hard each is working only where somebody looks (Elsewhere, which work is handed out by, always is).
func beatDiff(was, next *hubBeat, now *NetSnapshot) (beatAnswer, error) {
	var ans beatAnswer
	set, err := changedFields(&was.sent, now, "devices")
	if err != nil {
		return ans, err
	}
	ans.Set = set
	old := make(map[string]*DeviceView, len(was.sent.Devices))
	for i := range was.sent.Devices {
		old[was.sent.Devices[i].ID] = &was.sent.Devices[i]
	}
	sameOrder := len(was.sent.Devices) == len(now.Devices)
	order := make([]string, len(now.Devices))
	for i := range now.Devices {
		v := &now.Devices[i]
		order[i] = v.ID
		sameOrder = sameOrder && was.sent.Devices[i].ID == v.ID
		o := old[v.ID]
		if o == nil {
			o = &DeviceView{}
		} else {
			if !next.watch && v.Online && o.Online {
				v.Load = o.Load
			}
			told, off := was.off[v.ID]
			if at, still := next.off[v.ID]; off && still && at.Sub(told).Abs() < 5*time.Second {
				v.LastSeenSec, next.off[v.ID] = o.LastSeenSec, told // that computer counts on from there by itself
			}
		}
		set, err := changedFields(o, v, "")
		if err != nil {
			return ans, err
		}
		if len(set) > 0 {
			if ans.Devices == nil {
				ans.Devices = map[string]map[string]json.RawMessage{}
			}
			ans.Devices[v.ID] = set
		}
	}
	if !sameOrder {
		ans.Order = order
	}
	return ans, nil
}

// ---------- the computer ----------

// beats is a computer's side: its last exchange with the hub.
type beats struct {
	mu   sync.Mutex
	key  string       // which hub, by its address and this computer's token there
	id   string       // the exchange's name; "" until a hub that gives them has answered
	slow bool         // the last answer took about as long as a short one waits
	told heartbeatReq // what this computer said
	net  *NetSnapshot // and what it was told
	// off is when each computer that's off was last seen: the hub says how long ago it was once.
	off map[string]time.Time
	// watched: somebody is looking at the network's computers, or the hub is too old to say.
	watched atomic.Bool
}

// differ says whether hb isn't what the hub was told last, leaving out how hard this computer works.
// It doesn't wait for a heartbeat under way: that one tells it.
func (b *beats) differ(cfg Config, hb heartbeatReq) bool {
	if !b.mu.TryLock() {
		return false
	}
	defer b.mu.Unlock()
	if b.net == nil {
		return false // it hasn't got through yet, and goes on trying
	}
	if c, err := NewHubClient(cfg.HubAddress, cfg.Token); err != nil || c.key() != b.key {
		return err == nil
	}
	hb.Load = b.told.Load
	return !reflect.DeepEqual(hb, b.told)
}

// key tells one membership from another.
func (c *HubClient) key() string { return c.base + " " + c.token }

// exchange sends a heartbeat and gives the network as it is now, the same pointer as last time when
// nothing changed that anybody could see. watch: somebody is looking at this computer's Chimera.
func (b *beats) exchange(ctx context.Context, c *HubClient, hb heartbeatReq, watch bool) (*NetSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if key := c.key(); key != b.key {
		b.key, b.id, b.slow, b.net, b.off = key, "", false, nil, nil
	}
	began := time.Now()
	now := began.Round(0) // the clock on the wall: a laptop's own count stands still while it sleeps
	if b.id != "" {
		net, err := b.short(ctx, c, hb, watch, now)
		if err == nil {
			b.slow = time.Since(began) > beatShortWait*3/4
			return net, nil
		}
		var ae *apiError
		if !errors.As(err, &ae) {
			b.id = "" // the hub may have taken it, and may need more than a short one's time: the next is whole
			return nil, err
		}
		if ae.Status == http.StatusUnauthorized {
			return nil, err // the hub doesn't know this computer
		}
		b.id = "" // the hub was started again, or lost track, or is an older one now: from the start
	}
	var net NetSnapshot
	says := "1"
	if watch {
		says = "watch"
	}
	head, err := c.beat(ctx, "/v1/heartbeat", hb, says, &net)
	if err != nil {
		return nil, err
	}
	b.slow = time.Since(began) > beatShortWait*3/4
	b.id, b.told = head.Get(beatHeader), hb
	b.watched.Store(b.id == "" || head.Get(beatWatched) != "")
	b.off = map[string]time.Time{}
	for _, d := range net.Devices {
		if !d.Online && d.LastSeenSec >= 0 {
			b.off[d.ID] = now.Add(-time.Duration(d.LastSeenSec) * time.Second)
		}
	}
	if b.net == nil || !sameNet(b.net, &net) {
		b.net = &net
	}
	return b.net, nil
}

// short is an exchange of what changed.
func (b *beats) short(ctx context.Context, c *HubClient, hb heartbeatReq, watch bool, now time.Time) (*NetSnapshot, error) {
	if !b.slow { // else it has as long as a whole one
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, beatShortWait) // pace.go
		defer cancel()
	}
	set, err := changedFields(&b.told, &hb, "")
	if err != nil {
		return nil, &apiError{Status: 400, Msg: err.Error()}
	}
	var ans beatAnswer
	if _, err := c.beat(ctx, "/v1/beat", beatReq{Since: b.id, Set: set, Watch: watch}, "", &ans); err != nil {
		return nil, err
	}
	net := *b.net
	if ans.ID == "" || setFields(&net, ans.Set) != nil {
		return nil, &apiError{Status: 400, Msg: "the hub's answer couldn't be read"}
	}
	changed := len(ans.Set) > 0 || len(ans.Order) > 0 || len(ans.Devices) > 0
	have := make(map[string]DeviceView, len(net.Devices))
	order := ans.Order
	for _, d := range net.Devices {
		have[d.ID] = d
		if ans.Order == nil {
			order = append(order, d.ID)
		}
	}
	devices := make([]DeviceView, 0, len(order))
	for _, id := range order {
		d := have[id]
		if err := setFields(&d, ans.Devices[id]); err != nil || d.ID != id {
			return nil, &apiError{Status: 400, Msg: "the hub's answer couldn't be read"}
		}
		if _, told := ans.Devices[id]["last_seen_sec"]; told && !d.Online && d.LastSeenSec >= 0 {
			b.off[id] = now.Add(-time.Duration(d.LastSeenSec) * time.Second)
		} else if d.Online {
			delete(b.off, id)
		}
		if at, off := b.off[id]; off {
			if s := int(now.Sub(at).Seconds()); s/60 != d.LastSeenSec/60 { // shown in minutes
				d.LastSeenSec, changed = max(s, 0), true
			}
		}
		devices = append(devices, d)
	}
	net.Devices = devices
	b.id, b.told = ans.ID, hb
	b.watched.Store(ans.Watched)
	if changed {
		b.net = &net
	}
	return b.net, nil
}

// sameNet says whether two views of the network look the same: how long ago a computer that's off was
// seen is shown in minutes, and of one that's on it isn't shown.
func sameNet(a, b *NetSnapshot) bool {
	if len(a.Devices) != len(b.Devices) {
		return false
	}
	for i := range a.Devices {
		x, y := a.Devices[i], b.Devices[i]
		if x.Online && y.Online || !x.Online && !y.Online && x.LastSeenSec >= 0 && y.LastSeenSec >= 0 && x.LastSeenSec/60 == y.LastSeenSec/60 {
			x.LastSeenSec = y.LastSeenSec
		}
		if !reflect.DeepEqual(x, y) {
			return false
		}
	}
	x, y := *a, *b
	x.Devices, y.Devices = nil, nil
	return reflect.DeepEqual(x, y)
}

// beat posts a heartbeat of either kind and reads its answer.
func (c *HubClient) beat(ctx context.Context, path string, in any, says string, out any) (http.Header, error) {
	req, err := c.newReq(ctx, "POST", path, in)
	if err != nil {
		return nil, err
	}
	if says != "" {
		req.Header.Set(beatHeader, says)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, hubSays(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, resp.Body) // to its end, so the connection is used again
	return resp.Header, nil
}

// ---------- compressed answers ----------

var gzips = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed); return z }}

// writeBig writes v as JSON as writeJSON does, compressed when it's worth it and the other computer
// takes it so. Not for this computer itself: there the bytes cost nothing.
func writeBig(w http.ResponseWriter, r *http.Request, v any) {
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(v); err != nil {
		writeErr(w, 500, "That couldn't be written.")
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "application/json")
	hd.Set("Cache-Control", "no-store")
	if b.Len() < 1400 || isLoopback(r.RemoteAddr) || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") { // under a packet
		w.WriteHeader(200)
		_, _ = w.Write(b.Bytes())
		return
	}
	hd.Set("Content-Encoding", "gzip")
	hd.Set("Vary", "Accept-Encoding")
	w.WriteHeader(200)
	z := gzips.Get().(*gzip.Writer)
	z.Reset(w)
	_, _ = z.Write(b.Bytes())
	_ = z.Close()
	z.Reset(io.Discard)
	gzips.Put(z)
}
